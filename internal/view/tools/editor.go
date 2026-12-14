package tools

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/nav"
	"omni/internal/runcfg"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workspace"
)

// EditorView renders Tool Window 1: Project Tree + Multi-tab Native Code Editor + Banners + Blame (F-ED-01~14).
func EditorView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	proj := s.ActiveProject()
	ws := s.ActiveWorkspace()
	if proj == nil || ws == nil || ws.IDE == nil {
		ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
			ToolHeader(c, p, s, comp, dock.ToolEditor, "folder-tree", i18n.L("项目", "Project"), "", nil)
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
				widgets.Icon(c, "folder-git-2", 30, p.Tx3)
				ui.Text(c, i18n.L("尚未打开本地项目", "No Local Project Open")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("打开本地目录或从 Git 克隆仓库，以浏览文件、管理分支与开始编码", "Open a local directory or clone from Git to browse files, manage branches, and code")).FontSize(12).TextColor(p.Tx3)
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
				if len(s.RecentProjects) > 0 {
					ui.Column(c).Width(420).MaxWidth(460).Margin(12, 0, 0, 0).Padding(10).Radius(10).
						Background(p.BgCard).Border(1, p.Line).Gap(4).Children(func() {
						ui.Row(c).FillWidth().Padding(0, 4, 4, 4).AlignItems(ui.Center).Children(func() {
							widgets.Icon(c, "clock", 12, p.Tx3)
							ui.Text(c, fmt.Sprintf(i18n.L("近期打开的项目 (%d)", "Recent Projects (%d)"), len(s.RecentProjects))).
								FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Padding(0, 0, 0, 6).Grow(1)
							if widgets.IconBtn(c, p, "trash-2", i18n.L("清空近期项目", "Clear Recent Projects"), 20, p.Tx3, false).Clicked() {
								s.ClearRecentProjects()
							}
						})
						limit := len(s.RecentProjects)
						if limit > 6 {
							limit = 6
						}
						for _, item := range s.RecentProjects[:limit] {
							rp := item
							c.Key("ed-recent-" + rp.Path)
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
								row := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(5, 7).Radius(7).
									Justify(ui.Start).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(rp.Name)
								if row.Hovered() {
									row.Background(p.BgHover)
								}
								row.Children(func() {
									widgets.ProjTile(c, rp.Abbr, rp.Color, 22)
									ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
										ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
											ui.Text(c, rp.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
											if rp.Branch != "" {
												widgets.Chip(c, p, "git-branch", rp.Branch, p.Tx2, p.BgHover)
											} else if rp.Lang != "" {
												widgets.Tag(c, p, rp.Lang, p.Tx3, p.Line, p.BgSide)
											}
											ui.Spacer(c)
											if rel := state.FormatRelativeTime(rp.LastOpened); rel != "" {
												ui.Text(c, rel).FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
											}
										})
										ui.Text(c, state.ShortProjectPath(rp.Path)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
									})
								})
								if row.Clicked() {
									if err := s.OpenLocalProject(rp.Path); err != nil {
										s.Toast("err", err.Error())
									}
								}
								if widgets.IconBtn(c, p, "x", i18n.L("移除", "Remove"), 20, p.Tx3, false).Clicked() {
									s.RemoveRecentProject(rp.Path)
								}
							})
						}
					})
				}
			})
		})
		return
	}

	sub := proj.Name + " · " + proj.Lang
	headerTitle := i18n.L("项目", "Project")
	if s.Layout.IDEDisabled {
		headerTitle = i18n.L("文件与目录", "Files")
		sub = proj.Name
	}
	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		ToolHeader(c, p, s, comp, dock.ToolEditor, "folder-tree", headerTitle, sub, func() {
			treeIcon := "folder"
			if s.EditorTreeOpen {
				treeIcon = "folder-open"
			}
			if widgets.IconBtn(c, p, treeIcon, i18n.L("显示/隐藏文件树", "Toggle Project Tree"), 24, p.Tx2, s.EditorTreeOpen).Clicked() {
				s.ToggleEditorTree()
			}
			codeTip := i18n.L("收起文件内容区", "Collapse File Viewer")
			if s.EditorCodeCollapsed {
				codeTip = i18n.L("展开文件内容区", "Expand File Viewer")
			}
			if widgets.IconBtn(c, p, "file-code", codeTip, 24, p.Tx2, !s.EditorCodeCollapsed).Clicked() {
				s.ToggleEditorCode()
			}
			if !s.Layout.IDEDisabled {
				if widgets.IconBtn(c, p, "list-tree", i18n.L("文件结构 (⌘F12)", "File Structure (⌘F12)"), 24, p.Tx2, false).Clicked() {
					s.OpenFileStructure()
				}
				if widgets.IconBtn(c, p, "user-round-pen", i18n.L("切换行内 Git Blame", "Toggle Inline Git Blame"), 24, p.Tx2, s.BlameOn).Clicked() {
					s.BlameOn = !s.BlameOn
				}
				if s.BlameOn {
					if widgets.IconBtn(c, p, "git-commit-horizontal", i18n.L("查看当前行 Blame 详情", "Inspect Line Blame"), 24, p.Accent, false).Clicked() {
						s.Modal = state.ModalBlameCard
					}
				}
			}
			if widgets.IconBtn(c, p, "history", i18n.L("最近的文件 (⌘E)", "Recent Files (⌘E)"), 24, p.Tx2, false).Clicked() {
				s.SwitcherIdx = 0
				s.Modal = state.ModalSwitcher
			}
		})

		renderCodeArea := func() {
			// Right Editor Area (.ed-main)
			ui.Column(c).Fill().Background(p.BgCode).MinWidth(140).Children(func() {
				// Tabs bar (34px): horizontally scrollable tab strip + sticky right action cluster
				ui.Row(c).Height(34).FillWidth().Background(p.BgPanel).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Stretch).Shrink(0).Children(func() {
					ui.ScrollHorizontal(c).Grow(1).FillHeight().MinWidth(0).Children(func() {
						ui.Row(c).FillHeight().AlignItems(ui.Stretch).Children(func() {
							for _, rel := range ws.IDE.OpenFiles {
								fp := rel
								active := fp == ws.IDE.ActiveFile
								tab := ui.ButtonBase(c).Height(34).Padding(0, 8, 0, 10).Shrink(0).
									BorderWidth(0, 1, 0, 0).BorderColor(p.Line).
									AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label("标签 " + filepath.Base(fp))
								fg := p.Tx2
								if active {
									tab.Background(p.BgCode).BorderWidth(0, 1, 2, 0).BorderColor(p.Accent)
									fg = p.Tx
								} else if tab.Hovered() {
									tab.Background(p.BgHover)
								}
								tab.Children(func() {
									ext := filepath.Ext(fp)
									if ws.IDE.PinnedFiles != nil && ws.IDE.PinnedFiles[fp] {
										widgets.Icon(c, "pin", 11.5, p.Accent)
									}
									if active && s.ForeignFileWS != "" {
										widgets.Icon(c, "eye", 13, p.Yellow)
									}
									widgets.Icon(c, fileIconName(fp), 13.5, p.FileIconColor(ext))
									ui.Text(c, filepath.Base(fp)).FontSize(12).TextColor(fg).SingleLine()
									if isDiffFile(s, fp) {
										ui.Box(c).Size(6, 6).Radius(3).Background(p.Accent).Shrink(0)
									}
									x := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Cursor(ui.CursorPointer).Label("关闭 " + filepath.Base(fp))
									if x.Hovered() {
										x.Background(p.BgActive)
									}
									x.Children(func() { widgets.Icon(c, "x", 11, p.Tx3) })
									if x.Clicked() {
										closeTab(ws, fp)
										if ws.IDE.ActiveFile == "" {
											s.ForeignFileWS = ""
										}
									}
								})
								if tab.Clicked() {
									ws.IDE.ActiveFile = fp
									s.ForeignFileWS = ""
									s.EnsureEditorState(proj.ID, fp)
								}
								if tab.RightClicked() {
									target := fp
									pinned := ws.IDE.PinnedFiles != nil && ws.IDE.PinnedFiles[target]
									pinLbl := "固定标签页"
									if pinned {
										pinLbl = "取消固定标签页"
									}
									s.OpenContextMenu("标签 · "+filepath.Base(target), []state.ContextMenuItem{
										{Icon: "x", Label: "关闭", OnClick: func() { closeTab(ws, target) }},
										{Icon: "x-circle", Label: "关闭其他标签页", OnClick: func() {
											var kept []string
											for _, f := range ws.IDE.OpenFiles {
												if f == target || (ws.IDE.PinnedFiles != nil && ws.IDE.PinnedFiles[f]) {
													kept = append(kept, f)
												}
											}
											ws.IDE.OpenFiles = kept
											ws.IDE.ActiveFile = target
										}},
										{Icon: "arrow-right-to-line", Label: "关闭右侧标签页", OnClick: func() {
											var kept []string
											found := false
											for _, f := range ws.IDE.OpenFiles {
												if !found || (ws.IDE.PinnedFiles != nil && ws.IDE.PinnedFiles[f]) {
													kept = append(kept, f)
												}
												if f == target {
													found = true
												}
											}
											ws.IDE.OpenFiles = kept
										}},
										{Icon: "trash-2", Label: "关闭全部未固定标签页", OnClick: func() {
											var kept []string
											for _, f := range ws.IDE.OpenFiles {
												if ws.IDE.PinnedFiles != nil && ws.IDE.PinnedFiles[f] {
													kept = append(kept, f)
												}
											}
											ws.IDE.OpenFiles = kept
											if len(kept) > 0 {
												ws.IDE.ActiveFile = kept[0]
											} else {
												ws.IDE.ActiveFile = ""
											}
										}},
										{Sep: true},
										{Icon: "pin", Label: pinLbl, Checked: pinned, OnClick: func() {
											if ws.IDE.PinnedFiles == nil {
												ws.IDE.PinnedFiles = map[string]bool{}
											}
											ws.IDE.PinnedFiles[target] = !pinned
										}},
										{Icon: "copy", Label: i18n.L("复制相对路径", "Copy Relative Path"), OnClick: func() {
											c.WriteClipboard(target)
											s.Toast("ok", i18n.L("已复制路径：", "Copied path: ")+target)
										}},
										{Icon: "copy", Label: i18n.L("复制绝对路径", "Copy Absolute Path"), Disabled: proj.Path == "", OnClick: func() {
											full := filepath.Join(proj.Path, filepath.FromSlash(target))
											c.WriteClipboard(full)
											s.Toast("ok", i18n.L("已复制路径：", "Copied path: ")+full)
										}},
										{Icon: "locate-fixed", Label: i18n.L("在项目目录树中定位", "Select in Project View"), OnClick: func() {
											ws.IDE.ActiveFile = target
											s.LocateActiveFile()
										}},
										{Icon: "folder-open", Label: i18n.L("在 Finder 中显示", "Reveal in Finder"), Disabled: proj.Path == "", OnClick: func() {
											s.RevealInFinder(target)
										}},
										{Sep: true},
										{Icon: "history", Label: i18n.L("查看文件 Git 历史", "Show Git History"), OnClick: func() {
											s.ShowFileGitHistory(target)
										}},
										{Icon: "git-compare", Label: i18n.L("在变更视图中查看差异", "Show Diff in Changes"), Disabled: !isDiffFile(s, target), OnClick: func() {
											s.DiffSelected = target
											s.Layout.Activate(dock.ToolChanges, false)
										}},
									})
								}
							}
						})
					})
					if ws.IDE.ActiveFile != "" && !s.EditorTreeOpen {
						ui.Row(c).Padding(0, 6).AlignItems(ui.Center).Gap(2).BorderWidth(0, 0, 0, 1).BorderColor(p.Line).Shrink(0).Children(func() {
							if widgets.IconBtn(c, p, "locate-fixed", i18n.L("在文件树中定位当前文件", "Select Opened File in Project Tree"), 24, p.Tx2, s.TreeLocatedFile == ws.IDE.ActiveFile && s.TreeLocatedFile != "").Clicked() {
								s.LocateActiveFile()
							}
						})
					}
				})

				// Breadcrumbs (26px) + Detect executable methods & IDEA/GoLand gutter nav markers
				activeFile := ws.IDE.ActiveFile
				var activeEd *editor.State
				var fileRunnables []runcfg.RunnableEntry
				var fileNavMarkers []nav.GutterNavMarker
				isExternalSrc := nav.IsExternalPath(activeFile)
				if activeFile != "" {
					activeEd = s.EnsureEditorState(proj.ID, activeFile)
					if activeEd != nil && activeEd.Buffer != nil {
						if !isExternalSrc && !s.Layout.IDEDisabled {
							navKey := proj.ID + ":" + activeFile + ":" + strconv.FormatUint(activeEd.Buffer.Version(), 10)
							if s.GutterNavKey != navKey || s.FileRunnablesKey != navKey {
								srcText := activeEd.Buffer.String()
								s.GutterNavKey = navKey
								s.FileRunnablesKey = navKey
								s.FileRunnables = runcfg.DetectRunnables(activeFile, srcText, proj.Path)
								s.GutterNavMarkers = nav.ComputeGutterNavMarkers(activeFile, srcText, proj.Files, proj.Path)
							}
							fileRunnables = s.FileRunnables
							fileNavMarkers = s.GutterNavMarkers
						}
					}
					ui.Row(c).Height(26).FillWidth().Padding(0, 12).Gap(4).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
						var parts []string
						if isExternalSrc {
							parts = strings.Split(strings.TrimPrefix(activeFile, nav.ExternalPrefix), "/")
						} else {
							parts = append([]string{proj.Name}, strings.Split(activeFile, "/")...)
						}
						if isExternalSrc {
							widgets.Icon(c, "lock", 11, p.Yellow)
						}
						for i, seg := range parts {
							if i > 0 {
								widgets.Icon(c, "chevron-right", 11, p.Tx3)
							}
							col := p.Tx3
							if i == len(parts)-1 {
								col = p.Tx2
							}
							ui.Text(c, seg).FontSize(11.5).TextColor(col).SingleLine()
						}
						ui.Spacer(c)
						if state.IsMarkdownFile(activeFile) {
							renderMarkdownControls(c, p, s, comp)
						}
						// Live syntax error counter badge right in breadcrumb bar (hidden when IDE disabled)
						if !s.Layout.IDEDisabled && !isExternalSrc && s.DiagErrCount > 0 {
							eb := ui.ButtonBase(c).Height(19).Padding(0, 6).Radius(4).Background(p.Red.Alpha(0.16)).
								AlignItems(ui.Center).Gap(3).Cursor(ui.CursorPointer).Shrink(0).Label("跳转到首个语法错误")
							eb.Children(func() {
								widgets.Icon(c, "circle-x", 11, p.Red)
								ui.Text(c, fmt.Sprintf("%d", s.DiagErrCount)).FontSize(10.5).FontWeight(600).TextColor(p.Red).SingleLine()
							})
							widgets.AttachTooltip(c, p, eb, fmt.Sprintf(i18n.L("发现 %d 处语法错误，点击跳转", "%d syntax error(s) — click to jump"), s.DiagErrCount))
							if eb.Clicked() && activeEd != nil && activeEd.Buffer != nil && s.DiagFirstOffset >= 0 {
								activeEd.GoTo(activeEd.Buffer.Pos(s.DiagFirstOffset))
							}
						}
						// Compact Icon + Hover Run & Debug buttons in breadcrumb bar (hidden when IDE/Run/Debug disabled)
						canRun := s.Layout.IsToolEnabled(dock.ToolRun)
						canDebug := s.Layout.IsToolEnabled(dock.ToolDebug)
						if len(fileRunnables) > 0 && (canRun || canDebug) {
							first := fileRunnables[0]
							if canRun {
								if widgets.IconBtn(c, p, "play", i18n.L("运行 ", "Run ")+first.Name+i18n.L(" (⌃R · 运行后自动保存配置)", " (⌃R · auto-saves config)"), 20, p.Green, false).Clicked() {
									s.RunOrDebugEntry(first, false)
								}
							}
							if canDebug {
								if widgets.IconBtn(c, p, "bug", i18n.L("调试 ", "Debug ")+first.Name+i18n.L(" (⌃D · 运行后自动保存配置)", " (⌃D · auto-saves config)"), 20, p.Green, false).Clicked() {
									s.RunOrDebugEntry(first, true)
								}
							}
						} else if !isExternalSrc && (canRun || canDebug) && (strings.HasSuffix(activeFile, "_test.go") || strings.HasSuffix(activeFile, "main.go")) {
							if widgets.IconBtn(c, p, "play", i18n.L("运行操作", "Run Actions"), 20, p.Green, false).Clicked() {
								var runItems []state.ContextMenuItem
								if canRun {
									runItems = append(runItems, state.ContextMenuItem{Icon: "play", Label: i18n.L("运行当前配置", "Run Active Configuration"), Kbd: "⌃R", OnClick: func() { s.StartRunConfig(nil) }})
								}
								if canDebug {
									runItems = append(runItems, state.ContextMenuItem{Icon: "bug", Label: i18n.L("调试运行", "Debug Configuration"), Kbd: "⌃D", OnClick: func() { s.StartDebugConfig(nil) }})
								}
								runItems = append(runItems,
									state.ContextMenuItem{Sep: true},
									state.ContextMenuItem{Icon: "sliders-horizontal", Label: i18n.L("编辑运行配置…", "Edit Configurations…"), OnClick: func() { s.OpenRunConfigDialog() }},
								)
								s.OpenContextMenu(i18n.L("运行操作 · ", "Run · ")+filepath.Base(activeFile), runItems)
							}
						}
					})
				}

				// External Read-Only SDK / Library Source Banner (Go SDK, JDK src.zip, Maven, node_modules)
				if isExternalSrc {
					ef := s.ExternalFiles[activeFile]
					badge := ef.Badge
					if badge == "" {
						badge = i18n.L("外部依赖源码", "External Source")
					}
					ui.Row(c).FillWidth().Padding(5, 12).Background(p.AccentWeak).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Accent.Alpha(0.32)).
						AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
						widgets.Icon(c, "lock", 13, p.Accent)
						widgets.Chip(c, p, "", badge, p.Accent, p.AccentSoft)
						ui.Text(c, i18n.L("只读源码 · 可继续按 ⌘B 深入查看内部声明", "Read-Only Library Source · Press ⌘B to navigate deeper")).
							FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
						if widgets.Btn(c, p, widgets.BtnDefault, 22, "arrow-left", i18n.L("返回上一处", "Back"), "⌘[").Clicked() {
							s.NavBack()
						}
					})
				}

				// Foreign Attached Workspace Banner (F-WS-24)
				if s.ForeignFileWS != "" {
					if fws := s.Workspaces[s.ForeignFileWS]; fws != nil {
						ui.Row(c).FillWidth().Padding(5, 12).Background(p.Yellow.Alpha(0.10)).
							BorderWidth(0, 0, 1, 0).BorderColor(p.Yellow.Alpha(0.32)).
							AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
							widgets.Icon(c, "eye", 13.5, p.Yellow)
							ui.Text(c, fmt.Sprintf("只读 · 来自附加的工作区 %s › %s（%s）", fws.Project, fws.Name, fws.Branch)).
								FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
							if widgets.Btn(c, p, widgets.BtnDefault, 22, "arrow-right-left", "切换到该工作区", "").Clicked() {
								s.ForeignFileWS = ""
								s.SwitchWorkspace(fws.ID)
							}
							if widgets.IconBtn(c, p, "x", "关闭", 20, p.Tx3, false).Clicked() {
								s.ForeignFileWS = ""
							}
						})
					}
				}

				// Language Pack Missing Banner (F-LG-02, hidden when IDE module is disabled)
				if !s.Layout.IDEDisabled && !proj.LangReady && proj.LangBanner {
					ui.Row(c).FillWidth().Padding(6, 12).Background(p.Yellow.Alpha(0.10)).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Yellow.Alpha(0.35)).
						AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
						widgets.Icon(c, "package", 14, p.Yellow)
						ui.Text(c, "检测到 "+proj.Lang+" 项目，尚未安装语言包（当前仅提供语法高亮）").FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
						if widgets.Btn(c, p, widgets.BtnPrimary, 24, "download", "安装语言包", "").Clicked() {
							proj.LangReady = true
							proj.LangBanner = false
							s.Toast("ok", "已安装 "+proj.Lang+" 语言包，LSP 与调试器已就绪（无需重启）")
						}
						if widgets.IconBtn(c, p, "x", "关闭提示", 20, p.Tx3, false).Clicked() {
							proj.LangBanner = false
						}
					})
				}

				// Agent Modified Banner (F-ED-04) — only shown when modified by an Agent thread
				if activeFile != "" && isAgentDiff(s, activeFile) && !s.AgentBannerDismissed[activeFile] {
					thTitle := ""
					if th := s.ActiveThread(); th != nil && th.Title != "" {
						thTitle = "在线程「" + th.Title + "」中"
					}
					ui.Row(c).FillWidth().Padding(6, 10, 6, 12).Background(p.AccentWeak).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
						widgets.Icon(c, "sparkles", 14, p.Accent)
						ui.Text(c, "Omni Agent "+thTitle+"修改了此文件").FontSize(12).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
						if widgets.IconBtn(c, p, "git-compare", i18n.L("查看差异", "View Diff"), 22, p.Accent, false).Clicked() {
							s.DiffSelected = activeFile
							s.Layout.Activate(dock.ToolChanges, false)
						}
						if widgets.IconBtn(c, p, "check", i18n.L("接受此文件改动", "Accept Changes"), 22, p.Green, false).Clicked() {
							s.AgentBannerDismissed[activeFile] = true
						}
					})
				}

				// Native GPU Code Editor (ui/editor) + IDEA/GoLand Run Gutter & Keyboard Navigation
				if activeFile != "" {
					ed := activeEd
					if ed == nil {
						ed = s.EnsureEditorState(proj.ID, activeFile)
					}
					if ed != nil {
						ed.Theme = p.EditorTheme()
						ed.Font = ui.Font{Size: 12.5}
						ed.LineHeight = 1.55

						// Build breakpoint gutter marks (ONLY when Debug tool is enabled!)
						if s.Layout.IsToolEnabled(dock.ToolDebug) {
							var marks []editor.GutterMark
							bps := ws.IDE.Breakpoints[activeFile]
							for _, ln := range bps {
								marks = append(marks, editor.GutterMark{Line: ln - 1, Color: p.Red})
							}
							ed.GutterMarks = marks
							ed.OnGutterClick = func(line int) {
								toggleBreakpoint(ws, activeFile, line+1)
							}
						} else {
							ed.GutterMarks = nil
							ed.OnGutterClick = nil
						}
						// Cmd+Click / F12 -> IntelliJ IDEA / GoLand Go to Declaration or Usages
						ed.OnDefinition = func(off int) {
							s.ClearCmdHover()
							s.GoToDeclarationOrUsages(off)
						}
						// Hover symbol -> Quick signature + navigation hint pinned to exact word span
						ed.OnHover = func(req editor.HoverRequest) {
							if startOff, endOff, txt, ok := s.ResolveEditorHover(req.Offset); ok {
								ed.ShowHover(startOff, endOff, txt, nil)
							}
						}
						// Live Code Completion (word typing, `.`, `@`, and ⌃Space)
						curFileComp := activeFile
						curEdComp := ed
						ed.OnCompletion = func(req editor.CompletionRequest) {
							if curEdComp == nil || curEdComp.Buffer == nil || curEdComp.ReadOnly {
								return
							}
							start, items := s.ResolveEditorCompletions(curFileComp, curEdComp.Buffer.String(), req)
							curEdComp.ShowCompletions(start, items)
						}
						// Live Syntax Diagnostics (cached per buffer version, <1ms) & Live Parameter Signature Hint
						s.SyncEditorDiagnostics(proj.ID, activeFile, ed)
						s.SyncSignatureHint(proj, activeFile, ed)
						if s.TriggerCompNextFrame && !ed.ReadOnly {
							s.TriggerCompNextFrame = false
							ed.Run(editor.ShowCompletions)
						}
						// Clear Cmd+Hover highlight immediately when ⌘ key is released
						if c.Modifiers()&ui.Cmd == 0 && s.CmdHoverActive {
							s.ClearCmdHover()
						}
						// Helper to build a context-aware IDEA / GoLand right-click menu at (clickLine, clickCol)
						openEditorContextMenu := func(clickLine, clickCol int) {
							curFile := activeFile
							curEd := ed
							content := ""
							if curEd != nil && curEd.Buffer != nil {
								content = curEd.Buffer.String()
							}
							sc := nav.ExtractSymbolContext(curFile, content, clickLine, clickCol, true)
							selText := curEd.SelectedText()
							hasSel := selText != ""
							isMethodOrFunc := sc.Name != "" && (sc.IsCall || sc.DeclKind == "method" || sc.DeclKind == "func")
							isTypeSym := sc.Name != "" && (sc.DeclKind == "class" || sc.DeclKind == "interface" || sc.DeclKind == "struct" || sc.DeclKind == "type" || sc.DeclKind == "enum")

							// Find runnable entry on or near right-clicked line
							var nearRun *runcfg.RunnableEntry
							for i := range fileRunnables {
								if absInt(fileRunnables[i].Line-clickLine) <= 2 {
									entry := fileRunnables[i]
									nearRun = &entry
									break
								}
							}

							// Context-sensitive header title
							menuTitle := filepath.Base(curFile)
							switch {
							case hasSel:
								selLines := strings.Count(selText, "\n") + 1
								menuTitle = fmt.Sprintf(i18n.L("选中代码 (%d 行)", "Selection (%d lines)"), selLines)
							case isMethodOrFunc:
								menuTitle = fmt.Sprintf(i18n.L("方法 · %s()", "Method · %s()"), sc.Name)
							case isTypeSym:
								menuTitle = fmt.Sprintf(i18n.L("类型 · %s", "Type · %s"), sc.Name)
							case sc.Name != "":
								menuTitle = fmt.Sprintf(i18n.L("符号 · %s", "Symbol · %s"), sc.Name)
							}

							var items []state.ContextMenuItem

							// 1. Symbol-specific IDEA Go To & Find Usages (TOP priority when right-clicking a method/class/identifier!)
							if sc.Name != "" && !hasSel {
								declLabel := fmt.Sprintf(i18n.L("转到「%s」声明 / 用法", "Go to Declaration or Usages of %q"), sc.Name)
								if sc.IsDecl {
									declLabel = fmt.Sprintf(i18n.L("查找「%s」的所有用法 (弹窗)", "Show Usages of %q"), sc.Name)
								}
								items = append(items,
									state.ContextMenuItem{Header: i18n.L("转到与用法 (Go To / Usages)", "Go To & Usages")},
									state.ContextMenuItem{Icon: "navigation", Label: declLabel, Kbd: "⌘B", Accent: true, OnClick: func() {
										s.GoToDeclarationOrUsages(-1)
									}},
								)
								if isMethodOrFunc || isTypeSym || sc.IsCall {
									items = append(items,
										state.ContextMenuItem{Icon: "git-fork", Label: i18n.L("转到具体实现 (Implementations)", "Go to Implementation(s)"), Kbd: "⌥⌘B", OnClick: func() {
											s.GoToImplementation()
										}},
										state.ContextMenuItem{Icon: "arrow-up-circle", Label: i18n.L("转到父接口 / 父类方法 (Super)", "Go to Super Method / Class"), Kbd: "⌘U", OnClick: func() {
											s.GoToSuperMethod()
										}},
									)
								} else {
									items = append(items,
										state.ContextMenuItem{Icon: "box", Label: i18n.L("转到类型声明 (Type Declaration)", "Go to Type Declaration"), Kbd: "⇧⌘B", OnClick: func() {
											s.GoToTypeDeclaration()
										}},
									)
								}
								items = append(items,
									state.ContextMenuItem{Icon: "eye", Label: i18n.L("快速定义预览 (Quick Definition)", "Quick Definition"), Kbd: "⌥Space", OnClick: func() {
										s.OpenQuickDefinition()
									}},
									state.ContextMenuItem{Icon: "panel-bottom-open", Label: fmt.Sprintf(i18n.L("查找「%s」用法 (固定到下方)", "Find Usages of %q"), sc.Name), Kbd: "⌥F7", OnClick: func() {
										s.FindUsagesForSymbol(sc.Name, true)
									}},
									state.ContextMenuItem{Icon: "search-code", Label: i18n.L("弹窗查看用法 (Show Usages)", "Show Usages (Popup)"), Kbd: "⌥⌘F7", OnClick: func() {
										s.FindUsagesForSymbol(sc.Name, false)
									}},
									state.ContextMenuItem{Sep: true},
								)
							}

							// 2. Runnable Method Run / Debug (only when Run or Debug tool is enabled)
							if nearRun != nil && (s.Layout.IsToolEnabled(dock.ToolRun) || s.Layout.IsToolEnabled(dock.ToolDebug)) {
								entry := *nearRun
								if s.Layout.IsToolEnabled(dock.ToolRun) {
									items = append(items, state.ContextMenuItem{Icon: "play", Label: fmt.Sprintf(i18n.L("运行 '%s'", "Run '%s'"), entry.Name), Kbd: "⌃R", Accent: true, OnClick: func() {
										s.RunOrDebugEntry(entry, false)
									}})
								}
								if s.Layout.IsToolEnabled(dock.ToolDebug) {
									items = append(items, state.ContextMenuItem{Icon: "bug", Label: fmt.Sprintf(i18n.L("调试 '%s'", "Debug '%s'"), entry.Name), Kbd: "⌃D", OnClick: func() {
										s.RunOrDebugEntry(entry, true)
									}})
								}
								items = append(items, state.ContextMenuItem{Sep: true})
							}

							// 3. Edit & Copy Reference (IDEA standard)
							copyRef := fmt.Sprintf("%s:%d", curFile, clickLine)
							if sc.Name != "" && !hasSel {
								if sc.Qualifier != "" {
									copyRef = fmt.Sprintf("%s.%s (%s:%d)", sc.Qualifier, sc.Name, filepath.Base(curFile), clickLine)
								} else {
									copyRef = fmt.Sprintf("%s#%s:%d", filepath.Base(curFile), sc.Name, clickLine)
								}
							}
							items = append(items,
								state.ContextMenuItem{Icon: "copy", Label: i18n.L("复制", "Copy"), Kbd: "⌘C", OnClick: func() {
									if txt := curEd.SelectedText(); txt != "" {
										c.WriteClipboard(txt)
									} else if clickLine >= 1 && clickLine <= curEd.Buffer.LineCount() {
										c.WriteClipboard(curEd.Buffer.Line(clickLine - 1))
									}
									s.Toast("ok", i18n.L("已复制到剪贴板", "Copied to clipboard"))
								}},
								state.ContextMenuItem{Icon: "clipboard", Label: i18n.L("粘贴", "Paste"), Kbd: "⌘V", OnClick: func() { curEd.Run(editor.Paste) }},
							)
							if hasSel {
								items = append(items,
									state.ContextMenuItem{Icon: "eraser", Label: i18n.L("剪切", "Cut"), Kbd: "⌘X", OnClick: func() { curEd.Run(editor.Cut) }},
									state.ContextMenuItem{Icon: "file-search", Label: i18n.L("在项目中搜索选中文本", "Find Selection in Files"), Kbd: "⇧⌘F", OnClick: func() {
										s.SETab = "text"
										s.SEQuery = strings.TrimSpace(selText)
										s.Modal = state.ModalSearchEvery
									}},
								)
							}
							items = append(items,
								state.ContextMenuItem{Icon: "link", Label: i18n.L("复制引用 (Copy Reference)", "Copy Path / Reference"), Kbd: "⇧⌥⌘C", OnClick: func() {
									c.WriteClipboard(copyRef)
									s.Toast("ok", i18n.L("已复制引用：", "Copied reference: ")+copyRef)
								}},
								state.ContextMenuItem{Sep: true},
							)

							// 4. Code Actions, Structure & Breakpoint (breakpoint hidden when Debug is disabled)
							items = append(items,
								state.ContextMenuItem{Icon: "lightbulb", Label: i18n.L("上下文操作 / 快速修复", "Show Context Actions"), Kbd: "⌥⏎", OnClick: func() {
									s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored = s.PointerX, s.PointerY, s.PointerValid
									s.Modal = state.ModalIntentions
								}},
								state.ContextMenuItem{Icon: "message-square-text", Label: i18n.L("切换行注释", "Toggle Line Comment"), Kbd: "⌘/", OnClick: func() {
									curEd.Run(editor.ToggleComment)
								}},
							)
							if s.Layout.IsToolEnabled(dock.ToolDebug) {
								items = append(items, state.ContextMenuItem{Icon: "circle-dot", Label: fmt.Sprintf(i18n.L("在第 %d 行切换断点", "Toggle Breakpoint at Line %d"), clickLine), Kbd: "⌘F8", OnClick: func() {
									toggleBreakpoint(ws, curFile, clickLine)
								}})
							}
							if sc.Name == "" || hasSel {
								items = append(items,
									state.ContextMenuItem{Icon: "list-tree", Label: i18n.L("文件结构大纲", "File Structure"), Kbd: "⌘F12", OnClick: func() { s.OpenFileStructure() }},
									state.ContextMenuItem{Icon: "hash", Label: i18n.L("跳转到行:列…", "Go to Line:Column…"), Kbd: "⌘L", OnClick: func() { s.OpenGoToLine() }},
								)
							}

							// 5. Git & Open In (concise; hide disabled IDE tools)
							items = append(items, state.ContextMenuItem{Sep: true})
							if !s.Layout.IDEDisabled {
								items = append(items, state.ContextMenuItem{Icon: "user-round-pen", Label: i18n.L("切换行内 Git Blame", "Toggle Inline Git Blame"), Checked: s.BlameOn, OnClick: func() {
									s.BlameOn = !s.BlameOn
								}})
							}
							if s.Layout.IsToolEnabled(dock.ToolGit) {
								items = append(items, state.ContextMenuItem{Icon: "history", Label: i18n.L("查看本文件 Git 历史", "Show File Git History"), OnClick: func() {
									s.ShowFileGitHistory(curFile)
								}})
							}
							if s.Layout.IsToolEnabled(dock.ToolChanges) && isDiffFile(s, curFile) {
								items = append(items, state.ContextMenuItem{Icon: "git-compare", Label: i18n.L("查看本文件 Git 差异", "Show Diff in Changes"), OnClick: func() {
									s.DiffSelected = curFile
									s.Layout.Activate(dock.ToolChanges, false)
								}})
							}
							items = append(items,
								state.ContextMenuItem{Icon: "locate-fixed", Label: i18n.L("在项目树中定位", "Select in Project View"), OnClick: func() { s.LocateActiveFile() }},
								state.ContextMenuItem{Icon: "folder-open", Label: i18n.L("在 Finder 中显示", "Reveal in Finder"), Disabled: proj.Path == "", OnClick: func() { s.RevealInFinder(curFile) }},
								state.ContextMenuItem{Sep: true},
							)

							// 6. Omni Agent AI Actions (context-aware!)
							items = append(items, state.ContextMenuItem{Header: "Omni Agent"})
							if isMethodOrFunc {
								sym := sc.Name
								items = append(items,
									state.ContextMenuItem{Icon: "sparkles", Label: fmt.Sprintf(i18n.L("解释方法「%s」", "Explain Method %q"), sym), Accent: true, OnClick: func() {
										s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s#%s", filepath.Base(curFile), sym)})
										s.DraftText = fmt.Sprintf(i18n.L("请解释 %s 中方法 %s 的实现逻辑、边界条件与调用链", "Explain method %s in %s"), curFile, sym)
										s.Layout.AgentCollapsed = false
										s.View = "thread"
									}},
									state.ContextMenuItem{Icon: "flask-conical", Label: fmt.Sprintf(i18n.L("为「%s」生成单元测试", "Generate Unit Tests for %q"), sym), OnClick: func() {
										s.AddContext(agent.ContextRef{Kind: "file", Label: curFile})
										s.DraftText = fmt.Sprintf(i18n.L("请为 %s 中的方法 %s 编写完整的单元测试", "Write comprehensive unit tests for %s in %s"), curFile, sym)
										s.Layout.AgentCollapsed = false
										s.View = "thread"
									}},
								)
							} else if hasSel {
								items = append(items,
									state.ContextMenuItem{Icon: "sparkles", Label: i18n.L("让 Agent 解释选中代码", "Explain Selected Code"), Accent: true, OnClick: func() {
										s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s:%d", filepath.Base(curFile), clickLine)})
										s.DraftText = fmt.Sprintf(i18n.L("请解释 %s 第 %d 行附近选中的代码逻辑", "Explain the selected code around %s:%d"), curFile, clickLine)
										s.Layout.AgentCollapsed = false
										s.View = "thread"
									}},
									state.ContextMenuItem{Icon: "wand-sparkles", Label: i18n.L("让 Agent 重构优化选中代码", "Refactor Selection with Agent"), OnClick: func() {
										s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s:%d", filepath.Base(curFile), clickLine)})
										s.DraftText = fmt.Sprintf(i18n.L("请重构优化 %s 第 %d 行附近选中的代码，保持行为等价", "Refactor the selected code around %s:%d"), curFile, clickLine)
										s.Layout.AgentCollapsed = false
										s.View = "thread"
									}},
								)
							} else {
								items = append(items,
									state.ContextMenuItem{Icon: "sparkles", Label: i18n.L("将当前代码附加到 Agent", "Attach Code Context to Agent"), Kbd: "⌘I", Accent: true, OnClick: func() {
										s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s:%d", filepath.Base(curFile), clickLine)})
										s.Layout.AgentCollapsed = false
										s.Toast("ok", i18n.L("已附加代码上下文到 Agent", "Attached code context to Agent"))
									}},
									state.ContextMenuItem{Icon: "flask-conical", Label: i18n.L("为当前文件生成单元测试", "Generate Unit Tests for File"), OnClick: func() {
										s.AddContext(agent.ContextRef{Kind: "file", Label: curFile})
										s.DraftText = fmt.Sprintf(i18n.L("请为 %s 补充完整的单元测试", "Write comprehensive unit tests for %s"), curFile)
										s.Layout.AgentCollapsed = false
										s.View = "thread"
									}},
								)
							}
							s.OpenContextMenu(menuTitle, items)
						}

						// Intercept Cmd+Hover, ⌥⌘+Click, ⇧⌘+Click, Right-Click, and IDEA/GoLand keyboard shortcuts BEFORE Zed defaults
						ed.OnInput = func(ev ui.InputEvent) bool {
							if ev.Kind == ui.InputPointerMove {
								if ev.Mods&ui.Cmd != 0 {
									if line1, col0, ok := editorLineColAtPoint(ed, ev.X, ev.Y); ok {
										s.UpdateCmdHover(activeFile, ed.Buffer.String(), line1, col0, ev.Mods)
									} else {
										s.ClearCmdHover()
									}
								} else if s.CmdHoverActive {
									s.ClearCmdHover()
								}
								return false
							}
							if ev.Kind == ui.InputPointerDown {
								// Right-click inside editor -> move caret to clicked word (if no selection) and open IDEA context menu
								if ev.Button == 1 {
									clickLine, clickCol := max(1, ws.IDE.CursorLine), max(0, ws.IDE.CursorCol)
									if l1, c0, ok := editorLineColAtPoint(ed, ev.X, ev.Y); ok {
										clickLine, clickCol = l1, c0
										if ed.SelectedText() == "" {
											byteCol := runeColToByteCol(ed.Buffer.Line(l1-1), c0)
											ed.GoTo(editor.Pos{Line: l1 - 1, Col: byteCol})
											ws.IDE.CursorLine = l1
											ws.IDE.CursorCol = byteCol
										}
									}
									openEditorContextMenu(clickLine, clickCol)
									return true
								}
								// ⌥⌘+Click -> Go to Implementation(s); ⇧⌘+Click -> Go to Type Declaration
								if ev.Button == 0 && (ev.Mods == ui.Cmd|ui.Alt || ev.Mods == ui.Cmd|ui.Shift) {
									if l1, c0, ok := editorLineColAtPoint(ed, ev.X, ev.Y); ok {
										byteCol := runeColToByteCol(ed.Buffer.Line(l1-1), c0)
										off := ed.Buffer.Offset(editor.Pos{Line: l1 - 1, Col: byteCol})
										s.ClearCmdHover()
										if ev.Mods == ui.Cmd|ui.Alt {
											s.GoToImplementationAt(off)
										} else {
											s.GoToTypeDeclarationAt(off)
										}
										return true
									}
								}
								return false
							}
							if ev.Kind == ui.InputText {
								// Auto-trigger Java/Kotlin `@Annotation` completion immediately on `@`!
								if ev.Text == "@" {
									ext := strings.ToLower(filepath.Ext(activeFile))
									if ext == ".java" || ext == ".kt" || ext == ".kts" {
										s.TriggerCompNextFrame = true
									}
								}
								return false
							}
							if ev.Kind != ui.InputKeyDown {
								return false
							}
							switch {
							case ev.Mods == ui.Cmd && ev.Key == ui.KeyP:
								s.SigHintCacheKey = ""
								s.SyncSignatureHint(proj, activeFile, ed)
								if !s.SigHintActive {
									s.Toast("info", i18n.L("请将光标置于方法调用括号内查看参数提示 (⌘P)", "Place caret inside a call's parentheses for parameter info (⌘P)"))
								}
								return true
							case ev.Mods == ui.Cmd && ev.Key == ui.KeyB:
								s.GoToDeclarationOrUsages(-1)
								return true
							case ev.Mods == ui.Cmd|ui.Alt && ev.Key == ui.KeyB:
								s.GoToImplementation()
								return true
							case ev.Mods == ui.Cmd|ui.Shift && ev.Key == ui.KeyB:
								s.GoToTypeDeclaration()
								return true
							case ev.Mods == ui.Cmd && ev.Key == ui.KeyU:
								s.GoToSuperMethod()
								return true
							case (ev.Mods == ui.Cmd && ev.Key == ui.KeyBracketLeft) || (ev.Mods == ui.Cmd|ui.Alt && ev.Key == ui.KeyLeft):
								s.NavBack()
								return true
							case (ev.Mods == ui.Cmd && ev.Key == ui.KeyBracketRight) || (ev.Mods == ui.Cmd|ui.Alt && ev.Key == ui.KeyRight):
								s.NavForward()
								return true
							case ev.Mods == ui.Cmd && ev.Key == ui.KeyL:
								s.OpenGoToLine()
								return true
							case ev.Mods == ui.Cmd && ev.Key == ui.KeyF12:
								s.OpenFileStructure()
								return true
							case (ev.Mods == ui.Alt && ev.Key == ui.KeySpace) || (ev.Mods == ui.Cmd && ev.Key == ui.KeyY):
								s.OpenQuickDefinition()
								return true
							case ev.Mods == ui.Alt && ev.Key == ui.KeyF7:
								s.FindUsagesAtEditorCursor(true)
								return true
							case ev.Mods == ui.Cmd|ui.Alt && ev.Key == ui.KeyF7:
								s.FindUsagesAtEditorCursor(false)
								return true
							case ev.Mods == ui.Alt && ev.Key == ui.KeyEnter:
								s.Modal = state.ModalIntentions
								return true
							case ev.Mods == ui.Cmd && ev.Key == ui.KeyE:
								s.Modal = state.ModalSwitcher
								return true
							case ev.Mods == ui.Cmd && ev.Key == ui.KeyO:
								s.SETab = "classes"
								s.SEQuery = ""
								s.Modal = state.ModalSearchEvery
								return true
							case ev.Mods == ui.Cmd|ui.Shift && ev.Key == ui.KeyO:
								s.SETab = "files"
								s.SEQuery = ""
								s.Modal = state.ModalSearchEvery
								return true
							case ev.Mods == ui.Cmd|ui.Alt && ev.Key == ui.KeyO:
								s.SETab = "symbols"
								s.SEQuery = ""
								s.Modal = state.ModalSearchEvery
								return true
							case ev.Mods == ui.Cmd|ui.Shift && ev.Key == ui.KeyA:
								s.SETab = "actions"
								s.SEQuery = ""
								s.Modal = state.ModalSearchEvery
								return true
							case ev.Mods == ui.Cmd|ui.Shift && ev.Key == ui.KeyF:
								s.SETab = "text"
								s.SEQuery = ""
								s.Modal = state.ModalSearchEvery
								return true
							case ev.Mods == ui.Ctrl && ev.Key == ui.KeyR:
								if s.Layout.IsToolEnabled(dock.ToolRun) {
									s.StartRunConfig(nil)
									return true
								}
							case ev.Mods == ui.Ctrl && ev.Key == ui.KeyD:
								if s.Layout.IsToolEnabled(dock.ToolDebug) {
									s.StartDebugConfig(nil)
									return true
								}
							}
							return false
						}

						// Build Inline Debug Values (only when Debug tool is enabled!) & Inline Git Blame inlays
						var inlays []editor.Inlay
						if s.Layout.IsToolEnabled(dock.ToolDebug) {
							activeDS := s.ActiveDebugSession()
							dbgMatchesProj := activeDS == nil || activeDS.ProjectID == "" || activeDS.ProjectID == proj.ID
							if dbgMatchesProj && s.DebugActive && s.DebugPaused && s.DebugFile != "" && activeFile == s.DebugFile && s.DebugLine >= 1 && s.DebugLine <= ed.Buffer.LineCount() {
								lnIdx := s.DebugLine - 1
								off := ed.Buffer.Offset(editor.Pos{Line: lnIdx, Col: len(ed.Buffer.Line(lnIdx))})
								inlayTxt := fmt.Sprintf("  // ⏸ %s paused here", s.DebugEngine)
								if activeFile == "internal/refund/calc.go" && s.DebugLine == 27 {
									inlayTxt = "  // alloc=33, rem=100, orderTotal=300"
								}
								inlays = append(inlays, editor.Inlay{
									Offset: off,
									Text:   inlayTxt,
								})
							}
						}
						if !s.Layout.IDEDisabled && s.BlameOn && ed.Buffer.LineCount() > 0 {
							blameTxt := formatBlameInlay(s, isDiffFile(s, activeFile))
							if s.BlameScope == "all" {
								for _, ln := range []int{0, 14, 26} {
									if ln < ed.Buffer.LineCount() {
										off := ed.Buffer.Offset(editor.Pos{Line: ln, Col: len(ed.Buffer.Line(ln))})
										inlays = append(inlays, editor.Inlay{Offset: off, Text: blameTxt})
									}
								}
							} else {
								curLine := ed.CursorPos().Line
								if curLine < ed.Buffer.LineCount() {
									off := ed.Buffer.Offset(editor.Pos{Line: curLine, Col: len(ed.Buffer.Line(curLine))})
									inlays = append(inlays, editor.Inlay{Offset: off, Text: blameTxt})
								}
							}
						}
						ed.SetInlays(inlays)

						// Highlight hovered symbol under ⌘ / ⌥⌘ / ⇧⌘ (IDEA/GoLand Cmd+Hover visual feedback)
						if s.CmdHoverActive && s.CmdHoverFile == activeFile && s.CmdHoverEnd > s.CmdHoverStart {
							hlCol := p.Accent.Alpha(0.28)
							if s.CmdHoverMode == "impl" {
								hlCol = p.Green.Alpha(0.26)
							} else if s.CmdHoverMode == "type" {
								hlCol = p.Purple.Alpha(0.26)
							}
							ed.TextBackgrounds = []editor.TextBackground{{
								Start: s.CmdHoverStart,
								End:   s.CmdHoverEnd,
								Color: hlCol,
							}}
						} else {
							ed.TextBackgrounds = nil
						}

						// Sync cursor position & approximate screen-space caret coords for keyboard-anchored IDEA popups
						pos := ed.CursorPos()
						ws.IDE.CursorLine = pos.Line + 1
						ws.IDE.CursorCol = pos.Col
						winW, winH := c.Size()
						ideLeft := winW - comp.IDEW - comp.StripeW
						codeLeft := ideLeft
						if s.EditorTreeOpen {
							maxTreeW := max(float32(120), comp.IDEW-160)
							tw := s.EditorTreeW
							if tw <= 0 {
								tw = min(float32(250), max(float32(150), comp.IDEW*0.34))
							}
							codeLeft += min(max(tw, float32(120)), maxTreeW)
						}
						s.EditorCodeLeftX = ideLeft
						caretY := float32(42+34+32+26) + float32(ed.LineTop(pos.Line)-ed.ScrollY()) + 22
						caretX := codeLeft + 74 + float32(min(pos.Col, 60))*7.5
						if caretY > 80 && caretY < winH-40 {
							s.EditorCaretX = caretX
							s.EditorCaretY = caretY
							s.EditorCaretValid = true
						}

						// Live Parameter Info / Syntax Hint Strip (shown automatically inside `callee(...)` or via ⌘P)
						if s.SigHintActive && !isExternalSrc {
							sh := s.SigHint
							ui.Row(c).FillWidth().Padding(5, 10).Gap(6).Background(p.BgElev).
								BorderWidth(0, 0, 1, 0).BorderColor(p.Accent.Alpha(0.32)).
								AlignItems(ui.Center).Shrink(0).Children(func() {
								widgets.Icon(c, "code-xml", 12, p.Accent)
								ui.Row(c).Grow(1).MinWidth(0).Wrap().AlignItems(ui.Center).Gap(3).Children(func() {
									if len(sh.Params) > 0 {
										ui.Text(c, sh.Callee+"(").Font("monospace").FontSize(11.5).FontWeight(600).TextColor(p.Tx).SingleLine().Shrink(0)
										for pi, pm := range sh.Params {
											if pi > 0 {
												ui.Text(c, ",").Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine().Shrink(0)
											}
											if pi == sh.ActiveParam {
												ui.Row(c).Padding(0, 4).Radius(3).Background(p.Accent.Alpha(0.16)).Shrink(0).Children(func() {
													ui.Text(c, pm).Font("monospace").FontSize(11.5).FontWeight(700).TextColor(p.Accent).SingleLine().Shrink(0)
												})
											} else {
												ui.Text(c, pm).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Shrink(0)
											}
										}
										ui.Text(c, ")").Font("monospace").FontSize(11.5).FontWeight(600).TextColor(p.Tx).SingleLine().Shrink(0)
									} else {
										ui.Text(c, sh.Signature).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Shrink(0)
									}
								})
								if sh.Source != "" {
									widgets.Tag(c, p, sh.Source, p.Tx3, p.Line, p.BgInput)
								}
							})
						}

						renderSourceEditor := func() {
							edHost := ui.Row(c).Grow(1).FillWidth().Clip()
						edHost.Children(func() {
							// IDEA / GoLand Gutter Icon Strip: Run/Debug (▶) + Go to Implementation (↓) + Go to Super (↑)
							showRunGutter := len(fileRunnables) > 0 && (s.Layout.IsToolEnabled(dock.ToolRun) || s.Layout.IsToolEnabled(dock.ToolDebug))
							if showRunGutter || len(fileNavMarkers) > 0 {
								scrollY := ed.ScrollY()
								gutterStripW := float32(20)
								if showRunGutter && len(fileNavMarkers) > 0 {
									gutterStripW = 36
								}
								ui.Box(c).Width(gutterStripW).FillHeight().Background(p.BgCode).Shrink(0).Clip().Children(func() {
									if showRunGutter {
										for _, re := range fileRunnables {
											entry := re
											lineIdx := entry.Line - 1
											if lineIdx < 0 || lineIdx >= ed.Buffer.LineCount() {
												continue
											}
											y := float32(ed.LineTop(lineIdx) - scrollY)
											if y < -22 || y > 2400 {
												continue
											}
											ic := "play"
											if entry.Kind == "test" || entry.Kind == "benchmark" {
												ic = "flask-conical"
											}
											tip := fmt.Sprintf(i18n.L("运行 / 调试 %s（点击选择 Run/Debug，运行后自动保存配置）", "Run / Debug %s (auto-saves run configuration)"), entry.Name)
											btn := ui.ButtonBase(c).Absolute().Left(2).Top(y+1).Size(17, 17).Radius(4).Center().
												Cursor(ui.CursorPointer).Label("运行 " + entry.Name)
											if btn.Hovered() {
												btn.Background(p.Green.Alpha(0.18))
											}
											btn.Children(func() {
												widgets.Icon(c, ic, 11.5, p.Green)
											})
											widgets.AttachTooltip(c, p, btn, tip)
											if btn.Clicked() {
												var gItems []state.ContextMenuItem
												if s.Layout.IsToolEnabled(dock.ToolRun) {
													gItems = append(gItems, state.ContextMenuItem{Icon: "play", Label: fmt.Sprintf(i18n.L("运行 '%s'", "Run '%s'"), entry.Name), Kbd: "⌃R", Accent: true, OnClick: func() {
														s.RunOrDebugEntry(entry, false)
													}})
												}
												if s.Layout.IsToolEnabled(dock.ToolDebug) {
													gItems = append(gItems, state.ContextMenuItem{Icon: "bug", Label: fmt.Sprintf(i18n.L("调试 '%s'", "Debug '%s'"), entry.Name), Kbd: "⌃D", OnClick: func() {
														s.RunOrDebugEntry(entry, true)
													}})
												}
												gItems = append(gItems,
													state.ContextMenuItem{Sep: true},
													state.ContextMenuItem{Icon: "sliders-horizontal", Label: fmt.Sprintf(i18n.L("修改 '%s' 运行配置…", "Modify '%s' Configuration…"), entry.Name), OnClick: func() {
														s.EditRunnableEntryConfig(entry)
													}},
												)
												s.OpenContextMenu(entry.Name, gItems)
											}
										}
									}

									navLeft := float32(2)
									if showRunGutter {
										navLeft = 18
									}
									for _, mk := range fileNavMarkers {
										marker := mk
										lineIdx := marker.Line - 1
										if lineIdx < 0 || lineIdx >= ed.Buffer.LineCount() {
											continue
										}
										y := float32(ed.LineTop(lineIdx) - scrollY)
										if y < -22 || y > 2400 {
											continue
										}
										ic, col := "arrow-down", p.Green
										tip := fmt.Sprintf(i18n.L("转到「%s」的具体实现 (%d 处 · ⌥⌘B)", "Go to Implementations of %s (%d · ⌥⌘B)"), marker.Symbol, marker.Count)
										if marker.Kind == "super" {
											ic, col = "arrow-up", p.Cyan
											tip = fmt.Sprintf(i18n.L("转到「%s」的父接口 / 父类声明 (%d 处 · ⌘U)", "Go to Super Declaration of %s (%d · ⌘U)"), marker.Symbol, marker.Count)
										}
										nb := ui.ButtonBase(c).Absolute().Left(navLeft).Top(y+1).Size(16, 17).Radius(4).Center().
											Cursor(ui.CursorPointer).Label(tip)
										if nb.Hovered() {
											nb.Background(col.Alpha(0.18))
										}
										nb.Children(func() {
											widgets.Icon(c, ic, 11, col)
										})
										widgets.AttachTooltip(c, p, nb, tip)
										if nb.Clicked() {
											s.OpenGutterNavMarker(marker)
										}
									}
								})
							}
							edView := editor.View(c, ed).Grow(1).FillHeight()
							// Instant Cmd/Opt+Cmd/Shift+Cmd Hover feedback EVEN WITHOUT wiggling the mouse!
							curMods := c.Modifiers()
							if mx, my, over := edView.PointerPosition(); over && curMods&ui.Cmd != 0 {
								if l1, c0, ok := editorLineColAtPoint(ed, mx, my); ok {
									s.UpdateCmdHover(activeFile, ed.Buffer.String(), l1, c0, curMods)
								} else if s.CmdHoverActive {
									s.ClearCmdHover()
								}
							}
							if s.CmdHoverActive && s.CmdHoverFile == activeFile {
								edView.Cursor(ui.CursorPointer)
							}
						})
						// Non-blocking IDEA Cmd+Hover floating preview card right near the pointer
						if s.CmdHoverActive && s.CmdHoverFile == activeFile && s.PointerValid {
							renderCmdHoverOverlay(c, p, s)
						}
						if edHost.RightClicked() && s.Modal != state.ModalContextMenu {
							openEditorContextMenu(max(1, ws.IDE.CursorLine), max(0, ws.IDE.CursorCol))
						}
						}
						if state.IsMarkdownFile(activeFile) {
							renderMarkdownBody(c, p, s, comp, proj.ID, activeFile, ed, renderSourceEditor)
						} else {
							renderSourceEditor()
						}
					}
				} else {
					ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
						ui.Text(c, "未打开文件").FontSize(14).TextColor(p.Tx2)
						ui.Text(c, "从左侧文件树选择文件，或按 ⇧⇧ 随处搜索").FontSize(12).TextColor(p.Tx3)
					})
				}

				// Bottom Hint Bar (.ed-hint 26px — hidden in lightweight File Viewer mode when IDE is disabled)
				if !s.Layout.IDEDisabled {
					ui.Row(c).Height(26).FillWidth().Padding(0, 8).Gap(4).
						BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Clip().Children(func() {
						if activeFile != "" && !isExternalSrc {
							if s.DiagErrCount > 0 {
								errBtn := ui.ButtonBase(c).Height(19).Padding(0, 6).Radius(4).Background(p.Red.Alpha(0.14)).
									AlignItems(ui.Center).Gap(4).Cursor(ui.CursorPointer).Shrink(0).Label("跳转到首个语法错误")
								errBtn.Children(func() {
									widgets.Icon(c, "circle-x", 11, p.Red)
									ui.Text(c, fmt.Sprintf(i18n.L("%d 语法错误", "%d errors"), s.DiagErrCount)).FontSize(10.5).FontWeight(600).TextColor(p.Red).SingleLine()
								})
								widgets.AttachTooltip(c, p, errBtn, i18n.L("点击跳转到首个语法错误处", "Jump to first syntax error"))
								if errBtn.Clicked() && activeEd != nil && activeEd.Buffer != nil && s.DiagFirstOffset >= 0 {
									ep := activeEd.Buffer.Pos(s.DiagFirstOffset)
									activeEd.GoTo(ep)
								}
							} else {
								compBtn := ui.ButtonBase(c).Height(19).Padding(0, 5).Radius(4).AlignItems(ui.Center).Gap(3).
									Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("触发代码补全 (⌃Space)", "Trigger Code Completion (⌃Space)"))
								if compBtn.Hovered() {
									compBtn.Background(p.BgHover)
								}
								compBtn.Children(func() {
									widgets.Icon(c, "circle-check", 11, p.Green)
									ui.Text(c, i18n.L("语法正常 · ⌃Space 补全", "Syntax OK · ⌃Space")).FontSize(10).TextColor(p.Tx3).SingleLine()
								})
								widgets.AttachTooltip(c, p, compBtn, i18n.L("点击或按 ⌃Space 打开智能代码补全（⌘P 查看参数提示）", "Click or press ⌃Space for autocomplete (⌘P for parameter info)"))
								if compBtn.Clicked() && activeEd != nil {
									activeEd.Run(editor.ShowCompletions)
								}
							}
							widgets.VSep(c, p, 12)
						}
						navBtn := func(icon, k, tip string, onClick func()) {
							b := ui.ButtonBase(c).Height(20).Padding(0, 5).Radius(4).AlignItems(ui.Center).Gap(3).Cursor(ui.CursorPointer).Shrink(0).Label(tip)
							if b.Hovered() {
								b.Background(p.BgHover)
							}
							b.Children(func() {
								widgets.Icon(c, icon, 11.5, p.Tx2)
								ui.Text(c, k).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine()
							})
							widgets.AttachTooltip(c, p, b, tip)
							if b.Clicked() && onClick != nil {
								onClick()
							}
						}
						navBtn("navigation", "⌘B", i18n.L("转到声明或用法 (⌘B / ⌘+Click / F12)", "Go to Declaration or Usages (⌘B / ⌘+Click / F12)"), func() {
							s.GoToDeclarationOrUsages(-1)
						})
						navBtn("git-fork", "⌥⌘B", i18n.L("转到接口/方法实现 (⌥⌘B)", "Go to Implementation(s) (⌥⌘B)"), func() {
							s.GoToImplementation()
						})
						navBtn("box", "⇧⌘B", i18n.L("转到变量类型声明 (⇧⌘B)", "Go to Type Declaration (⇧⌘B)"), func() {
							s.GoToTypeDeclaration()
						})
						navBtn("arrow-up-circle", "⌘U", i18n.L("转到父接口或父类方法 (⌘U)", "Go to Super Method / Class (⌘U)"), func() {
							s.GoToSuperMethod()
						})
						widgets.VSep(c, p, 12)
						navBtn("arrow-left", "⌘[", i18n.L("导航后退 (⌘[ / ⌥⌘←)", "Navigate Back (⌘[ / ⌥⌘←)"), func() {
							s.NavBack()
						})
						navBtn("arrow-right", "⌘]", i18n.L("导航前进 (⌘] / ⌥⌘→)", "Navigate Forward (⌘] / ⌥⌘→)"), func() {
							s.NavForward()
						})
						widgets.VSep(c, p, 12)
						navBtn("hash", "⌘L", i18n.L("跳转到指定行:列 (⌘L)", "Go to Line:Column (⌘L)"), func() {
							s.OpenGoToLine()
						})
						navBtn("list-tree", "⌘F12", i18n.L("查看当前文件符号大纲 (⌘F12)", "File Structure Popup (⌘F12)"), func() {
							s.OpenFileStructure()
						})
						navBtn("eye", "⌥␣", i18n.L("悬浮预览符号源码定义 (⌥Space / ⌘Y)", "Quick Definition Popup (⌥Space / ⌘Y)"), func() {
							s.OpenQuickDefinition()
						})
						navBtn("search-code", "⌥⌘F7", i18n.L("显示用法弹窗 (⌥⌘F7) · 固定到底部 (⌥F7)", "Show Usages (⌥⌘F7) · Find Window (⌥F7)"), func() {
							s.FindUsagesAtEditorCursor(false)
						})
					})
				}
			})
		}

		// Compose File Tree & Code Editor Area: independently collapsible + draggable splitter when both visible
		showTree := s.EditorTreeOpen
		showCode := !s.EditorCodeCollapsed
		switch {
		case showTree && showCode:
			maxTreeW := max(float32(120), comp.IDEW-160)
			if s.EditorTreeW <= 0 {
				s.EditorTreeW = min(float32(250), max(float32(150), comp.IDEW*0.34))
			}
			treeW := min(max(s.EditorTreeW, float32(120)), maxTreeW)
			sp := ui.Split(c, &treeW, func() {
				renderFileTree(c, p, s, proj, ws, 0)
			}, renderCodeArea).Grow(1).FillWidth()
			if sp.Changed() {
				if treeW < 120 {
					treeW = 120
				}
				if treeW > min(float32(460), maxTreeW) {
					treeW = min(float32(460), maxTreeW)
				}
				s.EditorTreeW = treeW
			}
		case showTree && !showCode:
			ui.Box(c).Grow(1).FillWidth().Children(func() {
				renderFileTree(c, p, s, proj, ws, 0)
			})
		case !showTree && showCode:
			ui.Box(c).Grow(1).FillWidth().Children(renderCodeArea)
		default:
			// Fallback if both sub-panes are closed while ToolEditor stays mounted
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
				widgets.Icon(c, "folder-tree", 24, p.Tx3)
				ui.Text(c, i18n.L("文件树与内容区均已收起", "Project Tree & File Viewer Collapsed")).FontSize(13).FontWeight(600).TextColor(p.Tx2)
				ui.Row(c).Gap(8).Children(func() {
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "folder-open", i18n.L("展开文件树", "Show File Tree"), "").Clicked() {
						s.ToggleEditorTree()
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 26, "file-code", i18n.L("展开文件内容", "Show File Viewer"), "").Clicked() {
						s.ToggleEditorCode()
					}
				})
			})
		}
	})
}

