package tools

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"omni/internal/agent"
	"omni/internal/gitx"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// GitView renders Tool Window 3 in full JetBrains IDEA Git Log & Branches style:
// Toolbar + Collapsible Branches/Tags/Stashes Tree | Commit Graph Table | Commit Detail & Changed Files.
func GitView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	curBranch := currentLocalBranch(s)
	sub := i18n.L("日志", "Log")
	if curBranch != "" {
		sub = curBranch
	}

	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		ToolHeader(c, p, s, comp, dock.ToolGit, "git-branch", "Git", sub, func() {
			if widgets.IconBtn(c, p, "panel-left", i18n.L("显示/隐藏分支树", "Toggle Branches Tree"), 24, p.Tx2, s.GitTreeOpen).Clicked() {
				s.GitTreeOpen = !s.GitTreeOpen
			}
			if widgets.IconBtn(c, p, "panel-right", i18n.L("显示/隐藏提交详情", "Toggle Commit Details"), 24, p.Tx2, s.GitDetailOpen).Clicked() {
				s.GitDetailOpen = !s.GitDetailOpen
			}
			if widgets.IconBtn(c, p, "refresh-cw", i18n.L("拉取远程引用 (Fetch)", "Fetch All Remotes"), 24, p.Tx2, false).Clicked() {
				s.GitFetch()
			}
			if widgets.IconBtn(c, p, "arrow-down-to-line", i18n.L("更新项目 (Pull ⌘T)", "Update Project (⌘T)"), 24, p.Tx2, false).Clicked() {
				s.GitUpdateRebase = fmt.Sprint(s.Settings.Get("git.update")) == "rebase"
				s.Modal = state.ModalGitUpdate
			}
			if widgets.IconBtn(c, p, "arrow-up-from-line", i18n.L("推送 (Push ⌘⇧K)", "Push (⌘⇧K)"), 24, p.Tx2, false).Clicked() {
				s.OpenGitPushDialog()
			}
			if widgets.IconBtn(c, p, "archive", i18n.L("储藏改动 (Stash)", "Stash Changes"), 24, p.Tx2, false).Clicked() {
				s.StashDraftMsg = ""
				s.Modal = state.ModalStash
			}
			if len(s.GitStashes) > 0 {
				if widgets.IconBtn(c, p, "archive-restore", i18n.L("恢复最近储藏 (Unstash)", "Pop Latest Stash"), 24, p.Tx2, false).Clicked() {
					s.GitStashPop(s.GitStashes[0].Ref)
				}
			}
			if widgets.IconBtn(c, p, "git-branch-plus", i18n.L("新建分支", "New Branch"), 24, p.Tx2, false).Clicked() {
				s.NewBranchName = ""
				s.NewBranchBase = curBranch
				s.NewBranchCheckout = true
				s.NewBranchWorktree = false
				s.Modal = state.ModalNewBranch
			}
		})

		// Empty state when no Git repo is detected
		if len(s.GitLocal) == 0 && len(s.GitCommits) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
				widgets.Icon(c, "git-branch", 30, p.Tx3)
				if pr := s.ActiveProject(); pr != nil {
					ui.Text(c, i18n.L("当前项目尚未初始化 Git 仓库", "Git Not Initialized for This Project")).FontSize(14).FontWeight(600).TextColor(p.Tx)
					ui.Text(c, fmt.Sprintf(i18n.L("在 %s 中创建 Git 仓库以启用分支管理、提交图谱、合并与变基功能", "Create a Git repository in %s to enable branches, commit graph, merge, and rebase"), pr.Name)).FontSize(12).TextColor(p.Tx3)
					ui.Row(c).Gap(8).Children(func() {
						if widgets.Btn(c, p, widgets.BtnPrimary, 28, "git-branch-plus", i18n.L("创建 Git 仓库 (git init)", "Create Git Repository"), "").Clicked() {
							s.GitInit()
						}
						if widgets.Btn(c, p, widgets.BtnDefault, 28, "download", i18n.L("从 VCS 克隆…", "Get from VCS…"), "").Clicked() {
							s.OpenProjTab = "git"
							s.CloneError = ""
							s.Modal = state.ModalOpenProject
						}
					})
				} else {
					ui.Text(c, i18n.L("尚未打开项目", "No Project Open")).FontSize(14).FontWeight(600).TextColor(p.Tx)
					ui.Text(c, i18n.L("打开本地目录或从 Git 克隆仓库以管理分支、变基、合并、储藏与提交图谱", "Open a local directory or clone from Git to manage branches, merge/rebase, stash, and commit graph")).FontSize(12).TextColor(p.Tx3)
					ui.Row(c).Gap(8).Children(func() {
						if widgets.Btn(c, p, widgets.BtnPrimary, 28, "folder-open", i18n.L("打开…", "Open…"), "").Clicked() {
							s.ChooseAndOpenLocalProject()
						}
						if widgets.Btn(c, p, widgets.BtnDefault, 28, "git-branch", i18n.L("从 VCS 获取…", "Get from VCS…"), "").Clicked() {
							s.OpenProjTab = "git"
							s.CloneError = ""
							s.Modal = state.ModalOpenProject
						}
					})
				}
			})
			return
		}

		// Main 3-Pane Resizable Layout: Left (Branches) <-> Center (Commit Graph) <-> Right (Commit Detail)
		if s.GitBranchesW <= 0 {
			s.GitBranchesW = 210
		}
		if s.GitLogPct <= 0 {
			s.GitLogPct = 60
		}
		if s.GitDetailVPct <= 0 {
			s.GitDetailVPct = 58
		}

		stacked := comp.IDEW <= 460
		if stacked {
			if s.GitTreeOpen {
				branchH := float32(130)
				ui.SplitVertical(c, &branchH, func() {
					ui.Box(c).Fill().BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Children(func() {
						renderIDEABranchesTree(c, p, s)
					})
				}, func() {
					renderIDEAGitLogAndDetail(c, p, s, comp)
				}).Grow(1).FillWidth()
			} else {
				renderIDEAGitLogAndDetail(c, p, s, comp)
			}
		} else {
			// IntelliJ IDEA Git Log Layout: Left 32px Vertical Quick Strip | Branches Tree <-> Log <-> Detail
			ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
				renderIDEAGitLeftStrip(c, p, s, curBranch)
				if s.GitTreeOpen {
					spLeft := ui.Split(c, &s.GitBranchesW, func() {
						ui.Box(c).Fill().Background(p.BgSide).Children(func() {
							renderIDEABranchesTree(c, p, s)
						})
					}, func() {
						renderIDEAGitLogAndDetail(c, p, s, comp)
					}).Grow(1).FillHeight()
					if spLeft.Changed() {
						if s.GitBranchesW < 120 {
							s.GitBranchesW = 120
						}
						if s.GitBranchesW > 460 {
							s.GitBranchesW = 460
						}
					}
				} else {
					ui.Box(c).Grow(1).FillHeight().Children(func() {
						renderIDEAGitLogAndDetail(c, p, s, comp)
					})
				}
			})
		}
	})
}

