package tools

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

type editorMDThemeKey struct {
	bg, tx, accent ui.Color
}

var (
	editorMDThemeMu    sync.RWMutex
	editorMDThemeCache = map[editorMDThemeKey]*markdown.Theme{}
)

func cachedEditorMarkdownTheme(p theme.Palette) *markdown.Theme {
	key := editorMDThemeKey{bg: p.BgCode, tx: p.Tx, accent: p.Accent}
	editorMDThemeMu.RLock()
	if cached := editorMDThemeCache[key]; cached != nil {
		editorMDThemeMu.RUnlock()
		return cached
	}
	editorMDThemeMu.RUnlock()

	editorMDThemeMu.Lock()
	defer editorMDThemeMu.Unlock()
	if cached := editorMDThemeCache[key]; cached != nil {
		return cached
	}
	mt := &markdown.Theme{
		FontSize:            14,
		CodeFont:            "monospace",
		LineHeight:          1.70,
		CodeLineHeight:      1.48,
		Text:                p.Tx,
		Muted:               p.Tx3,
		Link:                p.Accent,
		Strong:              p.Tx,
		StrongWeight:        650,
		Code:                p.Accent,
		CodeBackground:      p.BgElev,
		CodeSize:            0.88,
		BlockSpacing:        0.85,
		ItemSpacing:         0.32,
		ListIndent:          1.55,
		QuoteBar:            p.Accent.Alpha(0.55),
		QuoteText:           p.Tx2,
		QuoteBarWidth:       2.5,
		Rule:                p.Line2,
		CodeBlockBackground: p.BgPanel,
		CodeBlockBorder:     p.Line2,
		CodeBlockRadius:     8,
		CodeBlockPadding:    0.85,
		CodeColors:          p.EditorTheme(),
		TableBorder:         p.Line2,
		TableHeader:         p.BgElev,
		TableStripe:         p.BgSoft.Alpha(0.55),
		TableCellPadding:    [2]float32{0.65, 0.42},
		TableMaxColumn:      28,
		Mark:                p.Yellow.Alpha(0.28),
		Checkbox:            p.Accent,
	}
	mt.Headings = [6]markdown.HeadingStyle{
		{Size: 1.48, Weight: 700, Color: p.Tx, Top: 1.15, Bottom: 0.48, Rule: true},
		{Size: 1.24, Weight: 650, Color: p.Tx, Top: 1.05, Bottom: 0.42, Rule: true},
		{Size: 1.10, Weight: 600, Color: p.Tx, Top: 0.92, Bottom: 0.34},
		{Size: 1.02, Weight: 600, Color: p.Tx, Top: 0.80, Bottom: 0.28},
		{Size: 0.96, Weight: 600, Color: p.Tx2, Top: 0.70, Bottom: 0.24},
		{Size: 0.90, Weight: 600, Color: p.Tx3, Top: 0.64, Bottom: 0.20},
	}
	editorMDThemeCache[key] = mt
	return mt
}

// renderMarkdownControls renders the Preview / Source / Split segmented switch and Outline toggle
// right inside the Editor breadcrumb bar whenever a Markdown file is active.
func renderMarkdownControls(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	mode := s.EffectiveMDViewMode()
	iconOnly := comp.IDEW > 0 && comp.IDEW < 470
	items := []widgets.SegItem{
		{ID: "preview", Icon: "eye", Label: i18n.L("预览", "Preview")},
		{ID: "source", Icon: "code-xml", Label: i18n.L("源码", "Source")},
		{ID: "split", Icon: "columns-2", Label: i18n.L("分屏", "Split")},
	}
	next := widgets.Segmented(c, p, mode, 19, items, iconOnly)
	if next != mode {
		s.MDViewMode = next
	}
	if widgets.IconBtn(c, p, "list-tree", i18n.L("显示/隐藏大纲", "Toggle Outline"), 20, p.Tx2, s.MDOutlineOpen).Clicked() {
		s.MDOutlineOpen = !s.MDOutlineOpen
	}
}

