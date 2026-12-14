package settingsview

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/keymap"
	"omni/internal/policy"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workspace"
)

func renderPage(c *ui.Context, p theme.Palette, s *state.AppState, id, query string, filterMod, filterProj bool) {
	switch id {
	case "general":
		renderGeneralPage(c, p, s)
	case "appearance":
		renderAppearancePage(c, p, s)
	case "layout":
		renderLayoutPage(c, p, s)
	case "notify":
		renderNotifyPage(c, p, s)
	case "keymap":
		renderKeymapPage(c, p, s)
	case "models":
		renderModelsPage(c, p, s)
	case "agent":
		renderAgentPage(c, p, s)
	case "personal":
		renderPersonalPage(c, p, s)
	case "mcp":
		renderMCPPage(c, p, s)
	case "computeruse":
		renderComputerUsePage(c, p, s)
	case "voice":
		renderVoicePage(c, p, s)
	case "usage":
		renderUsagePage(c, p, s)
	case "git":
		renderGitPage(c, p, s)
	case "worktrees":
		renderWorktreesPage(c, p, s)
	case "env":
		renderEnvPage(c, p, s)
	case "editor":
		renderEditorPage(c, p, s)
	case "font":
		renderFontPage(c, p, s)
	case "langs":
		renderLangsPage(c, p, s)
	case "navigation":
		renderNavigationPage(c, p, s)
	case "codestyle":
		renderCodeStylePage(c, p, s)
	case "terminal":
		renderTerminalPage(c, p, s)
	case "run":
		renderRunPage(c, p, s)
	case "database":
		renderDatabasePage(c, p, s)
	case "http":
		renderHTTPPage(c, p, s)
	case "ssh":
		renderSSHPage(c, p, s)
	case "archived":
		renderArchivedPage(c, p, s)
	case "privacy":
		renderPrivacyPage(c, p, s)
	case "advanced":
		renderAdvancedPage(c, p, s)
	default:
		renderGeneralPage(c, p, s)
	}
}

/* ── 1. Omni · 通用 (general) ────────────────────────────────────────────── */
func renderGeneralPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("通用", "General"), "")

	setCard(c, p, i18n.L("启动", "Startup"), "", nil, func() {
		setBoolRow(c, p, s, "app.reopenLast",
			i18n.L("启动时恢复上次的项目与线程", "Reopen last projects and threads on startup"),
			i18n.L("包括打开的文件、工具窗口布局与 Agent 会话", "Includes open files, tool window layout, and Agent sessions"),
			false, false)
		setInputRow(c, p, s, "app.defaultProjectDir",
			i18n.L("默认项目目录", "Default project directory"),
			i18n.L("「打开」与「克隆」时默认使用的位置", "Default location for Open and Clone dialogs"),
			false, true, 190, true, "")
	})

	setCard(c, p, i18n.L("界面", "Interface"), "", nil, func() {
		setRow(c, p, s, "app.locale",
			i18n.L("界面语言", "Interface Language"),
			i18n.L("即时切换简体中文 / English，无需重启", "Switch between Chinese and English instantly"),
			false, false, func() {
				cur := "简体中文"
				if s.Locale == "en" {
					cur = "English"
				}
				next := widgets.Select(c, p, cur, 150, []widgets.SelectOption{
					{Value: "简体中文", Label: "简体中文"},
					{Value: "English", Label: "English"},
				}, i18n.L("界面语言", "Interface Language"))
				if next != cur {
					s.SetLocale(next)
				}
			})
		setSelectRow(c, p, s, "app.openFileWith",
			i18n.L("打开文件的方式", "Open files with"),
			i18n.L("点击线程中的文件或 Diff 时", "When clicking files or diffs inside a thread"),
			false, false, 190, []widgets.SelectOption{
				{Value: "omni", Label: i18n.L("在 Omni 编辑器中打开", "Open in Omni Editor")},
				{Value: "goland", Label: "GoLand"},
				{Value: "vscode", Label: "VS Code"},
				{Value: "cursor", Label: "Cursor"},
			})
		setSegRow(c, p, s, "composer.send",
			i18n.L("发送消息", "Send message"),
			i18n.L("多行输入时可以改为 ⌘⏎ 发送，避免误发", "Use ⌘⏎ for multiline input to avoid accidental sends"),
			false, true, []widgets.SegItem{
				{ID: "enter", Label: i18n.L("⏎ 发送", "⏎ Send")},
				{ID: "cmd", Label: i18n.L("⌘⏎ 发送", "⌘⏎ Send")},
			})
	})

	setCard(c, p, i18n.L("系统", "System"), "", nil, func() {
		setBoolRow(c, p, s, "app.keepAwake",
			i18n.L("保持唤醒", "Keep awake"),
			i18n.L("有 Agent 或自动化运行时阻止系统休眠", "Prevent system sleep while an Agent or automation is running"),
			false, false)
		setBoolRow(c, p, s, "app.menuBar",
			i18n.L("在菜单栏显示 Omni", "Show Omni in menu bar"),
			i18n.L("显示运行中的线程数量，可以快速批准请求", "Shows active threads and allows quick approvals"),
			false, false)
		setSelectRow(c, p, s, "app.updateChannel",
			i18n.L("更新通道", "Update channel"), "", false, true, 130,
			[]widgets.SelectOption{
				{Value: "稳定版", Label: i18n.L("稳定版", "Stable")},
				{Value: "预览版", Label: i18n.L("预览版", "Preview")},
			})
	})
}

/* ── 2. Omni · 外观 (appearance) ─────────────────────────────────────────── */
func renderAppearancePage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("外观", "Appearance"), "")

	setCard(c, p, i18n.L("主题", "Theme"), "", nil, func() {
		// 3 Miniature Theme Preview Cards (.theme-cards)
		ui.Row(c).FillWidth().Padding(14, 16).Gap(12).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Children(func() {
			curTheme := fmt.Sprint(s.Settings.Get("ui.theme"))
			if curTheme == "" {
				curTheme = s.Layout.Theme
			}
			for _, tc := range []struct {
				id, label string
			}{
				{"dark", i18n.L("深色", "Dark")},
				{"light", i18n.L("浅色", "Light")},
				{"system", i18n.L("跟随系统", "System")},
			} {
				item := tc
				active := curTheme == item.id
				card := ui.ButtonBase(c).Grow(1).Padding(8).Radius(9).Border(1, p.Line2).
					Cursor(ui.CursorPointer).Label(item.label)
				if active {
					card.Background(p.AccentWeak).Border(1.5, p.Accent)
				} else if card.Hovered() {
					card.Background(p.BgHover)
				} else {
					card.Background(p.BgInput)
				}
				card.Children(func() {
					ui.Column(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						// Miniature IDE window preview (.tc-prev)
						prev := ui.Row(c).FillWidth().Height(52).Radius(6).Border(1, p.Line2).Clip()
						switch item.id {
						case "dark":
							prev.Background(ui.Hex("#141519")).Children(func() {
								ui.Box(c).Width(36).FillHeight().Background(ui.Hex("#1a1b20")).BorderWidth(0, 1, 0, 0).BorderColor(ui.Hex("#2a2d35"))
								ui.Column(c).Grow(1).FillHeight().Padding(7).Gap(5).Children(func() {
									ui.Box(c).Width(68).Height(6).Radius(3).Background(ui.Hex("#6f8cff").Alpha(0.75))
									ui.Box(c).Width(92).Height(5).Radius(2.5).Background(ui.Hex("#2e323c"))
									ui.Box(c).Width(56).Height(5).Radius(2.5).Background(ui.Hex("#262a33"))
								})
							})
						case "light":
							prev.Background(ui.Hex("#ffffff")).Children(func() {
								ui.Box(c).Width(36).FillHeight().Background(ui.Hex("#f3f4f6")).BorderWidth(0, 1, 0, 0).BorderColor(ui.Hex("#e2e5ea"))
								ui.Column(c).Grow(1).FillHeight().Padding(7).Gap(5).Children(func() {
									ui.Box(c).Width(68).Height(6).Radius(3).Background(ui.Hex("#4c6ef5").Alpha(0.85))
									ui.Box(c).Width(92).Height(5).Radius(2.5).Background(ui.Hex("#dde1e8"))
									ui.Box(c).Width(56).Height(5).Radius(2.5).Background(ui.Hex("#e8ebf0"))
								})
							})
						default: // system: split dark left + light right
							prev.Children(func() {
								ui.Column(c).Grow(1).FillHeight().Background(ui.Hex("#141519")).Padding(7).Gap(5).Children(func() {
									ui.Box(c).Width(42).Height(6).Radius(3).Background(ui.Hex("#6f8cff").Alpha(0.75))
									ui.Box(c).Width(54).Height(5).Radius(2.5).Background(ui.Hex("#2e323c"))
								})
								ui.Column(c).Grow(1).FillHeight().Background(ui.Hex("#ffffff")).Padding(7).Gap(5).Children(func() {
									ui.Box(c).Width(42).Height(6).Radius(3).Background(ui.Hex("#4c6ef5").Alpha(0.85))
									ui.Box(c).Width(54).Height(5).Radius(2.5).Background(ui.Hex("#dde1e8"))
								})
							})
						}
						fg := p.Tx2
						if active {
							fg = p.Tx
						}
						ui.Text(c, item.label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
					})
				})
				if card.Clicked() {
					s.Settings.Set("ui.theme", item.id)
				}
			}
		})

		// Accent color dots (.acc-dot)
		setRow(c, p, s, "ui.accent", i18n.L("强调色", "Accent color"), "", false, false, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				for _, hex := range []string{"#6f8cff", "#4cc38a", "#e6b450", "#f2646a", "#a98bff"} {
					h := hex
					active := strings.EqualFold(s.Layout.Accent, h)
					wrap := ui.ButtonBase(c).Size(24, 24).Radius(12).Center().Cursor(ui.CursorPointer).Label(i18n.L("强调色 ", "Accent ") + h)
					if active {
						wrap.Border(1.5, ui.Hex(h))
					}
					wrap.Children(func() {
						ui.Box(c).Size(16, 16).Radius(8).Background(ui.Hex(h))
					})
					if wrap.Clicked() {
						s.Settings.Set("ui.accent", h)
					}
				}
			})
		})

		setSelectRow(c, p, s, "ui.codeScheme",
			i18n.L("代码配色", "Code color scheme"),
			i18n.L("编辑器、Diff 与终端", "Editor, Diff, and Terminal"),
			false, true, 160, simpleOpts("Omni Dark", "Darcula", "GitHub Light", "One Dark"))
	})

	setCard(c, p, i18n.L("密度与排版", "Density & Typography"), "", nil, func() {
		setSegRow(c, p, s, "ui.density",
			i18n.L("界面密度", "UI density"),
			i18n.L("紧凑模式缩小行高与间距，接近 GoLand 的密度", "Compact mode reduces line heights and spacing like GoLand"),
			false, false, []widgets.SegItem{
				{ID: "normal", Label: i18n.L("标准", "Standard")},
				{ID: "compact", Label: i18n.L("紧凑", "Compact")},
			})
		setSelectRow(c, p, s, "ui.fontSize", i18n.L("界面字号", "UI font size"), "", false, false, 100, simpleOpts("12", "13", "14"))
		setSelectRow(c, p, s, "ui.chatWidth", i18n.L("对话区最大宽度", "Max thread width"), "", false, true, 120, []widgets.SelectOption{
			{Value: "760px", Label: "760px"},
			{Value: "960px", Label: "960px"},
			{Value: "全宽", Label: i18n.L("全宽", "Full width")},
		})
	})

	setCard(c, p, i18n.L("线程", "Threads"), "", nil, func() {
		setSegRow(c, p, s, "ui.threadDetail",
			i18n.L("线程详细程度", "Thread verbosity"),
			i18n.L("工具调用、命令输出在对话中的展示方式", "How tool calls and command outputs appear in threads"),
			false, false, []widgets.SegItem{
				{ID: "brief", Label: i18n.L("只看摘要", "Summary")},
				{ID: "normal", Label: i18n.L("标准", "Standard")},
				{ID: "full", Label: i18n.L("全部展开", "Expanded")},
			})
		setBoolRow(c, p, s, "ui.showThinking",
			i18n.L("显示 Agent 的推理过程", "Show Agent reasoning"),
			i18n.L("默认折叠，点击展开", "Collapsed by default, click to expand"),
			false, true)
	})
}

