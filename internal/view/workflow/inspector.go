package wfview

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workflow"
)

func renderInspector(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow) {
	if s.WfInspectorTab == "" {
		s.WfInspectorTab = "config"
	}

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		// Top 3-Tab Switcher: 配置 | 运行 I/O | ✨ AI 对话
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			s.WfInspectorTab = widgets.Segmented(c, p, s.WfInspectorTab, 24, []widgets.SegItem{
				{ID: "config", Label: i18n.L("配置", "Config")},
				{ID: "io", Label: i18n.L("运行 I/O", "Run I/O")},
				{ID: "copilot", Label: i18n.L("✨ AI 对话", "✨ Copilot")},
			}, false)
			ui.Spacer(c)
			if widgets.IconBtn(c, p, "chevron-right", i18n.L("收起配置面板", "Collapse Inspector"), 24, p.Tx3, false).Clicked() {
				s.WfInspectorOpen = false
			}
		})

		if s.WfInspectorTab == "copilot" {
			renderCopilotPanel(c, p, s, wf)
			return
		}

		// Edge Inspector (always shown in config tab when edge is selected)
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

		if sel == nil {
			renderWorkflowInspector(c, p, s, wf)
			return
		}

		if s.WfInspectorTab == "io" {
			renderNodeIOInspector(c, p, s, wf, sel)
			return
		}

		renderNodeConfigInspector(c, p, s, wf, sel)
	})
}

func renderNodeConfigInspector(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	// Node header + single-node test + duplicate + delete
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		widgets.Icon(c, sel.Icon, 15, nodeTypeColor(p, sel.Type))
		ui.Text(c, i18n.L("节点 · ", "Node · ")+sel.ID).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
		if widgets.IconBtn(c, p, "play", i18n.L("仅试运行此节点", "Test This Node Only"), 24, p.Green, false).Clicked() {
			openSingleNodeTestModal(s, wf, sel.ID)
		}
		if widgets.IconBtn(c, p, "copy", i18n.L("复制节点", "Duplicate Node"), 24, p.Tx2, false).Clicked() {
			s.PushWorkflowUndo(wf)
			cp := *sel
			cp.ID = fmt.Sprintf("n%d", len(wf.Nodes)+1)
			cp.X += 40
			cp.Y += 90
			cp.Status = ""
			cp.PinnedOutput = nil
			cp.Tools = append([]string(nil), sel.Tools...)
			wf.Nodes = append(wf.Nodes, cp)
			s.WfSelectedID = cp.ID
			s.SaveWorkflows()
		}
		if widgets.IconBtn(c, p, "trash-2", i18n.L("删除节点及关联连线", "Delete Node & Edges"), 24, p.Red, false).Clicked() {
			s.PushWorkflowUndo(wf)
			s.DeleteWorkflowNode(wf, sel.ID)
			return
		}
	})

	// Show validation issues for this node
	for _, it := range s.CachedWorkflowValidation(wf) {
		if it.NodeID != sel.ID {
			continue
		}
		col := p.Yellow
		if it.Severity == "error" {
			col = p.Red
		}
		ui.Row(c).FillWidth().Padding(5, 8).Radius(6).Background(col.Alpha(0.12)).Border(1, col.Alpha(0.4)).Gap(6).AlignItems(ui.Center).Children(func() {
			widgets.Icon(c, "alert-triangle", 12, col)
			ui.Text(c, it.Message).FontSize(11).TextColor(col)
		})
	}

	// Node Label
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("节点名称", "Node Label")).FontSize(11.5).TextColor(p.Tx3)
		c.Key("wf-node-lbl-" + wf.ID + "-" + sel.ID)
		if ui.TextInput(c, &sel.Label).FillWidth().Label("节点名称").Changed() {
			s.SaveWorkflows()
		}
	})

	// Grouped {x} Variable Picker quick helper
	renderVarPickerBar(c, p, s, wf, sel)

	switch sel.Type {
	case "trigger":
		renderStartSchemaEditor(c, p, s, wf, sel)
	case "agent":
		renderAgentNodeConfig(c, p, s, wf, sel)
	case "cond":
		renderCondBranchesConfig(c, p, s, wf, sel)
	case "tool":
		renderToolNodeConfig(c, p, s, wf, sel)
	case "human":
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, i18n.L("人工检查点模式", "Human Checkpoint Kind")).FontSize(11.5).TextColor(p.Tx3)
			sel.HumanKind = widgets.Select(c, p, firstNonEmptyStr(sel.HumanKind, "approve"), 276, []widgets.SelectOption{
				{Value: "user_input", Label: i18n.L("等待用户输入（对话式暂停）", "Wait for User Input")},
				{Value: "approve", Label: i18n.L("通用人工审批", "General Approval")},
				{Value: "cast_select", Label: i18n.L("角色定妆与人设锁定", "Cast & Look Lock")},
				{Value: "video_review", Label: i18n.L("导演审片与成片确认", "Video Final Review")},
				{Value: "price_confirm", Label: i18n.L("价格 / 预算风控确认", "Price / Budget Guard")},
				{Value: "takeover", Label: i18n.L("浏览器登录 / 验证码接管", "Browser Takeover")},
			}, "检查点模式")
			ui.Text(c, i18n.L("人工审批提示说明", "Approval Prompt")).FontSize(11.5).TextColor(p.Tx3)
			ui.TextArea(c, &sel.Detail).Height(68).FillWidth().Label("审批说明")
		})
	case "output":
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, i18n.L("交付说明", "Delivery Description")).FontSize(11.5).TextColor(p.Tx3)
			ui.TextArea(c, &sel.Detail).Height(56).FillWidth().Label("交付说明")
		})
		renderInputBindingsEditor(c, p, s, wf, sel, i18n.L("结构化输出映射 (End Outputs)", "Structured End Output Mapping"))
	}

	// Node-level ForEach batching & ErrorPolicy (available for agent & tool nodes)
	if sel.Type == "agent" || sel.Type == "tool" {
		renderForEachEditor(c, p, s, wf, sel)
		renderErrorPolicyEditor(c, p, s, wf, sel)
	}
}

func renderVarPickerBar(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	groups := s.CachedAvailableVars(wf, sel.ID)
	if len(groups) == 0 {
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		if widgets.Pill(c, p, "braces", i18n.L("{x} 插入上游变量", "{x} Insert Variable"), s.WfVarPickerOpen).Clicked() {
			s.WfVarPickerOpen = !s.WfVarPickerOpen
		}
		ui.Text(c, fmt.Sprintf(i18n.L("%d 组可用", "%d groups"), len(groups))).FontSize(10.5).TextColor(p.Tx3)
	})
	if !s.WfVarPickerOpen {
		return
	}
	ui.Column(c).FillWidth().Padding(8).Radius(8).Background(p.BgCard).Border(1, p.AccentLine).Gap(6).Children(func() {
		for _, g := range groups {
			ui.Text(c, g.Title).FontSize(10.5).FontWeight(600).TextColor(p.Tx2)
			ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
				for _, v := range g.Vars {
					tok := "{{" + v.Path + "}}"
					if widgets.Pill(c, p, "variable", v.Path, false).Clicked() {
						insertVarIntoNode(sel, tok)
						s.WfVarPickerOpen = false
						s.SaveWorkflows()
					}
				}
			})
		}
	})
}

func insertVarIntoNode(sel *workflow.Node, tok string) {
	switch sel.Type {
	case "agent":
		if sel.Prompt != "" && !strings.HasSuffix(sel.Prompt, " ") {
			sel.Prompt += " "
		}
		sel.Prompt += tok
	case "cond":
		sel.Expr += tok
	case "tool":
		if sel.ToolCfg == nil {
			sel.Detail += tok
			return
		}
		switch sel.ToolCfg.Kind {
		case "image_gen":
			sel.ToolCfg.Prompt += " " + tok
		case "video_gen":
			sel.ToolCfg.MotionPrompt += " " + tok
		case "platform_publish":
			sel.ToolCfg.Title += " " + tok
		case "browser":
			sel.ToolCfg.Value += tok
		case "http":
			sel.ToolCfg.Body += tok
		case "sql":
			sel.ToolCfg.SQL += tok
		case "mcp":
			sel.ToolCfg.MCPArgsJSON += tok
		case "script":
			sel.ToolCfg.ScriptArgs += " " + tok
		default:
			sel.ToolCfg.Command += " " + tok
		}
	default:
		sel.Detail += " " + tok
	}
}

func renderStartSchemaEditor(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, i18n.L("触发说明", "Trigger Description")).FontSize(11.5).TextColor(p.Tx3)
		ui.TextInput(c, &sel.Detail).FillWidth().Label("触发说明")

		ui.Row(c).FillWidth().Padding(6, 8).Radius(7).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
			nextWait := widgets.ToggleSwitch(c, p, sel.WaitForInput, i18n.L("运行前在线程内等待用户输入", "Wait for user input in thread before running"))
			if nextWait != sel.WaitForInput {
				s.PushWorkflowUndo(wf)
				sel.WaitForInput = nextWait
				s.SaveWorkflows()
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, i18n.L("运行前等待用户输入", "Wait for User Input")).FontSize(11.5).FontWeight(500).TextColor(p.Tx)
				ui.Text(c, i18n.L("手动试运行时先在线程内暂停等你输入内容后再继续", "Pause in thread on manual run until user replies")).FontSize(10.2).TextColor(p.Tx3)
			})
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("强类型入参定义 (InputSchema)", "Typed Start Inputs")).FontSize(11.5).FontWeight(600).TextColor(p.Tx2).Grow(1)
			if widgets.Btn(c, p, widgets.BtnDefault, 22, "plus", i18n.L("新增入参", "Add Field"), "").Clicked() {
				s.PushWorkflowUndo(wf)
				sel.InputSchema = append(sel.InputSchema, workflow.VarField{
					Name: fmt.Sprintf("param_%d", len(sel.InputSchema)+1),
					Type: "string",
				})
				s.SaveWorkflows()
			}
		})
		for idx := range sel.InputSchema {
			i := idx
			f := &sel.InputSchema[i]
			ui.Column(c).FillWidth().Padding(6, 8).Radius(7).Background(p.BgCard).Border(1, p.Line).Gap(4).Children(func() {
				ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &f.Name).Grow(1).Placeholder("变量名").Label("变量名")
					f.Type = widgets.Select(c, p, firstNonEmptyStr(f.Type, "string"), 82, []widgets.SelectOption{
						{Value: "string", Label: "string"},
						{Value: "number", Label: "number"},
						{Value: "boolean", Label: "boolean"},
						{Value: "object", Label: "object"},
						{Value: "array", Label: "array"},
						{Value: "file", Label: "file"},
					}, "类型")
					if widgets.IconBtn(c, p, "trash-2", i18n.L("删除入参", "Remove"), 22, p.Red, false).Clicked() {
						s.PushWorkflowUndo(wf)
						sel.InputSchema = append(sel.InputSchema[:i], sel.InputSchema[i+1:]...)
						s.SaveWorkflows()
						return
					}
				})
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &f.Default).Grow(1).Placeholder(i18n.L("默认值", "Default")).Label("默认值")
					if widgets.Pill(c, p, "asterisk", i18n.L("必填", "Req"), f.Required).Clicked() {
						f.Required = !f.Required
						s.SaveWorkflows()
					}
				})
				ui.TextInput(c, &f.Description).FillWidth().Placeholder(i18n.L("字段提示说明（如：短剧题材/故事大纲）", "Field description / prompt hint")).Label("字段说明")
			})
		}
	})
}

