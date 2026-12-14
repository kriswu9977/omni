package overlays

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// newSSHHostModal renders a HexHub-style manual SSH server creation / editing modal with:
//   - Live connection preview badge (`user@host:port`) & optional one-click `~/.ssh/config` import helper
//   - 3 clean HexHub tabs: General (Name, Color tag, Group, Host+Port, User, Password/PrivateKey/Agent auth, Prod guard)
//     | Jump / Proxy (Bastion / Jump Host picker or manual config + SOCKS5/HTTP proxy)
//     | Advanced (Initial Path, Charset, Keepalive, Timeout, Startup Command, Remark)
//   - Real TCP + SSH banner `Test Connection` button + `Save` + `Save & Connect` actions.
func newSSHHostModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	editing := s.SSHEditID != ""
	title := i18n.L("新增 SSH 服务器", "New SSH Server")
	if editing {
		title = i18n.L("编辑 SSH 服务器", "Edit SSH Server")
	}
	if s.SSHDraftTab == "" {
		s.SSHDraftTab = "general"
	}

	previewUser := strings.TrimSpace(s.NewSSHUser)
	if previewUser == "" {
		previewUser = "root"
	}
	previewHost := strings.TrimSpace(s.NewSSHHost)
	if previewHost == "" {
		previewHost = "host"
	}
	previewPort := strings.TrimSpace(s.NewSSHPort)
	if previewPort == "" {
		previewPort = "22"
	}
	previewAddr := fmt.Sprintf("%s@%s:%s", previewUser, previewHost, previewPort)

	accentCol := p.Accent
	if s.NewSSHColor != "" {
		accentCol = ui.Hex(s.NewSSHColor)
	}

	closed := widgets.ModalShell(c, p, 640, 0, title, func() {
		ui.Column(c).FillWidth().MaxHeight(740).Children(func() {
			// HexHub Header Bar: colored icon badge + title + live endpoint badge + secondary Import button
			ui.Row(c).FillWidth().Padding(14, 16, 12, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
				ui.Box(c).Size(30, 30).Radius(8).Background(accentCol.Alpha(0.16)).Border(1, accentCol.Alpha(0.35)).
					Center().Shrink(0).Children(func() {
					widgets.Icon(c, "server", 15, accentCol)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(p.Tx).SingleLine()
						ui.Row(c).Height(20).Padding(0, 7).Radius(5).Background(p.BgSoft).Border(1, p.Line).AlignItems(ui.Center).Children(func() {
							ui.Text(c, previewAddr).Font("monospace").FontSize(11).TextColor(p.Tx2).SingleLine().Ellipsis("…")
						})
					})
					ui.Text(c, i18n.L("密码与私钥仅加密保存于系统钥匙串，不写入明文配置", "Passwords & keys are stored in system Keychain, never plaintext")).
						FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
				})
				if !editing {
					if widgets.Btn(c, p, widgets.BtnGhost, 26, "download", i18n.L("导入 config", "Import config"), "").Clicked() {
						n := s.ImportSSHConfig()
						if n > 0 {
							s.Modal = state.ModalNone
							s.Toast("ok", fmt.Sprintf(i18n.L("已从 ~/.ssh/config 导入 %d 台服务器", "Imported %d server(s) from ~/.ssh/config"), n))
						} else {
							s.Toast("info", i18n.L("未在 ~/.ssh/config 中发现新主机，可直接在下方手动添加", "No new hosts in ~/.ssh/config; add manually below"))
						}
					}
				}
				if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 26, p.Tx3, false).Clicked() {
					s.Modal = state.ModalNone
				}
			})

			// HexHub Tab Strip: General | Jump / Proxy | Advanced
			ui.Row(c).FillWidth().Padding(8, 16).Background(p.BgSide).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				s.SSHDraftTab = widgets.Segmented(c, p, s.SSHDraftTab, 26, []widgets.SegItem{
					{ID: "general", Icon: "server", Label: i18n.L("常规连接", "General")},
					{ID: "jump", Icon: "route", Label: i18n.L("跳板机 / 代理", "Jump / Proxy")},
					{ID: "advanced", Icon: "sliders-horizontal", Label: i18n.L("高级设置", "Advanced")},
				}, false)
				ui.Spacer(c)
				if s.NewSSHJumpEnabled && strings.TrimSpace(s.NewSSHJumpHost) != "" {
					widgets.Chip(c, p, "route", i18n.L("经跳板机", "Via Jump"), p.Accent, p.AccentSoft)
				}
				if s.NewSSHProxyType != "" && s.NewSSHProxyType != "direct" {
					widgets.Chip(c, p, "globe", strings.ToUpper(s.NewSSHProxyType), p.Cyan, p.Cyan.Alpha(0.14))
				}
			})

			// Scrollable Tab Body
			ui.Scroll(c).FillWidth().MaxHeight(500).Padding(14, 16).Children(func() {
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					switch s.SSHDraftTab {
					case "jump":
						renderSSHJumpProxyTab(c, p, s)
					case "advanced":
						renderSSHAdvancedTab(c, p, s)
					default:
						renderSSHGeneralTab(c, p, s)
					}

					// Live Connection Test Banner
					if s.NewSSHTestMsg != "" {
						bg, bd, fg, ic := p.Red.Alpha(0.12), p.Red.Alpha(0.4), p.Red, "circle-x"
						if s.NewSSHTestOK {
							bg, bd, fg, ic = p.Green.Alpha(0.12), p.Green.Alpha(0.4), p.Green, "circle-check"
						}
						ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(bg).Border(1, bd).
							AlignItems(ui.Center).Gap(8).Children(func() {
							widgets.Icon(c, ic, 14, fg)
							ui.Text(c, s.NewSSHTestMsg).FontSize(11.5).TextColor(fg).Grow(1)
						})
					}
				})
			})

			// HexHub Footer Bar: Test Connection (left) | Cancel | Save | Save & Connect (right)
			ui.Row(c).FillWidth().Padding(11, 16).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "plug", i18n.L("测试连接", "Test Connection"), "").Clicked() {
					ok, msg := s.TestDraftSSHConnection()
					if ok {
						s.Toast("ok", msg)
					} else {
						s.Toast("err", msg)
					}
				}
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnGhost, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				saveLbl := i18n.L("保存", "Save")
				if editing {
					saveLbl = i18n.L("保存修改", "Update")
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "save", saveLbl, "").Clicked() {
					s.SaveSSHHost(false)
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plug", i18n.L("保存并连接", "Save & Connect"), "").Clicked() {
					s.SaveSSHHost(true)
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func renderSSHGeneralTab(c *ui.Context, p theme.Palette, s *state.AppState) {
	// Row 1: Server Name + HexHub Color Dot Selector
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.End).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, i18n.L("名称 / 别名 (Name)", "Name / Label")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
			ui.TextInput(c, &s.NewSSHName).Placeholder(i18n.L("例如：生产-Web01 / 阿里云测试机（留空默认主机地址）", "e.g. Prod Web01 (optional)")).
				FillWidth().Label("SSH 名称")
		})
		ui.Column(c).Gap(4).Shrink(0).Children(func() {
			ui.Text(c, i18n.L("标识色", "Color")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
			ui.Row(c).Height(30).Padding(0, 6).Radius(7).Background(p.BgSoft).Border(1, p.Line).
				AlignItems(ui.Center).Gap(6).Children(func() {
				palette := []string{"#6f8cff", "#3fb950", "#f0883e", "#f85149", "#bc8cff", "#39c5cf"}
				for _, hex := range palette {
					hx := hex
					sel := strings.EqualFold(s.NewSSHColor, hx)
					dot := ui.ButtonBase(c).Size(16, 16).Radius(8).Center().Cursor(ui.CursorPointer).Label("颜色 " + hx)
					if sel {
						dot.Border(2, p.Tx)
					}
					dot.Children(func() {
						ui.Box(c).Size(10, 10).Radius(5).Background(ui.Hex(hx))
					})
					if dot.Clicked() {
						s.NewSSHColor = hx
					}
				}
			})
		})
	})

	// Row 2: Group input + quick HexHub group chips
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, i18n.L("分组 (Group)", "Group")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
			ui.Spacer(c)
			for _, g := range []string{i18n.L("开发", "Dev"), i18n.L("测试", "Test"), i18n.L("预发", "Staging"), i18n.L("生产", "Prod"), i18n.L("跳板机", "Bastion")} {
				grp := g
				active := s.NewSSHGroup == grp
				if widgets.Pill(c, p, "", grp, active).Clicked() {
					s.NewSSHGroup = grp
					if grp == "生产" || grp == "Prod" {
						s.NewSSHProd = true
						s.NewSSHPolicy = i18n.L("只读", "Read-only")
						s.NewSSHColor = "#f85149"
					}
				}
			}
		})
		ui.TextInput(c, &s.NewSSHGroup).Placeholder(i18n.L("输入或选择分组名", "Enter or pick a group")).FillWidth().Label("SSH 分组")
	})

	// Row 3: Host / IP + Port (classic HexHub layout)
	ui.Row(c).FillWidth().Gap(10).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, i18n.L("主机地址 (Host / IP) *", "Host / IP *")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
			ui.TextInput(c, &s.NewSSHHost).Placeholder("192.168.1.100 / server.example.com").
				FillWidth().Font("monospace").Label("SSH 主机地址")
		})
		ui.Column(c).Width(96).Gap(4).Shrink(0).Children(func() {
			ui.Text(c, i18n.L("端口 (Port)", "Port")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
			ui.TextInput(c, &s.NewSSHPort).Placeholder("22").FillWidth().Font("monospace").Label("SSH 端口")
		})
	})

	// Row 4: Username + quick preset chips
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, i18n.L("用户名 (Username)", "Username")).FontSize(11.5).FontWeight(500).TextColor(p.Tx2)
			ui.Spacer(c)
			for _, u := range []string{"root", "ubuntu", "ec2-user", "admin"} {
				usr := u
				if widgets.Pill(c, p, "", usr, s.NewSSHUser == usr).Clicked() {
					s.NewSSHUser = usr
				}
			}
		})
		ui.TextInput(c, &s.NewSSHUser).Placeholder("root").FillWidth().Font("monospace").Label("SSH 用户名")
	})

	// Row 5: HexHub Authentication Card (Password | Private Key [File / Paste] | SSH Agent)
	ui.Column(c).FillWidth().Padding(10, 12).Radius(10).Background(p.BgSoft).Border(1, p.Line).Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			widgets.Icon(c, "key-round", 14, p.Accent)
			ui.Text(c, i18n.L("身份认证 (Authentication)", "Authentication")).FontSize(12).FontWeight(600).TextColor(p.Tx)
			ui.Spacer(c)
			s.NewSSHAuthType = widgets.Segmented(c, p, s.NewSSHAuthType, 24, []widgets.SegItem{
				{ID: "password", Icon: "lock", Label: i18n.L("密码", "Password")},
				{ID: "key", Icon: "key-round", Label: i18n.L("私钥", "Private Key")},
				{ID: "agent", Icon: "shield", Label: "SSH Agent"},
			}, false)
		})

		switch s.NewSSHAuthType {
		case "key":
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, i18n.L("私钥来源", "Key Source")).FontSize(11.5).TextColor(p.Tx2)
				s.NewSSHKeyMode = widgets.Segmented(c, p, s.NewSSHKeyMode, 22, []widgets.SegItem{
					{ID: "file", Label: i18n.L("私钥文件", "Key File")},
					{ID: "text", Label: i18n.L("粘贴私钥内容", "Paste Key")},
				}, false)
				ui.Spacer(c)
				if s.NewSSHKeyMode != "text" {
					for _, kp := range state.DiscoverLocalSSHKeys() {
						pathChoice := kp
						if widgets.Pill(c, p, "", filepath.Base(pathChoice), s.NewSSHKeyPath == pathChoice).Clicked() {
							s.NewSSHKeyPath = pathChoice
						}
					}
				}
			})

			if s.NewSSHKeyMode == "text" {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, i18n.L("私钥文本 (PEM / OpenSSH)", "Private Key Content (PEM / OpenSSH)")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextArea(c, &s.NewSSHKeyText).Lines(3, 5).
						Placeholder("-----BEGIN OPENSSH PRIVATE KEY-----\n...\n-----END OPENSSH PRIVATE KEY-----").
						FillWidth().Font("monospace").FontSize(11.5).Label("SSH 私钥文本")
				})
			} else {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &s.NewSSHKeyPath).Placeholder("~/.ssh/id_ed25519").
						Grow(1).Font("monospace").Label("SSH 私钥路径")
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "folder-open", i18n.L("选择文件…", "Browse…"), "").Clicked() {
						if s.PickFile != nil {
							home, _ := os.UserHomeDir()
							startDir := filepath.Join(home, ".ssh")
							s.PickFile(i18n.L("选择 SSH 私钥文件", "Select SSH Private Key"), startDir, func(picked string) {
								if picked != "" {
									s.NewSSHKeyPath = picked
								}
							})
						} else {
							s.Toast("info", i18n.L("请直接输入私钥路径或点击上方本地密钥快捷标签", "Type key path or pick a detected key above"))
						}
					}
				})
			}

			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, i18n.L("密钥密码短语 (Passphrase，可选)", "Key Passphrase (Optional)")).FontSize(11.5).TextColor(p.Tx2)
				ui.TextInput(c, &s.NewSSHKeyPassphrase).Password().
					Placeholder(i18n.L("若私钥未加密可留空", "Leave empty if key is unencrypted")).FillWidth().Label("SSH 私钥短语")
			})

		case "agent":
			ui.Row(c).FillWidth().Padding(8, 10).Radius(7).Background(p.BgElev).Border(1, p.Line).
				AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "shield-check", 14, p.Green)
				ui.Text(c, i18n.L("自动通过本机 ssh-agent ($SSH_AUTH_SOCK) 完成免密认证，无需保存密码",
					"Authenticates automatically via local ssh-agent ($SSH_AUTH_SOCK) without storing credentials.")).
					FontSize(11.5).TextColor(p.Tx2).Grow(1)
			})

		default: // "password"
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, i18n.L("登录密码 (Password)", "Password")).FontSize(11.5).TextColor(p.Tx2)
				ui.TextInput(c, &s.NewSSHPassword).Password().
					Placeholder(i18n.L("输入 SSH 登录密码（留空表示连接时询问或沿用已存密码）", "Enter SSH password")).
					FillWidth().Label("SSH 登录密码")
			})
		}
	})

	// Row 6: Production Protection & Agent Policy
	ui.Row(c).FillWidth().Padding(9, 12).Radius(9).Background(p.BgSoft).Border(1, p.Line).
		AlignItems(ui.Center).Gap(10).Children(func() {
		icCol := p.Tx3
		if s.NewSSHProd {
			icCol = p.Red
		}
		widgets.Icon(c, "shield", 14, icCol)
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, i18n.L("生产环境安全保护 (Production)", "Production Host Guard")).FontSize(12).FontWeight(500).TextColor(p.Tx)
			ui.Text(c, i18n.L("开启后强制 Agent 仅允许只读排查命令，写操作需人工审批", "Enforces read-only Agent commands; writes require approval")).
				FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
		})
		nextProd := widgets.ToggleSwitch(c, p, s.NewSSHProd, "生产环境保护")
		if nextProd != s.NewSSHProd {
			s.NewSSHProd = nextProd
			if s.NewSSHProd {
				s.NewSSHPolicy = i18n.L("只读", "Read-only")
			}
		}
	})
}

