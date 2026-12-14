package extensions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// View renders the Skills Marketplace, Installed Agent Skills, and MCP Servers manager.
func View(c *ui.Context, p theme.Palette, s *state.AppState) {
	if s.ExtTab != "market" && s.ExtTab != "skills" && s.ExtTab != "mcp" && s.ExtTab != "subagents" {
		s.ExtTab = "market"
	}
	if len(s.SkillMarkets) == 0 {
		s.InitSkillMarketplace()
	}
	subagents := s.AvailableSubagents()

	ui.Column(c).Fill().Background(p.Bg).Children(func() {
		// View Header (compact, wrap-safe at both split and full widths)
		ui.Row(c).MinHeight(54).FillWidth().Padding(8, 16).Gap(8).Wrap().
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "sparkles", 17, p.Accent)
			ui.Text(c, i18n.L("技能与 MCP", "Skills & MCP")).FontSize(14.5).FontWeight(600).TextColor(p.Tx).SingleLine()

			tabBtn := func(id, icon, label string, cnt int) {
				active := s.ExtTab == id
				b := ui.ButtonBase(c).Height(28).Padding(0, 9).Radius(7).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(label)
				fg := p.Tx2
				if active {
					b.Background(p.BgActive)
					fg = p.Tx
				} else if b.Hovered() {
					b.Background(p.BgHover)
					fg = p.Tx
				}
				b.Children(func() {
					widgets.Icon(c, icon, 13.5, fg)
					ui.Text(c, label).FontSize(12.5).TextColor(fg).SingleLine()
					ui.Box(c).Height(17).MinWidth(17).Padding(0, 4).Radius(8.5).Background(p.BgHover).Center().Children(func() {
						ui.Text(c, fmt.Sprint(cnt)).FontSize(10).TextColor(p.Tx2).SingleLine()
					})
				})
				if b.Clicked() {
					s.ExtTab = id
				}
			}
			tabBtn("market", "store", i18n.L("技能市场", "Marketplace"), len(s.MarketSkills))
			tabBtn("skills", "sparkles", i18n.L("Agent 技能", "Agent Skills"), len(s.Skills))
			tabBtn("mcp", "plug", i18n.L("MCP 服务器", "MCP Servers"), len(s.MCPServers))
			tabBtn("subagents", "users", i18n.L("子代理", "Subagents"), len(subagents))

			ui.Spacer(c)

			switch s.ExtTab {
			case "subagents":
				if widgets.IconBtn(c, p, "refresh-cw", i18n.L("重新扫描 .omni/agents 与 .claude/agents", "Rescan .omni/agents & .claude/agents"), 26, p.Tx2, false).Clicked() {
					s.RefreshSubagents()
					s.Toast("ok", i18n.L("已刷新子代理列表", "Refreshed subagent definitions"))
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", i18n.L("新建子代理", "New Subagent"), "").Clicked() {
					s.OpenNewSubagentModal()
				}
			case "market":
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "plus", i18n.L("新建技能", "New Skill"), "").Clicked() {
					s.OpenNewSkillModal()
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "store", i18n.L("自定义市场", "Custom Market"), "").Clicked() {
					s.OpenAddSkillMarketModal()
				}
			case "skills":
				if widgets.IconBtn(c, p, "scan-search", i18n.L("扫描本机 SKILL.md 目录", "Scan Local SKILL.md Directories"), 26, p.Tx2, false).Clicked() {
					s.ScanLocalSkills()
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "store", i18n.L("逛市场", "Marketplace"), "").Clicked() {
					s.ExtTab = "market"
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", i18n.L("新建技能", "New Skill"), "").Clicked() {
					s.OpenNewSkillModal()
				}
			default:
				if widgets.IconBtn(c, p, "scan-search", i18n.L("扫描本机 MCP 配置 (~/.claude.json / .mcp.json)", "Scan Local MCP Configs"), 26, p.Tx2, false).Clicked() {
					s.ScanLocalMCP()
				}
				if widgets.IconBtn(c, p, "file-json", i18n.L("从 JSON 批量导入 MCP", "Import MCP JSON"), 26, p.Tx2, false).Clicked() {
					s.OpenNewMCPModal("json")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", i18n.L("添加 MCP", "Add MCP"), "").Clicked() {
					s.OpenNewMCPModal("form")
				}
			}
		})

		// Body
		switch s.ExtTab {
		case "market":
			renderSkillMarket(c, p, s)
		case "mcp":
			renderMCP(c, p, s)
		case "subagents":
			renderSubagents(c, p, s)
		default:
			renderSkills(c, p, s)
		}
	})
	if s.SubagentModalOpen {
		renderNewSubagentModal(c, p, s)
	}
}

