package thread

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workflow"
)

func wfGateMeta(kind string) (icon string, title string, badge string) {
	switch kind {
	case "start_input":
		return "message-square-plus", i18n.L("等待输入启动内容", "Waiting for Start Input"), i18n.L("等待输入", "Input Required")
	case "user_input":
		return "message-square-text", i18n.L("等待用户输入", "Waiting for Your Reply"), i18n.L("等待输入", "Input Required")
	case "cast_select":
		return "palette", i18n.L("角色定妆与人设锁定", "Cast & Character Lock"), i18n.L("待确认", "Review")
	case "video_review":
		return "clapperboard", i18n.L("导演成片审片确认", "Director Video Review"), i18n.L("待审片", "Review")
	case "price_confirm":
		return "shield-check", i18n.L("价格 / 预算风控审批", "Price & Budget Guardrail"), i18n.L("待审批", "Approval")
	case "takeover":
		return "globe", i18n.L("浏览器人工接管（登录 / 验证码）", "Browser Human Takeover"), i18n.L("待接管", "Takeover")
	default:
		return "user-check", i18n.L("人工确认检查点", "Human Checkpoint"), i18n.L("待审批", "Approval")
	}
}

func wfGateComposerPlaceholder(g *state.WfPendingHumanGate) string {
	if g == nil {
		return ""
	}
	switch g.HumanKind {
	case "start_input":
		for _, f := range g.Fields {
			if f.Name == g.PrimaryField {
				hint := strings.TrimSpace(f.Description)
				if hint == "" {
					hint = f.Name
				}
				return fmt.Sprintf(i18n.L("输入「%s」，按 Enter 发送并继续执行工作流…", "Enter %s and press Enter to continue workflow…"), hint)
			}
		}
		return fmt.Sprintf(i18n.L("输入「%s」的内容，按 Enter 发送并继续执行…", "Enter input for %s and press Enter to continue…"), g.Label)
	case "user_input":
		return fmt.Sprintf(i18n.L("回复「%s」，按 Enter 发送后继续执行下游节点…", "Reply to %s and press Enter to resume workflow…"), g.Label)
	case "takeover":
		return i18n.L("完成浏览器操作后点击上方继续，或在此输入备注按 Enter 继续…", "Click Continue above after completing browser action, or reply here…")
	default:
		if g.HasRevisionLoop {
			return i18n.L("直接输入修改意见按 Enter 打回返修，或回复「同意/通过」继续…", "Type revision feedback to loop back, or reply 'approve' to continue…")
		}
		return i18n.L("输入确认备注按 Enter 继续，或点击上方「批准 / 打回」按钮…", "Enter confirmation notes or click Approve / Reject above…")
	}
}

func wfGateHasAnyDefault(fields []workflow.VarField) bool {
	for _, f := range fields {
		if strings.TrimSpace(f.Default) != "" {
			return true
		}
	}
	return false
}

