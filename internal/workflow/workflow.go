package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

var (
	ErrCostCap       = errors.New("workflow: exceeded single-run cost cap")
	ErrMaxIterations = errors.New("workflow: exceeded loop maxIterations")
	ErrCycleDetected = errors.New("workflow: non-loop cycle detected in DAG")
)

// Defaults holds workflow-wide defaults (§4.19).
type Defaults struct {
	Provider    string  `yaml:"provider,omitempty" json:"provider,omitempty"`
	Model       string  `yaml:"model,omitempty" json:"model,omitempty"`
	Concurrency int     `yaml:"concurrency" json:"concurrency"`
	CostCapUSD  float64 `yaml:"costCapUSD" json:"costCapUSD"`
}

// VarField declares one typed variable in a Start schema, Agent structured output, Script output, or End output.
type VarField struct {
	Name        string `yaml:"name" json:"name"`
	Type        string `yaml:"type" json:"type"` // string | number | boolean | object | array | file
	Required    bool   `yaml:"required,omitempty" json:"required,omitempty"`
	Default     string `yaml:"default,omitempty" json:"default,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// InputBinding binds a named input to either an upstream variable path or a literal value.
type InputBinding struct {
	Name    string `yaml:"name" json:"name"`
	Mode    string `yaml:"mode" json:"mode"` // "ref" | "literal"
	Ref     string `yaml:"ref,omitempty" json:"ref,omitempty"`
	Literal string `yaml:"literal,omitempty" json:"literal,omitempty"`
}

// MCPNodeBinding attaches one configured global MCP server (by ID) to a workflow node.
type MCPNodeBinding struct {
	ServerID  string   `yaml:"serverId" json:"serverId"`
	ToolNames []string `yaml:"toolNames,omitempty" json:"toolNames,omitempty"` // empty = all tools on that server
}

// CustomModelOverride optionally overrides API endpoint/key/sampling for one node.
// API keys are never persisted in YAML/JSON; only the Vault key reference
// ("wf.node.<wfID>.<nodeID>.apikey") is stored.
type CustomModelOverride struct {
	BaseURL     string   `yaml:"baseUrl,omitempty" json:"baseUrl,omitempty"`
	Protocol    string   `yaml:"protocol,omitempty" json:"protocol,omitempty"` // "" | "openai" | "anthropic"
	APIKeyRef   string   `yaml:"apiKeyRef,omitempty" json:"apiKeyRef,omitempty"`
	Temperature *float64 `yaml:"temperature,omitempty" json:"temperature,omitempty"`
	MaxTokens   int      `yaml:"maxTokens,omitempty" json:"maxTokens,omitempty"`
}

// ConditionRule compares a variable reference against a literal or variable target.
// Canonical Op values: eq | neq | gt | gte | lt | lte | contains | not_contains | is_empty | not_empty | matches
type ConditionRule struct {
	LeftVar   string `yaml:"leftVar" json:"leftVar"`
	Op        string `yaml:"op" json:"op"`
	RightMode string `yaml:"rightMode,omitempty" json:"rightMode,omitempty"` // "literal" | "ref"
	RightVal  string `yaml:"rightVal,omitempty" json:"rightVal,omitempty"`
}

// ConditionBranch defines one ordered IF/ELIF/ELSE output branch on a cond/switch node.
type ConditionBranch struct {
	ID         string          `yaml:"id" json:"id"` // "if" | "elif_1" | "else" (legacy: "yes" | "no")
	Label      string          `yaml:"label" json:"label"`
	IsElse     bool            `yaml:"isElse,omitempty" json:"isElse,omitempty"`
	Logic      string          `yaml:"logic,omitempty" json:"logic,omitempty"` // "and" | "or"
	Conditions []ConditionRule `yaml:"conditions,omitempty" json:"conditions,omitempty"`
	RawExpr    string          `yaml:"rawExpr,omitempty" json:"rawExpr,omitempty"`
}

// LoopConfig defines structured loop continuation rules on a backward Edge.
// MaxIterations counts maximum back-edge traversals (retries) for "while"/"until"
// (matching legacy MaxIterations=2 => up to 2 retries / 3 total runs), and for "count"
// counts total executions (max traversals = MaxIterations - 1).
type LoopConfig struct {
	Enabled       bool            `yaml:"enabled" json:"enabled"`
	Mode          string          `yaml:"mode" json:"mode"`                     // "while" | "until" | "count"
	Logic         string          `yaml:"logic,omitempty" json:"logic,omitempty"` // "and" | "or"
	Conditions    []ConditionRule `yaml:"conditions,omitempty" json:"conditions,omitempty"`
	RawExpr       string          `yaml:"rawExpr,omitempty" json:"rawExpr,omitempty"`
	MaxIterations int             `yaml:"maxIterations" json:"maxIterations"`                     // 1..50
	OnMaxReached  string          `yaml:"onMaxReached,omitempty" json:"onMaxReached,omitempty"` // "continue" | "fail" | "fallback"
	CarryFields   []InputBinding  `yaml:"carryFields,omitempty" json:"carryFields,omitempty"`
}

// ErrorPolicy defines node-level resilience and error routing.
type ErrorPolicy struct {
	TimeoutSec   int    `yaml:"timeoutSec,omitempty" json:"timeoutSec,omitempty"`
	RetryCount   int    `yaml:"retryCount,omitempty" json:"retryCount,omitempty"`
	RetryDelayMs int    `yaml:"retryDelayMs,omitempty" json:"retryDelayMs,omitempty"`
	OnError      string `yaml:"onError,omitempty" json:"onError,omitempty"` // "fail" | "default" | "error_branch"
	DefaultValue string `yaml:"defaultValue,omitempty" json:"defaultValue,omitempty"`
}

// ForEachConfig configures batch iteration over an upstream array variable for a single node
// (e.g., per-shot keyframe/I2V generation or multi-SKU / multi-store e-commerce operations).
type ForEachConfig struct {
	Enabled     bool   `yaml:"enabled" json:"enabled"`
	ItemsExpr   string `yaml:"itemsExpr" json:"itemsExpr"`                   // e.g. "{{n7.shots}}" or "n7.shots"
	FilterExpr  string `yaml:"filterExpr,omitempty" json:"filterExpr,omitempty"` // optional filter e.g. "{{item.needs_reroll}} == true"
	ItemVar     string `yaml:"itemVar,omitempty" json:"itemVar,omitempty"`   // default "item"
	Concurrency int    `yaml:"concurrency,omitempty" json:"concurrency,omitempty"` // default 2
}

// ToolConfig holds structured fields for specialized tool nodes.
type ToolConfig struct {
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"` // "shell" | "script" | "http" | "sql" | "mcp" | "drama" | "image_gen" | "video_gen" | "tts_audio" | "video_edit" | "platform_publish" | "browser" | "subworkflow"
	// Shell
	WorkDir string `yaml:"workDir,omitempty" json:"workDir,omitempty"`
	Command string `yaml:"command,omitempty" json:"command,omitempty"`
	// Custom Script (inline code or workspace script file with structured JSON I/O)
	ScriptLang   string            `yaml:"scriptLang,omitempty" json:"scriptLang,omitempty"`     // "python" | "javascript" | "shell" | "powershell"
	ScriptSource string            `yaml:"scriptSource,omitempty" json:"scriptSource,omitempty"` // "inline" | "file"
	ScriptCode   string            `yaml:"scriptCode,omitempty" json:"scriptCode,omitempty"`
	ScriptPath   string            `yaml:"scriptPath,omitempty" json:"scriptPath,omitempty"`
	ScriptArgs   string            `yaml:"scriptArgs,omitempty" json:"scriptArgs,omitempty"`
	ScriptEnv    map[string]string `yaml:"scriptEnv,omitempty" json:"scriptEnv,omitempty"`
	Interpreter  string            `yaml:"interpreter,omitempty" json:"interpreter,omitempty"`
	// HTTP
	Method  string            `yaml:"method,omitempty" json:"method,omitempty"`
	URL     string            `yaml:"url,omitempty" json:"url,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty" json:"headers,omitempty"`
	Body    string            `yaml:"body,omitempty" json:"body,omitempty"`
	// SQL (bound to s.DBSources by ID)
	DBSourceID string `yaml:"dbSourceId,omitempty" json:"dbSourceId,omitempty"`
	SQL        string `yaml:"sql,omitempty" json:"sql,omitempty"`
	// Direct MCP Tool Call (bound to s.MCPServers by ID)
	MCPServerID string `yaml:"mcpServerId,omitempty" json:"mcpServerId,omitempty"`
	MCPToolName string `yaml:"mcpToolName,omitempty" json:"mcpToolName,omitempty"`
	MCPArgsJSON string `yaml:"mcpArgsJson,omitempty" json:"mcpArgsJson,omitempty"`
	// AI Image Generation & Character Reference Sheets (kind == "image_gen")
	MediaProvider string   `yaml:"mediaProvider,omitempty" json:"mediaProvider,omitempty"` // "auto" | "gemini" | "openai" | "flux" | "jimeng" | "comfyui" | "native"
	MediaModel    string   `yaml:"mediaModel,omitempty" json:"mediaModel,omitempty"`
	MediaMode     string   `yaml:"mediaMode,omitempty" json:"mediaMode,omitempty"` // "character_sheet" | "scene_concept" | "keyframe" | "product_photo" | "custom"
	Prompt        string   `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	RefImages     []string `yaml:"refImages,omitempty" json:"refImages,omitempty"` // reference image paths or {{var}} expressions
	Aspect        string   `yaml:"aspect,omitempty" json:"aspect,omitempty"`       // "9:16" | "16:9" | "1:1" | "3:4"
	Variants      int      `yaml:"variants,omitempty" json:"variants,omitempty"`   // candidate count (1..4)
	Seed          int64    `yaml:"seed,omitempty" json:"seed,omitempty"`
	OutputDir     string   `yaml:"outputDir,omitempty" json:"outputDir,omitempty"`
	// AI Video Generation / I2V / LipSync (kind == "video_gen")
	VideoMode    string  `yaml:"videoMode,omitempty" json:"videoMode,omitempty"`       // "i2v" | "flf2v" | "lipsync" | "t2v"
	FirstFrame   string  `yaml:"firstFrame,omitempty" json:"firstFrame,omitempty"`
	LastFrame    string  `yaml:"lastFrame,omitempty" json:"lastFrame,omitempty"`
	AudioPath    string  `yaml:"audioPath,omitempty" json:"audioPath,omitempty"`
	MotionPrompt string  `yaml:"motionPrompt,omitempty" json:"motionPrompt,omitempty"`
	DurationSec  float64 `yaml:"durationSec,omitempty" json:"durationSec,omitempty"`
	AsyncPollSec int     `yaml:"asyncPollSec,omitempty" json:"asyncPollSec,omitempty"`
	// Multi-Character TTS + SFX + BGM Mastering (kind == "tts_audio")
	CastRef       string  `yaml:"castRef,omitempty" json:"castRef,omitempty"`
	StoryboardRef string  `yaml:"storyboardRef,omitempty" json:"storyboardRef,omitempty"`
	BGMMood       string  `yaml:"bgmMood,omitempty" json:"bgmMood,omitempty"`
	BGMPath       string  `yaml:"bgmPath,omitempty" json:"bgmPath,omitempty"`
	SFXDir        string  `yaml:"sfxDir,omitempty" json:"sfxDir,omitempty"`
	DuckingDB     float64 `yaml:"duckingDb,omitempty" json:"duckingDb,omitempty"`
	ExportSRT     bool    `yaml:"exportSrt,omitempty" json:"exportSrt,omitempty"`
	ExportASS     bool    `yaml:"exportAss,omitempty" json:"exportAss,omitempty"`
	// Cross-Platform Video Editing: FFmpeg + Jianying Draft + Native AVF (kind == "video_edit")
	EditEngine     string `yaml:"editEngine,omitempty" json:"editEngine,omitempty"`         // "auto" | "ffmpeg" | "jianying_draft" | "native_avf"
	EditOp         string `yaml:"editOp,omitempty" json:"editOp,omitempty"`                 // "assemble_drama" | "concat" | "trim" | "mix_audio" | "burn_subtitles" | "extract_frames" | "ecommerce_promo"
	EditSpecRef    string `yaml:"editSpecRef,omitempty" json:"editSpecRef,omitempty"`
	FPS            int    `yaml:"fps,omitempty" json:"fps,omitempty"`
	SubtitleStyle  string `yaml:"subtitleStyle,omitempty" json:"subtitleStyle,omitempty"`   // "drama_pop" | "clean" | "ecommerce_bold" | "bilingual"
	ExportJianying bool   `yaml:"exportJianying,omitempty" json:"exportJianying,omitempty"`
	AntiDup        bool   `yaml:"antiDup,omitempty" json:"antiDup,omitempty"`
	// Multi-Platform Publishing / Listing (kind == "platform_publish")
	AccountID   string `yaml:"accountId,omitempty" json:"accountId,omitempty"`
	Platform    string `yaml:"platform,omitempty" json:"platform,omitempty"`       // "douyin" | "kuaishou" | "hongguo" | "shipinhao" | "xiaohongshu" | "tiktok" | "doudian" | "taobao" | "pdd" | "shopify"
	PublishMode string `yaml:"publishMode,omitempty" json:"publishMode,omitempty"` // "draft" | "publish" | "schedule"
	MediaPath   string `yaml:"mediaPath,omitempty" json:"mediaPath,omitempty"`
	CoverPath   string `yaml:"coverPath,omitempty" json:"coverPath,omitempty"`
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Tags        string `yaml:"tags,omitempty" json:"tags,omitempty"`
	// Browser Automation via CDP / Playwright (kind == "browser")
	BrowserAction string `yaml:"browserAction,omitempty" json:"browserAction,omitempty"` // "open" | "snapshot" | "click" | "fill" | "upload" | "extract" | "intercept_json"
	Selector      string `yaml:"selector,omitempty" json:"selector,omitempty"`
	Value         string `yaml:"value,omitempty" json:"value,omitempty"`
	WaitFor       string `yaml:"waitFor,omitempty" json:"waitFor,omitempty"`
	// Sub-Workflow Invocation (kind == "subworkflow")
	SubWorkflowID string `yaml:"subWorkflowId,omitempty" json:"subWorkflowId,omitempty"`
}

// Node represents a node on the Workflow canvas.
type Node struct {
	ID            string               `yaml:"id" json:"id"`
	Type          string               `yaml:"type" json:"type"` // trigger|agent|tool|cond|human|output
	Label         string               `yaml:"label" json:"label"`
	Icon          string               `yaml:"icon,omitempty" json:"icon,omitempty"`
	X             float32              `yaml:"x" json:"x"`
	Y             float32              `yaml:"y" json:"y"`
	Provider      string               `yaml:"provider,omitempty" json:"provider,omitempty"`
	Model         string               `yaml:"model,omitempty" json:"model,omitempty"`
	Effort        string               `yaml:"effort,omitempty" json:"effort,omitempty"`
	SubagentType  string               `yaml:"subagentType,omitempty" json:"subagentType,omitempty"`
	SystemPrompt  string               `yaml:"systemPrompt,omitempty" json:"systemPrompt,omitempty"`
	Prompt        string               `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	Tools         []string             `yaml:"tools,omitempty" json:"tools,omitempty"`
	Perm          string               `yaml:"permission,omitempty" json:"permission,omitempty"`
	Env           string               `yaml:"env,omitempty" json:"env,omitempty"`
	Expr          string               `yaml:"expr,omitempty" json:"expr,omitempty"`
	Detail        string               `yaml:"detail,omitempty" json:"detail,omitempty"`
	HumanKind     string               `yaml:"humanKind,omitempty" json:"humanKind,omitempty"` // "approve" | "user_input" | "cast_select" | "video_review" | "price_confirm" | "takeover"
	WaitForInput  bool                 `yaml:"waitForInput,omitempty" json:"waitForInput,omitempty"`
	Inputs        []InputBinding       `yaml:"inputs,omitempty" json:"inputs,omitempty"`
	InputSchema   []VarField           `yaml:"inputSchema,omitempty" json:"inputSchema,omitempty"`
	OutputSchema  []VarField           `yaml:"outputSchema,omitempty" json:"outputSchema,omitempty"`
	ModelOverride *CustomModelOverride `yaml:"modelOverride,omitempty" json:"modelOverride,omitempty"`
	MCPBindings   []MCPNodeBinding     `yaml:"mcpBindings,omitempty" json:"mcpBindings,omitempty"`
	Branches      []ConditionBranch    `yaml:"branches,omitempty" json:"branches,omitempty"`
	ToolCfg       *ToolConfig          `yaml:"toolCfg,omitempty" json:"toolCfg,omitempty"`
	ForEach       *ForEachConfig       `yaml:"forEach,omitempty" json:"forEach,omitempty"`
	ErrorPolicy   *ErrorPolicy         `yaml:"errorPolicy,omitempty" json:"errorPolicy,omitempty"`
	Status        string               `yaml:"-" json:"status,omitempty"` // ""|"running"|"done"|"wait"|"failed"|"skipped"|"cached"
	PinnedOutput  map[string]any       `yaml:"-" json:"-"`                // session-only runtime debug pin
}