// renderIDEAGitLeftStrip renders the classic 32px IntelliJ IDEA Git Log left vertical quick-action strip.
func renderIDEAGitLeftStrip(c *ui.Context, p theme.Palette, s *state.AppState, curBranch string) {
	ui.Column(c).Width(32).FillHeight().Padding(6, 0).Gap(4).Background(p.BgSide).
		BorderWidth(0, 1, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
		if widgets.IconBtn(c, p, "plus", i18n.L("新建分支", "New Branch"), 24, p.Tx2, false).Clicked() {
			s.NewBranchName = ""
			s.NewBranchBase = curBranch
			s.NewBranchCheckout = true
			s.NewBranchWorktree = false
			s.Modal = state.ModalNewBranch
		}
		if widgets.IconBtn(c, p, "arrow-down-to-line", i18n.L("更新项目 (Pull ⌘T)", "Update Project (⌘T)"), 24, p.Tx2, false).Clicked() {
			s.GitUpdateRebase = fmt.Sprint(s.Settings.Get("git.update")) == "rebase"
			s.Modal = state.ModalGitUpdate
		}
		if widgets.IconBtn(c, p, "git-compare", i18n.L("打开变更与提交 (⌘K)", "Commit / Changes (⌘K)"), 24, p.Tx2, false).Clicked() {
			s.Layout.Activate(dock.ToolChanges, false)
		}
		if widgets.IconBtn(c, p, "arrow-up-from-line", i18n.L("推送 (Push ⌘⇧K)", "Push (⌘⇧K)"), 24, p.Tx2, false).Clicked() {
			s.OpenGitPushDialog()
		}
		ui.Box(c).Size(16, 1).Background(p.Line2).Margin(2, 0)
		if widgets.IconBtn(c, p, "chevrons-down-up", i18n.L("折叠 / 展开全部分支分组", "Collapse / Expand Branch Groups"), 24, p.Tx2, false).Clicked() {
			anyExpanded := !s.BranchCollapsed["tree_local"] || !s.BranchCollapsed["tree_remote"]
			if anyExpanded {
				s.BranchCollapsed["tree_remote"] = true
				for _, br := range s.GitLocal {
					if idx := strings.IndexByte(br.Name, '/'); idx > 0 {
						s.BranchCollapsed["grp_false_"+br.Name[:idx]] = true
					}
				}
				for _, br := range s.GitRemote {
					if idx := strings.IndexByte(br.Name, '/'); idx > 0 {
						s.BranchCollapsed["grp_true_"+br.Name[:idx]] = true
					}
				}
			} else {
				s.BranchCollapsed = map[string]bool{}
			}
		}
		starCol := p.Tx2
		if s.GitOnlyStarred {
			starCol = p.Yellow
		}
		if widgets.IconBtn(c, p, "star", i18n.L("仅显示收藏分支", "Show Only Favorite Branches"), 24, starCol, s.GitOnlyStarred).Clicked() {
			s.GitOnlyStarred = !s.GitOnlyStarred
		}
		if widgets.IconBtn(c, p, "locate-fixed", i18n.L("定位到 HEAD 提交", "Jump to HEAD Commit"), 24, p.Tx2, false).Clicked() {
			s.GitJumpToHead()
		}
	})
}

func renderIDEABranchesTree(c *ui.Context, p theme.Palette, s *state.AppState) {
	curBranch := currentLocalBranch(s)
	ui.Column(c).Fill().Background(p.BgSide).Children(func() {
		// Mini tree toolbar (Group by '/', Refresh, Branches Popup)
		ui.Row(c).Height(30).FillWidth().Padding(0, 8).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, i18n.L("分支", "Branches")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
			if widgets.IconBtn(c, p, "folder-tree", i18n.L("按 / 前缀分组", "Group by '/' Prefix"), 20, p.Tx2, s.BranchGroupByPrefix).Clicked() {
				s.BranchGroupByPrefix = !s.BranchGroupByPrefix
			}
			if widgets.IconBtn(c, p, "sliders-horizontal", i18n.L("打开分支操作弹窗 (⌃V)", "Open Branches Popup (⌃V)"), 20, p.Tx2, false).Clicked() {
				s.Modal = state.ModalBranchPopup
			}
		})

		ui.Scroll(c).Grow(1).FillWidth().Padding(6).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				// Multi-Repo Selector Section (IDEA Git Log Repositories filter)
				if pr := s.ActiveProject(); pr != nil && len(pr.GitRepos) > 1 {
					ui.Text(c, fmt.Sprintf(i18n.L("仓库 (%d)", "Repositories (%d)"), len(pr.GitRepos))).FontSize(10.5).FontWeight(600).TextColor(p.Tx3).Padding(2, 6)
					allRow := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6).Radius(5).
						AlignItems(ui.Center).Justify(ui.Start).Gap(6).Cursor(ui.CursorPointer).Label("全部仓库")
					if s.GitRepoFilter == "" {
						allRow.Background(p.AccentSoft)
					} else if allRow.Hovered() {
						allRow.Background(p.BgHover)
					}
					allRow.Children(func() {
						widgets.Icon(c, "layers", 12, p.Tx2)
						ui.Text(c, i18n.L("全部仓库", "All Repositories")).FontSize(12).TextColor(p.Tx).SingleLine().Grow(1)
					})
					if allRow.Clicked() {
						s.GitRepoFilter = ""
					}
					for _, rp := range pr.GitRepos {
						repo := rp
						selRepo := s.GitRepoFilter == repo.RelPath
						rBtn := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6).Radius(5).
							AlignItems(ui.Center).Justify(ui.Start).Gap(6).Cursor(ui.CursorPointer).Label("仓库 " + repo.Name)
						if selRepo {
							rBtn.Background(p.AccentSoft)
						} else if rBtn.Hovered() {
							rBtn.Background(p.BgHover)
						}
						rBtn.Children(func() {
							ui.Box(c).Size(9, 9).Radius(2.5).Background(ui.Hex(repo.Color)).Shrink(0)
							ui.Text(c, repo.Name).FontSize(12).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							if repo.Branch != "" {
								ui.Text(c, repo.Branch).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine().Shrink(0)
							}
						})
						if rBtn.Clicked() {
							s.GitRepoFilter = repo.RelPath
							s.SelectGitRepo(repo.RelPath)
						}
					}
					widgets.HSep(c, p)
				}

				// HEAD (Current) quick filter node
				headRow := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6).Radius(5).
					AlignItems(ui.Center).Justify(ui.Start).Gap(6).Cursor(ui.CursorPointer).Label("HEAD")
				if s.GitBranchFilter == "HEAD" {
					headRow.Background(p.AccentSoft)
				} else if headRow.Hovered() {
					headRow.Background(p.BgHover)
				}
				headRow.Children(func() {
					widgets.Icon(c, "git-commit-horizontal", 12.5, p.Accent)
					ui.Text(c, "HEAD").Font("monospace").FontSize(11.5).FontWeight(600).TextColor(p.Accent)
					if curBranch != "" {
						ui.Text(c, "("+curBranch+")").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
					}
				})
				if headRow.Clicked() {
					if s.GitBranchFilter == "HEAD" {
						s.GitBranchFilter = ""
					} else {
						s.GitBranchFilter = "HEAD"
					}
					s.RefreshGitAsync(true)
				}

				// Local Branches (with optional '/' prefix grouping)
				sectionToggle := func(key, title string, cnt int) bool {
					collapsed := s.BranchCollapsed[key]
					hdr := ui.ButtonBase(c).Height(22).FillWidth().Padding(0, 4).Radius(4).
						AlignItems(ui.Center).Justify(ui.Start).Gap(4).Cursor(ui.CursorPointer).Label(title)
					if hdr.Hovered() {
						hdr.Background(p.BgHover)
					}
					hdr.Children(func() {
						ch := "chevron-down"
						if collapsed {
							ch = "chevron-right"
						}
						widgets.Icon(c, ch, 11, p.Tx3)
						ui.Text(c, fmt.Sprintf("%s (%d)", title, cnt)).FontSize(11).FontWeight(600).TextColor(p.Tx3).Grow(1)
					})
					if hdr.Clicked() {
						s.BranchCollapsed[key] = !collapsed
					}
					return !collapsed
				}

				if sectionToggle("tree_local", i18n.L("本地", "Local"), len(s.GitLocal)) {
					renderBranchItems(c, p, s, s.GitLocal, false, curBranch)
				}

				// Remote Branches
				if len(s.GitRemote) > 0 && sectionToggle("tree_remote", i18n.L("远程", "Remote"), len(s.GitRemote)) {
					renderBranchItems(c, p, s, s.GitRemote, true, curBranch)
				}

				// Tags
				if len(s.GitTags) > 0 && sectionToggle("tree_tags", i18n.L("标签", "Tags"), len(s.GitTags)) {
					for _, tg := range s.GitTags {
						tag := tg
						row := ui.ButtonBase(c).Height(22).FillWidth().Padding(0, 6, 0, 14).Radius(5).
							AlignItems(ui.Center).Justify(ui.Start).Gap(6).Cursor(ui.CursorPointer).Label(tag)
						if s.GitBranchFilter == tag {
							row.Background(p.AccentSoft)
						} else if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							widgets.Icon(c, "tag", 11.5, p.Yellow)
							ui.Text(c, tag).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…")
						})
						if row.Clicked() {
							s.GitBranchFilter = tag
							s.RefreshGitAsync(true)
						}
					}
				}

				// Stashes
				if len(s.GitStashes) > 0 && sectionToggle("tree_stash", i18n.L("储藏", "Stashes"), len(s.GitStashes)) {
					for _, st := range s.GitStashes {
						item := st
						row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6, 0, 14).Radius(5).
							AlignItems(ui.Center).Justify(ui.Start).Gap(6).Cursor(ui.CursorPointer).Label(item.Ref)
						if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							widgets.Icon(c, "archive", 11.5, p.Tx3)
							ui.Text(c, item.Message).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
						})
						openStashMenu := func() {
							s.OpenContextMenu(item.Ref+" · "+item.Message, []state.ContextMenuItem{
								{Icon: "archive-restore", Label: i18n.L("恢复并删除 (Pop)", "Pop Stash"), Accent: true, OnClick: func() { s.GitStashPop(item.Ref) }},
								{Icon: "check", Label: i18n.L("应用但保留 (Apply)", "Apply Stash"), OnClick: func() { s.GitStashApply(item.Ref) }},
								{Sep: true},
								{Icon: "trash-2", Label: i18n.L("丢弃储藏 (Drop)", "Drop Stash"), Danger: true, OnClick: func() { s.GitStashDrop(item.Ref) }},
							})
						}
						if row.Clicked() || row.RightClicked() {
							openStashMenu()
						}
					}
				}
			})
		})
	})
}