func renderAgentNodeConfig(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	// 1. Provider & Model (supports inherited default, synced model, OR arbitrary custom model ID)
	wfDefProv, wfDefModel := s.ResolveWorkflowDefaultModel(wf, "", "")
	effProvID, effModelID := s.ResolveWorkflowNodeModel(wf, *sel, "", "")
	inheritProvName := wfDefProv
	if pv := s.ProviderByID(wfDefProv); pv != nil {
		inheritProvName = pv.Name
	}
	inheritModelLbl := s.ModelLabel(effProvID, wfDefModel)
	if inheritModelLbl == "" {
		inheritModelLbl = wfDefModel
	}

	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c, i18n.L("节点服务商与模型（留空跟随工作流/全局默认）", "Provider & Model (blank = inherit default)")).FontSize(11.5).TextColor(p.Tx3)
		inheritLbl := i18n.L("跟随默认", "Inherit Default")
		if inheritProvName != "" {
			inheritLbl = fmt.Sprintf(i18n.L("跟随默认 (%s)", "Inherit (%s)"), inheritProvName)
		}
		provOpts := []widgets.SelectOption{{Value: "", Label: inheritLbl}}
		for _, pr := range s.Providers {
			lbl := pr.Name
			if pr.Kind == "cli" && pr.Status == "missing" {
				lbl += i18n.L("（未安装）", " (Not installed)")
			}
			provOpts = append(provOpts, widgets.SelectOption{Value: pr.ID, Label: lbl})
		}
		prevProv := sel.Provider
		sel.Provider = widgets.Select(c, p, sel.Provider, 276, provOpts, i18n.L("节点服务商", "Node Provider"))
		if sel.Provider != prevProv {
			if sel.Model != "" && sel.Provider != "" && !s.ProviderOwnsModel(sel.Provider, sel.Model) {
				sel.Model = ""
			}
			s.SaveWorkflows()
		}

		// Friendly 1-click model picker trigger
		modelBtnLabel := ""
		if strings.TrimSpace(sel.Model) == "" {
			if inheritModelLbl != "" {
				modelBtnLabel = fmt.Sprintf(i18n.L("跟随默认 (%s)", "Inherit (%s)"), inheritModelLbl)
			} else {
				modelBtnLabel = i18n.L("跟随默认模型", "Inherit Default Model")
			}
		} else {
			modelBtnLabel = s.ModelLabel(effProvID, sel.Model)
			if modelBtnLabel == "" {
				modelBtnLabel = sel.Model
			}
		}
		pickBtn := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 10).Radius(7).
			Background(p.BgInput).Border(1, p.Line2).AlignItems(ui.Center).Gap(6).
			Cursor(ui.CursorPointer).Label(i18n.L("选择节点模型", "Select Node Model"))
		if pickBtn.Hovered() {
			pickBtn.Border(1, p.Line3)
		}
		pickBtn.Children(func() {
			widgets.Icon(c, "cpu", 13, p.Accent)
			ui.Text(c, modelBtnLabel).FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
			widgets.Icon(c, "chevron-down", 13, p.Tx3)
		})
		if pickBtn.Clicked() {
			var items []state.ContextMenuItem
			items = append(items, state.ContextMenuItem{
				Icon:    "rotate-ccw",
				Label:   fmt.Sprintf(i18n.L("跟随默认 (%s · %s)", "Inherit Default (%s · %s)"), inheritProvName, firstNonEmptyStr(inheritModelLbl, "auto")),
				Checked: sel.Provider == "" && sel.Model == "",
				OnClick: func() {
					sel.Provider = ""
					sel.Model = ""
					s.SaveWorkflows()
				},
			})
			items = append(items, state.ContextMenuItem{Sep: true})
			targetProv := sel.Provider
			if targetProv == "" {
				targetProv = wfDefProv
			}
			for _, pr := range s.Providers {
				prov := pr
				if sel.Provider != "" && prov.ID != sel.Provider {
					continue
				}
				if sel.Provider == "" && prov.ID != targetProv && prov.Status != "ok" {
					continue
				}
				for _, m := range prov.Models {
					mod := m
					items = append(items, state.ContextMenuItem{
						Icon:    "cpu",
						Label:   prov.Name + " · " + mod.Label,
						Checked: sel.Model == mod.ID && (sel.Provider == "" || sel.Provider == prov.ID),
						OnClick: func() {
							sel.Provider = prov.ID
							sel.Model = mod.ID
							s.SaveWorkflows()
						},
					})
				}
			}
			s.OpenContextMenu(i18n.L("选择节点模型", "Select Node Model"), items)
		}

		// Optional free-form custom model ID input + quick reset button
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			c.Key("wf-node-model-" + wf.ID + "-" + sel.ID)
			if ui.TextInput(c, &sel.Model).Grow(1).Placeholder(firstNonEmptyStr(effModelID, i18n.L("自定义模型 ID（留空继承）", "Custom model ID (blank=inherit)"))).Label("自定义模型 ID").Changed() {
				s.SaveWorkflows()
			}
			if sel.Model != "" || sel.Provider != "" {
				if widgets.IconBtn(c, p, "rotate-ccw", i18n.L("重置为跟随默认", "Reset to Inherit Default"), 24, p.Tx3, false).Clicked() {
					sel.Provider = ""
					sel.Model = ""
					s.SaveWorkflows()
				}
			}
		})
	})

	// 2. Custom Endpoint / Sampling Override (BaseURL / Protocol / Vault API Key / Temp / MaxTokens)
	hasOverride := sel.ModelOverride != nil && (sel.ModelOverride.BaseURL != "" || sel.ModelOverride.Temperature != nil || sel.ModelOverride.MaxTokens > 0)
	ui.Column(c).FillWidth().Padding(8).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("节点级自定义端点 / 采样覆盖", "Custom Endpoint & Sampling")).FontSize(11).FontWeight(600).TextColor(p.Tx2).Grow(1)
			if widgets.Pill(c, p, "sliders", i18n.L("自定义", "Override"), sel.ModelOverride != nil).Clicked() {
				if sel.ModelOverride == nil {
					sel.ModelOverride = &workflow.CustomModelOverride{Protocol: "openai"}
				} else {
					sel.ModelOverride = nil
				}
				s.SaveWorkflows()
			}
		})
		if sel.ModelOverride != nil {
			mo := sel.ModelOverride
			ui.TextInput(c, &mo.BaseURL).FillWidth().Placeholder("https://api.deepseek.com/v1").Label("自定义 Base URL")
			mo.Protocol = widgets.Segmented(c, p, firstNonEmptyStr(mo.Protocol, "openai"), 22, []widgets.SegItem{
				{ID: "openai", Label: "OpenAI 兼容"},
				{ID: "anthropic", Label: "Anthropic"},
			}, false)

			// Vault API key input (never written into workflow JSON/YAML!)
			vaultKey := workflow.VaultKeyForNode(wf.ID, sel.ID)
			curKey := ""
			if s.Vault != nil && mo.APIKeyRef == vaultKey {
				curKey, _ = s.Vault.Get(vaultKey)
			}
			keyDraft := curKey
			ui.TextInput(c, &keyDraft).FillWidth().Placeholder(i18n.L("节点专属 API Key（安全存 Vault）", "Node API Key (stored in Vault)")).Label("节点 API Key")
			if keyDraft != curKey && s.Vault != nil {
				if strings.TrimSpace(keyDraft) == "" {
					mo.APIKeyRef = ""
				} else {
					_ = s.Vault.Set(vaultKey, strings.TrimSpace(keyDraft))
					mo.APIKeyRef = vaultKey
				}
				s.SaveWorkflows()
			}

			ui.Row(c).FillWidth().Gap(6).Children(func() {
				tempStr := ""
				if mo.Temperature != nil {
					tempStr = strconv.FormatFloat(*mo.Temperature, 'f', -1, 64)
				}
				ui.TextInput(c, &tempStr).Grow(1).Placeholder("Temp (0.0-2.0)").Label("Temperature")
				if strings.TrimSpace(tempStr) == "" {
					mo.Temperature = nil
				} else if f, err := strconv.ParseFloat(strings.TrimSpace(tempStr), 64); err == nil {
					mo.Temperature = &f
				}
				maxTokStr := ""
				if mo.MaxTokens > 0 {
					maxTokStr = strconv.Itoa(mo.MaxTokens)
				}
				ui.TextInput(c, &maxTokStr).Grow(1).Placeholder("MaxTokens").Label("MaxTokens")
				if n, err := strconv.Atoi(strings.TrimSpace(maxTokStr)); err == nil && n > 0 {
					mo.MaxTokens = n
				} else if strings.TrimSpace(maxTokStr) == "" {
					mo.MaxTokens = 0
				}
			})
		} else if !hasOverride {
			ui.Text(c, i18n.L("默认复用全局服务商配置；开启后可为本节点独立指定端点、密钥和采样参数。", "Uses global provider by default; enable to override endpoint, Vault key & sampling.")).FontSize(10.5).TextColor(p.Tx3)
		}
	})

	// 3. Effort & Subagent Role
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("推理强度", "Reasoning Effort")).FontSize(11.5).TextColor(p.Tx3)
		prevEff := sel.Effort
		sel.Effort = widgets.Segmented(c, p, firstNonEmptyStr(sel.Effort, "高"), 24, []widgets.SegItem{
			{ID: "低", Label: i18n.L("低", "Low")},
			{ID: "中", Label: i18n.L("中", "Med")},
			{ID: "高", Label: i18n.L("高", "High")},
			{ID: "极高", Label: i18n.L("极高", "Max")},
		}, false)
		if sel.Effort != prevEff {
			s.SaveWorkflows()
		}
	})

	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("子代理角色 (Subagent)", "Subagent Role")).FontSize(11.5).TextColor(p.Tx3)
		subOpts := []widgets.SelectOption{{Value: "", Label: i18n.L("默认通用 Agent", "Default Agent")}}
		for _, sd := range s.AvailableSubagents() {
			subOpts = append(subOpts, widgets.SelectOption{Value: sd.Name, Label: sd.Name + " · " + sd.DisplayName})
		}
		sel.SubagentType = widgets.Select(c, p, sel.SubagentType, 276, subOpts, i18n.L("子代理角色", "Subagent Role"))
	})

	// 4. Per-Node MCP Server & Tool Allowlist Binding
	ui.Column(c).FillWidth().Padding(8).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
		ui.Text(c, fmt.Sprintf(i18n.L("节点级 MCP 挂载（已选 %d）", "Per-Node MCP Servers (%d)"), len(sel.MCPBindings))).
			FontSize(11).FontWeight(600).TextColor(p.Tx2)
		if len(s.MCPServers) == 0 {
			ui.Text(c, i18n.L("尚未配置全局 MCP Server（可在「扩展 › MCP」中添加）", "No global MCP servers configured yet.")).FontSize(10.5).TextColor(p.Tx3)
		}
		for _, srv := range s.MCPServers {
			server := srv
			bindIdx := -1
			for bi := range sel.MCPBindings {
				if sel.MCPBindings[bi].ServerID == server.ID {
					bindIdx = bi
					break
				}
			}
			bound := bindIdx >= 0
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				if widgets.Pill(c, p, "plug", server.Name, bound).Clicked() {
					if bound {
						sel.MCPBindings = append(sel.MCPBindings[:bindIdx], sel.MCPBindings[bindIdx+1:]...)
					} else {
						sel.MCPBindings = append(sel.MCPBindings, workflow.MCPNodeBinding{ServerID: server.ID})
					}
					s.SaveWorkflows()
				}
				if !server.Enabled {
					ui.Text(c, i18n.L("(未启用)", "(disabled)")).FontSize(10).TextColor(p.Yellow)
				}
			})
			if bound && len(server.ToolNames) > 0 {
				ui.Row(c).FillWidth().Gap(4).Wrap().Padding(0, 0, 2, 12).Children(func() {
					for _, tn := range server.ToolNames {
						tName := tn
						inList := false
						tPos := -1
						for ti, existing := range sel.MCPBindings[bindIdx].ToolNames {
							if existing == tName {
								inList = true
								tPos = ti
								break
							}
						}
						if widgets.Pill(c, p, "wrench", tName, inList).Clicked() {
							if inList {
								sel.MCPBindings[bindIdx].ToolNames = append(sel.MCPBindings[bindIdx].ToolNames[:tPos], sel.MCPBindings[bindIdx].ToolNames[tPos+1:]...)
							} else {
								sel.MCPBindings[bindIdx].ToolNames = append(sel.MCPBindings[bindIdx].ToolNames, tName)
							}
							s.SaveWorkflows()
						}
					}
				})
			}
		}
	})

	// 5. SystemPrompt & User Prompt
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("系统提示词 (System Prompt，可选)", "System Prompt (Optional)")).FontSize(11.5).TextColor(p.Tx3)
		ui.TextArea(c, &sel.SystemPrompt).Height(52).FillWidth().Placeholder(i18n.L("设定角色身份与约束…", "Role constraints…")).Label("系统提示词")
	})
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("用户指令 Prompt（支持 {{nodeId.field}}）", "User Prompt (supports {{nodeId.field}})")).FontSize(11.5).TextColor(p.Tx3)
		ui.TextArea(c, &sel.Prompt).Height(90).FillWidth().Placeholder(i18n.L("输入 Agent 在此步骤需要执行的任务…", "Enter Agent instructions…")).Label("节点指令")
	})

	// 6. Allowed Workspace Tools (NO per-node Computer Use toggle — strictly global inheritance!)
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, i18n.L("允许工具（Computer Use 统一继承全局设置）", "Allowed Tools (Computer Use follows global setting)")).FontSize(11).TextColor(p.Tx3)
		allTools := []string{"读文件", "写文件", "搜索", "Shell", "HTTP", "SQL", "剪辑", "合规"}
		ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
			for _, tName := range allTools {
				tn := tName
				has := false
				idx := -1
				for i, cur := range sel.Tools {
					if cur == tn {
						has = true
						idx = i
						break
					}
				}
				if widgets.Pill(c, p, "", tn, has).Clicked() {
					if has {
						sel.Tools = append(sel.Tools[:idx], sel.Tools[idx+1:]...)
					} else {
						sel.Tools = append(sel.Tools, tn)
					}
					s.SaveWorkflows()
				}
			}
		})
	})

	// 7. OutputSchema (Structured JSON fields)
	renderOutputSchemaEditor(c, p, s, wf, sel)
}

