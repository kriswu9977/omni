package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"omni/internal/policy"
)

// APIDriver implements Driver for Anthropic Messages, OpenAI-compatible APIs, and local Ollama.
type APIDriver struct {
	cfg APIConfig
}

// NewAPIDriver creates a Driver backed by an Anthropic Messages or OpenAI-compatible HTTP endpoint.
func NewAPIDriver(cfg APIConfig) *APIDriver {
	return &APIDriver{cfg: cfg}
}

// NewOllamaDriver creates an OpenAI-compatible API Driver targeting local Ollama ($OLLAMA_HOST or 127.0.0.1:11434).
func NewOllamaDriver(models []ModelInfo) *APIDriver {
	host := strings.TrimSpace(os.Getenv("OLLAMA_HOST"))
	if host == "" {
		host = "http://127.0.0.1:11434"
	}
	if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		host = "http://" + host
	}
	return &APIDriver{
		cfg: APIConfig{
			ID:       "ollama",
			Name:     "Ollama",
			Protocol: "openai",
			BaseURL:  strings.TrimRight(host, "/") + "/v1",
			Models:   models,
		},
	}
}

func (d *APIDriver) ID() string {
	if d.cfg.ID != "" {
		return "api:" + d.cfg.ID
	}
	return "api:custom"
}

func (d *APIDriver) Detect(ctx context.Context) Availability {
	if strings.TrimSpace(d.cfg.BaseURL) == "" {
		return Availability{Status: "error", Message: "Base URL 未配置"}
	}
	lat, err := TestConnection(ctx, d.cfg)
	if err != nil {
		return Availability{Status: "error", Message: err.Error()}
	}
	return Availability{Status: "ok", Message: fmt.Sprintf("连通性正常 (%d ms)", lat.Milliseconds())}
}

func (d *APIDriver) Models(_ context.Context) ([]ModelInfo, error) {
	return d.cfg.Models, nil
}

func (d *APIDriver) Start(_ context.Context, opts StartOptions) (Session, error) {
	if strings.TrimSpace(d.cfg.BaseURL) == "" {
		return nil, errors.New("API Base URL 未配置，请在「设置 › 模型与接入」中填写")
	}
	maxSteps := opts.MaxSteps
	if maxSteps <= 0 {
		maxSteps = 16
	}
	s := &apiSession{
		cfg:       d.cfg,
		opts:      opts,
		maxSteps:  maxSteps,
		approvals: make(map[string]chan policy.Decision),
	}
	return s, nil
}

type apiSession struct {
	cfg      APIConfig
	opts     StartOptions
	maxSteps int

	mu        sync.Mutex
	closed    bool
	turnCancel context.CancelFunc
	approvals map[string]chan policy.Decision
	mode      policy.Mode
}

func (s *apiSession) emit(ev Event) {
	if s.opts.OnEvent != nil {
		if ev.ThreadID == "" {
			ev.ThreadID = s.opts.ThreadID
		}
		s.opts.OnEvent(ev)
	}
}

func (s *apiSession) awaitApproval(ctx context.Context, approvalID string, action policy.Action, reason string) (policy.Decision, error) {
	ch := make(chan policy.Decision, 1)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return policy.Decision{}, ErrClosed
	}
	s.approvals[approvalID] = ch
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.approvals, approvalID)
		s.mu.Unlock()
	}()

	s.emit(Event{
		Kind:       EvApprovalRequested,
		ApprovalID: approvalID,
		Action:     action,
		Command:    firstNonEmptyStr(action.RawCommand, action.Path),
		Reason:     reason,
	})

	select {
	case dec := <-ch:
		s.emit(Event{
			Kind:       EvApprovalResolved,
			ApprovalID: approvalID,
			Decision:   dec,
		})
		return dec, nil
	case <-ctx.Done():
		return policy.Decision{}, ctx.Err()
	}
}

func (s *apiSession) Resolve(approvalID string, dec policy.Decision) error {
	s.mu.Lock()
	ch, ok := s.approvals[approvalID]
	if ok && dec.Approved && dec.Always {
		s.mode = policy.Auto
	}
	s.mu.Unlock()
	if !ok {
		return ErrNoApproval
	}
	select {
	case ch <- dec:
	default:
	}
	return nil
}

func (s *apiSession) Steer(_ context.Context, _ string) error { return nil }

