package gitx

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// FileStatus represents a changed file in git status.
type FileStatus struct {
	Path      string
	Status    string // "M", "A", "D", "R", "?"
	Staged    bool
	Untracked bool
	Added     int
	Removed   int
}

// Commit represents a parsed commit for the Git log graph (§4.14).
type Commit struct {
	Hash        string
	ShortHash   string
	Parents     []string
	Author      string
	Date        string
	Message     string
	Refs        []string
	IsAgent     bool
	Lane        int
	Files       []string
	RepoName    string
	RepoRelPath string
	RepoColor   string
}

// BranchInfo represents a local or remote git branch.
type BranchInfo struct {
	Name      string
	Remote    string
	Current   bool
	Upstream  string
	Ahead     int
	Behind    int
	Worktree  string
	Starred   bool
	Recent    bool
}

// StashEntry represents one git stash item (IDEA Git Stashes tree).
type StashEntry struct {
	Ref     string // e.g. "stash@{0}"
	Branch  string
	Message string
}

// BlameLine holds git blame metadata for a single source line.
type BlameLine struct {
	Line       int
	Hash       string
	Author     string
	RelDate    string
	AbsDate    string
	Summary    string
	IsAgent    bool
	Uncommitted bool
	ThreadID   string
}

// Client executes git CLI operations inside a working directory.
type Client struct {
	Dir string
}

func New(dir string) *Client { return &Client{Dir: dir} }

func (c *Client) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	configureCmd(cmd)
	cmd.Dir = c.Dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

// IsRepo reports whether c.Dir is inside a Git working tree (supports monorepo subdirs & worktrees).
func (c *Client) IsRepo(ctx context.Context) bool {
	out, err := c.run(ctx, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// DiscoverGitRepos finds all independent Git repository roots inside rootDir:
// - rootDir itself if rootDir/.git exists (or if rootDir is inside a parent git worktree with no child repos)
// - any immediate 1st-level (and 2nd-level if needed) subdirectories containing their own .git entry.
// This supports IntelliJ IDEA's multi-project / multi-repo parent directory workflow.
func DiscoverGitRepos(rootDir string) []string {
	if rootDir == "" {
		return nil
	}
	cleanRoot := filepath.Clean(rootDir)
	hasGitMarker := func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, ".git"))
		return err == nil
	}
	skipDir := func(name string) bool {
		if strings.HasPrefix(name, ".") {
			return true
		}
		switch strings.ToLower(name) {
		case "node_modules", "vendor", "target", "dist", "build", "out", "coverage", "__pycache__", "tmp", "logs":
			return true
		}
		return false
	}

	var repos []string
	seen := map[string]bool{}
	add := func(dir string) {
		c := filepath.Clean(dir)
		if !seen[c] {
			seen[c] = true
			repos = append(repos, c)
		}
	}

	if hasGitMarker(cleanRoot) {
		add(cleanRoot)
	}

	// Scan 1st-level subdirectories for independent Git repositories (e.g. workspace/crm-app, workspace/food-keeper)
	if entries, err := os.ReadDir(cleanRoot); err == nil {
		for _, de := range entries {
			if !de.IsDir() || skipDir(de.Name()) {
				continue
			}
			child := filepath.Join(cleanRoot, de.Name())
			if hasGitMarker(child) {
				add(child)
				continue
			}
			// If root itself is not a repo, also check 2nd level (e.g. group/service/.git)
			if len(repos) == 0 || !hasGitMarker(cleanRoot) {
				if subEntries, serr := os.ReadDir(child); serr == nil {
					for _, sde := range subEntries {
						if !sde.IsDir() || skipDir(sde.Name()) {
							continue
						}
						grand := filepath.Join(child, sde.Name())
						if hasGitMarker(grand) {
							add(grand)
						}
					}
				}
			}
		}
	}

	// Fallback: if no .git markers found directly, check if rootDir is a subdirectory inside an ancestor git repo
	if len(repos) == 0 {
		gc := New(cleanRoot)
		if gc.IsRepo(context.Background()) {
			add(cleanRoot)
		}
	}

	sort.Slice(repos, func(i, j int) bool {
		if repos[i] == cleanRoot {
			return true
		}
		if repos[j] == cleanRoot {
			return false
		}
		return strings.ToLower(repos[i]) < strings.ToLower(repos[j])
	})
	return repos
}

