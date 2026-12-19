package state

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/policy"
	"omni/internal/workflow"
)

// WfCopilotMsg represents one message turn in the Workflow Copilot chat panel.
type WfCopilotMsg struct {
	ID         string                 `json:"id"`
	Role       string                 `json:"role"` // "user" | "assistant"
	Text       string                 `json:"text"`
	Summary    *workflow.PatchSummary `json:"summary,omitempty"`
	CanUndo    bool                   `json:"canUndo,omitempty"`
	Error      string                 `json:"error,omitempty"`
	CreatedAt  time.Time              `json:"createdAt"`
}

// WfHumanDecision conveys user approval, input values, or rejection+feedback for a suspended interactive workflow gate.
type WfHumanDecision struct {
	Approved bool
	Canceled bool
	Feedback string
	Inputs   map[string]any
}

// WorkflowValidateContext builds a ValidateContext snapshot from current live AppState catalogs.
func (s *AppState) WorkflowValidateContext() *workflow.ValidateContext {
	vctx := &workflow.ValidateContext{
		MCPServers:  make(map[string]bool, len(s.MCPServers)),
		ProviderIDs: make(map[string]bool, len(s.Providers)),
		DBSourceIDs: make(map[string]bool, len(s.DBSources)),
	}
	for _, m := range s.MCPServers {
		if m != nil && m.ID != "" {
			vctx.MCPServers[m.ID] = m.Enabled
		}
	}
	for _, p := range s.Providers {
		if p != nil && p.ID != "" {
			vctx.ProviderIDs[p.ID] = true
		}
	}
	for _, d := range s.DBSources {
		if d != nil && d.ID != "" {
			vctx.DBSourceIDs[d.ID] = true
		}
	}
	return vctx
}

// CachedWorkflowValidation returns revision-cached static validation issues for wf (zero per-frame overhead at 60fps).
func (s *AppState) CachedWorkflowValidation(wf *workflow.Workflow) []workflow.ValidationIssue {
	if wf == nil {
		return nil
	}
	if s.WfCachedValWfID == wf.ID && s.WfCachedValRev == s.WfRevision {
		return s.WfCachedValidation
	}
	issues := workflow.ValidateWorkflow(wf, s.WorkflowValidateContext())
	s.WfCachedValWfID = wf.ID
	s.WfCachedValRev = s.WfRevision
	s.WfCachedValidation = issues
	return issues
}

// CachedAvailableVars returns revision-cached grouped upstream variables for nodeID in wf.
func (s *AppState) CachedAvailableVars(wf *workflow.Workflow, nodeID string) []workflow.VarGroup {
	if wf == nil || nodeID == "" {
		return nil
	}
	key := wf.ID + ":" + nodeID
	if s.WfCachedVarKey == key && s.WfCachedVarRev == s.WfRevision {
		return s.WfCachedVars
	}
	vars := workflow.AvailableVarsForNode(wf, nodeID)
	s.WfCachedVarKey = key
	s.WfCachedVarRev = s.WfRevision
	s.WfCachedVars = vars
	return vars
}

// WorkflowUndoStackFor returns (initializing if needed) the per-workflow Undo/Redo stack.
func (s *AppState) WorkflowUndoStackFor(wfID string) *workflow.WorkflowUndoStack {
	if s.WfUndoStacks == nil {
		s.WfUndoStacks = map[string]*workflow.WorkflowUndoStack{}
	}
	st := s.WfUndoStacks[wfID]
	if st == nil {
		st = &workflow.WorkflowUndoStack{MaxSnapshots: 30}
		s.WfUndoStacks[wfID] = st
	}
	return st
}

// PushWorkflowUndo saves a deep-cloned snapshot before a destructive/meaningful edit.
func (s *AppState) PushWorkflowUndo(wf *workflow.Workflow) {
	if wf == nil {
		return
	}
	s.WorkflowUndoStackFor(wf.ID).Push(wf)
}

// UndoWorkflow restores the previous workflow snapshot from Undo stack.
func (s *AppState) UndoWorkflow(wfID string) bool {
	wf := s.WorkflowByID(wfID)
	if wf == nil {
		return false
	}
	prev := s.WorkflowUndoStackFor(wfID).Undo(wf)
	if prev == nil {
		return false
	}
	*wf = *prev
	s.SaveWorkflows()
	s.Toast("info", i18n.L("已撤销工作流修改", "Undid workflow change"))
	s.Notify()
	return true
}

