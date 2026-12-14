package settingsview

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

/* ── 14. 编辑器 · 常规 (editor) ──────────────────────────────────────────── */
func renderEditorPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("编辑器 · 常规", "Editor · General"), "")

	setCard(c, p, i18n.L("编辑", "Editing"), "", nil, func() {
		setBoolRow(c, p, s, "editor.inlineComplete",
			i18n.L("Agent 行内补全", "Agent inline completion"),
			i18n.L("按 Tab 接受，⌥] 下一条建议", "Press Tab to accept, ⌥] for next suggestion"),
			false, false)
		setSelectRow(c, p, s, "editor.completeModel",
			i18n.L("补全模型", "Completion model"),
			i18n.L("低延迟优先，可选本地模型", "Low-latency preferred; local models supported"),
			false, false, 220, buildModelOptions(s))
		setBoolRow(c, p, s, "editor.formatOnSave",
			i18n.L("保存时运行 gofmt / goimports", "Run gofmt / goimports on save"),
			i18n.L("其他语言使用对应的格式化工具（prettier、ruff…）", "Other languages use their configured formatter (prettier, ruff…)"),
			false, false)
		setSelectRow(c, p, s, "editor.autoSave", i18n.L("自动保存", "Auto-save"), "", false, true, 140,
			[]widgets.SelectOption{
				{Value: "切换窗口时", Label: i18n.L("切换窗口时", "On focus change")},
				{Value: "延迟 1 秒", Label: i18n.L("延迟 1 秒", "After 1s delay")},
				{Value: "关闭", Label: i18n.L("关闭", "Off")},
			})
	})

	setCard(c, p, i18n.L("显示", "Display"), "", nil, func() {
		setBoolRow(c, p, s, "editor.agentMarkers",
			i18n.L("显示 Agent 修改标记", "Show Agent change markers"),
			i18n.L("在装订区用颜色区分 Agent 与你自己的改动", "Color-codes gutter markers for Agent vs manual edits"),
			false, false)
		setBoolRow(c, p, s, "editor.debugInlineValues", i18n.L("调试时显示行内变量值", "Show inline values while debugging"), "", false, false)
		setBoolRow(c, p, s, "editor.renderWhitespace", i18n.L("显示空白字符", "Render whitespace"), "", false, false)
		setRow(c, p, s, "", i18n.L("语言服务", "Language servers"),
			i18n.L("gopls、tsserver 等通过 LSP 接入；可复用 VS Code 扩展中的语言服务器", "gopls, tsserver, and VS Code extension LSPs"),
			false, true, func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "languages", i18n.L("语言与框架…", "Languages & Frameworks…"), "").Clicked() {
					s.SettingsPage = "langs"
				}
			})
	})
}

/* ── 15. 编辑器 · 字体与配色 (font) ──────────────────────────────────────── */
func renderFontPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("字体与配色", "Font & Colors"), "")

	setCard(c, p, i18n.L("编辑器字体", "Editor Font"), "", nil, func() {
		setSelectRow(c, p, s, "editor.fontFamily", i18n.L("字体", "Font family"), "", false, false, 180,
			simpleOpts("JetBrains Mono", "SF Mono", "Fira Code"))
		setRow(c, p, s, "editor.fontSize", i18n.L("字号 / 行高", "Font size / Line height"), "", false, false, func() {
			sz := fmt.Sprint(s.Settings.Get("editor.fontSize"))
			lh := fmt.Sprint(s.Settings.Get("editor.lineHeight"))
			if widgets.InputBox(c, p, &sz, "13", 68, true, i18n.L("字号", "Font size")) {
				s.Settings.Set("editor.fontSize", sz)
			}
			if widgets.InputBox(c, p, &lh, "1.6", 68, true, i18n.L("行高", "Line height")) {
				s.Settings.Set("editor.lineHeight", lh)
			}
		})
		setBoolRow(c, p, s, "editor.fontLigatures", i18n.L("连字", "Font ligatures"), i18n.L("例如 != 显示为 ≠", "e.g. render != as ≠"), false, true)
	})

	setCard(c, p, i18n.L("配色方案", "Color Scheme"), "", nil, func() {
		setSelectRow(c, p, s, "editor.colorScheme", i18n.L("编辑器配色", "Editor color scheme"),
			i18n.L("与界面主题分开设置", "Independent from UI theme"), false, false, 170,
			[]widgets.SelectOption{
				{Value: "跟随界面主题", Label: i18n.L("跟随界面主题", "Match UI theme")},
				{Value: "Darcula", Label: "Darcula"},
				{Value: "GitHub Light", Label: "GitHub Light"},
				{Value: "One Dark", Label: "One Dark"},
			})
		setBoolRow(c, p, s, "editor.semanticHighlight", i18n.L("语义高亮", "Semantic highlighting"),
			i18n.L("按 LSP 的语义区分参数、字段和局部变量", "Colors parameters, fields, and locals via LSP semantics"), false, true)
	})
}

