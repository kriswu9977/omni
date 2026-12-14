package tools

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/policy"
	"omni/internal/state"
	sshx "omni/internal/ssh"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// SSHView renders Tool Window 6: Grouped Hosts + Terminal / SFTP Browser / Port Forwarding (F-SH-01~13).
func SSHView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	host := activeSSHHost(s)

	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		ToolHeader(c, p, s, comp, dock.ToolSSH, "server", "SSH", i18n.L("远程主机", "Remote Hosts"), func() {
			if widgets.IconBtn(c, p, "plus", i18n.L("新增 SSH 服务器", "New SSH Server"), 24, p.Accent, false).Clicked() {
				s.OpenNewSSHHostModal()
			}
			if widgets.IconBtn(c, p, "download", i18n.L("导入 ~/.ssh/config", "Import ~/.ssh/config"), 24, p.Tx2, false).Clicked() {
				n := s.ImportSSHConfig()
				if n > 0 {
					s.Toast("ok", fmt.Sprintf(i18n.L("已从 ~/.ssh/config 导入 %d 台主机", "Imported %d host(s) from ~/.ssh/config"), n))
				} else {
					s.Toast("info", i18n.L("未在 ~/.ssh/config 中发现新主机", "No new hosts found in ~/.ssh/config"))
				}
			}
		})

		if len(s.SSHHosts) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
				widgets.Icon(c, "server", 28, p.Tx3)
				ui.Text(c, i18n.L("暂无 SSH 远程主机", "No SSH Hosts Configured")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("手动添加服务器（密码 / 私钥 / 跳板机 / 代理）或从 ~/.ssh/config 导入",
					"Manually add SSH servers (Password / Private Key / Jump Host / Proxy) or import from ~/.ssh/config")).
					FontSize(12).TextColor(p.Tx3)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("新增服务器", "New Server"), "").Clicked() {
						s.OpenNewSSHHostModal()
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "download", i18n.L("导入 ~/.ssh/config", "Import ~/.ssh/config"), "").Clicked() {
						n := s.ImportSSHConfig()
						if n > 0 {
							s.Toast("ok", fmt.Sprintf(i18n.L("已导入 %d 台主机", "Imported %d host(s)"), n))
						} else {
							s.Toast("info", i18n.L("未在 ~/.ssh/config 中发现主机配置", "No hosts found in ~/.ssh/config"))
						}
					}
				})
			})
			return
		}

		stacked := comp.IDEW <= 420
		if stacked {
			ui.Column(c).Grow(1).FillWidth().Children(func() {
				ui.Box(c).Height(130).FillWidth().BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Shrink(0).Children(func() {
					renderSSHHosts(c, p, s)
				})
				renderSSHMain(c, p, s, host, comp)
			})
		} else {
			ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
				ui.Box(c).Width(205).FillHeight().BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
					renderSSHHosts(c, p, s)
				})
				renderSSHMain(c, p, s, host, comp)
			})
		}
	})
}

