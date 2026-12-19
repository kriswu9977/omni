package state

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"omni/internal/agent"
	"omni/internal/mcp"
	"omni/internal/policy"
	"omni/internal/workflow"
)

// wfRunConfigSnapshot is a read-only snapshot of live AppState catalogs captured on the UI thread
// before a DAG run launches so parallel node goroutines never race with foreground UI edits.
type wfRunConfigSnapshot struct {
	Providers         map[string]Provider
	MCPServers        map[string]MCPServer
	DBSources         map[string]DBSource
	DBPasswords       map[string]string
	NodeAPIKeys       map[string]string // nodeID -> Vault secret
	ComputerUseActive bool
	ExtraPATH         string
	HTTPClient        *http.Client
}

func (s *AppState) captureWorkflowRunSnapshot(wf *workflow.Workflow) wfRunConfigSnapshot {
	snap := wfRunConfigSnapshot{
		Providers:         make(map[string]Provider, len(s.Providers)),
		MCPServers:        make(map[string]MCPServer, len(s.MCPServers)),
		DBSources:         make(map[string]DBSource, len(s.DBSources)),
		DBPasswords:       map[string]string{},
		NodeAPIKeys:       map[string]string{},
		ComputerUseActive: s.IsComputerUseActiveForTurn(),
		ExtraPATH:         strings.Join(cliSearchDirs(), string(os.PathListSeparator)),
		HTTPClient:        s.WfTestHTTPClient,
	}
	for _, p := range s.Providers {
		if p != nil && p.ID != "" {
			cp := *p
			cp.Models = append([]agent.ModelInfo(nil), p.Models...)
			snap.Providers[p.ID] = cp
		}
	}
	for _, m := range s.MCPServers {
		if m != nil && m.ID != "" {
			cp := *m
			cp.ToolNames = append([]string(nil), m.ToolNames...)
			snap.MCPServers[m.ID] = cp
		}
	}
	for _, d := range s.DBSources {
		if d != nil && d.ID != "" {
			cp := *d
			snap.DBSources[d.ID] = cp
			if pw := s.dbPassword(d); pw != "" {
				snap.DBPasswords[d.ID] = pw
			}
		}
	}
	if wf != nil && s.Vault != nil {
		for _, n := range wf.Nodes {
			if n.ModelOverride != nil && strings.TrimSpace(n.ModelOverride.APIKeyRef) != "" {
				expected := workflow.VaultKeyForNode(wf.ID, n.ID)
				if strings.TrimSpace(n.ModelOverride.APIKeyRef) == expected {
					if key, err := s.Vault.Get(expected); err == nil && strings.TrimSpace(key) != "" {
						snap.NodeAPIKeys[n.ID] = strings.TrimSpace(key)
					}
				}
			}
		}
	}
	return snap
}

func (snap wfRunConfigSnapshot) mcpClientConfig(srv MCPServer) mcp.ClientConfig {
	return mcp.ClientConfig{
		ID:         srv.ID,
		Name:       srv.Name,
		Transport:  srv.Transport,
		Command:    srv.Command,
		Args:       srv.Args,
		EnvText:    srv.EnvText,
		URL:        srv.URL,
		Headers:    srv.Headers,
		ExtraPATH:  snap.ExtraPATH,
		HTTPClient: snap.HTTPClient,
	}
}