func renderOutputSchemaEditor(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("结构化 JSON 出参 (OutputSchema)", "Structured OutputSchema")).FontSize(11).FontWeight(600).TextColor(p.Tx2).Grow(1)
			if widgets.Btn(c, p, widgets.BtnDefault, 20, "plus", i18n.L("字段", "Field"), "").Clicked() {
				sel.OutputSchema = append(sel.OutputSchema, workflow.VarField{Name: fmt.Sprintf("field_%d", len(sel.OutputSchema)+1), Type: "string"})
				s.SaveWorkflows()
			}
		})
		for i := range sel.OutputSchema {
			idx := i
			f := &sel.OutputSchema[idx]
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c, &f.Name).Grow(1).Placeholder("key").Label("输出字段名")
				f.Type = widgets.Select(c, p, firstNonEmptyStr(f.Type, "string"), 78, []widgets.SelectOption{
					{Value: "string", Label: "string"},
					{Value: "number", Label: "number"},
					{Value: "boolean", Label: "boolean"},
					{Value: "object", Label: "object"},
					{Value: "array", Label: "array"},
				}, "类型")
				if widgets.IconBtn(c, p, "x", i18n.L("移除", "Remove"), 20, p.Red, false).Clicked() {
					sel.OutputSchema = append(sel.OutputSchema[:idx], sel.OutputSchema[idx+1:]...)
					s.SaveWorkflows()
					return
				}
			})
		}
	})
}

func renderInputBindingsEditor(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node, title string) {
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(p.Tx2).Grow(1)
			if widgets.Btn(c, p, widgets.BtnDefault, 20, "plus", i18n.L("绑定", "Bind"), "").Clicked() {
				sel.Inputs = append(sel.Inputs, workflow.InputBinding{
					Name: fmt.Sprintf("in_%d", len(sel.Inputs)+1),
					Mode: "ref",
					Ref:  "prev.output",
				})
				s.SaveWorkflows()
			}
		})
		for i := range sel.Inputs {
			idx := i
			b := &sel.Inputs[idx]
			ui.Column(c).FillWidth().Padding(6).Radius(6).Background(p.BgCard).Border(1, p.Line).Gap(4).Children(func() {
				ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &b.Name).Grow(1).Placeholder("参数名").Label("入参名")
					b.Mode = widgets.Segmented(c, p, firstNonEmptyStr(b.Mode, "ref"), 20, []widgets.SegItem{
						{ID: "ref", Label: "引用"},
						{ID: "literal", Label: "固定"},
					}, false)
					if widgets.IconBtn(c, p, "x", i18n.L("删除", "Delete"), 20, p.Red, false).Clicked() {
						sel.Inputs = append(sel.Inputs[:idx], sel.Inputs[idx+1:]...)
						s.SaveWorkflows()
						return
					}
				})
				if b.Mode == "literal" {
					ui.TextInput(c, &b.Literal).FillWidth().Placeholder(i18n.L("字面值", "Literal value")).Label("字面值")
				} else {
					ui.TextInput(c, &b.Ref).FillWidth().Placeholder("n1.topic / prev.output").Label("引用变量路径")
				}
			})
		}
	})
}