func renderFileTree(c *ui.Context, p theme.Palette, s *state.AppState, proj *state.Project, ws *workspace.Workspace, width float32) {
	isJava := state.IsJavaProject(proj)
	pkgMode := s.EffectiveJavaPkgMode(proj)

	treeCol := ui.Column(c).Background(p.BgPanel).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Clip()
	if width > 0 {
		treeCol.Width(width).FillHeight().Shrink(0)
	} else {
		treeCol.Fill()
	}
	treeCol.Children(func() {
		// Project root row with IDEA-style Locate / Java Package View / Exclude Filter / Collapse / Refresh
		ui.Row(c).Height(28).FillWidth().Padding(0, 6, 0, 10).Gap(3).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "folder-git-2", 14, p.Accent)
			ui.Text(c, proj.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if isJava {
				pkgActive := pkgMode != "dir"
				pkgTip := i18n.L("Java 包视图模式（压缩包 / 平铺包 / 目录）", "Java Package View (Compact / Flatten / Dir)")
				if widgets.IconBtn(c, p, "package", pkgTip, 20, func() ui.Color {
					if pkgActive {
						return p.Accent
					}
					return p.Tx3
				}(), pkgActive).Clicked() {
					s.OpenContextMenu(i18n.L("Java 包视图", "Java Package View"), []state.ContextMenuItem{
						{Icon: "package", Label: i18n.L("按包展开 · 压缩空中间包 (IDEA 默认)", "Compact Middle Packages (IDEA Default)"), Checked: pkgMode == "compact", OnClick: func() {
							s.FileTreeJavaPkgMode = "compact"
						}},
						{Icon: "layers", Label: i18n.L("按包展开 · 平铺全部包 (Flatten)", "Flatten Packages"), Checked: pkgMode == "flat", OnClick: func() {
							s.FileTreeJavaPkgMode = "flat"
						}},
						{Sep: true},
						{Icon: "folder", Label: i18n.L("原始目录树", "Directory Tree"), Checked: pkgMode == "dir", OnClick: func() {
							s.FileTreeJavaPkgMode = "dir"
						}},
					})
				}
			}
			exclOn := s.FileTreeFilterOpen || len(s.FileTreeExcluded) > 0
			exclCol := p.Tx3
			if len(s.FileTreeExcluded) > 0 {
				exclCol = p.Accent
			}
			if widgets.IconBtn(c, p, "eye-off", i18n.L("排除显示文件规则", "Exclude Files from Tree"), 20, exclCol, exclOn).Clicked() {
				s.FileTreeFilterOpen = !s.FileTreeFilterOpen
			}
			if ws.IDE.ActiveFile != "" {
				if widgets.IconBtn(c, p, "locate-fixed", i18n.L("定位当前打开的文件", "Select Opened File"), 20, p.Tx3, false).Clicked() {
					s.LocateActiveFile()
				}
			}
			if widgets.IconBtn(c, p, "chevrons-down-up", i18n.L("全部折叠", "Collapse All"), 20, p.Tx3, false).Clicked() {
				s.CollapseAllFileTreeDirs()
			}
			if proj.DiskBacked {
				if widgets.IconBtn(c, p, "refresh-cw", i18n.L("刷新文件树", "Refresh File Tree"), 20, p.Tx3, false).Clicked() {
					proj.InvalidateDirCache()
					s.Toast("ok", i18n.L("已刷新目录树", "Refreshed file tree"))
				}
			}
		})

		// Collapsible IDEA Exclude Files Filter Drawer
		if s.FileTreeFilterOpen {
			ui.Column(c).FillWidth().Padding(8).Gap(6).Background(p.BgSide).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Shrink(0).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
					widgets.Icon(c, "eye-off", 12, p.Accent)
					ui.Text(c, fmt.Sprintf(i18n.L("排除显示规则 (%d)", "Excluded Patterns (%d)"), len(s.FileTreeExcluded))).FontSize(11).FontWeight(600).TextColor(p.Tx2).Grow(1)
					if len(s.FileTreeExcluded) > 0 {
						if widgets.IconBtn(c, p, "x", i18n.L("清空排除规则", "Clear Excluded Patterns"), 18, p.Tx3, false).Clicked() {
							s.ClearFileTreeExcludes()
						}
					}
				})
				// Preset exclude chips
				ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
					for _, pr := range state.FileTreeExcludePresets {
						preset := pr
						on := s.HasFileTreeExclude(preset.Pattern)
						if widgets.Pill(c, p, "", preset.Label, on).Clicked() {
							s.ToggleFileTreeExclude(preset.Pattern)
						}
					}
				})
				// Custom glob/name input
				ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					in := ui.TextInput(c, &s.FileTreeNewExclude).Placeholder(i18n.L("自定义规则如 *.pb.go", "Pattern e.g. *.pb.go")).Grow(1).Font("monospace").Label("新增排除规则")
					addPat := func() {
						if strings.TrimSpace(s.FileTreeNewExclude) != "" {
							s.AddFileTreeExclude(s.FileTreeNewExclude)
							s.FileTreeNewExclude = ""
						}
					}
					if in.Submitted() {
						addPat()
					}
					if widgets.IconBtn(c, p, "plus", i18n.L("添加排除规则", "Add Pattern"), 24, p.Accent, false).Clicked() {
						addPat()
					}
				})
				// Custom non-preset active chips
				var customPats []string
				for _, pat := range s.FileTreeExcluded {
					isPreset := false
					for _, pr := range state.FileTreeExcludePresets {
						if pr.Pattern == pat {
							isPreset = true
							break
						}
					}
					if !isPreset {
						customPats = append(customPats, pat)
					}
				}
				if len(customPats) > 0 {
					ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
						for _, cp := range customPats {
							pat := cp
							if widgets.Pill(c, p, "", pat+" ×", true).Clicked() {
								s.RemoveFileTreeExclude(pat)
							}
						}
					})
				}
				// Show excluded files dimmed toggle
				if len(s.FileTreeExcluded) > 0 {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						if widgets.ToggleSwitch(c, p, s.FileTreeShowExcluded, "临时显示已排除文件") {
							s.FileTreeShowExcluded = !s.FileTreeShowExcluded
						}
						ui.Text(c, i18n.L("临时显示已排除项 (置灰)", "Show excluded dimmed")).FontSize(11).TextColor(p.Tx3)
					})
				}
			})
		}

		ui.Scroll(c).Grow(1).FillWidth().Padding(4, 0, 16, 0).Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				// Build quick sub-repo lookup for inline Git branch badges in multi-repo directories (IDEA style)
				repoByRel := map[string]state.GitRepoInfo{}
				for _, rp := range proj.GitRepos {
					if rp.RelPath != "" {
						repoByRel[rp.RelPath] = rp
					}
				}

				renderDirRow := func(name, fullPath string, depth int, isPkg, isSrcRoot, isTestRoot, excluded bool) bool {
					c.Key("ft-" + proj.ID + "-" + fullPath)
					padL := float32(8 + depth*12)
					open := ws.IDE.OpenDirs[fullPath]
					subRepo, isSubRepo := repoByRel[fullPath]
					row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 8, 0, padL).
						AlignItems(ui.Center).Justify(ui.Start).Gap(5).Cursor(ui.CursorPointer).Label("目录 " + name)
					if excluded {
						row.Opacity(0.45)
					}
					if row.Hovered() {
						row.Background(p.BgHover)
					}
					row.Children(func() {
						chev := "chevron-right"
						if open {
							chev = "chevron-down"
						}
						widgets.Icon(c, chev, 11.5, p.Tx3)
						switch {
						case isSubRepo:
							ui.Box(c).Size(9, 9).Radius(2.5).Background(ui.Hex(subRepo.Color)).Shrink(0)
						case isPkg:
							widgets.Icon(c, "package", 13.5, p.Yellow)
						case isTestRoot:
							widgets.Icon(c, "flask-conical", 13.5, p.Green)
						case isSrcRoot:
							widgets.Icon(c, "folder-code", 14, p.Accent)
						default:
							widgets.Icon(c, folderIconName(name, open), 14, p.FolderIcon)
						}
						lblCol := p.Tx2
						if isSubRepo {
							lblCol = p.Tx
						} else if isSrcRoot {
							lblCol = p.Accent
						} else if isTestRoot {
							lblCol = p.Green
						}
						ui.Text(c, name).FontSize(12.5).TextColor(lblCol).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if excluded {
							ui.Text(c, i18n.L("已排除", "excl")).FontSize(9.5).TextColor(p.Tx3).SingleLine().Shrink(0)
						} else if isSubRepo && subRepo.Branch != "" {
							widgets.Tag(c, p, subRepo.Branch, p.Tx2, p.Line, p.BgHover)
						} else if isSrcRoot {
							ui.Text(c, "Sources").FontSize(9.5).TextColor(p.Accent.Alpha(0.8)).SingleLine().Shrink(0)
						} else if isTestRoot {
							ui.Text(c, "Tests").FontSize(9.5).TextColor(p.Green.Alpha(0.8)).SingleLine().Shrink(0)
						}
					})
					if row.Clicked() {
						if ws.IDE.OpenDirs == nil {
							ws.IDE.OpenDirs = map[string]bool{}
						}
						ws.IDE.OpenDirs[fullPath] = !open
						open = !open
					}
					if row.RightClicked() {
						dirPath := fullPath
						dirBase := filepath.Base(dirPath)
						items := []state.ContextMenuItem{
							{Header: i18n.L("新建 (New)", "New")},
							{Icon: "file-plus", Label: i18n.L("新建文件…", "New File…"), OnClick: func() { s.OpenNewFileModal(dirPath) }},
							{Icon: "folder-plus", Label: i18n.L("新建目录…", "New Directory…"), OnClick: func() { s.OpenNewFolderModal(dirPath) }},
							{Sep: true},
							{Icon: "file-search", Label: i18n.L("在此目录中查找…", "Find in Files…"), Kbd: "⇧⌘F", OnClick: func() {
								s.SETab = "text"
								s.SEQuery = ""
								s.Modal = state.ModalSearchEvery
							}},
							{Icon: "square-terminal", Label: i18n.L("在终端中打开", "Open in Terminal"), OnClick: func() {
								s.Layout.Activate(dock.ToolTerminal, false)
								ts := s.ActiveTermSession()
								if ts == nil {
									ts = s.NewTerminalSession()
								}
								if proj.Path != "" {
									s.ExecTerminalCommand(ts, "cd "+filepath.Join(proj.Path, filepath.FromSlash(dirPath)))
								}
							}},
							{Icon: "folder-open", Label: i18n.L("在 Finder 中显示", "Reveal in Finder"), Disabled: proj.Path == "", OnClick: func() {
								s.RevealInFinder(dirPath)
							}},
							{Sep: true},
							{Icon: "copy", Label: i18n.L("复制相对路径", "Copy Relative Path"), OnClick: func() {
								c.WriteClipboard(dirPath)
								s.Toast("ok", i18n.L("已复制路径：", "Copied path: ")+dirPath)
							}},
							{Icon: "copy", Label: i18n.L("复制绝对路径", "Copy Absolute Path"), Disabled: proj.Path == "", OnClick: func() {
								full := filepath.Join(proj.Path, filepath.FromSlash(dirPath))
								c.WriteClipboard(full)
								s.Toast("ok", i18n.L("已复制路径：", "Copied path: ")+full)
							}},
						}
						if isSubRepo {
							repoRel := subRepo.RelPath
							items = append(items,
								state.ContextMenuItem{Sep: true},
								state.ContextMenuItem{Icon: "git-branch", Label: fmt.Sprintf(i18n.L("管理「%s」分支 (%s)…", "Git Branches for %s (%s)…"), subRepo.Name, subRepo.Branch), Accent: true, OnClick: func() {
									s.ActiveGitRepo = repoRel
									s.Modal = state.ModalBranchPopup
								}},
								state.ContextMenuItem{Icon: "git-commit-horizontal", Label: fmt.Sprintf(i18n.L("查看「%s」Git 日志", "Show Git Log for %s"), subRepo.Name), OnClick: func() {
									s.GitRepoFilter = repoRel
									s.ActiveGitRepo = repoRel
									s.Layout.Activate(dock.ToolGit, false)
								}},
							)
						}
						items = append(items,
							state.ContextMenuItem{Sep: true},
							state.ContextMenuItem{Icon: "pencil", Label: i18n.L("重命名…", "Rename…"), Kbd: "⇧F6", OnClick: func() { s.OpenRenameModal(dirPath) }},
						)
						if excluded {
							items = append(items, state.ContextMenuItem{
								Icon: "eye", Label: i18n.L("取消排除此目录", "Unexclude Directory"), OnClick: func() {
									s.RemoveFileTreeExclude(dirPath)
									s.RemoveFileTreeExclude(dirBase)
								},
							})
						} else {
							items = append(items, state.ContextMenuItem{
								Icon: "eye-off", Label: fmt.Sprintf(i18n.L("标记为排除目录「%s」", "Mark Directory as Excluded (%s)"), dirBase), OnClick: func() {
									s.AddFileTreeExclude(dirPath)
								},
							})
						}
						items = append(items,
							state.ContextMenuItem{Icon: "trash-2", Label: i18n.L("删除目录…", "Delete Directory…"), Danger: true, OnClick: func() {
								s.ProdConfirmTitle = i18n.L("确认删除目录？", "Delete Directory?")
								s.ProdConfirmDesc = fmt.Sprintf(i18n.L("即将永久删除目录「%s」及其所有内容，确认继续吗？", "Permanently delete directory %q and all its contents?"), dirPath)
								s.ProdConfirmFn = func() { s.DeleteProjectPath(dirPath) }
								s.Modal = state.ModalConfirmProd
							}},
							state.ContextMenuItem{Sep: true},
							state.ContextMenuItem{Header: "Omni Agent"},
							state.ContextMenuItem{Icon: "sparkles", Label: i18n.L("将此目录附加给 Agent", "Attach Folder to Agent"), Accent: true, OnClick: func() {
								s.AddContext(agent.ContextRef{Kind: "file", Label: dirPath + "/"})
								s.Layout.AgentCollapsed = false
							}},
							state.ContextMenuItem{Icon: "book-open", Label: i18n.L("让 Agent 梳理此目录结构", "Ask Agent to Explain Folder"), OnClick: func() {
								s.AddContext(agent.ContextRef{Kind: "file", Label: dirPath + "/"})
								s.DraftText = fmt.Sprintf(i18n.L("请梳理目录 %s/ 下的模块职责与核心代码结构", "Explain the modules and structure under %s/"), dirPath)
								s.Layout.AgentCollapsed = false
								s.View = "thread"
							}},
						)
						s.OpenContextMenu(i18n.L("目录 · ", "Directory · ")+dirBase, items)
					}
					return open
				}

				renderFileRow := func(name, fullPath string, depth int, excluded bool) {
					c.Key("ft-" + proj.ID + "-" + fullPath)
					padL := float32(8 + depth*12 + 16)
					active := ws.IDE.ActiveFile == fullPath
					row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 8, 0, padL).
						AlignItems(ui.Center).Justify(ui.Start).Gap(5).Cursor(ui.CursorPointer).Label(name)
					if excluded {
						row.Opacity(0.45)
					}
					if active {
						row.Background(p.AccentSoft)
					} else if row.Hovered() {
						row.Background(p.BgHover)
					}
					nameCol := p.Tx2
					if active {
						nameCol = p.Tx
					} else if st := diffStatus(s, fullPath); st == "M" {
						nameCol = p.VcsMod
					} else if st == "A" {
						nameCol = p.Green
					}
					row.Children(func() {
						widgets.Icon(c, fileIconName(fullPath), 13.5, p.FileIconColor(filepath.Ext(fullPath)))
						ui.Text(c, name).FontSize(12.5).TextColor(nameCol).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if excluded {
							ui.Text(c, i18n.L("已排除", "excl")).FontSize(9.5).TextColor(p.Tx3).SingleLine().Shrink(0)
						} else if isAgentDiff(s, fullPath) {
							widgets.Icon(c, "sparkles", 11.5, p.Accent)
						}
					})
					if row.Clicked() {
						if strings.HasSuffix(fullPath, ".http") || strings.HasSuffix(fullPath, ".rest") {
							s.HTTPActiveFile = fullPath
							s.Layout.Activate(dock.ToolHTTP, false)
						} else {
							s.OpenFile(fullPath, 0)
						}
					}
					if row.RightClicked() {
						fp := fullPath
						base := filepath.Base(fp)
						ext := filepath.Ext(fp)
						parentDir := filepath.ToSlash(filepath.Dir(fp))
						if parentDir == "." {
							parentDir = ""
						}
						isTest := strings.HasSuffix(fp, "_test.go") || strings.HasSuffix(fp, ".test.ts") || strings.HasSuffix(fp, ".test.tsx") || strings.HasSuffix(fp, "Test.java")
						var fileRuns []runcfg.RunnableEntry
						if s.Layout.IsToolEnabled(dock.ToolRun) || s.Layout.IsToolEnabled(dock.ToolDebug) {
							if body, ok := proj.ReadFile(fp); ok {
								fileRuns = runcfg.DetectRunnables(fp, body, proj.Path)
							}
						}
						items := []state.ContextMenuItem{
							{Icon: "file-code", Label: i18n.L("打开文件", "Open File"), OnClick: func() { s.OpenFile(fp, 1) }},
						}
						if len(fileRuns) > 0 {
							first := fileRuns[0]
							if s.Layout.IsToolEnabled(dock.ToolRun) {
								items = append(items, state.ContextMenuItem{Icon: "play", Label: fmt.Sprintf(i18n.L("运行 '%s'", "Run '%s'"), first.Name), Kbd: "⌃R", Accent: true, OnClick: func() { s.RunOrDebugEntry(first, false) }})
							}
							if s.Layout.IsToolEnabled(dock.ToolDebug) {
								items = append(items, state.ContextMenuItem{Icon: "bug", Label: fmt.Sprintf(i18n.L("调试 '%s'", "Debug '%s'"), first.Name), Kbd: "⌃D", OnClick: func() { s.RunOrDebugEntry(first, true) }})
							}
						}
						items = append(items,
							state.ContextMenuItem{Sep: true},
							state.ContextMenuItem{Icon: "file-plus", Label: i18n.L("在同级目录新建文件…", "New File in Same Dir…"), OnClick: func() { s.OpenNewFileModal(parentDir) }},
							state.ContextMenuItem{Icon: "pencil", Label: i18n.L("重命名…", "Rename…"), Kbd: "⇧F6", OnClick: func() { s.OpenRenameModal(fp) }},
							state.ContextMenuItem{Sep: true},
							state.ContextMenuItem{Icon: "copy", Label: i18n.L("复制文件名", "Copy File Name"), OnClick: func() {
								c.WriteClipboard(base)
								s.Toast("ok", i18n.L("已复制：", "Copied: ")+base)
							}},
							state.ContextMenuItem{Icon: "copy", Label: i18n.L("复制相对路径", "Copy Relative Path"), OnClick: func() {
								c.WriteClipboard(fp)
								s.Toast("ok", i18n.L("已复制路径：", "Copied path: ")+fp)
							}},
							state.ContextMenuItem{Icon: "copy", Label: i18n.L("复制绝对路径", "Copy Absolute Path"), Disabled: proj.Path == "", OnClick: func() {
								full := filepath.Join(proj.Path, filepath.FromSlash(fp))
								c.WriteClipboard(full)
								s.Toast("ok", i18n.L("已复制路径：", "Copied path: ")+full)
							}},
							state.ContextMenuItem{Icon: "folder-open", Label: i18n.L("在 Finder 中显示", "Reveal in Finder"), Disabled: proj.Path == "", OnClick: func() {
								s.RevealInFinder(fp)
							}},
						)
						if s.Layout.IsToolEnabled(dock.ToolTerminal) {
							items = append(items, state.ContextMenuItem{Icon: "square-terminal", Label: i18n.L("在终端中打开所在目录", "Open Containing Dir in Terminal"), OnClick: func() {
								s.Layout.Activate(dock.ToolTerminal, false)
								ts := s.ActiveTermSession()
								if ts == nil {
									ts = s.NewTerminalSession()
								}
								if proj.Path != "" {
									s.ExecTerminalCommand(ts, "cd "+filepath.Join(proj.Path, filepath.FromSlash(parentDir)))
								}
							}})
						}
						if s.Layout.IsToolEnabled(dock.ToolGit) || s.Layout.IsToolEnabled(dock.ToolChanges) {
							items = append(items, state.ContextMenuItem{Sep: true})
							if s.Layout.IsToolEnabled(dock.ToolGit) {
								items = append(items, state.ContextMenuItem{Icon: "history", Label: i18n.L("查看文件 Git 历史", "Show Git History"), OnClick: func() {
									s.ShowFileGitHistory(fp)
								}})
							}
							if s.Layout.IsToolEnabled(dock.ToolChanges) {
								items = append(items, state.ContextMenuItem{Icon: "git-compare", Label: i18n.L("查看 Git 差异", "Show Git Diff"), Disabled: !isDiffFile(s, fp), OnClick: func() {
									s.DiffSelected = fp
									s.Layout.Activate(dock.ToolChanges, false)
								}})
							}
						}
						items = append(items, state.ContextMenuItem{Sep: true})
						if excluded {
							items = append(items, state.ContextMenuItem{
								Icon: "eye", Label: i18n.L("取消排除此文件", "Unexclude File"), OnClick: func() {
									s.RemoveFileTreeExclude(fp)
									s.RemoveFileTreeExclude(base)
									if ext != "" {
										s.RemoveFileTreeExclude("*" + ext)
									}
								},
							})
						} else {
							items = append(items, state.ContextMenuItem{
								Icon: "eye-off", Label: fmt.Sprintf(i18n.L("在目录树中排除「%s」", "Exclude %q from Tree"), base), OnClick: func() {
									s.AddFileTreeExclude(fp)
								},
							})
							if ext != "" {
								items = append(items, state.ContextMenuItem{
									Icon: "eye-off", Label: fmt.Sprintf(i18n.L("排除全部 *%s 文件", "Exclude all *%s files"), ext), OnClick: func() {
										s.AddFileTreeExclude("*" + ext)
									},
								})
							}
						}
						items = append(items,
							state.ContextMenuItem{Icon: "trash-2", Label: i18n.L("删除文件…", "Delete File…"), Danger: true, OnClick: func() {
								s.ProdConfirmTitle = i18n.L("确认删除文件？", "Delete File?")
								s.ProdConfirmDesc = fmt.Sprintf(i18n.L("即将永久删除文件「%s」，确认继续吗？", "Permanently delete file %q?"), fp)
								s.ProdConfirmFn = func() { s.DeleteProjectPath(fp) }
								s.Modal = state.ModalConfirmProd
							}},
							state.ContextMenuItem{Sep: true},
							state.ContextMenuItem{Header: "Omni Agent"},
							state.ContextMenuItem{Icon: "sparkles", Label: i18n.L("让 Agent 解释此文件", "Ask Agent to Explain"), Accent: true, OnClick: func() {
								s.AddContext(agent.ContextRef{Kind: "file", Label: base})
								s.DraftText = "请解释 " + fp + " 的职责与核心流程"
								s.Layout.AgentCollapsed = false
								s.View = "thread"
							}},
						)
						if !isTest {
							items = append(items, state.ContextMenuItem{
								Icon: "flask-conical", Label: i18n.L("让 Agent 编写单元测试", "Ask Agent to Write Tests"), OnClick: func() {
									s.AddContext(agent.ContextRef{Kind: "file", Label: base})
									s.DraftText = "请为 " + fp + " 编写完整的单元测试"
									s.Layout.AgentCollapsed = false
									s.View = "thread"
								},
							})
						}
						s.OpenContextMenu(base, items)
					}
				}

				// Helper to render Java Package nodes under a source root (Compact or Flatten)
				var renderJavaPkgs func(pkgs []*state.JavaPackageNode, depth int)
				renderJavaPkgs = func(pkgs []*state.JavaPackageNode, depth int) {
					for _, pk := range pkgs {
						if renderDirRow(pk.PkgName, pk.FullPath, depth, true, false, false, false) {
							renderJavaPkgs(pk.Children, depth+1)
							for _, f := range pk.Files {
								excl := s.IsExcludedInTree(f.RelPath, f.Name)
								if excl && !s.FileTreeShowExcluded {
									continue
								}
								renderFileRow(f.Name, f.RelPath, depth+1, excl)
							}
						}
					}
				}

				exclFilter := func(rel, name string) bool {
					return s.IsExcludedInTree(rel, name) && !s.FileTreeShowExcluded
				}
				exclKey := fmt.Sprintf("%v|%s", s.FileTreeShowExcluded, strings.Join(s.FileTreeExcluded, "\x00"))

				if proj.DiskBacked && proj.Path != "" {
					var walkDisk func(relDir string, depth int)
					walkDisk = func(relDir string, depth int) {
						entries := proj.ReadDir(relDir)
						for _, e := range entries {
							excl := s.IsExcludedInTree(e.RelPath, e.Name)
							if excl && !s.FileTreeShowExcluded {
								continue
							}
							if e.IsDir {
								isRoot, isTestRoot := state.IsJavaSourceRoot(e.RelPath)
								if isRoot && pkgMode != "dir" {
									if renderDirRow(e.Name, e.RelPath, depth, false, !isTestRoot, isTestRoot, excl) {
										pkgs := state.CachedJavaPackageTree(proj, e.RelPath, pkgMode == "flat", exclKey, exclFilter)
										renderJavaPkgs(pkgs, depth+1)
										// Also render any loose files directly inside source root
										for _, se := range proj.ReadDir(e.RelPath) {
											if !se.IsDir {
												fExcl := s.IsExcludedInTree(se.RelPath, se.Name)
												if fExcl && !s.FileTreeShowExcluded {
													continue
												}
												renderFileRow(se.Name, se.RelPath, depth+1, fExcl)
											}
										}
									}
									continue
								}
								if renderDirRow(e.Name, e.RelPath, depth, false, false, false, excl) {
									walkDisk(e.RelPath, depth+1)
								}
							} else {
								renderFileRow(e.Name, e.RelPath, depth, excl)
							}
						}
					}
					walkDisk("", 0)
				} else {
					paths := make([]string, 0, len(proj.Files))
					for k := range proj.Files {
						paths = append(paths, k)
					}
					sort.Strings(paths)
					nodes := state.BuildFileTree(paths)
					var walk func(list []*state.CompactedTreeNode, depth int)
					walk = func(list []*state.CompactedTreeNode, depth int) {
						for _, nd := range list {
							excl := s.IsExcludedInTree(nd.FullPath, nd.Name)
							if excl && !s.FileTreeShowExcluded {
								continue
							}
							if nd.IsDir {
								isRoot, isTestRoot := state.IsJavaSourceRoot(nd.FullPath)
								if isRoot && pkgMode != "dir" {
									if renderDirRow(nd.Name, nd.FullPath, depth, false, !isTestRoot, isTestRoot, excl) {
										pkgs := state.CachedJavaPackageTree(proj, nd.FullPath, pkgMode == "flat", exclKey, exclFilter)
										renderJavaPkgs(pkgs, depth+1)
									}
									continue
								}
								if renderDirRow(nd.Name, nd.FullPath, depth, false, false, false, excl) {
									walk(nd.Children, depth+1)
								}
							} else {
								renderFileRow(nd.Name, nd.FullPath, depth, excl)
							}
						}
					}
					walk(nodes, 0)
				}

				// Attached other-project workspaces at bottom of file tree (F-WS-24)
				if th := s.ActiveThread(); th != nil && len(th.Attached) > 0 {
					ui.Box(c).Height(1).FillWidth().Background(p.Line).Margin(8, 8)
					ui.Text(c, "附加的工作区").FontSize(10.5).FontWeight(600).TextColor(p.Tx3).Padding(2, 10, 4, 10)
					for _, att := range th.Attached {
						a := att
						aws := s.Workspaces[a.Workspace]
						if aws == nil {
							continue
						}
						var aproj *state.Project
						for _, pr := range s.Projects {
							if pr.ID == aws.Project {
								aproj = pr
								break
							}
						}
						if aproj == nil {
							continue
						}
						modeLbl, modeCol := "只读", p.Yellow
						if a.Mode == "rw" {
							modeLbl, modeCol = "可写", p.Green
						}
						ui.Row(c).Height(25).FillWidth().Padding(0, 8, 0, 10).Gap(5).AlignItems(ui.Center).Children(func() {
							widgets.Icon(c, "link-2", 12.5, p.Tx3)
							ui.Text(c, aproj.Name).FontSize(12).FontWeight(600).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
							widgets.Chip(c, p, "", modeLbl, modeCol, modeCol.Alpha(0.14))
						})
						apaths := make([]string, 0, len(aproj.Files))
						for k := range aproj.Files {
							apaths = append(apaths, k)
						}
						sort.Strings(apaths)
						for _, fp := range apaths {
							rel := fp
							frow := ui.ButtonBase(c).Height(23).FillWidth().Padding(0, 8, 0, 24).
								AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("附加文件 " + rel)
							if frow.Hovered() {
								frow.Background(p.BgHover)
							}
							frow.Children(func() {
								widgets.Icon(c, fileIconName(rel), 12.5, p.FileIconColor(filepath.Ext(rel)))
								ui.Text(c, filepath.Base(rel)).FontSize(12).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
							})
							if frow.Clicked() {
								s.ForeignFileWS = a.Workspace
								s.EnsureEditorState(aproj.ID, rel)
								if ws.IDE != nil {
									found := false
									for _, of := range ws.IDE.OpenFiles {
										if of == rel {
											found = true
											break
										}
									}
									if !found {
										ws.IDE.OpenFiles = append(ws.IDE.OpenFiles, rel)
									}
									ws.IDE.ActiveFile = rel
								}
								// Ensure EditorStates maps active project key too so editor.View renders content
								if ed := s.EnsureEditorState(aproj.ID, rel); ed != nil {
									s.EditorStates[proj.ID+":"+rel] = ed
								}
							}
						}
					}
				}
			})
		})
	})
}

