package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"omni/internal/computeruse"
	"omni/internal/policy"
)

// Errors aligned with technical-design.md §6.1.
var (
	ErrClosed         = errors.New("agent: session closed")
	ErrNoApproval     = errors.New("agent: approval no longer pending")
	ErrUnknownSession = errors.New("agent: unknown session")
	ErrEmptyMessage   = errors.New("agent: empty message")
	ErrNotInstalled   = errors.New("agent: CLI not installed")
	ErrNeedsLogin     = errors.New("agent: login required")
	ErrMaxSteps       = errors.New("agent: exceeded max tool loop steps")
	ErrCanceled       = errors.New("agent: turn canceled")
)

// Effort represents reasoning effort level (F-CP-06).
type Effort string

const (
	EffortLow   Effort = "低"
	EffortMed   Effort = "中"
	EffortHigh  Effort = "高"
	EffortXHigh Effort = "极高"
)

// EffortCode normalizes Chinese or English effort labels into standard API/CLI tokens.
func (e Effort) Code() string {
	switch strings.ToLower(strings.TrimSpace(string(e))) {
	case "低", "low":
		return "low"
	case "中", "medium", "med":
		return "medium"
	case "极高", "max", "xhigh", "highest":
		return "high"
	default:
		return "high"
	}
}

// EffortVariantKey maps Chinese or English effort labels into canonical CLI variant tiers:
// "low", "medium", "high", or "xhigh".
func EffortVariantKey(e Effort) string {
	switch strings.ToLower(strings.TrimSpace(string(e))) {
	case "低", "low":
		return "low"
	case "中", "medium", "med":
		return "medium"
	case "极高", "xhigh", "max", "highest":
		return "xhigh"
	default:
		return "high"
	}
}

// Availability describes whether a CLI or API provider is usable.
type Availability struct {
	Status     string // "ok" | "login" | "missing" | "warn" | "error"
	Version    string
	InstallCmd string
	Message    string
}

// ModelInfo describes a model offered by a Provider.
type ModelInfo struct {
	ID             string            `json:"id"`
	Label          string            `json:"label"`
	EffortVariants map[string]string `json:"effortVariants,omitempty"` // "low"|"medium"|"high"|"xhigh" -> exact variant model ID
	InputPer1M     float64           `json:"inputPer1M,omitempty"`
	OutputPer1M    float64           `json:"outputPer1M,omitempty"`
	ContextWindow  int               `json:"contextWindow,omitempty"`
}

// ResolveForEffort returns the effective CLI/API model ID for the requested reasoning effort.
// For consolidated models with EffortVariants (e.g. agy's gemini-4-neon -> gemini-4-neon-high),
// it maps directly to the matching variant with graceful fallback if a tier is unavailable.
func (m ModelInfo) ResolveForEffort(e Effort) string {
	if len(m.EffortVariants) == 0 {
		return m.ID
	}
	want := EffortVariantKey(e)
	if id := m.EffortVariants[want]; id != "" {
		return id
	}
	var fallback []string
	switch want {
	case "xhigh":
		fallback = []string{"max", "high", "medium", "low"}
	case "low":
		fallback = []string{"medium", "high", "xhigh"}
	case "medium":
		fallback = []string{"high", "low", "xhigh"}
	default:
		fallback = []string{"high", "medium", "xhigh", "low"}
	}
	for _, k := range fallback {
		if id := m.EffortVariants[k]; id != "" {
			return id
		}
	}
	return m.ID
}

// SupportsEffort reports whether this model directly offers the given effort tier (or uses --effort natively).
func (m ModelInfo) SupportsEffort(e Effort) bool {
	if len(m.EffortVariants) == 0 {
		return true
	}
	want := EffortVariantKey(e)
	if m.EffortVariants[want] != "" {
		return true
	}
	return want == "xhigh" && m.EffortVariants["max"] != ""
}