func renderCondBranchesConfig(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	if len(sel.Branches) == 0 {
		workflow.NormalizeWorkflow(wf)
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("多分支条件路由 (IF / ELIF / ELSE)", "Multi-Branch Router")).FontSize(11.5).FontWeight(600).TextColor(p.Tx2).Grow(1)
			if widgets.Btn(c, p, widgets.BtnDefault, 22, "plus", i18n.L("加分支", "Add Branch"), "").Clicked() {
				s.PushWorkflowUndo(wf)
				newBr := workflow.ConditionBranch{
					ID:    fmt.Sprintf("elif_%d", len(sel.Branches)),
					Label: fmt.Sprintf("分支 %d", len(sel.Branches)),
					Logic: "and",
					Conditions: []workflow.ConditionRule{{
						LeftVar: "prev.ok", Op: "eq", RightMode: "literal", RightVal: "true",
					}},
				}
				// Insert before final ELSE branch if present
				if len(sel.Branches) > 0 && sel.Branches[len(sel.Branches)-1].IsElse {
					last := sel.Branches[len(sel.Branches)-1]
					sel.Branches = append(sel.Branches[:len(sel.Branches)-1], newBr, last)
				} else {
					sel.Branches = append(sel.Branches, newBr)
				}
				s.SaveWorkflows()
			}
		})

		opOpts := []widgets.SelectOption{
			{Value: "eq", Label: "=="},
			{Value: "neq", Label: "!="},
			{Value: "gt", Label: ">"},
			{Value: "gte", Label: ">="},
			{Value: "lt", Label: "<"},
			{Value: "lte", Label: "<="},
			{Value: "contains", Label: "包含"},
			{Value: "not_contains", Label: "不包含"},
			{Value: "is_empty", Label: "为空"},
			{Value: "not_empty", Label: "非空"},
			{Value: "matches", Label: "正则"},
		}

		for bi := range sel.Branches {
			idx := bi
			br := &sel.Branches[idx]
			ui.Column(c).FillWidth().Padding(8).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
					tag := "IF"
					if br.IsElse {
						tag = "ELSE"
					} else if idx > 0 {
						tag = fmt.Sprintf("ELIF %d", idx)
					}
					widgets.Chip(c, p, "git-branch", tag, p.Accent, p.AccentSoft)
					ui.TextInput(c, &br.Label).Grow(1).Label("分支名")
					if !br.IsElse && len(sel.Branches) > 2 {
						if widgets.IconBtn(c, p, "trash-2", i18n.L("删除分支", "Delete Branch"), 20, p.Red, false).Clicked() {
							s.PushWorkflowUndo(wf)
							sel.Branches = append(sel.Branches[:idx], sel.Branches[idx+1:]...)
							s.SaveWorkflows()
							return
						}
					}
				})

				if !br.IsElse {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						br.Logic = widgets.Segmented(c, p, firstNonEmptyStr(br.Logic, "and"), 20, []widgets.SegItem{
							{ID: "and", Label: "全部满足 (AND)"},
							{ID: "or", Label: "任一满足 (OR)"},
						}, false)
						ui.Spacer(c)
						if widgets.Btn(c, p, widgets.BtnGhost, 20, "plus", i18n.L("规则", "Rule"), "").Clicked() {
							br.Conditions = append(br.Conditions, workflow.ConditionRule{LeftVar: "prev.ok", Op: "eq", RightMode: "literal", RightVal: "true"})
							s.SaveWorkflows()
						}
					})
					for ri := range br.Conditions {
						rIdx := ri
						r := &br.Conditions[rIdx]
						ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
							ui.TextInput(c, &r.LeftVar).Grow(1).Placeholder("n1.score").Label("左变量")
							r.Op = widgets.Select(c, p, firstNonEmptyStr(r.Op, "eq"), 64, opOpts, "操作符")
							if r.Op != "is_empty" && r.Op != "not_empty" {
								ui.TextInput(c, &r.RightVal).Grow(1).Placeholder("值").Label("右值")
							}
							if widgets.IconBtn(c, p, "x", i18n.L("移除规则", "Remove"), 18, p.Tx3, false).Clicked() {
								br.Conditions = append(br.Conditions[:rIdx], br.Conditions[rIdx+1:]...)
								s.SaveWorkflows()
								return
							}
						})
					}
					ui.TextInput(c, &br.RawExpr).FillWidth().Placeholder(i18n.L("高级表达式（可选）：{{n5.ok}} && {{n6.exitCode}} == 0", "Optional raw expr")).Label("高级表达式")
				}

				// Batch-apply model / MCP to downstream Agent nodes on this branch
				if widgets.Btn(c, p, widgets.BtnGhost, 22, "wand-2", i18n.L("批量应用当前模型/MCP 到此分支下游", "Batch-apply Model/MCP to branch"), "").Clicked() {
					applied := batchApplyBranchConfig(s, wf, sel.ID, br.ID)
					s.Toast("ok", fmt.Sprintf(i18n.L("已更新该分支下游 %d 个 Agent 节点", "Updated %d downstream Agent nodes"), applied))
				}
			})
		}
	})
}

func batchApplyBranchConfig(s *state.AppState, wf *workflow.Workflow, condID, branchID string) int {
	s.PushWorkflowUndo(wf)
	visited := map[string]bool{}
	var q []string
	for _, e := range wf.Edges {
		if e.From == condID && !e.IsLoop() && e.Branch == branchID {
			if !visited[e.To] {
				visited[e.To] = true
				q = append(q, e.To)
			}
		}
	}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		for _, e := range wf.Edges {
			if e.From == cur && !e.IsLoop() && !visited[e.To] {
				visited[e.To] = true
				q = append(q, e.To)
			}
		}
	}
	var mcpBinds []workflow.MCPNodeBinding
	for _, srv := range s.MCPServers {
		if srv.Enabled {
			mcpBinds = append(mcpBinds, workflow.MCPNodeBinding{ServerID: srv.ID})
		}
	}
	count := 0
	for i := range wf.Nodes {
		if visited[wf.Nodes[i].ID] && wf.Nodes[i].Type == "agent" {
			wf.Nodes[i].Provider = s.ActiveProv
			wf.Nodes[i].Model = s.ActiveModel
			if len(mcpBinds) > 0 {
				wf.Nodes[i].MCPBindings = append([]workflow.MCPNodeBinding(nil), mcpBinds...)
			}
			count++
		}
	}
	s.SaveWorkflows()
	return count
}

