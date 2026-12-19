package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"omni/internal/computeruse"
	"omni/internal/policy"
)

// ToolSpec defines a schema for a built-in Omni Agent workspace tool (shared by OpenAI & Anthropic API drivers).
type ToolSpec struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// BuiltinTools returns the 6 native workspace tools available to API / Ollama Agents.
func BuiltinTools(readOnly bool) []ToolSpec {
	readTools := []ToolSpec{
		{
			Name:        "read_file",
			Description: "Read a file inside the workspace. Optionally specify 1-based start_line and end_line.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":       map[string]any{"type": "string", "description": "Workspace-relative file path"},
					"start_line": map[string]any{"type": "integer", "description": "Optional 1-based start line"},
					"end_line":   map[string]any{"type": "integer", "description": "Optional 1-based inclusive end line"},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "list_files",
			Description: "List files and directories under a workspace-relative path (max 200 entries, ignores .git and node_modules).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":      map[string]any{"type": "string", "description": "Workspace-relative directory path (empty for root)"},
					"max_depth": map[string]any{"type": "integer", "description": "Maximum traversal depth (default 3)"},
				},
			},
		},
		{
			Name:        "search_code",
			Description: "Search text or regex pattern across files in the workspace (returns up to 60 matching file:line snippets).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":      map[string]any{"type": "string", "description": "Substring or regular expression to search for"},
					"path":       map[string]any{"type": "string", "description": "Optional subdirectory to restrict search"},
					"is_regex":   map[string]any{"type": "boolean", "description": "Interpret query as Go regex"},
					"file_glob":  map[string]any{"type": "string", "description": "Optional filename suffix or glob (e.g. *.go, *.java)"},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "run_command",
			Description: "Run a shell command inside the workspace directory and capture stdout/stderr and exit code.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"command": map[string]any{"type": "string", "description": "Shell command to execute (sh -c)"},
					"cwd":     map[string]any{"type": "string", "description": "Optional workspace-relative working subdirectory"},
				},
				"required": []string{"command"},
			},
		},
		{
			Name:        "update_plan",
			Description: "Publish or update a structured step-by-step progress checklist shown in the chat UI for multi-step tasks (3+ steps). Always send the full ordered list.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"focus": map[string]any{"type": "string", "description": "Optional concise current-phase summary (3-8 words) shown below the checklist"},
					"steps": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"text":   map[string]any{"type": "string", "description": "Short imperative step title"},
								"status": map[string]any{"type": "string", "enum": []string{"todo", "active", "done", "skipped", "failed"}},
							},
							"required": []string{"text", "status"},
						},
					},
				},
				"required": []string{"steps"},
			},
		},
	}
	if readOnly {
		return append(readTools, MediaAndHTTPTools(true)...)
	}
	writeTools := []ToolSpec{
		{
			Name:        "edit_file",
			Description: "Replace an exact target snippet inside an existing workspace file. Prefer this over write_file for targeted changes.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":        map[string]any{"type": "string", "description": "Workspace-relative file path"},
					"old_text":    map[string]any{"type": "string", "description": "Exact existing text to replace"},
					"new_text":    map[string]any{"type": "string", "description": "Replacement text"},
					"replace_all": map[string]any{"type": "boolean", "description": "Replace all occurrences (default false)"},
				},
				"required": []string{"path", "old_text", "new_text"},
			},
		},
		{
			Name:        "write_file",
			Description: "Create or overwrite a workspace file with full contents (creates parent directories if needed).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Workspace-relative file path"},
					"content": map[string]any{"type": "string", "description": "Full file content"},
				},
				"required": []string{"path", "content"},
			},
		},
	}
	return append(append(readTools, writeTools...), MediaAndHTTPTools(false)...)
}

// ToolCall represents a single model-requested tool invocation.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string // JSON object string
}

