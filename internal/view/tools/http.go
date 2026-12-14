package tools

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"omni/internal/agent"
	"omni/internal/httpc"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/jsonview"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// HTTPView renders Tool Window 7: JetBrains .http Request Tree, Prefix & 5-Level Variable Resolver,
// Editor, and Tabbed Response Viewer (F-HT-01~19).
func HTTPView(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	proj := s.ActiveProject()
	env := activeHTTPEnv(s)

	ui.Column(c).Fill().Background(p.BgPanel).Children(func() {
		ToolHeader(c, p, s, comp, dock.ToolHTTP, "globe", i18n.L("HTTP 客户端", "HTTP Client"), "", func() {
			if widgets.IconBtn(c, p, "panel-left", i18n.L("显示/隐藏请求树", "Toggle Request Tree"), 24, p.Tx2, s.HTTPTreeOpen).Clicked() {
				s.HTTPTreeOpen = !s.HTTPTreeOpen
			}
			// Clickable .http File / Request Switcher Dropdown Pill
			if len(s.HTTPFiles) > 0 {
				fileLbl := filepath.Base(s.HTTPActiveFile)
				if fileLbl == "" || fileLbl == "." {
					fileLbl = i18n.L("选择请求文件", "Select .http")
				}
				fb := ui.ButtonBase(c).Height(24).Padding(0, 7).Radius(6).Background(p.BgElev).Border(1, p.Line2).
					AlignItems(ui.Center).Gap(4).Cursor(ui.CursorPointer).Label("切换 HTTP 文件")
				if s.Modal == state.ModalHTTPFilePicker {
					fb.Background(p.AccentSoft).Border(1, p.Accent)
				} else if fb.Hovered() {
					fb.Background(p.BgHover)
				}
				fb.Children(func() {
					widgets.Icon(c, "files", 12, p.Green)
					maxFileW := float32(130)
					if comp.IDEW < 760 {
						maxFileW = 92
					}
					ui.Text(c, fileLbl).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").MaxWidth(maxFileW)
					widgets.Icon(c, "chevron-down", 11.5, p.Tx3)
				})
				widgets.AttachTooltip(c, p, fb, i18n.L("下拉切换 .http 文件或请求", "Switch .http file or request"))
				if fb.Clicked() {
					if s.Modal == state.ModalHTTPFilePicker {
						s.Modal = state.ModalNone
					} else {
						s.PopupAnchored = false
						s.Modal = state.ModalHTTPFilePicker
					}
				}
			}
			// Environment switcher dropdown pill (red border on prod)
			envBorder := p.Line2
			envBg := p.BgElev
			if env.Production {
				envBorder = p.Red.Alpha(0.5)
				envBg = p.Red.Alpha(0.10)
			}
			if s.Modal == state.ModalHTTPEnvPicker {
				envBorder = p.Accent
				envBg = p.AccentSoft
			}
			eb := ui.ButtonBase(c).Height(24).Padding(0, 8).Radius(6).Background(envBg).Border(1, envBorder).
				AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("切换 HTTP 环境")
			if eb.Hovered() && s.Modal != state.ModalHTTPEnvPicker {
				eb.Background(p.BgHover)
			}
			eb.Children(func() {
				ui.Box(c).Size(7, 7).Radius(3.5).Background(ui.Hex(env.Color)).Shrink(0)
				ui.Text(c, env.Name).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine()
				if !comp.IconOnlyHeaders && comp.IDEW >= 820 && env.Prefix != "" {
					ui.Text(c, env.Prefix).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").MaxWidth(140)
				}
				widgets.Icon(c, "chevron-down", 12, p.Tx3)
			})
			widgets.AttachTooltip(c, p, eb, i18n.L("下拉选择 HTTP 运行环境", "Select HTTP environment"))
			if eb.Clicked() {
				if s.Modal == state.ModalHTTPEnvPicker {
					s.Modal = state.ModalNone
				} else {
					s.PopupAnchored = false
					s.Modal = state.ModalHTTPEnvPicker
				}
			}

			if widgets.IconBtn(c, p, "braces", i18n.L("管理 HTTP 环境变量", "Manage HTTP Variables"), 24, p.Tx2, false).Clicked() {
				s.HTTPEnvMgrTab = s.HTTPActiveEnv
				s.Modal = state.ModalHTTPEnvMgr
			}
			if widgets.IconBtn(c, p, "list-video", i18n.L("全部运行", "Run All Requests"), 24, p.Tx2, false).Clicked() {
				runAllHTTPRequests(s, proj, env)
			}
			if widgets.IconBtn(c, p, "play", i18n.L("发送当前 HTTP 请求", "Send Active Request"), 24, p.Green, false).Clicked() {
				sendActiveHTTPRequest(s, proj, env, s.HTTPActiveReqIdx)
			}
		})

		if len(s.HTTPFiles) == 0 {
			ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Padding(24).Children(func() {
				widgets.Icon(c, "globe", 28, p.Tx3)
				ui.Text(c, i18n.L("暂无 .http 请求文件", "No .http Request Files")).FontSize(14).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("兼容 JetBrains HTTP Client 语法，支持五级变量与响应脚本", "JetBrains .http syntax with 5-level variables & response scripts")).FontSize(12).TextColor(p.Tx3)
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", i18n.L("新建 .http 文件", "New .http File"), "").Clicked() {
					s.NewHTTPFileName = "api/requests.http"
					s.Modal = state.ModalNewHTTPFile
				}
			})
			return
		}

		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left Request File Tree (.http-side)
			if s.HTTPTreeOpen && comp.IDEW >= 420 {
				renderHTTPFileTree(c, p, s, proj, env)
			}

			// Right Split: .http Editor + Response Pane
			ui.Column(c).Grow(1).FillHeight().Children(func() {
				// Top: Parsed request quick-bar + native .http editor
				content := ""
				if proj != nil {
					content, _ = proj.ReadFile(s.HTTPActiveFile)
				}
				parsed := httpc.Parse(s.HTTPActiveFile, content)
				resolver := makeHTTPResolver(s, parsed, env)

				// Request pills bar with resolved prefix preview
				ui.Row(c).Height(32).FillWidth().Padding(0, 10).Gap(6).Background(p.BgSide).
					BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					for i, req := range parsed.Requests {
						idx := i
						r := req
						res := resolver.Resolve(r)
						if widgets.Btn(c, p, widgets.BtnDefault, 22, "play", r.Method+" "+r.Name, "").Clicked() {
							sendActiveHTTPRequest(s, proj, env, idx)
						}
						if len(res.Missing) > 0 {
							widgets.Chip(c, p, "triangle-alert", "缺变量 "+strings.Join(res.Missing, ","), p.Yellow, p.Yellow.Alpha(0.15))
						}
					}
					ui.Spacer(c)
					if env.Prefix != "" {
						widgets.Tag(c, p, "前缀 "+env.Prefix, p.Tx3, p.Line, p.BgInput)
					}
				})

				// .http native code editor (top half)
				if proj != nil {
					ed := s.EnsureEditorState(proj.ID, s.HTTPActiveFile)
					if ed != nil {
						ed.Theme = p.EditorTheme()
						ed.Font = ui.Font{Size: 12}
						ed.LineHeight = 1.55
						httpEd := ed
						httpFile := s.HTTPActiveFile
						ed.OnCompletion = func(req editor.CompletionRequest) {
							if httpEd == nil || httpEd.Buffer == nil {
								return
							}
							start, items := s.ResolveEditorCompletions(httpFile, httpEd.Buffer.String(), req)
							httpEd.ShowCompletions(start, items)
						}
						ui.Box(c).Height(190).FillWidth().BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Shrink(0).Children(func() {
							editor.View(c, ed).Fill()
						})
					}
				}

				// Bottom: Response Viewer (Body / Headers / Request masked / Timeline)
				renderHTTPResponse(c, p, s, parsed, resolver, env)
			})
		})
	})
}