// renderWorkflowPendingGateCard renders a Claude-style interactive pause card directly inside the
// thread message stream whenever a running workflow node is waiting for user input or confirmation.
func renderWorkflowPendingGateCard(c *ui.Context, p theme.Palette, s *state.AppState, th *state.Thread, g *state.WfPendingHumanGate) {
	if g == nil {
		return
	}
	icon, kindTitle, badge := wfGateMeta(g.HumanKind)
	isStart := g.HumanKind == "start_input"
	isUserInput := g.HumanKind == "user_input"
	isTakeover := g.HumanKind == "takeover"

	c.Key("wf-gate-card-" + g.RunID + "-" + g.NodeID)
	ui.Column(c).FillWidth().Padding(14).Radius(12).
		Background(p.Orange.Alpha(0.06)).Border(1, p.Orange.Alpha(0.45)).Gap(10).Children(func() {
		// Header
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Box(c).Size(30, 30).Radius(8).Background(p.Orange.Alpha(0.16)).Border(1, p.Orange.Alpha(0.38)).Center().Shrink(0).Children(func() {
				widgets.Icon(c, icon, 15, p.Orange)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, fmt.Sprintf("%s · %s", kindTitle, g.Label)).FontSize(13.2).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					widgets.Chip(c, p, "clock", badge, p.Orange, p.Orange.Alpha(0.15))
				})
				sub := i18n.L("工作流已在此暂停，等待你输入后继续执行后续节点", "Workflow paused here waiting for your input to continue")
				if !isStart && !isUserInput {
					sub = i18n.L("工作流已在此检查点暂停，确认或回复反馈后继续执行", "Workflow paused at checkpoint waiting for your decision")
				}
				ui.Text(c, sub).FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
			})
		})

		// Detail / prompt instructions
		if strings.TrimSpace(g.Detail) != "" {
			ui.Box(c).FillWidth().Padding(9, 11).Radius(8).Background(p.BgElev).Border(1, p.Line).Children(func() {
				ui.Text(c, g.Detail).FontSize(12.2).TextColor(p.Tx).LineHeight(1.5)
			})
		}

		// Primary input guidance + optional auxiliary schema fields (e.g. series_id, episode_no, style)
		if (isStart || isUserInput) && len(g.Fields) > 0 {
			if g.DraftInputs == nil {
				g.DraftInputs = map[string]string{}
			}
			var primaryField *workflow.VarField
			var extraFields []workflow.VarField
			for i := range g.Fields {
				f := g.Fields[i]
				if f.Name == g.PrimaryField {
					cp := f
					primaryField = &cp
				} else {
					extraFields = append(extraFields, f)
				}
			}
			if primaryField != nil {
				ui.Column(c).FillWidth().Padding(8, 10).Radius(8).Background(p.BgSoft).Border(1, p.Line).Gap(3).Children(func() {
					lbl := primaryField.Name
					if primaryField.Description != "" {
						lbl = primaryField.Description + " (" + primaryField.Name + ")"
					}
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						widgets.Icon(c, "arrow-down", 12, p.Orange)
						ui.Text(c, i18n.L("主输入：", "Primary input: ")+lbl).FontSize(11.8).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
					})
					guide := i18n.L("请直接在底部对话框输入你的内容并按 Enter 发送", "Type your input directly in the bottom composer and press Enter")
					if strings.TrimSpace(primaryField.Default) != "" {
						guide += fmt.Sprintf(i18n.L("（默认示例：%s）", " (default: %s)"), primaryField.Default)
					}
					ui.Text(c, guide).FontSize(11).TextColor(p.Tx2).LineHeight(1.42)
				})
			}
			if len(extraFields) > 0 {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, i18n.L("可选附加参数（可直接保留默认，或修改后再从底部发送）", "Optional parameters (keep defaults or tweak before sending)")).
						FontSize(10.8).FontWeight(500).TextColor(p.Tx3)
					for _, ef := range extraFields {
						field := ef
						cur := g.DraftInputs[field.Name]
						c.Key("wf-gate-extra-" + g.RunID + "-" + field.Name)
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							lbl := field.Name
							if field.Description != "" {
								lbl = field.Description
							}
							ui.Text(c, lbl).FontSize(11.2).TextColor(p.Tx2).Width(160).SingleLine().Ellipsis("…").Shrink(0)
							ui.TextInput(c, &cur).Grow(1).Placeholder(field.Default).Label("参数 " + field.Name)
							g.DraftInputs[field.Name] = cur
						})
					}
				})
			}
		}

		// Media previews (cast sheets / scene concepts / rendered MP4) for human review gates
		previewRefs := g.PreviewRefs
		if len(previewRefs) == 0 && len(g.PreviewImages) > 0 {
			previewRefs = state.BuildWorkflowImageRefs(nil, g.PreviewImages)
		}
		if g.PreviewVideo != "" || len(previewRefs) > 0 {
			ui.Column(c).FillWidth().Padding(10).Radius(8).Background(p.BgElev).Border(1, p.Line).Gap(8).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, i18n.L("待审阅媒资产物", "Artifacts to Review")).FontSize(11.5).FontWeight(600).TextColor(p.Tx2).Grow(1)
					if len(previewRefs) > 0 {
						ui.Text(c, fmt.Sprintf(i18n.L("共 %d 张 · 点击图片可放大预览", "%d images · click to preview"), len(previewRefs))).FontSize(10.5).TextColor(p.Tx3).SingleLine()
					}
				})
				if g.PreviewVideo != "" {
					ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
						if widgets.Btn(c, p, widgets.BtnPrimary, 26, "play", i18n.L("播放成片预览", "Play Video"), "").Clicked() {
							s.PlayMediaFile(g.PreviewVideo)
						}
						if widgets.Btn(c, p, widgets.BtnDefault, 26, "folder-open", i18n.L("打开目录", "Open Folder"), "").Clicked() {
							s.RevealInFinder(filepath.Dir(g.PreviewVideo))
						}
					})
				}
				if len(previewRefs) > 0 {
					folder := filepath.Dir(previewRefs[0].ImagePath)
					renderInlineMediaGallery(c, p, s, "gate-"+g.RunID+"-"+g.NodeID, previewRefs, folder, 8)
				}
			})
		}

		// Upstream context snippet (approval / mid-flow gates)
		if strings.TrimSpace(g.ContextText) != "" {
			preview := g.ContextText
			if r := []rune(preview); len(r) > 420 {
				preview = string(r[:420]) + "…"
			}
			ui.Box(c).FillWidth().Padding(8, 10).Radius(7).Background(p.BgSoft).Border(1, p.Line).Children(func() {
				ui.Text(c, preview).Font("monospace").FontSize(10.8).TextColor(p.Tx2).LineHeight(1.45)
			})
		}

		// Quick action buttons
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			switch {
			case isStart:
				if wfGateHasAnyDefault(g.Fields) {
					if widgets.Btn(c, p, widgets.BtnDefault, 27, "play", i18n.L("使用默认值继续", "Use Defaults & Run"), "").Clicked() {
						s.SubmitWorkflowGateReply(g.RunID, g.NodeID, "", true, true, false)
						c.Invalidate()
					}
				} else {
					if widgets.Btn(c, p, widgets.BtnDefault, 27, "play", i18n.L("跳过输入直接执行", "Skip & Run"), "").Clicked() {
						s.SubmitWorkflowGateReply(g.RunID, g.NodeID, "", true, true, false)
						c.Invalidate()
					}
				}
				if widgets.Btn(c, p, widgets.BtnGhost, 27, "x", i18n.L("取消运行", "Cancel Run"), "").Clicked() {
					s.SubmitWorkflowGateReply(g.RunID, g.NodeID, "", false, false, true)
					c.Invalidate()
				}
				ui.Spacer(c)
				ui.Text(c, i18n.L("或在下方对话框直接输入发送 ↵", "Or reply in composer below ↵")).FontSize(11).TextColor(p.Tx3).SingleLine()

			case isUserInput:
				if widgets.Btn(c, p, widgets.BtnDefault, 27, "play", i18n.L("跳过并继续", "Skip & Continue"), "").Clicked() {
					s.SubmitWorkflowGateReply(g.RunID, g.NodeID, "", true, true, false)
					c.Invalidate()
				}
				if widgets.Btn(c, p, widgets.BtnGhost, 27, "x", i18n.L("取消运行", "Cancel Run"), "").Clicked() {
					s.SubmitWorkflowGateReply(g.RunID, g.NodeID, "", false, false, true)
					c.Invalidate()
				}
				ui.Spacer(c)
				ui.Text(c, i18n.L("直接在下方对话框回复内容 ↵", "Reply directly in composer below ↵")).FontSize(11).TextColor(p.Tx3).SingleLine()

			default:
				approveLbl := i18n.L("批准并继续", "Approve & Continue")
				rejectLbl := i18n.L("打回返修", "Reject & Revise")
				if isTakeover {
					approveLbl = i18n.L("已完成登录/验证，继续", "Completed, Continue")
					rejectLbl = i18n.L("取消并终止", "Cancel")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 27, "check", approveLbl, "").Clicked() {
					note := strings.TrimSpace(s.DraftText)
					s.DraftText = ""
					s.SubmitWorkflowGateReply(g.RunID, g.NodeID, note, false, true, false)
					c.Invalidate()
				}
				if widgets.Btn(c, p, widgets.BtnDanger, 27, "rotate-ccw", rejectLbl, "").Clicked() {
					note := strings.TrimSpace(s.DraftText)
					s.DraftText = ""
					if isTakeover {
						s.SubmitWorkflowGateReply(g.RunID, g.NodeID, note, false, false, true)
					} else {
						if note != "" {
							th.Messages = append(th.Messages, state.ThreadMessage{
								ID:   fmt.Sprintf("m_fb_%d", g.StartedAt.UnixNano()),
								Role: "user",
								Text: note,
							})
							th.ScrollToBottomSeq++
						}
						s.SubmitWorkflowGateReply(g.RunID, g.NodeID, note, false, false, false)
					}
					c.Invalidate()
				}
				if !isTakeover {
					if widgets.Btn(c, p, widgets.BtnGhost, 27, "x", i18n.L("取消运行", "Cancel Run"), "").Clicked() {
						s.SubmitWorkflowGateReply(g.RunID, g.NodeID, "", false, false, true)
						c.Invalidate()
					}
				}
			}
		})
	})
}