func renderSSHHosts(c *ui.Context, p theme.Palette, s *state.AppState) {
	groups := []string{i18n.L("开发", "Dev"), i18n.L("测试", "Test"), i18n.L("预发", "Staging"), i18n.L("生产", "Prod"), i18n.L("跳板机", "Bastion"), "开发", "测试", "预发", "生产", "跳板机", "SSH Config"}
	seen := map[string]bool{}
	var ordered []string
	for _, g := range groups {
		if !seen[g] {
			seen[g] = true
			ordered = append(ordered, g)
		}
	}
	for _, h := range s.SSHHosts {
		g := h.Group
		if g == "" {
			g = i18n.L("默认分组", "Default")
		}
		if !seen[g] {
			ordered = append(ordered, g)
			seen[g] = true
		}
	}
	q := strings.ToLower(strings.TrimSpace(s.SSHSearch))

	ui.Column(c).Fill().Children(func() {
		// HexHub-style quick search + add bar
		ui.Row(c).Height(34).FillWidth().Padding(5, 6).Gap(5).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
			AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.SearchBox(c, p, &s.SSHSearch, i18n.L("筛选主机…", "Filter hosts…"), 24)
			if widgets.IconBtn(c, p, "plus", i18n.L("新增 SSH 服务器", "New SSH Server"), 24, p.Accent, false).Clicked() {
				s.OpenNewSSHHostModal()
			}
		})

		ui.Scroll(c).Grow(1).FillWidth().Padding(6).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				for _, g := range ordered {
					var matches []*state.SSHHost
					for _, h := range s.SSHHosts {
						hg := h.Group
						if hg == "" {
							hg = i18n.L("默认分组", "Default")
						}
						if hg != g {
							continue
						}
						if q != "" && !strings.Contains(strings.ToLower(h.Name+" "+h.Addr+" "+h.User+" "+hg), q) {
							continue
						}
						matches = append(matches, h)
					}
					if len(matches) == 0 {
						continue
					}
					ui.Row(c).FillWidth().Padding(4, 6, 2, 6).AlignItems(ui.Center).Gap(4).Children(func() {
						ui.Text(c, g).FontSize(10.5).FontWeight(600).TextColor(p.Tx3).SingleLine().Grow(1)
						ui.Text(c, fmt.Sprint(len(matches))).FontSize(10).TextColor(p.Tx3).SingleLine()
					})
					for _, h := range matches {
						host := h
						sel := host.ID == s.SSHActiveID
						row := ui.ButtonBase(c).FillWidth().Padding(6, 7).Radius(6).
							AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(host.Name)
						if sel {
							row.Background(p.AccentSoft)
						} else if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							// Connected green dot or HexHub custom color tag dot
							if host.Connected {
								widgets.StatusDot(c, p, "done")
							} else if host.Color != "" {
								ui.Box(c).Size(7, 7).Radius(3.5).Background(ui.Hex(host.Color)).Shrink(0)
							} else {
								widgets.StatusDot(c, p, "idle")
							}
							ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
									ui.Text(c, host.Name).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
									if host.JumpEnabled && host.JumpHost != "" {
										widgets.Icon(c, "route", 11, p.Accent)
									}
									if host.Prod {
										widgets.Icon(c, "shield", 11, p.Red)
									}
								})
								ep := host.User + "@" + host.Addr
								if host.Port > 0 && host.Port != 22 {
									ep = fmt.Sprintf("%s:%d", ep, host.Port)
								}
								ui.Text(c, ep).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
							})
						})
						if row.Clicked() {
							s.SSHActiveID = host.ID
						}
						if row.RightClicked() {
							s.SSHActiveID = host.ID
							connLbl := i18n.L("连接服务器", "Connect")
							if host.Connected {
								connLbl = i18n.L("断开连接", "Disconnect")
							}
							s.OpenContextMenu(host.Name, []state.ContextMenuItem{
								{Icon: "plug", Label: connLbl, Accent: !host.Connected, OnClick: func() {
									if host.Connected {
										host.Connected = false
										s.Toast("info", i18n.L("已断开 ", "Disconnected ")+host.Name)
									} else {
										s.ConnectSSHHost(host.ID)
									}
								}},
								{Icon: "pencil", Label: i18n.L("编辑服务器配置…", "Edit Server…"), OnClick: func() {
									s.OpenEditSSHHostModal(host.ID)
								}},
								{Icon: "copy", Label: i18n.L("复制一份 (Duplicate)", "Duplicate Server"), OnClick: func() {
									s.DuplicateSSHHost(host.ID)
								}},
								{Icon: "terminal", Label: i18n.L("复制 ssh 连接命令", "Copy ssh Command"), OnClick: func() {
									cmd := state.SSHCommandLine(host)
									c.WriteClipboard(cmd)
									s.Toast("ok", i18n.L("已复制：", "Copied: ")+cmd)
								}},
								{Sep: true},
								{Icon: "trash-2", Label: i18n.L("删除服务器", "Delete Server"), Danger: true, OnClick: func() {
									s.DeleteSSHHost(host.ID)
								}},
							})
						}
					}
				}
			})
		})
	})
}

