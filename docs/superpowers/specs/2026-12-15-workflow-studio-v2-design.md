# Omni Workflow Studio v2 Design Specification

**Date:** 2026-12-15  
**Status:** Ready for User Review  
**Scope:** Coze / Dify / n8n-inspired workflow configuration, typed variable contracts, per-node MCP client & custom model overrides, multi-branch conditional routing, node-to-node loop conditions, specialized tool forms, and single-node debugging.

---

## 1. Goals & Non-Goals

### Goals
1. **Typed Variable & Data Contract (Coze / Dify model)**
   - Define typed workflow input schemas on `Start` (`trigger`) nodes (`string`, `number`, `boolean`, `object`, `array`, `file`) with required flags and defaults.
   - Bind node inputs explicitly from upstream node fields (`ref`) or fixed values (`literal`) via an interactive grouped variable picker, backed by a real template & JSON-path evaluator (`{{nodeId.field}}`, `{{nodeId.json.path}}`, `{{prev.field}}`, `{{loop.index}}`, `{{loop.prev_output}}`).
   - Support structured JSON `OutputSchema` on Agent/LLM nodes and explicit output field mapping on `End` (`output`) nodes.
2. **Per-Branch / Per-Node Capability Configuration**
   - **Per-Node MCP Binding & Real MCP Client**: Add a real MCP JSON-RPC client (`internal/mcp/client.go`, supporting stdio and HTTP/SSE `initialize`, `tools/list`, `tools/call`). Any Agent/LLM node can attach one or more configured global MCP servers (`s.MCPServers`) with all-tools or explicit tool allowlists; add a dedicated direct **MCP Tool** node kind (`ToolCfg.Kind == "mcp"`).
   - **Per-Node Custom Model & Provider**: Any Agent/LLM node can independently pick any configured CLI/API provider, pick from synced models OR enter an arbitrary custom model ID, optionally override `BaseURL` / `Protocol` / Vault-stored `APIKeyRef`, and set `Effort`, `Temperature`, and `MaxTokens`.
   - **Global Computer Use Inheritance**: Do **not** add per-node Computer Use switches, `"Computer Use"` tool pills, or `ComputerUseConfig`. Agent nodes directly inherit Omni's global Computer Use setting (`s.IsComputerUseActiveForTurn()`).