func (s *apiSession) Interrupt() error {
	s.mu.Lock()
	cancel := s.turnCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (s *apiSession) Close() error {
	s.mu.Lock()
	s.closed = true
	cancel := s.turnCancel
	for id, ch := range s.approvals {
		close(ch)
		delete(s.approvals, id)
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (s *apiSession) Send(ctx context.Context, turn UserTurn) error {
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
	s.turnCancel = cancel
	s.mode = s.opts.Permission
	if s.mode == "" {
		s.mode = policy.Auto
	}
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.turnCancel = nil
		s.mu.Unlock()
	}()

	turnID := fmt.Sprintf("turn_%d", time.Now().UnixNano())
	s.emit(Event{Kind: EvTurnStarted, TurnID: turnID})

	readOnly := s.opts.Permission == policy.ReadOnly || s.opts.PlanMode
	sysPrompt := s.opts.SystemPrompt
	if strings.TrimSpace(sysPrompt) == "" {
		sysPrompt = BuildSystemPrompt(s.opts.Workdir, s.opts.PlanMode, s.opts.Permission == policy.ReadOnly, nil)
	}
	if s.opts.ComputerUse != nil && !strings.Contains(sysPrompt, "<computer_use>") {
		sysPrompt = AppendComputerUsePrompt(sysPrompt, readOnly)
	}
	if s.opts.SubagentDepth == 0 && s.opts.RunSubagent != nil && !strings.Contains(sysPrompt, "<subagents>") {
		sysPrompt = AppendSubagentPrompt(sysPrompt, s.opts.Subagents)
	}
	userPrompt := FormatUserPrompt(turn, s.opts.Workdir)

	execTool := &ToolExecutor{
		Workdir:       s.opts.Workdir,
		InWorktree:    s.opts.InWorktree,
		Mode:          s.mode,
		Policy:        s.opts.Policy,
		ExtraPATH:     s.opts.ExtraPATH,
		Env:           s.opts.Env,
		ThreadID:      s.opts.ThreadID,
		ProviderID:    firstNonEmptyStr(s.opts.ProviderID, s.cfg.ID),
		ComputerUse:   s.opts.ComputerUse,
		SubagentDepth: s.opts.SubagentDepth,
		Subagents:     s.opts.Subagents,
		RunSubagent:   s.opts.RunSubagent,
		AllowedTools:  s.opts.AllowedTools,
		ExternalTools: s.opts.ExternalTools,
		OnApprove:     s.awaitApproval,
		OnEvent:       s.emit,
	}

	userImages := collectTurnImageAttachments(turn)
	var err error
	if s.cfg.NormalizedProtocol() == "anthropic" {
		err = s.runAnthropicLoop(tctx, turnID, sysPrompt, userPrompt, userImages, readOnly, execTool)
	} else {
		err = s.runOpenAILoop(tctx, turnID, sysPrompt, userPrompt, userImages, readOnly, execTool)
	}

	status := "done"
	errMsg := ""
	if err != nil {
		if errors.Is(err, context.Canceled) {
			status = "canceled"
		} else {
			status = "failed"
			errMsg = err.Error()
		}
	}
	s.emit(Event{Kind: EvTurnEnded, TurnID: turnID, Status: status, Error: errMsg})
	return err
}

// ---------- OpenAI-Compatible (Chat Completions + Tool Calls + Ollama) ----------

type oaiMessage struct {
	Role       string        `json:"role"`
	Content    any           `json:"content"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	ToolCalls  []oaiToolCall `json:"tool_calls,omitempty"`
}

type oaiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type oaiStepResp struct {
	Text      string
	Thinking  string
	ToolCalls []ToolCall
	InputTok  int64
	OutputTok int64
}

type turnImageAttachment struct {
	MimeType string
	Base64   string
}

func collectTurnImageAttachments(turn UserTurn) []turnImageAttachment {
	const maxImgBytes = 8 * 1024 * 1024
	var out []turnImageAttachment
	for _, ref := range turn.Contexts {
		if ref.Kind != "img" || strings.TrimSpace(ref.ImagePath) == "" {
			continue
		}
		raw, err := os.ReadFile(ref.ImagePath)
		if err != nil || len(raw) == 0 || len(raw) > maxImgBytes {
			continue
		}
		mime := strings.TrimSpace(ref.MimeType)
		if mime == "" {
			mime = "image/png"
		}
		out = append(out, turnImageAttachment{
			MimeType: mime,
			Base64:   base64.StdEncoding.EncodeToString(raw),
		})
	}
	return out
}

func (s *apiSession) runOpenAILoop(ctx context.Context, turnID, sysPrompt, userPrompt string, images []turnImageAttachment, readOnly bool, execTool *ToolExecutor) error {
	msgs := make([]oaiMessage, 0, len(s.opts.History)+4)
	if sysPrompt != "" {
		msgs = append(msgs, oaiMessage{Role: "system", Content: sysPrompt})
	}
	for _, h := range s.opts.History {
		if strings.TrimSpace(h.Text) == "" {
			continue
		}
		role := h.Role
		if role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, oaiMessage{Role: role, Content: h.Text})
	}
	if len(images) > 0 {
		parts := make([]map[string]any, 0, len(images)+1)
		parts = append(parts, map[string]any{"type": "text", "text": userPrompt})
		for _, img := range images {
			parts = append(parts, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": fmt.Sprintf("data:%s;base64,%s", img.MimeType, img.Base64)},
			})
		}
		msgs = append(msgs, oaiMessage{Role: "user", Content: parts})
	} else {
		msgs = append(msgs, oaiMessage{Role: "user", Content: userPrompt})
	}

	tools := s.collectLoopTools(readOnly)
	useTools := len(tools) > 0

	for step := 0; step < s.maxSteps; step++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var stepTools []ToolSpec
		if useTools {
			stepTools = tools
		}
		res, err := s.streamOpenAIStep(ctx, turnID, step, msgs, stepTools)
		if err != nil {
			// Some local/gateway OpenAI-compatible models reject the "tools" field with HTTP 400; retry once without tools.
			if useTools && step == 0 && strings.Contains(strings.ToLower(err.Error()), "tool") && strings.Contains(err.Error(), "400") {
				useTools = false
				res, err = s.streamOpenAIStep(ctx, turnID, step, msgs, nil)
			}
			if err != nil {
				return err
			}
		}
		if res.InputTok > 0 || res.OutputTok > 0 {
			s.emit(Event{Kind: EvUsageReported, TurnID: turnID, InputTok: res.InputTok, OutputTok: res.OutputTok})
		}

		// Record assistant turn
		asst := oaiMessage{Role: "assistant", Content: res.Text}
		for _, tc := range res.ToolCalls {
			otc := oaiToolCall{ID: tc.ID, Type: "function"}
			otc.Function.Name = tc.Name
			otc.Function.Arguments = tc.Arguments
			asst.ToolCalls = append(asst.ToolCalls, otc)
		}
		msgs = append(msgs, asst)

		if len(res.ToolCalls) == 0 {
			return nil
		}

		// Sync mode in case user clicked "Always allow" on a previous step
		s.mu.Lock()
		execTool.Mode = s.mode
		s.mu.Unlock()

		var imageFollowups []map[string]any
		outputs := execToolCallsSmart(ctx, execTool, res.ToolCalls)
		for i, tc := range res.ToolCalls {
			out := outputs[i]
			msgs = append(msgs, oaiMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    out.Output,
			})
			if out.ImageBase64 != "" {
				imageFollowups = append(imageFollowups,
					map[string]any{"type": "text", "text": "Attached desktop screenshot from " + tc.Name + ":"},
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + out.ImageBase64}},
				)
			}
		}
		if len(imageFollowups) > 0 {
			msgs = append(msgs, oaiMessage{Role: "user", Content: imageFollowups})
		}
	}
	return ErrMaxSteps
}

func (s *apiSession) streamOpenAIStep(ctx context.Context, turnID string, step int, msgs []oaiMessage, tools []ToolSpec) (oaiStepResp, error) {
	model := s.opts.Model
	if model == "" && len(s.cfg.Models) > 0 {
		model = s.cfg.Models[0].ID
	}
	reqBody := map[string]any{
		"model":    model,
		"stream":   true,
		"messages": msgs,
	}
	lowModel := strings.ToLower(strings.TrimSpace(model))
	isReasoningModel := strings.HasPrefix(lowModel, "o1") || strings.HasPrefix(lowModel, "o3") || strings.HasPrefix(lowModel, "o4")
	if s.opts.Temperature != nil && !isReasoningModel {
		reqBody["temperature"] = *s.opts.Temperature
	}
	if s.opts.MaxTokens > 0 {
		if isReasoningModel {
			reqBody["max_completion_tokens"] = s.opts.MaxTokens
		} else {
			reqBody["max_tokens"] = s.opts.MaxTokens
		}
	}
	if len(tools) > 0 {
		oaiTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			oaiTools = append(oaiTools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  t.Parameters,
				},
			})
		}
		reqBody["tools"] = oaiTools
		reqBody["tool_choice"] = "auto"
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return oaiStepResp{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.EndpointURL(), bytes.NewReader(payload))
	if err != nil {
		return oaiStepResp{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if s.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.APIKey)
	}
	resp, err := s.cfg.httpClient(0).Do(req)
	if err != nil {
		return oaiStepResp{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return oaiStepResp{}, fmt.Errorf("API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var out oaiStepResp
	textItemID := fmt.Sprintf("%s_txt_%d", turnID, step)
	thinkItemID := fmt.Sprintf("%s_thk_%d", turnID, step)
	textStarted := false
	thinkStarted := false

	type partialTC struct {
		id   string
		name string
		args strings.Builder
	}
	tcMap := map[int]*partialTC{}

	// Support non-SSE JSON response if a proxy ignored stream=true
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") && !strings.Contains(ct, "event-stream") {
		raw, rerr := io.ReadAll(resp.Body)
		if rerr != nil {
			return out, rerr
		}
		var full struct {
			Choices []struct {
				Message struct {
					Content          string        `json:"content"`
					ReasoningContent string        `json:"reasoning_content"`
					Reasoning        string        `json:"reasoning"`
					ToolCalls        []oaiToolCall `json:"tool_calls"`
				} `json:"message"`
			} `json:"choices"`
			Usage struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if jerr := json.Unmarshal(raw, &full); jerr != nil {
			return out, fmt.Errorf("invalid API response: %w", jerr)
		}
		out.InputTok = full.Usage.PromptTokens
		out.OutputTok = full.Usage.CompletionTokens
		if len(full.Choices) > 0 {
			m := full.Choices[0].Message
			reason := firstNonEmptyStr(m.ReasoningContent, m.Reasoning)
			content := m.Content
			if reason == "" && strings.Contains(content, "<think>") {
				var sp thinkTagSplitter
				t1, c1 := sp.Feed(content)
				t2, c2 := sp.Flush()
				reason = t1 + t2
				content = strings.TrimLeft(c1+c2, "\r\n")
			}
			if reason != "" {
				out.Thinking = reason
				s.emit(Event{Kind: EvItemStarted, TurnID: turnID, ItemID: thinkItemID, ItemKind: "thinking"})
				s.emit(Event{Kind: EvItemDelta, TurnID: turnID, ItemID: thinkItemID, ItemKind: "thinking", Text: reason})
				s.emit(Event{Kind: EvItemCompleted, TurnID: turnID, ItemID: thinkItemID, ItemKind: "thinking", Text: reason})
			}
			if content != "" {
				out.Text = content
				s.emit(Event{Kind: EvItemStarted, TurnID: turnID, ItemID: textItemID, ItemKind: "text"})
				s.emit(Event{Kind: EvItemDelta, TurnID: turnID, ItemID: textItemID, ItemKind: "text", Text: content})
				s.emit(Event{Kind: EvItemCompleted, TurnID: turnID, ItemID: textItemID, ItemKind: "text", Text: content})
			}
			for i, tc := range m.ToolCalls {
				id := firstNonEmptyStr(tc.ID, fmt.Sprintf("call_%d_%d", step, i))
				out.ToolCalls = append(out.ToolCalls, ToolCall{ID: id, Name: tc.Function.Name, Arguments: tc.Function.Arguments})
			}
		}
		return out, nil
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var textBuf, thinkBuf strings.Builder
	var tagSplit thinkTagSplitter
	emitThinkTok := func(tok string) {
		if tok == "" {
			return
		}
		if !thinkStarted {
			thinkStarted = true
			s.emit(Event{Kind: EvItemStarted, TurnID: turnID, ItemID: thinkItemID, ItemKind: "thinking"})
		}
		thinkBuf.WriteString(tok)
		s.emit(Event{Kind: EvItemDelta, TurnID: turnID, ItemID: thinkItemID, ItemKind: "thinking", Text: tok})
	}
	finishThinkIfOpen := func() {
		if thinkStarted {
			thinkStarted = false
			s.emit(Event{Kind: EvItemCompleted, TurnID: turnID, ItemID: thinkItemID, ItemKind: "thinking", Text: thinkBuf.String()})
		}
	}
	emitTextTok := func(tok string) {
		if tok == "" {
			return
		}
		finishThinkIfOpen()
		if !textStarted {
			tok = strings.TrimLeft(tok, "\r\n")
			if tok == "" {
				return
			}
			textStarted = true
			s.emit(Event{Kind: EvItemStarted, TurnID: turnID, ItemID: textItemID, ItemKind: "text"})
		}
		textBuf.WriteString(tok)
		s.emit(Event{Kind: EvItemDelta, TurnID: turnID, ItemID: textItemID, ItemKind: "text", Text: tok})
	}

	for sc.Scan() {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if chunk.Usage != nil {
			out.InputTok = chunk.Usage.PromptTokens
			out.OutputTok = chunk.Usage.CompletionTokens
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		d := chunk.Choices[0].Delta
		reasonTok := firstNonEmptyStr(d.ReasoningContent, d.Reasoning)
		if reasonTok != "" {
			emitThinkTok(reasonTok)
		}
		if d.Content != "" {
			tTok, cTok := tagSplit.Feed(d.Content)
			emitThinkTok(tTok)
			emitTextTok(cTok)
		}
		for _, tc := range d.ToolCalls {
			p := tcMap[tc.Index]
			if p == nil {
				p = &partialTC{}
				tcMap[tc.Index] = p
			}
			if tc.ID != "" {
				p.id = tc.ID
			}
			if tc.Function.Name != "" {
				p.name += tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				p.args.WriteString(tc.Function.Arguments)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return out, err
	}
	ftTok, fcTok := tagSplit.Flush()
	emitThinkTok(ftTok)
	emitTextTok(fcTok)
	out.Thinking = thinkBuf.String()
	out.Text = textBuf.String()
	finishThinkIfOpen()
	if textStarted {
		s.emit(Event{Kind: EvItemCompleted, TurnID: turnID, ItemID: textItemID, ItemKind: "text", Text: out.Text})
	}
	if len(tcMap) > 0 {
		idxs := make([]int, 0, len(tcMap))
		for k := range tcMap {
			idxs = append(idxs, k)
		}
		sort.Ints(idxs)
		for _, idx := range idxs {
			p := tcMap[idx]
			if p.name == "" {
				continue
			}
			args := strings.TrimSpace(p.args.String())
			if args == "" {
				args = "{}"
			}
			out.ToolCalls = append(out.ToolCalls, ToolCall{
				ID:        firstNonEmptyStr(p.id, fmt.Sprintf("call_%d_%d", step, idx)),
				Name:      p.name,
				Arguments: args,
			})
		}
	}
	return out, nil
}

// ---------- Anthropic Messages API (SSE + Thinking + Tool Use) ----------

type antMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

func (s *apiSession) runAnthropicLoop(ctx context.Context, turnID, sysPrompt, userPrompt string, images []turnImageAttachment, readOnly bool, execTool *ToolExecutor) error {
	msgs := make([]antMessage, 0, len(s.opts.History)+4)
	for _, h := range s.opts.History {
		if strings.TrimSpace(h.Text) == "" {
			continue
		}
		role := h.Role
		if role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, antMessage{Role: role, Content: h.Text})
	}
	if len(images) > 0 {
		parts := make([]map[string]any, 0, len(images)+1)
		for _, img := range images {
			parts = append(parts, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": img.MimeType,
					"data":       img.Base64,
				},
			})
		}
		parts = append(parts, map[string]any{"type": "text", "text": userPrompt})
		msgs = append(msgs, antMessage{Role: "user", Content: parts})
	} else {
		msgs = append(msgs, antMessage{Role: "user", Content: userPrompt})
	}

	tools := s.collectLoopTools(readOnly)
	allowThinking := anthropicThinkingBudget(s.opts.Effort) > 0

	for step := 0; step < s.maxSteps; step++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res, rawBlocks, err := s.streamAnthropicStep(ctx, turnID, step, sysPrompt, msgs, tools, allowThinking)
		if err != nil {
			// If an Anthropic-compatible proxy/model rejects the extended thinking field with HTTP 400, retry cleanly without it.
			lowErr := strings.ToLower(err.Error())
			if allowThinking && strings.Contains(err.Error(), "400") && (strings.Contains(lowErr, "thinking") || strings.Contains(lowErr, "budget")) {
				allowThinking = false
				res, rawBlocks, err = s.streamAnthropicStep(ctx, turnID, step, sysPrompt, msgs, tools, false)
			}
			if err != nil {
				return err
			}
		}
		if res.InputTok > 0 || res.OutputTok > 0 {
			s.emit(Event{Kind: EvUsageReported, TurnID: turnID, InputTok: res.InputTok, OutputTok: res.OutputTok})
		}
		msgs = append(msgs, antMessage{Role: "assistant", Content: rawBlocks})
		if len(res.ToolCalls) == 0 {
			return nil
		}

		s.mu.Lock()
		execTool.Mode = s.mode
		s.mu.Unlock()

		var results []map[string]any
		outputs := execToolCallsSmart(ctx, execTool, res.ToolCalls)
		for i, tc := range res.ToolCalls {
			out := outputs[i]
			var content any = out.Output
			if out.ImageBase64 != "" {
				content = []map[string]any{
					{"type": "text", "text": out.Output},
					{
						"type": "image",
						"source": map[string]any{
							"type":       "base64",
							"media_type": "image/png",
							"data":       out.ImageBase64,
						},
					},
				}
			}
			results = append(results, map[string]any{
				"type":        "tool_result",
				"tool_use_id": tc.ID,
				"content":     content,
				"is_error":    out.IsError,
			})
		}
		msgs = append(msgs, antMessage{Role: "user", Content: results})
	}
	return ErrMaxSteps
}

func anthropicThinkingBudget(e Effort) int {
	switch strings.ToLower(strings.TrimSpace(string(e))) {
	case "中", "medium", "med":
		return 2048
	case "高", "high":
		return 4096
	case "极高", "xhigh", "max", "highest":
		return 8192
	default:
		return 0
	}
}

func (s *apiSession) streamAnthropicStep(ctx context.Context, turnID string, step int, sysPrompt string, msgs []antMessage, tools []ToolSpec, enableThinking bool) (oaiStepResp, []map[string]any, error) {
	model := s.opts.Model
	if model == "" && len(s.cfg.Models) > 0 {
		model = s.cfg.Models[0].ID
	}
	maxTokens := 4096
	if s.opts.MaxTokens > 0 {
		maxTokens = s.opts.MaxTokens
	}
	reqBody := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"stream":     true,
		"messages":   msgs,
	}
	// Anthropic API forbids custom temperature != 1 when extended thinking is enabled.
	if s.opts.Temperature != nil {
		reqBody["temperature"] = *s.opts.Temperature
	} else if enableThinking {
		if budget := anthropicThinkingBudget(s.opts.Effort); budget > 0 {
			if maxTokens <= budget {
				reqBody["max_tokens"] = budget + 4096
			}
			reqBody["thinking"] = map[string]any{
				"type":          "enabled",
				"budget_tokens": budget,
			}
		}
	}
	if sysPrompt != "" {
		reqBody["system"] = sysPrompt
	}
	if len(tools) > 0 {
		antTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			antTools = append(antTools, map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": t.Parameters,
			})
		}
		reqBody["tools"] = antTools
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return oaiStepResp{}, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.EndpointURL(), bytes.NewReader(payload))
	if err != nil {
		return oaiStepResp{}, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("anthropic-version", "2023-06-01")
	if s.cfg.APIKey != "" {
		req.Header.Set("x-api-key", s.cfg.APIKey)
	}
	resp, err := s.cfg.httpClient(0).Do(req)
	if err != nil {
		return oaiStepResp{}, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return oaiStepResp{}, nil, fmt.Errorf("Anthropic API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	type antBlockState struct {
		kind      string // "text" | "thinking" | "tool_use"
		itemID    string
		toolID    string
		toolName  string
		signature string
		buf       strings.Builder
	}
	blocks := map[int]*antBlockState{}
	var out oaiStepResp

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if ctx.Err() != nil {
			return out, nil, ctx.Err()
		}
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message *struct {
				Usage struct {
					InputTokens  int64 `json:"input_tokens"`
					OutputTokens int64 `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Usage *struct {
				OutputTokens int64 `json:"output_tokens"`
			} `json:"usage"`
			ContentBlock *struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
				Text string `json:"text"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "error":
			if ev.Error != nil && ev.Error.Message != "" {
				return out, nil, errors.New("Anthropic error: " + ev.Error.Message)
			}
		case "message_start":
			if ev.Message != nil {
				out.InputTok = ev.Message.Usage.InputTokens
				out.OutputTok = ev.Message.Usage.OutputTokens
			}
		case "message_delta":
			if ev.Usage != nil && ev.Usage.OutputTokens > 0 {
				out.OutputTok = ev.Usage.OutputTokens
			}
		case "content_block_start":
			if ev.ContentBlock == nil {
				continue
			}
			bs := &antBlockState{
				kind:     ev.ContentBlock.Type,
				itemID:   fmt.Sprintf("%s_ab_%d_%d", turnID, step, ev.Index),
				toolID:   ev.ContentBlock.ID,
				toolName: ev.ContentBlock.Name,
			}
			blocks[ev.Index] = bs
			if bs.kind == "text" {
				s.emit(Event{Kind: EvItemStarted, TurnID: turnID, ItemID: bs.itemID, ItemKind: "text"})
				if ev.ContentBlock.Text != "" {
					bs.buf.WriteString(ev.ContentBlock.Text)
					s.emit(Event{Kind: EvItemDelta, TurnID: turnID, ItemID: bs.itemID, ItemKind: "text", Text: ev.ContentBlock.Text})
				}
			} else if bs.kind == "thinking" {
				s.emit(Event{Kind: EvItemStarted, TurnID: turnID, ItemID: bs.itemID, ItemKind: "thinking"})
			}
		case "content_block_delta":
			bs := blocks[ev.Index]
			if bs == nil || ev.Delta == nil {
				continue
			}
			switch ev.Delta.Type {
			case "text_delta":
				if ev.Delta.Text != "" {
					bs.buf.WriteString(ev.Delta.Text)
					s.emit(Event{Kind: EvItemDelta, TurnID: turnID, ItemID: bs.itemID, ItemKind: "text", Text: ev.Delta.Text})
				}
			case "thinking_delta":
				if ev.Delta.Thinking != "" {
					bs.buf.WriteString(ev.Delta.Thinking)
					s.emit(Event{Kind: EvItemDelta, TurnID: turnID, ItemID: bs.itemID, ItemKind: "thinking", Text: ev.Delta.Thinking})
				}
			case "signature_delta":
				if ev.Delta.Signature != "" {
					bs.signature += ev.Delta.Signature
				}
			case "input_json_delta":
				bs.buf.WriteString(ev.Delta.PartialJSON)
			}
		case "content_block_stop":
			bs := blocks[ev.Index]
			if bs == nil {
				continue
			}
			if bs.kind == "text" {
				s.emit(Event{Kind: EvItemCompleted, TurnID: turnID, ItemID: bs.itemID, ItemKind: "text", Text: bs.buf.String()})
			} else if bs.kind == "thinking" {
				s.emit(Event{Kind: EvItemCompleted, TurnID: turnID, ItemID: bs.itemID, ItemKind: "thinking", Text: bs.buf.String()})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return out, nil, err
	}

	idxs := make([]int, 0, len(blocks))
	for k := range blocks {
		idxs = append(idxs, k)
	}
	sort.Ints(idxs)
	var rawBlocks []map[string]any
	for _, idx := range idxs {
		bs := blocks[idx]
		switch bs.kind {
		case "text":
			txt := bs.buf.String()
			out.Text += txt
			rawBlocks = append(rawBlocks, map[string]any{"type": "text", "text": txt})
		case "thinking":
			thTxt := bs.buf.String()
			out.Thinking += thTxt
			if bs.signature != "" {
				rawBlocks = append(rawBlocks, map[string]any{
					"type":      "thinking",
					"thinking":  thTxt,
					"signature": bs.signature,
				})
			}
		case "tool_use":
			args := strings.TrimSpace(bs.buf.String())
			if args == "" {
				args = "{}"
			}
			var inputObj any = map[string]any{}
			_ = json.Unmarshal([]byte(args), &inputObj)
			id := firstNonEmptyStr(bs.toolID, fmt.Sprintf("toolu_%d_%d", step, idx))
			out.ToolCalls = append(out.ToolCalls, ToolCall{ID: id, Name: bs.toolName, Arguments: args})
			rawBlocks = append(rawBlocks, map[string]any{
				"type":  "tool_use",
				"id":    id,
				"name":  bs.toolName,
				"input": inputObj,
			})
		}
	}
	return out, rawBlocks, nil
}

func (s *apiSession) collectLoopTools(readOnly bool) []ToolSpec {
	var tools []ToolSpec
	if s.opts.Workdir != "" {
		tools = append(tools, FilterTools(BuiltinTools(readOnly), s.opts.AllowedTools)...)
	}
	if s.opts.ComputerUse != nil {
		tools = append(tools, FilterTools(ComputerUseTools(readOnly), s.opts.AllowedTools)...)
	}
	if s.opts.SubagentDepth == 0 && s.opts.RunSubagent != nil {
		tools = append(tools, DispatchSubagentTool(s.opts.Subagents))
	}
	for _, ext := range s.opts.ExternalTools {
		tools = append(tools, ext.Spec)
	}
	return tools
}

// thinkTagSplitter separates inline <think>...</think> reasoning segments emitted by
// DeepSeek-R1 / Qwen / Ollama OpenAI-compatible streams across arbitrary chunk boundaries.
type thinkTagSplitter struct {
	inThink bool
	pending string
}

func (sp *thinkTagSplitter) Feed(chunk string) (thinkOut, textOut string) {
	if chunk == "" {
		return "", ""
	}
	buf := sp.pending + chunk
	sp.pending = ""
	var th, tx strings.Builder
	const openTag, closeTag = "<think>", "</think>"
	for len(buf) > 0 {
		if !sp.inThink {
			if idx := strings.Index(buf, openTag); idx >= 0 {
				tx.WriteString(buf[:idx])
				buf = buf[idx+len(openTag):]
				sp.inThink = true
				continue
			}
			// Hold back a potential partial "<think>" prefix at chunk tail.
			hold := partialSuffixLen(buf, openTag)
			tx.WriteString(buf[:len(buf)-hold])
			sp.pending = buf[len(buf)-hold:]
			break
		}
		if idx := strings.Index(buf, closeTag); idx >= 0 {
			th.WriteString(buf[:idx])
			buf = buf[idx+len(closeTag):]
			sp.inThink = false
			continue
		}
		hold := partialSuffixLen(buf, closeTag)
		th.WriteString(buf[:len(buf)-hold])
		sp.pending = buf[len(buf)-hold:]
		break
	}
	return th.String(), tx.String()
}

func (sp *thinkTagSplitter) Flush() (thinkOut, textOut string) {
	rem := sp.pending
	sp.pending = ""
	if rem == "" {
		return "", ""
	}
	if sp.inThink {
		return rem, ""
	}
	return "", rem
}

func partialSuffixLen(s, tag string) int {
	maxCheck := min(len(s), len(tag)-1)
	for n := maxCheck; n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}

// execToolCallsSmart runs tool calls sequentially by default, EXCEPT when multiple `dispatch_subagent`
// calls are emitted in the same assistant turn — those fan out concurrently via WaitGroup (Claude Code parity)
// while preserving exact original ordering in the returned slice!
func execToolCallsSmart(ctx context.Context, execTool *ToolExecutor, calls []ToolCall) []ToolExecResult {
	results := make([]ToolExecResult, len(calls))
	subCount := 0
	for _, tc := range calls {
		if tc.Name == "dispatch_subagent" {
			subCount++
		}
	}
	if subCount >= 2 {
		var wg sync.WaitGroup
		for i, tc := range calls {
			if tc.Name != "dispatch_subagent" {
				if ctx.Err() != nil {
					results[i] = ToolExecResult{Output: "canceled", IsError: true}
					continue
				}
				results[i] = execTool.Execute(ctx, tc)
				continue
			}
			wg.Add(1)
			go func(idx int, call ToolCall) {
				defer wg.Done()
				if ctx.Err() != nil {
					results[idx] = ToolExecResult{Output: "canceled", IsError: true}
					return
				}
				results[idx] = execTool.Execute(ctx, call)
			}(i, tc)
		}
		wg.Wait()
		return results
	}
	for i, tc := range calls {
		if ctx.Err() != nil {
			results[i] = ToolExecResult{Output: "canceled", IsError: true}
			continue
		}
		results[i] = execTool.Execute(ctx, tc)
	}
	return results
}
