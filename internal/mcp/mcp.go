package mcp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"omni/internal/computeruse"
	"omni/internal/media"
	"omni/internal/policy"
)

// ToolSpec describes one of the Omni IDE & Computer Use MCP tools exposed to CLI Agents (§6.3).
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// OmniTools returns the official Omni IDE + Computer Use MCP tool schemas.
func OmniTools() []ToolSpec {
	return []ToolSpec{
		{
			Name:        "lsp_definition",
			Description: "查询指定文件与行列处符号的定义位置",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}, "line": map[string]any{"type": "integer"}, "column": map[string]any{"type": "integer"}}, "required": []string{"path", "line", "column"}},
		},
		{
			Name:        "find_usages",
			Description: "按实现/生产/测试/注释/字符串分类查找符号用法",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}, "line": map[string]any{"type": "integer"}, "column": map[string]any{"type": "integer"}}, "required": []string{"path", "line", "column"}},
		},
		{
			Name:        "run_config",
			Description: "运行或调试一个已有的运行配置，返回退出码和输出尾部。不能修改配置。",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}, "mode": map[string]any{"type": "string", "enum": []string{"run", "debug"}}, "timeoutSec": map[string]any{"type": "integer"}}, "required": []string{"name"}},
		},
		{
			Name:        "debug_state",
			Description: "读取当前调试会话的当前行、调用栈与局部变量快照",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "terminal_read",
			Description: "读取终端最近 N 行输出（最多 200 行）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"tab": map[string]any{"type": "string"}, "lines": map[string]any{"type": "integer"}}},
		},
		{
			Name:        "db_query",
			Description: "在只读事务中执行 SQL 查询（写语句受数据源策略与生产审批约束）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"datasource": map[string]any{"type": "string"}, "sql": map[string]any{"type": "string"}, "limit": map[string]any{"type": "integer"}}, "required": []string{"datasource", "sql"}},
		},
		{
			Name:        "http_send",
			Description: "在指定环境下发送 .http 文件中的某个命名请求（机密自动掩码）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"file": map[string]any{"type": "string"}, "request": map[string]any{"type": "string"}, "env": map[string]any{"type": "string"}}, "required": []string{"file", "request"}},
		},
		{
			Name:        "ssh_exec",
			Description: "在远程主机执行命令（受主机分组策略与生产只读白名单约束）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"host": map[string]any{"type": "string"}, "command": map[string]any{"type": "string"}}, "required": []string{"host", "command"}},
		},
		{
			Name:        "approve",
			Description: "Claude Code 权限回调工具：走 Omni 统一策略网关进行审批",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"tool_name": map[string]any{"type": "string"}, "input": map[string]any{"type": "object"}}, "required": []string{"tool_name"}},
		},
		// Computer Use MCP Tools (macOS native ScreenCaptureKit + AXUIElement + CGEvent)
		{
			Name:        "computer_screenshot",
			Description: "截取当前 macOS 桌面画面（受 Omni 敏感应用黑名单保护），返回 PNG 图像与逻辑坐标尺寸",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"max_dim": map[string]any{"type": "integer"}}},
		},
		{
			Name:        "computer_ui_tree",
			Description: "读取前台 macOS 应用的辅助功能（AXUIElement）交互控件树与精确坐标",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"max_depth": map[string]any{"type": "integer"}, "max_nodes": map[string]any{"type": "integer"}}},
		},
		{
			Name:        "computer_click",
			Description: "在指定逻辑坐标 (x, y) 执行鼠标点击、双击、右键、移动或拖拽",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "string", "enum": []string{"left", "right", "double", "move", "drag"}}, "x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}, "to_x": map[string]any{"type": "number"}, "to_y": map[string]any{"type": "number"}}, "required": []string{"x", "y"}},
		},
		{
			Name:        "computer_type",
			Description: "向当前聚焦控件安全输入文本（支持中英文）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}},
		},
		{
			Name:        "computer_key",
			Description: "发送按键或组合快捷键（如 return、escape、tab、cmd+l、cmd+c）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"combo": map[string]any{"type": "string"}}, "required": []string{"combo"}},
		},
		{
			Name:        "computer_scroll",
			Description: "在逻辑坐标 (x, y) 处滚动鼠标滚轮（dy<0 向下，dy>0 向上）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}, "dx": map[string]any{"type": "integer"}, "dy": map[string]any{"type": "integer"}}, "required": []string{"x", "y"}},
		},
		{
			Name:        "computer_apps",
			Description: "列出当前运行中的桌面应用，或按名称/Bundle ID 启动并激活应用",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"action": map[string]any{"type": "string", "enum": []string{"list", "open"}}, "name": map[string]any{"type": "string"}}},
		},
		// Short-drama media & e-commerce compliance MCP tools
		{
			Name:        "ffmpeg_probe",
			Description: "探测音视频文件的时长、分辨率、编码器与音轨元数据（基于 ffprobe）",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []string{"path"}},
		},
		{
			Name:        "ffmpeg_extract_frames",
			Description: "按帧率抽帧为 PNG 序列，便于多模态质检审片与人物一致性比对",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}, "out_dir": map[string]any{"type": "string"}, "fps": map[string]any{"type": "number"}, "max_frames": map[string]any{"type": "integer"}}, "required": []string{"path", "out_dir"}},
		},
		{
			Name:        "check_ad_compliance",
			Description: "按中国广告法及电商/短视频平台规则检测文案中的违禁词与极限词",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}},
		},
	}
}