/* ── 16. 编辑器 · 语言与框架 (langs) ─────────────────────────────────────── */
func renderLangsPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("语言与框架", "Languages & Frameworks"),
		i18n.L("SDK 按「项目 + 语言」独立配置，支持同一语言在多个本地版本间按项目切换（如 Java 8 与 Java 21、多版本 Go / Node.js / Python），配置保存在各项目的 .omni/settings.json 中。",
			"SDKs are configured per project and per language, supporting multiple versions of the same language across projects (saved in .omni/settings.json)."))

	s.EnsureLocalSDKsDiscovered()

	langVisual := map[string]struct {
		letter, color, note string
		partial             bool
	}{
		"go":     {"Go", "#00add8", "", false},
		"java":   {"J", "#f0883e", "", false},
		"python": {"Py", "#3776ab", i18n.L("Pylance 仅限微软产品使用，Omni 默认使用开源 basedpyright", "Uses open-source basedpyright for typing & completions"), false},
		"ts":     {"TS", "#3178c6", "", false},
		"shell":  {"sh", "#4eaa25", "", false},
		"rust":   {"Rs", "#ce422b", "", false},
		"cpp":    {"C", "#3a75b0", "", false},
		"csharp": {"C#", "#9b4f96", i18n.L("采用开源 OmniSharp + netcoredbg，部分重构不可用", "Uses OmniSharp + netcoredbg; some refactorings unavailable"), true},
		"php":    {"PHP", "#777bb4", "", false},
		"ruby":   {"Rb", "#cc342d", "", false},
	}

	// Pick which project is currently being configured (defaults to active project)
	var targetProj *state.Project
	if s.SettingsSDKProjID != "" {
		targetProj = s.ProjectByID(s.SettingsSDKProjID)
	}
	if targetProj == nil {
		targetProj = s.ActiveProject()
		if targetProj != nil {
			s.SettingsSDKProjID = targetProj.ID
		}
	}

	detectedLangSet := map[string]bool{}
	if targetProj != nil {
		detected := s.DetectedLanguagesForProject(targetProj)
		for _, dl := range detected {
			detectedLangSet[dl.LangID] = true
		}

		langSummary := i18n.L(".omni/settings.json", ".omni/settings.json")
		if len(detected) > 0 {
			langSummary = fmt.Sprintf(i18n.L("检测到 %d 种语言 · .omni/settings.json", "%d language(s) · .omni/settings.json"), len(detected))
		}

		setCard(c, p, i18n.L("项目级 SDK · ", "Project SDKs · ")+targetProj.Name, langSummary, func() {
			widgets.Chip(c, p, "folder-git-2", i18n.L("项目级", "Project"), p.Accent, p.AccentSoft)
			if widgets.Btn(c, p, widgets.BtnDefault, 24, "refresh-cw", i18n.L("扫描本机 SDK", "Rescan SDKs"), "").Clicked() {
				s.RefreshLocalSDKs()
			}
		}, func() {
			// Project selector bar when multiple projects are open
			if len(s.Projects) > 1 {
				ui.Row(c).FillWidth().Padding(9, 16).Gap(6).Wrap().AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Background(p.BgSide).Children(func() {
					ui.Text(c, i18n.L("切换配置项目：", "Configure project:")).FontSize(11.5).TextColor(p.Tx3)
					for _, pr := range s.Projects {
						projItem := pr
						if widgets.Pill(c, p, "folder-git-2", projItem.Name, projItem.ID == targetProj.ID).Clicked() {
							s.SettingsSDKProjID = projItem.ID
						}
					}
				})
			}

			if len(detected) == 0 {
				ui.Row(c).FillWidth().Padding(14, 16).Gap(10).AlignItems(ui.Center).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Children(func() {
					widgets.Icon(c, "info", 15, p.Tx3)
					ui.Text(c, i18n.L("未在该项目根目录或子模块中自动检测到 Go / Java / Node / Python / Rust 工程清单，可在下方手动为该项目绑定语言 SDK。",
						"No Go / Java / Node / Python / Rust manifest detected automatically; bind a language SDK below.")).
						FontSize(12).TextColor(p.Tx2)
				})
			} else {
				for _, dl := range detected {
					item := dl
					c.Key("proj-sdk-" + targetProj.ID + "-" + item.LangID)
					vis := langVisual[item.LangID]
					if vis.letter == "" {
						vis.letter = strings.ToUpper(item.LangID)
						vis.color = "#6f8cff"
					}
					rawOpts := s.SDKOptionsForLang(targetProj, item.LangID)
					selOpts := make([]widgets.SelectOption, 0, len(rawOpts))
					for _, o := range rawOpts {
						lbl := o.Label
						if item.PreferredID != "" && o.ID == item.PreferredID && item.RequiredHint != "" {
							lbl += i18n.L(" (推荐)", " (recommended)")
						}
						selOpts = append(selOpts, widgets.SelectOption{Value: o.ID, Label: lbl})
					}
					curSDK := s.SelectedProjectSDK(targetProj, item.LangID)
					explicitlySet := s.ProjectSDKs != nil && s.ProjectSDKs[targetProj.ID] != nil && s.ProjectSDKs[targetProj.ID][item.LangID] != ""

					ui.Row(c).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Children(func() {
						widgets.ProjTile(c, vis.letter, vis.color, 28)
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
								ui.Text(c, item.Name+" · "+item.SDKTitle).FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine()
								if item.Marker != "" {
									widgets.Tag(c, p, item.Marker, p.Tx2, p.Line, p.BgHover)
								}
								if item.RequiredHint != "" {
									widgets.Chip(c, p, "", item.RequiredHint, p.Yellow, p.Yellow.Alpha(0.14))
								}
								if explicitlySet {
									widgets.Chip(c, p, "", i18n.L("已指定", "Pinned"), p.Accent, p.AccentSoft)
								}
							})
							if curSDK != "" {
								ui.Text(c, state.ShortTermPath(curSDK)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
							} else {
								ui.Text(c, i18n.L("本机未检测到该语言 SDK，请点击右侧文件夹图标手动指定路径", "No local SDK detected; click the folder icon to add a custom path")).
									FontSize(11).TextColor(p.Yellow).SingleLine().Ellipsis("…")
							}
						})
						ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
							if len(selOpts) > 0 {
								next := widgets.Select(c, p, curSDK, 230, selOpts, item.SDKTitle)
								if next != curSDK {
									s.SetProjectSDK(targetProj, item.LangID, next)
									s.Toast("ok", fmt.Sprintf("%s (%s) → %s", targetProj.Name, item.SDKTitle, s.SelectedProjectSDKLabel(targetProj, item.LangID)))
								}
							}
							if widgets.IconBtn(c, p, "folder-open", i18n.L("手动添加本地 ", "Add local ")+item.SDKTitle+i18n.L(" 目录…", " path…"), 26, p.Tx2, false).Clicked() {
								langCopy := item.LangID
								projCopy := targetProj
								if s.PickDirectory != nil {
									s.PickDirectory(i18n.L("选择本地 ", "Select local ")+item.SDKTitle+i18n.L(" 目录", " directory"), curSDK, func(dir string) {
										if dir != "" {
											_, _ = s.AddCustomSDK(projCopy, langCopy, dir)
										}
									})
								} else {
									s.Toast("info", i18n.L("请在桌面端点击以选择本地 SDK 目录", "Use desktop file dialog to pick SDK directory"))
								}
							}
							if item.Marker == i18n.L("手动绑定", "Manually bound") {
								if widgets.IconBtn(c, p, "x", i18n.L("移除该语言的手动绑定", "Remove manual language binding"), 24, p.Tx3, false).Clicked() {
									s.RemoveProjectLangSDK(targetProj, item.LangID)
								}
							}
						})
					})
				}
			}

			// Footer strip: bind additional language SDKs to this project (only when some languages remain unbound)
			var extraLangs []struct{ id, lbl string }
			for _, extra := range []struct{ id, lbl string }{
				{"java", "Java / JDK"}, {"go", "Go"}, {"ts", "Node.js"}, {"python", "Python"}, {"rust", "Rust"},
			} {
				if !detectedLangSet[extra.id] {
					extraLangs = append(extraLangs, extra)
				}
			}
			if len(extraLangs) > 0 {
				ui.Row(c).FillWidth().Padding(9, 16).Gap(6).Wrap().AlignItems(ui.Center).Background(p.BgSide).Children(func() {
					ui.Text(c, i18n.L("为该项目额外绑定 SDK：", "Bind additional language SDK:")).FontSize(11.5).TextColor(p.Tx3)
					for _, extra := range extraLangs {
						ex := extra
						if widgets.Pill(c, p, "plus", ex.lbl, false).Clicked() {
							opts := s.SDKOptionsForLang(targetProj, ex.id)
							if len(opts) > 0 {
								s.SetProjectSDK(targetProj, ex.id, opts[0].ID)
							} else {
								s.SetProjectSDK(targetProj, ex.id, "auto")
							}
						}
					}
				})
			}
		})
	}

	// Card 2: Host Multi-Version SDK Inventory (shows all discovered local versions per language)
	setCard(c, p, i18n.L("本机已检测多版本 SDK", "Detected Local SDK Versions"),
		i18n.L("自动扫描本机安装的全部多版本工具链（JAVA_HOME / JVMs / Homebrew / nvm / pyenv / Go Toolchains）",
			"Automatically scanned local toolchains across JVMs, Homebrew, nvm, pyenv, rustup, and Go toolchains"), nil, func() {
			allLangs := []struct{ id, title string }{
				{"java", "Java / JDK"},
				{"go", "Go SDK"},
				{"ts", "Node.js"},
				{"python", "Python"},
				{"rust", "Rust"},
			}
			for i, lg := range allLangs {
				item := lg
				opts := s.SDKOptionsForLang(targetProj, item.id)
				vis := langVisual[item.id]
				row := ui.Row(c).FillWidth().Padding(9, 16).Gap(10).AlignItems(ui.Center)
				if i < len(allLangs)-1 {
					row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
				}
				row.Children(func() {
					widgets.ProjTile(c, vis.letter, vis.color, 22)
					ui.Text(c, item.title).FontSize(12.5).FontWeight(600).TextColor(p.Tx).Width(88)
					if len(opts) == 0 {
						ui.Text(c, i18n.L("未检测到本机安装", "Not detected locally")).FontSize(11.5).TextColor(p.Tx3).Grow(1)
					} else {
						ui.Row(c).Grow(1).Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
							for _, o := range opts {
								widgets.Tag(c, p, o.Label, p.Tx2, p.Line, p.BgHover)
							}
						})
					}
					if widgets.IconBtn(c, p, "plus", i18n.L("手动添加本地 ", "Add custom ")+item.title, 22, p.Tx3, false).Clicked() {
						langCopy := item.id
						projCopy := targetProj
						if s.PickDirectory != nil {
							s.PickDirectory(i18n.L("选择本地 ", "Select local ")+item.title+i18n.L(" 目录", " directory"), "", func(dir string) {
								if dir != "" {
									_, _ = s.AddCustomSDK(projCopy, langCopy, dir)
								}
							})
						}
					}
				})
			}
		})

	// Card 3: Language Packs (accurately marks ALL languages detected in current project + bound SDK pill!)
	setCard(c, p, i18n.L("语言包与语法服务", "Language Packs & Code Intelligence"),
		i18n.L("提供代码自动补全、实时语法检查、跳转到定义/实现、调试与测试支持", "Provides code completion, live syntax diagnostics, navigation, debugging, and test runners"), nil, func() {
			for idx, lp := range s.LangPacks {
				pack := lp
				vis := langVisual[pack.ID]
				if vis.letter == "" {
					vis.letter = strings.ToUpper(pack.ID[:min(2, len(pack.ID))])
					vis.color = "#8a8f98"
				}
				usedInProject := detectedLangSet[pack.ID]
				if !usedInProject && len(detectedLangSet) == 0 && targetProj != nil && targetProj.LangID == pack.ID {
					usedInProject = true
				}
				boundSDK := ""
				if usedInProject && targetProj != nil {
					boundSDK = s.SelectedProjectSDKLabel(targetProj, pack.ID)
				}

				row := ui.Row(c).FillWidth().Padding(11, 16).AlignItems(ui.Center).Gap(12)
				if idx < len(s.LangPacks)-1 {
					row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
				}
				row.Children(func() {
					widgets.ProjTile(c, vis.letter, vis.color, 28)
					ui.Column(c).Grow(1).Gap(3).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
							ui.Text(c, pack.Name).FontSize(13).FontWeight(600).TextColor(p.Tx)
							if vis.partial {
								widgets.Chip(c, p, "", i18n.L("部分兼容", "Partial"), p.Yellow, p.Yellow.Alpha(0.14))
							}
							if usedInProject {
								widgets.Chip(c, p, "", i18n.L("当前项目", "Current project"), p.Accent, p.AccentSoft)
							}
							if boundSDK != "" {
								widgets.Tag(c, p, boundSDK, p.Green, p.Green.Alpha(0.35), p.Green.Alpha(0.10))
							}
						})
						ui.Text(c, fmt.Sprintf("LSP: %s  ·  DAP: %s  ·  %s: %s", pack.LSP, pack.DAP, i18n.L("测试", "Test"), pack.TestRunner)).
							Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
						if !pack.BuiltIn && pack.Exts != "" {
							ui.Row(c).Gap(4).Wrap().Children(func() {
								for _, ext := range strings.Split(pack.Exts, "+") {
									widgets.Tag(c, p, strings.TrimSpace(ext), p.Tx3, p.Line, p.BgInput)
								}
							})
						}
						if vis.note != "" {
							ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
								widgets.Icon(c, "info", 11.5, p.Tx3)
								ui.Text(c, vis.note).FontSize(11).TextColor(p.Tx3)
							})
						}
					})
					ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
						if pack.BuiltIn {
							widgets.Chip(c, p, "", i18n.L("内置", "Built-in"), p.Green, p.Green.Alpha(0.14))
						} else if pack.Installed {
							widgets.Chip(c, p, "", i18n.L("已安装", "Installed"), p.Green, p.Green.Alpha(0.14))
							if widgets.IconBtn(c, p, "trash-2", i18n.L("卸载语言包", "Uninstall"), 24, p.Tx3, false).Clicked() {
								pack.Installed = false
								for _, pr := range s.Projects {
									if pr.LangID == pack.ID {
										pr.LangReady = false
										pr.LangBanner = true
									}
								}
								s.Toast("info", i18n.L("已卸载语言包：", "Uninstalled language pack: ")+pack.Name)
							}
						} else {
							if widgets.Btn(c, p, widgets.BtnPrimary, 24, "download", i18n.L("安装", "Install"), "").Clicked() {
								pack.Installed = true
								for _, pr := range s.Projects {
									if pr.LangID == pack.ID {
										pr.LangReady = true
										pr.LangBanner = false
									}
								}
								s.Toast("ok", i18n.L("已安装 ", "Installed ")+pack.Name+i18n.L(" 语言包（无需重启）", " language pack"))
							}
						}
					})
				})
			}
		})

	setCard(c, p, i18n.L("行为", "Behavior"), "", nil, func() {
		setRow(c, p, s, "", i18n.L("打开项目时自动识别语言并推荐语言包", "Auto-detect project language and suggest packs"),
			i18n.L("按 go.mod、build.gradle、pom.xml、pyproject.toml、package.json 等标志文件识别", "Detects via go.mod, build.gradle, pyproject.toml, package.json, etc."),
			false, false, func() {
				s.LangAutoDetect = widgets.ToggleSwitch(c, p, s.LangAutoDetect, i18n.L("自动识别语言", "Auto-detect language"))
			})
		setRow(c, p, s, "", i18n.L("Agent 可以调用语言服务", "Allow Agents to query Language Servers"),
			i18n.L("查找引用、重命名、诊断、类型信息作为 Agent 工具，比全文搜索更准确", "Exposes references, rename, diagnostics, and types as Agent tools"),
			false, false, func() {
				s.LangAgentLSP = widgets.ToggleSwitch(c, p, s.LangAgentLSP, i18n.L("Agent 调用 LSP", "Allow Agent LSP"))
			})
		setRow(c, p, s, "", i18n.L("语言服务空闲 15 分钟后休眠", "Hibernate idle language servers after 15 min"),
			i18n.L("切换回项目时自动唤醒，减少内存占用", "Wakes automatically when returning to the workspace"),
			false, true, func() {
				s.LangIdleSleep = widgets.ToggleSwitch(c, p, s.LangIdleSleep, i18n.L("空闲休眠", "Idle hibernation"))
			})
	})
}