/* ── Skills Marketplace (Built-in + Custom Registries + One-Click Install) ── */

func marketSourceIcon(kind string) string {
	switch kind {
	case "local":
		return "folder-open"
	case "github":
		return "git-branch"
	case "url":
		return "globe"
	default:
		return "store"
	}
}

func renderSkillMarket(c *ui.Context, p theme.Palette, s *state.AppState) {
	if s.MarketInstallScope == "" {
		s.MarketInstallScope = "全局"
	}

	// Build enabled map & filter market skills
	enabledSrc := map[string]bool{}
	for _, m := range s.SkillMarkets {
		if m.Enabled {
			enabledSrc[m.ID] = true
		}
	}
	q := strings.ToLower(strings.TrimSpace(s.ExtSearch))
	var filtered []*state.MarketSkill
	for _, sk := range s.MarketSkills {
		if !enabledSrc[sk.MarketID] {
			continue
		}
		if s.MarketFilterSource != "" && sk.MarketID != s.MarketFilterSource {
			continue
		}
		if s.MarketFilterCat != "" && sk.Category != s.MarketFilterCat {
			continue
		}
		if q != "" {
			hay := strings.ToLower(sk.Name + " " + sk.Slug + " " + sk.Desc + " " + sk.Category + " " + sk.Author + " " + sk.MarketName + " " + strings.Join(sk.Tags, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, sk)
	}

	categories := s.MarketCategories()

	ui.Scroll(c).Grow(1).FillWidth().Padding(16, 20).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(1040).Gap(12).Children(func() {
				// Top Marketplace Sources & Install Scope Bar
				ui.Column(c).FillWidth().Padding(12, 14).Radius(10).Background(p.BgCard).Border(1, p.Line).Gap(9).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
						widgets.Icon(c, "store", 14.5, p.Accent)
						ui.Text(c, i18n.L("技能市场源", "Skill Registries")).FontSize(13).FontWeight(600).TextColor(p.Tx)
						ui.Text(c, fmt.Sprintf(i18n.L("%d 个市场 · %d 个可安装技能", "%d registries · %d skills"), len(s.SkillMarkets), len(s.MarketSkills))).
							FontSize(11.5).TextColor(p.Tx3)
						ui.Spacer(c)
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Text(c, i18n.L("一键安装位置：", "Install to:")).FontSize(11.5).TextColor(p.Tx3).SingleLine()
							s.MarketInstallScope = widgets.Segmented(c, p, s.MarketInstallScope, 24, []widgets.SegItem{
								{ID: "全局", Label: i18n.L("全局", "Global")},
								{ID: "项目", Label: i18n.L("当前项目", "Project")},
							}, false)
						})
					})

					// Registry source pills (built-in + custom markets with sync/edit/remove)
					ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
						if widgets.Pill(c, p, "layers", fmt.Sprintf(i18n.L("全部市场 (%d)", "All (%d)"), len(s.MarketSkills)), s.MarketFilterSource == "").Clicked() {
							s.MarketFilterSource = ""
						}
						for _, m := range s.SkillMarkets {
							src := m
							c.Key("mkt-src-" + src.ID)
							active := s.MarketFilterSource == src.ID
							bg, bd, fg := p.BgInput, p.Line, p.Tx2
							if active {
								bg, bd, fg = p.AccentSoft, p.Accent.Alpha(0.65), p.Accent
							}
							ui.Row(c).Height(26).Padding(0, 6, 0, 8).Radius(7).Background(bg).Border(1, bd).
								AlignItems(ui.Center).Gap(5).Children(func() {
								selBtn := ui.ButtonBase(c).Height(24).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("筛选市场 " + src.Name)
								selBtn.Children(func() {
									widgets.Icon(c, marketSourceIcon(src.Kind), 12.5, fg)
									ui.Text(c, src.Name).FontSize(11.5).FontWeight(500).TextColor(fg).SingleLine()
									ui.Box(c).Height(16).MinWidth(16).Padding(0, 4).Radius(8).Background(p.BgHover).Center().Children(func() {
										ui.Text(c, fmt.Sprint(src.SkillCount)).FontSize(10).TextColor(p.Tx2).SingleLine()
									})
								})
								if selBtn.Clicked() {
									if active {
										s.MarketFilterSource = ""
									} else {
										s.MarketFilterSource = src.ID
									}
								}
								if !src.Builtin {
									if widgets.IconBtn(c, p, "refresh-cw", i18n.L("重新同步该市场", "Sync Registry"), 19, p.Tx3, false).Clicked() {
										_ = s.SyncSkillMarket(src.ID)
									}
									if widgets.IconBtn(c, p, "pencil", i18n.L("编辑自定义市场", "Edit Registry"), 19, p.Tx3, false).Clicked() {
										s.OpenEditSkillMarketModal(src.ID)
									}
									if widgets.IconBtn(c, p, "trash-2", i18n.L("移除自定义市场", "Remove Registry"), 19, p.Tx3, false).Clicked() {
										s.RemoveSkillMarket(src.ID)
									}
								}
							})
						}
						if widgets.Btn(c, p, widgets.BtnGhost, 26, "plus", i18n.L("添加自定义市场", "Add Registry"), "").Clicked() {
							s.OpenAddSkillMarketModal()
						}
					})
				})

				// Category Filter Pills + Search Input Row
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
					ui.Row(c).Grow(1).MinWidth(220).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
						if widgets.Pill(c, p, "", i18n.L("全部分类", "All"), s.MarketFilterCat == "").Clicked() {
							s.MarketFilterCat = ""
						}
						for _, cat := range categories {
							ct := cat
							if widgets.Pill(c, p, "", ct, s.MarketFilterCat == ct).Clicked() {
								if s.MarketFilterCat == ct {
									s.MarketFilterCat = ""
								} else {
									s.MarketFilterCat = ct
								}
							}
						}
					})
					ui.Box(c).Width(220).Shrink(0).Children(func() {
						widgets.SearchBox(c, p, &s.ExtSearch, i18n.L("搜索技能、标签或作者…", "Search marketplace skills…"), 26)
					})
				})

				// Market Skill Cards Grid
				if len(filtered) == 0 {
					ui.Column(c).FillWidth().Padding(32).Radius(11).Background(p.BgCard).Border(1, p.Line).Center().Gap(10).Children(func() {
						widgets.Icon(c, "store", 28, p.Tx3)
						ui.Text(c, i18n.L("未找到匹配的技能", "No Matching Marketplace Skills")).FontSize(14).FontWeight(600).TextColor(p.Tx)
						ui.Text(c, i18n.L("可清除筛选条件、添加自定义市场，或直接手动创建技能", "Try clearing filters, adding a custom marketplace, or creating a skill manually")).FontSize(12).TextColor(p.Tx3)
						ui.Row(c).Gap(8).Margin(4, 0, 0, 0).Children(func() {
							if s.ExtSearch != "" || s.MarketFilterCat != "" || s.MarketFilterSource != "" {
								if widgets.Btn(c, p, widgets.BtnDefault, 28, "x", i18n.L("重置筛选", "Reset Filters"), "").Clicked() {
									s.ExtSearch = ""
									s.MarketFilterCat = ""
									s.MarketFilterSource = ""
								}
							}
							if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("添加自定义市场", "Add Custom Market"), "").Clicked() {
								s.OpenAddSkillMarketModal()
							}
						})
					})
					return
				}

				ui.Row(c).FillWidth().Gap(10).Wrap().AlignItems(ui.Stretch).Children(func() {
					for _, ms := range filtered {
						item := ms
						c.Key("mskill-" + item.ID)
						installed := s.IsMarketSkillInstalled(item.Slug)
						iconName := item.Icon
						if iconName == "" {
							iconName = "sparkles"
						}

						borderCol := p.Line
						if installed != nil {
							borderCol = p.Green.Alpha(0.35)
						}

						ui.Column(c).MinWidth(380).Grow(1).Padding(13, 15).Radius(10).Background(p.BgCard).Border(1, borderCol).Gap(8).Children(func() {
							// Card Header: Icon + Name + Category + Version/Downloads
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Box(c).Size(28, 28).Radius(7).Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.28)).Center().Shrink(0).Children(func() {
									widgets.Icon(c, iconName, 14, p.Accent)
								})
								ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
									ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
										ui.Text(c, item.Name).Font("monospace").FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
										if item.Version != "" {
											ui.Text(c, "v"+strings.TrimPrefix(item.Version, "v")).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine()
										}
									})
									ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
										ui.Text(c, item.MarketName).FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
										if item.Downloads != "" {
											ui.Text(c, "· "+item.Downloads).FontSize(10.5).TextColor(p.Tx3).SingleLine()
										}
									})
								})
								if item.Category != "" {
									widgets.Chip(c, p, "", item.Category, p.Tx2, p.BgHover)
								}
							})

							// Card Description
							ui.Text(c, item.Desc).FontSize(12).TextColor(p.Tx2)

							// Tags strip
							if len(item.Tags) > 0 {
								ui.Row(c).FillWidth().Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
									for _, tg := range item.Tags {
										widgets.Tag(c, p, tg, p.Tx3, p.Line, p.BgInput)
									}
								})
							}

							ui.Spacer(c)

							// Card Footer: /<slug> command + Preview + One-Click Install / Installed
							ui.Row(c).FillWidth().Padding(6, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
								AlignItems(ui.Center).Gap(6).Children(func() {
								ui.Text(c, "/"+item.Slug).Font("monospace").FontSize(11).TextColor(p.Accent).SingleLine().Ellipsis("…")
								ui.Spacer(c)
								if widgets.Btn(c, p, widgets.BtnGhost, 24, "eye", i18n.L("预览", "Preview"), "").Clicked() {
									s.MarketPreviewSkill = item
									s.Modal = state.ModalSkillPreview
								}
								if installed != nil {
									widgets.Chip(c, p, "circle-check", i18n.L("已安装", "Installed"), p.Green, p.Green.Alpha(0.14))
									if widgets.IconBtn(c, p, "trash-2", i18n.L("卸载该技能", "Uninstall Skill"), 24, p.Tx3, false).Clicked() {
										s.UninstallMarketSkill(item.Slug)
									}
								} else {
									if widgets.Btn(c, p, widgets.BtnPrimary, 24, "download", i18n.L("一键安装", "Install"), "").Clicked() {
										_, _ = s.InstallMarketSkill(item.ID, s.MarketInstallScope)
									}
								}
							})
						})
					}
				})
			})
		})
	})
}

