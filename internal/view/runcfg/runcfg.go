package runcfgview

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/runcfg"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// Modal renders the IntelliJ IDEA Run & Debug Configurations dialog with a multi-template
// "+ Add New Configuration" chooser and type-specific configuration forms (PRD 4.6, §4.12).
func Modal(c *ui.Context, p theme.Palette, s *state.AppState) {
	if s.Modal != state.ModalRunCfg {
		return
	}

	var cur *runcfg.RunConfig
	for i := range s.RunCfgDraft {
		if s.RunCfgDraft[i].ID == s.RunCfgSelID {
			cur = &s.RunCfgDraft[i]
			break
		}
	}
	if cur == nil && len(s.RunCfgDraft) > 0 {
		cur = &s.RunCfgDraft[0]
		s.RunCfgSelID = cur.ID
	}

	commitDraft := func() {
		s.RunConfigs = make([]runcfg.RunConfig, len(s.RunCfgDraft))
		for i, rc := range s.RunCfgDraft {
			s.RunConfigs[i] = runcfg.Clone(rc)
		}
		if cur != nil {
			s.ActiveRunID = cur.ID
		}
		s.RunCfgDirty = false
	}

	closed := widgets.ModalShell(c, p, 980, 680, i18n.L("运行/调试配置", "Run/Debug Configurations"), func() {
		// Header
		ui.Row(c).Height(44).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			if proj := s.ActiveProject(); proj != nil {
				widgets.ProjTile(c, proj.Abbr, proj.Color, 18)
			}
			ui.Text(c, i18n.L("运行 / 调试配置", "Run / Debug Configurations")).FontSize(14).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 26, p.Tx2, false).Clicked() {
				s.RunCfgAddOpen = false
				s.Modal = state.ModalNone
			}
		})

		// Body: Left Tree / Template Chooser (268px) | Right Detail
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left Tree Pane (.rcd-side)
			ui.Column(c).Width(268).FillHeight().Background(p.BgSide).
				BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
				ui.Row(c).Height(34).FillWidth().Padding(0, 8).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					if widgets.IconBtn(c, p, "plus", i18n.L("添加新配置（选择模板类型）", "Add New Configuration…"), 24, p.Accent, s.RunCfgAddOpen).Clicked() {
						s.RunCfgAddOpen = !s.RunCfgAddOpen
						s.RunCfgAddQuery = ""
					}
					if widgets.IconBtn(c, p, "minus", i18n.L("删除配置", "Remove Configuration"), 24, p.Tx2, false).Clicked() && cur != nil {
						out := s.RunCfgDraft[:0]
						for _, x := range s.RunCfgDraft {
							if x.ID != cur.ID {
								out = append(out, x)
							}
						}
						s.RunCfgDraft = out
						s.RunCfgSelID = ""
						s.RunCfgDirty = true
					}
					if widgets.IconBtn(c, p, "copy", i18n.L("复制配置", "Copy Configuration"), 24, p.Tx2, false).Clicked() && cur != nil {
						cp := runcfg.Clone(*cur)
						cp.ID = fmt.Sprintf("rc_cp_%d", len(s.RunCfgDraft)+1)
						cp.Name = cur.Name + i18n.L(" (副本)", " (copy)")
						s.RunCfgDraft = append(s.RunCfgDraft, cp)
						s.RunCfgSelID = cp.ID
						s.RunCfgDirty = true
					}
					ui.Spacer(c)
					if widgets.Btn(c, p, widgets.BtnGhost, 24, "wand-sparkles", i18n.L("自动检测", "Detect"), "").Clicked() {
						s.RunCfgAddOpen = false
						s.DetectActiveProjectRunConfigs()
					}
				})

				if s.RunCfgAddOpen {
					// IntelliJ IDEA "Add New Configuration" Template Picker
					renderTemplatePicker(c, p, s)
				} else {
					ui.Scroll(c).Grow(1).FillWidth().Padding(6).Children(func() {
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							for _, tm := range runcfg.Types {
								var group []*runcfg.RunConfig
								for i := range s.RunCfgDraft {
									rc := &s.RunCfgDraft[i]
									if s.ProjectID != "" && rc.Project != "" && rc.Project != s.ProjectID {
										continue
									}
									if rc.Type == tm.ID {
										group = append(group, rc)
									}
								}
								if len(group) == 0 {
									continue
								}
								ui.Text(c, tm.Label).FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(4, 6, 2, 6)
								for _, item := range group {
									rc := item
									sel := cur != nil && cur.ID == rc.ID
									row := ui.ButtonBase(c).Height(26).FillWidth().Padding(0, 8).Radius(6).
										AlignItems(ui.Center).Justify(ui.Start).Gap(6).Cursor(ui.CursorPointer).Label(rc.Name)
									if sel {
										row.Background(p.AccentSoft)
									} else if row.Hovered() {
										row.Background(p.BgHover)
									}
									row.Children(func() {
										widgets.Icon(c, tm.Icon, 13, p.Green)
										ui.Text(c, rc.Name).FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
										if runcfg.Validate(*rc) != "" {
											widgets.Icon(c, "circle-x", 12, p.Red)
										}
									})
									if row.Clicked() {
										s.RunCfgSelID = rc.ID
									}
								}
							}
							if len(s.RunCfgDraft) == 0 {
								ui.Column(c).FillWidth().Padding(16, 8).Gap(8).Center().Children(func() {
									ui.Text(c, i18n.L("暂无运行配置", "No configurations")).FontSize(12).TextColor(p.Tx3)
									if widgets.Btn(c, p, widgets.BtnDefault, 26, "plus", i18n.L("选择模板新增…", "Add New…"), "").Clicked() {
										s.RunCfgAddOpen = true
										s.RunCfgAddQuery = ""
									}
								})
							}
						})
					})
				}
			})

			// Right Detail Pane
			ui.Column(c).Grow(1).FillHeight().Background(p.Bg).Children(func() {
				if cur == nil {
					ui.Column(c).Fill().Center().Gap(10).Padding(24).Children(func() {
						widgets.Icon(c, "wand-sparkles", 28, p.Tx3)
						ui.Text(c, i18n.L("尚未配置运行/调试项", "No Run/Debug Configuration Selected")).FontSize(14).FontWeight(600).TextColor(p.Tx)
						ui.Text(c, i18n.L("点击「选择模板新增」从 Go / Node / Python / Java / Docker / Shell / HTTP 等 15 种配置中挑选，或点击「自动检测」自动识别当前项目",
							"Choose from 15 templates (Go, Node, Python, Java, Docker, Shell, HTTP…) or auto-detect from your project")).FontSize(12).TextColor(p.Tx3)
						ui.Row(c).Gap(8).Children(func() {
							if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("选择模板新增…", "Add New Configuration…"), "").Clicked() {
								s.RunCfgAddOpen = true
								s.RunCfgAddQuery = ""
							}
							if widgets.Btn(c, p, widgets.BtnDefault, 28, "wand-sparkles", i18n.L("自动检测运行配置", "Auto-Detect"), "").Clicked() {
								s.DetectActiveProjectRunConfigs()
							}
						})
					})
					return
				}
				tm := runcfg.TypeByID(cur.Type)
				ui.Scroll(c).Grow(1).FillWidth().Padding(16, 20).Children(func() {
					ui.Column(c).FillWidth().Gap(12).Children(func() {
						// Configuration Type Header Pill
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							widgets.Icon(c, tm.Icon, 15, p.Green)
							ui.Text(c, tm.Label).FontSize(13).FontWeight(600).TextColor(p.Tx)
							if tm.Debug {
								widgets.Chip(c, p, "bug", runcfg.DebuggerEngine(cur.Type), p.Accent, p.AccentSoft)
							} else {
								widgets.Tag(c, p, i18n.L("仅运行", "Run Only"), p.Tx3, p.Line, p.BgSoft)
							}
							ui.Spacer(c)
							if widgets.Btn(c, p, widgets.BtnGhost, 22, "plus", i18n.L("新增其他类型…", "Add Another Type…"), "").Clicked() {
								s.RunCfgAddOpen = true
								s.RunCfgAddQuery = ""
							}
						})

						// Common Name + checkboxes + Target
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Text(c, i18n.L("名称", "Name")).FontSize(12.5).TextColor(p.Tx2).Width(60)
							if ui.TextInput(c, &cur.Name).Grow(1).Label("配置名称").Changed() {
								s.RunCfgDirty = true
							}
							if widgets.TriCheck(c, p, boolToTri(cur.AllowParallel), "允许多实例") {
								cur.AllowParallel = !cur.AllowParallel
								s.RunCfgDirty = true
							}
							ui.Text(c, i18n.L("允许多实例", "Allow parallel")).FontSize(12).TextColor(p.Tx2)
							if widgets.TriCheck(c, p, boolToTri(cur.Shared), "存储为项目文件") {
								cur.Shared = !cur.Shared
								s.RunCfgDirty = true
							}
							ui.Text(c, i18n.L("项目文件", "Store as file")).FontSize(12).TextColor(p.Tx2)
							if cur.Temporary {
								if widgets.Btn(c, p, widgets.BtnAccent, 24, "save", i18n.L("保存临时配置", "Save Config"), "").Clicked() {
									cur.Temporary = false
									s.RunCfgDirty = true
									s.Toast("ok", "已将「"+cur.Name+"」保存为永久配置")
								}
							}
						})

						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Text(c, i18n.L("运行于", "Run on")).FontSize(12.5).TextColor(p.Tx2).Width(60)
							targets := []widgets.SegItem{
								{ID: "local", Icon: "laptop", Label: i18n.L("本地机器", "Local")},
								{ID: "worktree", Icon: "git-fork", Label: i18n.L("Agent 工作区", "Worktree")},
							}
							for i, h := range s.SSHHosts {
								if i >= 2 {
									break
								}
								ic := "server"
								if h.Prod {
									ic = "shield-alert"
								}
								targets = append(targets, widgets.SegItem{
									ID: "ssh:" + h.Name, Icon: ic, Label: "SSH: " + h.Name,
								})
							}
							cur.Target = widgets.Segmented(c, p, cur.Target, 22, targets, false)
						})

						// Production Target Warning Banner (F-RC-06)
						if strings.HasPrefix(cur.Target, "ssh:prod") {
							ui.Row(c).FillWidth().Padding(7, 10).Radius(8).Background(p.Red.Alpha(0.12)).Border(1, p.Red.Alpha(0.4)).
								AlignItems(ui.Center).Gap(8).Children(func() {
								widgets.Icon(c, "shield-alert", 15, p.Red)
								ui.Text(c, "生产目标保护：在 prod 主机运行前将强制二次确认，并写入审计日志；Agent 无权静默执行。").
									FontSize(12).TextColor(p.Red).Grow(1)
							})
						}

						// 3 Sub-tabs: 配置 / 日志 / Agent
						s.RunCfgTab = widgets.Segmented(c, p, s.RunCfgTab, 24, []widgets.SegItem{
							{ID: "cfg", Label: i18n.L("配置", "Configuration")},
							{ID: "logs", Label: i18n.L("日志", "Logs")},
							{ID: "agent", Label: "Agent"},
						}, false)

						switch s.RunCfgTab {
						case "logs":
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								if widgets.ToggleSwitch(c, p, cur.Log.SaveToFile, "保存控制台输出到文件") {
									cur.Log.SaveToFile = !cur.Log.SaveToFile
									s.RunCfgDirty = true
								}
								ui.Text(c, "保存控制台输出到文件").FontSize(12.5).TextColor(p.Tx)
							})
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								if widgets.ToggleSwitch(c, p, cur.Log.ShowStdout, "有标准输出时激活控制台") {
									cur.Log.ShowStdout = !cur.Log.ShowStdout
									s.RunCfgDirty = true
								}
								ui.Text(c, "标准输出时激活控制台").FontSize(12.5).TextColor(p.Tx)
							})

						case "agent":
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								if widgets.ToggleSwitch(c, p, cur.Agent.AllowRun, "允许 Agent 运行配置") {
									cur.Agent.AllowRun = !cur.Agent.AllowRun
									s.RunCfgDirty = true
								}
								ui.Text(c, "允许 Agent 通过 run_config 运行和调试此配置（不可修改配置）").FontSize(12.5).TextColor(p.Tx)
							})
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								if widgets.ToggleSwitch(c, p, cur.Agent.AutoAnalyzeOnFail, "失败自动交给 Agent") {
									cur.Agent.AutoAnalyzeOnFail = !cur.Agent.AutoAnalyzeOnFail
									s.RunCfgDirty = true
								}
								ui.Text(c, "运行失败时自动把退出码与输出交给 Agent 分析").FontSize(12.5).TextColor(p.Tx)
							})
							if tm.Debug {
								ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
									if widgets.ToggleSwitch(c, p, cur.Agent.AllowDebugRead, "允许读取调试状态") {
										cur.Agent.AllowDebugRead = !cur.Agent.AllowDebugRead
										s.RunCfgDirty = true
									}
									ui.Text(c, "调试暂停时允许 Agent 读取调用栈与变量快照").FontSize(12.5).TextColor(p.Tx)
								})
							}
							ui.Row(c).Padding(8, 12).Radius(8).Background(p.AccentWeak).Border(1, p.AccentSoft).Gap(8).AlignItems(ui.Center).Children(func() {
								widgets.Icon(c, "shield-check", 14, p.Accent)
								ui.Text(c, "标记为机密的环境变量仅存于钥匙串，不会进入任何 Agent 上下文。").FontSize(12).TextColor(p.Tx2)
							})

						default:
							renderTypeSpecificFields(c, p, s, cur)

							// Environment Variables Summary Row (F-RC-05)
							secCnt := 0
							for _, ev := range cur.Env {
								if ev.Secret {
									secCnt++
								}
							}
							envSummary := fmt.Sprintf("共 %d 项（机密 %d 项，存储于钥匙串）", len(cur.Env), secCnt)
							if len(cur.Env) == 0 {
								envSummary = i18n.L("未配置自定义变量（继承系统环境变量）", "Inherit system environment")
							}
							ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
								ui.Text(c, i18n.L("环境变量", "Environment")).FontSize(12.5).TextColor(p.Tx2).Width(100)
								ui.Text(c, envSummary).Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
								if widgets.Btn(c, p, widgets.BtnDefault, 24, "sliders-horizontal", i18n.L("编辑环境变量…", "Edit Env…"), "").Clicked() {
									s.Modal = state.ModalRunCfgEnv
								}
							})

							// Before Launch Tasks (F-RC-07) — language & config-type aware!
							projLang := ""
							if pr := s.ActiveProject(); pr != nil {
								projLang = pr.Lang
							}
							presets := runcfg.BeforeLaunchPresets(*cur, projLang)
							ui.Column(c).FillWidth().Padding(10, 12).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
									ui.Text(c, fmt.Sprintf(i18n.L("执行前任务 (%d)", "Before Launch (%d)"), len(cur.BeforeLaunch))).FontSize(12).FontWeight(600).TextColor(p.Tx).Grow(1)
									for _, pr := range presets {
										preset := pr
										if widgets.Btn(c, p, widgets.BtnGhost, 22, "plus", preset.Label, "").Clicked() {
											cur.BeforeLaunch = append(cur.BeforeLaunch, runcfg.BeforeTask{Kind: preset.Kind, Args: preset.Args})
											s.RunCfgDirty = true
										}
									}
								})
								if len(cur.BeforeLaunch) == 0 {
									ui.Text(c, i18n.L("无执行前任务。点击上方按钮添加编译、代码生成或依赖服务启动步骤。", "No before-launch tasks.")).FontSize(11.5).TextColor(p.Tx3)
								}
								for bi := range cur.BeforeLaunch {
									idx := bi
									ui.Row(c).FillWidth().Padding(4, 8).Radius(6).Background(p.BgElev).AlignItems(ui.Center).Gap(8).Children(func() {
										widgets.Tag(c, p, cur.BeforeLaunch[idx].Kind, p.Accent, p.AccentLine, p.AccentWeak)
										if ui.TextInput(c, &cur.BeforeLaunch[idx].Args).Font("monospace").Grow(1).Label("执行前任务命令").Changed() {
											s.RunCfgDirty = true
										}
										if widgets.IconBtn(c, p, "x", "移除任务", 18, p.Tx3, false).Clicked() {
											cur.BeforeLaunch = append(cur.BeforeLaunch[:idx], cur.BeforeLaunch[idx+1:]...)
											s.RunCfgDirty = true
										}
									})
								}
							})

							// Live Command Line Preview (.jb-cmd, F-RC-04)
							ui.Column(c).FillWidth().Padding(10, 12).Radius(8).Background(p.BgTerm).Border(1, p.Line).Gap(4).Children(func() {
								ui.Text(c, i18n.L("命令行实时预览", "Command Line Preview")).FontSize(11).FontWeight(600).TextColor(p.Tx3)
								ui.Text(c, runcfg.Preview(*cur)).Font("monospace").FontSize(12).TextColor(p.Green)
							})
						}
					})
				})

				// Validation Error Bar (#rcProblem)
				if errMsg := runcfg.Validate(*cur); errMsg != "" {
					ui.Row(c).FillWidth().Padding(6, 16).Background(p.Red.Alpha(0.14)).BorderWidth(1, 0, 0, 0).BorderColor(p.Red.Alpha(0.4)).
						AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
						widgets.Icon(c, "circle-x", 14, p.Red)
						ui.Text(c, errMsg).FontSize(12).TextColor(p.Red)
					})
				}
			})
		})

		// Footer (.rcd-foot)
		ui.Row(c).Height(50).FillWidth().Padding(0, 14).Gap(8).Background(p.BgSide).
			BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			if widgets.Btn(c, p, widgets.BtnAccent, 26, "sparkles", i18n.L("自动扫描项目生成配置", "Auto-Detect Project Configs"), "").Clicked() {
				s.DetectActiveProjectRunConfigs()
			}
			ui.Spacer(c)
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "play", i18n.L("运行", "Run"), "").Clicked() && cur != nil {
				commitDraft()
				cfgCopy := runcfg.Clone(*cur)
				if strings.HasPrefix(cfgCopy.Target, "ssh:prod") {
					s.ProdConfirmTitle = "在生产主机运行配置：" + cfgCopy.Name
					s.ProdConfirmDesc = "即将向生产主机执行 " + runcfg.Preview(cfgCopy) + "，确认继续并审计？"
					s.ProdConfirmFn = func() {
						s.StartRunConfig(&cfgCopy)
					}
					s.Modal = state.ModalConfirmProd
					return
				}
				s.RunCfgAddOpen = false
				s.Modal = state.ModalNone
				s.StartRunConfig(&cfgCopy)
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "bug", i18n.L("调试", "Debug"), "").Clicked() && cur != nil {
				commitDraft()
				cfgCopy := runcfg.Clone(*cur)
				s.RunCfgAddOpen = false
				s.Modal = state.ModalNone
				s.StartDebugConfig(&cfgCopy)
			}
			widgets.VSep(c, p, 18)
			if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
				s.RunCfgAddOpen = false
				s.Modal = state.ModalNone
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("应用", "Apply"), "").Clicked() {
				commitDraft()
				s.Toast("ok", i18n.L("已保存运行配置", "Saved run configurations"))
			}
			if widgets.Btn(c, p, widgets.BtnPrimary, 28, "", i18n.L("确定", "OK"), "⌘⏎").Clicked() {
				commitDraft()
				s.RunCfgAddOpen = false
				s.Modal = state.ModalNone
			}
		})
	})
	if closed {
		s.RunCfgAddOpen = false
		s.Modal = state.ModalNone
	}
}