3. **Multi-Branch Conditional Router (`IF / ELIF / ELSE`)**
   - Upgrade `cond` nodes from single-expression `yes/no` branching to ordered visual rule groups (`AND` / `OR` over canonical operators: `eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `contains`, `not_contains`, `is_empty`, `not_empty`, `matches`).
   - Render one aligned output port per branch on the right edge of condition nodes, with proper dead-path elimination at reconverging join nodes.
4. **Node-to-Node Conditional Loops (`Edge.LoopCfg`)**
   - Allow any backward edge (`downstream -> upstream`, or self-loop when explicitly marked loop) to define structured loop conditions (`while`, `until`, `count`) using the visual rule builder or raw expression.
   - Support `MaxIterations` safety cap, `OnMaxReached` policy (`continue`, `fail`, `fallback`), and `CarryFields` to pass feedback from iteration `k` into iteration `k+1`.
   - Automatically identify and reset only the internal in-degree of the loop subgraph `S` between loop target `A` and loop source `B`, reset nested inner loop counters, and retain per-iteration I/O history (`iter #1 / #2 / ...`).
5. **Specialized Tool Forms, Custom Script Execution, Single-Node Testing & Error Handling**
   - Provide dedicated Inspector forms for **Custom Script** (inline Python / JavaScript / Shell / PowerShell or workspace script file with structured JSON I/O), **HTTP Request**, **SQL Query** (backed by `s.DBSources` via a pure thread-safe query runner), **Shell Command** (capturing separate `stdout`, `stderr`, and numeric `exitCode`), and **MCP Tool** nodes.
   - Provide a dynamic **Test Run Input Form** modal generated from `Start.InputSchema` (remembering last test values).
   - Support **Run Single Node (`▶ 仅试运行此节点`)**, session-only **Pin Output (`📌 Pin`)**, and an Inspector **`配置` / `运行 I/O`** dual-tab view.
   - Support node-level `ErrorPolicy` (timeout seconds, retry count, failure mode: `fail` / `default` / `error_branch` with dedicated Error port) and pre-run static DAG validation badges.
6. **Conversational Workflow Building, Editing & Execution (对话式工作流构建与运行)**
   - **AI Workflow Copilot (`✨ 对话构建`)**: Describe a workflow in natural language from the Workflow Hub ("用一句话生成工作流") or iterate on an open canvas via multi-turn chat ("给分支 A 接入 GitHub MCP、换成 deepseek-r1 模型、再加一个 Python 清洗脚本和 <85 分循环返修").
   - **Structured Patch & Undo Safety**: Copilot generates typed `WorkflowPatch` / full `Workflow` JSON grounded in live workspace metadata (available `s.MCPServers`, `s.Providers`, `s.DBSources`, current graph & `ValidationIssues`), auto-validates & auto-layouts new nodes, shows a change-summary card (`+N 节点 · +N 连线 · 绑定 MCP`), and pushes every edit onto a per-workflow Undo/Redo stack (`⌘Z` / 1-click `↶ 撤销`).
   - **Conversational Auto-Fix & Chat-to-Workflow**: One-click `✨ AI 修复报错` feeds failed `NodeRunSnapshot` errors directly into Copilot; main Thread Agents can also generate/open workflows or invoke published workflows by `Start.InputSchema` directly in chat (asking follow-up questions if required inputs are missing).
7. **100% Backward Compatibility**
   - Existing saved workflows in `~/.omni/workflows.json` (loaded via `LoadWorkflows()`) and imported/parsed YAML documents (via `workflow.ParseYAML()`) — including `AI 短剧全流程制作`, `PR 自动审查与测试修复`, and `线上故障自动排查与定位` — run through `NormalizeWorkflow` and execute cleanly without manual migration. (Disk auto-discovery of `.omni/workflows/*.yaml` remains out of scope unless explicitly imported.)

### Non-Goals (Deferred to Future Phases)
- ComfyUI-style inline form editing inside canvas node cards (keep Dify/n8n compact cards + right Inspector drawer).
- Per-node Computer Use overrides (explicitly excluded; always follow global setting).
- Cloud multi-tenant deployment or external webhook public tunneling.
- Full sub-workflow nesting and array `For-Each` container sub-canvas (can be built in Phase 2 on top of the same variable & subgraph engine).

---

## 2. Data Model (`internal/workflow/workflow.go`)

All new fields use `omitempty` (or `-` for runtime-only state) so existing YAML/JSON files deserialize cleanly.

```go
// VarField declares one typed variable in a Start schema, LLM structured output, or End output.
type VarField struct {
	Name        string `yaml:"name" json:"name"`
	Type        string `yaml:"type" json:"type"` // string|number|boolean|object|array|file
	Required    bool   `yaml:"required,omitempty" json:"required,omitempty"`
	Default     string `yaml:"default,omitempty" json:"default,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// InputBinding binds a named input to either an upstream variable path or a literal value.
type InputBinding struct {
	Name    string `yaml:"name" json:"name"`
	Mode    string `yaml:"mode" json:"mode"` // "ref" | "literal"
	Ref     string `yaml:"ref,omitempty" json:"ref,omitempty"`         // e.g. "n1.topic", "n4.json.score", "prev.output", "loop.index"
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
// Canonical stored Op values: eq|neq|gt|gte|lt|lte|contains|not_contains|is_empty|not_empty|matches
// (UI renders human-friendly symbols like ==, !=, >, >=, <, <=, 包含, 为空, 正则匹配).
type ConditionRule struct {
	LeftVar   string `yaml:"leftVar" json:"leftVar"`                       // e.g. "n8.score" or "n6.exitCode"
	Op        string `yaml:"op" json:"op"`                                 // eq|neq|gt|gte|lt|lte|contains|not_contains|is_empty|not_empty|matches
	RightMode string `yaml:"rightMode,omitempty" json:"rightMode,omitempty"` // "literal" | "ref"
	RightVal  string `yaml:"rightVal,omitempty" json:"rightVal,omitempty"`
}

// ConditionBranch defines one ordered IF/ELIF/ELSE output branch on a cond/switch node.
type ConditionBranch struct {
	ID         string          `yaml:"id" json:"id"`                           // e.g. "if", "elif_1", "else" (legacy: "yes", "no")
	Label      string          `yaml:"label" json:"label"`                     // e.g. "通过", "返修", "默认"
	IsElse     bool            `yaml:"isElse,omitempty" json:"isElse,omitempty"`
	Logic      string          `yaml:"logic,omitempty" json:"logic,omitempty"` // "and" | "or"
	Conditions []ConditionRule `yaml:"conditions,omitempty" json:"conditions,omitempty"`
	RawExpr    string          `yaml:"rawExpr,omitempty" json:"rawExpr,omitempty"`
}

// LoopConfig defines structured loop continuation rules on a backward Edge.
// MaxIterations counts maximum back-edge traversals (retries) for "while"/"until"
// (matching legacy MaxIterations=2 -> up to 2 retries / 3 total runs), and for "count"
// counts total executions (max traversals = MaxIterations - 1).
type LoopConfig struct {
	Enabled       bool            `yaml:"enabled" json:"enabled"`
	Mode          string          `yaml:"mode" json:"mode"`                               // "while" | "until" | "count"
	Logic         string          `yaml:"logic,omitempty" json:"logic,omitempty"`         // "and" | "or"
	Conditions    []ConditionRule `yaml:"conditions,omitempty" json:"conditions,omitempty"`
	RawExpr       string          `yaml:"rawExpr,omitempty" json:"rawExpr,omitempty"`
	MaxIterations int             `yaml:"maxIterations" json:"maxIterations"`             // clamped 1..50 (default 2 for legacy, 3 for new)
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

// ToolConfig holds structured fields for specialized tool nodes.
type ToolConfig struct {
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"` // "shell" | "script" | "http" | "sql" | "mcp" | "drama"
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
	Interpreter  string            `yaml:"interpreter,omitempty" json:"interpreter,omitempty"` // optional custom interpreter binary path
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
}
```

### Extended `Node` & `Edge` Fields
- `Node` adds:
  - `Inputs []InputBinding`
  - `InputSchema []VarField` (for `trigger` / Start node)
  - `OutputSchema []VarField` (for `agent` structured JSON output & `output` / End mapping)
  - `SystemPrompt string` (for `agent`, complementing `Prompt` as User Prompt)
  - `ModelOverride *CustomModelOverride`
  - `MCPBindings []MCPNodeBinding`
  - `Branches []ConditionBranch` (for `cond` / Switch node)
  - `ToolCfg *ToolConfig` (for specialized `tool` nodes)
  - `ErrorPolicy *ErrorPolicy`
  - `PinnedOutput map[string]any` (`yaml:"-" json:"-"`, session-only runtime debug pin)
- `Edge` adds:
  - `LoopCfg *LoopConfig` (synced with legacy `Loop bool` & `MaxIterations int`).

### Legacy Compatibility Normalization (`NormalizeWorkflow`)
Invoked in both `LoadWorkflows()` and `ParseYAML()`:
1. **Legacy `cond` nodes**: If `n.Type == "cond"` and `len(n.Branches) == 0`, synthesize 2 branches (`{ID: "yes", Label: "是", RawExpr: n.Expr}` and `{ID: "no", Label: "否", IsElse: true}`) so legacy templates (`PR Review`, `AI 短剧`) keep exact `yes`/`no` branch IDs.
2. **Legacy `Edge.Loop`**: If `e.Loop && e.LoopCfg == nil`, synthesize `LoopCfg = &LoopConfig{Enabled: true, Mode: "while", MaxIterations: max(1, e.MaxIterations), OnMaxReached: "fail"}`. Note `OnMaxReached: "fail"` preserves existing `TestExecuteBoundedRetryLoop` (`ErrMaxIterations`) behavior! Newly created loop edges from UI default to `MaxIterations: 3, OnMaxReached: "continue"`.
3. **Legacy `tool` nodes (conservative, zero false positives)**: If `n.Type == "tool"` and `n.ToolCfg == nil`:
   - If `strings.HasPrefix(n.Detail, "@omni:drama-")` OR legacy short-drama commands (`render_shots.py` / `ep01_final_9x16.mp4` inside short-drama workflows), set `Kind: "drama"`.
   - Otherwise keep `Kind: "shell"` with `Command: n.Detail` (never heuristically guess `"http"` or `"sql"` from substrings like `"curl"` or `"SELECT"`, which would break `incident_triage` and shell commands lacking a `DBSourceID` or parsed URL). Users explicitly pick `HTTP / SQL / MCP` from the palette or Inspector kind selector.
4. **Global Computer Use cleanup**: Strip legacy `"Computer Use"` entries from `n.Tools` on normalization (and remove `"Computer Use"` from the Inspector Allowed Tools pill list and `desktop_automation` template's `Tools` slice); global `s.IsComputerUseActiveForTurn()` governs all Agent nodes uniformly.
5. **No render-time model clobbering**: Remove the per-frame mutation in `internal/view/workflow/workflow.go:38-50` that overwrites empty `node.Provider`/`node.Model` with `s.ActiveProv`/`s.ActiveModel`. Empty `Provider`/`Model` cleanly displays `"默认模型 (<wf.Defaults.Model>)"` and inherits at runtime.

---

## 3. Variable & Expression Engine (`internal/workflow/expr.go`)

A dedicated pure-Go module with thorough unit tests:

1. **Runtime Execution Scope (`EvalScope`)**:
   - Thread-safe (`sync.RWMutex`) map storing:
     - `Nodes[nodeID] map[string]any`:
       - Always populated: `output` (string), `ok` (bool), `status` (string), `durationSec` (float64)
       - `trigger`: every `InputSchema` variable directly at `n1.<varName>` (plus `n1.brief`)
       - `agent`: parsed JSON object fields at `nX.<field>` and `nX.json.<nested.path>` when valid JSON is extracted (fenced or raw)
       - `tool/shell`: `exitCode` (int), `stdout` (string), `stderr` (string)
       - `tool/script`: parsed JSON output fields directly at `nX.<field>` & `nX.json.<nested.path>`, plus `exitCode` (int), `stdout` (string), `stderr` (string)
       - `tool/drama` (and headless stub tools): `exitCode` (int: `0` on ok, `1` on error) so legacy expressions like `{{n6.exitCode}} == 0` evaluate accurately!
       - `tool/http`: `statusCode` (int), `body` (string), `json` (any), `headers` (map[string]string)
       - `tool/sql`: `rows` ([]map[string]any), `rowCount` (int), `columns` ([]string)
       - `tool/mcp`: `result` (any), `text` (string), `isError` (bool)
     - `prev`: alias resolved per target node to its most recently executed direct upstream predecessor (`{{prev.ok}}`, `{{prev.exitCode}}`, `{{prev.output}}`, preserving existing UI quick-pills!).
     - `loop`: active loop context (`loop.index` 1-based, `loop.max`, `loop.prev_output`, `loop.carry.<field>`).
2. **Template Interpolation (`RenderTemplate(tpl string, scope *EvalScope, curNodeID string) string`)**:
   - Replaces every `{{path}}` token (dot + array index traversal, e.g. `{{n4.shots.0.title}}`, `{{prev.output}}`, `{{loop.index}}`) with resolved values (JSON-encoding maps/slices; leaving unknown tokens untouched or empty per strict mode).
3. **Rule & Expression Evaluator (`EvalConditionRules`, `EvalRawExpr`)**:
   - `EvalConditionRules(logic, rules, scope, curNodeID)`: supports numeric coercion, boolean comparison, case-insensitive `contains`/`not_contains`, `is_empty`/`not_empty`, and `regexp` `matches`.
   - `EvalRawExpr(expr, scope, curNodeID)`: recursive-descent parser for `&&`, `||`, `!`, parentheses, `==`, `!=`, `<`, `<=`, `>`, `>=`, string/number/bool literals, and `{{path}}` references (supporting legacy `{{n5.ok}} && {{n6.exitCode}} == 0 && {{n7.ok}}` and `{{prev.risk}} == 'low'`).

---

## 4. Upgraded DAG & Conditional Loop Engine (`internal/workflow/workflow.go`)

### Backward-Compatible Engine API
Keep `Execute(ctx, wf, runner, onEvent)` signature intact for existing callers/tests, and add:
```go
type NodeResult struct {
	Output  string
	Outputs map[string]any // structured fields merged into EvalScope.Nodes[n.ID]
	Branch  string         // matched branch ID for cond nodes ("if", "elif_1", "else", "yes", "no")
	CostUSD float64
	Failed  bool           // true when handled by ErrorPolicy (error_branch / default)
}

type RunOptions struct {
	Scope         *EvalScope
	InitialInputs map[string]any
	OnSnapshot    func(NodeRunSnapshot)
}

func ExecuteWithOptions(ctx context.Context, wf *Workflow, opts RunOptions, runner NodeRunner, onEvent func(Event)) error
```

### Key Execution Semantics
1. **Non-`cond` Edge Filtering**:
   - On normal success of a non-`cond` node, activate **only** non-loop outgoing edges with `e.Branch == ""` (never `"error"` or `"fallback"`).
   - On handled error with `ErrorPolicy.OnError == "error_branch"`, activate **only** non-loop outgoing edges with `e.Branch == "error"` and mark normal edges skipped.
2. **Multi-Branch Routing & Dead-Path Elimination at Merge Nodes**:
   - A `cond` node evaluates `Branches` in order (or uses `runner`-supplied `res.Branch` if already set by a custom test runner), activating outgoing edges matching `e.Branch == "" || e.Branch == res.Branch` and marking all non-matching outgoing edges as **skipped**.
   - Every node tracks `remIn[id]` (unresolved incoming DAG edges) and `activatedIn[id]` (incoming edges whose upstream actually executed rather than skipped).
   - When an edge `u -> v` is resolved:
     - Always decrement `remIn[v]`.
     - If `u -> v` was active, increment `activatedIn[v]`.
     - When `remIn[v] == 0`: if `activatedIn[v] > 0`, queue `v` for execution; else mark `v` as skipped and propagate skip along all outgoing non-loop edges of `v`.
   - This guarantees reconverging diamond/merge nodes (e.g., `Switch -> {Branch A, Branch B} -> QA`) **never deadlock** when only one branch runs!
3. **Node-to-Node Conditional Loop Subgraph Execution**:
   - Let a loop edge `le` go from `B` (`le.From`) back to `A` (`le.To`) with `cfg := le.EffectiveLoopConfig()`.
   - When `B` finishes:
     - If `B.Type == "cond"` and `le.Branch != ""` and `le.Branch != res.Branch`: do not evaluate `le` (branch wasn't taken).
     - Otherwise decide `wantLoop`:
       - If `cfg.Mode == "count"`: `wantLoop = (traversals < cfg.MaxIterations - 1)` (total runs = `MaxIterations`).
       - If `len(cfg.Conditions) == 0 && strings.TrimSpace(cfg.RawExpr) == ""`:
         - If gated by `B.Type == "cond"` + matching `le.Branch`: `wantLoop = true` (preserves legacy `cond -> Loop: true` loops!).
         - Else `wantLoop = false` (guard against unconfigured infinite loops).
       - Else evaluate `condMet := evalLoopCondition(cfg, scope, B.ID)`:
         - `while`: `wantLoop = condMet`
         - `until`: `wantLoop = !condMet`
     - If `wantLoop`:
       - Check traversal limit: `limit := cfg.MaxIterations` (for `count`, `limit = max(0, cfg.MaxIterations-1)`).
       - If `loopCounts[edgeKey] < limit`:
         - Increment `loopCounts[edgeKey]` and set `scope.SetLoop(loopCounts[edgeKey]+1, cfg.MaxIterations, res.Output, evalCarryFields(cfg.CarryFields, scope, B.ID))`.
         - Compute the **loop subgraph `S`**: nodes reachable forward from `A` AND backward from `B` along non-loop DAG edges (handles `A == B` self-loops cleanly as `S = {A}`).
         - For every `X ∈ S`:
           - Reset `activatedIn[X] = 0`.
           - If `X == A`: set `remIn[A] = 0` and enqueue `A`.
           - If `X != A`: set `remIn[X]` to `inDegInternal(X, S)` (**only incoming edges whose `From ∈ S`** — external edges from outside `S` are already satisfied and do NOT cause deadlock!).
         - Reset `loopCounts` for any inner loop edges whose `From ∈ S && To ∈ S` (excluding `le` itself) so nested loops run fresh on every outer iteration.
         - Suppress firing non-loop outgoing edges from `B` on this iteration (and suppress side-exit edges leaving `S` while `S` is looping; `validate.go` also warns about side-exits out of a loop body).
         - Emit `Event{NodeID: B.ID, Status: "loop", Message: ...}` formatted as `重试 %d/%d` (`loopCounts[edgeKey]` / `cfg.MaxIterations`) for `while`/`until` and `第 %d/%d 轮` (`loopCounts[edgeKey]+1` / `cfg.MaxIterations`) for `count` so the canvas edge badge never overflows.
       - Else (max iterations reached while `wantLoop` is still true):
         - `OnMaxReached == "fail"` -> return `ErrMaxIterations`.
         - `OnMaxReached == "fallback"` -> activate non-loop outgoing edges with `e.Branch == "fallback"` (or non-loop `e.Branch == ""` if no fallback edge exists), skipping other branches.
         - `OnMaxReached == "continue"` -> proceed along normal non-loop outgoing edges (`e.Branch == ""` or non-loop matching branch).
4. **Per-Node Execution Snapshots & Single-Node Debug**:
   - `NodeRunSnapshot` records `{Iter, StartedAt, DurationSec, Status, Inputs, Outputs, RawText, TokensIn, TokensOut, Error, ArtifactPath}`.
   - `AppState.WfNodeSnapshots[wfID][nodeID]` stores the ordered slice of iteration snapshots so the Inspector `运行 I/O` tab lets users switch between `第 1 轮 / 第 2 轮 / 第 3 轮` and click `📌 Pin` to set `node.PinnedOutput` (used in subsequent test runs without re-executing that node).
   - `RunWorkflowSingleNode(wf, nodeID, overrideInputs)` builds an `EvalScope` from pinned/cached snapshots of upstream nodes plus `overrideInputs` and runs only `nodeID`.

---

## 5. Runtime Capability Isolation & Core Engine Extensions

### 5.1 Real MCP Client (`internal/mcp/client.go`) & Agent Tool Injection (`internal/agent/`)
Because `internal/mcp/mcp.go` is currently **server-only**, this spec explicitly adds:
1. **`internal/mcp/client.go`**:
   - Lightweight JSON-RPC 2.0 MCP Client supporting both:
     - **Stdio transport** (`Command` + `Args` + `EnvText`, using cross-platform `HideWindow` on Windows)
     - **HTTP / SSE JSON-RPC transport** (`URL` + `Headers`)
   - Operations: `Initialize(ctx)`, `ListTools(ctx) ([]MCPToolDesc, error)`, `CallTool(ctx, name string, args map[string]any) (MCPToolResult, error)`, `Close()`.
   - Also upgrades `AppState.TestMCPServer` (`internal/state/skills_mcp_auto.go`) to call `ListTools` so `srv.ToolNames` and `srv.Tools` are populated with real discovered tools for UI allowlist selection!
2. **External Tool Injection into `internal/agent`**:
   - Extend `agent.StartOptions` (`internal/agent/agent.go`) with:
     - `Temperature *float64`
     - `MaxTokens int`
     - `ExternalTools []agent.ExternalTool` (`Spec ToolSpec`, `Execute func(ctx, rawArgsJSON) (string, error)`)
     - `MCPConfigPath string` (optional ephemeral JSON path for CLI drivers that support `--mcp-config`)
   - Wire `ExternalTools` into `ToolExecutor` (`internal/agent/tools.go`) and `APIDriver` (`internal/agent/api_driver.go`) so OpenAI/Anthropic API models natively invoke node-bound MCP tools during their tool loop!
   - For **CLI Drivers** (`internal/agent/cli_driver.go`):
     - When `MCPBindings` is non-empty on a **Claude CLI** node, write a temporary scoped MCP config JSON and pass `--mcp-config <path> --strict-mcp-config` so only the node's selected MCP servers are exposed.
     - For CLIs without per-run MCP flags (e.g. Antigravity/Codex/Qwen), inject the bound MCP tool schemas & bridge instructions cleanly via `SystemPrompt` (and prefer direct **MCP Tool nodes** for deterministic execution).
   - Wire `Temperature` and `MaxTokens` into `streamOpenAIStep` and `streamAnthropicStep` (`internal/agent/api_driver.go`):
     - **Anthropic constraint**: when extended `thinking` is enabled, omit custom `temperature` (Anthropic rejects `temperature != 1` with thinking enabled) or disable thinking when user explicitly overrides temperature; honor `MaxTokens` (clamped above thinking budget).
     - CLI drivers ignore sampling overrides (documented in UI tooltip).

### 5.2 Per-Node Custom Model & Vault Key Resolution (`internal/state/workflow_runtime.go`)
- Resolution order for an `agent` node:
  1. If `n.ModelOverride != nil && strings.TrimSpace(n.ModelOverride.BaseURL) != ""`:
     - Construct an ephemeral custom API `*Provider` (`Kind: "api"`, `Protocol`, `BaseURL`, `Models: []{n.Model}`) and resolve API key from `s.Vault.Get(n.ModelOverride.APIKeyRef)` (convention: `wf.node.<wfID>.<nodeID>.apikey`).
     - Still route through `s.AgentDriverFactory` when set (so unit/integration tests can mock per-node custom model overrides deterministically!).
  2. Else resolve `s.ProviderByID(firstNonEmpty(n.Provider, provID, s.ActiveProv))` with `firstNonEmpty(n.Model, wf.Defaults.Model, modelID, s.ActiveModel)`, allowing arbitrary custom model IDs typed directly by the user.
- When `len(n.OutputSchema) > 0`, append a strict JSON output block specification to the prompt and extract/parse the returned JSON object into `EvalScope.Nodes[n.ID]`.

### 5.3 Global Computer Use Inheritance
- Agent nodes never inspect per-node Computer Use flags.
- When `s.IsComputerUseActiveForTurn()` is true, pass `s.ComputerUse` and call `agent.AppendComputerUsePrompt(sysPrompt, perm == policy.ReadOnly || planMode)` uniformly (matching `agent_runtime.go:137`).

### 5.4 Specialized Tool Executors (`internal/state/workflow_runtime.go`)
- **`shell`**: interpolates `Command` & `WorkDir`, runs via `buildShellExecCommand` + `configureProcessGroup`, captures **separate `stdout` and `stderr` buffers**, and extracts numeric `exitCode` via `*exec.ExitError` (`0` on success) to populate `{exitCode, stdout, stderr, ok, output}`.
- **`script` (Custom Script / Code Node)**:
  - Supports **Inline Code** (`ScriptSource == "inline"`, written to a secure temp file with matching extension `.py`/`.mjs`/`.sh`/`.ps1` and cleaned up on exit) OR **Workspace Script File** (`ScriptSource == "file"`, resolved relative to `workDir` or absolute path).
  - Resolves interpreter from `ToolCfg.Interpreter` if specified, otherwise auto-discovers via `findCLIBinary`: `python` -> `python3`/`python`, `javascript` -> `node`/`bun`, `shell` -> `/bin/zsh`/`/bin/sh` (or `cmd.exe` on Windows), `powershell` -> `pwsh`/`powershell.exe`.
  - Passes resolved `Node.Inputs` into the script via three ergonomic mechanisms:
    1. `stdin` JSON object (`{"key": value, ...}`)
    2. `OMNI_INPUTS_JSON` + per-key `OMNI_IN_<UPPER_KEY>` env vars + `OMNI_INPUTS_FILE` temp JSON file
    3. `OMNI_OUTPUT_FILE` temp path where scripts can write structured JSON cleanly without colliding with `print`/`console.log` logs
  - Interpolates `ScriptArgs` and `ScriptEnv` values via `EvalScope`, enforces `ErrorPolicy.TimeoutSec` (default 30s) & `s.Policy` exec gate, uses `configureProcessGroup` + `terminateProcessTree` (zero console flash on Windows, clean process-tree kill on timeout/cancel), and parses structured JSON from `OMNI_OUTPUT_FILE` (or stdout fallback) directly into `EvalScope.Nodes[n.ID]` alongside `{exitCode, stdout, stderr, ok, output}`.
- **`http`**: interpolates `URL`, `Headers`, `Body`, executes real `net/http` request with `ErrorPolicy.TimeoutSec` (default 30s), parses JSON body when applicable, populates `{statusCode, body, json, headers, ok, output}`.
- **`sql`**: looks up `ToolCfg.DBSourceID` in `s.DBSources`; extracts a pure, thread-safe `executeDBQuery(ctx, ds, sql) (DBResult, error)` helper from `internal/state/db_term.go` that enforces `ds.Access` / `ds.Env == "prod"` read-only safety without mutating UI state, populates `{rows, rowCount, columns, ok, output}`.
- **`mcp`**: resolves `ToolCfg.MCPServerID` in `s.MCPServers`, interpolates `MCPArgsJSON`, invokes `mcp.CallTool(ctx, ...)`, populates `{result, text, isError, ok, output}`.
- **`drama`**: preserves existing `@omni:drama-render-clips` / `@omni:drama-master-mp4` (and legacy `render_shots.py` / `ep01_final_9x16.mp4`) pipeline and also populates `exitCode: 0` (or `1` on error) in `EvalScope`.

---

## 6. UI / UX Design (`internal/view/workflow/`)

Split `internal/view/workflow/` into focused files:
- `workflow.go`: Hub, Header, Toolbar, Palette (adding `自定义脚本`、`MCP 工具` & `HTTP/SQL/Shell` specialized presets), Canvas (multi-port cards, capability badges, loop edge live progress, static validation badges, mid-edge `+` insert).
- `inspector.go`: Dual-tab Inspector (**`配置`** / **`运行 I/O`**), collapsible sections, grouped `{x}` Variable Picker popover, Multi-branch `IF/ELIF/ELSE` rule editor, Node-to-Node `LoopConfig` edge editor, per-node MCP server + tool allowlist selector, per-node Provider + custom model ID + optional BaseURL/Key override, Custom Script editor (language picker + inline/file mode + starter code templates + output fields), and ErrorPolicy section.
- `run_modal.go`: Dynamic **试运行输入表单** modal (built from `Start.InputSchema`) + **单节点测试** inputs modal.
- `templates_gallery.go`: Updated preset templates (`AI 短剧全流程制作` with `Start` inputs `题材/集数/风格`, structured `n4` output fields, visual loop condition on `n8 -> n4`; `desktop_automation` cleaned of per-node `"Computer Use"` pill).

### Visual Details
1. **Compact Node Cards**:
   - Row 1: Type icon + Label + ID + Status/Duration pill (`1.8s`) + Validation red/amber dot (hover tooltip lists issues).
   - Row 2 (Capability Badges): Model pill (e.g. `Claude 4.6` or custom `deepseek-r1`), `MCP×N` accent badge (hover lists bound servers), `📌` badge when output is pinned.
   - Right Ports:
     - Standard node: default output port (+ red `Err` port below when `ErrorPolicy.OnError == "error_branch"`).
     - `cond` / Switch node: one aligned labeled port per `ConditionBranch` (`IF`, `ELIF 1`, `ELSE`).
2. **Loop Edges**:
   - Rendered in amber/orange return curve with mid-edge pill displaying loop rule summary & live iteration (`循环 2/3`). Clicking selects the edge and opens the Loop Condition Editor in Inspector.
3. **Branch Quick-Apply Helper**:
   - On any `cond` branch header in Inspector, offer a compact `"批量应用模型/MCP 到此分支下游"` button to speed up multi-branch setup while keeping every node independently editable.

---

## 6.5 Conversational Workflow Builder & Chat-to-Workflow (`internal/workflow/copilot.go` + `internal/state/workflow_copilot.go`)

1. **Structured Patch Protocol (`internal/workflow/copilot.go`)**:
   - `CopilotCatalog` passes real live metadata into the Copilot prompt so generated workflows reference valid IDs (never hallucinated server/datasource names):
     - Installed `Providers` & models (plus custom model flag)
     - Configured `MCPServers` (ID, Name, discovered `ToolNames`)
     - Configured `DBSources` (ID, Name, Dialect)
     - Current `Workflow` compact JSON + `ValidationIssues` + optional last failed `NodeRunSnapshot` error.
   - `WorkflowPatch` supports both `"replace"` (build new workflow from scratch) and `"patch"` (incremental ops: `add_node`, `update_node`, `delete_node`, `add_edge`, `update_edge`, `delete_edge`, `set_meta`, `set_start_schema`).
   - `ApplyWorkflowPatch(wf, patch)` operates on a deep clone, invokes `NormalizeWorkflow`, runs `AutoLayout` on newly added nodes (preserving user-positioned existing nodes), runs `ValidateWorkflow`, and returns `PatchSummary` (`AddedNodes`, `UpdatedNodes`, `DeletedNodes`, `AddedEdges`, `Warnings`).
   - `WorkflowUndoStack` stores up to 30 deep-cloned snapshots per workflow for `⌘Z` / `⌘⇧Z` and 1-click Undo on any Copilot turn.
2. **Runtime Execution (`internal/state/workflow_copilot.go`)**:
   - `SubmitWorkflowCopilot(wfID, userMsg)` uses `s.buildAgentDriver` (works with Antigravity/Claude/Codex CLIs and Custom APIs alike) with multi-turn `WfCopilotMessages[wfID]`.
   - Supports **Auto-Apply + Instant Undo** (default) or **Preview-Before-Apply** toggle, highlighting newly added/modified nodes on the canvas for 3 seconds.
   - **Main-Thread Chat-to-Workflow**:
     - Registers two built-in coordinator tools (`workflow_build` and `workflow_run`) for main Thread Agents so users can say in ordinary chat *"帮我建一个 xxx 工作流"* or *"用短剧工作流做一集古风反转短剧"*, extracting `Start.InputSchema` arguments conversationally and streaming workflow progress/deliverables directly in the thread.
     - For `human` checkpoints reached in chat-triggered runs, displays inline **`✓ 批准继续`** / **`✎ 带反馈打回循环`** buttons that inject human review comments into `loop.carry.feedback`.

---

## 7. Static Validation (`internal/workflow/validate.go`)

Runs automatically on edit and before run, returning `[]ValidationIssue` (`NodeID`, `EdgeIdx`, `Severity: "error"|"warn"`, `Message`):
- Missing `trigger` (Start) node or unreachable nodes (`warn`).
- Non-loop cycle detected (`error`).
- Dangling variable ref `{{nodeId.field}}` referencing a deleted or non-upstream node (`warn`).
- `cond` non-ELSE branch with empty conditions & empty `RawExpr` (`warn`), or unconnected branch port (`warn`).
- `LoopCfg` with invalid `MaxIterations`, side-exit edges leaving a loop body (`warn`), or `OnMaxReached == "fallback"` with no fallback edge (`warn`).
- `MCPNodeBinding` referencing a missing or disabled MCP server (`warn`).
- `tool/http` missing URL (`error`), `tool/sql` missing `DBSourceID` or `SQL` (`error`), `tool/mcp` missing `MCPServerID` or `MCPToolName` (`error`), `tool/script` missing `ScriptCode` (inline mode) or `ScriptPath` (file mode) (`error`).

---

## 8. Testing & Verification Plan

1. **Pure Engine & Client Unit Tests**:
   - `internal/workflow/expr_test.go`: template rendering, nested JSON paths, `{{prev.*}}`, `{{loop.*}}`, all 11 canonical operators, `AND/OR`, legacy `RawExpr`.
   - `internal/workflow/validate_test.go`: cycles, dangling variable refs, invalid MCP/HTTP/SQL configs, loop side-exit warnings.
   - `internal/workflow/workflow_test.go`: existing `TestExecuteBoundedRetryLoop` stays green; new tests for multi-branch `IF/ELIF/ELSE` + diamond merge dead-path elimination, node-to-node `while`/`until`/`count` subgraph loops with external-edge safety + nested loop reset + `CarryFields`, `OnMaxReached` (`continue`/`fail`/`fallback`), `ErrorPolicy` retries & `error_branch`.
   - `internal/mcp/client_test.go`: stdio & HTTP mock MCP server round-trip (`initialize`, `tools/list`, `tools/call`).
2. **Runtime & UI Integration Tests (`internal/app/app_test.go`)**:
   - Per-node custom model override (Branch A vs Branch B using distinct providers/custom model IDs & sampling params).
   - Per-node MCP binding isolation (Branch A bound to MCP Server X, Branch B bound to MCP Server Y, plus direct `tool/mcp` node).
   - Custom Script execution (`tool/script` inline Python/Shell and workspace script file) receiving bound upstream JSON inputs via `stdin`/`OMNI_INPUTS_JSON` and exporting structured JSON fields to downstream `cond` & `agent` nodes (plus timeout & `error_branch` routing).
   - Global Computer Use inheritance (zero per-node toggle in UI; global toggle controls injection).
   - Dynamic Start input form -> variable propagation -> single-node test run -> Pin output reuse -> multi-iteration loop I/O history view.
   - Existing `TestWorkflowRealExecutionArtifactsAndFollowUpContextUI` stays green (AI Short Drama backward compatibility).
   - Visual PNG snapshots verified via `OMNI_SNAPSHOT=1` for multi-port Switch node, capability badges (`Model` + `MCP×N`), Loop Edge Inspector, and dual-tab `配置 / 运行 I/O` Inspector.
