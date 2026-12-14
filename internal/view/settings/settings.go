package settingsview

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

type pageMeta struct {
	ID      string
	Group   string
	GroupEN string
	Title   string
	TitleEN string
	Icon    string
	Project bool // true when the whole page is project-scoped (env)
	HasProj bool // true when page contains project-scoped settings (@project filter)
}

var groupsOrder = []string{"Omni", "Agent", "版本控制", "编辑器", "工具", "数据与高级"}

func groupLabel(g string) string {
	switch g {
	case "版本控制":
		return i18n.L("版本控制", "Version Control")
	case "编辑器":
		return i18n.L("编辑器", "Editor")
	case "工具":
		return i18n.L("工具", "Tools")
	case "数据与高级":
		return i18n.L("数据与高级", "Data & Advanced")
	default:
		return g
	}
}

func pageTitle(pm pageMeta) string {
	return i18n.L(pm.Title, pm.TitleEN)
}

// Exact 27-page hierarchy matching prototype/settings.js + prototype/lang.js (SETTINGS_NAV).
var allPages = []pageMeta{
	// Omni
	{"general", "Omni", "Omni", "通用", "General", "settings", false, false},
	{"appearance", "Omni", "Omni", "外观", "Appearance", "palette", false, false},
	{"layout", "Omni", "Omni", "窗口布局", "Window Layout", "layout-panel-left", false, false},
	{"notify", "Omni", "Omni", "通知", "Notifications", "bell", false, false},
	{"keymap", "Omni", "Omni", "快捷键", "Keymap", "keyboard", false, false},
	// Agent
	{"models", "Agent", "Agent", "模型与接入", "Models & Providers", "cpu", false, false},
	{"agent", "Agent", "Agent", "审批与沙箱", "Approval & Sandbox", "shield", false, false},
	{"personal", "Agent", "Agent", "个性化", "Personalization", "user-round-pen", false, false},
	{"mcp", "Agent", "Agent", "MCP 服务器", "MCP Servers", "plug", false, false},
	{"computeruse", "Agent", "Agent", "桌面操控 (Computer Use)", "Computer Use", "monitor", false, false},
	{"voice", "Agent", "Agent", "语音输入与对话", "Voice & Conversation", "mic", false, false},
	{"usage", "Agent", "Agent", "用量与预算", "Usage & Budget", "gauge", false, false},
	// 版本控制
	{"git", "版本控制", "Version Control", "Git", "Git", "git-branch", false, false},
	{"worktrees", "版本控制", "Version Control", "Worktree", "Worktrees", "git-fork", false, false},
	{"env", "版本控制", "Version Control", "环境", "Environment", "box", true, true},
	// 编辑器
	{"editor", "编辑器", "Editor", "常规", "General", "code-xml", false, false},
	{"font", "编辑器", "Editor", "字体与配色", "Font & Colors", "type", false, false},
	{"langs", "编辑器", "Editor", "语言与框架", "Languages & Frameworks", "languages", false, true},
	{"navigation", "编辑器", "Editor", "代码导航", "Code Navigation", "navigation", false, true},
	{"codestyle", "编辑器", "Editor", "代码风格与保存", "Code Style & Save", "wand-sparkles", false, true},
	// 工具
	{"terminal", "工具", "Tools", "终端", "Terminal", "square-terminal", false, false},
	{"run", "工具", "Tools", "运行与调试", "Run & Debug", "bug-play", false, false},
	{"database", "工具", "Tools", "数据库", "Database", "database", false, true},
	{"http", "工具", "Tools", "HTTP 客户端", "HTTP Client", "globe", false, true},
	{"ssh", "工具", "Tools", "SSH 与 SFTP", "SSH & SFTP", "server", false, false},
	// 数据与高级
	{"archived", "数据与高级", "Data & Advanced", "已归档线程", "Archived Threads", "archive", false, false},
	{"privacy", "数据与高级", "Data & Advanced", "数据与隐私", "Data & Privacy", "lock", false, false},
	{"advanced", "数据与高级", "Data & Advanced", "高级设置", "Advanced", "sliders-horizontal", false, false},
}