// ToolExecResult is the structured result of executing a ToolCall.
type ToolExecResult struct {
	Output       string
	IsError      bool
	ItemKind     string // "explore" | "edit" | "cmd" | "computer"
	Title        string
	Path         string
	Added        int
	Removed      int
	ResultBadge  string
	ExploreItems []string
	// Optional multimodal / Computer Use attachment
	ImagePNG    []byte
	ImageBase64 string
	ImageWidth  int
	ImageHeight int
	LogicalW    float64
	LogicalH    float64
	ClickX      float64
	ClickY      float64
	HasClick    bool
	AppName     string
}

// ApprovalFunc blocks until the user approves/denies an action (or ctx cancels).
type ApprovalFunc func(ctx context.Context, approvalID string, action policy.Action, reason string) (policy.Decision, error)

// ToolExecutor runs built-in Omni workspace tools with strict path isolation and policy gating.
type ToolExecutor struct {
	Workdir     string
	InWorktree  bool
	Mode        policy.Mode
	Policy      *policy.Policy
	ExtraPATH   string
	Env         []string
	ThreadID    string
	ProviderID  string
	ComputerUse   *computeruse.Controller
	SubagentDepth int
	Subagents     []SubagentDef
	RunSubagent   SubagentRunnerFunc
	AllowedTools  []string
	ExternalTools []ExternalTool
	OnApprove     ApprovalFunc
	OnEvent       func(Event)

	// Cached latest desktop screenshot so follow-up click cards can overlay the click crosshair
	lastScreenPNG []byte
	lastScreenW   int
	lastScreenH   int
	lastLogicalW  float64
	lastLogicalH  float64
}

func (e *ToolExecutor) emit(ev Event) {
	if e.OnEvent != nil {
		if ev.ThreadID == "" {
			ev.ThreadID = e.ThreadID
		}
		e.OnEvent(ev)
	}
}

func (e *ToolExecutor) policyObj() *policy.Policy {
	if e.Policy != nil {
		return e.Policy
	}
	return policy.DefaultPolicy()
}

// resolveWorkspacePath resolves rel inside e.Workdir, blocking path traversal escapes.
func (e *ToolExecutor) resolveWorkspacePath(raw string, allowOutsideRead bool) (absPath, relPath string, err error) {
	raw = strings.TrimSpace(raw)
	if e.Workdir == "" {
		return "", "", fmt.Errorf("no active workspace directory configured")
	}
	rootAbs, err := filepath.Abs(e.Workdir)
	if err != nil {
		return "", "", err
	}
	if raw == "" || raw == "." {
		return rootAbs, ".", nil
	}
	var target string
	if filepath.IsAbs(raw) {
		target = filepath.Clean(raw)
	} else {
		target = filepath.Clean(filepath.Join(rootAbs, filepath.FromSlash(raw)))
	}
	rel, err := filepath.Rel(rootAbs, target)
	if err != nil {
		return "", "", err
	}
	if strings.HasPrefix(rel, "..") {
		if !allowOutsideRead {
			return "", "", fmt.Errorf("path %q escapes workspace root %q", raw, rootAbs)
		}
		return target, filepath.ToSlash(target), nil
	}
	return target, filepath.ToSlash(rel), nil
}

// checkGate runs policy.Decide and blocks for user approval if verdict.Ask is true.
func (e *ToolExecutor) checkGate(ctx context.Context, action policy.Action) (allowed bool, denyMsg string) {
	pol := e.policyObj()
	action.InWorktree = e.InWorktree
	v := pol.Decide(e.Mode, action)
	if v.Allow {
		return true, ""
	}
	if v.Deny {
		pol.RecordAudit(policy.AuditEntry{
			Thread:  e.ThreadID,
			Actor:   "agent:" + e.ProviderID,
			Action:  action.Kind.String(),
			Detail:  firstNonEmptyStr(action.RawCommand, action.Path),
			Verdict: "denied",
		})
		return false, "Policy denied: " + v.Reason
	}
	// v.Ask == true -> request approval
	if e.OnApprove == nil {
		return false, "Approval required (" + v.Reason + "), but no approval handler is attached"
	}
	apID := fmt.Sprintf("ap_%d", time.Now().UnixNano())
	dec, err := e.OnApprove(ctx, apID, action, v.Reason)
	if err != nil {
		return false, "Approval canceled: " + err.Error()
	}
	if dec.Approved {
		if dec.Always {
			e.Mode = policy.Auto
		}
		pol.RecordAudit(policy.AuditEntry{
			Thread:     e.ThreadID,
			Actor:      "agent:" + e.ProviderID,
			Action:     action.Kind.String(),
			Detail:     firstNonEmptyStr(action.RawCommand, action.Path),
			Verdict:    "approved",
			ApprovedBy: firstNonEmptyStr(dec.By, "local-user"),
		})
		return true, ""
	}
	pol.RecordAudit(policy.AuditEntry{
		Thread:     e.ThreadID,
		Actor:      "agent:" + e.ProviderID,
		Action:     action.Kind.String(),
		Detail:     firstNonEmptyStr(action.RawCommand, action.Path),
		Verdict:    "denied",
		ApprovedBy: firstNonEmptyStr(dec.By, "local-user"),
	})
	return false, "User rejected tool execution (" + firstNonEmptyStr(action.RawCommand, action.Path) + ")"
}

