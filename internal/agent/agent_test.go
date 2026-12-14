package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"omni/internal/computeruse"
	"omni/internal/policy"
)

func TestBuildSystemPromptAndFormatUserPrompt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Always run go test before finishing."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("Use 4 spaces in Java."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sys := BuildSystemPrompt(dir, true, false, []string{"code-review"})
	if !strings.Contains(sys, "Always run go test") || !strings.Contains(sys, "Use 4 spaces in Java") {
		t.Fatalf("expected AGENTS.md and CLAUDE.md in system prompt, got:\n%s", sys)
	}
	if !strings.Contains(sys, "PLAN MODE ACTIVE") || !strings.Contains(sys, "code-review") {
		t.Fatalf("expected Plan mode & skill hints in system prompt, got:\n%s", sys)
	}

	prompt := FormatUserPrompt(UserTurn{
		Text: "Explain main.go",
		Contexts: []ContextRef{
			{Kind: "file", Label: "main.go", Ref: "main.go"},
			{Kind: "db", Label: "postgres@local", Snapshot: "table: users(id, name)"},
		},
		ExtraHint: "git diff summary: +1 -0",
	}, dir)
	if !strings.Contains(prompt, "func main() {}") || !strings.Contains(prompt, "table: users(id, name)") || !strings.Contains(prompt, "git diff summary") {
		t.Fatalf("expected expanded file + db + extra hint in formatted prompt, got:\n%s", prompt)
	}
}

