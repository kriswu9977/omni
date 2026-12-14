package tools

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// ChangesView renders Tool Window 2: Changes / Review with dir/flat tree, tri-state staging,
// native editor.DiffView (unified & split), inline review comments, and commit area (F-CH-01~12).
func ChangesView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	ws := s.ActiveWorkspace()
	proj := s.ActiveProject()
	wsName := i18n.L("工作区", "Workspace")
	if ws != nil {
		wsName = ws.Name
	}
	if proj != nil && proj.Name != "" {
		wsName = proj.Name + " · " + wsName
	}
	allDiffs := s.WorkspaceDiffs()
	diffs := s.FilteredWorkspaceDiffs()
	wsThreads := s.WorkspaceThreads(s.Win.Workspace)
	filesN, totAdd, totDel := s.ActiveDiffStats()
	stagedN, totalN := s.StagedCount()
	sub := fmt.Sprintf("%s · %d +%d −%d", wsName, filesN, totAdd, totDel)

	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		ToolHeader(c, p, s, comp, dock.ToolChanges, "git-compare", i18n.L("变更", "Changes"), sub, func() {
			if len(wsThreads) > 1 {
				items := []widgets.SegItem{{ID: "all", Label: "全部线程"}}
				for _, th := range wsThreads {
					lbl := th.Title
					if len([]rune(lbl)) > 8 {
						lbl = string([]rune(lbl)[:8]) + "…"
					}
					items = append(items, widgets.SegItem{ID: th.ID, Label: lbl})
				}
				curF := s.ChangesThreadFilter
				if curF == "" {
					curF = "all"
				}
				s.ChangesThreadFilter = widgets.Segmented(c, p, curF, 22, items, false)
			}
			diffIcon := "columns-2"
			diffTip := i18n.L("Diff 布局：并排对比（点击切换统一视图）", "Diff Layout: Side-by-Side (click for Unified)")
			if s.Layout.DiffMode == "unified" {
				diffIcon = "rows-2"
				diffTip = i18n.L("Diff 布局：统一视图（点击切换并排对比）", "Diff Layout: Unified (click for Side-by-Side)")
			}
			diffLayBtn := widgets.IconBtn(c, p, diffIcon, diffTip, 24, p.Tx2, s.Layout.DiffMode == "split")
			if diffLayBtn.Clicked() {
				if s.Layout.DiffMode == "unified" {
					s.Layout.DiffMode = "split"
				} else {
					s.Layout.DiffMode = "unified"
				}
			}
			if diffLayBtn.RightClicked() {
				s.OpenContextMenu(i18n.L("Diff 视图布局", "Diff Layout"), []state.ContextMenuItem{
					{Icon: "rows-2", Label: i18n.L("统一视图", "Unified"), Checked: s.Layout.DiffMode == "unified", OnClick: func() { s.Layout.DiffMode = "unified" }},
					{Icon: "columns-2", Label: i18n.L("并排对比", "Side-by-Side"), Checked: s.Layout.DiffMode != "unified", OnClick: func() { s.Layout.DiffMode = "split" }},
				})
			}
			if widgets.IconBtn(c, p, "refresh-cw", i18n.L("刷新当前项目 Git 变更", "Refresh Git Changes"), 24, p.Tx2, false).Clicked() {
				s.RefreshGitAsync(true)
			}
			if widgets.IconBtn(c, p, "plus", i18n.L("全部暂存", "Stage All"), 24, p.Tx2, false).Clicked() {
				for _, d := range allDiffs {
					d.Staged = true
				}
			}
			if widgets.IconBtn(c, p, "undo-2", i18n.L("还原未暂存改动", "Revert Unstaged Changes"), 24, p.Tx2, false).Clicked() {
				s.Toast("warn", i18n.L("已还原未暂存改动", "Reverted unstaged changes"))
			}
		})

		// Empty state when workspace has no uncommitted changes (F-CH-12)
		if len(diffs) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(8).Children(func() {
				widgets.Icon(c, "check-circle-2", 26, p.Green)
				ui.Text(c, i18n.L("没有未提交的改动", "No Uncommitted Changes")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("工作区干净，修改文件或打开本地 Git 项目后将在此显示差异", "Working tree is clean. Modify files or open a local Git project to review diffs.")).FontSize(12).TextColor(p.Tx3)
				if s.ChangesThreadFilter != "" && s.ChangesThreadFilter != "all" {
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "filter-x", "显示全部线程改动", "").Clicked() {
						s.ChangesThreadFilter = "all"
					}
				}
			})
			return
		}

		// Top split: Resizable File Tree | Diff List (stacks vertically when panel width <= 540px)
		stacked := comp.IDEW <= 540
		renderBody := func() {
			if stacked {
				ui.Column(c).Grow(1).FillWidth().Children(func() {
					ui.Box(c).Height(min(float32(170), max(float32(100), comp.MainH*0.34))).FillWidth().
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Shrink(0).Children(func() {
						renderChangesTree(c, p, s)
					})
					renderDiffScroll(c, p, s, comp)
				})
			} else {
				if s.ChangesTreeW <= 0 {
					s.ChangesTreeW = 240
				}
				sp := ui.Split(c, &s.ChangesTreeW, func() {
					renderChangesTree(c, p, s)
				}, func() {
					renderDiffScroll(c, p, s, comp)
				}).Grow(1).FillWidth()
				if sp.Changed() {
					if s.ChangesTreeW < 160 {
						s.ChangesTreeW = 160
					}
					if s.ChangesTreeW > 420 {
						s.ChangesTreeW = 420
					}
				}
			}
		}
		renderBody()

		// Bottom Commit Area (.commit-box)
		ui.Column(c).FillWidth().Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
			Padding(8, 12).Gap(6).Shrink(0).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "git-commit-horizontal", 14, p.Tx2)
				br := ""
				if pr := s.ActiveProject(); pr != nil && len(pr.GitRepos) > 1 {
					br = fmt.Sprintf(i18n.L("%d 个仓库", "%d repos"), len(pr.GitRepos))
				} else if ws != nil && ws.Branch != "" {
					br = ws.Branch
				}
				commitTitle := i18n.L("提交", "Commit")
				if br != "" {
					commitTitle = i18n.L("提交到 ", "Commit to ") + br
				}
				ui.Text(c, commitTitle).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine()
				widgets.Tag(c, p, fmt.Sprintf("已暂存 %d/%d", stagedN, totalN), p.Tx2, p.Line, p.BgHover)
				ui.Spacer(c)
				if widgets.IconBtn(c, p, "sparkles", i18n.L("用 Agent 生成提交信息", "Generate Commit Message with Agent"), 24, p.Accent, false).Clicked() {
					s.CommitMsg = buildSmartCommitMsg(diffs)
					s.Toast("ok", i18n.L("已根据当前改动生成提交信息", "Generated commit message from current changes"))
				}
			})

			lines := 3
			if comp.CompactCommit {
				lines = 1
			}
			ui.TextArea(c, &s.CommitMsg).Lines(lines, 4).FillWidth().Font("monospace").FontSize(12).Label("提交信息")

			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
				if !comp.CompactCommit {
					if widgets.TriCheck(c, p, boolCheck(s.PreCommitTest), "提交前运行测试") {
						s.PreCommitTest = !s.PreCommitTest
					}
					ui.Text(c, preCommitTestLabel(s)).FontSize(12).TextColor(p.Tx2)
					if widgets.TriCheck(c, p, boolCheck(s.PreCommitAI), "Agent 预审") {
						s.PreCommitAI = !s.PreCommitAI
					}
					ui.Text(c, "Agent 预审").FontSize(12).TextColor(p.Tx2)
				}
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "", "提交", "⌘K").Clicked() {
					s.CommitStagedChanges(false)
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "", "提交并推送", "⇧⌘K").Clicked() {
					s.CommitStagedChanges(true)
				}
			})
		})
	})
}

