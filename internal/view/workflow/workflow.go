package wfview

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workflow"
)

const (
	wfNodeW float32 = 220
	wfNodeH float32 = 74
)

// View renders the native GPU Workflow DAG Canvas + Palette + Interactive Dragging/Wiring + Rich Inspector.
func View(c *ui.Context, p theme.Palette, s *state.AppState) {
	if s.WfZoom <= 0 {
		s.WfZoom = 1.0
	}
	wf := activeWorkflow(s)
	if wf == nil || s.WfShowHub {
		renderWorkflowHub(c, p, s)
		if s.WfGalleryOpen {
			renderTemplateGallery(c, p, s)
		}
		return
	}

	// Ensure Agent nodes always have valid provider/model defaults for display
	for i := range wf.Nodes {
		if wf.Nodes[i].Type == "agent" {
			if wf.Nodes[i].Provider == "" {
				wf.Nodes[i].Provider = s.ActiveProv
			}
			if wf.Nodes[i].Model == "" {
				wf.Nodes[i].Model = s.ActiveModel
			}
			if wf.Nodes[i].Effort == "" {
				wf.Nodes[i].Effort = "高"
			}
		}
	}

	linkedAutos := s.AutomationsForWorkflow(wf.ID)

	ui.Column(c).Fill().Background(p.Bg).Children(func() {
		// Header (.view-head.wf-head)
		ui.Row(c).MinHeight(54).FillWidth().Padding(0, 14).Gap(6).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			// Context-aware Back button (returns to Automations if opened from there, otherwise to Workflow Hub overview)
			backTip := i18n.L("返回工作流列表", "Back to Workflow Hub")
			if s.WfReturnView == "automations" {
				backTip = i18n.L("返回自动化", "Back to Automations")
			}
			if widgets.IconBtn(c, p, "arrow-left", backTip, 28, p.Tx2, false).Clicked() {
				if s.WfReturnView == "automations" {
					s.LeaveWorkflowView()
				} else {
					s.WfShowHub = true
				}
			}
			widgets.VSep(c, p, 16)

			// Workflow switcher tabs
			for _, w := range s.Workflows {
				item := w
				active := item.ID == wf.ID
				b := ui.ButtonBase(c).Height(28).Padding(0, 10).Radius(7).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(item.Name)
				fg := p.Tx2
				if active {
					b.Background(p.BgActive)
					fg = p.Tx
				} else if b.Hovered() {
					b.Background(p.BgHover)
					fg = p.Tx
				}
				b.Children(func() {
					widgets.Icon(c, "workflow", 13.5, p.Accent)
					ui.Text(c, item.Name).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
				})
				if b.Clicked() {
					s.ActiveWfID = item.ID
					s.WfSelectedID = ""
					s.WfSelectedEdge = -1
					s.WfConnectFrom = ""
				}
			}

			// + New workflow menu button & Template Gallery button
			if widgets.IconBtn(c, p, "plus", i18n.L("新建工作流（空白或快捷模板）", "New Workflow (Blank or Template)"), 26, p.Tx2, false).Clicked() {
				s.OpenContextMenu(i18n.L("新建工作流", "New Workflow"), []state.ContextMenuItem{
					{Icon: "clapperboard", Label: i18n.L("AI 短剧全流程制作", "AI Short Drama Production"), Accent: true, OnClick: func() {
						w := s.CreateWorkflow("ai_short_drama")
						fitWorkflowCanvas(s, w)
					}},
					{Icon: "sparkles", Label: i18n.L("爆款内容多平台改编分发", "Multi-Platform Content Repurposing"), OnClick: func() {
						w := s.CreateWorkflow("content_repurpose")
						fitWorkflowCanvas(s, w)
					}},
					{Icon: "rocket", Label: i18n.L("需求到代码全自动交付", "Spec-to-PR Delivery"), OnClick: func() {
						w := s.CreateWorkflow("feature_delivery")
						fitWorkflowCanvas(s, w)
					}},
					{Icon: "monitor", Label: i18n.L("Computer Use 桌面跨应用巡检", "Computer Use Desktop Automation"), OnClick: func() {
						w := s.CreateWorkflow("desktop_automation")
						fitWorkflowCanvas(s, w)
					}},
					{Sep: true},
					{Icon: "layout-grid", Label: i18n.L("浏览全部预制模板库…", "Browse All Preset Templates…"), OnClick: func() {
						s.WfGalleryCat = ""
						s.WfGalleryQuery = ""
						s.WfGalleryOpen = true
					}},
					{Icon: "workflow", Label: i18n.L("新建空白工作流", "Blank Workflow"), OnClick: func() { s.CreateWorkflow("blank") }},
				})
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "sparkles", i18n.L("模板库", "Templates"), "").Clicked() {
				s.WfGalleryOpen = true
			}

			// Draft / Published toggle chip
			verTxt := i18n.L("草稿", "Draft")
			verCol := p.Yellow
			if wf.Published {
				verTxt = fmt.Sprintf(i18n.L("已发布 v%d", "Published v%d"), wf.Version)
				verCol = p.Green
			}
			pubBtn := ui.ButtonBase(c).Height(22).Padding(0, 8).Radius(6).Background(verCol.Alpha(0.14)).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(verTxt)
			pubBtn.Children(func() {
				ui.Text(c, verTxt).FontSize(11).FontWeight(600).TextColor(verCol).SingleLine()
			})
			if pubBtn.Clicked() {
				wf.Published = !wf.Published
				if wf.Published {
					if wf.Version <= 0 {
						wf.Version = 1
					}
					s.Toast("ok", i18n.L("已发布工作流「", "Published workflow ")+wf.Name+i18n.L("」", ""))
				}
				s.SaveWorkflows()
			}
			widgets.AttachTooltip(c, p, pubBtn, i18n.L("点击切换草稿 / 已发布状态", "Toggle Draft / Published"))

			if wf.LastRun != "" {
				ui.Text(c, wf.LastRun).FontSize(11).TextColor(p.Tx3).SingleLine()
			}

			ui.Spacer(c)

			// Canvas controls: Zoom, Fit, Auto-Layout, Grid Snap
			if widgets.IconBtn(c, p, "minus", i18n.L("缩小画布", "Zoom Out"), 26, p.Tx2, false).Clicked() {
				s.WfZoom = max(float32(0.45), s.WfZoom-0.1)
			}
			ui.Text(c, fmt.Sprintf("%d%%", int(math.Round(float64(s.WfZoom*100))))).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine()
			if widgets.IconBtn(c, p, "plus", i18n.L("放大画布", "Zoom In"), 26, p.Tx2, false).Clicked() {
				s.WfZoom = min(float32(1.5), s.WfZoom+0.1)
			}
			if widgets.IconBtn(c, p, "maximize", i18n.L("适应窗口并居中", "Fit to View"), 26, p.Tx2, false).Clicked() {
				fitWorkflowCanvas(s, wf)
			}
			if widgets.IconBtn(c, p, "layout-grid", i18n.L("一键自动排版", "Auto Layout"), 26, p.Tx2, false).Clicked() {
				s.AutoLayoutWorkflow(wf)
			}
			if widgets.IconBtn(c, p, "move", i18n.L("切换网格吸附 (10px)", "Toggle Grid Snap"), 26, p.Tx2, s.WfSnapGrid).Clicked() {
				s.WfSnapGrid = !s.WfSnapGrid
			}

			widgets.VSep(c, p, 16)

			// Left Node Palette & Right Inspector panel collapse/expand toggles
			if widgets.IconBtn(c, p, "panel-left", i18n.L("展开/收起节点面板", "Toggle Node Palette"), 26, p.Tx2, s.WfPaletteOpen).Clicked() {
				s.WfPaletteOpen = !s.WfPaletteOpen
			}
			if widgets.IconBtn(c, p, "panel-right", i18n.L("展开/收起配置面板", "Toggle Inspector Panel"), 26, p.Tx2, s.WfInspectorOpen).Clicked() {
				s.WfInspectorOpen = !s.WfInspectorOpen
			}

			widgets.VSep(c, p, 16)

			// Schedule linkage quick button
			schedTip := i18n.L("为当前工作流创建定时调度任务", "Schedule this workflow via Cron")
			if len(linkedAutos) > 0 {
				schedTip = fmt.Sprintf(i18n.L("已联动 %d 个定时任务（点击新增定时调度）", "%d linked schedules (click to add)"), len(linkedAutos))
			}
			if widgets.IconBtn(c, p, "calendar-clock", schedTip, 26, p.Accent, len(linkedAutos) > 0).Clicked() {
				s.OpenNewAutomationModal(wf.ID)
			}
			if widgets.IconBtn(c, p, "scroll-text", i18n.L("展开/收起运行日志", "Toggle Run Logs"), 26, p.Tx2, s.WfLogOpen).Clicked() {
				s.WfLogOpen = !s.WfLogOpen
			}
			if widgets.IconBtn(c, p, "save", i18n.L("保存并导出 YAML", "Save & Export YAML"), 26, p.Tx2, false).Clicked() {
				s.SaveWorkflowYAML(wf)
			}
			if s.WfRunning {
				if widgets.Btn(c, p, widgets.BtnDanger, 26, "square", i18n.L("停止", "Stop"), "").Clicked() {
					s.StopWorkflow()
				}
			} else {
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "play", i18n.L("试运行", "Run"), "").Clicked() {
					_ = s.RunWorkflow(wf)
				}
			}
		})

		// 3-Column Body: Collapsible Palette | Interactive Canvas (+ Log) | Collapsible Rich Inspector
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left Node Palette (180px, collapsible)
			if s.WfPaletteOpen {
				renderPalette(c, p, s, wf)
			}

			// Center Canvas + Collapsible Log Drawer
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
				renderInteractiveCanvas(c, p, s, wf)

				// Collapsible Bottom Run Log Drawer (180px)
				if s.WfLogOpen {
					ui.Column(c).Height(180).FillWidth().Background(p.BgTerm).
						BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
						ui.Row(c).Height(30).FillWidth().Padding(0, 12).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
							AlignItems(ui.Center).Gap(6).Children(func() {
							widgets.Icon(c, "scroll-text", 13.5, p.Tx2)
							ui.Text(c, i18n.L("工作流运行日志", "Workflow Run Logs")).FontSize(12).FontWeight(600).TextColor(p.Tx)
							if s.WfRunning {
								widgets.Chip(c, p, "refresh-cw", i18n.L("运行中", "Running"), p.Accent, p.AccentSoft)
							}
							ui.Spacer(c)
							if s.WfLastVideoPath != "" {
								if widgets.Btn(c, p, widgets.BtnPrimary, 22, "play", i18n.L("播放成片", "Play MP4"), "").Clicked() {
									s.PlayMediaFile(s.WfLastVideoPath)
								}
							}
							if s.WfLastReportPath != "" {
								if widgets.Btn(c, p, widgets.BtnGhost, 22, "file-text", i18n.L("打开总报告", "Open Report"), "").Clicked() {
									s.OpenArtifactFile(s.WfLastReportPath, 1)
								}
							}
							if s.WfLastRunDir != "" {
								if widgets.Btn(c, p, widgets.BtnGhost, 22, "folder-open", i18n.L("产物目录", "Artifacts"), "").Clicked() {
									s.RevealInFinder(s.WfLastRunDir)
								}
							}
							if s.WfLastThreadID != "" {
								if widgets.Btn(c, p, widgets.BtnGhost, 22, "message-square", i18n.L("查看执行会话", "Open Thread"), "").Clicked() {
									s.OpenThread(s.WfLastThreadID)
								}
							}
							if widgets.IconBtn(c, p, "trash-2", i18n.L("清空日志", "Clear Logs"), 22, p.Tx3, false).Clicked() {
								s.WfLogs = nil
							}
							if widgets.IconBtn(c, p, "x", i18n.L("关闭日志", "Close Logs"), 22, p.Tx3, false).Clicked() {
								s.WfLogOpen = false
							}
						})
						ui.Scroll(c).Grow(1).FillWidth().Padding(8, 12).Children(func() {
							ui.Column(c).FillWidth().Gap(3).Children(func() {
								if len(s.WfLogs) == 0 {
									ui.Text(c, i18n.L("点击右上角「试运行」按拓扑顺序执行当前工作流。", "Click Run to execute this workflow in topological order.")).FontSize(12).TextColor(p.Tx3)
								}
								for _, line := range s.WfLogs {
									col := p.Tx2
									if strings.Contains(line, "[error]") || strings.Contains(line, "(failed)") {
										col = p.Red
									} else if strings.Contains(line, "(done)") {
										col = p.Green
									}
									ui.Text(c, line).Font("monospace").FontSize(11.5).TextColor(col)
								}
							})
						})
					})
				}
			})

			// Right Inspector (312px, collapsible)
			if s.WfInspectorOpen {
				ui.Scroll(c).Width(312).FillHeight().Background(p.BgSide).
					BorderWidth(0, 0, 0, 1).BorderColor(p.Line).Padding(14).Shrink(0).Children(func() {
					renderInspector(c, p, s, wf)
				})
			}
		})
	})

	if s.WfGalleryOpen {
		renderTemplateGallery(c, p, s)
	}
}