// Modal renders the IDEA-structured + Codex-styled Settings dialog strictly matching prototype/settings.js.
func Modal(c *ui.Context, p theme.Palette, s *state.AppState) {
	if s.Modal != state.ModalSettings && s.Modal != state.ModalSettingsJSON {
		return
	}
	if s.Modal == state.ModalSettingsJSON {
		renderSettingsJSONModal(c, p, s)
		return
	}

	if s.SettingsCollapsedGrps == nil {
		s.SettingsCollapsedGrps = map[string]bool{}
	}

	dirtyPages := s.Settings.DirtyPages()

	// Support @modified / @project tokens typed into search box as well as filter pills.
	rawQ := strings.TrimSpace(s.SettingsSearch)
	if rawQ != "" && !strings.HasPrefix(rawQ, "@") {
		// Typing a text query clears stale pill filters so search always searches ALL settings.
		s.SettingsFilterMod = false
		s.SettingsFilterProj = false
	}
	filterMod := s.SettingsFilterMod || strings.EqualFold(rawQ, "@modified")
	filterProj := s.SettingsFilterProj || strings.EqualFold(rawQ, "@project")
	textQ := rawQ
	if strings.HasPrefix(rawQ, "@") {
		textQ = ""
	}
	searchHits := computeSearchHits(s, textQ)

	// Auto-jump to first matching page when search or filter hides the current page.
	curMatches := func(pm pageMeta) bool {
		if filterMod && dirtyPages[pm.ID] == 0 {
			return false
		}
		if filterProj && !pm.HasProj {
			return false
		}
		if searchHits != nil && searchHits[pm.ID] == 0 {
			return false
		}
		return true
	}
	if !curMatches(pageByID(s.SettingsPage)) {
		for _, pm := range allPages {
			if curMatches(pm) {
				s.SettingsPage = pm.ID
				break
			}
		}
	}
	curMeta := pageByID(s.SettingsPage)

	clearFilters := func() {
		s.SettingsFilterMod = false
		s.SettingsFilterProj = false
		if strings.HasPrefix(strings.TrimSpace(s.SettingsSearch), "@") {
			s.SettingsSearch = ""
		}
	}

	closed := widgets.ModalShell(c, p, 1120, 780, i18n.L("设置", "Settings"), func() {
		ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
			// ── Left Navigation Sidebar (236px, .set-nav) ────────────────────
			ui.Column(c).Width(236).FillHeight().Background(p.BgSide).
				BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Padding(14, 10, 10, 10).Gap(8).Shrink(0).Children(func() {
				ui.Text(c, i18n.L("设置", "Settings")).FontSize(14).FontWeight(600).TextColor(p.Tx).Padding(0, 8, 2, 8)
				ui.Row(c).FillWidth().Shrink(0).Children(func() {
					widgets.SearchBox(c, p, &s.SettingsSearch, i18n.L("搜索设置或设置 ID", "Search settings or ID"), 28)
				})

				// 3-way filter pills: 全部 | 有改动 | 项目级 (always easy to switch back to All!)
				ui.Row(c).FillWidth().Gap(4).Shrink(0).Children(func() {
					renderFilterBtn(c, p, "", i18n.L("全部", "All"), 0, !filterMod && !filterProj, func() {
						clearFilters()
					})
					renderFilterBtn(c, p, "circle-dot", i18n.L("有改动", "Modified"), len(dirtyPages), filterMod, func() {
						if filterMod {
							clearFilters()
						} else {
							s.SettingsFilterMod = true
							s.SettingsFilterProj = false
							s.SettingsSearch = ""
						}
					})
					renderFilterBtn(c, p, "folder-git-2", i18n.L("项目级", "Project"), 0, filterProj, func() {
						if filterProj {
							clearFilters()
						} else {
							s.SettingsFilterProj = true
							s.SettingsFilterMod = false
							s.SettingsSearch = ""
						}
					})
				})

				// Collapsible group tree (.set-tree)
				ui.Scroll(c).Grow(1).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						anyVisible := false
						for _, grp := range groupsOrder {
							var visible []pageMeta
							for _, pm := range allPages {
								if pm.Group != grp {
									continue
								}
								if filterMod && dirtyPages[pm.ID] == 0 {
									continue
								}
								if filterProj && !pm.HasProj {
									continue
								}
								if searchHits != nil && searchHits[pm.ID] == 0 {
									continue
								}
								visible = append(visible, pm)
							}
							if len(visible) == 0 {
								continue
							}
							anyVisible = true
							gName := grp
							open := rawQ != "" || filterMod || filterProj || !s.SettingsCollapsedGrps[gName]

							ui.Column(c).FillWidth().Gap(1).Children(func() {
								// Collapsible group header (.st-gh)
								gh := ui.ButtonBase(c).Height(22).FillWidth().Padding(0, 6).Radius(5).
									AlignItems(ui.Center).Justify(ui.Start).Gap(4).Cursor(ui.CursorPointer).Label(groupLabel(gName))
								gCol := p.Tx3
								if gh.Hovered() {
									gCol = p.Tx2
								}
								chev := "chevron-right"
								if open {
									chev = "chevron-down"
								}
								gh.Children(func() {
									widgets.Icon(c, chev, 11.5, gCol)
									ui.Text(c, groupLabel(gName)).FontSize(11).FontWeight(600).TextColor(gCol).SingleLine()
								})
								if gh.Clicked() && rawQ == "" {
									s.SettingsCollapsedGrps[gName] = !s.SettingsCollapsedGrps[gName]
								}

								if open {
									for _, pm := range visible {
										pg := pm
										active := s.SettingsPage == pg.ID
										dirty := dirtyPages[pg.ID] > 0
										row := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 8).Radius(7).
											AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(pageTitle(pg))
										fg := p.Tx2
										icCol := p.Tx3
										if active {
											row.Background(p.BgActive)
											fg = p.Tx
											icCol = p.Tx
										} else if row.Hovered() {
											row.Background(p.BgHover)
											fg = p.Tx
											icCol = p.Tx2
										}
										if dirty && !active {
											fg = p.Tx
										}
										row.Children(func() {
											widgets.Icon(c, pg.Icon, 15, icCol)
											ui.Text(c, pageTitle(pg)).FontSize(12.5).TextColor(fg).SingleLine().Ellipsis("…").Grow(1)
											if pg.Project {
												widgets.Icon(c, "folder-git-2", 12, p.Tx3)
											}
											if searchHits != nil && searchHits[pg.ID] > 0 {
												ui.Box(c).Height(16).MinWidth(18).Padding(0, 5).Radius(8).
													Background(p.AccentSoft).Center().Shrink(0).Children(func() {
													ui.Text(c, fmt.Sprint(searchHits[pg.ID])).Font("monospace").FontSize(10.5).TextColor(p.Accent).SingleLine()
												})
											}
											if dirty {
												ui.Box(c).Size(6, 6).Radius(3).Background(p.Accent).Shrink(0)
											}
										})
										if row.Clicked() {
											s.SettingsPage = pg.ID
											s.SettingsRowMenuKey = ""
											s.SettingsMoreOpen = false
											if pg.ID == "computeruse" && !s.ComputerUsePerms.HelperReady && !s.ComputerUseProbing {
												s.ProbeComputerUsePermissionsAsync(false)
											}
										}
									}
								}
							})
						}

						// Empty search / filter state (.st-empty)
						if !anyVisible {
							ui.Column(c).FillWidth().Padding(24, 10).AlignItems(ui.Center).Gap(10).Children(func() {
								msg := i18n.L("没有未应用的改动", "No unapplied modifications")
								if !filterMod {
									if textQ != "" {
										msg = fmt.Sprintf(i18n.L("没有匹配「%s」的设置", "No settings matching \"%s\""), textQ)
									} else {
										msg = i18n.L("没有符合筛选条件的设置", "No matching settings")
									}
								}
								ui.Text(c, msg).FontSize(12).TextColor(p.Tx3)
								if filterMod || filterProj {
									if widgets.Btn(c, p, widgets.BtnDefault, 24, "rotate-ccw", i18n.L("显示全部设置", "Show All Settings"), "").Clicked() {
										clearFilters()
									}
								} else if textQ != "" {
									if widgets.Btn(c, p, widgets.BtnDefault, 24, "sparkles", i18n.L("让 Agent 帮我找或直接修改", "Ask Agent to find or change"), "").Clicked() {
										q := textQ
										s.Settings.Discard()
										s.Modal = state.ModalNone
										s.DraftText = i18n.L("帮我修改 Omni 的设置：", "Help me change Omni setting: ") + q
										s.Toast("info", i18n.L("已将设置需求填入 Agent 对话框", "Prefilled Agent composer with setting query"))
									}
								}
							})
						} else if filterMod || filterProj {
							// Subtle footer shortcut inside filtered tree so user always knows a filter is active
							ui.Box(c).FillWidth().Padding(6, 4).Children(func() {
								if widgets.Btn(c, p, widgets.BtnGhost, 24, "rotate-ccw", i18n.L("显示全部设置", "Show All Settings"), "").Clicked() {
									clearFilters()
								}
							})
						}
					})
				})
			})

			// ── Right Main Column (.set-main): Top Bar + Content + Footer ────
			ui.Column(c).Grow(1).FillHeight().Background(p.Bg).Children(func() {
				// Top Breadcrumb (.set-top, 48px)
				ui.Row(c).Height(48).FillWidth().Padding(0, 16, 0, 26).Gap(6).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Text(c, groupLabel(curMeta.Group)).FontSize(13).TextColor(p.Tx3).SingleLine()
					widgets.Icon(c, "chevron-right", 13, p.Tx3)
					ui.Text(c, pageTitle(curMeta)).FontSize(13.5).FontWeight(600).TextColor(p.Tx).SingleLine()
					if curMeta.Project {
						projName := i18n.L("未打开项目", "No project")
						if pr := s.ActiveProject(); pr != nil {
							projName = pr.Name
						}
						renderProjectScopeBadge(c, p, projName, false)
					}
					ui.Spacer(c)
					if dirtyPages[curMeta.ID] > 0 {
						if widgets.Btn(c, p, widgets.BtnGhost, 24, "rotate-ccw", i18n.L("重置", "Reset"), "").Clicked() {
							s.Settings.RevertPage(curMeta.ID)
							s.Toast("info", i18n.L("已放弃本页未应用的修改", "Reverted unapplied changes on this page"))
						}
					}
					if widgets.IconBtn(c, p, "x", i18n.L("关闭设置", "Close Settings"), 26, p.Tx2, false).Clicked() {
						closeSettingsCancel(s)
					}
				})

				// Scrollable Page Content (.set-content)
				ui.Scroll(c).Grow(1).FillWidth().Padding(24, 28, 32, 28).Children(func() {
					ui.Column(c).FillWidth().MaxWidth(760).Gap(18).Children(func() {
						renderPage(c, p, s, curMeta.ID, textQ, filterMod, filterProj)
					})
				})

				// Optional Inline Row Action Bar when user clicks "⋯" on a setting row
				if s.SettingsRowMenuKey != "" {
					renderRowMenuBar(c, p, s)
				}

				// Optional Inline Footer "⋯" More Action Bar (Export / Import / Sync / Reset All)
				if s.SettingsMoreOpen {
					renderFooterMoreBar(c, p, s)
				}

				// IDEA Footer (.set-foot, 52px)
				ui.Row(c).Height(52).FillWidth().Padding(0, 18).Gap(8).Background(p.BgSide).
					BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					if widgets.IconBtn(c, p, "ellipsis", i18n.L("导入 / 导出 / 恢复默认", "Import / Export / Reset Defaults"), 26, p.Tx2, s.SettingsMoreOpen).Clicked() {
						s.SettingsMoreOpen = !s.SettingsMoreOpen
						s.SettingsRowMenuKey = ""
					}
					if widgets.Btn(c, p, widgets.BtnGhost, 24, "file-json", i18n.L("在 settings.json 中编辑", "Edit settings.json"), "").Clicked() {
						openSettingsJSON(s)
					}
					ui.Text(c, i18n.L("应用级 ~/.omni/settings.json · 项目级 .omni/settings.json", "Global ~/.omni/settings.json · Project .omni/settings.json")).
						FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
					ui.Spacer(c)
					if len(dirtyPages) > 0 {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
							widgets.Icon(c, "circle-dot", 12, p.Accent)
							ui.Text(c, fmt.Sprintf(i18n.L("%d 个页面有未应用的修改", "%d page(s) modified"), len(dirtyPages))).
								FontSize(12).TextColor(p.Accent).SingleLine()
						})
					}
					if widgets.Btn(c, p, widgets.BtnGhost, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
						closeSettingsCancel(s)
					}
					applyStyle := widgets.BtnDefault
					applyBtn := ui.ButtonBase(c).Height(28).Padding(0, 10).Radius(7).
						AlignItems(ui.Center).Shrink(0).Label(i18n.L("应用", "Apply"))
					if len(dirtyPages) > 0 {
						applyBtn.Background(p.BgElev).Border(1, p.Line2).Cursor(ui.CursorPointer)
						if applyBtn.Hovered() {
							applyBtn.Background(p.BgActive)
						}
						applyBtn.Children(func() {
							ui.Text(c, i18n.L("应用", "Apply")).FontSize(12.5).TextColor(p.Tx).SingleLine()
						})
						if applyBtn.Clicked() {
							n := len(dirtyPages)
							s.Settings.Apply()
							s.Toast("ok", fmt.Sprintf(i18n.L("已应用 %d 个页面的修改", "Applied changes on %d page(s)"), n))
						}
					} else {
						_ = applyStyle
						applyBtn.Background(p.BgElev.Alpha(0.45)).Border(1, p.Line)
						applyBtn.Children(func() {
							ui.Text(c, i18n.L("应用", "Apply")).FontSize(12.5).TextColor(p.Tx3).SingleLine()
						})
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "", i18n.L("确定", "OK"), "").Clicked() {
						if n := len(dirtyPages); n > 0 {
							s.Settings.Apply()
							s.Toast("ok", fmt.Sprintf(i18n.L("已应用 %d 个页面的修改", "Applied changes on %d page(s)"), n))
						}
						s.SettingsMoreOpen = false
						s.SettingsRowMenuKey = ""
						s.SettingsFilterMod = false
						s.SettingsFilterProj = false
						s.SettingsSearch = ""
						s.Modal = state.ModalNone
					}
				})
			})
		})
	})
	if closed {
		closeSettingsCancel(s)
	}
}