// renderInlineMediaGallery renders generated workflow images (character turnaround sheets, scene concepts,
// shot keyframes, product photos) directly inside the chat stream. When len(refs) <= maxInline (typically 8),
// all images render inline as clickable portrait/square cards; when there are more, the first 6 render inline
// followed by a "+N more" card opening Omni's native lightbox gallery.
func renderInlineMediaGallery(c *ui.Context, p theme.Palette, s *state.AppState, keyPrefix string, refs []agent.ContextRef, folderPath string, maxInline int) {
	if len(refs) == 0 {
		return
	}
	if maxInline <= 0 {
		maxInline = 8
	}
	shownCount := len(refs)
	overflow := 0
	if len(refs) > maxInline {
		shownCount = max(1, maxInline-2)
		overflow = len(refs) - shownCount
	}

	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(8).Wrap().AlignItems(ui.Start).Children(func() {
			for i := 0; i < shownCount; i++ {
				ref := refs[i]
				idx := i
				thumbW, thumbH := float32(84), float32(126) // crisp 9:16 portrait proportion for cast sheets
				if ref.Width > 0 && ref.Height > 0 && ref.Width >= ref.Height {
					thumbW, thumbH = 96, 96
				}
				c.Key(fmt.Sprintf("wf-img-%s-%d", keyPrefix, idx))
				ui.Column(c).Width(thumbW).Gap(4).Shrink(0).Children(func() {
					card := ui.Box(c).Size(thumbW, thumbH).Radius(9).Background(p.BgCard).Border(1, p.Line2).Clip()
					if card.Hovered() {
						card.Border(1, p.Accent.Alpha(0.8))
					}
					card.Children(func() {
						btn := ui.ButtonBase(c).Size(thumbW, thumbH).Center().Cursor(ui.CursorPointer).
							Label(fmt.Sprintf(i18n.L("放大预览 %s", "Preview %s"), ref.Label))
						btn.Children(func() {
							if bmp := cachedAttachmentBitmap(ref.ImagePath); bmp != nil {
								ui.Image(c, bmp).Size(thumbW, thumbH).Fit(ui.Cover)
							} else {
								ui.Column(c).Center().Gap(4).Children(func() {
									widgets.Icon(c, "image", 20, p.Tx3)
									ui.Text(c, ref.Label).FontSize(9.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").MaxWidth(thumbW - 8)
								})
							}
						})
						widgets.AttachTooltip(c, p, btn, ref.Label+i18n.L(" · 点击放大预览", " · Click to preview"))
						if btn.Clicked() {
							s.OpenImagePreview(refs, idx)
						}
					})
					lbl := strings.TrimSpace(ref.Label)
					if lbl == "" {
						lbl = filepath.Base(ref.ImagePath)
					}
					ui.Text(c, lbl).FontSize(10.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").MaxWidth(thumbW)
				})
			}

			if overflow > 0 {
				moreBtn := ui.ButtonBase(c).Size(84, 126).Radius(9).Background(p.BgSoft).Border(1, p.Line2).
					Center().Shrink(0).Cursor(ui.CursorPointer).Label(fmt.Sprintf(i18n.L("查看剩余 %d 张图片", "View %d more images"), overflow))
				if moreBtn.Hovered() {
					moreBtn.Background(p.BgHover).Border(1, p.Accent.Alpha(0.65))
				}
				moreBtn.Children(func() {
					ui.Column(c).Center().Gap(4).Children(func() {
						ui.Text(c, fmt.Sprintf("+%d", overflow)).FontSize(16).FontWeight(700).TextColor(p.Accent)
						ui.Text(c, i18n.L("预览全部", "View All")).FontSize(10.5).TextColor(p.Tx2)
					})
				})
				if moreBtn.Clicked() {
					s.OpenImagePreview(refs, shownCount)
				}
			}
		})

		if folderPath != "" {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				if widgets.Btn(c, p, widgets.BtnGhost, 22, "folder-open", i18n.L("在 Finder 中打开图片目录", "Reveal Images Folder"), "").Clicked() {
					s.RevealInFinder(folderPath)
				}
				ui.Text(c, fmt.Sprintf(i18n.L("共 %d 张 · 点击缩略图可放大浏览", "%d images · click any thumbnail to preview"), len(refs))).
					FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
			})
		}
	})
}