func renderPalette(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow) {
	ui.Scroll(c).Width(180).FillHeight().Background(p.BgSide).
		BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Padding(8).Shrink(0).Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 2, 0, 4).Children(func() {
				ui.Text(c, i18n.L("点击添加节点到画布", "Click to Add Node")).FontSize(11).TextColor(p.Tx3).SingleLine().Grow(1)
				if widgets.IconBtn(c, p, "chevron-left", i18n.L("收起节点面板", "Collapse Node Palette"), 20, p.Tx3, false).Clicked() {
					s.WfPaletteOpen = false
				}
			})
			groups := []struct {
				title string
				col   ui.Color
				items []struct{ typ, icon, label, defDetail string }
			}{
				{i18n.L("触发器", "Triggers"), p.Yellow, []struct{ typ, icon, label, defDetail string }{
					{"trigger", "hand", i18n.L("手动触发", "Manual Trigger"), "手动触发"},
					{"trigger", "calendar-clock", i18n.L("定时触发", "Cron Trigger"), "0 9 * * 1-5"},
					{"trigger", "git-pull-request", i18n.L("Git / PR 事件", "Git / PR Event"), "pull_request.opened"},
					{"trigger", "webhook", "Webhook", "POST /hooks/workflow"},
				}},
				{"Agent", p.Accent, []struct{ typ, icon, label, defDetail string }{
					{"agent", "bot", i18n.L("通用 Agent", "General Agent"), ""},
					{"agent", "map", i18n.L("规划 Agent", "Planner Agent"), ""},
					{"agent", "scan-search", i18n.L("审查 Agent", "Review Agent"), ""},
					{"agent", "flask-conical", i18n.L("测试 Agent", "Test Agent"), ""},
				}},
				{i18n.L("工具", "Tools"), p.Cyan, []struct{ typ, icon, label, defDetail string }{
					{"tool", "square-terminal", i18n.L("Shell 命令", "Shell Command"), "go test ./..."},
					{"tool", "globe", i18n.L("HTTP 请求", "HTTP Request"), "GET http://localhost:8080/health"},
					{"tool", "database", i18n.L("SQL 查询", "SQL Query"), "SELECT count(*) FROM orders;"},
					{"tool", "server", i18n.L("SSH 命令", "SSH Command"), "uptime"},
				}},
				{i18n.L("控制", "Control"), p.Orange, []struct{ typ, icon, label, defDetail string }{
					{"cond", "split", i18n.L("条件分支", "Condition"), "{{prev.ok}} == true"},
					{"human", "user-check", i18n.L("人工审批", "Human Approval"), "确认后继续下游节点"},
				}},
				{i18n.L("输出", "Output"), p.Green, []struct{ typ, icon, label, defDetail string }{
					{"output", "bell", i18n.L("通知 / 收件箱", "Notify / Inbox"), "将执行摘要发送至收件箱"},
					{"output", "git-pull-request-arrow", i18n.L("创建 PR", "Create PR"), "自动创建 Pull Request"},
				}},
			}
			for _, grp := range groups {
				g := grp
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					ui.Text(c, g.title).FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(2, 4)
					for _, it := range g.items {
						item := it
						b := ui.ButtonBase(c).Height(27).FillWidth().Padding(0, 8).Radius(6).
							Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label("添加 " + item.label)
						if b.Hovered() {
							b.Background(p.BgHover)
						}
						b.Children(func() {
							widgets.Icon(c, item.icon, 13.5, g.col)
							ui.Text(c, item.label).FontSize(12).TextColor(p.Tx2).SingleLine().Ellipsis("…")
						})
						if b.Clicked() {
							addNodeSmart(s, wf, item.typ, item.icon, item.label, item.defDetail)
						}
					}
				})
			}
		})
	})
}

