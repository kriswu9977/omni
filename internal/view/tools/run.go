package tools

import (
	"fmt"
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

// RunView renders the dedicated IntelliJ IDEA-style Run Tool Window (⌘4):
// Multi-session tabs, left vertical action strip (Rerun/Stop/Clear/Wrap),
// draggable Test Results Tree (for Go Test / pytest / Vitest), and live monospace Console.
func RunView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	sess := s.ActiveRunSession()
	projSessions := s.ProjectRunSessions(s.ProjectID)
	otherRunning := s.OtherProjectsRunSessions()

	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		ToolHeader(c, p, s, comp, dock.ToolRun, "play", i18n.L("运行", "Run"), "", func() {
			// Multi-session Run tabs scoped cleanly to the active project
			for _, rs := range projSessions {
				item := rs
				on := sess != nil && sess.ID == item.ID
				tabBg := ui.Transparent
				fg := p.Tx2
				if on {
					tabBg = p.BgActive
					fg = p.Tx
				}
				ui.Row(c).Height(24).Padding(0, 5, 0, 7).Radius(6).Background(tabBg).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
					b := ui.ButtonBase(c).Height(22).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(item.ConfigName)
					b.Children(func() {
						switch {
						case item.Running:
							ui.Box(c).Size(6, 6).Radius(3).Background(p.Green).Shrink(0)
						case item.HasExit && item.ExitCode == 0:
							widgets.Icon(c, "circle-check", 11.5, p.Green)
						case item.HasExit && item.ExitCode != 0:
							widgets.Icon(c, "circle-x", 11.5, p.Red)
						default:
							widgets.Icon(c, runcfg.TypeByID(item.ConfigType).Icon, 11.5, fg)
						}
						ui.Text(c, item.ConfigName).FontSize(11.5).FontWeight(func() int {
							if on {
								return 600
							}
							return 400
						}()).TextColor(fg).SingleLine()
					})
					if b.Clicked() {
						s.SelectRunSession(item.ID)
					}
					if widgets.IconBtn(c, p, "x", i18n.L("关闭运行标签", "Close Run Tab"), 16, p.Tx3, false).Clicked() {
						s.CloseRunSession(item.ID)
					}
				})
			}

			// Show compact icon + count badge when OTHER open projects have active background Run sessions
			if len(otherRunning) > 0 {
				tip := fmt.Sprintf(i18n.L("其他项目运行中 (%d) · 点击切换", "Running in Other Projects (%d) · Click to switch"), len(otherRunning))
				ob := ui.ButtonBase(c).Height(22).Padding(0, 6).Radius(5).AlignItems(ui.Center).Gap(3).
					Cursor(ui.CursorPointer).Label(fmt.Sprintf("其他项目运行中 (%d)", len(otherRunning)))
				if ob.Hovered() {
					ob.Background(p.BgHover)
				}
				ob.Children(func() {
					widgets.Icon(c, "layers", 12, p.Green)
					ui.Text(c, fmt.Sprint(len(otherRunning))).Font("monospace").FontSize(10.5).FontWeight(600).TextColor(p.Green).SingleLine()
				})
				widgets.AttachTooltip(c, p, ob, tip)
				if ob.Clicked() {
					var items []state.ContextMenuItem
					for _, ors := range otherRunning {
						or := ors
						items = append(items, state.ContextMenuItem{
							Icon: "play", Accent: true,
							Label: fmt.Sprintf("%s · %s", or.ProjectName, or.ConfigName),
							OnClick: func() {
								s.SwitchToProject(or.ProjectID)
								s.SelectRunSession(or.ID)
								s.Layout.Activate(dock.ToolRun, false)
							},
						})
					}
					s.OpenContextMenu(i18n.L("后台运行中的其他项目", "Running in Other Projects"), items)
				}
			}

			if widgets.IconBtn(c, p, "sliders-horizontal", i18n.L("编辑运行配置…", "Edit Configurations…"), 24, p.Tx2, false).Clicked() {
				s.OpenRunConfigDialog()
			}
			if sess != nil {
				if widgets.IconBtn(c, p, "sparkles", i18n.L("交给 Agent 分析运行输出", "Ask Agent to Analyze Run Output"), 24, p.Accent, false).Clicked() {
					s.AddContext(agent.ContextRef{Kind: "term", Label: fmt.Sprintf("运行输出 · %s (exit %d)", sess.ConfigName, sess.ExitCode)})
					s.DraftText = fmt.Sprintf("请分析运行配置「%s」的执行输出（退出码 %d），如果有失败请给出修复建议", sess.ConfigName, sess.ExitCode)
					s.Layout.AgentCollapsed = false
					s.View = "thread"
					s.Toast("ok", i18n.L("已将运行输出附加到 Agent 对话", "Attached run output to Agent"))
				}
			}
		})

		// Clean empty state when no Run session exists yet
		if sess == nil {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
				widgets.Icon(c, "play-circle", 30, p.Tx3)
				ui.Text(c, i18n.L("暂无运行中的任务", "No Active Run Sessions")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("点击顶部 ▶ 运行配置或按 ⌃R 启动程序与测试，实时查看日志与测试结果树",
					"Press ⌃R or choose a Run Configuration below to launch with live console & test results")).FontSize(12).TextColor(p.Tx3)
				ui.Row(c).Gap(8).Wrap().Justify(ui.Center).Children(func() {
					shown := 0
					for i := range s.RunConfigs {
						rc := runcfg.Clone(s.RunConfigs[i])
						if s.ProjectID != "" && rc.Project != "" && rc.Project != s.ProjectID {
							continue
						}
						if shown >= 4 {
							break
						}
						shown++
						if widgets.Btn(c, p, widgets.BtnDefault, 28, runcfg.TypeByID(rc.Type).Icon, i18n.L("运行 ", "Run ")+rc.Name, "").Clicked() {
							s.StartRunConfig(&rc)
						}
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("新建 / 编辑配置…", "Configure…"), "").Clicked() {
						s.OpenRunConfigDialog()
						if len(s.RunConfigs) == 0 {
							s.RunCfgAddOpen = true
						}
					}
				})
			})
			return
		}

		// Classic IDEA Run Layout: Left 36px Vertical Action Strip | Test Tree (if any) <-> Console Output
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left Vertical Action Strip (IDEA Run Toolbar)
			ui.Column(c).Width(36).FillHeight().Padding(6, 0).Gap(4).Background(p.BgSide).
				BorderWidth(0, 1, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				if widgets.IconBtn(c, p, "rotate-ccw", i18n.L("重新运行 (⌘R)", "Rerun"), 26, p.Green, false).Clicked() {
					s.RerunSession(sess.ID)
				}
				stopCol := p.Tx3
				if sess.Running {
					stopCol = p.Red
				}
				if widgets.IconBtn(c, p, "square", i18n.L("停止进程 (⌘F2)", "Stop Process"), 26, stopCol, false).Clicked() && sess.Running {
					s.StopRunSession(sess.ID)
				}
				ui.Box(c).Size(18, 1).Background(p.Line2).Margin(2, 0)
				if widgets.IconBtn(c, p, "bug", i18n.L("以调试模式重启", "Debug This Config"), 26, p.Tx2, false).Clicked() {
					for i := range s.RunConfigs {
						if s.RunConfigs[i].ID == sess.ConfigID {
							cp := runcfg.Clone(s.RunConfigs[i])
							s.StartDebugConfig(&cp)
							break
						}
					}
				}
				if widgets.IconBtn(c, p, "eraser", i18n.L("清空控制台输出", "Clear Console"), 26, p.Tx2, false).Clicked() {
					sess.Lines = nil
				}
				if widgets.IconBtn(c, p, "copy", i18n.L("复制全部控制台输出", "Copy Output"), 26, p.Tx2, false).Clicked() {
					var b strings.Builder
					for _, l := range sess.Lines {
						b.WriteString(l.Text)
						b.WriteByte('\n')
					}
					c.WriteClipboard(b.String())
					s.Toast("ok", i18n.L("已复制运行控制台输出", "Copied run output"))
				}
			})

			// Right Content: Test Tree + Console (split) OR pure Console
			renderConsole := func() {
				lines := sess.Lines
				if sess.SelTestIdx >= 0 && sess.SelTestIdx < len(sess.Tests) {
					lines = sess.Tests[sess.SelTestIdx].Output
				}
				ui.Column(c).Fill().Background(p.BgTerm).Children(func() {
					// Run status summary bar
					ui.Row(c).Height(28).FillWidth().Padding(0, 10).Gap(8).Background(p.BgSide).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
						switch {
						case sess.Running:
							widgets.Chip(c, p, "play", i18n.L("运行中", "Running"), p.Green, p.Green.Alpha(0.14))
						case sess.HasExit && sess.ExitCode == 0:
							widgets.Chip(c, p, "circle-check", fmt.Sprintf(i18n.L("退出码 0 · %dms", "Exit 0 · %dms"), sess.DurationMs), p.Green, p.Green.Alpha(0.14))
						case sess.HasExit:
							widgets.Chip(c, p, "circle-x", fmt.Sprintf(i18n.L("退出码 %d · %dms", "Exit %d · %dms"), sess.ExitCode, sess.DurationMs), p.Red, p.Red.Alpha(0.14))
						}
						ui.Text(c, sess.CommandLine).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if sess.SelTestIdx >= 0 && sess.SelTestIdx < len(sess.Tests) {
							if widgets.IconBtn(c, p, "list", i18n.L("显示全部日志", "Show All Output"), 22, p.Tx2, false).Clicked() {
								sess.SelTestIdx = -1
							}
						}
					})

					ui.Scroll(c).Grow(1).FillWidth().Padding(8, 12).Children(func() {
						ui.Column(c).FillWidth().Gap(1.5).Selectable().Children(func() {
							for _, ln := range lines {
								ui.Text(c, ln.Text).Font("monospace").FontSize(12).TextColor(termLineColor(p, ln.Kind))
							}
						})
					})
				})
			}

			if len(sess.Tests) > 0 && comp.IDEW >= 500 {
				if s.RunTestTreeW <= 0 {
					s.RunTestTreeW = 220
				}
				sp := ui.Split(c, &s.RunTestTreeW, func() {
					renderRunTestTree(c, p, sess)
				}, renderConsole).Grow(1).FillHeight()
				if sp.Changed() {
					if s.RunTestTreeW < 140 {
						s.RunTestTreeW = 140
					}
					if s.RunTestTreeW > 420 {
						s.RunTestTreeW = 420
					}
				}
			} else {
				ui.Box(c).Grow(1).FillHeight().Children(renderConsole)
			}
		})
	})
}

