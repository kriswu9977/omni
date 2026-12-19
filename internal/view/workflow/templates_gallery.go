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

func templateCategoryLabel(cat string) string {
	switch cat {
	case "aigc":
		return i18n.L("AIGC 与短剧创作", "AIGC & Short Drama")
	case "ecommerce":
		return i18n.L("电商自运营", "E-Commerce Ops")
	case "dev":
		return i18n.L("研发与工程", "Engineering & DevOps")
	case "research":
		return i18n.L("研究与桌面自动化", "Research & Automation")
	default:
		return i18n.L("全部模板", "All Templates")
	}
}

func renderTemplateCard(c *ui.Context, p theme.Palette, s *state.AppState, tpl workflow.TemplateSpec) {
	accent := ui.Hex(tpl.Color)
	ui.Column(c).Grow(1).MinWidth(0).Padding(14).Radius(11).Background(p.BgCard).
		Border(1, p.Line).Gap(8).Children(func() {
		// Top header: icon tile + title + category tag
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Box(c).Size(34, 34).Radius(9).Background(accent.Alpha(0.15)).Border(1, accent.Alpha(0.35)).
				Center().Shrink(0).Children(func() {
				widgets.Icon(c, tpl.Icon, 17, accent)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, tpl.Name()).FontSize(13.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					widgets.Tag(c, p, templateCategoryLabel(tpl.Category), accent, accent.Alpha(0.35), accent.Alpha(0.10))
				})
				ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					ui.Text(c, fmt.Sprintf(i18n.L("%d 个节点", "%d nodes"), tpl.NodeCount)).FontSize(11).TextColor(p.Tx3).SingleLine()
					if tpl.HasParallel {
						widgets.Tag(c, p, i18n.L("并行子代理", "Parallel"), p.Cyan, p.Cyan.Alpha(0.3), p.Cyan.Alpha(0.1))
					}
					if tpl.HasLoop {
						widgets.Tag(c, p, i18n.L("质检循环", "QA Loop"), p.Orange, p.Orange.Alpha(0.3), p.Orange.Alpha(0.1))
					}
					if tpl.HasHuman {
						widgets.Tag(c, p, i18n.L("人工审批", "Human Gate"), p.Purple, p.Purple.Alpha(0.3), p.Purple.Alpha(0.1))
					}
				})
			})
		})

		// Description
		ui.Text(c, tpl.Desc()).FontSize(12).TextColor(p.Tx2).LineHeight(1.48)

		// Step preview flow pills
		ui.Row(c).FillWidth().Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
			steps := tpl.Steps()
			for idx, st := range steps {
				if idx > 0 {
					ui.Text(c, "→").FontSize(10.5).TextColor(p.Tx3).SingleLine()
				}
				ui.Box(c).Padding(2, 6).Radius(5).Background(p.BgSoft).Border(1, p.Line).Children(func() {
					ui.Text(c, st).FontSize(10.8).TextColor(p.Tx2).SingleLine()
				})
			}
		})

		ui.Spacer(c)

		// Action footer
		ui.Row(c).FillWidth().Padding(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", i18n.L("使用此模板", "Use Template"), "").Clicked() {
				created := s.CreateWorkflow(tpl.ID)
				fitWorkflowCanvas(s, created)
			}
		})
	})
}

func renderTemplateGallery(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 960, 700, i18n.L("预制工作流模板库", "Workflow Template Gallery"), func() {
		ui.Column(c).Fill().Background(p.Bg).Children(func() {
			// Header bar with category filters and search
			ui.Row(c).FillWidth().Padding(14, 18).Gap(10).Background(p.BgSide).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Icon(c, "sparkles", 16, p.Accent)
				ui.Text(c, i18n.L("预制工作流模板库", "Workflow Template Gallery")).FontSize(14).FontWeight(600).TextColor(p.Tx).SingleLine()
				ui.Spacer(c)
				ui.Box(c).Width(240).Children(func() {
					widgets.SearchBox(c, p, &s.WfGalleryQuery, i18n.L("搜索模板（如 短剧 / 电商 / 选品 / PR）", "Search templates (e.g. Drama / E-Com / PR)"), 28)
				})
				if widgets.IconBtn(c, p, "x", i18n.L("关闭模板库", "Close Gallery"), 26, p.Tx3, false).Clicked() {
					s.WfGalleryOpen = false
				}
			})

			// Category pill bar
			ui.Row(c).FillWidth().Padding(10, 18).Gap(6).Background(p.Bg).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				cats := []struct {
					id, icon, label string
				}{
					{"", "layout-grid", i18n.L("全部模板", "All")},
					{"aigc", "clapperboard", i18n.L("AIGC 与短剧", "AIGC & Drama")},
					{"ecommerce", "shopping-bag", i18n.L("电商自运营", "E-Commerce")},
					{"dev", "code-xml", i18n.L("研发与工程", "Engineering")},
					{"research", "monitor", i18n.L("研究与桌面自动化", "Research & Desktop")},
				}
				for _, cat := range cats {
					ct := cat
					active := s.WfGalleryCat == ct.id
					b := ui.ButtonBase(c).Height(26).Padding(0, 10).Radius(7).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(ct.label)
					fg := p.Tx2
					if active {
						b.Background(p.AccentSoft).Border(1, p.AccentLine)
						fg = p.Accent
					} else if b.Hovered() {
						b.Background(p.BgHover)
						fg = p.Tx
					} else {
						b.Border(1, p.Line)
					}
					b.Children(func() {
						widgets.Icon(c, ct.icon, 13, fg)
						ui.Text(c, ct.label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
					})
					if b.Clicked() {
						s.WfGalleryCat = ct.id
					}
				}
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "plus", i18n.L("新建空白工作流", "Blank Workflow"), "").Clicked() {
					s.CreateWorkflow("blank")
				}
			})

			// Filtered template cards grid
			q := strings.ToLower(strings.TrimSpace(s.WfGalleryQuery))
			var filtered []workflow.TemplateSpec
			for _, tpl := range workflow.PresetTemplates() {
				if s.WfGalleryCat != "" && tpl.Category != s.WfGalleryCat {
					continue
				}
				if q != "" {
					hay := strings.ToLower(tpl.ID + " " + tpl.NameZH + " " + tpl.NameEN + " " + tpl.DescZH + " " + tpl.DescEN + " " + strings.Join(tpl.StepsZH, " "))
					if !strings.Contains(hay, q) {
						continue
					}
				}
				filtered = append(filtered, tpl)
			}

			ui.Scroll(c).Grow(1).FillWidth().Padding(16, 18).Children(func() {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					if len(filtered) == 0 {
						ui.Column(c).FillWidth().Padding(40, 20).Center().Gap(8).Children(func() {
							widgets.Icon(c, "search", 24, p.Tx3)
							ui.Text(c, i18n.L("没有找到匹配的工作流模板", "No matching workflow templates")).FontSize(13).TextColor(p.Tx2)
						})
						return
					}
					for i := 0; i < len(filtered); i += 2 {
						ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Stretch).Children(func() {
							for j := i; j < i+2 && j < len(filtered); j++ {
								renderTemplateCard(c, p, s, filtered[j])
							}
							if i+1 == len(filtered) {
								ui.Box(c).Grow(1)
							}
						})
					}
				})
			})
		})
	})
	if closed {
		s.WfGalleryOpen = false
	}
}