func renderSSHMain(c *ui.Context, p theme.Palette, s *state.AppState, host *state.SSHHost, comp dock.Computed) {
	if host == nil {
		return
	}
	ui.Column(c).Grow(1).FillHeight().Children(func() {
		// Host Header + Sub-tabs
		ui.Row(c).Height(36).FillWidth().Padding(0, 10).Gap(6).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			st := "idle"
			if host.Connected {
				st = "done"
			}
			widgets.StatusDot(c, p, st)
			ui.Text(c, host.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(52)
			pCol := p.Tx2
			if host.Prod {
				pCol = p.Red
			}
			if host.Policy != "" && comp.IDEW >= 620 {
				widgets.Chip(c, p, "shield", "Agent："+host.Policy, pCol, p.BgHover)
			} else if host.Prod {
				widgets.Icon(c, "shield", 13, p.Red)
			}
			if widgets.IconBtn(c, p, "pencil", i18n.L("编辑服务器配置", "Edit Server Settings"), 22, p.Tx3, false).Clicked() {
				s.OpenEditSSHHostModal(host.ID)
			}
			s.SSHTab = widgets.Segmented(c, p, s.SSHTab, 22, []widgets.SegItem{
				{ID: "term", Label: i18n.L("终端", "Terminal")},
				{ID: "sftp", Label: "SFTP"},
				{ID: "fwd", Label: i18n.L("转发", "Ports")},
			}, false)
			if widgets.IconBtn(c, p, "sparkles", i18n.L("让 Agent 排查主机问题", "Ask Agent to Troubleshoot Host"), 24, p.Accent, false).Clicked() {
				s.AddContext(agent.ContextRef{Kind: "ssh", Label: host.Name + " (" + host.Policy + ")"})
				s.DraftText = "排查 #" + host.Name + " 最近 30 分钟的错误日志"
				s.Layout.AgentCollapsed = false
				s.View = "thread"
			}
		})

		if !host.Connected {
			ui.Column(c).Grow(1).Center().Gap(10).Padding(20).Children(func() {
				ep := host.User + "@" + host.Addr
				if host.Port > 0 && host.Port != 22 {
					ep = fmt.Sprintf("%s:%d", ep, host.Port)
				}
				ui.Text(c, host.Name+" "+i18n.L("未连接", "Disconnected")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, ep).Font("monospace").FontSize(12).TextColor(p.Tx3)
				ui.Row(c).Gap(8).Children(func() {
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plug", i18n.L("连接主机", "Connect"), "").Clicked() {
						s.ConnectSSHHost(host.ID)
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "pencil", i18n.L("编辑配置…", "Edit…"), "").Clicked() {
						s.OpenEditSSHHostModal(host.ID)
					}
				})
			})
			return
		}

		switch s.SSHTab {
		case "term":
			renderSSHTerm(c, p, s, host)
		case "fwd":
			renderSSHForwards(c, p, s, host)
		default:
			renderSFTP(c, p, s, host, comp)
		}
	})
}