/* ── 17. 编辑器 · 代码导航 (navigation) ──────────────────────────────────── */
func renderNavigationPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("代码导航", "Code Navigation"),
		i18n.L("转到实现、查找用法等的行为（快捷键在「快捷键 › 导航」中修改）。", "Behavior for Go to Implementation and Find Usages."))

	setCard(c, p, i18n.L("查找用法", "Find Usages"), "", nil, func() {
		setBoolRow(c, p, s, "nav.findBaseMethod",
			i18n.L("在实现方法上查找时按基方法查找", "Search for base method usages on implementations"),
			i18n.L("例如在 (*service).Refund 上查找，改为查找接口方法 Service.Refund", "e.g. searches interface Service.Refund when invoked on (*service).Refund"),
			false, false)
		setBoolRow(c, p, s, "nav.showTests", i18n.L("默认显示测试中的用法", "Include test usages by default"), "", false, false)
		setBoolRow(c, p, s, "nav.showComments", i18n.L("默认显示注释和字符串中的用法", "Include comments and strings by default"),
			i18n.L("只做文本匹配，结果可能不是同一个符号", "Textual match only; may include unrelated symbols"), false, true)
	})

	setCard(c, p, i18n.L("编辑器", "Editor"), "", nil, func() {
		setBoolRow(c, p, s, "nav.gutterImplIcons", i18n.L("装订区显示实现图标", "Show implementation icons in gutter"),
			i18n.L("接口方法旁的 ↓「有实现」，实现方法旁的 ↑「实现了」", "Shows ↓ has implementations and ↑ implements markers"), false, false)
		setBoolRow(c, p, s, "nav.cmdHover", i18n.L("按住 ⌘ 悬停时显示浮层", "Show quick tooltip on ⌘+Hover"),
			i18n.L("签名、所在位置和实现数量", "Signature, location, and implementation count"), false, false)
		setBoolRow(c, p, s, "nav.highlightUsages", i18n.L("光标停在符号上时高亮文件中的用法", "Highlight symbol usages at caret"), "", false, true)
	})

	setCard(c, p, i18n.L("测试代码识别", "Test Source Detection"), "", nil, func() {
		setChipsRow(c, p, s, "nav.testDirs",
			i18n.L("额外的测试目录", "Additional test directories"),
			i18n.L("在 _test.go、tests/、*.test.ts 等默认约定之外", "Beyond _test.go, tests/, *.test.ts defaults"),
			true, true, "")
	})
}