func renderHTTPFileTree(c *ui.Context, p theme.Palette, s *state.AppState, proj *state.Project, env httpc.Environment) {
	ui.Column(c).Width(210).FillHeight().BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
		ui.Row(c).Height(30).FillWidth().Padding(0, 6).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			s.HTTPTreeMode = widgets.Segmented(c, p, s.HTTPTreeMode, 20, []widgets.SegItem{
				{ID: "dir", Icon: "folder-tree", Label: "目录"},
				{ID: "file", Icon: "files", Label: "文件"},
			}, false)
			ui.Spacer(c)
			if widgets.IconBtn(c, p, "plus", "新建 .http 文件", 20, p.Tx2, false).Clicked() {
				s.NewHTTPFileName = "api/new-endpoint.http"
				s.Modal = state.ModalNewHTTPFile
			}
		})
		ui.Box(c).Padding(6).Shrink(0).Children(func() {
			widgets.SearchBox(c, p, &s.HTTPFilter, "筛选文件、请求或 URL", 24)
		})

		q := strings.ToLower(strings.TrimSpace(s.HTTPFilter))
		totalReqs := 0
		ui.Scroll(c).Grow(1).FillWidth().Padding(0, 6, 8, 6).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				for _, fp := range s.HTTPFiles {
					filePath := fp
					src := ""
					if proj != nil {
						src, _ = proj.ReadFile(filePath)
					}
					pf := httpc.Parse(filePath, src)
					totalReqs += len(pf.Requests)
					selFile := s.HTTPActiveFile == filePath

					fRow := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 6).Radius(5).
						AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(filePath)
					if selFile {
						fRow.Background(p.AccentSoft)
					} else if fRow.Hovered() {
						fRow.Background(p.BgHover)
					}
					fRow.Children(func() {
						widgets.Icon(c, "globe", 13, p.Green)
						ui.Text(c, filepath.Base(filePath)).FontSize(12).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
						ui.Text(c, fmt.Sprint(len(pf.Requests))).FontSize(10.5).TextColor(p.Tx3).SingleLine()
					})
					if fRow.Clicked() {
						s.HTTPActiveFile = filePath
					}

					for i, req := range pf.Requests {
						idx := i
						r := req
						if q != "" && !strings.Contains(strings.ToLower(filePath+" "+r.Name+" "+r.RawURL), q) {
							continue
						}
						rRow := ui.ButtonBase(c).Height(23).FillWidth().Padding(0, 4, 0, 16).Radius(4).
							AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(r.Name)
						if rRow.Hovered() {
							rRow.Background(p.BgHover)
						}
						rRow.Children(func() {
							mCol := methodColor(p, r.Method)
							ui.Text(c, shortMethod(r.Method)).Font("monospace").FontSize(10).FontWeight(700).TextColor(mCol).Width(28)
							ui.Text(c, r.Name).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
							if code, ok := s.HTTPReqStatus[fmt.Sprintf("%s#%d", filePath, idx)]; ok {
								sc := p.Green
								if code >= 400 {
									sc = p.Red
								}
								ui.Text(c, fmt.Sprint(code)).Font("monospace").FontSize(10.5).TextColor(sc).SingleLine()
							}
						})
						if rRow.Clicked() {
							s.HTTPActiveFile = filePath
							sendActiveHTTPRequest(s, proj, env, idx)
						}
					}
				}
			})
		})
		ui.Row(c).Height(24).FillWidth().Padding(0, 8).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, fmt.Sprintf("%d 个文件 · %d 个请求", len(s.HTTPFiles), totalReqs)).FontSize(11).TextColor(p.Tx3)
		})
	})
}

