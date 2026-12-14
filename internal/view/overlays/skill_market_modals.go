package overlays

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

/* ── Add / Edit Custom Skills Marketplace Modal ───────────────────────────── */

func addSkillMarketModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	editing := s.MarketEditID != ""
	title := i18n.L("添加自定义技能市场", "Add Custom Skills Marketplace")
	if editing {
		title = i18n.L("编辑自定义技能市场", "Edit Custom Skills Marketplace")
	}
	if s.MarketDraftKind == "" {
		s.MarketDraftKind = "url"
	}

	closed := widgets.ModalShell(c, p, 600, 0, title, func() {
		ui.Column(c).FillWidth().MaxHeight(720).Children(func() {
			// Framed Header
			ui.Row(c).FillWidth().Padding(14, 16, 12, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
				ui.Box(c).Size(30, 30).Radius(8).Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.35)).
					Center().Shrink(0).Children(func() {
					widgets.Icon(c, "store", 15, p.Accent)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(p.Tx).SingleLine()
					ui.Text(c, i18n.L("支持 HTTP JSON 源、GitHub 仓库或本地目录，同步后即可一键安装技能",
						"Connect an HTTP JSON registry, GitHub repo, or local skills directory")).
						FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
				})
				if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 26, p.Tx3, false).Clicked() {
					s.Modal = state.ModalNone
				}
			})

			// Scrollable Body
			ui.Scroll(c).FillWidth().MaxHeight(520).Padding(14, 16).Children(func() {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					// Source Type Card
					ui.Column(c).FillWidth().Padding(12, 14).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(10).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(c, i18n.L("市场源类型", "Source Type")).FontSize(12).FontWeight(600).TextColor(p.Tx)
							ui.Spacer(c)
							prevKind := s.MarketDraftKind
							s.MarketDraftKind = widgets.Segmented(c, p, s.MarketDraftKind, 26, []widgets.SegItem{
								{ID: "url", Icon: "globe", Label: i18n.L("HTTP JSON", "HTTP JSON")},
								{ID: "github", Icon: "git-branch", Label: "GitHub"},
								{ID: "local", Icon: "folder-open", Label: i18n.L("本地目录 / 文件", "Local Path")},
							}, false)
							if s.MarketDraftKind != prevKind {
								s.MarketDraftErr = ""
								s.MarketDraftStatus = ""
								s.MarketDraftOK = false
							}
						})

						// Name
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Text(c, i18n.L("市场名称（留空自动识别）", "Marketplace Name (auto-detected if empty)")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
							ui.TextInput(c, &s.MarketDraftName).Placeholder(i18n.L("例如：团队内部技能库 / 架构组 Skills", "e.g. Internal Team Skills / Architecture Registry")).FillWidth().Label("市场名称")
						})

						// URL / Repo / Local Path
						var addrLabel, addrPh string
						switch s.MarketDraftKind {
						case "github":
							addrLabel = i18n.L("GitHub 仓库地址 *", "GitHub Repository *")
							addrPh = "owner/repo 或 https://github.com/owner/repo（可选 @branch）"
						case "local":
							addrLabel = i18n.L("本地技能目录或 JSON 文件路径 *", "Local Directory or JSON File Path *")
							addrPh = i18n.L("/path/to/team-skills 或 ~/skills/marketplace.json", "/path/to/team-skills or ~/skills/marketplace.json")
						default:
							addrLabel = i18n.L("市场 JSON / SKILL.md 地址 *", "Registry JSON or SKILL.md URL *")
							addrPh = "https://skills.example.com/marketplace.json"
						}
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Text(c, addrLabel).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
							ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
								c.Key("market-url-" + s.MarketDraftKind)
								ui.Box(c).Grow(1).MinWidth(0).Clip().Children(func() {
									ui.TextInput(c, &s.MarketDraftURL).Placeholder(addrPh).Font("monospace").FillWidth().Label("市场地址")
								})
								if s.MarketDraftKind == "local" {
									if widgets.Btn(c, p, widgets.BtnDefault, 28, "folder-open", i18n.L("选目录", "Folder"), "").Clicked() {
										if s.PickDirectory != nil {
											s.PickDirectory(i18n.L("选择本地技能市场目录", "Select Local Skills Directory"), s.MarketDraftURL, func(dir string) {
												if dir != "" {
													s.MarketDraftURL = dir
													s.MarketDraftErr = ""
												}
											})
										}
									}
									if widgets.Btn(c, p, widgets.BtnDefault, 28, "file-json", i18n.L("选文件", "JSON"), "").Clicked() {
										if s.PickFile != nil {
											s.PickFile(i18n.L("选择 skills.json 或 SKILL.md", "Select skills.json or SKILL.md"), s.MarketDraftURL, func(fp string) {
												if fp != "" {
													s.MarketDraftURL = fp
													s.MarketDraftErr = ""
												}
											})
										}
									}
								}
							})
						})

						// Optional Access Token for private URL / GitHub repos
						if s.MarketDraftKind != "local" {
							ui.Column(c).FillWidth().Gap(4).Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
									ui.Text(c, i18n.L("访问令牌（可选，私有源使用）", "Access Token (optional, for private registries)")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
									ui.Spacer(c)
									widgets.Icon(c, "lock", 11, p.Tx3)
									ui.Text(c, i18n.L("加密存于钥匙串", "Keychain only")).FontSize(10.5).TextColor(p.Tx3)
								})
								c.Key("market-token-input")
								ui.TextInput(c, &s.MarketDraftToken).Password().Placeholder("Bearer Token / GitHub Personal Access Token").Font("monospace").FillWidth().Label("访问令牌")
							})
						}

						// Optional Description
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Text(c, i18n.L("市场说明（可选）", "Description (optional)")).FontSize(11.5).TextColor(p.Tx3)
							ui.TextInput(c, &s.MarketDraftDesc).Placeholder(i18n.L("简要说明该市场包含的技能方向", "Short description of this skill registry")).FillWidth().Label("市场说明")
						})
					})

					// Supported Schema Hint Card
					ui.Column(c).FillWidth().Padding(10, 12).Radius(9).Background(p.BgInput).Border(1, p.Line).Gap(5).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "book-open", 12.5, p.Tx2)
							ui.Text(c, i18n.L("支持的市场清单格式", "Supported Registry Formats")).FontSize(11.5).FontWeight(600).TextColor(p.Tx2)
						})
						if s.MarketDraftKind == "local" {
							ui.Text(c, i18n.L("• 目录模式：自动识别目录内 skills.json / marketplace.json 以及任意子目录下的 */SKILL.md\n• 单文件模式：直接指向一个 JSON 清单或单个 SKILL.md 文件",
								"• Directory: scans skills.json / marketplace.json and nested */SKILL.md folders\n• Single file: point directly to a JSON registry or SKILL.md file")).
								FontSize(11).TextColor(p.Tx3)
						} else {
							sample := `{"name":"Team Skills","skills":[{"name":"my-skill","description":"描述","category":"代码质量","instructions":"# 指令正文"}]}`
							ui.Text(c, i18n.L("兼容 JSON 清单（skills.json / marketplace.json）或单个 SKILL.md：", "Compatible with JSON registries (skills.json / marketplace.json) or raw SKILL.md:")).
								FontSize(11).TextColor(p.Tx3)
							ui.Text(c, sample).Font("monospace").FontSize(10.5).TextColor(p.Tx2)
						}
					})

					// Live test status / error banner
					if s.MarketDraftOK && s.MarketDraftStatus != "" {
						ui.Row(c).FillWidth().Padding(8, 10).Radius(7).Background(p.Green.Alpha(0.12)).Border(1, p.Green.Alpha(0.35)).
							AlignItems(ui.Center).Gap(7).Children(func() {
							widgets.Icon(c, "circle-check", 14, p.Green)
							ui.Text(c, s.MarketDraftStatus).FontSize(12).TextColor(p.Green)
						})
					}
					if s.MarketDraftErr != "" {
						ui.Row(c).FillWidth().Padding(8, 10).Radius(7).Background(p.Red.Alpha(0.12)).Border(1, p.Red.Alpha(0.35)).
							AlignItems(ui.Center).Gap(7).Children(func() {
							widgets.Icon(c, "triangle-alert", 14, p.Red)
							ui.Text(c, s.MarketDraftErr).FontSize(12).TextColor(p.Red)
						})
					}
				})
			})

			// Sticky Footer
			ui.Row(c).FillWidth().Padding(11, 16).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				if editing {
					if widgets.Btn(c, p, widgets.BtnDanger, 28, "trash-2", i18n.L("移除市场", "Remove"), "").Clicked() {
						s.RemoveSkillMarket(s.MarketEditID)
						s.Modal = state.ModalNone
					}
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "refresh-cw", i18n.L("测试并检测技能", "Test & Detect"), "").Clicked() {
					_, _ = s.TestSkillMarketDraft()
				}
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				saveLbl := i18n.L("添加并同步", "Add & Sync")
				if editing {
					saveLbl = i18n.L("保存并同步", "Save & Sync")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "check", saveLbl, "").Clicked() {
					_, _ = s.SaveSkillMarketDraft()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

/* ── Market Skill Preview & One-Click Install Modal ───────────────────────── */

func skillPreviewModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	ms := s.MarketPreviewSkill
	if ms == nil {
		s.Modal = state.ModalNone
		return
	}
	installed := s.IsMarketSkillInstalled(ms.Slug)
	iconName := ms.Icon
	if iconName == "" {
		iconName = "sparkles"
	}
	if s.MarketInstallScope == "" {
		s.MarketInstallScope = "全局"
	}
	targetPath := fmt.Sprintf("~/.omni/skills/%s/SKILL.md", ms.Slug)
	if s.MarketInstallScope == "项目" && s.ActiveProject() != nil && s.ActiveProject().DiskBacked {
		targetPath = fmt.Sprintf(".omni/skills/%s/SKILL.md", ms.Slug)
	}

	closed := widgets.ModalShell(c, p, 640, 0, ms.Name, func() {
		ui.Column(c).FillWidth().MaxHeight(720).Children(func() {
			// Header
			ui.Row(c).FillWidth().Padding(14, 16, 12, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
				ui.Box(c).Size(32, 32).Radius(8).Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.35)).
					Center().Shrink(0).Children(func() {
					widgets.Icon(c, iconName, 16, p.Accent)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(7).Wrap().Children(func() {
						ui.Text(c, ms.Name).Font("monospace").FontSize(14.5).FontWeight(600).TextColor(p.Tx).SingleLine()
						widgets.Tag(c, p, "/"+ms.Slug, p.Accent, p.Accent.Alpha(0.35), p.AccentSoft)
						if ms.Version != "" {
							widgets.Tag(c, p, "v"+strings.TrimPrefix(ms.Version, "v"), p.Tx2, p.Line, p.BgHover)
						}
						if installed != nil {
							widgets.Chip(c, p, "circle-check", i18n.L("已安装", "Installed"), p.Green, p.Green.Alpha(0.14))
						}
					})
					ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
						if ms.MarketName != "" {
							ui.Text(c, i18n.L("来源：", "Source: ")+ms.MarketName).FontSize(11).TextColor(p.Tx3)
						}
						if ms.Author != "" {
							ui.Text(c, "· "+ms.Author).FontSize(11).TextColor(p.Tx3)
						}
						if ms.Downloads != "" {
							ui.Text(c, "· "+ms.Downloads+" "+i18n.L("次安装", "installs")).FontSize(11).TextColor(p.Tx3)
						}
					})
				})
				if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 26, p.Tx3, false).Clicked() {
					s.Modal = state.ModalNone
				}
			})

			// Scrollable Preview Body
			ui.Scroll(c).FillWidth().MaxHeight(490).Padding(14, 16).Children(func() {
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					if ms.Desc != "" {
						ui.Text(c, ms.Desc).FontSize(12.5).TextColor(p.Tx)
					}
					if ms.Category != "" || len(ms.Tags) > 0 {
						ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
							if ms.Category != "" {
								widgets.Chip(c, p, "layers", ms.Category, p.Accent, p.AccentSoft)
							}
							for _, tg := range ms.Tags {
								widgets.Tag(c, p, "#"+tg, p.Tx2, p.Line, p.BgHover)
							}
						})
					}
					ui.Column(c).FillWidth().Padding(12, 14).Radius(9).Background(p.BgInput).Border(1, p.Line).Gap(6).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							widgets.Icon(c, "file-text", 12.5, p.Tx3)
							ui.Text(c, "SKILL.md").Font("monospace").FontSize(11.5).FontWeight(600).TextColor(p.Tx2)
							ui.Spacer(c)
							ui.Text(c, targetPath).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
						})
						ui.Text(c, strings.TrimSpace(ms.Instructions)).Font("monospace").FontSize(11.5).TextColor(p.Tx)
					})
				})
			})

			// Sticky Footer with Install Scope + One-Click Install / Uninstall
			ui.Row(c).FillWidth().Padding(11, 16).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				ui.Text(c, i18n.L("安装位置", "Scope")).FontSize(11.5).TextColor(p.Tx3)
				s.MarketInstallScope = widgets.Segmented(c, p, s.MarketInstallScope, 25, []widgets.SegItem{
					{ID: "全局", Label: i18n.L("全局", "Global")},
					{ID: "项目", Label: i18n.L("当前项目", "Project")},
				}, false)
				ui.Spacer(c)
				if installed != nil {
					if widgets.Btn(c, p, widgets.BtnDanger, 28, "trash-2", i18n.L("卸载", "Uninstall"), "").Clicked() {
						s.UninstallMarketSkill(ms.Slug)
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "refresh-cw", i18n.L("重新安装", "Reinstall"), "").Clicked() {
						_, _ = s.InstallMarketSkill(ms.ID, s.MarketInstallScope)
					}
				} else {
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("关闭", "Close"), "").Clicked() {
						s.Modal = state.ModalNone
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "download", i18n.L("一键安装", "Install"), "").Clicked() {
						_, _ = s.InstallMarketSkill(ms.ID, s.MarketInstallScope)
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}
