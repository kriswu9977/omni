package workflow

import "testing"

func TestValidateWorkflowErrorsAndWarnings(t *testing.T) {
	wf := &Workflow{
		ID: "wf_val",
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: "Start", InputSchema: []VarField{{Name: "topic", Type: "string"}}},
			{ID: "n2", Type: "agent", Label: "Writer", Provider: "missing_prov", Prompt: "Use {{n99.bad}} and {{n1.topic}}", MCPBindings: []MCPNodeBinding{{ServerID: "mcp_off"}}},
			{ID: "n3", Type: "tool", Label: "HTTP", ToolCfg: &ToolConfig{Kind: "http", Method: "POST"}},
			{ID: "n4", Type: "tool", Label: "SQL", ToolCfg: &ToolConfig{Kind: "sql"}},
			{ID: "n5", Type: "tool", Label: "Script", ToolCfg: &ToolConfig{Kind: "script", ScriptLang: "python", ScriptSource: "inline"}},
			{ID: "n6", Type: "tool", Label: "MCP", ToolCfg: &ToolConfig{Kind: "mcp"}},
			{ID: "n7", Type: "agent", Label: "Orphan"},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"},
			{From: "n3", To: "n4"},
			{From: "n4", To: "n5"},
			{From: "n5", To: "n6"},
			// Loop back-edge with side-exit check & fallback warning
			{From: "n6", To: "n3", Loop: true, LoopCfg: &LoopConfig{Enabled: true, Mode: "while", MaxIterations: 3, OnMaxReached: "fallback"}},
		},
	}

	vctx := &ValidateContext{
		MCPServers:  map[string]bool{"mcp_off": false},
		ProviderIDs: map[string]bool{"antigravity": true},
		DBSourceIDs: map[string]bool{"db1": true},
	}

	issues := ValidateWorkflow(wf, vctx)
	if !HasBlockingErrors(issues) {
		t.Fatalf("expected blocking errors for missing HTTP/SQL/Script/MCP fields")
	}

	errCount, warnCount := 0, 0
	for _, it := range issues {
		if it.Severity == "error" {
			errCount++
		} else if it.Severity == "warn" {
			warnCount++
		}
	}
	if errCount < 4 {
		t.Fatalf("expected >=4 errors (http, sql, script, mcp), got %d: %+v", errCount, issues)
	}
	if warnCount < 4 {
		t.Fatalf("expected >=4 warnings (orphan, dangling var, disabled mcp, missing provider, fallback), got %d: %+v", warnCount, issues)
	}

	// Non-loop cycle must be flagged as blocking error
	cycWf := &Workflow{
		ID: "wf_cyc",
		Nodes: []Node{
			{ID: "a", Type: "agent", Label: "A"},
			{ID: "b", Type: "agent", Label: "B"},
		},
		Edges: []Edge{{From: "a", To: "b"}, {From: "b", To: "a"}},
	}
	cycIssues := ValidateWorkflow(cycWf, nil)
	if !HasBlockingErrors(cycIssues) {
		t.Fatalf("expected non-loop cycle error, got %+v", cycIssues)
	}
}