func closeSettingsCancel(s *state.AppState) {
	if len(s.Settings.DirtyPages()) > 0 {
		s.Settings.Discard()
		s.Toast("info", i18n.L("已放弃未应用的修改", "Discarded unapplied changes"))
	}
	s.SettingsMoreOpen = false
	s.SettingsRowMenuKey = ""
	s.SettingsFilterMod = false
	s.SettingsFilterProj = false
	s.SettingsSearch = ""
	s.Modal = state.ModalNone
}

func openSettingsJSON(s *state.AppState) {
	raw, _ := s.Settings.ExportJSON()
	s.SettingsJSONBuf = raw
	s.SettingsJSONErr = ""
	s.SettingsMoreOpen = false
	s.SettingsRowMenuKey = ""
	s.Modal = state.ModalSettingsJSON
}

func renderFilterBtn(c *ui.Context, p theme.Palette, iconName, label string, badge int, active bool, onClick func()) {
	fg := p.Tx2
	bg := p.BgInput
	border := p.Line
	if active {
		fg = p.Accent
		bg = p.AccentWeak
		border = p.AccentLine
	}
	b := ui.ButtonBase(c).Height(26).Padding(0, 6).Radius(6).Border(1, border).
		Center().Gap(4).Grow(1).Cursor(ui.CursorPointer).Label(label)
	if !active && b.Hovered() {
		bg = p.BgHover
		fg = p.Tx
	}
	b.Background(bg).Children(func() {
		if iconName != "" {
			widgets.Icon(c, iconName, 11.5, fg)
		}
		ui.Text(c, label).FontSize(11).TextColor(fg).SingleLine()
		if badge > 0 {
			ui.Box(c).Height(15).MinWidth(16).Padding(0, 4).Radius(8).Background(p.AccentSoft).Center().Shrink(0).Children(func() {
				ui.Text(c, fmt.Sprint(badge)).Font("monospace").FontSize(10).TextColor(p.Accent).SingleLine()
			})
		}
	})
	if b.Clicked() {
		onClick()
	}
}