func renderRunTestTree(c *ui.Context, p theme.Palette, sess *state.RunSession) {
	passCnt, failCnt := 0, 0
	for _, tc := range sess.Tests {
		switch tc.Status {
		case "pass":
			passCnt++
		case "fail":
			failCnt++
		}
	}
	ui.Column(c).Fill().Background(p.BgSide).Children(func() {
		ui.Row(c).Height(28).FillWidth().Padding(0, 8).Gap(6).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, fmt.Sprintf(i18n.L("测试 %d/%d", "Tests %d/%d"), passCnt, len(sess.Tests))).FontSize(11.5).FontWeight(600).TextColor(func() ui.Color {
				if failCnt > 0 {
					return p.Red
				}
				return p.Green
			}()).Grow(1)
			if widgets.Pill(c, p, "", i18n.L("仅失败", "Failed"), sess.FilterFailed).Clicked() {
				sess.FilterFailed = !sess.FilterFailed
			}
		})

		ui.Scroll(c).Grow(1).FillWidth().Padding(4).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				// Root summary row (All Tests)
				allRow := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6).Radius(5).
					Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label("全部测试")
				if sess.SelTestIdx == -1 {
					allRow.Background(p.AccentSoft)
				} else if allRow.Hovered() {
					allRow.Background(p.BgHover)
				}
				allRow.Children(func() {
					ic, col := "circle-check", p.Green
					if failCnt > 0 {
						ic, col = "circle-x", p.Red
					} else if sess.Running {
						ic, col = "hourglass", p.Accent
					}
					widgets.Icon(c, ic, 12, col)
					ui.Text(c, sess.ConfigName).FontSize(11.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				})
				if allRow.Clicked() {
					sess.SelTestIdx = -1
				}

				for i, tc := range sess.Tests {
					if sess.FilterFailed && tc.Status != "fail" {
						continue
					}
					idx := i
					item := tc
					sel := sess.SelTestIdx == idx
					row := ui.ButtonBase(c).Height(23).FillWidth().Padding(0, 6, 0, 18).Radius(4).
						Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(item.Name)
					if sel {
						row.Background(p.AccentSoft)
					} else if row.Hovered() {
						row.Background(p.BgHover)
					}
					row.Children(func() {
						ic, col := "circle-check", p.Green
						switch item.Status {
						case "fail":
							ic, col = "circle-x", p.Red
						case "skip":
							ic, col = "circle-slash", p.Yellow
						case "running":
							ic, col = "hourglass", p.Accent
						}
						widgets.Icon(c, ic, 11.5, col)
						ui.Text(c, item.Name).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if item.DurationMs > 0 {
							ui.Text(c, fmt.Sprintf("%dms", item.DurationMs)).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine().Shrink(0)
						}
					})
					if row.Clicked() {
						sess.SelTestIdx = idx
					}
				}
			})
		})
	})
}
