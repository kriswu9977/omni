package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"omni/internal/policy"
)

// CLIDriver runs a local Agent CLI binary (Claude Code, Codex, Antigravity, Qwen, GLM, Kimi, OpenCode)
// as an isolated subprocess, streaming NDJSON or plain-text events back into Omni.
type CLIDriver struct {
	providerID string
	binPath    string
	installCmd string
	models     []ModelInfo
}

// NewCLIDriver constructs a CLI-backed Driver.
func NewCLIDriver(providerID, binPath, installCmd string, models []ModelInfo) *CLIDriver {
	return &CLIDriver{
		providerID: providerID,
		binPath:    binPath,
		installCmd: installCmd,
		models:     models,
	}
}

func (d *CLIDriver) ID() string { return d.providerID }

func (d *CLIDriver) Detect(ctx context.Context) Availability {
	return DetectCLI(ctx, d.binPath, d.installCmd)
}

func (d *CLIDriver) Models(_ context.Context) ([]ModelInfo, error) {
	return d.models, nil
}

func (d *CLIDriver) Start(_ context.Context, opts StartOptions) (Session, error) {
	bin := firstNonEmptyStr(d.binPath, opts.BinPath)
	if bin == "" {
		return nil, ErrNotInstalled
	}
	return &cliSession{
		providerID: firstNonEmptyStr(opts.ProviderID, d.providerID),
		binPath:    bin,
		opts:       opts,
		sessionID:  opts.Resume,
	}, nil
}

type cliSession struct {
	providerID string
	binPath    string
	opts       StartOptions

	mu        sync.Mutex
	closed    bool
	sessionID string
	cancel    context.CancelFunc
	procPid   int
}

func (s *cliSession) emit(ev Event) {
	if s.opts.OnEvent != nil {
		if ev.ThreadID == "" {
			ev.ThreadID = s.opts.ThreadID
		}
		s.opts.OnEvent(ev)
	}
}

func (s *cliSession) Steer(_ context.Context, _ string) error { return nil }

func (s *cliSession) Resolve(_ string, _ policy.Decision) error { return ErrNoApproval }

func (s *cliSession) Interrupt() error {
	s.mu.Lock()
	cancel := s.cancel
	pid := s.procPid
	s.mu.Unlock()
	if pid > 0 {
		terminateProcessTree(pid)
	}
	if cancel != nil {
		cancel()
	}
	return nil
}

func (s *cliSession) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return s.Interrupt()
}

// BuildCLIArgs constructs per-CLI headless streaming command arguments.
// Exported for deterministic unit testing of flag generation.
func BuildCLIArgs(providerID, prompt string, opts StartOptions, resumeID string) []string {
	switch strings.ToLower(providerID) {
	case "claude":
		args := []string{
			"-p", prompt,
			"--output-format", "stream-json",
			"--verbose",
			"--include-partial-messages",
		}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		switch {
		case opts.PlanMode || opts.Permission == policy.ReadOnly:
			args = append(args, "--permission-mode", "plan")
		case opts.Permission == policy.Auto:
			args = append(args, "--permission-mode", "acceptEdits")
		case opts.Permission == policy.FullAccess:
			args = append(args, "--permission-mode", "bypassPermissions")
		}
		if resumeID != "" {
			args = append(args, "--resume", resumeID)
		}
		if strings.TrimSpace(opts.MCPConfigPath) != "" {
			args = append(args, "--mcp-config", strings.TrimSpace(opts.MCPConfigPath), "--strict-mcp-config")
		}
		return args

	case "codex":
		args := []string{"exec", "--json", "--skip-git-repo-check"}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		switch {
		case opts.PlanMode || opts.Permission == policy.ReadOnly:
			args = append(args, "--sandbox", "read-only")
		case opts.Permission == policy.Auto:
			args = append(args, "--full-auto")
		case opts.Permission == policy.FullAccess:
			args = append(args, "--dangerously-bypass-approvals-and-sandbox")
		}
		if resumeID != "" {
			args = append(args, "resume", resumeID, prompt)
		} else {
			args = append(args, prompt)
		}
		return args

	case "antigravity":
		args := []string{"-p", prompt, "--output-format", "stream-json"}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		if opts.Effort != "" && !modelHasEffortSuffix(opts.Model) {
			if ef := agyEffortFlag(opts.Effort); ef != "" {
				args = append(args, "--effort", ef)
			}
		}
		switch {
		case opts.PlanMode || opts.Permission == policy.ReadOnly:
			args = append(args, "--mode", "plan")
		case opts.Permission == policy.Auto:
			args = append(args, "--mode", "auto")
		case opts.Permission == policy.FullAccess:
			args = append(args, "--dangerously-skip-permissions")
		}
		if resumeID != "" {
			args = append(args, "--resume", resumeID)
		}
		return args

	case "qwen":
		args := []string{"-p", prompt, "--output-format", "stream-json"}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		if resumeID != "" {
			args = append(args, "--resume", resumeID)
		}
		return args

	case "opencode":
		args := []string{"run", prompt, "--format", "json"}
		if opts.Model != "" && opts.Model != "opencode/auto" {
			args = append(args, "--model", opts.Model)
		}
		if resumeID != "" {
			args = append(args, "--session", resumeID)
		}
		return args

	default:
		// Generic headless CLI (glm, kimi, etc.)
		args := []string{"-p", prompt}
		if opts.Model != "" {
			args = append(args, "--model", opts.Model)
		}
		return args
	}
}