func renderProjectScopeBadge(c *ui.Context, p theme.Palette, projName string, small bool) {
	h := float32(22)
	fs := float32(11.5)
	if small {
		h = 18
		fs = 10.5
	}
	ui.Row(c).Height(h).Padding(0, 7).Radius(5).Background(p.Yellow.Alpha(0.12)).Border(1, p.Yellow.Alpha(0.32)).
		AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
		widgets.Icon(c, "folder-git-2", 11.5, p.Yellow)
		ui.Text(c, i18n.L("项目级 · ", "Project · ")+projName).FontSize(fs).TextColor(p.Yellow).SingleLine()
	})
}

func renderProjInlineBadge(c *ui.Context, p theme.Palette) {
	ui.Box(c).Height(17).Padding(0, 5).Radius(4).Background(p.Yellow.Alpha(0.12)).Border(1, p.Yellow.Alpha(0.30)).
		Center().Shrink(0).Children(func() {
		ui.Text(c, i18n.L("项目", "Project")).FontSize(10.5).FontWeight(500).TextColor(p.Yellow).SingleLine()
	})
}

func renderRowMenuBar(c *ui.Context, p theme.Palette, s *state.AppState) {
	key := s.SettingsRowMenuKey
	dirty := s.Settings.IsModified(key)
	ui.Row(c).FillWidth().Padding(8, 18).Gap(8).Background(p.BgElev).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Line2).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, s.SettingsRowMenuTitle).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine()
		ui.Text(c, key).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine()
		ui.Spacer(c)
		if dirty {
			if widgets.Btn(c, p, widgets.BtnDefault, 24, "rotate-ccw", i18n.L("撤销修改", "Revert"), "").Clicked() {
				s.Settings.RevertOne(key)
				s.SettingsRowMenuKey = ""
			}
		}
		if widgets.Btn(c, p, widgets.BtnGhost, 24, "copy", i18n.L("复制设置 ID", "Copy ID"), "").Clicked() {
			c.WriteClipboard(key)
			s.Toast("ok", i18n.L("已复制设置 ID: ", "Copied setting ID: ")+key)
			s.SettingsRowMenuKey = ""
		}
		if widgets.Btn(c, p, widgets.BtnGhost, 24, "braces", i18n.L("复制为 JSON", "Copy as JSON"), "").Clicked() {
			b, _ := json.Marshal(s.Settings.Get(key))
			c.WriteClipboard(fmt.Sprintf("%q: %s", key, string(b)))
			s.Toast("ok", i18n.L("已复制 JSON 片段", "Copied JSON snippet"))
			s.SettingsRowMenuKey = ""
		}
		if widgets.Btn(c, p, widgets.BtnGhost, 24, "file-json", i18n.L("在 settings.json 中编辑", "Edit in settings.json"), "").Clicked() {
			openSettingsJSON(s)
		}
		if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 22, p.Tx3, false).Clicked() {
			s.SettingsRowMenuKey = ""
		}
	})
}

