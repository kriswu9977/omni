package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"omni/internal/policy"
	"omni/internal/store"
)

// SubagentDef defines a specialized Claude-style subagent profile (built-in or discovered
// from .omni/agents/*.md, .claude/agents/*.md, or ~/.omni/agents/*.md).
type SubagentDef struct {
	Name         string      `json:"name"`
	DisplayName  string      `json:"displayName"`
	Description  string      `json:"description"`
	Icon         string      `json:"icon"`
	Color        string      `json:"color"`
	SystemPrompt string      `json:"systemPrompt"`
	Model        string      `json:"model,omitempty"`
	Tools        []string    `json:"tools,omitempty"`
	Permission   policy.Mode `json:"permission,omitempty"`
	ReadOnly     bool        `json:"readOnly"`
	MaxSteps     int         `json:"maxSteps"`
	Source       string      `json:"source"` // "builtin" | "user" | "project"
	FilePath     string      `json:"filePath,omitempty"`
}

// SubagentRequest describes one subagent dispatch requested by a parent Agent or `/subagent` command.
type SubagentRequest struct {
	ParentThreadID string
	CallID         string
	AgentID        string // empty for fresh subagent, or prior SubagentID when resuming
	SubagentType   string
	Description    string
	Prompt         string
	Model          string
	Def            SubagentDef
	Depth          int
}

// SubagentResult summarizes a completed subagent execution returned to the parent Agent.
type SubagentResult struct {
	AgentID       string
	ChildThreadID string
	SubagentType  string
	Description   string
	Summary       string
	Steps         int
	ToolCalls     int
	DurationSec   float64
	InputTok      int64
	OutputTok     int64
	Status        string // "done" | "failed" | "canceled"
	Error         string
}

// SubagentRunnerFunc executes an isolated subagent session and links it to Omni's child thread UI.
type SubagentRunnerFunc func(ctx context.Context, req SubagentRequest) (SubagentResult, error)

