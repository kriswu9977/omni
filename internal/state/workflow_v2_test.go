package state

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"omni/internal/agent"
	"omni/internal/db"
	"omni/internal/policy"
	"omni/internal/secrets"
	"omni/internal/workflow"
)

type wfTestRoundTrip http.HandlerFunc

func (h wfTestRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	h(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

type wfFakeDriver struct {
	mu          sync.Mutex
	seenModels  []string
	seenURLs    []string
	seenAPIKeys []string
	seenTools   map[string][]string // model -> external tool names
	seenCU      []bool
	replyByNode func(opts agent.StartOptions, prompt string) string
}

func (d *wfFakeDriver) ID() string                               { return "fake" }
func (d *wfFakeDriver) Detect(context.Context) agent.Availability { return agent.Availability{Status: "ok"} }
func (d *wfFakeDriver) Models(context.Context) ([]agent.ModelInfo, error) {
	return []agent.ModelInfo{{ID: "m1"}}, nil
}
func (d *wfFakeDriver) Start(_ context.Context, opts agent.StartOptions) (agent.Session, error) {
	return &wfFakeSession{drv: d, opts: opts}, nil
}

type wfFakeSession struct {
	drv  *wfFakeDriver
	opts agent.StartOptions
}

func (s *wfFakeSession) Send(_ context.Context, turn agent.UserTurn) error {
	s.drv.mu.Lock()
	s.drv.seenModels = append(s.drv.seenModels, s.opts.Model)
	s.drv.seenCU = append(s.drv.seenCU, s.opts.ComputerUse != nil)
	if s.drv.seenTools == nil {
		s.drv.seenTools = map[string][]string{}
	}
	var names []string
	for _, et := range s.opts.ExternalTools {
		names = append(names, et.Spec.Name)
	}
	s.drv.seenTools[s.opts.Model] = names
	s.drv.mu.Unlock()

	reply := `{"score":95,"summary":"ok"}`
	if s.drv.replyByNode != nil {
		reply = s.drv.replyByNode(s.opts, turn.Text)
	}
	if s.opts.OnEvent != nil {
		s.opts.OnEvent(agent.Event{Kind: agent.EvItemDelta, ItemKind: "text", Text: reply})
		s.opts.OnEvent(agent.Event{Kind: agent.EvItemCompleted, ItemKind: "text", Text: reply})
	}
	return nil
}
func (s *wfFakeSession) Steer(context.Context, string) error              { return nil }
func (s *wfFakeSession) Interrupt() error                                 { return nil }
func (s *wfFakeSession) Resolve(string, policy.Decision) error            { return nil }
func (s *wfFakeSession) Close() error                                     { return nil }

func TestWorkflowV2CustomScriptHTTPMCPAndSQL(t *testing.T) {
	tmp := t.TempDir()
	s := NewSeedState()
	s.Vault = secrets.NewVault("omni-test", false)

	// Write a workspace script file to verify file-mode Custom Script execution
	scriptFile := filepath.Join(tmp, "transform.sh")
	if err := os.WriteFile(scriptFile, []byte("#!/bin/sh\nprintf '{\"doubled\":20,\"tag\":\"from-file\"}' > \"$OMNI_OUTPUT_FILE\"\n"), 0o755); err != nil {
		t.Fatalf("write script file: %v", err)
	}

	// In-memory mock HTTP + MCP server (zero sockets, sandbox-friendly)
	httpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/mcp") {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.Header().Set("Content-Type", "application/json")
			switch req.Method {
			case "initialize":
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2024-11-05"}}`, req.ID)
			case "tools/list":
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"lookup_ticket","description":"Lookup ticket"}]}}`, req.ID)
			case "tools/call":
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"{\"ticket\":\"INC-77\",\"sev\":\"high\"}"}],"isError":false}}`, req.ID)
			default:
				w.WriteHeader(http.StatusAccepted)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"healthy","score":88}`))
	})
	s.WfTestHTTPClient = &http.Client{Transport: wfTestRoundTrip(httpHandler)}

	// Configure MCP Server + Read-Only Prod SQL DBSource
	s.MCPServers = append(s.MCPServers, &MCPServer{
		ID:        "mcp_ops",
		Name:      "OpsMCP",
		Transport: "HTTP",
		URL:       "https://mock.local/mcp",
		Enabled:   true,
	})
	s.DBSources = append(s.DBSources, &DBSource{
		ID:      "db_ro",
		Name:    "ProdPG",
		Dialect: db.DialectPostgres,
		Access:  db.AccessReadOnly,
		Env:     "prod",
		Result: DBResult{
			DurationMs: 4,
			ReadOnly:   true,
			Columns:    []DBColumn{{Name: "id", Type: "int"}, {Name: "status", Type: "text"}},
			Rows:       [][]any{{1, "open"}, {2, "closed"}},
		},
	})

	// TestMCPServer populates discovered ToolNames via real Initialize + ListTools
	s.TestMCPServer("mcp_ops")
	var foundMCP *MCPServer
	for _, m := range s.MCPServers {
		if m.ID == "mcp_ops" {
			foundMCP = m
		}
	}
	if foundMCP == nil || len(foundMCP.ToolNames) != 1 || foundMCP.ToolNames[0] != "lookup_ticket" {
		t.Fatalf("TestMCPServer did not discover tools: %+v", foundMCP)
	}

	// Verify SQL read-only guard blocks multi-statement & mutating CTE
	if _, err := executeDBQuery(context.Background(), *s.DBSources[len(s.DBSources)-1], "", "SELECT 1; DROP TABLE users"); err == nil {
		t.Fatalf("expected multi-statement DROP TABLE to be blocked on read-only DB")
	}
	if _, err := executeDBQuery(context.Background(), *s.DBSources[len(s.DBSources)-1], "", "WITH d AS (DELETE FROM users RETURNING *) SELECT * FROM d"); err == nil {
		t.Fatalf("expected mutating CTE to be blocked on read-only DB")
	}

	wf := &workflow.Workflow{
		ID:       "wf_tools_v2",
		Name:     "Specialized Tools Pipeline",
		Defaults: workflow.Defaults{Concurrency: 1},
		Nodes: []workflow.Node{
			{ID: "n1", Type: "trigger", Label: "Start", InputSchema: []workflow.VarField{{Name: "seed", Type: "number", Default: "10"}}},
			{
				ID: "n2", Type: "tool", Label: "Inline Shell Script",
				Inputs:  []workflow.InputBinding{{Name: "seed", Mode: "ref", Ref: "n1.seed"}},
				ToolCfg: &workflow.ToolConfig{Kind: "script", ScriptLang: "shell", ScriptSource: "inline", ScriptCode: `printf '{"val":%s,"ok":true}' "$OMNI_IN_SEED" > "$OMNI_OUTPUT_FILE"`},
			},
			{
				ID: "n3", Type: "tool", Label: "File Script",
				ToolCfg: &workflow.ToolConfig{Kind: "script", ScriptLang: "shell", ScriptSource: "file", ScriptPath: "transform.sh"},
			},
			{
				ID: "n4", Type: "tool", Label: "HTTP Health",
				ToolCfg: &workflow.ToolConfig{Kind: "http", Method: "GET", URL: "https://mock.local/health"},
			},
			{
				ID: "n5", Type: "tool", Label: "MCP Ticket",
				ToolCfg: &workflow.ToolConfig{Kind: "mcp", MCPServerID: "mcp_ops", MCPToolName: "lookup_ticket", MCPArgsJSON: `{"val":{{n2.val}}}`},
			},
			{
				ID: "n6", Type: "tool", Label: "SQL Read",
				ToolCfg: &workflow.ToolConfig{Kind: "sql", DBSourceID: "db_ro", SQL: "SELECT id, status FROM tickets"},
			},
			{
				ID: "n7", Type: "cond", Label: "Route",
				Branches: []workflow.ConditionBranch{
					{ID: "if", Label: "All Good", Logic: "and", Conditions: []workflow.ConditionRule{
						{LeftVar: "n2.val", Op: "eq", RightVal: "10"},
						{LeftVar: "n3.doubled", Op: "eq", RightVal: "20"},
						{LeftVar: "n4.statusCode", Op: "eq", RightVal: "200"},
						{LeftVar: "n6.rowCount", Op: "eq", RightVal: "2"},
					}},
					{ID: "else", Label: "Fallback", IsElse: true},
				},
			},
			{ID: "n8", Type: "output", Label: "Done"},
		},
		Edges: []workflow.Edge{
			{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"}, {From: "n5", To: "n6"}, {From: "n6", To: "n7"},
			{From: "n7", To: "n8", Branch: "if"},
		},
	}

	// Point active project to tmp so relative script file resolves cleanly
	s.Projects = append([]*Project{{ID: "p_tmp", Name: "tmp", Path: tmp, DiskBacked: true}}, s.Projects...)
	s.ProjectID = "p_tmp"
	s.Win.Workspace = ""
	s.Workflows = append(s.Workflows, wf)

	res := s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
		ProjectID:     "p_tmp",
		InitialInputs: map[string]any{"seed": 10},
		TriggerSource: "manual",
		Async:         false,
	})
	if !res.OK || res.Err != nil {
		t.Fatalf("workflow run failed: err=%v", res.Err)
	}
	snaps := s.WfNodeSnapshots[wf.ID]
	if len(snaps["n7"]) == 0 || snaps["n7"][0].Outputs["branch"] != "if" {
		t.Fatalf("expected cond n7 to take 'if' branch using upstream script/http/sql fields, got %+v", snaps["n7"])
	}
	if len(snaps["n8"]) != 1 {
		t.Fatalf("expected output node n8 to execute once, got %d", len(snaps["n8"]))
	}

	// Verify Pin + Single-Node Test Run reuses pinned upstream outputs cleanly
	s.PinWorkflowNodeOutput(wf.ID, "n1", map[string]any{"seed": 42, "output": "pinned"})
	singleSnap, err := s.RunWorkflowSingleNode(wf, "n2", nil)
	if err != nil {
		t.Fatalf("RunWorkflowSingleNode failed: %v", err)
	}
	if fmt.Sprintf("%v", singleSnap.Outputs["val"]) != "42" {
		t.Fatalf("expected single-node script to receive pinned n1.seed=42, got %+v", singleSnap.Outputs)
	}
}

func TestWorkflowV2PerNodeCustomModelMCPAndGlobalComputerUse(t *testing.T) {
	s := NewSeedState()
	s.Vault = secrets.NewVault("omni-test", false)
	_ = s.Vault.Set(workflow.VaultKeyForNode("wf_iso", "n_branch_a"), "sk-node-a-secret")

	mcpHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2024-11-05"}}`, req.ID)
		case "tools/list":
			if strings.Contains(r.URL.Path, "mcp_x") {
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"tool_x1"},{"name":"tool_x2"}]}}`, req.ID)
			} else {
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"tool_y1"}]}}`, req.ID)
			}
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	})
	s.WfTestHTTPClient = &http.Client{Transport: wfTestRoundTrip(mcpHandler)}
	s.MCPServers = []*MCPServer{
		{ID: "mcp_x", Name: "ServerX", Transport: "HTTP", URL: "https://mock.local/mcp_x", Enabled: true},
		{ID: "mcp_y", Name: "ServerY", Transport: "HTTP", URL: "https://mock.local/mcp_y", Enabled: true},
	}

	fake := &wfFakeDriver{}
	var seenKeys []string
	var keyMu sync.Mutex
	s.AgentDriverFactory = func(prov *Provider, apiKey string) (agent.Driver, error) {
		keyMu.Lock()
		seenKeys = append(seenKeys, prov.BaseURL+"|"+apiKey)
		keyMu.Unlock()
		return fake, nil
	}

	// Global Computer Use OFF => neither agent node gets ComputerUse even if legacy Tools had "Computer Use"
	s.ComputerUseSessionOn = false
	tempA := 0.2
	wf := &workflow.Workflow{
		ID:       "wf_iso",
		Name:     "Per-Node Isolation Test",
		Defaults: workflow.Defaults{Concurrency: 1},
		Nodes: []workflow.Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{
				ID: "n_branch_a", Type: "agent", Label: "Branch A",
				Model: "deepseek-r1", Tools: []string{"Computer Use"},
				ModelOverride: &workflow.CustomModelOverride{
					BaseURL:     "https://custom-a.local/v1",
					Protocol:    "openai",
					APIKeyRef:   workflow.VaultKeyForNode("wf_iso", "n_branch_a"),
					Temperature: &tempA,
					MaxTokens:   1024,
				},
				MCPBindings: []workflow.MCPNodeBinding{{ServerID: "mcp_x", ToolNames: []string{"tool_x1"}}},
			},
			{
				ID: "n_branch_b", Type: "agent", Label: "Branch B",
				Model: "claude-custom",
				ModelOverride: &workflow.CustomModelOverride{
					BaseURL:  "https://custom-b.local",
					Protocol: "anthropic",
				},
				MCPBindings: []workflow.MCPNodeBinding{{ServerID: "mcp_y"}},
			},
		},
		Edges: []workflow.Edge{{From: "n1", To: "n_branch_a"}, {From: "n_branch_a", To: "n_branch_b"}},
	}

	res := s.RunWorkflowWithOptions(wf, WorkflowRunOptions{TriggerSource: "manual", Async: false})
	if !res.OK {
		t.Fatalf("isolation run failed: %v", res.Err)
	}
	if len(fake.seenTools["deepseek-r1"]) != 1 || !strings.Contains(fake.seenTools["deepseek-r1"][0], "tool_x1") {
		t.Fatalf("Branch A should only receive allowlisted tool_x1, got %v", fake.seenTools["deepseek-r1"])
	}
	if len(fake.seenTools["claude-custom"]) != 1 || !strings.Contains(fake.seenTools["claude-custom"][0], "tool_y1") {
		t.Fatalf("Branch B should only receive ServerY tool_y1, got %v", fake.seenTools["claude-custom"])
	}
	for _, cu := range fake.seenCU {
		if cu {
			t.Fatalf("expected global Computer Use OFF to suppress ComputerUse on all nodes")
		}
	}
	foundSecret := false
	for _, k := range seenKeys {
		if strings.Contains(k, "https://custom-a.local/v1|sk-node-a-secret") {
			foundSecret = true
		}
	}
	if !foundSecret {
		t.Fatalf("expected Vault API key resolved for Branch A custom endpoint, got %v", seenKeys)
	}
}

