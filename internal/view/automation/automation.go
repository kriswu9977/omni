package automation

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	auto "omni/internal/automation"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// View renders the Automations view: Scheduled tasks (with Workflow linkage), Event Triggers / Bots, and Run Inbox (PRD 4.9).
func View(c *ui.Context, p theme.Palette, s *state.AppState) {
	_, _, unread := s.Counts()

	ui.Column(c).Fill().Background(p.Bg).Children(func() {
		// View Header
		ui.Row(c).MinHeight(54).FillWidth().Padding(0, 20).Gap(12).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "calendar-clock", 18, p.Accent)
			ui.Text(c, i18n.L("自动化", "Automations")).FontSize(15).FontWeight(600).TextColor(p.Tx).SingleLine()

			tabBtn := func(id, label string, cnt int, hot bool) {
				active := s.AutoTab == id
				b := ui.ButtonBase(c).Height(30).Padding(0, 10).Radius(7).
					AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(label)
				fg := p.Tx2
				if active {
					b.Background(p.BgActive)
					fg = p.Tx
				} else if b.Hovered() {
					b.Background(p.BgHover)
					fg = p.Tx
				}
				b.Children(func() {
					ui.Text(c, label).FontSize(13).TextColor(fg).SingleLine()
					if cnt > 0 {
						bg, cfg := p.BgHover, p.Tx2
						if hot {
							bg, cfg = p.Accent, p.White
						}
						ui.Box(c).Height(18).MinWidth(18).Padding(0, 5).Radius(9).Background(bg).Center().Children(func() {
							ui.Text(c, fmt.Sprint(cnt)).FontSize(10.5).FontWeight(600).TextColor(cfg).SingleLine()
						})
					}
				})
				if b.Clicked() {
					s.AutoTab = id
				}
			}

			tabBtn("sched", i18n.L("定时任务", "Scheduled"), len(s.Automations), false)
			tabBtn("trig", i18n.L("事件触发 / Bot", "Triggers / Bots"), len(s.Triggers), false)
			tabBtn("inbox", i18n.L("运行收件箱", "Inbox"), unread, unread > 0)

			ui.Spacer(c)

			if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("新建定时任务", "New Schedule"), "").Clicked() {
				s.OpenNewAutomationModal("")
			}
		})

		// Body
		ui.Scroll(c).Grow(1).FillWidth().Padding(20, 24).Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(1000).Gap(14).Children(func() {
					switch s.AutoTab {
					case "trig":
						renderTriggers(c, p, s)
					case "inbox":
						renderInbox(c, p, s)
					default:
						renderScheduled(c, p, s)
					}
				})
			})
		})
	})
}

