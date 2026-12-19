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

// triggerWorkflowRunOrModal launches wf in Claude-style conversational thread mode:
// switches directly into the workflow execution thread and pauses inside the thread whenever
// a start trigger (with InputSchema or WaitForInput) or mid-flow human/user_input node requires input.
func triggerWorkflowRunOrModal(s *state.AppState, wf *workflow.Workflow) {
	if wf == nil {
		return
	}
	_ = s.StartWorkflowInteractive(wf, "", nil, "canvas")
}

func openSingleNodeTestModal(s *state.AppState, wf *workflow.Workflow, nodeID string) {
	if wf == nil || nodeID == "" {
		return
	}
	if s.WfLastRunInputs == nil {
		s.WfLastRunInputs = map[string]map[string]string{}
	}
	key := wf.ID + "::" + nodeID
	if s.WfLastRunInputs[key] == nil {
		s.WfLastRunInputs[key] = map[string]string{}
	}
	for _, n := range wf.Nodes {
		if n.ID == nodeID {
			for _, b := range n.Inputs {
				if _, exists := s.WfLastRunInputs[key][b.Name]; !exists {
					if b.Mode == "literal" {
						s.WfLastRunInputs[key][b.Name] = b.Literal
					} else {
						s.WfLastRunInputs[key][b.Name] = ""
					}
				}
			}
			break
		}
	}
	s.WfRunModalNodeID = nodeID
	s.WfRunModalOpen = true
}

func parseTypedInputValue(typ, raw string) any {
	raw = strings.TrimSpace(raw)
	switch strings.ToLower(strings.TrimSpace(typ)) {
	case "number":
		if f, err := strconv.ParseFloat(raw, 64); err == nil {
			return f
		}
	case "boolean":
		if b, err := strconv.ParseBool(raw); err == nil {
			return b
		}
	case "object", "array":
		var parsed any
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			return parsed
		}
	}
	return raw
}

func renderRunModal(c *ui.Context, p theme.Palette, s *state.AppState, wf *workflow.Workflow) {
	isSingle := s.WfRunModalNodeID != ""
	var title string
	var fields []workflow.VarField
	storeKey := wf.ID

	if isSingle {
		storeKey = wf.ID + "::" + s.WfRunModalNodeID
		title = fmt.Sprintf(i18n.L("单节点试运行 · %s", "Test Single Node · %s"), s.WfRunModalNodeID)
		for _, n := range wf.Nodes {
			if n.ID == s.WfRunModalNodeID {
				title = fmt.Sprintf(i18n.L("单节点试运行 · %s (%s)", "Test Node · %s (%s)"), n.Label, n.ID)
				for _, b := range n.Inputs {
					fields = append(fields, workflow.VarField{Name: b.Name, Type: "string", Description: "绑定入参 (" + firstNonEmptyStr(b.Ref, b.Literal) + ")"})
				}
				break
			}
		}
	} else {
		title = fmt.Sprintf(i18n.L("试运行工作流 · %s", "Run Workflow · %s"), wf.Name)
		for _, n := range wf.Nodes {
			if n.Type == "trigger" {
				fields = n.InputSchema
				break
			}
		}
	}
	if s.WfLastRunInputs == nil {
		s.WfLastRunInputs = map[string]map[string]string{}
	}
	if s.WfLastRunInputs[storeKey] == nil {
		s.WfLastRunInputs[storeKey] = map[string]string{}
	}
	vals := s.WfLastRunInputs[storeKey]

	// Backdrop + centered modal card
	ui.Box(c).Absolute().Top(0).Left(0).Fill().Background(ui.Hex("#000000").Alpha(0.55)).Center().Children(func() {
		ui.Column(c).Width(460).MaxHeight(560).Radius(12).Background(p.BgElev).Border(1, p.Line2).
			Shadow(0, 14, 36, 0, p.Shadow2).Padding(16).Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "play", 16, p.Accent)
				ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.Tx).Grow(1)
				if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 24, p.Tx3, false).Clicked() {
					s.WfRunModalOpen = false
				}
			})

			ui.Scroll(c).Grow(1).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					if len(fields) == 0 {
						ui.Text(c, i18n.L("该节点无额外手动覆盖入参，将自动复用上游缓存/Pin 的输出直接执行。", "No manual inputs required; cached/pinned upstream outputs will be reused automatically.")).
							FontSize(12).TextColor(p.Tx2)
					}
					for _, f := range fields {
						field := f
						cur := vals[field.Name]
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							lbl := field.Name + " (" + firstNonEmptyStr(field.Type, "string") + ")"
							if field.Required {
								lbl += " *"
							}
							ui.Text(c, lbl).FontSize(11.5).FontWeight(600).TextColor(p.Tx)
							if field.Description != "" {
								ui.Text(c, field.Description).FontSize(10.5).TextColor(p.Tx3)
							}
							ui.TextInput(c, &cur).FillWidth().Placeholder(field.Default).Label("输入 " + field.Name)
							vals[field.Name] = cur
						})
					}
				})
			})

			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "x", i18n.L("取消", "Cancel"), "").Clicked() {
					s.WfRunModalOpen = false
				}
				runLbl := i18n.L("开始试运行", "Start Run")
				if isSingle {
					runLbl = i18n.L("仅运行此节点", "Run Node")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "play", runLbl, "").Clicked() {
					typedInputs := make(map[string]any, len(fields))
					missingReq := ""
					for _, f := range fields {
						raw := strings.TrimSpace(vals[f.Name])
						if raw == "" && f.Default != "" {
							raw = f.Default
						}
						if f.Required && raw == "" {
							missingReq = f.Name
							break
						}
						if raw != "" {
							typedInputs[f.Name] = parseTypedInputValue(f.Type, raw)
						}
					}
					if missingReq != "" {
						s.Toast("warn", i18n.L("请填写必填入参：", "Missing required input: ")+missingReq)
						return
					}
					s.WfRunModalOpen = false
					if isSingle {
						nodeID := s.WfRunModalNodeID
						s.WfInspectorTab = "io"
						go func() {
							_, err := s.RunWorkflowSingleNode(wf, nodeID, typedInputs)
							s.DispatchUI(func() {
								if err != nil {
									s.Toast("err", i18n.L("单节点运行失败：", "Single-node run failed: ")+err.Error())
								} else {
									s.Toast("ok", i18n.L("单节点试运行完成，请在「运行 I/O」查看结果", "Single-node test completed"))
								}
								s.Notify()
							})
						}()
					} else {
						_ = s.RunWorkflowWithOptions(wf, state.WorkflowRunOptions{
							ProjectID:        s.ProjectID,
							WorkspaceID:      s.Win.Workspace,
							ProviderID:       s.ActiveProv,
							Model:            s.ActiveModel,
							InitialInputs:    typedInputs,
							InteractiveHuman: s.RunOnUI != nil,
							TriggerSource:    "canvas",
							Async:            s.RunOnUI != nil,
						})
					}
				}
			})
		})
	})
}