func TestWorkflowV2InteractiveHumanCheckpointAndCopilotTools(t *testing.T) {
	s := NewSeedState()
	wf := &workflow.Workflow{
		ID:       "wf_human",
		Name:     "Human Approval Flow",
		Defaults: workflow.Defaults{Concurrency: 1},
		Nodes: []workflow.Node{
			{ID: "n1", Type: "trigger", Label: "Start"},
			{ID: "n2", Type: "human", Label: "Director Gate"},
			{ID: "n3", Type: "output", Label: "Publish"},
		},
		Edges: []workflow.Edge{{From: "n1", To: "n2"}, {From: "n2", To: "n3"}},
	}
	s.Workflows = append(s.Workflows, wf)

	done := make(chan WorkflowRunResult, 1)
	go func() {
		done <- s.RunWorkflowWithOptions(wf, WorkflowRunOptions{
			TriggerSource:    "chat",
			InteractiveHuman: true,
			Async:            false,
		})
	}()

	// Wait briefly for human gate to register, then approve it with feedback!
	deadline := time.Now().Add(3 * time.Second)
	approved := false
	for time.Now().Before(deadline) {
		s.WfRunsMu.Lock()
		var gateKey string
		for k := range s.WfHumanGates {
			gateKey = k
			break
		}
		s.WfRunsMu.Unlock()
		if gateKey != "" {
			parts := strings.SplitN(gateKey, ":", 2)
			if s.ApproveWorkflowHuman(parts[0], parts[1], true, "LGTM") {
				approved = true
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !approved {
		t.Fatalf("interactive human gate never registered")
	}
	res := <-done
	if !res.OK {
		t.Fatalf("interactive human flow failed: %v", res.Err)
	}

	// Verify coordinator workflow_build tool creates and validates a workflow
	tools := s.BuildCoordinatorWorkflowTools(nil)
	if len(tools) != 2 {
		t.Fatalf("expected workflow_build and workflow_run tools, got %d", len(tools))
	}
	buildArgs := `{"name":"Chat Built Flow","patch":{"mode":"replace","summary":"init","workflow":{"name":"Chat Built Flow","nodes":[{"id":"n1","type":"trigger","label":"Start"},{"id":"n2","type":"output","label":"End"}],"edges":[{"from":"n1","to":"n2"}]}}}`
	out, err := tools[0].Execute(context.Background(), buildArgs)
	if err != nil || !strings.Contains(out, "Chat Built Flow") {
		t.Fatalf("workflow_build failed: out=%q err=%v", out, err)
	}
}