// ServeStdio runs the JSON-RPC 2.0 MCP server on stdin/stdout for `omni mcp` (§4.20).
func ServeStdio(in io.Reader, out io.Writer) error {
	ctrl := computeruse.NewController(nil, computeruse.LoadConfig(), nil)
	return ServeStdioWithController(in, out, ctrl)
}

// ServeStdioWithController runs the MCP stdio server backed by an explicit Computer Use Controller (for testing).
func ServeStdioWithController(in io.Reader, out io.Writer, ctrl *computeruse.Controller) error {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		var req struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      any             `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}
		switch req.Method {
		case "initialize":
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{
					"protocolVersion": "2024-11-05",
					"serverInfo":      map[string]any{"name": "omni-mcp", "version": "0.2.0"},
					"capabilities":    map[string]any{"tools": map[string]any{}},
				},
			})
		case "notifications/initialized":
			// Standard MCP client notification; no response required.
		case "tools/list":
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{"tools": OmniTools()},
			})
		case "tools/call":
			result := handleToolCall(context.Background(), ctrl, req.Params)
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result":  result,
			})
		}
	}
	return sc.Err()
}

func mcpTextResult(text string, isErr bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isErr,
	}
}

func handleToolCall(ctx context.Context, ctrl *computeruse.Controller, rawParams json.RawMessage) map[string]any {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(rawParams, &p); err != nil {
		return mcpTextResult("invalid tools/call params: "+err.Error(), true)
	}
	if strings.HasPrefix(p.Name, "computer_") {
		return handleComputerUseTool(ctx, ctrl, p.Name, p.Arguments)
	}
	switch p.Name {
	case "ffmpeg_probe":
		var args struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil || strings.TrimSpace(args.Path) == "" {
			return mcpTextResult("ffmpeg_probe: path is required", true)
		}
		info, err := media.FFmpegProbe(ctx, args.Path)
		if err != nil {
			return mcpTextResult("ffmpeg_probe failed: "+err.Error(), true)
		}
		b, _ := json.Marshal(info)
		return mcpTextResult(string(b), false)
	case "ffmpeg_extract_frames":
		var args struct {
			Path      string  `json:"path"`
			OutDir    string  `json:"out_dir"`
			FPS       float64 `json:"fps"`
			MaxFrames int     `json:"max_frames"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil || strings.TrimSpace(args.Path) == "" || strings.TrimSpace(args.OutDir) == "" {
			return mcpTextResult("ffmpeg_extract_frames: path and out_dir are required", true)
		}
		frames, err := media.FFmpegExtractFrames(ctx, args.Path, args.OutDir, args.FPS, args.MaxFrames)
		if err != nil {
			return mcpTextResult("ffmpeg_extract_frames failed: "+err.Error(), true)
		}
		b, _ := json.Marshal(map[string]any{"frames": frames, "count": len(frames)})
		return mcpTextResult(string(b), false)
	case "check_ad_compliance":
		var args struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return mcpTextResult("check_ad_compliance: invalid arguments: "+err.Error(), true)
		}
		hits := policy.CheckBannedAdWords(args.Text, nil)
		b, _ := json.Marshal(map[string]any{"passed": len(hits) == 0, "hits": hits, "count": len(hits)})
		return mcpTextResult(string(b), false)
	}
	return mcpTextResult(fmt.Sprintf("omni mcp dispatched (%s)", p.Name), false)
}

