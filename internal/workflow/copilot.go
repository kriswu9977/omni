package workflow

import (
	"encoding/json"
	"fmt"
	"strings"
)

// CopilotProviderInfo describes one installed model provider passed to Workflow Copilot.
type CopilotProviderInfo struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Kind   string   `json:"kind"` // "cli" | "api"
	Models []string `json:"models,omitempty"`
}

// CopilotMCPInfo describes one configured MCP server passed to Workflow Copilot.
type CopilotMCPInfo struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Enabled   bool     `json:"enabled"`
	ToolNames []string `json:"toolNames,omitempty"`
}

// CopilotDBInfo describes one configured database source passed to Workflow Copilot.
type CopilotDBInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Dialect string `json:"dialect"`
	Env     string `json:"env,omitempty"`
}

// CopilotCatalog grounds Workflow Copilot in real local Omni environment metadata.
type CopilotCatalog struct {
	Providers       []CopilotProviderInfo `json:"providers,omitempty"`
	MCPServers      []CopilotMCPInfo      `json:"mcpServers,omitempty"`
	DBSources       []CopilotDBInfo       `json:"dbSources,omitempty"`
	CurrentWorkflow *Workflow             `json:"currentWorkflow,omitempty"`
	Validation      []ValidationIssue     `json:"validationIssues,omitempty"`
	FailedSnapshot  *NodeRunSnapshot      `json:"failedSnapshot,omitempty"`
}

// PatchOp represents one incremental graph operation emitted by Workflow Copilot.
type PatchOp struct {
	Op          string     `json:"op"` // add_node|update_node|delete_node|add_edge|update_edge|delete_edge|set_meta|set_start_schema
	Node        *Node      `json:"node,omitempty"`
	NodeID      string     `json:"nodeId,omitempty"`
	Edge        *Edge      `json:"edge,omitempty"`
	From        string     `json:"from,omitempty"`
	To          string     `json:"to,omitempty"`
	Branch      string     `json:"branch,omitempty"`
	Name        string     `json:"name,omitempty"`
	Desc        string     `json:"desc,omitempty"`
	Category    string     `json:"category,omitempty"`
	Defaults    *Defaults  `json:"defaults,omitempty"`
	InputSchema []VarField `json:"inputSchema,omitempty"`
}

// WorkflowPatch is the structured JSON response contract for Workflow Copilot.
type WorkflowPatch struct {
	Mode     string    `json:"mode"` // "replace" | "patch"
	Summary  string    `json:"summary,omitempty"`
	Workflow *Workflow `json:"workflow,omitempty"` // populated when mode == "replace"
	Ops      []PatchOp `json:"ops,omitempty"`      // populated when mode == "patch"
}

// PatchSummary reports human-readable counts of what ApplyWorkflowPatch changed.
type PatchSummary struct {
	Summary       string   `json:"summary"`
	AddedNodes    []string `json:"addedNodes,omitempty"`
	UpdatedNodes  []string `json:"updatedNodes,omitempty"`
	DeletedNodes  []string `json:"deletedNodes,omitempty"`
	AddedEdges    int      `json:"addedEdges,omitempty"`
	UpdatedEdges  int      `json:"updatedEdges,omitempty"`
	DeletedEdges  int      `json:"deletedEdges,omitempty"`
	WarningsCount int      `json:"warningsCount,omitempty"`
}