// CLISupportsResume reports whether providerID's CLI binary supports native --resume / --session continuation.
func CLISupportsResume(providerID string) bool {
	switch strings.ToLower(strings.TrimSpace(providerID)) {
	case "claude", "codex", "antigravity", "qwen", "opencode":
		return true
	default:
		return false
	}
}

// FormatHistoryForCLI formats prior thread messages into a compact context block for CLI subprocesses
// when native --resume cannot be used (e.g. follow-up after a Workflow/Automation run, provider switch,
// or expired session) or when out-of-band messages arrived after the last CLI turn (isDelta=true).
func FormatHistoryForCLI(history []HistoryMessage, isDelta bool) string {
	var valid []HistoryMessage
	for _, h := range history {
		if strings.TrimSpace(h.Text) != "" {
			valid = append(valid, h)
		}
	}
	if len(valid) == 0 {
		return ""
	}

	const maxTotalRunes = 16000
	const maxTurnRunes = 4500

	// Keep the most recent turns within the rune budget so recent outputs and file paths are always preserved.
	formatted := make([]string, 0, len(valid))
	total := 0
	for i := len(valid) - 1; i >= 0; i-- {
		h := valid[i]
		roleLabel := "User"
		if h.Role == "assistant" {
			roleLabel = "Assistant"
		}
		txt := strings.TrimSpace(h.Text)
		runes := []rune(txt)
		if len(runes) > maxTurnRunes {
			// Keep both head (title/summary) and tail (artifact paths/conclusions).
			head := maxTurnRunes * 6 / 10
			tail := maxTurnRunes - head
			txt = string(runes[:head]) + "\n…[truncated]…\n" + string(runes[len(runes)-tail:])
		}
		entry := fmt.Sprintf("[%s]\n%s", roleLabel, txt)
		entryLen := len([]rune(entry))
		if total > 0 && total+entryLen > maxTotalRunes {
			break
		}
		formatted = append(formatted, entry)
		total += entryLen
	}
	// Reverse back into chronological order
	for l, r := 0, len(formatted)-1; l < r; l, r = l+1, r-1 {
		formatted[l], formatted[r] = formatted[r], formatted[l]
	}

	var sb strings.Builder
	if isDelta {
		sb.WriteString("<new_thread_events_since_last_turn>\n")
		sb.WriteString("The following messages/results occurred in this Omni thread after your previous turn (e.g. a workflow run, scheduled task, or subagent execution). Treat them as active conversation context:\n\n")
		sb.WriteString(strings.Join(formatted, "\n\n"))
		sb.WriteString("\n</new_thread_events_since_last_turn>")
	} else {
		sb.WriteString("<thread_context>\n")
		sb.WriteString("You are continuing an existing Omni conversation thread. The prior conversation history (including any workflow/automation runs, generated artifacts, and file paths) is provided below:\n\n")
		sb.WriteString(strings.Join(formatted, "\n\n"))
		sb.WriteString("\n</thread_context>")
	}
	return sb.String()
}

func (s *cliSession) buildCLIPrompt(turn UserTurn, useResume bool) string {
	base := FormatUserPrompt(turn, s.opts.Workdir)
	var prefix strings.Builder
	if !useResume && strings.TrimSpace(s.opts.RolePrompt) != "" {
		prefix.WriteString("<role_instructions>\n")
		prefix.WriteString(strings.TrimSpace(s.opts.RolePrompt))
		prefix.WriteString("\n</role_instructions>\n\n")
	}
	if s.opts.PlanMode {
		prefix.WriteString("[Plan Mode: inspect the codebase and present a clear step-by-step plan without modifying files yet.]\n\n")
	} else if s.opts.Permission == policy.ReadOnly {
		prefix.WriteString("[Read-only Mode: analyze and answer without modifying files or running mutating commands.]\n\n")
	}
	if !useResume && len(s.opts.History) > 0 {
		if histBlock := FormatHistoryForCLI(s.opts.History, false); histBlock != "" {
			prefix.WriteString(histBlock)
			prefix.WriteString("\n\n<current_user_message>\n")
			prefix.WriteString(base)
			prefix.WriteString("\n</current_user_message>")
			return prefix.String()
		}
	} else if useResume && len(s.opts.DeltaHistory) > 0 {
		if deltaBlock := FormatHistoryForCLI(s.opts.DeltaHistory, true); deltaBlock != "" {
			prefix.WriteString(deltaBlock)
			prefix.WriteString("\n\n<current_user_message>\n")
			prefix.WriteString(base)
			prefix.WriteString("\n</current_user_message>")
			return prefix.String()
		}
	}
	prefix.WriteString(base)
	return prefix.String()
}