func renderChangesTree(c *ui.Context, p theme.Palette, s *state.AppState) {
	diffs := s.FilteredWorkspaceDiffs()
	stagedN, totalN := 0, len(diffs)
	for _, d := range diffs {
		if d.Staged {
			stagedN++
		}
	}
	rootState := 0
	if stagedN == totalN && totalN > 0 {
		rootState = 1
	} else if stagedN > 0 {
		rootState = 2 // indeterminate "—"
	}

	ui.Column(c).Fill().Background(p.BgSide).Children(func() {
		if s.ChangesTreeMode == "" {
			if pr := s.ActiveProject(); pr != nil && len(pr.GitRepos) > 1 {
				s.ChangesTreeMode = "repo"
			} else {
				s.ChangesTreeMode = "dir"
			}
		}
		groupLabel := func(m string) string {
			switch m {
			case "repo":
				return i18n.L("按仓库", "Repository")
			case "module":
				return i18n.L("按模块", "Module")
			case "changelist":
				return i18n.L("按暂存", "Staged")
			case "status":
				return i18n.L("按状态", "Status")
			case "flat":
				return i18n.L("平铺", "Flat")
			default:
				return i18n.L("按目录", "Dir")
			}
		}

		// Sub-toolbar: IDEA Group By menu + Expand/Collapse All
		ui.Row(c).Height(30).FillWidth().Padding(0, 8).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
			AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
			ui.Text(c, i18n.L("变更分组", "Changes")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3)
			ui.Spacer(c)
			if s.ChangesTreeMode != "flat" {
				if widgets.IconBtn(c, p, "chevrons-up-down", i18n.L("展开全部分组", "Expand All"), 20, p.Tx3, false).Clicked() {
					s.ChangesCollapsedDirs = map[string]bool{}
				}
				if widgets.IconBtn(c, p, "chevrons-down-up", i18n.L("折叠全部分组", "Collapse All"), 20, p.Tx3, false).Clicked() {
					collapseChangesGroups(s, diffs)
				}
			}
			// IDEA Group By selector icon button (anchored right at click!)
			if widgets.IconBtn(c, p, "layers", i18n.L("变更分组: ", "Group By: ")+groupLabel(s.ChangesTreeMode), 20, p.Tx2, s.ChangesTreeMode != "flat").Clicked() {
				s.OpenContextMenu(i18n.L("变更分组方式 (Group By)", "Group Changes By"), []state.ContextMenuItem{
					{Icon: "folder-git-2", Label: i18n.L("按 Git 仓库分组 (Repository · IDEA)", "Group by Git Repository (IDEA)"), Checked: s.ChangesTreeMode == "repo", OnClick: func() {
						s.ChangesTreeMode = "repo"
					}},
					{Icon: "folder-tree", Label: i18n.L("按目录结构分组 (Directory)", "Group by Directory"), Checked: s.ChangesTreeMode == "dir", OnClick: func() {
						s.ChangesTreeMode = "dir"
					}},
					{Icon: "package", Label: i18n.L("按模块 / 顶层目录分组 (Module)", "Group by Module"), Checked: s.ChangesTreeMode == "module", OnClick: func() {
						s.ChangesTreeMode = "module"
					}},
					{Icon: "list-checks", Label: i18n.L("按暂存状态分组 (Staged / Changes)", "Group by Staging (Changelists)"), Checked: s.ChangesTreeMode == "changelist", OnClick: func() {
						s.ChangesTreeMode = "changelist"
					}},
					{Icon: "file-diff", Label: i18n.L("按变更类型分组 (修改 / 新增 / 删除)", "Group by Change Type (M/A/D)"), Checked: s.ChangesTreeMode == "status", OnClick: func() {
						s.ChangesTreeMode = "status"
					}},
					{Sep: true},
					{Icon: "list", Label: i18n.L("平铺显示全部文件 (Flat)", "Flat List"), Checked: s.ChangesTreeMode == "flat", OnClick: func() {
						s.ChangesTreeMode = "flat"
					}},
				})
			}
		})

		ui.Scroll(c).Grow(1).FillWidth().Padding(4, 0).Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				// In IDEA "repo" mode, render exact multi-repo Changes + Unversioned Files tree!
				if s.ChangesTreeMode == "repo" {
					renderChangesRepoTree(c, p, s, diffs)
					return
				}

				// Root row: Changes summary
				ui.Row(c).Height(26).FillWidth().Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
					if widgets.TriCheck(c, p, rootState, "暂存全部") {
						target := rootState != 1
						for _, d := range diffs {
							d.Staged = target
						}
					}
					ui.Text(c, fmt.Sprintf(i18n.L("全部变更 (%d)", "Changes (%d)"), totalN)).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
				})

				switch s.ChangesTreeMode {
				case "flat":
					sorted := append([]*state.DiffFile{}, diffs...)
					sort.Slice(sorted, func(i, j int) bool {
						return filepath.Base(sorted[i].Path) < filepath.Base(sorted[j].Path)
					})
					for _, df := range sorted {
						renderChangesFileRow(c, p, s, df, 14, true)
					}

				case "changelist":
					var stagedList, unstagedList []*state.DiffFile
					for _, d := range diffs {
						if d.Staged {
							stagedList = append(stagedList, d)
						} else {
							unstagedList = append(unstagedList, d)
						}
					}
					renderChangesCustomGroup(c, p, s, "cl:staged", i18n.L("已暂存 (Staged)", "Staged"), "circle-check", p.Green, stagedList)
					renderChangesCustomGroup(c, p, s, "cl:unstaged", i18n.L("未暂存变更 (Changes)", "Unstaged Changes"), "file-diff", p.VcsMod, unstagedList)

				case "status":
					var modList, addList, delList []*state.DiffFile
					for _, d := range diffs {
						switch d.Status {
						case "A":
							addList = append(addList, d)
						case "D":
							delList = append(delList, d)
						default:
							modList = append(modList, d)
						}
					}
					renderChangesCustomGroup(c, p, s, "st:M", i18n.L("已修改 (Modified)", "Modified"), "file-pen", p.VcsMod, modList)
					renderChangesCustomGroup(c, p, s, "st:A", i18n.L("新增文件 (Added)", "Added"), "file-plus", p.Green, addList)
					renderChangesCustomGroup(c, p, s, "st:D", i18n.L("已删除 (Deleted)", "Deleted"), "trash-2", p.Red, delList)

				case "module":
					byMod := map[string][]*state.DiffFile{}
					for _, d := range diffs {
						mod := topModuleOf(d.Path)
						byMod[mod] = append(byMod[mod], d)
					}
					mods := make([]string, 0, len(byMod))
					for k := range byMod {
						mods = append(mods, k)
					}
					sort.Strings(mods)
					for _, m := range mods {
						renderChangesCustomGroup(c, p, s, "mod:"+m, m, "package", p.Accent, byMod[m])
					}

				default: // "dir"
					byPath := make(map[string]*state.DiffFile, len(diffs))
					var h uint64 = 14695981039346656037
					for _, d := range diffs {
						byPath[d.Path] = d
						for j := 0; j < len(d.Path); j++ {
							h ^= uint64(d.Path[j])
							h *= 1099511628211
						}
						h ^= 0xff
						h *= 1099511628211
					}
					cacheKey := fmt.Sprintf("%s|%s|%d|%x", s.Win.Workspace, s.ChangesThreadFilter, len(diffs), h)
					tree := s.ChangesTreeCache
					if s.ChangesTreeCacheKey != cacheKey || tree == nil {
						paths := make([]string, len(diffs))
						for i, d := range diffs {
							paths[i] = d.Path
						}
						tree = state.BuildFileTree(paths)
						s.ChangesTreeCacheKey = cacheKey
						s.ChangesTreeCache = tree
					}
					var walk func(nodes []*state.CompactedTreeNode, depth int)
					walk = func(nodes []*state.CompactedTreeNode, depth int) {
						for _, nd := range nodes {
							n := nd
							c.Key("cht-" + n.FullPath)
							padL := float32(10 + depth*12)
							if n.IsDir {
								st := dirStageState(diffs, n.FullPath)
								collapsed := s.ChangesCollapsedDirs[n.FullPath]
								row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 8, 0, padL).
									Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("目录 " + n.Name)
								if row.Hovered() {
									row.Background(p.BgHover)
								}
								row.Children(func() {
									if widgets.TriCheck(c, p, st, "暂存目录 "+n.Name) {
										target := st != 1
										prefix := n.FullPath + "/"
										for _, d := range diffs {
											if strings.HasPrefix(d.Path, prefix) {
												d.Staged = target
											}
										}
									}
									chev := "chevron-down"
									if collapsed {
										chev = "chevron-right"
									}
									widgets.Icon(c, chev, 11, p.Tx3)
									widgets.Icon(c, "folder", 13.5, p.FolderIcon)
									ui.Text(c, n.Name).FontSize(12).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
									ui.Text(c, fmt.Sprint(n.Count)).FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
								})
								if row.Clicked() {
									s.ChangesCollapsedDirs[n.FullPath] = !collapsed
								}
								if row.RightClicked() {
									dirPath := n.FullPath
									s.OpenContextMenu("目录 · "+dirPath, []state.ContextMenuItem{
										{Icon: "square-check", Label: "暂存此目录下全部文件", OnClick: func() {
											for _, d := range diffs {
												if strings.HasPrefix(d.Path, dirPath+"/") {
													d.Staged = true
												}
											}
										}},
										{Icon: "square", Label: "取消暂存此目录", OnClick: func() {
											for _, d := range diffs {
												if strings.HasPrefix(d.Path, dirPath+"/") {
													d.Staged = false
												}
											}
										}},
										{Sep: true},
										{Icon: "sparkles", Label: "让 Agent 审查此目录改动", Accent: true, OnClick: func() {
											s.AddContext(agent.ContextRef{Kind: "file", Label: dirPath + "/"})
											s.DraftText = "请审查目录 " + dirPath + " 中的改动是否存在边界问题"
											s.Layout.AgentCollapsed = false
											s.View = "thread"
										}},
									})
								}
								if !collapsed {
									walk(n.Children, depth+1)
								}
							} else if df := byPath[n.FullPath]; df != nil {
								renderChangesFileRow(c, p, s, df, padL+6, false)
							}
						}
					}
					walk(tree, 1)
				}
			})
		})
	})
}