// Init initializes a new Git repository in c.Dir.
func (c *Client) Init(ctx context.Context) error {
	_, err := c.run(ctx, "init")
	return err
}

// CurrentBranch returns the active branch name (handles unborn HEAD on freshly initialized repos).
func (c *Client) CurrentBranch(ctx context.Context) (string, error) {
	if out, err := c.run(ctx, "symbolic-ref", "--short", "HEAD"); err == nil {
		if br := strings.TrimSpace(out); br != "" {
			return br, nil
		}
	}
	out, err := c.run(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Status parses git status --porcelain=v1 plus numstat counts.
func (c *Client) Status(ctx context.Context) ([]FileStatus, error) {
	out, err := c.run(ctx, "status", "--porcelain=v1")
	if err != nil {
		return nil, err
	}
	numMap := c.numstat(ctx)
	var files []FileStatus
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 4 {
			continue
		}
		x, y := line[0], line[1]
		path := strings.TrimSpace(line[3:])
		st := "M"
		staged := x != ' ' && x != '?'
		untracked := x == '?' || y == '?'
		switch {
		case untracked:
			st = "A"
		case x == 'A' || y == 'A':
			st = "A"
		case x == 'D' || y == 'D':
			st = "D"
		case x == 'R':
			st = "R"
		}
		ns := numMap[path]
		files = append(files, FileStatus{
			Path: path, Status: st, Staged: staged, Untracked: untracked, Added: ns[0], Removed: ns[1],
		})
	}
	return files, nil
}

func (c *Client) numstat(ctx context.Context) map[string][2]int {
	res := make(map[string][2]int)
	for _, args := range [][]string{{"diff", "--numstat"}, {"diff", "--cached", "--numstat"}} {
		out, err := c.run(ctx, args...)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			parts := strings.Split(line, "\t")
			if len(parts) < 3 {
				continue
			}
			a, _ := strconv.Atoi(parts[0])
			d, _ := strconv.Atoi(parts[1])
			cur := res[parts[2]]
			res[parts[2]] = [2]int{cur[0] + a, cur[1] + d}
		}
	}
	return res
}

// Stage stages paths.
func (c *Client) Stage(ctx context.Context, paths ...string) error {
	args := append([]string{"add", "--"}, paths...)
	_, err := c.run(ctx, args...)
	return err
}

// Unstage removes paths from the index.
func (c *Client) Unstage(ctx context.Context, paths ...string) error {
	args := append([]string{"restore", "--staged", "--"}, paths...)
	_, err := c.run(ctx, args...)
	return err
}

// Commit creates a commit with msg.
func (c *Client) Commit(ctx context.Context, msg string) (string, error) {
	return c.run(ctx, "commit", "-m", msg)
}

// SmartCheckout implements F-BR-05: stash -> switch -> pop.
func (c *Client) SmartCheckout(ctx context.Context, branch string) (string, error) {
	if _, err := c.run(ctx, "stash", "push", "-u", "-m", "omni-smart-checkout"); err != nil {
		return "", err
	}
	if _, err := c.run(ctx, "switch", branch); err != nil {
		return "", err
	}
	if _, err := c.run(ctx, "stash", "pop"); err != nil {
		return "已签出 '" + branch + "'，但恢复储藏时存在冲突，请处理冲突", err
	}
	return "已储藏改动 → 签出 '" + branch + "' → 已恢复改动，无冲突", nil
}

// AddWorktree creates a new git worktree for branch at targetDir.
func (c *Client) AddWorktree(ctx context.Context, targetDir, branch string, createBranch bool) error {
	args := []string{"worktree", "add"}
	if createBranch {
		args = append(args, "-b", branch, targetDir)
	} else {
		args = append(args, targetDir, branch)
	}
	_, err := c.run(ctx, args...)
	return err
}

