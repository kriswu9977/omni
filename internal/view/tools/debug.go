package tools

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/runcfg"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// DebugView renders Tool Window 4 in authentic IntelliJ IDEA Debug style:
// Multi-session tabs, left vertical action strip (Rerun/Resume/Stop/Breakpoints/Mute),
// top Stepping & Debugger|Console|Breakpoints tabs, draggable Frames <-> Variables/Watches split,
// and real project-aware breakpoints + live source line preview (F-DB-01~07).
func DebugView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	ds := s.ActiveDebugSession()
	projDbgSessions := s.ProjectDebugSessions(s.ProjectID)
	otherDbgSessions := s.OtherProjectsDebugSessions()
	rc := s.ActiveRunConfig()
	bps := s.AllBreakpoints()

	active := (ds != nil && (ds.Active || ds.HasExit || len(ds.Console) > 0)) || (len(s.DebugSessions) == 0 && s.DebugActive)
	paused := s.DebugPaused
	curFile := s.DebugFile
	curLine := s.DebugLine
	engine := s.DebugEngine
	if ds != nil {
		paused = ds.Paused
		curFile = ds.File
		curLine = ds.Line
		engine = ds.Engine
	}
	if engine == "" && rc != nil {
		engine = runcfg.DebuggerEngine(rc.Type)
	}
	if engine == "" {
		engine = "Delve (dlv)"
	}

	sub := ""
	if active && ds != nil {
		sub = ds.Engine
	} else if active && rc != nil {
		sub = rc.Name + " · " + engine
	}

	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		ToolHeader(c, p, s, comp, dock.ToolDebug, "bug", i18n.L("调试", "Debug"), sub, func() {
			// Multi-session Debug tabs scoped cleanly to the active project
			for _, item := range projDbgSessions {
				sess := item
				on := ds != nil && ds.ID == sess.ID
				tabBg := ui.Transparent
				fg := p.Tx2
				if on {
					tabBg = p.BgActive
					fg = p.Tx
				}
				ui.Row(c).Height(24).Padding(0, 5, 0, 7).Radius(6).Background(tabBg).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
					b := ui.ButtonBase(c).Height(22).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(sess.ConfigName)
					b.Children(func() {
						dotCol := p.Tx3
						if sess.Paused {
							dotCol = p.Yellow
						} else if sess.Active && sess.Running {
							dotCol = p.Green
						} else if sess.HasExit && sess.ExitCode != 0 {
							dotCol = p.Red
						}
						ui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
						ui.Text(c, sess.ConfigName).FontSize(11.5).FontWeight(func() int {
							if on {
								return 600
							}
							return 400
						}()).TextColor(fg).SingleLine()
					})
					if b.Clicked() {
						s.SelectDebugSession(sess.ID)
					}
					if widgets.IconBtn(c, p, "x", i18n.L("关闭调试标签", "Close Debug Tab"), 16, p.Tx3, false).Clicked() {
						s.CloseDebugSession(sess.ID)
					}
				})
			}

			// Compact icon + count badge for background debug sessions in OTHER open projects
			if len(otherDbgSessions) > 0 {
				tip := fmt.Sprintf(i18n.L("其他项目调试中 (%d) · 点击切换", "Debugging in Other Projects (%d) · Click to switch"), len(otherDbgSessions))
				ob := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(5).AlignItems(ui.Center).Gap(3).
					Cursor(ui.CursorPointer).Label(fmt.Sprintf("其他项目调试中 (%d)", len(otherDbgSessions)))
				if ob.Hovered() {
					ob.Background(p.BgHover)
				}
				ob.Children(func() {
					widgets.Icon(c, "layers", 12, p.Yellow)
					ui.Text(c, fmt.Sprint(len(otherDbgSessions))).Font("monospace").FontSize(10.5).FontWeight(600).TextColor(p.Yellow).SingleLine()
				})
				widgets.AttachTooltip(c, p, ob, tip)
				if ob.Clicked() {
					var items []state.ContextMenuItem
					for _, ods := range otherDbgSessions {
						od := ods
						items = append(items, state.ContextMenuItem{
							Icon: "bug", Accent: true,
							Label: fmt.Sprintf("%s · %s", od.ProjectName, od.ConfigName),
							OnClick: func() {
								s.SwitchToProject(od.ProjectID)
								s.SelectDebugSession(od.ID)
								s.Layout.Activate(dock.ToolDebug, false)
							},
						})
					}
					s.OpenContextMenu(i18n.L("后台调试中的其他项目", "Debugging in Other Projects"), items)
				}
			}

			if active && paused {
				locLbl := fmt.Sprintf(i18n.L("已暂停 · 行 %d", "Paused · L%d"), curLine)
				if curFile != "" {
					locLbl = fmt.Sprintf(i18n.L("已暂停 · %s:%d", "Paused · %s:%d"), filepath.Base(curFile), curLine)
				}
				widgets.Chip(c, p, "pause", locLbl, p.Yellow, p.Yellow.Alpha(0.15))
			} else if ds != nil && ds.HasExit {
				cCol := p.Green
				if ds.ExitCode != 0 {
					cCol = p.Red
				}
				widgets.Chip(c, p, "circle-check", fmt.Sprintf(i18n.L("已结束 · %d", "Exited · %d"), ds.ExitCode), cCol, cCol.Alpha(0.14))
			}
		})

		if !active {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(20).Children(func() {
				widgets.Icon(c, "bug", 28, p.Tx3)
				ui.Text(c, i18n.L("当前没有活动调试会话", "No Active Debug Session")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("支持 Go (Delve) / Node.js / Python (debugpy) / Java (JDWP)，点击编辑器行号即可设置断点",
					"Unified IDEA debugger for Go (Delve), Node.js, Python (debugpy), and Java (JDWP). Click editor gutter to set breakpoints.")).
					FontSize(12).TextColor(p.Tx3)
				ui.Row(c).Gap(8).Children(func() {
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "bug", i18n.L("开始调试", "Start Debugging"), "⌃D").Clicked() {
						s.StartDebugConfig(nil)
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "play", i18n.L("运行", "Run"), "⌃R").Clicked() {
						s.StartRunConfig(nil)
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "sliders-horizontal", i18n.L("配置…", "Edit Configs…"), "").Clicked() {
						s.OpenRunConfigDialog()
					}
				})
				// Active Breakpoints list in empty state (F-DB-07)
				if len(bps) > 0 {
					ui.Column(c).Width(420).Margin(8, 0, 0, 0).Padding(10).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(4).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c, fmt.Sprintf(i18n.L("已设置的断点 (%d)", "Active Breakpoints (%d)"), len(bps))).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
							if widgets.IconBtn(c, p, "trash-2", i18n.L("清除全部断点", "Clear All Breakpoints"), 20, p.Tx3, false).Clicked() {
								s.ClearAllBreakpoints()
							}
						})
						for _, bp := range bps {
							item := bp
							row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6).Radius(5).
								Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(fmt.Sprintf("%s:%d", item.File, item.Line))
							if row.Hovered() {
								row.Background(p.BgHover)
							}
							row.Children(func() {
								ui.Box(c).Size(7, 7).Radius(3.5).Background(p.Red).Shrink(0)
								ui.Text(c, fmt.Sprintf("%s:%d", filepath.Base(item.File), item.Line)).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine()
								if item.LineText != "" {
									ui.Text(c, item.LineText).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
								}
							})
							if row.Clicked() {
								s.OpenFile(item.File, item.Line)
							}
						}
					})
				}
			})
			return
		}

		if s.DebugTopTab == "" {
			s.DebugTopTab = "debugger"
		}
		if s.DebugFramesPct <= 0 {
			s.DebugFramesPct = 38
		}

		// Classic IDEA Debug Layout: Left 36px Vertical Action Strip | Right Stepping Bar + Debugger/Console/Breakpoints
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left Vertical Action Strip (IDEA Debug Sidebar)
			ui.Column(c).Width(36).FillHeight().Padding(6, 0).Gap(4).Background(p.BgSide).
				BorderWidth(0, 1, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				if widgets.IconBtn(c, p, "rotate-ccw", i18n.L("重新调试", "Rerun Debug"), 26, p.Green, false).Clicked() {
					if ds != nil {
						s.RerunDebugSession(ds.ID)
					} else {
						s.StartDebugConfig(rc)
					}
				}
				if paused {
					if widgets.IconBtn(c, p, "play", i18n.L("恢复程序 (F9)", "Resume Program (F9)"), 26, p.Green, false).Clicked() {
						s.DebugResume()
					}
				} else {
					if widgets.IconBtn(c, p, "pause", i18n.L("暂停程序", "Pause Program"), 26, p.Yellow, false).Clicked() {
						s.DebugPause()
					}
				}
				stopCol := p.Tx3
				if s.DebugActive || (ds != nil && ds.Active) {
					stopCol = p.Red
				}
				if widgets.IconBtn(c, p, "square", i18n.L("停止调试 (⌘F2)", "Stop Debug (⌘F2)"), 26, stopCol, false).Clicked() {
					s.DebugStop()
				}
				ui.Box(c).Size(18, 1).Background(p.Line2).Margin(2, 0)
				if widgets.IconBtn(c, p, "circle-dot", i18n.L("查看断点", "View Breakpoints"), 26, p.Red, s.DebugTopTab == "breakpoints").Clicked() {
					if s.DebugTopTab == "breakpoints" {
						s.DebugTopTab = "debugger"
					} else {
						s.DebugTopTab = "breakpoints"
					}
				}
				if widgets.IconBtn(c, p, "circle-slash", i18n.L("静音所有断点", "Mute Breakpoints"), 26, p.Tx2, s.DebugMuted).Clicked() {
					s.DebugMuted = !s.DebugMuted
				}
			})

			// Right Main Area
			ui.Column(c).Grow(1).FillHeight().MinWidth(0).Children(func() {
				// IDEA Stepping & Top Tab Toolbar
				ui.Row(c).Height(34).FillWidth().Padding(0, 10).Gap(5).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					// Stepping controls
					if widgets.IconBtn(c, p, "redo-dot", i18n.L("步过 (F8)", "Step Over (F8)"), 24, p.Tx2, false).Clicked() {
						s.DebugStep(1, "Step Over")
					}
					if widgets.IconBtn(c, p, "arrow-down-to-dot", i18n.L("步入 (F7)", "Step Into (F7)"), 24, p.Tx2, false).Clicked() {
						s.DebugStep(1, "Step Into")
					}
					if widgets.IconBtn(c, p, "arrow-up-from-dot", i18n.L("步出 (⇧F8)", "Step Out (⇧F8)"), 24, p.Tx2, false).Clicked() {
						s.DebugStep(-1, "Step Out")
					}
					if widgets.IconBtn(c, p, "calculator", i18n.L("表达式求值 (⌥F8)", "Evaluate Expression (⌥F8)"), 24, p.Tx2, false).Clicked() {
						s.Modal = state.ModalEvalExpr
					}
					widgets.VSep(c, p, 16)

					// IDEA Debugger | Console | Breakpoints Top Tabs
					bpLbl := i18n.L("断点", "Breakpoints")
					if len(bps) > 0 {
						bpLbl = fmt.Sprintf("%s (%d)", bpLbl, len(bps))
					}
					s.DebugTopTab = widgets.Segmented(c, p, s.DebugTopTab, 22, []widgets.SegItem{
						{ID: "debugger", Label: i18n.L("调试器", "Debugger")},
						{ID: "console", Label: i18n.L("控制台", "Console")},
						{ID: "breakpoints", Label: bpLbl},
					}, false)

					if s.DebugTopTab == "debugger" {
						curLay := s.DebugLayout
						if curLay == "" {
							curLay = "auto"
						}
						layIcon := "layout-template"
						layTip := i18n.L("布局：自动（点击切换左右）", "Layout: Auto (click for Left/Right)")
						switch curLay {
						case "h":
							layIcon = "columns-2"
							layTip = i18n.L("布局：左右分栏（点击切换上下）", "Layout: Left/Right (click for Top/Bottom)")
						case "v":
							layIcon = "rows-2"
							layTip = i18n.L("布局：上下分栏（点击切换自动）", "Layout: Top/Bottom (click for Auto)")
						}
						layBtn := widgets.IconBtn(c, p, layIcon, layTip, 24, p.Tx2, curLay != "auto")
						if layBtn.Clicked() {
							switch curLay {
							case "auto":
								s.DebugLayout = "h"
								s.Toast("info", i18n.L("调试布局：左右分栏", "Debug layout: Left / Right"))
							case "h":
								s.DebugLayout = "v"
								s.Toast("info", i18n.L("调试布局：上下分栏", "Debug layout: Top / Bottom"))
							default:
								s.DebugLayout = "auto"
								s.Toast("info", i18n.L("调试布局：自动适应", "Debug layout: Auto"))
							}
						}
						if layBtn.RightClicked() {
							s.OpenContextMenu(i18n.L("调试面板布局", "Debug Panel Layout"), []state.ContextMenuItem{
								{Icon: "layout-template", Label: i18n.L("自动适应", "Auto"), Checked: curLay == "auto", OnClick: func() { s.DebugLayout = "auto" }},
								{Icon: "columns-2", Label: i18n.L("左右分栏", "Left / Right"), Checked: curLay == "h", OnClick: func() { s.DebugLayout = "h" }},
								{Icon: "rows-2", Label: i18n.L("上下分栏", "Top / Bottom"), Checked: curLay == "v", OnClick: func() { s.DebugLayout = "v" }},
							})
						}
					}

					ui.Spacer(c)
					if widgets.IconBtn(c, p, "sparkles", i18n.L("让 Agent 分析当前调试状态", "Ask Agent to Analyze Debug Snapshot"), 24, p.Accent, false).Clicked() {
						loc := fmt.Sprintf("行 %d", curLine)
						if curFile != "" {
							loc = fmt.Sprintf("%s:%d", filepath.Base(curFile), curLine)
						}
						s.AddContext(agent.ContextRef{
							Kind:  "dbg",
							Label: fmt.Sprintf("调试快照 · %s", loc),
						})
						s.DraftText = fmt.Sprintf("请分析当前调试断点 %s 处的调用栈、变量状态与控制台输出", loc)
						s.Layout.AgentCollapsed = false
						s.View = "thread"
						s.Toast("ok", i18n.L("已附带调用栈与变量快照发给 Agent", "Attached debug snapshot to Agent"))
					}
				})

				// Real Project-Aware Inline Source Strip (when paused and Editor isn't showing curFile)
				editorVisible := !s.Layout.Hidden[dock.SideMain] && s.Layout.Active[dock.SideMain] == dock.ToolEditor && (s.Layout.Maximized == "" || s.Layout.Maximized == dock.ToolEditor)
				if !editorVisible && paused && curFile != "" {
					srcProj := s.ProjectID
					if ds != nil && ds.ProjectID != "" {
						srcProj = ds.ProjectID
					}
					srcLine := s.SourceLineInProject(srcProj, curFile, curLine)
					ui.Column(c).FillWidth().Padding(6, 10).Background(p.BgCode).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Gap(2).Shrink(0).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "file-code", 12, p.Cyan)
							ui.Text(c, fmt.Sprintf("%s:%d", curFile, curLine)).Font("monospace").FontSize(11).TextColor(p.Tx2).Grow(1)
							if widgets.IconBtn(c, p, "external-link", i18n.L("打开源码", "Jump to Source"), 22, p.Accent, false).Clicked() {
								if ds != nil {
									s.OpenFileInProject(ds.ProjectID, curFile, curLine)
								} else {
									s.OpenFile(curFile, curLine)
								}
							}
						})
						if srcLine != "" {
							ui.Row(c).FillWidth().Padding(3, 6).Radius(4).Background(p.Yellow.Alpha(0.12)).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, fmt.Sprintf("%d", curLine)).Font("monospace").FontSize(11).TextColor(p.Yellow).Width(28)
								ui.Text(c, srcLine).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
							})
						}
					})
				}

				switch s.DebugTopTab {
				case "console":
					renderDebugConsoleTab(c, p, s, ds)
				case "breakpoints":
					renderDebugBreakpointsTab(c, p, s, bps)
				default:
					// Adaptive & Draggable Frames <-> Variables/Watches Split
					stacked := comp.IDEW < 540
					if s.DebugLayout == "v" {
						stacked = true
					} else if s.DebugLayout == "h" {
						stacked = false
					}
					if stacked {
						spV := ui.SplitVerticalPercent(c, &s.DebugFramesPct, func() {
							renderDebugFrames(c, p, s, ds)
						}, func() {
							renderDebugVarsPane(c, p, s, ds)
						}).Grow(1).FillWidth()
						if spV.Changed() {
							if s.DebugFramesPct < 20 {
								s.DebugFramesPct = 20
							}
							if s.DebugFramesPct > 75 {
								s.DebugFramesPct = 75
							}
						}
					} else {
						spH := ui.SplitPercent(c, &s.DebugFramesPct, func() {
							renderDebugFrames(c, p, s, ds)
						}, func() {
							renderDebugVarsPane(c, p, s, ds)
						}).Grow(1).FillWidth()
						if spH.Changed() {
							if s.DebugFramesPct < 20 {
								s.DebugFramesPct = 20
							}
							if s.DebugFramesPct > 70 {
								s.DebugFramesPct = 70
							}
						}
					}
				}
			})
		})
	})
}

