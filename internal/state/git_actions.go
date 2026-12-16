package state

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"omni/internal/i18n"
)

func (s *AppState) activeGitDir() string {
	if ws := s.ActiveWorkspace(); ws != nil && ws.Dir != "" {
		return ws.Dir
	}
	if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
		return pr.Path
	}
	return ""
}

func (s *AppState) runGitRaw(args ...string) (string, error) {
	dir := s.activeGitDir()
	if dir == "" {
		return "", fmt.Errorf("%s", i18n.L("当前无本地 Git 仓库", "No local Git repository open"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	configureProcessGroup(cmd)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if text != "" {
			return text, fmt.Errorf("%s", text)
		}
		return "", err
	}
	return text, nil
}

// GitCheckoutAndRebase checks out branch (tracking remote if isRemote) and rebases it onto ontoBranch.
func (s *AppState) GitCheckoutAndRebase(branch string, isRemote bool, ontoBranch string) {
	s.GitCheckoutBranch(branch, isRemote)
	if ontoBranch != "" {
		s.GitRebaseBranch(ontoBranch)
	}
}

// GitPullBranchIntoCurrent pulls a remote branch (e.g. "origin/main") into the active branch
// using either rebase (--rebase) or merge (--no-rebase), matching IDEA's "Pull into '<cur>' Using Rebase/Merge".
func (s *AppState) GitPullBranchIntoCurrent(remoteBranch string, rebase bool) {
	parts := strings.SplitN(strings.TrimSpace(remoteBranch), "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		s.GitPull(rebase)
		return
	}
	remote, branch := parts[0], parts[1]
	args := []string{"pull"}
	if rebase {
		args = append(args, "--rebase")
	} else {
		args = append(args, "--no-rebase")
	}
	args = append(args, remote, branch)
	if _, err := s.runGitRaw(args...); err != nil {
		s.Toast("err", err.Error())
		return
	}
	s.RefreshGit()
	mode := i18n.L("合并", "Merge")
	if rebase {
		mode = i18n.L("变基", "Rebase")
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已通过%s方式拉取 %s", "Pulled %s using %s"), mode, remoteBranch))
}

// GitCompareWithBranch computes a real git diff between targetRef and baseRef (or working tree if baseRef == "")
// and displays it inside the Git panel's right detail pane.
func (s *AppState) GitCompareWithBranch(targetRef, baseRef string) {
	var args []string
	var title string
	if baseRef == "" {
		args = []string{"diff", "--stat", "-p", targetRef}
		title = fmt.Sprintf(i18n.L("与工作区比较 · %s", "Diff with Working Tree · %s"), targetRef)
	} else {
		args = []string{"diff", "--stat", "-p", baseRef + "..." + targetRef}
		title = fmt.Sprintf(i18n.L("分支比较 · %s ↔ %s", "Compare · %s ↔ %s"), baseRef, targetRef)
	}
	out, err := s.runGitRaw(args...)
	if err != nil {
		s.Toast("err", err.Error())
		return
	}
	if strings.TrimSpace(out) == "" {
		out = i18n.L("没有差异（两个目标内容完全一致）", "No differences found.")
	}
	if len(out) > 40000 {
		out = out[:40000] + "\n… (diff truncated)"
	}
	s.GitCompareTitle = title
	s.GitCompareDiff = out
	s.GitDetailOpen = true
	s.Toast("ok", title)
}

// GitCheckoutRevision checks out a specific commit hash (detached HEAD).
func (s *AppState) GitCheckoutRevision(hash string) {
	if _, err := s.runGitRaw("checkout", hash); err != nil {
		s.Toast("err", err.Error())
		return
	}
	s.RefreshGit()
	short := hash
	if len(short) > 7 {
		short = short[:7]
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已签出提交 %s (detached HEAD)", "Checked out revision %s"), short))
}

// GitToggleStarBranch toggles the favorite star flag on a local or remote branch.
func (s *AppState) GitToggleStarBranch(name string, isRemote bool) {
	if isRemote {
		for i := range s.GitRemote {
			if s.GitRemote[i].Name == name {
				s.GitRemote[i].Starred = !s.GitRemote[i].Starred
				return
			}
		}
		return
	}
	for i := range s.GitLocal {
		if s.GitLocal[i].Name == name {
			s.GitLocal[i].Starred = !s.GitLocal[i].Starred
			return
		}
	}
}

// GitJumpToHead selects the HEAD commit in the Git Log and clears restrictive filters if needed.
func (s *AppState) GitJumpToHead() {
	s.GitCompareDiff = ""
	s.GitCompareTitle = ""
	for _, cm := range s.GitCommits {
		for _, ref := range cm.Refs {
			if strings.Contains(ref, "HEAD") {
				s.GitSelHash = cm.Hash
				s.Toast("info", fmt.Sprintf(i18n.L("已定位到 HEAD (%s)", "Jumped to HEAD (%s)"), cm.ShortHash))
				return
			}
		}
	}
	if len(s.GitCommits) > 0 {
		s.GitSelHash = s.GitCommits[0].Hash
	}
}