// renderMarkdownBody composes the Markdown Preview / Source / Split content area alongside the
// optional collapsible right-hand Outline sidebar.
func renderMarkdownBody(
	c *ui.Context,
	p theme.Palette,
	s *state.AppState,
	comp dock.Computed,
	projID, activeFile string,
	ed *editor.State,
	renderSource func(),
) {
	mode := s.EffectiveMDViewMode()
	srcText := ""
	var headings []state.MDHeading
	if ed != nil && ed.Buffer != nil {
		srcText = ed.Buffer.String()
		headings = s.MarkdownOutline(projID, activeFile, ed.Buffer)
	}

	renderPreview := func() {
		ui.Box(c).Fill().Background(p.BgCode).Clip().Children(func() {
			c.Key("md-preview-scroll-" + projID + ":" + activeFile)
			ui.Scroll(c).Fill().Padding(18, 22, 28, 22).Children(func() {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Column(c).FillWidth().MaxWidth(760).Children(func() {
						headingOrd := 0
						opts := &markdown.Options{
							Theme: cachedEditorMarkdownTheme(p),
							OnLink: func(rawURL string) {
								u := strings.TrimSpace(rawURL)
								if u == "" {
									return
								}
								if strings.HasPrefix(u, "#") {
									slug := strings.ToLower(strings.TrimPrefix(u, "#"))
									for _, h := range headings {
										if strings.EqualFold(markdown.Slug(h.Title), slug) || strings.EqualFold(h.Title, slug) {
											s.MDActiveHeading = h.Ordinal
											s.MDScrollTargetOrdinal = h.Ordinal
											if ed != nil && ed.Buffer != nil && h.Line > 0 {
												ed.GoTo(editor.Pos{Line: h.Line - 1, Col: 0})
												ed.ScrollTo(h.Line - 1)
											}
											return
										}
									}
									return
								}
								if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
									s.Toast("info", u)
									return
								}
								// Resolve relative to current Markdown file's directory when possible.
								target := strings.TrimPrefix(u, "file://")
								if !filepath.IsAbs(target) && !strings.HasPrefix(target, "/") {
									if dir := filepath.Dir(activeFile); dir != "" && dir != "." {
										target = filepath.ToSlash(filepath.Join(dir, target))
									}
								}
								s.OpenArtifactFile(target, 1)
							},
							CodeBlock: func(c *ui.Context, b *markdown.CodeBlockView) {
								renderEditorMarkdownCodeBlock(c, p, b)
							},
							Block: func(c *ui.Context, d *parser.Document, idx int) bool {
								if d.Block(idx).Kind == parser.Heading {
									curOrd := headingOrd
									headingOrd++
									if s.MDScrollTargetOrdinal == curOrd {
										ui.Box(c).Height(0).ScrollIntoView()
										s.MDScrollTargetOrdinal = -1
									}
								}
								return false
							},
						}
						if strings.TrimSpace(srcText) == "" {
							ui.Text(c, i18n.L("空白 Markdown 文档 · 切换到「源码」或「分屏」开始编写", "Empty Markdown document · switch to Source or Split to write")).
								FontSize(13).TextColor(p.Tx3)
						} else {
							c.Key("md-doc-" + projID + ":" + activeFile)
							markdown.View(c, srcText, opts)
						}
					})
				})
			})
		})
	}

	ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Clip().Children(func() {
		// Main content (Preview | Source | Split)
		ui.Box(c).Grow(1).FillHeight().MinWidth(0).Clip().Children(func() {
			switch mode {
			case "source":
				ui.Column(c).Fill().Children(renderSource)
			case "split":
				if s.MDSplitW <= 0 {
					s.MDSplitW = 50
				}
				c.Key("md-split-" + projID + ":" + activeFile)
				sp := ui.SplitPercent(c, &s.MDSplitW, func() {
					ui.Column(c).Fill().Children(renderSource)
				}, renderPreview).Fill()
				if sp.Changed() {
					if s.MDSplitW < 25 {
						s.MDSplitW = 25
					}
					if s.MDSplitW > 75 {
						s.MDSplitW = 75
					}
				}
			default: // "preview"
				renderPreview()
			}
		})

		// Collapsible Right Outline Panel
		if s.MDOutlineOpen {
			outlineW := float32(196)
			if comp.IDEW > 0 && comp.IDEW < 520 {
				outlineW = 160
			}
			c.Key("md-outline-pane")
			ui.Column(c).Width(outlineW).FillHeight().Background(p.BgSide).
				BorderWidth(0, 0, 0, 1).BorderColor(p.Line).Shrink(0).Clip().Children(func() {
				// Outline Header
				ui.Row(c).Height(28).FillWidth().Padding(0, 6, 0, 10).Gap(5).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					widgets.Icon(c, "list-tree", 13, p.Tx2)
					ui.Text(c, i18n.L("大纲", "Outline")).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine()
					if len(headings) > 0 {
						ui.Text(c, fmt.Sprintf("%d", len(headings))).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine()
					}
					ui.Spacer(c)
					if widgets.IconBtn(c, p, "x", i18n.L("收起大纲", "Hide Outline"), 18, p.Tx3, false).Clicked() {
						s.MDOutlineOpen = false
					}
				})

				if len(headings) == 0 {
					ui.Column(c).Grow(1).FillWidth().Center().Padding(16).Gap(6).Children(func() {
						widgets.Icon(c, "hash", 18, p.Tx3)
						ui.Text(c, i18n.L("暂无标题大纲", "No headings yet")).FontSize(11.5).TextColor(p.Tx3)
					})
					return
				}

				ui.Scroll(c).Grow(1).FillWidth().Padding(6, 4, 14, 4).Children(func() {
					ui.Column(c).FillWidth().Gap(1).Children(func() {
						for _, h := range headings {
							hd := h
							c.Key(fmt.Sprintf("md-h-%d-%d", hd.Ordinal, hd.Line))
							indent := float32(8 + max(0, hd.Level-1)*10)
							active := s.MDActiveHeading == hd.Ordinal
							row := ui.ButtonBase(c).FillWidth().Padding(4, 8, 4, indent).Radius(6).
								Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).
								Label(fmt.Sprintf("大纲 %s", hd.Title))
							fg := p.Tx2
							fw := 400
							if hd.Level <= 2 {
								fw = 600
								fg = p.Tx
							} else if hd.Level >= 4 {
								fg = p.Tx3
							}
							if active {
								row.Background(p.AccentSoft)
								fg = p.Accent
							} else if row.Hovered() {
								row.Background(p.BgHover)
								fg = p.Tx
							}
							row.Children(func() {
								ui.Text(c, hd.Title).FontSize(11.8).FontWeight(fw).TextColor(fg).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
								if row.Hovered() || active {
									ui.Text(c, fmt.Sprintf("L%d", hd.Line)).Font("monospace").FontSize(9.5).TextColor(p.Tx3).SingleLine().Shrink(0)
								}
							})
							if row.Clicked() {
								s.MDActiveHeading = hd.Ordinal
								s.MDScrollTargetOrdinal = hd.Ordinal
								if ws := s.ActiveWorkspace(); ws != nil && ws.IDE != nil && hd.Line > 0 {
									ws.IDE.CursorLine = hd.Line
									ws.IDE.CursorCol = 1
								}
								if ed != nil && ed.Buffer != nil && hd.Line > 0 {
									ed.GoTo(editor.Pos{Line: hd.Line - 1, Col: 0})
									ed.ScrollTo(hd.Line - 1)
								}
							}
						}
					})
				})
			})
		}
	})
}

func renderEditorMarkdownCodeBlock(c *ui.Context, p theme.Palette, b *markdown.CodeBlockView) {
	lang := strings.TrimSpace(b.Language)
	if lang == "" {
		lang = "text"
	}
	ui.Column(c).FillWidth().Radius(8).Background(p.BgPanel).Border(1, p.Line2).Clip().Children(func() {
		ui.Row(c).Height(28).FillWidth().Padding(0, 8, 0, 10).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			widgets.Icon(c, "code-xml", 12, p.Tx3)
			ui.Text(c, lang).Font("monospace").FontSize(11).FontWeight(600).TextColor(p.Tx2).SingleLine()
			ui.Spacer(c)
			b.CopyButton(c)
		})
		b.Body(c)
	})
}