func renderFooterMoreBar(c *ui.Context, p theme.Palette, s *state.AppState) {
	ui.Row(c).FillWidth().Padding(8, 18).Gap(8).Background(p.BgElev).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Line2).AlignItems(ui.Center).Shrink(0).Children(func() {
		if widgets.Btn(c, p, widgets.BtnDefault, 24, "download", i18n.L("导出设置…", "Export Settings…"), "").Clicked() {
			raw, _ := s.Settings.ExportJSON()
			c.WriteClipboard(raw)
			s.SettingsMoreOpen = false
			s.Toast("ok", i18n.L("已导出非机密设置 JSON 到剪贴板（不含 API Key 与钥匙串机密）", "Exported non-secret settings JSON to clipboard"))
		}
		if widgets.Btn(c, p, widgets.BtnDefault, 24, "upload", i18n.L("导入设置…", "Import Settings…"), "").Clicked() {
			openSettingsJSON(s)
		}
		if widgets.Btn(c, p, widgets.BtnGhost, 24, "refresh-cw", i18n.L("在设备间同步设置…", "Sync Settings…"), "").Clicked() {
			s.SettingsMoreOpen = false
			s.Toast("info", i18n.L("应用级设置保存在 ~/.omni/settings.json，项目级设置保存在 .omni/settings.json 随仓库同步", "Global settings live in ~/.omni/settings.json; project settings sync via .omni/settings.json"))
		}
		ui.Spacer(c)
		if widgets.Btn(c, p, widgets.BtnDanger, 24, "rotate-ccw", i18n.L("恢复全部默认值", "Reset All Defaults"), "").Clicked() {
			s.Settings.ResetAllDefaults()
			s.SettingsMoreOpen = false
			s.Toast("info", i18n.L("已将全部设置恢复为默认值（点击「应用」或「确定」生效）", "Staged default values (click Apply or OK)"))
		}
		if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 22, p.Tx3, false).Clicked() {
			s.SettingsMoreOpen = false
		}
	})
}

