package tools

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/nav"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// FindView renders Tool Window 8 in IntelliJ IDEA Find Usages style:
// Multi-tab pinned usages, Scope filter (All | Production/No-Tests | Unit Tests),
// Directory Tree & Usage Purpose grouping, draggable ±6-line real Code Preview (PRD 4.15).
func FindView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	if s.FindScope == "" {
		s.FindScope = nav.ScopeAll
	}
	if s.FindCollapsedGrps == nil {
		s.FindCollapsedGrps = map[string]bool{}
	}
	if s.FindPreviewPct <= 0 {
		s.FindPreviewPct = 56
	}

	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		var curTab *state.FindTab
		if s.FindActiveTab >= 0 && s.FindActiveTab < len(s.FindTabs) {
			curTab = &s.FindTabs[s.FindActiveTab]
		}
		ToolHeader(c, p, s, comp, dock.ToolFind, "search-code", i18n.L("查找", "Find"), "", func() {
			// Multi-tab pinned usage searches (snapshot slice so closing a tab never mutates during loop)
			tabs := append([]state.FindTab(nil), s.FindTabs...)
			closeIdx := -1
			for i, t := range tabs {
				idx := i
				tab := t
				on := idx == s.FindActiveTab
				bg := ui.Transparent
				fg := p.Tx2
				if on {
					bg = p.BgActive
					fg = p.Tx
				}
				ui.Row(c).Height(24).Padding(0, 4, 0, 7).Radius(6).Background(bg).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
					b := ui.ButtonBase(c).Height(22).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(tab.Symbol)
					b.Children(func() {
						ui.Text(c, fmt.Sprintf("%s (%d)", tab.Symbol, len(tab.Usages))).FontSize(11.5).FontWeight(func() int {
							if on {
								return 600
							}
							return 400
						}()).TextColor(fg).SingleLine()
					})
					if b.Clicked() {
						s.FindActiveTab = idx
						s.NavPopupSymbol = tab.Symbol
					}
					if widgets.IconBtn(c, p, "x", i18n.L("关闭查找标签", "Close Tab"), 16, p.Tx3, false).Clicked() {
						closeIdx = idx
					}
				})
			}
			if closeIdx >= 0 {
				s.CloseFindTab(closeIdx)
				curTab = nil
				if s.FindActiveTab >= 0 && s.FindActiveTab < len(s.FindTabs) {
					curTab = &s.FindTabs[s.FindActiveTab]
				}
			}

			if curTab != nil {
				if widgets.IconBtn(c, p, "picture-in-picture-2", i18n.L("转为跟随弹窗", "Open as Follow Popup"), 24, p.Tx2, false).Clicked() {
					s.NavPopupSymbol = curTab.Symbol
					s.UsagePopupSearch = curTab.Symbol
					s.UsagePopupX = s.PointerX
					s.UsagePopupY = s.PointerY
					s.UsagePopupAnchored = s.PointerValid
					s.Modal = state.ModalShowUsages
				}
				if widgets.IconBtn(c, p, "sparkles", i18n.L("让 Agent 评估影响", "Ask Agent to Assess Impact"), 24, p.Accent, false).Clicked() {
					s.AddContext(agent.ContextRef{Kind: "file", Label: "用法分析 · " + curTab.Symbol})
					s.DraftText = "请根据查找结果评估修改 " + curTab.Symbol + " 签名对所有调用方与测试的影响"
					s.Layout.AgentCollapsed = false
					s.View = "thread"
				}
			}
		})

		if curTab == nil {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
				widgets.Icon(c, "search-code", 28, p.Tx3)
				ui.Text(c, i18n.L("查找符号用法 (Find Usages)", "Find Symbol Usages")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("在编辑器中右键或按 ⌥⌘F7 弹出跟随视图，按 ⌥F7 或点击下方搜索固定到此面板",
					"Press ⌥⌘F7 for cursor-following Show Usages popup, or ⌥F7 / search below to pin here")).FontSize(12).TextColor(p.Tx3)
				ui.Row(c).Width(340).Gap(6).AlignItems(ui.Center).Children(func() {
					in := ui.TextInput(c, &s.UsagePopupSearch).Placeholder(i18n.L("输入函数、类型或变量名…", "Enter symbol name…")).Font("monospace").Grow(1).Label("查找符号")
					run := func() {
						if strings.TrimSpace(s.UsagePopupSearch) != "" {
							s.FindUsagesForSymbol(s.UsagePopupSearch, true)
						}
					}
					if in.Submitted() {
						run()
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "search", i18n.L("查找", "Find"), "").Clicked() {
						run()
					}
				})
			})
			return
		}

		// Filter usages using unified Scope (All | Prod/No-Tests | Tests) + Comments toggle
		visible := nav.FilterUsages(curTab.Usages, s.FindScope, s.FindShowComments)
		if curTab.SelIdx >= len(visible) {
			curTab.SelIdx = 0
		}

		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left 36px Vertical IDEA Find Toolbar
			ui.Column(c).Width(36).FillHeight().Padding(6, 0).Gap(4).Background(p.BgSide).
				BorderWidth(0, 1, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				if widgets.IconBtn(c, p, "arrow-up", i18n.L("上一处用法", "Previous Usage"), 24, p.Tx2, false).Clicked() && curTab.SelIdx > 0 {
					curTab.SelIdx--
				}
				if widgets.IconBtn(c, p, "arrow-down", i18n.L("下一处用法", "Next Usage"), 24, p.Tx2, false).Clicked() && curTab.SelIdx < len(visible)-1 {
					curTab.SelIdx++
				}
				ui.Box(c).Size(18, 1).Background(p.Line2).Margin(2, 0)
				if widgets.IconBtn(c, p, "folder-tree", i18n.L("按目录展开", "Group by Directory"), 24, p.Tx2, s.FindGroupDir).Clicked() {
					s.FindGroupDir = !s.FindGroupDir
				}
				if widgets.IconBtn(c, p, "list-tree", i18n.L("按用途分组", "Group by Usage Type"), 24, p.Tx2, s.FindGroupKind).Clicked() {
					s.FindGroupKind = !s.FindGroupKind
				}
				if widgets.IconBtn(c, p, "chevrons-up-down", i18n.L("展开全部", "Expand All"), 24, p.Tx2, false).Clicked() {
					s.FindCollapsedGrps = map[string]bool{}
				}
				if widgets.IconBtn(c, p, "chevrons-down-up", i18n.L("折叠全部", "Collapse All"), 24, p.Tx2, false).Clicked() {
					for _, u := range visible {
						s.FindCollapsedGrps["find_dir:"+string(u.Kind)+":"+filepath.ToSlash(filepath.Dir(u.File))] = true
						s.FindCollapsedGrps["find_dir:all:"+filepath.ToSlash(filepath.Dir(u.File))] = true
					}
				}
				ui.Box(c).Size(18, 1).Background(p.Line2).Margin(2, 0)
				if widgets.IconBtn(c, p, "message-square-text", i18n.L("显示注释与字符串", "Comments & Strings"), 24, p.Tx2, s.FindShowComments).Clicked() {
					s.FindShowComments = !s.FindShowComments
				}
				if widgets.IconBtn(c, p, "eye", i18n.L("显示代码预览", "Show Preview"), 24, p.Tx2, s.FindShowPreview).Clicked() {
					s.FindShowPreview = !s.FindShowPreview
				}
				if widgets.IconBtn(c, p, "external-link", i18n.L("单击自动跳转到主编辑器（默认关闭，仅右侧预览）", "Autoscroll to Source on Single Click (off by default)"), 24, p.Tx2, s.FindAutoScroll).Clicked() {
					s.FindAutoScroll = !s.FindAutoScroll
				}
			})

			// Center Tree + Draggable Right Code Preview
			renderTreePane := func() {
				ui.Column(c).Fill().Children(func() {
					// Scope & Quick Re-Search Header
					ui.Row(c).Height(32).FillWidth().Padding(0, 10).Gap(8).Background(p.BgSide).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
						ui.Text(c, fmt.Sprintf("%s · %d", curTab.Symbol, len(visible))).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine()
						nextScope := widgets.Segmented(c, p, s.FindScope, 20, []widgets.SegItem{
							{ID: nav.ScopeAll, Label: i18n.L("全部", "All")},
							{ID: nav.ScopeProd, Label: i18n.L("生产 (去单测)", "Prod")},
							{ID: nav.ScopeTest, Label: i18n.L("单元测试", "Tests")},
						}, false)
						if nextScope != s.FindScope {
							s.FindScope = nextScope
							s.FindShowTests = nextScope != nav.ScopeProd
						}
						ui.Spacer(c)
						if curTab.SubNote != "" && !comp.HideHeaderSub {
							ui.Text(c, curTab.SubNote).FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
						}
					})

					// Build index map for selection tracking
					type indexedUsage struct {
						idx int
						u   nav.Usage
					}
					allIdx := make([]indexedUsage, len(visible))
					for i, u := range visible {
						allIdx[i] = indexedUsage{idx: i, u: u}
					}

					renderItemRow := func(iu indexedUsage, padL float32) {
						sel := curTab.SelIdx == iu.idx
						row := ui.ButtonBase(c).Height(25).FillWidth().Padding(0, 8, 0, padL).Radius(5).
							Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(fmt.Sprintf("%s:%d", iu.u.File, iu.u.Line))
						if sel {
							row.Background(p.AccentSoft)
						} else if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							if !s.FindGroupKind {
								kLbl, kCol := usageKindStyle(p, iu.u.Kind)
								widgets.Tag(c, p, kLbl, kCol, kCol.Alpha(0.35), kCol.Alpha(0.10))
							}
							ui.Text(c, fmt.Sprintf("%s:%d", filepath.Base(iu.u.File), iu.u.Line)).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Shrink(0)
							ui.Text(c, strings.TrimSpace(iu.u.Text)).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						})
						if row.Clicked() {
							now := time.Now()
							isDouble := s.FindLastClickIdx == iu.idx && now.Sub(s.FindLastClickAt) < 420*time.Millisecond
							s.FindLastClickIdx = iu.idx
							s.FindLastClickAt = now
							curTab.SelIdx = iu.idx
							// In pinned bottom Find window: single-click updates right preview ONLY without hijacking main editor;
							// double-click (or Autoscroll enabled, or clicking Jump) navigates main editor.
							if isDouble || s.FindAutoScroll {
								s.OpenFileInProject(curTab.ProjectID, iu.u.File, iu.u.Line)
							}
						}
						if row.RightClicked() {
							targetU := iu.u
							tabProj := curTab.ProjectID
							s.OpenContextMenu(fmt.Sprintf("%s:%d", filepath.Base(targetU.File), targetU.Line), []state.ContextMenuItem{
								{Icon: "arrow-up-right", Label: i18n.L("跳转到主编辑器源码", "Jump to Source in Editor"), Accent: true, OnClick: func() {
									s.OpenFileInProject(tabProj, targetU.File, targetU.Line)
								}},
								{Icon: "copy", Label: i18n.L("复制文件与行号", "Copy File:Line"), OnClick: func() {
									ref := fmt.Sprintf("%s:%d", targetU.File, targetU.Line)
									c.WriteClipboard(ref)
									s.Toast("ok", i18n.L("已复制：", "Copied: ")+ref)
								}},
							})
						}
					}

					renderByDir := func(scopeKey string, items []indexedUsage, padL float32) {
						if !s.FindGroupDir {
							for _, iu := range items {
								renderItemRow(iu, padL)
							}
							return
						}
						byDir := map[string][]indexedUsage{}
						for _, iu := range items {
							d := filepath.ToSlash(filepath.Dir(iu.u.File))
							byDir[d] = append(byDir[d], iu)
						}
						dirs := make([]string, 0, len(byDir))
						for d := range byDir {
							dirs = append(dirs, d)
						}
						sort.Strings(dirs)
						for _, d := range dirs {
							dir := d
							key := "find_dir:" + scopeKey + ":" + dir
							collapsed := s.FindCollapsedGrps[key]
							dRow := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 8, 0, padL).Radius(5).
								Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("目录 " + dir)
							if dRow.Hovered() {
								dRow.Background(p.BgHover)
							}
							dRow.Children(func() {
								ch := "chevron-down"
								if collapsed {
									ch = "chevron-right"
								}
								widgets.Icon(c, ch, 11, p.Tx3)
								widgets.Icon(c, "folder", 12.5, p.FolderIcon)
								ui.Text(c, dir).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
								ui.Text(c, fmt.Sprint(len(byDir[dir]))).FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
							})
							if dRow.Clicked() {
								s.FindCollapsedGrps[key] = !collapsed
							}
							if !collapsed {
								for _, iu := range byDir[dir] {
									renderItemRow(iu, padL+16)
								}
							}
						}
					}

					ui.Scroll(c).Grow(1).FillWidth().Padding(6).Children(func() {
						if len(allIdx) == 0 {
							ui.Column(c).FillWidth().Padding(20).Center().Gap(6).Children(func() {
								ui.Text(c, i18n.L("当前筛选范围内无匹配用法", "No usages in current filter")).FontSize(12).TextColor(p.Tx3)
							})
							return
						}
						ui.Column(c).FillWidth().Gap(2).Children(func() {
							if s.FindGroupKind {
								order := []nav.UsageKind{nav.KindImpl, nav.KindProd, nav.KindTest, nav.KindComment, nav.KindString}
								for _, k := range order {
									var grp []indexedUsage
									for _, iu := range allIdx {
										if iu.u.Kind == k {
											grp = append(grp, iu)
										}
									}
									if len(grp) == 0 {
										continue
									}
									kLbl, kCol := usageKindStyle(p, k)
									gKey := "find_kind:" + string(k)
									collapsed := s.FindCollapsedGrps[gKey]
									gRow := ui.ButtonBase(c).Height(25).FillWidth().Padding(0, 8).Radius(5).
										Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(kLbl)
									if gRow.Hovered() {
										gRow.Background(p.BgHover)
									}
									gRow.Children(func() {
										ch := "chevron-down"
										if collapsed {
											ch = "chevron-right"
										}
										widgets.Icon(c, ch, 11, p.Tx3)
										ui.Box(c).Size(7, 7).Radius(3.5).Background(kCol).Shrink(0)
										ui.Text(c, kLbl).FontSize(12).FontWeight(600).TextColor(kCol).SingleLine()
										ui.Text(c, fmt.Sprintf("(%d)", len(grp))).FontSize(11).TextColor(p.Tx3).SingleLine()
									})
									if gRow.Clicked() {
										s.FindCollapsedGrps[gKey] = !collapsed
									}
									if !collapsed {
										renderByDir(string(k), grp, 14)
									}
								}
							} else {
								renderByDir("all", allIdx, 6)
							}
						})
					})
				})
			}

			renderPreviewPane := func() {
				u := visible[curTab.SelIdx]
				proj := s.ActiveProject()
				if curTab.ProjectID != "" {
					if tp := s.ProjectByID(curTab.ProjectID); tp != nil {
						proj = tp
					}
				}
				projID := ""
				if proj != nil {
					projID = proj.ID
				}
				previewKey := fmt.Sprintf("%s|%s|%d", projID, u.File, u.Line)
				if s.FindPreviewKey != previewKey || s.FindPreviewEd == nil {
					fullContent := ""
					if proj != nil {
						fullContent, _ = proj.ReadFile(u.File)
					}
					buf := editor.NewBuffer(fullContent)
					if lang := editor.LanguageFor(u.File); lang != nil {
						buf.SetLanguage(lang)
					}
					ed := &editor.State{
						Buffer:          buf,
						ReadOnly:        true,
						NoFolding:       true,
						NoScrollPastEnd: true,
						Font:            ui.Font{Size: 12},
						LineHeight:      1.5,
					}
					if u.Line >= 1 && u.Line <= buf.LineCount() {
						ed.GoTo(editor.Pos{Line: u.Line - 1, Col: max(0, u.Col-1)})
					}
					s.FindPreviewEd = ed
					s.FindPreviewKey = previewKey
				}
				ed := s.FindPreviewEd
				ed.Theme = p.EditorTheme()
				if u.Line >= 1 && u.Line <= ed.Buffer.LineCount() {
					ed.LineBackgrounds = []editor.LineBackground{{
						First: u.Line - 1,
						Last:  u.Line - 1,
						Color: p.Accent.Alpha(0.22),
					}}
					ed.GutterMarks = []editor.GutterMark{{
						Line:  u.Line - 1,
						Color: p.Accent,
					}}
				}

				ui.Column(c).Fill().Background(p.BgCode).Children(func() {
					ui.Row(c).Height(32).FillWidth().Padding(0, 10).Gap(6).Background(p.BgSide).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
						widgets.Icon(c, fileIconName(u.File), 13, p.FileIconColor(filepath.Ext(u.File)))
						ui.Text(c, fmt.Sprintf("%s:%d", u.File, u.Line)).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						ui.Text(c, fmt.Sprintf(i18n.L("共 %d 行", "%d lines"), ed.Buffer.LineCount())).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
						if widgets.IconBtn(c, p, "arrow-up-right", i18n.L("跳转到主编辑器源码", "Jump to Source in Main Editor"), 22, p.Accent, false).Clicked() {
							s.OpenFileInProject(curTab.ProjectID, u.File, u.Line)
						}
					})
					ui.Box(c).Grow(1).FillWidth().Clip().Children(func() {
						editor.View(c, ed).Fill()
					})
				})
			}

			if s.FindShowPreview && comp.IDEW >= 500 && len(visible) > 0 {
				sp := ui.SplitPercent(c, &s.FindPreviewPct, renderTreePane, renderPreviewPane).Grow(1).FillHeight()
				if sp.Changed() {
					if s.FindPreviewPct < 25 {
						s.FindPreviewPct = 25
					}
					if s.FindPreviewPct > 80 {
						s.FindPreviewPct = 80
					}
				}
			} else {
				ui.Box(c).Grow(1).FillHeight().Children(renderTreePane)
			}
		})
	})
}