func renderToolNodeConfig(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	if sel.ToolCfg == nil {
		sel.ToolCfg = &workflow.ToolConfig{Kind: "shell", Command: sel.Detail}
	}
	tc := sel.ToolCfg
	if tc.Kind == "" {
		tc.Kind = "shell"
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, i18n.L("工具节点类型", "Tool Kind")).FontSize(11.5).TextColor(p.Tx3)
		tc.Kind = widgets.Select(c, p, tc.Kind, 276, []widgets.SelectOption{
			{Value: "image_gen", Label: i18n.L("AI 生图 / 角色定妆 / 商拍", "AI Image / Cast / Product")},
			{Value: "video_gen", Label: i18n.L("分镜图生视频 (I2V / 口型)", "Video Gen (I2V / LipSync)")},
			{Value: "tts_audio", Label: i18n.L("多角色配音 / BGM / 字幕", "TTS Audio + BGM + ASS")},
			{Value: "video_edit", Label: i18n.L("FFmpeg 剪辑 + 剪映草稿", "FFmpeg Edit + Jianying")},
			{Value: "browser", Label: i18n.L("多账号隔离浏览器操控", "Isolated Browser")},
			{Value: "platform_publish", Label: i18n.L("多平台发布 / 草稿箱", "Multi-Platform Publish")},
			{Value: "subworkflow", Label: i18n.L("调用子工作流", "Sub-Workflow")},
			{Value: "script", Label: i18n.L("自定义脚本 (Python/JS/Shell/PS)", "Custom Script")},
			{Value: "shell", Label: i18n.L("Shell 命令", "Shell Command")},
			{Value: "http", Label: i18n.L("HTTP 请求", "HTTP Request")},
			{Value: "sql", Label: i18n.L("SQL 数据库查询", "SQL Query")},
			{Value: "mcp", Label: i18n.L("直连 MCP 工具", "Direct MCP Tool")},
			{Value: "drama", Label: i18n.L("短剧兼容媒资管线 (旧版)", "Legacy Short Drama")},
		}, "工具类型")

		switch tc.Kind {
		case "image_gen":
			tc.MediaMode = widgets.Select(c, p, firstNonEmptyStr(tc.MediaMode, "keyframe"), 276, []widgets.SelectOption{
				{Value: "character_sheet", Label: i18n.L("角色定妆三视图 + 场景概念图", "Character & Scene Sheets")},
				{Value: "keyframe", Label: i18n.L("参考图一致性分镜关键帧", "Ref-Guided Shot Keyframes")},
				{Value: "product_photo", Label: i18n.L("电商 AI 商拍主图 / 场景图", "E-Com Product Photo")},
				{Value: "custom", Label: i18n.L("自定义生图", "Custom Image")},
			}, "生图模式")
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				tc.Aspect = widgets.Select(c, p, firstNonEmptyStr(tc.Aspect, "9:16"), 130, []widgets.SelectOption{
					{Value: "9:16", Label: "9:16 竖屏"},
					{Value: "1:1", Label: "1:1 电商主图"},
					{Value: "3:4", Label: "3:4 小红书"},
					{Value: "16:9", Label: "16:9 横屏"},
				}, "比例")
				vStr := strconv.Itoa(max(1, tc.Variants))
				ui.TextInput(c, &vStr).Grow(1).Placeholder("候选张数(1-4)").Label("候选张数")
				if v, err := strconv.Atoi(strings.TrimSpace(vStr)); err == nil && v >= 1 && v <= 4 {
					tc.Variants = v
				}
			})
			ui.TextArea(c, &tc.Prompt).Height(68).FillWidth().Placeholder(i18n.L("生图提示词（支持 {{n3.output}} / {{shot.visual_prompt}}）", "Image prompt")).Label("生图提示词")

		case "video_gen":
			tc.VideoMode = widgets.Segmented(c, p, firstNonEmptyStr(tc.VideoMode, "i2v"), 22, []widgets.SegItem{
				{ID: "i2v", Label: "图生视频 I2V"},
				{ID: "flf2v", Label: "首尾帧"},
				{ID: "lipsync", Label: "口型驱动"},
			}, false)
			tc.MediaProvider = widgets.Select(c, p, firstNonEmptyStr(tc.MediaProvider, "auto"), 276, []widgets.SelectOption{
				{Value: "auto", Label: i18n.L("自动（优先已配置 API，否则本地 FFmpeg 运镜）", "Auto (API or FFmpeg Motion)")},
				{Value: "kling", Label: "可灵 Kling API"},
				{Value: "jimeng", Label: "即梦 Jimeng API"},
				{Value: "ffmpeg_motion", Label: "本地 FFmpeg ZoomPan"},
			}, "视频引擎")
			ui.TextInput(c, &tc.FirstFrame).FillWidth().Placeholder("{{n8.keyframes}}").Label("首帧参考图")
			ui.TextArea(c, &tc.MotionPrompt).Height(56).FillWidth().Placeholder(i18n.L("运镜与动作描述（留空读取分镜表）", "Motion prompt")).Label("运镜提示词")

		case "tts_audio":
			tc.BGMMood = widgets.Select(c, p, firstNonEmptyStr(tc.BGMMood, "auto"), 276, []widgets.SelectOption{
				{Value: "auto", Label: i18n.L("自动跟随剧本基调", "Auto from Script")},
				{Value: "suspense", Label: "悬疑紧张 (Suspense)"},
				{Value: "romance", Label: "都市甜宠 (Romance)"},
				{Value: "ancient", Label: "古风国韵 (Ancient)"},
				{Value: "action", Label: "热血强节奏 (Action)"},
			}, "BGM 基调")
			tc.SubtitleStyle = widgets.Select(c, p, firstNonEmptyStr(tc.SubtitleStyle, "drama_pop"), 276, []widgets.SelectOption{
				{Value: "drama_pop", Label: "短剧爆款描边大字 (ASS)"},
				{Value: "ecommerce_bold", Label: "电商高亮促销花字 (ASS)"},
				{Value: "clean", Label: "简洁通用字幕"},
			}, "字幕样式")
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				if widgets.Pill(c, p, "file-text", "导出 SRT", tc.ExportSRT).Clicked() {
					tc.ExportSRT = !tc.ExportSRT
					s.SaveWorkflows()
				}
				if widgets.Pill(c, p, "sparkles", "导出 ASS 花字", tc.ExportASS).Clicked() {
					tc.ExportASS = !tc.ExportASS
					s.SaveWorkflows()
				}
			})

		case "video_edit":
			tc.EditEngine = widgets.Select(c, p, firstNonEmptyStr(tc.EditEngine, "auto"), 276, []widgets.SelectOption{
				{Value: "auto", Label: i18n.L("自动（优先 FFmpeg，回退原生编码）", "Auto (FFmpeg -> Native)")},
				{Value: "ffmpeg", Label: "跨平台 FFmpeg"},
				{Value: "jianying_draft", Label: "仅导出剪映草稿"},
				{Value: "native_avf", Label: "macOS AVFoundation"},
			}, "剪辑引擎")
			tc.EditOp = widgets.Select(c, p, firstNonEmptyStr(tc.EditOp, "assemble_drama"), 276, []widgets.SelectOption{
				{Value: "assemble_drama", Label: i18n.L("短剧多轨自动成片合成", "Assemble Drama Episode")},
				{Value: "ecommerce_promo", Label: i18n.L("电商带货混剪 / 裂变素材", "E-Com Promo / A/B Remix")},
				{Value: "burn_subtitles", Label: i18n.L("烧录 ASS 花字字幕", "Burn ASS Subtitles")},
			}, "剪辑操作")
			tc.SubtitleStyle = widgets.Select(c, p, firstNonEmptyStr(tc.SubtitleStyle, "drama_pop"), 276, []widgets.SelectOption{
				{Value: "drama_pop", Label: "短剧爆款花字"},
				{Value: "ecommerce_bold", Label: "电商促销花字"},
				{Value: "clean", Label: "简洁字幕"},
			}, "字幕花字")
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				if widgets.Pill(c, p, "scissors", i18n.L("同步导出剪映草稿", "Export Jianying Draft"), tc.ExportJianying).Clicked() {
					tc.ExportJianying = !tc.ExportJianying
					s.SaveWorkflows()
				}
				if widgets.Pill(c, p, "shield", i18n.L("轻量去重滤镜", "Anti-Dup"), tc.AntiDup).Clicked() {
					tc.AntiDup = !tc.AntiDup
					s.SaveWorkflows()
				}
			})

		case "browser":
			tc.Platform = widgets.Select(c, p, firstNonEmptyStr(tc.Platform, "doudian"), 276, []widgets.SelectOption{
				{Value: "doudian", Label: "抖音电商 / 抖店"},
				{Value: "douyin", Label: "抖音创作者中心"},
				{Value: "xiaohongshu", Label: "小红书 / 专业号"},
				{Value: "qianchuan", Label: "巨量千川"},
				{Value: "taobao", Label: "淘宝 / 天猫"},
				{Value: "1688", Label: "1688 货源网"},
				{Value: "pdd", Label: "拼多多商家版"},
				{Value: "shopify", Label: "Shopify 独立站"},
			}, "目标平台")
			tc.BrowserAction = widgets.Select(c, p, firstNonEmptyStr(tc.BrowserAction, "extract"), 276, []widgets.SelectOption{
				{Value: "extract", Label: "采集页面结构化数据 (extract)"},
				{Value: "open", Label: "打开页面并检测登录态 (open)"},
				{Value: "snapshot", Label: "页面截图与快照 (snapshot)"},
				{Value: "click", Label: "点击控件 (click)"},
				{Value: "fill", Label: "填写表单 (fill)"},
				{Value: "upload", Label: "上传文件 (upload)"},
			}, "浏览器动作")
			ui.TextInput(c, &tc.URL).FillWidth().Placeholder("https://fxg.jinritemai.com").Label("目标 URL")
			ui.TextInput(c, &tc.AccountID).FillWidth().Placeholder(i18n.L("隔离账号 ID（留空按平台匹配默认 Profile）", "Account ID (blank = platform default)")).Label("隔离账号 ID")
			ui.TextInput(c, &tc.Selector).FillWidth().Placeholder(i18n.L("CSS 选择器（可选）", "CSS Selector (optional)")).Label("CSS 选择器")
			ui.TextInput(c, &tc.Value).FillWidth().Placeholder(i18n.L("输入值 / 采集任务标识", "Value / Script Key")).Label("动作参数")

		case "platform_publish":
			tc.Platform = widgets.Select(c, p, firstNonEmptyStr(tc.Platform, "douyin"), 276, []widgets.SelectOption{
				{Value: "douyin", Label: "抖音短视频 / 短剧"},
				{Value: "kuaishou", Label: "快手"},
				{Value: "hongguo", Label: "红果短剧"},
				{Value: "shipinhao", Label: "微信视频号"},
				{Value: "doudian", Label: "抖店商品"},
				{Value: "xiaohongshu", Label: "小红书店铺 / 笔记"},
				{Value: "taobao", Label: "淘宝 / 逛逛"},
				{Value: "shopify", Label: "Shopify"},
			}, "发布平台")
			tc.PublishMode = widgets.Segmented(c, p, firstNonEmptyStr(tc.PublishMode, "draft"), 22, []widgets.SegItem{
				{ID: "draft", Label: i18n.L("投递草稿箱 (安全)", "Draft (Safe)")},
				{ID: "schedule", Label: i18n.L("定时发布", "Schedule")},
				{ID: "publish", Label: i18n.L("正式发布", "Live")},
			}, false)
			ui.TextInput(c, &tc.Title).FillWidth().Placeholder("{{n7.title}} 第{{n1.episode_no}}集").Label("发布标题")
			ui.TextInput(c, &tc.Tags).FillWidth().Placeholder("#AI短剧 #好物推荐").Label("话题标签")
			ui.TextInput(c, &tc.AccountID).FillWidth().Placeholder(i18n.L("发布账号 ID（可选）", "Account ID (optional)")).Label("发布账号 ID")

		case "subworkflow":
			wfOpts := []widgets.SelectOption{{Value: "", Label: i18n.L("选择目标子工作流", "Select Target Sub-Workflow")}}
			for _, other := range s.Workflows {
				if other != nil && other.ID != wf.ID {
					wfOpts = append(wfOpts, widgets.SelectOption{Value: other.ID, Label: other.Name})
				}
			}
			tc.SubWorkflowID = widgets.Select(c, p, tc.SubWorkflowID, 276, wfOpts, "子工作流")

		case "script":
			tc.ScriptLang = widgets.Segmented(c, p, firstNonEmptyStr(tc.ScriptLang, "python"), 24, []widgets.SegItem{
				{ID: "python", Label: "Python"},
				{ID: "javascript", Label: "JS"},
				{ID: "shell", Label: "Shell"},
				{ID: "powershell", Label: "PS"},
			}, false)
			tc.ScriptSource = widgets.Segmented(c, p, firstNonEmptyStr(tc.ScriptSource, "inline"), 22, []widgets.SegItem{
				{ID: "inline", Label: i18n.L("内联脚本", "Inline Code")},
				{ID: "file", Label: i18n.L("本地脚本文件", "Workspace File")},
			}, false)

			if tc.ScriptSource == "file" {
				ui.TextInput(c, &tc.ScriptPath).FillWidth().Placeholder("scripts/clean.py").Label("脚本文件路径")
			} else {
				ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
					if widgets.Btn(c, p, widgets.BtnGhost, 20, "code", "Python JSON 模板", "").Clicked() {
						tc.ScriptLang = "python"
						tc.ScriptCode = "import json, os, sys\ninp = json.load(sys.stdin)\nres = {\"ok\": True, \"received\": inp}\nwith open(os.environ['OMNI_OUTPUT_FILE'], 'w') as f:\n    json.dump(res, f, ensure_ascii=False)\n"
						s.SaveWorkflows()
					}
					if widgets.Btn(c, p, widgets.BtnGhost, 20, "code", "JS JSON 模板", "").Clicked() {
						tc.ScriptLang = "javascript"
						tc.ScriptCode = "import fs from 'node:fs';\nconst inp = JSON.parse(process.env.OMNI_INPUTS_JSON || '{}');\nfs.writeFileSync(process.env.OMNI_OUTPUT_FILE, JSON.stringify({ ok: true, received: inp }));\n"
						s.SaveWorkflows()
					}
				})
				ui.TextArea(c, &tc.ScriptCode).Height(110).FillWidth().Placeholder(i18n.L("从 stdin / OMNI_INPUTS_JSON 读取入参，写入 OMNI_OUTPUT_FILE 输出 JSON…", "Read stdin / OMNI_INPUTS_JSON; write JSON to OMNI_OUTPUT_FILE…")).Label("脚本代码")
			}
			ui.TextInput(c, &tc.ScriptArgs).FillWidth().Placeholder(i18n.L("附加命令行参数（支持 {{n1.var}}）", "Optional script args")).Label("脚本参数")
			ui.TextInput(c, &tc.Interpreter).FillWidth().Placeholder(i18n.L("自定义解释器路径（留空自动探测）", "Custom interpreter (auto)")).Label("解释器路径")
			renderInputBindingsEditor(c, p, s, wf, sel, i18n.L("脚本入参绑定 (JSON stdin / OMNI_IN_*)", "Script Input Bindings"))
			renderOutputSchemaEditor(c, p, s, wf, sel)

		case "http":
			tc.Method = widgets.Segmented(c, p, firstNonEmptyStr(tc.Method, "GET"), 22, []widgets.SegItem{
				{ID: "GET", Label: "GET"},
				{ID: "POST", Label: "POST"},
				{ID: "PUT", Label: "PUT"},
				{ID: "DELETE", Label: "DELETE"},
			}, false)
			ui.TextInput(c, &tc.URL).FillWidth().Placeholder("https://api.example.com/v1/items?q={{n1.topic}}").Label("请求 URL")
			ui.TextArea(c, &tc.Body).Height(72).FillWidth().Placeholder(`{"topic": "{{n1.topic}}"}`).Label("请求 Body")

		case "sql":
			dbOpts := []widgets.SelectOption{{Value: "", Label: i18n.L("选择已配置数据源", "Select DB Source")}}
			for _, d := range s.DBSources {
				dbOpts = append(dbOpts, widgets.SelectOption{Value: d.ID, Label: fmt.Sprintf("%s (%s)", d.Name, d.Dialect)})
			}
			tc.DBSourceID = widgets.Select(c, p, tc.DBSourceID, 276, dbOpts, "数据源")
			ui.TextArea(c, &tc.SQL).Height(86).FillWidth().Placeholder("SELECT * FROM items LIMIT 20;").Label("SQL 语句")

		case "mcp":
			srvOpts := []widgets.SelectOption{{Value: "", Label: i18n.L("选择 MCP Server", "Select MCP Server")}}
			var selectedSrv *state.MCPServer
			for _, srv := range s.MCPServers {
				srvOpts = append(srvOpts, widgets.SelectOption{Value: srv.ID, Label: srv.Name})
				if srv.ID == tc.MCPServerID {
					selectedSrv = srv
				}
			}
			tc.MCPServerID = widgets.Select(c, p, tc.MCPServerID, 276, srvOpts, "MCP Server")
			if selectedSrv != nil && len(selectedSrv.ToolNames) > 0 {
				tOpts := []widgets.SelectOption{{Value: "", Label: i18n.L("选择 MCP 工具", "Select MCP Tool")}}
				for _, tn := range selectedSrv.ToolNames {
					tOpts = append(tOpts, widgets.SelectOption{Value: tn, Label: tn})
				}
				tc.MCPToolName = widgets.Select(c, p, tc.MCPToolName, 276, tOpts, "MCP Tool")
			} else {
				ui.TextInput(c, &tc.MCPToolName).FillWidth().Placeholder("tool_name").Label("MCP 工具名")
			}
			ui.TextArea(c, &tc.MCPArgsJSON).Height(72).FillWidth().Placeholder(`{"query": "{{n1.topic}}"}`).Label("MCP 参数 JSON")

		default: // shell / drama
			ui.TextInput(c, &tc.WorkDir).FillWidth().Placeholder(i18n.L("工作目录（留空为当前项目根目录）", "Working directory (default project root)")).Label("工作目录")
			ui.TextArea(c, &tc.Command).Height(76).FillWidth().Placeholder("go test ./...").Label("Shell 命令")
			sel.Detail = tc.Command
		}
	})
}

