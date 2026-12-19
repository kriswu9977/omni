package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"omni/internal/media"
	"omni/internal/policy"
)

// MediaAndHTTPTools returns built-in HTTP, FFmpeg editing, and Advertising Law compliance tools
// available to Workflow and Thread Agents.
func MediaAndHTTPTools(readOnly bool) []ToolSpec {
	tools := []ToolSpec{
		{
			Name:        "http_request",
			Description: "Perform a bounded HTTP/HTTPS request (GET/POST/PUT/DELETE) to call external APIs, webhooks, or platform endpoints.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"method":  map[string]any{"type": "string", "enum": []string{"GET", "POST", "PUT", "DELETE"}, "description": "HTTP method (default GET)"},
					"url":     map[string]any{"type": "string", "description": "Target HTTP or HTTPS URL"},
					"headers": map[string]any{"type": "object", "description": "Optional HTTP headers map"},
					"body":    map[string]any{"type": "string", "description": "Optional request body string"},
				},
				"required": []string{"url"},
			},
		},
		{
			Name:        "ffmpeg_media",
			Description: "Cross-platform FFmpeg & Jianying editing toolkit: probe media metadata, extract frames for visual QA, render motion shot clips, or export JianyingPro draft projects.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"op":           map[string]any{"type": "string", "enum": []string{"probe", "extract_frames", "render_clip", "check_ffmpeg"}, "description": "Media operation to run"},
					"input_path":   map[string]any{"type": "string", "description": "Input video/image file path"},
					"output_path":  map[string]any{"type": "string", "description": "Output file or directory path"},
					"interval_sec": map[string]any{"type": "number", "description": "Frame extraction interval in seconds (default 2.0)"},
					"max_frames":   map[string]any{"type": "integer", "description": "Max frames to extract (default 8)"},
					"camera_move":  map[string]any{"type": "string", "description": "zoom_in | zoom_out | pan_left | pan_right"},
					"duration_sec": map[string]any{"type": "number", "description": "Clip duration in seconds"},
				},
				"required": []string{"op"},
			},
		},
		{
			Name:        "check_ad_compliance",
			Description: "Scan e-commerce product titles, descriptions, or short-drama copy against Chinese Advertising Law superlatives and prohibited claims.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text":        map[string]any{"type": "string", "description": "Copy text to inspect"},
					"extra_words": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional custom banned words"},
				},
				"required": []string{"text"},
			},
		},
	}
	if readOnly {
		// In read-only mode, expose check_ad_compliance and read-only ffmpeg probe/check + GET http_request
		return tools
	}
	return tools
}

// NormalizeNodeTools maps Workflow UI tool pill labels (e.g. "读文件", "写文件", "HTTP", "剪辑")
// into canonical ToolExecutor AllowedTools names so per-node tool restrictions are enforced at runtime.
func NormalizeNodeTools(labels []string) []string {
	if len(labels) == 0 {
		return nil
	}
	seen := map[string]bool{}
	add := func(names ...string) {
		for _, n := range names {
			seen[n] = true
		}
	}
	// Always allow plan progress reporting
	add("update_plan", "update_focus")
	for _, raw := range labels {
		l := strings.ToLower(strings.TrimSpace(raw))
		switch l {
		case "读文件", "read", "read_file":
			add("read_file", "list_files")
		case "写文件", "write", "write_file", "edit", "edit_file":
			add("write_file", "edit_file")
		case "搜索", "search", "search_code", "grep":
			add("search_code", "list_files")
		case "shell", "bash", "run_command", "git":
			add("run_command")
		case "http", "http_request":
			add("http_request")
		case "剪辑", "媒体", "ffmpeg", "ffmpeg_media":
			add("ffmpeg_media")
		case "合规", "compliance", "check_ad_compliance":
			add("check_ad_compliance")
		default:
			if l != "" && l != "sql" && l != "computer use" && !strings.HasPrefix(l, "computer_") {
				add(l)
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	return out
}

func (e *ToolExecutor) execHTTPRequest(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil || strings.TrimSpace(args.URL) == "" {
		return ToolExecResult{Output: "invalid http_request arguments: url is required", IsError: true, ItemKind: "explore", Title: "HTTP 参数错误"}
	}
	method := strings.ToUpper(strings.TrimSpace(args.Method))
	if method == "" {
		method = http.MethodGet
	}
	act := policy.Action{
		Kind:       policy.HTTPRequest,
		RawCommand: method + " " + args.URL,
		Resource:   policy.Resource{Kind: "http", Name: args.URL, Method: method},
	}
	if ok, msg := e.checkGate(ctx, act); !ok {
		return ToolExecResult{Output: msg, IsError: true, ItemKind: "explore", Title: "拒绝 HTTP 请求"}
	}
	itemID := "http_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "explore", Title: fmt.Sprintf("HTTP %s %s", method, args.URL)})

	hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var bodyReader io.Reader
	if args.Body != "" && method != http.MethodGet && method != http.MethodHead {
		bodyReader = strings.NewReader(args.Body)
	}
	req, err := http.NewRequestWithContext(hctx, method, args.URL, bodyReader)
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: "HTTP 请求构建失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "explore"}
	}
	for k, v := range args.Headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: "HTTP 请求失败", Output: err.Error(), Result: "失败", ResultOK: false})
		return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "explore"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	bodyStr := string(raw)
	if len(bodyStr) > 12000 {
		bodyStr = bodyStr[:12000] + "\n…[truncated]"
	}
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	badge := fmt.Sprintf("HTTP %d", resp.StatusCode)
	e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "explore", Title: fmt.Sprintf("HTTP %s %s", method, args.URL), Output: bodyStr, Result: badge, ResultOK: ok})
	return ToolExecResult{Output: fmt.Sprintf("status=%d\n%s", resp.StatusCode, bodyStr), IsError: !ok, ItemKind: "explore", Title: badge}
}