func renderHTTPResponse(c *ui.Context, p theme.Palette, s *state.AppState, parsed httpc.ParsedFile, resolver httpc.Resolver, env httpc.Environment) {
	proj := s.ActiveProject()
	resp := s.HTTPResponses[s.HTTPActiveFile]
	ui.Column(c).Grow(1).FillWidth().Background(p.BgCode).Children(func() {
		// Unresolved Variables Guided Error Panel (PRD F-HT-08)
		if len(s.HTTPMissingVars) > 0 {
			ui.Column(c).Grow(1).FillWidth().Padding(16).Gap(10).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					widgets.Icon(c, "triangle-alert", 18, p.Yellow)
					ui.Text(c, "存在未解析变量，已阻止发送请求").FontSize(13.5).FontWeight(600).TextColor(p.Yellow)
				})
				ui.Text(c, "以下变量在五级作用域中均未找到值："+strings.Join(s.HTTPMissingVars, "、")).FontSize(12.5).TextColor(p.Tx2)
				ui.Row(c).Gap(8).Wrap().Children(func() {
					if s.HTTPMissingProducer != "" && s.HTTPMissingProdIdx >= 0 {
						if widgets.Btn(c, p, widgets.BtnPrimary, 26, "play", "先运行「"+s.HTTPMissingProducer+"」", "").Clicked() {
							s.HTTPMissingVars = nil
							sendActiveHTTPRequest(s, proj, env, s.HTTPMissingProdIdx)
						}
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "braces", "打开环境变量管理", "").Clicked() {
						s.HTTPEnvMgrTab = s.HTTPActiveEnv
						s.Modal = state.ModalHTTPEnvMgr
					}
				})
			})
			return
		}
		if resp == nil {
			ui.Column(c).Grow(1).Center().Gap(6).Padding(16).Children(func() {
				ui.Text(c, "环境："+env.Name+" · 前缀 "+env.Prefix).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, "点击上方「发送」「全部运行」或左侧请求行执行请求，支持五级变量与响应脚本").FontSize(12).TextColor(p.Tx3)
			})
			return
		}

		// Response Header Bar
		ui.Row(c).Height(34).FillWidth().Padding(0, 10).Gap(8).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			stCol := p.Green
			if resp.Status >= 400 {
				stCol = p.Red
			}
			widgets.Chip(c, p, "", resp.StatusText, stCol, stCol.Alpha(0.14))
			ui.Text(c, fmt.Sprintf("%d ms · %d B", resp.DurationMs, resp.SizeBytes)).Font("monospace").FontSize(11.5).TextColor(p.Tx3)
			s.HTTPRespTab = widgets.Segmented(c, p, s.HTTPRespTab, 20, []widgets.SegItem{
				{ID: "body", Label: "响应体"},
				{ID: "headers", Label: "响应头"},
				{ID: "req", Label: "请求"},
				{ID: "timeline", Label: "时间线"},
			}, false)
			ui.Spacer(c)
			if widgets.IconBtn(c, p, "terminal", i18n.L("复制为 cURL", "Copy as cURL"), 22, p.Tx2, false).Clicked() {
				reqIdx := s.HTTPActiveReqIdx
				if reqIdx < 0 || reqIdx >= len(parsed.Requests) {
					reqIdx = 0
				}
				if len(parsed.Requests) > 0 {
					res := resolver.Resolve(parsed.Requests[reqIdx])
					curl := buildMaskedCURL(res)
					c.WriteClipboard(curl)
					s.Toast("ok", "已复制 cURL 命令（机密变量已掩码）")
				}
			}
			if strings.HasPrefix(strings.TrimSpace(resp.Body), "{") || strings.HasPrefix(strings.TrimSpace(resp.Body), "[") {
				if widgets.IconBtn(c, p, "braces", i18n.L("在 JSON 查看器中展开", "Expand in JSON Viewer"), 22, p.Tx2, false).Clicked() {
					jsonview.OpenFromHTTP(s, "HTTP 响应 · "+s.HTTPActiveFile, resp.Body)
				}
			}
			if widgets.IconBtn(c, p, "sparkles", i18n.L("交给 Agent 分析响应", "Ask Agent to Analyze Response"), 22, p.Accent, false).Clicked() {
				s.AddContext(agent.ContextRef{Kind: "http", Label: s.HTTPActiveFile + " · " + resp.StatusText})
				testPrompt := i18n.L("根据这个接口响应生成自动化接口测试（已掩码机密）", "Generate API tests for this HTTP response (secrets masked)")
				if pr := s.ActiveProject(); pr != nil {
					switch strings.ToLower(pr.LangID) {
					case "java":
						testPrompt = "根据这个接口响应生成 JUnit / MockMvc 接口测试（已掩码机密）"
					case "go":
						testPrompt = "根据这个接口响应生成 Go 表驱动接口测试（已掩码机密）"
					case "ts":
						testPrompt = "根据这个接口响应生成 TypeScript Vitest/Jest 接口测试（已掩码机密）"
					case "python":
						testPrompt = "根据这个接口响应生成 pytest 接口测试（已掩码机密）"
					}
				}
				s.DraftText = testPrompt
				s.Layout.AgentCollapsed = false
				s.View = "thread"
			}
		})

		ui.Scroll(c).Grow(1).FillWidth().Padding(10, 12).Children(func() {
			switch s.HTTPRespTab {
			case "headers":
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, h := range resp.Headers {
						ui.Row(c).Gap(10).Children(func() {
							ui.Text(c, h[0]+":").Font("monospace").FontSize(12).TextColor(p.SynField).Width(160)
							ui.Text(c, h[1]).Font("monospace").FontSize(12).TextColor(p.Tx)
						})
					}
				})
			case "req":
				if len(parsed.Requests) > 0 {
					res := resolver.Resolve(parsed.Requests[0])
					ui.Column(c).FillWidth().Gap(4).Children(func() {
						ui.Text(c, res.Method+" "+res.MaskedURL).Font("monospace").FontSize(12).TextColor(p.Accent)
						for _, h := range res.MaskedHeaders {
							ui.Text(c, h[0]+": "+h[1]).Font("monospace").FontSize(11.5).TextColor(p.Tx2)
						}
						if res.MaskedBody != "" {
							ui.Text(c, "\n"+res.MaskedBody).Font("monospace").FontSize(11.5).TextColor(p.CodeTx)
						}
					})
				}
			case "timeline":
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					for _, phase := range [][2]string{{"DNS 解析", "4 ms"}, {"TCP / TLS 握手", "11 ms"}, {"发送请求", "2 ms"}, {"等待首字节 (TTFB)", "21 ms"}, {"接收响应体", "4 ms"}} {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Text(c, phase[0]).FontSize(12).TextColor(p.Tx2).Width(140)
							ui.Box(c).Height(6).Width(120).Radius(3).Background(p.AccentSoft)
							ui.Text(c, phase[1]).Font("monospace").FontSize(11.5).TextColor(p.Tx3)
						})
					}
				})
			default:
				ui.Text(c, resp.Body).Font("monospace").FontSize(12).TextColor(p.CodeTx)
			}
		})
	})
}