func (s *cliSession) runCLIOnce(tctx context.Context, turnID, prompt, resumeID string) (emittedText bool, streamErr string, waitErr error, stderrStr string) {
	args := BuildCLIArgs(s.providerID, prompt, s.opts, resumeID)
	cmd := exec.CommandContext(tctx, s.binPath, args...)
	if s.opts.Workdir != "" {
		cmd.Dir = s.opts.Workdir
	}
	configureProcessGroup(cmd)

	// Build clean environment with user login-shell PATH + binary dir
	binDir := filepath.Dir(s.binPath)
	extraPath := s.opts.ExtraPATH
	if binDir != "" && binDir != "." {
		if extraPath != "" {
			extraPath = binDir + string(os.PathListSeparator) + extraPath
		} else {
			extraPath = binDir
		}
	}
	env := mergePathEnv(os.Environ(), extraPath)
	if len(s.opts.Env) > 0 {
		env = append(env, s.opts.Env...)
	}
	cmd.Env = env

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false, "", err, ""
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return false, "", fmt.Errorf("无法启动 %s: %w", s.binPath, err), ""
	}
	s.mu.Lock()
	if cmd.Process != nil {
		s.procPid = cmd.Process.Pid
	}
	s.mu.Unlock()

	parser := &cliStreamParser{
		session:        s,
		turnID:         turnID,
		workDir:        s.opts.Workdir,
		toolKinds:      map[string]cliToolMeta{},
		seenItems:      map[string]bool{},
		codexReasoning: map[string]string{},
	}

	// Stream stdout line-by-line (up to 8 MB per JSON line)
	reader := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, rerr := reader.ReadString('\n')
		if len(line) > 0 {
			parser.consumeLine(line)
		}
		if rerr != nil {
			if !errors.Is(rerr, io.EOF) && tctx.Err() == nil {
				stderrBuf.WriteString("\n" + rerr.Error())
			}
			break
		}
	}

	waitErr = cmd.Wait()
	parser.finish()
	s.mu.Lock()
	s.procPid = 0
	s.mu.Unlock()
	return parser.emittedAnyText, parser.streamErr, waitErr, strings.TrimSpace(stderrBuf.String())
}

func (s *cliSession) Send(ctx context.Context, turn UserTurn) error {
	if strings.TrimSpace(turn.Text) == "" {
		return ErrEmptyMessage
	}
	tctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return ErrClosed
	}
	s.cancel = cancel
	resumeID := s.sessionID
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.procPid = 0
		s.mu.Unlock()
	}()

	turnID := fmt.Sprintf("turn_%d", time.Now().UnixNano())
	s.emit(Event{Kind: EvTurnStarted, TurnID: turnID})

	useResume := resumeID != "" && CLISupportsResume(s.providerID)
	effectiveResume := ""
	if useResume {
		effectiveResume = resumeID
	}
	prompt := s.buildCLIPrompt(turn, useResume)

	emittedAnyText, streamErr, waitErr, stderrTxt := s.runCLIOnce(tctx, turnID, prompt, effectiveResume)

	// Automatic fallback: if native --resume failed before outputting any text (e.g. expired/deleted CLI session),
	// clear the stale session ID and retry once with full thread History injected directly in the prompt.
	if useResume && tctx.Err() == nil && !emittedAnyText && (streamErr != "" || waitErr != nil) {
		s.mu.Lock()
		s.sessionID = ""
		s.mu.Unlock()
		fallbackPrompt := s.buildCLIPrompt(turn, false)
		emittedAnyText, streamErr, waitErr, stderrTxt = s.runCLIOnce(tctx, turnID+"_fb", fallbackPrompt, "")
	}

	if tctx.Err() != nil {
		s.emit(Event{Kind: EvTurnEnded, TurnID: turnID, Status: "canceled"})
		return tctx.Err()
	}

	if streamErr != "" {
		s.emit(Event{Kind: EvTurnEnded, TurnID: turnID, Status: "failed", Error: streamErr})
		return errors.New(streamErr)
	}

	if waitErr != nil {
		errTxt := stderrTxt
		if errTxt == "" {
			errTxt = waitErr.Error()
		} else if len(errTxt) > 1200 {
			errTxt = errTxt[len(errTxt)-1200:]
		}
		s.emit(Event{Kind: EvTurnEnded, TurnID: turnID, Status: "failed", Error: errTxt})
		return errors.New(errTxt)
	}

	// If stdout was empty and stderr had info, surface it nicely
	if !emittedAnyText && stderrTxt != "" {
		itemID := turnID + "_stderr_txt"
		s.emit(Event{Kind: EvItemStarted, TurnID: turnID, ItemID: itemID, ItemKind: "text"})
		s.emit(Event{Kind: EvItemDelta, TurnID: turnID, ItemID: itemID, ItemKind: "text", Text: stderrTxt})
		s.emit(Event{Kind: EvItemCompleted, TurnID: turnID, ItemID: itemID, ItemKind: "text", Text: stderrTxt})
	}

	s.emit(Event{Kind: EvTurnEnded, TurnID: turnID, Status: "done"})
	return nil
}

type cliToolMeta struct {
	itemID   string
	itemKind string // "explore" | "edit" | "cmd"
	title    string
	path     string
	command  string
}

type cliStreamParser struct {
	session        *cliSession
	turnID         string
	workDir        string
	textItemID     string
	textStarted    bool
	textSeq        int
	emittedAnyText bool
	streamedText   bool // true if text deltas streamed in current message
	streamedThink  bool // true if thinking deltas streamed in current message
	thinkItemID    string
	thinkStarted   bool
	thinkSeq       int
	toolKinds      map[string]cliToolMeta
	seenItems      map[string]bool
	codexReasoning map[string]string
	cliTasks       []PlanStep
	cliTaskIDs     map[string]int
	handledTasks   map[string]bool
	streamErr      string
}

func (p *cliStreamParser) recordSession(sid string) {
	sid = strings.TrimSpace(sid)
	if sid == "" {
		return
	}
	p.session.mu.Lock()
	changed := p.session.sessionID != sid
	p.session.sessionID = sid
	p.session.mu.Unlock()
	if changed {
		p.session.emit(Event{Kind: EvSessionStarted, TurnID: p.turnID, SessionID: sid})
	}
}

func (p *cliStreamParser) finishThinking() {
	if p.thinkStarted {
		p.session.emit(Event{Kind: EvItemCompleted, TurnID: p.turnID, ItemID: p.thinkItemID, ItemKind: "thinking"})
		p.thinkStarted = false
	}
}