func renderForEachEditor(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	enabled := sel.ForEach != nil && sel.ForEach.Enabled
	ui.Column(c).FillWidth().Padding(8).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("数组并发批处理 (ForEach)", "Batch ForEach Iteration")).FontSize(11).FontWeight(600).TextColor(p.Tx2).Grow(1)
			if widgets.Pill(c, p, "layers", i18n.L("开启批处理", "Enable"), enabled).Clicked() {
				if sel.ForEach == nil {
					sel.ForEach = &workflow.ForEachConfig{Enabled: true, ItemsExpr: "{{prev.items}}", ItemVar: "item", Concurrency: 3}
				} else {
					sel.ForEach.Enabled = !sel.ForEach.Enabled
				}
				s.SaveWorkflows()
			}
		})
		if sel.ForEach != nil && sel.ForEach.Enabled {
			fe := sel.ForEach
			ui.TextInput(c, &fe.ItemsExpr).FillWidth().Placeholder("{{n7.shots}}").Label("数组来源表达式")
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				ui.TextInput(c, &fe.ItemVar).Grow(1).Placeholder("item / shot").Label("元素变量名")
				cStr := strconv.Itoa(max(1, fe.Concurrency))
				ui.TextInput(c, &cStr).Grow(1).Placeholder("并发数(1-8)").Label("并发数")
				if v, err := strconv.Atoi(strings.TrimSpace(cStr)); err == nil && v >= 1 && v <= 8 {
					fe.Concurrency = v
				}
			})
			ui.TextInput(c, &fe.FilterExpr).FillWidth().Placeholder(i18n.L("过滤表达式（可选，如 {{item.needs_reroll}} == true）", "Optional filter expr")).Label("元素过滤条件")
		}
	})
}

func renderErrorPolicyEditor(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	ui.Column(c).FillWidth().Padding(8).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("容错与超时策略 (ErrorPolicy)", "Error & Retry Policy")).FontSize(11).FontWeight(600).TextColor(p.Tx2).Grow(1)
			if widgets.Pill(c, p, "shield", i18n.L("配置", "Configure"), sel.ErrorPolicy != nil).Clicked() {
				if sel.ErrorPolicy == nil {
					sel.ErrorPolicy = &workflow.ErrorPolicy{TimeoutSec: 60, OnError: "fail"}
				} else {
					sel.ErrorPolicy = nil
				}
				s.SaveWorkflows()
			}
		})
		if sel.ErrorPolicy != nil {
			ep := sel.ErrorPolicy
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				tStr := strconv.Itoa(ep.TimeoutSec)
				ui.TextInput(c, &tStr).Grow(1).Placeholder("超时(秒)").Label("超时秒数")
				if v, err := strconv.Atoi(strings.TrimSpace(tStr)); err == nil && v >= 0 {
					ep.TimeoutSec = v
				}
				rStr := strconv.Itoa(ep.RetryCount)
				ui.TextInput(c, &rStr).Grow(1).Placeholder("重试次数(0-5)").Label("重试次数")
				if v, err := strconv.Atoi(strings.TrimSpace(rStr)); err == nil && v >= 0 && v <= 5 {
					ep.RetryCount = v
				}
			})
			ep.OnError = widgets.Segmented(c, p, firstNonEmptyStr(ep.OnError, "fail"), 22, []widgets.SegItem{
				{ID: "fail", Label: i18n.L("失败终止", "Fail")},
				{ID: "default", Label: i18n.L("降级默认", "Default")},
				{ID: "error_branch", Label: i18n.L("错误分支", "Err Port")},
			}, false)
			if ep.OnError == "default" {
				ui.TextInput(c, &ep.DefaultValue).FillWidth().Placeholder(i18n.L("失败时输出的默认值", "Fallback default value")).Label("降级默认值")
			}
		}
	})
}

func renderNodeIOInspector(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, sel *workflow.Node) {
	snaps := s.WfNodeSnapshots[wf.ID][sel.ID]
	isPinned := len(sel.PinnedOutput) > 0

	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		if widgets.Btn(c, p, widgets.BtnPrimary, 26, "play", i18n.L("仅试运行此节点", "Run This Node"), "").Clicked() {
			openSingleNodeTestModal(s, wf, sel.ID)
		}
		if isPinned {
			if widgets.Btn(c, p, widgets.BtnDanger, 26, "pin-off", i18n.L("取消 Pin", "Unpin"), "").Clicked() {
				s.UnpinWorkflowNodeOutput(wf.ID, sel.ID)
			}
		} else if len(snaps) > 0 {
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "pin", i18n.L("Pin 输出", "Pin Output"), "").Clicked() {
				last := snaps[len(snaps)-1]
				s.PinWorkflowNodeOutput(wf.ID, sel.ID, last.Outputs)
				s.Toast("ok", i18n.L("已 Pin 节点输出，下次试运行将直接复用", "Pinned node output for next test runs"))
			}
		}
	})

	if len(snaps) == 0 {
		ui.Column(c).FillWidth().Padding(14).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(6).Children(func() {
			ui.Text(c, i18n.L("暂无运行快照", "No Run Snapshots Yet")).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
			ui.Text(c, i18n.L("点击上方「仅试运行此节点」或右上角「试运行」，即可在此逐轮查看真实输入/输出、Token 消耗与报错。", "Run this node or the full workflow to inspect structured I/O, iterations, and errors.")).
				FontSize(11.5).TextColor(p.Tx3)
		})
		return
	}

	if s.WfSelectedSnapIter == nil {
		s.WfSelectedSnapIter = map[string]int{}
	}
	selIdx := s.WfSelectedSnapIter[sel.ID]
	if selIdx < 0 || selIdx >= len(snaps) {
		selIdx = len(snaps) - 1
	}

	if len(snaps) > 1 {
		ui.Row(c).FillWidth().Gap(4).Wrap().Children(func() {
			for i := range snaps {
				idx := i
				lbl := fmt.Sprintf(i18n.L("第 %d 轮", "Iter #%d"), idx+1)
				if widgets.Pill(c, p, "repeat", lbl, idx == selIdx).Clicked() {
					s.WfSelectedSnapIter[sel.ID] = idx
				}
			}
		})
	}

	snap := snaps[selIdx]
	stCol := p.Green
	if snap.Status == "failed" {
		stCol = p.Red
	} else if snap.Status == "warn" || snap.Status == "skipped" {
		stCol = p.Yellow
	} else if snap.Status == "pinned" {
		stCol = p.Accent
	}
	ui.Row(c).FillWidth().Padding(6, 8).Radius(7).Background(stCol.Alpha(0.12)).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, fmt.Sprintf("%s · %.2fs", strings.ToUpper(snap.Status), snap.DurationSec)).Font("monospace").FontSize(11).FontWeight(600).TextColor(stCol).Grow(1)
		if snap.TokensIn > 0 || snap.TokensOut > 0 {
			ui.Text(c, fmt.Sprintf("%d/%d tok", snap.TokensIn, snap.TokensOut)).Font("monospace").FontSize(10.5).TextColor(p.Tx3)
		}
	})

	if snap.Error != "" {
		ui.Column(c).FillWidth().Padding(8).Radius(7).Background(p.Red.Alpha(0.08)).Border(1, p.Red.Alpha(0.35)).Gap(6).Children(func() {
			ui.Text(c, snap.Error).Font("monospace").FontSize(11).TextColor(p.Red)
			if widgets.Btn(c, p, widgets.BtnPrimary, 24, "sparkles", i18n.L("✨ AI 诊断修复", "✨ AI Diagnose & Fix"), "").Clicked() {
				s.DiagnoseWorkflowFailure(wf.ID, sel.ID)
			}
		})
	}

	if len(snap.Inputs) > 0 {
		if b, err := json.MarshalIndent(snap.Inputs, "", "  "); err == nil {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, i18n.L("输入 (Inputs)", "Inputs")).FontSize(11).FontWeight(600).TextColor(p.Tx2)
				ui.Box(c).FillWidth().Padding(8).Radius(7).Background(p.BgCard).Border(1, p.Line).Children(func() {
					ui.Text(c, string(b)).Font("monospace").FontSize(10.5).TextColor(p.Tx2)
				})
			})
		}
	}

	if len(snap.Outputs) > 0 {
		if b, err := json.MarshalIndent(snap.Outputs, "", "  "); err == nil {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, i18n.L("结构化输出 (Outputs)", "Structured Outputs")).FontSize(11).FontWeight(600).TextColor(p.Tx2)
				ui.Box(c).FillWidth().Padding(8).Radius(7).Background(p.BgCard).Border(1, p.Line).Children(func() {
					ui.Text(c, string(b)).Font("monospace").FontSize(10.5).TextColor(p.Tx)
				})
			})
		}
	}

	if snap.ArtifactPath != "" {
		if widgets.Btn(c, p, widgets.BtnDefault, 24, "file-text", i18n.L("打开完整节点产物文件", "Open Full Artifact File"), "").Clicked() {
			s.OpenArtifactFile(snap.ArtifactPath, 1)
		}
	}
}