// Edge connects two nodes; loop edges return to an upstream node for bounded retries / conditional loops.
type Edge struct {
	From          string      `yaml:"from" json:"from"`
	To            string      `yaml:"to" json:"to"`
	Label         string      `yaml:"label,omitempty" json:"label,omitempty"`
	Branch        string      `yaml:"branch,omitempty" json:"branch,omitempty"` // "if"|"elif_1"|"else"|"yes"|"no"|"error"|"fallback"|""
	Loop          bool        `yaml:"loop,omitempty" json:"loop,omitempty"`
	MaxIterations int         `yaml:"maxIterations,omitempty" json:"maxIterations,omitempty"`
	LoopCfg       *LoopConfig `yaml:"loopCfg,omitempty" json:"loopCfg,omitempty"`
}

// IsLoop reports whether this edge acts as a loop back-edge.
func (e Edge) IsLoop() bool {
	return e.Loop || (e.LoopCfg != nil && e.LoopCfg.Enabled)
}

// EffectiveLoopConfig returns the resolved LoopConfig for a loop edge, or nil for normal DAG edges.
func (e Edge) EffectiveLoopConfig() *LoopConfig {
	if e.LoopCfg != nil && e.LoopCfg.Enabled {
		cp := *e.LoopCfg
		if cp.Mode == "" {
			cp.Mode = "while"
		}
		if cp.MaxIterations <= 0 {
			if e.MaxIterations > 0 {
				cp.MaxIterations = e.MaxIterations
			} else {
				cp.MaxIterations = 3
			}
		}
		if cp.MaxIterations > 50 {
			cp.MaxIterations = 50
		}
		if cp.OnMaxReached == "" {
			cp.OnMaxReached = "continue"
		}
		return &cp
	}
	if !e.Loop {
		return nil
	}
	maxIter := e.MaxIterations
	if maxIter <= 0 {
		maxIter = 2
	}
	if maxIter > 50 {
		maxIter = 50
	}
	return &LoopConfig{
		Enabled:       true,
		Mode:          "while",
		MaxIterations: maxIter,
		OnMaxReached:  "fail",
	}
}