/* ── 3. Omni · 窗口布局 (layout) ─────────────────────────────────────────── */
func renderLayoutPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("窗口布局", "Window Layout"),
		i18n.L("标题栏右侧的布局按钮可以快速切换；拖动工具窗口标题栏或右侧图标也能移动位置。布局会自动保存在本机。",
			"Switch quickly from the layout button in the title bar, or rearrange tool windows freely. Layout persists locally."))

	setCard(c, p, i18n.L("面板", "Panels"), "", nil, func() {
		setRow(c, p, s, "ide.enabled", i18n.L("启用 IDE 模块", "Enable IDE module"),
			i18n.L("关闭后将停用调试 (Debug)、运行、终端、数据库、HTTP、SSH 等 IDE 工具，保留目录树、文件内容查看与 Git 功能", "Turn off to disable Debug, Run, Terminal, Database, HTTP, and SSH while keeping Project File Tree, File Viewer, and Git"),
			false, false, func() {
				ideOn := !s.Layout.IDEDisabled
				next := widgets.ToggleSwitch(c, p, ideOn, i18n.L("启用 IDE 模块", "Enable IDE module"))
				if next != ideOn {
					s.SetIDEDisabled(!next)
					if next {
						s.Toast("ok", i18n.L("已启用完整 IDE 模块", "Full IDE module enabled"))
					} else {
						s.Toast("ok", i18n.L("已关闭 IDE 与调试功能（保留目录树、文件查看与 Git）", "IDE & Debug disabled (Files & Git preserved)"))
					}
				}
			})
		if !s.Layout.IDEDisabled {
			setRow(c, p, s, "", i18n.L("Agent 面板", "Agent panel"),
				i18n.L("收起后 IDE 占满窗口，左侧保留一条 Agent 快捷栏", "When collapsed, IDE fills the window with a compact Agent rail on the left"),
				false, false, func() {
					cur := "1"
					if s.Layout.AgentCollapsed {
						cur = "0"
					}
					next := widgets.Segmented(c, p, cur, 24, []widgets.SegItem{
						{ID: "1", Label: i18n.L("展开", "Expanded")},
						{ID: "0", Label: i18n.L("收起", "Collapsed")},
					}, false)
					if next != cur {
						s.SetAgentCollapsed(next == "0")
					}
				})
		}
		setRow(c, p, s, "", i18n.L("线程侧栏", "Thread sidebar"), "", false, s.Layout.IDEDisabled, func() {
			on := !s.Layout.AgentCollapsed && !s.Layout.SidebarHidden
			next := widgets.ToggleSwitch(c, p, on, i18n.L("线程侧栏", "Thread sidebar"))
			if next != on {
				if next && s.Layout.AgentCollapsed {
					s.SetAgentCollapsed(false)
				}
				s.Layout.SidebarHidden = !next
				s.SaveLayout()
			}
		})
		if !s.Layout.IDEDisabled {
			setRow(c, p, s, "", i18n.L("布局预设", "Layout presets"), "", false, true, func() {
				ui.Row(c).Gap(6).Wrap().Children(func() {
					presets := []struct {
						id, icon, label string
					}{
						{"agent", "bot-message-square", i18n.L("Agent 优先", "Agent First")},
						{"balanced", "columns-2", i18n.L("双栏均衡", "Balanced")},
						{"ide", "code-xml", i18n.L("IDE 优先", "IDE First")},
						{"focus", "panel-left", i18n.L("专注对话", "Chat Focus")},
					}
					for _, pr := range presets {
						item := pr
						if widgets.Btn(c, p, widgets.BtnDefault, 26, item.icon, item.label, "").Clicked() {
							s.Layout.ApplyPreset(item.id)
							s.SaveLayout()
							s.Toast("ok", i18n.L("已切换布局：", "Applied layout: ")+item.label)
						}
					}
				})
			})
		}
	})

	if s.Layout.IDEDisabled {
		ui.Row(c).FillWidth().Padding(11, 14).Radius(9).Background(p.AccentSoft).Border(1, p.AccentLine).AlignItems(ui.Center).Gap(10).Children(func() {
			widgets.Icon(c, "info", 15, p.Accent)
			ui.Text(c, i18n.L("当前已关闭 IDE 模块：调试 (Debug)、运行、终端、数据库、HTTP、SSH 等工具均已停用，保留目录树、文件内容查看与 Git（变更审查 / 提交历史）。随时可重新开启上方开关恢复完整 IDE。",
				"IDE module is disabled: Debug, Run, Terminal, Database, HTTP, and SSH are turned off while Project Directory Tree, File Content Viewer, and Git (Changes & History) remain available. Re-enable anytime above.")).
				FontSize(12).TextColor(p.Tx2).Grow(1).MinWidth(0)
		})
		return
	}

	setCard(c, p, i18n.L("右侧与线程的联动", "IDE & Thread Synchronization"), "", nil, func() {
		setSelectRow(c, p, s, "layout.followThread",
			i18n.L("切换线程时", "When switching threads"),
			i18n.L("右侧 IDE 切到线程所在的工作区（项目 + Worktree），并恢复该工作区的标签和文件树", "Switches the IDE to the thread's workspace and restores tabs and file tree"),
			false, false, 210, []widgets.SelectOption{
				{Value: "follow", Label: i18n.L("跟随线程的工作区", "Follow thread workspace")},
				{Value: "lock", Label: i18n.L("不跟随（相当于一直锁定）", "Do not follow (locked)")},
				{Value: "ask", Label: i18n.L("每次询问", "Ask every time")},
			})
		setRow(c, p, s, "",
			i18n.L("后台线程完成或请求批准时", "When background thread finishes or asks approval"),
			i18n.L("不切换右侧，只在侧栏和状态栏提示", "Never hijacks focus; notifies via sidebar and status bar only"),
			false, false, func() {
				setAlwaysChip(c, p, false, i18n.L("不切换", "Never switch"))
			})
		setSelectRow(c, p, s, "layout.kbDelay",
			i18n.L("在侧栏用键盘浏览线程时", "When browsing threads via keyboard"),
			i18n.L("停留片刻或按回车后才切换右侧，避免频繁切换", "Delays IDE switch to prevent rapid thrashing"),
			false, true, 170, []widgets.SelectOption{
				{Value: "停留 300 毫秒后", Label: i18n.L("停留 300 毫秒后", "After 300ms pause")},
				{Value: "只在按回车时", Label: i18n.L("只在按回车时", "Only on Enter")},
			})
	})

	// Tool window visibility & docking table (.dock-tbl)
	setCard(c, p, i18n.L("IDE 工具窗口开关与位置", "IDE Tool Windows & Positions"),
		i18n.L("可单独关闭不需要的工具窗口（如数据库、HTTP、SSH），关闭后从右侧工具条隐藏。",
			"Disable individual tool windows (e.g. Database, HTTP, SSH) to hide them from the right tool stripe."), nil, func() {
		tools := []struct {
			id      dock.ToolID
			icon    string
			label   string
			kbd     string
		}{
			{dock.ToolEditor, "code-xml", i18n.L("编辑器", "Editor"), "⌘1"},
			{dock.ToolChanges, "file-diff", i18n.L("改动", "Changes"), "⌘0"},
			{dock.ToolGit, "git-branch", "Git", "⌘9"},
			{dock.ToolRun, "play", i18n.L("运行", "Run"), "⌘4"},
			{dock.ToolDebug, "bug", i18n.L("调试", "Debug"), "⌘5"},
			{dock.ToolTerminal, "square-terminal", i18n.L("终端", "Terminal"), "⌥F12"},
			{dock.ToolDatabase, "database", i18n.L("数据库", "Database"), "⌘7"},
			{dock.ToolHTTP, "globe", i18n.L("HTTP 客户端", "HTTP Client"), "⌘8"},
			{dock.ToolSSH, "server", i18n.L("SSH 与 SFTP", "SSH & SFTP"), "⌘6"},
			{dock.ToolFind, "search", i18n.L("查找", "Find"), "⌘3"},
		}
		dockItems := []widgets.SegItem{
			{ID: string(dock.SideMain), Icon: "panel-top", Label: i18n.L("主区域", "Main")},
			{ID: string(dock.SideBottom), Icon: "panel-bottom", Label: i18n.L("底部", "Bottom")},
			{ID: string(dock.SideRight), Icon: "panel-right", Label: i18n.L("右侧", "Right")},
			{ID: string(dock.SideFloat), Icon: "picture-in-picture-2", Label: i18n.L("浮动", "Float")},
		}
		for idx, t := range tools {
			tool := t
			enabled := s.Layout.IsToolEnabled(tool.id)
			row := ui.Row(c).FillWidth().Padding(9, 16).AlignItems(ui.Center).Gap(12)
			if idx < len(tools)-1 {
				row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
			}
			row.Children(func() {
				nextOn := widgets.ToggleSwitch(c, p, enabled, tool.label)
				if nextOn != enabled {
					s.Layout.SetToolEnabled(tool.id, nextOn)
					s.SaveLayout()
				}
				lblCol := p.Tx
				icCol := p.Tx2
				if !enabled {
					lblCol = p.Tx3
					icCol = p.Tx3
				}
				ui.Row(c).Width(138).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
					widgets.Icon(c, tool.icon, 14, icCol)
					ui.Text(c, tool.label).FontSize(12.5).TextColor(lblCol).SingleLine()
				})
				ui.Row(c).Grow(1).AlignItems(ui.Center).Children(func() {
					if !enabled {
						ui.Text(c, i18n.L("已关闭", "Disabled")).FontSize(12).TextColor(p.Tx3)
					} else if tool.id == dock.ToolEditor {
						ui.Text(c, i18n.L("固定在主区域", "Pinned to Main area")).FontSize(12).TextColor(p.Tx3)
					} else {
						cur := string(s.Layout.SideOf(tool.id))
						next := widgets.Segmented(c, p, cur, 22, dockItems, false)
						if next != cur {
							s.Layout.MoveTo(tool.id, dock.Side(next))
							s.SaveLayout()
						}
					}
				})
				ui.Text(c, tool.kbd).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine()
			})
		}
	})

	setCard(c, p, i18n.L("调试面板", "Debug Panel"), "", nil, func() {
		setRow(c, p, s, "", i18n.L("帧 / 变量排列", "Frames / Variables layout"),
			i18n.L("自动：面板宽度小于 560px 时改为上下排列", "Auto: stacks vertically when panel is narrower than 560px"),
			false, false, func() {
				cur := s.DebugLayout
				if cur == "" {
					cur = "auto"
				}
				next := widgets.Select(c, p, cur, 120, []widgets.SelectOption{
					{Value: "auto", Label: i18n.L("自动", "Auto")},
					{Value: "h", Label: i18n.L("左右", "Horizontal")},
					{Value: "v", Label: i18n.L("上下", "Vertical")},
				}, i18n.L("帧 / 变量排列", "Frames / Variables layout"))
				s.DebugLayout = next
			})
		setRow(c, p, s, "", i18n.L("源码预览", "Source preview"),
			i18n.L("自动：编辑器不可见时（例如调试窗口最大化或浮动）显示", "Auto: shows when editor is hidden or debug is floated"),
			false, false, func() {
				cur := s.DebugSrcMode
				if cur == "" {
					cur = "auto"
				}
				next := widgets.Select(c, p, cur, 120, []widgets.SelectOption{
					{Value: "auto", Label: i18n.L("自动", "Auto")},
					{Value: "show", Label: i18n.L("始终显示", "Always show")},
					{Value: "hide", Label: i18n.L("隐藏", "Hide")},
				}, i18n.L("源码预览", "Source preview"))
				s.DebugSrcMode = next
			})
		setRow(c, p, s, "", i18n.L("监视单独一栏", "Separate Watches pane"), "", false, false, func() {
			s.DebugWatchPane = widgets.ToggleSwitch(c, p, s.DebugWatchPane, i18n.L("监视单独一栏", "Separate Watches pane"))
		})
		setRow(c, p, s, "", i18n.L("控制台单独一栏", "Separate Console pane"), "", false, true, func() {
			s.DebugConsolePane = widgets.ToggleSwitch(c, p, s.DebugConsolePane, i18n.L("控制台单独一栏", "Separate Console pane"))
		})
	})

	setCard(c, p, "", "", nil, func() {
		setRow(c, p, s, "", i18n.L("恢复默认布局", "Reset default layout"),
			i18n.L("一键还原停靠位置、面板尺寸与调试面板排列", "Restores dock sides, split ratios, and debug panel layout"),
			false, true, func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "rotate-ccw", i18n.L("恢复默认", "Reset"), "").Clicked() {
					prevTheme, prevAcc := s.Layout.Theme, s.Layout.Accent
					s.Layout = dock.DefaultLayout()
					s.Layout.Theme = prevTheme
					s.Layout.Accent = prevAcc
					s.DebugLayout = "auto"
					s.DebugSrcMode = "auto"
					s.DebugWatchPane = false
					s.DebugConsolePane = false
					s.Toast("ok", i18n.L("已恢复默认窗口布局", "Restored default window layout"))
				}
			})
	})
}