// renderTemplatePicker renders the IntelliJ IDEA "+ Add New Configuration" template selection list.
func renderTemplatePicker(c *ui.Context, p theme.Palette, s *state.AppState) {
	ui.Column(c).Grow(1).FillWidth().Background(p.BgPanel).Children(func() {
		ui.Row(c).Height(30).FillWidth().Padding(0, 8).Gap(6).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "plus", 12.5, p.Accent)
			ui.Text(c, i18n.L("选择配置类型模板", "Add New Configuration")).FontSize(11.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.IconBtn(c, p, "x", i18n.L("返回配置列表", "Back to list"), 20, p.Tx3, false).Clicked() {
				s.RunCfgAddOpen = false
			}
		})
		ui.Box(c).FillWidth().Padding(6).Shrink(0).Children(func() {
			widgets.SearchBox(c, p, &s.RunCfgAddQuery, i18n.L("搜索 Go / Node / Python / Java…", "Filter templates…"), 24)
		})
		q := strings.ToLower(strings.TrimSpace(s.RunCfgAddQuery))

		ui.Scroll(c).Grow(1).FillWidth().Padding(0, 6, 8, 6).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				shown := 0
				for _, tm := range runcfg.Types {
					meta := tm
					if q != "" && !strings.Contains(strings.ToLower(meta.Label+" "+meta.ID+" "+meta.Lang), q) {
						continue
					}
					shown++
					row := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).
						Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label("新增 " + meta.Label)
					if row.Hovered() {
						row.Background(p.AccentSoft)
					}
					row.Children(func() {
						widgets.Icon(c, meta.Icon, 13.5, p.Green)
						ui.Text(c, meta.Label).FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if meta.Debug {
							widgets.Icon(c, "bug", 11, p.Accent.Alpha(0.75))
						}
					})
					if row.Clicked() {
						rc := runcfg.NewFromTemplate(meta.ID, s.ProjectID, len(s.RunCfgDraft)+1)
						s.RunCfgDraft = append(s.RunCfgDraft, rc)
						s.RunCfgSelID = rc.ID
						s.RunCfgDirty = true
						s.RunCfgAddOpen = false
						s.RunCfgAddQuery = ""
					}
				}
				if shown == 0 {
					ui.Text(c, i18n.L("无匹配的配置模板", "No matching templates")).FontSize(11.5).TextColor(p.Tx3).Padding(12, 8)
				}
			})
		})
	})
}