// inProcessClient routes HTTP requests directly into an http.Handler over an io.Pipe so streaming SSE
// tests run hermetically without binding TCP ports (works in strict sandbox environments).
func inProcessClient(h http.Handler) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			res := rec.Result()
			// Stream recorded body through an io.Pipe to mirror real chunked network reads
			pr, pw := io.Pipe()
			raw, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			go func() {
				_, _ = pw.Write(raw)
				_ = pw.Close()
			}()
			res.Body = pr
			return res, nil
		}),
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenAIAPIDriverToolLoopApprovalAndPolicy(t *testing.T) {
	workDir := t.TempDir()
	calcPath := filepath.Join(workDir, "calc.go")
	if err := os.WriteFile(calcPath, []byte("package calc\n\nfunc Add(a, b int) int {\n\treturn a - b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".env"), []byte("SECRET=topsecret\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var reqCount atomic.Int32
	client := inProcessClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.Error(w, "wrong path "+r.URL.Path, http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key-123" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		step := reqCount.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		writeSSE := func(v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
			if flusher != nil {
				flusher.Flush()
			}
		}

		switch step {
		case 1:
			// Stream reasoning + 3 tool calls: edit calc.go, attempt protected .env edit, run mutating command
			writeSSE(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"reasoning_content": "Inspecting bug in Add..."}}},
			})
			writeSSE(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{
					"tool_calls": []map[string]any{
						{"index": 0, "id": "call_edit", "function": map[string]any{
							"name":      "edit_file",
							"arguments": `{"path":"calc.go","old_text":"return a - b","new_text":"return a + b"}`,
						}},
						{"index": 1, "id": "call_env", "function": map[string]any{
							"name":      "write_file",
							"arguments": `{"path":".env","content":"SECRET=hacked"}`,
						}},
						{"index": 2, "id": "call_cmd", "function": map[string]any{
							"name":      "run_command",
							"arguments": `{"command":"printf verified-ok > verify.txt && cat verify.txt"}`,
						}},
					},
				}}},
			})
			fmt.Fprint(w, "data: [DONE]\n\n")

		default:
			// Verify tool results arrived in request messages
			var body struct {
				Messages []struct {
					Role    string `json:"role"`
					Content any    `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			foundProtectedDeny := false
			foundCmdOut := false
			for _, m := range body.Messages {
				if m.Role == "tool" {
					txt, _ := m.Content.(string)
					if strings.Contains(txt, "Policy denied") {
						foundProtectedDeny = true
					}
					if strings.Contains(txt, "verified-ok") {
						foundCmdOut = true
					}
				}
			}
			reply := fmt.Sprintf("Fixed Add() in calc.go! protectedDeny=%v cmdOut=%v", foundProtectedDeny, foundCmdOut)
			writeSSE(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"content": reply[:15]}}},
			})
			writeSSE(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"content": reply[15:]}}},
				"usage":   map[string]any{"prompt_tokens": 120, "completion_tokens": 45},
			})
			fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))

	// Verify real TestConnection works against the same handler
	if _, err := TestConnection(context.Background(), APIConfig{
		Protocol: "OpenAI 兼容 (Chat Completions)",
		BaseURL:  "http://mock-openai.local/v1",
		APIKey:   "test-key-123",
		Models:   []ModelInfo{{ID: "gpt-test"}},
		Client:   client,
	}); err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}
	reqCount.Store(0)

	pol := policy.DefaultPolicy()
	drv := NewAPIDriver(APIConfig{
		ID:       "custom_oai",
		Name:     "Test OpenAI",
		Protocol: "OpenAI 兼容",
		BaseURL:  "http://mock-openai.local/v1",
		APIKey:   "test-key-123",
		Models:   []ModelInfo{{ID: "gpt-test"}},
		Client:   client,
	})

	var mu sync.Mutex
	var events []Event
	var finalText strings.Builder
	var approvalSeen atomic.Bool

	var sess Session
	var err error
	sess, err = drv.Start(context.Background(), StartOptions{
		ThreadID:   "t_oai",
		ProviderID: "custom_oai",
		Workdir:    workDir,
		Model:      "gpt-test",
		Permission: policy.AskMode, // AskMode: edit allowed, non-allowlisted cmd MUST pause for approval!
		Policy:     pol,
		OnEvent: func(ev Event) {
			mu.Lock()
			events = append(events, ev)
			if ev.Kind == EvItemDelta && ev.ItemKind == "text" {
				finalText.WriteString(ev.Text)
			}
			mu.Unlock()
			if ev.Kind == EvApprovalRequested {
				approvalSeen.Store(true)
				go func(apID string) {
					time.Sleep(15 * time.Millisecond)
					_ = sess.Resolve(apID, policy.Decision{Approved: true, By: "test-user"})
				}(ev.ApprovalID)
			}
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer sess.Close()

	if err := sess.Send(context.Background(), UserTurn{Text: "Fix Add in calc.go"}); err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	if !approvalSeen.Load() {
		t.Fatal("expected AskMode to trigger blocking EvApprovalRequested for run_command")
	}
	gotCalc, _ := os.ReadFile(calcPath)
	if !strings.Contains(string(gotCalc), "return a + b") {
		t.Fatalf("expected calc.go to be edited on disk, got:\n%s", string(gotCalc))
	}
	gotEnv, _ := os.ReadFile(filepath.Join(workDir, ".env"))
	if strings.Contains(string(gotEnv), "hacked") {
		t.Fatalf("expected protected .env NOT to be modified, got:\n%s", string(gotEnv))
	}
	gotVerify, _ := os.ReadFile(filepath.Join(workDir, "verify.txt"))
	if strings.TrimSpace(string(gotVerify)) != "verified-ok" {
		t.Fatalf("expected approved command to create verify.txt, got %q", string(gotVerify))
	}
	if !strings.Contains(finalText.String(), "protectedDeny=true cmdOut=true") {
		t.Fatalf("expected final streamed response to confirm both policy denial & approved cmd output, got %q", finalText.String())
	}
}

func TestAnthropicAPIDriverSSEAndToolUse(t *testing.T) {
	workDir := t.TempDir()
	var step atomic.Int32
	client := inProcessClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "ant-key-99" {
			http.Error(w, "bad request", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		cur := step.Add(1)
		send := func(ev map[string]any) {
			b, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev["type"], b)
		}
		if cur == 1 {
			send(map[string]any{"type": "message_start", "message": map[string]any{"usage": map[string]any{"input_tokens": 88}}})
			send(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "thinking"}})
			send(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "thinking_delta", "thinking": "Creating hello.txt..."}})
			send(map[string]any{"type": "content_block_stop", "index": 0})
			send(map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "tool_use", "id": "toolu_1", "name": "write_file"}})
			send(map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "input_json_delta", "partial_json": `{"path":"hello.txt",`}})
			send(map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "input_json_delta", "partial_json": `"content":"hi from anthropic"}`}})
			send(map[string]any{"type": "content_block_stop", "index": 1})
			send(map[string]any{"type": "message_delta", "usage": map[string]any{"output_tokens": 30}})
		} else {
			send(map[string]any{"type": "message_start", "message": map[string]any{"usage": map[string]any{"input_tokens": 110}}})
			send(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text"}})
			send(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "Created hello.txt successfully."}})
			send(map[string]any{"type": "content_block_stop", "index": 0})
			send(map[string]any{"type": "message_delta", "usage": map[string]any{"output_tokens": 12}})
		}
	}))

	drv := NewAPIDriver(APIConfig{
		ID:       "custom_ant",
		Name:     "Anthropic Gateway",
		Protocol: "Anthropic Messages",
		BaseURL:  "http://mock-anthropic.local",
		APIKey:   "ant-key-99",
		Models:   []ModelInfo{{ID: "claude-sonnet-4-6"}},
		Client:   client,
	})
	var gotText strings.Builder
	var gotThink strings.Builder
	var gotUsageIn int64
	sess, err := drv.Start(context.Background(), StartOptions{
		ThreadID:   "t_ant",
		Workdir:    workDir,
		Model:      "claude-sonnet-4-6",
		Permission: policy.Auto,
		OnEvent: func(ev Event) {
			if ev.Kind == EvItemDelta && ev.ItemKind == "text" {
				gotText.WriteString(ev.Text)
			}
			if ev.Kind == EvItemDelta && ev.ItemKind == "thinking" {
				gotThink.WriteString(ev.Text)
			}
			if ev.Kind == EvUsageReported {
				gotUsageIn += ev.InputTok
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Send(context.Background(), UserTurn{Text: "Write hello.txt"}); err != nil {
		t.Fatalf("Anthropic Send failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(workDir, "hello.txt"))
	if err != nil || string(data) != "hi from anthropic" {
		t.Fatalf("expected hello.txt written, err=%v data=%q", err, string(data))
	}
	if !strings.Contains(gotText.String(), "Created hello.txt") || !strings.Contains(gotThink.String(), "Creating hello.txt") || gotUsageIn < 190 {
		t.Fatalf("unexpected anthropic stream: text=%q think=%q inTok=%d", gotText.String(), gotThink.String(), gotUsageIn)
	}
}

func TestCLIDriversClaudeCodexAntigravityAndInterrupt(t *testing.T) {
	// 1. Flag generation verification
	cArgs := BuildCLIArgs("claude", "fix bug", StartOptions{Model: "claude-sonnet-4-6", Permission: policy.Auto}, "sid_1")
	if !strings.Contains(strings.Join(cArgs, " "), "--output-format stream-json") || !strings.Contains(strings.Join(cArgs, " "), "--resume sid_1") || !strings.Contains(strings.Join(cArgs, " "), "--permission-mode acceptEdits") {
		t.Fatalf("unexpected claude args: %v", cArgs)
	}
	xArgs := BuildCLIArgs("codex", "fix bug", StartOptions{Model: "gpt-5-codex", Permission: policy.Auto}, "thr_9")
	if !strings.Contains(strings.Join(xArgs, " "), "exec --json") || !strings.Contains(strings.Join(xArgs, " "), "resume thr_9 fix bug") {
		t.Fatalf("unexpected codex args: %v", xArgs)
	}
	aArgs := BuildCLIArgs("antigravity", "plan it", StartOptions{Model: "gemini-4-neon-high", Effort: EffortXHigh, PlanMode: true}, "agy_conv_7")
	aStr := strings.Join(aArgs, " ")
	if !strings.Contains(aStr, "--output-format stream-json") || !strings.Contains(aStr, "--mode plan") ||
		!strings.Contains(aStr, "--model gemini-4-neon-high") || !strings.Contains(aStr, "--resume agy_conv_7") {
		t.Fatalf("unexpected antigravity args: %v", aArgs)
	}
	if strings.Contains(aStr, "--effort") {
		t.Fatalf("expected --effort omitted when model already encodes effort suffix (-high), got %v", aArgs)
	}
	aArgs2 := BuildCLIArgs("antigravity", "run", StartOptions{Model: "gemini-pro-orchestrator-neon", Effort: EffortXHigh, Permission: policy.Auto}, "")
	if !strings.Contains(strings.Join(aArgs2, " "), "--effort xhigh") {
		t.Fatalf("expected --effort xhigh when model has no effort suffix, got %v", aArgs2)
	}

	tmp := t.TempDir()
	writeScript := func(name, body string) string {
		p := filepath.Join(tmp, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 2. Fake Claude Code stream-json script (also checks --resume on 2nd turn)
	resumeLog := filepath.Join(tmp, "claude_args.txt")
	claudeBin := writeScript("fake-claude", fmt.Sprintf(`
printf "%%s\n" "$*" >> %q
echo '{"type":"system","subtype":"init","session_id":"sess_claude_42"}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hello "}}}'
echo '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"from Claude CLI!"}}}'
echo '{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tu1","name":"Edit","input":{"file_path":"app.go"}}]}}'
echo '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":"ok"}]}}'
echo '{"type":"result","session_id":"sess_claude_42","usage":{"input_tokens":50,"output_tokens":20}}'
`, resumeLog))

	var claudeText strings.Builder
	var claudeSessionID string
	var editedPath string
	cDrv := NewCLIDriver("claude", claudeBin, "", nil)
	cSess, err := cDrv.Start(context.Background(), StartOptions{
		ThreadID: "t_cli_1", ProviderID: "claude", Workdir: tmp, Permission: policy.Auto,
		OnEvent: func(ev Event) {
			if ev.Kind == EvSessionStarted {
				claudeSessionID = ev.SessionID
			}
			if ev.Kind == EvItemDelta && ev.ItemKind == "text" {
				claudeText.WriteString(ev.Text)
			}
			if ev.Kind == EvItemCompleted && ev.ItemKind == "edit" {
				editedPath = ev.Path
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := cSess.Send(context.Background(), UserTurn{Text: "turn 1"}); err != nil {
		t.Fatalf("claude turn 1 failed: %v", err)
	}
	if claudeSessionID != "sess_claude_42" || claudeText.String() != "Hello from Claude CLI!" || editedPath != "app.go" {
		t.Fatalf("unexpected claude events: sid=%q text=%q edit=%q", claudeSessionID, claudeText.String(), editedPath)
	}
	// Turn 2 should pass --resume sess_claude_42
	if err := cSess.Send(context.Background(), UserTurn{Text: "turn 2"}); err != nil {
		t.Fatalf("claude turn 2 failed: %v", err)
	}
	argLog, _ := os.ReadFile(resumeLog)
	if !strings.Contains(string(argLog), "--resume sess_claude_42") {
		t.Fatalf("expected turn 2 to pass --resume sess_claude_42, args log:\n%s", string(argLog))
	}

	// 3. Fake Codex --json script
	codexBin := writeScript("fake-codex", `
echo '{"type":"thread.started","thread_id":"codex_thr_7"}'
echo '{"type":"item.completed","item":{"id":"i1","type":"command_execution","command":"go test ./...","aggregated_output":"PASS","exit_code":0}}'
echo '{"type":"item.completed","item":{"id":"i2","type":"file_change","changes":[{"path":"main.go","added":3,"removed":1}]}}'
echo '{"type":"item.completed","item":{"id":"i3","type":"agent_message","text":"Codex updated main.go."}}'
echo '{"type":"turn.completed","usage":{"input_tokens":70,"output_tokens":15}}'
`)
	var codexText, codexSID, codexCmd string
	xDrv := NewCLIDriver("codex", codexBin, "", nil)
	xSess, _ := xDrv.Start(context.Background(), StartOptions{
		ThreadID: "t_cli_2", ProviderID: "codex", Workdir: tmp, Permission: policy.Auto,
		OnEvent: func(ev Event) {
			if ev.Kind == EvSessionStarted {
				codexSID = ev.SessionID
			}
			if ev.Kind == EvItemDelta && ev.ItemKind == "text" {
				codexText += ev.Text
			}
			if ev.Kind == EvItemCompleted && ev.ItemKind == "cmd" {
				codexCmd = ev.Command
			}
		},
	})
	if err := xSess.Send(context.Background(), UserTurn{Text: "run tests"}); err != nil {
		t.Fatalf("codex Send failed: %v", err)
	}
	if codexSID != "codex_thr_7" || codexCmd != "go test ./..." || !strings.Contains(codexText, "Codex updated main.go.") {
		t.Fatalf("unexpected codex output: sid=%q cmd=%q text=%q", codexSID, codexCmd, codexText)
	}

	// 4. Fake Antigravity CLI (agy) real `event`/`step_update`/`result` stream-json trace
	agyBin := writeScript("fake-agy", `
printf '%s\n' '{"event":"init","conversation_id":"46849481-0e6e-41c6-b6c7-77cad87d08ad","init":{"model":"gemini-4-neon-high"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"46849481-0e6e-41c6-b6c7-77cad87d08ad","step_index":0,"state":"DONE","step_type":"user_input"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"46849481-0e6e-41c6-b6c7-77cad87d08ad","step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"view_file","tool_info":{"name":"view_file","parameters":{"AbsolutePath":"README.md"}}}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"46849481-0e6e-41c6-b6c7-77cad87d08ad","step_index":1,"state":"DONE","step_type":"tool","tool_name":"view_file","tool_info":{"name":"view_file","parameters":{"AbsolutePath":"README.md"},"output":"# Omni"}}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"46849481-0e6e-41c6-b6c7-77cad87d08ad","step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"我是 Googl"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"46849481-0e6e-41c6-b6c7-77cad87d08ad","step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"e 开发的 Gemini 4 Neon。"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"46849481-0e6e-41c6-b6c7-77cad87d08ad","step_index":2,"state":"DONE","step_type":"agent_response","text_delta":"\n"}}'
printf '%s\n' '{"event":"result","result":{"conversation_id":"46849481-0e6e-41c6-b6c7-77cad87d08ad","status":"SUCCESS","response":"我是 Google 开发的 Gemini 4 Neon。\n","usage":{"input_tokens":8631,"output_tokens":103}}}'
`)
	var agyText, agySID, agyToolTitle string
	var agyInTok, agyOutTok int64
	aDrv := NewCLIDriver("antigravity", agyBin, "", nil)
	aSess, _ := aDrv.Start(context.Background(), StartOptions{
		ThreadID: "t_cli_3", ProviderID: "antigravity", Workdir: tmp, Permission: policy.Auto,
		OnEvent: func(ev Event) {
			if ev.Kind == EvSessionStarted {
				agySID = ev.SessionID
			}
			if ev.Kind == EvItemDelta && ev.ItemKind == "text" {
				agyText += ev.Text
			}
			if ev.Kind == EvItemCompleted && ev.ItemKind == "explore" {
				agyToolTitle = ev.Title
			}
			if ev.Kind == EvUsageReported {
				agyInTok += ev.InputTok
				agyOutTok += ev.OutputTok
			}
		},
	})
	if err := aSess.Send(context.Background(), UserTurn{Text: "你是什么模型"}); err != nil {
		t.Fatalf("agy Send failed: %v", err)
	}
	if agySID != "46849481-0e6e-41c6-b6c7-77cad87d08ad" || !strings.Contains(agyText, "我是 Google 开发的 Gemini 4 Neon。") ||
		!strings.Contains(agyToolTitle, "README.md") || agyInTok != 8631 || agyOutTok != 103 {
		t.Fatalf("unexpected real agy stream output: sid=%q text=%q tool=%q in=%d out=%d", agySID, agyText, agyToolTitle, agyInTok, agyOutTok)
	}

	// 5. Interrupt() terminates a slow CLI subprocess cleanly within 1s
	slowBin := writeScript("fake-slow", `sleep 10`)
	slowDrv := NewCLIDriver("claude", slowBin, "", nil)
	var endStatus string
	slowSess, _ := slowDrv.Start(context.Background(), StartOptions{
		ThreadID: "t_slow", ProviderID: "claude", Workdir: tmp,
		OnEvent: func(ev Event) {
			if ev.Kind == EvTurnEnded {
				endStatus = ev.Status
			}
		},
	})
	start := time.Now()
	go func() {
		time.Sleep(60 * time.Millisecond)
		_ = slowSess.Interrupt()
	}()
	_ = slowSess.Send(context.Background(), UserTurn{Text: "slow"})
	if time.Since(start) > 2*time.Second || endStatus != "canceled" {
		t.Fatalf("expected Interrupt to cancel quickly with status=canceled, elapsed=%v status=%q", time.Since(start), endStatus)
	}
}

type cuAgentMockBackend struct {
	clicks []computeruse.ClickRequest
}

func (b *cuAgentMockBackend) Permissions(context.Context, bool) (computeruse.Permissions, error) {
	return computeruse.Permissions{ScreenRecording: true, Accessibility: true, HelperReady: true}, nil
}
func (b *cuAgentMockBackend) Frontmost(context.Context) (computeruse.FrontmostInfo, error) {
	return computeruse.FrontmostInfo{AppName: "Safari", BundleID: "com.apple.Safari", WindowTitle: "Example"}, nil
}
func (b *cuAgentMockBackend) Screenshot(context.Context, int) (computeruse.ScreenshotResult, error) {
	// Minimal valid 1x1 PNG
	raw := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
		0x0c, 0x49, 0x44, 0x41, 0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d, 0xb0, 0x00, 0x00, 0x00,
		0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	return computeruse.ScreenshotResult{
		PNG: raw, Width: 1, Height: 1, LogicalWidth: 1440, LogicalHeight: 900, Scale: 1,
		AppName: "Safari", BundleID: "com.apple.Safari", WindowTitle: "Example",
	}, nil
}
func (b *cuAgentMockBackend) UITree(context.Context, int, int) (computeruse.UITreeResult, error) {
	return computeruse.UITreeResult{AppName: "Safari", NodeCount: 1}, nil
}
func (b *cuAgentMockBackend) Click(_ context.Context, req computeruse.ClickRequest) error {
	b.clicks = append(b.clicks, req)
	return nil
}
func (b *cuAgentMockBackend) TypeText(context.Context, string) error                  { return nil }
func (b *cuAgentMockBackend) Key(context.Context, string) error                       { return nil }
func (b *cuAgentMockBackend) Scroll(context.Context, computeruse.ScrollRequest) error { return nil }
func (b *cuAgentMockBackend) ListApps(context.Context) ([]computeruse.AppInfo, error) {
	return nil, nil
}
func (b *cuAgentMockBackend) OpenApp(_ context.Context, name string) (computeruse.AppInfo, error) {
	return computeruse.AppInfo{Name: name}, nil
}
func (b *cuAgentMockBackend) Abort() error { return nil }

func TestAnthropicAPIDriverComputerUseMultimodalToolLoop(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())
	be := &cuAgentMockBackend{}
	cfg := computeruse.DefaultConfig()
	cfg.Enabled = true
	cfg.RequireApprovalForAct = true // verify forced approval gate even in Auto mode!
	ctrl := computeruse.NewController(be, cfg, policy.DefaultPolicy())

	var step atomic.Int32
	var sawMultimodalImage atomic.Bool
	client := inProcessClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		s := step.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		writeSSE := func(event, data string) {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
			if flusher != nil {
				flusher.Flush()
			}
		}
		switch s {
		case 1:
			// Step 1: request computer_screenshot
			writeSSE("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"cu_shot_1","name":"computer_screenshot"}}`)
			writeSSE("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{}"}}`)
			writeSSE("content_block_stop", `{"type":"content_block_stop","index":0}`)
			writeSSE("message_stop", `{"type":"message_stop"}`)
		case 2:
			// Step 2: assert screenshot PNG base64 image block arrived in tool_result, then request computer_click
			if strings.Contains(string(bodyBytes), `"type":"image"`) && strings.Contains(string(bodyBytes), `"media_type":"image/png"`) {
				sawMultimodalImage.Store(true)
			}
			writeSSE("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"cu_clk_1","name":"computer_click"}}`)
			writeSSE("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"action\":\"left\",\"x\":420,\"y\":260}"}}`)
			writeSSE("content_block_stop", `{"type":"content_block_stop","index":0}`)
			writeSSE("message_stop", `{"type":"message_stop"}`)
		default:
			writeSSE("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
			writeSSE("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"已点击 Safari 按钮。"}}`)
			writeSSE("content_block_stop", `{"type":"content_block_stop","index":0}`)
			writeSSE("message_stop", `{"type":"message_stop"}`)
		}
	}))

	drv := NewAPIDriver(APIConfig{
		ID: "ant_cu", Name: "Anthropic CU", Protocol: "anthropic",
		BaseURL: "https://mock.local", APIKey: "sk-test", Client: client,
	})

	var mu sync.Mutex
	var gotClickEvent bool
	var gotApproval bool
	var sess Session
	var err error
	sess, err = drv.Start(context.Background(), StartOptions{
		ThreadID:    "t_cu",
		ProviderID:  "ant_cu",
		Model:       "claude-sonnet-5-5",
		Permission:  policy.Auto,
		Policy:      policy.DefaultPolicy(),
		ComputerUse: ctrl,
		OnEvent: func(ev Event) {
			if ev.Kind == EvApprovalRequested {
				mu.Lock()
				gotApproval = true
				mu.Unlock()
				go func(id string) {
					_ = sess.Resolve(id, policy.Decision{Approved: true, By: "user"})
				}(ev.ApprovalID)
			}
			if ev.Kind == EvItemCompleted && ev.ItemKind == "computer" && ev.HasClick && ev.ClickX == 420 && ev.ClickY == 260 && len(ev.ImagePNG) > 0 {
				mu.Lock()
				gotClickEvent = true
				mu.Unlock()
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Send(context.Background(), UserTurn{Text: "帮我点击 Safari 上的按钮"}); err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if !sawMultimodalImage.Load() {
		t.Fatalf("expected Anthropic step 2 payload to contain multimodal base64 image block")
	}
	mu.Lock()
	defer mu.Unlock()
	if !gotApproval {
		t.Fatalf("expected RequireApprovalForAct to request manual approval before computer_click")
	}
	if !gotClickEvent || len(be.clicks) != 1 {
		t.Fatalf("expected computer_click completion event with cached screenshot and coordinates, clicks=%d", len(be.clicks))
	}
}

func TestSubagentDiscoveryMarkdownAndParallelFanOut(t *testing.T) {
	homeTmp := t.TempDir()
	workTmp := t.TempDir()
	t.Setenv("OMNI_HOME", homeTmp)

	// 1. Create Claude-compatible .claude/agents/drama-director.md in workspace + SaveCustomSubagent in user dir
	claudeDir := filepath.Join(workTmp, ".claude", "agents")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	md := `---
name: drama-director
display_name: "短剧分镜导演"
description: "负责校验短剧分镜与角色人设一致性"
tools: Read, Grep, Glob
readonly: true
max_turns: 8
---
你是专业短剧导演子代理，检查分镜一致性与情绪节奏。`
	if err := os.WriteFile(filepath.Join(claudeDir, "drama-director.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}

	userAgentsDir := filepath.Join(homeTmp, "agents")
	if _, err := SaveCustomSubagent(userAgentsDir, SubagentDef{
		Name: "sql-expert", DisplayName: "SQL 专家", Description: "优化慢查询",
		ReadOnly: true, Tools: []string{"read_file"}, SystemPrompt: "Audit SQL queries.",
	}); err != nil {
		t.Fatalf("SaveCustomSubagent failed: %v", err)
	}

	defs := DiscoverSubagents(workTmp)
	dirDef, ok := FindSubagentDef(defs, "drama-director")
	if !ok || dirDef.Source != "project" || !dirDef.ReadOnly || len(dirDef.Tools) != 3 || dirDef.Tools[0] != "read_file" {
		t.Fatalf("unexpected discovered drama-director subagent: ok=%v def=%+v", ok, dirDef)
	}
	if sqlDef, ok := FindSubagentDef(defs, "sql-expert"); !ok || sqlDef.Source != "user" {
		t.Fatalf("expected user-scoped sql-expert subagent, got ok=%v def=%+v", ok, sqlDef)
	}

	// 2. Test parallel fan-out of 2 dispatch_subagent calls in the same Anthropic turn
	var step atomic.Int32
	var activeNow atomic.Int32
	var maxConcurrent atomic.Int32
	var sawBothResults atomic.Bool

	client := inProcessClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		s := step.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE := func(ev, data string) { _, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, data) }
		if s == 1 {
			// Emit TWO dispatch_subagent calls in the same turn -> must execute in parallel!
			writeSSE("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"sub_1","name":"dispatch_subagent"}}`)
			writeSSE("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"subagent_type\":\"explore\",\"description\":\"探索前端\",\"prompt\":\"Inspect UI\"}"}}`)
			writeSSE("content_block_stop", `{"type":"content_block_stop","index":0}`)
			writeSSE("content_block_start", `{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"sub_2","name":"dispatch_subagent"}}`)
			writeSSE("content_block_delta", `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"subagent_type\":\"review\",\"description\":\"审查后端\",\"prompt\":\"Review API\"}"}}`)
			writeSSE("content_block_stop", `{"type":"content_block_stop","index":1}`)
			writeSSE("message_stop", `{"type":"message_stop"}`)
			return
		}
		if strings.Contains(string(bodyBytes), "UI findings ok") && strings.Contains(string(bodyBytes), "API review ok") {
			sawBothResults.Store(true)
		}
		writeSSE("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
		writeSSE("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"两个子代理已并行完成汇总。"}}`)
		writeSSE("content_block_stop", `{"type":"content_block_stop","index":0}`)
		writeSSE("message_stop", `{"type":"message_stop"}`)
	}))

	drv := NewAPIDriver(APIConfig{
		ID: "ant_sub", Name: "Anthropic Sub", Protocol: "anthropic",
		BaseURL: "https://mock.local", APIKey: "sk-test", Client: client,
	})
	sess, err := drv.Start(context.Background(), StartOptions{
		ThreadID:      "th_parent",
		Workdir:       workTmp,
		Model:         "claude-sonnet-5-5",
		Permission:    policy.Auto,
		SubagentDepth: 0,
		Subagents:     defs,
		RunSubagent: func(ctx context.Context, req SubagentRequest) (SubagentResult, error) {
			cur := activeNow.Add(1)
			for {
				prev := maxConcurrent.Load()
				if cur <= prev || maxConcurrent.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(80 * time.Millisecond) // overlap window proves parallel fan-out!
			activeNow.Add(-1)
			summary := "UI findings ok"
			if req.SubagentType == "review" {
				summary = "API review ok"
			}
			return SubagentResult{
				AgentID: req.AgentID, ChildThreadID: "th_child_" + req.SubagentType,
				SubagentType: req.SubagentType, Description: req.Description,
				Summary: summary, Steps: 2, ToolCalls: 3, Status: "done",
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Send(context.Background(), UserTurn{Text: "并行调研前后端"}); err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if maxConcurrent.Load() < 2 {
		t.Fatalf("expected 2 subagents to run concurrently (maxConcurrent >= 2), got %d", maxConcurrent.Load())
	}
	if !sawBothResults.Load() {
		t.Fatalf("expected both subagent results returned to parent model")
	}

	// 3. Recursion depth guard blocks subagents at depth >= 1 from dispatching nested subagents
	deepExec := &ToolExecutor{SubagentDepth: 1, RunSubagent: func(context.Context, SubagentRequest) (SubagentResult, error) {
		return SubagentResult{}, nil
	}}
	deepRes := deepExec.Execute(context.Background(), ToolCall{
		ID: "d1", Name: "dispatch_subagent", Arguments: `{"subagent_type":"explore","description":"nested","prompt":"nope"}`,
	})
	if !deepRes.IsError || !strings.Contains(deepRes.Output, "recursively") {
		t.Fatalf("expected recursion guard error at depth >= 1, got %+v", deepRes)
	}
}

func TestCLIDriverHistoryDeltaAndStaleResumeFallback(t *testing.T) {
	tmp := t.TempDir()
	logFile := filepath.Join(tmp, "cli_invocations.log")
	fakeAgy := filepath.Join(tmp, "fake-agy.sh")

	// Fake agy CLI script:
	// - logs every invocation's arguments into logFile
	// - if "--resume expired_conv" is passed, exits non-zero simulating an expired/deleted session
	// - otherwise streams valid agy NDJSON events echoing success
	script := fmt.Sprintf(`#!/bin/sh
echo "===CALL===" >> %q
for arg in "$@"; do
  printf 'ARG: %%s\n' "$arg" >> %q
done
for arg in "$@"; do
  if [ "$arg" = "expired_conv" ]; then
    echo "conversation not found: expired_conv" >&2
    exit 1
  fi
done
printf '%%s\n' '{"event":"init","conversation_id":"conv_new_777"}'
printf '%%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv_new_777","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"结果保存在 .omni/workflow-runs/ai-short-drama/SUMMARY.md"}}'
printf '%%s\n' '{"event":"result","result":{"conversation_id":"conv_new_777","status":"SUCCESS"}}'
`, logFile, logFile)
	if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	drv := NewCLIDriver("antigravity", fakeAgy, "", nil)

	// 1. Fresh CLI turn after a Workflow/Automation run (Resume == "", History populated)
	var gotText1, gotSess1 string
	s1, err := drv.Start(context.Background(), StartOptions{
		ThreadID:   "th_wf_1",
		ProviderID: "antigravity",
		Workdir:    tmp,
		Permission: policy.Auto,
		History: []HistoryMessage{
			{Role: "user", Text: "执行 AI 短剧全流程制作"},
			{Role: "assistant", Text: "工作流已完成，总报告位于 .omni/workflow-runs/ai-short-drama/SUMMARY.md"},
		},
		OnEvent: func(ev Event) {
			if ev.Kind == EvSessionStarted {
				gotSess1 = ev.SessionID
			}
			if ev.Kind == EvItemDelta && ev.ItemKind == "text" {
				gotText1 += ev.Text
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s1.Send(context.Background(), UserTurn{Text: "这个结果放在哪里"}); err != nil {
		t.Fatalf("case 1 Send failed: %v", err)
	}
	if gotSess1 != "conv_new_777" || !strings.Contains(gotText1, "SUMMARY.md") {
		t.Fatalf("case 1 unexpected session/text: sess=%q text=%q", gotSess1, gotText1)
	}
	rawLog1, _ := os.ReadFile(logFile)
	if !strings.Contains(string(rawLog1), "<thread_context>") ||
		!strings.Contains(string(rawLog1), ".omni/workflow-runs/ai-short-drama/SUMMARY.md") ||
		!strings.Contains(string(rawLog1), "这个结果放在哪里") {
		t.Fatalf("expected full thread_context injected into fresh CLI prompt, got log:\n%s", string(rawLog1))
	}

	// 2. Resumed CLI session with out-of-band DeltaHistory inserted after last CLI turn
	_ = os.WriteFile(logFile, nil, 0o644)
	s2, err := drv.Start(context.Background(), StartOptions{
		ThreadID:   "th_wf_1",
		ProviderID: "antigravity",
		Workdir:    tmp,
		Resume:     "conv_live_123",
		Permission: policy.Auto,
		History: []HistoryMessage{
			{Role: "user", Text: "old turn"},
			{Role: "assistant", Text: "old reply"},
		},
		DeltaHistory: []HistoryMessage{
			{Role: "assistant", Text: "新增工作流产物：.omni/workflow-runs/run-2/SUMMARY.md"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s2.Send(context.Background(), UserTurn{Text: "对比一下新报告"}); err != nil {
		t.Fatalf("case 2 Send failed: %v", err)
	}
	rawLog2, _ := os.ReadFile(logFile)
	if !strings.Contains(string(rawLog2), "ARG: --resume\nARG: conv_live_123") ||
		!strings.Contains(string(rawLog2), "<new_thread_events_since_last_turn>") ||
		!strings.Contains(string(rawLog2), "run-2/SUMMARY.md") {
		t.Fatalf("expected --resume + delta context injection, got log:\n%s", string(rawLog2))
	}

	// 3. Stale --resume ID fails -> automatic 1-shot fallback to fresh call with full History injected!
	_ = os.WriteFile(logFile, nil, 0o644)
	var gotText3 string
	s3, err := drv.Start(context.Background(), StartOptions{
		ThreadID:   "th_wf_1",
		ProviderID: "antigravity",
		Workdir:    tmp,
		Resume:     "expired_conv",
		Permission: policy.Auto,
		History: []HistoryMessage{
			{Role: "user", Text: "之前的短剧脚本"},
			{Role: "assistant", Text: "保存在 drama/ep01_script.md"},
		},
		OnEvent: func(ev Event) {
			if ev.Kind == EvItemDelta && ev.ItemKind == "text" {
				gotText3 += ev.Text
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s3.Send(context.Background(), UserTurn{Text: "帮我改下结尾"}); err != nil {
		t.Fatalf("case 3 fallback Send should succeed, got error: %v", err)
	}
	if !strings.Contains(gotText3, "SUMMARY.md") {
		t.Fatalf("expected fallback reply text, got %q", gotText3)
	}
	rawLog3, _ := os.ReadFile(logFile)
	if strings.Count(string(rawLog3), "===CALL===") != 2 ||
		!strings.Contains(string(rawLog3), "<thread_context>") ||
		!strings.Contains(string(rawLog3), "drama/ep01_script.md") {
		t.Fatalf("expected 2 calls (expired resume + full-history fallback), got log:\n%s", string(rawLog3))
	}
}

func TestCLIStreamThinkingSeparationPlanAndThinkTagSplitter(t *testing.T) {
	var events []Event
	sess := &cliSession{
		opts: StartOptions{
			OnEvent: func(ev Event) {
				events = append(events, ev)
			},
		},
	}
	p := &cliStreamParser{
		session:        sess,
		turnID:         "turn1",
		workDir:        "/repo",
		toolKinds:      map[string]cliToolMeta{},
		seenItems:      map[string]bool{},
		codexReasoning: map[string]string{},
	}

	// 1. Multi-step Claude stream: thinking #1 -> TodoWrite plan -> thinking #2 -> text reply
	p.consumeLine(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"First plan the fix."}}}`)
	p.consumeLine(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tu_todo","name":"TodoWrite","input":{"todos":[{"content":"Inspect calc.go","status":"completed"},{"content":"Run unit tests","status":"in_progress"},{"content":"Update docs","status":"pending"}]}}]}}`)
	p.consumeLine(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu_todo","content":"ok"}]}}`)
	p.consumeLine(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"Now write final response."}}}`)
	p.consumeLine(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"All done!"}}}`)
	p.finish()

	thinkStarts := map[string]bool{}
	thinkCompleted := map[string]bool{}
	var planSteps []PlanStep
	for _, ev := range events {
		if ev.ItemKind == "thinking" && ev.Kind == EvItemStarted {
			thinkStarts[ev.ItemID] = true
		}
		if ev.ItemKind == "thinking" && ev.Kind == EvItemCompleted {
			thinkCompleted[ev.ItemID] = true
		}
		if ev.ItemKind == "plan" && len(ev.PlanSteps) > 0 {
			planSteps = ev.PlanSteps
		}
	}
	if len(thinkStarts) != 2 || len(thinkCompleted) != 2 {
		t.Fatalf("expected 2 distinct completed thinking blocks across tool call, starts=%v completed=%v", thinkStarts, thinkCompleted)
	}
	if len(planSteps) != 3 || planSteps[0].Status != "done" || planSteps[1].Status != "active" || planSteps[2].Status != "todo" {
		t.Fatalf("expected Claude TodoWrite parsed into 3 PlanSteps (done/active/todo), got %+v", planSteps)
	}

	// 2. Codex reasoning streaming + todo_list
	events = nil
	p.consumeLine(`{"type":"item.updated","item":{"id":"r1","type":"reasoning","text":"Step A"}}`)
	p.consumeLine(`{"type":"item.completed","item":{"id":"r1","type":"reasoning","text":"Step A -> Step B"}}`)
	p.consumeLine(`{"type":"item.completed","item":{"id":"tl1","type":"todo_list","items":[{"text":"Build","completed":true},{"text":"Verify","completed":false}]}}`)
	var codexThink string
	var codexPlan []PlanStep
	for _, ev := range events {
		if ev.ItemKind == "thinking" && ev.Kind == EvItemDelta {
			codexThink += ev.Text
		}
		if ev.ItemKind == "plan" {
			codexPlan = ev.PlanSteps
		}
	}
	if codexThink != "Step A -> Step B" {
		t.Fatalf("expected incremental codex reasoning delta concat, got %q", codexThink)
	}
	if len(codexPlan) != 2 || codexPlan[0].Status != "done" || codexPlan[1].Status != "todo" {
		t.Fatalf("expected codex todo_list parsed into PlanSteps, got %+v", codexPlan)
	}

	// 3. Inline <think>...</think> splitter across awkward chunk boundaries
	var sp thinkTagSplitter
	chunks := []string{"<thi", "nk>analyz", "ing bug</th", "ink>\n\nFixed!"}
	var gotThink, gotText string
	for _, ch := range chunks {
		th, tx := sp.Feed(ch)
		gotThink += th
		gotText += tx
	}
	th, tx := sp.Flush()
	gotThink += th
	gotText += tx
	if gotThink != "analyzing bug" || strings.TrimSpace(gotText) != "Fixed!" {
		t.Fatalf("expected <think> splitter to separate thinking=%q text=%q", gotThink, gotText)
	}

	// 4. Built-in update_plan tool
	var planEvs []Event
	execTool := &ToolExecutor{
		ThreadID: "th_plan",
		OnEvent: func(ev Event) {
			planEvs = append(planEvs, ev)
		},
	}
	res := execTool.Execute(context.Background(), ToolCall{
		ID:        "call_plan",
		Name:      "update_plan",
		Arguments: `{"focus":"Building Markdown preview","steps":[{"text":"Read code","status":"done"},{"text":"Edit file","status":"active"}]}`,
	})
	if res.IsError || len(planEvs) != 1 || planEvs[0].ItemKind != "plan" || len(planEvs[0].PlanSteps) != 2 || planEvs[0].Focus != "Building Markdown preview" {
		t.Fatalf("expected update_plan tool to emit plan event + focus, res=%+v evs=%+v", res, planEvs)
	}
	if !strings.Contains(BuildSystemPrompt("/tmp/repo", false, false, nil), "update_plan") {
		t.Fatalf("expected BuildSystemPrompt to instruct API Agents to call update_plan on complex multi-step tasks")
	}

	// 5. Antigravity CLI (`agy`) 2-frame streaming update_steps (empty params first -> populated on DONE) + update_focus
	agyEvents := []Event{}
	agySess := &cliSession{opts: StartOptions{OnEvent: func(ev Event) { agyEvents = append(agyEvents, ev) }}}
	agyParser := &cliStreamParser{
		session: agySess, turnID: "turn_agy",
		toolKinds: map[string]cliToolMeta{}, seenItems: map[string]bool{}, codexReasoning: map[string]string{},
	}
	// Frame 1: RUNNING with empty params must NOT emit a stray explore block
	agyParser.consumeLine(`{"event":"step_update","step_update":{"step_index":1,"step_type":"tool_call","state":"RUNNING","tool_name":"update_steps","tool_info":{"name":"update_steps","parameters":{}}}}`)
	// Frame 2: DONE with full steps payload must emit plan checklist!
	agyParser.consumeLine(`{"event":"step_update","step_update":{"step_index":1,"step_type":"tool_call","state":"DONE","tool_name":"update_steps","tool_info":{"name":"update_steps","parameters":{"steps":[{"title":"Implement Markdown preview","status":"in_progress"},{"title":"Add unit tests","status":"pending"}]}}}}`)
	// update_focus must emit EvFocusUpdated and never an explore block
	agyParser.consumeLine(`{"event":"step_update","step_update":{"step_index":2,"step_type":"tool_call","state":"DONE","tool_name":"update_focus","tool_info":{"name":"update_focus","parameters":{"focus":"Building Markdown preview, split, and outline"}}}}`)
	var gotAGYPlan []PlanStep
	var gotAGYFocus string
	for _, ev := range agyEvents {
		if ev.ItemKind == "explore" {
			t.Fatalf("update_steps/update_focus must NOT leak as explore block, got %+v", ev)
		}
		if ev.ItemKind == "plan" {
			gotAGYPlan = ev.PlanSteps
		}
		if ev.Kind == EvFocusUpdated {
			gotAGYFocus = ev.Focus
		}
	}
	if len(gotAGYPlan) != 2 || gotAGYPlan[0].Status != "active" || gotAGYPlan[1].Status != "todo" {
		t.Fatalf("expected AGY 2-frame update_steps parsed into PlanSteps, got %+v", gotAGYPlan)
	}
	if gotAGYFocus != "Building Markdown preview, split, and outline" {
		t.Fatalf("expected AGY update_focus emitted as EvFocusUpdated, got %q", gotAGYFocus)
	}

	// 6. Claude Code incremental TaskCreate / TaskUpdate checklist
	taskEvents := []Event{}
	taskSess := &cliSession{opts: StartOptions{OnEvent: func(ev Event) { taskEvents = append(taskEvents, ev) }}}
	taskParser := &cliStreamParser{
		session: taskSess, turnID: "turn_tasks",
		toolKinds: map[string]cliToolMeta{}, seenItems: map[string]bool{}, codexReasoning: map[string]string{},
	}
	taskParser.consumeLine(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tc1","name":"TaskCreate","input":{"subject":"Refactor parser","status":"in_progress"}},{"type":"tool_use","id":"tc2","name":"TaskCreate","input":{"subject":"Run verification","status":"pending"}}]}}`)
	taskParser.consumeLine(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"tu1","name":"TaskUpdate","input":{"taskId":"1","status":"completed"}},{"type":"tool_use","id":"tu2","name":"TaskUpdate","input":{"taskId":"2","status":"in_progress"}}]}}`)
	var latestTasks []PlanStep
	for _, ev := range taskEvents {
		if ev.ItemKind == "plan" {
			latestTasks = ev.PlanSteps
		}
	}
	if len(latestTasks) != 2 || latestTasks[0].Status != "done" || latestTasks[1].Status != "active" {
		t.Fatalf("expected TaskCreate/TaskUpdate parsed into live PlanSteps, got %+v", latestTasks)
	}
}