/* ── 4. Omni · 通知 (notify) ─────────────────────────────────────────────── */
func renderNotifyPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("通知", "Notifications"),
		i18n.L("系统通知在 Omni 不在前台时发送；应用内的提示始终显示。", "OS notifications fire when Omni is unfocused; in-app toasts always show."))

	setCard(c, p, i18n.L("何时通知", "When to notify"), "", nil, func() {
		setSegRow(c, p, s, "notify.system", i18n.L("发送系统通知", "Send OS notifications"), "", false, false, []widgets.SegItem{
			{ID: "unfocused", Label: i18n.L("仅在 Omni 不在前台时", "When unfocused")},
			{ID: "always", Label: i18n.L("总是", "Always")},
			{ID: "never", Label: i18n.L("从不", "Never")},
		})
		setBoolRow(c, p, s, "notify.agentDone", i18n.L("Agent 完成任务", "Agent completes a task"), "", false, false)
		setBoolRow(c, p, s, "notify.agentApproval", i18n.L("Agent 需要批准", "Agent requires approval"),
			i18n.L("包括命令执行、网络访问与生产资源操作", "Includes commands, network access, and production actions"), false, false)
		setBoolRow(c, p, s, "notify.autoFail", i18n.L("自动化运行失败", "Automation run failed"),
			i18n.L("定时任务、事件触发的运行出错时", "When a scheduled or triggered automation errors"), false, false)
		setBoolRow(c, p, s, "notify.reviewComment", i18n.L("有新的审查评论", "New review comment"),
			i18n.L("PR 上的评论与 @omni 提及", "Comments on PRs and @omni mentions"), false, true)
	})

	setCard(c, p, i18n.L("提示音", "Sound & Quiet Hours"), "", nil, func() {
		setBoolRow(c, p, s, "notify.sound", i18n.L("播放提示音", "Play notification sound"), "", false, false)
		setRow(c, p, s, "notify.dndStart", i18n.L("勿扰时段", "Do Not Disturb"),
			i18n.L("这段时间内只记录到收件箱", "During these hours, items go to Inbox silently"),
			false, true, func() {
				start := fmt.Sprint(s.Settings.Get("notify.dndStart"))
				end := fmt.Sprint(s.Settings.Get("notify.dndEnd"))
				if widgets.InputBox(c, p, &start, "22:00", 72, true, i18n.L("勿扰开始", "DND start")) {
					s.Settings.Set("notify.dndStart", start)
				}
				ui.Text(c, i18n.L("至", "to")).FontSize(12).TextColor(p.Tx3)
				if widgets.InputBox(c, p, &end, "08:00", 72, true, i18n.L("勿扰结束", "DND end")) {
					s.Settings.Set("notify.dndEnd", end)
				}
			})
	})
}

/* ── 5. Omni · 快捷键 (keymap) ───────────────────────────────────────────── */
func renderKeymapPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("快捷键", "Keymap"),
		i18n.L("默认采用 GoLand 键位，并为 Agent 能力补充了专属快捷键。", "Defaults to GoLand keybindings extended with dedicated Agent shortcuts."))

	// Toolbar (.km-bar)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		curScheme := "GoLand (macOS)"
		if s.KeymapScheme == "win" {
			curScheme = "GoLand (Windows / Linux)"
		}
		next := widgets.Select(c, p, curScheme, 210, []widgets.SelectOption{
			{Value: "GoLand (macOS)", Label: "GoLand (macOS)"},
			{Value: "GoLand (Windows / Linux)", Label: "GoLand (Windows / Linux)"},
		}, i18n.L("键位方案", "Keymap scheme"))
		if next != curScheme {
			s.Settings.Set("keymap.scheme", next)
		}
		ui.Row(c).Width(220).Shrink(0).Children(func() {
			widgets.SearchBox(c, p, &s.SettingsKeymapQuery, i18n.L("按名称搜索操作", "Search actions by name"), 28)
		})
		ui.Spacer(c)
		if widgets.Btn(c, p, widgets.BtnDefault, 28, "rotate-ccw", i18n.L("恢复默认", "Reset Defaults"), "").Clicked() {
			s.Settings.Set("keymap.scheme", "GoLand (macOS)")
			s.SettingsKeymapQuery = ""
			s.Toast("ok", i18n.L("已恢复默认 GoLand 键位", "Restored default GoLand keymap"))
		}
	})

	q := strings.ToLower(strings.TrimSpace(s.SettingsKeymapQuery))
	var cats []string
	seenCat := map[string]bool{}
	for _, kb := range keymap.DefaultGoLand {
		if !seenCat[kb.Category] {
			seenCat[kb.Category] = true
			cats = append(cats, kb.Category)
		}
	}

	setCard(c, p, "", "", nil, func() {
		rowCount := 0
		for _, cat := range cats {
			var rows []keymap.Binding
			for _, kb := range keymap.DefaultGoLand {
				if kb.Category != cat {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(kb.Label+" "+kb.ID+" "+kb.Mac+" "+kb.Win), q) {
					continue
				}
				rows = append(rows, kb)
			}
			if len(rows) == 0 {
				continue
			}
			rowCount += len(rows)
			// Group header row (.grp)
			ui.Row(c).FillWidth().Padding(7, 16).Background(p.BgSide).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Children(func() {
				ui.Text(c, cat).FontSize(11.5).FontWeight(600).TextColor(p.Tx3)
			})
			for _, kb := range rows {
				sc := kb.Mac
				if s.KeymapScheme == "win" {
					sc = kb.Win
				}
				ui.Row(c).FillWidth().Padding(8, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Text(c, kb.Label).FontSize(12.5).TextColor(p.Tx).Grow(1)
					if sc != "" {
						widgets.Kbd(c, p, sc, false)
					} else {
						ui.Text(c, i18n.L("未绑定", "Unbound")).FontSize(11.5).TextColor(p.Tx3)
					}
				})
			}
		}
		if rowCount == 0 {
			ui.Box(c).FillWidth().Padding(24).Center().Children(func() {
				ui.Text(c, i18n.L("没有匹配的快捷键操作", "No matching actions")).FontSize(12.5).TextColor(p.Tx3)
			})
		}
	})
}