// buildNodeMCPExternalTools builds agent.ExternalTool wrappers for API Agent nodes bound to MCP servers.
func (snap wfRunConfigSnapshot) buildNodeMCPExternalTools(
	ctx context.Context,
	pool *mcp.ClientPool,
	bindings []workflow.MCPNodeBinding,
) ([]agent.ExternalTool, string) {
	if len(bindings) == 0 {
		return nil, ""
	}
	var tools []agent.ExternalTool
	var promptNotes []string
	for _, b := range bindings {
		srv, ok := snap.MCPServers[b.ServerID]
		if !ok || !srv.Enabled {
			continue
		}
		allowSet := map[string]bool{}
		for _, tn := range b.ToolNames {
			tn = strings.TrimSpace(tn)
			if tn != "" {
				allowSet[tn] = true
			}
		}
		var discovered []mcp.MCPToolDesc
		if cl, err := pool.Get(ctx, snap.mcpClientConfig(srv)); err == nil {
			if list, lerr := cl.ListTools(ctx); lerr == nil {
				discovered = list
			}
		}
		// Fallback to cached srv.ToolNames if ListTools wasn't reachable yet
		if len(discovered) == 0 && len(srv.ToolNames) > 0 {
			for _, tn := range srv.ToolNames {
				discovered = append(discovered, mcp.MCPToolDesc{Name: tn, Description: "MCP tool " + tn + " on " + srv.Name})
			}
		}
		slug := sanitizeArtifactSlug(firstNonEmpty(srv.Name, srv.ID))
		var exposedNames []string
		for _, td := range discovered {
			if len(allowSet) > 0 && !allowSet[td.Name] {
				continue
			}
			toolDesc := td
			srvCopy := srv
			extName := fmt.Sprintf("mcp__%s__%s", slug, sanitizeArtifactSlug(td.Name))
			schema := toolDesc.InputSchema
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			exposedNames = append(exposedNames, td.Name)
			tools = append(tools, agent.ExternalTool{
				Spec: agent.ToolSpec{
					Name:        extName,
					Description: firstNonEmpty(toolDesc.Description, fmt.Sprintf("Call MCP tool %s on %s", toolDesc.Name, srvCopy.Name)),
					Parameters:  schema,
				},
				Execute: func(tctx context.Context, rawArgsJSON string) (string, error) {
					var argMap map[string]any
					if strings.TrimSpace(rawArgsJSON) != "" {
						if err := json.Unmarshal([]byte(rawArgsJSON), &argMap); err != nil {
							return "", fmt.Errorf("invalid MCP tool args JSON: %w", err)
						}
					}
					cl, err := pool.Get(tctx, snap.mcpClientConfig(srvCopy))
					if err != nil {
						return "", err
					}
					res, err := cl.CallTool(tctx, toolDesc.Name, argMap)
					if err != nil {
						return "", err
					}
					if res.IsError {
						return res.Text, fmt.Errorf("mcp tool %s error: %s", toolDesc.Name, res.Text)
					}
					return res.Text, nil
				},
			})
		}
		if len(exposedNames) > 0 {
			promptNotes = append(promptNotes, fmt.Sprintf("- MCP Server `%s` (%s): %s", srv.Name, srv.ID, strings.Join(exposedNames, ", ")))
		}
	}
	note := ""
	if len(promptNotes) > 0 {
		note = "\n\n<node_mcp_servers>\n本节点已挂载以下专属 MCP 工具：\n" + strings.Join(promptNotes, "\n") + "\n</node_mcp_servers>"
	}
	return tools, note
}

// writeScopedClaudeMCPConfig writes an ephemeral 0600 MCP config JSON for Claude Code CLI `--mcp-config`.
func (snap wfRunConfigSnapshot) writeScopedClaudeMCPConfig(bindings []workflow.MCPNodeBinding) (string, func()) {
	if len(bindings) == 0 {
		return "", func() {}
	}
	servers := map[string]any{}
	for _, b := range bindings {
		srv, ok := snap.MCPServers[b.ServerID]
		if !ok || !srv.Enabled {
			continue
		}
		key := firstNonEmpty(srv.Name, srv.ID)
		if strings.EqualFold(srv.Transport, "stdio") {
			entry := map[string]any{
				"command": srv.Command,
				"args":    mcp.SplitShellArgs(srv.Args),
			}
			if env := mcp.ParseKeyValueLines(srv.EnvText, "="); len(env) > 0 {
				entry["env"] = env
			}
			servers[key] = entry
		} else {
			entry := map[string]any{
				"type": strings.ToLower(firstNonEmpty(srv.Transport, "http")),
				"url":  srv.URL,
			}
			if hdrs := mcp.ParseKeyValueLines(srv.Headers, ":"); len(hdrs) > 0 {
				entry["headers"] = hdrs
			}
			servers[key] = entry
		}
	}
	if len(servers) == 0 {
		return "", func() {}
	}
	raw, err := json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
	if err != nil {
		return "", func() {}
	}
	f, err := os.CreateTemp("", "omni-wf-mcp-*.json")
	if err != nil {
		return "", func() {}
	}
	path := f.Name()
	_ = f.Chmod(0o600)
	_, _ = f.Write(raw)
	_ = f.Close()
	return path, func() { _ = os.Remove(path) }
}