func computeSearchHits(s *state.AppState, q string) map[string]int {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	hits := s.Settings.Search(q)
	if hits == nil {
		hits = map[string]int{}
	}
	for _, pm := range allPages {
		if strings.Contains(strings.ToLower(pm.Title+" "+pm.TitleEN+" "+pm.ID+" "+pm.Group+" "+pm.GroupEN), q) {
			hits[pm.ID]++
		}
	}
	return hits
}

/* ── Prototype Settings Card / Row Building Blocks ────────────────────────── */

// setPage renders prototype `.set-ph` (19px title + muted description).
func setPage(c *ui.Context, p theme.Palette, title, desc string) {
	ui.Column(c).FillWidth().Gap(4).Margin(0, 0, 2, 0).Children(func() {
		ui.Text(c, title).FontSize(19).FontWeight(600).TextColor(p.Tx)
		if desc != "" {
			ui.Text(c, desc).FontSize(12.5).TextColor(p.Tx2)
		}
	})
}

// setCard renders prototype `.set-group` = optional `.set-gh` header ABOVE the bordered `.set-card`.
func setCard(c *ui.Context, p theme.Palette, title, desc string, extra func(), body func()) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if title != "" || desc != "" || extra != nil {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(0, 2).Children(func() {
				if title != "" {
					ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(p.Tx).SingleLine()
				}
				if desc != "" {
					ui.Text(c, desc).FontSize(12).TextColor(p.Tx3).SingleLine().Ellipsis("…")
				}
				ui.Spacer(c)
				if extra != nil {
					extra()
				}
			})
		}
		ui.Column(c).FillWidth().Radius(10).Background(p.BgCard).Border(1, p.Line).Clip().Children(body)
	})
}