/* ── 6. Agent · 模型与接入 (models) ──────────────────────────────────────── */
func renderModelsPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("模型与接入", "Models & Providers"),
		i18n.L("Omni 不绑定任何模型厂商：可以直接驱动本机已登录的官方 CLI Agent，也可以用自己的 API Key 接入任何兼容服务，并为每个接入起一个自己的名字。",
			"Omni is vendor-neutral: drive official CLI agents already authenticated on your machine, or connect any compatible API with your own key."))

	var cliProvs, apiProvs []*state.Provider
	for _, pr := range s.Providers {
		if pr.Kind == "cli" {
			cliProvs = append(cliProvs, pr)
		} else {
			apiProvs = append(apiProvs, pr)
		}
	}

	// Section 1: 官方 CLI (2-column grid of .cli-card + dashed add-tile)
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, i18n.L("官方 CLI", "Official CLIs")).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.Text(c, i18n.L("自动检测 Claude / Codex / Antigravity / 通义千问 / 智谱 / Kimi / OpenCode / Ollama 并支持一键安装与更新", "Auto-detects Claude, Codex, Antigravity, Qwen, Zhipu GLM, Kimi, OpenCode, Ollama with live updates")).FontSize(12).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "circle-arrow-up", i18n.L("全部更新", "Update All"), "").Clicked() {
				s.UpdateAllInstalledCLIs()
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "refresh-cw", i18n.L("重新检测", "Rescan"), "").Clicked() {
				n := s.RescanCLIProviders()
				s.Toast("ok", fmt.Sprintf(i18n.L("已重新扫描本机环境，检测到 %d 个可用 CLI", "Rescanned environment: found %d installed CLI(s)"), n))
			}
		})

		// 2-column grid rows
		totalTiles := len(cliProvs) + 1
		for i := 0; i < totalTiles; i += 2 {
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Stretch).Children(func() {
				for col := 0; col < 2; col++ {
					idx := i + col
					if idx < len(cliProvs) {
						renderCLICard(c, p, s, cliProvs[idx])
					} else if idx == len(cliProvs) {
						// Dashed "+ 添加自定义 CLI Agent" tile (.add-tile)
						tile := ui.ButtonBase(c).Grow(1).MinHeight(140).Padding(16).Radius(10).
							Background(p.BgCard).Border(1, p.Line2).Center().
							Cursor(ui.CursorPointer).Label(i18n.L("添加自定义 CLI Agent", "Add Custom CLI Agent"))
						if tile.Hovered() {
							tile.Background(p.BgHover).Border(1, p.Line3)
						}
						tile.Children(func() {
							ui.Column(c).FillWidth().Center().Gap(6).Children(func() {
								widgets.Icon(c, "plus", 18, p.Tx3)
								ui.Text(c, i18n.L("添加自定义 CLI Agent", "Add Custom CLI Agent")).FontSize(13).FontWeight(600).TextColor(p.Tx)
								ui.Text(c, i18n.L("任意支持 ACP（Agent Client Protocol）的命令", "Any command speaking ACP (Agent Client Protocol)")).FontSize(11.5).TextColor(p.Tx3)
							})
						})
						if tile.Clicked() {
							s.SettingsShowAPIForm = true
						}
					} else {
						ui.Box(c).Grow(1)
					}
				}
			})
		}
	})

	// Section 2: 自定义 API
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, i18n.L("自定义 API", "Custom APIs")).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.Text(c, i18n.L("名称完全自定义；API Key 保存在系统钥匙串，不写入项目文件", "Custom display name; API Key stored in OS Keychain")).FontSize(12).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
			if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", i18n.L("添加 API 接入", "Add API Provider"), "").Clicked() {
				s.SettingsShowAPIForm = !s.SettingsShowAPIForm
			}
		})

		if s.SettingsShowAPIForm {
			renderAPIForm(c, p, s)
		}

		setCard(c, p, "", "", nil, func() {
			if len(apiProvs) == 0 {
				ui.Column(c).FillWidth().Padding(20, 16).AlignItems(ui.Center).Gap(4).Children(func() {
					ui.Text(c, i18n.L("尚未添加自定义 API 接入", "No custom API providers configured")).FontSize(12.5).TextColor(p.Tx2)
					ui.Text(c, i18n.L("点击右上角「+ 添加 API 接入」连接 OpenAI / Anthropic / Gemini / Ollama 等兼容端点", "Click \"+ Add API Provider\" to connect OpenAI, Anthropic, Gemini, or local Ollama endpoints")).FontSize(11.5).TextColor(p.Tx3)
				})
			} else {
				// Header
				ui.Row(c).FillWidth().Padding(8, 14).Background(p.BgSide).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Gap(10).Children(func() {
					ui.Text(c, i18n.L("名称", "Name")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(150)
					ui.Text(c, i18n.L("协议", "Protocol")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(120)
					ui.Text(c, "Base URL").FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
					ui.Text(c, i18n.L("状态", "Status")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(70)
				})
				for idx, pv := range apiProvs {
					pr := pv
					row := ui.Row(c).FillWidth().Padding(9, 14).AlignItems(ui.Center).Gap(10)
					if idx < len(apiProvs)-1 {
						row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
					}
					row.Children(func() {
						ui.Row(c).Width(150).Gap(7).AlignItems(ui.Center).Children(func() {
							widgets.PvDot(c, pr.Letter, pr.Color, 18)
							ui.Text(c, pr.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
						})
						ui.Text(c, pr.Protocol).FontSize(12).TextColor(p.Tx2).Width(120).SingleLine().Ellipsis("…")
						ui.Text(c, pr.BaseURL).Font("monospace").FontSize(11.5).TextColor(p.Tx3).Grow(1).SingleLine().Ellipsis("…")
						stLbl, stCol := i18n.L("可用", "Ready"), p.Green
						if pr.Status != "ok" {
							stLbl, stCol = i18n.L("未运行", "Offline"), p.Yellow
						}
						widgets.Chip(c, p, "circle-check", stLbl, stCol, stCol.Alpha(0.14))
					})
				}
			}
		})
	})

	// Section 3: 默认路由
	modelOpts := buildModelOptions(s)
	setCard(c, p, i18n.L("默认路由", "Default Routing"),
		i18n.L("新线程默认使用的 Agent；工作流节点与自动化可以单独覆盖", "Default model per task; workflows and automations can override"), nil, func() {
			setSelectRow(c, p, s, "models.route.chat", i18n.L("对话 / 编码", "Chat / Coding"), "", false, false, 230, modelOpts)
			setSelectRow(c, p, s, "models.route.plan", i18n.L("规划与方案", "Planning"), "", false, false, 230, modelOpts)
			setSelectRow(c, p, s, "models.route.review", i18n.L("代码审查", "Code Review"), "", false, false, 230, modelOpts)
			setSelectRow(c, p, s, "models.route.commit", i18n.L("提交信息 / 摘要", "Commit / Summary"), "", false, false, 230, modelOpts)
			setSelectRow(c, p, s, "models.route.complete", i18n.L("行内补全", "Inline Completion"), "", false, true, 230, modelOpts)
		})
}

func renderCLICard(c *ui.Context, p theme.Palette, s *state.AppState, pr *state.Provider) {
	c.Key("cli-card-" + pr.ID)
	ui.Column(c).Grow(1).MinWidth(0).Padding(14).Radius(10).Background(p.BgCard).Border(1, p.Line).Gap(10).Children(func() {
		// Head
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			widgets.PvDot(c, pr.Letter, pr.Color, 32)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, pr.Name).FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
				cmd := pr.Cmd
				if cmd == "" {
					cmd = pr.ID
				}
				if pr.Version != "" {
					cmd += " · v" + strings.TrimPrefix(pr.Version, "v")
				}
				ui.Text(c, cmd).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
			})
			if pr.Updating {
				busyLbl := i18n.L("安装中…", "Installing…")
				if pr.ActionKind == "update" {
					busyLbl = i18n.L("更新中…", "Updating…")
				}
				widgets.Chip(c, p, "refresh-cw", busyLbl, p.Accent, p.AccentSoft)
			} else if pr.Status == "ok" {
				widgets.Chip(c, p, "circle-check", i18n.L("已连接", "Connected"), p.Green, p.Green.Alpha(0.14))
			} else {
				widgets.Chip(c, p, "circle-dashed", i18n.L("未安装", "Not installed"), p.Tx3, p.BgHover)
			}
		})
		// Metadata rows
		ui.Column(c).FillWidth().Gap(5).Children(func() {
			cliMetaRow(c, p, i18n.L("路径", "Path"), fallbackStr(pr.Path, i18n.L("未检测到", "Not found")), true)
			cliMetaRow(c, p, i18n.L("认证", "Auth"), fallbackStr(pr.Auth, i18n.L("CLI 本地登录态", "Local CLI auth")), false)
			cliMetaRow(c, p, i18n.L("协议", "Protocol"), pr.Protocol, false)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Row(c).Width(42).AlignItems(ui.Center).Gap(2).Shrink(0).Padding(2, 0, 0, 0).Children(func() {
					ui.Text(c, i18n.L("模型", "Models")).FontSize(11.5).TextColor(p.Tx3).SingleLine()
				})
				ui.Row(c).Grow(1).MinWidth(0).Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
					maxTags := 6
					for i, m := range pr.Models {
						if i >= maxTags {
							widgets.Tag(c, p, fmt.Sprintf("+%d", len(pr.Models)-maxTags), p.Accent, p.Accent.Alpha(0.35), p.AccentWeak)
							break
						}
						widgets.Tag(c, p, m.Label, p.Tx2, p.Line, p.BgInput)
					}
					if pr.Status == "ok" {
						if widgets.IconBtn(c, p, "refresh-cw", i18n.L("同步该 CLI 最新可用模型", "Sync live models from CLI"), 18, p.Tx3, pr.ModelsLoading).Clicked() {
							s.RefreshProviderModelsAsync(pr.ID, true)
						}
					}
				})
			})
			if pr.Status == "missing" && pr.InstallCmd != "" {
				// Clean monospace install command strip with optional method switcher + copy
				ui.Row(c).FillWidth().Height(26).Padding(0, 6).Radius(6).Background(p.BgInput).Border(1, p.Line).AlignItems(ui.Center).Gap(5).Children(func() {
					if len(pr.InstallOpts) > 1 {
						curOpt := pr.InstallOpts[0].Label
						if pr.InstallOptIdx >= 0 && pr.InstallOptIdx < len(pr.InstallOpts) {
							curOpt = pr.InstallOpts[pr.InstallOptIdx].Label
						}
						mBtn := ui.ButtonBase(c).Height(18).Padding(0, 5).Radius(4).Background(p.BgHover).
							AlignItems(ui.Center).Gap(3).Cursor(ui.CursorPointer).Shrink(0).Label(i18n.L("切换安装方式", "Switch install method"))
						mBtn.Children(func() {
							ui.Text(c, curOpt).Font("monospace").FontSize(10).FontWeight(600).TextColor(p.Accent).SingleLine()
							widgets.Icon(c, "repeat", 9, p.Tx3)
						})
						if mBtn.Clicked() {
							nextIdx := (pr.InstallOptIdx + 1) % len(pr.InstallOpts)
							s.SelectCLIInstallMethod(pr.ID, nextIdx)
							s.Toast("info", fmt.Sprintf(i18n.L("%s 安装方式已切换为 %s", "%s install method switched to %s"), pr.Name, pr.InstallOpts[nextIdx].Label))
						}
					}
					ui.Text(c, pr.InstallCmd).Font("monospace").FontSize(10.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					if widgets.IconBtn(c, p, "copy", i18n.L("复制安装命令", "Copy Install Command"), 20, p.Tx3, false).Clicked() {
						c.WriteClipboard(pr.InstallCmd)
						s.Toast("ok", i18n.L("已复制安装命令：", "Copied install command: ")+pr.InstallCmd)
					}
				})
			}
			if pr.UpdateStatus != "" {
				stCol := p.Accent
				if pr.InstallFailed {
					stCol = p.Red
				} else if !pr.Updating && pr.Status == "ok" {
					stCol = p.Green
				}
				ui.Text(c, pr.UpdateStatus).FontSize(11).TextColor(stCol).SingleLine().Ellipsis("…")
			}
			// Live streaming install/update log panel
			if pr.InstallLogOpen && len(pr.InstallLogs) > 0 {
				ui.Column(c).FillWidth().Padding(6, 8).Radius(6).Background(p.BgTerm).Border(1, p.Line).Gap(2).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.L("安装日志", "Install Output")).FontSize(10).FontWeight(600).TextColor(p.Tx3).Grow(1)
						if widgets.IconBtn(c, p, "x", i18n.L("收起日志", "Hide Output"), 16, p.Tx3, false).Clicked() {
							pr.InstallLogOpen = false
						}
					})
					start := 0
					if len(pr.InstallLogs) > 6 {
						start = len(pr.InstallLogs) - 6
					}
					for _, ln := range pr.InstallLogs[start:] {
						lc := p.CodeTx
						if strings.HasPrefix(ln, "$ ") {
							lc = p.Cyan
						} else if strings.HasPrefix(ln, "✓ ") {
							lc = p.Green
						} else if strings.HasPrefix(ln, "error:") || strings.HasPrefix(ln, "[exit error]") {
							lc = p.Red
						}
						ui.Text(c, ln).Font("monospace").FontSize(10.5).TextColor(lc).SingleLine().Ellipsis("…")
					}
				})
			}
		})
		ui.Spacer(c)
		// Actions
		ui.Row(c).FillWidth().Padding(8, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			if pr.Status == "missing" {
				if pr.Updating {
					if widgets.Btn(c, p, widgets.BtnDanger, 24, "x", i18n.L("取消安装", "Cancel"), "").Clicked() {
						s.CancelCLIAction(pr.ID)
					}
				} else {
					if widgets.Btn(c, p, widgets.BtnPrimary, 24, "download", i18n.L("一键安装", "Install"), "").Clicked() {
						s.RunCLIInstallOrUpdate(pr.ID, false)
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 24, "terminal", i18n.L("终端安装", "Terminal"), "").Clicked() {
						s.RunCLIInstallInTerminal(pr.ID, false)
					}
				}
				ui.Spacer(c)
				if len(pr.InstallLogs) > 0 {
					if widgets.IconBtn(c, p, "scroll-text", i18n.L("查看/隐藏安装日志", "Toggle Install Log"), 22, p.Tx2, pr.InstallLogOpen).Clicked() {
						pr.InstallLogOpen = !pr.InstallLogOpen
					}
				}
			} else {
				if pr.Updating {
					if widgets.Btn(c, p, widgets.BtnDanger, 24, "x", i18n.L("取消更新", "Cancel"), "").Clicked() {
						s.CancelCLIAction(pr.ID)
					}
				} else {
					if widgets.Btn(c, p, widgets.BtnDefault, 24, "circle-arrow-up", i18n.L("更新", "Update"), "").Clicked() {
						s.RunCLIInstallOrUpdate(pr.ID, true)
					}
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 24, "", i18n.L("设为默认", "Set Default"), "").Clicked() {
					s.SelectAgentProvider(pr.ID)
					s.Toast("ok", i18n.L("已切换默认接入为 ", "Switched default provider to ")+pr.Name)
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 24, "key-round", i18n.L("登录", "Login"), "").Clicked() {
					s.OpenCLILoginInTerminal(pr.ID)
				}
				ui.Spacer(c)
				if len(pr.InstallLogs) > 0 {
					if widgets.IconBtn(c, p, "scroll-text", i18n.L("查看/隐藏输出日志", "Toggle Output Log"), 22, p.Tx2, pr.InstallLogOpen).Clicked() {
						pr.InstallLogOpen = !pr.InstallLogOpen
					}
				}
				if s.ActiveProv == pr.ID {
					ui.Text(c, i18n.L("当前默认", "Default")).FontSize(11).TextColor(p.Accent).SingleLine()
				}
			}
		})
	})
}