func renderSSHTerm(c *ui.Context, p theme.Palette, s *state.AppState, host *state.SSHHost) {
	ui.Column(c).Grow(1).FillWidth().Background(p.BgTerm).Children(func() {
		ui.Scroll(c).Grow(1).FillWidth().Padding(10, 12).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				for _, l := range host.TermLines {
					col := p.Tx2
					switch l.Kind {
					case "cmd":
						col = p.Tx
					case "err":
						col = p.Red
					case "warn":
						col = p.Yellow
					case "dim":
						col = p.Tx3
					}
					ui.Text(c, l.Text).Font("monospace").FontSize(12).TextColor(col)
				}
			})
		})
		ui.Row(c).Height(34).FillWidth().Padding(0, 12).Gap(6).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, host.User+"@"+host.Name+":~$").Font("monospace").FontSize(12).TextColor(p.Green)
			if ui.TextInput(c, &s.SSHTermInput).Placeholder("输入命令（生产主机仅允许只读白名单命令）").Grow(1).Label("SSH 终端输入").Submitted() {
				cmd := strings.TrimSpace(s.SSHTermInput)
				if cmd != "" {
					host.TermLines = append(host.TermLines, state.TermLine{Kind: "cmd", Text: "$ " + cmd})
					v := s.Policy.Decide(policy.ReadOnly, policy.Action{
						Kind:       policy.SSHExec,
						RawCommand: cmd,
						Resource:   policy.Resource{Kind: "ssh", Name: host.Name, Production: host.Prod},
					})
					if host.Prod && (v.Deny || v.Ask) {
						host.TermLines = append(host.TermLines, state.TermLine{Kind: "err", Text: "[Omni 生产保护] 已拦截非白名单命令: " + v.Reason})
					} else {
						host.TermLines = append(host.TermLines, state.TermLine{Kind: "dim", Text: "(ok) executed on " + host.Name})
					}
					s.SSHTermInput = ""
				}
			}
		})
	})
}