// TerminalView renders Tool Window 9 in IntelliJ IDEA New Terminal style:
// command blocks + inline borderless prompt directly inside the terminal canvas
// (no separate bottom input box), real local shell execution, history ↑/↓, and multi-tabs.
func TerminalView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	sess := s.ActiveTermSession()
	if sess == nil {
		sess = s.NewTerminalSession()
	}

	ui.Column(c).Fill().Background(p.BgTerm).Children(func() {
		ToolHeader(c, p, s, comp, dock.ToolTerminal, "square-terminal", i18n.L("终端", "Terminal"), "", func() {
			for _, ts := range s.TermSessions {
				t := ts
				on := sess != nil && sess.ID == t.ID
				tabBg := ui.Transparent
				fg := p.Tx2
				if on {
					tabBg = p.BgActive
					fg = p.Tx
				}
				ui.Row(c).Height(24).Padding(0, 5, 0, 7).Radius(6).Background(tabBg).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
					b := ui.ButtonBase(c).Height(22).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(t.Title)
					b.Children(func() {
						if t.Running {
							ui.Box(c).Size(6, 6).Radius(3).Background(p.Accent).Shrink(0)
						} else {
							widgets.Icon(c, "terminal", 11.5, fg)
						}
						ui.Text(c, t.Title).FontSize(11.5).FontWeight(func() int {
							if on {
								return 600
							}
							return 400
						}()).TextColor(fg).SingleLine()
					})
					if b.Clicked() {
						s.TermActiveID = t.ID
						t.FocusPrompt = true
					}
					if b.RightClicked() {
						tab := t
						s.OpenContextMenu(tab.Title, []state.ContextMenuItem{
							{Icon: "copy", Label: i18n.L("复制此标签页", "Duplicate Tab"), OnClick: func() { s.DuplicateTerminalSession(tab) }},
							{Icon: "locate-fixed", Label: i18n.L("回到项目根目录", "Reset to Project Root"), OnClick: func() {
								s.ExecTerminalCommand(tab, "cd "+s.DefaultTerminalDir())
							}},
							{Icon: "eraser", Label: i18n.L("清空缓冲区", "Clear Buffer"), OnClick: func() { s.ClearTerminalSession(tab) }},
							{Sep: true},
							{Icon: "x", Label: i18n.L("关闭标签页", "Close Tab"), Danger: true, Disabled: len(s.TermSessions) <= 1, OnClick: func() {
								s.CloseTerminalSession(tab.ID)
							}},
						})
					}
					if len(s.TermSessions) > 1 {
						if widgets.IconBtn(c, p, "x", i18n.L("关闭终端标签", "Close Terminal Tab"), 16, p.Tx3, false).Clicked() {
							s.CloseTerminalSession(t.ID)
						}
					}
				})
			}
			if widgets.IconBtn(c, p, "plus", i18n.L("新建终端标签", "New Terminal Tab"), 24, p.Tx2, false).Clicked() {
				s.NewTerminalSession()
			}
		})

		if sess == nil {
			return
		}

		// Classic IntelliJ IDEA Terminal Layout: Left 34px Vertical Action Strip | Right New Terminal Block Canvas
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left Vertical Action Strip (IDEA Terminal Sidebar)
			ui.Column(c).Width(34).FillHeight().Padding(6, 0).Gap(4).Background(p.BgSide).
				BorderWidth(0, 1, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				if widgets.IconBtn(c, p, "plus", i18n.L("新建终端标签", "New Terminal Tab"), 24, p.Tx2, false).Clicked() {
					s.NewTerminalSession()
				}
				if widgets.IconBtn(c, p, "copy", i18n.L("复制当前终端标签", "Duplicate Tab"), 24, p.Tx2, false).Clicked() {
					s.DuplicateTerminalSession(sess)
				}
				stopCol := p.Tx3
				if sess.Running {
					stopCol = p.Red
				}
				if widgets.IconBtn(c, p, "square", i18n.L("终止当前命令 (⌃C)", "Stop Running Command (⌃C)"), 24, stopCol, false).Clicked() && sess.Running {
					s.StopTerminalCommand(sess)
				}
				ui.Box(c).Size(18, 1).Background(p.Line2).Margin(2, 0)
				if !sess.NoInput {
					if widgets.IconBtn(c, p, "eraser", i18n.L("清空终端 (⌃L)", "Clear Buffer (⌃L)"), 24, p.Tx2, false).Clicked() {
						s.ClearTerminalSession(sess)
					}
					if widgets.IconBtn(c, p, "locate-fixed", i18n.L("切换到项目根目录", "Jump to Project Root"), 24, p.Tx2, false).Clicked() {
						s.ExecTerminalCommand(sess, "cd "+s.DefaultTerminalDir())
					}
				}
				if widgets.IconBtn(c, p, "clipboard", i18n.L("复制最近输出", "Copy Recent Output"), 24, p.Tx2, false).Clicked() {
					if out := state.RecentTerminalOutput(sess, 100); out != "" {
						c.WriteClipboard(out)
						s.Toast("ok", i18n.L("已复制终端输出", "Copied terminal output"))
					}
				}
				ui.Spacer(c)
				if widgets.IconBtn(c, p, "sparkles", i18n.L("发送最近输出给 Agent 分析", "Send Output to Agent"), 24, p.Accent, false).Clicked() {
					s.AddContext(agent.ContextRef{Kind: "term", Label: i18n.L("终端输出（最近 50 行）", "Terminal Output (last 50 lines)")})
					if snippet := state.RecentTerminalOutput(sess, 50); snippet != "" && strings.TrimSpace(s.DraftText) == "" {
						s.DraftText = i18n.L("请帮我分析最近的终端执行输出并排查问题", "Please analyze the recent terminal output")
					}
					s.Layout.AgentCollapsed = false
					s.View = "thread"
					s.Toast("ok", i18n.L("已将终端最近 50 行输出附加到 Agent 输入框", "Attached terminal output to composer"))
				}
			})

			// Classic macOS / IntelliJ IDEA Terminal Canvas — clean monospace flow:
			// Last login header + [user@host dir % cmd] + verbatim output + inline active prompt with cursor.
			ui.Scroll(c).Grow(1).FillHeight().MinWidth(0).Background(p.BgTerm).Padding(8, 12).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					// Authentic macOS login banner line when session is fresh
					if sess.LoginLine != "" && !sess.NoInput {
						ui.Text(c, sess.LoginLine).Font("monospace").FontSize(12.5).LineHeight(1.35).TextColor(p.CodeTx).Selectable()
					}

					// Optional legacy flat lines (if populated by fixtures or scripts)
					if len(sess.Lines) > 0 {
						ui.Column(c).FillWidth().Gap(1).Selectable().Children(func() {
							for _, l := range sess.Lines {
								ui.Text(c, l.Text).Font("monospace").FontSize(12.5).LineHeight(1.35).TextColor(termLineColor(p, l.Kind))
							}
						})
					}

					// Executed commands in classic macOS Terminal format
					for bi := range sess.Blocks {
						blk := sess.Blocks[bi]
						renderTermBlock(c, p, s, sess, blk)
					}

					// Classic inline active prompt right below output (user@host dir % <input>)
					if !sess.NoInput {
						renderInlineTermPrompt(c, p, s, sess)

						// Clicking anywhere on the empty canvas below focuses the inline prompt immediately
						spacer := ui.ButtonBase(c).FillWidth().MinHeight(120).Grow(1).Cursor(ui.CursorText).Label("聚焦终端提示符")
						if spacer.Clicked() {
							sess.FocusPrompt = true
						}
					}
				})
			})
		})
	})
}

