package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSplitShellArgs(t *testing.T) {
	args := SplitShellArgs(`-y "@modelcontextprotocol/server-filesystem" '/tmp/my dir' --port=8080`)
	want := []string{"-y", "@modelcontextprotocol/server-filesystem", "/tmp/my dir", "--port=8080"}
	if len(args) != len(want) {
		t.Fatalf("got %#v, want %#v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("arg[%d]=%q, want %q", i, args[i], want[i])
		}
	}
}

type roundTripHandler http.HandlerFunc

func (h roundTripHandler) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	h(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func TestMCPClientHTTPRoundTrip(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Mcp-Session-Id", "sess-123")
		switch req.Method {
		case "initialize":
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"gh_search","description":"Search GitHub repos"}]}}`, req.ID)
		case "tools/call":
			args, _ := req.Params["arguments"].(map[string]any)
			q, _ := args["query"].(string)
			inner, _ := json.Marshal(map[string]any{"hits": 3, "query": q})
			out, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"content": []map[string]any{{"type": "text", "text": string(inner)}},
					"isError": false,
				},
			})
			_, _ = w.Write(out)
		default:
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"not found"}}`, req.ID)
		}
	})

	pool := NewClientPool()
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cl, err := pool.Get(ctx, ClientConfig{
		ID:         "srv_http",
		Transport:  "HTTP",
		URL:        "https://mcp.local/rpc",
		HTTPClient: &http.Client{Transport: roundTripHandler(handler)},
	})
	if err != nil {
		t.Fatalf("pool.Get failed: %v", err)
	}
	tools, err := cl.ListTools(ctx)
	if err != nil || len(tools) != 1 || tools[0].Name != "gh_search" {
		t.Fatalf("ListTools got %+v err=%v", tools, err)
	}
	res, err := cl.CallTool(ctx, "gh_search", map[string]any{"query": "omni"})
	if err != nil || res.IsError || !strings.Contains(res.Text, "omni") {
		t.Fatalf("CallTool failed: res=%+v err=%v", res, err)
	}
	if m, ok := res.Result.(map[string]any); !ok || m["hits"] != float64(3) {
		t.Fatalf("expected structured JSON result with hits=3, got %#v", res.Result)
	}
}

// TestHelperMCPStdioServer acts as a lightweight in-process mock MCP stdio server when invoked by TestMCPClientStdioRoundTrip.
func TestHelperMCPStdioServer(t *testing.T) {
	if os.Getenv("OMNI_TEST_MCP_STDIO") != "1" {
		return
	}
	// Emit a non-JSON banner line first to prove client ignores stdout noise!
	fmt.Println("Mock MCP server starting up...")
	dec := json.NewDecoder(os.Stdin)
	for {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if err := dec.Decode(&req); err != nil {
			os.Exit(0)
		}
		switch req.Method {
		case "initialize":
			fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2024-11-05"}}`+"\n", req.ID)
		case "tools/list":
			fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"echo_tool","description":"Echoes message"}]}}`+"\n", req.ID)
		case "tools/call":
			args, _ := req.Params["arguments"].(map[string]any)
			msg, _ := args["msg"].(string)
			fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":"echo:%s"}],"isError":false}}`+"\n", req.ID, msg)
		}
	}
}

func TestMCPClientStdioRoundTrip(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cl := NewClient(ClientConfig{
		ID:        "srv_stdio",
		Transport: "stdio",
		Command:   exe,
		Args:      "-test.run=^TestHelperMCPStdioServer$",
		EnvText:   "OMNI_TEST_MCP_STDIO=1",
	})
	defer cl.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	tools, err := cl.ListTools(ctx)
	if err != nil || len(tools) != 1 || tools[0].Name != "echo_tool" {
		t.Fatalf("Stdio ListTools got %+v err=%v", tools, err)
	}
	res, err := cl.CallTool(ctx, "echo_tool", map[string]any{"msg": "hello-mcp"})
	if err != nil || res.Text != "echo:hello-mcp" {
		t.Fatalf("Stdio CallTool got %+v err=%v", res, err)
	}
}