func renderScheduled(c *ui.Context, p theme.Palette, s *state.AppState) {
	ui.Text(c, i18n.L("定时任务支持直接联动可视化工作流或执行 Agent 指令，按 Cron 计划在指定环境自动运行并投递结果。",
		"Scheduled tasks can trigger visual workflows or Agent prompts unattended on a Cron schedule.")).
		FontSize(12.5).TextColor(p.Tx2)

	if len(s.Automations) == 0 {
		ui.Column(c).FillWidth().Padding(32).Radius(11).Background(p.BgCard).Border(1, p.Line).Center().Gap(10).Children(func() {
			widgets.Icon(c, "calendar-clock", 28, p.Tx3)
			ui.Text(c, i18n.L("暂无定时任务", "No Scheduled Tasks Yet")).FontSize(14).FontWeight(600).TextColor(p.Tx)
			ui.Text(c, i18n.L("按 Cron 计划定时触发工作流（如 PR 巡检、夜间回归测试）或周期性 Agent 任务", "Run visual workflows or recurring Agent tasks on a Cron schedule")).FontSize(12).TextColor(p.Tx3)
			ui.Row(c).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("新建定时任务", "New Schedule"), "").Clicked() {
					s.OpenNewAutomationModal("")
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "workflow", i18n.L("前往编排工作流", "Open Workflows"), "").Clicked() {
					s.OpenWorkflowView("", len(s.Workflows) == 0)
				}
			})
		})
		return
	}

	for _, au := range s.Automations {
		a := au
		c.Key("auto-" + a.ID)
		prov := s.ProviderByID(a.Provider)
		linkedWf := s.WorkflowByID(a.WorkflowID)
		if linkedWf != nil && a.WorkflowName != linkedWf.Name {
			a.WorkflowName = linkedWf.Name
		}
		human := a.Human
		if human == "" || human == "按 Cron 计划" {
			human = auto.HumanizeCron(a.Cron)
		}
		nextTxt := a.NextText
		if nextTxt == "" || nextTxt == "待触发" {
			if nxt, err := auto.FormatNextRun(a.Cron, time.Now()); err == nil {
				nextTxt = nxt
			}
		}

		ui.Column(c).FillWidth().Radius(11).Background(p.BgCard).Border(1, p.Line).Clip().Children(func() {
			ui.Row(c).FillWidth().Padding(14, 16).Gap(14).AlignItems(ui.Start).Wrap().Children(func() {
				iconName := "calendar-clock"
				iconBg := p.AccentSoft
				iconFg := p.Accent
				if a.Mode == "workflow" && linkedWf != nil {
					iconName = "workflow"
				}
				ui.Box(c).Size(36, 36).Radius(9).Background(iconBg).Center().Shrink(0).Children(func() {
					widgets.Icon(c, iconName, 18, iconFg)
				})
				ui.Column(c).Grow(1).MinWidth(260).Gap(5).Children(func() {
					ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
						ui.Text(c, a.Name).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
						if a.Mode == "workflow" && linkedWf != nil {
							wfPill := ui.ButtonBase(c).Height(22).Padding(0, 8).Radius(6).
								Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.35)).
								AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("打开联动工作流 " + linkedWf.Name)
							if wfPill.Hovered() {
								wfPill.Background(p.Accent.Alpha(0.24))
							}
							wfPill.Children(func() {
								widgets.Icon(c, "workflow", 12, p.Accent)
								ui.Text(c, i18n.L("工作流：", "Workflow: ")+linkedWf.Name).FontSize(11.5).FontWeight(600).TextColor(p.Accent).SingleLine()
								widgets.Icon(c, "arrow-up-right", 11, p.Accent)
							})
							if wfPill.Clicked() {
								s.OpenWorkflowView(linkedWf.ID, false)
							}
							widgets.AttachTooltip(c, p, wfPill, i18n.L("点击跳转到工作流画布进行编辑", "Open linked workflow in canvas"))
						} else if a.Mode == "workflow" && a.WorkflowID != "" {
							widgets.Chip(c, p, "triangle-alert", i18n.L("关联工作流已删除", "Missing Workflow"), p.Yellow, p.Yellow.Alpha(0.14))
						}
						for _, pid := range a.Projects {
							if pid == "" {
								continue
							}
							pName := pid
							if pr := s.ProjectByID(pid); pr != nil {
								pName = pr.Name
							}
							widgets.Chip(c, p, "folder-git-2", pName, p.Tx2, p.BgHover)
						}
					})
					if a.Desc != "" {
						ui.Text(c, a.Desc).FontSize(12.5).TextColor(p.Tx2)
					}
					ui.Row(c).Gap(7).Wrap().AlignItems(ui.Center).Margin(2, 0, 0, 0).Children(func() {
						widgets.Chip(c, p, "clock", human, p.Tx2, p.BgHover)
						widgets.Tag(c, p, a.Cron, p.Tx2, p.Line, p.BgInput)
						if a.NewSession {
							widgets.Chip(c, p, "message-square-plus", i18n.L("每次新会话", "New Session"), p.Accent, p.AccentSoft)
						} else {
							widgets.Chip(c, p, "repeat", i18n.L("复用会话", "Reuse Session"), p.Tx2, p.BgHover)
						}
						if a.Mode != "workflow" && prov != nil {
							ui.Row(c).Height(20).Padding(0, 6, 0, 4).Radius(6).Background(p.BgHover).AlignItems(ui.Center).Gap(4).Children(func() {
								widgets.PvDot(c, prov.Letter, prov.Color, 14)
								ui.Text(c, s.ModelLabel(a.Provider, a.Model)).FontSize(11.5).TextColor(p.Tx).SingleLine()
							})
						}
						if a.Env != "" {
							widgets.Chip(c, p, "git-fork", a.Env, p.Tx2, p.BgHover)
						}
						if a.Out != "" {
							widgets.Chip(c, p, "send", a.Out, p.Tx2, p.BgHover)
						}
					})
				})
				ui.Column(c).AlignItems(ui.End).Gap(6).Shrink(0).Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						if widgets.IconBtn(c, p, "play", i18n.L("立即运行一次", "Run Now"), 26, p.Green, false).Clicked() {
							s.RunAutomationNow(a.ID)
						}
						if widgets.IconBtn(c, p, "pencil", i18n.L("编辑定时任务", "Edit Schedule"), 26, p.Tx2, false).Clicked() {
							s.OpenEditAutomationModal(a.ID)
						}
						if widgets.IconBtn(c, p, "copy", i18n.L("复制定时任务", "Duplicate"), 26, p.Tx3, false).Clicked() {
							s.DuplicateAutomation(a.ID)
						}
						if widgets.IconBtn(c, p, "trash-2", i18n.L("删除定时任务", "Delete"), 26, p.Tx3, false).Clicked() {
							s.DeleteAutomation(a.ID)
						}
						nextEn := widgets.ToggleSwitch(c, p, a.Enabled, i18n.L("启用 ", "Enable ")+a.Name)
						if nextEn != a.Enabled {
							s.ToggleAutomationEnabled(a.ID, nextEn)
						}
					})
					stCol, stIc := p.Green, "circle-check"
					if !a.LastOK {
						stCol, stIc = p.Red, "circle-x"
					}
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						widgets.Icon(c, stIc, 13, stCol)
						ui.Text(c, a.LastText).FontSize(11.5).TextColor(stCol).SingleLine()
					})
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						if a.Enabled {
							ui.Text(c, i18n.L("下次：", "Next: ")+nextTxt).FontSize(11.5).TextColor(p.Tx3).SingleLine()
						} else {
							ui.Text(c, i18n.L("已暂停", "Paused")).FontSize(11.5).TextColor(p.Tx3).SingleLine()
						}
						histLbl := fmt.Sprintf(i18n.L("执行记录 (%d)", "Runs (%d)"), len(a.RunHistory))
						histBtn := ui.ButtonBase(c).Height(21).Padding(0, 7).Radius(5).
							Background(p.BgInput).Border(1, p.Line).AlignItems(ui.Center).Gap(4).
							Cursor(ui.CursorPointer).Label(histLbl)
						if a.HistoryExpanded {
							histBtn.Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.4))
						} else if histBtn.Hovered() {
							histBtn.Background(p.BgHover)
						}
						histBtn.Children(func() {
							widgets.Icon(c, "history", 11.5, p.Tx2)
							ui.Text(c, histLbl).FontSize(11).TextColor(p.Tx2).SingleLine()
							chev := "chevron-down"
							if a.HistoryExpanded {
								chev = "chevron-up"
							}
							widgets.Icon(c, chev, 11, p.Tx3)
						})
						if histBtn.Clicked() {
							a.HistoryExpanded = !a.HistoryExpanded
						}
					})
				})
			})

			// Expandable Per-Task Execution History Table (timestamp, status, duration, session mode, thread jump)
			if a.HistoryExpanded {
				okCnt, errCnt := 0, 0
				for _, r := range a.RunHistory {
					if r.Status == "error" {
						errCnt++
					} else {
						okCnt++
					}
				}
				ui.Column(c).FillWidth().Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Children(func() {
					ui.Row(c).FillWidth().Padding(8, 16).AlignItems(ui.Center).Gap(8).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Children(func() {
						widgets.Icon(c, "history", 13, p.Accent)
						ui.Text(c, fmt.Sprintf(i18n.L("历史执行记录 (%d 次)", "Execution History (%d runs)"), len(a.RunHistory))).
							FontSize(12).FontWeight(600).TextColor(p.Tx)
						if len(a.RunHistory) > 0 {
							widgets.Tag(c, p, fmt.Sprintf(i18n.L("成功 %d", "OK %d"), okCnt), p.Green, p.Green.Alpha(0.3), p.Green.Alpha(0.10))
							if errCnt > 0 {
								widgets.Tag(c, p, fmt.Sprintf(i18n.L("失败 %d", "Failed %d"), errCnt), p.Red, p.Red.Alpha(0.3), p.Red.Alpha(0.10))
							}
						}
						ui.Spacer(c)
						if len(a.RunHistory) > 0 {
							if widgets.Btn(c, p, widgets.BtnGhost, 22, "trash-2", i18n.L("清空记录", "Clear"), "").Clicked() {
								s.ClearAutomationHistory(a.ID)
							}
						}
					})
					if len(a.RunHistory) == 0 {
						ui.Row(c).FillWidth().Padding(12, 16).AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "info", 13, p.Tx3)
							ui.Text(c, i18n.L("暂无执行记录，点击右上角 ▶ 立即运行一次或等待 Cron 计划自动触发", "No executions yet — click Run Now or wait for the next scheduled trigger")).
								FontSize(11.5).TextColor(p.Tx3)
						})
					} else {
						ui.Scroll(c).FillWidth().MaxHeight(220).Children(func() {
							ui.Column(c).FillWidth().Children(func() {
								for idx, rec := range a.RunHistory {
									r := rec
									c.Key("run-" + r.ID)
									row := ui.Row(c).FillWidth().Padding(7, 16).Gap(8).AlignItems(ui.Center)
									if idx > 0 {
										row.BorderWidth(1, 0, 0, 0).BorderColor(p.Line)
									}
									row.Children(func() {
										rIc, rCol, rLbl := "circle-check", p.Green, i18n.L("成功", "OK")
										if r.Status == "error" {
											rIc, rCol, rLbl = "circle-x", p.Red, i18n.L("失败", "Failed")
										} else if r.Status == "running" {
											rIc, rCol, rLbl = "refresh-cw", p.Accent, i18n.L("运行中", "Running")
										}
										widgets.Chip(c, p, rIc, rLbl, rCol, rCol.Alpha(0.14))
										ui.Text(c, r.StartedAt).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Shrink(0)
										durTxt := fmt.Sprintf("%dms", r.DurationMs)
										if r.DurationMs >= 1000 {
											durTxt = fmt.Sprintf("%.1fs", float64(r.DurationMs)/1000.0)
										}
										widgets.Tag(c, p, durTxt, p.Tx3, p.Line, p.BgInput)
										trigTxt := i18n.L("手动", "Manual")
										if r.Trigger == "cron" {
											trigTxt = i18n.L("定时", "Cron")
										}
										widgets.Tag(c, p, trigTxt, p.Tx2, p.Line, p.BgHover)
										if r.NewSession {
											widgets.Tag(c, p, i18n.L("新会话", "New"), p.Accent, p.Accent.Alpha(0.3), p.AccentSoft)
										} else {
											widgets.Tag(c, p, i18n.L("复用会话", "Reused"), p.Tx2, p.Line, p.BgHover)
										}
										sum := r.Summary
										if r.Error != "" && sum == "" {
											sum = r.Error
										}
										ui.Text(c, sum).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
										if r.VideoPath != "" {
											if widgets.IconBtn(c, p, "play", i18n.L("播放短剧成片 (MP4)", "Play Short Drama MP4"), 22, p.Green, false).Clicked() {
												s.PlayMediaFile(r.VideoPath)
											}
										}
										if r.ReportPath != "" {
											if widgets.IconBtn(c, p, "file-text", i18n.L("打开结果总报告 (SUMMARY.md)", "Open Run Report (SUMMARY.md)"), 22, p.Green, false).Clicked() {
												s.OpenArtifactFile(r.ReportPath, 1)
											}
										}
										if r.OutputDir != "" {
											if widgets.IconBtn(c, p, "folder-open", i18n.L("在访达中打开产物目录", "Reveal Output Folder in Finder"), 22, p.Tx2, false).Clicked() {
												s.RevealInFinder(r.OutputDir)
											}
										}
										if r.WorkflowID != "" {
											if widgets.IconBtn(c, p, "workflow", i18n.L("查看工作流日志", "Open Workflow Logs"), 22, p.Accent, false).Clicked() {
												s.WfLogOpen = true
												s.OpenWorkflowView(r.WorkflowID, false)
											}
										}
										if r.ThreadID != "" {
											if widgets.IconBtn(c, p, "arrow-up-right", i18n.L("打开本次执行的会话线程", "Open Run Thread"), 22, p.Tx2, false).Clicked() {
												s.OpenThread(r.ThreadID)
											}
										}
									})
								}
							})
						})
					}
				})
			}
		})
	}
}