// RedoWorkflow reapplies an undone workflow snapshot from Redo stack.
func (s *AppState) RedoWorkflow(wfID string) bool {
	wf := s.WorkflowByID(wfID)
	if wf == nil {
		return false
	}
	next := s.WorkflowUndoStackFor(wfID).Redo(wf)
	if next == nil {
		return false
	}
	*wf = *next
	s.SaveWorkflows()
	s.Toast("info", i18n.L("已重做工作流修改", "Redid workflow change"))
	s.Notify()
	return true
}

// BuildCopilotCatalog gathers live Providers, MCPServers, DBSources, current workflow, and issues.
func (s *AppState) BuildCopilotCatalog(wf *workflow.Workflow, failedSnap *workflow.NodeRunSnapshot) workflow.CopilotCatalog {
	cat := workflow.CopilotCatalog{
		FailedSnapshot: failedSnap,
	}
	if wf != nil {
		cat.CurrentWorkflow = wf.Clone()
		cat.Validation = s.CachedWorkflowValidation(wf)
	}
	for _, p := range s.Providers {
		if p == nil {
			continue
		}
		models := make([]string, 0, len(p.Models))
		for _, m := range p.Models {
			models = append(models, m.ID)
		}
		cat.Providers = append(cat.Providers, workflow.CopilotProviderInfo{
			ID:     p.ID,
			Name:   p.Name,
			Kind:   p.Kind,
			Models: models,
		})
	}
	for _, m := range s.MCPServers {
		if m == nil {
			continue
		}
		cat.MCPServers = append(cat.MCPServers, workflow.CopilotMCPInfo{
			ID:        m.ID,
			Name:      m.Name,
			Enabled:   m.Enabled,
			ToolNames: append([]string(nil), m.ToolNames...),
		})
	}
	for _, d := range s.DBSources {
		if d == nil {
			continue
		}
		cat.DBSources = append(cat.DBSources, workflow.CopilotDBInfo{
			ID:      d.ID,
			Name:    d.Name,
			Dialect: string(d.Dialect),
			Env:     d.Env,
		})
	}
	return cat
}

// ApplyCopilotPatchToWorkflow pushes Undo, applies patch atomically, highlights touched nodes, and persists.
func (s *AppState) ApplyCopilotPatchToWorkflow(wfID string, patch *workflow.WorkflowPatch) (workflow.PatchSummary, error) {
	wf := s.WorkflowByID(wfID)
	if wf == nil {
		return workflow.PatchSummary{}, fmt.Errorf("未找到工作流 %q", wfID)
	}
	updated, summary, _, err := workflow.ApplyWorkflowPatch(wf, patch, s.WorkflowValidateContext())
	if err != nil {
		return summary, err
	}
	s.PushWorkflowUndo(wf)
	*wf = *updated
	if s.WfHighlightNodes == nil {
		s.WfHighlightNodes = map[string]time.Time{}
	}
	until := time.Now().Add(3 * time.Second)
	for _, id := range summary.AddedNodes {
		s.WfHighlightNodes[id] = until
	}
	for _, id := range summary.UpdatedNodes {
		s.WfHighlightNodes[id] = until
	}
	s.WfCopilotPendingPatch = nil
	s.SaveWorkflows()
	s.Notify()
	return summary, nil
}

// CreateWorkflowFromNaturalLanguage creates a new blank workflow and runs Workflow Copilot to populate it.
func (s *AppState) CreateWorkflowFromNaturalLanguage(prompt string) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return
	}
	wf := s.CreateWorkflow("blank")
	wf.Name = firstLineSummary(prompt, 24)
	s.WfShowHub = false
	s.WfInspectorOpen = true
	s.WfInspectorTab = "copilot"
	s.SubmitWorkflowCopilot(wf.ID, prompt)
}