// Workflow is serializable to .omni/workflows/*.yaml and ~/.omni/workflows.json (§4.19).
type Workflow struct {
	ID        string   `yaml:"id" json:"id"`
	ProjectID string   `yaml:"projectId,omitempty" json:"projectId,omitempty"`
	Name      string   `yaml:"name" json:"name"`
	Desc      string   `yaml:"desc,omitempty" json:"desc,omitempty"`
	Category  string   `yaml:"category,omitempty" json:"category,omitempty"` // "aigc" | "dev" | "research"
	Template  string   `yaml:"template,omitempty" json:"template,omitempty"`
	Version   int      `yaml:"version" json:"version"`
	Published bool     `yaml:"published" json:"published"`
	LastRun   string   `yaml:"lastRun,omitempty" json:"lastRun,omitempty"`
	Defaults  Defaults `yaml:"defaults" json:"defaults"`
	Nodes     []Node   `yaml:"nodes" json:"nodes"`
	Edges     []Edge   `yaml:"edges" json:"edges"`
}

// Clone returns a deep copy of w (excluding session-only PinnedOutput so Undo snapshots stay lean).
func (w *Workflow) Clone() *Workflow {
	if w == nil {
		return nil
	}
	raw, err := json.Marshal(w)
	if err != nil {
		cp := *w
		return &cp
	}
	var out Workflow
	if err := json.Unmarshal(raw, &out); err != nil {
		cp := *w
		return &cp
	}
	return &out
}

// CloneForRun returns a deep copy of w that preserves session-only PinnedOutput maps for execution.
func (w *Workflow) CloneForRun() *Workflow {
	out := w.Clone()
	if out == nil {
		return nil
	}
	for i := range w.Nodes {
		if i < len(out.Nodes) && len(w.Nodes[i].PinnedOutput) > 0 {
			pinCopy := make(map[string]any, len(w.Nodes[i].PinnedOutput))
			for k, v := range w.Nodes[i].PinnedOutput {
				pinCopy[k] = v
			}
			out.Nodes[i].PinnedOutput = pinCopy
		}
	}
	return out
}

// VaultKeyForNode returns the canonical Vault key name for a workflow node's custom API key.
func VaultKeyForNode(wfID, nodeID string) string {
	return "wf.node." + strings.TrimSpace(wfID) + "." + strings.TrimSpace(nodeID) + ".apikey"
}

// IsScheduledOrWebhookTrigger reports whether a trigger node represents an automatic schedule or webhook
// rather than an interactive manual brief input.
func IsScheduledOrWebhookTrigger(n Node) bool {
	if n.Type != "trigger" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(n.Icon)) {
	case "calendar-clock", "webhook", "git-pull-request":
		return true
	}
	lowLbl := strings.ToLower(strings.TrimSpace(n.Label))
	for _, kw := range []string{"定时", "cron", "webhook", "scheduled", "pr 事件", "pr trigger"} {
		if strings.Contains(lowLbl, kw) {
			return true
		}
	}
	det := strings.TrimSpace(n.Detail)
	if strings.HasPrefix(strings.ToUpper(det), "POST ") || strings.HasPrefix(strings.ToUpper(det), "GET ") {
		return true
	}
	// 5-field cron expression heuristic (e.g. "0 */2 * * *", "*/30 * * * *")
	if fields := strings.Fields(det); len(fields) == 5 {
		cronChars := true
		for _, f := range fields {
			for _, r := range f {
				if !((r >= '0' && r <= '9') || r == '*' || r == '/' || r == '-' || r == ',') {
					cronChars = false
					break
				}
			}
			if !cronChars {
				break
			}
		}
		if cronChars {
			return true
		}
	}
	return false
}