// setRow renders one prototype `.set-row` inside `.set-card`:
// Left: Title + subtle "⋯" button + optional Project badge + Description + subtle monospace setting key below.
// Right: Control.
func setRow(c *ui.Context, p theme.Palette, s *state.AppState, key, title, desc string, proj bool, last bool, control func()) {
	mod := key != "" && s.Settings.IsModified(key)
	q := strings.ToLower(strings.TrimSpace(s.SettingsSearch))
	isHit := q != "" && !strings.HasPrefix(q, "@") &&
		(strings.Contains(strings.ToLower(key), q) || strings.Contains(strings.ToLower(title), q) || strings.Contains(strings.ToLower(desc), q))

	row := ui.Row(c).FillWidth().Padding(12, 16).AlignItems(ui.Center).Gap(16)
	if !last {
		row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
	}
	if mod {
		row.Background(p.Accent.Alpha(0.06))
	} else if isHit {
		row.Background(p.Yellow.Alpha(0.09))
	}

	row.Children(func() {
		if mod {
			ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Width(2).Background(p.Accent)
		}
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.Tx)
				if proj {
					renderProjInlineBadge(c, p)
				}
				if key != "" {
					gear := ui.ButtonBase(c).Size(20, 20).Radius(5).Center().Cursor(ui.CursorPointer).Label(i18n.L("更多操作 ", "More ") + key)
					gCol := p.Tx3.Alpha(0.55)
					if mod {
						gCol = p.Accent
					}
					if gear.Hovered() {
						gear.Background(p.BgHover)
						gCol = p.Tx
					}
					gear.Children(func() {
						widgets.Icon(c, "ellipsis", 12, gCol)
					})
					if gear.Clicked() {
						if s.SettingsRowMenuKey == key {
							s.SettingsRowMenuKey = ""
						} else {
							s.SettingsRowMenuKey = key
							s.SettingsRowMenuTitle = title
							s.SettingsMoreOpen = false
						}
					}
				}
			})
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(p.Tx3)
			}
			if key != "" {
				ui.Text(c, key).Font("monospace").FontSize(11).TextColor(p.Tx3.Alpha(0.75))
			}
		})
		ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(control)
	})
}

func setBoolRow(c *ui.Context, p theme.Palette, s *state.AppState, key, title, desc string, proj, last bool) {
	setRow(c, p, s, key, title, desc, proj, last, func() {
		v, _ := s.Settings.Get(key).(bool)
		next := widgets.ToggleSwitch(c, p, v, title)
		if next != v {
			s.Settings.Set(key, next)
		}
	})
}

func setSelectRow(c *ui.Context, p theme.Palette, s *state.AppState, key, title, desc string, proj, last bool, width float32, opts []widgets.SelectOption) {
	setRow(c, p, s, key, title, desc, proj, last, func() {
		cur := fmt.Sprint(s.Settings.Get(key))
		next := widgets.Select(c, p, cur, width, opts, title)
		if next != cur {
			s.Settings.Set(key, next)
		}
	})
}

func setSegRow(c *ui.Context, p theme.Palette, s *state.AppState, key, title, desc string, proj, last bool, items []widgets.SegItem) {
	setRow(c, p, s, key, title, desc, proj, last, func() {
		cur := fmt.Sprint(s.Settings.Get(key))
		next := widgets.Segmented(c, p, cur, 24, items, false)
		if next != cur {
			s.Settings.Set(key, next)
		}
	})
}

func setInputRow(c *ui.Context, p theme.Palette, s *state.AppState, key, title, desc string, proj, last bool, width float32, mono bool, suffix string) {
	setRow(c, p, s, key, title, desc, proj, last, func() {
		val := fmt.Sprint(s.Settings.Get(key))
		if widgets.InputBox(c, p, &val, "", width, mono, title) {
			s.Settings.Set(key, val)
		}
		if suffix != "" {
			ui.Text(c, suffix).FontSize(12).TextColor(p.Tx3).SingleLine()
		}
	})
}