// BuiltinSubagents returns Omni's 4 Claude Code–inspired built-in subagent profiles.
func BuiltinSubagents() []SubagentDef {
	return []SubagentDef{
		{
			Name:        "explore",
			DisplayName: "代码库探索专家 (Explore)",
			Description: "Fast, read-only codebase researcher for finding files, tracing symbols, answering architecture questions without polluting the main context.",
			Icon:        "search",
			Color:       "#3fb6c8",
			ReadOnly:    true,
			Permission:  policy.ReadOnly,
			MaxSteps:    10,
			Tools:       []string{"read_file", "list_files", "search_code", "run_command"},
			Source:      "builtin",
			SystemPrompt: "You are a specialized Explore subagent. Operate in STRICT READ-ONLY mode. " +
				"Rapidly search files, symbols, and call chains using list_files, search_code, and read_file. " +
				"Return a concise, evidence-backed summary citing exact file paths and line numbers for the parent agent.",
		},
		{
			Name:        "plan",
			DisplayName: "架构规划专家 (Plan)",
			Description: "Read-only software architect that inspects dependencies and produces a step-by-step implementation design, file list, and risk analysis.",
			Icon:        "map",
			Color:       "#a98bff",
			ReadOnly:    true,
			Permission:  policy.ReadOnly,
			MaxSteps:    10,
			Tools:       []string{"read_file", "list_files", "search_code"},
			Source:      "builtin",
			SystemPrompt: "You are a specialized Architecture & Planning subagent. Do NOT edit files. " +
				"Analyze the codebase thoroughly and deliver a numbered, concrete implementation plan covering target files, interfaces, edge cases, and verification tests.",
		},
		{
			Name:        "general",
			DisplayName: "通用执行子代理 (General)",
			Description: "Full-capability autonomous worker for implementing isolated modules, refactoring, running builds/tests, or executing multi-step tasks.",
			Icon:        "bot",
			Color:       "#6f8cff",
			ReadOnly:    false,
			Permission:  policy.Auto,
			MaxSteps:    12,
			Source:      "builtin",
			SystemPrompt: "You are an autonomous General-Purpose subagent dispatched by a parent coordinator. " +
				"Complete the assigned subtask thoroughly, verify your changes with targeted tests or commands, and report exact files changed and verification outcomes.",
		},
		{
			Name:        "review",
			DisplayName: "代码审查与测试专家 (Review)",
			Description: "Code reviewer and QA specialist that audits diffs, edge cases, concurrency bugs, security risks, and test coverage.",
			Icon:        "scan-search",
			Color:       "#4cc38a",
			ReadOnly:    true,
			Permission:  policy.ReadOnly,
			MaxSteps:    10,
			Tools:       []string{"read_file", "list_files", "search_code", "run_command"},
			Source:      "builtin",
			SystemPrompt: "You are a rigorous Code Review & QA subagent. Audit the requested files or git diff for correctness bugs, race conditions, security flaws, and missing test coverage. " +
				"Group findings by severity (Critical / Warning / Suggestion) with exact file:line citations.",
		},
		// Domain Built-in Subagents for Multi-Platform Short Drama & Self-Operated E-Commerce
		{
			Name:        "drama-producer",
			DisplayName: "短剧总策划 (Drama Producer)",
			Description: "Designs serialized vertical short-drama worldbuilding, 3-second opening hooks, cliffhanger pacing, and structured cast/scene bibles.",
			Icon:        "clapperboard",
			Color:       "#f08c4a",
			ReadOnly:    false,
			Permission:  policy.Auto,
			MaxSteps:    10,
			Tools:       []string{"read_file", "write_file", "edit_file", "list_files"},
			Source:      "builtin",
			SystemPrompt: "You are a Chief Short-Drama Producer specializing in 9:16 vertical micro-dramas (Douyin/Hongguo/TikTok). " +
				"Ensure strong 3-second hooks, beat reversals every 15 seconds, persistent episode memory continuity, and structured JSON cast/scene schemas.",
		},
		{
			Name:        "character-designer",
			DisplayName: "角色美术与定妆师 (Character Designer)",
			Description: "Creates locked character turnaround anchors (face, hair, wardrobe variants, visual seeds, voice IDs) and scene lighting sheets for visual consistency.",
			Icon:        "user-round",
			Color:       "#f59e0b",
			ReadOnly:    false,
			Permission:  policy.Auto,
			MaxSteps:    10,
			Tools:       []string{"read_file", "write_file", "edit_file"},
			Source:      "builtin",
			SystemPrompt: "You are a Character Art Director for AI short dramas. Produce strict English appearance anchor prompts, wardrobe variant maps, fixed seeds, and character voice profiles in structured JSON so downstream image/video generators keep character faces 100% consistent across shots.",
		},
		{
			Name:        "video-editor",
			DisplayName: "视频剪辑与成片师 (Video Editor)",
			Description: "Controls FFmpeg multi-track editing, audio ducking, ASS pop subtitles, frame extraction, and JianyingPro draft assembly.",
			Icon:        "scissors",
			Color:       "#ec4899",
			ReadOnly:    false,
			Permission:  policy.Auto,
			MaxSteps:    12,
			Tools:       []string{"read_file", "write_file", "run_command", "ffmpeg_media"},
			Source:      "builtin",
			SystemPrompt: "You are a Short-Drama & E-Commerce Video Editor. Use ffmpeg_media and structured timeline manifests to assemble tight pacing, clean cuts/transitions, ducked BGM + SFX mixes, and Douyin/Reels safe-zone captions.",
		},
		{
			Name:        "media-qa",
			DisplayName: "音画一致性审片专家 (Media QA)",
			Description: "Audits generated keyframes, video frames, and audio/SRT alignment against locked character reference sheets and outputs shot-level reroll lists.",
			Icon:        "eye",
			Color:       "#06b6d4",
			ReadOnly:    true,
			Permission:  policy.ReadOnly,
			MaxSteps:    8,
			Tools:       []string{"read_file", "list_files", "ffmpeg_media", "check_ad_compliance"},
			Source:      "builtin",
			SystemPrompt: "You are a Multimodal Media QA Director. Inspect generated storyboard assets and extracted frames against locked character sheets, verify lip-sync/subtitle timing and platform compliance, and emit structured JSON with score (0-100) and exact failed_shot_ids to reroll.",
		},
		{
			Name:        "ecom-selector",
			DisplayName: "电商选品与毛利分析师 (E-Com Selector)",
			Description: "Analyzes multi-platform bestseller rankings, negative-review pain points, 1688 sourcing costs, and net margin viability.",
			Icon:        "trending-up",
			Color:       "#10b981",
			ReadOnly:    false,
			Permission:  policy.Auto,
			MaxSteps:    10,
			Tools:       []string{"read_file", "write_file", "http_request", "run_command"},
			Source:      "builtin",
			SystemPrompt: "You are a Data-Driven E-Commerce Product Selection Analyst. Compare competitor pricing, review complaints, 1688 COGS, platform commissions, shipping, and return rates to output high-margin product selection reports.",
		},
		{
			Name:        "ecom-operator",
			DisplayName: "多平台店铺运营专家 (E-Com Operator)",
			Description: "Executes SKU listing preparation, SEO titles, inventory/price monitoring, ad ROI diagnostics, and customer service drafting under strict financial guardrails.",
			Icon:        "shopping-bag",
			Color:       "#8b5cf6",
			ReadOnly:    false,
			Permission:  policy.Auto,
			MaxSteps:    12,
			Tools:       []string{"read_file", "write_file", "http_request", "check_ad_compliance"},
			Source:      "builtin",
			SystemPrompt: "You are a Multi-Platform Self-Operated E-Commerce Operator (Doudian/Taobao/PDD/Xiaohongshu/Shopify/TikTok Shop). Always verify floor prices, check Advertising Law banned words via check_ad_compliance, and never auto-execute price cuts, refunds, or ad budget hikes above guardrail limits without human approval.",
		},
		{
			Name:        "compliance-auditor",
			DisplayName: "广告法与平台合规专员 (Compliance)",
			Description: "Checks e-commerce listings, ad creatives, and short-drama scripts for Advertising Law violations, prohibited superlatives, and platform copyright risks.",
			Icon:        "shield-check",
			Color:       "#ef4444",
			ReadOnly:    true,
			Permission:  policy.ReadOnly,
			MaxSteps:    8,
			Tools:       []string{"read_file", "check_ad_compliance"},
			Source:      "builtin",
			SystemPrompt: "You are a strict Content & E-Commerce Compliance Auditor. Always invoke check_ad_compliance on titles, scripts, and product claims, flag every prohibited superlative or medical/absolute claim, and return safe compliant rewrites.",
		},
	}
}

