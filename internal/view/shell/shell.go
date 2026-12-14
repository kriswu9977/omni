package shell

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/runcfg"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/icons"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workspace"
)

// TitleBar renders the exact 42px GoLand/Omni top title bar (F-GL-01).
func TitleBar(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	tb := c.TitleBar()
	leftPad := max(tb.Left+6, float32(12))
	rightPad := max(tb.Right+8, float32(8))

	ui.Row(c).Height(dock.TitleBarHeight).FillWidth().
		Padding(0, rightPad, 0, leftPad).Gap(4).
		Background(p.BgSide).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
		AlignItems(ui.Center).Shrink(0).DragWindow().Children(func() {
		// Omni Brand SVG (18x18)
		ui.Box(c).Size(24, 24).Center().Shrink(0).Children(func() {
			ui.Icon(c, icons.OmniLogo).Size(18, 18).TextColor(p.Accent)
		})

		proj := s.ActiveProject()
		ws := s.ActiveWorkspace()

		// #projectWidget (Project + Workspace selector, or Open Project button when empty)
		if proj != nil {
			pw := ui.ButtonBase(c).Height(28).MaxWidth(240).Padding(0, 8).Radius(7).
				AlignItems(ui.Center).Gap(6).Shrink(1).Cursor(ui.CursorPointer).Label(i18n.L("切换项目与工作区", "Switch Project & Workspace"))
			if pw.Hovered() {
				pw.Background(p.BgHover)
			}
			pw.Children(func() {
				widgets.ProjTile(c, proj.Abbr, proj.Color, 18)
				ui.Text(c, proj.Name).FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
				if ws != nil && ws.Kind != workspace.KindLocal {
					wsIcon := "git-fork"
					if ws.Kind == workspace.KindCloud {
						wsIcon = "cloud"
					}
					ui.Row(c).Height(18).Padding(0, 5).Radius(4).Background(p.AccentSoft).
						AlignItems(ui.Center).Gap(3).Shrink(1).Children(func() {
						widgets.Icon(c, wsIcon, 11, p.Accent)
						ui.Text(c, ws.Name).FontSize(11).TextColor(p.Accent).SingleLine().Ellipsis("…")
					})
				}
				if s.Win.Locked {
					widgets.Icon(c, "lock", 12, p.Yellow)
				}
				widgets.Icon(c, "chevron-down", 13, p.Tx3)
			})
			if pw.Clicked() {
				s.Modal = state.ModalProjectMenu
			}
		} else {
			op := ui.ButtonBase(c).Height(28).Padding(0, 8).Radius(7).
				AlignItems(ui.Center).Gap(6).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("打开项目", "Open Project"))
			if op.Hovered() {
				op.Background(p.BgHover)
			}
			op.Children(func() {
				widgets.Icon(c, "folder-open", 14, p.Accent)
				ui.Text(c, i18n.L("打开项目", "Projects")).FontSize(12.5).FontWeight(500).TextColor(p.Tx).SingleLine()
				widgets.Icon(c, "chevron-down", 13, p.Tx3)
			})
			if op.Clicked() {
				s.ProjectMenuQuery = ""
				s.Modal = state.ModalProjectMenu
			}
		}

		// #branchWidget + IDEA New UI VCS Quick Toolbar (Update ⌘T / Commit ⌘K / Push ⌘⇧K)
		branch := ""
		var curAhead, curBehind int
		for _, b := range s.GitLocal {
			if b.Current {
				branch = b.Name
				curAhead = b.Ahead
				curBehind = b.Behind
				break
			}
		}
		if branch == "" {
			if ws != nil && ws.Branch != "" {
				branch = ws.Branch
			} else if proj != nil && proj.Branch != "" {
				branch = proj.Branch
			}
		}
		hasGit := branch != "" || len(s.GitLocal) > 0 || len(s.GitCommits) > 0 || (proj != nil && len(proj.GitRepos) > 0)
		if proj != nil || hasGit {
			if hasGit {
				if branch == "" {
					branch = "HEAD"
				}
				multiRepo := proj != nil && len(proj.GitRepos) > 1
				var activeRepo *state.GitRepoInfo
				if multiRepo {
					for i := range proj.GitRepos {
						if proj.GitRepos[i].RelPath == s.ActiveGitRepo {
							activeRepo = &proj.GitRepos[i]
							break
						}
					}
					if activeRepo == nil {
						activeRepo = &proj.GitRepos[0]
					}
				}
				bw := ui.ButtonBase(c).Height(28).MaxWidth(240).Padding(0, 8).Radius(7).
					AlignItems(ui.Center).Gap(5).Shrink(1).Cursor(ui.CursorPointer).Label(i18n.L("Git 分支", "Git Branches"))
				if bw.Hovered() {
					bw.Background(p.BgHover)
				}
				bw.Children(func() {
					if multiRepo && activeRepo != nil {
						ui.Box(c).Size(8, 8).Radius(2).Background(ui.Hex(activeRepo.Color)).Shrink(0)
						ui.Text(c, activeRepo.Name+":"+activeRepo.Branch).FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…")
						widgets.Tag(c, p, fmt.Sprintf("+%d", len(proj.GitRepos)-1), p.Accent, p.AccentLine, p.AccentSoft)
					} else {
						widgets.Icon(c, "git-branch", 14, p.Tx2)
						ui.Text(c, branch).FontSize(12.5).TextColor(p.Tx).SingleLine().Ellipsis("…")
						if curBehind > 0 {
							ui.Text(c, fmt.Sprintf("↓%d", curBehind)).Font("monospace").FontSize(10.5).TextColor(p.Accent).SingleLine()
						}
						if curAhead > 0 {
							ui.Text(c, fmt.Sprintf("↑%d", curAhead)).Font("monospace").FontSize(10.5).TextColor(p.Green).SingleLine()
						}
					}
					widgets.Icon(c, "chevron-down", 13, p.Tx3)
				})
				if multiRepo {
					var tipParts []string
					for _, rp := range proj.GitRepos {
						tipParts = append(tipParts, rp.Name+" ("+rp.Branch+")")
					}
					widgets.AttachTooltip(c, p, bw, i18n.L("多仓库 Git：", "Multi-Repo Git: ")+strings.Join(tipParts, " · "))
				}
				if bw.Clicked() {
					s.BranchSubTarget = ""
					s.Modal = state.ModalBranchPopup
				}

				// IDEA Main Toolbar VCS Quick Actions: Update Project (⌘T), Commit (⌘K), Push (⌘⇧K)
				if !comp.CompactSearch {
					if widgets.IconBtn(c, p, "arrow-down-to-line", i18n.L("更新项目 (⌘T)", "Update Project (⌘T)"), 26, p.Tx2, s.Modal == state.ModalGitUpdate).Clicked() {
						s.GitUpdateRebase = fmt.Sprint(s.Settings.Get("git.update")) == "rebase"
						s.Modal = state.ModalGitUpdate
					}
					if s.Layout.IsToolEnabled(dock.ToolChanges) {
						if widgets.IconBtn(c, p, "git-commit-horizontal", i18n.L("提交 (⌘K)", "Commit (⌘K)"), 26, p.Tx2, false).Clicked() {
							s.ActivateTool(dock.ToolChanges, false)
						}
					}
					if widgets.IconBtn(c, p, "arrow-up-from-line", i18n.L("推送 (⌘⇧K)", "Push (⌘⇧K)"), 26, p.Tx2, s.Modal == state.ModalGitPush).Clicked() {
						s.OpenGitPushDialog()
					}
				}
			} else {
				// Non-Git project: IDEA "Enable Version Control" widget
				vb := ui.ButtonBase(c).Height(28).Padding(0, 8).Radius(7).
					AlignItems(ui.Center).Gap(5).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("启用 Git", "Enable Git"))
				if vb.Hovered() {
					vb.Background(p.BgHover)
				}
				vb.Children(func() {
					widgets.Icon(c, "git-branch", 13.5, p.Tx3)
					ui.Text(c, i18n.L("启用 Git…", "Enable Git…")).FontSize(12).TextColor(p.Tx2).SingleLine()
				})
				if vb.Clicked() {
					s.BranchSubTarget = ""
					s.Modal = state.ModalBranchPopup
				}
			}
		}

		ui.Spacer(c)

		// .tb-search (Search Everywhere ⇧⇧)
		sb := ui.ButtonBase(c).Height(28).Padding(0, 6, 0, 10).Radius(8).
			Background(p.BgInput).Border(1, p.Line).AlignItems(ui.Center).Gap(8).
			Shrink(1).Cursor(ui.CursorPointer).Label(i18n.L("随处搜索", "Search Everywhere"))
		if !comp.CompactSearch {
			sb.MinWidth(240).MaxWidth(380)
		}
		if sb.Hovered() {
			sb.Border(1, p.Line2)
		}
		sb.Children(func() {
			widgets.Icon(c, "search", 13.5, p.Tx3)
			if !comp.CompactSearch {
				ui.Text(c, i18n.L("搜索文件、符号、操作与 Agent 线程", "Search files, symbols, actions and threads")).FontSize(12.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
			}
			kbdText := "⇧⇧"
			if s.KeymapScheme == "win" {
				kbdText = "Shift×2"
			}
			widgets.Kbd(c, p, kbdText, false)
		})
		if sb.Clicked() {
			s.SETab = "all"
			s.SEQuery = ""
			s.SESelIdx = 0
			s.Modal = state.ModalSearchEvery
		}

		ui.Spacer(c)

		// Run Configuration Selector + Run / Debug / Stop (hidden when IDE module or both Run/Debug tools are disabled)
		if !s.Layout.IDEDisabled && (s.Layout.IsToolEnabled(dock.ToolRun) || s.Layout.IsToolEnabled(dock.ToolDebug)) {
			rc := s.ActiveRunConfig()
			rcName := i18n.L("添加运行配置", "Add Configuration")
			if rc != nil {
				rcName = rc.Name
			}
			rcBtn := ui.ButtonBase(c).Height(28).MaxWidth(180).Padding(0, 8).Radius(7).
				AlignItems(ui.Center).Gap(5).Shrink(1).Cursor(ui.CursorPointer).Label(i18n.L("运行 / 调试配置", "Run / Debug Configurations"))
			if rcBtn.Hovered() {
				rcBtn.Background(p.BgHover)
			}
			rcBtn.Children(func() {
				ic := "play"
				if rc != nil {
					ic = runcfg.TypeByID(rc.Type).Icon
				}
				if s.DebugActive {
					ic = "bug"
				}
				widgets.Icon(c, ic, 13.5, p.Green)
				ui.Text(c, rcName).FontSize(12.5).TextColor(p.Tx).SingleLine().Ellipsis("…")
				widgets.Icon(c, "chevron-down", 13, p.Tx3)
			})
			if rcBtn.Clicked() {
				s.Modal = state.ModalRunMenu
			}

			projRunning := s.HasRunningRunSessionInProject(s.ProjectID)
			projDebugging := s.HasActiveDebugSessionInProject(s.ProjectID) || (len(s.DebugSessions) == 0 && s.DebugActive)
			if s.Layout.IsToolEnabled(dock.ToolRun) {
				if widgets.IconBtn(c, p, "play", i18n.L("运行当前配置 (⌃R)", "Run Configuration (⌃R)"), 28, p.Green, projRunning).Clicked() {
					s.StartRunConfig(rc)
				}
			}
			if s.Layout.IsToolEnabled(dock.ToolDebug) {
				if widgets.IconBtn(c, p, "bug", i18n.L("调试当前配置 (⌃D)", "Debug Configuration (⌃D)"), 28, p.Green, projDebugging).Clicked() {
					s.StartDebugConfig(rc)
				}
			}
			stopColor := p.Tx3
			if projDebugging || projRunning || s.RunningProc {
				stopColor = p.Red
			}
			if widgets.IconBtn(c, p, "square", i18n.L("停止当前项目进程 (⌘F2)", "Stop Active Project Process (⌘F2)"), 28, stopColor, false).Clicked() {
				s.StopActiveProjectRunAndDebug()
			}

			widgets.VSep(c, p, 18)
		}

		// Layout Controls (Sidebar / Agent / Bottom / IDE / Presets)
		if widgets.IconBtn(c, p, "panel-left", i18n.L("线程侧栏", "Threads Sidebar"), 28, p.Tx2, comp.SidebarW > 0).Clicked() {
			s.ToggleSidebar()
		}
		ideOn := !s.Layout.IDEHidden && s.Layout.HasAnyDockedOpen()
		if !s.Layout.IDEDisabled {
			if widgets.IconBtn(c, p, "bot-message-square", i18n.L("Agent 面板", "Agent Panel"), 28, p.Tx2, comp.AgentW > 0).Clicked() {
				s.SetAgentCollapsed(!s.Layout.AgentCollapsed)
			}
			bottomOn := !s.Layout.IDEHidden && s.Layout.ActiveTool(dock.SideBottom) != ""
			if widgets.IconBtn(c, p, "panel-bottom", i18n.L("底部工具窗口", "Bottom Dock"), 28, p.Tx2, bottomOn).Clicked() {
				if bottomOn {
					s.HideTool(s.Layout.ActiveTool(dock.SideBottom))
				} else if target := s.Layout.PreferredBottomTool(); target != "" {
					s.ActivateTool(target, false)
				}
			}
			if widgets.IconBtn(c, p, "panel-right", i18n.L("IDE 面板", "IDE Panel"), 28, p.Tx2, ideOn).Clicked() {
				s.SetIDEHidden(ideOn)
			}
			if widgets.IconBtn(c, p, "layout-template", i18n.L("布局预设", "Layout Presets"), 28, p.Tx2, s.Modal == state.ModalLayoutMenu).Clicked() {
				if s.Modal == state.ModalLayoutMenu {
					s.Modal = state.ModalNone
				} else {
					s.Modal = state.ModalLayoutMenu
				}
			}
		} else {
			if widgets.IconBtn(c, p, "panel-right", i18n.L("显示/隐藏文件与 Git 面板", "Toggle Files & Git Panel"), 28, p.Tx2, ideOn).Clicked() {
				s.SetIDEHidden(ideOn)
			}
		}

		widgets.VSep(c, p, 18)

		if widgets.IconBtn(c, p, "settings", i18n.L("设置", "Settings"), 28, p.Tx2, s.Modal == state.ModalSettings).Clicked() {
			if s.Modal == state.ModalSettings {
				s.Modal = state.ModalNone
			} else {
				s.Modal = state.ModalSettings
			}
		}
	})
}