func renderEdgeInspector(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow, edgeIdx int) {
	edge := &wf.Edges[edgeIdx]
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			widgets.Icon(c, "link-2", 15, p.Accent)
			ui.Text(c, fmt.Sprintf(i18n.L("连线 · %s → %s", "Edge · %s → %s"), edge.From, edge.To)).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.IconBtn(c, p, "trash-2", i18n.L("删除连线", "Delete Edge"), 24, p.Red, false).Clicked() {
				s.PushWorkflowUndo(wf)
				s.DeleteWorkflowEdge(wf, edgeIdx)
				return
			}
		})

		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, i18n.L("连线标签", "Edge Label")).FontSize(11.5).TextColor(p.Tx3)
			ui.TextInput(c, &edge.Label).FillWidth().Placeholder(i18n.L("如：通过 / 返修循环", "e.g. Pass / Retry")).Label("连线标签")
		})

		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, i18n.L("路由分支标识 (Branch)", "Branch Tag")).FontSize(11.5).TextColor(p.Tx3)
			ui.TextInput(c, &edge.Branch).FillWidth().Placeholder("if / elif_1 / else / yes / no / error / fallback").Label("分支标识")
		})

		// Node-to-Node LoopConfig Editor
		ui.Column(c).FillWidth().Padding(8).Radius(8).Background(p.BgCard).Border(1, p.Line).Gap(8).Children(func() {
			isLoop := edge.IsLoop()
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.L("可视化循环回边 (LoopConfig)", "Conditional Loop Edge")).FontSize(11.5).FontWeight(600).TextColor(p.Tx).Grow(1)
				if widgets.Pill(c, p, "repeat", i18n.L("启用循环", "Loop"), isLoop).Clicked() {
					s.PushWorkflowUndo(wf)
					if isLoop {
						edge.Loop = false
						edge.LoopCfg = nil
					} else {
						edge.Loop = true
						edge.MaxIterations = 3
						edge.LoopCfg = &workflow.LoopConfig{
							Enabled:       true,
							Mode:          "while",
							Logic:         "and",
							MaxIterations: 3,
							OnMaxReached:  "continue",
							Conditions: []workflow.ConditionRule{{
								LeftVar: edge.From + ".ok", Op: "neq", RightMode: "literal", RightVal: "true",
							}},
						}
					}
					s.SaveWorkflows()
				}
			})

			if edge.IsLoop() {
				if edge.LoopCfg == nil {
					edge.LoopCfg = edge.EffectiveLoopConfig()
				}
				lc := edge.LoopCfg
				lc.Mode = widgets.Segmented(c, p, firstNonEmptyStr(lc.Mode, "while"), 22, []widgets.SegItem{
					{ID: "while", Label: "While"},
					{ID: "until", Label: "Until"},
					{ID: "count", Label: i18n.L("固定次数", "Count")},
				}, false)

				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.L("最大次数 (1-50)", "Max Iter")).FontSize(11).TextColor(p.Tx3)
					mStr := strconv.Itoa(lc.MaxIterations)
					ui.TextInput(c, &mStr).Width(64).Label("最大循环次数")
					if v, err := strconv.Atoi(strings.TrimSpace(mStr)); err == nil && v >= 1 && v <= 50 {
						lc.MaxIterations = v
						edge.MaxIterations = v
					}
				})

				lc.OnMaxReached = widgets.Segmented(c, p, firstNonEmptyStr(lc.OnMaxReached, "continue"), 22, []widgets.SegItem{
					{ID: "continue", Label: i18n.L("放行下游", "Continue")},
					{ID: "fail", Label: i18n.L("报错停止", "Fail")},
					{ID: "fallback", Label: i18n.L("走兜底边", "Fallback")},
				}, false)

				if lc.Mode != "count" {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.L("循环条件规则", "Loop Conditions")).FontSize(11).TextColor(p.Tx2).Grow(1)
						if widgets.Btn(c, p, widgets.BtnGhost, 20, "plus", i18n.L("加规则", "Rule"), "").Clicked() {
							lc.Conditions = append(lc.Conditions, workflow.ConditionRule{LeftVar: edge.From + ".score", Op: "lt", RightMode: "literal", RightVal: "85"})
							s.SaveWorkflows()
						}
					})
					for ri := range lc.Conditions {
						rIdx := ri
						r := &lc.Conditions[rIdx]
						ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
							ui.TextInput(c, &r.LeftVar).Grow(1).Placeholder("n8.score").Label("循环左变量")
							ui.TextInput(c, &r.Op).Width(48).Placeholder("lt").Label("操作符")
							ui.TextInput(c, &r.RightVal).Grow(1).Placeholder("85").Label("右值")
							if widgets.IconBtn(c, p, "x", i18n.L("移除", "Remove"), 18, p.Tx3, false).Clicked() {
								lc.Conditions = append(lc.Conditions[:rIdx], lc.Conditions[rIdx+1:]...)
								s.SaveWorkflows()
								return
							}
						})
					}
					ui.TextInput(c, &lc.RawExpr).FillWidth().Placeholder(i18n.L("或直接填写表达式：{{n8.score}} < 85", "Or raw expr")).Label("循环表达式")
				}
			}
		})
	})
}