func cliMetaRow(c *ui.Context, p theme.Palette, k, v string, mono bool) {
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, k).FontSize(11.5).TextColor(p.Tx3).Width(42).Shrink(0)
		t := ui.Text(c, v).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
		if mono {
			t.Font("monospace").FontSize(11)
		}
	})
}

func renderAPIForm(c *ui.Context, p theme.Palette, s *state.AppState) {
	ui.Column(c).FillWidth().Padding(16).Radius(10).Background(p.BgCard).Border(1, p.AccentLine).Gap(12).Children(func() {
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, i18n.L("显示名称 *", "Display Name *")).FontSize(12).FontWeight(500).TextColor(p.Tx)
				widgets.InputBox(c, p, &s.CustomAPI.Name, i18n.L("例如：公司网关 · Claude / 我的 DeepSeek", "e.g. Company Gateway / My DeepSeek"), 0, false, i18n.L("显示名称", "Display Name"))
			})
			ui.Column(c).Width(220).Gap(4).Shrink(0).Children(func() {
				ui.Text(c, i18n.L("协议", "Protocol")).FontSize(12).FontWeight(500).TextColor(p.Tx)
				if s.CustomAPI.Protocol == "" {
					s.CustomAPI.Protocol = "OpenAI 兼容 (Chat Completions)"
				}
				s.CustomAPI.Protocol = widgets.Select(c, p, s.CustomAPI.Protocol, 220, simpleOpts(
					"OpenAI 兼容 (Chat Completions)", "OpenAI Responses", "Anthropic Messages", "Google Gemini", "Azure OpenAI", "AWS Bedrock",
				), i18n.L("协议", "Protocol"))
			})
		})
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, "Base URL").FontSize(12).FontWeight(500).TextColor(p.Tx)
				widgets.InputBox(c, p, &s.CustomAPI.BaseURL, "https://api.example.com/v1", 0, true, "Base URL")
			})
			ui.Column(c).Width(220).Gap(4).Shrink(0).Children(func() {
				ui.Text(c, "API Key").FontSize(12).FontWeight(500).TextColor(p.Tx)
				widgets.InputBox(c, p, &s.CustomAPI.APIKey, i18n.L("sk-…（保存到系统钥匙串）", "sk-… (saved to OS Keychain)"), 220, true, "API Key")
			})
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, i18n.L("模型 ID（逗号分隔）", "Model IDs (comma-separated)")).FontSize(12).FontWeight(500).TextColor(p.Tx)
			widgets.InputBox(c, p, &s.CustomAPI.ModelsCSV, "qwen3-coder-plus, deepseek-r1", 0, true, i18n.L("模型 ID", "Model IDs"))
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if s.CustomAPI.TestStatus != "" {
				stCol := p.Green
				if strings.HasPrefix(s.CustomAPI.TestStatus, "✕") {
					stCol = p.Red
				} else if strings.Contains(s.CustomAPI.TestStatus, "…") {
					stCol = p.Tx2
				}
				ui.Text(c, s.CustomAPI.TestStatus).FontSize(12).TextColor(stCol).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			} else {
				ui.Spacer(c)
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "activity", i18n.L("测试连接", "Test Connection"), "").Clicked() {
				s.TestCustomAPIConnectionAsync()
			}
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "", i18n.L("取消", "Cancel"), "").Clicked() {
				s.SettingsShowAPIForm = false
			}
			if widgets.Btn(c, p, widgets.BtnPrimary, 26, "check", i18n.L("保存", "Save"), "").Clicked() {
				s.SaveCustomAPIDraft()
			}
		})
	})
}

func buildModelOptions(s *state.AppState) []widgets.SelectOption {
	var opts []widgets.SelectOption
	for _, pr := range s.Providers {
		for _, m := range pr.Models {
			opts = append(opts, widgets.SelectOption{
				Value: pr.ID + "|" + m.ID,
				Label: pr.Name + " · " + m.Label,
			})
		}
	}
	if len(opts) == 0 {
		opts = append(opts, widgets.SelectOption{Value: "default", Label: i18n.L("默认模型", "Default Model")})
	}
	return opts
}

/* ── 7. Agent · 审批与沙箱 (agent) ───────────────────────────────────────── */
func renderAgentPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("审批与沙箱", "Approval & Sandbox"),
		i18n.L("决定 Agent 什么时候需要你批准，以及它能访问哪些文件、命令和网络。生产资源的限制始终生效，不能在这里关闭。",
			"Controls when Agents ask for approval and what files, commands, and networks they can access. Production guards cannot be disabled."))

	// 4 visual permission cards (.perm-cards)
	setCard(c, p, i18n.L("审批策略", "Approval Policy"),
		i18n.L("新线程默认使用；每个线程可以在输入框中单独切换", "Default for new threads; override per thread in the composer"), nil, func() {
			ui.Row(c).FillWidth().Padding(14, 16).Gap(10).AlignItems(ui.Stretch).Children(func() {
				perms := []struct {
					mode  policy.Mode
					icon  string
					label string
					hint  string
				}{
					{policy.ReadOnly, "eye", i18n.L("只读", "Read-only"), i18n.L("只能读取文件、执行只读命令", "Read files and run read-only commands only")},
					{policy.AskMode, "shield", i18n.L("需批准", "Ask"), i18n.L("编辑文件自动；命令、网络与推送需批准", "Auto-edit files; approve commands, network & push")},
					{policy.Auto, "shield-check", i18n.L("自动", "Auto"), i18n.L("Worktree 内全部自动，推送与生产资源仍需批准", "Autonomous in Worktree; approve push & prod")},
					{policy.FullAccess, "shield-off", i18n.L("完全访问", "Full Access"), i18n.L("不再询问（谨慎使用）", "No prompts (use with caution)")},
				}
				for _, pm := range perms {
					item := pm
					active := s.ActivePerm == item.mode
					card := ui.ButtonBase(c).Grow(1).Padding(12).Radius(9).Border(1, p.Line2).
						Cursor(ui.CursorPointer).Label(item.label)
					icCol := p.Tx2
					if active {
						card.Background(p.AccentWeak).Border(1.5, p.Accent)
						icCol = p.Accent
					} else if card.Hovered() {
						card.Background(p.BgHover)
					} else {
						card.Background(p.BgInput)
					}
					card.Children(func() {
						ui.Column(c).FillWidth().Gap(5).Children(func() {
							widgets.Icon(c, item.icon, 16, icCol)
							ui.Text(c, item.label).FontSize(13).FontWeight(600).TextColor(p.Tx)
							ui.Text(c, item.hint).FontSize(11).TextColor(p.Tx3)
						})
					})
					if card.Clicked() {
						s.Settings.Set("agent.defaultPerm", string(item.mode))
					}
				}
			})
		})

	setCard(c, p, i18n.L("沙箱", "Sandbox"), "", nil, func() {
		setSelectRow(c, p, s, "agent.sandbox",
			i18n.L("隔离方式", "Isolation"),
			i18n.L("Agent 执行命令时使用", "Used when an Agent executes shell commands"),
			false, false, 160, simpleOpts("macOS Seatbelt", i18n.L("Docker 容器", "Docker Container"), i18n.L("无", "None")))
		setBoolRow(c, p, s, "agent.network",
			i18n.L("允许访问网络", "Allow network access"),
			i18n.L("关闭时，需要联网的命令（go mod download、npm install…）会请求批准", "When off, networked commands prompt for approval"),
			false, false)
		setChipsRow(c, p, s, "agent.writableDirs",
			i18n.L("可写目录", "Writable directories"),
			i18n.L("工作区之外，Agent 还可以写入的目录", "Additional writable paths outside workspace"),
			false, true, "")
	})

	setCard(c, p, i18n.L("命令规则", "Command Rules"), "", nil, func() {
		setChipsRow(c, p, s, "agent.protectedPaths", i18n.L("受保护路径", "Protected paths"), i18n.L("Agent 不可写", "Agents cannot modify these paths"), false, false, "")
		setChipsRow(c, p, s, "agent.autoApproveCmds", i18n.L("无需批准的命令", "Auto-approved commands"), "", false, false, "ok")
		setChipsRow(c, p, s, "agent.alwaysDenyCmds", i18n.L("始终拒绝", "Always deny"), "", false, true, "err")
	})

	setNote(c, p, "lock", i18n.L("生产数据源与生产主机：Agent 只能执行只读操作，任何写操作都需要人工审批（不可关闭）。",
		"Production databases & SSH hosts: Agents are read-only; all write operations require human approval (cannot be disabled)."))
}