// Sidebar renders the Codex-style left navigation and project-grouped threads (F-TH-01).
func Sidebar(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	if comp.SidebarW <= 0 {
		return
	}
	_, _, unreadInbox := s.Counts()

	c.Key("body-sidebar")
	ui.Column(c).Width(comp.SidebarW).FillHeight().Background(p.BgSide).
		BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
		// Top Nav
		ui.Column(c).Padding(8, 8, 4, 8).Gap(1).Shrink(0).Children(func() {
			navRow := func(id, iconName, label, kbd string, count int, onClick func()) {
				active := s.View == id
				row := ui.ButtonBase(c).Height(32).FillWidth().Padding(0, 10).Radius(8).
					AlignItems(ui.Center).Gap(9).Cursor(ui.CursorPointer).Label(label)
				fg := p.Tx2
				if active {
					row.Background(p.BgActive)
					fg = p.Tx
				} else if row.Hovered() {
					row.Background(p.BgHover)
					fg = p.Tx
				}
				row.Children(func() {
					widgets.Icon(c, iconName, 16, fg)
					ui.Text(c, label).FontSize(13).TextColor(fg).SingleLine().Grow(1)
					if count > 0 {
						ui.Box(c).Height(18).MinWidth(18).Padding(0, 5).Radius(9).Background(p.Accent).Center().Shrink(0).Children(func() {
							ui.Text(c, fmt.Sprint(count)).FontSize(11).FontWeight(600).TextColor(p.White).SingleLine()
						})
					} else if kbd != "" {
						widgets.Kbd(c, p, kbd, false)
					}
				})
				if row.Clicked() {
					onClick()
				}
			}

			newKbd := "⌘N"
			if s.KeymapScheme == "win" {
				newKbd = "Ctrl+Alt+N"
			}
			navRow("newthread", "square-pen", i18n.L("新建线程", "New Thread"), newKbd, 0, func() {
				s.ToggleNavView("newthread")
			})
			navRow("automations", "calendar-clock", i18n.L("自动化", "Automations"), "", unreadInbox, func() {
				s.ToggleNavView("automations")
			})
			navRow("workflows", "workflow", i18n.L("工作流", "Workflows"), "", 0, func() {
				s.ToggleNavView("workflows")
			})
			navRow("extensions", "sparkles", i18n.L("技能与 MCP", "Skills & MCP"), "", 0, func() {
				s.ToggleNavView("extensions")
			})
		})

		// Projects Section Header with direct IDEA Open… + Get from VCS… buttons
		ui.Row(c).Padding(12, 10, 4, 18).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, i18n.L("项目", "Projects")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).SingleLine()
			ui.Spacer(c)
			if widgets.IconBtn(c, p, "folder-open", i18n.L("打开本地目录…", "Open Local Folder…"), 22, p.Tx3, false).Clicked() {
				s.ChooseAndOpenLocalProject()
			}
			if widgets.IconBtn(c, p, "git-branch", i18n.L("从 VCS 获取 (Clone)…", "Get from VCS (Clone)…"), 22, p.Tx3, false).Clicked() {
				s.OpenProjTab = "git"
				s.CloneError = ""
				s.Modal = state.ModalOpenProject
			}
		})

		// Scrollable Project -> Threads Tree
		ui.Scroll(c).Grow(1).FillWidth().Padding(0, 8, 12, 8).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				if len(s.Projects) == 0 {
					ui.Column(c).FillWidth().Padding(14, 10).Gap(8).AlignItems(ui.Center).Children(func() {
						widgets.Icon(c, "folder-git-2", 22, p.Tx3)
						ui.Text(c, i18n.L("尚未打开项目", "No project open")).FontSize(12.5).TextColor(p.Tx2)
						ui.Row(c).Gap(6).Children(func() {
							if widgets.Btn(c, p, widgets.BtnPrimary, 26, "folder-open", i18n.L("打开…", "Open…"), "").Clicked() {
								s.ChooseAndOpenLocalProject()
							}
							if widgets.Btn(c, p, widgets.BtnDefault, 26, "git-branch", i18n.L("从 VCS 获取…", "Get from VCS…"), "").Clicked() {
								s.OpenProjTab = "git"
								s.CloneError = ""
								s.Modal = state.ModalOpenProject
							}
						})
					})
				}
				for _, proj := range s.Projects {
					pr := proj
					c.Key("sb-proj-" + pr.ID)
					expanded := s.ExpandedProjs[pr.ID]
					isCurProj := pr.ID == s.ProjectID

					// Collect top-level non-archived threads and group child attempts directly beneath their parent
					var topThreads []*state.Thread
					childrenByParent := map[string][]*state.Thread{}
					hasLive := false
					for _, th := range s.Threads {
						if th.Project == pr.ID && !th.Archived {
							if th.Status == "running" || th.Status == "approval" {
								hasLive = true
							}
							if th.ParentID != "" {
								childrenByParent[th.ParentID] = append(childrenByParent[th.ParentID], th)
							} else {
								topThreads = append(topThreads, th)
							}
						}
					}
					sort.SliceStable(topThreads, func(i, j int) bool {
						if topThreads[i].Pinned != topThreads[j].Pinned {
							return topThreads[i].Pinned
						}
						return false
					})
					var threads []*state.Thread
					for _, top := range topThreads {
						threads = append(threads, top)
						threads = append(threads, childrenByParent[top.ID]...)
					}

					ui.Column(c).FillWidth().Children(func() {
						// Project Header Row
						head := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 4, 0, 6).Radius(7).
							AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label("项目 " + pr.Name)
						if head.Hovered() {
							head.Background(p.BgHover)
						}
						head.Children(func() {
							chev := "chevron-right"
							if expanded {
								chev = "chevron-down"
							}
							widgets.Icon(c, chev, 13, p.Tx3)
							widgets.ProjTile(c, pr.Abbr, pr.Color, 18)
							nameEl := ui.Text(c, pr.Name).FontSize(13).SingleLine().Ellipsis("…").Grow(1)
							if isCurProj {
								nameEl.TextColor(p.Tx).FontWeight(600)
							} else {
								nameEl.TextColor(p.Tx2)
							}
							if !expanded && hasLive {
								widgets.StatusDot(c, p, "running")
							}
							if head.Hovered() {
								if widgets.IconBtn(c, p, "square-pen", "在 "+pr.Name+" 中新建线程", 22, p.Tx2, false).Clicked() {
									s.SwitchToProject(pr.ID)
									s.View = "newthread"
								}
							}
						})
						if head.Clicked() {
							if !isCurProj {
								s.SwitchToProject(pr.ID)
								s.ExpandedProjs[pr.ID] = true
							} else {
								s.ExpandedProjs[pr.ID] = !expanded
							}
						}

						// Threads under project
						if expanded {
							ui.Column(c).FillWidth().Padding(1, 0, 4, 14).Gap(1).Children(func() {
								if len(threads) == 0 {
									ui.Text(c, i18n.L("暂无线程", "No threads yet")).FontSize(12).TextColor(p.Tx3).Padding(4, 10)
								}
								for _, th := range threads {
									t := th
									c.Key("sb-th-" + t.ID)
									active := s.View == "thread" && s.ThreadID == t.ID
									wsHere := t.Workspace == s.Win.Workspace

									padL := float32(8)
									if t.ParentID != "" {
										padL = 22
									}
									row := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 8, 0, padL).Radius(7).
										AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(t.Title)
									fg := p.Tx2
									if active {
										row.Background(p.BgActive)
										fg = p.Tx
									} else if row.Hovered() {
										row.Background(p.BgHover)
										fg = p.Tx
									}
									if wsHere {
										row.BorderWidth(0, 0, 0, 2).BorderColor(p.Accent)
									}
									row.Children(func() {
										widgets.StatusDot(c, p, t.Status)
										if t.SubagentType != "" {
											widgets.Tag(c, p, t.SubagentType, p.Purple, p.Purple.Alpha(0.32), p.Purple.Alpha(0.12))
										}
										if t.Pinned {
											widgets.Icon(c, "pin", 11, p.Tx3)
										}
										titleEl := ui.Text(c, t.Title).FontSize(12.5).TextColor(fg).SingleLine().Ellipsis("…").Grow(1)
										if t.Unread {
											titleEl.FontWeight(600).TextColor(p.Tx)
										}
										if t.Status == "approval" {
											ui.Box(c).Height(18).Padding(0, 5).Radius(5).Background(p.Yellow.Alpha(0.16)).Center().Shrink(0).Children(func() {
												ui.Text(c, i18n.L("待批准", "Approval")).FontSize(10.5).TextColor(p.Yellow).SingleLine()
											})
										} else if t.Added > 0 || t.Removed > 0 {
											widgets.DiffStat(c, p, t.Added, t.Removed)
										}
										ui.Text(c, t.TimeLabel).FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
									})
									if row.Clicked() {
										s.OpenThread(t.ID)
									}
									if row.RightClicked() {
										s.OpenThreadContextMenu(t)
									}
								}
							})
						}
					})
				}

				if closedRecent := s.ClosedRecentProjects(); len(closedRecent) > 0 {
					ui.Row(c).FillWidth().Padding(10, 6, 3, 10).AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.L("近期打开", "Recent")).FontSize(11).FontWeight(600).TextColor(p.Tx3).SingleLine().Grow(1)
						if widgets.IconBtn(c, p, "trash-2", i18n.L("清空近期项目", "Clear Recent Projects"), 18, p.Tx3, false).Clicked() {
							s.ClearRecentProjects()
						}
					})
					limit := len(closedRecent)
					if limit > 8 {
						limit = 8
					}
					for _, item := range closedRecent[:limit] {
						rp := item
						c.Key("sb-recent-" + rp.Path)
						row := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 4, 0, 8).Radius(7).
							AlignItems(ui.Center).Justify(ui.Start).Gap(7).Cursor(ui.CursorPointer).Label(i18n.L("近期项目 ", "Recent ") + rp.Name)
						if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							widgets.ProjTile(c, rp.Abbr, rp.Color, 17)
							ui.Column(c).Grow(1).MinWidth(0).Children(func() {
								ui.Text(c, rp.Name).FontSize(12.5).TextColor(p.Tx2).SingleLine().Ellipsis("…")
							})
							if rp.Pinned {
								widgets.Icon(c, "pin", 11, p.Accent)
							}
							if row.Hovered() {
								if widgets.IconBtn(c, p, "x", i18n.L("从近期列表移除", "Remove from Recent"), 18, p.Tx3, false).Clicked() {
									s.RemoveRecentProject(rp.Path)
								}
							}
						})
						if row.Clicked() {
							if err := s.OpenLocalProject(rp.Path); err != nil {
								s.Toast("err", err.Error())
							}
						}
						if row.RightClicked() {
							s.OpenContextMenu(rp.Name, []state.ContextMenuItem{
								{Icon: "folder-open", Label: i18n.L("打开项目", "Open Project"), OnClick: func() {
									if err := s.OpenLocalProject(rp.Path); err != nil {
										s.Toast("err", err.Error())
									}
								}},
								{Icon: "pin", Label: i18n.L("固定 / 取消固定", "Pin / Unpin"), Checked: rp.Pinned, OnClick: func() {
									s.TogglePinRecentProject(rp.Path)
								}},
								{Sep: true},
								{Icon: "trash-2", Label: i18n.L("从近期列表移除", "Remove from Recent"), Danger: true, OnClick: func() {
									s.RemoveRecentProject(rp.Path)
								}},
							})
						}
					}
				}
			})
		})
	})
}