func renderTermBlock(c *ui.Context, p theme.Palette, s *state.AppState, sess *state.TermSession, blk state.TermBlock) {
	promptStr := state.ClassicTermPrompt(sess, blk.Cwd)

	ui.Column(c).FillWidth().Gap(1).Children(func() {
		// Classic macOS Terminal / IDEA marked prompt row: [user@host dir % cmd        ]
		cmdRow := ui.Row(c).FillWidth().MinHeight(20).AlignItems(ui.Center).Gap(0)
		hovered := cmdRow.Hovered()
		cmdRow.Children(func() {
			ui.Text(c, "[").Font("monospace").FontSize(12.5).TextColor(p.Tx3.Alpha(0.55)).SingleLine().Shrink(0)
			ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Selectable().Children(func() {
				ui.Text(c, promptStr).Font("monospace").FontSize(12.5).LineHeight(1.35).TextColor(p.CodeTx).SingleLine().Shrink(0)
				ui.Text(c, blk.Command).Font("monospace").FontSize(12.5).LineHeight(1.35).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
			})
			if blk.Running {
				ui.Text(c, "…").Font("monospace").FontSize(11.5).TextColor(p.Accent).Padding(0, 6, 0, 4).SingleLine().Shrink(0)
			} else if hovered {
				ui.Row(c).AlignItems(ui.Center).Gap(2).Padding(0, 4, 0, 4).Shrink(0).Children(func() {
					if blk.ExitCode != 0 {
						ui.Text(c, fmt.Sprintf("exit %d", blk.ExitCode)).Font("monospace").FontSize(10.5).TextColor(p.Red).Padding(0, 4, 0, 0).SingleLine()
						if widgets.IconBtn(c, p, "sparkles", i18n.L("让 Agent 排查失败原因", "Ask Agent to Diagnose"), 18, p.Accent, false).Clicked() {
							s.AddContext(agent.ContextRef{Kind: "term", Label: fmt.Sprintf("$ %s (exit %d)", blk.Command, blk.ExitCode)})
							s.DraftText = fmt.Sprintf("命令 `%s` 执行失败（退出码 %d），请帮我排查原因并给出修复方案", blk.Command, blk.ExitCode)
							s.Layout.AgentCollapsed = false
							s.View = "thread"
						}
					}
					if widgets.IconBtn(c, p, "rotate-ccw", i18n.L("重新执行此命令", "Rerun Command"), 18, p.Tx3, false).Clicked() {
						s.ExecTerminalCommand(sess, blk.Command)
					}
					if widgets.IconBtn(c, p, "copy", i18n.L("复制命令与输出", "Copy Output"), 18, p.Tx3, false).Clicked() {
						var buf strings.Builder
						buf.WriteString(promptStr + " " + blk.Command)
						for _, ln := range blk.Output {
							buf.WriteByte('\n')
							buf.WriteString(ln.Text)
						}
						c.WriteClipboard(buf.String())
						s.Toast("ok", i18n.L("已复制终端输出", "Copied terminal output"))
					}
				})
			}
			ui.Text(c, "]").Font("monospace").FontSize(12.5).TextColor(p.Tx3.Alpha(0.55)).SingleLine().Shrink(0)
		})
		if cmdRow.RightClicked() {
			b := blk
			items := []state.ContextMenuItem{
				{Icon: "copy", Label: i18n.L("复制命令与输出", "Copy Command & Output"), OnClick: func() {
					var buf strings.Builder
					buf.WriteString(promptStr + " " + b.Command)
					for _, ln := range b.Output {
						buf.WriteByte('\n')
						buf.WriteString(ln.Text)
					}
					c.WriteClipboard(buf.String())
					s.Toast("ok", i18n.L("已复制终端输出", "Copied terminal output"))
				}},
				{Icon: "rotate-ccw", Label: i18n.L("重新执行", "Rerun Command"), OnClick: func() {
					s.ExecTerminalCommand(sess, b.Command)
				}},
				{Icon: "sparkles", Label: i18n.L("发送给 Agent 分析", "Send to Agent"), Accent: true, OnClick: func() {
					s.AddContext(agent.ContextRef{Kind: "term", Label: fmt.Sprintf("$ %s", b.Command)})
					s.DraftText = fmt.Sprintf("请帮我分析终端命令 `%s` 的输出", b.Command)
					s.Layout.AgentCollapsed = false
					s.View = "thread"
				}},
				{Sep: true},
				{Icon: "eraser", Label: i18n.L("清空终端", "Clear Buffer"), OnClick: func() {
					s.ClearTerminalSession(sess)
				}},
			}
			s.OpenContextMenu(b.Command, items)
		}

		// Verbatim monospace output directly below prompt (clean classic terminal style)
		if len(blk.Output) > 0 {
			ui.Column(c).FillWidth().Gap(0.5).Padding(0, 4, 2, 4).Selectable().Children(func() {
				for _, l := range blk.Output {
					ui.Text(c, l.Text).Font("monospace").FontSize(12.5).LineHeight(1.35).TextColor(termLineColor(p, l.Kind))
				}
			})
		}
	})
}