// ContextRef is an attached context chip (@file, #db, #ssh, #http, #bp, #dbg, #term, #git, #wf, #img).
type ContextRef struct {
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	Ref       string `json:"ref,omitempty"`
	Snapshot  string `json:"snapshot,omitempty"`
	ImagePath string `json:"imagePath,omitempty"`
	MimeType  string `json:"mimeType,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
}

// HistoryMessage carries prior conversation turns for stateless API drivers.
type HistoryMessage struct {
	Role string // "user" | "assistant"
	Text string
}

// UserTurn is a single user submission to a Session.
type UserTurn struct {
	Text      string
	Contexts  []ContextRef
	ExtraHint string // optional slash-command augmentation (e.g. git diff for /review)
}

// EventKind enumerates Driver session events (§6.1).
type EventKind string

const (
	EvSessionStarted    EventKind = "session.started"
	EvTurnStarted       EventKind = "turn.started"
	EvTurnEnded         EventKind = "turn.ended"
	EvItemStarted       EventKind = "item.started"
	EvItemDelta         EventKind = "item.delta"
	EvItemCompleted     EventKind = "item.completed"
	EvApprovalRequested EventKind = "approval.requested"
	EvApprovalResolved  EventKind = "approval.resolved"
	EvUsageReported     EventKind = "usage.reported"
	EvFocusUpdated      EventKind = "focus.updated"
	EvNotice            EventKind = "notice"
)

// PlanStep represents a single step inside an Agent step-progress checklist (TodoWrite / update_steps / update_plan).
type PlanStep struct {
	Text   string
	Status string // "done" | "active" | "todo" | "skipped" | "failed"
}

// Event is emitted by a Session to the thread engine / UI.
type Event struct {
	Kind       EventKind
	ThreadID   string
	TurnID     string
	SessionID  string // external CLI session / thread ID for --resume
	ItemID     string
	ItemKind   string // "text" | "thinking" | "plan" | "cmd" | "edit" | "explore" | "approval" | "error"
	Title      string
	Text       string
	Path       string
	Command    string
	Output     string
	Items      []string
	PlanSteps  []PlanStep
	Focus      string // concise live phase summary (update_focus / update_plan.focus)
	Added      int
	Removed    int
	Result     string
	ResultOK   bool
	ApprovalID string
	Action     policy.Action
	Reason     string
	Decision   policy.Decision
	InputTok    int64
	OutputTok   int64
	CostUSD     float64
	Status      string // "done" | "canceled" | "failed"
	Error       string
	// Computer Use attachment metadata
	ImagePNG    []byte
	ImageWidth  int
	ImageHeight int
	LogicalW    float64
	LogicalH    float64
	ClickX      float64
	ClickY      float64
	HasClick    bool
	AppName     string
	// Subagent progress metadata (Claude Code–style child agent cards)
	SubagentID     string
	SubagentType   string
	ChildThreadID  string
	SubagentSteps  int
	SubagentTools  int
	SubagentStatus string // "running" | "done" | "failed" | "canceled"
	DurationSec    float64
}

// ExternalTool registers a dynamically injected tool (e.g. node-bound MCP tool or workflow_build/workflow_run).
type ExternalTool struct {
	Spec    ToolSpec
	Execute func(ctx context.Context, rawArgsJSON string) (string, error)
}

// StartOptions configures a Driver session (§4.6.1).
type StartOptions struct {
	ThreadID      string
	ProviderID    string // e.g. "claude", "codex", "antigravity", "ollama", "custom_1"
	BinPath       string // resolved binary path for CLI drivers
	ExtraPATH     string // login-shell PATH to inject into CLI subprocess env
	Resume        string // prior CLI session ID for multi-turn continuation
	Workdir       string
	InWorktree    bool
	ExtraDirs     []string
	Model         string
	Effort        Effort
	Temperature   *float64       // optional API sampling temperature override
	MaxTokens     int            // optional API max_tokens override
	Permission    policy.Mode
	PlanMode      bool
	ComputerUse   *computeruse.Controller // non-nil when Computer Use is enabled for this turn
	SubagentDepth int                     // 0 = main coordinator; >=1 = subagent (blocks infinite recursion)
	Subagents     []SubagentDef           // available built-in + custom subagent profiles
	RunSubagent   SubagentRunnerFunc      // dispatcher wired by Omni state runtime
	AllowedTools  []string                // optional tool allowlist for specialized subagents
	ExternalTools []ExternalTool          // dynamically injected MCP / coordinator tools
	MCPConfigPath string                  // optional ephemeral scoped MCP config JSON for Claude CLI
	SystemPrompt  string
	RolePrompt    string           // optional focused role/workflow instructions forwarded to CLI drivers too
	History       []HistoryMessage // full prior thread turns (used by API drivers and CLI fallback/fresh turns)
	DeltaHistory  []HistoryMessage // out-of-band turns appended after the resumed CLI session turn
	Policy        *policy.Policy
	MaxSteps      int
	Env           []string
	OnEvent       func(Event)
}

// Driver abstracts Official CLI Agents (Claude Code, Codex, Antigravity, etc.) and API providers.
type Driver interface {
	ID() string
	Detect(ctx context.Context) Availability
	Models(ctx context.Context) ([]ModelInfo, error)
	Start(ctx context.Context, opts StartOptions) (Session, error)
}

// Session is an active conversation with an Agent Driver.
type Session interface {
	Send(ctx context.Context, turn UserTurn) error
	Steer(ctx context.Context, text string) error
	Interrupt() error
	Resolve(approvalID string, dec policy.Decision) error
	Close() error
}

// DetectCLI probes PATH for a CLI binary and runs --version (F-PV-01).
func DetectCLI(ctx context.Context, bin, installCmd string) Availability {
	path, err := exec.LookPath(bin)
	if err != nil || path == "" {
		return Availability{Status: "missing", InstallCmd: installCmd, Message: "未检测到 " + bin}
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, path, "--version").CombinedOutput()
	if err != nil {
		return Availability{Status: "warn", Message: strings.TrimSpace(string(out))}
	}
	ver := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return Availability{Status: "ok", Version: ver}
}

// APIConfig holds connection settings for a custom Anthropic/OpenAI-compatible provider (F-PV-02).
type APIConfig struct {
	ID       string
	Name     string
	Protocol string // "anthropic" | "openai" (also accepts UI display strings like "Anthropic Messages")
	BaseURL  string
	APIKey   string
	Models   []ModelInfo
	Client   *http.Client // optional custom HTTP client (e.g. in tests)
}

// NormalizedProtocol maps UI protocol names ("Anthropic Messages", "OpenAI 兼容 (Chat Completions)", etc.)
// into canonical "anthropic" or "openai".
func (c APIConfig) NormalizedProtocol() string {
	p := strings.ToLower(strings.TrimSpace(c.Protocol))
	if strings.Contains(p, "anthropic") || strings.Contains(p, "claude") {
		return "anthropic"
	}
	return "openai"
}

// EndpointURL builds the full chat/messages endpoint without duplicating /v1.
func (c APIConfig) EndpointURL() string {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		if c.NormalizedProtocol() == "anthropic" {
			base = "https://api.anthropic.com"
		} else {
			base = "https://api.openai.com/v1"
		}
	}
	if c.NormalizedProtocol() == "anthropic" {
		if strings.HasSuffix(base, "/v1/messages") {
			return base
		}
		if strings.HasSuffix(base, "/v1") {
			return base + "/messages"
		}
		return base + "/v1/messages"
	}
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	if strings.HasSuffix(base, "/v1") {
		return base + "/chat/completions"
	}
	return base + "/v1/chat/completions"
}

func (c APIConfig) httpClient(timeout time.Duration) *http.Client {
	if c.Client != nil {
		return c.Client
	}
	if timeout <= 0 {
		return &http.Client{}
	}
	return &http.Client{Timeout: timeout}
}

// TestConnection performs a lightweight connectivity check (F-PV-03) and returns latency or error.
func TestConnection(ctx context.Context, cfg APIConfig) (time.Duration, error) {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return 0, errors.New("Base URL 不能为空")
	}
	start := time.Now()
	client := cfg.httpClient(10 * time.Second)
	url := cfg.EndpointURL()
	proto := cfg.NormalizedProtocol()
	var body []byte
	if proto == "anthropic" {
		model := "claude-sonnet-4-6"
		if len(cfg.Models) > 0 && cfg.Models[0].ID != "" {
			model = cfg.Models[0].ID
		}
		body, _ = json.Marshal(map[string]any{
			"model":      model,
			"max_tokens": 1,
			"messages":   []map[string]string{{"role": "user", "content": "ping"}},
		})
	} else {
		model := "gpt-4o-mini"
		if len(cfg.Models) > 0 && cfg.Models[0].ID != "" {
			model = cfg.Models[0].ID
		}
		body, _ = json.Marshal(map[string]any{
			"model":      model,
			"max_tokens": 1,
			"messages":   []map[string]string{{"role": "user", "content": "ping"}},
		})
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if proto == "anthropic" {
		req.Header.Set("x-api-key", cfg.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := client.Do(req)
	lat := time.Since(start)
	if err != nil {
		return lat, fmt.Errorf("网络不可达: %w", err)
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch resp.StatusCode {
	case 200, 201:
		return lat, nil
	case 401, 403:
		return lat, errors.New("API Key 无效或无权限 (HTTP " + fmt.Sprint(resp.StatusCode) + ")")
	case 404:
		return lat, errors.New("模型或接口路径不存在 (HTTP 404)")
	default:
		msg := strings.TrimSpace(string(snippet))
		if msg != "" {
			return lat, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
		}
		return lat, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
}

// StreamOpenAI streams SSE chat completions tokens via onDelta.
func StreamOpenAI(ctx context.Context, cfg APIConfig, model, system, prompt string, onDelta func(string)) error {
	payload, _ := json.Marshal(map[string]any{
		"model":  model,
		"stream": true,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": prompt},
		},
	})
	url := cfg.EndpointURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := cfg.httpClient(0).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) == nil && len(chunk.Choices) > 0 {
			if tok := chunk.Choices[0].Delta.Content; tok != "" && onDelta != nil {
				onDelta(tok)
			}
		}
	}
	return sc.Err()
}

// RingBuffer stores high-frequency streaming output outside Store.reduce (§4.4).
type RingBuffer struct {
	mu  sync.RWMutex
	buf strings.Builder
	max int
	ver uint64
}

func NewRingBuffer(maxBytes int) *RingBuffer {
	if maxBytes <= 0 {
		maxBytes = 256 * 1024
	}
	return &RingBuffer{max: maxBytes}
}

func (r *RingBuffer) Write(s string) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.WriteString(s)
	if r.buf.Len() > r.max {
		str := r.buf.String()
		r.buf.Reset()
		r.buf.WriteString(str[len(str)-r.max:])
	}
	r.ver++
	return r.ver
}

func (r *RingBuffer) String() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.buf.String()
}

func (r *RingBuffer) Version() uint64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.ver
}