func renderSFTP(c *ui.Context, p theme.Palette, s *state.AppState, host *state.SSHHost, comp dock.Computed) {
	// Toolbar (.sf-bar)
	ui.Row(c).Height(34).FillWidth().Padding(0, 8).Gap(4).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
		if widgets.IconBtn(c, p, "arrow-left", "后退", 24, p.Tx2, false).Clicked() && s.SFTPHistIdx > 0 {
			s.SFTPHistIdx--
			s.SFTPPath = s.SFTPHistory[s.SFTPHistIdx]
		}
		if widgets.IconBtn(c, p, "arrow-right", "前进", 24, p.Tx2, false).Clicked() && s.SFTPHistIdx < len(s.SFTPHistory)-1 {
			s.SFTPHistIdx++
			s.SFTPPath = s.SFTPHistory[s.SFTPHistIdx]
		}
		if widgets.IconBtn(c, p, "corner-left-up", "返回上级目录", 24, p.Tx2, false).Clicked() {
			sftpNavigate(s, path.Dir(s.SFTPPath))
		}
		if widgets.IconBtn(c, p, "house", "快速目录 /opt/order-service", 24, p.Tx2, false).Clicked() {
			sftpNavigate(s, "/opt/order-service")
		}
		// Clickable / Editable Breadcrumb Path (F-SH-03)
		if s.SFTPPathEdit {
			ui.Row(c).Height(24).Padding(0, 6).Radius(6).Background(p.BgInput).Border(1, p.Accent).
				AlignItems(ui.Center).Gap(4).Grow(1).MinWidth(120).Children(func() {
				in := ui.TextInputBase(c, &s.SFTPPathDraft).AutoFocus().Font("monospace").FontSize(11.5).TextColor(p.Tx).Grow(1).Label("SFTP 路径输入")
				if in.Submitted() {
					target := strings.TrimSpace(s.SFTPPathDraft)
					s.SFTPPathEdit = false
					if target != "" {
						sftpNavigate(s, target)
					}
				}
				if widgets.IconBtn(c, p, "x", "取消编辑", 18, p.Tx3, false).Clicked() {
					s.SFTPPathEdit = false
				}
			})
		} else {
			pb := ui.ButtonBase(c).Height(24).Padding(0, 8).Radius(6).Background(p.BgInput).Border(1, p.Line).
				AlignItems(ui.Center).Gap(4).Grow(1).MinWidth(100).Cursor(ui.CursorPointer).Label("编辑 SFTP 路径")
			pb.Children(func() {
				widgets.Icon(c, "hard-drive", 12, p.Tx3)
				ui.Text(c, s.SFTPPath).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…")
			})
			if pb.Clicked() {
				s.SFTPPathDraft = s.SFTPPath
				s.SFTPPathEdit = true
			}
		}
		if !comp.IconOnlyHeaders {
			ui.Box(c).Width(115).Shrink(0).Children(func() {
				widgets.SearchBox(c, p, &s.SFTPFilter, "筛选…", 24)
			})
		}
		if widgets.IconBtn(c, p, "folder-plus", "新建文件夹", 24, p.Tx2, false).Clicked() {
			s.SFTPModal.MkdirName = ""
			s.Modal = state.ModalSFTPMkdir
		}
		if widgets.IconBtn(c, p, "download", "下载选中项", 24, p.Tx2, false).Clicked() {
			sftpDownloadSelected(s, host)
		}
		if widgets.IconBtn(c, p, "upload", i18n.L("上传文件到远端", "Upload File"), 24, p.Tx2, false).Clicked() {
			doUpload := func() {
				s.SFTPFS[s.SFTPPath] = append(s.SFTPFS[s.SFTPPath], state.SFTPEntry{
					Name: "order-service-patch.tar.gz", Size: 4194304, ModTime: "刚刚", Octal: 0o644, Owner: host.User,
				})
				tr := &sshx.Transfer{ID: fmt.Sprintf("tx_%d", len(s.SFTPTxQueue.Items())+1), Host: host.Name, Up: true, Name: "order-service-patch.tar.gz", Remote: s.SFTPPath}
				tr.Size.Store(4194304)
				tr.Done.Store(4194304)
				tr.State.Store(int32(sshx.TransferDone))
				s.SFTPTxQueue.Enqueue(tr)
				s.Toast("ok", "上传完成并写入 ssh-audit.log")
			}
			if host.Prod {
				s.ProdConfirmTitle = "在生产主机 " + host.Name + " 上上传文件"
				s.ProdConfirmDesc = "即将上传文件到 " + s.SFTPPath + "，此操作将写入 ~/.omni/logs/ssh-audit.log 审计日志。"
				s.ProdConfirmFn = doUpload
				s.Modal = state.ModalConfirmProd
			} else {
				doUpload()
			}
		}
		if widgets.IconBtn(c, p, "eye", "显示/隐藏以 . 开头的文件", 24, p.Tx2, s.SFTPShowHidden).Clicked() {
			s.SFTPShowHidden = !s.SFTPShowHidden
		}
	})

	// SFTP File Table with responsive column hiding (F-SH-04/05)
	entries := append([]state.SFTPEntry{}, s.SFTPFS[s.SFTPPath]...)
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})

	showOwner := comp.IDEW > 560
	showPerm := comp.IDEW > 470
	showTime := comp.IDEW > 380

	ui.Scroll(c).Grow(1).FillWidth().Background(p.BgCode).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			// Table header
			ui.Row(c).Height(26).FillWidth().Padding(0, 10).Gap(8).Background(p.BgElev).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "名称").FontSize(11).FontWeight(600).TextColor(p.Tx3).Grow(1)
				ui.Text(c, "大小").FontSize(11).FontWeight(600).TextColor(p.Tx3).Width(70)
				if showTime {
					ui.Text(c, "修改时间").FontSize(11).FontWeight(600).TextColor(p.Tx3).Width(84)
				}
				if showPerm {
					ui.Text(c, "权限").FontSize(11).FontWeight(600).TextColor(p.Tx3).Width(84)
				}
				if showOwner {
					ui.Text(c, "所有者").FontSize(11).FontWeight(600).TextColor(p.Tx3).Width(74)
				}
			})

			// Parent dir ".."
			if s.SFTPPath != "/" {
				upRow := ui.ButtonBase(c).Height(25).FillWidth().Padding(0, 10).Gap(8).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).Label("返回上级 ..")
				if upRow.Hovered() {
					upRow.Background(p.BgHover)
				}
				upRow.Children(func() {
					widgets.Icon(c, "corner-left-up", 13, p.Tx3)
					ui.Text(c, "..").Font("monospace").FontSize(12).TextColor(p.Tx2).Grow(1)
				})
				if upRow.Clicked() {
					sftpNavigate(s, path.Dir(s.SFTPPath))
				}
			}

			fq := strings.ToLower(strings.TrimSpace(s.SFTPFilter))
			for _, ent := range entries {
				if !s.SFTPShowHidden && strings.HasPrefix(ent.Name, ".") {
					continue
				}
				if fq != "" && !strings.Contains(strings.ToLower(ent.Name), fq) {
					continue
				}
				e := ent
				sel := s.SFTPSelected[e.Name]
				row := ui.ButtonBase(c).Height(25).FillWidth().Padding(0, 10).Gap(8).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(e.Name)
				if sel {
					row.Background(p.AccentSoft)
				} else if row.Hovered() {
					row.Background(p.BgHover)
				}
				row.Children(func() {
					ic, icCol := "file-text", p.Tx3
					if e.IsLink {
						ic, icCol = "link", p.Cyan
					} else if e.IsDir {
						ic, icCol = "folder", p.FolderIcon
					}
					widgets.Icon(c, ic, 13.5, icCol)
					disp := e.Name
					if e.IsLink && e.Target != "" {
						disp += " → " + e.Target
					}
					ui.Text(c, disp).Font("monospace").FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
					sz := "—"
					if !e.IsDir {
						sz = sshx.FormatSize(e.Size)
					}
					ui.Text(c, sz).Font("monospace").FontSize(11).TextColor(p.Tx3).Width(70).SingleLine()
					if showTime {
						ui.Text(c, e.ModTime).FontSize(11).TextColor(p.Tx3).Width(84).SingleLine()
					}
					if showPerm {
						ui.Text(c, sshx.ModeToRWX(e.IsDir, e.IsLink, e.Octal)).Font("monospace").FontSize(11).TextColor(p.Tx3).Width(84).SingleLine()
					}
					if showOwner {
						ui.Text(c, e.Owner).Font("monospace").FontSize(11).TextColor(p.Tx3).Width(74).SingleLine()
					}
				})
				if row.Clicked() {
					s.SFTPSelected = map[string]bool{e.Name: true}
					if e.IsLink && e.Target != "" {
						sftpNavigate(s, e.Target)
					} else if e.IsDir {
						sftpNavigate(s, path.Join(s.SFTPPath, e.Name))
					} else {
						s.SFTPPreview = &e
						s.Modal = state.ModalSFTPPreview
					}
				}
				if row.RightClicked() {
					item := e
					s.SFTPSelected = map[string]bool{item.Name: true}
					openLbl := "只读预览"
					if item.IsDir || item.IsLink {
						openLbl = "进入目录"
					}
					s.OpenContextMenu(item.Name, []state.ContextMenuItem{
						{Icon: "eye", Label: openLbl, OnClick: func() {
							if item.IsLink && item.Target != "" {
								sftpNavigate(s, item.Target)
							} else if item.IsDir {
								sftpNavigate(s, path.Join(s.SFTPPath, item.Name))
							} else {
								s.SFTPPreview = &item
								s.Modal = state.ModalSFTPPreview
							}
						}},
						{Icon: "download", Label: "下载到本地", OnClick: func() {
							sftpDownloadEntry(s, host, item)
						}},
						{Icon: "terminal", Label: "在终端中 tail -f", Disabled: item.IsDir, OnClick: func() {
							full := path.Join(s.SFTPPath, item.Name)
							host.TermLines = append(host.TermLines,
								state.TermLine{Kind: "cmd", Text: "$ tail -f " + full},
								state.TermLine{Kind: "dim", Text: "2026-12-09 10:21:14 INFO refund.calc order=10293 delta=0.00"},
							)
							s.SSHTab = "term"
						}},
						{Icon: "sparkles", Label: "让 Agent 分析此文件/日志", Accent: true, OnClick: func() {
							full := path.Join(s.SFTPPath, item.Name)
							s.AddContext(agent.ContextRef{Kind: "ssh", Label: host.Name + ":" + full})
							s.DraftText = "请分析远程文件 " + full + " 的内容与异常信息"
							s.Layout.AgentCollapsed = false
							s.View = "thread"
						}},
						{Sep: true},
						{Icon: "pencil", Label: "重命名…", OnClick: func() {
							s.SFTPModal.RenameFrom = item.Name
							s.SFTPModal.RenameTo = item.Name
							s.Modal = state.ModalSFTPRename
						}},
						{Icon: "shield", Label: fmt.Sprintf("属性与权限 (chmod %s)…", sshx.FormatOctal(item.Octal)), OnClick: func() {
							copyItem := item
							s.SFTPChmodItem = &copyItem
							s.SFTPModal.ChmodName = item.Name
							s.SFTPModal.ChmodMode = item.Octal
							s.SFTPChmodOct = sshx.FormatOctal(item.Octal)
							s.Modal = state.ModalSFTPChmod
						}},
						{Icon: "trash-2", Label: "删除", Danger: true, OnClick: func() {
							doDel := func() {
								list := s.SFTPFS[s.SFTPPath]
								var kept []state.SFTPEntry
								for _, it := range list {
									if it.Name != item.Name {
										kept = append(kept, it)
									}
								}
								s.SFTPFS[s.SFTPPath] = kept
								s.Toast("warn", "已删除 "+path.Join(s.SFTPPath, item.Name))
							}
							if host.Prod {
								s.ProdConfirmTitle = "删除生产主机文件：" + item.Name
								s.ProdConfirmDesc = "即将从生产主机 " + host.Name + " 删除 " + path.Join(s.SFTPPath, item.Name) + "，操作不可恢复并写入审计日志。"
								s.ProdConfirmFn = doDel
								s.Modal = state.ModalConfirmProd
							} else {
								doDel()
							}
						}},
					})
				}
			}
		})
	})

	// Expandable SFTP Transfer Queue Drawer (F-SH-10)
	txs := s.SFTPTxQueue.Items()
	if s.SFTPTxOpen && len(txs) > 0 {
		ui.Column(c).MaxHeight(130).FillWidth().Background(p.BgElev).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
			ui.Row(c).Height(26).FillWidth().Padding(0, 10).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "arrow-up-down", 12, p.Accent)
				ui.Text(c, fmt.Sprintf("传输队列 (%d)", len(txs))).FontSize(11.5).FontWeight(600).TextColor(p.Tx).Grow(1)
				if widgets.IconBtn(c, p, "trash-2", i18n.L("清除已完成传输", "Clear Completed Transfers"), 20, p.Tx3, false).Clicked() {
					s.SFTPTxQueue.ClearCompleted()
				}
				if widgets.IconBtn(c, p, "chevron-down", "收起队列", 20, p.Tx3, false).Clicked() {
					s.SFTPTxOpen = false
				}
			})
			ui.Scroll(c).Grow(1).FillWidth().Padding(4, 10).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, tx := range txs {
						item := tx
						st := sshx.TransferState(item.State.Load())
						dir := "↓"
						if item.Up {
							dir = "↑"
						}
						pct := item.Percent()
						ui.Row(c).Height(24).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, dir+" "+item.Name).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
							ui.Box(c).Width(80).Height(5).Radius(3).Background(p.BgInput).Clip().Children(func() {
								ui.Box(c).Height(5).Width(80 * pct / 100).Background(p.Green)
							})
							ui.Text(c, st.String()).FontSize(11).TextColor(p.Tx3).Width(48)
							if st == sshx.TransferQueued || st == sshx.TransferRunning {
								if widgets.IconBtn(c, p, "x", "取消传输", 18, p.Red, false).Clicked() {
									item.Cancel()
								}
							}
						})
					}
				})
			})
		})
	}

	// SFTP Status Bar + Transfer Queue Summary (F-SH-10/13)
	ui.Row(c).Height(26).FillWidth().Padding(0, 10).Gap(8).Background(p.BgSide).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, fmt.Sprintf("%d 项", len(entries))).FontSize(11).TextColor(p.Tx3)
		if host.Prod {
			widgets.Chip(c, p, "shield-alert", "生产 · 写操作需确认", p.Red, p.Red.Alpha(0.12))
		}
		ui.Spacer(c)
		if len(txs) > 0 {
			if widgets.Btn(c, p, widgets.BtnGhost, 20, "arrow-up-down", fmt.Sprintf("传输队列 (%d)", len(txs)), "").Clicked() {
				s.SFTPTxOpen = !s.SFTPTxOpen
			}
		}
		ui.Text(c, host.User+"@"+host.Name+" · 剩余 "+host.DiskFree).FontSize(11).TextColor(p.Tx3).SingleLine()
	})
}