func (p *cliStreamParser) finishText() {
	if p.textStarted {
		p.session.emit(Event{Kind: EvItemCompleted, TurnID: p.turnID, ItemID: p.textItemID, ItemKind: "text"})
		p.textStarted = false
	}
}

func (p *cliStreamParser) appendText(delta string) {
	if delta == "" {
		return
	}
	p.finishThinking()
	if !p.textStarted {
		p.textStarted = true
		p.textSeq++
		p.textItemID = fmt.Sprintf("%s_cli_text_%d", p.turnID, p.textSeq)
		p.session.emit(Event{Kind: EvItemStarted, TurnID: p.turnID, ItemID: p.textItemID, ItemKind: "text"})
	}
	p.emittedAnyText = true
	p.session.emit(Event{Kind: EvItemDelta, TurnID: p.turnID, ItemID: p.textItemID, ItemKind: "text", Text: delta})
}

func (p *cliStreamParser) appendThinking(delta string) {
	if delta == "" {
		return
	}
	if !p.thinkStarted {
		p.thinkStarted = true
		p.thinkSeq++
		p.thinkItemID = fmt.Sprintf("%s_cli_think_%d", p.turnID, p.thinkSeq)
		p.session.emit(Event{Kind: EvItemStarted, TurnID: p.turnID, ItemID: p.thinkItemID, ItemKind: "thinking"})
	}
	p.session.emit(Event{Kind: EvItemDelta, TurnID: p.turnID, ItemID: p.thinkItemID, ItemKind: "thinking", Text: delta})
}

func (p *cliStreamParser) emitPlanSteps(steps []PlanStep) {
	if len(steps) == 0 {
		return
	}
	p.finishThinking()
	allDone := true
	for _, st := range steps {
		if st.Status != "done" {
			allDone = false
			break
		}
	}
	kind := EvItemStarted
	if allDone {
		kind = EvItemCompleted
	}
	p.session.emit(Event{
		Kind:      kind,
		TurnID:    p.turnID,
		ItemID:    p.turnID + "_plan",
		ItemKind:  "plan",
		PlanSteps: steps,
		ResultOK:  true,
	})
}

func (p *cliStreamParser) finish() {
	p.finishThinking()
	p.finishText()
}