func addNodeSmart(s *state.AppState, wf *workflow.Workflow, typ, icon, label, defDetail string) {
	// Generate unique node ID
	maxN := len(wf.Nodes)
	for _, n := range wf.Nodes {
		if strings.HasPrefix(n.ID, "n") {
			if v, err := strconv.Atoi(strings.TrimPrefix(n.ID, "n")); err == nil && v > maxN {
				maxN = v
			}
		}
	}
	id := fmt.Sprintf("n%d", maxN+1)

	// Smart placement: to the right of selected node, or to the right of rightmost node
	x, y := float32(60), float32(140)
	var anchorID string
	if s.WfSelectedID != "" {
		for _, n := range wf.Nodes {
			if n.ID == s.WfSelectedID {
				x = n.X + 280
				y = n.Y
				anchorID = n.ID
				break
			}
		}
	} else if len(wf.Nodes) > 0 {
		last := wf.Nodes[len(wf.Nodes)-1]
		x = last.X + 280
		y = last.Y
		anchorID = last.ID
	}
	// Avoid overlapping any existing node
	for bumped := 0; bumped < 6; bumped++ {
		overlap := false
		for _, n := range wf.Nodes {
			if abs32(n.X-x) < 120 && abs32(n.Y-y) < 60 {
				overlap = true
				break
			}
		}
		if !overlap {
			break
		}
		y += 110
	}

	eff := s.ActiveEffort
	if eff == "" {
		eff = "高"
	}
	nd := workflow.Node{
		ID:       id,
		Type:     typ,
		Label:    label,
		Icon:     icon,
		X:        x,
		Y:        y,
		Provider: s.ActiveProv,
		Model:    s.ActiveModel,
		Effort:   eff,
		Detail:   defDetail,
	}
	if typ == "cond" {
		nd.Expr = defDetail
		nd.Detail = ""
	}
	if typ == "agent" {
		nd.Tools = []string{"读文件", "搜索"}
	}
	wf.Nodes = append(wf.Nodes, nd)

	// Auto-connect from anchor node if anchor isn't an output node and new node isn't a trigger
	if anchorID != "" && typ != "trigger" {
		for _, n := range wf.Nodes {
			if n.ID == anchorID && n.Type != "output" {
				branch := ""
				if n.Type == "cond" {
					branch = "yes"
				}
				s.AddWorkflowEdge(wf, anchorID, id, branch)
				break
			}
		}
	}

	s.WfSelectedID = id
	s.WfSelectedEdge = -1
	s.WfConnectFrom = ""
}