/* ── Installed Agent Skills Tab ───────────────────────────────────────────── */

func renderSkills(c *ui.Context, p theme.Palette, s *state.AppState) {
	q := strings.ToLower(strings.TrimSpace(s.ExtSearch))
	var list []*state.Skill
	for _, sk := range s.Skills {
		if q != "" && !strings.Contains(strings.ToLower(sk.Name+" "+sk.Desc+" "+sk.Source+" "+sk.Scope+" "+sk.Category), q) {
			continue
		}
		list = append(list, sk)
	}

	ui.Scroll(c).Grow(1).FillWidth().Padding(18, 20).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(960).Gap(12).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
					ui.Text(c, i18n.L("已安装技能以目录包（SKILL.md）形式按全局 / 团队 / 项目作用域自动注入所有接入的 CLI 与 API Agent。",
						"Installed skills (SKILL.md packages) are injected into all connected CLI and API Agents by scope.")).
						FontSize(12.5).TextColor(p.Tx2).Grow(1)
					ui.Box(c).Width(200).Shrink(0).Children(func() {
						widgets.SearchBox(c, p, &s.ExtSearch, i18n.L("搜索已安装技能…", "Search installed skills…"), 26)
					})
				})

				if len(list) == 0 {
					ui.Column(c).FillWidth().Padding(32).Radius(11).Background(p.BgCard).Border(1, p.Line).Center().Gap(10).Children(func() {
						widgets.Icon(c, "sparkles", 28, p.Tx3)
						if len(s.Skills) == 0 {
							ui.Text(c, i18n.L("尚未安装 Agent 技能", "No Agent Skills Installed")).FontSize(14).FontWeight(600).TextColor(p.Tx)
							ui.Text(c, i18n.L("可前往「技能市场」一键安装精选技能或接入自定义市场，也可以手动新建或扫描本机目录",
								"Install curated skills from the Marketplace, add a custom registry, create your own SKILL.md, or scan local directories")).FontSize(12).TextColor(p.Tx3)
							ui.Row(c).Gap(8).Wrap().Justify(ui.Center).Margin(4, 0, 0, 0).Children(func() {
								if widgets.Btn(c, p, widgets.BtnPrimary, 28, "store", i18n.L("浏览技能市场", "Browse Marketplace"), "").Clicked() {
									s.ExtTab = "market"
								}
								if widgets.Btn(c, p, widgets.BtnDefault, 28, "plus", i18n.L("新建技能", "New Skill"), "").Clicked() {
									s.OpenNewSkillModal()
								}
								if widgets.Btn(c, p, widgets.BtnDefault, 28, "scan-search", i18n.L("扫描本机技能", "Scan Local Skills"), "").Clicked() {
									s.ScanLocalSkills()
								}
							})
						} else {
							ui.Text(c, i18n.L("未找到匹配的技能", "No matching skills")).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
						}
					})
					return
				}

				ui.Column(c).FillWidth().Gap(10).Children(func() {
					for _, sk := range list {
						item := sk
						c.Key("skill-" + item.ID)
						ui.Column(c).FillWidth().Padding(13, 15).Radius(10).Background(p.BgCard).Border(1, p.Line).Gap(7).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Wrap().Children(func() {
								ui.Box(c).Size(24, 24).Radius(6).Background(p.AccentSoft).Center().Shrink(0).Children(func() {
									widgets.Icon(c, "sparkles", 13.5, p.Accent)
								})
								ui.Text(c, item.Name).Font("monospace").FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
								if item.Category != "" {
									widgets.Chip(c, p, "", item.Category, p.Accent, p.AccentSoft)
								}
								widgets.Chip(c, p, "", item.Scope, p.Tx2, p.BgHover)
								if item.Version != "" {
									widgets.Tag(c, p, "v"+strings.TrimPrefix(item.Version, "v"), p.Tx3, p.Line, p.BgInput)
								}
								ui.Spacer(c)
								if widgets.IconBtn(c, p, "pencil", i18n.L("编辑技能", "Edit Skill"), 22, p.Tx3, false).Clicked() {
									s.OpenEditSkillModal(item.ID)
								}
								if item.Source != "" && canOpenSkillFile(s, item.Source) {
									if widgets.IconBtn(c, p, "file-code", i18n.L("在编辑器中打开 SKILL.md", "Open SKILL.md in Editor"), 22, p.Tx3, false).Clicked() {
										openSkillInEditor(s, item)
									}
								}
								if widgets.IconBtn(c, p, "trash-2", i18n.L("卸载 / 删除技能", "Delete Skill"), 22, p.Tx3, false).Clicked() {
									s.DeleteSkill(item.ID)
								}
								item.Enabled = widgets.ToggleSwitch(c, p, item.Enabled, i18n.L("启用技能 ", "Enable Skill ")+item.Name)
							})
							if item.Desc != "" {
								ui.Text(c, item.Desc).FontSize(12.5).TextColor(p.Tx2)
							}
							if item.Source != "" {
								ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
									widgets.Icon(c, "file-text", 12, p.Tx3)
									ui.Text(c, item.Source).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
								})
							}
						})
					}
				})
			})
		})
	})
}