// Log returns recent commits in topological order with lane assignment.
func (c *Client) Log(ctx context.Context, limit int) ([]Commit, error) {
	return c.LogForRef(ctx, "", limit)
}

// LogForRef returns commits reachable from ref (or --all when ref == "").
func (c *Client) LogForRef(ctx context.Context, ref string, limit int) ([]Commit, error) {
	if limit <= 0 {
		limit = 50
	}
	args := []string{"log", fmt.Sprintf("-n%d", limit), "--topo-order", "--format=%H%x00%h%x00%P%x00%an%x00%ar%x00%s%x00%D"}
	if ref == "" {
		args = append(args, "--all")
	} else {
		args = append(args, ref)
	}
	out, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var commits []Commit
	lanes := []string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x00")
		if len(parts) < 7 {
			continue
		}
		hash, short, parentsRaw, author, date, msg, refsRaw := parts[0], parts[1], parts[2], parts[3], parts[4], parts[5], parts[6]
		var parents []string
		if parentsRaw != "" {
			parents = strings.Fields(parentsRaw)
		}
		lane := 0
		found := false
		for i, h := range lanes {
			if h == hash {
				lane = i
				found = true
				if len(parents) > 0 {
					lanes[i] = parents[0]
				} else {
					lanes[i] = ""
				}
				break
			}
		}
		if !found {
			lane = len(lanes)
			if len(parents) > 0 {
				lanes = append(lanes, parents[0])
			} else {
				lanes = append(lanes, "")
			}
		}
		var refs []string
		if refsRaw != "" {
			for _, r := range strings.Split(refsRaw, ",") {
				if r = strings.TrimSpace(r); r != "" {
					refs = append(refs, r)
				}
			}
		}
		commits = append(commits, Commit{
			Hash:      hash,
			ShortHash: short,
			Parents:   parents,
			Author:    author,
			Date:      date,
			Message:   msg,
			Refs:      refs,
			IsAgent:   strings.Contains(strings.ToLower(author), "omni") || strings.Contains(strings.ToLower(msg), "agent"),
			Lane:      lane % 4,
		})
	}
	return commits, nil
}

// CommitFiles returns the changed files for a commit hash.
func (c *Client) CommitFiles(ctx context.Context, hash string) []string {
	out, err := c.run(ctx, "diff-tree", "--no-commit-id", "--name-only", "-r", hash)
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if f := strings.TrimSpace(line); f != "" {
			files = append(files, f)
		}
	}
	return files
}

// Branches returns real local and remote branches with HEAD & ahead/behind tracking info.
func (c *Client) Branches(ctx context.Context) (local []BranchInfo, remote []BranchInfo, err error) {
	wtByBranch := map[string]string{}
	if wtOut, werr := c.run(ctx, "worktree", "list", "--porcelain"); werr == nil {
		var curPath string
		for _, line := range strings.Split(wtOut, "\n") {
			if strings.HasPrefix(line, "worktree ") {
				curPath = strings.TrimPrefix(line, "worktree ")
			} else if strings.HasPrefix(line, "branch refs/heads/") {
				br := strings.TrimPrefix(line, "branch refs/heads/")
				if curPath != "" && filepath.Clean(curPath) != filepath.Clean(c.Dir) {
					wtByBranch[br] = filepath.Base(curPath)
				}
			}
		}
	}

	out, err := c.run(ctx, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)%00%(refname:short)%00%(HEAD)%00%(upstream:short)%00%(upstream:track)",
		"refs/heads", "refs/remotes")
	if err != nil {
		return nil, nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x00")
		if len(parts) < 5 {
			continue
		}
		full, short, head, up, track := parts[0], parts[1], strings.TrimSpace(parts[2]), parts[3], parts[4]
		if strings.HasSuffix(short, "/HEAD") {
			continue
		}
		ahead, behind := parseTrack(track)
		bi := BranchInfo{
			Name:     short,
			Current:  head == "*",
			Upstream: up,
			Ahead:    ahead,
			Behind:   behind,
			Worktree: wtByBranch[short],
		}
		if strings.HasPrefix(full, "refs/heads/") {
			local = append(local, bi)
		} else if strings.HasPrefix(full, "refs/remotes/") {
			if slash := strings.IndexByte(short, '/'); slash > 0 {
				bi.Remote = short[:slash]
			}
			remote = append(remote, bi)
		}
	}
	SortLocalBranches(local)
	sort.Slice(remote, func(i, j int) bool {
		return strings.ToLower(remote[i].Name) < strings.ToLower(remote[j].Name)
	})
	return local, remote, nil
}