func renderInteractiveCanvas(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow) {
	z := s.WfZoom
	nw := wfNodeW * z
	nh := wfNodeH * z

	nodeScreenPos := func(n workflow.Node) (float32, float32) {
		return (n.X + s.WfPanX) * z, (n.Y + s.WfPanY) * z
	}
	outPortPos := func(n workflow.Node, branch string) (float32, float32) {
		sx, sy := nodeScreenPos(n)
		py := sy + nh*0.5
		if n.Type == "cond" {
			if branch == "yes" {
				py = sy + nh*0.32
			} else if branch == "no" {
				py = sy + nh*0.68
			}
		}
		return sx + nw, py
	}
	inPortPos := func(n workflow.Node) (float32, float32) {
		sx, sy := nodeScreenPos(n)
		return sx, sy + nh*0.5
	}

	// Build node lookup
	nodeMap := make(map[string]workflow.Node, len(wf.Nodes))
	for _, n := range wf.Nodes {
		nodeMap[n.ID] = n
	}

	// Outer clipped canvas viewport (pan & zoom natively, no scroll jitter during drag!)
	canvasBox := ui.Box(c).Grow(1).FillWidth().Background(p.Bg).Clip().
		Cursor(ui.CursorDefault).
		Draw(func(pa *ui.Painter, r ui.Rect) {
			// Pan-aware dot grid
			step := float32(24) * z
			if step < 12 {
				step = 12
			}
			ox := float32(math.Mod(float64(s.WfPanX*z), float64(step)))
			oy := float32(math.Mod(float64(s.WfPanY*z), float64(step)))
			if ox < 0 {
				ox += step
			}
			if oy < 0 {
				oy += step
			}
			for gx := r.X + ox; gx < r.X+r.W; gx += step {
				for gy := r.Y + oy; gy < r.Y+r.H; gy += step {
					pa.Fill(ui.Rect{X: gx, Y: gy, W: 1.5, H: 1.5}, p.GridDot, 1)
				}
			}

			// Draw cubic Bezier edges cleanly port-to-port
			for idx, e := range wf.Edges {
				from, ok1 := nodeMap[e.From]
				to, ok2 := nodeMap[e.To]
				if !ok1 || !ok2 {
					continue
				}
				lx1, ly1 := outPortPos(from, e.Branch)
				lx2, ly2 := inPortPos(to)
				x1, y1 := r.X+lx1, r.Y+ly1
				x2, y2 := r.X+lx2, r.Y+ly2

				edgeCol := p.Edge
				strokeW := float32(2.0)
				if e.Branch == "yes" {
					edgeCol = p.Green.Alpha(0.82)
				} else if e.Branch == "no" || e.Loop {
					edgeCol = p.Orange.Alpha(0.88)
				}
				if idx == s.WfSelectedEdge {
					edgeCol = p.Accent
					strokeW = 2.8
				}

				path := &ui.Path{}
				path.MoveTo(x1, y1)
				if e.Loop || x2 < x1+24*z {
					// Graceful loop / backward arc below the nodes
					drop := max(float32(72)*z, abs32(y2-y1)*0.5+68*z)
					path.CubeTo(x1+58*z, y1+drop, x2-58*z, y2+drop, x2, y2)
					if e.Loop {
						path.Dash(0, 6, 4)
					}
				} else {
					dx := max(float32(46)*z, abs32(x2-x1)*0.45)
					path.CubeTo(x1+dx, y1, x2-dx, y2, x2, y2)
				}
				pa.StrokePath(path, strokeW, edgeCol)

				// Crisp directional arrow triangle pointing right into input port
				arr := &ui.Path{}
				arr.MoveTo(x2-1, y2)
				arr.LineTo(x2-9, y2-4.5)
				arr.LineTo(x2-9, y2+4.5)
				arr.Close()
				pa.FillPath(arr, edgeCol)
			}
		}).
		DrawOver(func(pa *ui.Painter, r ui.Rect) {
			// Live preview wire when connecting from an output port
			if s.WfConnectFrom == "" {
				return
			}
			from, ok := nodeMap[s.WfConnectFrom]
			if !ok {
				return
			}
			lx1, ly1 := outPortPos(from, s.WfConnectBranch)
			x1, y1 := r.X+lx1, r.Y+ly1
			x2, y2 := r.X+s.WfConnectCurX, r.Y+s.WfConnectCurY
			wireCol := p.Accent
			if s.WfConnectBranch == "yes" {
				wireCol = p.Green
			} else if s.WfConnectBranch == "no" {
				wireCol = p.Orange
			}
			dx := max(float32(44)*z, abs32(x2-x1)*0.45)
			path := &ui.Path{}
			path.MoveTo(x1, y1)
			path.CubeTo(x1+dx, y1, x2-dx, y2, x2, y2)
			path.Dash(0, 5, 4)
			pa.StrokePath(path, 2.2, wireCol)
			pa.Fill(ui.Rect{X: x2 - 4, Y: y2 - 4, W: 8, H: 8}, wireCol, 4)
		})

	// Track cursor position inside canvas for live wire drawing & drop detection
	if mx, my, over := canvasBox.PointerPosition(); over {
		if s.WfConnectFrom != "" {
			s.WfConnectCurX = mx
			s.WfConnectCurY = my
		}
	}

	// Track whether a child node/port handled dragging this frame
	childDragged := false

	canvasBox.Children(func() {
		// 1. Clickable Edge Midpoint Badges (select / inspect / delete edge)
		for idx, e := range wf.Edges {
			edgeIdx := idx
			edge := e
			from, ok1 := nodeMap[edge.From]
			to, ok2 := nodeMap[edge.To]
			if !ok1 || !ok2 {
				continue
			}
			x1, y1 := outPortPos(from, edge.Branch)
			x2, y2 := inPortPos(to)
			var midX, midY float32
			if edge.Loop || x2 < x1+24*z {
				drop := max(float32(72)*z, abs32(y2-y1)*0.5+68*z)
				midX = (x1 + x2) * 0.5
				midY = (y1+y2)*0.5 + drop*0.75
			} else {
				midX = (x1 + x2) * 0.5
				midY = (y1 + y2) * 0.5
			}
			c.Key(fmt.Sprintf("wfe-%s-%d-%s-%s", wf.ID, edgeIdx, edge.From, edge.To))
			lbl := edge.Label
			if lbl == "" && edge.Branch == "yes" {
				lbl = i18n.L("是", "Yes")
			} else if lbl == "" && edge.Branch == "no" {
				lbl = i18n.L("否", "No")
			} else if lbl == "" && edge.Loop {
				lbl = i18n.L("重试", "Loop")
			}
			selEdge := s.WfSelectedEdge == edgeIdx
			pillW := float32(20)
			if lbl != "" {
				pillW = max(float32(34), float32(len([]rune(lbl)))*11+14)
			}
			eb := ui.ButtonBase(c).Absolute().Left(midX - pillW*0.5).Top(midY - 10).
				Width(pillW).Height(20).Radius(10).Center().Cursor(ui.CursorPointer).
				Label(fmt.Sprintf("连线 %s → %s", edge.From, edge.To))
			if selEdge {
				eb.Background(p.Accent).Border(1, p.Accent)
			} else if lbl != "" {
				bg := p.BgElev
				bCol := p.Line2
				if edge.Branch == "yes" {
					bCol = p.Green.Alpha(0.6)
				} else if edge.Branch == "no" || edge.Loop {
					bCol = p.Orange.Alpha(0.7)
				}
				eb.Background(bg).Border(1, bCol)
			} else if eb.Hovered() {
				eb.Background(p.BgElev).Border(1, p.Accent)
			} else {
				eb.Background(p.Bg.Alpha(0.85)).Border(1, p.Line)
			}
			eb.Children(func() {
				if lbl != "" {
					fg := p.Tx2
					if selEdge {
						fg = p.White
					} else if edge.Branch == "yes" {
						fg = p.Green
					} else if edge.Branch == "no" || edge.Loop {
						fg = p.Orange
					}
					ui.Text(c, lbl).FontSize(10).FontWeight(600).TextColor(fg).SingleLine()
				} else {
					icCol := p.Tx3
					if selEdge {
						icCol = p.White
					}
					widgets.Icon(c, "link-2", 10, icCol)
				}
			})
			if eb.Clicked() {
				s.WfSelectedEdge = edgeIdx
				s.WfSelectedID = ""
				s.WfConnectFrom = ""
			}
			widgets.AttachTooltip(c, p, eb, fmt.Sprintf("%s → %s（点击编辑或删除连线）", from.Label, to.Label))
		}

		// 2. Draggable Node Cards + Interactive Input/Output Ports
		for ni := range wf.Nodes {
			idx := ni
			nd := &wf.Nodes[idx]
			sx, sy := nodeScreenPos(*nd)
			c.Key("wfn-" + wf.ID + "-" + nd.ID)
			sel := s.WfSelectedID == nd.ID
			connectTarget := s.WfConnectFrom != "" && s.WfConnectFrom != nd.ID

			borderCol := p.Line2
			if sel {
				borderCol = p.Accent
			} else if nd.Status == "done" {
				borderCol = p.Green
			} else if nd.Status == "running" {
				borderCol = p.Yellow
			} else if nd.Status == "failed" {
				borderCol = p.Red
			}

			// Draggable Node Card
			card := ui.ButtonBase(c).Absolute().Left(sx).Top(sy).
				Width(nw).Height(nh).Padding(8, 12).Radius(10).Background(p.BgElev).Border(1.5, borderCol).
				Shadow(0, 4, 14, 0, p.Shadow2).Justify(ui.Start).AlignItems(ui.Center).
				Cursor(ui.CursorPointer).Label("节点 " + nd.Label)
			if connectTarget && card.Hovered() {
				card.Border(2, p.Accent).Background(p.AccentSoft)
			}
			card.Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(22, 22).Radius(6).Background(nodeTypeColor(p, nd.Type).Alpha(0.16)).Center().Shrink(0).Children(func() {
							widgets.Icon(c, nd.Icon, 13, nodeTypeColor(p, nd.Type))
						})
						ui.Text(c, nd.Label).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
						ui.Text(c, nd.ID).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine()
						if nd.Status == "done" {
							widgets.Icon(c, "circle-check", 13, p.Green)
						} else if nd.Status == "failed" {
							widgets.Icon(c, "x-circle", 13, p.Red)
						}
					})
					sub := nodeCardSubtitle(s, *nd)
					if sub != "" {
						ui.Text(c, sub).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
					}
				})
			})
			if dx, dy, ok := card.Dragged(); ok {
				childDragged = true
				if dx != 0 || dy != 0 {
					nd.X += dx / z
					nd.Y += dy / z
					if nd.X < -600 {
						nd.X = -600
					}
					if nd.Y < -400 {
						nd.Y = -400
					}
					s.WfSelectedID = nd.ID
					s.WfSelectedEdge = -1
				}
			}
			if _, _, ended := card.DragEnded(); ended {
				childDragged = true
				if s.WfSnapGrid {
					nd.X = float32(math.Round(float64(nd.X)/10.0) * 10.0)
					nd.Y = float32(math.Round(float64(nd.Y)/10.0) * 10.0)
				}
			}
			if card.Clicked() {
				if connectTarget {
					if s.AddWorkflowEdge(wf, s.WfConnectFrom, nd.ID, s.WfConnectBranch) {
						s.Toast("ok", i18n.L("已连接节点 ", "Connected ")+s.WfConnectFrom+" → "+nd.ID)
					}
					s.WfConnectFrom = ""
					s.WfConnectBranch = ""
					s.WfSelectedID = nd.ID
					s.WfSelectedEdge = -1
				} else {
					s.WfSelectedID = nd.ID
					s.WfSelectedEdge = -1
				}
			}

			// Input Port Circle (Left edge, centered vertically)
			if nd.Type != "trigger" || connectTarget {
				ix, iy := inPortPos(*nd)
				c.Key("wfin-" + wf.ID + "-" + nd.ID)
				inBtn := ui.ButtonBase(c).Absolute().Left(ix - 8).Top(iy - 8).Size(16, 16).Radius(8).Center().
					Cursor(ui.CursorPointer).Label("输入端口 " + nd.ID)
				dotSize := float32(8)
				dotCol := p.BgElev
				dotBorder := p.Line2
				if connectTarget {
					dotSize = 11
					dotBorder = p.Accent
					if inBtn.Hovered() {
						dotCol = p.Accent
					}
				} else if sel || inBtn.Hovered() {
					dotBorder = p.Accent
				}
				inBtn.Children(func() {
					ui.Box(c).Size(dotSize, dotSize).Radius(dotSize * 0.5).Background(dotCol).Border(1.8, dotBorder)
				})
				if inBtn.Clicked() && connectTarget {
					if s.AddWorkflowEdge(wf, s.WfConnectFrom, nd.ID, s.WfConnectBranch) {
						s.Toast("ok", i18n.L("已连接节点 ", "Connected ")+s.WfConnectFrom+" → "+nd.ID)
					}
					s.WfConnectFrom = ""
					s.WfConnectBranch = ""
				}
				widgets.AttachTooltip(c, p, inBtn, i18n.L("输入端口（点击接收连线）", "Input Port"))
			}

			// Output Port Circle(s) (Right edge)
			renderOutPort := func(branch string, col ui.Color, tip string) {
				ox, oy := outPortPos(*nd, branch)
				c.Key("wfout-" + wf.ID + "-" + nd.ID + "-" + branch)
				isSrc := s.WfConnectFrom == nd.ID && s.WfConnectBranch == branch
				outBtn := ui.ButtonBase(c).Absolute().Left(ox - 8).Top(oy - 8).Size(16, 16).Radius(8).Center().
					Cursor(ui.CursorPointer).Label("输出端口 " + nd.ID + " " + branch)
				dotSize := float32(9)
				fillCol := p.BgElev
				if isSrc || outBtn.Hovered() {
					dotSize = 11
					fillCol = col
				}
				outBtn.Children(func() {
					ui.Box(c).Size(dotSize, dotSize).Radius(dotSize * 0.5).Background(fillCol).Border(1.8, col)
				})
				if dx, dy, ok := outBtn.Dragged(); ok {
					childDragged = true
					if s.WfConnectFrom != nd.ID || s.WfConnectBranch != branch {
						s.WfConnectFrom = nd.ID
						s.WfConnectBranch = branch
						s.WfConnectCurX = ox
						s.WfConnectCurY = oy
					}
					s.WfConnectCurX += dx
					s.WfConnectCurY += dy
				}
				if _, _, ended := outBtn.DragEnded(); ended {
					childDragged = true
					if s.WfConnectFrom == nd.ID {
						// Check if dropped onto another node card or input port
						for _, cand := range wf.Nodes {
							if cand.ID == nd.ID {
								continue
							}
							csx, csy := nodeScreenPos(cand)
							if s.WfConnectCurX >= csx-24 && s.WfConnectCurX <= csx+nw+16 &&
								s.WfConnectCurY >= csy-18 && s.WfConnectCurY <= csy+nh+18 {
								if s.AddWorkflowEdge(wf, nd.ID, cand.ID, branch) {
									s.Toast("ok", i18n.L("已连接节点 ", "Connected ")+nd.ID+" → "+cand.ID)
								}
								break
							}
						}
						s.WfConnectFrom = ""
						s.WfConnectBranch = ""
					}
				}
				if outBtn.Clicked() {
					if isSrc {
						s.WfConnectFrom = ""
						s.WfConnectBranch = ""
					} else {
						s.WfConnectFrom = nd.ID
						s.WfConnectBranch = branch
						s.WfConnectCurX = ox + 40
						s.WfConnectCurY = oy
					}
				}
				widgets.AttachTooltip(c, p, outBtn, tip)
			}

			if nd.Type == "cond" {
				renderOutPort("yes", p.Green, i18n.L("拖拽或点击从「是 (Yes)」分支连线", "Drag or click to wire Yes branch"))
				renderOutPort("no", p.Orange, i18n.L("拖拽或点击从「否 (No)」分支连线", "Drag or click to wire No branch"))
			} else if nd.Type != "output" {
				renderOutPort("", p.Accent, i18n.L("拖拽到目标节点或点击连线", "Drag to target node or click to connect"))
			}
		}

		// 3. Floating Connect-Mode Banner (when wiring nodes)
		if s.WfConnectFrom != "" {
			srcName := s.WfConnectFrom
			if n, ok := nodeMap[s.WfConnectFrom]; ok {
				srcName = n.Label
			}
			ui.Row(c).Absolute().Top(12).Left(16).Padding(6, 12).Radius(9).Background(p.BgElev).
				Border(1, p.Accent).Shadow(0, 6, 18, 0, p.Shadow2).AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "link", 13.5, p.Accent)
				ui.Text(c, fmt.Sprintf(i18n.L("正在从「%s」连线 — 点击目标节点完成连接", "Connecting from \"%s\" — click any target node"), srcName)).
					FontSize(12).FontWeight(500).TextColor(p.Tx).SingleLine()
				if widgets.IconBtn(c, p, "x", i18n.L("取消连线", "Cancel Connection"), 20, p.Tx3, false).Clicked() {
					s.WfConnectFrom = ""
					s.WfConnectBranch = ""
				}
			})
		}

		// 4. Subtle Bottom-Left Interaction Hint Pill
		ui.Row(c).Absolute().Bottom(10).Left(12).Padding(4, 10).Radius(7).Background(p.BgElev.Alpha(0.85)).
			Border(1, p.Line).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, i18n.L("拖拽节点移动 · 拖拽右侧圆点连线 · 拖动画布平移 · 点击连线圆点编辑/删除", "Drag nodes to move · Drag right port to connect · Drag canvas to pan · Click edge badge to edit")).
				FontSize(10.5).TextColor(p.Tx3).SingleLine()
		})
	})

	// Pan canvas when dragging empty background
	if !childDragged {
		if dx, dy, ok := canvasBox.Dragged(); ok && (dx != 0 || dy != 0) {
			s.WfPanX += dx / z
			s.WfPanY += dy / z
		}
		if canvasBox.Clicked() {
			s.WfSelectedID = ""
			s.WfSelectedEdge = -1
			s.WfConnectFrom = ""
		}
	}
}