func renderChangesRepoTree(c *ui.Context, p theme.Palette, s *state.AppState, diffs []*state.DiffFile) {
	var tracked, unversioned []*state.DiffFile
	for _, d := range diffs {
		if d.Untracked {
			unversioned = append(unversioned, d)
		} else {
			tracked = append(tracked, d)
		}
	}

	// Compute tri-check for tracked Changes root
	trackedStaged := 0
	for _, d := range tracked {
		if d.Staged {
			trackedStaged++
		}
	}
	trackedState := 0
	if trackedStaged == len(tracked) && len(tracked) > 0 {
		trackedState = 1
	} else if trackedStaged > 0 {
		trackedState = 2
	}

	// Top IDEA "Changes  N files" header row
	changesCollapsed := s.ChangesCollapsedDirs["__root_changes__"]
	rootRow := ui.ButtonBase(c).Height(26).FillWidth().Padding(0, 8).
		Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label("Changes")
	if rootRow.Hovered() {
		rootRow.Background(p.BgHover)
	}
	rootRow.Children(func() {
		chev := "chevron-down"
		if changesCollapsed {
			chev = "chevron-right"
		}
		widgets.Icon(c, chev, 11.5, p.Tx3)
		if widgets.TriCheck(c, p, trackedState, "暂存全部变更") {
			target := trackedState != 1
			for _, d := range tracked {
				d.Staged = target
			}
		}
		ui.Text(c, i18n.L("变更", "Changes")).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Shrink(0)
		ui.Text(c, fmt.Sprintf(i18n.L("%d 文件", "%d files"), len(tracked))).FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
	})
	if rootRow.Clicked() {
		s.ChangesCollapsedDirs["__root_changes__"] = !changesCollapsed
	}

	if !changesCollapsed {
		// Group tracked diffs by Git repository preserving project repo order
		type repoGroup struct {
			key    string
			name   string
			branch string
			color  string
			files  []*state.DiffFile
		}
		grpByKey := map[string]*repoGroup{}
		var order []string
		for _, d := range tracked {
			k := d.RepoName
			if k == "" {
				k = "Repository"
				if pr := s.ActiveProject(); pr != nil {
					k = pr.Name
				}
			}
			g, ok := grpByKey[k]
			if !ok {
				col := d.RepoColor
				if col == "" {
					col = "#5a87d6"
				}
				g = &repoGroup{key: k, name: k, branch: d.RepoBranch, color: col}
				grpByKey[k] = g
				order = append(order, k)
			}
			g.files = append(g.files, d)
		}

		for _, key := range order {
			g := grpByKey[key]
			c.Key("chrepo-" + g.key)
			stagedCnt := 0
			for _, f := range g.files {
				if f.Staged {
					stagedCnt++
				}
			}
			st := 0
			if stagedCnt == len(g.files) && len(g.files) > 0 {
				st = 1
			} else if stagedCnt > 0 {
				st = 2
			}
			colKey := "repo:" + g.key
			collapsed := s.ChangesCollapsedDirs[colKey]

			// IDEA Multi-Repo Row: `> [ ] [■ color] crm-app  2 files  [wenwu_crm]`
			rRow := ui.ButtonBase(c).Height(26).FillWidth().Padding(0, 6, 0, 12).
				Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("仓库 " + g.name)
			if rRow.Hovered() {
				rRow.Background(p.BgHover)
			}
			rRow.Children(func() {
				chev := "chevron-down"
				if collapsed {
					chev = "chevron-right"
				}
				widgets.Icon(c, chev, 10.5, p.Tx3)
				if widgets.TriCheck(c, p, st, "暂存仓库 "+g.name) {
					target := st != 1
					for _, f := range g.files {
						f.Staged = target
					}
				}
				// IDEA colored repo square badge!
				ui.Box(c).Size(9, 9).Radius(2).Background(ui.Hex(g.color)).Shrink(0)
				ui.Text(c, g.name).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(36)
				ui.Text(c, fmt.Sprintf("%d", len(g.files))).FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
				if g.branch != "" {
					ui.Row(c).Height(18).Padding(0, 5).Radius(4).Background(p.BgHover).BorderWidth(1).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).MaxWidth(92).Children(func() {
						ui.Text(c, g.branch).Font("monospace").FontSize(10).TextColor(p.Tx2).SingleLine().Ellipsis("…")
					})
				}
			})
			if rRow.Clicked() {
				s.ChangesCollapsedDirs[colKey] = !collapsed
			}
			if rRow.RightClicked() {
				filesCopy := g.files
				rName := g.name
				rRel := g.files[0].RepoRelPath
				s.OpenContextMenu(i18n.L("仓库 · ", "Repo · ")+rName, []state.ContextMenuItem{
					{Icon: "square-check", Label: i18n.L("勾选此仓库全部文件", "Stage All in Repository"), OnClick: func() {
						for _, f := range filesCopy {
							f.Staged = true
						}
					}},
					{Icon: "square", Label: i18n.L("取消勾选此仓库", "Unstage Repository"), OnClick: func() {
						for _, f := range filesCopy {
							f.Staged = false
						}
					}},
					{Sep: true},
					{Icon: "git-branch", Label: i18n.L("管理此仓库分支…", "Manage Repo Branches…"), OnClick: func() {
						s.SelectGitRepo(rRel)
						s.Modal = state.ModalBranchPopup
					}},
					{Icon: "git-commit-horizontal", Label: i18n.L("在 Git 面板中查看此仓库日志", "Show Repo Git Log"), OnClick: func() {
						s.SelectGitRepo(rRel)
						s.GitRepoFilter = rRel
						s.Layout.Activate(dock.ToolGit, false)
					}},
				})
			}
			if !collapsed {
				for _, df := range g.files {
					renderChangesFileRow(c, p, s, df, 28, true)
				}
			}
		}
	}

	// Collapsible IDEA "Unversioned Files  N files" section below tracked Changes!
	if len(unversioned) > 0 {
		uvStaged := 0
		for _, d := range unversioned {
			if d.Staged {
				uvStaged++
			}
		}
		uvState := 0
		if uvStaged == len(unversioned) {
			uvState = 1
		} else if uvStaged > 0 {
			uvState = 2
		}
		uvRow := ui.ButtonBase(c).Height(26).FillWidth().Padding(0, 8).Margin(4, 0, 0, 0).
			Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label("Unversioned Files")
		if uvRow.Hovered() {
			uvRow.Background(p.BgHover)
		}
		uvRow.Children(func() {
			chev := "chevron-right"
			if s.ChangesUnversionedOpen {
				chev = "chevron-down"
			}
			widgets.Icon(c, chev, 11.5, p.Tx3)
			if widgets.TriCheck(c, p, uvState, "暂存未跟踪文件") {
				target := uvState != 1
				for _, d := range unversioned {
					d.Staged = target
				}
			}
			ui.Text(c, i18n.L("未跟踪文件", "Unversioned Files")).FontSize(12).FontWeight(600).TextColor(p.Tx2).SingleLine().Shrink(0)
			ui.Text(c, fmt.Sprintf(i18n.L("%d 文件", "%d files"), len(unversioned))).FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
		})
		if uvRow.Clicked() {
			s.ChangesUnversionedOpen = !s.ChangesUnversionedOpen
		}
		if s.ChangesUnversionedOpen {
			limit := min(len(unversioned), 100)
			for _, df := range unversioned[:limit] {
				renderChangesFileRow(c, p, s, df, 24, true)
			}
			if len(unversioned) > limit {
				ui.Text(c, fmt.Sprintf(i18n.L("… 还有 %d 个未跟踪文件", "… and %d more unversioned files"), len(unversioned)-limit)).
					FontSize(11).TextColor(p.Tx3).Padding(4, 24)
			}
		}
	}
}

