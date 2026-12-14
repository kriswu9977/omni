package settingsview

import (
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"omni/internal/computeruse"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

var (
	cuPreviewMu    sync.Mutex
	cuPreviewLen   int
	cuPreviewFirst byte
	cuPreviewBmp   *ui.Bitmap
)

func decodeSettingsPreviewBitmap(png []byte) *ui.Bitmap {
	if len(png) == 0 {
		return nil
	}
	cuPreviewMu.Lock()
	defer cuPreviewMu.Unlock()
	if cuPreviewBmp != nil && cuPreviewLen == len(png) && cuPreviewFirst == png[0] {
		return cuPreviewBmp
	}
	bmp, err := ui.DecodeBitmap(png)
	if err != nil {
		return nil
	}
	cuPreviewLen = len(png)
	cuPreviewFirst = png[0]
	cuPreviewBmp = bmp
	return bmp
}

func renderComputerUsePage(c *ui.Context, p theme.Palette, s *state.AppState) {
	ctrl := s.EnsureComputerUse()
	cfg := ctrl.Config()

	setPage(c, p, i18n.L("桌面操控 (Computer Use)", "Computer Use"),
		i18n.L("通过隔离的原生 macOS Swift 引擎（ScreenCaptureKit + AXUIElement + CGEvent）让 Agent 感知屏幕并操作桌面应用，全程受敏感应用黑名单与全局 Esc 急停保护。",
			"Lets Agents perceive the macOS screen and interact with desktop apps via an isolated native Swift helper (ScreenCaptureKit + AXUIElement + CGEvent), guarded by sensitive-app blocking and an Esc Kill Switch."))

	// ── Card 1: Core Enable & Safety Policy ──────────────────────────────────
	setCard(c, p, i18n.L("启用与安全策略", "Enable & Safety Policy"), "", nil, func() {
		setRow(c, p, s, "computerUse.enabled",
			i18n.L("启用 Computer Use", "Enable Computer Use"),
			i18n.L("开启后，内置 API Agent 与 omni mcp 将暴露截屏、UI 控件树、点击、输入、快捷键与窗口管理能力", "Exposes screenshot, UI tree, click, type, hotkey, and app tools to API Agents and omni mcp"),
			false, false, func() {
				next := widgets.ToggleSwitch(c, p, cfg.Enabled, i18n.L("启用 Computer Use", "Enable Computer Use"))
				if next != cfg.Enabled {
					s.SetComputerUseEnabled(next)
					if next {
						s.Toast("ok", i18n.L("已启用 Computer Use（可在输入框点击显示器图标按会话开关）", "Computer Use enabled (toggle per-session in the composer bar)"))
					} else {
						s.Toast("info", i18n.L("已关闭 Computer Use", "Computer Use disabled"))
					}
				}
			})

		setRow(c, p, s, "computerUse.requireApproval",
			i18n.L("键鼠操控前始终人工确认", "Always confirm before mouse/keyboard actions"),
			i18n.L("开启后，即使线程处于「自动」模式，每次点击、输入、快捷键与打开应用仍会弹窗审批", "Forces manual approval before every click, type, hotkey, or app launch even in Auto mode"),
			false, false, func() {
				next := widgets.ToggleSwitch(c, p, cfg.RequireApprovalForAct, i18n.L("键鼠操控前始终人工确认", "Confirm desktop actions"))
				if next != cfg.RequireApprovalForAct {
					s.SetComputerUseRequireApproval(next)
				}
			})

		setRow(c, p, s, "",
			i18n.L("截屏最大边长", "Max screenshot dimension"),
			i18n.L("缩放截屏长边以控制视觉模型 Token 消耗，同时自动换算 Retina 逻辑坐标", "Scales screenshots to save vision tokens while preserving exact Retina logical coordinates"),
			false, true, func() {
				cur := fmt.Sprint(cfg.MaxImageDim)
				if cur == "" || cur == "0" {
					cur = "1280"
				}
				next := widgets.Select(c, p, cur, 140, []widgets.SelectOption{
					{Value: "960", Label: i18n.L("960px (省流量)", "960px (Compact)")},
					{Value: "1280", Label: i18n.L("1280px (推荐)", "1280px (Default)")},
					{Value: "1600", Label: i18n.L("1600px (高清)", "1600px (High Res)")},
				}, i18n.L("截屏最大边长", "Max screenshot dimension"))
				if next != cur {
					switch next {
					case "960":
						s.SetComputerUseMaxDim(960)
					case "1600":
						s.SetComputerUseMaxDim(1600)
					default:
						s.SetComputerUseMaxDim(1280)
					}
				}
			})
	})

	// ── Card 2: macOS TCC Permissions & Self-Test ────────────────────────────
	perms := s.ComputerUsePerms
	setCard(c, p, i18n.L("macOS 系统权限与自检", "macOS Permissions & Diagnostics"), "", func() {
		probeLbl := i18n.L("重新检测", "Re-check")
		if s.ComputerUseProbing {
			probeLbl = i18n.L("检测中…", "Checking…")
		}
		if widgets.Btn(c, p, widgets.BtnDefault, 24, "refresh-cw", probeLbl, "").Clicked() && !s.ComputerUseProbing {
			s.ProbeComputerUsePermissionsAsync(false)
		}
	}, func() {
		// Row 1: Screen Recording
		setRow(c, p, s, "",
			i18n.L("屏幕录制 (Screen Recording)", "Screen Recording"),
			i18n.L("用于 ScreenCaptureKit 低延迟抓取桌面画面，让视觉模型看见当前窗口", "Required for ScreenCaptureKit desktop capture so vision models can see active windows"),
			false, false, func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if perms.ScreenRecording {
						widgets.Tag(c, p, i18n.L("已授权", "Granted"), p.Green, p.Green.Alpha(0.3), p.Green.Alpha(0.12))
					} else {
						widgets.Tag(c, p, i18n.L("未授权", "Not granted"), p.Yellow, p.Yellow.Alpha(0.3), p.Yellow.Alpha(0.12))
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 24, "external-link", i18n.L("打开系统设置", "Open Settings"), "").Clicked() {
						_ = computeruse.OpenSystemSettings("screen")
					}
				})
			})

		// Row 2: Accessibility
		setRow(c, p, s, "",
			i18n.L("辅助功能 (Accessibility)", "Accessibility"),
			i18n.L("用于读取前台应用 AXUIElement 控件树，并执行鼠标点击、滚轮与键盘输入", "Required for AXUIElement UI tree inspection and CGEvent mouse/keyboard control"),
			false, false, func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if perms.Accessibility {
						widgets.Tag(c, p, i18n.L("已授权", "Granted"), p.Green, p.Green.Alpha(0.3), p.Green.Alpha(0.12))
					} else {
						widgets.Tag(c, p, i18n.L("未授权", "Not granted"), p.Yellow, p.Yellow.Alpha(0.3), p.Yellow.Alpha(0.12))
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 24, "external-link", i18n.L("打开系统设置", "Open Settings"), "").Clicked() {
						_ = computeruse.OpenSystemSettings("accessibility")
					}
				})
			})

		// Row 3: Self-Test & Live Preview
		ui.Column(c).FillWidth().Padding(12, 16).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnAccent, 26, "camera", i18n.L("测试截屏", "Test Screenshot"), "").Clicked() {
					s.RunComputerUseTestScreenshotAsync()
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "shield-check", i18n.L("触发系统授权弹窗", "Prompt macOS Permission"), "").Clicked() && !s.ComputerUseProbing {
					s.ProbeComputerUsePermissionsAsync(true)
				}
				ui.Spacer(c)
				if perms.HelperReady {
					ui.Text(c, i18n.L("原生 Swift Helper 已就绪", "Native Swift helper ready")).FontSize(11.5).TextColor(p.Green).SingleLine()
				} else if perms.Error != "" {
					ui.Text(c, perms.Error).FontSize(11.5).TextColor(p.Red).SingleLine().Ellipsis("…")
				}
			})

			if s.ComputerUseTestErr != "" {
				ui.Row(c).FillWidth().Padding(8, 10).Radius(7).Background(p.Red.Alpha(0.1)).Border(1, p.Red.Alpha(0.25)).AlignItems(ui.Center).Gap(6).Children(func() {
					widgets.Icon(c, "alert-triangle", 13.5, p.Red)
					ui.Text(c, s.ComputerUseTestErr).FontSize(11.8).TextColor(p.Red).Grow(1).MinWidth(0)
				})
			} else if len(s.ComputerUseTestPNG) > 0 {
				if bmp := decodeSettingsPreviewBitmap(s.ComputerUseTestPNG); bmp != nil {
					ui.Column(c).FillWidth().Gap(6).Padding(8).Radius(8).Background(p.BgInput).Border(1, p.Line).Children(func() {
						ui.Text(c, s.ComputerUseTestMeta).Font("monospace").FontSize(11).TextColor(p.Tx2).SingleLine()
						ui.Box(c).FillWidth().Height(190).Radius(6).Clip().Center().Background(p.Bg).Children(func() {
							ui.Image(c, bmp).MaxHeight(186).MaxWidth(480)
						})
					})
				}
			} else if s.ComputerUseTestMeta != "" {
				ui.Text(c, s.ComputerUseTestMeta).FontSize(11.5).TextColor(p.Tx3)
			}
		})
	})

	// ── Card 3: Sensitive App Blacklist ──────────────────────────────────────
	setCard(c, p, i18n.L("敏感应用保护黑名单", "Sensitive App Protection"),
		i18n.L("命中黑名单的应用处于前台时，所有截屏、UI 树读取和键鼠操控都会立即拦截并记入审计日志。",
			"When any blocked app is frontmost, all screenshots, UI tree reads, and input actions are automatically denied and audited."), nil, func() {
		// Core immutable protected apps
		ui.Column(c).FillWidth().Padding(12, 16).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				widgets.Icon(c, "lock", 12.5, p.Yellow)
				ui.Text(c, i18n.L("核心内置保护（不可绕过）", "Built-in Core Protection (Unbypassable)")).FontSize(12).FontWeight(600).TextColor(p.Tx2)
			})
			ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
				for _, app := range []string{"1Password", "Keychain Access", "SecurityAgent", "CoreServicesUIAgent"} {
					widgets.Tag(c, p, app, p.Tx2, p.Line2, p.BgSoft)
				}
			})
		})

		// User-editable blocked apps
		ui.Column(c).FillWidth().Padding(12, 16).Gap(8).Children(func() {
			ui.Text(c, i18n.L("自定义拦截应用（支持应用名称或 Bundle ID）", "Custom Blocked Apps (App name or Bundle ID)")).FontSize(12).FontWeight(500).TextColor(p.Tx2)
			if len(cfg.BlockedApps) > 0 {
				ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
					for _, rule := range cfg.BlockedApps {
						r := rule
						chip := ui.Row(c).Height(24).Padding(0, 6, 0, 8).Radius(6).Background(p.BgInput).Border(1, p.Line2).AlignItems(ui.Center).Gap(5)
						chip.Children(func() {
							ui.Text(c, r).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine()
							rm := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Cursor(ui.CursorPointer).Label("remove " + r)
							if rm.Hovered() {
								rm.Background(p.Red.Alpha(0.18))
							}
							rm.Children(func() {
								widgets.Icon(c, "x", 11, p.Tx3)
							})
							if rm.Clicked() {
								s.RemoveComputerUseBlockedApp(r)
							}
						})
					}
				})
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c, &s.ComputerUseNewBlocked).Height(28).Grow(1).Padding(0, 10).Radius(7).
					Background(p.BgInput).Border(1, p.Line2).FontSize(12).TextColor(p.Tx).
					Placeholder(i18n.L("输入应用名或 Bundle ID，如 WeChat / com.apple.Passwords", "App name or Bundle ID, e.g. WeChat / com.apple.Passwords"))
				addRule := func() {
					val := strings.TrimSpace(s.ComputerUseNewBlocked)
					if val != "" {
						s.AddComputerUseBlockedApp(val)
						s.ComputerUseNewBlocked = ""
					}
				}
				if in.Submitted() {
					addRule()
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "plus", i18n.L("添加拦截", "Add"), "").Clicked() {
					addRule()
				}
			})
		})
	})

	// ── Card 4: CLI Agent MCP Sync (Antigravity / Claude Code) ───────────────
	setCard(c, p, i18n.L("同步到本机 CLI Agent (omni mcp)", "Sync to Local CLI Agents (omni mcp)"),
		i18n.L("将 Omni Computer Use 注册为本机 CLI 的 MCP 服务器（omni-computer-use），使 CLI Agent 也能安全调用桌面操控并共用黑名单与审计日志。",
			"Register Omni's built-in `omni mcp` server into local CLIs so CLI Agents can also use Computer Use under the same blacklist and audit policy."), nil, func() {
		cliRows := []struct {
			id   string
			name string
			cmd  string
		}{
			{"antigravity", "Antigravity CLI", "agy mcp add omni-computer-use <omni> mcp"},
			{"claude", "Claude Code", "claude mcp add omni-computer-use -- <omni> mcp"},
		}
		for idx, item := range cliRows {
			it := item
			pv := s.ProviderByID(it.id)
			installed := pv != nil && pv.Status != "missing" && pv.Path != "" && !strings.HasPrefix(pv.Path, "未")
			registered := s.ComputerUseCLISynced[it.id]
			msg := s.ComputerUseCLIMsg[it.id]
			desc := it.cmd
			if msg != "" {
				desc = msg
			} else if !installed {
				desc = i18n.L("本机未检测到该 CLI", "CLI not detected on this machine")
			}
			setRow(c, p, s, "", it.name, desc, false, idx == len(cliRows)-1, func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if registered {
						widgets.Tag(c, p, i18n.L("已注册", "Registered"), p.Green, p.Green.Alpha(0.3), p.Green.Alpha(0.12))
						if widgets.Btn(c, p, widgets.BtnDefault, 24, "unlink", i18n.L("移除", "Remove"), "").Clicked() {
							s.SyncComputerUseCLIMCPAsync(it.id, false)
						}
					} else if installed {
						if widgets.Btn(c, p, widgets.BtnAccent, 24, "plug", i18n.L("一键注册 MCP", "Register MCP"), "").Clicked() {
							s.SyncComputerUseCLIMCPAsync(it.id, true)
						}
					} else {
						widgets.Tag(c, p, i18n.L("未安装", "Not installed"), p.Tx3, p.Line2, p.BgSoft)
					}
				})
			})
		}
	})
}