func handleComputerUseTool(ctx context.Context, ctrl *computeruse.Controller, name string, rawArgs json.RawMessage) map[string]any {
	if ctrl == nil {
		return mcpTextResult("Computer Use controller unavailable", true)
	}
	// Reload latest config from disk when running standalone CLI `omni mcp` (respecting Settings toggle!)
	cfg := ctrl.Config()
	if !cfg.Enabled {
		// Check disk in case the user toggled it on in Omni Settings after CLI started
		diskCfg := computeruse.LoadConfig()
		if diskCfg.Enabled {
			ctrl.SetConfig(diskCfg)
			cfg = diskCfg
		}
	}
	if !cfg.Enabled {
		return mcpTextResult("Omni Computer Use is currently disabled. Enable it in Omni Settings > Agent > Computer Use.", true)
	}

	switch name {
	case "computer_screenshot":
		var args struct {
			MaxDim int `json:"max_dim"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		res, err := ctrl.Screenshot(ctx, "mcp", args.MaxDim)
		if err != nil {
			return mcpTextResult("computer_screenshot failed: "+err.Error(), true)
		}
		b64 := res.Base64
		if b64 == "" && len(res.PNG) > 0 {
			b64 = base64.StdEncoding.EncodeToString(res.PNG)
		}
		txt := fmt.Sprintf("Screenshot %dx%d px (logical %.0fx%.0f, scale %.2f). Frontmost app: %s (%s) window=%q.",
			res.Width, res.Height, res.LogicalWidth, res.LogicalHeight, res.Scale, res.AppName, res.BundleID, res.WindowTitle)
		content := []map[string]any{{"type": "text", "text": txt}}
		if b64 != "" {
			content = append(content, map[string]any{
				"type":     "image",
				"data":     b64,
				"mimeType": "image/png",
			})
		}
		return map[string]any{"content": content, "isError": false}

	case "computer_ui_tree":
		var args struct {
			MaxDepth int `json:"max_depth"`
			MaxNodes int `json:"max_nodes"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		res, err := ctrl.UITree(ctx, "mcp", args.MaxDepth, args.MaxNodes)
		if err != nil {
			return mcpTextResult("computer_ui_tree failed: "+err.Error(), true)
		}
		return mcpTextResult(computeruse.FormatUITreeCompact(res), false)

	case "computer_click":
		var args struct {
			Action string  `json:"action"`
			X      float64 `json:"x"`
			Y      float64 `json:"y"`
			ToX    float64 `json:"to_x"`
			ToY    float64 `json:"to_y"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpTextResult("invalid computer_click arguments: "+err.Error(), true)
		}
		info, err := ctrl.Click(ctx, "mcp", computeruse.ClickRequest{
			Action: args.Action, X: args.X, Y: args.Y, ToX: args.ToX, ToY: args.ToY,
		})
		if err != nil {
			return mcpTextResult("computer_click failed: "+err.Error(), true)
		}
		return mcpTextResult(fmt.Sprintf("Clicked %s at (%.1f, %.1f) in %s", args.Action, args.X, args.Y, info.AppName), false)

	case "computer_type":
		var args struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpTextResult("invalid computer_type arguments: "+err.Error(), true)
		}
		info, err := ctrl.TypeText(ctx, "mcp", args.Text)
		if err != nil {
			return mcpTextResult("computer_type failed: "+err.Error(), true)
		}
		return mcpTextResult(fmt.Sprintf("Typed %d characters into %s", len([]rune(args.Text)), info.AppName), false)

	case "computer_key":
		var args struct {
			Combo string `json:"combo"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil || strings.TrimSpace(args.Combo) == "" {
			return mcpTextResult("invalid computer_key arguments: combo is required", true)
		}
		info, err := ctrl.Key(ctx, "mcp", args.Combo)
		if err != nil {
			return mcpTextResult("computer_key failed: "+err.Error(), true)
		}
		return mcpTextResult(fmt.Sprintf("Sent key %q to %s", args.Combo, info.AppName), false)

	case "computer_scroll":
		var args struct {
			X  float64 `json:"x"`
			Y  float64 `json:"y"`
			DX int     `json:"dx"`
			DY int     `json:"dy"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpTextResult("invalid computer_scroll arguments: "+err.Error(), true)
		}
		info, err := ctrl.Scroll(ctx, "mcp", computeruse.ScrollRequest{X: args.X, Y: args.Y, DX: args.DX, DY: args.DY})
		if err != nil {
			return mcpTextResult("computer_scroll failed: "+err.Error(), true)
		}
		return mcpTextResult(fmt.Sprintf("Scrolled (dx=%d, dy=%d) at (%.0f, %.0f) in %s", args.DX, args.DY, args.X, args.Y, info.AppName), false)

	case "computer_apps":
		var args struct {
			Action string `json:"action"`
			Name   string `json:"name"`
		}
		_ = json.Unmarshal(rawArgs, &args)
		if strings.EqualFold(args.Action, "open") {
			app, err := ctrl.OpenApp(ctx, "mcp", args.Name)
			if err != nil {
				return mcpTextResult("computer_apps open failed: "+err.Error(), true)
			}
			return mcpTextResult(fmt.Sprintf("Activated %s (%s, pid=%d)", app.Name, app.BundleID, app.PID), false)
		}
		apps, err := ctrl.ListApps(ctx, "mcp")
		if err != nil {
			return mcpTextResult("computer_apps list failed: "+err.Error(), true)
		}
		b, _ := json.Marshal(apps)
		return mcpTextResult(string(b), false)

	default:
		return mcpTextResult("unknown computer use tool: "+name, true)
	}
}