func preCommitTestLabel(s *state.AppState) string {
	pr := s.ActiveProject()
	if pr == nil {
		return i18n.L("提交前运行测试", "Run tests before commit")
	}
	switch strings.ToLower(pr.LangID) {
	case "java":
		return i18n.L("提交前运行 mvn/gradle test", "Run Java tests before commit")
	case "go":
		return i18n.L("提交前运行 go test ./...", "Run go test before commit")
	case "ts":
		return i18n.L("提交前运行 npm test", "Run npm test before commit")
	case "python":
		return i18n.L("提交前运行 pytest", "Run pytest before commit")
	default:
		return i18n.L("提交前运行测试", "Run tests before commit")
	}
}

func buildSmartCommitMsg(diffs []*state.DiffFile) string {
	var list []*state.DiffFile
	for _, d := range diffs {
		if d.Staged {
			list = append(list, d)
		}
	}
	if len(list) == 0 {
		list = diffs
	}
	if len(list) == 0 {
		return "chore: update project files"
	}
	var names []string
	var bullets []string
	for i, d := range list {
		if i < 3 {
			names = append(names, filepath.Base(d.Path))
		}
		if i < 6 {
			bullets = append(bullets, fmt.Sprintf("- [%s] %s (+%d/-%d)", d.Status, d.Path, d.Added, d.Removed))
		}
	}
	scope := filepath.Base(filepath.Dir(list[0].Path))
	if list[0].RepoName != "" {
		scope = list[0].RepoName
	} else if scope == "." || scope == "/" {
		scope = "core"
	}
	header := fmt.Sprintf("chore(%s): update %s", scope, strings.Join(names, ", "))
	if len(list) > 3 {
		header += fmt.Sprintf(" (+%d more)", len(list)-3)
	}
	return header + "\n\n" + strings.Join(bullets, "\n")
}