func renderTriggers(c *ui.Context, p theme.Palette, s *state.AppState) {
	ui.Text(c, i18n.L("连接 IM Bot、GitHub App、Webhook、Git Hook 与文件监听，将外部事件自动路由给 Agent 或工作流。",
		"Connect IM Bots, GitHub Apps, Webhooks, and Git Hooks to route events to Agents or Workflows.")).FontSize(12.5).TextColor(p.Tx2)

	if len(s.Bots) == 0 && len(s.Triggers) == 0 {
		ui.Column(c).FillWidth().Padding(32).Radius(11).Background(p.BgCard).Border(1, p.Line).Center().Gap(8).Children(func() {
			widgets.Icon(c, "webhook", 26, p.Tx3)
			ui.Text(c, i18n.L("暂无事件触发器", "No Event Triggers Configured")).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.Text(c, i18n.L("可在工作流画布中添加「Git / PR 事件」或「Webhook」触发器节点来接入外部事件", "Add a Git/PR or Webhook trigger node in Workflows to listen for external events")).FontSize(12).TextColor(p.Tx3)
		})
		return
	}

	// Bot Cards Row
	if len(s.Bots) > 0 {
		ui.Row(c).FillWidth().Gap(10).Wrap().Children(func() {
			for _, bt := range s.Bots {
				b := bt
				ui.Column(c).MinWidth(175).Grow(1).Padding(12).Radius(10).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Box(c).Size(24, 24).Radius(6).Background(ui.Hex(b.Color)).Center().Children(func() {
							ui.Text(c, string([]rune(b.Name)[0])).FontSize(11).FontWeight(700).TextColor(p.White)
						})
						ui.Text(c, b.Name).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
						if b.Connected {
							widgets.Icon(c, "circle-check", 14, p.Green)
						}
					})
					ui.Text(c, b.Status).FontSize(11.5).TextColor(p.Tx3).SingleLine()
					btnStyle := widgets.BtnPrimary
					btnTxt := i18n.L("连接", "Connect")
					if b.Connected {
						btnStyle = widgets.BtnGhost
						btnTxt = i18n.L("管理", "Manage")
					}
					if widgets.Btn(c, p, btnStyle, 24, "", btnTxt, "").Clicked() {
						b.Connected = !b.Connected
						if b.Connected {
							b.Status = i18n.L("已连接", "Connected")
						} else {
							b.Status = i18n.L("未连接", "Disconnected")
						}
					}
				})
			}
		})
	}

	// Trigger Rules
	for _, tr := range s.Triggers {
		t := tr
		prov := s.ProviderByID(t.Provider)
		ui.Row(c).FillWidth().Padding(12, 16).Radius(10).Background(p.BgCard).Border(1, p.Line).
			Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Box(c).Size(34, 34).Radius(8).Background(p.Yellow.Alpha(0.15)).Center().Shrink(0).Children(func() {
				widgets.Icon(c, t.Icon, 17, p.Yellow)
			})
			ui.Column(c).Grow(1).MinWidth(220).Gap(4).Children(func() {
				ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					ui.Text(c, "当 "+t.When).FontSize(13).FontWeight(600).TextColor(p.Tx)
					widgets.Icon(c, "arrow-right", 13, p.Tx3)
					ui.Text(c, t.Then).FontSize(12.5).TextColor(p.Tx2)
				})
				ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
					widgets.Chip(c, p, "", t.Name, p.Tx2, p.BgHover)
					if prov != nil {
						ui.Row(c).Height(20).Padding(0, 6, 0, 4).Radius(6).Background(p.BgHover).AlignItems(ui.Center).Gap(4).Children(func() {
							widgets.PvDot(c, prov.Letter, prov.Color, 14)
							ui.Text(c, s.ModelLabel(t.Provider, t.Model)).FontSize(11.5).TextColor(p.Tx).SingleLine()
						})
					}
					if t.Webhook != "" {
						widgets.Tag(c, p, t.Webhook, p.Tx2, p.Line, p.BgInput)
					}
				})
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				if widgets.IconBtn(c, p, "send", i18n.L("发送测试事件", "Send Test Event"), 26, p.Tx2, false).Clicked() {
					s.Toast("ok", "已发送测试事件至「"+t.Name+"」，触发规则执行")
				}
				t.Enabled = widgets.ToggleSwitch(c, p, t.Enabled, "启用 "+t.Name)
			})
		})
	}
}