// BuildCopilotSystemPrompt builds a grounded system prompt for Workflow Copilot.
func BuildCopilotSystemPrompt(cat CopilotCatalog) string {
	var sb strings.Builder
	sb.WriteString("你是 Omni Workflow Studio v2 的专家级工作流编排 Copilot。\n")
	sb.WriteString("请严格根据用户意图与当前本机真实环境目录，输出单个合法 JSON 代码块（```json ... ```），严禁编造不存在的 MCP Server ID、数据源 ID 或 Provider ID。\n\n")
	sb.WriteString("安全边界：\n")
	sb.WriteString("1. Computer Use 统一继承全局开关，严禁在节点 tools 中添加 \"Computer Use\"。\n")
	sb.WriteString("2. 严禁设置或伪造 modelOverride.apiKeyRef。\n")
	sb.WriteString("3. 条件节点 (cond) 使用 branches (IF/ELIF/ELSE + conditions)；循环回边在 edge.loopCfg 中定义 mode (while/until/count), conditions/rawExpr, maxIterations, onMaxReached。\n")
	sb.WriteString("4. 自定义脚本工具节点使用 type:\"tool\", toolCfg:{kind:\"script\", scriptLang:\"python|javascript|shell|powershell\", scriptSource:\"inline|file\", scriptCode:\"...\"}。\n")
	sb.WriteString("5. 多模态短剧与多平台电商专精工具节点：kind 支持 image_gen（角色定妆/垫图生图）、video_gen（图生视频/口型）、tts_audio（多角色配音+SFX+BGM）、video_edit（FFmpeg多轨剪辑+剪映草稿）、browser（多账号浏览器操控）、platform_publish（多平台发布/上架）、subworkflow（子工作流）；批量遍历使用 node.forEach:{enabled:true, itemsExpr:\"{{nX.shots}}\", concurrency:3}。\n\n")
	sb.WriteString("输出 JSON 协议：\n")
	sb.WriteString("- 新建/整体重写: {\"mode\":\"replace\",\"summary\":\"一句话变更说明\",\"workflow\":{...}}\n")
	sb.WriteString("- 增量修改: {\"mode\":\"patch\",\"summary\":\"一句话变更说明\",\"ops\":[{\"op\":\"add_node|update_node|delete_node|add_edge|update_edge|delete_edge|set_meta|set_start_schema\",...}]}\n\n")

	if raw, err := json.Marshal(cat); err == nil {
		sb.WriteString("当前本机目录与工作流状态 JSON：\n```json\n")
		sb.Write(raw)
		sb.WriteString("\n```\n")
	}
	return sb.String()
}