// AgentRail renders the 44px collapsed Agent shortcut rail (F-GL-07).
func AgentRail(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	if comp.RailW <= 0 {
		return
	}
	_, _, unread := s.Counts()
	c.Key("body-agent-rail")
	ui.Column(c).Width(dock.AgentRailWidth).FillHeight().Padding(8, 0).Gap(4).
		Background(p.BgSide).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		if widgets.IconBtn(c, p, "panel-left-open", "展开 Agent 面板", 32, p.Accent, true).Clicked() {
			s.SetAgentCollapsed(false)
		}
		ui.Box(c).Size(20, 1).Background(p.Line2).Margin(4, 0)

		railBtn := func(iconName, label string, badge int, onClick func()) {
			b := ui.ButtonBase(c).Size(32, 32).Radius(8).Center().Cursor(ui.CursorPointer).Label(label)
			if b.Hovered() {
				b.Background(p.BgHover)
			}
			b.Children(func() {
				widgets.Icon(c, iconName, 17, p.Tx2)
				if badge > 0 {
					ui.Box(c).Height(14).MinWidth(14).Padding(0, 3).Radius(7).Background(p.Accent).
						Absolute().Top(1).Right(1).Center().Children(func() {
						ui.Text(c, fmt.Sprint(badge)).FontSize(9).FontWeight(600).TextColor(p.White).SingleLine()
					})
				}
			})
			if b.Clicked() {
				onClick()
			}
			widgets.AttachTooltipSide(c, p, b, label, ui.AnchorEnd, ui.AnchorStart)
		}
		railBtn("square-pen", i18n.L("新建线程", "New Thread"), 0, func() { s.OpenNavView("newthread") })
		railBtn("calendar-clock", i18n.L("自动化", "Automations"), unread, func() { s.OpenNavView("automations") })
		railBtn("workflow", i18n.L("工作流", "Workflows"), 0, func() { s.OpenNavView("workflows") })
		railBtn("sparkles", i18n.L("技能与 MCP", "Skills & MCP"), 0, func() { s.OpenNavView("extensions") })

		// Live threads quick icons
		var live []*state.Thread
		for _, th := range s.Threads {
			if !th.Archived && (th.Status == "running" || th.Status == "approval") {
				live = append(live, th)
			}
		}
		if len(live) > 0 {
			ui.Box(c).Size(20, 1).Background(p.Line2).Margin(4, 0)
			for i, th := range live {
				if i >= 6 {
					break
				}
				t := th
				pr := s.ProjectByID(t.Project)
				if pr == nil {
					continue
				}
				b := ui.ButtonBase(c).Size(32, 32).Radius(8).Center().Cursor(ui.CursorPointer).Label(t.Title)
				if b.Hovered() {
					b.Background(p.BgHover)
				}
				b.Children(func() {
					widgets.ProjTile(c, pr.Abbr, pr.Color, 22)
					dotCol := p.Accent
					if t.Status == "approval" {
						dotCol = p.Yellow
					}
					ui.Box(c).Size(8, 8).Radius(4).Background(dotCol).Border(1.5, p.BgSide).Absolute().Bottom(3).Right(3)
				})
				if b.Clicked() {
					s.SetAgentCollapsed(false)
					s.OpenThread(t.ID)
				}
				widgets.AttachTooltipSide(c, p, b, pr.Name+" · "+t.Title, ui.AnchorEnd, ui.AnchorStart)
			}
		}

		ui.Spacer(c)
	})
}