// FilterTools restricts specs to allowed names when allowed is non-empty.
func FilterTools(specs []ToolSpec, allowed []string) []ToolSpec {
	if len(allowed) == 0 {
		return specs
	}
	allowMap := make(map[string]bool, len(allowed))
	for _, a := range allowed {
		allowMap[strings.ToLower(strings.TrimSpace(a))] = true
	}
	out := make([]ToolSpec, 0, len(specs))
	for _, s := range specs {
		if allowMap[strings.ToLower(s.Name)] {
			out = append(out, s)
		}
	}
	return out
}

// Execute runs a single ToolCall, emits structured Omni UI events, and returns the tool result for the model.
func (e *ToolExecutor) Execute(ctx context.Context, call ToolCall) ToolExecResult {
	// Dispatch registered external tools (node-bound MCP tools or coordinator workflow tools)
	for _, ext := range e.ExternalTools {
		if ext.Spec.Name == call.Name && ext.Execute != nil {
			itemID := fmt.Sprintf("ext_%s_%d", call.Name, time.Now().UnixNano())
			e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "explore", Title: "调用外部工具: " + call.Name})
			out, err := ext.Execute(ctx, call.Arguments)
			if err != nil {
				e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: "外部工具失败: " + call.Name, Output: err.Error(), Result: "失败", ResultOK: false})
				return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "explore", Title: "外部工具失败: " + call.Name}
			}
			e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: "外部工具完成: " + call.Name, Output: out, Result: "成功", ResultOK: true})
			return ToolExecResult{Output: out, IsError: false, ItemKind: "explore", Title: "外部工具: " + call.Name}
		}
	}

	if len(e.AllowedTools) > 0 && call.Name != "dispatch_subagent" {
		allowed := false
		for _, a := range e.AllowedTools {
			if strings.EqualFold(a, call.Name) {
				allowed = true
				break
			}
		}
		if !allowed {
			return ToolExecResult{
				Output:   fmt.Sprintf("tool %q is not permitted for this subagent role", call.Name),
				IsError:  true,
				ItemKind: "explore",
				Title:    "工具受限: " + call.Name,
			}
		}
	}
	switch call.Name {
	case "dispatch_subagent":
		return e.execDispatchSubagent(ctx, call)
	case "update_plan", "update_steps":
		return e.execUpdatePlan(call)
	case "update_focus":
		return e.execUpdateFocus(call)
	case "read_file":
		return e.execReadFile(ctx, call)
	case "list_files":
		return e.execListFiles(ctx, call)
	case "search_code":
		return e.execSearchCode(ctx, call)
	case "edit_file":
		return e.execEditFile(ctx, call)
	case "write_file":
		return e.execWriteFile(ctx, call)
	case "run_command":
		return e.execRunCommand(ctx, call)
	case "http_request":
		return e.execHTTPRequest(ctx, call)
	case "ffmpeg_media":
		return e.execFFmpegMedia(ctx, call)
	case "check_ad_compliance":
		return e.execCheckAdCompliance(call)
	case "computer_screenshot":
		return e.execComputerScreenshot(ctx, call)
	case "computer_ui_tree":
		return e.execComputerUITree(ctx, call)
	case "computer_click":
		return e.execComputerClick(ctx, call)
	case "computer_type":
		return e.execComputerType(ctx, call)
	case "computer_key":
		return e.execComputerKey(ctx, call)
	case "computer_scroll":
		return e.execComputerScroll(ctx, call)
	case "computer_apps":
		return e.execComputerApps(ctx, call)
	default:
		return ToolExecResult{
			Output:   fmt.Sprintf("unknown tool %q", call.Name),
			IsError:  true,
			ItemKind: "explore",
			Title:    "未知工具 " + call.Name,
		}
	}
}