/* ── 18. 编辑器 · 代码风格与保存 (codestyle) ─────────────────────────────── */
func renderCodeStylePage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("代码风格与保存", "Code Style & Save Actions"),
		i18n.L("保存文件时自动执行的动作。格式化工具来自语言服务或项目配置（.editorconfig、pyproject.toml、.prettierrc），与团队的 CI 保持一致。",
			"Actions run automatically on save. Formatters match your project config (.editorconfig, pyproject.toml, .prettierrc)."))

	setCard(c, p, i18n.L("保存时", "On Save"), "", nil, func() {
		setBoolRow(c, p, s, "codestyle.formatOnSave", i18n.L("格式化代码", "Format code"), "", false, false)
		setBoolRow(c, p, s, "editor.formatOnSave.modifiedOnly", i18n.L("只格式化修改过的行", "Format modified lines only"),
			i18n.L("避免在老文件上产生大量无关的格式化改动", "Prevents noisy reformatting in legacy files"), false, false)
		setBoolRow(c, p, s, "editor.organizeImportsOnSave", i18n.L("整理导入", "Organize imports"),
			i18n.L("删除未使用的导入，按分组排序", "Removes unused imports and sorts groups"), false, false)
		setBoolRow(c, p, s, "files.trimTrailingWhitespace", i18n.L("删除行尾空格", "Trim trailing whitespace"), "", false, false)
		setBoolRow(c, p, s, "files.insertFinalNewline", i18n.L("文件末尾保留一个空行", "Insert final newline"), "", false, false)
		setSelectRow(c, p, s, "files.autoSave", i18n.L("自动保存", "Auto-save"), "", false, true, 180, []widgets.SelectOption{
			{Value: "off", Label: i18n.L("关闭", "Off")},
			{Value: "focus", Label: i18n.L("切换窗口或标签时", "On window or tab switch")},
			{Value: "delay", Label: i18n.L("停止输入 1 秒后", "After 1s idle")},
		})
	})

	// Per-language formatters/linters table
	setCard(c, p, i18n.L("各语言的工具", "Per-Language Tools"),
		i18n.L("工具不存在时在状态栏提示安装", "Status bar offers installation when missing"), nil, func() {
			ui.Row(c).FillWidth().Padding(8, 14).Background(p.BgSide).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Gap(8).Children(func() {
				ui.Text(c, i18n.L("语言", "Language")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(84)
				ui.Text(c, i18n.L("格式化", "Formatter")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
				ui.Text(c, i18n.L("导入", "Imports")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
				ui.Text(c, i18n.L("检查", "Linter")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
				ui.Text(c, i18n.L("来源", "Source")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(115)
			})
			type langToolRow struct {
				name, fmtKey, impKey, lintKey, src string
				fmtOpts, impOpts, lintOpts         []string
				proj                               bool
			}
			rows := []langToolRow{
				{"Go", "codestyle.go.fmt", "codestyle.go.imp", "codestyle.go.lint", "gopls", []string{"gofmt", "gofumpt"}, []string{"goimports", "gopls"}, []string{"go vet", "golangci-lint"}, true},
				{"Java", "codestyle.java.fmt", "", "codestyle.java.lint", ".editorconfig", []string{"google-java-format", "IDE 内置"}, []string{"IDE 内置"}, []string{"Checkstyle", "无"}, false},
				{"Python", "codestyle.py.fmt", "codestyle.py.imp", "codestyle.py.lint", "pyproject.toml", []string{"ruff format", "black"}, []string{"ruff (isort)", "isort"}, []string{"ruff", "mypy", "无"}, false},
				{"TypeScript", "codestyle.ts.fmt", "codestyle.ts.imp", "codestyle.ts.lint", ".prettierrc", []string{"prettier", "eslint --fix"}, []string{"eslint --fix", "IDE 内置"}, []string{"eslint", "tsc --noEmit"}, false},
			}
			for idx, r := range rows {
				lr := r
				row := ui.Row(c).FillWidth().Padding(8, 14).AlignItems(ui.Center).Gap(8)
				if idx < len(rows)-1 {
					row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
				}
				row.Children(func() {
					ui.Text(c, lr.name).FontSize(12.5).FontWeight(500).TextColor(p.Tx).Width(84)
					ui.Box(c).Grow(1).Children(func() {
						cur := fmt.Sprint(s.Settings.Get(lr.fmtKey))
						next := widgets.Select(c, p, cur, 130, simpleOpts(lr.fmtOpts...), lr.name+" fmt")
						if next != cur {
							s.Settings.Set(lr.fmtKey, next)
						}
					})
					ui.Box(c).Grow(1).Children(func() {
						if lr.impKey == "" {
							ui.Text(c, i18n.L("IDE 内置", "Built-in")).FontSize(12).TextColor(p.Tx3)
						} else {
							cur := fmt.Sprint(s.Settings.Get(lr.impKey))
							next := widgets.Select(c, p, cur, 120, simpleOpts(lr.impOpts...), lr.name+" imp")
							if next != cur {
								s.Settings.Set(lr.impKey, next)
							}
						}
					})
					ui.Box(c).Grow(1).Children(func() {
						cur := fmt.Sprint(s.Settings.Get(lr.lintKey))
						next := widgets.Select(c, p, cur, 125, simpleOpts(lr.lintOpts...), lr.name+" lint")
						if next != cur {
							s.Settings.Set(lr.lintKey, next)
						}
					})
					ui.Row(c).Width(115).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Text(c, lr.src).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine()
						if lr.proj {
							renderProjInlineBadge(c, p)
						}
					})
				})
			}
		})

	setCard(c, p, "Agent", "", nil, func() {
		setBoolRow(c, p, s, "agent.applySaveActions",
			i18n.L("Agent 修改代码后也执行保存动作", "Run save actions after Agent edits"),
			i18n.L("Agent 的改动和手写代码风格一致，Diff 中不会出现格式噪音", "Keeps Agent diffs free of formatting noise"),
			false, false)
		setSelectRow(c, p, s, "editor.saveActions.onError", i18n.L("格式化或检查失败时", "On formatter/linter error"), "", false, true, 210, []widgets.SelectOption{
			{Value: "warn", Label: i18n.L("保存，并在问题面板提示", "Save and show in Problems")},
			{Value: "block", Label: i18n.L("阻止保存", "Block save")},
		})
	})
}

/* ── 20. 工具 · 终端 (terminal) ──────────────────────────────────────────── */
func renderTerminalPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("终端", "Terminal"), "")

	setCard(c, p, "", "", nil, func() {
		setSelectRow(c, p, s, "term.shell", "Shell", "", false, false, 200, simpleOpts("/bin/zsh", "/bin/bash", "/opt/homebrew/bin/fish"))
		setSelectRow(c, p, s, "term.startDir", i18n.L("启动目录", "Working directory"), "", false, false, 180,
			simpleOpts(i18n.L("项目根目录", "Project root"), i18n.L("当前文件所在目录", "Active file directory"), i18n.L("当前线程的 Worktree", "Thread Worktree")))
		setInputRow(c, p, s, "term.fontSize", i18n.L("字号", "Font size"), "", false, false, 76, true, "")
		setBoolRow(c, p, s, "term.agentRead",
			i18n.L("Agent 可以读取终端输出", "Allow Agents to read terminal output"),
			i18n.L("把最近的输出作为上下文（@终端），不会自动执行命令", "Provides recent output via @terminal without auto-executing commands"),
			false, true)
	})
}