func folderIconName(name string, open bool) string {
	if open {
		return "folder-open"
	}
	lower := strings.ToLower(name)
	switch lower {
	case ".github", ".vscode", ".claude", ".idea", ".omni", "config", "configs", "deploy", "k8s", "helm", ".husky":
		return "folder-cog"
	case "src", "cmd", "internal", "pkg", "api", "server", "backend", "client", "web", "app", "lib", "packages":
		return "folder-code"
	default:
		return "folder"
	}
}

func fileIconName(path string) string {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case base == "dockerfile" || strings.HasPrefix(base, "dockerfile.") || strings.Contains(base, "docker-compose") || base == "compose.yml" || base == "compose.yaml":
		return "container"
	case base == "makefile" || base == "justfile" || base == "gradlew" || base == "mvnw":
		return "hammer"
	case strings.HasPrefix(base, ".env") || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key"):
		return "file-key"
	case base == ".gitignore" || base == ".gitattributes" || base == ".gitmodules":
		return "git-branch"
	case base == ".editorconfig" || base == "go.mod" || base == "go.sum" || base == "cargo.toml" || base == "cargo.lock" || base == "pyproject.toml" || base == "package.json" || base == "package-lock.json" || base == "pnpm-lock.yaml" || base == "yarn.lock" || base == "pubspec.yaml" || base == "pom.xml" || strings.HasPrefix(base, "build.gradle") || strings.HasPrefix(base, "tsconfig") || strings.HasPrefix(base, ".eslint") || strings.HasPrefix(base, ".prettier"):
		return "file-cog"
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".http", ".rest":
		return "globe"
	case ".md", ".txt", ".rst", ".adoc":
		return "file-text"
	case ".json", ".yaml", ".yml", ".toml", ".xml":
		return "file-json"
	case ".sql":
		return "database"
	case ".sh", ".zsh", ".bash", ".fish", ".bat", ".ps1":
		return "file-terminal"
	case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".ico", ".bmp":
		return "file-image"
	case ".zip", ".tar", ".gz", ".tgz", ".jar", ".war", ".7z", ".rar":
		return "file-archive"
	case ".csv", ".tsv", ".xlsx":
		return "file-spreadsheet"
	case ".css", ".scss", ".less":
		return "file-type"
	case ".java", ".kt", ".kts":
		return "coffee"
	case ".ini", ".cfg", ".conf", ".properties":
		return "file-sliders"
	default:
		return "file-code"
	}
}