func (e *ToolExecutor) execReadFile(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Path      string `json:"path"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid arguments: " + err.Error(), IsError: true, ItemKind: "explore", Title: "read_file 参数错误"}
	}
	abs, rel, err := e.resolveWorkspacePath(args.Path, true)
	if err != nil {
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "explore", Title: "读取失败: " + args.Path}
	}
	if ok, msg := e.checkGate(ctx, policy.Action{Kind: policy.ReadFile, Path: rel}); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "explore", Title: "拒绝读取 " + rel}
	}
	itemID := "tool_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	label := rel
	if args.StartLine > 0 {
		if args.EndLine >= args.StartLine {
			label = fmt.Sprintf("%s:%d-%d", rel, args.StartLine, args.EndLine)
		} else {
			label = fmt.Sprintf("%s:%d+", rel, args.StartLine)
		}
	}
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "explore", Title: "读取 " + label, Items: []string{"读取 " + label}})

	data, err := os.ReadFile(abs)
	if err != nil {
		out := fmt.Sprintf("error reading %s: %v", rel, err)
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: "读取失败 " + rel, Items: []string{out}, ResultOK: false})
		return ToolExecResult{Output: out, IsError: true, ItemKind: "explore", Title: "读取失败 " + rel}
	}
	lines := strings.Split(string(data), "\n")
	start := 1
	if args.StartLine > 1 {
		start = args.StartLine
	}
	end := len(lines)
	if args.EndLine > 0 && args.EndLine < end {
		end = args.EndLine
	}
	if start > len(lines) {
		start = len(lines)
	}
	if end < start {
		end = start
	}
	// Cap output to 400 lines per read to protect context budget
	truncated := false
	if end-start+1 > 400 {
		end = start + 399
		truncated = true
	}
	var sb strings.Builder
	for i := start; i <= end; i++ {
		sb.WriteString(fmt.Sprintf("%4d | %s\n", i, lines[i-1]))
	}
	if truncated {
		sb.WriteString(fmt.Sprintf("... (truncated; file has %d total lines, request next range with start_line=%d)\n", len(lines), end+1))
	}
	summary := fmt.Sprintf("读取 %s（第 %d-%d 行，共 %d 行）", rel, start, end, len(lines))
	e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: "已读取 " + label, Items: []string{summary}, ResultOK: true})
	return ToolExecResult{Output: sb.String(), ItemKind: "explore", Title: "已读取 " + label, Path: rel, ExploreItems: []string{summary}}
}

func (e *ToolExecutor) execListFiles(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Path     string `json:"path"`
		MaxDepth int    `json:"max_depth"`
	}
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	if args.MaxDepth <= 0 {
		args.MaxDepth = 3
	}
	abs, rel, err := e.resolveWorkspacePath(args.Path, false)
	if err != nil {
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "explore", Title: "列出目录失败"}
	}
	itemID := "tool_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "explore", Title: "浏览目录 " + rel})

	skipDirs := map[string]bool{".git": true, "node_modules": true, "target": true, "dist": true, "build": true, ".idea": true, ".venv": true, "__pycache__": true}
	var entries []string
	_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || ctx.Err() != nil {
			return nil
		}
		if p == abs {
			return nil
		}
		r, _ := filepath.Rel(abs, p)
		r = filepath.ToSlash(r)
		depth := strings.Count(r, "/") + 1
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			if depth > args.MaxDepth {
				return filepath.SkipDir
			}
			entries = append(entries, r+"/")
		} else if depth <= args.MaxDepth {
			entries = append(entries, r)
		}
		if len(entries) >= 200 {
			return fs.SkipAll
		}
		return nil
	})
	sort.Strings(entries)
	out := strings.Join(entries, "\n")
	if out == "" {
		out = "(empty directory)"
	}
	title := fmt.Sprintf("浏览目录 %s（%d 项）", rel, len(entries))
	e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: title, Items: []string{title}, ResultOK: true})
	return ToolExecResult{Output: out, ItemKind: "explore", Title: title}
}

func (e *ToolExecutor) execSearchCode(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Query    string `json:"query"`
		Path     string `json:"path"`
		IsRegex  bool   `json:"is_regex"`
		FileGlob string `json:"file_glob"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil || strings.TrimSpace(args.Query) == "" {
		return ToolExecResult{Output: "query is required", IsError: true, ItemKind: "explore", Title: "搜索参数错误"}
	}
	abs, rel, err := e.resolveWorkspacePath(args.Path, false)
	if err != nil {
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "explore", Title: "搜索路径无效"}
	}
	var re *regexp.Regexp
	if args.IsRegex {
		re, err = regexp.Compile(args.Query)
		if err != nil {
			return ToolExecResult{Output: "invalid regex: " + err.Error(), IsError: true, ItemKind: "explore", Title: "正则无效"}
		}
	}
	itemID := "tool_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "explore", Title: fmt.Sprintf("搜索 %q", args.Query)})

	skipDirs := map[string]bool{".git": true, "node_modules": true, "target": true, "dist": true, "build": true, ".idea": true, "vendor": true, ".venv": true}
	lowerQ := strings.ToLower(args.Query)
	var matches []string
	_ = filepath.WalkDir(abs, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || ctx.Err() != nil {
			return nil
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if args.FileGlob != "" {
			if ok, _ := filepath.Match(args.FileGlob, d.Name()); !ok && !strings.HasSuffix(d.Name(), strings.TrimPrefix(args.FileGlob, "*")) {
				return nil
			}
		}
		info, err := d.Info()
		if err != nil || info.Size() > 512*1024 {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			return nil
		}
		frel, _ := filepath.Rel(e.Workdir, p)
		frel = filepath.ToSlash(frel)
		lines := strings.Split(string(data), "\n")
		for idx, ln := range lines {
			matched := false
			if re != nil {
				matched = re.MatchString(ln)
			} else {
				matched = strings.Contains(strings.ToLower(ln), lowerQ)
			}
			if matched {
				snippet := strings.TrimSpace(ln)
				if len(snippet) > 160 {
					snippet = snippet[:160] + "…"
				}
				matches = append(matches, fmt.Sprintf("%s:%d: %s", frel, idx+1, snippet))
				if len(matches) >= 60 {
					return fs.SkipAll
				}
			}
		}
		return nil
	})
	out := strings.Join(matches, "\n")
	if out == "" {
		out = fmt.Sprintf("no matches for %q under %s", args.Query, rel)
	}
	title := fmt.Sprintf("搜索 %q（%d 处命中）", args.Query, len(matches))
	preview := matches
	if len(preview) > 6 {
		preview = preview[:6]
	}
	e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: title, Items: preview, ResultOK: true})
	return ToolExecResult{Output: out, ItemKind: "explore", Title: title, ExploreItems: preview}
}