func (e *ToolExecutor) execFFmpegMedia(ctx context.Context, call ToolCall) ToolExecResult {
	var args struct {
		Op          string  `json:"op"`
		InputPath   string  `json:"input_path"`
		OutputPath  string  `json:"output_path"`
		IntervalSec float64 `json:"interval_sec"`
		MaxFrames   int     `json:"max_frames"`
		CameraMove  string  `json:"camera_move"`
		DurationSec float64 `json:"duration_sec"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid ffmpeg_media arguments: " + err.Error(), IsError: true, ItemKind: "cmd", Title: "剪辑工具参数错误"}
	}
	op := strings.ToLower(strings.TrimSpace(args.Op))
	itemID := "media_" + firstNonEmptyStr(call.ID, fmt.Sprintf("%d", time.Now().UnixNano()))
	e.emit(Event{Kind: EvItemStarted, ItemID: itemID, ItemKind: "cmd", Title: "FFmpeg 剪辑工具: " + op})

	switch op {
	case "check_ffmpeg":
		info := media.DiscoverFFmpeg()
		b, _ := json.Marshal(info)
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "cmd", Title: "FFmpeg 检测", Output: string(b), Result: fmt.Sprintf("available=%v", info.Available), ResultOK: info.Available})
		return ToolExecResult{Output: string(b), ItemKind: "cmd", Title: "FFmpeg 检测"}

	case "probe":
		abs, _, err := e.resolveWorkspacePath(args.InputPath, true)
		if err != nil {
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		pr, err := media.FFmpegProbe(ctx, abs)
		if err != nil {
			e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "cmd", Title: "FFmpeg Probe 失败", Output: err.Error(), Result: "失败", ResultOK: false})
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		b, _ := json.Marshal(pr)
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "cmd", Title: "FFmpeg Probe", Output: string(b), Result: fmt.Sprintf("%.1fs", pr.DurationSec), ResultOK: true})
		return ToolExecResult{Output: string(b), ItemKind: "cmd", Title: "FFmpeg Probe"}

	case "extract_frames":
		absIn, _, err := e.resolveWorkspacePath(args.InputPath, true)
		if err != nil {
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		absOut, _, err := e.resolveWorkspacePath(firstNonEmptyStr(args.OutputPath, ".omni/qa-frames"), false)
		if err != nil {
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		frames, err := media.FFmpegExtractFrames(ctx, absIn, absOut, args.IntervalSec, args.MaxFrames)
		if err != nil {
			e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "cmd", Title: "FFmpeg 抽帧失败", Output: err.Error(), Result: "失败", ResultOK: false})
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		b, _ := json.Marshal(map[string]any{"frames": frames, "count": len(frames)})
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "cmd", Title: "FFmpeg 抽帧完成", Output: string(b), Result: fmt.Sprintf("%d 帧", len(frames)), ResultOK: true})
		return ToolExecResult{Output: string(b), ItemKind: "cmd", Title: "FFmpeg 抽帧"}

	case "render_clip":
		if ok, msg := e.checkGate(ctx, policy.Action{Kind: policy.WriteFile, Path: args.OutputPath}); !ok {
			return ToolExecResult{Output: msg, IsError: true, ItemKind: "cmd"}
		}
		absIn, _, err := e.resolveWorkspacePath(args.InputPath, true)
		if err != nil {
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		absOut, _, err := e.resolveWorkspacePath(args.OutputPath, false)
		if err != nil {
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		if err := media.FFmpegRenderShotClip(ctx, absIn, absOut, args.CameraMove, args.DurationSec, 720, 1280, 24); err != nil {
			e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "cmd", Title: "FFmpeg 运镜渲染失败", Output: err.Error(), Result: "失败", ResultOK: false})
			return ToolExecResult{Output: err.Error(), IsError: true, ItemKind: "cmd"}
		}
		out := fmt.Sprintf(`{"ok":true,"clip_path":%q}`, absOut)
		e.emit(Event{Kind: EvItemCompleted, ItemID: itemID, ItemKind: "cmd", Title: "FFmpeg 运镜渲染完成", Output: out, Result: "完成", ResultOK: true})
		return ToolExecResult{Output: out, ItemKind: "cmd", Title: "FFmpeg 运镜渲染"}

	default:
		return ToolExecResult{Output: fmt.Sprintf("unsupported ffmpeg_media op %q", args.Op), IsError: true, ItemKind: "cmd"}
	}
}

func (e *ToolExecutor) execCheckAdCompliance(call ToolCall) ToolExecResult {
	var args struct {
		Text       string   `json:"text"`
		ExtraWords []string `json:"extra_words"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return ToolExecResult{Output: "invalid check_ad_compliance arguments: " + err.Error(), IsError: true, ItemKind: "explore"}
	}
	hits := policy.CheckBannedAdWords(args.Text, args.ExtraWords)
	out, _ := json.Marshal(map[string]any{
		"compliant":    len(hits) == 0,
		"banned_hits":  hits,
		"checked_len":  len([]rune(args.Text)),
	})
	return ToolExecResult{Output: string(out), ItemKind: "explore", Title: "广告法合规审查"}
}