func activeHTTPEnv(s *state.AppState) httpc.Environment {
	for _, e := range s.HTTPEnvs {
		if e.Name == s.HTTPActiveEnv {
			return e
		}
	}
	if len(s.HTTPEnvs) > 0 {
		return s.HTTPEnvs[0]
	}
	return httpc.Environment{Name: "dev", Color: "#6f8cff"}
}

func makeHTTPResolver(s *state.AppState, pf httpc.ParsedFile, env httpc.Environment) httpc.Resolver {
	return httpc.Resolver{
		Runtime:          s.HTTPRuntime,
		RuntimeProducers: s.HTTPRuntimeSrc,
		File:             pf.FileVars,
		Env:              env,
		Shared:           s.HTTPSharedVars,
	}
}

func runAllHTTPRequests(s *state.AppState, proj *state.Project, env httpc.Environment) {
	if proj == nil {
		return
	}
	rawHTTP, _ := proj.ReadFile(s.HTTPActiveFile)
	pf := httpc.Parse(s.HTTPActiveFile, rawHTTP)
	if len(pf.Requests) == 0 {
		return
	}
	if env.Production {
		s.ProdConfirmTitle = "在生产环境批量运行全部请求"
		s.ProdConfirmDesc = fmt.Sprintf("即将按顺序运行 %s 中的 %d 个请求（包含非 GET 请求），确认继续？", s.HTTPActiveFile, len(pf.Requests))
		s.ProdConfirmFn = func() {
			for i := range pf.Requests {
				execSingleHTTP(s, proj, pf, env, i)
			}
			s.Toast("ok", fmt.Sprintf("已按顺序运行 %d 个请求", len(pf.Requests)))
		}
		s.Modal = state.ModalConfirmProd
		return
	}
	for i := range pf.Requests {
		execSingleHTTP(s, proj, pf, env, i)
	}
	s.Toast("ok", fmt.Sprintf("已按顺序运行 %d 个请求（响应脚本变量已自动传递）", len(pf.Requests)))
}