func renderBranchItems(c *ui.Context, p theme.Palette, s *state.AppState, list []gitx.BranchInfo, isRemote bool, curBranch string) {
	var sorted []gitx.BranchInfo
	for _, b := range list {
		if s.GitOnlyStarred && !b.Starred && !b.Current {
			continue
		}
		sorted = append(sorted, b)
	}
	if !isRemote {
		gitx.SortLocalBranches(sorted)
	} else {
		sort.Slice(sorted, func(i, j int) bool {
			if sorted[i].Starred != sorted[j].Starred {
				return sorted[i].Starred
			}
			return strings.ToLower(sorted[i].Name) < strings.ToLower(sorted[j].Name)
		})
	}

	if !s.BranchGroupByPrefix {
		for _, br := range sorted {
			renderSingleBranchRow(c, p, s, br, isRemote, curBranch, 12, br.Name)
		}
		return
	}
	// Always render current HEAD local branch strictly FIRST (even if it has a '/' prefix like feat/xxx).
	var ungrouped []gitx.BranchInfo
	groups := map[string][]gitx.BranchInfo{}
	for _, br := range sorted {
		if !isRemote && br.Current {
			renderSingleBranchRow(c, p, s, br, isRemote, curBranch, 12, br.Name)
			continue
		}
		if idx := strings.IndexByte(br.Name, '/'); idx > 0 {
			prefix := br.Name[:idx]
			groups[prefix] = append(groups[prefix], br)
		} else {
			ungrouped = append(ungrouped, br)
		}
	}
	for _, br := range ungrouped {
		renderSingleBranchRow(c, p, s, br, isRemote, curBranch, 12, br.Name)
	}
	prefixes := make([]string, 0, len(groups))
	for k := range groups {
		prefixes = append(prefixes, k)
	}
	sort.Slice(prefixes, func(i, j int) bool { return strings.ToLower(prefixes[i]) < strings.ToLower(prefixes[j]) })
	for _, pref := range prefixes {
		pfx := pref
		gKey := fmt.Sprintf("grp_%v_%s", isRemote, pfx)
		collapsed := s.BranchCollapsed[gKey]
		grow := ui.ButtonBase(c).Height(23).FillWidth().Padding(0, 6, 0, 12).Radius(5).
			AlignItems(ui.Center).Justify(ui.Start).Gap(5).Cursor(ui.CursorPointer).Label(pfx + "/")
		if grow.Hovered() {
			grow.Background(p.BgHover)
		}
		grow.Children(func() {
			ch := "chevron-down"
			if collapsed {
				ch = "chevron-right"
			}
			widgets.Icon(c, ch, 10.5, p.Tx3)
			widgets.Icon(c, "folder", 12.5, p.FolderIcon)
			ui.Text(c, pfx).FontSize(11.5).TextColor(p.Tx2).SingleLine().Grow(1)
			ui.Text(c, fmt.Sprint(len(groups[pfx]))).FontSize(10.5).TextColor(p.Tx3)
		})
		if grow.Clicked() {
			s.BranchCollapsed[gKey] = !collapsed
		}
		if !collapsed {
			for _, br := range groups[pfx] {
				short := strings.TrimPrefix(br.Name, pfx+"/")
				renderSingleBranchRow(c, p, s, br, isRemote, curBranch, 24, short)
			}
		}
	}
}