/* ── 21. 工具 · 运行与调试 (run) ─────────────────────────────────────────── */
func renderRunPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("运行与调试", "Run & Debug"),
		i18n.L("运行、构建、调试和测试的行为。具体的运行配置在标题栏的运行配置菜单中编辑。", "Controls run, build, debug, and test behavior. Edit individual configs from the title bar."))

	setCard(c, p, i18n.L("运行", "Run"), "", nil, func() {
		setBoolRow(c, p, s, "run.saveBeforeRun", i18n.L("运行前保存所有文件", "Save all files before run"), "", false, false)
		setSelectRow(c, p, s, "run.buildBeforeRun", i18n.L("运行前构建", "Build before run"), "", false, false, 150, []widgets.SelectOption{
			{Value: "always", Label: i18n.L("总是", "Always")},
			{Value: "changed", Label: i18n.L("只在有改动时", "When modified")},
			{Value: "never", Label: i18n.L("从不", "Never")},
		})
		setSelectRow(c, p, s, "run.rerunPolicy", i18n.L("再次运行同一个配置时", "When re-running active configuration"), "", false, false, 190, []widgets.SelectOption{
			{Value: "restart", Label: i18n.L("先停止正在运行的进程", "Stop & restart")},
			{Value: "parallel", Label: i18n.L("同时运行", "Run in parallel")},
			{Value: "ask", Label: i18n.L("每次询问", "Ask every time")},
		})
		setSelectRow(c, p, s, "run.onExit", i18n.L("进程退出后", "After process exits"), "", false, false, 140, []widgets.SelectOption{
			{Value: "keep", Label: i18n.L("保留输出", "Keep output")},
			{Value: "close", Label: i18n.L("关闭运行窗口", "Close run tab")},
		})
		setBoolRow(c, p, s, "run.openBrowser", i18n.L("服务启动后打开浏览器", "Open browser on server start"),
			i18n.L("运行配置检测到 HTTP 端口时", "When an HTTP listening port is detected"), false, true)
	})

	setCard(c, p, i18n.L("调试", "Debug"), "", nil, func() {
		setSelectRow(c, p, s, "debug.adapter", i18n.L("调试器", "Debugger adapter"),
			i18n.L("Go 使用 Delve；Java、Python、Node 使用 VS Code 扩展中的调试适配器", "Delve for Go; VS Code DAP adapters for Java, Python, Node"),
			false, false, 180, simpleOpts(i18n.L("自动选择", "Auto"), "Delve (dlv dap)", i18n.L("Delve (旧版协议)", "Delve (legacy)")))
		setBoolRow(c, p, s, "debug.stopOnEntry", i18n.L("在程序入口暂停", "Stop on entry"), "", false, false)
		setBoolRow(c, p, s, "debug.inlineValues", i18n.L("在代码行内显示变量值", "Show inline variable values"), "", false, false)
		setBoolRow(c, p, s, "debug.breakOnPanic", i18n.L("未捕获的异常 / panic 时暂停", "Break on uncaught exceptions / panic"), "", false, false)
		setBoolRow(c, p, s, "agent.debugContext", i18n.L("Agent 可以读取调试状态", "Allow Agents to inspect debug state"),
			i18n.L("调用栈、变量和断点可以作为上下文（# 引用断点）；Agent 不能自行继续执行", "Frames, locals, and breakpoints as context; Agents cannot resume execution"),
			false, true)
	})

	setCard(c, p, i18n.L("测试", "Testing"), "", nil, func() {
		setBoolRow(c, p, s, "test.runOnSave", i18n.L("保存后运行相关测试", "Run related tests on save"),
			i18n.L("只运行修改的文件所在包的测试", "Runs only tests in the edited package"), false, false)
		setSelectRow(c, p, s, "test.onFailure", i18n.L("测试失败时", "On test failure"), "", false, false, 190, []widgets.SelectOption{
			{Value: "notify", Label: i18n.L("只提示", "Notify only")},
			{Value: "agent", Label: i18n.L("让 Agent 分析失败原因", "Ask Agent to diagnose")},
		})
		setBoolRow(c, p, s, "test.coverageGutter", i18n.L("显示覆盖率", "Show coverage gutter"),
			i18n.L("在编辑器行号旁标出未覆盖的行", "Highlights uncovered lines in editor gutter"), false, true)
	})
}