func isDiffFile(s *state.AppState, path string) bool {
	for _, d := range s.WorkspaceDiffs() {
		if d.Path == path {
			return true
		}
	}
	return false
}

func diffStatus(s *state.AppState, path string) string {
	for _, d := range s.WorkspaceDiffs() {
		if d.Path == path {
			return d.Status
		}
	}
	return ""
}

func isAgentDiff(s *state.AppState, path string) bool {
	for _, d := range s.WorkspaceDiffs() {
		if d.Path == path && d.AgentMade {
			return true
		}
	}
	return false
}

func closeTab(ws *workspace.Workspace, path string) {
	out := make([]string, 0, len(ws.IDE.OpenFiles))
	for _, f := range ws.IDE.OpenFiles {
		if f != path {
			out = append(out, f)
		}
	}
	ws.IDE.OpenFiles = out
	if ws.IDE.ActiveFile == path {
		if len(out) > 0 {
			ws.IDE.ActiveFile = out[len(out)-1]
		} else {
			ws.IDE.ActiveFile = ""
		}
	}
}

func formatBlameInlay(s *state.AppState, dirtyDiff bool) string {
	var parts []string
	if dirtyDiff {
		if s.BlameAuthor {
			parts = append(parts, i18n.L("本地未提交", "Uncommitted"))
		}
		if s.BlameDate {
			parts = append(parts, i18n.L("工作区改动", "Working Tree"))
		}
	} else if len(s.GitCommits) > 0 {
		cm := s.GitCommits[0]
		if s.BlameAuthor && cm.Author != "" {
			parts = append(parts, cm.Author)
		}
		if s.BlameDate && cm.Date != "" {
			parts = append(parts, cm.Date)
		}
		if s.BlameSummary && cm.Message != "" {
			msg := cm.Message
			if len([]rune(msg)) > 36 {
				msg = string([]rune(msg)[:36]) + "…"
			}
			parts = append(parts, msg)
		}
		if s.BlameHash && cm.ShortHash != "" {
			parts = append(parts, cm.ShortHash)
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "git blame")
	}
	return "  " + strings.Join(parts, " · ")
}