func (e *ToolExecutor) execEditFile(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Path       string `json:"path"`
		OldText    string `json:"old_text"`
		NewText    string `json:"new_text"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid edit_file arguments: " + err.Error(), IsError: true, ItemKind: "edit", Title: "编辑参数错误"}
	}
	abs, rel, err := e.resolveWorkspacePath(args.Path, false)
	if err != nil {
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "edit", Title: "路径越界: " + args.Path}
	}
	if ok, msg := e.checkGate(ctx, policy.Action{Kind: policy.WriteFile, Path: rel}); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "edit", Path: rel, Title: "拒绝编辑 " + rel}
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return ToolExecResult{Output: fmt.Sprintf("cannot read %s: %v", rel, err), IsError: true, ItemKind: "edit", Path: rel}
	}
	oldContent := string(data)
	if args.OldText == "" || !strings.Contains(oldContent, args.OldText) {
		return ToolExecResult{Output: fmt.Sprintf("old_text not found in %s; read the file first and match exact text", rel), IsError: true, ItemKind: "edit", Path: rel}
	}
	var newContent string
	if args.ReplaceAll {
		newContent = strings.ReplaceAll(oldContent, args.OldText, args.NewText)
	} else {
		newContent = strings.Replace(oldContent, args.OldText, args.NewText, 1)
	}
	if err := os.WriteFile(abs, []byte(newContent), 0o644); err != nil {
		return ToolExecResult{Output: fmt.Sprintf("failed writing %s: %v", rel, err), IsError: true, ItemKind: "edit", Path: rel}
	}
	added, removed := diffLineCounts(oldContent, newContent)
	itemID := "tool_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{
		Kind: EvItemCompleted, ItemID: itemID, ItemKind: "edit",
		Title: "已编辑 " + rel, Path: rel, Added: added, Removed: removed, ResultOK: true,
	})
	return ToolExecResult{
		Output:   fmt.Sprintf("edited %s (+%d -%d lines)", rel, added, removed),
		ItemKind: "edit", Title: "已编辑 " + rel, Path: rel, Added: added, Removed: removed,
	}
}

func (e *ToolExecutor) execWriteFile(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid write_file arguments: " + err.Error(), IsError: true, ItemKind: "edit"}
	}
	abs, rel, err := e.resolveWorkspacePath(args.Path, false)
	if err != nil {
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "edit"}
	}
	if ok, msg := e.checkGate(ctx, policy.Action{Kind: policy.WriteFile, Path: rel}); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "edit", Path: rel}
	}
	prevBytes, _ := os.ReadFile(abs)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "edit", Path: rel}
	}
	if err := os.WriteFile(abs, []byte(args.Content), 0o644); err != nil {
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "edit", Path: rel}
	}
	added, removed := diffLineCounts(string(prevBytes), args.Content)
	itemID := "tool_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{
		Kind: EvItemCompleted, ItemID: itemID, ItemKind: "edit",
		Title: "已写入 " + rel, Path: rel, Added: added, Removed: removed, ResultOK: true,
	})
	return ToolExecResult{
		Output:   fmt.Sprintf("wrote %s (+%d -%d lines)", rel, added, removed),
		ItemKind: "edit", Title: "已写入 " + rel, Path: rel, Added: added, Removed: removed,
	}
}

func (e *ToolExecutor) execRunCommand(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Command string `json:"command"`
		Cwd     string `json:"cwd"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil || strings.TrimSpace(args.Command) == "" {
		return ToolExecResult{Output: "command is required", IsError: true, ItemKind: "cmd"}
	}
	workDir := e.Workdir
	if strings.TrimSpace(args.Cwd) != "" {
		abs, _, err := e.resolveWorkspacePath(args.Cwd, false)
		if err != nil {
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		workDir = abs
	}
	if ok, msg := e.checkGate(ctx, policy.Action{Kind: policy.Exec, RawCommand: args.Command}); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "cmd", Title: args.Command}
	}
	itemID := "tool_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "cmd", Title: args.Command, Command: args.Command})

	cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(cctx, "cmd.exe", "/C", args.Command)
	} else {
		cmd = exec.CommandContext(cctx, "/bin/sh", "-c", args.Command)
	}
	configureProcessGroup(cmd)
	if workDir != "" {
		cmd.Dir = workDir
	}
	env := os.Environ()
	if e.ExtraPATH != "" {
		env = mergePathEnv(env, e.ExtraPATH)
	}
	if len(e.Env) > 0 {
		env = append(env, e.Env...)
	}
	cmd.Env = env

	start := time.Now()
	outBytes, err := cmd.CombinedOutput()
	elapsed := time.Since(start)
	outStr := string(outBytes)
	if len(outStr) > 16*1024 {
		outStr = outStr[:8*1024] + "\n... (output truncated) ...\n" + outStr[len(outStr)-8*1024:]
	}
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
			if outStr == "" {
				outStr = err.Error()
			}
		}
	}
	badge := fmt.Sprintf("退出码 %d · %.2fs", exitCode, elapsed.Seconds())
	e.emit(Event{
		Kind: EvItemCompleted, ItemID: itemID, ItemKind: "cmd",
		Title: args.Command, Command: args.Command,
		Output: outStr, Result: badge, ResultOK: exitCode == 0,
	})
	modelOut := fmt.Sprintf("exit_code=%d\n%s", exitCode, outStr)
	return ToolExecResult{
		Output: modelOut, IsError: exitCode != 0, ItemKind: "cmd",
		Title: args.Command, ResultBadge: badge,
	}
}

