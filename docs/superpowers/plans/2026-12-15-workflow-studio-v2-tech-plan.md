# Omni Workflow Studio v2 完整技术方案

> 本文档为 **Omni 工作流配置与执行引擎 v2** 的完整工程技术方案，对标 **Coze（扣子）/ Dify / n8n** 的编排与调试体验，深度融合 Omni 原生本地工程能力（多 CLI/API Agent、Subagent、MCP、SQL/HTTP/Shell、自定义脚本、原生短剧媒资）。  
> **已确认设计边界**：Computer Use 不设节点级独立开关，统一继承全局 Computer Use 设置；分支/节点支持独立接入 MCP、独立自定义模型、多分支选择器、节点间定义可视化循环条件、自定义脚本结构化执行、单节点调试，以及 **对话式构建 / 修改 / 排错 / 触发运行工作流（Workflow Copilot & Chat-to-Workflow）**。

---

## 1. 总体分层架构

```mermaid
flowchart TD
    subgraph UI["原生 GPU UI 层 (internal/view/workflow)"]
        Hub["工作流列表与模板库\nworkflow.go / templates_gallery.go"]
        Canvas["交互画布 (多端口/能力徽章/循环进度/静态校验)\nworkflow.go"]
        Insp["右侧双 Tab 抽屉 (配置 / 运行 I/O)\ninspector.go"]
        Modal["试运行动态表单 & 单节点测试弹窗\nrun_modal.go"]
    end

    subgraph Engine["纯 Go DAG 与变量引擎 (internal/workflow)"]
        Schema["强类型 Schema & 向后兼容迁移\nworkflow.go"]
        Expr["变量池 EvalScope & 表达式求值器\nexpr.go"]
        Val["静态校验器 (断线/死循环/悬空引用)\nvalidate.go"]
        DAG["DAG 调度器 (多分支死路径消除 + 子图回边循环)\nworkflow.go"]
    end

    subgraph Runtime["运行时能力隔离层 (internal/state)"]
        Exec["工作流执行器 & 单节点调试\nworkflow_runtime.go"]
        DBPure["纯函数线程安全 SQL 执行器\ndb_term.go"]
        ScriptRun["跨平台自定义脚本执行器\nworkflow_script.go"]
    end

    subgraph Infra["底层驱动与协议层"]
        MCPClient["真实 MCP 客户端 (Stdio + HTTP/SSE)\ninternal/mcp/client.go"]
        AgentDrv["Agent Driver (Custom Model + ExternalTools + Sampling)\ninternal/agent/"]
        Media["短剧原生媒资管线\ninternal/media/"]
        GlobalCU["全局 Computer Use 控制器\ninternal/computeruse/"]
    end

    UI --> Exec
    UI --> Val
    Exec --> DAG
    DAG --> Expr
    DAG --> Schema
    Exec --> AgentDrv
    Exec --> MCPClient
    Exec --> ScriptRun
    Exec --> DBPure
    Exec --> Media
    Exec -. "仅全局继承" .-> GlobalCU
    AgentDrv --> MCPClient
```

---

## 2. 核心数据模型与向后兼容设计

修改 `internal/workflow/workflow.go`，所有新增字段均为 `omitempty`（运行时调试态为 `yaml:"-" json:"-"`），保证现有 `~/.omni/workflows.json` 与 `.omni/workflows/*.yaml` 零迁移成本直接加载。

### 2.1 结构化变量与节点能力定义

```go
// VarField 声明强类型变量（用于 Start 入参、Agent 结构化 JSON 出参、Script 出参、End 输出映射）
type VarField struct {
	Name        string `yaml:"name" json:"name"`
	Type        string `yaml:"type" json:"type"` // string | number | boolean | object | array | file
	Required    bool   `yaml:"required,omitempty" json:"required,omitempty"`
	Default     string `yaml:"default,omitempty" json:"default,omitempty"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// InputBinding 节点入参绑定：固定字面量 或 引用上游变量路径