// RightStripe renders the 42px sticky right tool window stripe grouped by dock side.
func RightStripe(c *ui.Context, p theme.Palette, s *state.AppState) {
	if !s.Layout.HasAnyEnabledTool() {
		return
	}
	c.Key("body-right-stripe")
	ui.Column(c).Width(dock.ToolStripeWidth).FillHeight().Padding(6, 0).Gap(2).
		Background(p.BgSide).BorderWidth(0, 0, 0, 1).BorderColor(p.Line).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		stripeBtn := func(id dock.ToolID) {
			if !s.Layout.IsToolEnabled(id) {
				return
			}
			meta := dock.Meta(id)
			active := s.Layout.IsToolVisible(id)
			live := (id == dock.ToolDebug && s.DebugActive) || (id == dock.ToolRun && s.HasRunningRunSession())

			tip := meta.Title
			if meta.Shortcut != "" {
				tip += " (" + meta.Shortcut + ")"
			}
			c.Key("stripe-" + string(id))
			b := ui.ButtonBase(c).Size(32, 32).Radius(8).Center().Cursor(ui.CursorPointer).Label(tip)
			fg := p.Tx2
			if active {
				b.Background(p.AccentSoft)
				fg = p.Accent
			} else if b.Hovered() {
				b.Background(p.BgHover)
				fg = p.Tx
			}
			if live {
				fg = p.Green
			}
			b.Children(func() {
				widgets.Icon(c, meta.Icon, 17, fg)
				if id == dock.ToolChanges {
					if diffCount := len(s.WorkspaceDiffs()); diffCount > 0 {
						badgeText := fmt.Sprint(diffCount)
						if diffCount > 99 {
							badgeText = "99+"
						}
						ui.Box(c).Height(13).MinWidth(14).Padding(0, 3).Radius(6.5).Background(p.Accent).
							Absolute().Top(0).Right(0).Center().Children(func() {
							ui.Text(c, badgeText).FontSize(8.5).FontWeight(600).TextColor(p.White).SingleLine()
						})
					}
				} else if live {
					ui.Box(c).Size(8, 8).Radius(4).Background(p.Green).Absolute().Top(3).Right(3)
				}
			})
			if b.Clicked() {
				s.ActivateTool(id, true)
			}
			widgets.AttachTooltipSide(c, p, b, tip, ui.AnchorStart, ui.AnchorEnd)
		}

		// Group 1: Main dock tools
		for _, id := range s.Layout.Docks[dock.SideMain] {
			stripeBtn(id)
		}

		// Group 2: Side & Float tools (if any enabled)
		var sideTools []dock.ToolID
		for _, id := range s.Layout.Docks[dock.SideRight] {
			if s.Layout.IsToolEnabled(id) {
				sideTools = append(sideTools, id)
			}
		}
		for _, id := range s.Layout.Docks[dock.SideFloat] {
			if s.Layout.IsToolEnabled(id) {
				sideTools = append(sideTools, id)
			}
		}
		if len(sideTools) > 0 {
			ui.Box(c).Size(20, 1).Background(p.Line2).Margin(4, 0)
			for _, id := range sideTools {
				stripeBtn(id)
			}
		}

		ui.Spacer(c)

		// Group 3: Bottom dock tools
		for _, id := range s.Layout.Docks[dock.SideBottom] {
			stripeBtn(id)
		}

		ui.Box(c).Size(20, 1).Background(p.Line2).Margin(4, 0)

		stripeAction := func(key, iconName, tip string, active bool, onClick func()) {
			c.Key(key)
			b := ui.ButtonBase(c).Size(32, 32).Radius(8).Center().Cursor(ui.CursorPointer).Label(tip)
			fg := p.Tx2
			if active {
				b.Background(p.AccentSoft)
				fg = p.Accent
			} else if b.Hovered() {
				b.Background(p.BgHover)
				fg = p.Tx
			}
			b.Children(func() {
				widgets.Icon(c, iconName, 16, fg)
			})
			if b.Clicked() {
				onClick()
			}
			widgets.AttachTooltipSide(c, p, b, tip, ui.AnchorStart, ui.AnchorEnd)
		}

		extOn := !s.Layout.AgentCollapsed && s.View == "extensions"
		stripeAction("stripe-extensions", "sparkles", i18n.L("技能与 MCP", "Skills & MCP"), extOn, func() {
			s.ToggleNavView("extensions")
		})
		stripeAction("stripe-cheatsheet", "keyboard", i18n.L("快捷键速查", "Keymap Cheatsheet"), s.Modal == state.ModalCheatsheet, func() {
			if s.Modal == state.ModalCheatsheet {
				s.Modal = state.ModalNone
			} else {
				s.Modal = state.ModalCheatsheet
			}
		})
	})
}