func (p *cliStreamParser) consumeLine(rawLine string) {
	trimmed := strings.TrimSpace(rawLine)
	if trimmed == "" {
		return
	}
	// If line is not JSON object, treat as plain-text streaming CLI output!
	if !strings.HasPrefix(trimmed, "{") {
		p.appendText(rawLine)
		return
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		p.appendText(rawLine)
		return
	}

	// Capture session / conversation / thread id from any standard field
	if sid := strField(obj, "conversation_id", "session_id", "sessionId", "sessionID", "thread_id"); sid != "" {
		p.recordSession(sid)
	}

	// Claude/Codex/Gemini use top-level "type"; Antigravity CLI (`agy`) uses top-level "event".
	typ := strings.ToLower(firstNonEmptyStr(strField(obj, "type"), strField(obj, "event")))
	switch typ {
	// ---- Claude Code / Antigravity init ----
	case "system", "init":
		if sid := strField(obj, "conversation_id", "session_id", "sessionId"); sid != "" {
			p.recordSession(sid)
		}

	// ---- Antigravity CLI (`agy --output-format stream-json`) step_update ----
	case "step_update":
		if su, ok := obj["step_update"].(map[string]any); ok {
			p.handleAGYStepUpdate(su)
		}

	case "stream_event":
		if evMap, ok := obj["event"].(map[string]any); ok {
			p.handleAnthropicStreamEvent(evMap)
		}

	case "assistant":
		// Claude Code emits complete assistant message containing text/thinking/tool_use blocks
		msgMap, _ := obj["message"].(map[string]any)
		if msgMap == nil {
			msgMap = obj
		}
		if contentList, ok := msgMap["content"].([]any); ok {
			for _, rawBlk := range contentList {
				blk, ok := rawBlk.(map[string]any)
				if !ok {
					continue
				}
				switch strings.ToLower(strField(blk, "type")) {
				case "text":
					if !p.streamedText {
						if txt := strField(blk, "text"); txt != "" {
							p.appendText(txt)
						}
					}
				case "thinking":
					if !p.streamedThink {
						if th := strField(blk, "thinking", "text"); th != "" {
							p.appendThinking(th)
							p.finishThinking()
						}
					}
				case "tool_use":
					id := strField(blk, "id")
					name := strField(blk, "name")
					input, _ := blk["input"].(map[string]any)
					p.emitToolStart(id, name, input)
				}
			}
		}
		p.streamedText = false
		p.streamedThink = false

	case "user":
		// Claude Code emits user message containing tool_result blocks
		msgMap, _ := obj["message"].(map[string]any)
		if msgMap == nil {
			msgMap = obj
		}
		if contentList, ok := msgMap["content"].([]any); ok {
			for _, rawBlk := range contentList {
				blk, ok := rawBlk.(map[string]any)
				if !ok {
					continue
				}
				if strings.ToLower(strField(blk, "type")) == "tool_result" {
					id := strField(blk, "tool_use_id")
					isErr, _ := blk["is_error"].(bool)
					out := extractToolResultText(blk["content"])
					p.emitToolComplete(id, out, !isErr)
				}
			}
		}

	// ---- Antigravity / Gemini stream-json ----
	case "message":
		role := strings.ToLower(strField(obj, "role"))
		if role == "assistant" || role == "model" || role == "" {
			if txt := strField(obj, "content", "text"); txt != "" {
				p.streamedText = true
				p.appendText(txt)
			}
		}

	case "tool_use":
		id := strField(obj, "tool_id", "id")
		name := strField(obj, "tool_name", "name")
		params, _ := obj["parameters"].(map[string]any)
		if params == nil {
			params, _ = obj["input"].(map[string]any)
		}
		p.emitToolStart(id, name, params)

	case "tool_result":
		id := strField(obj, "tool_id", "tool_use_id", "id")
		st := strings.ToLower(strField(obj, "status"))
		ok := st != "error" && st != "failed"
		if isErr, has := obj["is_error"].(bool); has && isErr {
			ok = false
		}
		out := extractToolResultText(obj["output"])
		if out == "" {
			out = extractToolResultText(obj["content"])
		}
		p.emitToolComplete(id, out, ok)

	// ---- Codex exec --json ----
	case "thread.started":
		if tid := strField(obj, "thread_id", "id"); tid != "" {
			p.recordSession(tid)
		}

	case "item.started", "item.updated", "item.completed":
		if item, ok := obj["item"].(map[string]any); ok {
			p.handleCodexItem(typ, item)
		}

	case "turn/plan/updated", "turn.plan.updated", "plan.updated":
		if steps := parsePlanStepsFromMap(obj); len(steps) > 0 {
			p.emitPlanSteps(steps)
		} else if params, ok := obj["params"].(map[string]any); ok {
			if steps := parsePlanStepsFromMap(params); len(steps) > 0 {
				p.emitPlanSteps(steps)
			}
		}

	case "turn.completed":
		p.emitUsageMap(obj["usage"])

	case "turn.failed", "error":
		msg := strField(obj, "message", "error")
		if errObj, ok := obj["error"].(map[string]any); ok {
			msg = firstNonEmptyStr(strField(errObj, "message"), msg)
		}
		if msg != "" {
			p.streamErr = msg
		}

	// ---- OpenCode --format json ----
	case "text":
		if part, ok := obj["part"].(map[string]any); ok {
			if txt := strField(part, "text"); txt != "" {
				p.streamedText = true
				p.appendText(txt)
			}
		} else if txt := strField(obj, "text"); txt != "" {
			p.streamedText = true
			p.appendText(txt)
		}

	// ---- Final result (Claude / Antigravity / Gemini) ----
	case "result":
		// Antigravity (`agy`) nests fields under obj["result"] map; Claude/Gemini keep them at top-level.
		resObj := obj
		if nested, ok := obj["result"].(map[string]any); ok && nested != nil {
			resObj = nested
		}
		if sid := strField(resObj, "conversation_id", "session_id", "sessionId"); sid != "" {
			p.recordSession(sid)
		}
		st := strings.ToUpper(strField(resObj, "status"))
		isErr, _ := resObj["is_error"].(bool)
		if isErr || st == "ERROR" || st == "FAILED" {
			errMsg := strField(resObj, "error", "message", "response", "result")
			if errMap, ok := resObj["error"].(map[string]any); ok {
				errMsg = firstNonEmptyStr(strField(errMap, "message", "error"), errMsg)
			}
			if errMsg != "" {
				p.streamErr = errMsg
			}
		} else if !p.emittedAnyText {
			if resTxt := strField(resObj, "response", "result", "text"); resTxt != "" {
				p.appendText(resTxt)
			} else if denied, ok := resObj["denied_actions"].([]any); ok && len(denied) > 0 {
				var names []string
				for _, raw := range denied {
					if dm, ok := raw.(map[string]any); ok {
						if nm := firstNonEmptyStr(strField(dm, "display_name", "action")); nm != "" {
							names = append(names, nm)
						}
					}
				}
				p.appendText(fmt.Sprintf("Antigravity CLI 在无头模式下自动拒绝了需要授权的操作（%s），因此未产生最终文本输出。你可以将权限模式切换为「完全访问」，或在 `~/.gemini/antigravity-cli/settings.json` 中配置允许规则后重试。", strings.Join(names, ", ")))
			}
		}
		p.emitUsageMap(resObj["usage"])
		if stats, ok := resObj["stats"].(map[string]any); ok {
			p.emitUsageMap(stats)
		}
	}
}