/* ── 8. Agent · 个性化 (personal) ────────────────────────────────────────── */
func renderPersonalPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("个性化", "Personalization"),
		i18n.L("对所有项目生效的偏好。项目自己的约定写在项目根目录的 AGENTS.md 中，两者都会提供给 Agent。",
			"Global preferences applied to all projects, combined with each project's AGENTS.md."))

	setCard(c, p, i18n.L("自定义指令", "Custom Instructions"), "", nil, func() {
		ui.Column(c).FillWidth().Padding(14, 16).Gap(6).Children(func() {
			val := fmt.Sprint(s.Settings.Get("personal.instructions"))
			if ui.TextArea(c, &val).Height(96).FillWidth().FontSize(12.5).
				Placeholder(i18n.L("例如：回复使用简体中文。改动前先说明计划；修改 Go 代码后运行 go vet 和相关单测。", "e.g. Explain your plan before editing; run go vet and unit tests after Go edits.")).
				Label(i18n.L("自定义指令", "Custom instructions")).Changed() {
				s.Settings.Set("personal.instructions", val)
			}
			ui.Text(c, i18n.L("保存在 ~/.omni/AGENTS.md；每个线程开始时提供给 Agent", "Saved to ~/.omni/AGENTS.md; provided to every new Agent thread")).FontSize(11.5).TextColor(p.Tx3)
		})
	})

	setCard(c, p, i18n.L("回复", "Responses"), "", nil, func() {
		setSelectRow(c, p, s, "personal.replyLang", i18n.L("回复语言", "Reply language"), "", false, false, 160,
			[]widgets.SelectOption{
				{Value: "跟随界面语言", Label: i18n.L("跟随界面语言", "Match UI language")},
				{Value: "简体中文", Label: "简体中文"},
				{Value: "English", Label: "English"},
			})
		setSelectRow(c, p, s, "personal.replyStyle", i18n.L("回复风格", "Reply style"), "", false, false, 120,
			[]widgets.SelectOption{
				{Value: "简洁", Label: i18n.L("简洁", "Concise")},
				{Value: "均衡", Label: i18n.L("均衡", "Balanced")},
				{Value: "详细", Label: i18n.L("详细", "Detailed")},
			})
		setBoolRow(c, p, s, "personal.rememberPrefs", i18n.L("记住我的偏好", "Remember my preferences"),
			i18n.L("Agent 从对话中总结偏好（如命名风格、常用命令），下次直接使用", "Agent remembers recurring conventions across sessions"), false, false)
		setRow(c, p, s, "", i18n.L("已记住的偏好", "Saved memories"), i18n.L("本地持久化在 ~/.omni/memory.json", "Stored locally in ~/.omni/memory.json"), false, true, func() {
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "", i18n.L("管理…", "Manage…"), "").Clicked() {
				s.Toast("info", i18n.L("记忆存储在 ~/.omni/memory.json", "Memories stored at ~/.omni/memory.json"))
			}
		})
	})

	projName := i18n.L("未打开项目", "No open project")
	if pr := s.ActiveProject(); pr != nil {
		projName = pr.Name
	}
	setCard(c, p, i18n.L("项目指令", "Project Instructions"), "", nil, func() {
		setRow(c, p, s, "", "AGENTS.md · "+projName,
			i18n.L("项目的构建命令、代码约定、目录说明；也会读取子目录中的 AGENTS.md / CLAUDE.md", "Project build commands and conventions; also reads nested AGENTS.md / CLAUDE.md"),
			false, true, func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "file-text", i18n.L("打开", "Open"), "").Clicked() {
					if s.ActiveProject() == nil {
						s.Toast("info", i18n.L("请先打开一个项目", "Open a project first"))
					} else {
						s.Modal = state.ModalNone
						s.OpenFile("AGENTS.md", 1)
					}
				}
			})
	})
}