/* ── 22. 工具 · 数据库 (database) ────────────────────────────────────────── */
func renderDatabasePage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("数据库", "Database"),
		i18n.L("数据库工具窗口中查询结果的显示、执行安全和 Agent 的访问权限。数据源在数据库工具窗口中管理。",
			"Result rendering, execution safety, and Agent access policies. Manage connections in the Database tool window."))

	setCard(c, p, i18n.L("查询结果", "Query Results"), "", nil, func() {
		setSegRow(c, p, s, "database.result.jsonCell",
			i18n.L("JSON / JSONB 列", "JSON / JSONB columns"),
			i18n.L("「预览」显示类型徽标和紧凑预览，点击在 JSON 查看器中按树 / 表格 / 文本展开", "Preview shows structured badges and opens the Tree/Table/Text JSON Viewer"),
			false, false, []widgets.SegItem{
				{ID: "preview", Label: i18n.L("预览 + 展开", "Preview + Expand")},
				{ID: "raw", Label: i18n.L("原始文本", "Raw Text")},
			})
		setSelectRow(c, p, s, "database.jsonViewer.defaultView",
			i18n.L("JSON 查看器默认视图", "Default JSON Viewer tab"),
			i18n.L("对象数组适合「表格」", "Table view works best for arrays of objects"),
			false, false, 110, []widgets.SelectOption{
				{Value: "tree", Label: i18n.L("树", "Tree")},
				{Value: "table", Label: i18n.L("表格", "Table")},
				{Value: "text", Label: i18n.L("文本", "Text")},
			})
		setInputRow(c, p, s, "database.result.pageSize", i18n.L("每次获取的行数", "Page size"), i18n.L("滚动到底部时继续加载", "Fetches next page on scroll"), false, false, 84, true, "")
		setInputRow(c, p, s, "database.result.nullText", i18n.L("NULL 显示为", "NULL display text"), "", false, false, 84, true, "")
		setSelectRow(c, p, s, "database.result.timezone", i18n.L("时间显示", "Timestamp timezone"), "", false, false, 200,
			simpleOpts(i18n.L("数据库原值", "Database raw"), i18n.L("本地时区（Asia/Shanghai）", "Local (Asia/Shanghai)"), "UTC"))
		setBoolRow(c, p, s, "database.result.thousandsSeparator", i18n.L("数字使用千位分隔符", "Thousands separator for numbers"), "", false, true)
	})

	setCard(c, p, i18n.L("执行与安全", "Execution & Safety"), "", nil, func() {
		setSelectRow(c, p, s, "database.autoLimit", i18n.L("没有 LIMIT 的 SELECT 自动加上", "Auto-append LIMIT to SELECT"),
			i18n.L("只影响控制台中的查询，不改 SQL 文件", "Applies to console queries only; never rewrites SQL files"),
			false, false, 130, simpleOpts("LIMIT 500", "LIMIT 1000", i18n.L("不加", "None")))
		setSelectRow(c, p, s, "database.transactionMode", i18n.L("默认事务模式", "Default transaction mode"), "", false, false, 130,
			simpleOpts(i18n.L("自动提交", "Auto-commit"), i18n.L("手动提交", "Manual")))
		setBoolRow(c, p, s, "database.confirmDml", i18n.L("执行 UPDATE / DELETE 前确认", "Confirm before UPDATE / DELETE"),
			i18n.L("显示预计影响的行数；没有 WHERE 时始终确认", "Shows affected rows; always confirms without WHERE"), false, false)
		setSelectRow(c, p, s, "database.queryTimeout", i18n.L("查询超时", "Query timeout"), "", false, false, 120,
			simpleOpts("30 秒", "60 秒", "5 分钟", i18n.L("不限", "Unlimited")))
		setRow(c, p, s, "", i18n.L("生产数据源只读", "Read-only production datasources"),
			i18n.L("环境标记为 prod 的数据源强制使用只读连接", "Connections tagged prod are forced read-only"), false, true, func() {
				setAlwaysChip(c, p, false, "")
			})
	})

	setCard(c, p, i18n.L("Agent 访问", "Agent Access"),
		i18n.L("每个数据源可以在数据源设置中单独覆盖", "Can be overridden per datasource"), nil, func() {
			ui.Row(c).FillWidth().Padding(8, 16).Background(p.BgSide).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Gap(12).Children(func() {
				ui.Text(c, i18n.L("环境", "Environment")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(90)
				ui.Text(c, i18n.L("默认访问级别", "Default Access")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
				ui.Text(c, i18n.L("查询结果发给模型前", "Before Sending to Model")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
			})
			envRows := []struct {
				env, accKey, maskKey string
				prod                 bool
				accOpts, maskOpts    []string
			}{
				{"prod", "database.agent.prodAccess", "database.agent.prodMask", true, []string{"只读查询", "仅 Schema", "禁止"}, []string{"脱敏后发送", "只发送行数和列名", "原样发送"}},
				{"staging", "database.agent.stagingAccess", "database.agent.stagingMask", false, []string{"读写（需审批）", "只读查询", "仅 Schema"}, []string{"原样发送", "脱敏后发送"}},
				{"local", "database.agent.localAccess", "database.agent.localMask", false, []string{"读写", "读写（需审批）", "只读查询"}, []string{"原样发送", "脱敏后发送"}},
			}
			for _, er := range envRows {
				r := er
				ui.Row(c).FillWidth().Padding(8, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Row(c).Width(90).Children(func() {
						fg, bg := p.Tx2, p.BgHover
						if r.prod {
							fg, bg = p.Red, p.Red.Alpha(0.14)
						}
						widgets.Chip(c, p, "", r.env, fg, bg)
					})
					ui.Box(c).Grow(1).Children(func() {
						cur := fmt.Sprint(s.Settings.Get(r.accKey))
						next := widgets.Select(c, p, cur, 160, simpleOpts(r.accOpts...), r.env+" access")
						if next != cur {
							s.Settings.Set(r.accKey, next)
						}
					})
					ui.Box(c).Grow(1).Children(func() {
						cur := fmt.Sprint(s.Settings.Get(r.maskKey))
						next := widgets.Select(c, p, cur, 160, simpleOpts(r.maskOpts...), r.env+" mask")
						if next != cur {
							s.Settings.Set(r.maskKey, next)
						}
					})
				})
			}
			setChipsRow(c, p, s, "database.agent.maskColumns",
				i18n.L("脱敏的列", "Masked columns"),
				i18n.L("结果中这些列的值在发给模型前替换为 ***；支持通配符", "Replaced with *** before sending to model; wildcards supported"),
				true, true, "")
		})
}

/* ── 23. 工具 · HTTP 客户端 (http) ───────────────────────────────────────── */
func renderHTTPPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("HTTP 客户端", "HTTP Client"),
		i18n.L(".http 请求文件、环境与网络。环境保存在项目的 http-client.env.json，机密变量的值在系统钥匙串中。",
			".http files, environments, and networking. Environments live in http-client.env.json; secrets stay in OS Keychain."))

	setCard(c, p, i18n.L("请求文件", "Request Files"), "", nil, func() {
		setSegRow(c, p, s, "http.tree.groupBy",
			i18n.L("文件树默认分组", "Default tree grouping"),
			i18n.L("HTTP 客户端左侧的请求文件树", "Left sidebar tree in HTTP Client"),
			false, false, []widgets.SegItem{
				{ID: "dir", Label: i18n.L("按目录", "By Folder")},
				{ID: "file", Label: i18n.L("按文件", "By File")},
			})
		setChipsRow(c, p, s, "http.scan.include",
			i18n.L("扫描范围", "Scan globs"),
			i18n.L("在这些位置查找 .http / .rest 文件", "Locations scanned for .http / .rest files"),
			true, false, "")
		setBoolRow(c, p, s, "http.tree.showStatus", i18n.L("在文件树中显示请求的最近状态", "Show last HTTP status badge in tree"), "", false, true)
	})

	var envOpts []widgets.SelectOption
	for _, e := range s.HTTPEnvs {
		envOpts = append(envOpts, widgets.SelectOption{Value: e.Name, Label: e.Name})
	}
	if len(envOpts) == 0 {
		envOpts = simpleOpts("dev")
	}
	setCard(c, p, i18n.L("环境", "Environments"), "", nil, func() {
		setSelectRow(c, p, s, "http.defaultEnv", i18n.L("默认环境", "Default environment"), i18n.L("打开项目时使用", "Active when opening the project"), true, false, 140, envOpts)
		setRow(c, p, s, "", i18n.L("环境文件", "Environment files"),
			i18n.L("http-client.env.json（公共）· http-client.private.env.json（机密，不提交）", "http-client.env.json (shared) · http-client.private.env.json (private)"),
			false, false, func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "braces", i18n.L("管理环境与变量…", "Manage Environments…"), "").Clicked() {
					s.Modal = state.ModalHTTPEnvMgr
				}
			})
		setRow(c, p, s, "", i18n.L("向生产环境发送写请求前确认", "Confirm write requests to production"),
			i18n.L("Agent 在生产环境只能发送 GET 请求", "Agents are restricted to GET requests in prod"), false, true, func() {
				setAlwaysChip(c, p, false, "")
			})
	})

	setCard(c, p, i18n.L("网络", "Network"), "", nil, func() {
		setSelectRow(c, p, s, "http.timeout", i18n.L("请求超时", "Request timeout"), "", false, false, 110, simpleOpts("10 秒", "30 秒", "60 秒"))
		setBoolRow(c, p, s, "http.followRedirects", i18n.L("跟随重定向", "Follow redirects"), "", false, false)
		setBoolRow(c, p, s, "http.verifySsl", i18n.L("校验 SSL 证书", "Verify SSL certificates"),
			i18n.L("使用自签名证书的内部服务可以关闭", "Disable for internal self-signed certificates"), false, false)
		setSelectRow(c, p, s, "http.proxy", i18n.L("代理", "Proxy"), "", false, false, 140, simpleOpts(i18n.L("跟随系统", "System proxy"), i18n.L("不使用", "None"), i18n.L("自定义…", "Custom…")))
		setBoolRow(c, p, s, "http.cookies", i18n.L("保存 Cookie", "Persist cookies"), i18n.L("同一环境的请求之间共享 Cookie", "Shared across requests in the same environment"), false, true)
	})

	setCard(c, p, i18n.L("响应", "Responses"), "", nil, func() {
		setSelectRow(c, p, s, "http.history", i18n.L("响应历史", "Response history"), i18n.L("保存在 ~/.omni/http-history", "Saved in ~/.omni/http-history"), false, false, 140,
			simpleOpts(i18n.L("最近 50 次", "Last 50"), i18n.L("最近 200 次", "Last 200"), i18n.L("不保存", "Do not save")))
		setBoolRow(c, p, s, "http.response.formatJson", i18n.L("JSON 响应自动格式化", "Auto-format JSON responses"), "", false, false)
		setSelectRow(c, p, s, "http.response.foldSize", i18n.L("响应体超过多大时折叠", "Fold large responses above"), "", false, true, 110, simpleOpts("1 MB", "5 MB", "20 MB"))
	})
}