func renderSingleBranchRow(c *ui.Context, p theme.Palette, s *state.AppState, b gitx.BranchInfo, isRemote bool, curBranch string, padL float32, displayName string) {
	selected := s.GitBranchFilter == b.Name
	row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6, 0, padL).Radius(5).
		AlignItems(ui.Center).Justify(ui.Start).Gap(5).Cursor(ui.CursorPointer).Label(b.Name)
	if selected || b.Current {
		row.Background(p.AccentSoft)
	} else if row.Hovered() {
		row.Background(p.BgHover)
	}
	fg := p.Tx2
	if b.Current {
		fg = p.Accent
	} else if isRemote {
		fg = p.Tx3
	}
	ic := "git-branch"
	if isRemote {
		ic = "cloud"
	}
	row.Children(func() {
		if b.Starred {
			widgets.Icon(c, "star", 11, p.Yellow)
		} else {
			widgets.Icon(c, ic, 12, fg)
		}
		ui.Text(c, displayName).FontSize(12).TextColor(fg).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		if b.Current {
			widgets.Tag(c, p, "HEAD", p.Accent, p.AccentLine, p.AccentWeak)
		} else if b.Worktree != "" {
			widgets.Icon(c, "git-fork", 11, p.Tx3)
		}
		if b.Ahead > 0 {
			ui.Text(c, fmt.Sprintf("↑%d", b.Ahead)).Font("monospace").FontSize(10).TextColor(p.Green).SingleLine()
		}
		if b.Behind > 0 {
			ui.Text(c, fmt.Sprintf("↓%d", b.Behind)).Font("monospace").FontSize(10).TextColor(p.Accent).SingleLine()
		}
	})
	if row.Clicked() {
		if s.GitBranchFilter == b.Name {
			s.GitBranchFilter = ""
		} else {
			s.GitBranchFilter = b.Name
		}
		s.RefreshGitAsync(true)
	}
	if row.RightClicked() {
		openIDEABranchContextMenu(s, b, isRemote, curBranch)
	}
}

func openIDEABranchContextMenu(s *state.AppState, b gitx.BranchInfo, isRemote bool, curBranch string) {
	var items []state.ContextMenuItem
	cur := curBranch
	if cur == "" {
		cur = "HEAD"
	}
	starLbl := i18n.L("收藏分支 (Star)", "Add to Favorites")
	if b.Starred {
		starLbl = i18n.L("取消收藏", "Remove from Favorites")
	}
	if isRemote {
		items = []state.ContextMenuItem{
			{Icon: "git-branch", Label: i18n.L("签出 (Checkout)", "Checkout"), Accent: true, OnClick: func() {
				s.GitCheckoutBranch(b.Name, true)
			}},
			{Icon: "git-branch-plus", Label: fmt.Sprintf(i18n.L("基于 '%s' 新建分支…", "New Branch from '%s'…"), b.Name), OnClick: func() {
				s.NewBranchName = ""
				s.NewBranchBase = b.Name
				s.NewBranchCheckout = true
				s.Modal = state.ModalNewBranch
			}},
			{Icon: "git-pull-request", Label: fmt.Sprintf(i18n.L("签出并变基到 '%s'", "Checkout and Rebase onto '%s'"), cur), OnClick: func() {
				s.GitCheckoutAndRebase(b.Name, true, cur)
			}},
			{Sep: true},
			{Icon: "git-compare", Label: fmt.Sprintf(i18n.L("与 '%s' 比较", "Compare with '%s'"), cur), OnClick: func() {
				s.GitCompareWithBranch(b.Name, cur)
			}},
			{Icon: "file-diff", Label: i18n.L("与工作区比较差异", "Show Diff with Working Tree"), OnClick: func() {
				s.GitCompareWithBranch(b.Name, "")
			}},
			{Sep: true},
			{Icon: "git-pull-request-arrow", Label: fmt.Sprintf(i18n.L("将 '%s' 变基到 '%s'", "Rebase '%s' onto '%s'"), cur, b.Name), OnClick: func() {
				s.GitRebaseBranch(b.Name)
			}},
			{Icon: "git-merge", Label: fmt.Sprintf(i18n.L("将 '%s' 合并到 '%s'", "Merge '%s' into '%s'"), b.Name, cur), OnClick: func() {
				s.GitMergeBranch(b.Name)
			}},
			{Sep: true},
			{Icon: "arrow-down-to-line", Label: fmt.Sprintf(i18n.L("以变基方式拉取到 '%s'", "Pull into '%s' Using Rebase"), cur), OnClick: func() {
				s.GitPullBranchIntoCurrent(b.Name, true)
			}},
			{Icon: "arrow-down-to-line", Label: fmt.Sprintf(i18n.L("以合并方式拉取到 '%s'", "Pull into '%s' Using Merge"), cur), OnClick: func() {
				s.GitPullBranchIntoCurrent(b.Name, false)
			}},
			{Sep: true},
			{Icon: "star", Label: starLbl, Checked: b.Starred, OnClick: func() {
				s.GitToggleStarBranch(b.Name, true)
			}},
		}
	} else if b.Current {
		items = []state.ContextMenuItem{
			{Icon: "git-branch-plus", Label: fmt.Sprintf(i18n.L("基于 '%s' 新建分支…", "New Branch from '%s'…"), b.Name), Accent: true, OnClick: func() {
				s.NewBranchName = ""
				s.NewBranchBase = b.Name
				s.NewBranchCheckout = true
				s.Modal = state.ModalNewBranch
			}},
			{Icon: "arrow-down-to-line", Label: i18n.L("拉取更新 (Pull · Merge)", "Update (Pull · Merge)"), OnClick: func() { s.GitPull(false) }},
			{Icon: "arrow-down-to-line", Label: i18n.L("以变基方式拉取 (Pull · Rebase)", "Update (Pull · Rebase)"), OnClick: func() { s.GitPull(true) }},
			{Icon: "arrow-up-from-line", Label: i18n.L("推送… (⌘⇧K)", "Push… (⌘⇧K)"), OnClick: func() { s.OpenGitPushDialog() }},
			{Sep: true},
			{Icon: "file-diff", Label: i18n.L("与工作区比较差异", "Show Diff with Working Tree"), OnClick: func() {
				s.GitCompareWithBranch("HEAD", "")
			}},
			{Icon: "archive", Label: i18n.L("储藏当前改动 (Stash)…", "Stash Changes…"), OnClick: func() {
				s.StashDraftMsg = ""
				s.Modal = state.ModalStash
			}},
			{Sep: true},
			{Icon: "star", Label: starLbl, Checked: b.Starred, OnClick: func() {
				s.GitToggleStarBranch(b.Name, false)
			}},
			{Icon: "pencil", Label: i18n.L("重命名…", "Rename…"), OnClick: func() {
				s.RenameBranchFrom = b.Name
				s.RenameBranchTo = b.Name
				s.Modal = state.ModalRenameBranch
			}},
		}
	} else {
		items = []state.ContextMenuItem{
			{Icon: "git-branch", Label: fmt.Sprintf(i18n.L("签出 '%s'", "Checkout '%s'"), b.Name), Accent: true, Disabled: b.Worktree != "", OnClick: func() {
				if len(s.WorkspaceDiffs()) > 0 {
					s.CheckoutBranch = b.Name
					s.CheckoutChoice = "smart"
					s.Modal = state.ModalCheckoutConf
				} else {
					s.GitCheckoutBranch(b.Name, false)
				}
			}},
			{Icon: "git-fork", Label: i18n.L("在新 Worktree 中签出", "Checkout in New Worktree"), OnClick: func() {
				s.GitCreateBranch(b.Name+"-wt", b.Name, false, true)
			}},
			{Icon: "git-branch-plus", Label: fmt.Sprintf(i18n.L("基于 '%s' 新建分支…", "New Branch from '%s'…"), b.Name), OnClick: func() {
				s.NewBranchName = ""
				s.NewBranchBase = b.Name
				s.NewBranchCheckout = true
				s.Modal = state.ModalNewBranch
			}},
			{Icon: "git-pull-request", Label: fmt.Sprintf(i18n.L("签出并变基到 '%s'", "Checkout and Rebase onto '%s'"), cur), OnClick: func() {
				s.GitCheckoutAndRebase(b.Name, false, cur)
			}},
			{Sep: true},
			{Icon: "git-compare", Label: fmt.Sprintf(i18n.L("与 '%s' 比较", "Compare with '%s'"), cur), OnClick: func() {
				s.GitCompareWithBranch(b.Name, cur)
			}},
			{Icon: "file-diff", Label: i18n.L("与工作区比较差异", "Show Diff with Working Tree"), OnClick: func() {
				s.GitCompareWithBranch(b.Name, "")
			}},
			{Sep: true},
			{Icon: "git-pull-request-arrow", Label: fmt.Sprintf(i18n.L("将 '%s' 变基到 '%s'", "Rebase '%s' onto '%s'"), cur, b.Name), OnClick: func() {
				s.GitRebaseBranch(b.Name)
			}},
			{Icon: "git-merge", Label: fmt.Sprintf(i18n.L("将 '%s' 合并到 '%s'", "Merge '%s' into '%s'"), b.Name, cur), OnClick: func() {
				s.GitMergeBranch(b.Name)
			}},
			{Sep: true},
			{Icon: "star", Label: starLbl, Checked: b.Starred, OnClick: func() {
				s.GitToggleStarBranch(b.Name, false)
			}},
			{Icon: "pencil", Label: i18n.L("重命名…", "Rename…"), OnClick: func() {
				s.RenameBranchFrom = b.Name
				s.RenameBranchTo = b.Name
				s.Modal = state.ModalRenameBranch
			}},
			{Icon: "trash-2", Label: i18n.L("删除分支", "Delete Branch"), Danger: true, OnClick: func() {
				s.GitDeleteBranch(b.Name, false)
			}},
		}
	}
	s.OpenContextMenu(b.Name, items)
}