func diffLineCounts(oldStr, newStr string) (added, removed int) {
	oldLines := splitNonEmptyLines(oldStr)
	newLines := splitNonEmptyLines(newStr)
	freq := make(map[string]int, len(oldLines))
	for _, l := range oldLines {
		freq[l]++
	}
	common := 0
	for _, l := range newLines {
		if freq[l] > 0 {
			freq[l]--
			common++
		}
	}
	added = len(newLines) - common
	removed = len(oldLines) - common
	if added == 0 && removed == 0 && oldStr != newStr {
		added = 1
		removed = 1
	}
	return added, removed
}

func splitNonEmptyLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func (e *ToolExecutor) execUpdatePlan(call ToolCall) ToolExecResult {
	var raw map[string]any
	if err := json.Unmarshal([]byte(call.Arguments), &raw); err != nil {
		return ToolExecResult{Output: "invalid arguments: " + err.Error(), IsError: true, ItemKind: "plan", Title: "update_plan 参数错误"}
	}
	steps := parsePlanStepsFromMap(raw)
	if len(steps) == 0 {
		return ToolExecResult{Output: "steps must be a non-empty array", IsError: true, ItemKind: "plan", Title: "update_plan"}
	}
	done := 0
	for _, st := range steps {
		if st.Status == "done" {
			done++
		}
	}
	evKind := EvItemStarted
	if done == len(steps) {
		evKind = EvItemCompleted
	}
	focus := strings.TrimSpace(strField(raw, "focus", "status", "summary"))
	e.emit(Event{
		Kind:      evKind,
		ItemID:    "plan_" + firstNonEmptyStr(e.ThreadID, "turn"),
		ItemKind:  "plan",
		PlanSteps: steps,
		Focus:     focus,
		ResultOK:  true,
	})
	return ToolExecResult{
		Output:      fmt.Sprintf("Plan updated (%d/%d completed)", done, len(steps)),
		ItemKind:    "plan",
		Title:       fmt.Sprintf("步骤进度 (%d/%d)", done, len(steps)),
		ResultBadge: fmt.Sprintf("%d/%d", done, len(steps)),
	}
}

func (e *ToolExecutor) execUpdateFocus(call ToolCall) ToolExecResult {
	var raw map[string]any
	if err := json.Unmarshal([]byte(call.Arguments), &raw); err != nil {
		return ToolExecResult{Output: "invalid arguments: " + err.Error(), IsError: true, ItemKind: "focus"}
	}
	focus := strings.TrimSpace(strField(raw, "focus", "status", "message", "summary"))
	if focus != "" {
		e.emit(Event{Kind: EvFocusUpdated, Focus: focus, Title: focus})
	}
	return ToolExecResult{Output: "OK", ItemKind: "focus", Title: focus}
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func mergePathEnv(env []string, extraPATH string) []string {
	if extraPATH == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			found = true
			cur := strings.TrimPrefix(kv, "PATH=")
			out = append(out, "PATH="+extraPATH+string(os.PathListSeparator)+cur)
		} else {
			out = append(out, kv)
		}
	}
	if !found {
		out = append(out, "PATH="+extraPATH)
	}
	return out
}