func renderWorkflowInspector(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow) {
	issues := s.CachedWorkflowValidation(wf)
	effProvID, effModelID := s.ResolveWorkflowDefaultModel(wf, "", "")
	activeProvName := s.ActiveProv
	if pv := s.ProviderByID(s.ActiveProv); pv != nil {
		activeProvName = pv.Name
	}
	activeModelLbl := firstNonEmptyStr(s.ModelLabel(s.ActiveProv, s.ActiveModel), s.ActiveModel)
	effModelLbl := firstNonEmptyStr(s.ModelLabel(effProvID, effModelID), effModelID)

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
			widgets.Icon(c, "workflow", 15, p.Accent)
			ui.Text(c, i18n.L("工作流配置", "Workflow Settings")).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, i18n.L("工作流名称", "Workflow Name")).FontSize(11.5).TextColor(p.Tx3)
			c.Key("wf-cfg-name-" + wf.ID)
			if ui.TextInput(c, &wf.Name).FillWidth().Label("工作流名称").Changed() {
				s.SaveWorkflows()
			}
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, i18n.L("工作流描述", "Description")).FontSize(11.5).TextColor(p.Tx3)
			c.Key("wf-cfg-desc-" + wf.ID)
			if ui.TextArea(c, &wf.Desc).Height(64).FillWidth().Label("工作流描述").Changed() {
				s.SaveWorkflows()
			}
		})

		// Default Provider & Model Card (dropdown selector + custom ID + 1-click sync to all Agent nodes)
		ui.Column(c).FillWidth().Padding(10).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(7).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				widgets.Icon(c, "cpu", 13.5, p.Accent)
				ui.Text(c, i18n.L("默认服务商与模型", "Default Provider & Model")).FontSize(11.5).FontWeight(600).TextColor(p.Tx).Grow(1)
				if wf.Defaults.Provider != "" || wf.Defaults.Model != "" {
					if widgets.Btn(c, p, widgets.BtnGhost, 20, "rotate-ccw", i18n.L("跟随全局", "Follow Global"), "").Clicked() {
						s.PushWorkflowUndo(wf)
						wf.Defaults.Provider = ""
						wf.Defaults.Model = ""
						s.SaveWorkflows()
						s.Toast("ok", fmt.Sprintf(i18n.L("已设为跟随全局默认（%s · %s）", "Now following global default (%s · %s)"), activeProvName, activeModelLbl))
					}
				}
			})

			// Provider Select
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				ui.Text(c, i18n.L("默认服务商 / CLI", "Default Provider / CLI")).FontSize(11).TextColor(p.Tx3)
				provOpts := []widgets.SelectOption{
					{Value: "", Label: fmt.Sprintf(i18n.L("跟随全局默认 (%s)", "Follow Global (%s)"), activeProvName)},
				}
				for _, pr := range s.Providers {
					lbl := pr.Name
					if pr.Kind == "cli" && pr.Status == "missing" {
						lbl += i18n.L("（未安装）", " (Not installed)")
					}
					provOpts = append(provOpts, widgets.SelectOption{Value: pr.ID, Label: lbl})
				}
				prevProv := wf.Defaults.Provider
				wf.Defaults.Provider = widgets.Select(c, p, wf.Defaults.Provider, 260, provOpts, i18n.L("工作流默认服务商", "Workflow Default Provider"))
				if wf.Defaults.Provider != prevProv {
					if wf.Defaults.Model != "" && wf.Defaults.Provider != "" && !s.ProviderOwnsModel(wf.Defaults.Provider, wf.Defaults.Model) {
						wf.Defaults.Model = ""
					}
					s.SaveWorkflows()
				}
			})

			// Model Picker Dropdown Button
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				ui.Text(c, i18n.L("默认模型", "Default Model")).FontSize(11).TextColor(p.Tx3)
				staleCrossProv := wf.Defaults.Provider == "" && strings.TrimSpace(wf.Defaults.Model) != "" && !s.ProviderOwnsModel(s.ActiveProv, wf.Defaults.Model)
				displayLbl := ""
				if strings.TrimSpace(wf.Defaults.Model) == "" {
					if wf.Defaults.Provider == "" {
						displayLbl = fmt.Sprintf(i18n.L("跟随全局默认 (%s)", "Follow Global (%s)"), activeModelLbl)
					} else {
						displayLbl = fmt.Sprintf(i18n.L("服务商默认 (%s)", "Provider Default (%s)"), firstNonEmptyStr(effModelLbl, "auto"))
					}
				} else if staleCrossProv {
					displayLbl = fmt.Sprintf(i18n.L("跟随全局 (%s) · 旧值: %s", "Global (%s) · stale: %s"), activeModelLbl, wf.Defaults.Model)
				} else {
					displayLbl = firstNonEmptyStr(s.ModelLabel(effProvID, wf.Defaults.Model), wf.Defaults.Model)
				}

				pickBtn := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 10).Radius(7).
					Background(p.BgInput).Border(1, p.Line2).AlignItems(ui.Center).Gap(6).
					Cursor(ui.CursorPointer).Label(i18n.L("选择工作流默认模型", "Select Workflow Default Model"))
				if pickBtn.Hovered() {
					pickBtn.Border(1, p.Line3)
				}
				pickBtn.Children(func() {
					ui.Text(c, displayLbl).FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
					widgets.Icon(c, "chevron-down", 13, p.Tx3)
				})
				if pickBtn.Clicked() {
					var items []state.ContextMenuItem
					items = append(items, state.ContextMenuItem{
						Icon:    "sparkles",
						Label:   fmt.Sprintf(i18n.L("跟随全局默认 (%s · %s)", "Follow Global (%s · %s)"), activeProvName, activeModelLbl),
						Checked: wf.Defaults.Provider == "" && wf.Defaults.Model == "",
						OnClick: func() {
							s.PushWorkflowUndo(wf)
							wf.Defaults.Provider = ""
							wf.Defaults.Model = ""
							s.SaveWorkflows()
						},
					})
					items = append(items, state.ContextMenuItem{Sep: true})
					// Show models for selected provider first (or all installed providers when following global)
					for _, pr := range s.Providers {
						prov := pr
						if wf.Defaults.Provider != "" && prov.ID != wf.Defaults.Provider {
							continue
						}
						if wf.Defaults.Provider == "" && prov.ID != s.ActiveProv && prov.Status != "ok" {
							continue
						}
						for _, m := range prov.Models {
							mod := m
							items = append(items, state.ContextMenuItem{
								Icon:    "cpu",
								Label:   prov.Name + " · " + mod.Label,
								Checked: effProvID == prov.ID && wf.Defaults.Model == mod.ID,
								OnClick: func() {
									s.PushWorkflowUndo(wf)
									wf.Defaults.Provider = prov.ID
									wf.Defaults.Model = mod.ID
									s.SaveWorkflows()
								},
							})
						}
					}
					s.OpenContextMenu(i18n.L("选择工作流默认模型", "Select Workflow Default Model"), items)
				}

				// Compact editable custom model ID input
				ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					c.Key("wf-cfg-model-" + wf.ID)
					if ui.TextInput(c, &wf.Defaults.Model).Grow(1).Placeholder(firstNonEmptyStr(effModelID, i18n.L("留空自动跟随全局模型", "Blank = follow global model"))).Label("自定义默认模型 ID").Changed() {
						s.SaveWorkflows()
					}
					if wf.Defaults.Model != "" {
						if widgets.IconBtn(c, p, "x", i18n.L("清空以跟随全局默认", "Clear to follow global default"), 24, p.Tx3, false).Clicked() {
							wf.Defaults.Model = ""
							s.SaveWorkflows()
						}
					}
				})

				if staleCrossProv {
					ui.Row(c).FillWidth().Padding(6, 8).Radius(6).Background(p.Yellow.Alpha(0.11)).Border(1, p.Yellow.Alpha(0.35)).AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Text(c, fmt.Sprintf(i18n.L("旧配置「%s」与当前全局「%s」不匹配", "Stale %q differs from active %q"), wf.Defaults.Model, activeModelLbl)).FontSize(10.5).TextColor(p.Yellow).Grow(1)
						if widgets.Btn(c, p, widgets.BtnDefault, 20, "check", i18n.L("跟随全局", "Sync"), "").Clicked() {
							s.PushWorkflowUndo(wf)
							wf.Defaults.Provider = ""
							wf.Defaults.Model = ""
							s.SaveWorkflows()
							s.Toast("ok", fmt.Sprintf(i18n.L("已重置为跟随全局默认（%s）", "Reset to global default (%s)"), activeModelLbl))
						}
					})
				}
			})

			// Batch action: make all Agent nodes in this workflow inherit the workflow default
			agentCount := 0
			pinnedCount := 0
			for _, nd := range wf.Nodes {
				if nd.Type == "agent" {
					agentCount++
					if nd.Provider != "" || nd.Model != "" {
						pinnedCount++
					}
				}
			}
			if agentCount > 0 {
				btnLbl := fmt.Sprintf(i18n.L("统一全部 %d 个 Agent 节点跟随此默认", "Apply Default to All %d Agent Nodes"), agentCount)
				if pinnedCount == 0 {
					btnLbl = fmt.Sprintf(i18n.L("全部 %d 个 Agent 节点已跟随工作流默认", "All %d Agent Nodes Inherit Workflow Default"), agentCount)
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 24, "layers", btnLbl, "").Clicked() && pinnedCount > 0 {
					s.PushWorkflowUndo(wf)
					for i := range wf.Nodes {
						if wf.Nodes[i].Type == "agent" {
							wf.Nodes[i].Provider = ""
							wf.Nodes[i].Model = ""
						}
					}
					s.SaveWorkflows()
					s.Toast("ok", fmt.Sprintf(i18n.L("已将 %d 个 Agent 节点统一为跟随工作流默认（%s）", "Updated %d Agent nodes to inherit workflow default (%s)"), pinnedCount, effModelLbl))
				}
			}
		})

		// Concurrency stepper + Cost cap input (with clear labels & smooth editing!)
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, i18n.L("最大并发数", "Concurrency")).FontSize(11.5).TextColor(p.Tx3)
				conc := max(1, wf.Defaults.Concurrency)
				ui.Row(c).FillWidth().Height(28).Radius(7).Background(p.BgInput).Border(1, p.Line2).AlignItems(ui.Center).Padding(0, 4).Children(func() {
					if widgets.IconBtn(c, p, "minus", i18n.L("减少并发", "Decrease Concurrency"), 22, p.Tx2, false).Clicked() && conc > 1 {
						wf.Defaults.Concurrency = conc - 1
						s.SaveWorkflows()
					}
					ui.Box(c).Grow(1).Center().Children(func() {
						ui.Text(c, strconv.Itoa(conc)).Font("monospace").FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine()
					})
					if widgets.IconBtn(c, p, "plus", i18n.L("增加并发", "Increase Concurrency"), 22, p.Tx2, false).Clicked() && conc < 16 {
						wf.Defaults.Concurrency = conc + 1
						s.SaveWorkflows()
					}
				})
			})
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, i18n.L("费用上限 ($)", "Cost Cap ($)")).FontSize(11.5).TextColor(p.Tx3)
				if s.WfCostCapWfID != wf.ID {
					s.WfCostCapWfID = wf.ID
					s.WfCostCapDraft = strconv.FormatFloat(wf.Defaults.CostCapUSD, 'f', -1, 64)
				}
				c.Key("wf-cfg-cap-" + wf.ID)
				if ui.TextInput(c, &s.WfCostCapDraft).FillWidth().Placeholder("0 = 无上限").Label("费用上限").Changed() {
					trimmed := strings.TrimSpace(s.WfCostCapDraft)
					if trimmed == "" {
						wf.Defaults.CostCapUSD = 0
						s.SaveWorkflows()
					} else if f, err := strconv.ParseFloat(trimmed, 64); err == nil && f >= 0 {
						wf.Defaults.CostCapUSD = f
						s.SaveWorkflows()
					}
				}
			})
		})

		// Static validation summary
		if len(issues) > 0 {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, fmt.Sprintf(i18n.L("静态校验提示 (%d)", "Validation Issues (%d)"), len(issues))).FontSize(11.5).FontWeight(600).TextColor(p.Tx2)
				for _, it := range issues {
					col := p.Yellow
					if it.Severity == "error" {
						col = p.Red
					}
					issue := it
					b := ui.ButtonBase(c).FillWidth().Padding(5, 8).Radius(6).Background(col.Alpha(0.1)).Border(1, col.Alpha(0.35)).
						Justify(ui.Start).Cursor(ui.CursorPointer).Label(issue.Message)
					b.Children(func() {
						ui.Text(c, issue.Message).FontSize(11).TextColor(col)
					})
					if b.Clicked() && issue.NodeID != "" {
						s.WfSelectedID = issue.NodeID
						s.WfSelectedEdge = -1
					}
				}
			})
		} else {
			widgets.Chip(c, p, "circle-check", i18n.L("DAG 静态校验通过", "DAG Validation Passed"), p.Green, p.Green.Alpha(0.14))
		}
	})
}