// ParseWorkflowPatch extracts and validates a WorkflowPatch from raw or fenced LLM text.
func ParseWorkflowPatch(text string) (*WorkflowPatch, error) {
	obj, ok := ExtractJSONObject(text)
	if !ok {
		return nil, fmt.Errorf("workflow copilot: 未在回复中找到合法的 JSON Patch")
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	var patch WorkflowPatch
	if err := json.Unmarshal(raw, &patch); err != nil {
		return nil, fmt.Errorf("workflow copilot: 解析 WorkflowPatch 失败: %w", err)
	}
	patch.Mode = strings.ToLower(strings.TrimSpace(patch.Mode))
	if patch.Mode == "" {
		if patch.Workflow != nil {
			patch.Mode = "replace"
		} else if len(patch.Ops) > 0 {
			patch.Mode = "patch"
		}
	}
	switch patch.Mode {
	case "replace":
		if patch.Workflow == nil {
			return nil, fmt.Errorf("workflow copilot: replace 模式缺少 workflow 对象")
		}
	case "patch":
		if len(patch.Ops) == 0 {
			return nil, fmt.Errorf("workflow copilot: patch 模式 ops 为空")
		}
	default:
		return nil, fmt.Errorf("workflow copilot: 不支持的 mode %q", patch.Mode)
	}
	return &patch, nil
}

// ApplyWorkflowPatch atomically applies patch to a deep clone of wf, runs NormalizeWorkflow,
// auto-layouts only newly added nodes, and returns the updated workflow, summary, and validation issues.
func ApplyWorkflowPatch(wf *Workflow, patch *WorkflowPatch, vctx *ValidateContext) (*Workflow, PatchSummary, []ValidationIssue, error) {
	if patch == nil {
		return nil, PatchSummary{}, nil, fmt.Errorf("workflow patch is nil")
	}
	var out *Workflow
	if wf != nil {
		out = wf.Clone()
	} else {
		out = &Workflow{Version: 1, Defaults: Defaults{Concurrency: 2, CostCapUSD: 5.0}}
	}

	summary := PatchSummary{Summary: strings.TrimSpace(patch.Summary)}
	newNodeIDs := map[string]bool{}

	sanitizeNodeAPIKeyRef := func(wfID string, n *Node) error {
		if n == nil || n.ModelOverride == nil {
			return nil
		}
		ref := strings.TrimSpace(n.ModelOverride.APIKeyRef)
		if ref == "" {
			return nil
		}
		allowed := VaultKeyForNode(wfID, n.ID)
		if ref != allowed {
			return fmt.Errorf("安全拒绝：非法 Vault 密钥引用 %q（仅允许 %q）", ref, allowed)
		}
		return nil
	}

	switch patch.Mode {
	case "replace":
		if patch.Workflow == nil {
			return nil, summary, nil, fmt.Errorf("replace patch missing workflow")
		}
		repl := patch.Workflow.Clone()
		if out.ID != "" {
			repl.ID = out.ID
		}
		if out.ProjectID != "" && repl.ProjectID == "" {
			repl.ProjectID = out.ProjectID
		}
		if repl.Version <= 0 {
			repl.Version = max(1, out.Version)
		}
		for i := range repl.Nodes {
			if err := sanitizeNodeAPIKeyRef(repl.ID, &repl.Nodes[i]); err != nil {
				return nil, summary, nil, err
			}
			summary.AddedNodes = append(summary.AddedNodes, repl.Nodes[i].ID)
			if repl.Nodes[i].X == 0 && repl.Nodes[i].Y == 0 {
				newNodeIDs[repl.Nodes[i].ID] = true
			}
		}
		summary.AddedEdges = len(repl.Edges)
		out = repl

	case "patch":
		findNodeIdx := func(id string) int {
			for i := range out.Nodes {
				if out.Nodes[i].ID == id {
					return i
				}
			}
			return -1
		}
		for opIdx, op := range patch.Ops {
			switch strings.ToLower(strings.TrimSpace(op.Op)) {
			case "add_node":
				if op.Node == nil || strings.TrimSpace(op.Node.ID) == "" {
					return nil, summary, nil, fmt.Errorf("op[%d] add_node 缺少 node.id", opIdx)
				}
				if findNodeIdx(op.Node.ID) >= 0 {
					return nil, summary, nil, fmt.Errorf("op[%d] add_node 节点 %q 已存在", opIdx, op.Node.ID)
				}
				nCopy := *op.Node
				if err := sanitizeNodeAPIKeyRef(out.ID, &nCopy); err != nil {
					return nil, summary, nil, err
				}
				out.Nodes = append(out.Nodes, nCopy)
				summary.AddedNodes = append(summary.AddedNodes, nCopy.ID)
				if nCopy.X == 0 && nCopy.Y == 0 {
					newNodeIDs[nCopy.ID] = true
				}

			case "update_node":
				targetID := strings.TrimSpace(op.NodeID)
				if targetID == "" && op.Node != nil {
					targetID = strings.TrimSpace(op.Node.ID)
				}
				idx := findNodeIdx(targetID)
				if idx < 0 || op.Node == nil {
					return nil, summary, nil, fmt.Errorf("op[%d] update_node 未找到节点 %q", opIdx, targetID)
				}
				if err := sanitizeNodeAPIKeyRef(out.ID, op.Node); err != nil {
					return nil, summary, nil, err
				}
				existing := out.Nodes[idx]
				merged := mergeNodePatch(existing, *op.Node)
				out.Nodes[idx] = merged
				summary.UpdatedNodes = append(summary.UpdatedNodes, targetID)

			case "delete_node":
				targetID := strings.TrimSpace(op.NodeID)
				idx := findNodeIdx(targetID)
				if idx < 0 {
					return nil, summary, nil, fmt.Errorf("op[%d] delete_node 未找到节点 %q", opIdx, targetID)
				}
				out.Nodes = append(out.Nodes[:idx], out.Nodes[idx+1:]...)
				kept := out.Edges[:0]
				for _, e := range out.Edges {
					if e.From == targetID || e.To == targetID {
						summary.DeletedEdges++
						continue
					}
					kept = append(kept, e)
				}
				out.Edges = kept
				summary.DeletedNodes = append(summary.DeletedNodes, targetID)

			case "add_edge":
				if op.Edge == nil || op.Edge.From == "" || op.Edge.To == "" {
					return nil, summary, nil, fmt.Errorf("op[%d] add_edge 缺少 from/to", opIdx)
				}
				if findNodeIdx(op.Edge.From) < 0 || findNodeIdx(op.Edge.To) < 0 {
					return nil, summary, nil, fmt.Errorf("op[%d] add_edge 引用不存在的节点 %q -> %q", opIdx, op.Edge.From, op.Edge.To)
				}
				out.Edges = append(out.Edges, *op.Edge)
				summary.AddedEdges++

			case "update_edge":
				if op.Edge == nil {
					return nil, summary, nil, fmt.Errorf("op[%d] update_edge 缺少 edge", opIdx)
				}
				from := op.From
				if from == "" {
					from = op.Edge.From
				}
				to := op.To
				if to == "" {
					to = op.Edge.To
				}
				found := false
				for i := range out.Edges {
					if out.Edges[i].From == from && out.Edges[i].To == to && (op.Branch == "" || out.Edges[i].Branch == op.Branch) {
						out.Edges[i] = *op.Edge
						found = true
						summary.UpdatedEdges++
						break
					}
				}
				if !found {
					return nil, summary, nil, fmt.Errorf("op[%d] update_edge 未找到连线 %q -> %q", opIdx, from, to)
				}

			case "delete_edge":
				kept := out.Edges[:0]
				removed := false
				for _, e := range out.Edges {
					if !removed && e.From == op.From && e.To == op.To && (op.Branch == "" || e.Branch == op.Branch) {
						removed = true
						summary.DeletedEdges++
						continue
					}
					kept = append(kept, e)
				}
				out.Edges = kept

			case "set_meta":
				if op.Name != "" {
					out.Name = op.Name
				}
				if op.Desc != "" {
					out.Desc = op.Desc
				}
				if op.Category != "" {
					out.Category = op.Category
				}
				if op.Defaults != nil {
					out.Defaults = *op.Defaults
				}

			case "set_start_schema":
				for i := range out.Nodes {
					if out.Nodes[i].Type == "trigger" {
						out.Nodes[i].InputSchema = op.InputSchema
						summary.UpdatedNodes = append(summary.UpdatedNodes, out.Nodes[i].ID)
						break
					}
				}

			default:
				return nil, summary, nil, fmt.Errorf("op[%d] 未知操作类型 %q", opIdx, op.Op)
			}
		}
	default:
		return nil, summary, nil, fmt.Errorf("不支持的 patch mode %q", patch.Mode)
	}

	NormalizeWorkflow(out)
	if len(newNodeIDs) > 0 {
		layoutNewNodes(out, newNodeIDs)
	}
	issues := ValidateWorkflow(out, vctx)
	for _, it := range issues {
		if it.Severity == "warn" || it.Severity == "error" {
			summary.WarningsCount++
		}
	}
	return out, summary, issues, nil
}

func mergeNodePatch(base, patch Node) Node {
	out := base
	if patch.Type != "" {
		out.Type = patch.Type
	}
	if patch.Label != "" {
		out.Label = patch.Label
	}
	if patch.Icon != "" {
		out.Icon = patch.Icon
	}
	if patch.X != 0 || patch.Y != 0 {
		out.X = patch.X
		out.Y = patch.Y
	}
	if patch.Provider != "" {
		out.Provider = patch.Provider
	}
	if patch.Model != "" {
		out.Model = patch.Model
	}
	if patch.Effort != "" {
		out.Effort = patch.Effort
	}
	if patch.SubagentType != "" {
		out.SubagentType = patch.SubagentType
	}
	if patch.SystemPrompt != "" {
		out.SystemPrompt = patch.SystemPrompt
	}
	if patch.Prompt != "" {
		out.Prompt = patch.Prompt
	}
	if patch.Tools != nil {
		out.Tools = patch.Tools
	}
	if patch.Perm != "" {
		out.Perm = patch.Perm
	}
	if patch.Expr != "" {
		out.Expr = patch.Expr
	}
	if patch.Detail != "" {
		out.Detail = patch.Detail
	}
	if patch.Inputs != nil {
		out.Inputs = patch.Inputs
	}
	if patch.InputSchema != nil {
		out.InputSchema = patch.InputSchema
	}
	if patch.OutputSchema != nil {
		out.OutputSchema = patch.OutputSchema
	}
	if patch.ModelOverride != nil {
		out.ModelOverride = patch.ModelOverride
	}
	if patch.MCPBindings != nil {
		out.MCPBindings = patch.MCPBindings
	}
	if patch.Branches != nil {
		out.Branches = patch.Branches
	}
	if patch.ToolCfg != nil {
		out.ToolCfg = patch.ToolCfg
	}
	if patch.ForEach != nil {
		out.ForEach = patch.ForEach
	}
	if patch.HumanKind != "" {
		out.HumanKind = patch.HumanKind
	}
	if patch.WaitForInput {
		out.WaitForInput = true
	}
	if patch.ErrorPolicy != nil {
		out.ErrorPolicy = patch.ErrorPolicy
	}
	return out
}

// layoutNewNodes assigns tidy topological coordinates only to nodes in targetIDs, preserving existing node positions.
func layoutNewNodes(wf *Workflow, targetIDs map[string]bool) {
	if wf == nil || len(targetIDs) == 0 {
		return
	}
	inDeg := make(map[string]int, len(wf.Nodes))
	outEdges := make(map[string][]string, len(wf.Nodes))
	for _, n := range wf.Nodes {
		inDeg[n.ID] = 0
	}
	for _, e := range wf.Edges {
		if e.IsLoop() {
			continue
		}
		outEdges[e.From] = append(outEdges[e.From], e.To)
		inDeg[e.To]++
	}
	depth := make(map[string]int, len(wf.Nodes))
	var q []string
	for _, n := range wf.Nodes {
		if inDeg[n.ID] == 0 {
			q = append(q, n.ID)
		}
	}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		for _, nxt := range outEdges[cur] {
			if depth[cur]+1 > depth[nxt] {
				depth[nxt] = depth[cur] + 1
			}
			inDeg[nxt]--
			if inDeg[nxt] == 0 {
				q = append(q, nxt)
			}
		}
	}
	colCount := map[int]int{}
	for _, n := range wf.Nodes {
		if !targetIDs[n.ID] {
			col := int((n.X - 40) / 270)
			if col >= 0 {
				colCount[col]++
			}
		}
	}
	for i := range wf.Nodes {
		n := &wf.Nodes[i]
		if !targetIDs[n.ID] {
			continue
		}
		col := depth[n.ID]
		row := colCount[col]
		colCount[col]++
		n.X = 40 + float32(col)*270
		n.Y = 60 + float32(row)*130
	}
}