func nodeCardSubtitle(s *state.AppState, nd workflow.Node) string {
	switch nd.Type {
	case "agent":
		ml := s.ModelLabel(nd.Provider, nd.Model)
		if ml == "" {
			ml = nd.Model
		}
		if ml == "" {
			ml = "Claude Sonnet"
		}
		eff := nd.Effort
		if eff == "" {
			eff = "高"
		}
		return ml + " · " + eff
	case "cond":
		if nd.Expr != "" {
			return nd.Expr
		}
		return i18n.L("条件表达式", "Condition")
	default:
		if nd.Detail != "" {
			return nd.Detail
		}
		return nd.Type
	}
}

func renderInspector(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow) {
	// Edge Inspector
	if s.WfSelectedEdge >= 0 && s.WfSelectedEdge < len(wf.Edges) {
		renderEdgeInspector(c, p, s, wf, s.WfSelectedEdge)
		return
	}

	var sel *workflow.Node
	for i := range wf.Nodes {
		if wf.Nodes[i].ID == s.WfSelectedID {
			sel = &wf.Nodes[i]
			break
		}
	}

	ui.Column(c).FillWidth().Gap(11).Children(func() {
		if sel == nil {
			renderWorkflowInspector(c, p, s, wf)
			return
		}

		// Selected Node Header
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			widgets.Icon(c, sel.Icon, 15, nodeTypeColor(p, sel.Type))
			ui.Text(c, i18n.L("节点 · ", "Node · ")+sel.ID).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.IconBtn(c, p, "copy", i18n.L("复制节点", "Duplicate Node"), 24, p.Tx2, false).Clicked() {
				cp := *sel
				cp.ID = fmt.Sprintf("n%d", len(wf.Nodes)+1)
				cp.X += 40
				cp.Y += 90
				cp.Status = ""
				cp.Tools = append([]string(nil), sel.Tools...)
				wf.Nodes = append(wf.Nodes, cp)
				s.WfSelectedID = cp.ID
			}
			if widgets.IconBtn(c, p, "trash-2", i18n.L("删除节点及关联连线", "Delete Node & Edges"), 24, p.Red, false).Clicked() {
				s.DeleteWorkflowNode(wf, sel.ID)
				return
			}
			if widgets.IconBtn(c, p, "chevron-right", i18n.L("收起配置面板", "Collapse Inspector Panel"), 22, p.Tx3, false).Clicked() {
				s.WfInspectorOpen = false
			}
		})

		// Node Name
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, i18n.L("节点名称", "Node Label")).FontSize(11.5).TextColor(p.Tx3)
			ui.TextInput(c, &sel.Label).FillWidth().Label("节点名称")
		})

		// Type-specific fields
		switch sel.Type {
		case "agent":
			// Model selector
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				ui.Text(c, i18n.L("模型", "Model")).FontSize(11.5).TextColor(p.Tx3)
				curModel := s.ModelLabel(sel.Provider, sel.Model)
				if curModel == "" {
					curModel = i18n.L("选择模型", "Select Model")
				}
				mb := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 10).Radius(7).Background(p.BgCard).Border(1, p.Line).
					Justify(ui.Start).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label("节点模型选择")
				if mb.Hovered() {
					mb.Background(p.BgHover)
				}
				mb.Children(func() {
					widgets.Icon(c, "bot", 13.5, p.Accent)
					ui.Text(c, curModel).FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
					widgets.Icon(c, "chevron-down", 12, p.Tx3)
				})
				if mb.Clicked() {
					var items []state.ContextMenuItem
					for _, pr := range s.Providers {
						prov := pr
						for _, m := range prov.Models {
							mod := m
							items = append(items, state.ContextMenuItem{
								Icon:    "cpu",
								Label:   prov.Name + " · " + mod.Label,
								Checked: sel.Provider == prov.ID && sel.Model == mod.ID,
								OnClick: func() {
									sel.Provider = prov.ID
									sel.Model = mod.ID
								},
							})
						}
					}
					if len(items) > 0 {
						s.OpenContextMenu(i18n.L("选择节点执行模型", "Select Node Model"), items)
					}
				}
			})

			// Effort segmented
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, i18n.L("推理强度", "Reasoning Effort")).FontSize(11.5).TextColor(p.Tx3)
				sel.Effort = widgets.Segmented(c, p, sel.Effort, 24, []widgets.SegItem{
					{ID: "低", Label: i18n.L("低", "Low")},
					{ID: "中", Label: i18n.L("中", "Med")},
					{ID: "高", Label: i18n.L("高", "High")},
					{ID: "极高", Label: i18n.L("极高", "Max")},
				}, false)
			})

			// Subagent role binding (Claude-style specialist delegation)
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, i18n.L("绑定子代理角色 (Subagent)", "Subagent Role")).FontSize(11.5).TextColor(p.Tx3)
				subOpts := []widgets.SelectOption{{Value: "", Label: i18n.L("默认通用 Agent", "Default Agent")}}
				for _, sd := range s.AvailableSubagents() {
					subOpts = append(subOpts, widgets.SelectOption{Value: sd.Name, Label: sd.Name + " · " + sd.DisplayName})
				}
				sel.SubagentType = widgets.Select(c, p, sel.SubagentType, 276, subOpts, i18n.L("子代理角色", "Subagent Role"))
			})

			// Prompt + upstream variable quick-insert chips
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, i18n.L("执行指令（支持 {{n1.output}} 引用）", "Instructions (supports {{n1.output}})")).FontSize(11.5).TextColor(p.Tx3)
				ui.TextArea(c, &sel.Prompt).Height(96).FillWidth().Placeholder(i18n.L("输入 Agent 在此步骤需要执行的任务…", "Enter instructions for this Agent step…")).Label("节点指令")
				// Upstream node output quick-insert pills
				var ups []string
				for _, e := range wf.Edges {
					if e.To == sel.ID {
						ups = append(ups, e.From)
					}
				}
				if len(ups) > 0 {
					ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
						for _, uid := range ups {
							tok := "{{" + uid + ".output}}"
							if widgets.Pill(c, p, "variable", tok, false).Clicked() {
								if sel.Prompt != "" && !strings.HasSuffix(sel.Prompt, " ") {
									sel.Prompt += " "
								}
								sel.Prompt += tok
							}
						}
					})
				}
			})

			// Allowed tools
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				ui.Text(c, i18n.L("可用工具", "Allowed Tools")).FontSize(11.5).TextColor(p.Tx3)
				ui.Row(c).Gap(5).Wrap().Children(func() {
					for _, tool := range []string{"读文件", "写文件", "Shell", "Git", "搜索", "HTTP", "数据库", "SSH", "Computer Use"} {
						t := tool
						has := false
						for _, x := range sel.Tools {
							if x == t {
								has = true
							}
						}
						if widgets.Pill(c, p, "", t, has).Clicked() {
							if has {
								var kept []string
								for _, x := range sel.Tools {
									if x != t {
										kept = append(kept, x)
									}
								}
								sel.Tools = kept
							} else {
								sel.Tools = append(sel.Tools, t)
							}
						}
					}
				})
			})

		case "trigger":
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				ui.Text(c, i18n.L("触发方式", "Trigger Mode")).FontSize(11.5).TextColor(p.Tx3)
				ui.Row(c).Gap(4).Wrap().Children(func() {
					tOpts := []struct{ icon, label, def string }{
						{"hand", i18n.L("手动", "Manual"), "手动触发"},
						{"calendar-clock", i18n.L("定时", "Cron"), "0 9 * * 1-5"},
						{"git-pull-request", "Git/PR", "pull_request.opened"},
						{"webhook", "Webhook", "POST /hooks/" + wf.ID},
					}
					for _, opt := range tOpts {
						o := opt
						if widgets.Pill(c, p, o.icon, o.label, sel.Icon == o.icon).Clicked() {
							sel.Icon = o.icon
							if sel.Detail == "" {
								sel.Detail = o.def
							}
						}
					}
				})
				ui.Text(c, i18n.L("触发参数 / Cron / 事件规则", "Trigger Rule / Cron / Path")).FontSize(11.5).TextColor(p.Tx3)
				ui.TextInput(c, &sel.Detail).FillWidth().Font("monospace").Label("节点配置")
				if sel.Icon == "calendar-clock" {
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "calendar-clock", i18n.L("联动创建定时任务…", "Link Scheduled Task…"), "").Clicked() {
						s.OpenNewAutomationModal(wf.ID)
						if strings.TrimSpace(sel.Detail) != "" {
							s.NewAutoCron = strings.TrimSpace(sel.Detail)
						}
					}
				}
			})

		case "cond":
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				ui.Text(c, i18n.L("条件表达式", "Condition Expression")).FontSize(11.5).TextColor(p.Tx3)
				ui.TextInput(c, &sel.Expr).FillWidth().Font("monospace").Placeholder("{{n2.exitCode}} == 0").Label("条件表达式")
				ui.Row(c).Gap(4).Wrap().Children(func() {
					for _, ex := range []string{"{{prev.exitCode}} == 0", "{{prev.passed}} == true", "{{prev.risk}} == 'low'"} {
						expr := ex
						if widgets.Pill(c, p, "", expr, sel.Expr == expr).Clicked() {
							sel.Expr = expr
						}
					}
				})
				ui.Text(c, i18n.L("节点右侧绿点为「是 (Yes)」分支，橙点为「否 (No)」分支。", "Green right port = Yes branch; Orange right port = No branch.")).FontSize(11).TextColor(p.Tx3)
			})

		case "tool":
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				ui.Text(c, i18n.L("执行命令 / 请求 / SQL", "Command / Request / SQL")).FontSize(11.5).TextColor(p.Tx3)
				ui.TextArea(c, &sel.Detail).Height(96).FillWidth().Font("monospace").FontSize(12).Label("节点配置")
			})

		default: // human | output
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				ui.Text(c, i18n.L("内容模板 / 审批说明", "Template / Approval Details")).FontSize(11.5).TextColor(p.Tx3)
				ui.TextArea(c, &sel.Detail).Height(84).FillWidth().Label("节点配置")
			})
		}

		// Connections Section (View / Wire / Delete outgoing edges directly from Inspector!)
		widgets.HSep(c, p)
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.L("下游连线", "Outgoing Connections")).FontSize(11.5).FontWeight(600).TextColor(p.Tx2).Grow(1)
				if sel.Type != "output" {
					if widgets.IconBtn(c, p, "plus", i18n.L("连接到目标节点", "Connect to Target Node"), 22, p.Accent, false).Clicked() {
						var items []state.ContextMenuItem
						for _, target := range wf.Nodes {
							tNode := target
							if tNode.ID == sel.ID {
								continue
							}
							if sel.Type == "cond" {
								items = append(items,
									state.ContextMenuItem{Icon: "check", Label: fmt.Sprintf("%s · %s（是）", tNode.ID, tNode.Label), OnClick: func() { s.AddWorkflowEdge(wf, sel.ID, tNode.ID, "yes") }},
									state.ContextMenuItem{Icon: "x", Label: fmt.Sprintf("%s · %s（否）", tNode.ID, tNode.Label), OnClick: func() { s.AddWorkflowEdge(wf, sel.ID, tNode.ID, "no") }},
								)
							} else {
								items = append(items, state.ContextMenuItem{
									Icon:  tNode.Icon,
									Label: fmt.Sprintf("%s · %s", tNode.ID, tNode.Label),
									OnClick: func() {
										s.AddWorkflowEdge(wf, sel.ID, tNode.ID, "")
									},
								})
							}
						}
						if len(items) == 0 {
							s.Toast("info", i18n.L("请先从左侧添加更多节点", "Add another node from the left palette first"))
						} else {
							s.OpenContextMenu(i18n.L("连接到下游节点", "Connect to Node"), items)
						}
					}
				}
			})

			hasOut := false
			for i := len(wf.Edges) - 1; i >= 0; i-- {
				e := wf.Edges[i]
				if e.From != sel.ID {
					continue
				}
				hasOut = true
				eIdx := i
				toLabel := e.To
				for _, n := range wf.Nodes {
					if n.ID == e.To {
						toLabel = n.Label
						break
					}
				}
				ui.Row(c).FillWidth().Padding(5, 8).Radius(7).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
					widgets.Icon(c, "arrow-right", 12, p.Accent)
					ui.Text(c, toLabel).FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
					if e.Branch != "" {
						widgets.Tag(c, p, e.Branch, p.Tx2, p.Line, p.BgHover)
					}
					if e.Loop {
						widgets.Tag(c, p, i18n.L("重试", "Loop"), p.Orange, p.Orange.Alpha(0.4), p.Orange.Alpha(0.12))
					}
					if widgets.IconBtn(c, p, "x", i18n.L("删除连线", "Remove Connection"), 20, p.Tx3, false).Clicked() {
						wf.Edges = append(wf.Edges[:eIdx], wf.Edges[eIdx+1:]...)
						s.WfSelectedEdge = -1
					}
				})
			}
			if !hasOut {
				ui.Text(c, i18n.L("拖拽节点右侧圆点或点击 + 即可连线", "Drag the right port dot or click + to connect")).FontSize(11).TextColor(p.Tx3)
			}
		})

		// Coordinates readout
		ui.Row(c).FillWidth().Justify(ui.SpaceBetween).Padding(6, 8).Radius(7).Background(p.BgCard).Border(1, p.Line).Children(func() {
			ui.Text(c, i18n.L("画布坐标", "Position")).FontSize(11).TextColor(p.Tx3)
			ui.Text(c, fmt.Sprintf("X: %d  ·  Y: %d", int(sel.X), int(sel.Y))).Font("monospace").FontSize(11).TextColor(p.Tx2)
		})
	})
}