func sendActiveHTTPRequest(s *state.AppState, proj *state.Project, env httpc.Environment, idx int) {
	if proj == nil {
		return
	}
	rawHTTP, _ := proj.ReadFile(s.HTTPActiveFile)
	pf := httpc.Parse(s.HTTPActiveFile, rawHTTP)
	if idx < 0 || idx >= len(pf.Requests) {
		return
	}
	s.HTTPActiveReqIdx = idx
	req := pf.Requests[idx]
	resolver := makeHTTPResolver(s, pf, env)
	res := resolver.Resolve(req)
	if len(res.Missing) > 0 {
		s.HTTPMissingVars = res.Missing
		s.HTTPMissingProducer = ""
		s.HTTPMissingProdIdx = -1
		// Find producer request in the same .http file whose script sets any missing variable (PRD F-HT-08)
		for pi, pr := range pf.Requests {
			if pi == idx || pr.Script == "" {
				continue
			}
			for _, mv := range res.Missing {
				if strings.Contains(pr.Script, `"`+mv+`"`) || strings.Contains(pr.Script, `'`+mv+`'`) {
					s.HTTPMissingProducer = pr.Name
					s.HTTPMissingProdIdx = pi
					break
				}
			}
			if s.HTTPMissingProducer != "" {
				break
			}
		}
		s.Toast("warn", "存在未定义变量，已拦截发送: "+strings.Join(res.Missing, ", "))
		return
	}
	s.HTTPMissingVars = nil
	if env.Production && req.Method != "GET" {
		s.ProdConfirmTitle = "在生产环境发送非 GET 请求"
		s.ProdConfirmDesc = fmt.Sprintf("即将向生产环境发送 %s %s（机密已掩码），确认继续？", req.Method, res.MaskedURL)
		s.ProdConfirmFn = func() { execSingleHTTP(s, proj, pf, env, idx) }
		s.Modal = state.ModalConfirmProd
		return
	}
	execSingleHTTP(s, proj, pf, env, idx)
}