// DiagnoseWorkflowFailure asks Workflow Copilot to inspect a failed node's snapshot and propose/apply a fix.
func (s *AppState) DiagnoseWorkflowFailure(wfID, nodeID string) {
	var failedSnap *workflow.NodeRunSnapshot
	if byNode := s.WfNodeSnapshots[wfID]; byNode != nil {
		if list := byNode[nodeID]; len(list) > 0 {
			cp := list[len(list)-1]
			failedSnap = &cp
		}
	}
	msg := fmt.Sprintf("节点 %s 运行失败，请根据错误快照诊断根因并输出精确的修复 Patch。", nodeID)
	if failedSnap != nil && failedSnap.Error != "" {
		msg = fmt.Sprintf("节点 %s 运行失败（错误：%s），请诊断根因并输出修复 Patch。", nodeID, firstLineSummary(failedSnap.Error, 160))
	}
	s.WfInspectorOpen = true
	s.WfInspectorTab = "copilot"
	s.submitWorkflowCopilotWithSnap(wfID, msg, failedSnap)
}

// SubmitWorkflowCopilot sends a multi-turn natural language build/edit request to Workflow Copilot.
func (s *AppState) SubmitWorkflowCopilot(wfID, userMsg string) {
	s.submitWorkflowCopilotWithSnap(wfID, userMsg, nil)
}

func (s *AppState) submitWorkflowCopilotWithSnap(wfID, userMsg string, failedSnap *workflow.NodeRunSnapshot) {
	userMsg = strings.TrimSpace(userMsg)
	if userMsg == "" {
		return
	}
	wf := s.WorkflowByID(wfID)
	if wf == nil {
		return
	}
	if s.WfCopilotMessages == nil {
		s.WfCopilotMessages = map[string][]WfCopilotMsg{}
	}
	s.WfCopilotMessages[wfID] = append(s.WfCopilotMessages[wfID], WfCopilotMsg{
		ID:        fmt.Sprintf("wfc_u_%d", time.Now().UnixNano()),
		Role:      "user",
		Text:      userMsg,
		CreatedAt: time.Now(),
	})

	cat := s.BuildCopilotCatalog(wf, failedSnap)
	sysPrompt := workflow.BuildCopilotSystemPrompt(cat)
	var history []agent.HistoryMessage
	msgs := s.WfCopilotMessages[wfID]
	for i := 0; i < len(msgs)-1; i++ {
		history = append(history, agent.HistoryMessage{Role: msgs[i].Role, Text: msgs[i].Text})
	}

	provID := s.ActiveProv
	modelID := s.ActiveModel
	effort := firstNonEmpty(s.ActiveEffort, "高")
	prov := s.ProviderByID(provID)
	drv, _, diagTitle, diagDetail := s.buildAgentDriver(prov)
	if drv == nil {
		s.WfCopilotMessages[wfID] = append(s.WfCopilotMessages[wfID], WfCopilotMsg{
			ID:        fmt.Sprintf("wfc_a_%d", time.Now().UnixNano()),
			Role:      "assistant",
			Text:      diagTitle + ": " + diagDetail,
			Error:     diagDetail,
			CreatedAt: time.Now(),
		})
		s.Notify()
		return
	}

	workDir := ""
	if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
		workDir = pr.Path
	}
	effectiveModel := s.ResolveEffectiveModelID(provID, modelID, effort)
	extraPATH := strings.Join(cliSearchDirs(), string(os.PathListSeparator))
	previewMode := s.WfCopilotPreviewMode

	runCopilot := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		var textBuf strings.Builder
		sess, err := drv.Start(ctx, agent.StartOptions{
			ProviderID:    provID,
			BinPath:       provBinPath(prov),
			ExtraPATH:     extraPATH,
			Workdir:       workDir,
			Model:         effectiveModel,
			Effort:        agent.Effort(effort),
			Permission:    policy.ReadOnly,
			SubagentDepth: 1,
			SystemPrompt:  sysPrompt,
			History:       history,
			Policy:        s.Policy,
			MaxSteps:      4,
			OnEvent: func(ev agent.Event) {
				if ev.Kind == agent.EvItemDelta && (ev.ItemKind == "" || ev.ItemKind == "text") {
					textBuf.WriteString(ev.Text)
				} else if ev.Kind == agent.EvItemCompleted && (ev.ItemKind == "" || ev.ItemKind == "text") && textBuf.Len() == 0 && ev.Text != "" {
					textBuf.WriteString(ev.Text)
				}
			},
		})
		var replyText string
		var runErr error
		if err != nil {
			runErr = err
		} else {
			runErr = sess.Send(ctx, agent.UserTurn{Text: userMsg})
			_ = sess.Close()
			replyText = strings.TrimSpace(textBuf.String())
		}

		finishOnUI := func() {
			s.WfCopilotBusy = false
			if runErr != nil {
				s.WfCopilotMessages[wfID] = append(s.WfCopilotMessages[wfID], WfCopilotMsg{
					ID:        fmt.Sprintf("wfc_a_%d", time.Now().UnixNano()),
					Role:      "assistant",
					Text:      "Copilot 调用失败：" + runErr.Error(),
					Error:     runErr.Error(),
					CreatedAt: time.Now(),
				})
				s.Notify()
				return
			}
			patch, perr := workflow.ParseWorkflowPatch(replyText)
			if perr != nil {
				s.WfCopilotMessages[wfID] = append(s.WfCopilotMessages[wfID], WfCopilotMsg{
					ID:        fmt.Sprintf("wfc_a_%d", time.Now().UnixNano()),
					Role:      "assistant",
					Text:      firstNonEmpty(replyText, perr.Error()),
					Error:     perr.Error(),
					CreatedAt: time.Now(),
				})
				s.Notify()
				return
			}
			if previewMode {
				s.WfCopilotPendingPatch = patch
				s.WfCopilotMessages[wfID] = append(s.WfCopilotMessages[wfID], WfCopilotMsg{
					ID:        fmt.Sprintf("wfc_a_%d", time.Now().UnixNano()),
					Role:      "assistant",
					Text:      firstNonEmpty(patch.Summary, "已生成工作流变更方案（预览模式），请点击「应用此变更」生效。"),
					CreatedAt: time.Now(),
				})
				s.Notify()
				return
			}
			summary, aerr := s.ApplyCopilotPatchToWorkflow(wfID, patch)
			if aerr != nil {
				s.WfCopilotMessages[wfID] = append(s.WfCopilotMessages[wfID], WfCopilotMsg{
					ID:        fmt.Sprintf("wfc_a_%d", time.Now().UnixNano()),
					Role:      "assistant",
					Text:      "应用变更失败（已自动回滚）：" + aerr.Error(),
					Error:     aerr.Error(),
					CreatedAt: time.Now(),
				})
				s.Notify()
				return
			}
			s.WfCopilotMessages[wfID] = append(s.WfCopilotMessages[wfID], WfCopilotMsg{
				ID:        fmt.Sprintf("wfc_a_%d", time.Now().UnixNano()),
				Role:      "assistant",
				Text:      firstNonEmpty(summary.Summary, "已完成工作流修改并自动校验。"),
				Summary:   &summary,
				CanUndo:   true,
				CreatedAt: time.Now(),
			})
			s.Notify()
		}

		if s.RunOnUI != nil {
			s.dispatchAgentUI(finishOnUI)
		} else {
			finishOnUI()
		}
	}

	s.WfCopilotBusy = true
	s.Notify()
	if s.RunOnUI != nil {
		go runCopilot()
	} else {
		runCopilot()
	}
}