func renderDebugConsoleTab(c *ui.Context, p theme.Palette, s *state.AppState, ds *state.DebugSession) {
	ui.Column(c).Grow(1).FillWidth().Background(p.BgTerm).Children(func() {
		ui.Scroll(c).Grow(1).FillWidth().Padding(8, 12).Children(func() {
			ui.Column(c).FillWidth().Gap(1.5).Selectable().Children(func() {
				if ds != nil && len(ds.Console) > 0 {
					for _, ln := range ds.Console {
						ui.Text(c, ln.Text).Font("monospace").FontSize(12).TextColor(termLineColor(p, ln.Kind))
					}
					return
				}
				if len(s.DebugConsole) == 0 {
					ui.Text(c, i18n.L("暂无调试控制台输出", "No debug console output yet")).Font("monospace").FontSize(12).TextColor(p.Tx3)
					return
				}
				for _, line := range s.DebugConsole {
					ui.Text(c, line).Font("monospace").FontSize(12).TextColor(p.CodeTx)
				}
			})
		})
	})
}

func renderDebugBreakpointsTab(c *ui.Context, p theme.Palette, s *state.AppState, bps []state.BreakpointEntry) {
	ui.Column(c).Grow(1).FillWidth().Background(p.BgPanel).Children(func() {
		ui.Row(c).Height(30).FillWidth().Padding(0, 12).Gap(8).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, fmt.Sprintf(i18n.L("行断点 (%d)", "Line Breakpoints (%d)"), len(bps))).FontSize(11.5).FontWeight(600).TextColor(p.Tx2).Grow(1)
			if len(bps) > 0 {
				if widgets.IconBtn(c, p, "trash-2", i18n.L("清除全部断点", "Clear All Breakpoints"), 22, p.Red, false).Clicked() {
					s.ClearAllBreakpoints()
				}
			}
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(8, 10).Children(func() {
			if len(bps) == 0 {
				ui.Column(c).FillWidth().Padding(20).Center().Gap(6).Children(func() {
					widgets.Icon(c, "circle-dot", 22, p.Tx3)
					ui.Text(c, i18n.L("尚未设置断点", "No Breakpoints Set")).FontSize(12.5).TextColor(p.Tx2)
					ui.Text(c, i18n.L("在右侧代码编辑器行号槽点击即可添加或取消行断点", "Click any line number in the Editor gutter to toggle a line breakpoint")).FontSize(11.5).TextColor(p.Tx3)
				})
				return
			}
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				for _, bp := range bps {
					item := bp
					ui.Row(c).Height(28).FillWidth().Padding(0, 8).Radius(6).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
						btn := ui.ButtonBase(c).Grow(1).FillHeight().Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(item.File)
						btn.Children(func() {
							dotCol := p.Red
							if s.DebugMuted {
								dotCol = p.Tx3
							}
							ui.Box(c).Size(8, 8).Radius(4).Background(dotCol).Shrink(0)
							ui.Text(c, fmt.Sprintf("%s:%d", item.File, item.Line)).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine()
							if item.LineText != "" {
								ui.Text(c, item.LineText).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							}
						})
						if btn.Clicked() {
							s.OpenFile(item.File, item.Line)
						}
						if widgets.IconBtn(c, p, "x", i18n.L("移除断点", "Remove Breakpoint"), 18, p.Tx3, false).Clicked() {
							s.RemoveBreakpoint(item.File, item.Line)
						}
					})
				}
			})
		})
	})
}