func renderEdgeInspector(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, edgeIdx int) {
	e := &wf.Edges[edgeIdx]
	fromLbl, toLbl := e.From, e.To
	fromType := ""
	for _, n := range wf.Nodes {
		if n.ID == e.From {
			fromLbl = n.Label
			fromType = n.Type
		}
		if n.ID == e.To {
			toLbl = n.Label
		}
	}

	ui.Column(c).FillWidth().Gap(11).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			widgets.Icon(c, "link-2", 15, p.Accent)
			ui.Text(c, i18n.L("连线属性", "Edge Properties")).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.IconBtn(c, p, "trash-2", i18n.L("删除此连线", "Delete Edge"), 24, p.Red, false).Clicked() {
				wf.Edges = append(wf.Edges[:edgeIdx], wf.Edges[edgeIdx+1:]...)
				s.WfSelectedEdge = -1
				return
			}
			if widgets.IconBtn(c, p, "chevron-right", i18n.L("收起配置面板", "Collapse Inspector Panel"), 22, p.Tx3, false).Clicked() {
				s.WfInspectorOpen = false
			}
		})

		ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, fromLbl).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
			widgets.Icon(c, "arrow-right", 13, p.Accent)
			ui.Text(c, toLbl).FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
		})

		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, i18n.L("连线标签", "Edge Label")).FontSize(11.5).TextColor(p.Tx3)
			ui.TextInput(c, &e.Label).Placeholder(i18n.L("例如：通过 / 失败重试", "e.g. Passed / Retry")).FillWidth().Label("连线标签")
		})

		if fromType == "cond" {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, i18n.L("条件分支", "Condition Branch")).FontSize(11.5).TextColor(p.Tx3)
				e.Branch = widgets.Segmented(c, p, e.Branch, 24, []widgets.SegItem{
					{ID: "", Label: i18n.L("默认", "Default")},
					{ID: "yes", Label: i18n.L("是 (Yes)", "Yes")},
					{ID: "no", Label: i18n.L("否 (No)", "No")},
				}, false)
			})
		}

		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("允许循环重试 (Loop)", "Bounded Retry Loop")).FontSize(12).TextColor(p.Tx2).Grow(1)
			e.Loop = widgets.ToggleSwitch(c, p, e.Loop, "允许循环重试")
		})

		if e.Loop {
			if e.MaxIterations <= 0 {
				e.MaxIterations = 2
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, i18n.L("最大重试次数", "Max Retries")).FontSize(12).TextColor(p.Tx2).Grow(1)
				if widgets.IconBtn(c, p, "minus", "减少", 22, p.Tx2, false).Clicked() && e.MaxIterations > 1 {
					e.MaxIterations--
				}
				ui.Text(c, fmt.Sprintf("%d", e.MaxIterations)).Font("monospace").FontSize(12).TextColor(p.Tx)
				if widgets.IconBtn(c, p, "plus", "增加", 22, p.Tx2, false).Clicked() && e.MaxIterations < 10 {
					e.MaxIterations++
				}
			})
		}
	})
}