func renderInbox(c *ui.Context, p theme.Palette, s *state.AppState) {
	if len(s.Inbox) == 0 {
		ui.Column(c).FillWidth().Padding(32).Radius(11).Background(p.BgCard).Border(1, p.Line).Center().Gap(8).Children(func() {
			widgets.Icon(c, "inbox", 26, p.Tx3)
			ui.Text(c, i18n.L("运行收件箱为空", "Inbox is Empty")).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.Text(c, i18n.L("定时任务与联动工作流执行完成后的报告将自动汇总在此", "Results from scheduled runs and workflows will appear here")).FontSize(12).TextColor(p.Tx3)
		})
		return
	}

	ui.Column(c).FillWidth().Radius(10).Border(1, p.Line).Clip().Children(func() {
		for i, item := range s.Inbox {
			it := item
			c.Key("inbox-" + it.ID)
			row := ui.Row(c).FillWidth().Padding(11, 14).Gap(10).AlignItems(ui.Center)
			if i > 0 {
				row.BorderWidth(1, 0, 0, 0).BorderColor(p.Line)
			}
			row.Children(func() {
				if it.Unread {
					ui.Box(c).Size(7, 7).Radius(3.5).Background(p.Accent).Shrink(0)
				} else {
					ui.Box(c).Size(7, 7).Shrink(0)
				}
				ic, col := "circle-check", p.Green
				if !it.OK {
					ic, col = "triangle-alert", p.Yellow
				}
				widgets.Icon(c, ic, 16, col)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					tEl := ui.Text(c, it.Title).FontSize(13).TextColor(p.Tx)
					if it.Unread {
						tEl.FontWeight(600)
					}
					ui.Text(c, it.Source).FontSize(11.5).TextColor(p.Tx3)
				})
				ui.Text(c, it.Time).FontSize(11.5).TextColor(p.Tx3).SingleLine()
				if it.WorkflowID != "" {
					if widgets.IconBtn(c, p, "workflow", i18n.L("查看工作流与运行日志", "Open Workflow & Logs"), 26, p.Accent, false).Clicked() {
						it.Unread = false
						s.ActiveWfID = it.WorkflowID
						s.WfLogOpen = true
						s.View = "workflows"
					}
				}
				if it.ThreadID != "" {
					if widgets.IconBtn(c, p, "arrow-up-right", i18n.L("打开关联线程", "Open Thread"), 26, p.Tx2, false).Clicked() {
						it.Unread = false
						s.OpenThread(it.ThreadID)
					}
				}
			})
		}
	})
}