func (p *cliStreamParser) handleAGYStepUpdate(su map[string]any) {
	if sid := strField(su, "conversation_id", "session_id"); sid != "" {
		p.recordSession(sid)
	}
	stepType := strings.ToLower(strField(su, "step_type"))
	state := strings.ToUpper(strField(su, "state"))
	stepIdx := intField(su, "step_index")

	switch stepType {
	case "agent_response", "response", "assistant":
		if th := strField(su, "thinking_delta", "thought_delta", "reasoning_delta"); th != "" {
			p.streamedThink = true
			p.appendThinking(th)
		}
		if td := strField(su, "text_delta", "delta", "text"); td != "" {
			p.streamedText = true
			p.appendText(td)
		}
		if state == "DONE" {
			p.finishThinking()
		}

	case "thinking", "thought", "reasoning":
		if th := strField(su, "thinking_delta", "thought_delta", "text_delta", "text"); th != "" {
			p.streamedThink = true
			p.appendThinking(th)
		}
		if state == "DONE" {
			p.finishThinking()
		}

	case "plan", "todo", "steps", "checklist":
		if steps := parsePlanStepsFromMap(su); len(steps) > 0 {
			p.emitPlanSteps(steps)
		}
		if focus := strings.TrimSpace(strField(su, "focus", "summary")); focus != "" {
			p.session.emit(Event{Kind: EvFocusUpdated, TurnID: p.turnID, Focus: focus, Title: focus})
		}

	case "focus", "status":
		if focus := strings.TrimSpace(strField(su, "focus", "status", "message", "summary", "text")); focus != "" {
			p.session.emit(Event{Kind: EvFocusUpdated, TurnID: p.turnID, Focus: focus, Title: focus})
		}

	case "tool", "tool_call":
		toolID := fmt.Sprintf("agy_step_%d", stepIdx)
		toolInfo, _ := su["tool_info"].(map[string]any)
		toolName := firstNonEmptyStr(strField(su, "tool_name"), strField(toolInfo, "name"), "tool")
		var params map[string]any
		if toolInfo != nil {
			params, _ = toolInfo["parameters"].(map[string]any)
			if params == nil {
				params, _ = toolInfo["input"].(map[string]any)
			}
		}
		p.emitToolStart(toolID, toolName, params)
		if state == "DONE" || state == "ERROR" || state == "FAILED" {
			ok := state == "DONE"
			var out string
			if toolInfo != nil {
				if errObj, hasErr := toolInfo["error"].(map[string]any); hasErr && errObj != nil {
					ok = false
					out = firstNonEmptyStr(strField(errObj, "message", "error"), out)
				}
				if out == "" {
					out = firstNonEmptyStr(
						extractToolResultText(toolInfo["output"]),
						extractToolResultText(toolInfo["result"]),
						extractToolResultText(toolInfo["response"]),
					)
				}
			}
			p.emitToolComplete(toolID, out, ok)
		}
	}
}

func (p *cliStreamParser) handleAnthropicStreamEvent(ev map[string]any) {
	switch strings.ToLower(strField(ev, "type")) {
	case "content_block_delta":
		delta, _ := ev["delta"].(map[string]any)
		if delta == nil {
			return
		}
		switch strings.ToLower(strField(delta, "type")) {
		case "text_delta":
			if txt := strField(delta, "text"); txt != "" {
				p.streamedText = true
				p.appendText(txt)
			}
		case "thinking_delta":
			if th := strField(delta, "thinking"); th != "" {
				p.streamedThink = true
				p.appendThinking(th)
			}
		}
	case "content_block_stop":
		p.finishThinking()
	case "message_start":
		p.streamedText = false
		p.streamedThink = false
		if m, ok := ev["message"].(map[string]any); ok {
			p.emitUsageMap(m["usage"])
		}
	case "message_delta":
		p.emitUsageMap(ev["usage"])
	case "message_stop":
		p.finishThinking()
		p.finishText()
	}
}

func (p *cliStreamParser) handleCodexItem(eventType string, item map[string]any) {
	id := firstNonEmptyStr(strField(item, "id"), fmt.Sprintf("codex_%d", time.Now().UnixNano()))
	kind := strings.ToLower(strField(item, "type"))
	completed := eventType == "item.completed"

	switch kind {
	case "agent_message", "message":
		txt := strField(item, "text", "content")
		if txt != "" && completed {
			p.appendText(txt)
		}
	case "reasoning":
		txt := strField(item, "text", "summary")
		if txt != "" {
			prev := p.codexReasoning[id]
			if strings.HasPrefix(txt, prev) {
				if delta := txt[len(prev):]; delta != "" {
					p.appendThinking(delta)
				}
			} else if txt != prev {
				p.appendThinking(txt)
			}
			p.codexReasoning[id] = txt
		}
		if completed {
			p.finishThinking()
			delete(p.codexReasoning, id)
		}
	case "todo_list", "plan":
		if steps := parsePlanStepsFromMap(item); len(steps) > 0 {
			p.emitPlanSteps(steps)
		}
	case "command_execution":
		cmdStr := strField(item, "command")
		out := strField(item, "aggregated_output", "output")
		exitCode := intField(item, "exit_code")
		if !p.seenItems[id] {
			p.seenItems[id] = true
			p.session.emit(Event{
				Kind: EvItemStarted, TurnID: p.turnID, ItemID: id, ItemKind: "cmd",
				Title: firstNonEmptyStr(cmdStr, "shell command"), Command: cmdStr,
			})
		}
		if completed {
			badge := fmt.Sprintf("退出码 %d", exitCode)
			p.session.emit(Event{
				Kind: EvItemCompleted, TurnID: p.turnID, ItemID: id, ItemKind: "cmd",
				Title: firstNonEmptyStr(cmdStr, "shell command"), Command: cmdStr,
				Output: out, Result: badge, ResultOK: exitCode == 0,
			})
		}
	case "file_change":
		if !completed {
			return
		}
		if changes, ok := item["changes"].([]any); ok && len(changes) > 0 {
			for i, raw := range changes {
				ch, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				path := normalizeToolPath(strField(ch, "path"), p.workDir)
				if path == "" {
					continue
				}
				p.session.emit(Event{
					Kind: EvItemCompleted, TurnID: p.turnID, ItemID: fmt.Sprintf("%s_%d", id, i),
					ItemKind: "edit", Title: "已编辑 " + path, Path: path,
					Added: max(1, intField(ch, "added")), Removed: intField(ch, "removed"), ResultOK: true,
				})
			}
		} else if path := normalizeToolPath(strField(item, "path", "file"), p.workDir); path != "" {
			p.session.emit(Event{
				Kind: EvItemCompleted, TurnID: p.turnID, ItemID: id,
				ItemKind: "edit", Title: "已编辑 " + path, Path: path, Added: 1, ResultOK: true,
			})
		}
	}
}