func renderIDEAGitLogAndDetail(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	rawQ := strings.TrimSpace(s.GitFilterText)
	var reQ *regexp.Regexp
	if s.GitFilterRegex && rawQ != "" {
		pat := rawQ
		if !s.GitFilterCase {
			pat = "(?i)" + pat
		}
		reQ, _ = regexp.Compile(pat)
	}

	// Collect unique authors for IDEA "User ▾" filter menu
	authorSeen := map[string]bool{}
	var authors []string
	for _, cm := range s.GitCommits {
		if cm.Author != "" && !authorSeen[cm.Author] {
			authorSeen[cm.Author] = true
			authors = append(authors, cm.Author)
		}
	}
	sort.Strings(authors)

	var filtered []gitx.Commit
	var sel *gitx.Commit
	for i := range s.GitCommits {
		cm := s.GitCommits[i]
		if s.GitRepoFilter != "" && cm.RepoRelPath != s.GitRepoFilter {
			continue
		}
		if s.GitFilterPath != "" {
			matched := false
			for _, f := range cm.Files {
				if f == s.GitFilterPath || strings.HasSuffix(s.GitFilterPath, "/"+f) || strings.Contains(f, s.GitFilterPath) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if s.GitOnlyAgent && !cm.IsAgent {
			continue
		}
		if s.GitFilterUser != "" && cm.Author != s.GitFilterUser {
			continue
		}
		if s.GitFilterDate != "" && !commitMatchesDate(cm.Date, s.GitFilterDate) {
			continue
		}
		if rawQ != "" {
			hay := cm.Message + " " + cm.Hash + " " + cm.Author
			if reQ != nil {
				if !reQ.MatchString(hay) {
					continue
				}
			} else if s.GitFilterCase {
				if !strings.Contains(hay, rawQ) {
					continue
				}
			} else {
				if !strings.Contains(strings.ToLower(hay), strings.ToLower(rawQ)) {
					continue
				}
			}
		}
		filtered = append(filtered, cm)
		if cm.Hash == s.GitSelHash {
			cCopy := cm
			sel = &cCopy
		}
	}
	if sel == nil && len(filtered) > 0 {
		sel = &filtered[0]
	}

	ui.Column(c).Fill().Children(func() {
		// IDEA Git Log Filter & Quick Action Bar (matching Screenshot 3, wraps gracefully in narrow panes)
		ui.Row(c).MinHeight(34).FillWidth().Padding(4, 8).Gap(5).Wrap().
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.SearchBox(c, p, &s.GitFilterText, i18n.L("文本或哈希…", "Text or hash…"), 24)
			// Regex (.*) and Match Case (Cc) toggles
			rxBtn := ui.ButtonBase(c).Height(22).Padding(0, 5).Radius(5).Center().Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("正则表达式", "Regex"))
			if s.GitFilterRegex {
				rxBtn.Background(p.AccentSoft)
			} else if rxBtn.Hovered() {
				rxBtn.Background(p.BgHover)
			}
			rxBtn.Children(func() {
				col := p.Tx3
				if s.GitFilterRegex {
					col = p.Accent
				}
				ui.Text(c, ".*").Font("monospace").FontSize(11).FontWeight(600).TextColor(col).SingleLine()
			})
			widgets.AttachTooltip(c, p, rxBtn, i18n.L("正则表达式匹配 (.*)", "Regex (.*)"))
			if rxBtn.Clicked() {
				s.GitFilterRegex = !s.GitFilterRegex
			}

			ccBtn := ui.ButtonBase(c).Height(22).Padding(0, 5).Radius(5).Center().Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("区分大小写", "Match Case"))
			if s.GitFilterCase {
				ccBtn.Background(p.AccentSoft)
			} else if ccBtn.Hovered() {
				ccBtn.Background(p.BgHover)
			}
			ccBtn.Children(func() {
				col := p.Tx3
				if s.GitFilterCase {
					col = p.Accent
				}
				ui.Text(c, "Cc").Font("monospace").FontSize(11).FontWeight(600).TextColor(col).SingleLine()
			})
			widgets.AttachTooltip(c, p, ccBtn, i18n.L("区分大小写 (Cc)", "Match Case (Cc)"))
			if ccBtn.Clicked() {
				s.GitFilterCase = !s.GitFilterCase
			}

			if s.GitFilterPath != "" {
				if widgets.Pill(c, p, "file-code", filepath.Base(s.GitFilterPath)+" ×", true).Clicked() {
					s.GitFilterPath = ""
				}
			}

			// Branch ▾ filter pill
			brLbl := i18n.L("分支", "Branch")
			if s.GitBranchFilter != "" {
				brLbl = s.GitBranchFilter
			}
			brBtn := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(5).AlignItems(ui.Center).Gap(3).Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("按分支筛选", "Filter by Branch"))
			if s.GitBranchFilter != "" {
				brBtn.Background(p.AccentSoft)
			} else if brBtn.Hovered() {
				brBtn.Background(p.BgHover)
			}
			brBtn.Children(func() {
				fg := p.Tx2
				if s.GitBranchFilter != "" {
					fg = p.Accent
				}
				ui.Text(c, brLbl).FontSize(11.5).TextColor(fg).SingleLine().MaxWidth(90).Ellipsis("…")
				widgets.Icon(c, "chevron-down", 10, p.Tx3)
			})
			widgets.AttachTooltip(c, p, brBtn, i18n.L("按分支筛选日志", "Filter log by branch"))
			if brBtn.Clicked() {
				items := []state.ContextMenuItem{
					{Icon: "git-branch", Label: i18n.L("全部分支", "All Branches"), Checked: s.GitBranchFilter == "", OnClick: func() {
						s.GitBranchFilter = ""
						s.RefreshGitAsync(true)
					}},
					{Icon: "git-commit-horizontal", Label: "HEAD", Checked: s.GitBranchFilter == "HEAD", OnClick: func() {
						s.GitBranchFilter = "HEAD"
						s.RefreshGitAsync(true)
					}},
					{Sep: true},
				}
				for _, lb := range s.GitLocal {
					bn := lb.Name
					items = append(items, state.ContextMenuItem{
						Icon: "git-branch", Label: bn, Checked: s.GitBranchFilter == bn,
						OnClick: func() {
							s.GitBranchFilter = bn
							s.RefreshGitAsync(true)
						},
					})
				}
				s.OpenContextMenu(i18n.L("按分支筛选", "Filter by Branch"), items)
			}

			// User ▾ filter pill
			userLbl := i18n.L("作者", "User")
			if s.GitFilterUser != "" {
				userLbl = s.GitFilterUser
			}
			uBtn := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(5).AlignItems(ui.Center).Gap(3).Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("按作者筛选", "Filter by User"))
			if s.GitFilterUser != "" {
				uBtn.Background(p.AccentSoft)
			} else if uBtn.Hovered() {
				uBtn.Background(p.BgHover)
			}
			uBtn.Children(func() {
				fg := p.Tx2
				if s.GitFilterUser != "" {
					fg = p.Accent
				}
				ui.Text(c, userLbl).FontSize(11.5).TextColor(fg).SingleLine().MaxWidth(80).Ellipsis("…")
				widgets.Icon(c, "chevron-down", 10, p.Tx3)
			})
			widgets.AttachTooltip(c, p, uBtn, i18n.L("按提交作者筛选", "Filter log by author"))
			if uBtn.Clicked() {
				items := []state.ContextMenuItem{
					{Icon: "user", Label: i18n.L("全部作者", "All Users"), Checked: s.GitFilterUser == "", OnClick: func() { s.GitFilterUser = "" }},
					{Sep: true},
				}
				for _, au := range authors {
					name := au
					items = append(items, state.ContextMenuItem{
						Icon: "user", Label: name, Checked: s.GitFilterUser == name,
						OnClick: func() { s.GitFilterUser = name },
					})
				}
				s.OpenContextMenu(i18n.L("按作者筛选", "Filter by User"), items)
			}

			// Date ▾ filter pill
			dateLbl := i18n.L("时间", "Date")
			switch s.GitFilterDate {
			case "today":
				dateLbl = i18n.L("今天", "Today")
			case "7d":
				dateLbl = i18n.L("近 7 天", "7d")
			case "30d":
				dateLbl = i18n.L("近 30 天", "30d")
			}
			dBtn := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(5).AlignItems(ui.Center).Gap(3).Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("按时间筛选", "Filter by Date"))
			if s.GitFilterDate != "" {
				dBtn.Background(p.AccentSoft)
			} else if dBtn.Hovered() {
				dBtn.Background(p.BgHover)
			}
			dBtn.Children(func() {
				fg := p.Tx2
				if s.GitFilterDate != "" {
					fg = p.Accent
				}
				ui.Text(c, dateLbl).FontSize(11.5).TextColor(fg).SingleLine()
				widgets.Icon(c, "chevron-down", 10, p.Tx3)
			})
			widgets.AttachTooltip(c, p, dBtn, i18n.L("按提交时间范围筛选", "Filter log by date range"))
			if dBtn.Clicked() {
				s.OpenContextMenu(i18n.L("按时间筛选", "Filter by Date"), []state.ContextMenuItem{
					{Icon: "clock", Label: i18n.L("全部时间", "Any Time"), Checked: s.GitFilterDate == "", OnClick: func() { s.GitFilterDate = "" }},
					{Icon: "clock", Label: i18n.L("今天", "Last 24 hours"), Checked: s.GitFilterDate == "today", OnClick: func() { s.GitFilterDate = "today" }},
					{Icon: "clock", Label: i18n.L("最近 7 天", "Last 7 days"), Checked: s.GitFilterDate == "7d", OnClick: func() { s.GitFilterDate = "7d" }},
					{Icon: "clock", Label: i18n.L("最近 30 天", "Last 30 days"), Checked: s.GitFilterDate == "30d", OnClick: func() { s.GitFilterDate = "30d" }},
				})
			}

			// Quick Log Action Icons (Jump to HEAD, Refresh, Cherry-Pick selected, Agent filter)
			if widgets.IconBtn(c, p, "locate-fixed", i18n.L("跳转到 HEAD", "Go to HEAD"), 22, p.Tx2, false).Clicked() {
				s.GitJumpToHead()
			}
			if widgets.IconBtn(c, p, "refresh-cw", i18n.L("刷新 Git 日志", "Refresh Git Log"), 22, p.Tx2, false).Clicked() {
				s.RefreshGitAsync(true)
				s.Toast("ok", i18n.L("已刷新 Git 日志", "Refreshed Git Log"))
			}
			if sel != nil {
				if widgets.IconBtn(c, p, "git-pull-request-arrow", i18n.L("挑选选中提交 (Cherry-Pick)", "Cherry-Pick Selected Commit"), 22, p.Tx2, false).Clicked() {
					s.GitCherryPick(sel.Hash)
				}
			}
			if widgets.IconBtn(c, p, "sparkles", i18n.L("仅显示 Agent 提交", "Agent Commits Only"), 22, p.Tx2, s.GitOnlyAgent).Clicked() {
				s.GitOnlyAgent = !s.GitOnlyAgent
			}
		})

		// Commit Table + Right/Bottom Draggable Resizable Commit Detail Split
		availForCenter := comp.IDEW
		if s.GitTreeOpen {
			availForCenter -= s.GitBranchesW
		}
		sideDetail := availForCenter >= 460
		tableW := availForCenter
		if s.GitDetailOpen && sel != nil && sideDetail {
			tableW = availForCenter * s.GitLogPct / 100
		}
		showDateCol := tableW >= 400
		showAuthorCol := tableW >= 480
		showExtraCols := tableW >= 560 && !comp.HideHeaderSub
		graphW := float32(42)
		if tableW < 340 {
			graphW = 24
		}
		renderLogTable := func() {
			laneColors := []ui.Color{p.Accent, p.Green, p.Purple, p.Yellow}
			ui.Column(c).Fill().Children(func() {
				// Column Header
				ui.Row(c).Height(24).FillWidth().Padding(0, 10, 0, 8).Gap(8).Background(p.BgElev).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Text(c, i18n.L("提交记录", "Commit Message")).FontSize(11).FontWeight(600).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					if showAuthorCol {
						ui.Text(c, i18n.L("作者", "Author")).FontSize(11).FontWeight(600).TextColor(p.Tx3).SingleLine().Width(68).Shrink(0)
					}
					if showDateCol {
						ui.Text(c, i18n.L("时间", "Date")).FontSize(11).FontWeight(600).TextColor(p.Tx3).SingleLine().Width(62).Shrink(0)
					}
					if showExtraCols {
						ui.Text(c, i18n.L("哈希", "Hash")).FontSize(11).FontWeight(600).TextColor(p.Tx3).SingleLine().Width(56).Shrink(0)
					}
				})

				ui.Scroll(c).Grow(1).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Children(func() {
						for idx, cm := range filtered {
							commit := cm
							rowIdx := idx
							isSel := sel != nil && sel.Hash == commit.Hash
							row := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 10, 0, 6).
								Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(commit.Message)
							if isSel {
								row.Background(p.AccentSoft)
							} else if row.Hovered() {
								row.Background(p.BgHover)
							}
							row.Children(func() {
								// GPU branch lane graph
								ui.Box(c).Size(graphW, 28).Shrink(0).Draw(func(pa *ui.Painter, r ui.Rect) {
									col := laneColors[commit.Lane%len(laneColors)]
									step := float32(10)
									if graphW < 30 {
										step = 6
									}
									cx := r.X + 8 + float32(commit.Lane%2)*step
									cy := r.Y + r.H/2
									if rowIdx > 0 {
										pa.Line(cx, r.Y, cx, cy, 1.8, col)
									}
									if rowIdx < len(filtered)-1 {
										pa.Line(cx, cy, cx, r.Y+r.H, 1.8, col)
									}
									if len(commit.Parents) > 1 {
										pa.Line(cx, cy, cx+step, r.Y+r.H, 1.6, p.Green)
									}
									pa.Fill(ui.Rect{X: cx - 3.5, Y: cy - 3.5, W: 7, H: 7}, col, 3.5)
								})

								if pr := s.ActiveProject(); pr != nil && len(pr.GitRepos) > 1 && commit.RepoName != "" {
									rcCol := p.Accent
									if commit.RepoColor != "" {
										rcCol = ui.Hex(commit.RepoColor)
									}
									ui.Row(c).Height(18).Padding(0, 5).Radius(4).Background(rcCol.Alpha(0.18)).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
										ui.Box(c).Size(6, 6).Radius(1.5).Background(rcCol).Shrink(0)
										ui.Text(c, commit.RepoName).FontSize(10).FontWeight(600).TextColor(p.Tx).SingleLine()
									})
								}
								for _, ref := range commit.Refs {
									bg, fg := p.Green.Alpha(0.14), p.Green
									if strings.Contains(ref, "HEAD") {
										bg, fg = p.AccentSoft, p.Accent
									} else if strings.HasPrefix(ref, "origin/") {
										bg, fg = p.Purple.Alpha(0.14), p.Purple
									} else if strings.HasPrefix(ref, "tag:") {
										bg, fg = p.Yellow.Alpha(0.16), p.Yellow
									}
									refLabel := strings.TrimPrefix(ref, "HEAD -> ")
									if len(refLabel) > 16 {
										refLabel = refLabel[:15] + "…"
									}
									widgets.Chip(c, p, "", refLabel, fg, bg)
								}
								ui.Text(c, commit.Message).FontSize(12.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
								if commit.IsAgent {
									widgets.Icon(c, "sparkles", 12, p.Accent)
								}
								if showAuthorCol {
									ui.Text(c, commit.Author).FontSize(11.5).TextColor(p.Tx3).Width(68).SingleLine().Ellipsis("…").Shrink(0)
								}
								if showDateCol {
									ui.Text(c, commit.Date).FontSize(11).TextColor(p.Tx3).Width(62).SingleLine().Ellipsis("…").Shrink(0)
								}
								if showExtraCols {
									ui.Text(c, commit.ShortHash).Font("monospace").FontSize(11).TextColor(p.Tx3).Width(56).SingleLine().Shrink(0)
								}
							})
							if row.Clicked() {
								s.GitSelHash = commit.Hash
								s.GitCompareDiff = ""
								s.GitCompareTitle = ""
							}
							if row.RightClicked() {
								s.GitSelHash = commit.Hash
								openIDEACommitContextMenu(c, s, commit)
							}
						}
					})
				})
			})
		}

		if !s.GitDetailOpen || sel == nil {
			ui.Box(c).Grow(1).FillWidth().Children(renderLogTable)
		} else if sideDetail {
			spRight := ui.SplitPercent(c, &s.GitLogPct, renderLogTable, func() {
				ui.Box(c).Fill().Background(p.BgSide).Children(func() {
					renderCommitDetail(c, p, s, sel)
				})
			}).Grow(1).FillWidth()
			if spRight.Changed() {
				if s.GitLogPct < 25 {
					s.GitLogPct = 25
				}
				if s.GitLogPct > 82 {
					s.GitLogPct = 82
				}
			}
		} else {
			spVert := ui.SplitVerticalPercent(c, &s.GitDetailVPct, renderLogTable, func() {
				ui.Box(c).Fill().Background(p.BgSide).Children(func() {
					renderCommitDetail(c, p, s, sel)
				})
			}).Grow(1).FillWidth()
			if spVert.Changed() {
				if s.GitDetailVPct < 25 {
					s.GitDetailVPct = 25
				}
				if s.GitDetailVPct > 82 {
					s.GitDetailVPct = 82
				}
			}
		}
	})
}

