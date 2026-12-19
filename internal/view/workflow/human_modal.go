package wfview

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

func humanKindTitle(kind string) (string, string) {
	switch kind {
	case "start_input":
		return "message-square-plus", i18n.L("等待输入启动内容", "Waiting for Start Input")
	case "user_input":
		return "message-square-text", i18n.L("等待用户输入", "Waiting for User Input")
	case "cast_select":
		return "palette", i18n.L("角色定妆与人设锁定", "Cast & Character Lock")
	case "video_review":
		return "clapperboard", i18n.L("导演成片审片确认", "Director Video Review")
	case "price_confirm":
		return "shield-check", i18n.L("价格 / 预算风控审批", "Price & Budget Guardrail")
	case "takeover":
		return "globe", i18n.L("浏览器人工接管（登录 / 验证码）", "Browser Human Takeover")
	default:
		return "user-check", i18n.L("人工审批检查点", "Human Approval Gate")
	}
}

func renderHumanApprovalModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	g := s.PendingHumanGate()
	if g == nil {
		return
	}
	icon, kindLbl := humanKindTitle(g.HumanKind)
	isTakeover := g.HumanKind == "takeover"
	isInputGate := g.HumanKind == "start_input" || g.HumanKind == "user_input"

	ui.Box(c).Absolute().Top(0).Left(0).Fill().Background(ui.Hex("#000000").Alpha(0.55)).Center().Children(func() {
		ui.Column(c).Width(560).MaxHeight(620).Radius(12).Background(p.BgElev).Border(1, p.AccentLine).
			Shadow(0, 14, 36, 0, p.Shadow2).Padding(16).Gap(12).Children(func() {
			// Header
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Box(c).Size(32, 32).Radius(8).Background(p.Orange.Alpha(0.16)).Border(1, p.Orange.Alpha(0.4)).Center().Shrink(0).Children(func() {
					widgets.Icon(c, icon, 16, p.Orange)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, fmt.Sprintf("%s · %s (%s)", kindLbl, g.Label, g.NodeID)).FontSize(13.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
					ui.Text(c, i18n.L("工作流已在此检查点安全挂起，等待您确认后继续执行", "Workflow paused at checkpoint waiting for your decision")).FontSize(11).TextColor(p.Tx3).SingleLine()
				})
			})

			ui.Scroll(c).Grow(1).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					if strings.TrimSpace(g.Detail) != "" {
						ui.Box(c).FillWidth().Padding(10).Radius(8).Background(p.BgCard).Border(1, p.Line).Children(func() {
							ui.Text(c, g.Detail).FontSize(12).TextColor(p.Tx).LineHeight(1.48)
						})
					}

					if g.PreviewVideo != "" || len(g.PreviewImages) > 0 {
						ui.Column(c).FillWidth().Padding(10).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
							ui.Text(c, i18n.L("待审阅媒资产物", "Artifacts to Review")).FontSize(11.5).FontWeight(600).TextColor(p.Tx2)
							ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
								if g.PreviewVideo != "" {
									if widgets.Btn(c, p, widgets.BtnPrimary, 26, "play", i18n.L("播放成片预览", "Play Video Preview"), "").Clicked() {
										s.PlayMediaFile(g.PreviewVideo)
									}
									if widgets.Btn(c, p, widgets.BtnDefault, 26, "folder-open", i18n.L("打开成片目录", "Open Video Folder"), "").Clicked() {
										s.RevealInFinder(filepath.Dir(g.PreviewVideo))
									}
								}
								previewRefs := g.PreviewRefs
								if len(previewRefs) == 0 && len(g.PreviewImages) > 0 {
									previewRefs = state.BuildWorkflowImageRefs(nil, g.PreviewImages)
								}
								for idx, ref := range previewRefs {
									if idx >= 8 {
										break
									}
									i := idx
									r := ref
									if widgets.Btn(c, p, widgets.BtnDefault, 24, "image", r.Label, "").Clicked() {
										s.OpenImagePreview(previewRefs, i)
									}
								}
							})
						})
					}

					if strings.TrimSpace(g.ContextText) != "" {
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Text(c, i18n.L("上游执行上下文摘要", "Upstream Context Summary")).FontSize(11).FontWeight(600).TextColor(p.Tx3)
							ui.Box(c).FillWidth().Padding(8).Radius(7).Background(p.BgSoft).Border(1, p.Line).Children(func() {
								ui.Text(c, g.ContextText).Font("monospace").FontSize(10.8).TextColor(p.Tx2)
							})
						})
					}

					// Feedback / revision notes input
					ui.Column(c).FillWidth().Gap(4).Children(func() {
						lbl := i18n.L("审批备注 / 返修修改意见（打回时将自动传回上游节点）", "Notes / Revision Feedback (carried back on rejection)")
						ph := i18n.L("例如：主角发色偏深请改浅棕色、镜头 3 节奏加快、或补充降价确认备注…", "e.g. Adjust lead hair tone, tighten shot 3 pacing, or add approval note…")
						if isInputGate {
							lbl = i18n.L("请输入内容（发送后工作流立即继续执行）", "Your Input (workflow resumes immediately upon submit)")
							ph = i18n.L("输入你的故事题材、需求说明或回复内容…", "Enter your story, brief, or reply…")
						} else if isTakeover {
							lbl = i18n.L("人工接管说明（可选）", "Takeover Note (Optional)")
							ph = i18n.L("完成登录或验证码后点击右下角继续…", "Complete login/CAPTCHA in browser then click Continue…")
						}
						ui.Text(c, lbl).FontSize(11.5).TextColor(p.Tx2)
						ui.TextArea(c, &g.FeedbackDraft).Height(66).FillWidth().Placeholder(ph).Label("审批意见")
					})
				})
			})

			// Decision action bar
			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				if g.ThreadID != "" {
					if widgets.Btn(c, p, widgets.BtnGhost, 28, "message-square", i18n.L("前往线程对话输入", "Reply in Thread"), "").Clicked() {
						s.ThreadID = g.ThreadID
						s.View = "thread"
						s.ComposerFocus = true
					}
					ui.Spacer(c)
				}
				if isInputGate {
					if widgets.Btn(c, p, widgets.BtnDanger, 28, "x", i18n.L("取消运行", "Cancel Run"), "").Clicked() {
						s.SubmitWorkflowGateReply(g.RunID, g.NodeID, "", false, false, true)
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "play", i18n.L("提交并继续", "Submit & Continue"), "").Clicked() {
						useDef := strings.TrimSpace(g.FeedbackDraft) == ""
						s.SubmitWorkflowGateReply(g.RunID, g.NodeID, g.FeedbackDraft, useDef, true, false)
					}
				} else {
					rejectLbl := i18n.L("带反馈打回返修", "Reject & Revise")
					approveLbl := i18n.L("批准并继续执行", "Approve & Continue")
					if isTakeover {
						rejectLbl = i18n.L("取消并终止", "Cancel")
						approveLbl = i18n.L("已完成登录/验证，继续", "Completed, Continue")
					}
					if widgets.Btn(c, p, widgets.BtnDanger, 28, "rotate-ccw", rejectLbl, "").Clicked() {
						if isTakeover {
							s.SubmitWorkflowGateReply(g.RunID, g.NodeID, g.FeedbackDraft, false, false, true)
						} else {
							s.ApproveWorkflowHuman(g.RunID, g.NodeID, false, g.FeedbackDraft)
						}
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "check", approveLbl, "").Clicked() {
						s.ApproveWorkflowHuman(g.RunID, g.NodeID, true, g.FeedbackDraft)
					}
				}
			})
		})
	})
}