func renderWorkflowInspector(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
		ui.Text(c, i18n.L("工作流配置", "Workflow Settings")).FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
		if widgets.IconBtn(c, p, "trash-2", i18n.L("删除当前工作流", "Delete Workflow"), 24, p.Red, false).Clicked() {
			s.DeleteWorkflow(wf.ID)
			return
		}
		if widgets.IconBtn(c, p, "chevron-right", i18n.L("收起配置面板", "Collapse Inspector Panel"), 22, p.Tx3, false).Clicked() {
			s.WfInspectorOpen = false
		}
	})

	// Scope selector: current project vs all projects (controls visibility on New Thread screen once published)
	curScope := "global"
	if wf.ProjectID != "" {
		curScope = "project"
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, i18n.L("适用项目", "Scope")).FontSize(11.5).TextColor(p.Tx3).Grow(1)
		nextScope := widgets.Segmented(c, p, curScope, 24, []widgets.SegItem{
			{ID: "project", Label: i18n.L("当前项目", "Project")},
			{ID: "global", Label: i18n.L("全局", "Global")},
		}, false)
		if nextScope != curScope {
			if nextScope == "project" {
				wf.ProjectID = s.ProjectID
			} else {
				wf.ProjectID = ""
			}
			s.SaveWorkflows()
		}
	})

	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("工作流名称", "Workflow Name")).FontSize(11.5).TextColor(p.Tx3)
		ui.TextInput(c, &wf.Name).FillWidth().Label("工作流名称")
	})

	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("描述", "Description")).FontSize(11.5).TextColor(p.Tx3)
		ui.TextArea(c, &wf.Desc).Height(64).FillWidth().Label("工作流描述")
	})

	widgets.HSep(c, p)

	if wf.Defaults.Concurrency <= 0 {
		wf.Defaults.Concurrency = 2
	}
	if wf.Defaults.CostCapUSD <= 0 {
		wf.Defaults.CostCapUSD = 2.0
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, i18n.L("并发上限", "Max Concurrency")).FontSize(12).TextColor(p.Tx3).Grow(1)
		if widgets.IconBtn(c, p, "minus", "减少并发", 22, p.Tx2, false).Clicked() && wf.Defaults.Concurrency > 1 {
			wf.Defaults.Concurrency--
		}
		ui.Text(c, fmt.Sprintf("%d", wf.Defaults.Concurrency)).Font("monospace").FontSize(12).TextColor(p.Tx)
		if widgets.IconBtn(c, p, "plus", "增加并发", 22, p.Tx2, false).Clicked() && wf.Defaults.Concurrency < 8 {
			wf.Defaults.Concurrency++
		}
	})

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, i18n.L("单次成本上限", "Cost Cap")).FontSize(12).TextColor(p.Tx3).Grow(1)
		if widgets.IconBtn(c, p, "minus", "降低上限", 22, p.Tx2, false).Clicked() && wf.Defaults.CostCapUSD > 0.5 {
			wf.Defaults.CostCapUSD -= 0.5
		}
		ui.Text(c, fmt.Sprintf("$%.2f", wf.Defaults.CostCapUSD)).Font("monospace").FontSize(12).TextColor(p.Tx)
		if widgets.IconBtn(c, p, "plus", "提高上限", 22, p.Tx2, false).Clicked() {
			wf.Defaults.CostCapUSD += 0.5
		}
	})

	// Linked Scheduled Automations
	widgets.HSep(c, p)
	linked := s.AutomationsForWorkflow(wf.ID)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf(i18n.L("关联定时任务 (%d)", "Linked Schedules (%d)"), len(linked))).FontSize(12).FontWeight(600).TextColor(p.Tx2).Grow(1)
		if widgets.IconBtn(c, p, "plus", i18n.L("绑定新定时任务", "Add Schedule"), 22, p.Accent, false).Clicked() {
			s.OpenNewAutomationModal(wf.ID)
		}
	})
	if len(linked) == 0 {
		ui.Text(c, i18n.L("尚未绑定定时任务，点击上方 + 或工具栏日历图标即可定时自动执行此工作流。", "Not scheduled yet. Click + to run this workflow on a Cron schedule.")).
			FontSize(11.5).TextColor(p.Tx3).Padding(8, 10).Radius(8).Background(p.BgCard).Border(1, p.Line)
	} else {
		for _, au := range linked {
			a := au
			row := ui.ButtonBase(c).FillWidth().Padding(7, 9).Radius(8).Background(p.BgCard).Border(1, p.Line).
				Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label("编辑定时任务 " + a.Name)
			if row.Hovered() {
				row.Background(p.BgHover)
			}
			row.Children(func() {
				widgets.Icon(c, "calendar-clock", 13.5, p.Accent)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, a.Name).FontSize(12).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…")
					ui.Text(c, a.Human+" · "+a.Cron).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
				})
				widgets.Icon(c, "pencil", 12, p.Tx3)
			})
			if row.Clicked() {
				s.OpenEditAutomationModal(a.ID)
			}
		}
	}

	ui.Text(c, i18n.L("点击任意节点可编辑模型、指令与连线；拖动节点可自由调整位置，拖动右侧圆点可创建连线。", "Click any node to edit its config; drag nodes to reposition; drag right ports to wire edges.")).
		FontSize(11.5).TextColor(p.Tx3).Padding(8, 10).Radius(8).Background(p.AccentWeak)
}