// NodeNeedsStartInput reports whether a trigger node expects user input when launched manually
// without pre-supplied InitialInputs or PromptOverride.
func NodeNeedsStartInput(n Node) bool {
	if n.Type != "trigger" {
		return false
	}
	if n.WaitForInput {
		return true
	}
	if len(n.InputSchema) == 0 {
		return false
	}
	if IsScheduledOrWebhookTrigger(n) {
		for _, f := range n.InputSchema {
			if f.Required {
				return true
			}
		}
		return false
	}
	return true
}

// NormalizeWorkflow upgrades legacy v1 workflow structures in-place without breaking saved configs.
func NormalizeWorkflow(wf *Workflow) {
	if wf == nil {
		return
	}
	isDrama := wf.Template == "ai_short_drama" ||
		strings.Contains(strings.ToLower(wf.Name+" "+wf.Desc), "短剧") ||
		strings.Contains(strings.ToLower(wf.Name+" "+wf.Desc), "short drama")

	upgradedFirstTrigger := false
	for i := range wf.Nodes {
		n := &wf.Nodes[i]
		// 0. Upgrade legacy v1/v2 short-drama or explicit manual-input triggers so they pause for user story/duration input.
		if n.Type == "trigger" && !upgradedFirstTrigger {
			upgradedFirstTrigger = true
			if len(n.InputSchema) == 0 {
				if isDrama {
					n.WaitForInput = true
					n.InputSchema = []VarField{
						{
							Name:        "topic",
							Type:        "string",
							Required:    true,
							Default:     "悬疑反转：外卖员意外撞见总裁秘密",
							Description: "短剧核心题材、故事大纲或剧情设定",
						},
					}
				} else if !IsScheduledOrWebhookTrigger(*n) {
					lowLbl := strings.ToLower(n.Label)
					if strings.Contains(n.Label, "输入") || strings.Contains(lowLbl, "input") || strings.Contains(lowLbl, "brief") {
						n.WaitForInput = true
					}
				}
			}
			// Ensure saved AI short-drama workflows also expose duration budgeting & continuity parameters
			if isDrama {
				hasField := func(name string) bool {
					for _, f := range n.InputSchema {
						if strings.EqualFold(strings.TrimSpace(f.Name), name) {
							return true
						}
					}
					return false
				}
				extra := []VarField{
					{Name: "target_duration", Type: "string", Default: "150s", Description: "目标总时长（如 2m / 2.5m / 3m / 120s / 180s，系统自动按总时长拆段拼接）"},
					{Name: "clip_duration_range", Type: "string", Default: "5-10s", Description: "单段视频时长范围（严格约束在 1-15s 内，如 5-10s 或 6-12s）"},
					{Name: "continuity_mode", Type: "string", Default: "tail_chain", Description: "片段连贯模式：tail_chain（同场次尾帧链式接续，推荐）| flf2v | fast_parallel"},
				}
				for _, ef := range extra {
					if !hasField(ef.Name) {
						// Insert right after topic (index 1) so duration controls stay front-and-center
						if len(n.InputSchema) >= 1 {
							pos := 1
							for pos < len(n.InputSchema) && (n.InputSchema[pos].Name == "target_duration" || n.InputSchema[pos].Name == "clip_duration_range" || n.InputSchema[pos].Name == "continuity_mode") {
								pos++
							}
							n.InputSchema = append(n.InputSchema[:pos], append([]VarField{ef}, n.InputSchema[pos:]...)...)
						} else {
							n.InputSchema = append(n.InputSchema, ef)
						}
					}
				}
			}
		}
		// 1. Strip legacy per-node "Computer Use" tool pill (global Computer Use setting governs all nodes).
		if len(n.Tools) > 0 {
			kept := n.Tools[:0]
			for _, t := range n.Tools {
				if strings.EqualFold(strings.TrimSpace(t), "Computer Use") {
					continue
				}
				kept = append(kept, t)
			}
			n.Tools = kept
		}

		// 2. Legacy cond node with only Expr and no Branches -> synthesize yes/no branches.
		if n.Type == "cond" && len(n.Branches) == 0 {
			n.Branches = []ConditionBranch{
				{ID: "yes", Label: "是", Logic: "and", RawExpr: strings.TrimSpace(n.Expr)},
				{ID: "no", Label: "否", IsElse: true},
			}
		}

		// 3. Legacy tool node with only Detail and no ToolCfg -> conservative normalization.
		if n.Type == "tool" && n.ToolCfg == nil {
			det := strings.TrimSpace(n.Detail)
			low := strings.ToLower(det)
			if strings.HasPrefix(low, "@omni:drama-") ||
				(isDrama && (strings.Contains(low, "render_shots.py") || strings.Contains(low, "ep01_final_9x16.mp4"))) {
				n.ToolCfg = &ToolConfig{Kind: "drama", Command: det}
			} else {
				n.ToolCfg = &ToolConfig{Kind: "shell", Command: det}
			}
		} else if n.Type == "tool" && n.ToolCfg != nil {
			if n.ToolCfg.Kind == "" {
				n.ToolCfg.Kind = "shell"
			}
			if n.ToolCfg.Kind == "shell" && strings.TrimSpace(n.ToolCfg.Command) == "" && strings.TrimSpace(n.Detail) != "" {
				n.ToolCfg.Command = strings.TrimSpace(n.Detail)
			}
			if n.ToolCfg.Kind == "script" {
				if n.ToolCfg.ScriptLang == "" {
					n.ToolCfg.ScriptLang = "python"
				}
				if n.ToolCfg.ScriptSource == "" {
					if strings.TrimSpace(n.ToolCfg.ScriptPath) != "" && strings.TrimSpace(n.ToolCfg.ScriptCode) == "" {
						n.ToolCfg.ScriptSource = "file"
					} else {
						n.ToolCfg.ScriptSource = "inline"
					}
				}
			}
			if n.ToolCfg.Kind == "http" && n.ToolCfg.Method == "" {
				n.ToolCfg.Method = "GET"
			}
			if n.ToolCfg.Kind == "image_gen" {
				if n.ToolCfg.MediaProvider == "" {
					n.ToolCfg.MediaProvider = "auto"
				}
				if n.ToolCfg.Aspect == "" {
					n.ToolCfg.Aspect = "9:16"
				}
				if n.ToolCfg.Variants <= 0 {
					n.ToolCfg.Variants = 1
				}
			}
			if n.ToolCfg.Kind == "video_gen" {
				if n.ToolCfg.VideoMode == "" {
					n.ToolCfg.VideoMode = "i2v"
				}
				if n.ToolCfg.AsyncPollSec <= 0 {
					n.ToolCfg.AsyncPollSec = 5
				}
			}
			if n.ToolCfg.Kind == "video_edit" {
				if n.ToolCfg.EditEngine == "" {
					n.ToolCfg.EditEngine = "auto"
				}
				if n.ToolCfg.FPS <= 0 {
					n.ToolCfg.FPS = 24
				}
			}
			if n.ToolCfg.Kind == "platform_publish" && n.ToolCfg.PublishMode == "" {
				n.ToolCfg.PublishMode = "draft"
			}
		}
		if n.ForEach != nil && n.ForEach.Enabled {
			if n.ForEach.ItemVar == "" {
				n.ForEach.ItemVar = "item"
			}
			if n.ForEach.Concurrency <= 0 {
				n.ForEach.Concurrency = 2
			}
			if n.ForEach.Concurrency > 8 {
				n.ForEach.Concurrency = 8
			}
		}
	}

	// 4. Normalize loop edges while preserving legacy TestExecuteBoundedRetryLoop semantics.
	for i := range wf.Edges {
		e := &wf.Edges[i]
		if e.Loop && e.LoopCfg == nil {
			maxIter := e.MaxIterations
			if maxIter <= 0 {
				maxIter = 2
			}
			if maxIter > 50 {
				maxIter = 50
			}
			e.MaxIterations = maxIter
			e.LoopCfg = &LoopConfig{
				Enabled:       true,
				Mode:          "while",
				MaxIterations: maxIter,
				OnMaxReached:  "fail",
			}
		} else if e.LoopCfg != nil && e.LoopCfg.Enabled {
			e.Loop = true
			if e.LoopCfg.Mode == "" {
				e.LoopCfg.Mode = "while"
			}
			if e.LoopCfg.MaxIterations <= 0 {
				if e.MaxIterations > 0 {
					e.LoopCfg.MaxIterations = e.MaxIterations
				} else {
					e.LoopCfg.MaxIterations = 3
				}
			}
			if e.LoopCfg.MaxIterations > 50 {
				e.LoopCfg.MaxIterations = 50
			}
			if e.LoopCfg.OnMaxReached == "" {
				e.LoopCfg.OnMaxReached = "continue"
			}
			e.MaxIterations = e.LoopCfg.MaxIterations
		}
	}
}