// StatusBar renders the 26px bottom bar with exact narrow-window priority collapse (F-GL-04).
func StatusBar(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	running, appr, unread := s.Counts()
	proj := s.ActiveProject()
	ws := s.ActiveWorkspace()

	ui.Row(c).Height(dock.StatusBarHeight).FillWidth().Padding(0, 6).Gap(2).
		Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		sbBtn := func(label string, fg ui.Color, onClick func(), content func()) {
			b := ui.ButtonBase(c).Height(21).Padding(0, 6).Radius(5).
				AlignItems(ui.Center).Gap(5).Shrink(0).Cursor(ui.CursorPointer).Label(label)
			if b.Hovered() {
				b.Background(p.BgHover)
			}
			b.Children(content)
			if b.Clicked() && onClick != nil {
				onClick()
			}
			widgets.AttachTooltip(c, p, b, label)
		}

		// 1. Breadcrumb (shrinks first; kept visible as File Viewer shortcut even when heavy IDE is disabled)
		if proj != nil {
			activeFile := ""
			if ws != nil && ws.IDE != nil {
				activeFile = ws.IDE.ActiveFile
			}
			crumb := ui.ButtonBase(c).Height(21).Padding(0, 6).Radius(5).
				AlignItems(ui.Center).Gap(5).Shrink(1).MinWidth(60).Cursor(ui.CursorPointer).Label("当前文件路径")
			if crumb.Hovered() {
				crumb.Background(p.BgHover)
			}
			crumb.Children(func() {
				widgets.ProjTile(c, proj.Abbr, proj.Color, 14)
				label := proj.Name
				if activeFile != "" {
					label += " › " + filepath.Base(activeFile)
				}
				ui.Text(c, label).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…")
			})
			if crumb.Clicked() {
				s.ActivateTool(dock.ToolEditor, false)
			}
		}

		// 2. Running Agents
		if running > 0 {
			sbBtn("运行中 Agent", p.Accent, func() {
				for _, th := range s.Threads {
					if !th.Archived && th.Status == "running" {
						s.Layout.AgentCollapsed = false
						s.OpenThread(th.ID)
						break
					}
				}
			}, func() {
				widgets.StatusDot(c, p, "running")
				ui.Text(c, fmt.Sprintf("%d 个 Agent 运行中", running)).FontSize(11.5).TextColor(p.Tx2).SingleLine()
			})
		}

		// 3. Pending Approvals
		if appr > 0 {
			sbBtn("待批准请求", p.Yellow, func() {
				for _, th := range s.Threads {
					if !th.Archived && th.Status == "approval" {
						s.Layout.AgentCollapsed = false
						s.OpenThread(th.ID)
						break
					}
				}
			}, func() {
				widgets.Icon(c, "shield-alert", 12.5, p.Yellow)
				ui.Text(c, fmt.Sprintf("%d 个请求待批准", appr)).FontSize(11.5).TextColor(p.Yellow).SingleLine()
			})
		}

		// 3b. Background Workspace Processes (F-WS-11; hidden when IDE module is disabled)
		if !s.Layout.IDEDisabled {
			for _, bgWS := range s.BackgroundProcesses() {
				bw := bgWS
				sbBtn("后台工作区 "+string(bw.ID), p.Green, func() {
					s.SwitchWorkspace(bw.ID)
				}, func() {
					ic := "play"
					if bw.IDE.Debugging {
						ic = "bug"
					}
					widgets.Icon(c, ic, 12, p.Green)
					ui.Text(c, fmt.Sprintf("后台：%s › %s · %s", bw.Project, bw.Name, bw.IDE.RunningProc)).FontSize(11.5).TextColor(p.Green).SingleLine().Ellipsis("…")
				})
			}
		}

		// 4. Next Automation (only when an enabled automation exists)
		if comp.StatusLevel < 2 {
			for _, a := range s.Automations {
				if a.Enabled {
					sbBtn(i18n.L("下次自动化", "Next Automation"), p.Tx2, func() {
						s.OpenNavView("automations")
					}, func() {
						widgets.Icon(c, "calendar-clock", 12.5, p.Tx3)
						ui.Text(c, i18n.L("下次自动化 ", "Next: ")+a.NextText+" · "+a.Name).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…")
					})
					break
				}
			}
		}

		ui.Spacer(c)

		// 5. Active Run / Debugger (only when IDE module enabled)
		if !s.Layout.IDEDisabled {
			if s.HasRunningRunSession() && s.Layout.IsToolEnabled(dock.ToolRun) {
				if rs := s.ActiveRunSession(); rs != nil {
					sbBtn(i18n.L("运行状态", "Running"), p.Green, func() { s.ActivateTool(dock.ToolRun, false) }, func() {
						widgets.Icon(c, "play", 12, p.Green)
						ui.Text(c, i18n.L("运行中 · ", "Running · ")+rs.ConfigName).FontSize(11.5).TextColor(p.Green).SingleLine().Ellipsis("…")
					})
				}
			}
			if s.DebugActive && s.Layout.IsToolEnabled(dock.ToolDebug) {
				sbBtn(i18n.L("调试状态", "Debugger"), p.Green, func() { s.ActivateTool(dock.ToolDebug, false) }, func() {
					widgets.Icon(c, "bug", 12.5, p.Green)
					ui.Text(c, fmt.Sprintf(i18n.L("调试中 · 行 %d", "Debugging · L%d"), s.DebugLine)).FontSize(11.5).TextColor(p.Green).SingleLine()
				})
			}
		}

		// 6. Current Agent & Current Model (separated clickable status pills)
		prov := s.ProviderByID(s.ActiveProv)
		if prov != nil {
			if comp.StatusLevel < 2 {
				sbBtn(i18n.L("切换 Agent", "Switch Agent"), p.Tx2, func() {
					s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored = s.PointerX, s.PointerY, s.PointerValid
					s.Modal = state.ModalAgentMenu
				}, func() {
					widgets.PvDot(c, prov.Letter, prov.Color, 14)
					ui.Text(c, prov.Name).FontSize(11.5).TextColor(p.Tx2).SingleLine()
				})
			}
			sbBtn(i18n.L("切换模型", "Switch Model"), p.Tx2, func() {
				s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored = s.PointerX, s.PointerY, s.PointerValid
				s.Modal = state.ModalModelMenu
			}, func() {
				if comp.StatusLevel >= 2 {
					widgets.PvDot(c, prov.Letter, prov.Color, 14)
				}
				ui.Text(c, s.ModelLabel(s.ActiveProv, s.ActiveModel)).FontSize(11.5).TextColor(p.Tx).SingleLine()
			})
		}

		// 7. Cursor position + Encoding/Indent (hidden when IDE disabled or StatusLevel >= 1)
		if !s.Layout.IDEDisabled && ws != nil && ws.IDE != nil && ws.IDE.ActiveFile != "" {
			ui.Text(c, fmt.Sprintf("%d:%d", max(1, ws.IDE.CursorLine), max(1, ws.IDE.CursorCol+1))).
				FontSize(11.5).TextColor(p.Tx2).Padding(0, 5).SingleLine().Shrink(0)
			if comp.StatusLevel == 0 {
				ui.Text(c, "LF").FontSize(11.5).TextColor(p.Tx3).Padding(0, 4).SingleLine().Shrink(0)
				ui.Text(c, "UTF-8").FontSize(11.5).TextColor(p.Tx3).Padding(0, 4).SingleLine().Shrink(0)
				ui.Text(c, "Tab").FontSize(11.5).TextColor(p.Tx3).Padding(0, 4).SingleLine().Shrink(0)
			}
		}

		// 8. Workspaces Resource Pill (only when workspaces exist)
		if len(s.Workspaces) > 0 {
			sbBtn(i18n.L("工作区与语言服务", "Workspaces & LSP"), p.Tx2, func() { s.Modal = state.ModalWSResources }, func() {
				widgets.Icon(c, "layers", 12.5, p.Tx3)
				ui.Text(c, fmt.Sprintf(i18n.L("%d 个工作区", "%d Workspaces"), len(s.Workspaces))).FontSize(11.5).TextColor(p.Tx2).SingleLine()
			})
		}

		// 9. Language Service Status (hidden when IDE disabled)
		if !s.Layout.IDEDisabled && proj != nil {
			dotCol := p.Green
			langTxt := proj.Lang
			if !proj.LangReady {
				dotCol = p.Yellow
				langTxt += i18n.L(" · 未安装语言包", " · Lang pack missing")
			}
			sbBtn(i18n.L("语言服务状态", "Language Service"), p.Tx2, func() {
				s.SettingsPage = "langs"
				s.Modal = state.ModalSettings
			}, func() {
				ui.Box(c).Size(7, 7).Radius(3.5).Background(dotCol).Shrink(0)
				ui.Text(c, langTxt).FontSize(11.5).TextColor(p.Tx2).SingleLine()
			})
		}

		// 10. Git Branch
		if ws != nil && ws.Branch != "" {
			sbBtn(i18n.L("状态栏分支", "Git Branch"), p.Tx2, func() {
				s.BranchSubTarget = ""
				s.Modal = state.ModalBranchPopup
			}, func() {
				widgets.Icon(c, "git-branch", 12.5, p.Tx3)
				ui.Text(c, ws.Branch).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…")
			})
		}

		// 11. Keymap (Level >= 1 hides text, keeps icon)
		sbBtn(i18n.L("快捷键方案", "Keymap"), p.Tx2, func() { s.Modal = state.ModalCheatsheet }, func() {
			widgets.Icon(c, "keyboard", 12.5, p.Tx3)
			if comp.StatusLevel == 0 {
				km := "GoLand (macOS)"
				if s.KeymapScheme == "win" {
					km = "GoLand (Win/Linux)"
				}
				ui.Text(c, km).FontSize(11.5).TextColor(p.Tx2).SingleLine()
			}
		})

		// 12. Notifications Bell (always visible)
		sbBtn(i18n.L("通知中心", "Notifications"), p.Tx2, func() { s.Modal = state.ModalNotifications }, func() {
			widgets.Icon(c, "bell", 12.5, p.Tx2)
			if unread > 0 {
				ui.Text(c, fmt.Sprint(unread)).FontSize(10.5).FontWeight(600).TextColor(p.Accent).SingleLine()
			}
		})
	})
}