// DiscoverSubagents loads built-in subagents merged with user (~/.omni/agents, ~/.claude/agents)
// and project (<workDir>/.claude/agents, <workDir>/.omni/agents) Markdown definitions.
// Project definitions override user definitions, which override built-ins of the same name.
func DiscoverSubagents(workDir string) []SubagentDef {
	byName := map[string]SubagentDef{}
	order := []string{}
	upsert := func(d SubagentDef) {
		key := strings.ToLower(strings.TrimSpace(d.Name))
		if key == "" {
			return
		}
		d.Name = key
		if _, exists := byName[key]; !exists {
			order = append(order, key)
		}
		byName[key] = d
	}

	for _, b := range BuiltinSubagents() {
		upsert(b)
	}

	loadDir := func(dir, source string) {
		if dir == "" {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		var names []string
		for _, de := range entries {
			if !de.IsDir() && strings.HasSuffix(strings.ToLower(de.Name()), ".md") {
				names = append(names, de.Name())
			}
		}
		sort.Strings(names)
		for _, fname := range names {
			full := filepath.Join(dir, fname)
			raw, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			if def, ok := ParseSubagentMarkdown(string(raw), full, source); ok {
				upsert(def)
			}
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		loadDir(filepath.Join(home, ".claude", "agents"), "user")
	}
	loadDir(store.UserAgentsDir(), "user")

	if strings.TrimSpace(workDir) != "" {
		loadDir(filepath.Join(workDir, ".claude", "agents"), "project")
		loadDir(filepath.Join(workDir, ".omni", "agents"), "project")
	}

	out := make([]SubagentDef, 0, len(order))
	for _, k := range order {
		out = append(out, byName[k])
	}
	return out
}

// ParseSubagentMarkdown parses a Claude Code / Omni subagent Markdown file with YAML frontmatter.
func ParseSubagentMarkdown(raw, filePath, source string) (SubagentDef, bool) {
	text := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if text == "" {
		return SubagentDef{}, false
	}

	var fm struct {
		Name           string `yaml:"name"`
		DisplayName    string `yaml:"display_name"`
		Description    string `yaml:"description"`
		Model          string `yaml:"model"`
		Tools          any    `yaml:"tools"`
		Permission     string `yaml:"permission"`
		PermissionMode string `yaml:"permissionMode"`
		ReadOnly       bool   `yaml:"readonly"`
		MaxTurns       int    `yaml:"max_turns"`
		MaxSteps       int    `yaml:"maxSteps"`
		Icon           string `yaml:"icon"`
		Color          string `yaml:"color"`
	}
	body := text
	if strings.HasPrefix(text, "---\n") {
		rest := text[4:]
		if idx := strings.Index(rest, "\n---"); idx >= 0 {
			yamlBlock := rest[:idx]
			body = strings.TrimSpace(rest[idx+4:])
			_ = yaml.Unmarshal([]byte(yamlBlock), &fm)
		}
	}

	name := strings.TrimSpace(fm.Name)
	if name == "" && filePath != "" {
		base := filepath.Base(filePath)
		name = strings.TrimSuffix(base, filepath.Ext(base))
	}
	if name == "" {
		return SubagentDef{}, false
	}

	var tools []string
	switch tv := fm.Tools.(type) {
	case string:
		for _, part := range strings.Split(tv, ",") {
			if p := normalizeToolAlias(part); p != "" {
				tools = append(tools, p)
			}
		}
	case []any:
		for _, item := range tv {
			if p := normalizeToolAlias(fmt.Sprint(item)); p != "" {
				tools = append(tools, p)
			}
		}
	}

	permStr := strings.ToLower(strings.TrimSpace(firstNonEmptyStr(fm.Permission, fm.PermissionMode)))
	var perm policy.Mode
	readOnly := fm.ReadOnly
	switch permStr {
	case "ro", "readonly", "read-only", "plan":
		perm = policy.ReadOnly
		readOnly = true
	case "ask":
		perm = policy.AskMode
	case "full", "bypasspermissions":
		perm = policy.FullAccess
	case "auto", "acceptedits":
		perm = policy.Auto
	}

	maxSteps := fm.MaxSteps
	if maxSteps <= 0 {
		maxSteps = fm.MaxTurns
	}
	if maxSteps <= 0 {
		maxSteps = 10
	}
	icon := firstNonEmptyStr(fm.Icon, "users")
	color := firstNonEmptyStr(fm.Color, "#6f8cff")
	disp := firstNonEmptyStr(fm.DisplayName, name)
	desc := firstNonEmptyStr(strings.TrimSpace(fm.Description), "Custom subagent "+name)

	return SubagentDef{
		Name:         strings.ToLower(name),
		DisplayName:  disp,
		Description:  desc,
		Icon:         icon,
		Color:        color,
		SystemPrompt: body,
		Model:        strings.TrimSpace(fm.Model),
		Tools:        tools,
		Permission:   perm,
		ReadOnly:     readOnly,
		MaxSteps:     maxSteps,
		Source:       source,
		FilePath:     filePath,
	}, true
}

// normalizeToolAlias maps Claude Code capitalized tool names (Read, Grep, Glob, Bash, Edit, Write)
// to Omni's native tool names so .claude/agents/*.md files work seamlessly out of the box!
func normalizeToolAlias(raw string) string {
	t := strings.ToLower(strings.TrimSpace(raw))
	switch t {
	case "read", "read_file":
		return "read_file"
	case "glob", "ls", "list_files":
		return "list_files"
	case "grep", "search", "search_code":
		return "search_code"
	case "edit", "edit_file":
		return "edit_file"
	case "write", "write_file":
		return "write_file"
	case "bash", "shell", "run_command":
		return "run_command"
	default:
		return t
	}
}

// SaveCustomSubagent writes a Claude-compatible YAML frontmatter Markdown subagent file into baseDir.
func SaveCustomSubagent(baseDir string, def SubagentDef) (string, error) {
	slug := sanitizeSubagentSlug(def.Name)
	if slug == "" {
		return "", fmt.Errorf("子代理名称不能为空")
	}
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("name: " + slug + "\n")
	if def.DisplayName != "" && def.DisplayName != slug {
		sb.WriteString("display_name: " + strconv.Quote(def.DisplayName) + "\n")
	}
	if def.Description != "" {
		sb.WriteString("description: " + strconv.Quote(def.Description) + "\n")
	}
	if def.Model != "" {
		sb.WriteString("model: " + strconv.Quote(def.Model) + "\n")
	}
	if len(def.Tools) > 0 {
		sb.WriteString("tools: " + strings.Join(def.Tools, ", ") + "\n")
	}
	if def.ReadOnly {
		sb.WriteString("readonly: true\n")
	}
	if def.Permission != "" {
		sb.WriteString("permission: " + string(def.Permission) + "\n")
	}
	if def.MaxSteps > 0 {
		sb.WriteString(fmt.Sprintf("max_turns: %d\n", def.MaxSteps))
	}
	if def.Icon != "" {
		sb.WriteString("icon: " + def.Icon + "\n")
	}
	if def.Color != "" {
		sb.WriteString("color: " + strconv.Quote(def.Color) + "\n")
	}
	sb.WriteString("---\n\n")
	sb.WriteString(strings.TrimSpace(def.SystemPrompt))
	sb.WriteString("\n")

	outPath := filepath.Join(baseDir, slug+".md")
	if err := os.WriteFile(outPath, []byte(sb.String()), 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

func sanitizeSubagentSlug(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}

// FindSubagentDef locates a SubagentDef by name (falling back to "general" if unknown).
func FindSubagentDef(defs []SubagentDef, name string) (SubagentDef, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, d := range defs {
		if strings.EqualFold(d.Name, want) {
			return d, true
		}
	}
	for _, d := range BuiltinSubagents() {
		if strings.EqualFold(d.Name, want) {
			return d, true
		}
	}
	return BuiltinSubagents()[2], false // fallback: general
}

// DispatchSubagentTool builds the Claude Code–style `dispatch_subagent` tool schema dynamically
// listing all available built-in and custom subagents.
func DispatchSubagentTool(defs []SubagentDef) ToolSpec {
	if len(defs) == 0 {
		defs = BuiltinSubagents()
	}
	var desc strings.Builder
	desc.WriteString("Dispatch an isolated specialist subagent to handle a self-contained subtask in its own clean context window (modeled after Claude Code's Agent tool). ")
	desc.WriteString("You may emit multiple dispatch_subagent calls in the same turn to run independent subtasks IN PARALLEL. Available subagent_type options:\n")
	enumVals := make([]string, 0, len(defs))
	for _, d := range defs {
		enumVals = append(enumVals, d.Name)
		roTag := ""
		if d.ReadOnly {
			roTag = " [read-only]"
		}
		desc.WriteString(fmt.Sprintf("- %s%s: %s\n", d.Name, roTag, d.Description))
	}
	return ToolSpec{
		Name:        "dispatch_subagent",
		Description: desc.String(),
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"subagent_type": map[string]any{
					"type":        "string",
					"enum":        enumVals,
					"description": "Specialist subagent profile to launch (e.g. explore, plan, general, review, or custom)",
				},
				"description": map[string]any{
					"type":        "string",
					"description": "Concise 3-8 word title summarizing the subtask (displayed on the UI progress card)",
				},
				"prompt": map[string]any{
					"type":        "string",
					"description": "Complete, self-contained instructions and expected output format for the subagent",
				},
				"model": map[string]any{
					"type":        "string",
					"description": "Optional model ID override for this subagent (omit to inherit parent model)",
				},
				"resume_agent_id": map[string]any{
					"type":        "string",
					"description": "Optional agent_id returned by a previous dispatch_subagent call to resume that subagent with full prior context",
				},
			},
			"required": []string{"subagent_type", "description", "prompt"},
		},
	}
}

// AppendSubagentPrompt guides the parent Agent on effective Claude Code–style subagent delegation.
func AppendSubagentPrompt(base string, defs []SubagentDef) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(base, "\n"))
	b.WriteString("\n\n<subagents>\n")
	b.WriteString("You can delegate complex, parallelizable, or high-context subtasks using `dispatch_subagent`.\n")
	b.WriteString("- Use `explore` for fast read-only codebase research so bulky file reads stay out of the main context.\n")
	b.WriteString("- Use `plan` for architecture design and `review` for rigorous diff/test audits.\n")
	b.WriteString("- Use `general` for isolated implementation or verification tasks.\n")
	b.WriteString("- When subtasks are independent, call `dispatch_subagent` multiple times in the SAME response — Omni executes them in parallel.\n")
	b.WriteString("- Pass `resume_agent_id` to continue an earlier subagent with its conversation history intact.\n")
	if len(defs) > 4 {
		var custom []string
		for _, d := range defs {
			if d.Source != "builtin" {
				custom = append(custom, d.Name+" ("+d.Description+")")
			}
		}
		if len(custom) > 0 {
			b.WriteString("- Custom workspace/user subagents available: " + strings.Join(custom, "; ") + "\n")
		}
	}
	b.WriteString("</subagents>\n")
	return b.String()
}