func renderDebugFrames(c *ui.Context, p theme.Palette, s *state.AppState, ds *state.DebugSession) {
	threadTitle := i18n.L("调用栈 · Goroutine #1", "Frames · Goroutine #1")
	if ds != nil && ds.Goroutine != "" {
		threadTitle = i18n.L("调用栈 · ", "Frames · ") + ds.Goroutine
	}
	frames := s.DebugFrames
	paused := s.DebugPaused
	if ds != nil {
		paused = ds.Paused
		frames = ds.Frames
	}

	ui.Column(c).Fill().Background(p.BgSide).Children(func() {
		ui.Row(c).Height(28).FillWidth().Padding(0, 10).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, threadTitle).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).SingleLine().Ellipsis("…")
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(4).Children(func() {
			if !paused || len(frames) == 0 {
				msg := i18n.L("暂无暂停调用栈（在代码行号槽点击添加断点后调试即可命中）", "No suspended frames (set a breakpoint in code)")
				if ds != nil && ds.HasExit {
					msg = i18n.L("调试会话已结束，调用栈不可用", "Frames are not available (session ended)")
				} else if ds != nil && ds.Running {
					msg = i18n.L("程序运行中，未命中断点（点击左侧暂停或添加代码断点）", "Application is running (no breakpoint hit)")
				}
				ui.Text(c, msg).FontSize(11.5).TextColor(p.Tx3).Padding(10, 8)
				return
			}
			ui.Column(c).FillWidth().Gap(1).Children(func() {
				for i, fr := range frames {
					idx := i
					f := fr
					sel := s.DebugSelFrame == idx
					row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 8).Radius(5).
						Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(f.Func)
					if sel {
						row.Background(p.AccentSoft)
					} else if row.Hovered() {
						row.Background(p.BgHover)
					}
					fg := p.Tx
					if f.Lib {
						fg = p.Tx3
					}
					row.Children(func() {
						ui.Text(c, f.Func).Font("monospace").FontSize(11.5).TextColor(fg).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						ui.Text(c, fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
					})
					if row.Clicked() {
						s.DebugSelFrame = idx
						if ds != nil {
							ds.SelFrame = idx
						}
						if !f.Lib && f.File != "" {
							if ds != nil {
								s.OpenFileInProject(ds.ProjectID, f.File, f.Line)
							} else {
								s.OpenFile(f.File, f.Line)
							}
						}
					}
				}
			})
		})
	})
}