func openIDEACommitContextMenu(c *ui.Context, s *state.AppState, cm gitx.Commit) {
	s.OpenContextMenu(cm.ShortHash+" · "+cm.Message, []state.ContextMenuItem{
		{Icon: "git-branch", Label: i18n.L("签出此提交 (Checkout Revision)", "Checkout Revision"), OnClick: func() {
			s.GitCheckoutRevision(cm.Hash)
		}},
		{Icon: "git-branch-plus", Label: i18n.L("在此提交上新建分支…", "New Branch from Commit…"), Accent: true, OnClick: func() {
			s.NewBranchName = ""
			s.NewBranchBase = cm.Hash
			s.NewBranchCheckout = true
			s.Modal = state.ModalNewBranch
		}},
		{Sep: true},
		{Icon: "git-pull-request-arrow", Label: i18n.L("挑选此提交 (Cherry-Pick)", "Cherry-Pick"), OnClick: func() {
			s.GitCherryPick(cm.Hash)
		}},
		{Icon: "undo-2", Label: i18n.L("撤销此提交 (Revert)", "Revert Commit"), OnClick: func() {
			s.GitRevertCommit(cm.Hash)
		}},
		{Icon: "rotate-ccw", Label: i18n.L("将当前分支重置到此处…", "Reset Current Branch to Here…"), Danger: true, OnClick: func() {
			s.ResetTargetHash = cm.Hash
			s.ResetMode = "mixed"
			s.Modal = state.ModalGitReset
		}},
		{Sep: true},
		{Icon: "file-diff", Label: i18n.L("与工作区比较差异", "Compare with Local"), OnClick: func() {
			s.GitCompareWithBranch(cm.Hash, "")
		}},
		{Icon: "copy", Label: i18n.L("复制提交哈希", "Copy Revision Number"), OnClick: func() {
			c.WriteClipboard(cm.Hash)
			s.Toast("ok", i18n.L("已复制哈希 ", "Copied hash ")+cm.ShortHash)
		}},
		{Icon: "sparkles", Label: i18n.L("让 Agent 解释此提交", "Ask Agent to Explain Commit"), Accent: true, OnClick: func() {
			s.AddContext(agent.ContextRef{Kind: "git", Label: cm.ShortHash + " · " + cm.Message})
			s.DraftText = i18n.L("请解释提交 "+cm.ShortHash+" 做了哪些改动及潜在影响", "Explain commit "+cm.ShortHash+" and its potential impact")
			s.Layout.AgentCollapsed = false
			s.View = "thread"
		}},
	})
}

