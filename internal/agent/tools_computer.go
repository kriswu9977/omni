package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"omni/internal/computeruse"
	"omni/internal/policy"
)

// ComputerUseTools returns the 7 macOS desktop observation and control tools
// exposed to both API / Ollama Agents and `omni mcp`.
func ComputerUseTools(readOnly bool) []ToolSpec {
	readTools := []ToolSpec{
		{
			Name:        "computer_screenshot",
			Description: "Capture a PNG screenshot of the current macOS desktop. Returns logical screen dimensions, frontmost app info, and the image for visual inspection.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"max_dim": map[string]any{"type": "integer", "description": "Optional max image dimension in pixels (default 1280)"},
				},
			},
		},
		{
			Name:        "computer_ui_tree",
			Description: "Inspect the macOS Accessibility (AXUIElement) tree of the frontmost application window to locate buttons, text fields, labels, and their exact logical (x, y, w, h) coordinates.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"max_depth": map[string]any{"type": "integer", "description": "Optional max tree depth (default 6, max 10)"},
					"max_nodes": map[string]any{"type": "integer", "description": "Optional max returned nodes (default 220, max 500)"},
				},
			},
		},
		{
			Name:        "computer_apps",
			Description: "List running macOS GUI applications, or activate/launch an application by name or bundle ID (opening/activating requires write permission).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "enum": []string{"list", "open"}, "description": "list running apps or open/activate an app (default list)"},
					"name":   map[string]any{"type": "string", "description": "Application name (e.g. Safari, Chrome, Notes) or bundle ID when action=open"},
				},
			},
		},
	}
	if readOnly {
		return readTools
	}
	actTools := []ToolSpec{
		{
			Name:        "computer_click",
			Description: "Perform a mouse action at logical screen coordinates (x, y): left click, right click, double click, move, or drag to (to_x, to_y).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "enum": []string{"left", "right", "double", "move", "drag"}, "description": "Mouse action type (default left)"},
					"x":      map[string]any{"type": "number", "description": "Logical X coordinate on screen"},
					"y":      map[string]any{"type": "number", "description": "Logical Y coordinate on screen"},
					"to_x":   map[string]any{"type": "number", "description": "Target X coordinate when action=drag"},
					"to_y":   map[string]any{"type": "number", "description": "Target Y coordinate when action=drag"},
				},
				"required": []string{"x", "y"},
			},
		},
		{
			Name:        "computer_type",
			Description: "Type text into the currently focused macOS input element (supports ASCII, Unicode, and CJK safely).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text": map[string]any{"type": "string", "description": "Text to input"},
				},
				"required": []string{"text"},
			},
		},
		{
			Name:        "computer_key",
			Description: "Press a key or keyboard shortcut combination such as return, escape, tab, backspace, up, down, cmd+l, cmd+c, cmd+v, cmd+shift+s.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"combo": map[string]any{"type": "string", "description": "Key name or modifier+key combination"},
				},
				"required": []string{"combo"},
			},
		},
		{
			Name:        "computer_scroll",
			Description: "Scroll the mouse wheel at logical coordinates (x, y). Positive dy scrolls up, negative dy scrolls down.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"x":  map[string]any{"type": "number", "description": "Logical X coordinate"},
					"y":  map[string]any{"type": "number", "description": "Logical Y coordinate"},
					"dx": map[string]any{"type": "integer", "description": "Horizontal scroll lines"},
					"dy": map[string]any{"type": "integer", "description": "Vertical scroll lines (negative = scroll down)"},
				},
				"required": []string{"x", "y"},
			},
		},
	}
	return append(readTools, actTools...)
}

// AppendComputerUsePrompt appends desktop-automation best practices to the system prompt.
func AppendComputerUsePrompt(base string, readOnly bool) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(base, "\n"))
	b.WriteString("\n\n<computer_use>\n")
	b.WriteString("Computer Use is enabled for this session. You can observe the macOS desktop with computer_screenshot, computer_ui_tree, and computer_apps")
	if readOnly {
		b.WriteString(" (read-only mode: do not attempt clicks, typing, or key presses).\n")
	} else {
		b.WriteString(", and interact using computer_click, computer_type, computer_key, and computer_scroll.\n")
		b.WriteString("- Prefer calling computer_ui_tree + computer_screenshot first so coordinates are exact.\n")
		b.WriteString("- Always pass logical screen coordinates (within logicalWidth × logicalHeight returned by computer_screenshot or AX element bounds).\n")
		b.WriteString("- Respect sensitive application blocks (e.g. 1Password, Keychain Access, System Settings) and never attempt to bypass them.\n")
	}
	b.WriteString("</computer_use>\n")
	return b.String()
}