func renderInlineTermPrompt(c *ui.Context, p theme.Palette, s *state.AppState, sess *state.TermSession) {
	promptStr := state.ClassicTermPrompt(sess, sess.Cwd)

	ui.Row(c).FillWidth().MinHeight(22).Padding(1, 4, 2, 4).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, promptStr).Font("monospace").FontSize(12.5).LineHeight(1.35).TextColor(p.CodeTx).SingleLine().Shrink(0)
		if sess.Running {
			ui.Text(c, i18n.L("(运行中… ⌃C 终止)", "(running… ⌃C to stop)")).Font("monospace").FontSize(12).TextColor(p.Tx3).SingleLine()
		}
		in := ui.TextInputBase(c, &sess.Input).
			Font("monospace").FontSize(12.5).TextColor(p.Tx).
			Grow(1).MinWidth(80).FocusRing(false).Label("终端内联命令行")
		in.OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyEnter && k.Mods == 0:
				cmd := k.Text()
				k.SetText("")
				s.ExecTerminalCommand(sess, cmd)
				return true
			case k.Key == ui.KeyTab && k.Mods == 0:
				if completed, ok := state.CompleteTerminalInput(sess, k.Text()); ok {
					k.SetText(completed)
					return true
				}
			case k.Key == ui.KeyUp && k.Mods == 0:
				if prev, ok := state.TerminalHistoryPrev(sess, k.Text()); ok {
					k.SetText(prev)
					return true
				}
			case k.Key == ui.KeyDown && k.Mods == 0:
				if next, ok := state.TerminalHistoryNext(sess, k.Text()); ok {
					k.SetText(next)
					return true
				}
			case k.Key == ui.KeyC && k.Mods == ui.Ctrl:
				if sess.Running {
					s.StopTerminalCommand(sess)
				} else if cur := strings.TrimSpace(k.Text()); cur != "" {
					sess.Blocks = append(sess.Blocks, state.TermBlock{
						ID:       fmt.Sprintf("blk_int_%d", len(sess.Blocks)+1),
						Cwd:      sess.Cwd,
						Branch:   sess.Branch,
						Command:  cur + "^C",
						ExitCode: 130,
					})
					sess.LastExit = 130
					k.SetText("")
				}
				return true
			case k.Key == ui.KeyL && k.Mods == ui.Ctrl:
				s.ClearTerminalSession(sess)
				return true
			}
			return false
		})
		if in.Submitted() {
			s.ExecTerminalCommand(sess, sess.Input)
		}
		if sess.FocusPrompt {
			in.Focus()
			sess.FocusPrompt = false
		}
		if sess.ScrollEnd {
			in.ScrollIntoView()
			sess.ScrollEnd = false
		}
		// Classic solid block cursor indicator at idle empty prompt (matches macOS Terminal look)
		if !in.Focused() && sess.Input == "" && !sess.Running {
			ui.Box(c).Absolute().Left(float32(len(promptStr))*7.6 + 10).Top(3).Size(7.5, 15).Background(p.Tx.Alpha(0.65)).PassThrough()
		}
	})
}

func termLineColor(p theme.Palette, kind string) ui.Color {
	switch kind {
	case "cmd":
		return p.Tx
	case "ok":
		return p.Green
	case "warn":
		return p.Yellow
	case "err":
		return p.Red
	case "dim":
		return p.Tx3
	default:
		return p.CodeTx
	}
}

func usageKindStyle(p theme.Palette, k nav.UsageKind) (string, ui.Color) {
	switch k {
	case nav.KindImpl:
		return i18n.L("定义 / 实现", "Declaration / Impl"), p.Purple
	case nav.KindTest:
		return i18n.L("单元测试", "Unit Tests"), p.Green
	case nav.KindComment:
		return i18n.L("注释", "Comments"), p.Tx3
	case nav.KindString:
		return i18n.L("字符串", "Strings"), p.Orange
	default:
		return i18n.L("生产代码", "Production"), p.Accent
	}
}
