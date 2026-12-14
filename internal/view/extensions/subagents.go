package extensions

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

func renderSubagents(c *ui.Context, p theme.Palette, s *state.AppState) {
	defs := s.AvailableSubagents()

	ui.Scroll(c).Grow(1).FillWidth().Padding(16, 20).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(960).Gap(14).Children(func() {
			// Info banner explaining Claude Code–compatible subagent discovery & dispatch
			ui.Row(c).FillWidth().Padding(11, 14).Radius(10).Background(p.AccentSoft).Border(1, p.AccentLine).
				AlignItems(ui.Center).Gap(10).Children(func() {
				widgets.Icon(c, "users", 16, p.Accent)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, i18n.L("Claude 风格子代理分发（独立上下文 · 并行扇出 · 支持续跑）", "Claude-Style Subagent Dispatch (Isolated Context · Parallel Fan-Out · Resume)")).
						FontSize(12.5).FontWeight(600).TextColor(p.Tx)
					ui.Text(c, i18n.L("主 Agent 可通过 dispatch_subagent 自动派发或并行运行多个子代理；兼容 .omni/agents/*.md 与 .claude/agents/*.md 自定义角色，也可在输入框输入 /subagent <角色> <任务> 手动派发。",
						"Main Agents automatically delegate or parallelize subtasks via dispatch_subagent; compatible with .omni/agents/*.md and .claude/agents/*.md, or run manually via /subagent <role> <task>.")).
						FontSize(11.5).TextColor(p.Tx2)
				})
			})

			// Subagent cards grid (2 per row)
			for i := 0; i < len(defs); i += 2 {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Stretch).Children(func() {
					for j := i; j < i+2 && j < len(defs); j++ {
						renderSubagentCard(c, p, s, defs[j])
					}
					if i+1 == len(defs) {
						ui.Box(c).Grow(1)
					}
				})
			}
		})
	})
}

func renderSubagentCard(c *ui.Context, p theme.Palette, s *state.AppState, def agent.SubagentDef) {
	accent := p.Accent
	if def.Color != "" {
		accent = ui.Hex(def.Color)
	}
	srcLbl := i18n.L("内置", "Built-in")
	srcCol := p.Tx2
	if def.Source == "project" {
		srcLbl = i18n.L("项目级 (.omni/agents)", "Project")
		srcCol = p.Green
	} else if def.Source == "user" {
		srcLbl = i18n.L("用户级 (~/.omni/agents)", "User")
		srcCol = p.Cyan
	}

	ui.Column(c).Grow(1).MinWidth(0).Padding(14).Radius(10).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(9).Children(func() {
			ui.Box(c).Size(32, 32).Radius(8).Background(accent.Alpha(0.16)).Border(1, accent.Alpha(0.35)).Center().Shrink(0).Children(func() {
				ic := def.Icon
				if ic == "" {
					ic = "users"
				}
				widgets.Icon(c, ic, 16, accent)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, def.DisplayName).FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					widgets.Tag(c, p, srcLbl, srcCol, srcCol.Alpha(0.35), srcCol.Alpha(0.10))
				})
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "/subagent "+def.Name).Font("monospace").FontSize(11).TextColor(accent).SingleLine()
					if def.ReadOnly {
						widgets.Tag(c, p, i18n.L("只读安全", "Read-only"), p.Cyan, p.Cyan.Alpha(0.3), p.Cyan.Alpha(0.1))
					} else {
						widgets.Tag(c, p, i18n.L("读写执行", "Read/Write"), p.Orange, p.Orange.Alpha(0.3), p.Orange.Alpha(0.1))
					}
					if def.Model != "" {
						widgets.Tag(c, p, def.Model, p.Tx2, p.Line2, p.BgSoft)
					}
				})
			})
		})

		ui.Text(c, def.Description).FontSize(12).TextColor(p.Tx2).LineHeight(1.48)

		if len(def.Tools) > 0 {
			ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
				for _, t := range def.Tools {
					ui.Box(c).Padding(2, 6).Radius(5).Background(p.BgSoft).Border(1, p.Line).Children(func() {
						ui.Text(c, t).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine()
					})
				}
			})
		}

		ui.Spacer(c)

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, fmt.Sprintf(i18n.L("上限 %d 步", "Max %d steps"), max(1, def.MaxSteps))).FontSize(11).TextColor(p.Tx3).SingleLine()
			ui.Spacer(c)
			if widgets.Btn(c, p, widgets.BtnDefault, 24, "send", i18n.L("快速派发", "Dispatch"), "").Clicked() {
				s.DraftText = "/subagent " + def.Name + " "
				s.ComposerFocus = true
				if s.ActiveThread() == nil {
					s.View = "newthread"
				} else {
					s.View = "thread"
				}
			}
		})
	})
}

func renderNewSubagentModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 560, 560, i18n.L("新建自定义子代理", "New Custom Subagent"), func() {
		ui.Column(c).Fill().Background(p.Bg).Children(func() {
			ui.Row(c).Height(46).FillWidth().Padding(0, 18).Background(p.BgSide).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				widgets.Icon(c, "users", 15, p.Accent)
				ui.Text(c, i18n.L("新建自定义子代理 (.omni/agents/*.md)", "New Custom Subagent (.omni/agents/*.md)")).FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
				if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 24, p.Tx3, false).Clicked() {
					s.SubagentModalOpen = false
				}
			})

			ui.Scroll(c).Grow(1).FillWidth().Padding(16, 18).Children(func() {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					ui.Row(c).FillWidth().Gap(10).Children(func() {
						ui.Column(c).Grow(1).Gap(4).Children(func() {
							ui.Text(c, i18n.L("角色标识 (slug)", "Role Slug")).FontSize(11.5).TextColor(p.Tx2)
							ui.TextInput(c, &s.SubagentDraftName).Height(30).FillWidth().Padding(0, 10).Radius(7).
								Background(p.BgInput).Border(1, p.Line2).Font("monospace").FontSize(12).TextColor(p.Tx).
								Placeholder("e.g. drama-writer / security-auditor")
						})
						ui.Column(c).Grow(1).Gap(4).Children(func() {
							ui.Text(c, i18n.L("显示名称", "Display Name")).FontSize(11.5).TextColor(p.Tx2)
							ui.TextInput(c, &s.SubagentDraftDisplay).Height(30).FillWidth().Padding(0, 10).Radius(7).
								Background(p.BgInput).Border(1, p.Line2).FontSize(12).TextColor(p.Tx).
								Placeholder(i18n.L("如：短剧分镜编剧", "e.g. Drama Scriptwriter"))
						})
					})

					ui.Column(c).FillWidth().Gap(4).Children(func() {
						ui.Text(c, i18n.L("职责描述（主 Agent 据此决定何时自动派发该子代理）", "Description (Used by main Agent to decide when to delegate)")).FontSize(11.5).TextColor(p.Tx2)
						ui.TextInput(c, &s.SubagentDraftDesc).Height(30).FillWidth().Padding(0, 10).Radius(7).
							Background(p.BgInput).Border(1, p.Line2).FontSize(12).TextColor(p.Tx).
							Placeholder(i18n.L("例如：专注短剧分镜拆解与视觉 Prompt 一致性校验", "e.g. Specializes in storyboard shot breakdown and visual consistency"))
					})

					ui.Row(c).FillWidth().Gap(10).Children(func() {
						ui.Column(c).Grow(1).Gap(4).Children(func() {
							ui.Text(c, i18n.L("保存位置", "Scope")).FontSize(11.5).TextColor(p.Tx2)
							s.SubagentDraftScope = widgets.Segmented(c, p, s.SubagentDraftScope, 28, []widgets.SegItem{
								{ID: "project", Label: i18n.L("当前项目 (.omni/agents)", "Project")},
								{ID: "user", Label: i18n.L("全局 (~/.omni/agents)", "User Global")},
							}, true)
						})
						ui.Column(c).Width(160).Gap(4).Children(func() {
							ui.Text(c, i18n.L("仅只读工具", "Read-Only")).FontSize(11.5).TextColor(p.Tx2)
							ui.Row(c).Height(28).AlignItems(ui.Center).Gap(8).Children(func() {
								s.SubagentDraftReadOnly = widgets.ToggleSwitch(c, p, s.SubagentDraftReadOnly, i18n.L("只读模式", "Read-only"))
								lbl := i18n.L("允许读写", "Read/Write")
								if s.SubagentDraftReadOnly {
									lbl = i18n.L("仅只读", "Read-only")
								}
								ui.Text(c, lbl).FontSize(12).TextColor(p.Tx2)
							})
						})
					})

					ui.Row(c).FillWidth().Gap(10).Children(func() {
						ui.Column(c).Grow(1).Gap(4).Children(func() {
							ui.Text(c, i18n.L("允许工具（逗号分隔，留空继承默认）", "Allowed Tools (comma-separated)")).FontSize(11.5).TextColor(p.Tx2)
							ui.TextInput(c, &s.SubagentDraftTools).Height(30).FillWidth().Padding(0, 10).Radius(7).
								Background(p.BgInput).Border(1, p.Line2).Font("monospace").FontSize(11.5).TextColor(p.Tx).
								Placeholder("read_file, list_files, search_code")
						})
						ui.Column(c).Width(170).Gap(4).Children(func() {
							ui.Text(c, i18n.L("指定模型（留空继承）", "Model Override (optional)")).FontSize(11.5).TextColor(p.Tx2)
							ui.TextInput(c, &s.SubagentDraftModel).Height(30).FillWidth().Padding(0, 10).Radius(7).
								Background(p.BgInput).Border(1, p.Line2).Font("monospace").FontSize(11.5).TextColor(p.Tx).
								Placeholder(i18n.L("继承主会话", "Inherit"))
						})
					})

					ui.Column(c).FillWidth().Gap(4).Children(func() {
						ui.Text(c, i18n.L("系统提示词 (Markdown 正文)", "System Prompt (Markdown Body)")).FontSize(11.5).TextColor(p.Tx2)
						ui.TextArea(c, &s.SubagentDraftPrompt).Height(130).FillWidth().Label("子代理提示词")
					})

					if strings.TrimSpace(s.SubagentDraftErr) != "" {
						ui.Text(c, s.SubagentDraftErr).FontSize(12).TextColor(p.Red)
					}
				})
			})

			ui.Row(c).Height(50).FillWidth().Padding(0, 18).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.SubagentModalOpen = false
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "save", i18n.L("保存子代理", "Save Subagent"), "").Clicked() {
					_ = s.SaveCustomSubagentDraft()
				}
			})
		})
	})
	if closed {
		s.SubagentModalOpen = false
	}
}