func renderChangesCustomGroup(c *ui.Context, p theme.Palette, s *state.AppState, key, title, icon string, icCol ui.Color, list []*state.DiffFile) {
	if len(list) == 0 {
		return
	}
	staged := 0
	for _, d := range list {
		if d.Staged {
			staged++
		}
	}
	st := 0
	if staged == len(list) {
		st = 1
	} else if staged > 0 {
		st = 2
	}
	collapsed := s.ChangesCollapsedDirs[key]
	row := ui.ButtonBase(c).Height(25).FillWidth().Padding(0, 8, 0, 12).
		Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(title)
	if row.Hovered() {
		row.Background(p.BgHover)
	}
	row.Children(func() {
		if widgets.TriCheck(c, p, st, "暂存分组 "+title) {
			target := st != 1
			for _, d := range list {
				d.Staged = target
			}
		}
		chev := "chevron-down"
		if collapsed {
			chev = "chevron-right"
		}
		widgets.Icon(c, chev, 11, p.Tx3)
		widgets.Icon(c, icon, 13, icCol)
		ui.Text(c, title).FontSize(12).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		ui.Text(c, fmt.Sprint(len(list))).FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
	})
	if row.Clicked() {
		if s.ChangesCollapsedDirs == nil {
			s.ChangesCollapsedDirs = map[string]bool{}
		}
		s.ChangesCollapsedDirs[key] = !collapsed
	}
	if !collapsed {
		sorted := append([]*state.DiffFile{}, list...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
		for _, df := range sorted {
			renderChangesFileRow(c, p, s, df, 24, true)
		}
	}
}

func topModuleOf(relPath string) string {
	parts := strings.Split(filepath.ToSlash(relPath), "/")
	if len(parts) <= 1 {
		return i18n.L("根目录", "Root")
	}
	if len(parts) >= 3 && (parts[0] == "internal" || parts[0] == "src" || parts[0] == "pkg" || parts[0] == "cmd") {
		return parts[0] + "/" + parts[1]
	}
	return parts[0]
}

func collapseChangesGroups(s *state.AppState, diffs []*state.DiffFile) {
	if s.ChangesCollapsedDirs == nil {
		s.ChangesCollapsedDirs = map[string]bool{}
	}
	switch s.ChangesTreeMode {
	case "repo":
		for _, d := range diffs {
			if d.RepoName != "" {
				s.ChangesCollapsedDirs["repo:"+d.RepoName] = true
			}
		}
		s.ChangesUnversionedOpen = false
	case "changelist":
		s.ChangesCollapsedDirs["cl:staged"] = true
		s.ChangesCollapsedDirs["cl:unstaged"] = true
	case "status":
		s.ChangesCollapsedDirs["st:M"] = true
		s.ChangesCollapsedDirs["st:A"] = true
		s.ChangesCollapsedDirs["st:D"] = true
	case "module":
		for _, d := range diffs {
			s.ChangesCollapsedDirs["mod:"+topModuleOf(d.Path)] = true
		}
	default:
		paths := make([]string, len(diffs))
		for i, d := range diffs {
			paths[i] = d.Path
		}
		var mark func(list []*state.CompactedTreeNode)
		mark = func(list []*state.CompactedTreeNode) {
			for _, n := range list {
				if n.IsDir {
					s.ChangesCollapsedDirs[n.FullPath] = true
					mark(n.Children)
				}
			}
		}
		mark(state.BuildFileTree(paths))
	}
}

func renderChangesFileRow(c *ui.Context, p theme.Palette, s *state.AppState, df *state.DiffFile, padL float32, showDir bool) {
	sel := s.DiffSelected == df.Path
	row := ui.ButtonBase(c).Height(25).FillWidth().Padding(0, 8, 0, padL).
		Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("变更 " + df.Path)
	if sel {
		row.Background(p.AccentSoft)
	} else if row.Hovered() {
		row.Background(p.BgHover)
	}
	stCol := p.VcsMod
	if df.Status == "A" {
		stCol = p.Green
	} else if df.Status == "D" {
		stCol = p.Red
	}
	row.Children(func() {
		if widgets.TriCheck(c, p, boolCheck(df.Staged), "暂存 "+filepath.Base(df.Path)) {
			df.Staged = !df.Staged
		}
		widgets.Icon(c, fileIconName(df.Path), 13, p.FileIconColor(filepath.Ext(df.Path)))
		nameEl := ui.Text(c, filepath.Base(df.Path)).FontSize(12).TextColor(stCol).SingleLine().Ellipsis("…")
		if showDir {
			dir := filepath.Dir(df.Path)
			if s.ChangesTreeMode == "repo" && !df.Untracked && df.RepoFilePath != "" {
				dir = filepath.Dir(df.RepoFilePath)
			}
			if dir != "." {
				nameEl.Shrink(0).MaxWidth(150)
				ui.Text(c, dir).FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			} else {
				nameEl.Grow(1).MinWidth(0)
			}
		} else {
			nameEl.Grow(1).MinWidth(0)
		}
		ui.Text(c, df.Status).Font("monospace").FontSize(11).FontWeight(600).TextColor(stCol).SingleLine().Shrink(0)
		widgets.DiffStat(c, p, df.Added, df.Removed)
	})
	if row.Clicked() {
		s.DiffSelected = df.Path
		df.Collapsed = false
		s.EnsureDiffLoaded(df)
	}
	if row.RightClicked() {
		d := df
		stageLbl := "暂存此文件"
		if d.Staged {
			stageLbl = "取消暂存此文件"
		}
		s.OpenContextMenu(filepath.Base(d.Path), []state.ContextMenuItem{
			{Icon: "square-check", Label: stageLbl, OnClick: func() { d.Staged = !d.Staged }},
			{Icon: "external-link", Label: "在编辑器中打开", Disabled: d.Status == "D", OnClick: func() { s.OpenFile(d.Path, 1) }},
			{Icon: "message-square-plus", Label: "添加审查评论…", OnClick: func() {
				s.ReviewTargetFile = d.Path
				s.ReviewTargetLine = 27
				s.ReviewDraftText = ""
				s.Modal = state.ModalReviewComment
			}},
			{Sep: true},
			{Icon: "sparkles", Label: "问 Agent 解释此文件改动", Accent: true, OnClick: func() {
				s.AddContext(agent.ContextRef{Kind: "file", Label: filepath.Base(d.Path)})
				s.DraftText = "请解释 " + d.Path + " 的改动原因与潜在影响"
				s.Layout.AgentCollapsed = false
				s.View = "thread"
			}},
			{Icon: "undo-2", Label: "还原此文件改动", Danger: true, OnClick: func() {
				s.Toast("warn", "已还原 "+d.Path+" 的未暂存改动")
			}},
		})
	}
}

func renderDiffScroll(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	ui.Scroll(c).Grow(1).FillWidth().Padding(10).Children(func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			// Narrow split warning banner (F-CH-05)
			if s.Layout.DiffMode == "split" && comp.IDEW < 640 {
				ui.Row(c).FillWidth().Padding(6, 10).Radius(8).Background(p.AccentWeak).Border(1, p.AccentSoft).
					AlignItems(ui.Center).Gap(8).Children(func() {
					widgets.Icon(c, "info", 14, p.Accent)
					ui.Text(c, "当前面板较窄，并排视图已自动折行").FontSize(12).TextColor(p.Tx2).Grow(1)
					if widgets.IconBtn(c, p, "rows-2", i18n.L("改用统一视图", "Switch to Unified View"), 22, p.Tx2, false).Clicked() {
						s.Layout.DiffMode = "unified"
					}
					if widgets.IconBtn(c, p, "maximize-2", i18n.L("最大化变更窗口", "Maximize Changes"), 22, p.Accent, false).Clicked() {
						s.Layout.Maximized = dock.ToolChanges
					}
				})
			}

			// Inline review comments summary bar
			if len(s.ReviewComments) > 0 {
				ui.Row(c).FillWidth().Padding(8, 12).Radius(9).Background(p.AccentSoft).Border(1, p.AccentLine).
					AlignItems(ui.Center).Gap(8).Children(func() {
					widgets.Icon(c, "message-square-text", 14, p.Accent)
					ui.Text(c, fmt.Sprintf("已有 %d 条审查评论待发送给 Agent 修改", len(s.ReviewComments))).FontSize(12).TextColor(p.Tx).Grow(1)
					if widgets.Btn(c, p, widgets.BtnPrimary, 24, "send", "发给 Agent 修改", "").Clicked() {
						var lines []string
						for _, rc := range s.ReviewComments {
							lines = append(lines, fmt.Sprintf("- %s:%d: %s", rc.File, rc.Line, rc.Text))
						}
						s.AddContext(agent.ContextRef{Kind: "git", Label: fmt.Sprintf("审查评论 (%d 条)", len(s.ReviewComments))})
						s.DraftText = "请按以下审查评论修改代码：\n" + strings.Join(lines, "\n")
						s.Layout.AgentCollapsed = false
						s.View = "thread"
						s.Toast("ok", "已将审查评论汇总放入 Agent 输入框")
					}
				})
			}

			filteredDiffs := s.FilteredWorkspaceDiffs()
			for _, df := range filteredDiffs {
				d := df
				c.Key(fmt.Sprintf("dfile-%s-%s", s.Win.Workspace, d.Path))
				if !d.Collapsed && !d.DiffLoaded && (len(filteredDiffs) <= 3 || d.Path == s.DiffSelected) {
					s.EnsureDiffLoaded(d)
				}
				ui.Column(c).FillWidth().Radius(9).Border(1, p.Line).Background(p.BgCode).Clip().Children(func() {
					// .df-head (36px)
					ui.Row(c).Height(36).FillWidth().Padding(0, 8, 0, 10).Background(p.BgElev).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(7).Children(func() {
						chev := "chevron-down"
						if d.Collapsed {
							chev = "chevron-right"
						}
						if widgets.IconBtn(c, p, chev, "折叠差异", 22, p.Tx3, false).Clicked() {
							d.Collapsed = !d.Collapsed
							if !d.Collapsed {
								s.DiffSelected = d.Path
								s.EnsureDiffLoaded(d)
							}
						}
						widgets.Icon(c, fileIconName(d.Path), 14, p.FileIconColor(filepath.Ext(d.Path)))
						ui.Text(c, d.Path).Font("monospace").FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)

						stLabel, stCol := "修改", p.VcsMod
						if d.Status == "A" {
							stLabel, stCol = "新增", p.Green
						} else if d.Status == "D" {
							stLabel, stCol = "删除", p.Red
						}
						widgets.Tag(c, p, stLabel, stCol, stCol.Alpha(0.35), stCol.Alpha(0.10))
						widgets.DiffStat(c, p, d.Added, d.Removed)

						stageIcon := "plus"
						stageTip := i18n.L("暂存此文件", "Stage File")
						stageCol := p.Tx2
						if d.Staged {
							stageIcon = "square-check"
							stageTip = i18n.L("已暂存（点击取消暂存）", "Staged (click to unstage)")
							stageCol = p.Accent
						}
						if widgets.IconBtn(c, p, stageIcon, stageTip, 22, stageCol, d.Staged).Clicked() {
							d.Staged = !d.Staged
						}
						if widgets.IconBtn(c, p, "message-square-plus", "添加审查评论", 22, p.Tx2, false).Clicked() {
							s.ReviewTargetFile = d.Path
							s.ReviewTargetLine = 27
							s.ReviewDraftText = ""
							s.Modal = state.ModalReviewComment
						}
						if d.Status != "D" {
							if widgets.IconBtn(c, p, "external-link", "在编辑器中打开", 22, p.Tx2, false).Clicked() {
								s.OpenFile(d.Path, 1)
							}
						}
					})

					if !d.Collapsed && d.DiffState != nil {
						d.DiffState.Theme = p.EditorTheme()
						d.DiffState.Font = ui.Font{Size: 12}
						d.DiffState.LineHeight = 1.55
						if s.Layout.DiffMode == "unified" || d.Status == "A" || d.Status == "D" {
							d.DiffState.Layout = editor.DiffUnified
						} else {
							d.DiffState.Layout = editor.DiffSplit
						}
						d.DiffState.Wrap = comp.IDEW < 640
						editor.DiffView(c, d.DiffState).FillWidth()

						// Render existing inline review comments for this file
						for _, rc := range s.ReviewComments {
							if rc.File != d.Path {
								continue
							}
							ui.Row(c).FillWidth().Padding(8, 12).Background(p.BgPanel).
								BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Gap(8).AlignItems(ui.Start).Children(func() {
								widgets.Chip(c, p, "message-square-text", fmt.Sprintf("L%d · %s", rc.Line, rc.Author), p.Accent, p.AccentSoft)
								ui.Text(c, rc.Text).FontSize(12.5).TextColor(p.Tx).Grow(1)
							})
						}
					}
				})
			}
		})
	})
}

func dirStageState(diffs []*state.DiffFile, dir string) int {
	prefix := dir + "/"
	total, staged := 0, 0
	for _, d := range diffs {
		if strings.HasPrefix(d.Path, prefix) {
			total++
			if d.Staged {
				staged++
			}
		}
	}
	if total == 0 || staged == 0 {
		return 0
	}
	if staged == total {
		return 1
	}
	return 2
}

func boolCheck(b bool) int {
	if b {
		return 1
	}
	return 0
}

func labelOrEmpty(show bool, s string) string {
	if show {
		return s
	}
	return ""
}