func renderSSHJumpProxyTab(c *ui.Context, p theme.Palette, s *state.AppState) {
	// Jump Host / Bastion Card (HexHub style)
	ui.Column(c).FillWidth().Padding(11, 12).Radius(10).Background(p.BgSoft).Border(1, p.Line).Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			widgets.Icon(c, "route", 14, p.Accent)
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, i18n.L("通过跳板机 / 堡垒机连接 (Jump Host)", "Connect via Jump Host / Bastion")).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("适用于内网隔离机器，自动先连跳板机再穿透到目标主机", "Tunnel through an intermediate bastion server to reach private networks")).
					FontSize(11).TextColor(p.Tx3)
			})
			s.NewSSHJumpEnabled = widgets.ToggleSwitch(c, p, s.NewSSHJumpEnabled, "启用跳板机")
		})

		if s.NewSSHJumpEnabled {
			// Quick-pick from already saved servers!
			var candidates []*state.SSHHost
			for _, h := range s.SSHHosts {
				if h.ID != s.SSHEditID {
					candidates = append(candidates, h)
				}
			}
			if len(candidates) > 0 {
				ui.Row(c).FillWidth().Gap(5).Wrap().AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.L("选用已有服务器：", "Pick saved host:")).FontSize(11).TextColor(p.Tx3)
					for _, cand := range candidates {
						ch := cand
						sel := s.NewSSHJumpHostID == ch.ID
						if widgets.Pill(c, p, "server", ch.Name, sel).Clicked() {
							s.NewSSHJumpHostID = ch.ID
							s.NewSSHJumpHost = ch.Addr
							jp := ch.Port
							if jp <= 0 {
								jp = 22
							}
							s.NewSSHJumpPort = strconv.Itoa(jp)
							s.NewSSHJumpUser = ch.User
							if ch.AuthType != "" {
								s.NewSSHJumpAuthType = ch.AuthType
							}
							if ch.KeyPath != "" {
								s.NewSSHJumpKeyPath = ch.KeyPath
							}
						}
					}
				})
			}

			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, i18n.L("跳板机地址 (Jump Host)", "Jump Host")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewSSHJumpHost).Placeholder("bastion.company.com").FillWidth().Font("monospace").Label("跳板机地址")
				})
				ui.Column(c).Width(92).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, i18n.L("端口", "Port")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewSSHJumpPort).Placeholder("22").FillWidth().Font("monospace").Label("跳板机端口")
				})
			})
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.End).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, i18n.L("跳板机用户名", "Jump Username")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewSSHJumpUser).Placeholder("root").FillWidth().Font("monospace").Label("跳板机用户名")
				})
				ui.Column(c).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, i18n.L("跳板机认证", "Jump Auth")).FontSize(11.5).TextColor(p.Tx2)
					s.NewSSHJumpAuthType = widgets.Segmented(c, p, s.NewSSHJumpAuthType, 28, []widgets.SegItem{
						{ID: "agent", Label: "Agent"},
						{ID: "password", Label: i18n.L("密码", "Pass")},
						{ID: "key", Label: i18n.L("私钥", "Key")},
					}, false)
				})
			})
			if s.NewSSHJumpAuthType == "password" {
				ui.TextInput(c, &s.NewSSHJumpPassword).Password().Placeholder(i18n.L("跳板机密码", "Jump host password")).FillWidth().Label("跳板机密码")
			} else if s.NewSSHJumpAuthType == "key" {
				ui.TextInput(c, &s.NewSSHJumpKeyPath).Placeholder("~/.ssh/id_ed25519").FillWidth().Font("monospace").Label("跳板机私钥路径")
			}
		}
	})

	// Network Proxy Card (Direct | SOCKS5 | HTTP)
	ui.Column(c).FillWidth().Padding(11, 12).Radius(10).Background(p.BgSoft).Border(1, p.Line).Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			widgets.Icon(c, "globe", 14, p.Cyan)
			ui.Text(c, i18n.L("网络代理 (Proxy)", "Network Proxy")).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
			ui.Spacer(c)
			s.NewSSHProxyType = widgets.Segmented(c, p, s.NewSSHProxyType, 24, []widgets.SegItem{
				{ID: "direct", Label: i18n.L("直连", "Direct")},
				{ID: "socks5", Label: "SOCKS5"},
				{ID: "http", Label: "HTTP"},
			}, false)
		})
		if s.NewSSHProxyType == "socks5" || s.NewSSHProxyType == "http" {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, i18n.L("代理地址", "Proxy Host")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewSSHProxyHost).Placeholder("127.0.0.1").FillWidth().Font("monospace").Label("代理地址")
				})
				ui.Column(c).Width(92).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, i18n.L("端口", "Port")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewSSHProxyPort).Placeholder("1080").FillWidth().Font("monospace").Label("代理端口")
				})
			})
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, i18n.L("代理用户名（可选）", "Proxy User (Optional)")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewSSHProxyUser).Placeholder(i18n.L("可选", "Optional")).FillWidth().Label("代理用户名")
				})
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, i18n.L("代理密码（可选）", "Proxy Password (Optional)")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewSSHProxyPass).Password().Placeholder(i18n.L("可选", "Optional")).FillWidth().Label("代理密码")
				})
			})
		}
	})
}

