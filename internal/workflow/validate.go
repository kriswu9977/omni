package workflow

import (
	"fmt"
	"strings"
)

// ValidationIssue describes a static error or warning found in a Workflow DAG.
type ValidationIssue struct {
	NodeID   string `json:"nodeId,omitempty"`
	EdgeIdx  int    `json:"edgeIdx"` // -1 when not edge-specific
	Severity string `json:"severity"` // "error" | "warn"
	Message  string `json:"message"`
}

// ValidateContext optionally supplies live Omni environment catalogs so static validation
// can flag missing/disabled MCP servers, deleted providers, or missing DB sources.
type ValidateContext struct {
	MCPServers  map[string]bool // serverID -> enabled
	ProviderIDs map[string]bool
	DBSourceIDs map[string]bool
}

// VarOption describes one selectable variable path for the grouped {x} Variable Picker.
type VarOption struct {
	Path string
	Type string
	Desc string
}

// VarGroup groups selectable variables by their source node (or "prev" / "loop").
type VarGroup struct {
	GroupID string
	Title   string
	Vars    []VarOption
}

// ValidateWorkflow performs static analysis over wf without mutating it.
func ValidateWorkflow(wf *Workflow, vctx *ValidateContext) []ValidationIssue {
	if wf == nil {
		return nil
	}
	work := wf.Clone()
	NormalizeWorkflow(work)

	var issues []ValidationIssue
	addIssue := func(sev, nodeID string, edgeIdx int, msg string) {
		issues = append(issues, ValidationIssue{
			NodeID:   nodeID,
			EdgeIdx:  edgeIdx,
			Severity: sev,
			Message:  msg,
		})
	}

	nodeMap := make(map[string]Node, len(work.Nodes))
	outEdges := make(map[string][]Edge, len(work.Nodes))
	inEdges := make(map[string][]Edge, len(work.Nodes))
	inDeg := make(map[string]int, len(work.Nodes))
	hasTrigger := false

	for _, n := range work.Nodes {
		nodeMap[n.ID] = n
		inDeg[n.ID] = 0
		if n.Type == "trigger" {
			hasTrigger = true
		}
	}
	if !hasTrigger && len(work.Nodes) > 0 {
		addIssue("warn", "", -1, "工作流缺少开始/触发节点 (Start)")
	}

	for idx, e := range work.Edges {
		if _, ok := nodeMap[e.From]; !ok {
			addIssue("error", "", idx, fmt.Sprintf("连线起点节点 %q 不存在", e.From))
			continue
		}
		if _, ok := nodeMap[e.To]; !ok {
			addIssue("error", "", idx, fmt.Sprintf("连线终点节点 %q 不存在", e.To))
			continue
		}
		if e.IsLoop() {
			continue
		}
		outEdges[e.From] = append(outEdges[e.From], e)
		inEdges[e.To] = append(inEdges[e.To], e)
		inDeg[e.To]++
	}

	// 1. Non-loop cycle check (Kahn's algorithm)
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
			addIssue("error", "", -1, "检测到非循环环路：请将回边标记为循环连线 (Loop) 或断开环路")
		}
	}

	// 2. Reachability from triggers / roots
	reachable := map[string]bool{}
	{
		var q []string
		for _, n := range work.Nodes {
			if n.Type == "trigger" || (!hasTrigger && inDeg[n.ID] == 0) {
				reachable[n.ID] = true
				q = append(q, n.ID)
			}
		}
		for len(q) > 0 {
			cur := q[0]
			q = q[1:]
			for _, e := range outEdges[cur] {
				if !reachable[e.To] {
					reachable[e.To] = true
					q = append(q, e.To)
				}
			}
		}
	}

	// Precompute ancestor sets for dangling variable reference validation
	ancestorsOf := func(id string) map[string]bool {
		anc := map[string]bool{}
		q := []string{id}
		for len(q) > 0 {
			cur := q[0]
			q = q[1:]
			for _, e := range inEdges[cur] {
				if !anc[e.From] {
					anc[e.From] = true
					q = append(q, e.From)
				}
			}
		}
		return anc
	}

	// 3. Per-node checks
	for _, n := range work.Nodes {
		if len(work.Nodes) > 1 && !reachable[n.ID] {
			addIssue("warn", n.ID, -1, fmt.Sprintf("节点「%s」不可达（未连接到上游起始路径）", n.Label))
		}

		// Tool specialization checks
		if n.Type == "tool" && n.ToolCfg != nil {
			tc := n.ToolCfg
			switch tc.Kind {
			case "http":
				if strings.TrimSpace(tc.URL) == "" {
					addIssue("error", n.ID, -1, "HTTP 节点缺少请求 URL")
				}
			case "sql":
				if strings.TrimSpace(tc.DBSourceID) == "" {
					addIssue("error", n.ID, -1, "SQL 节点未绑定数据源")
				} else if vctx != nil && len(vctx.DBSourceIDs) > 0 && !vctx.DBSourceIDs[tc.DBSourceID] {
					addIssue("warn", n.ID, -1, fmt.Sprintf("SQL 节点绑定的数据源 %q 不存在", tc.DBSourceID))
				}
				if strings.TrimSpace(tc.SQL) == "" {
					addIssue("error", n.ID, -1, "SQL 节点缺少查询语句")
				}
			case "mcp":
				if strings.TrimSpace(tc.MCPServerID) == "" {
					addIssue("error", n.ID, -1, "MCP 工具节点未选择 MCP Server")
				} else if vctx != nil && len(vctx.MCPServers) > 0 {
					enabled, exists := vctx.MCPServers[tc.MCPServerID]
					if !exists {
						addIssue("warn", n.ID, -1, fmt.Sprintf("MCP Server %q 未找到", tc.MCPServerID))
					} else if !enabled {
						addIssue("warn", n.ID, -1, fmt.Sprintf("MCP Server %q 当前未启用", tc.MCPServerID))
					}
				}
				if strings.TrimSpace(tc.MCPToolName) == "" {
					addIssue("error", n.ID, -1, "MCP 工具节点未指定工具名称")
				}
			case "script":
				if tc.ScriptSource == "file" {
					if strings.TrimSpace(tc.ScriptPath) == "" {
						addIssue("error", n.ID, -1, "自定义脚本节点（文件模式）缺少脚本路径")
					}
				} else {
					if strings.TrimSpace(tc.ScriptCode) == "" {
						addIssue("error", n.ID, -1, "自定义脚本节点（内联模式）缺少脚本代码")
					}
				}
			case "browser":
				if strings.TrimSpace(tc.BrowserAction) == "" {
					addIssue("warn", n.ID, -1, "浏览器节点未指定操作类型 (BrowserAction)")
				}
			case "platform_publish":
				if strings.TrimSpace(tc.Platform) == "" {
					addIssue("warn", n.ID, -1, "多平台发布节点未指定目标平台")
				}
			case "subworkflow":
				if strings.TrimSpace(tc.SubWorkflowID) == "" {
					addIssue("error", n.ID, -1, "子工作流节点未指定目标工作流 ID")
				}
			}
		}

		// Agent MCP bindings & provider validation
		if n.Type == "agent" {
			if vctx != nil && len(vctx.ProviderIDs) > 0 && n.Provider != "" &&
				(n.ModelOverride == nil || strings.TrimSpace(n.ModelOverride.BaseURL) == "") {
				if !vctx.ProviderIDs[n.Provider] {
					addIssue("warn", n.ID, -1, fmt.Sprintf("节点绑定的模型服务商 %q 不存在，运行时将回退或报错", n.Provider))
				}
			}
			for _, b := range n.MCPBindings {
				if vctx != nil && len(vctx.MCPServers) > 0 {
					enabled, exists := vctx.MCPServers[b.ServerID]
					if !exists {
						addIssue("warn", n.ID, -1, fmt.Sprintf("绑定的 MCP Server %q 不存在", b.ServerID))
					} else if !enabled {
						addIssue("warn", n.ID, -1, fmt.Sprintf("绑定的 MCP Server %q 未启用", b.ServerID))
					}
				}
			}
		}

		// Multi-branch cond checks
		if n.Type == "cond" {
			branchConnected := map[string]bool{}
			for _, e := range work.Edges {
				if e.From == n.ID {
					if e.Branch == "" {
						for _, br := range n.Branches {
							branchConnected[br.ID] = true
						}
					} else {
						branchConnected[e.Branch] = true
					}
				}
			}
			for _, br := range n.Branches {
				if !br.IsElse && len(br.Conditions) == 0 && strings.TrimSpace(br.RawExpr) == "" {
					addIssue("warn", n.ID, -1, fmt.Sprintf("条件分支「%s」未配置规则或表达式", br.Label))
				}
				if !branchConnected[br.ID] {
					addIssue("warn", n.ID, -1, fmt.Sprintf("条件分支「%s」尚未连线到下游节点", br.Label))
				}
			}
		}

		// Dangling variable reference checks across node text/bindings/rules
		anc := ancestorsOf(n.ID)
		checkRef := func(ref string) {
			segs := splitPathSegments(ref)
			if len(segs) == 0 {
				return
			}
			root := segs[0]
			if root == "prev" || root == "loop" || root == "input" || root == "inputs" ||
				root == "item" || root == "item_index" || root == "item_total" ||
				(n.ForEach != nil && n.ForEach.Enabled && root == n.ForEach.ItemVar) {
				return
			}
			if _, exists := nodeMap[root]; !exists {
				addIssue("warn", n.ID, -1, fmt.Sprintf("变量引用 {{%s}} 指向不存在的节点 %q", ref, root))
				return
			}
			if root != n.ID && !anc[root] {
				addIssue("warn", n.ID, -1, fmt.Sprintf("变量引用 {{%s}} 指向非上游节点 %q", ref, root))
			}
		}
		var texts []string
		texts = append(texts, n.Prompt, n.SystemPrompt, n.Expr)
		if n.ToolCfg != nil {
			texts = append(texts, n.ToolCfg.Command, n.ToolCfg.WorkDir, n.ToolCfg.URL, n.ToolCfg.Body,
				n.ToolCfg.SQL, n.ToolCfg.MCPArgsJSON, n.ToolCfg.ScriptArgs,
				n.ToolCfg.Prompt, n.ToolCfg.MotionPrompt, n.ToolCfg.FirstFrame, n.ToolCfg.LastFrame,
				n.ToolCfg.AudioPath, n.ToolCfg.CastRef, n.ToolCfg.StoryboardRef, n.ToolCfg.EditSpecRef,
				n.ToolCfg.MediaPath, n.ToolCfg.CoverPath, n.ToolCfg.Title, n.ToolCfg.Selector, n.ToolCfg.Value)
			texts = append(texts, n.ToolCfg.RefImages...)
		}
		if n.ForEach != nil && n.ForEach.Enabled {
			texts = append(texts, n.ForEach.ItemsExpr, n.ForEach.FilterExpr)
		}
		for _, t := range texts {
			for _, ref := range ExtractTemplateRefs(t) {
				checkRef(ref)
			}
		}
		for _, b := range n.Inputs {
			if b.Mode == "ref" && strings.TrimSpace(b.Ref) != "" {
				checkRef(b.Ref)
			}
		}
		for _, br := range n.Branches {
			for _, r := range br.Conditions {
				if strings.TrimSpace(r.LeftVar) != "" {
					checkRef(r.LeftVar)
				}
				if r.RightMode == "ref" && strings.TrimSpace(r.RightVal) != "" {
					checkRef(r.RightVal)
				}
			}
			for _, ref := range ExtractTemplateRefs(br.RawExpr) {
				checkRef(ref)
			}
		}
	}

	// 4. Loop edge checks
	for idx, e := range work.Edges {
		if !e.IsLoop() {
			continue
		}
		cfg := e.EffectiveLoopConfig()
		if cfg == nil {
			continue
		}
		if cfg.MaxIterations < 1 || cfg.MaxIterations > 50 {
			addIssue("warn", e.From, idx, fmt.Sprintf("循环最大次数 (%d) 超出推荐范围 1..50", cfg.MaxIterations))
		}
		fromNode := nodeMap[e.From]
		if cfg.Mode != "count" && len(cfg.Conditions) == 0 && strings.TrimSpace(cfg.RawExpr) == "" &&
			!(fromNode.Type == "cond" && e.Branch != "") {
			addIssue("warn", e.From, idx, "循环连线未配置退出/继续条件，运行时不会触发回环")
		}
		if cfg.OnMaxReached == "fallback" {
			hasFallback := false
			for _, oe := range outEdges[e.From] {
				if oe.Branch == "fallback" {
					hasFallback = true
					break
				}
			}
			if !hasFallback {
				addIssue("warn", e.From, idx, "循环超限策略设为 fallback，但未连接 fallback 兜底出边")
			}
		}

		// Check side-exit edges leaving loop subgraph S from interior nodes (X ∈ S, X != B).
		sub := computeLoopSubgraph(e.To, e.From, outEdges, inEdges)
		for x := range sub {
			if x == e.From {
				continue
			}
			for _, oe := range outEdges[x] {
				if !sub[oe.To] && oe.Branch != "error" && oe.Branch != "fallback" {
					addIssue("warn", x, idx, fmt.Sprintf("循环体内部节点 %q 存在直接离开循环体的侧向出边 (-> %s)，可能导致下游汇合异常", x, oe.To))
				}
			}
		}
	}

	return issues
}