/* ── 24. 工具 · SSH 与 SFTP (ssh) ────────────────────────────────────────── */
func renderSSHPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("SSH 与 SFTP", "SSH & SFTP"),
		i18n.L("远程主机的连接、SFTP 文件浏览和 Agent 在主机上的权限。主机列表可以从 ~/.ssh/config 导入。",
			"Remote SSH connections, SFTP browsing, and Agent host policies. Hosts can be imported from ~/.ssh/config."))

	setCard(c, p, i18n.L("连接", "Connection"), "", nil, func() {
		setRow(c, p, s, "", i18n.L("主机列表", "SSH Hosts"),
			fmt.Sprintf(i18n.L("支持手动新增（HexHub 风格）或从 ~/.ssh/config 导入 · 当前 %d 台", "Add manually or import from ~/.ssh/config · %d host(s)"), len(s.SSHHosts)),
			false, false, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", i18n.L("新增服务器…", "New Server…"), "").Clicked() {
						s.OpenNewSSHHostModal()
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "download", i18n.L("导入 config", "Import config"), "").Clicked() {
						n := s.ImportSSHConfig()
						s.Toast("ok", fmt.Sprintf(i18n.L("已从 ~/.ssh/config 导入 %d 台主机", "Imported %d host(s) from ~/.ssh/config"), n))
					}
				})
			})
		setSelectRow(c, p, s, "ssh.auth", i18n.L("认证方式", "Authentication"), "", false, false, 190,
			simpleOpts(i18n.L("SSH Agent（推荐）", "SSH Agent (Recommended)"), i18n.L("密钥文件", "Identity file"), i18n.L("密码（保存在钥匙串）", "Password (Keychain)")))
		setBoolRow(c, p, s, "ssh.keepAlive", i18n.L("保持连接", "Keep alive"), i18n.L("每 30 秒发送一次 keepalive", "Sends keepalive every 30s"), false, false)
		setBoolRow(c, p, s, "ssh.reconnect", i18n.L("断线后自动重连", "Auto-reconnect"), "", false, true)
	})

	setCard(c, p, "SFTP", "", nil, func() {
		setSegRow(c, p, s, "sftp.doubleClick",
			i18n.L("双击文件时", "Double-click file action"),
			i18n.L("双击目录总是进入目录", "Double-clicking a folder always navigates into it"),
			false, false, []widgets.SegItem{
				{ID: "preview", Label: i18n.L("只读预览", "Read-only Preview")},
				{ID: "download", Label: i18n.L("下载", "Download")},
			})
		setBoolRow(c, p, s, "sftp.showHidden", i18n.L("默认显示隐藏文件", "Show hidden files by default"), i18n.L("以 . 开头的文件和目录", "Files and directories starting with ."), false, false)
		setInputRow(c, p, s, "sftp.downloadDir", i18n.L("下载位置", "Download directory"), "", false, false, 190, true, "")
		setSelectRow(c, p, s, "sftp.conflict", i18n.L("遇到同名文件", "On filename conflict"), i18n.L("上传或下载时", "During upload or download"), false, false, 190, []widgets.SelectOption{
			{Value: "ask", Label: i18n.L("每次询问", "Ask every time")},
			{Value: "keep", Label: i18n.L("保留两者（自动改名）", "Keep both (auto-rename)")},
			{Value: "overwrite", Label: i18n.L("覆盖", "Overwrite")},
		})
		setSelectRow(c, p, s, "sftp.parallel", i18n.L("同时传输的文件数", "Parallel transfers"), "", false, false, 90, simpleOpts("1", "2", "4"))
		setSelectRow(c, p, s, "sftp.downloadFolder", i18n.L("下载目录时", "When downloading a folder"), "", false, true, 230, []widgets.SelectOption{
			{Value: "tar", Label: i18n.L("在服务器上打包为 .tar.gz 再下载", "Pack as .tar.gz on server first")},
			{Value: "each", Label: i18n.L("逐个文件下载", "Download files individually")},
		})
	})

	setCard(c, p, i18n.L("安全", "Security"), "", nil, func() {
		setRow(c, p, s, "", i18n.L("生产主机上的写操作需要确认", "Confirm writes on production hosts"),
			i18n.L("上传、删除、重命名、修改权限；每次确认并记录审计日志", "Upload, delete, rename, chmod always confirm and log to audit"),
			false, false, func() {
				setAlwaysChip(c, p, false, "")
			})
		setSelectRow(c, p, s, "ssh.agentPolicy", i18n.L("新主机的 Agent 策略", "Default Agent policy for new hosts"),
			i18n.L("每台主机可以单独设置", "Can be overridden per host"), false, false, 170,
			simpleOpts(i18n.L("只读命令白名单", "Read-only allowlist"), i18n.L("需审批", "Ask"), i18n.L("仅端口转发", "Port forward only"), i18n.L("禁止", "Deny")))
		setBoolRow(c, p, s, "ssh.audit", i18n.L("记录操作审计日志", "Record audit log"), i18n.L("保存在 ~/.omni/logs/ssh-audit.log", "Saved to ~/.omni/logs/ssh-audit.log"), false, true)
	})
}