func toggleBreakpoint(ws *workspace.Workspace, file string, line int) {
	if ws.IDE.Breakpoints == nil {
		ws.IDE.Breakpoints = map[string][]int{}
	}
	list := ws.IDE.Breakpoints[file]
	for i, l := range list {
		if l == line {
			ws.IDE.Breakpoints[file] = append(list[:i], list[i+1:]...)
			return
		}
	}
	if !state.IsDebuggableFile(file) {
		return
	}
	ws.IDE.Breakpoints[file] = append(list, line)
}

// editorLineColAtPoint converts local editor pointer coordinates (x, y) into 1-based line and 0-based rune column,
// matching mygo/ui/editor/editor.go:gutterWidth() and paint.go:layout() pixel-for-pixel (including DiffBase bar).
func editorLineColAtPoint(ed *editor.State, x, y float32) (int, int, bool) {
	if ed == nil || ed.Buffer == nil || ed.Buffer.LineCount() == 0 || x < 0 || y < 0 {
		return 0, 0, false
	}
	lineCount := ed.Buffer.LineCount()
	fontSize := ed.Font.Size
	if fontSize <= 0 {
		fontSize = 12.5
	}
	lhMult := ed.LineHeight
	if lhMult <= 0 {
		lhMult = 1.55
	}
	lh := fontSize * lhMult
	if lineCount >= 2 {
		if measured := float32(ed.LineTop(1) - ed.LineTop(0)); measured > 4 {
			lh = measured
		}
	}
	charW := fontSize * 0.602

	// Match mygo/ui/editor/editor.go:gutterWidth() exactly:
	digits := 3
	for n := lineCount; n >= 1000; n /= 10 {
		digits++
	}
	gutterW := float32(digits)*charW + charW*1.5
	if !ed.NoFolding {
		gutterW += lh * 0.8
	}
	if ed.DiffBase != nil {
		gutterW += 6
	}
	if gutterW > 0 {
		gutterW += 4
	}
	gutterW = float32(math.Ceil(float64(gutterW)))
	textX := gutterW + 4
	if x < textX {
		return 0, 0, false
	}

	// Binary search line index via LineTop
	contentY := float64(y) + ed.ScrollY()
	lo, hi := 0, lineCount-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if ed.LineTop(mid) <= contentY {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	lineIdx := lo
	if contentY < ed.LineTop(lineIdx) || contentY > ed.LineTop(lineIdx)+float64(lh)*1.5 {
		return 0, 0, false
	}

	lineStr := ed.Buffer.Line(lineIdx)
	tabSize := ed.TabSize
	if tabSize <= 0 {
		tabSize = 4
	}
	relX := x - textX
	colPx := float32(0)
	visualCol := 0
	runes := []rune(lineStr)
	for i, r := range runes {
		w := charW
		if r == '\t' {
			step := tabSize - (visualCol % tabSize)
			w = float32(step) * charW
			visualCol += step
		} else if r >= 0x1100 {
			w = charW * 1.9
			visualCol += 2
		} else {
			visualCol++
		}
		if relX < colPx+w {
			return lineIdx + 1, i, true
		}
		colPx += w
	}
	if len(runes) > 0 && relX <= colPx+charW {
		return lineIdx + 1, len(runes) - 1, true
	}
	return 0, 0, false
}

func runeColToByteCol(lineStr string, runeCol int) int {
	if runeCol <= 0 {
		return 0
	}
	runes := []rune(lineStr)
	if runeCol > len(runes) {
		runeCol = len(runes)
	}
	return len(string(runes[:runeCol]))
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// renderCmdHoverOverlay draws a sleek non-blocking IDEA/GoLand Cmd/Opt+Cmd/Shift+Cmd Hover card near the mouse pointer.
func renderCmdHoverOverlay(c *ui.Context, p theme.Palette, s *state.AppState) {
	winW, winH := c.Size()
	cardW := float32(400)
	x := s.PointerX - 16
	if x+cardW > winW-12 {
		x = winW - cardW - 12
	}
	if x < 12 {
		x = 12
	}
	y := s.PointerY - 58
	if y < 48 {
		y = s.PointerY + 20
	}
	if y+54 > winH-12 {
		y = winH - 66
	}

	accent := p.Accent
	ic := "navigation"
	actionChip := i18n.L("⌘+Click 跳转", "⌘+Click Jump")
	switch s.CmdHoverMode {
	case "impl":
		accent = p.Green
		ic = "git-fork"
		actionChip = i18n.L("⌥⌘+Click 进入实现", "⌥⌘+Click Impl")
	case "type":
		accent = p.Purple
		ic = "box"
		actionChip = i18n.L("⇧⌘+Click 类型", "⇧⌘+Click Type")
	default:
		if s.CmdHoverIsDecl {
			ic = "search-code"
			actionChip = ""
		}
	}

	ui.Overlay(c, func() {
		ui.Column(c).Absolute().Left(x).Top(y).MaxWidth(cardW).Padding(6, 10).Gap(3).
			Radius(8).Background(p.BgElev).Border(1, accent.Alpha(0.55)).
			Shadow(0, 8, 24, 0, p.Shadow1).PassThrough().Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, ic, 12.5, accent)
				ui.Text(c, s.CmdHoverSig).Font("monospace").FontSize(11.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if s.CmdHoverBadge != "" {
					widgets.Chip(c, p, "", s.CmdHoverBadge, p.Yellow, p.Yellow.Alpha(0.14))
				}
				ui.Text(c, s.CmdHoverTarget).Font("monospace").FontSize(10.5).TextColor(p.Tx2).SingleLine().Ellipsis("…")
				if actionChip != "" {
					widgets.Chip(c, p, "", actionChip, accent, accent.Alpha(0.14))
				}
			})
		})
	})
}