// SortLocalBranches orders local branches so the current HEAD branch is ALWAYS first,
// followed by all other local branches in case-insensitive alphabetical order.
func SortLocalBranches(local []BranchInfo) {
	sort.SliceStable(local, func(i, j int) bool {
		if local[i].Current != local[j].Current {
			return local[i].Current
		}
		return strings.ToLower(local[i].Name) < strings.ToLower(local[j].Name)
	})
}

func parseTrack(track string) (ahead, behind int) {
	track = strings.Trim(track, "[]")
	for _, part := range strings.Split(track, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "ahead ") {
			ahead, _ = strconv.Atoi(strings.TrimPrefix(part, "ahead "))
		} else if strings.HasPrefix(part, "behind ") {
			behind, _ = strconv.Atoi(strings.TrimPrefix(part, "behind "))
		}
	}
	return
}

// Tags returns tags sorted by newest first.
func (c *Client) Tags(ctx context.Context) ([]string, error) {
	out, err := c.run(ctx, "tag", "--sort=-creatordate")
	if err != nil {
		return nil, err
	}
	var tags []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			tags = append(tags, t)
		}
	}
	return tags, nil
}

// Stashes returns git stash list entries.
func (c *Client) Stashes(ctx context.Context) ([]StashEntry, error) {
	out, err := c.run(ctx, "stash", "list", "--format=%gd%x00%gs")
	if err != nil {
		return nil, err
	}
	var list []StashEntry
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x00", 2)
		if len(parts) < 2 {
			continue
		}
		list = append(list, StashEntry{Ref: parts[0], Message: parts[1]})
	}
	return list, nil
}

func (c *Client) Checkout(ctx context.Context, branch string) error {
	_, err := c.run(ctx, "switch", branch)
	if err != nil {
		_, err = c.run(ctx, "checkout", branch)
	}
	return err
}

func (c *Client) CheckoutRemote(ctx context.Context, remoteBranch string) error {
	local := remoteBranch
	if idx := strings.IndexByte(remoteBranch, '/'); idx >= 0 {
		local = remoteBranch[idx+1:]
	}
	_, err := c.run(ctx, "switch", "-c", local, "--track", remoteBranch)
	return err
}

func (c *Client) CreateBranch(ctx context.Context, name, startPoint string, checkout bool) error {
	if checkout {
		args := []string{"switch", "-c", name}
		if startPoint != "" {
			args = append(args, startPoint)
		}
		_, err := c.run(ctx, args...)
		return err
	}
	args := []string{"branch", name}
	if startPoint != "" {
		args = append(args, startPoint)
	}
	_, err := c.run(ctx, args...)
	return err
}

func (c *Client) RenameBranch(ctx context.Context, oldName, newName string) error {
	_, err := c.run(ctx, "branch", "-m", oldName, newName)
	return err
}

func (c *Client) DeleteBranch(ctx context.Context, name string, force bool) error {
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := c.run(ctx, "branch", flag, name)
	return err
}

func (c *Client) Merge(ctx context.Context, branch string) (string, error) {
	return c.run(ctx, "merge", "--no-edit", branch)
}

func (c *Client) Rebase(ctx context.Context, onto string) (string, error) {
	return c.run(ctx, "rebase", onto)
}

func (c *Client) Fetch(ctx context.Context) (string, error) {
	return c.run(ctx, "fetch", "--all", "--prune")
}

func (c *Client) Pull(ctx context.Context, rebase bool) (string, error) {
	if rebase {
		return c.run(ctx, "pull", "--rebase")
	}
	return c.run(ctx, "pull")
}

func (c *Client) Push(ctx context.Context) (string, error) {
	return c.PushWithOptions(ctx, false)
}