// MarshalYAML serializes the workflow to .omni/workflows/<name>.yaml format.
func (w *Workflow) MarshalYAML() ([]byte, error) {
	return yaml.Marshal(w)
}

// ParseYAML parses a workflow YAML document and applies backward-compatible normalization.
func ParseYAML(data []byte) (*Workflow, error) {
	var w Workflow
	if err := yaml.Unmarshal(data, &w); err != nil {
		return nil, err
	}
	NormalizeWorkflow(&w)
	return &w, nil
}

// NodeRunSnapshot captures one execution iteration of a node for the Inspector 运行 I/O tab.
type NodeRunSnapshot struct {
	NodeID       string         `json:"nodeId"`
	Iter         int            `json:"iter"`
	StartedAt    time.Time      `json:"startedAt"`
	DurationSec  float64        `json:"durationSec"`
	Status       string         `json:"status"` // "done" | "warn" | "failed" | "skipped" | "pinned"
	Inputs       map[string]any `json:"inputs,omitempty"`
	Outputs      map[string]any `json:"outputs,omitempty"`
	RawText      string         `json:"rawText,omitempty"`
	TokensIn     int64          `json:"tokensIn,omitempty"`
	TokensOut    int64          `json:"tokensOut,omitempty"`
	Error        string         `json:"error,omitempty"`
	ArtifactPath string         `json:"artifactPath,omitempty"`
}

// NodeResult is returned by NodeRunner for each executed node.
type NodeResult struct {
	Output       string
	Outputs      map[string]any // structured fields merged into EvalScope.Nodes[n.ID]
	Branch       string         // matched branch ID for cond nodes ("if", "elif_1", "else", "yes", "no")
	CostUSD      float64
	Failed       bool // true when error was caught by ErrorPolicy (error_branch / default)
	Status       string
	RawText      string
	Inputs       map[string]any
	TokensIn     int64
	TokensOut    int64
	ArtifactPath string
}

// NodeRunner executes a single node during workflow run.
type NodeRunner func(ctx context.Context, n Node, iter int) (NodeResult, error)

// Event reports real-time node execution progress to the canvas and log drawer.
type Event struct {
	NodeID  string
	Status  string // "running" | "done" | "failed" | "skipped" | "loop" | "wait"
	Message string
	EdgeKey string // populated for "loop" events: "from->to"
}

// RunOptions configures v2/v3 workflow execution with EvalScope, initial inputs, snapshots,
// and persistent Checkpoint resume support.
type RunOptions struct {
	Scope          *EvalScope
	InitialInputs  map[string]any
	OnSnapshot     func(NodeRunSnapshot)
	Checkpoint     *Checkpoint // optional live checkpoint updated after every node completion
	CheckpointPath string      // optional disk path to atomically save Checkpoint after every node
	ResumeFrom     *Checkpoint // optional prior checkpoint to skip already-completed nodes
}

// Execute runs wf in topological order, preserving backward-compatible signature (§4.19).
func Execute(ctx context.Context, wf *Workflow, runner NodeRunner, onEvent func(Event)) error {
	return ExecuteWithOptions(ctx, wf, RunOptions{}, runner, onEvent)
}