type InputBinding struct {
	Name    string `yaml:"name" json:"name"`
	Mode    string `yaml:"mode" json:"mode"` // "ref" | "literal"
	Ref     string `yaml:"ref,omitempty" json:"ref,omitempty"`         // 例: "n1.topic", "n4.json.shots", "prev.output", "loop.index"
	Literal string `yaml:"literal,omitempty" json:"literal,omitempty"`
}

// MCPNodeBinding 节点/分支级 MCP 挂载（引用全局 s.MCPServers 的 ID）
type MCPNodeBinding struct {
	ServerID  string   `yaml:"serverId" json:"serverId"`
	ToolNames []string `yaml:"toolNames,omitempty" json:"toolNames,omitempty"` // 空切片 = 该 Server 全部工具
}

// CustomModelOverride 节点级自定义模型/端点/采样参数覆盖
// API Key 严禁写入 JSON/YAML，仅保存 Vault 键名 "wf.node.<wfID>.<nodeID>.apikey"
type CustomModelOverride struct {
	BaseURL     string   `yaml:"baseUrl,omitempty" json:"baseUrl,omitempty"`
	Protocol    string   `yaml:"protocol,omitempty" json:"protocol,omitempty"` // "" | "openai" | "anthropic"
	APIKeyRef   string   `yaml:"apiKeyRef,omitempty" json:"apiKeyRef,omitempty"`
	Temperature *float64 `yaml:"temperature,omitempty" json:"temperature,omitempty"`
	MaxTokens   int      `yaml:"maxTokens,omitempty" json:"maxTokens,omitempty"`
}
```

### 2.2 多分支规则、边级循环条件、容错与专精工具配置

```go
// ConditionRule 统一条件规则（11 种规范操作符）
// Op: eq | neq | gt | gte | lt | lte | contains | not_contains | is_empty | not_empty | matches
type ConditionRule struct {
	LeftVar   string `yaml:"leftVar" json:"leftVar"`
	Op        string `yaml:"op" json:"op"`
	RightMode string `yaml:"rightMode,omitempty" json:"rightMode,omitempty"` // "literal" | "ref"
	RightVal  string `yaml:"rightVal,omitempty" json:"rightVal,omitempty"`
}

// ConditionBranch 多分支条件选择器的一条有序分支（IF / ELIF / ELSE）
type ConditionBranch struct {
	ID         string          `yaml:"id" json:"id"`                         // "if" | "elif_1" | "else"（旧兼容: "yes" | "no"）
	Label      string          `yaml:"label" json:"label"`
	IsElse     bool            `yaml:"isElse,omitempty" json:"isElse,omitempty"`
	Logic      string          `yaml:"logic,omitempty" json:"logic,omitempty"` // "and" | "or"
	Conditions []ConditionRule `yaml:"conditions,omitempty" json:"conditions,omitempty"`
	RawExpr    string          `yaml:"rawExpr,omitempty" json:"rawExpr,omitempty"`
}

// LoopConfig 节点到节点回边上的可视化循环条件
// MaxIterations 语义：
// - while / until 模式：最大回边重试次数（MaxIterations=2 => 最多重试 2 次 / 共跑 3 轮，完全兼容旧测试）
// - count 模式：固定总执行轮数（最多回边 MaxIterations-1 次）
type LoopConfig struct {
	Enabled       bool            `yaml:"enabled" json:"enabled"`
	Mode          string          `yaml:"mode" json:"mode"`                         // "while" | "until" | "count"
	Logic         string          `yaml:"logic,omitempty" json:"logic,omitempty"`   // "and" | "or"
	Conditions    []ConditionRule `yaml:"conditions,omitempty" json:"conditions,omitempty"`
	RawExpr       string          `yaml:"rawExpr,omitempty" json:"rawExpr,omitempty"`
	MaxIterations int             `yaml:"maxIterations" json:"maxIterations"`       // 1..50
	OnMaxReached  string          `yaml:"onMaxReached,omitempty" json:"onMaxReached,omitempty"` // "continue" | "fail" | "fallback"
	CarryFields   []InputBinding  `yaml:"carryFields,omitempty" json:"carryFields,omitempty"`
}