// HasBlockingErrors returns true if issues contains any severity=="error" entry.
func HasBlockingErrors(issues []ValidationIssue) bool {
	for _, it := range issues {
		if it.Severity == "error" {
			return true
		}
	}
	return false
}

// AvailableVarsForNode returns grouped upstream variables for the Inspector's {x} Variable Picker.
func AvailableVarsForNode(wf *Workflow, nodeID string) []VarGroup {
	if wf == nil || nodeID == "" {
		return nil
	}
	nodeMap := make(map[string]Node, len(wf.Nodes))
	inEdges := make(map[string][]Edge, len(wf.Nodes))
	hasAnyLoop := false
	for _, n := range wf.Nodes {
		nodeMap[n.ID] = n
	}
	for _, e := range wf.Edges {
		if e.IsLoop() {
			hasAnyLoop = true
			continue
		}
		inEdges[e.To] = append(inEdges[e.To], e)
	}

	// Collect upstream ancestors in reverse-BFS order
	seen := map[string]bool{}
	var ordered []string
	q := []string{nodeID}
	for len(q) > 0 {
		cur := q[0]
		q = q[1:]
		for _, e := range inEdges[cur] {
			if !seen[e.From] {
				seen[e.From] = true
				ordered = append(ordered, e.From)
				q = append(q, e.From)
			}
		}
	}

	var groups []VarGroup
	// Direct predecessor alias group
	if len(inEdges[nodeID]) > 0 {
		groups = append(groups, VarGroup{
			GroupID: "prev",
			Title:   "直接上游 (prev)",
			Vars: []VarOption{
				{Path: "prev.output", Type: "string", Desc: "最近上游节点文本输出"},
				{Path: "prev.ok", Type: "boolean", Desc: "最近上游是否成功"},
				{Path: "prev.exitCode", Type: "number", Desc: "最近上游退出码"},
			},
		})
	}

	// Loop context group when workflow has any loop edge
	if hasAnyLoop {
		groups = append(groups, VarGroup{
			GroupID: "loop",
			Title:   "循环上下文 (loop)",
			Vars: []VarOption{
				{Path: "loop.index", Type: "number", Desc: "当前循环轮次 (从 1 开始)"},
				{Path: "loop.max", Type: "number", Desc: "最大循环次数"},
				{Path: "loop.prev_output", Type: "string", Desc: "上一轮末尾输出"},
				{Path: "loop.carry.feedback", Type: "string", Desc: "跨轮传递的反馈字段"},
			},
		})
	}

	for _, id := range ordered {
		n, ok := nodeMap[id]
		if !ok {
			continue
		}
		var vars []VarOption
		switch n.Type {
		case "trigger":
			for _, f := range n.InputSchema {
				if f.Name != "" {
					vars = append(vars, VarOption{Path: n.ID + "." + f.Name, Type: f.Type, Desc: f.Description})
				}
			}
			vars = append(vars,
				VarOption{Path: n.ID + ".brief", Type: "string", Desc: "触发任务简介"},
				VarOption{Path: n.ID + ".input", Type: "string", Desc: "用户输入的原始文本"},
			)
		case "agent":
			vars = append(vars,
				VarOption{Path: n.ID + ".output", Type: "string", Desc: "Agent 文本输出"},
				VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
			)
			for _, f := range n.OutputSchema {
				if f.Name != "" {
					vars = append(vars, VarOption{Path: n.ID + "." + f.Name, Type: f.Type, Desc: f.Description})
				}
			}
			if len(n.OutputSchema) > 0 {
				vars = append(vars, VarOption{Path: n.ID + ".json", Type: "object", Desc: "完整结构化 JSON"})
			}
		case "tool":
			kind := "shell"
			if n.ToolCfg != nil && n.ToolCfg.Kind != "" {
				kind = n.ToolCfg.Kind
			}
			switch kind {
			case "http":
				vars = append(vars,
					VarOption{Path: n.ID + ".statusCode", Type: "number", Desc: "HTTP 状态码"},
					VarOption{Path: n.ID + ".body", Type: "string", Desc: "响应体文本"},
					VarOption{Path: n.ID + ".json", Type: "object", Desc: "解析后的 JSON"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "2xx 成功标记"},
				)
			case "sql":
				vars = append(vars,
					VarOption{Path: n.ID + ".rows", Type: "array", Desc: "查询结果行数组"},
					VarOption{Path: n.ID + ".rowCount", Type: "number", Desc: "返回行数"},
					VarOption{Path: n.ID + ".columns", Type: "array", Desc: "列名列表"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			case "mcp":
				vars = append(vars,
					VarOption{Path: n.ID + ".result", Type: "object", Desc: "MCP 工具返回结构"},
					VarOption{Path: n.ID + ".text", Type: "string", Desc: "MCP 返回文本"},
					VarOption{Path: n.ID + ".isError", Type: "boolean", Desc: "MCP 错误标志"},
				)
			case "image_gen":
				vars = append(vars,
					VarOption{Path: n.ID + ".images", Type: "array", Desc: "生成的图片路径列表"},
					VarOption{Path: n.ID + ".coverPath", Type: "string", Desc: "主封面/首图路径"},
					VarOption{Path: n.ID + ".castPath", Type: "string", Desc: "角色定妆资产表路径"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			case "video_gen":
				vars = append(vars,
					VarOption{Path: n.ID + ".clips", Type: "array", Desc: "生成的视频片段路径列表"},
					VarOption{Path: n.ID + ".videoPath", Type: "string", Desc: "主视频片段路径"},
					VarOption{Path: n.ID + ".jobId", Type: "string", Desc: "异步视频生成任务 ID"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			case "tts_audio":
				vars = append(vars,
					VarOption{Path: n.ID + ".masterWav", Type: "string", Desc: "混音母带 WAV 路径"},
					VarOption{Path: n.ID + ".srtPath", Type: "string", Desc: "SRT 字幕文件路径"},
					VarOption{Path: n.ID + ".assPath", Type: "string", Desc: "ASS 花字字幕文件路径"},
					VarOption{Path: n.ID + ".durationSec", Type: "number", Desc: "总时长(秒)"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			case "video_edit":
				vars = append(vars,
					VarOption{Path: n.ID + ".videoPath", Type: "string", Desc: "成片 MP4 路径"},
					VarOption{Path: n.ID + ".draftDir", Type: "string", Desc: "剪映草稿工程目录"},
					VarOption{Path: n.ID + ".coverPath", Type: "string", Desc: "视频封面图路径"},
					VarOption{Path: n.ID + ".exitCode", Type: "number", Desc: "剪辑引擎退出码"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			case "platform_publish":
				vars = append(vars,
					VarOption{Path: n.ID + ".publishId", Type: "string", Desc: "平台草稿/发布 ID"},
					VarOption{Path: n.ID + ".publishUrl", Type: "string", Desc: "平台链接"},
					VarOption{Path: n.ID + ".status", Type: "string", Desc: "投递状态"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			case "browser":
				vars = append(vars,
					VarOption{Path: n.ID + ".data", Type: "object", Desc: "提取的页面/接口结构化数据"},
					VarOption{Path: n.ID + ".screenshotPath", Type: "string", Desc: "页面截图路径"},
					VarOption{Path: n.ID + ".url", Type: "string", Desc: "当前页面 URL"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			case "subworkflow":
				vars = append(vars,
					VarOption{Path: n.ID + ".output", Type: "string", Desc: "子工作流摘要输出"},
					VarOption{Path: n.ID + ".reportPath", Type: "string", Desc: "子工作流总报告路径"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			case "script":
				for _, f := range n.OutputSchema {
					if f.Name != "" {
						vars = append(vars, VarOption{Path: n.ID + "." + f.Name, Type: f.Type, Desc: f.Description})
					}
				}
				vars = append(vars,
					VarOption{Path: n.ID + ".json", Type: "object", Desc: "脚本输出 JSON"},
					VarOption{Path: n.ID + ".exitCode", Type: "number", Desc: "退出码"},
					VarOption{Path: n.ID + ".stdout", Type: "string", Desc: "标准输出"},
					VarOption{Path: n.ID + ".stderr", Type: "string", Desc: "标准错误"},
				)
			default:
				vars = append(vars,
					VarOption{Path: n.ID + ".exitCode", Type: "number", Desc: "退出码"},
					VarOption{Path: n.ID + ".stdout", Type: "string", Desc: "标准输出"},
					VarOption{Path: n.ID + ".stderr", Type: "string", Desc: "标准错误"},
					VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
				)
			}
		case "human":
			vars = append(vars,
				VarOption{Path: n.ID + ".input", Type: "string", Desc: "用户输入文本"},
				VarOption{Path: n.ID + ".feedback", Type: "string", Desc: "人工反馈 / 审批意见"},
				VarOption{Path: n.ID + ".approved", Type: "boolean", Desc: "是否批准通过"},
				VarOption{Path: n.ID + ".output", Type: "string", Desc: "节点摘要输出"},
			)
		default:
			vars = append(vars,
				VarOption{Path: n.ID + ".output", Type: "string", Desc: "节点输出"},
				VarOption{Path: n.ID + ".ok", Type: "boolean", Desc: "是否成功"},
			)
		}
		groups = append(groups, VarGroup{
			GroupID: n.ID,
			Title:   fmt.Sprintf("%s (%s)", n.Label, n.ID),
			Vars:    vars,
		})
	}
	return groups
}