// ExecuteWithOptions runs wf with typed EvalScope, multi-branch dead-path elimination,
// node-to-node conditional subgraph loops, and node-level ErrorPolicy.
func ExecuteWithOptions(ctx context.Context, wf *Workflow, opts RunOptions, runner NodeRunner, onEvent func(Event)) error {
	if wf == nil {
		return nil
	}
	work := wf.CloneForRun()
	NormalizeWorkflow(work)

	nodeMap := make(map[string]Node, len(work.Nodes))
	for _, n := range work.Nodes {
		nodeMap[n.ID] = n
	}

	// Build DAG excluding loop edges and detect accidental non-loop cycles.
	outEdges := make(map[string][]Edge, len(work.Nodes))
	inEdges := make(map[string][]Edge, len(work.Nodes))
	loopEdges := make(map[string][]Edge)
	inDeg := make(map[string]int, len(work.Nodes))
	for _, n := range work.Nodes {
		inDeg[n.ID] = 0
	}
	for _, e := range work.Edges {
		if _, ok := nodeMap[e.From]; !ok {
			continue
		}
		if _, ok := nodeMap[e.To]; !ok {
			continue
		}
		if e.IsLoop() {
			loopEdges[e.From] = append(loopEdges[e.From], e)
			continue
		}
		outEdges[e.From] = append(outEdges[e.From], e)
		inEdges[e.To] = append(inEdges[e.To], e)
		inDeg[e.To]++
	}

	// Cycle check via Kahn's algorithm on non-loop DAG edges.
	{
		deg := make(map[string]int, len(inDeg))
		var q []string
		for id, d := range inDeg {
			deg[id] = d
			if d == 0 {
				q = append(q, id)
			}
		}
		visited := 0
		for len(q) > 0 {
			cur := q[0]
			q = q[1:]
			visited++
			for _, e := range outEdges[cur] {
				deg[e.To]--
				if deg[e.To] == 0 {
					q = append(q, e.To)
				}
			}
		}
		if visited != len(work.Nodes) {
			return ErrCycleDetected
		}
	}

	scope := opts.Scope
	if scope == nil {
		scope = NewEvalScope()
	}
	if len(opts.InitialInputs) > 0 {
		scope.SetInitialInputs(opts.InitialInputs)
	} else if opts.ResumeFrom != nil && len(opts.ResumeFrom.InitialInputs) > 0 {
		scope.SetInitialInputs(opts.ResumeFrom.InitialInputs)
	}

	activeCheckpoint := opts.Checkpoint
	if activeCheckpoint == nil && opts.CheckpointPath != "" {
		activeCheckpoint = NewCheckpoint("", work.ID, opts.InitialInputs)
	}
	if activeCheckpoint != nil && opts.ResumeFrom != nil {
		for nid, fields := range opts.ResumeFrom.CompletedNodes {
			st := opts.ResumeFrom.NodeStatuses[nid]
			if st == "" {
				st = "done"
			}
			activeCheckpoint.RecordNode(nid, st, fields, opts.ResumeFrom.TotalCostUSD)
		}
	}

	// If resuming from a checkpoint with a recorded FailedNodeID, never reuse cache for FailedNodeID or its downstream nodes.
	invalidateResume := map[string]bool{}
	if opts.ResumeFrom != nil && opts.ResumeFrom.FailedNodeID != "" {
		q := []string{opts.ResumeFrom.FailedNodeID}
		invalidateResume[opts.ResumeFrom.FailedNodeID] = true
		for len(q) > 0 {
			cur := q[0]
			q = q[1:]
			for _, oe := range outEdges[cur] {
				if !invalidateResume[oe.To] {
					invalidateResume[oe.To] = true
					q = append(q, oe.To)
				}
			}
		}
	}

	conc := work.Defaults.Concurrency
	if conc <= 0 {
		conc = 2
	}
	sem := make(chan struct{}, conc)

	var (
		mu         sync.Mutex
		nextMu     sync.Mutex
		totalCost  float64
		loopCounts = make(map[string]int)
		nodeIters  = make(map[string]int)
		firstErr   error
	)

	emit := func(ev Event) {
		if onEvent != nil {
			onEvent(ev)
		}
	}
	emitSnap := func(snap NodeRunSnapshot) {
		if opts.OnSnapshot != nil {
			opts.OnSnapshot(snap)
		}
	}

	ready := make([]string, 0, len(work.Nodes))
	remIn := make(map[string]int, len(inDeg))
	activatedIn := make(map[string]int, len(inDeg))
	for _, n := range work.Nodes {
		remIn[n.ID] = inDeg[n.ID]
		if inDeg[n.ID] == 0 {
			ready = append(ready, n.ID)
		}
	}

	for len(ready) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := ready
		ready = nil

		var wg sync.WaitGroup
		var nextBatch []string
		queued := make(map[string]bool)

		enqueueLocked := func(id string) {
			if !queued[id] {
				queued[id] = true
				nextBatch = append(nextBatch, id)
			}
		}

		// resolveEdgeLocked propagates edge activation / dead-path skip to reconverging join nodes.
		var resolveEdgeLocked func(from, to string, active bool)
		resolveEdgeLocked = func(from, to string, active bool) {
			if remIn[to] <= 0 {
				return
			}
			remIn[to]--
			if active {
				activatedIn[to]++
				scope.RecordPredecessor(to, from)
			}
			if remIn[to] == 0 {
				if activatedIn[to] > 0 {
					enqueueLocked(to)
				} else {
					scope.SetNodeFields(to, map[string]any{
						"status": "skipped",
						"ok":     false,
						"output": "",
					})
					emit(Event{NodeID: to, Status: "skipped", Message: "分支未命中，已跳过"})
					emitSnap(NodeRunSnapshot{
						NodeID:    to,
						Iter:      0,
						StartedAt: time.Now(),
						Status:    "skipped",
					})
					for _, oe := range outEdges[to] {
						resolveEdgeLocked(to, oe.To, false)
					}
				}
			}
		}

		for _, id := range batch {
			mu.Lock()
			if firstErr != nil {
				mu.Unlock()
				break
			}
			if work.Defaults.CostCapUSD > 0 && totalCost >= work.Defaults.CostCapUSD {
				firstErr = ErrCostCap
				mu.Unlock()
				break
			}
			nodeIters[id]++
			iter := nodeIters[id]
			mu.Unlock()

			n := nodeMap[id]
			wg.Add(1)
			sem <- struct{}{}
			go func(node Node, attempt int) {
				defer func() {
					<-sem
					wg.Done()
				}()

				startedAt := time.Now()
				emit(Event{NodeID: node.ID, Status: "running", Message: fmt.Sprintf("开始执行 %s (第 %d 次)", node.Label, attempt)})

				var (
					res        NodeResult
					err        error
					usedPin    bool
					ep         = node.ErrorPolicy
					maxRetries = 0
				)
				if ep != nil && ep.RetryCount > 0 {
					maxRetries = ep.RetryCount
					if maxRetries > 5 {
						maxRetries = 5
					}
				}

				if len(node.PinnedOutput) > 0 {
					usedPin = true
					res.Outputs = make(map[string]any, len(node.PinnedOutput))
					for k, v := range node.PinnedOutput {
						res.Outputs[k] = v
					}
					if s, ok := res.Outputs["output"].(string); ok {
						res.Output = s
					} else {
						res.Output = formatValueString(res.Outputs)
					}
					if b, ok := res.Outputs["branch"].(string); ok {
						res.Branch = b
					}
					res.Status = "pinned"
				} else if attempt == 1 && opts.ResumeFrom != nil && !invalidateResume[node.ID] {
					if cached, ok := opts.ResumeFrom.CloneCompleted(node.ID); ok {
						res.Outputs = cached
						if s, ok := cached["output"].(string); ok {
							res.Output = s
						} else {
							res.Output = formatValueString(cached)
						}
						if b, ok := cached["branch"].(string); ok {
							res.Branch = b
						}
						res.Status = "cached"
					}
				}
				if !usedPin && res.Status != "cached" {
					for tryIdx := 0; tryIdx <= maxRetries; tryIdx++ {
						tryCtx := ctx
						var tryCancel context.CancelFunc
						if ep != nil && ep.TimeoutSec > 0 {
							tryCtx, tryCancel = context.WithTimeout(ctx, time.Duration(ep.TimeoutSec)*time.Second)
						}
						r, rerr := executeNodeOrForEach(tryCtx, node, attempt, scope, runner)
						if tryCancel != nil {
							tryCancel()
						}
						// Account cost even on failed retry attempts so CostCapUSD is strictly enforced.
						if r.CostUSD > 0 {
							mu.Lock()
							totalCost += r.CostUSD
							mu.Unlock()
							r.CostUSD = 0
						}
						res = r
						err = rerr
						if err == nil || ctx.Err() != nil {
							break
						}
						if tryIdx < maxRetries {
							delay := 500 * time.Millisecond
							if ep != nil && ep.RetryDelayMs > 0 {
								delay = time.Duration(ep.RetryDelayMs) * time.Millisecond
							}
							timer := time.NewTimer(delay)
							select {
							case <-ctx.Done():
								timer.Stop()
								err = ctx.Err()
								tryIdx = maxRetries
							case <-timer.C:
							}
						}
					}
				}

				durSec := time.Since(startedAt).Seconds()

				// Apply ErrorPolicy on error (default value or error_branch suppresses firstErr).
				handledErrorBranch := false
				if err != nil {
					if ep != nil && ep.OnError == "default" {
						res.Failed = true
						res.Output = ep.DefaultValue
						res.Status = "warn"
						if res.Outputs == nil {
							res.Outputs = map[string]any{}
						}
						res.Outputs["output"] = ep.DefaultValue
						res.Outputs["ok"] = false
						res.Outputs["error"] = err.Error()
						err = nil
					} else if ep != nil && ep.OnError == "error_branch" {
						res.Failed = true
						handledErrorBranch = true
						res.Output = err.Error()
						res.Status = "failed"
						if res.Outputs == nil {
							res.Outputs = map[string]any{}
						}
						res.Outputs["output"] = err.Error()
						res.Outputs["ok"] = false
						res.Outputs["error"] = err.Error()
						err = nil
					}
				}

				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					scope.SetNodeFields(node.ID, map[string]any{
						"output":      err.Error(),
						"ok":          false,
						"status":      "failed",
						"durationSec": durSec,
						"error":       err.Error(),
					})
					if activeCheckpoint != nil {
						mu.Lock()
						costSnap := totalCost
						mu.Unlock()
						activeCheckpoint.RecordNode(node.ID, "failed", map[string]any{"error": err.Error(), "ok": false}, costSnap)
						if opts.CheckpointPath != "" {
							_ = SaveCheckpoint(opts.CheckpointPath, activeCheckpoint)
						}
					}
					emit(Event{NodeID: node.ID, Status: "failed", Message: err.Error()})
					emitSnap(NodeRunSnapshot{
						NodeID:       node.ID,
						Iter:         attempt,
						StartedAt:    startedAt,
						DurationSec:  durSec,
						Status:       "failed",
						Inputs:       res.Inputs,
						Outputs:      res.Outputs,
						RawText:      res.RawText,
						TokensIn:     res.TokensIn,
						TokensOut:    res.TokensOut,
						Error:        err.Error(),
						ArtifactPath: res.ArtifactPath,
					})
					return
				}

				mu.Lock()
				if work.Defaults.CostCapUSD > 0 && totalCost > work.Defaults.CostCapUSD && firstErr == nil {
					firstErr = ErrCostCap
				}
				mu.Unlock()

				// Populate EvalScope with standardized + node-specific structured fields.
				nodeFields := map[string]any{
					"output":      res.Output,
					"ok":          !res.Failed,
					"status":      "done",
					"durationSec": durSec,
				}
				if res.Status != "" {
					nodeFields["status"] = res.Status
				}
				if usedPin {
					nodeFields["pinned"] = true
				}
				for k, v := range res.Outputs {
					nodeFields[k] = v
				}
				// Ensure Start/trigger nodes expose InitialInputs + schema defaults.
				if node.Type == "trigger" {
					for _, f := range node.InputSchema {
						if _, exists := nodeFields[f.Name]; !exists && f.Default != "" {
							nodeFields[f.Name] = coerceVarDefault(f.Type, f.Default)
						}
					}
					for k, v := range opts.InitialInputs {
						nodeFields[k] = v
					}
					if _, exists := nodeFields["brief"]; !exists {
						nodeFields["brief"] = res.Output
					}
				}
				scope.SetNodeFields(node.ID, nodeFields)

				// Evaluate multi-branch conditions when runner did not explicitly decide Branch.
				if node.Type == "cond" && res.Branch == "" {
					res.Branch = EvalConditionBranches(node.Branches, scope, node.ID)
				}
				if res.Branch != "" {
					nodeFields["branch"] = res.Branch
					scope.SetNodeField(node.ID, "branch", res.Branch)
				}

				snapStatus := "done"
				if res.Status != "" {
					snapStatus = res.Status
				} else if handledErrorBranch {
					snapStatus = "failed"
				}
				evStatus := "done"
				if handledErrorBranch {
					evStatus = "failed"
				}
				if activeCheckpoint != nil {
					mu.Lock()
					costSnap := totalCost
					mu.Unlock()
					activeCheckpoint.RecordNode(node.ID, snapStatus, nodeFields, costSnap)
					if opts.CheckpointPath != "" {
						_ = SaveCheckpoint(opts.CheckpointPath, activeCheckpoint)
					}
				}
				emit(Event{NodeID: node.ID, Status: evStatus, Message: res.Output})
				emitSnap(NodeRunSnapshot{
					NodeID:       node.ID,
					Iter:         attempt,
					StartedAt:    startedAt,
					DurationSec:  durSec,
					Status:       snapStatus,
					Inputs:       res.Inputs,
					Outputs:      nodeFields,
					RawText:      res.RawText,
					TokensIn:     res.TokensIn,
					TokensOut:    res.TokensOut,
					ArtifactPath: res.ArtifactPath,
				})

				// Evaluate loop back-edges (at most one loop edge fires per node completion).
				maxReachedFallback := false
				maxReachedContinue := false
				if !handledErrorBranch && len(loopEdges[node.ID]) > 0 {
					for _, le := range loopEdges[node.ID] {
						if node.Type == "cond" && le.Branch != "" && le.Branch != res.Branch {
							continue
						}
						cfg := le.EffectiveLoopConfig()
						if cfg == nil {
							continue
						}
						edgeKey := le.From + "->" + le.To
						mu.Lock()
						curCount := loopCounts[edgeKey]
						mu.Unlock()

						var wantLoop bool
						switch cfg.Mode {
						case "count":
							wantLoop = curCount < cfg.MaxIterations-1
						default:
							if len(cfg.Conditions) == 0 && strings.TrimSpace(cfg.RawExpr) == "" {
								// Legacy cond -> Loop:true behavior: loop when branch matched.
								if node.Type == "cond" && le.Branch != "" && le.Branch == res.Branch {
									wantLoop = true
								} else {
									wantLoop = false
								}
							} else {
								condMet := EvalLoopConfig(cfg, scope, node.ID)
								if cfg.Mode == "until" {
									wantLoop = !condMet
								} else {
									wantLoop = condMet
								}
							}
						}

						if !wantLoop {
							continue
						}

						limit := cfg.MaxIterations
						if cfg.Mode == "count" {
							limit = max(0, cfg.MaxIterations-1)
						}

						mu.Lock()
						if loopCounts[edgeKey] < limit {
							loopCounts[edgeKey]++
							cnt := loopCounts[edgeKey]
							mu.Unlock()

							carry := EvalCarryFields(cfg.CarryFields, scope, node.ID)
							scope.SetLoop(cnt+1, cfg.MaxIterations, res.Output, carry)

							sub := computeLoopSubgraph(le.To, le.From, outEdges, inEdges)
							nextMu.Lock()
							for x := range sub {
								activatedIn[x] = 0
								if x == le.To {
									remIn[x] = 0
								} else {
									remIn[x] = internalInDegree(x, sub, inEdges)
								}
							}
							enqueueLocked(le.To)
							nextMu.Unlock()

							// Reset inner loop edge counters strictly contained inside sub.
							mu.Lock()
							for fromID, les := range loopEdges {
								if !sub[fromID] {
									continue
								}
								for _, inner := range les {
									innerKey := inner.From + "->" + inner.To
									if innerKey != edgeKey && sub[inner.To] {
										loopCounts[innerKey] = 0
									}
								}
							}
							mu.Unlock()

							loopMsg := fmt.Sprintf("重试 %d/%d", cnt, cfg.MaxIterations)
							if cfg.Mode == "count" {
								loopMsg = fmt.Sprintf("第 %d/%d 轮", cnt+1, cfg.MaxIterations)
							}
							emit(Event{NodeID: node.ID, Status: "loop", EdgeKey: edgeKey, Message: loopMsg})
							return
						}
						mu.Unlock()

						// Max iterations reached while wantLoop is still true.
						switch cfg.OnMaxReached {
						case "fail":
							mu.Lock()
							if firstErr == nil {
								firstErr = ErrMaxIterations
							}
							mu.Unlock()
							emit(Event{NodeID: node.ID, Status: "failed", EdgeKey: edgeKey, Message: fmt.Sprintf("重试循环超过上限 (%d)", cfg.MaxIterations)})
							return
						case "fallback":
							maxReachedFallback = true
						default:
							maxReachedContinue = true
						}
						break
					}
				}

				// Advance non-loop DAG outgoing edges with dead-path elimination.
				outs := outEdges[node.ID]
				if len(outs) == 0 {
					return
				}

				hasFallbackOut := false
				hasMatchingCondOut := false
				for _, e := range outs {
					if e.Branch == "fallback" {
						hasFallbackOut = true
					}
					if node.Type == "cond" && (e.Branch == "" || e.Branch == res.Branch) {
						hasMatchingCondOut = true
					}
				}

				nextMu.Lock()
				for _, e := range outs {
					active := false
					switch {
					case handledErrorBranch:
						active = e.Branch == "error"
					case maxReachedFallback:
						if hasFallbackOut {
							active = e.Branch == "fallback"
						} else if node.Type == "cond" {
							active = e.Branch != "error" && e.Branch != "fallback" && (!hasMatchingCondOut || e.Branch == "" || e.Branch == res.Branch)
						} else {
							active = e.Branch == ""
						}
					case maxReachedContinue && node.Type == "cond" && !hasMatchingCondOut:
						// When cond's failing branch was the loop edge and max iterations hit "continue",
						// proceed along non-error/non-fallback forward exit edges instead of dead-ending.
						active = e.Branch != "error" && e.Branch != "fallback"
					case node.Type == "cond":
						active = e.Branch != "error" && e.Branch != "fallback" && (e.Branch == "" || e.Branch == res.Branch)
					default:
						active = e.Branch == ""
					}
					resolveEdgeLocked(node.ID, e.To, active)
				}
				nextMu.Unlock()
			}(n, iter)
		}

		wg.Wait()
		if firstErr != nil {
			return firstErr
		}
		ready = nextBatch
	}
	return firstErr
}