// executeWorkflowHTTPTool runs a specialized HTTP tool node with bounded 4MB body read and JSON parsing.
func executeWorkflowHTTPTool(
	ctx context.Context,
	cfg *workflow.ToolConfig,
	scope *workflow.EvalScope,
	curNodeID string,
	timeoutSec int,
	customClient *http.Client,
) (map[string]any, string, error) {
	if cfg == nil || strings.TrimSpace(cfg.URL) == "" {
		return nil, "", fmt.Errorf("HTTP 节点缺少请求 URL")
	}
	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodGet
	}
	urlStr := strings.TrimSpace(workflow.RenderTemplate(cfg.URL, scope, curNodeID))
	rawBody := strings.TrimSpace(cfg.Body)
	var bodyStr string
	if rawBody != "" {
		if strings.HasPrefix(rawBody, "{") || strings.HasPrefix(rawBody, "[") {
			bodyStr = workflow.RenderJSONTemplate(rawBody, scope, curNodeID)
		} else {
			bodyStr = workflow.RenderTemplate(rawBody, scope, curNodeID)
		}
	}
	if timeoutSec <= 0 {
		timeoutSec = 30
	}
	hctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	var bodyReader io.Reader
	if bodyStr != "" && method != http.MethodGet && method != http.MethodHead {
		bodyReader = strings.NewReader(bodyStr)
	}
	req, err := http.NewRequestWithContext(hctx, method, urlStr, bodyReader)
	if err != nil {
		return nil, "", err
	}
	hasCT := false
	for k, v := range cfg.Headers {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if strings.EqualFold(k, "Content-Type") {
			hasCT = true
		}
		req.Header.Set(k, workflow.RenderTemplate(v, scope, curNodeID))
	}
	if !hasCT && bodyStr != "" && (strings.HasPrefix(bodyStr, "{") || strings.HasPrefix(bodyStr, "[")) {
		req.Header.Set("Content-Type", "application/json")
	}

	hc := customClient
	if hc == nil {
		hc = &http.Client{Timeout: time.Duration(timeoutSec) * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, "", err
	}
	bodyText := string(respBytes)
	hdrs := map[string]string{}
	for k, vals := range resp.Header {
		hdrs[k] = strings.Join(vals, ", ")
	}
	var parsedJSON any
	if err := json.Unmarshal(bytesTrimSpace(respBytes), &parsedJSON); err != nil {
		parsedJSON = nil
	}
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	fields := map[string]any{
		"statusCode": resp.StatusCode,
		"body":       bodyText,
		"json":       parsedJSON,
		"headers":    hdrs,
		"ok":         ok,
		"output":     bodyText,
	}
	outText := fmt.Sprintf("HTTP %s %s -> %d\n\n```text\n%s\n```", method, urlStr, resp.StatusCode, truncateRunes(bodyText, 4000))
	if !ok {
		return fields, outText, fmt.Errorf("HTTP %d: %s", resp.StatusCode, firstLineSummary(bodyText, 120))
	}
	return fields, outText, nil
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func truncateRunes(s string, maxR int) string {
	r := []rune(s)
	if len(r) <= maxR {
		return s
	}
	return string(r[:maxR]) + "\n…[已截断]"
}

// executeWorkflowSQLTool executes a specialized SQL tool node using the thread-safe executeDBQuery helper.
func executeWorkflowSQLTool(
	ctx context.Context,
	cfg *workflow.ToolConfig,
	snap wfRunConfigSnapshot,
	scope *workflow.EvalScope,
	curNodeID string,
) (map[string]any, string, error) {
	if cfg == nil || strings.TrimSpace(cfg.DBSourceID) == "" {
		return nil, "", fmt.Errorf("SQL 节点未绑定数据源")
	}
	ds, ok := snap.DBSources[cfg.DBSourceID]
	if !ok {
		return nil, "", fmt.Errorf("未找到数据源 %q", cfg.DBSourceID)
	}
	sqlText := strings.TrimSpace(workflow.RenderTemplate(cfg.SQL, scope, curNodeID))
	if sqlText == "" {
		return nil, "", fmt.Errorf("SQL 节点缺少查询语句")
	}
	res, err := executeDBQuery(ctx, ds, snap.DBPasswords[ds.ID], sqlText)
	if err != nil {
		return map[string]any{"ok": false, "rowCount": 0}, "", err
	}
	cols := make([]string, 0, len(res.Columns))
	for _, c := range res.Columns {
		cols = append(cols, c.Name)
	}
	rows := make([]map[string]any, 0, len(res.Rows))
	for _, r := range res.Rows {
		rowMap := make(map[string]any, len(cols))
		for i, col := range cols {
			if i < len(r) {
				rowMap[col] = r[i]
			}
		}
		rows = append(rows, rowMap)
	}
	previewJSON, _ := json.MarshalIndent(rows, "", "  ")
	fields := map[string]any{
		"rows":     rows,
		"rowCount": len(rows),
		"columns":  cols,
		"ok":       true,
		"output":   string(previewJSON),
	}
	outText := fmt.Sprintf("SQL (%s · %d 行 · %dms)：\n```sql\n%s\n```\n\n```json\n%s\n```",
		ds.Name, len(rows), res.DurationMs, sqlText, truncateRunes(string(previewJSON), 4000))
	return fields, outText, nil
}

// executeWorkflowMCPTool directly invokes a configured MCP server tool.
func executeWorkflowMCPTool(
	ctx context.Context,
	cfg *workflow.ToolConfig,
	snap wfRunConfigSnapshot,
	pool *mcp.ClientPool,
	scope *workflow.EvalScope,
	curNodeID string,
) (map[string]any, string, error) {
	if cfg == nil || strings.TrimSpace(cfg.MCPServerID) == "" || strings.TrimSpace(cfg.MCPToolName) == "" {
		return nil, "", fmt.Errorf("MCP 工具节点缺少 Server 或 Tool 配置")
	}
	srv, ok := snap.MCPServers[cfg.MCPServerID]
	if !ok {
		return nil, "", fmt.Errorf("未找到 MCP Server %q", cfg.MCPServerID)
	}
	if !srv.Enabled {
		return nil, "", fmt.Errorf("MCP Server %q 当前未启用", srv.Name)
	}
	argsMap := map[string]any{}
	if raw := strings.TrimSpace(cfg.MCPArgsJSON); raw != "" {
		rendered := workflow.RenderJSONTemplate(raw, scope, curNodeID)
		if err := json.Unmarshal([]byte(rendered), &argsMap); err != nil {
			return nil, "", fmt.Errorf("MCP 参数 JSON 解析失败: %w", err)
		}
	}
	cl, err := pool.Get(ctx, snap.mcpClientConfig(srv))
	if err != nil {
		return nil, "", err
	}
	res, err := cl.CallTool(ctx, cfg.MCPToolName, argsMap)
	if err != nil {
		return nil, "", err
	}
	fields := map[string]any{
		"result":  res.Result,
		"text":    res.Text,
		"isError": res.IsError,
		"ok":      !res.IsError,
		"output":  res.Text,
	}
	outText := fmt.Sprintf("MCP `%s` / `%s`:\n\n%s", srv.Name, cfg.MCPToolName, truncateRunes(res.Text, 4000))
	if res.IsError {
		return fields, outText, fmt.Errorf("MCP 工具返回错误: %s", firstLineSummary(res.Text, 120))
	}
	return fields, outText, nil
}

// ApproveWorkflowHuman resolves a waiting interactive human checkpoint node.
func (s *AppState) ApproveWorkflowHuman(runID, nodeID string, approved bool, feedback string) bool {
	return s.SubmitWorkflowGateReply(runID, nodeID, feedback, false, approved, false)
}

func coerceGateFieldValue(typ, raw string) any {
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

// SubmitWorkflowGateReply resolves a suspended interactive workflow gate (start_input, user_input, or approval/takeover).
func (s *AppState) SubmitWorkflowGateReply(runID, nodeID, replyText string, useDefaults, approved, canceled bool) bool {
	key := runID + ":" + nodeID
	s.WfRunsMu.Lock()
	ch, ok := s.WfHumanGates[key]
	gate := s.WfPendingGates[key]
	if gate == nil && s.WfPendingHuman != nil && s.WfPendingHuman.RunID == runID && s.WfPendingHuman.NodeID == nodeID {
		gate = s.WfPendingHuman
	}
	if ok {
		delete(s.WfHumanGates, key)
	}
	s.WfRunsMu.Unlock()
	if !ok {
		return false
	}

	replyText = strings.TrimSpace(replyText)
	dec := WfHumanDecision{
		Approved: approved,
		Canceled: canceled,
		Feedback: replyText,
	}

	if !canceled && gate != nil && len(gate.Fields) > 0 {
		inputs := make(map[string]any, len(gate.Fields))
		for _, f := range gate.Fields {
			if f.Name == "" {
				continue
			}
			raw := ""
			if gate.DraftInputs != nil {
				raw = strings.TrimSpace(gate.DraftInputs[f.Name])
			}
			if f.Name == gate.PrimaryField && replyText != "" {
				raw = replyText
			}
			if raw == "" && f.Default != "" && (useDefaults || f.Name != gate.PrimaryField || replyText == "") {
				raw = strings.TrimSpace(f.Default)
			}
			if raw != "" {
				inputs[f.Name] = coerceGateFieldValue(f.Type, raw)
			}
		}
		if len(inputs) > 0 {
			dec.Inputs = inputs
		}
		if dec.Feedback == "" && gate.PrimaryField != "" {
			if v, ok := inputs[gate.PrimaryField]; ok {
				dec.Feedback = strings.TrimSpace(fmt.Sprintf("%v", v))
			}
		}
	}

	s.removePendingHumanGate(runID, nodeID)
	select {
	case ch <- dec:
		s.Notify()
		return true
	default:
		return false
	}
}

func interpretApprovalReply(text string, hasRevisionLoop bool) bool {
	t := strings.TrimSpace(text)
	low := strings.ToLower(t)
	if t == "" {
		return true
	}
	for _, kw := range []string{"打回", "重做", "重绘", "重写", "重剪", "修改", "改一下", "调整", "不行", "拒绝", "不通过", "reject", "revise", "redo", "deny", "no"} {
		if low == kw || strings.HasPrefix(low, kw) || strings.Contains(low, "打回") || strings.Contains(low, "重绘") || strings.Contains(low, "重做") {
			return false
		}
	}
	for _, kw := range []string{"同意", "通过", "批准", "确认", "继续", "可以", "行", "好", "ok", "yes", "approve", "approved", "lgtm", "go", "pass"} {
		if low == kw || strings.HasPrefix(low, kw) {
			return true
		}
	}
	if hasRevisionLoop {
		return false
	}
	return true
}

// ResolveThreadWorkflowInput checks whether th currently has a suspended workflow gate waiting
// for user input; if so, it appends the user's message to the thread and wakes the workflow.
func (s *AppState) ResolveThreadWorkflowInput(th *Thread, text string) bool {
	if th == nil {
		return false
	}
	g := s.PendingWorkflowGateForThread(th.ID)
	if g == nil {
		return false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}

	ctxCopy := make([]agent.ContextRef, len(s.DraftCtx))
	copy(ctxCopy, s.DraftCtx)
	th.Messages = append(th.Messages, ThreadMessage{
		ID:       nextID("m"),
		Role:     "user",
		Text:     text,
		Contexts: ctxCopy,
	})
	th.ScrollToBottomSeq++
	s.DraftText = ""
	s.DraftCtx = nil
	s.SuggestOpen = ""
	s.SuggestDismissedText = ""

	approved := true
	switch g.HumanKind {
	case "start_input", "user_input":
		approved = true
	default:
		approved = interpretApprovalReply(text, g.HasRevisionLoop)
	}
	return s.SubmitWorkflowGateReply(g.RunID, g.NodeID, text, false, approved, false)
}

// PinWorkflowNodeOutput pins structured outputs on a node for subsequent test runs (session-only).
func (s *AppState) PinWorkflowNodeOutput(wfID, nodeID string, outputs map[string]any) {
	wf := s.WorkflowByID(wfID)
	if wf == nil {
		return
	}
	for i := range wf.Nodes {
		if wf.Nodes[i].ID == nodeID {
			cp := make(map[string]any, len(outputs))
			for k, v := range outputs {
				cp[k] = v
			}
			wf.Nodes[i].PinnedOutput = cp
			s.Notify()
			return
		}
	}
}

// UnpinWorkflowNodeOutput clears session-only pinned output on a node.
func (s *AppState) UnpinWorkflowNodeOutput(wfID, nodeID string) {
	wf := s.WorkflowByID(wfID)
	if wf == nil {
		return
	}
	for i := range wf.Nodes {
		if wf.Nodes[i].ID == nodeID {
			wf.Nodes[i].PinnedOutput = nil
			s.Notify()
			return
		}
	}
}

// RunWorkflowSingleNode executes only targetNodeID using cached/pinned upstream snapshots + overrideInputs,
// storing the resulting NodeRunSnapshot for inspection in the Inspector 运行 I/O tab.
func (s *AppState) RunWorkflowSingleNode(wf *workflow.Workflow, targetNodeID string, overrideInputs map[string]any) (workflow.NodeRunSnapshot, error) {
	if wf == nil || targetNodeID == "" {
		return workflow.NodeRunSnapshot{}, fmt.Errorf("invalid workflow or node ID")
	}
	var targetNode *workflow.Node
	for i := range wf.Nodes {
		if wf.Nodes[i].ID == targetNodeID {
			cp := wf.Nodes[i]
			targetNode = &cp
			break
		}
	}
	if targetNode == nil {
		return workflow.NodeRunSnapshot{}, fmt.Errorf("未找到节点 %q", targetNodeID)
	}

	// Build a single-node mini workflow + pre-seeded EvalScope from cached/pinned upstream nodes
	scope := workflow.NewEvalScope()
	for _, n := range wf.Nodes {
		if n.ID == targetNodeID {
			continue
		}
		if len(n.PinnedOutput) > 0 {
			scope.SetNodeFields(n.ID, n.PinnedOutput)
			continue
		}
		if byNode := s.WfNodeSnapshots[wf.ID]; byNode != nil {
			if list := byNode[n.ID]; len(list) > 0 {
				last := list[len(list)-1]
				if len(last.Outputs) > 0 {
					scope.SetNodeFields(n.ID, last.Outputs)
				}
			}
		}
	}
	for _, e := range wf.Edges {
		if e.To == targetNodeID && !e.IsLoop() {
			scope.RecordPredecessor(targetNodeID, e.From)
		}
	}
	if len(overrideInputs) > 0 {
		scope.SetInitialInputs(overrideInputs)
		for k, v := range overrideInputs {
			// Allow direct "n1.field" overrides as well as plain key overrides
			if strings.Contains(k, ".") {
				parts := strings.SplitN(k, ".", 2)
				scope.SetNodeField(parts[0], parts[1], v)
			}
		}
	}

	// Clear pin on target node itself during explicit single-node run so user actually tests it!
	targetNode.PinnedOutput = nil
	miniWf := &workflow.Workflow{
		ID:       wf.ID,
		Name:     wf.Name + " · 单节点测试",
		Defaults: wf.Defaults,
		Nodes:    []workflow.Node{*targetNode},
	}
	workflow.NormalizeWorkflow(miniWf)

	var captured workflow.NodeRunSnapshot
	res := s.RunWorkflowWithOptions(miniWf, WorkflowRunOptions{
		ProjectID:     s.ProjectID,
		WorkspaceID:   s.Win.Workspace,
		ProviderID:    s.ActiveProv,
		Model:         s.ActiveModel,
		InitialInputs: overrideInputs,
		PreSeedScope:  scope,
		TriggerSource: "single_node",
		Async:         false,
		OnSnapshot: func(snap workflow.NodeRunSnapshot) {
			if snap.NodeID == targetNodeID {
				captured = snap
			}
		},
	})
	return captured, res.Err
}

// buildNodeOutputSchemaPrompt appends a strict JSON output block requirement for Agent nodes with OutputSchema.
func buildNodeOutputSchemaPrompt(schema []workflow.VarField) string {
	if len(schema) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\n## 结构化输出契约 (OutputSchema)\n请在回复末尾附带一个合法的 ```json ... ``` 对象代码块，必须包含以下字段：\n")
	for _, f := range schema {
		sb.WriteString(fmt.Sprintf("- `%s` (%s)", f.Name, firstNonEmpty(f.Type, "string")))
		if f.Description != "" {
			sb.WriteString("：" + f.Description)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// DispatchUI safely schedules fn on the UI thread when running in live GUI, or runs inline in tests.
func (s *AppState) DispatchUI(fn func()) {
	s.dispatchAgentUI(fn)
}

// DeleteWorkflowEdge removes edge at idx from wf, clears selection, and persists workflows.
func (s *AppState) DeleteWorkflowEdge(wf *workflow.Workflow, idx int) {
	if wf == nil || idx < 0 || idx >= len(wf.Edges) {
		return
	}
	wf.Edges = append(wf.Edges[:idx], wf.Edges[idx+1:]...)
	s.WfSelectedEdge = -1
	s.SaveWorkflows()
	s.Notify()
}

// resolveNodePermission resolves a node's policy.Mode cleanly.
func resolveNodePermission(n workflow.Node, needsWrite, subReadOnly bool) policy.Mode {
	switch strings.ToLower(strings.TrimSpace(n.Perm)) {
	case "只读", "readonly":
		return policy.ReadOnly
	case "完全访问", "full":
		return policy.FullAccess
	case "审批", "ask":
		return policy.AskMode
	default:
		if !needsWrite && subReadOnly {
			return policy.ReadOnly
		}
		return policy.Auto
	}
}