func (p *cliStreamParser) emitToolStart(toolID, toolName string, params map[string]any) {
	if toolID == "" {
		toolID = fmt.Sprintf("t_%d", time.Now().UnixNano())
	}
	lower := strings.ToLower(toolName)

	// Focus / live status updates (e.g. Antigravity `update_focus`): never create an explore block;
	// update even if a prior streaming frame arrived with empty params!
	if isFocusToolName(lower) {
		p.toolKinds[toolID] = cliToolMeta{itemKind: "focus"}
		if focus := strings.TrimSpace(strField(params, "focus", "status", "message", "summary")); focus != "" {
			p.session.emit(Event{Kind: EvFocusUpdated, TurnID: p.turnID, Focus: focus, Title: focus})
		}
		return
	}

	// Full-list checklist tools (`TodoWrite`, `update_steps`, `update_plan`, `write_todos`):
	// Always classify as "plan" (never fall through to "explore" when frame 1 has empty params),
	// and re-parse on subsequent streaming frames once `steps`/`todos` arrive!
	if isPlanToolName(lower) {
		p.toolKinds[toolID] = cliToolMeta{itemID: p.turnID + "_plan", itemKind: "plan"}
		if steps := parsePlanStepsFromMap(params); len(steps) > 0 {
			p.finishThinking()
			p.finishText()
			p.emitPlanSteps(steps)
		}
		if focus := strings.TrimSpace(strField(params, "focus", "summary")); focus != "" {
			p.session.emit(Event{Kind: EvFocusUpdated, TurnID: p.turnID, Focus: focus, Title: focus})
		}
		return
	}

	// Incremental Claude Code task checklist tools (`TaskCreate` / `TaskUpdate`)
	if isTaskCreateTool(lower) || isTaskUpdateTool(lower) {
		p.toolKinds[toolID] = cliToolMeta{itemID: p.turnID + "_plan", itemKind: "plan"}
		if len(params) > 0 && !p.handledTasks[toolID] {
			if p.handledTasks == nil {
				p.handledTasks = map[string]bool{}
			}
			p.handledTasks[toolID] = true
			if isTaskCreateTool(lower) {
				p.applyCLITaskCreate(params)
			} else {
				p.applyCLITaskUpdate(params)
			}
		}
		return
	}

	if _, exists := p.toolKinds[toolID]; exists {
		return
	}
	p.finishThinking()
	p.finishText()
	meta := cliToolMeta{itemID: "cli_" + toolID, itemKind: "explore", title: toolName}

	switch {
	case strings.Contains(lower, "bash") || strings.Contains(lower, "shell") || strings.Contains(lower, "run_command") || strings.Contains(lower, "exec"):
		cmdStr := strField(params, "command", "cmd", "CommandLine", "command_line")
		meta.itemKind = "cmd"
		meta.command = cmdStr
		meta.title = firstNonEmptyStr(cmdStr, toolName)
	case strings.Contains(lower, "edit") || strings.Contains(lower, "write") || strings.Contains(lower, "replace") || strings.Contains(lower, "patch"):
		path := normalizeToolPath(strField(params, "file_path", "path", "target_file", "TargetFile", "AbsolutePath"), p.workDir)
		meta.itemKind = "edit"
		meta.path = path
		meta.title = "已编辑 " + firstNonEmptyStr(path, toolName)
	default:
		path := normalizeToolPath(strField(params, "file_path", "path", "pattern", "query", "AbsolutePath", "DirectoryPath", "SearchPath", "Query", "Pattern"), p.workDir)
		if path != "" {
			meta.title = fmt.Sprintf("%s %s", toolName, path)
		}
	}

	p.toolKinds[toolID] = meta
	p.session.emit(Event{
		Kind: EvItemStarted, TurnID: p.turnID, ItemID: meta.itemID, ItemKind: meta.itemKind,
		Title: meta.title, Path: meta.path, Command: meta.command,
		Items: []string{meta.title},
	})
}

func (p *cliStreamParser) emitToolComplete(toolID, output string, ok bool) {
	meta, exists := p.toolKinds[toolID]
	if !exists {
		return
	}
	if meta.itemKind == "plan" || meta.itemKind == "focus" {
		return
	}
	if len(output) > 12*1024 {
		output = output[:6*1024] + "\n... (truncated) ...\n" + output[len(output)-6*1024:]
	}
	badge := "完成"
	if !ok {
		badge = "失败"
	}
	added := 0
	if meta.itemKind == "edit" && ok {
		added = 1
	}
	p.session.emit(Event{
		Kind: EvItemCompleted, TurnID: p.turnID, ItemID: meta.itemID, ItemKind: meta.itemKind,
		Title: meta.title, Path: meta.path, Command: meta.command,
		Output: output, Result: badge, ResultOK: ok, Added: added,
		Items: []string{meta.title},
	})
}

func (p *cliStreamParser) emitUsageMap(raw any) {
	u, ok := raw.(map[string]any)
	if !ok || u == nil {
		return
	}
	inTok := int64(intField(u, "input_tokens", "prompt_tokens", "inputTokens"))
	outTok := int64(intField(u, "output_tokens", "completion_tokens", "outputTokens"))
	cost := floatField(u, "total_cost_usd", "cost_usd")
	if inTok > 0 || outTok > 0 || cost > 0 {
		p.session.emit(Event{Kind: EvUsageReported, TurnID: p.turnID, InputTok: inTok, OutputTok: outTok, CostUSD: cost})
	}
}