// ErrorPolicy 节点级超时、重试与失败路由策略
type ErrorPolicy struct {
	TimeoutSec   int    `yaml:"timeoutSec,omitempty" json:"timeoutSec,omitempty"`
	RetryCount   int    `yaml:"retryCount,omitempty" json:"retryCount,omitempty"`
	RetryDelayMs int    `yaml:"retryDelayMs,omitempty" json:"retryDelayMs,omitempty"`
	OnError      string `yaml:"onError,omitempty" json:"onError,omitempty"` // "fail" | "default" | "error_branch"
	DefaultValue string `yaml:"defaultValue,omitempty" json:"defaultValue,omitempty"`
}

// ToolConfig 专精工具节点配置（Shell / 自定义脚本 / HTTP / SQL / MCP / 短剧）
type ToolConfig struct {
	Kind string `yaml:"kind,omitempty" json:"kind,omitempty"` // "shell" | "script" | "http" | "sql" | "mcp" | "drama"
	// Shell
	WorkDir string `yaml:"workDir,omitempty" json:"workDir,omitempty"`
	Command string `yaml:"command,omitempty" json:"command,omitempty"`
	// Custom Script（内联或本地脚本文件，支持结构化 JSON I/O）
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
	// SQL（绑定到 s.DBSources）
	DBSourceID string `yaml:"dbSourceId,omitempty" json:"dbSourceId,omitempty"`
	SQL        string `yaml:"sql,omitempty" json:"sql,omitempty"`
	// Direct MCP Tool Call（绑定到 s.MCPServers）
	MCPServerID string `yaml:"mcpServerId,omitempty" json:"mcpServerId,omitempty"`
	MCPToolName string `yaml:"mcpToolName,omitempty" json:"mcpToolName,omitempty"`
	MCPArgsJSON string `yaml:"mcpArgsJson,omitempty" json:"mcpArgsJson,omitempty"`
}
```

### 2.3 旧工作流自动兼容迁移（`NormalizeWorkflow`）

在 `LoadWorkflows()` 与 `ParseYAML()` 中统一调用 `NormalizeWorkflow(wf)`：

| 旧结构 | 自动归一化规则 | 保护目标 |
|---|---|---|
| `cond` 节点仅有 `Expr`、无 `Branches` | 合成 `[{ID:"yes", Label:"是", RawExpr:n.Expr}, {ID:"no", Label:"否", IsElse:true}]` | 现有 PR 审查 / AI 短剧模板零改动直接跑通 |
| `Edge.Loop == true` 且 `LoopCfg == nil` | 合成 `LoopConfig{Enabled:true, Mode:"while", MaxIterations:max(1,e.MaxIterations), OnMaxReached:"fail"}` | `TestExecuteBoundedRetryLoop`（`ErrMaxIterations`）100% 通过 |
| `tool` 节点仅有 `Detail`、无 `ToolCfg` | 命中 `@omni:drama-*` / `render_shots.py` / `ep01_final_9x16.mp4` 标为 `drama`；其余一律保守归一化为 `shell` | 绝不误把 `incident_triage` SQL 文本或含 `curl` 的命令误判为缺配置节点 |
| 旧节点 `Tools` 中的 `"Computer Use"` | 自动清洗移除，UI 工具胶囊不再展示，运行时完全遵循全局开关 | 严格落实 Computer Use 全局化 |
| 节点空 `Provider`/`Model` | 删除 UI 每帧覆盖为 `s.ActiveProv`/`s.ActiveModel` 的逻辑 | 正确继承 `wf.Defaults.Model` 与节点级自定义覆盖 |

---

## 3. 变量池与表达式引擎（`internal/workflow/expr.go`）

### 3.1 `EvalScope` 命名空间契约
并发安全（`sync.RWMutex`），存储所有已执行节点的结构化字段：

| 来源 | 标准暴露字段 | 示例引用 |
|---|---|---|
| **所有节点** | `output` (string), `ok` (bool), `status` (string), `durationSec` (float64) | `{{n2.ok}}`, `{{n2.output}}` |
| **Start (`trigger`)** | `InputSchema` 中声明的全部键 + `brief` | `{{n1.topic}}`, `{{n1.episodes}}` |
| **Agent / LLM** | 若响应含合法 JSON（含 fenced code block），顶层键提升至 `nX.<key>` 且完整对象挂于 `nX.json` | `{{n4.title}}`, `{{n4.json.shots.0.dialogue}}` |
| **Shell / Drama** | `exitCode` (int), `stdout` (string), `stderr` (string) | `{{n6.exitCode}} == 0` |
| **Custom Script** | `OMNI_OUTPUT_FILE` 或 `stdout` 解析的 JSON 顶层字段 + `json` + `exitCode` + `stdout` + `stderr` | `{{n5.score}}`, `{{n5.items.0}}` |
| **HTTP** | `statusCode` (int), `body` (string), `json` (any), `headers` (map) | `{{n3.statusCode}} == 200`, `{{n3.json.data.id}}` |
| **SQL** | `rows` ([]map), `rowCount` (int), `columns` ([]string) | `{{n3.rowCount}} > 0` |
| **MCP Tool** | `result` (any), `text` (string), `isError` (bool) | `{{n3.result.url}}` |
| **直接上游别名** | `prev.<field>` 动态映射到当前节点最近执行的直接前置节点 | `{{prev.exitCode}} == 0` |
| **循环上下文** | `loop.index`（从 1 计数）, `loop.max`, `loop.prev_output`, `loop.carry.<field>` | `{{loop.index}}`, `{{loop.carry.feedback}}` |

### 3.2 模板与表达式求值
- **`RenderTemplate(tpl, scope, curNodeID)`**：扫描 `{{path}}`，按 `.` 与数字数组下标遍历 `map[string]any` / `[]any`，基础类型直接转字符串，对象/数组序列化为紧凑 JSON。
- **`EvalConditionRules(logic, rules, scope, curNodeID)`**：支持数值字符串自动转 `float64` 比较、布尔比较、大小写不敏感 `contains`/`not_contains`、`is_empty`/`not_empty`（空串/nil/空切片/空 map）、以及 `regexp.MatchString` 的 `matches`。
- **`EvalRawExpr(expr, scope, curNodeID)`**：手写轻量递归下降解析器，支持 `||`、`&&`、`!`、括号、`==`/`!=`/`<`/`<=`/`>`/`>=`、单双引号字符串/数字/布尔字面量与 `{{path}}`，零外部依赖且安全无代码注入风险。

---

## 4. DAG 多分支死路径消除与节点间循环算法

修改 `internal/workflow/workflow.go`，保留原有 `Execute(ctx, wf, runner, onEvent)` 签名兼容，并新增 `ExecuteWithOptions(ctx, wf, opts, runner, onEvent)`。

### 4.1 多分支路由与汇合防死锁（Dead-Path Elimination）
1. 每个节点维护两个计数：`remIn[v]`（剩余未决入边数，初始为非循环入度 `inDeg[v]`）与 `activatedIn[v]`（实际执行过的有效上游边数，初始 0）。
2. 当节点 `u` 执行完毕：
   - **非 `cond` 节点正常完成**：仅激活 `e.Branch == ""` 的非循环出边；所有 `e.Branch == "error"` / `"fallback"` 标记为 **Skip**。
   - **节点失败且 `OnError == "error_branch"`**：仅激活 `e.Branch == "error"` 的出边；其他出边标记为 **Skip**。
   - **`cond` 节点**：按 `Branches` 顺序求值命中 `matchedID`，仅激活 `e.Branch == "" || e.Branch == matchedID` 的出边，其余分支出边标记为 **Skip**。
3. **边决议函数 `resolveEdge(u -> v, active bool)`**：
   - `remIn[v]--`；若 `active == true` 则 `activatedIn[v]++`。
   - 当 `remIn[v] == 0`：
     - 若 `activatedIn[v] > 0`：将 `v` 加入下一波可执行队列 `nextWave`；
     - 若 `activatedIn[v] == 0`：将 `v` 标为 `skipped`，并对其全部非循环出边递归调用 `resolveEdge(v -> w, false)`。

### 4.2 节点间条件循环子图重置算法（`B -.Loop.-> A`）
- **子图界定**：`S = ReachableForward(A, dagEdges) ∩ ReachableBackward(B, dagEdges)`；支持自循环（`A == B` 时 `S = {A}`）。
- **外部入边防死锁**：对于 `X ∈ S \ {A}`，`remIn[X]` 重置为 `inDegInternal(X, S)`（仅计算起点也在 `S` 内的入边），绝不等待来自 `S` 外部的上游节点重跑。
- **嵌套循环隔离**：外层回边触发重置 `S` 时，同步清零所有起点与终点均在 `S` 内的内层回边计数 `loopCounts`。
- **循环中抑制侧向逸出**：循环重跑期间，抑制 `B` 的正常下游出边与离开 `S` 的侧向出边（同时在 `validate.go` 对循环体侧向出边给出告警）。
- **超限策略（`OnMaxReached`）**：`fail`（旧版默认）返回 `ErrMaxIterations`；`continue`（新版默认）放行正常下游；`fallback` 放行 `Branch == "fallback"` 非循环出边。
- **迭代快照保留**：每次节点完成回调 `OnSnapshot(NodeRunSnapshot)`，保存每轮 `{Iter, Inputs, Outputs, RawText, DurationSec, TokensIn, TokensOut, Error}`。

---

## 5. 运行时能力隔离与底层协议设计

### 5.1 真实 MCP 客户端（新增 `internal/mcp/client.go`）与节点级注入
1. **`internal/mcp/client.go`**：支持 Stdio JSON-RPC 2.0 与 HTTP/SSE JSON-RPC 2.0，实现 `Initialize` / `ListTools` / `CallTool` / `Close`。
2. **升级 `AppState.TestMCPServer`**：调用真实 `Initialize + ListTools` 自动填充 `srv.ToolNames` 与 `srv.Tools`。
3. **节点级 MCP 注入**：
   - API Agent 节点：通过 `agent.StartOptions.ExternalTools` 注册 `mcp__<serverSlug>__<toolName>`，在 `apiSession.collectLoopTools` 和 `ToolExecutor` 中原生调用对应 MCP Client。
   - Claude Code CLI 节点：生成临时 `mcp-config.json` 并传递 `--mcp-config <path> --strict-mcp-config` 严格隔离。
   - 其他 CLI 节点：注入绑定 MCP 工具说明到 `SystemPrompt`；确定性调用推荐使用独立 `tool/mcp` 节点。

### 5.2 节点级自定义模型与采样参数覆盖
- `agent.StartOptions` 新增 `Temperature *float64`、`MaxTokens int`。
- `api_driver.go`：OpenAI 透传 `temperature`/`max_tokens`；Anthropic 遵守 thinking 与 temperature 互斥规则（启用 thinking 时省略自定义 `temperature` 或关闭 thinking）。
- `ModelOverride.BaseURL != ""` 时动态构建 API Provider，密钥走 `s.Vault.Get("wf.node." + wf.ID + "." + n.ID + ".apikey")`，并保留 `s.AgentDriverFactory` 钩子以支持单元测试。

### 5.3 自定义脚本节点执行协议（新增 `internal/state/workflow_script.go`）
- 支持 **Inline 内联代码** 与 **File 本地脚本文件**，覆盖 `python` / `javascript` / `shell` / `powershell` 及自定义 `Interpreter`。
- **三通道结构化 I/O**：`stdin` JSON + `OMNI_INPUTS_JSON`/`OMNI_IN_<KEY>`/`OMNI_INPUTS_FILE` + `OMNI_OUTPUT_FILE`（优先解析 `OMNI_OUTPUT_FILE` JSON，回落解析 `stdout` JSON，并始终保留 `exitCode`/`stdout`/`stderr`/`ok`/`output`）。
- 走统一 `s.Policy` 安全门禁、默认 `30s` 超时（可配）、`configureProcessGroup`（Windows 隐藏黑框）与 `terminateProcessTree` 回收子进程树。

### 5.4 专精工具执行器与线程安全 SQL
- **SQL 节点**：抽离纯函数、线程安全 `executeDBQuery(ctx, ds *DBSource, pw, query string) (DBResult, error)`，严格保留只读/生产保护与跨平台 `HideWindow`，不触碰 UI 状态。
- **HTTP 节点**：真实 `net/http` 请求，返回 `{statusCode, body, json, headers, ok}`。
- **Shell 节点**：分离 `stdout`/`stderr` 与 `*exec.ExitError` 精确 `exitCode`。
- **全局 Computer Use**：统一由 `s.IsComputerUseActiveForTurn()` 控制，无任何节点级开关。

---

## 6. 对话式工作流构建与运行设计（Workflow Copilot & Chat-to-Workflow）

1. **结构化 Patch 协议（新增 `internal/workflow/copilot.go`）**：
   - `WorkflowPatch` 支持 `mode: "replace"`（一句话生成整张工作流）与 `mode: "patch"`（增量精确操作：`add_node` / `update_node` / `delete_node` / `add_edge` / `update_edge` / `delete_edge` / `set_meta` / `set_start_schema`）。
   - 提示词自动注入本机真实目录上下文（`s.MCPServers` + 工具名、`s.Providers` + 模型、`s.DBSources`、当前 DAG JSON、`ValidationIssues`、以及一键诊断时的失败节点快照），防止模型编造不存在的 MCP / 数据源 ID。
   - `ApplyWorkflowPatch` 深拷贝应用、自动 `NormalizeWorkflow` + 仅对新增节点自动排版 + `ValidateWorkflow`，每次修改入栈 `WorkflowUndoStack`（支持 `⌘Z` 与气泡上 **`↶ 撤销本次修改`**）。
2. **多入口对话体验（`internal/state/workflow_copilot.go` + `internal/view/workflow/copilot_panel.go`）**：
   - **工作流 Hub 顶部**：一句话自然语言输入框直接新建并渲染工作流；
   - **画布右侧三 Tab（`配置` / `运行 I/O` / `✨ AI 对话`）**：多轮连续修改节点/分支/MCP/自定义模型/脚本/循环条件，变更摘要卡一键撤销或试运行，支持报错时 **`✨ AI 诊断修复`**；
   - **主会话线程 Chat-to-Workflow**：向主 Agent 注册 `workflow_build` 与 `workflow_run` 工具，对话中直接生成工作流或按 `Start.InputSchema` 追问补参后触发运行，人工审批节点支持在对话中批准或带反馈打回循环。

---

## 7. 原生 GPU 工作流 Studio UI 架构拆分

- `internal/view/workflow/workflow.go`：Hub（含顶部一句话生成工作流栏）、工具栏（含 Undo/Redo 与 AI 对话开关）、左侧节点面板（含自定义脚本 / MCP 工具）、多端口画布与能力徽章（模型 / `MCP×N` / 脚本语言 / Pin / 校验红点 / 循环进度胶囊 / 连线中点 `+` 插点）。
- `internal/view/workflow/inspector.go`：右侧三 Tab（`配置` / `运行 I/O` / `✨ AI 对话`）、分组 `{x}` 变量选择器、多分支 `IF/ELIF/ELSE` 编辑器、连线 `LoopConfig` 编辑器、节点级 MCP 勾选与工具白名单、节点级自定义模型/端点配置、自定义脚本编辑器与模板、容错配置。
- `internal/view/workflow/copilot_panel.go`：Workflow Copilot 多轮对话面板、变更摘要卡、撤销/试运行/AI 修复快捷操作。
- `internal/view/workflow/run_modal.go`：动态试运行入参表单弹窗 & 单节点测试弹窗。
- `internal/view/workflow/templates_gallery.go`：同步升级预置模板（如「AI 短剧全流程制作」加入 Start 强类型入参与可视化循环条件）。

---

## 8. 静态校验规则（`internal/workflow/validate.go`）
- `error`（阻断运行）：非循环环路、HTTP 缺 URL、SQL 缺数据源/SQL、MCP 缺 Server/Tool、Script 缺代码或路径、循环体内部非尾节点存在离开子图的侧向出边（防并发汇合乱序）。
- `warn`（节点角标提示）：缺 Start 节点、孤立节点、悬空变量引用、非 ELSE 分支无条件/未连线、循环无退出条件、MCP Server 未启用、节点绑定已删除的 ProviderID。

## 8.5 边界防护与性能约束（工程硬化）
- **运行态快照隔离**：每次执行深拷贝 `Workflow` 与只读配置快照（Providers/MCP/DBSources），按 `runID` 隔离取消上下文，彻底消除运行期间画布/Copilot 编辑引发的数据竞争。
- **有界 I/O 与 UI 缓存**：Shell/Script/HTTP 响应统一限流截断（2~4MB capped buffer），`NodeRunSnapshot` UI 展示截断预览、`ValidateWorkflow` 与上游变量列表按图版本号 `wfRevision` 缓存、`SaveWorkflows` 桌面态防抖异步写盘、`WorkflowUndoStack` 排除 `PinnedOutput` 并在交互结束时入栈。
- **MCP 异步探活与连接池**：`TestMCPServer` 异步执行回写 UI；单次 Workflow Run 内按 `ServerID` 复用 `mcp.ClientPool`，支持 Stdio（shell 分词、忽略非 JSON stdout、Windows `.cmd`/隐藏窗口、进程树清理）、Streamable HTTP 与 HTTP+SSE。
- **`human` 节点挂起/自动放行协议**：交互式对话/画布模式支持按 `runID+nodeID` 挂起审批并监听 `ctx.Done()` 随时取消；定时任务（`cron`）与无头单测模式自动放行以保障 100% 向后兼容。
- **安全门禁**：Copilot Patch 严格校验 `APIKeyRef` 命名空间白名单（仅允许 `wf.node.<wfID>.<nodeID>.apikey`）；JSON 负载支持安全转义渲染；SQL 只读校验拦截多语句与 CTE 写操作。

---

## 9. 分阶段实现与验证计划

1. **Stage 1 — 引擎、Patch 与校验底座**：`internal/workflow/{workflow,expr,validate,copilot}.go` + 完整单测。
2. **Stage 2 — MCP 客户端与 Agent 扩展**：`internal/mcp/client.go`, `internal/agent/{agent,api_driver,tools,cli_driver}.go` + 完整单测。
3. **Stage 3 — 运行时隔离、自定义脚本与对话式 Copilot**：`internal/state/{workflow_runtime,workflow_script,workflow_copilot,db_term,skills_mcp_auto}.go` + 集成测试。
4. **Stage 4 — 原生 GPU Studio UI**：`internal/view/workflow/{workflow,inspector,copilot_panel,run_modal,templates_gallery}.go` + `OMNI_SNAPSHOT=1` 截图目视验收。
5. **Stage 5 — 跨平台验证与重启**：macOS + Windows `go vet ./...`、全套测试、重编译并重启 Omni 桌面端。