func sftpDownloadSelected(s *state.AppState, host *state.SSHHost) {
	for _, ent := range s.SFTPFS[s.SFTPPath] {
		if s.SFTPSelected[ent.Name] {
			sftpDownloadEntry(s, host, ent)
			return
		}
	}
	s.Toast("info", "请先选择要下载的文件")
}

func sftpDownloadEntry(s *state.AppState, host *state.SSHHost, ent state.SFTPEntry) {
	tr := &sshx.Transfer{
		ID: fmt.Sprintf("tx_%d", len(s.SFTPTxQueue.Items())+1), Host: host.Name,
		Up: false, Name: ent.Name, Remote: path.Join(s.SFTPPath, ent.Name),
	}
	sz := ent.Size
	if sz <= 0 {
		sz = 4096
	}
	tr.Size.Store(sz)
	tr.Done.Store(sz)
	tr.State.Store(int32(sshx.TransferDone))
	s.SFTPTxQueue.Enqueue(tr)
	s.SFTPTxOpen = true
	s.Toast("ok", "已下载 "+ent.Name+" 至 ~/Downloads")
}

func renderSSHForwards(c *ui.Context, p theme.Palette, s *state.AppState, host *state.SSHHost) {
	ui.Scroll(c).Grow(1).FillWidth().Padding(12).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			for i := range host.Forwards {
				f := &host.Forwards[i]
				ui.Row(c).FillWidth().Padding(8, 12).Radius(8).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(10).Children(func() {
					widgets.Tag(c, p, f.Kind, p.Accent, p.AccentLine, p.AccentWeak)
					ui.Text(c, f.Local+"  →  "+f.Remote).Font("monospace").FontSize(12).TextColor(p.Tx).Grow(1)
					stLbl, stCol := "未启动", p.Tx3
					if f.Active {
						stLbl, stCol = "活动", p.Green
					}
					widgets.Chip(c, p, "", stLbl, stCol, p.BgHover)
					f.Active = widgets.ToggleSwitch(c, p, f.Active, "切换端口转发")
				})
			}
		})
	})
}

func sftpNavigate(s *state.AppState, next string) {
	if next == "" {
		next = "/"
	}
	if _, ok := s.SFTPFS[next]; !ok {
		s.Toast("info", "目录 "+next+" 为空")
		return
	}
	s.SFTPPath = next
	s.SFTPHistory = append(s.SFTPHistory[:s.SFTPHistIdx+1], next)
	s.SFTPHistIdx = len(s.SFTPHistory) - 1
	s.SFTPSelected = map[string]bool{}
}

func activeSSHHost(s *state.AppState) *state.SSHHost {
	for _, h := range s.SSHHosts {
		if h.ID == s.SSHActiveID {
			return h
		}
	}
	if len(s.SSHHosts) > 0 {
		return s.SSHHosts[0]
	}
	return nil
}