func fitWorkflowCanvas(s *state.AppState, wf *workflow.Workflow) {
	if wf == nil || len(wf.Nodes) == 0 {
		s.WfZoom = 1.0
		s.WfPanX, s.WfPanY = 0, 0
		return
	}
	minX, minY := wf.Nodes[0].X, wf.Nodes[0].Y
	maxX, maxY := wf.Nodes[0].X+wfNodeW, wf.Nodes[0].Y+wfNodeH
	for _, n := range wf.Nodes[1:] {
		if n.X < minX {
			minX = n.X
		}
		if n.Y < minY {
			minY = n.Y
		}
		if n.X+wfNodeW > maxX {
			maxX = n.X + wfNodeW
		}
		if n.Y+wfNodeH > maxY {
			maxY = n.Y + wfNodeH
		}
	}
	spanW := maxX - minX + 80
	spanH := maxY - minY + 120
	z := float32(1.0)
	if spanW > 760 {
		z = min(z, 760/spanW)
	}
	if spanH > 540 {
		z = min(z, 540/spanH)
	}
	if z < 0.55 {
		z = 0.55
	}
	s.WfZoom = z
	s.WfPanX = 36 - minX
	s.WfPanY = 60 - minY
}

func activeWorkflow(s *state.AppState) *workflow.Workflow {
	for _, w := range s.Workflows {
		if w.ID == s.ActiveWfID {
			return w
		}
	}
	if len(s.Workflows) > 0 {
		s.ActiveWfID = s.Workflows[0].ID
		return s.Workflows[0]
	}
	return nil
}

func nodeTypeColor(p theme.Palette, typ string) ui.Color {
	switch typ {
	case "trigger":
		return p.Yellow
	case "agent":
		return p.Accent
	case "tool":
		return p.Cyan
	case "cond", "human":
		return p.Orange
	default:
		return p.Green
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func renderWorkflowHub(c *ui.Context, p theme.Palette, s *state.AppState) {
	ui.Column(c).Fill().Background(p.Bg).Children(func() {
		// Hub Header with explicit Back button to return to previous view & restore Files/Git pane
		ui.Row(c).MinHeight(54).FillWidth().Padding(0, 18).Gap(10).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			if widgets.Btn(c, p, widgets.BtnGhost, 28, "arrow-left", i18n.L("返回", "Back"), "").Clicked() {
				s.LeaveWorkflowView()
			}
			widgets.VSep(c, p, 16)
			widgets.Icon(c, "workflow", 17, p.Accent)
			ui.Text(c, i18n.L("工作流编排中心", "Workflow Studio")).FontSize(15).FontWeight(600).TextColor(p.Tx).SingleLine()
			ui.Spacer(c)
			if widgets.Btn(c, p, widgets.BtnPrimary, 28, "sparkles", i18n.L("浏览全部预制模板 (8)", "Browse All Templates (8)"), "").Clicked() {
				s.WfGalleryCat = ""
				s.WfGalleryQuery = ""
				s.WfGalleryOpen = true
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 28, "plus", i18n.L("新建空白工作流", "Blank Workflow"), "").Clicked() {
				s.CreateWorkflow("blank")
			}
		})

		ui.Scroll(c).Grow(1).FillWidth().Padding(22, 24).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(960).AlignSelf(ui.Center).Gap(20).Children(func() {
				if len(s.Workflows) == 0 {
					ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(10, 0).Children(func() {
						ui.Box(c).Size(44, 44).Radius(12).Background(p.AccentSoft).Border(1, p.AccentLine).Center().Children(func() {
							widgets.Icon(c, "workflow", 22, p.Accent)
						})
						ui.Text(c, i18n.L("选择预制行业工作流模板一键开跑，或自由编排多 Agent 并行流水线", "Start from curated multi-agent DAG templates or design custom drag-and-drop pipelines")).
							FontSize(13).TextColor(p.Tx2)
					})
				} else {
					// Saved user workflows section
					ui.Column(c).FillWidth().Gap(10).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c, fmt.Sprintf(i18n.L("我的工作流 (%d)", "My Workflows (%d)"), len(s.Workflows))).
								FontSize(13).FontWeight(600).TextColor(p.Tx)
							ui.Spacer(c)
							ui.Text(c, i18n.L("点击卡片进入可视化画布编辑与运行", "Click any workflow to open its visual DAG canvas")).
								FontSize(11.5).TextColor(p.Tx3)
						})
						for i := 0; i < len(s.Workflows); i += 2 {
							ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Stretch).Children(func() {
								for j := i; j < i+2 && j < len(s.Workflows); j++ {
									w := s.Workflows[j]
									renderMyWorkflowCard(c, p, s, w)
								}
								if i+1 == len(s.Workflows) {
									ui.Box(c).Grow(1).MinWidth(0)
								}
							})
						}
					})
				}

				// Featured Preset Cards Grid
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.L("精选预制模板 · 一键导入画布", "Featured Templates · One-Click Import")).FontSize(12.5).FontWeight(600).TextColor(p.Tx2)
						ui.Spacer(c)
						ui.Text(c, i18n.L("支持多子代理并行、质量返修循环与人工审批", "Supports parallel subagents, QA retry loops & human approval")).FontSize(11.5).TextColor(p.Tx3)
					})
					var featured []workflow.TemplateSpec
					for _, tpl := range workflow.PresetTemplates() {
						if tpl.Featured {
							featured = append(featured, tpl)
						}
					}
					for i := 0; i < len(featured); i += 2 {
						ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Stretch).Children(func() {
							for j := i; j < i+2 && j < len(featured); j++ {
								renderTemplateCard(c, p, s, featured[j])
							}
						})
					}
				})
			})
		})
	})
}

func renderMyWorkflowCard(c *ui.Context, p theme.Palette, s *state.AppState, w *workflow.Workflow) {
	linked := len(s.AutomationsForWorkflow(w.ID))
	ui.Column(c).Grow(1).MinWidth(0).Padding(14).Radius(11).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Box(c).Size(32, 32).Radius(8).Background(p.AccentSoft).Border(1, p.AccentLine).Center().Shrink(0).Children(func() {
				widgets.Icon(c, "workflow", 16, p.Accent)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, w.Name).FontSize(13.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
					if w.Published {
						widgets.Tag(c, p, fmt.Sprintf("v%d", max(1, w.Version)), p.Green, p.Green.Alpha(0.3), p.Green.Alpha(0.12))
					} else {
						widgets.Tag(c, p, i18n.L("草稿", "Draft"), p.Yellow, p.Yellow.Alpha(0.3), p.Yellow.Alpha(0.12))
					}
				})
				meta := fmt.Sprintf(i18n.L("%d 个节点", "%d nodes"), len(w.Nodes))
				if linked > 0 {
					meta += fmt.Sprintf(i18n.L(" · %d 个定时任务", " · %d schedules"), linked)
				}
				if w.LastRun != "" {
					meta += " · " + w.LastRun
				}
				ui.Text(c, meta).FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
			})
		})
		if strings.TrimSpace(w.Desc) != "" {
			ui.Text(c, w.Desc).FontSize(12).TextColor(p.Tx2).LineHeight(1.45).MaxLines(2).Ellipsis("…")
		}
		ui.Spacer(c)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			if widgets.Btn(c, p, widgets.BtnAccent, 26, "arrow-up-right", i18n.L("进入画布", "Open Canvas"), "").Clicked() {
				s.ActiveWfID = w.ID
				s.WfShowHub = false
				fitWorkflowCanvas(s, w)
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "play", i18n.L("试运行", "Run"), "").Clicked() {
				s.ActiveWfID = w.ID
				s.WfShowHub = false
				_ = s.RunWorkflow(w)
			}
			ui.Spacer(c)
			if widgets.IconBtn(c, p, "trash-2", i18n.L("删除工作流", "Delete Workflow"), 26, p.Tx3, false).Clicked() {
				s.DeleteWorkflow(w.ID)
			}
		})
	})
}