/* ── 25. 数据与高级 · 已归档线程 (archived) ──────────────────────────────── */
func renderArchivedPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("已归档线程", "Archived Threads"),
		i18n.L("归档的线程不在侧栏中显示，对话记录和 Worktree 保留；恢复后回到原来的项目下。",
			"Archived threads are hidden from the sidebar while preserving chat history and Worktrees."))

	var list []*state.Thread
	for _, th := range s.Threads {
		if th.Archived {
			list = append(list, th)
		}
	}
	sub := ""
	if len(list) > 0 {
		sub = fmt.Sprintf(i18n.L("%d 个", "%d thread(s)"), len(list))
	}
	setCard(c, p, "", sub, nil, func() {
		if len(list) == 0 {
			ui.Column(c).FillWidth().Padding(32, 16).AlignItems(ui.Center).Gap(6).Children(func() {
				widgets.Icon(c, "archive", 22, p.Tx3)
				ui.Text(c, i18n.L("还没有归档的线程", "No archived threads")).FontSize(13).FontWeight(500).TextColor(p.Tx2)
				ui.Text(c, i18n.L("在侧栏中右键线程（或悬停后点「⋯」），选择「归档」", "Right-click any thread in the sidebar and choose Archive")).FontSize(11.5).TextColor(p.Tx3)
			})
			return
		}
		for idx, th := range list {
			t := th
			row := ui.Row(c).FillWidth().Padding(10, 16).AlignItems(ui.Center).Gap(10)
			if idx < len(list)-1 {
				row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
			}
			row.Children(func() {
				if pr := s.ProjectByID(t.Project); pr != nil {
					widgets.ProjTile(c, pr.Abbr, pr.Color, 18)
				}
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, t.Title).FontSize(13).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…")
					ui.Text(c, fmt.Sprintf("%s · %s · %s", t.Project, t.Branch, t.TimeLabel)).FontSize(11.5).TextColor(p.Tx3).SingleLine()
				})
				if widgets.Btn(c, p, widgets.BtnDefault, 24, "archive-restore", i18n.L("恢复", "Restore"), "").Clicked() {
					t.Archived = false
					s.Toast("ok", i18n.L("已恢复线程：", "Restored thread: ")+t.Title)
				}
				if widgets.IconBtn(c, p, "trash-2", i18n.L("删除线程", "Delete thread"), 24, p.Tx3, false).Clicked() {
					for i, x := range s.Threads {
						if x.ID == t.ID {
							s.Threads = append(s.Threads[:i], s.Threads[i+1:]...)
							break
						}
					}
					s.Toast("info", i18n.L("已删除归档线程", "Deleted archived thread"))
				}
			})
		}
	})
}

/* ── 26. 数据与高级 · 数据与隐私 (privacy) ───────────────────────────────── */
func renderPrivacyPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("数据与隐私", "Data & Privacy"), "")

	setCard(c, p, "", "", nil, func() {
		setBoolRow(c, p, s, "privacy.telemetry", i18n.L("使用统计", "Usage telemetry"),
			i18n.L("仅匿名功能使用次数，不含代码与提示词", "Anonymous feature counts only; never code or prompts"), false, false)
		setRow(c, p, s, "", i18n.L("代码只发送给你配置的模型接入", "Code sent only to your configured providers"),
			i18n.L("Omni 自身没有云端中转", "Omni runs locally with zero cloud relay"), false, false, func() {
				setAlwaysChip(c, p, true, i18n.L("始终", "Always"))
			})
		setRow(c, p, s, "", i18n.L("API Key 存储", "API Key storage"), "", false, false, func() {
			setAlwaysChip(c, p, false, i18n.L("macOS 钥匙串", "macOS Keychain"))
		})
		setSelectRow(c, p, s, "privacy.retentionDays", i18n.L("线程记录保留", "Thread history retention"), "", false, false, 110,
			simpleOpts("30 天", "90 天", i18n.L("永久", "Forever")))
		setRow(c, p, s, "", i18n.L("导出 / 清除本地数据", "Export / Clear local data"), "", false, true, func() {
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "", i18n.L("导出", "Export"), "").Clicked() {
				raw, _ := s.Settings.ExportJSON()
				c.WriteClipboard(raw)
				s.Toast("ok", i18n.L("已导出本地配置到剪贴板", "Exported local data to clipboard"))
			}
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "", i18n.L("清除…", "Clear…"), "").Clicked() {
				s.Toast("info", i18n.L("本地数据目录：~/.omni/", "Local data directory: ~/.omni/"))
			}
		})
	})
}

/* ── 27. 数据与高级 · 高级设置 (advanced) ────────────────────────────────── */
func renderAdvancedPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("高级设置", "Advanced"),
		i18n.L("不常用的选项。修改后可能需要重启 Omni。", "Less common options. Some changes may require restarting Omni."))

	setCard(c, p, i18n.L("编辑器与索引", "Editor & Indexing"), "", nil, func() {
		setInputRow(c, p, s, "advanced.maxFileMB", i18n.L("可以打开的最大文件", "Maximum openable file size"),
			i18n.L("超过后以只读、无高亮的方式打开", "Larger files open read-only without syntax highlighting"), false, false, 76, true, "MB")
		setChipsRow(c, p, s, "advanced.excludeDirs", i18n.L("索引时排除的目录", "Excluded index directories"), "", false, false, "")
		setSelectRow(c, p, s, "advanced.indexCores", i18n.L("后台索引使用的 CPU 核数", "Background indexing CPU cores"), "", false, true, 100,
			simpleOpts(i18n.L("自动", "Auto"), "2", "4", "8"))
	})

	setCard(c, p, i18n.L("工作区与语言服务", "Workspaces & Language Servers"), "", nil, func() {
		setSelectRow(c, p, s, "advanced.warmWorkspaces", i18n.L("保持运行的语言服务", "Warm language servers"),
			i18n.L("当前工作区始终运行；其余工作区的语言服务休眠，只用缓存的索引支持搜索和跳转", "Active workspace stays warm; others hibernate with cached symbol index"),
			false, false, 200, []widgets.SelectOption{
				{Value: "1", Label: i18n.L("当前 + 最近 1 个工作区", "Current + 1 recent")},
				{Value: "2", Label: i18n.L("当前 + 最近 2 个工作区", "Current + 2 recent")},
				{Value: "4", Label: i18n.L("当前 + 最近 4 个工作区", "Current + 4 recent")},
			})
		setSelectRow(c, p, s, "advanced.lspMemoryBudget", i18n.L("语言服务内存预算", "LSP memory budget"),
			i18n.L("超出时先停掉最久没用的工作区", "Evicts least-recently-used workspace first"), false, false, 110,
			simpleOpts("2 GB", "3 GB", "4 GB", i18n.L("不限", "Unlimited")))
		setBoolRow(c, p, s, "advanced.shareBaseIndex", i18n.L("同一项目的 Worktree 共用基础索引", "Share base symbol index across Worktrees"),
			i18n.L("按文件内容哈希缓存；每个 Worktree 只额外索引与 main 不同的文件", "Caches by content hash; each Worktree only indexes modified files"), false, false)
		setSelectRow(c, p, s, "advanced.bgDiagnostics", i18n.L("后台工作区的诊断", "Background workspace diagnostics"), "", false, true, 180,
			simpleOpts(i18n.L("Agent 需要时再计算", "Compute on Agent demand"), i18n.L("实时计算", "Compute continuously")))
	})

	setCard(c, p, "Agent", "", nil, func() {
		setSelectRow(c, p, s, "advanced.contextBudget", i18n.L("单个线程的上下文预算", "Per-thread context budget"),
			i18n.L("超过后自动压缩较早的对话", "Automatically compacts older turns when exceeded"), false, false, 140,
			simpleOpts(i18n.L("自动", "Auto"), "200K tokens", "1M tokens"))
		setInputRow(c, p, s, "advanced.maxConcurrentThreads", i18n.L("同时运行的 Agent 线程上限", "Max concurrent Agent threads"), "", false, false, 76, true, "")
		setBoolRow(c, p, s, "advanced.toolCallLogs", i18n.L("记录完整的工具调用日志", "Record full tool-call logs"),
			i18n.L("用于排查问题，日志保存在 ~/.omni/logs", "Saved to ~/.omni/logs for troubleshooting"), false, true)
	})

	setCard(c, p, i18n.L("实验性功能", "Experimental"), "", nil, func() {
		setBoolRow(c, p, s, "advanced.multiAgentWorkflow", i18n.L("多 Agent 协作（工作流画布中的并行节点）", "Multi-Agent parallel workflow nodes"), "", false, false)
		setBoolRow(c, p, s, "advanced.cloudEnv", i18n.L("云端运行环境", "Cloud workspaces"),
			i18n.L("在云端 Worktree 中运行线程，关闭电脑后继续", "Run threads in cloud Worktrees even while offline"), false, true)
	})
}