// setChipsRow renders prototype `.chips` (comma-separated monospace tags with optional green/red tone).
func setChipsRow(c *ui.Context, p theme.Palette, s *state.AppState, key, title, desc string, proj, last bool, tone string) {
	setRow(c, p, s, key, title, desc, proj, last, func() {
		raw := fmt.Sprint(s.Settings.Get(key))
		parts := strings.Split(raw, ",")
		fg, border, bg := p.Tx2, p.Line2, p.BgHover
		switch tone {
		case "ok":
			fg, border, bg = p.Green, p.Green.Alpha(0.35), p.Green.Alpha(0.10)
		case "err":
			fg, border, bg = p.Red, p.Red.Alpha(0.35), p.Red.Alpha(0.10)
		}
		ui.Row(c).MaxWidth(340).Gap(5).Wrap().Justify(ui.End).Children(func() {
			for _, rawPart := range parts {
				tok := strings.TrimSpace(rawPart)
				if tok == "" {
					continue
				}
				ui.Box(c).Height(22).Padding(0, 7).Radius(5).Background(bg).Border(1, border).Center().Shrink(0).Children(func() {
					ui.Text(c, tok).Font("monospace").FontSize(11).TextColor(fg).SingleLine()
				})
			}
			addBtn := ui.ButtonBase(c).Height(22).Padding(0, 7).Radius(5).Border(1, p.Line2).Center().Cursor(ui.CursorPointer).Label(i18n.L("添加 ", "Add ") + title)
			if addBtn.Hovered() {
				addBtn.Background(p.BgHover)
			}
			addBtn.Children(func() {
				ui.Text(c, i18n.L("+ 添加", "+ Add")).FontSize(11).TextColor(p.Tx2).SingleLine()
			})
			if addBtn.Clicked() {
				s.Toast("info", i18n.L("可在 settings.json 中编辑列表：", "Edit list in settings.json: ")+key)
			}
		})
	})
}

func setAlwaysChip(c *ui.Context, p theme.Palette, ok bool, text string) {
	if text == "" {
		text = i18n.L("始终", "Always")
	}
	fg, bg := p.Tx2, p.BgHover
	if ok {
		fg, bg = p.Green, p.Green.Alpha(0.14)
	}
	widgets.Chip(c, p, "", text, fg, bg)
}

func setNote(c *ui.Context, p theme.Palette, iconName, text string) {
	ui.Row(c).FillWidth().Padding(10, 12).Radius(9).Background(p.BgElev).Border(1, p.Line).
		AlignItems(ui.Center).Gap(8).Children(func() {
		widgets.Icon(c, iconName, 14, p.Tx3)
		ui.Text(c, text).FontSize(12).TextColor(p.Tx2).Grow(1)
	})
}

func simpleOpts(vals ...string) []widgets.SelectOption {
	out := make([]widgets.SelectOption, len(vals))
	for i, v := range vals {
		out[i] = widgets.SelectOption{Value: v, Label: v}
	}
	return out
}

func renderSettingsJSONModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 640, 520, "settings.json", func() {
		ui.Row(c).Height(44).FillWidth().Padding(0, 14).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "file-json", 15, p.Accent)
			ui.Text(c, "settings.json").FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.Text(c, i18n.L("~/.omni/settings.json · 保存后立即生效", "~/.omni/settings.json · Applies immediately")).FontSize(11.5).TextColor(p.Tx3).Grow(1)
			if widgets.IconBtn(c, p, "x", i18n.L("返回设置", "Back to Settings"), 24, p.Tx2, false).Clicked() {
				s.Modal = state.ModalSettings
			}
		})
		ui.Column(c).Grow(1).FillWidth().Padding(12, 14).Gap(8).Children(func() {
			if s.SettingsJSONErr != "" {
				ui.Row(c).FillWidth().Padding(6, 10).Radius(6).Background(p.Red.Alpha(0.12)).Border(1, p.Red.Alpha(0.35)).Gap(6).AlignItems(ui.Center).Children(func() {
					widgets.Icon(c, "triangle-alert", 13, p.Red)
					ui.Text(c, s.SettingsJSONErr).FontSize(12).TextColor(p.Red)
				})
			}
			ui.TextArea(c, &s.SettingsJSONBuf).Font("monospace").FontSize(12).Grow(1).FillWidth().Label("settings.json")
		})
		ui.Row(c).Height(46).FillWidth().Padding(0, 14).Gap(8).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "copy", i18n.L("复制全部", "Copy All"), "").Clicked() {
				c.WriteClipboard(s.SettingsJSONBuf)
				s.Toast("ok", i18n.L("已复制 settings.json", "Copied settings.json"))
			}
			ui.Spacer(c)
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "", i18n.L("取消", "Cancel"), "").Clicked() {
				s.Modal = state.ModalSettings
			}
			if widgets.Btn(c, p, widgets.BtnPrimary, 26, "check", i18n.L("校验并保存", "Validate & Save"), "").Clicked() {
				if err := s.Settings.ImportJSON(s.SettingsJSONBuf); err != nil {
					s.SettingsJSONErr = err.Error()
				} else {
					s.Settings.Apply()
					s.SettingsJSONErr = ""
					s.Modal = state.ModalSettings
					s.Toast("ok", i18n.L("已校验并保存 settings.json", "Validated and saved settings.json"))
				}
			}
		})
	})
	if closed {
		s.Modal = state.ModalSettings
	}
}

func pageByID(id string) pageMeta {
	for _, pm := range allPages {
		if pm.ID == id {
			return pm
		}
	}
	return allPages[0]
}