func execSingleHTTP(s *state.AppState, proj *state.Project, pf httpc.ParsedFile, env httpc.Environment, idx int) {
	if idx < 0 || idx >= len(pf.Requests) {
		return
	}
	req := pf.Requests[idx]
	resolver := makeHTTPResolver(s, pf, env)
	res := resolver.Resolve(req)
	if len(res.Missing) > 0 {
		return
	}
	status, text, body := 200, "200 OK", "{\n  \"refund_id\": \"rf_90822\",\n  \"order_id\": \"10293\",\n  \"amount_cents\": 67,\n  \"status\": \"SUCCEEDED\"\n}"
	if req.Method == "DELETE" {
		status, text, body = 409, "409 Conflict", "{\n  \"error\": \"REFUND_ALREADY_SETTLED\",\n  \"message\": \"该退款单已进入清算，无法取消\"\n}"
	}
	setVars := httpc.ExtractScriptVars(req.Script, []byte(body))
	for k, v := range setVars {
		s.HTTPRuntime[k] = v
		s.HTTPRuntimeSrc[k] = req.Name
	}
	s.HTTPResponses[s.HTTPActiveFile] = &httpc.Response{
		Status: status, StatusText: text, DurationMs: 36, SizeBytes: len(body),
		Headers: [][2]string{{"Content-Type", "application/json"}, {"X-Env", env.Name}},
		Body:    body, SetVars: setVars,
	}
	s.HTTPReqStatus[fmt.Sprintf("%s#%d", s.HTTPActiveFile, idx)] = status
	s.Toast("ok", fmt.Sprintf("%s %s → %s", req.Method, res.MaskedURL, text))
}

func buildMaskedCURL(res httpc.ResolvedRequest) string {
	var b strings.Builder
	b.WriteString("curl -X ")
	b.WriteString(res.Method)
	b.WriteString(" '")
	b.WriteString(res.MaskedURL)
	b.WriteString("'")
	for _, h := range res.MaskedHeaders {
		b.WriteString(fmt.Sprintf(" \\\n  -H '%s: %s'", h[0], h[1]))
	}
	if strings.TrimSpace(res.MaskedBody) != "" {
		b.WriteString(" \\\n  -d '")
		b.WriteString(strings.ReplaceAll(strings.TrimSpace(res.MaskedBody), "\n", " "))
		b.WriteString("'")
	}
	return b.String()
}

func methodColor(p theme.Palette, m string) ui.Color {
	switch m {
	case "GET":
		return p.Green
	case "POST":
		return p.Orange
	case "PUT":
		return p.Accent
	case "PATCH":
		return p.Purple
	case "DELETE":
		return p.Red
	default:
		return p.Tx2
	}
}

func shortMethod(m string) string {
	if m == "DELETE" {
		return "DEL"
	}
	return m
}