func (e *ToolExecutor) execDispatchSubagent(ctx context.Context, call ToolCall) ToolExecResult {
	if e.SubagentDepth >= 1 {
		return ToolExecResult{
			Output:   "Subagents cannot recursively dispatch further subagents (max nesting depth = 1). Complete the task directly and report back to the parent agent.",
			IsError:  true,
			ItemKind: "subagent",
			Title:    "子代理递归受限",
		}
	}
	if e.RunSubagent == nil {
		return ToolExecResult{
			Output:   "Subagent dispatcher is not attached to this session.",
			IsError:  true,
			ItemKind: "subagent",
			Title:    "子代理调度未就绪",
		}
	}
	var args struct {
		SubagentType  string `json:"subagent_type"`
		Description   string `json:"description"`
		Prompt        string `json:"prompt"`
		Model         string `json:"model"`
		ResumeAgentID string `json:"resume_agent_id"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid dispatch_subagent arguments: " + err.Error(), IsError: true, ItemKind: "subagent", Title: "子代理参数错误"}
	}
	if strings.TrimSpace(args.Prompt) == "" {
		return ToolExecResult{Output: "dispatch_subagent requires a non-empty prompt", IsError: true, ItemKind: "subagent", Title: "缺少子代理任务描述"}
	}
	def, _ := FindSubagentDef(e.Subagents, args.SubagentType)
	desc := strings.TrimSpace(args.Description)
	if desc == "" {
		desc = def.DisplayName
	}
	agentID := strings.TrimSpace(args.ResumeAgentID)
	if agentID == "" {
		agentID = fmt.Sprintf("sub_%d", time.Now().UnixNano()%1_000_000_000)
	}
	itemID := "sub_" + firstNonEmptyStr(call.ID, agentID)

	e.emit(Event{
		Kind:           EvItemStarted,
		ItemID:         itemID,
		ItemKind:       "subagent",
		Title:          desc,
		SubagentID:     agentID,
		SubagentType:   def.Name,
		SubagentStatus: "running",
	})

	started := time.Now()
	res, err := e.RunSubagent(ctx, SubagentRequest{
		ParentThreadID: e.ThreadID,
		CallID:         itemID,
		AgentID:        agentID,
		SubagentType:   def.Name,
		Description:    desc,
		Prompt:         args.Prompt,
		Model:          strings.TrimSpace(args.Model),
		Def:            def,
		Depth:          e.SubagentDepth + 1,
	})
	elapsed := time.Since(started).Seconds()
	if res.DurationSec == 0 {
		res.DurationSec = elapsed
	}
	if res.AgentID == "" {
		res.AgentID = agentID
	}
	if err != nil {
		status := "failed"
		if ctx.Err() != nil {
			status = "canceled"
		}
		e.emit(Event{
			Kind:           EvItemCompleted,
			ItemID:         itemID,
			ItemKind:       "subagent",
			Title:          desc,
			Output:         err.Error(),
			Result:         "失败",
			ResultOK:       false,
			SubagentID:     res.AgentID,
			SubagentType:   def.Name,
			ChildThreadID:  res.ChildThreadID,
			SubagentSteps:  res.Steps,
			SubagentTools:  res.ToolCalls,
			SubagentStatus: status,
			DurationSec:    res.DurationSec,
		})
		return ToolExecResult{
			Output:   fmt.Sprintf("Subagent %s (%s) failed: %v", def.Name, res.AgentID, err),
			IsError:  true,
			ItemKind: "subagent",
			Title:    desc,
		}
	}

	badge := fmt.Sprintf("%.1fs · %d 工具", res.DurationSec, res.ToolCalls)
	e.emit(Event{
		Kind:           EvItemCompleted,
		ItemID:         itemID,
		ItemKind:       "subagent",
		Title:          desc,
		Output:         res.Summary,
		Result:         badge,
		ResultOK:       res.Status != "failed" && res.Status != "canceled",
		SubagentID:     res.AgentID,
		SubagentType:   def.Name,
		ChildThreadID:  res.ChildThreadID,
		SubagentSteps:  res.Steps,
		SubagentTools:  res.ToolCalls,
		SubagentStatus: firstNonEmptyStr(res.Status, "done"),
		DurationSec:    res.DurationSec,
		InputTok:       res.InputTok,
		OutputTok:      res.OutputTok,
	})

	payload := fmt.Sprintf("<subagent_result agent_id=%q type=%q status=%q steps=%d tools=%d duration=%.1fs>\n%s\n</subagent_result>",
		res.AgentID, def.Name, firstNonEmptyStr(res.Status, "done"), res.Steps, res.ToolCalls, res.DurationSec, strings.TrimSpace(res.Summary))
	return ToolExecResult{
		Output:   payload,
		IsError:  res.Status == "failed",
		ItemKind: "subagent",
		Title:    desc,
	}
}