// WorkflowUndoStack stores up to MaxSnapshots deep-cloned undo/redo snapshots for one workflow.
type WorkflowUndoStack struct {
	MaxSnapshots int
	undo         []*Workflow
	redo         []*Workflow
}

// Push saves a deep-cloned snapshot onto the undo stack and clears redo history.
func (u *WorkflowUndoStack) Push(wf *Workflow) {
	if u == nil || wf == nil {
		return
	}
	limit := u.MaxSnapshots
	if limit <= 0 {
		limit = 30
	}
	u.undo = append(u.undo, wf.Clone())
	if len(u.undo) > limit {
		u.undo = u.undo[len(u.undo)-limit:]
	}
	u.redo = nil
}

// CanUndo reports whether at least one snapshot is available to undo.
func (u *WorkflowUndoStack) CanUndo() bool { return u != nil && len(u.undo) > 0 }

// CanRedo reports whether at least one snapshot is available to redo.
func (u *WorkflowUndoStack) CanRedo() bool { return u != nil && len(u.redo) > 0 }

// Undo pops the latest snapshot and pushes current onto the redo stack.
func (u *WorkflowUndoStack) Undo(current *Workflow) *Workflow {
	if !u.CanUndo() {
		return nil
	}
	prev := u.undo[len(u.undo)-1]
	u.undo = u.undo[:len(u.undo)-1]
	if current != nil {
		u.redo = append(u.redo, current.Clone())
	}
	return prev.Clone()
}

// Redo pops the latest redo snapshot and pushes current back onto the undo stack.
func (u *WorkflowUndoStack) Redo(current *Workflow) *Workflow {
	if !u.CanRedo() {
		return nil
	}
	next := u.redo[len(u.redo)-1]
	u.redo = u.redo[:len(u.redo)-1]
	if current != nil {
		u.undo = append(u.undo, current.Clone())
	}
	return next.Clone()
}