/* ── 9. Agent · MCP 服务器 (mcp) ─────────────────────────────────────────── */
func renderMCPPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("MCP 服务器", "MCP Servers"),
		i18n.L("为 Agent 提供 GitHub、Jira、Sentry 等外部工具。全局服务器对所有项目可用，项目级的只在对应项目中加载。",
			"Expose external tools (GitHub, Jira, Sentry, databases) to Agents globally or per project."))

	setCard(c, p, i18n.L("已配置的服务器", "Configured Servers"), "", func() {
		if widgets.Btn(c, p, widgets.BtnDefault, 26, "file-json", i18n.L("从 JSON 导入", "Import JSON"), "").Clicked() {
			s.View = "extensions"
			s.ExtTab = "mcp"
			s.OpenNewMCPModal("json")
		}
		if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", i18n.L("添加服务器", "Add Server"), "").Clicked() {
			s.View = "extensions"
			s.ExtTab = "mcp"
			s.OpenNewMCPModal("form")
		}
	}, func() {
		if len(s.MCPServers) == 0 {
			ui.Column(c).FillWidth().Padding(24, 16).AlignItems(ui.Center).Gap(6).Children(func() {
				widgets.Icon(c, "plug", 22, p.Tx3)
				ui.Text(c, i18n.L("尚未配置 MCP 服务器", "No MCP servers configured")).FontSize(13).TextColor(p.Tx2)
				ui.Text(c, i18n.L("点击右上角「+ 添加服务器」或「从 JSON 导入」接入外部工具", "Click \"+ Add Server\" or \"Import JSON\" to connect external tools")).FontSize(11.5).TextColor(p.Tx3)
			})
		} else {
			ui.Row(c).FillWidth().Padding(8, 14).Background(p.BgSide).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Gap(10).Children(func() {
				ui.Text(c, i18n.L("名称", "Name")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
				ui.Text(c, i18n.L("类型", "Transport")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(64)
				ui.Text(c, i18n.L("作用域", "Scope")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(110)
				ui.Text(c, i18n.L("工具", "Tools")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(44)
				ui.Text(c, i18n.L("状态", "Status")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(88)
				ui.Text(c, i18n.L("启用", "On")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Width(40)
			})
			for idx, ms := range s.MCPServers {
				m := ms
				row := ui.Row(c).FillWidth().Padding(9, 14).AlignItems(ui.Center).Gap(10)
				if idx < len(s.MCPServers)-1 {
					row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
				}
				row.Children(func() {
					ui.Text(c, m.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).Grow(1).SingleLine()
					ui.Text(c, m.Transport).Font("monospace").FontSize(11.5).TextColor(p.Tx2).Width(64)
					ui.Row(c).Width(110).Children(func() {
						icName := ""
						if m.Scope != "全局" && m.Scope != "Global" {
							icName = "folder-git-2"
						}
						widgets.Chip(c, p, icName, m.Scope, p.Tx2, p.BgHover)
					})
					ui.Text(c, fmt.Sprint(m.Tools)).Font("monospace").FontSize(12).TextColor(p.Tx2).Width(44)
					ui.Row(c).Width(88).Children(func() {
						switch m.Status {
						case "connected":
							widgets.Chip(c, p, "circle-check", i18n.L("已连接", "Connected"), p.Green, p.Green.Alpha(0.14))
						case "auth":
							widgets.Chip(c, p, "key-round", i18n.L("需要授权", "Auth"), p.Yellow, p.Yellow.Alpha(0.14))
						default:
							widgets.Chip(c, p, "circle-pause", i18n.L("已停止", "Stopped"), p.Tx3, p.BgHover)
						}
					})
					on := m.Status != "stopped"
					next := widgets.ToggleSwitch(c, p, on, m.Name)
					if next != on {
						m.Enabled = next
						if next {
							m.Status = "connected"
							s.Toast("ok", m.Name+i18n.L(" 已启动", " started"))
						} else {
							m.Status = "stopped"
							s.Toast("info", m.Name+i18n.L(" 已停止", " stopped"))
						}
					}
				})
			}
		}
	})

	setCard(c, p, "", "", nil, func() {
		setBoolRow(c, p, s, "mcp.requireApproval",
			i18n.L("Agent 调用 MCP 工具前需要批准", "Require approval before Agent calls MCP tools"),
			i18n.L("只读工具（列表、查询）除外", "Read-only list/query tools are exempt"),
			false, true)
	})
}

/* ── 10. Agent · 用量与预算 (usage) ──────────────────────────────────────── */
func renderUsagePage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, i18n.L("用量与预算", "Usage & Budget"),
		i18n.L("各模型接入本月的用量。预算只对按量计费的 API 接入生效；官方 CLI 的订阅额度以 CLI 显示为准。",
			"Monthly usage across providers. Budgets apply to pay-as-you-go APIs; official CLI subscriptions follow CLI quotas."))

	setCard(c, p, i18n.L("本月用量", "This Month's Usage"), i18n.L("本月累计", "Current billing period"), func() {
		if widgets.Btn(c, p, widgets.BtnGhost, 24, "download", i18n.L("导出明细", "Export CSV"), "").Clicked() {
			s.Toast("ok", i18n.L("已导出本月用量明细 CSV（按线程、按模型）", "Exported monthly usage breakdown CSV"))
		}
	}, func() {
		ui.Column(c).FillWidth().Padding(14, 16).Gap(10).Children(func() {
			if len(s.Providers) == 0 {
				ui.Text(c, i18n.L("暂无用量记录", "No usage recorded yet")).FontSize(12.5).TextColor(p.Tx3)
			}
			for _, pr := range s.Providers {
				sub := i18n.L("官方 CLI · 订阅额度", "Official CLI · Subscription")
				if pr.Kind == "api" {
					sub = i18n.L("自定义 API · 按量计费", "Custom API · Pay-as-you-go")
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Column(c).Width(180).Gap(1).Shrink(0).Children(func() {
						ui.Text(c, pr.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine()
						ui.Text(c, sub).FontSize(11).TextColor(p.Tx3).SingleLine()
					})
					ui.Box(c).Grow(1).Height(6).Radius(3).Background(p.BgInput).Clip().Children(func() {
						if pr.Status == "ok" {
							ui.Box(c).Height(6).Width(4).Background(ui.Hex(pr.Color))
						}
					})
					statusTxt := i18n.L("¥0 / 无消耗", "$0 · No usage")
					if pr.Status == "missing" {
						statusTxt = i18n.L("未安装", "Not installed")
					}
					ui.Text(c, statusTxt).Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine()
				})
			}
		})
	})

	setCard(c, p, i18n.L("预算与提醒", "Budget & Alerts"), "", nil, func() {
		setInputRow(c, p, s, "usage.monthlyBudget",
			i18n.L("每月预算上限", "Monthly budget cap"),
			i18n.L("所有按量计费的接入合计", "Combined across all metered API providers"),
			false, false, 96, true, i18n.L("元", "CNY"))
		setSelectRow(c, p, s, "usage.alertAt", i18n.L("达到预算的多少时提醒", "Alert threshold"), "", false, false, 100, simpleOpts("50%", "80%", "90%"))
		setSelectRow(c, p, s, "usage.overBudget", i18n.L("超出预算后", "When over budget"), "", false, false, 190, []widgets.SelectOption{
			{Value: "warn", Label: i18n.L("提醒，继续运行", "Warn and continue")},
			{Value: "pause", Label: i18n.L("暂停新线程和自动化", "Pause new threads & automations")},
			{Value: "local", Label: i18n.L("切换到本地模型", "Fall back to local model")},
		})
		setSelectRow(c, p, s, "usage.threadTokenLimit",
			i18n.L("单个线程的 token 上限", "Per-thread token limit"),
			i18n.L("超过时暂停并询问是否继续，避免 Agent 陷入循环", "Pauses and prompts to continue to prevent runaway loops"),
			false, false, 100, simpleOpts(i18n.L("不限", "Unlimited"), "200K", "1M", "5M"))
		setInputRow(c, p, s, "usage.automationDailyLimit",
			i18n.L("自动化每天的花费上限", "Daily automation spend cap"),
			i18n.L("定时任务和工作流单独计算", "Calculated separately for scheduled runs & workflows"),
			false, true, 96, true, i18n.L("元", "CNY"))
	})
}

/* ── 11. 版本控制 · Git (git) ────────────────────────────────────────────── */
func renderGitPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, "Git",
		i18n.L("Omni 使用系统安装的 Git。这里的设置对 Agent 和你自己的 Git 操作都生效。", "Omni uses your system Git binary. Settings apply to both Agents and manual Git operations."))

	setCard(c, p, i18n.L("分支", "Branches"), "", nil, func() {
		setInputRow(c, p, s, "git.agentBranchPrefix",
			i18n.L("Agent 分支前缀", "Agent branch prefix"),
			i18n.L("Agent 新建分支和 Worktree 时使用，例如 omni/refund-precision", "Used when Agents create branches or worktrees"),
			false, false, 150, true, "")
		setSelectRow(c, p, s, "git.checkoutPolicy",
			i18n.L("签出时有未提交的改动", "Checkout with uncommitted changes"),
			i18n.L("在分支弹窗中签出其他分支时", "When switching branches from the Branch popup"),
			false, false, 210, []widgets.SelectOption{
				{Value: "ask", Label: i18n.L("每次询问", "Ask every time")},
				{Value: "smart", Label: i18n.L("智能签出（储藏后恢复）", "Smart Checkout (stash & unstash)")},
				{Value: "wt", Label: i18n.L("在新 Worktree 中签出", "Checkout in new Worktree")},
				{Value: "force", Label: i18n.L("强制签出（丢弃改动）", "Force checkout (discard)")},
			})
		setSegRow(c, p, s, "git.update",
			i18n.L("更新项目的方式", "Update project method"),
			i18n.L("「更新项目」（⌘T）时", "Used by Update Project (⌘T)"),
			false, false, []widgets.SegItem{
				{ID: "merge", Label: i18n.L("合并", "Merge")},
				{ID: "rebase", Label: i18n.L("变基", "Rebase")},
			})
		setSelectRow(c, p, s, "git.autoFetch",
			i18n.L("自动获取（fetch）", "Auto-fetch"),
			i18n.L("后台更新远程分支，分支弹窗中的 ↓ 传入提交数更及时", "Keeps incoming commit counts fresh in the Branch popup"),
			false, true, 140, []widgets.SelectOption{
				{Value: "关闭", Label: i18n.L("关闭", "Off")},
				{Value: "每 5 分钟", Label: i18n.L("每 5 分钟", "Every 5 min")},
				{Value: "每 15 分钟", Label: i18n.L("每 15 分钟", "Every 15 min")},
			})
	})

	setCard(c, p, i18n.L("提交与 PR", "Commits & PRs"), "", nil, func() {
		ui.Column(c).FillWidth().Padding(14, 16).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.L("提交信息指令", "Commit message instructions")).FontSize(12.5).FontWeight(500).TextColor(p.Tx)
				ui.Text(c, i18n.L("Agent 生成提交信息时遵循", "Followed when Agents generate commit messages")).FontSize(11.5).TextColor(p.Tx3)
			})
			ci := fmt.Sprint(s.Settings.Get("git.commitInstr"))
			if ui.TextArea(c, &ci).Height(52).FillWidth().FontSize(12).
				Placeholder(i18n.L("例如：使用 Conventional Commits（feat / fix / chore …），标题不超过 72 个字符", "e.g. Use Conventional Commits with <= 72 char subject")).
				Label(i18n.L("提交信息指令", "Commit message instructions")).Changed() {
				s.Settings.Set("git.commitInstr", ci)
			}
			ui.Text(c, i18n.L("PR 说明指令", "PR description instructions")).FontSize(12.5).FontWeight(500).TextColor(p.Tx).Padding(4, 0, 0, 0)
			pi := fmt.Sprint(s.Settings.Get("git.prInstr"))
			if ui.TextArea(c, &pi).Height(52).FillWidth().FontSize(12).
				Placeholder(i18n.L("例如：说明背景、改动点、验证方式和风险", "e.g. Include context, changes, verification, and risks")).
				Label(i18n.L("PR 说明指令", "PR description instructions")).Changed() {
				s.Settings.Set("git.prInstr", pi)
			}
		})
		setBoolRow(c, p, s, "git.preCommitCheck", i18n.L("提交前检查", "Pre-commit checks"),
			i18n.L("提交前运行 go vet / make lint，失败时阻止提交", "Run go vet / linter before committing"), false, false)
		setBoolRow(c, p, s, "git.draftPrAfterPush", i18n.L("推送后创建草稿 PR", "Create draft PR after push"), "", false, false)
		setRow(c, p, s, "", i18n.L("允许 Agent 强制推送", "Allow Agent force-push"),
			i18n.L("受「审批与沙箱 › 始终拒绝」约束", "Governed by Approval & Sandbox › Always deny"),
			false, true, func() {
				setAlwaysChip(c, p, false, i18n.L("始终拒绝", "Always deny"))
			})
	})

	// Inline Git Blame card matching prototype/blame.js blameSettingsHTML()
	setCard(c, p, "Git Blame", "", nil, func() {
		setRow(c, p, s, "git.blame.enabled",
			i18n.L("在代码行内显示 Git Blame", "Show inline Git Blame"),
			i18n.L("在行尾显示最后修改这一行的作者、时间和提交信息，点击查看提交详情", "Shows author, time, and summary at line end; click for commit card"),
			false, false, func() {
				next := widgets.ToggleSwitch(c, p, s.BlameOn, i18n.L("在代码行内显示 Git Blame", "Show inline Git Blame"))
				if next != s.BlameOn {
					s.Settings.Set("git.blame.enabled", next)
				}
			})
		setRow(c, p, s, "", i18n.L("显示范围", "Display scope"),
			i18n.L("「所有行」只在每段连续改动的第一行显示，减少干扰", "\"All lines\" annotates only the first line of each hunk"),
			false, false, func() {
				s.BlameScope = widgets.Segmented(c, p, s.BlameScope, 24, []widgets.SegItem{
					{ID: "cur", Label: i18n.L("仅光标所在行", "Current line")},
					{ID: "all", Label: i18n.L("所有行", "All lines")},
				}, false)
			})
		setRow(c, p, s, "", i18n.L("显示内容", "Fields"), "", false, false, func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				blameChk(c, p, i18n.L("作者", "Author"), &s.BlameAuthor)
				blameChk(c, p, i18n.L("时间", "Date"), &s.BlameDate)
				blameChk(c, p, i18n.L("提交信息", "Summary"), &s.BlameSummary)
				blameChk(c, p, i18n.L("提交哈希", "Hash"), &s.BlameHash)
			})
		})
		setRow(c, p, s, "", i18n.L("时间格式", "Date format"), "", false, false, func() {
			if s.BlameDateFmt == "" {
				s.BlameDateFmt = "rel"
			}
			s.BlameDateFmt = widgets.Segmented(c, p, s.BlameDateFmt, 24, []widgets.SegItem{
				{ID: "rel", Label: i18n.L("相对时间", "Relative")},
				{ID: "abs", Label: i18n.L("绝对日期", "Absolute")},
			}, false)
		})
		setRow(c, p, s, "", i18n.L("标记 Agent 编写的代码", "Mark Agent-authored lines"),
			i18n.L("Agent 的提交和尚未提交的 Agent 改动显示 ✦，详情中注明来源线程", "Annotates Agent commits and edits with ✦ and source thread"),
			false, false, func() {
				s.BlameAgent = widgets.ToggleSwitch(c, p, s.BlameAgent, i18n.L("标记 Agent 编写的代码", "Mark Agent-authored lines"))
			})

		// Live Blame Preview Box (.blame-prev)
		var head, tail []string
		if s.BlameAuthor {
			head = append(head, "Omni Agent")
		}
		if s.BlameDate {
			if s.BlameDateFmt == "abs" {
				head = append(head, "2026-12-07")
			} else {
				head = append(head, i18n.L("4 分钟前", "4m ago"))
			}
		}
		if s.BlameSummary {
			tail = append(tail, "fix(refund): allocate rounding remainder")
		}
		if s.BlameHash {
			tail = append(tail, "9b27e10")
		}
		var parts []string
		if len(head) > 0 {
			parts = append(parts, strings.Join(head, ", "))
		}
		if len(tail) > 0 {
			parts = append(parts, strings.Join(tail, " · "))
		}
		preview := strings.Join(parts, " · ")

		ui.Column(c).FillWidth().Padding(12, 16).Gap(6).Children(func() {
			ui.Text(c, i18n.L("预览", "Preview")).FontSize(11.5).TextColor(p.Tx3)
			ui.Row(c).FillWidth().Padding(8, 12).Radius(7).Background(p.BgCode).Border(1, p.Line).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "27").Font("monospace").FontSize(11.5).TextColor(p.Tx3)
				ui.Text(c, "refund := o.PaidAmount.Mul(ratio).Round(2)").Font("monospace").FontSize(12).TextColor(p.CodeTx)
				if preview != "" {
					blCol := p.Tx3
					if s.BlameAgent {
						blCol = p.Purple
					}
					ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(1).Children(func() {
						if s.BlameAgent {
							widgets.Icon(c, "sparkles", 11, blCol)
						}
						ui.Text(c, preview).Font("monospace").FontSize(11).TextColor(blCol).SingleLine().Ellipsis("…")
					})
				}
			})
		})
	})
}