func renderSSHAdvancedTab(c *ui.Context, p theme.Palette, s *state.AppState) {
	ui.Row(c).FillWidth().Gap(10).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Text(c, i18n.L("默认远程目录 (Initial Path)", "Initial Remote Directory")).FontSize(11.5).TextColor(p.Tx2)
			ui.TextInput(c, &s.NewSSHInitPath).Placeholder("/root / /opt/app").FillWidth().Font("monospace").Label("默认远程目录")
		})
		ui.Column(c).Width(170).Gap(4).Shrink(0).Children(func() {
			ui.Text(c, i18n.L("字符编码 (Charset)", "Charset")).FontSize(11.5).TextColor(p.Tx2)
			s.NewSSHCharset = widgets.Segmented(c, p, s.NewSSHCharset, 28, []widgets.SegItem{
				{ID: "UTF-8", Label: "UTF-8"},
				{ID: "GBK", Label: "GBK"},
			}, false)
		})
	})

	ui.Row(c).FillWidth().Gap(10).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Text(c, i18n.L("心跳保活间隔 (秒)", "Keepalive Interval (s)")).FontSize(11.5).TextColor(p.Tx2)
			ui.TextInput(c, &s.NewSSHKeepAlive).Placeholder("30").FillWidth().Font("monospace").Label("心跳间隔")
		})
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Text(c, i18n.L("连接超时时间 (秒)", "Connect Timeout (s)")).FontSize(11.5).TextColor(p.Tx2)
			ui.TextInput(c, &s.NewSSHTimeout).Placeholder("10").FillWidth().Font("monospace").Label("连接超时")
		})
	})

	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("连接后自动执行命令 (Startup Command，可选)", "Startup Command (Optional)")).FontSize(11.5).TextColor(p.Tx2)
		ui.TextInput(c, &s.NewSSHStartupCmd).Placeholder("cd /opt/app && ls -la").FillWidth().Font("monospace").Label("启动命令")
	})

	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("备注 (Notes)", "Notes")).FontSize(11.5).TextColor(p.Tx2)
		ui.TextArea(c, &s.NewSSHNotes).Lines(2, 4).Placeholder(i18n.L("记录集群用途、负责人或注意事项…", "Cluster role, owner, notes…")).FillWidth().Label("服务器备注")
	})
}