func canOpenSkillFile(s *state.AppState, src string) bool {
	if strings.HasPrefix(src, ".omni/") || strings.HasPrefix(src, ".claude/") || strings.HasPrefix(src, ".agents/") {
		if pr := s.ActiveProject(); pr != nil && pr.DiskBacked && pr.Path != "" {
			_, err := os.Stat(filepath.Join(pr.Path, filepath.FromSlash(src)))
			return err == nil
		}
	}
	return false
}

func openSkillInEditor(s *state.AppState, sk *state.Skill) {
	if pr := s.ActiveProject(); pr != nil && pr.DiskBacked {
		s.OpenFile(sk.Source, 1)
		s.View = "thread"
	}
}

func renderMCP(c *ui.Context, p theme.Palette, s *state.AppState) {
	q := strings.ToLower(strings.TrimSpace(s.ExtSearch))
	var list []*state.MCPServer
	for _, m := range s.MCPServers {
		if q != "" && !strings.Contains(strings.ToLower(m.Name+" "+m.Transport+" "+m.Command+" "+m.URL+" "+m.Scope), q) {
			continue
		}
		list = append(list, m)
	}

	ui.Scroll(c).Grow(1).FillWidth().Padding(18, 20).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(960).Gap(12).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
					ui.Text(c, i18n.L("所有接入的模型（官方 CLI 与自定义 API）共享已启用的 MCP 服务器工具，并统一经过策略网关。",
						"Enabled MCP servers are shared across all connected CLI and custom API models via the Policy Gateway.")).
						FontSize(12.5).TextColor(p.Tx2).Grow(1)
					ui.Box(c).Width(200).Shrink(0).Children(func() {
						widgets.SearchBox(c, p, &s.ExtSearch, i18n.L("搜索 MCP 服务器…", "Search MCP…"), 26)
					})
				})

				if len(list) == 0 {
					ui.Column(c).FillWidth().Padding(32).Radius(11).Background(p.BgCard).Border(1, p.Line).Center().Gap(10).Children(func() {
						widgets.Icon(c, "plug", 28, p.Tx3)
						if len(s.MCPServers) == 0 {
							ui.Text(c, i18n.L("尚未配置 MCP 服务器", "No MCP Servers Configured")).FontSize(14).FontWeight(600).TextColor(p.Tx)
							ui.Text(c, i18n.L("支持添加 stdio / HTTP / SSE 服务器、粘贴 Claude/Cursor mcpServers JSON 批量导入，或自动扫描本机配置",
								"Add stdio / HTTP / SSE servers, import standard mcpServers JSON, or scan local Claude/Cursor configs")).FontSize(12).TextColor(p.Tx3)
							ui.Row(c).Gap(8).Wrap().Justify(ui.Center).Margin(4, 0, 0, 0).Children(func() {
								if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("添加 MCP 服务器", "Add MCP Server"), "").Clicked() {
									s.OpenNewMCPModal("form")
								}
								if widgets.Btn(c, p, widgets.BtnDefault, 28, "file-json", i18n.L("从 JSON 导入", "Import JSON"), "").Clicked() {
									s.OpenNewMCPModal("json")
								}
								if widgets.Btn(c, p, widgets.BtnDefault, 28, "scan-search", i18n.L("扫描本机配置", "Scan Local"), "").Clicked() {
									s.ScanLocalMCP()
								}
							})
						} else {
							ui.Text(c, i18n.L("未找到匹配的 MCP 服务器", "No matching MCP servers")).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
						}
					})
					return
				}

				// Responsive MCP Server Cards (crisp at both split 520px and full 1200px widths)
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					for _, m := range list {
						srv := m
						c.Key("mcp-" + srv.ID)
						ui.Column(c).FillWidth().Padding(13, 15).Radius(10).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
							// Row 1: Icon + Name + Status badge + Actions + Toggle
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Wrap().Children(func() {
								ui.Box(c).Size(26, 26).Radius(7).Background(p.AccentSoft).Center().Shrink(0).Children(func() {
									widgets.Icon(c, "plug", 14, p.Accent)
								})
								ui.Text(c, srv.Name).FontSize(13.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
								switch srv.Status {
								case "connected":
									widgets.Chip(c, p, "", i18n.L("已连接", "Connected"), p.Green, p.Green.Alpha(0.14))
								case "auth":
									widgets.Chip(c, p, "", i18n.L("需授权", "Auth"), p.Yellow, p.Yellow.Alpha(0.15))
								case "error":
									widgets.Chip(c, p, "", i18n.L("异常", "Error"), p.Red, p.Red.Alpha(0.14))
								default:
									widgets.Chip(c, p, "", i18n.L("已停止", "Stopped"), p.Tx3, p.BgHover)
								}
								ui.Spacer(c)
								ui.Row(c).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
									if srv.Status == "auth" {
										if widgets.IconBtn(c, p, "key-round", i18n.L("完成 OAuth 授权", "Authorize OAuth"), 24, p.Yellow, false).Clicked() {
											srv.Status = "connected"
											srv.StatusMsg = i18n.L("OAuth 已授权", "Authorized")
											s.Toast("ok", i18n.L("已完成 ", "Authorized ")+srv.Name+" OAuth (omni://oauth/callback)")
										}
									}
									if widgets.IconBtn(c, p, "refresh-cw", i18n.L("测试连接并刷新工具列表", "Test & Refresh Tools"), 24, p.Tx3, false).Clicked() {
										s.TestMCPServer(srv.ID)
										if srv.Status == "connected" {
											s.Toast("ok", srv.Name+": "+srv.StatusMsg)
										} else if srv.StatusMsg != "" {
											s.Toast("warn", srv.Name+": "+srv.StatusMsg)
										}
									}
									if widgets.IconBtn(c, p, "pencil", i18n.L("编辑 MCP 配置", "Edit MCP Server"), 24, p.Tx3, false).Clicked() {
										s.OpenEditMCPModal(srv.ID)
									}
									if widgets.IconBtn(c, p, "trash-2", i18n.L("删除 MCP 服务器", "Delete MCP Server"), 24, p.Tx3, false).Clicked() {
										s.DeleteMCPServer(srv.ID)
									}
									prev := srv.Enabled
									srv.Enabled = widgets.ToggleSwitch(c, p, srv.Enabled, i18n.L("启用 ", "Enable ")+srv.Name)
									if srv.Enabled != prev {
										s.TestMCPServer(srv.ID)
									}
								})
							})

							// Row 2: Transport + Tools + Scope + Endpoint command/URL
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(7).Wrap().Children(func() {
								widgets.Tag(c, p, srv.Transport, p.Accent, p.Accent.Alpha(0.35), p.AccentWeak)
								widgets.Tag(c, p, fmt.Sprintf(i18n.L("%d 个工具", "%d tools"), srv.Tools), p.Tx2, p.Line, p.BgHover)
								widgets.Chip(c, p, "", srv.Scope, p.Tx2, p.BgHover)
								endpoint := srv.URL
								if strings.EqualFold(srv.Transport, "stdio") {
									endpoint = strings.TrimSpace(srv.Command + " " + srv.Args)
								}
								if endpoint != "" {
									ui.Text(c, endpoint).Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
								}
							})

							if srv.Status == "error" && srv.StatusMsg != "" {
								ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
									widgets.Icon(c, "triangle-alert", 12, p.Red)
									ui.Text(c, srv.StatusMsg).FontSize(11.5).TextColor(p.Red).SingleLine().Ellipsis("…")
								})
							}
						})
					}
				})
			})
		})
	})
}