// computeLoopSubgraph returns S = ReachableForward(targetA, outEdges) ∩ ReachableBackward(sourceB, inEdges).
// For self-loops (A == B), S = {A}.
func computeLoopSubgraph(targetA, sourceB string, outEdges, inEdges map[string][]Edge) map[string]bool {
	if targetA == sourceB {
		return map[string]bool{targetA: true}
	}
	fwd := map[string]bool{targetA: true}
	q := []string{targetA}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		for _, e := range outEdges[cur] {
			if !fwd[e.To] {
				fwd[e.To] = true
				q = append(q, e.To)
			}
		}
	}
	bwd := map[string]bool{sourceB: true}
	q = []string{sourceB}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		for _, e := range inEdges[cur] {
			if !bwd[e.From] {
				bwd[e.From] = true
				q = append(q, e.From)
			}
		}
	}
	sub := map[string]bool{}
	for id := range fwd {
		if bwd[id] {
			sub[id] = true
		}
	}
	// Guarantee endpoints are present even if disconnected.
	sub[targetA] = true
	sub[sourceB] = true
	return sub
}

func internalInDegree(nodeID string, sub map[string]bool, inEdges map[string][]Edge) int {
	deg := 0
	for _, e := range inEdges[nodeID] {
		if sub[e.From] {
			deg++
		}
	}
	return deg
}

