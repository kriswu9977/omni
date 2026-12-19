package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type roundTripHandler http.HandlerFunc

func (h roundTripHandler) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	h(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func TestAPIExternalToolsAndSamplingOverrides(t *testing.T) {
	var (
		mu       sync.Mutex
		reqs     []map[string]any
		stepCnt  int
		toolArgs string
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		reqs = append(reqs, body)
		stepCnt++
		cur := stepCnt
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		if cur == 1 {
			fmt.Fprintln(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"mcp__github__search","arguments":"{\"q\":\"omni\"}"}}]}}]}`)
			fmt.Fprintln(w, `data: [DONE]`)
		} else {
			fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"done with external mcp tool"}}]}`)
			fmt.Fprintln(w, `data: [DONE]`)
		}
	})

	temp := 0.25
	drv := NewAPIDriver(APIConfig{
		ID:       "custom_oai",
		Protocol: "openai",
		BaseURL:  "https://api.local",
		APIKey:   "test-key",
		Client:   &http.Client{Transport: roundTripHandler(handler)},
	})
	sess, err := drv.Start(context.Background(), StartOptions{
		Model:       "deepseek-r1",
		Temperature: &temp,
		MaxTokens:   2048,
		ExternalTools: []ExternalTool{{
			Spec: ToolSpec{
				Name:        "mcp__github__search",
				Description: "Search GitHub via MCP",
				Parameters:  map[string]any{"type": "object"},
			},
			Execute: func(ctx context.Context, rawArgsJSON string) (string, error) {
				mu.Lock()
				toolArgs = rawArgsJSON
				mu.Unlock()
				return `{"repos":["omni"]}`, nil
			},
		}},
	})
	if err != nil {
		t.Fatalf("drv.Start failed: %v", err)
	}
	defer sess.Close()

	if err := sess.Send(context.Background(), UserTurn{Text: "search omni"}); err != nil {
		t.Fatalf("sess.Send failed: %v", err)
	}
	if !strings.Contains(toolArgs, "omni") {
		t.Fatalf("expected external tool called with omni, got %q", toolArgs)
	}
	if len(reqs) < 2 {
		t.Fatalf("expected 2 OpenAI steps, got %d", len(reqs))
	}
	if reqs[0]["temperature"] != 0.25 || reqs[0]["max_tokens"] != float64(2048) {
		t.Fatalf("expected temperature=0.25 max_tokens=2048, got temp=%v max=%v", reqs[0]["temperature"], reqs[0]["max_tokens"])
	}
}

func TestClaudeCLIMCPConfigFlagOnlyOnClaude(t *testing.T) {
	claudeArgs := BuildCLIArgs("claude", "hi", StartOptions{MCPConfigPath: "/tmp/mcp.json"}, "")
	joined := strings.Join(claudeArgs, " ")
	if !strings.Contains(joined, "--mcp-config /tmp/mcp.json --strict-mcp-config") {
		t.Fatalf("expected --mcp-config on claude CLI, got %v", claudeArgs)
	}
	qwenArgs := BuildCLIArgs("qwen", "hi", StartOptions{MCPConfigPath: "/tmp/mcp.json"}, "")
	if strings.Contains(strings.Join(qwenArgs, " "), "--mcp-config") {
		t.Fatalf("non-claude CLI must not receive --mcp-config, got %v", qwenArgs)
	}
}