func renderCommitDetail(c *ui.Context, p theme.Palette, s *state.AppState, sel *gitx.Commit) {
	if s.GitCompareDiff != "" {
		ui.Column(c).Fill().Background(p.BgSide).Children(func() {
			ui.Row(c).Height(32).FillWidth().Padding(0, 10).Gap(6).Background(p.BgElev).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Icon(c, "file-diff", 13, p.Accent)
				ui.Text(c, s.GitCompareTitle).FontSize(11.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if widgets.IconBtn(c, p, "copy", i18n.L("复制差异", "Copy Diff"), 20, p.Tx3, false).Clicked() {
					c.WriteClipboard(s.GitCompareDiff)
					s.Toast("ok", i18n.L("已复制比较差异", "Copied comparison diff"))
				}
				if widgets.IconBtn(c, p, "x", i18n.L("关闭比较视图", "Close Diff View"), 20, p.Tx3, false).Clicked() {
					s.GitCompareDiff = ""
					s.GitCompareTitle = ""
				}
			})
			ui.Scroll(c).Grow(1).FillWidth().Background(p.BgCode).Padding(8, 10).Children(func() {
				ui.Column(c).FillWidth().Gap(1).Selectable().Children(func() {
					for _, ln := range strings.Split(s.GitCompareDiff, "\n") {
						col := p.CodeTx
						if strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++") {
							col = p.Green
						} else if strings.HasPrefix(ln, "-") && !strings.HasPrefix(ln, "---") {
							col = p.Red
						} else if strings.HasPrefix(ln, "@@") || strings.HasPrefix(ln, "diff --git") {
							col = p.Cyan
						}
						ui.Text(c, ln).Font("monospace").FontSize(11).TextColor(col)
					}
				})
			})
		})
		return
	}
	ui.Scroll(c).Fill().Padding(10, 12).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, sel.Message).FontSize(13).FontWeight(600).TextColor(p.Tx)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				widgets.Tag(c, p, sel.ShortHash, p.Accent, p.AccentLine, p.AccentWeak)
				if widgets.IconBtn(c, p, "copy", i18n.L("复制完整哈希", "Copy Full Hash"), 20, p.Tx3, false).Clicked() {
					c.WriteClipboard(sel.Hash)
					s.Toast("ok", i18n.L("已复制 ", "Copied ")+sel.ShortHash)
				}
				ui.Text(c, sel.Author+" · "+sel.Date).FontSize(11.5).TextColor(p.Tx3)
			})
			ui.Row(c).Gap(4).Wrap().Children(func() {
				if widgets.IconBtn(c, p, "git-commit-horizontal", i18n.L("遴选提交 (Cherry-Pick)", "Cherry-Pick"), 24, p.Tx2, false).Clicked() {
					s.GitCherryPick(sel.Hash)
				}
				if widgets.IconBtn(c, p, "undo-2", i18n.L("撤销此提交 (Revert)", "Revert Commit"), 24, p.Tx2, false).Clicked() {
					s.GitRevertCommit(sel.Hash)
				}
				if widgets.IconBtn(c, p, "rotate-ccw", i18n.L("重置当前分支到此提交…", "Reset Current Branch to Here…"), 24, p.Tx2, false).Clicked() {
					s.ResetTargetHash = sel.Hash
					s.ResetMode = "mixed"
					s.Modal = state.ModalGitReset
				}
				if widgets.IconBtn(c, p, "sparkles", i18n.L("让 Agent 解释此提交", "Ask Agent to Explain Commit"), 24, p.Accent, false).Clicked() {
					s.AddContext(agent.ContextRef{Kind: "git", Label: sel.ShortHash + " · " + sel.Message})
					s.DraftText = i18n.L("请解释提交 "+sel.ShortHash+" 的改动与影响", "Explain commit "+sel.ShortHash)
					s.Layout.AgentCollapsed = false
					s.View = "thread"
				}
			})

			widgets.HSep(c, p)
			ui.Text(c, fmt.Sprintf(i18n.L("变更文件 (%d)", "Changed Files (%d)"), len(sel.Files))).FontSize(11).FontWeight(600).TextColor(p.Tx3)
			if len(sel.Files) == 0 {
				ui.Text(c, i18n.L("点击刷新或选择提交查看文件清单", "No file list recorded for this commit")).FontSize(11.5).TextColor(p.Tx3)
			}
			for _, f := range sel.Files {
				fp := f
				row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6).Radius(5).
					Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(fp)
				if row.Hovered() {
					row.Background(p.BgHover)
				}
				row.Children(func() {
					widgets.Icon(c, "file-code", 12.5, p.Accent)
					ui.Text(c, fp).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
				})
				if row.Clicked() {
					s.OpenFile(fp, 1)
				}
			}
		})
	})
}