func (e *ToolExecutor) checkComputerGate(ctx context.Context, kind policy.ActionKind, detail string) (bool, string) {
	if e.ComputerUse == nil {
		return false, "Computer Use is disabled for this session. Enable it in Settings > Agent > Computer Use."
	}
	cfg := e.ComputerUse.Config()
	// Optional strict mode: force approval prompt on every write action even in Auto mode
	if kind == policy.ComputerAct && cfg.RequireApprovalForAct && e.Mode != policy.ReadOnly {
		if e.OnApprove == nil {
			return false, "Computer Use write action requires manual approval"
		}
		action := policy.Action{Kind: kind, RawCommand: detail}
		apID := fmt.Sprintf("ap_%d", time.Now().UnixNano())
		dec, err := e.OnApprove(ctx, apID, action, "桌面操控写操作已启用「每次确认」保护")
		if err != nil {
			return false, "Approval canceled: " + err.Error()
		}
		if !dec.Approved {
			return false, "User rejected desktop action (" + detail + ")"
		}
		return true, ""
	}
	return e.checkGate(ctx, policy.Action{Kind: kind, RawCommand: detail})
}

func (e *ToolExecutor) execComputerScreenshot(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		MaxDim int `json:"max_dim"`
	}
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	if ok, msg := e.checkComputerGate(ctx, policy.ComputerRead, "computer_screenshot"); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "computer", Title: "截屏被拒绝"}
	}
	itemID := "cu_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "computer", Title: "截取桌面画面…"})

	res, err := e.ComputerUse.Screenshot(ctx, e.ThreadID, args.MaxDim)
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: "截屏失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: "screenshot failed: " + err.Error(), IsError: true, ItemKind: "computer", Title: "截屏失败"}
	}

	b64 := res.Base64
	if b64 == "" && len(res.PNG) > 0 {
		b64 = base64.StdEncoding.EncodeToString(res.PNG)
	}
	e.lastScreenPNG = res.PNG
	e.lastScreenW = res.Width
	e.lastScreenH = res.Height
	e.lastLogicalW = res.LogicalWidth
	e.lastLogicalH = res.LogicalHeight

	title := "截取桌面画面"
	if res.AppName != "" {
		title = "截取画面 · " + res.AppName
	}
	summary := fmt.Sprintf("Captured desktop screenshot (%dx%d px, logical %.0fx%.0f, scale %.2f). Frontmost app: %s (%s) window=%q.",
		res.Width, res.Height, res.LogicalWidth, res.LogicalHeight, res.Scale, res.AppName, res.BundleID, res.WindowTitle)
	e.emit(Event{
		Kind:        EvItemCompleted,
		ItemID:      itemID,
		ItemKind:    "computer",
		Title:       title,
		Output:      summary,
		Result:      fmt.Sprintf("%.0f×%.0f", res.LogicalWidth, res.LogicalHeight),
		ResultOK:    true,
		ImagePNG:    res.PNG,
		ImageWidth:  res.Width,
		ImageHeight: res.Height,
		LogicalW:    res.LogicalWidth,
		LogicalH:    res.LogicalHeight,
		AppName:     res.AppName,
	})
	return ToolExecResult{
		Output:      summary,
		ItemKind:    "computer",
		Title:       title,
		ImagePNG:    res.PNG,
		ImageBase64: b64,
		ImageWidth:  res.Width,
		ImageHeight: res.Height,
		LogicalW:    res.LogicalWidth,
		LogicalH:    res.LogicalHeight,
		AppName:     res.AppName,
	}
}

func (e *ToolExecutor) execComputerUITree(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		MaxDepth int `json:"max_depth"`
		MaxNodes int `json:"max_nodes"`
	}
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	if ok, msg := e.checkComputerGate(ctx, policy.ComputerRead, "computer_ui_tree"); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "computer", Title: "读取 UI 树被拒绝"}
	}
	itemID := "cu_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "computer", Title: "读取前台窗口 UI 控件树…"})

	res, err := e.ComputerUse.UITree(ctx, e.ThreadID, args.MaxDepth, args.MaxNodes)
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: "读取 UI 树失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: "ui_tree failed: " + err.Error(), IsError: true, ItemKind: "computer", Title: "读取 UI 树失败"}
	}
	compact := computeruse.FormatUITreeCompact(res)
	title := "读取 UI 树"
	if res.AppName != "" {
		title = "UI 树 · " + res.AppName
	}
	e.emit(Event{
		Kind:     EvItemCompleted,
		ItemID:   itemID,
		ItemKind: "computer",
		Title:    title,
		Output:   compact,
		Result:   fmt.Sprintf("%d 控件", res.NodeCount),
		ResultOK: true,
		AppName:  res.AppName,
	})
	return ToolExecResult{Output: compact, ItemKind: "computer", Title: title, AppName: res.AppName}
}