func blameChk(c *ui.Context, p theme.Palette, label string, v *bool) {
	st := 0
	if *v {
		st = 1
	}
	ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		if widgets.TriCheck(c, p, st, label) {
			*v = !*v
		}
		ui.Text(c, label).FontSize(12).TextColor(p.Tx).SingleLine()
	})
}

/* ── 12. 版本控制 · Worktree (worktrees) ─────────────────────────────────── */
func renderWorktreesPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	setPage(c, p, "Worktree",
		i18n.L("每个 Worktree 是一个独立的目录和分支，Agent 线程可以在里面并行修改代码，互不干扰。",
			"Each Worktree is an isolated directory & branch so Agent threads can edit in parallel without interfering."))

	setCard(c, p, "", "", nil, func() {
		setInputRow(c, p, s, "worktree.dir", i18n.L("位置", "Location"), "", false, false, 200, true, "")
		setBoolRow(c, p, s, "worktree.autoCleanMerged", i18n.L("分支合并后自动清理", "Auto-clean after branch merge"),
			i18n.L("删除 Worktree 目录，保留分支", "Removes worktree directory while keeping the branch"), false, false)
		setSelectRow(c, p, s, "worktree.idlePrompt", i18n.L("闲置多久后提示清理", "Prompt to clean idle worktrees"), "", false, false, 110,
			simpleOpts("7 天", "14 天", "30 天", i18n.L("从不", "Never")))
		setInputRow(c, p, s, "worktree.maxPool", i18n.L("同时存在的 Worktree 上限", "Max concurrent worktrees"),
			i18n.L("达到上限时，新线程优先复用已合并的 Worktree", "When full, new threads reuse merged worktrees first"), false, false, 76, true, "")
		setBoolRow(c, p, s, "worktree.reuseMerged", i18n.L("复用已合并的 Worktree", "Reuse merged worktrees"),
			i18n.L("重置到新分支后给下一个线程使用，保留依赖和构建缓存（node_modules、.venv、Go 构建缓存）", "Preserves dependency & build caches across tasks"), false, false)
		setSelectRow(c, p, s, "worktree.writeConflict", i18n.L("同一工作区有线程在写入时", "When another thread is writing to same workspace"),
			i18n.L("新线程或新消息要修改同一个工作区时", "Policy when two threads target the same workspace"), false, true, 200, []widgets.SelectOption{
				{Value: "ask", Label: i18n.L("每次询问", "Ask every time")},
				{Value: "wt", Label: i18n.L("自动在新 Worktree 中运行", "Auto-run in new Worktree")},
				{Value: "queue", Label: i18n.L("排队", "Queue")},
			})
	})

	wtCount := 0
	for _, w := range s.Workspaces {
		if w != nil && w.Kind == workspace.KindWorktree {
			wtCount++
		}
	}
	setCard(c, p, i18n.L("现有的工作区", "Existing Workspaces"),
		fmt.Sprintf(i18n.L("%d 个 Worktree", "%d worktree(s)"), wtCount),
		func() {
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "plus", i18n.L("新建…", "New…"), "").Clicked() {
				if s.ActiveProject() == nil {
					s.Toast("info", i18n.L("请先打开一个项目", "Open a project first"))
				} else {
					s.NewBranchName = ""
					s.NewBranchWorktree = true
					s.Modal = state.ModalNewBranch
				}
			}
		}, func() {
			if len(s.Workspaces) == 0 {
				ui.Box(c).FillWidth().Padding(20).Center().Children(func() {
					ui.Text(c, i18n.L("尚未打开任何项目工作区", "No open project workspaces")).FontSize(12.5).TextColor(p.Tx3)
				})
				return
			}
			ids := make([]string, 0, len(s.Workspaces))
			for id := range s.Workspaces {
				ids = append(ids, string(id))
			}
			sort.Strings(ids)
			for idx, raw := range ids {
				wsID := workspace.ID(raw)
				w := s.Workspaces[wsID]
				if w == nil {
					continue
				}
				isActive := s.Win.Workspace == wsID
				isMain := w.Kind == workspace.KindLocal
				row := ui.Row(c).FillWidth().Padding(10, 16).AlignItems(ui.Center).Gap(10)
				if idx < len(ids)-1 {
					row.BorderWidth(0, 0, 1, 0).BorderColor(p.Line)
				}
				row.Children(func() {
					icName := "folder"
					if w.Kind == workspace.KindWorktree {
						icName = "git-fork"
					}
					widgets.Icon(c, icName, 14, p.Tx2)
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, w.Project+" · "+w.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
							if isActive {
								widgets.Chip(c, p, "", i18n.L("右侧正在显示", "Active"), p.Accent, p.AccentSoft)
							}
							tierLbl, tierCol := i18n.L("语言服务休眠", "LSP idle"), p.Tx3
							if w.Tier == workspace.TierCurrent || w.Tier == workspace.TierWarm {
								tierLbl, tierCol = i18n.L("语言服务运行中", "LSP warm"), p.Green
							}
							widgets.Chip(c, p, "", tierLbl, tierCol, tierCol.Alpha(0.12))
						})
						ui.Text(c, w.Dir+" · "+w.Branch).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
					})
					if !isMain && !isActive {
						if widgets.IconBtn(c, p, "trash-2", i18n.L("删除 Worktree", "Remove Worktree"), 24, p.Tx3, false).Clicked() {
							delete(s.Workspaces, wsID)
							s.Toast("ok", i18n.L("已删除 Worktree ", "Removed Worktree ")+w.Name)
						}
					}
				})
			}
		})
}

/* ── 13. 版本控制 · 环境 (env, project-scoped) ───────────────────────────── */
func renderEnvPage(c *ui.Context, p theme.Palette, s *state.AppState) {
	projName := i18n.L("当前项目", "current project")
	if pr := s.ActiveProject(); pr != nil {
		projName = pr.Name
	}
	setPage(c, p, i18n.L("环境", "Environment"),
		fmt.Sprintf(i18n.L("创建 Worktree 或云端环境时，为 %s 准备依赖和环境变量。保存在 .omni/environment.json，可以提交到仓库与团队共享。",
			"Prepares dependencies and env vars for %s when creating a Worktree or cloud workspace. Stored in .omni/environment.json."), projName))

	setCard(c, p, i18n.L("初始化脚本", "Setup Script"), "", nil, func() {
		ui.Column(c).FillWidth().Padding(14, 16).Gap(6).Children(func() {
			script := fmt.Sprint(s.Settings.Get("env.initScript"))
			if ui.TextArea(c, &script).Height(84).FillWidth().Font("monospace").FontSize(12).
				Placeholder(i18n.L("例如：go mod download && cp .env.sample .env", "e.g. go mod download && cp .env.sample .env")).
				Label(i18n.L("初始化脚本", "Setup script")).Changed() {
				s.Settings.Set("env.initScript", script)
			}
			ui.Text(c, i18n.L("在新 Worktree 的根目录执行；失败时线程会显示日志并暂停", "Runs in the new Worktree root; pauses thread with logs on failure")).FontSize(11.5).TextColor(p.Tx3)
		})
	})

	setCard(c, p, i18n.L("环境变量", "Environment Variables"),
		i18n.L("机密变量保存在系统钥匙串，不写入项目文件", "Secrets stay in OS Keychain, never committed"), nil, func() {
			for idx, ev := range s.SettingsEnvVars {
				i := idx
				row := ui.Row(c).FillWidth().Padding(9, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(10)
				row.Children(func() {
					ui.Text(c, ev.Key).Font("monospace").FontSize(12).FontWeight(500).TextColor(p.Tx).Width(160)
					valTxt := ev.Value
					if ev.Secret {
						valTxt = "••••••••"
					}
					ui.Text(c, valTxt).Font("monospace").FontSize(12).TextColor(p.Tx2).Grow(1).SingleLine().Ellipsis("…")
					if ev.Secret {
						widgets.Chip(c, p, "key-round", i18n.L("钥匙串", "Keychain"), p.Tx2, p.BgHover)
					}
					if widgets.IconBtn(c, p, "trash-2", i18n.L("删除变量", "Delete variable"), 22, p.Tx3, false).Clicked() {
						s.SettingsEnvVars = append(s.SettingsEnvVars[:i], s.SettingsEnvVars[i+1:]...)
					}
				})
			}
			// Inline add env var row
			ui.Row(c).FillWidth().Padding(10, 16).AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.InputBox(c, p, &s.SettingsNewEnvK, "KEY", 140, true, i18n.L("变量名", "Var name"))
				widgets.InputBox(c, p, &s.SettingsNewEnvV, "VALUE", 0, true, i18n.L("变量值", "Var value"))
				blameChk(c, p, i18n.L("机密", "Secret"), &s.SettingsNewEnvSecret)
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "plus", i18n.L("添加", "Add"), "").Clicked() {
					k := strings.TrimSpace(s.SettingsNewEnvK)
					if k != "" {
						if s.SettingsNewEnvSecret {
							_ = s.Vault.Set("env."+k, s.SettingsNewEnvV)
						}
						s.SettingsEnvVars = append(s.SettingsEnvVars, state.SettingsEnvVar{
							Key: k, Value: s.SettingsNewEnvV, Secret: s.SettingsNewEnvSecret,
						})
						s.SettingsNewEnvK = ""
						s.SettingsNewEnvV = ""
						s.SettingsNewEnvSecret = false
					}
				}
			})
		})

	setCard(c, p, i18n.L("默认运行环境", "Default Runtime"), "", nil, func() {
		setSelectRow(c, p, s, "env.defaultRun", i18n.L("新线程默认在哪里运行", "Where new threads run by default"), "", false, false, 180, []widgets.SelectOption{
			{Value: "local", Label: i18n.L("本地工作区", "Local workspace")},
			{Value: "worktree", Label: i18n.L("新 Worktree", "New Worktree")},
			{Value: "cloud", Label: i18n.L("云端（预览）", "Cloud (Preview)")},
		})
		setSelectRow(c, p, s, "env.afterWorktree", i18n.L("Worktree 线程完成后", "After Worktree thread finishes"), "", false, true, 220, []widgets.SelectOption{
			{Value: "保留，等待审查", Label: i18n.L("保留，等待审查", "Keep for review")},
			{Value: "审查通过后自动合并到当前分支", Label: i18n.L("审查通过后自动合并到当前分支", "Auto-merge after review")},
		})
	})
}

func fallbackStr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