func renderTypeSpecificFields(c *ui.Context, p theme.Palette, s *state.AppState, cur *runcfg.RunConfig) {
	if cur.Params == nil {
		cur.Params = map[string]any{}
	}
	editParam := func(key, label, placeholder string) {
		v, _ := cur.Params[key].(string)
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(12.5).TextColor(p.Tx2).Width(100)
			if ui.TextInput(c, &v).Placeholder(placeholder).Font("monospace").Grow(1).Label(label).Changed() {
				cur.Params[key] = v
				s.RunCfgDirty = true
			}
		})
	}
	switch cur.Type {
	case "gobuild":
		editParam("package", i18n.L("入口包 / 文件", "Package / File"), ". 或 ./cmd/server")
		editParam("goArgs", i18n.L("Go 工具参数", "Go tool args"), "-race -tags=dev")
		editParam("progArgs", i18n.L("程序实参", "Program args"), "--port=8080")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "gotest":
		kind, _ := cur.Params["kind"].(string)
		if kind == "" {
			kind = "package"
		}
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("测试范围", "Test kind")).FontSize(12.5).TextColor(p.Tx2).Width(100)
			nextK := widgets.Segmented(c, p, kind, 24, []widgets.SegItem{
				{ID: "package", Label: i18n.L("包 (Package)", "Package")},
				{ID: "directory", Label: i18n.L("目录 (Directory)", "Directory")},
				{ID: "file", Label: i18n.L("文件 (File)", "File")},
			}, false)
			if nextK != kind {
				cur.Params["kind"] = nextK
				s.RunCfgDirty = true
			}
		})
		switch kind {
		case "directory":
			editParam("dir", i18n.L("测试目录", "Directory"), "./internal")
		case "file":
			editParam("file", i18n.L("测试文件", "File"), "internal/app/app_test.go")
		default:
			editParam("package", i18n.L("包路径", "Package"), "./...")
		}
		editParam("pattern", i18n.L("测试正则 (-run)", "Pattern (-run)"), "^TestFoo$")
		editParam("toolArgs", i18n.L("Go 工具实参", "Go tool args"), "-v -count=1 -race")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "remote":
		editParam("host", i18n.L("远程主机", "Host"), "127.0.0.1")
		editParam("port", i18n.L("Delve 端口", "Port"), "2345")
	case "npm":
		pm, _ := cur.Params["pm"].(string)
		if pm == "" {
			pm = "npm"
		}
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("包管理器", "Package mgr")).FontSize(12.5).TextColor(p.Tx2).Width(100)
			nextPM := widgets.Segmented(c, p, pm, 24, []widgets.SegItem{
				{ID: "npm", Label: "npm"},
				{ID: "pnpm", Label: "pnpm"},
				{ID: "yarn", Label: "yarn"},
				{ID: "bun", Label: "bun"},
			}, false)
			if nextPM != pm {
				cur.Params["pm"] = nextPM
				s.RunCfgDirty = true
			}
		})
		editParam("script", i18n.L("脚本名称", "Script"), "dev / build / test")
		editParam("args", i18n.L("附加参数", "Arguments"), "--host")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "node":
		editParam("script", i18n.L("JS / TS 文件", "JS / TS file"), "src/index.js")
		editParam("args", i18n.L("程序参数", "Arguments"), "")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "vitest":
		editParam("file", i18n.L("测试文件", "Test file"), "留空运行全部测试")
		editParam("args", i18n.L("附加参数", "Arguments"), "--reporter=verbose")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "python":
		editParam("script", i18n.L("Python 脚本", "Script path"), "main.py")
		editParam("progArgs", i18n.L("程序参数", "Parameters"), "")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "pytest":
		editParam("target", i18n.L("测试目标", "Target"), "tests/")
		editParam("args", i18n.L("pytest 参数", "Additional args"), "-v -s")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "java":
		editParam("mainClass", i18n.L("主类 (Main)", "Main class"), "com.example.Application")
		editParam("profiles", i18n.L("Spring Profiles", "Active profiles"), "local / dev")
		editParam("vmOpts", i18n.L("VM 参数", "VM options"), "-Xmx512m")
		editParam("progArgs", i18n.L("程序参数", "Program args"), "")
		editParam("jdk", i18n.L("JDK / JAVA_HOME", "JDK / JAVA_HOME"), i18n.L("留空自动匹配 pom.xml（可填 8 / 17 / 21 或路径）", "Auto from pom.xml (or 8 / 17 / 21 / path)"))
		editParam("debugPort", i18n.L("JDWP 调试端口", "JDWP port"), "5005")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "maven":
		editParam("goals", i18n.L("Maven 目标", "Goals"), "spring-boot:run / test / package")
		editParam("profiles", i18n.L("Profiles (-P)", "Profiles"), "dev")
		editParam("vmOpts", i18n.L("JVM 参数", "JVM options"), "-Xmx1024m")
		editParam("jdk", i18n.L("JDK / JAVA_HOME", "JDK / JAVA_HOME"), i18n.L("留空自动匹配 pom.xml（可填 8 / 17 / 21 或路径）", "Auto from pom.xml (or 8 / 17 / 21 / path)"))
		editParam("debugPort", i18n.L("JDWP 调试端口", "JDWP port"), "5005")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "junit":
		editParam("class", i18n.L("测试类/方法", "Test class"), "com.example.OrderTest")
		editParam("jdk", i18n.L("JDK / JAVA_HOME", "JDK / JAVA_HOME"), i18n.L("留空自动匹配项目 JDK 版本", "Auto-detect project JDK"))
		editParam("debugPort", i18n.L("JDWP 调试端口", "JDWP port"), "5005")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "gradle":
		editParam("tasks", i18n.L("Gradle 任务", "Tasks"), "bootRun / test")
		editParam("jdk", i18n.L("JDK / JAVA_HOME", "JDK / JAVA_HOME"), i18n.L("留空自动匹配 build.gradle JDK 版本", "Auto-detect project JDK"))
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "compose":
		editParam("file", i18n.L("Compose 文件", "Compose file"), "docker-compose.yml")
		editParam("services", i18n.L("服务名 (可选)", "Services"), "postgres redis")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "shell":
		editParam("script", i18n.L("Shell 命令/脚本", "Script / Cmd"), "./scripts/dev.sh")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	case "http":
		editParam("file", i18n.L(".http 文件", ".http file"), "api/orders.http")
		editParam("env", i18n.L("环境", "Environment"), "dev")
		editParam("request", i18n.L("请求名称", "Request"), "留空执行全部")
	case "compound":
		selected := map[string]bool{}
		if raw, ok := cur.Params["configs"].([]string); ok {
			for _, id := range raw {
				selected[id] = true
			}
		} else if rawAny, ok := cur.Params["configs"].([]any); ok {
			for _, item := range rawAny {
				if str, ok := item.(string); ok {
					selected[str] = true
				}
			}
		}
		ui.Column(c).FillWidth().Padding(8, 10).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(5).Children(func() {
			ui.Text(c, i18n.L("要并行启动的子配置", "Configurations to launch together")).FontSize(12).FontWeight(600).TextColor(p.Tx)
			cnt := 0
			for _, other := range s.RunCfgDraft {
				if other.ID == cur.ID || other.Type == "compound" {
					continue
				}
				cnt++
				oid := other.ID
				on := selected[oid]
				row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6).Radius(5).
					Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(other.Name)
				if row.Hovered() {
					row.Background(p.BgHover)
				}
				row.Children(func() {
					widgets.TriCheck(c, p, boolToTri(on), other.Name)
					widgets.Icon(c, runcfg.TypeByID(other.Type).Icon, 12, p.Green)
					ui.Text(c, other.Name).FontSize(12).TextColor(p.Tx).SingleLine().Grow(1)
				})
				if row.Clicked() {
					selected[oid] = !on
					var next []string
					for _, x := range s.RunCfgDraft {
						if selected[x.ID] {
							next = append(next, x.ID)
						}
					}
					cur.Params["configs"] = next
					s.RunCfgDirty = true
				}
			}
			if cnt == 0 {
				ui.Text(c, i18n.L("请先创建至少一个普通配置", "Create at least one non-compound configuration first")).FontSize(11.5).TextColor(p.Tx3)
			}
		})
	default:
		editParam("script", i18n.L("脚本 / 目标", "Script"), "")
		editParam("args", i18n.L("参数", "Arguments"), "")
		editParam("workDir", i18n.L("工作目录", "Working dir"), ".")
	}
}

func boolToTri(b bool) int {
	if b {
		return 1
	}
	return 0
}
