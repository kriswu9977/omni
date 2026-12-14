package overlays

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"omni/internal/httpc"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// httpEnvPickerModal renders an anchored dropdown menu right beneath the HTTP Client environment pill
// so users can select any environment (dev / staging / prod / custom) directly instead of blind cycling.
func httpEnvPickerModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 320, 0, 380, i18n.L("切换 HTTP 环境", "Switch HTTP Environment"), func() {
		ui.Column(c).FillWidth().Children(func() {
			// Header
			ui.Row(c).Height(34).FillWidth().Padding(0, 12).Gap(6).Background(p.BgElev).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Icon(c, "globe", 13.5, p.Accent)
				ui.Text(c, i18n.L("选择 HTTP 环境", "Select HTTP Environment")).FontSize(12.5).FontWeight(600).TextColor(p.Tx).Grow(1)
				ui.Text(c, fmt.Sprintf("%d", len(s.HTTPEnvs))).Font("monospace").FontSize(11).TextColor(p.Tx3)
			})

			// Environment list
			ui.Scroll(c).MaxHeight(240).FillWidth().Padding(6).Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					for _, env := range s.HTTPEnvs {
						e := env
						active := e.Name == s.HTTPActiveEnv
						row := ui.ButtonBase(c).MinHeight(38).FillWidth().Padding(6, 10).Radius(7).
							AlignItems(ui.Center).Justify(ui.Start).Gap(8).Cursor(ui.CursorPointer).Label("选择环境 " + e.Name)
						if active {
							row.Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.45))
						} else if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							dotCol := p.Accent
							if e.Color != "" {
								dotCol = ui.Hex(e.Color)
							}
							ui.Box(c).Size(8, 8).Radius(4).Background(dotCol).Shrink(0)
							ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
								ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
									ui.Text(c, e.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine()
									if e.Production {
										widgets.Chip(c, p, "", i18n.L("生产", "PROD"), p.Red, p.Red.Alpha(0.14))
									}
									if len(e.Vars) > 0 {
										ui.Text(c, fmt.Sprintf(i18n.L("%d 变量", "%d vars"), len(e.Vars))).FontSize(10.5).TextColor(p.Tx3).SingleLine()
									}
								})
								prefix := e.Prefix
								if prefix == "" {
									prefix = i18n.L("（未设置默认前缀）", "(no base URL prefix)")
								}
								ui.Text(c, prefix).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
							})
							if active {
								widgets.Icon(c, "check", 14, p.Accent)
							}
						})
						if row.Clicked() {
							s.HTTPActiveEnv = e.Name
							s.HTTPMissingVars = nil
							s.Modal = state.ModalNone
							s.Toast("ok", i18n.L("已切换 HTTP 环境为 ", "Switched HTTP environment to ")+e.Name)
						}
					}
				})
			})

			// Footer actions: Quick add env + Manage all envs/vars
			ui.Column(c).FillWidth().Padding(6).Gap(3).Background(p.BgSide).
				BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
				addRow := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).
					AlignItems(ui.Center).Justify(ui.Start).Gap(7).Cursor(ui.CursorPointer).Label("新建 HTTP 环境")
				if addRow.Hovered() {
					addRow.Background(p.BgHover)
				}
				addRow.Children(func() {
					widgets.Icon(c, "plus", 13, p.Accent)
					ui.Text(c, i18n.L("新建环境…", "New Environment…")).FontSize(12).TextColor(p.Tx)
				})
				if addRow.Clicked() {
					name := fmt.Sprintf("env-%d", len(s.HTTPEnvs)+1)
					s.HTTPEnvs = append(s.HTTPEnvs, httpc.Environment{
						Name:   name,
						Color:  "#a682ff",
						Prefix: "http://localhost:8080",
						Vars:   map[string]httpc.VarValue{},
					})
					s.HTTPActiveEnv = name
					s.HTTPEnvMgrTab = name
					s.Modal = state.ModalHTTPEnvMgr
				}

				mgrRow := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).
					AlignItems(ui.Center).Justify(ui.Start).Gap(7).Cursor(ui.CursorPointer).Label("管理 HTTP 环境与变量")
				if mgrRow.Hovered() {
					mgrRow.Background(p.BgHover)
				}
				mgrRow.Children(func() {
					widgets.Icon(c, "braces", 13, p.Tx2)
					ui.Text(c, i18n.L("管理环境与五级变量…", "Manage Environments & Variables…")).FontSize(12).TextColor(p.Tx2)
				})
				if mgrRow.Clicked() {
					s.HTTPEnvMgrTab = s.HTTPActiveEnv
					s.Modal = state.ModalHTTPEnvMgr
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

// httpFilePickerModal renders an anchored dropdown for switching between .http request files
// and jumping directly to any parsed request even when the left file tree is collapsed.
func httpFilePickerModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	proj := s.ActiveProject()
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 340, 0, 400, i18n.L("切换 HTTP 文件与请求", "Switch .http File / Request"), func() {
		ui.Column(c).FillWidth().Children(func() {
			ui.Row(c).Height(34).FillWidth().Padding(0, 12).Gap(6).Background(p.BgElev).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Icon(c, "files", 13.5, p.Green)
				ui.Text(c, i18n.L("选择 .http 文件或请求", "Select .http File or Request")).FontSize(12.5).FontWeight(600).TextColor(p.Tx).Grow(1)
				ui.Text(c, fmt.Sprintf("%d", len(s.HTTPFiles))).Font("monospace").FontSize(11).TextColor(p.Tx3)
			})

			ui.Scroll(c).MaxHeight(290).FillWidth().Padding(6).Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					for _, fp := range s.HTTPFiles {
						filePath := fp
						src := ""
						if proj != nil {
							src, _ = proj.ReadFile(filePath)
						}
						pf := httpc.Parse(filePath, src)
						activeFile := filePath == s.HTTPActiveFile
						fRow := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 8).Radius(6).
							AlignItems(ui.Center).Justify(ui.Start).Gap(7).Cursor(ui.CursorPointer).Label("选择文件 " + filePath)
						if activeFile {
							fRow.Background(p.AccentSoft)
						} else if fRow.Hovered() {
							fRow.Background(p.BgHover)
						}
						fRow.Children(func() {
							widgets.Icon(c, "globe", 13, p.Green)
							ui.Text(c, filepath.Base(filePath)).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
							ui.Text(c, filePath).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
							ui.Text(c, fmt.Sprintf("%d", len(pf.Requests))).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine()
							if activeFile {
								widgets.Icon(c, "check", 13, p.Accent)
							}
						})
						if fRow.Clicked() {
							s.HTTPActiveFile = filePath
							s.HTTPActiveReqIdx = 0
							s.Modal = state.ModalNone
						}

						for i, req := range pf.Requests {
							idx := i
							r := req
							selReq := activeFile && s.HTTPActiveReqIdx == idx
							rRow := ui.ButtonBase(c).Height(25).FillWidth().Padding(0, 8, 0, 22).Radius(5).
								AlignItems(ui.Center).Justify(ui.Start).Gap(6).Cursor(ui.CursorPointer).Label(r.Method + " " + r.Name)
							if selReq {
								rRow.Background(p.BgActive)
							} else if rRow.Hovered() {
								rRow.Background(p.BgHover)
							}
							rRow.Children(func() {
								ui.Text(c, r.Method).Font("monospace").FontSize(10).FontWeight(700).TextColor(p.Accent).Width(38)
								ui.Text(c, r.Name).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
							})
							if rRow.Clicked() {
								s.HTTPActiveFile = filePath
								s.HTTPActiveReqIdx = idx
								s.Modal = state.ModalNone
							}
						}
					}
				})
			})

			ui.Row(c).FillWidth().Padding(6).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
				addFile := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).
					AlignItems(ui.Center).Justify(ui.Start).Gap(7).Cursor(ui.CursorPointer).Label("新建 .http 文件")
				if addFile.Hovered() {
					addFile.Background(p.BgHover)
				}
				addFile.Children(func() {
					widgets.Icon(c, "plus", 13, p.Accent)
					ui.Text(c, i18n.L("新建 .http 请求文件…", "New .http Request File…")).FontSize(12).TextColor(p.Tx)
				})
				if addFile.Clicked() {
					s.NewHTTPFileName = "api/requests-2.http"
					s.Modal = state.ModalNewHTTPFile
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}