func currentLocalBranch(s *state.AppState) string {
	for _, b := range s.GitLocal {
		if b.Current {
			return b.Name
		}
	}
	if ws := s.ActiveWorkspace(); ws != nil {
		return ws.Branch
	}
	return ""
}

func commitMatchesDate(dateStr, filter string) bool {
	d := strings.TrimSpace(strings.ToLower(dateStr))
	if d == "" || filter == "" {
		return true
	}
	// Handle relative labels like "5m ago", "2h ago", "10 分钟前", "昨天", "2 days ago"
	if strings.Contains(d, "刚刚") || strings.Contains(d, "分钟") || strings.Contains(d, "小时") || strings.Contains(d, "sec") || strings.Contains(d, "min") || strings.Contains(d, "hour") || strings.Contains(d, "today") {
		return true
	}
	if filter == "today" {
		return strings.HasPrefix(d, time.Now().Format("2006-01-02")) || strings.HasPrefix(d, time.Now().Format("2006/1/2"))
	}
	// Parse ISO date prefix if present
	for _, layout := range []string{"2006-01-02", "2006/01/02", "2006/1/2"} {
		if len(d) >= len(layout) {
			if t, err := time.Parse(layout, d[:len(layout)]); err == nil {
				age := time.Since(t)
				if filter == "7d" {
					return age <= 7*24*time.Hour
				}
				if filter == "30d" {
					return age <= 30*24*time.Hour
				}
			}
		}
	}
	return true
}
