package wfview

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workflow"
)

func renderCopilotPanel(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow) {
	msgs := s.WfCopilotMessages[wf.ID]

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		// Header & Preview-before-Apply toggle
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			widgets.Icon(c, "sparkles", 14, p.Accent)
			ui.Text(c, i18n.L("工作流 AI 对话构建", "Workflow Copilot")).FontSize(12.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			previewLabel := i18n.L("预览确认", "Preview")
			if widgets.Pill(c, p, "eye", previewLabel, s.WfCopilotPreviewMode).Clicked() {
				s.WfCopilotPreviewMode = !s.WfCopilotPreviewMode
			}
			if len(msgs) > 0 {
				if widgets.IconBtn(c, p, "trash-2", i18n.L("清空对话", "Clear Chat"), 22, p.Tx3, false).Clicked() {
					delete(s.WfCopilotMessages, wf.ID)
					s.WfCopilotPendingPatch = nil
				}
			}
		})

		// Pending Preview Patch confirmation banner
		if s.WfCopilotPendingPatch != nil {
			ui.Column(c).FillWidth().Padding(8, 10).Radius(8).Background(p.AccentSoft).Border(1, p.AccentLine).Gap(6).Children(func() {
				ui.Text(c, i18n.L("待确认变更方案：", "Pending Patch Preview:")).FontSize(11).FontWeight(600).TextColor(p.Accent)
				ui.Text(c, firstNonEmptyStr(s.WfCopilotPendingPatch.Summary, i18n.L("结构化工作流变更已就绪", "Structured workflow patch ready"))).
					FontSize(11.5).TextColor(p.Tx)
				ui.Row(c).FillWidth().Gap(6).Children(func() {
					if widgets.Btn(c, p, widgets.BtnPrimary, 24, "check", i18n.L("应用变更", "Apply"), "").Clicked() {
						summary, err := s.ApplyCopilotPatchToWorkflow(wf.ID, s.WfCopilotPendingPatch)
						if err != nil {
							s.Toast("err", err.Error())
						} else {
							s.WfCopilotMessages[wf.ID] = append(s.WfCopilotMessages[wf.ID], state.WfCopilotMsg{
								Role:    "assistant",
								Text:    firstNonEmptyStr(summary.Summary, i18n.L("已应用工作流变更", "Applied workflow patch")),
								Summary: &summary,
								CanUndo: true,
							})
							s.Toast("ok", i18n.L("已应用 Copilot 变更", "Applied Copilot patch"))
						}
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 24, "x", i18n.L("取消", "Discard"), "").Clicked() {
						s.WfCopilotPendingPatch = nil
					}
				})
			})
		}

		// Quick suggestion chips when chat is empty
		if len(msgs) == 0 {
			ui.Column(c).FillWidth().Gap(6).Padding(6, 0).Children(func() {
				ui.Text(c, i18n.L("直接用自然语言描述你想增改的节点、多分支、MCP、自定义模型、脚本或循环条件：", "Describe nodes, branches, MCP servers, custom models, scripts, or loop conditions:")).
					FontSize(11.5).TextColor(p.Tx3)
				quickPrompts := []string{
					i18n.L("增加一个 Python 清洗脚本节点并接入当前末尾", "Add a Python cleanup script node at the end"),
					i18n.L("添加一个多分支条件路由器 (IF/ELIF/ELSE)", "Add a multi-branch IF/ELIF/ELSE router"),
					i18n.L("为审查未通过的分支增加最多 3 轮返修循环", "Add a 3-round QA retry loop back-edge"),
				}
				for _, qp := range quickPrompts {
					promptTxt := qp
					b := ui.ButtonBase(c).FillWidth().Padding(6, 8).Radius(7).Background(p.BgCard).Border(1, p.Line).
						Justify(ui.Start).Cursor(ui.CursorPointer).Label(promptTxt)
					if b.Hovered() {
						b.Background(p.BgHover).Border(1, p.AccentLine)
					}
					b.Children(func() {
						ui.Text(c, "✨ "+promptTxt).FontSize(11).TextColor(p.Tx2)
					})
					if b.Clicked() && !s.WfCopilotBusy {
						s.SubmitWorkflowCopilot(wf.ID, promptTxt)
					}
				}
			})
		}

		// Chat history list
		for idx := range msgs {
			m := msgs[idx]
			isUser := m.Role == "user"
			bg := p.BgCard
			border := p.Line
			if isUser {
				bg = p.AccentSoft
				border = p.AccentLine
			} else if m.Error != "" {
				bg = p.Red.Alpha(0.08)
				border = p.Red.Alpha(0.35)
			}
			ui.Column(c).FillWidth().Padding(8, 10).Radius(8).Background(bg).Border(1, border).Gap(5).Children(func() {
				roleTxt := i18n.L("✨ Copilot", "✨ Copilot")
				if isUser {
					roleTxt = i18n.L("你", "You")
				}
				ui.Text(c, roleTxt).FontSize(10.5).FontWeight(600).TextColor(p.Tx3)
				ui.Text(c, m.Text).FontSize(11.5).TextColor(p.Tx)

				if m.Summary != nil {
					var badges []string
					if len(m.Summary.AddedNodes) > 0 {
						badges = append(badges, fmt.Sprintf("+%d 节点", len(m.Summary.AddedNodes)))
					}
					if len(m.Summary.UpdatedNodes) > 0 {
						badges = append(badges, fmt.Sprintf("~%d 更新", len(m.Summary.UpdatedNodes)))
					}
					if len(m.Summary.DeletedNodes) > 0 {
						badges = append(badges, fmt.Sprintf("-%d 删除", len(m.Summary.DeletedNodes)))
					}
					if m.Summary.AddedEdges > 0 {
						badges = append(badges, fmt.Sprintf("+%d 连线", m.Summary.AddedEdges))
					}
					if len(badges) > 0 {
						ui.Text(c, strings.Join(badges, " · ")).Font("monospace").FontSize(10.5).TextColor(p.Accent)
					}
				}

				if m.CanUndo && !isUser {
					ui.Row(c).FillWidth().Gap(6).Children(func() {
						if s.WorkflowUndoStackFor(wf.ID).CanUndo() {
							if widgets.Btn(c, p, widgets.BtnDefault, 22, "undo-2", i18n.L("撤销修改", "Undo"), "").Clicked() {
								s.UndoWorkflow(wf.ID)
							}
						}
						if !s.WfRunning {
							if widgets.Btn(c, p, widgets.BtnPrimary, 22, "play", i18n.L("试运行", "Run"), "").Clicked() {
								triggerWorkflowRunOrModal(s, wf)
							}
						}
					})
				}
			})
		}

		// Busy indicator
		if s.WfCopilotBusy {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Padding(4, 2).Children(func() {
				widgets.Icon(c, "loader", 13, p.Accent)
				ui.Text(c, i18n.L("Copilot 正在分析工作流与本机 MCP/模型目录…", "Copilot is generating workflow patch…")).FontSize(11).TextColor(p.Accent)
			})
		}

		// Input area
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.TextArea(c, &s.WfCopilotInput).Height(68).FillWidth().
				Placeholder(i18n.L("输入修改指令，如：给分支 A 接入 MCP 并加 Python 清洗脚本…", "Describe workflow edits…")).Label("Copilot 指令")
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				sendLbl := i18n.L("发送给 AI", "Send")
				if s.WfCopilotBusy {
					sendLbl = i18n.L("生成中…", "Working…")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "sparkles", sendLbl, "").Clicked() && !s.WfCopilotBusy {
					msg := strings.TrimSpace(s.WfCopilotInput)
					if msg != "" {
						s.WfCopilotInput = ""
						s.SubmitWorkflowCopilot(wf.ID, msg)
					}
				}
				if s.WorkflowUndoStackFor(wf.ID).CanUndo() {
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "undo-2", i18n.L("撤销", "Undo"), "").Clicked() {
						s.UndoWorkflow(wf.ID)
					}
				}
			})
		})
	})
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