func resolveForEachItems(raw any) ([]any, bool) {
	if raw == nil {
		return nil, false
	}
	switch v := raw.(type) {
	case []any:
		return v, true
	case []map[string]any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = v[i]
		}
		return out, true
	case []string:
		out := make([]any, len(v))
		for i := range v {
			out[i] = v[i]
		}
		return out, true
	case string:
		trimmed := strings.TrimSpace(v)
		if strings.HasPrefix(trimmed, "[") {
			var arr []any
			if err := json.Unmarshal([]byte(trimmed), &arr); err == nil {
				return arr, true
			}
		}
	}
	return nil, false
}

// executeNodeOrForEach runs a node once normally, or fans out over an upstream slice when ForEach.Enabled is true.
func executeNodeOrForEach(ctx context.Context, node Node, attempt int, scope *EvalScope, runner NodeRunner) (NodeResult, error) {
	if node.ForEach == nil || !node.ForEach.Enabled || strings.TrimSpace(node.ForEach.ItemsExpr) == "" {
		return runner(ctx, node, attempt)
	}
	val, ok := scope.ResolvePath(node.ForEach.ItemsExpr, node.ID)
	items, isSlice := resolveForEachItems(val)
	if !ok || !isSlice || len(items) == 0 {
		// Fallback to single invocation when upstream array is absent (e.g., dry-run / mock test)
		return runner(ctx, node, attempt)
	}

	varName := strings.TrimSpace(node.ForEach.ItemVar)
	if varName == "" {
		varName = "item"
	}
	filterExpr := strings.TrimSpace(node.ForEach.FilterExpr)

	type indexedItem struct {
		idx int
		val any
	}
	var selected []indexedItem
	for i, it := range items {
		if filterExpr != "" {
			itemScope := scope.WithLocals(map[string]any{
				varName:      it,
				"item":       it,
				"item_index": i,
				"item_total": len(items),
			})
			if !EvalRawExpr(filterExpr, itemScope, node.ID) {
				continue
			}
		}
		selected = append(selected, indexedItem{idx: i, val: it})
	}
	if len(selected) == 0 {
		return NodeResult{
			Output: fmt.Sprintf("批量节点「%s」过滤后无待处理项（共 %d 项）", node.Label, len(items)),
			Outputs: map[string]any{
				"items":         []any{},
				"count":         0,
				"totalItems":    len(items),
				"filteredCount": 0,
				"ok":            true,
			},
		}, nil
	}

	conc := node.ForEach.Concurrency
	if conc <= 0 {
		conc = 2
	}
	if conc > 8 {
		conc = 8
	}
	sem := make(chan struct{}, conc)

	type itemOutcome struct {
		res NodeResult
		err error
	}
	outcomes := make([]itemOutcome, len(selected))
	var wg sync.WaitGroup
	for pos, sel := range selected {
		wg.Add(1)
		sem <- struct{}{}
		go func(p int, it indexedItem) {
			defer func() {
				<-sem
				wg.Done()
			}()
			itemCtx := WithForEachItem(ctx, ForEachItem{
				VarName: varName,
				Index:   it.idx,
				Total:   len(items),
				Value:   it.val,
			})
			r, rerr := runner(itemCtx, node, attempt)
			outcomes[p] = itemOutcome{res: r, err: rerr}
		}(pos, sel)
	}
	wg.Wait()

	aggItems := make([]any, 0, len(outcomes))
	var (
		totalCost float64
		inTok     int64
		outTok    int64
		firstErr  error
		summaries []string
	)
	for pos, oc := range outcomes {
		totalCost += oc.res.CostUSD
		inTok += oc.res.TokensIn
		outTok += oc.res.TokensOut
		if oc.err != nil && firstErr == nil {
			firstErr = oc.err
		}
		entry := map[string]any{
			"index":  selected[pos].idx,
			"output": oc.res.Output,
			"ok":     oc.err == nil && !oc.res.Failed,
		}
		for k, v := range oc.res.Outputs {
			entry[k] = v
		}
		if oc.err != nil {
			entry["error"] = oc.err.Error()
		}
		aggItems = append(aggItems, entry)
		if oc.res.Output != "" {
			summaries = append(summaries, fmt.Sprintf("[%d] %s", selected[pos].idx+1, oc.res.Output))
		}
	}
	outSummary := fmt.Sprintf("批量完成 %d/%d 项", len(selected), len(items))
	if len(summaries) > 0 && len(summaries) <= 4 {
		outSummary += "：" + strings.Join(summaries, " | ")
	}
	agg := NodeResult{
		Output:    outSummary,
		CostUSD:   totalCost,
		TokensIn:  inTok,
		TokensOut: outTok,
		Outputs: map[string]any{
			"items":         aggItems,
			"count":         len(aggItems),
			"totalItems":    len(items),
			"filteredCount": len(selected),
			"ok":            firstErr == nil,
		},
	}
	if firstErr != nil {
		return agg, firstErr
	}
	return agg, nil
}