func (e *ToolExecutor) execComputerClick(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Action string  `json:"action"`
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
		ToX    float64 `json:"to_x"`
		ToY    float64 `json:"to_y"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid computer_click arguments: " + err.Error(), IsError: true, ItemKind: "computer", Title: "点击参数错误"}
	}
	if args.Action == "" {
		args.Action = "left"
	}
	detail := fmt.Sprintf("computer_click %s (%.0f, %.0f)", args.Action, args.X, args.Y)
	if ok, msg := e.checkComputerGate(ctx, policy.ComputerAct, detail); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "computer", Title: "拒绝点击操作"}
	}
	itemID := "cu_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	title := fmt.Sprintf("鼠标 %s (%.0f, %.0f)", args.Action, args.X, args.Y)
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "computer", Title: title})

	info, err := e.ComputerUse.Click(ctx, e.ThreadID, computeruse.ClickRequest{
		Action: args.Action,
		X:      args.X,
		Y:      args.Y,
		ToX:    args.ToX,
		ToY:    args.ToY,
	})
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: title + " 失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: "click failed: " + err.Error(), IsError: true, ItemKind: "computer", Title: title + " 失败"}
	}
	out := fmt.Sprintf("Performed mouse %s at (%.1f, %.1f) in %s.", args.Action, args.X, args.Y, firstNonEmptyStr(info.AppName, "desktop"))
	e.emit(Event{
		Kind:        EvItemCompleted,
		ItemID:      itemID,
		ItemKind:    "computer",
		Title:       title,
		Output:      out,
		Result:      firstNonEmptyStr(info.AppName, "完成"),
		ResultOK:    true,
		ImagePNG:    e.lastScreenPNG,
		ImageWidth:  e.lastScreenW,
		ImageHeight: e.lastScreenH,
		LogicalW:    e.lastLogicalW,
		LogicalH:    e.lastLogicalH,
		ClickX:      args.X,
		ClickY:      args.Y,
		HasClick:    true,
		AppName:     info.AppName,
	})
	return ToolExecResult{
		Output:   out,
		ItemKind: "computer",
		Title:    title,
		ClickX:   args.X,
		ClickY:   args.Y,
		HasClick: true,
		AppName:  info.AppName,
	}
}

func (e *ToolExecutor) execComputerType(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid computer_type arguments: " + err.Error(), IsError: true, ItemKind: "computer", Title: "输入参数错误"}
	}
	preview := args.Text
	if len([]rune(preview)) > 28 {
		preview = string([]rune(preview)[:28]) + "…"
	}
	detail := fmt.Sprintf("computer_type %q", preview)
	if ok, msg := e.checkComputerGate(ctx, policy.ComputerAct, detail); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "computer", Title: "拒绝输入文本"}
	}
	itemID := "cu_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	title := fmt.Sprintf("输入文本 %q", preview)
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "computer", Title: title})

	info, err := e.ComputerUse.TypeText(ctx, e.ThreadID, args.Text)
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: "输入文本失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: "type failed: " + err.Error(), IsError: true, ItemKind: "computer", Title: "输入文本失败"}
	}
	out := fmt.Sprintf("Typed %d characters into %s.", len([]rune(args.Text)), firstNonEmptyStr(info.AppName, "desktop"))
	e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: title, Output: out, Result: firstNonEmptyStr(info.AppName, "完成"), ResultOK: true, AppName: info.AppName})
	return ToolExecResult{Output: out, ItemKind: "computer", Title: title, AppName: info.AppName}
}

func (e *ToolExecutor) execComputerKey(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Combo string `json:"combo"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil || strings.TrimSpace(args.Combo) == "" {
		return ToolExecResult{Output: "invalid computer_key arguments: combo is required", IsError: true, ItemKind: "computer", Title: "按键参数错误"}
	}
	detail := "computer_key " + args.Combo
	if ok, msg := e.checkComputerGate(ctx, policy.ComputerAct, detail); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "computer", Title: "拒绝发送按键"}
	}
	itemID := "cu_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	title := "发送按键 " + args.Combo
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "computer", Title: title})

	info, err := e.ComputerUse.Key(ctx, e.ThreadID, args.Combo)
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: title + " 失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: "key failed: " + err.Error(), IsError: true, ItemKind: "computer", Title: title + " 失败"}
	}
	out := fmt.Sprintf("Sent key combo %q to %s.", args.Combo, firstNonEmptyStr(info.AppName, "desktop"))
	e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: title, Output: out, Result: firstNonEmptyStr(info.AppName, "完成"), ResultOK: true, AppName: info.AppName})
	return ToolExecResult{Output: out, ItemKind: "computer", Title: title, AppName: info.AppName}
}