func renderDebugVarsPane(c *ui.Context, p theme.Palette, s *state.AppState, ds *state.DebugSession) {
	paused := s.DebugPaused
	vars := s.DebugVars
	if ds != nil {
		paused = ds.Paused
		vars = ds.Vars
	}
	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		// Sub-tabs: 变量 | 监视 | 控制台 (kept compact inside Debugger pane too)
		ui.Row(c).Height(28).FillWidth().Padding(0, 10).Gap(4).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			s.DebugSubTab = widgets.Segmented(c, p, s.DebugSubTab, 20, []widgets.SegItem{
				{ID: "vars", Label: i18n.L("变量", "Variables")},
				{ID: "watch", Label: i18n.L("监视", "Watches")},
				{ID: "console", Label: i18n.L("输出", "Output")},
			}, false)
		})

		ui.Scroll(c).Grow(1).FillWidth().Padding(8, 10).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				switch s.DebugSubTab {
				case "watch":
					ui.Row(c).FillWidth().Gap(6).Padding(0, 0, 6, 0).AlignItems(ui.Center).Children(func() {
						in := ui.TextInput(c, &s.NewWatchExpr).Placeholder(i18n.L("添加监视表达式，如 len(items)", "Add watch expression…")).Grow(1).Label("新增监视表达式")
						addWatch := func() {
							expr := strings.TrimSpace(s.NewWatchExpr)
							if expr != "" {
								s.DebugWatches = append(s.DebugWatches, expr+" = <evaluated>")
								s.NewWatchExpr = ""
							}
						}
						if in.Submitted() {
							addWatch()
						}
						if widgets.IconBtn(c, p, "plus", i18n.L("添加监视表达式", "Add Watch Expression"), 24, p.Tx2, false).Clicked() {
							addWatch()
						}
					})
					if len(s.DebugWatches) == 0 {
						ui.Text(c, i18n.L("输入变量或表达式回车即可实时监视", "Add expressions above to watch")).FontSize(11.5).TextColor(p.Tx3)
					}
					for i, w := range s.DebugWatches {
						idx := i
						item := w
						ui.Row(c).FillWidth().Padding(3, 6).Radius(5).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Text(c, item).Font("monospace").FontSize(12).TextColor(p.Tx).Grow(1)
							if widgets.IconBtn(c, p, "x", i18n.L("移除监视", "Remove Watch"), 18, p.Tx3, false).Clicked() {
								s.DebugWatches = append(s.DebugWatches[:idx], s.DebugWatches[idx+1:]...)
							}
						})
					}
				case "console":
					for _, line := range s.DebugConsole {
						ui.Text(c, line).Font("monospace").FontSize(11.5).TextColor(p.Tx2).Padding(1, 4)
					}
				default:
					if !paused || len(vars) == 0 {
						msg := i18n.L("未暂停在断点处，暂无可见变量", "Not paused at a breakpoint; variables unavailable")
						if ds != nil && ds.HasExit {
							msg = i18n.L("调试会话已结束，变量不可用", "Variables are not available (session ended)")
						} else if ds != nil && ds.Running {
							msg = i18n.L("程序运行中，命中断点暂停后显示变量", "Application is running (variables available when paused)")
						} else if paused {
							msg = i18n.L("当前作用域无可见局部变量", "No local variables in scope")
						}
						ui.Text(c, msg).FontSize(11.5).TextColor(p.Tx3).Padding(8, 4)
						return
					}
					var renderVars func(list []state.DebugVar, depth int)
					renderVars = func(list []state.DebugVar, depth int) {
						for i := range list {
							v := &list[i]
							padL := float32(depth * 16)
							row := ui.ButtonBase(c).Height(23).FillWidth().Padding(0, 6, 0, padL).Radius(4).
								Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(v.Name)
							if row.Hovered() {
								row.Background(p.BgHover)
							}
							row.Children(func() {
								if len(v.Children) > 0 {
									ch := "chevron-right"
									if v.Expanded {
										ch = "chevron-down"
									}
									widgets.Icon(c, ch, 11, p.Tx3)
								} else {
									ui.Box(c).Size(11, 11).Shrink(0)
								}
								ui.Text(c, v.Name).Font("monospace").FontSize(12).TextColor(p.SynField).SingleLine()
								ui.Text(c, "{"+v.Type+"}").Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine()
								valCol := p.Tx
								if v.Changed {
									valCol = p.Accent
								}
								ui.Text(c, "= "+v.Value).Font("monospace").FontSize(12).TextColor(valCol).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							})
							if row.Clicked() && len(v.Children) > 0 {
								v.Expanded = !v.Expanded
							}
							if v.Expanded && len(v.Children) > 0 {
								renderVars(v.Children, depth+1)
							}
						}
					}
					renderVars(vars, 0)
				}
			})
		})
	})
}