// PushWithOptions pushes the current branch (setting upstream automatically if needed).
func (c *Client) PushWithOptions(ctx context.Context, forceWithLease bool) (string, error) {
	args := []string{"push"}
	if forceWithLease {
		args = append(args, "--force-with-lease")
	}
	out, err := c.run(ctx, args...)
	if err != nil && strings.Contains(err.Error(), "no upstream") {
		if br, berr := c.CurrentBranch(ctx); berr == nil && br != "" {
			uArgs := []string{"push", "-u", "origin", br}
			if forceWithLease {
				uArgs = append(uArgs, "--force-with-lease")
			}
			return c.run(ctx, uArgs...)
		}
	}
	return out, err
}

// OutgoingCommits returns commits ahead of upstream (for the IDEA Push dialog) and the upstream ref name.
func (c *Client) OutgoingCommits(ctx context.Context) ([]Commit, string) {
	upstream := ""
	if u, err := c.run(ctx, "rev-parse", "--abbrev-ref", "@{u}"); err == nil {
		upstream = strings.TrimSpace(u)
	}
	rangeArg := "@{u}..HEAD"
	if upstream == "" {
		if br, err := c.CurrentBranch(ctx); err == nil && br != "" {
			upstream = "origin/" + br + " (new)"
		} else {
			upstream = "origin"
		}
		rangeArg = "HEAD"
	}
	out, err := c.run(ctx, "log", "-n30", "--format=%H%x00%h%x00%an%x00%ar%x00%s", rangeArg)
	if err != nil {
		return nil, upstream
	}
	var commits []Commit
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x00")
		if len(parts) < 5 {
			continue
		}
		commits = append(commits, Commit{
			Hash: parts[0], ShortHash: parts[1], Author: parts[2], Date: parts[3], Message: parts[4],
		})
	}
	return commits, upstream
}

func (c *Client) StashPush(ctx context.Context, msg string) (string, error) {
	args := []string{"stash", "push", "-u"}
	if strings.TrimSpace(msg) != "" {
		args = append(args, "-m", msg)
	}
	return c.run(ctx, args...)
}

func (c *Client) StashApply(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return c.run(ctx, "stash", "apply")
	}
	return c.run(ctx, "stash", "apply", ref)
}

func (c *Client) StashPop(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return c.run(ctx, "stash", "pop")
	}
	return c.run(ctx, "stash", "pop", ref)
}

func (c *Client) StashDrop(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return c.run(ctx, "stash", "drop")
	}
	return c.run(ctx, "stash", "drop", ref)
}

func (c *Client) CherryPick(ctx context.Context, hash string) (string, error) {
	return c.run(ctx, "cherry-pick", hash)
}

func (c *Client) Revert(ctx context.Context, hash string) (string, error) {
	return c.run(ctx, "revert", "--no-edit", hash)
}

func (c *Client) Reset(ctx context.Context, hash, mode string) (string, error) {
	flag := "--mixed"
	switch mode {
	case "soft":
		flag = "--soft"
	case "hard":
		flag = "--hard"
	}
	return c.run(ctx, "reset", flag, hash)
}

// FileDiffPair returns HEAD content and working-tree content for relPath.
func (c *Client) FileDiffPair(ctx context.Context, relPath string) (oldText, newText string) {
	if out, err := c.run(ctx, "show", "HEAD:"+relPath); err == nil {
		oldText = out
	}
	if data, err := os.ReadFile(filepath.Join(c.Dir, relPath)); err == nil {
		newText = string(data)
	}
	return oldText, newText
}

// WorktreePool manages reusable git worktree directories (F-WS-16, §4.8).
type WorktreePool struct {
	BaseDir string
	Max     int
}

func NewWorktreePool(baseDir string, max int) *WorktreePool {
	if max <= 0 {
		max = 8
	}
	return &WorktreePool{BaseDir: baseDir, Max: max}
}

// TargetPath computes <BaseDir>/omni-wt-<slug>.
func (p *WorktreePool) TargetPath(slug string) string {
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, slug)
	return filepath.Join(p.BaseDir, "omni-wt-"+safe)
}