// BuildCoordinatorWorkflowTools builds main-thread Chat-to-Workflow tools (workflow_build and workflow_run)
// so users can create or trigger workflows directly from ordinary thread conversations.
func (s *AppState) BuildCoordinatorWorkflowTools(th *Thread) []agent.ExternalTool {
	return []agent.ExternalTool{
		{
			Spec: agent.ToolSpec{
				Name:        "workflow_build",
				Description: "Create or patch an Omni visual Workflow DAG from structured WorkflowPatch JSON and optionally open it in Workflow Studio.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"workflow_id": map[string]any{"type": "string", "description": "Existing workflow ID to patch; omit to create a new workflow"},
						"name":        map[string]any{"type": "string", "description": "Workflow display name when creating a new workflow"},
						"patch":       map[string]any{"type": "object", "description": "WorkflowPatch object with mode ('replace'|'patch'), summary, workflow or ops"},
					},
					"required": []string{"patch"},
				},
			},
			Execute: func(ctx context.Context, rawArgsJSON string) (string, error) {
				var args struct {
					WorkflowID string                  `json:"workflow_id"`
					Name       string                  `json:"name"`
					Patch      *workflow.WorkflowPatch `json:"patch"`
				}
				if err := json.Unmarshal([]byte(rawArgsJSON), &args); err != nil {
					return "", fmt.Errorf("invalid workflow_build arguments: %w", err)
				}
				if args.Patch == nil {
					return "", fmt.Errorf("workflow_build requires patch object")
				}
				var resText string
				var resErr error
				done := make(chan struct{})
				apply := func() {
					defer close(done)
					wfID := strings.TrimSpace(args.WorkflowID)
					if wfID == "" {
						wf := s.CreateWorkflow("blank")
						if strings.TrimSpace(args.Name) != "" {
							wf.Name = strings.TrimSpace(args.Name)
						}
						wfID = wf.ID
					}
					summary, err := s.ApplyCopilotPatchToWorkflow(wfID, args.Patch)
					if err != nil {
						resErr = err
						return
					}
					wf := s.WorkflowByID(wfID)
					b, _ := json.Marshal(map[string]any{
						"workflow_id": wfID,
						"name":        wf.Name,
						"node_count":  len(wf.Nodes),
						"edge_count":  len(wf.Edges),
						"summary":     summary,
					})
					resText = string(b)
				}
				if s.RunOnUI != nil {
					s.dispatchAgentUI(apply)
					select {
					case <-done:
					case <-ctx.Done():
						return "", ctx.Err()
					}
				} else {
					apply()
				}
				return resText, resErr
			},
		},
		{
			Spec: agent.ToolSpec{
				Name:        "workflow_run",
				Description: "Execute an Omni visual Workflow by ID or name with typed Start inputs. If required inputs from Start.InputSchema are missing, returns missing_inputs so you can ask the user.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"workflow_id": map[string]any{"type": "string", "description": "Workflow ID or exact/partial name"},
						"inputs":      map[string]any{"type": "object", "description": "Key-value map matching the Start node's InputSchema"},
						"brief":       map[string]any{"type": "string", "description": "Optional brief description for the run"},
					},
					"required": []string{"workflow_id"},
				},
			},
			Execute: func(ctx context.Context, rawArgsJSON string) (string, error) {
				var args struct {
					WorkflowID string         `json:"workflow_id"`
					Inputs     map[string]any `json:"inputs"`
					Brief      string         `json:"brief"`
				}
				if err := json.Unmarshal([]byte(rawArgsJSON), &args); err != nil {
					return "", fmt.Errorf("invalid workflow_run arguments: %w", err)
				}
				target := s.WorkflowByID(args.WorkflowID)
				if target == nil {
					q := strings.ToLower(strings.TrimSpace(args.WorkflowID))
					for _, w := range s.Workflows {
						if strings.Contains(strings.ToLower(w.Name), q) || strings.EqualFold(w.Template, q) {
							target = w
							break
						}
					}
				}
				if target == nil {
					return "", fmt.Errorf("未找到工作流 %q", args.WorkflowID)
				}
				// Check required Start.InputSchema fields before running
				var missing []string
				for _, n := range target.Nodes {
					if n.Type == "trigger" {
						for _, f := range n.InputSchema {
							if f.Required && f.Default == "" {
								if args.Inputs == nil {
									missing = append(missing, f.Name)
								} else if v, ok := args.Inputs[f.Name]; !ok || strings.TrimSpace(fmt.Sprintf("%v", v)) == "" {
									missing = append(missing, f.Name)
								}
							}
						}
						break
					}
				}
				if len(missing) > 0 {
					b, _ := json.Marshal(map[string]any{
						"status":         "needs_input",
						"workflow_id":    target.ID,
						"missing_inputs": missing,
					})
					return string(b), nil
				}
				runRes := s.RunWorkflowWithOptions(target, WorkflowRunOptions{
					Thread:         th,
					ProjectID:      s.ProjectID,
					WorkspaceID:    s.Win.Workspace,
					ProviderID:     s.ActiveProv,
					Model:          s.ActiveModel,
					PromptOverride: args.Brief,
					InitialInputs:  args.Inputs,
					TriggerSource:  "chat",
					Async:          false,
				})
				b, _ := json.Marshal(map[string]any{
					"ok":            runRes.OK,
					"workflow_id":   target.ID,
					"report_path":   runRes.DisplayReport,
					"output_dir":    runRes.DisplayDir,
					"video_path":    runRes.VideoPath,
					"summary":       runRes.SummaryText,
					"node_count":    runRes.NodeCount,
				})
				if runRes.Err != nil {
					return string(b), runRes.Err
				}
				return string(b), nil
			},
		},
	}
}