func (e *ToolExecutor) execComputerScroll(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		X  float64 `json:"x"`
		Y  float64 `json:"y"`
		DX int     `json:"dx"`
		DY int     `json:"dy"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid computer_scroll arguments: " + err.Error(), IsError: true, ItemKind: "computer", Title: "滚动参数错误"}
	}
	detail := fmt.Sprintf("computer_scroll (%.0f, %.0f) dx=%d dy=%d", args.X, args.Y, args.DX, args.DY)
	if ok, msg := e.checkComputerGate(ctx, policy.ComputerAct, detail); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "computer", Title: "拒绝滚动操作"}
	}
	itemID := "cu_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	title := fmt.Sprintf("滚动画面 (dx=%d, dy=%d)", args.DX, args.DY)
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "computer", Title: title})

	info, err := e.ComputerUse.Scroll(ctx, e.ThreadID, computeruse.ScrollRequest{X: args.X, Y: args.Y, DX: args.DX, DY: args.DY})
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: "滚动失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: "scroll failed: " + err.Error(), IsError: true, ItemKind: "computer", Title: "滚动失败"}
	}
	out := fmt.Sprintf("Scrolled (dx=%d, dy=%d) at (%.0f, %.0f) in %s.", args.DX, args.DY, args.X, args.Y, firstNonEmptyStr(info.AppName, "desktop"))
	e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: title, Output: out, Result: firstNonEmptyStr(info.AppName, "完成"), ResultOK: true, AppName: info.AppName})
	return ToolExecResult{Output: out, ItemKind: "computer", Title: title, AppName: info.AppName}
}

func (e *ToolExecutor) execComputerApps(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Action string `json:"action"`
		Name   string `json:"name"`
	}
	_ = json.Unmarshal([]byte(call.Arguments), &args)
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}
	itemID := "cu_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))

	if action == "open" {
		detail := "computer_apps open " + args.Name
		if ok, msg := e.checkComputerGate(ctx, policy.ComputerAct, detail); !ok {
			return ToolExecResult{Output: msg, IsError: true, ItemKind: "computer", Title: "拒绝打开应用"}
		}
		title := "打开应用 · " + args.Name
		e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "computer", Title: title})
		app, err := e.ComputerUse.OpenApp(ctx, e.ThreadID, args.Name)
		if err != nil {
			e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: title + " 失败", Output: err.Error(), Result: "失败", ResultOK: false})
			return ToolExecResult{Output: "open_app failed: " + err.Error(), IsError: true, ItemKind: "computer", Title: title + " 失败"}
		}
		out := fmt.Sprintf("Activated app %s (%s, pid=%d).", app.Name, app.BundleID, app.PID)
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: title, Output: out, Result: "已激活", ResultOK: true, AppName: app.Name})
		return ToolExecResult{Output: out, ItemKind: "computer", Title: title, AppName: app.Name}
	}

	if ok, msg := e.checkComputerGate(ctx, policy.ComputerRead, "computer_apps list"); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "computer", Title: "拒绝读取应用列表"}
	}
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "computer", Title: "读取运行中的应用列表…"})
	apps, err := e.ComputerUse.ListApps(ctx, e.ThreadID)
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: "读取应用列表失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: "list_apps failed: " + err.Error(), IsError: true, ItemKind: "computer", Title: "读取应用列表失败"}
	}
	b, _ := json.Marshal(apps)
	e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "computer", Title: "运行中的应用列表", Output: string(b), Result: fmt.Sprintf("%d 个应用", len(apps)), ResultOK: true})
	return ToolExecResult{Output: string(b), ItemKind: "computer", Title: "运行中的应用列表"}
}