func normalizeToolPath(raw, workDir string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if workDir != "" && filepath.IsAbs(raw) {
		if rel, err := filepath.Rel(workDir, raw); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(raw)
}

func extractToolResultText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				if t := strField(m, "text", "content"); t != "" {
					parts = append(parts, t)
				}
			} else if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		return strField(x, "text", "output", "content")
	}
	return ""
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func intField(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch n := v.(type) {
			case float64:
				return int(n)
			case int:
				return n
			}
		}
	}
	return 0
}

func floatField(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if f, ok := v.(float64); ok {
				return f
			}
		}
	}
	return 0
}

func modelHasEffortSuffix(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	for _, suf := range []string{"-low", "-medium", "-high", "-xhigh", "-max", "-none"} {
		if strings.HasSuffix(m, suf) {
			return true
		}
	}
	return false
}

func isPlanToolName(lower string) bool {
	switch lower {
	case "todowrite", "todo_write", "update_steps", "update_plan", "write_todos", "set_plan":
		return true
	}
	return strings.Contains(lower, "todowrite") || strings.Contains(lower, "update_steps") || strings.Contains(lower, "update_plan")
}

func isFocusToolName(lower string) bool {
	switch lower {
	case "update_focus", "set_focus", "update_status":
		return true
	}
	return strings.Contains(lower, "update_focus")
}

func isTaskCreateTool(lower string) bool {
	return lower == "taskcreate" || lower == "task_create"
}

func isTaskUpdateTool(lower string) bool {
	return lower == "taskupdate" || lower == "task_update"
}

func (p *cliStreamParser) applyCLITaskCreate(params map[string]any) {
	title := strings.TrimSpace(firstNonEmptyStr(strField(params, "subject", "title", "content", "text", "activeForm", "description")))
	if title == "" {
		return
	}
	if p.cliTaskIDs == nil {
		p.cliTaskIDs = map[string]int{}
	}
	status := normalizePlanStatus(strField(params, "status", "state"))
	idx := len(p.cliTasks)
	p.cliTasks = append(p.cliTasks, PlanStep{Text: title, Status: status})
	idKey := firstNonEmptyStr(strField(params, "taskId", "task_id", "id"), fmt.Sprintf("%d", idx+1))
	p.cliTaskIDs[idKey] = idx
	p.finishThinking()
	p.finishText()
	snapshot := append([]PlanStep(nil), p.cliTasks...)
	p.emitPlanSteps(snapshot)
}

func (p *cliStreamParser) applyCLITaskUpdate(params map[string]any) {
	if len(p.cliTasks) == 0 {
		return
	}
	idKey := strings.TrimSpace(strField(params, "taskId", "task_id", "id"))
	idx := -1
	if idKey != "" && p.cliTaskIDs != nil {
		if found, ok := p.cliTaskIDs[idKey]; ok {
			idx = found
		}
	}
	if idx < 0 && idKey != "" {
		var num int
		if _, err := fmt.Sscanf(idKey, "%d", &num); err == nil && num >= 1 && num <= len(p.cliTasks) {
			idx = num - 1
		}
	}
	if idx < 0 || idx >= len(p.cliTasks) {
		return
	}
	rawStatus := strings.ToLower(strings.TrimSpace(strField(params, "status", "state")))
	if rawStatus == "deleted" || rawStatus == "removed" {
		p.cliTasks[idx].Status = "skipped"
	} else if rawStatus != "" {
		p.cliTasks[idx].Status = normalizePlanStatus(rawStatus)
	}
	if nextTitle := strings.TrimSpace(strField(params, "subject", "title", "content", "text")); nextTitle != "" {
		p.cliTasks[idx].Text = nextTitle
	}
	snapshot := append([]PlanStep(nil), p.cliTasks...)
	p.emitPlanSteps(snapshot)
}

func parsePlanStepsFromMap(m map[string]any) []PlanStep {
	if m == nil {
		return nil
	}
	var rawList []any
	for _, key := range []string{"todos", "steps", "items", "tasks", "plan"} {
		if arr, ok := m[key].([]any); ok && len(arr) > 0 {
			rawList = arr
			break
		}
	}
	if len(rawList) == 0 {
		return nil
	}
	out := make([]PlanStep, 0, len(rawList))
	for _, raw := range rawList {
		item, ok := raw.(map[string]any)
		if !ok {
			if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, PlanStep{Text: strings.TrimSpace(s), Status: "todo"})
			}
			continue
		}
		text := firstNonEmptyStr(strField(item, "content", "title", "text", "step", "label", "activeForm"))
		if strings.TrimSpace(text) == "" {
			continue
		}
		status := normalizePlanStatus(strField(item, "status", "state"))
		if completed, hasBool := item["completed"].(bool); hasBool && status == "todo" {
			if completed {
				status = "done"
			}
		}
		out = append(out, PlanStep{Text: strings.TrimSpace(text), Status: status})
	}
	return out
}

func normalizePlanStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "done", "completed", "complete", "finished", "success":
		return "done"
	case "active", "in_progress", "in-progress", "running", "working":
		return "active"
	case "skipped", "skip", "canceled", "cancelled":
		return "skipped"
	case "failed", "error":
		return "failed"
	default:
		return "todo"
	}
}

func agyEffortFlag(e Effort) string {
	switch strings.ToLower(strings.TrimSpace(string(e))) {
	case "低", "low":
		return "low"
	case "中", "medium", "med":
		return "medium"
	case "极高", "xhigh":
		return "xhigh"
	case "max", "highest":
		return "max"
	case "高", "high":
		return "high"
	default:
		return ""
	}
}
