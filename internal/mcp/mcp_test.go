package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"omni/internal/computeruse"
)

type stubMCPBackend struct {
	front computeruse.FrontmostInfo
	png   []byte
}

func (s *stubMCPBackend) Permissions(context.Context, bool) (computeruse.Permissions, error) {
	return computeruse.Permissions{ScreenRecording: true, Accessibility: true, HelperReady: true}, nil
}
func (s *stubMCPBackend) Frontmost(context.Context) (computeruse.FrontmostInfo, error) {
	return s.front, nil
}
func (s *stubMCPBackend) Screenshot(context.Context, int) (computeruse.ScreenshotResult, error) {
	return computeruse.ScreenshotResult{
		PNG: s.png, Base64: base64.StdEncoding.EncodeToString(s.png),
		Width: 64, Height: 40, LogicalWidth: 1440, LogicalHeight: 900, Scale: 0.5,
		AppName: s.front.AppName, BundleID: s.front.BundleID,
	}, nil
}
func (s *stubMCPBackend) UITree(context.Context, int, int) (computeruse.UITreeResult, error) {
	return computeruse.UITreeResult{AppName: s.front.AppName, NodeCount: 2}, nil
}
func (s *stubMCPBackend) Click(context.Context, computeruse.ClickRequest) error   { return nil }
func (s *stubMCPBackend) TypeText(context.Context, string) error                  { return nil }
func (s *stubMCPBackend) Key(context.Context, string) error                       { return nil }
func (s *stubMCPBackend) Scroll(context.Context, computeruse.ScrollRequest) error { return nil }
func (s *stubMCPBackend) ListApps(context.Context) ([]computeruse.AppInfo, error) {
	return []computeruse.AppInfo{{Name: "Safari", BundleID: "com.apple.Safari", Active: true}}, nil
}
func (s *stubMCPBackend) OpenApp(_ context.Context, name string) (computeruse.AppInfo, error) {
	return computeruse.AppInfo{Name: name, Active: true}, nil
}
func (s *stubMCPBackend) Abort() error { return nil }

func TestMCPComputerUseToolsListAndCalls(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())

	// Ensure OmniTools exposes all 7 computer_* schemas
	names := map[string]bool{}
	for _, spec := range OmniTools() {
		names[spec.Name] = true
	}
	for _, want := range []string{"computer_screenshot", "computer_ui_tree", "computer_click", "computer_type", "computer_key", "computer_scroll", "computer_apps"} {
		if !names[want] {
			t.Fatalf("missing MCP tool %q in OmniTools()", want)
		}
	}

	be := &stubMCPBackend{
		front: computeruse.FrontmostInfo{AppName: "Safari", BundleID: "com.apple.Safari"},
		png:   []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
	}

	// 1. Disabled Computer Use returns isError=true
	cfg := computeruse.DefaultConfig()
	cfg.Enabled = false
	ctrl := computeruse.NewController(be, cfg, nil)

	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"computer_screenshot","arguments":{}}}` + "\n")
	var out bytes.Buffer
	if err := ServeStdioWithController(in, &out, ctrl); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"isError":true`) || !strings.Contains(out.String(), "disabled") {
		t.Fatalf("expected disabled error from MCP server, got: %s", out.String())
	}

	// 2. Enabled Computer Use returns multimodal text + image content blocks
	cfg.Enabled = true
	ctrl.SetConfig(cfg)
	out.Reset()
	in = strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"computer_screenshot","arguments":{"max_dim":1280}}}` + "\n")
	if err := ServeStdioWithController(in, &out, ctrl); err != nil {
		t.Fatal(err)
	}
	var env struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Data     string `json:"data"`
				MimeType string `json:"mimeType"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal MCP response failed: %v (raw=%s)", err, out.String())
	}
	if env.Result.IsError || len(env.Result.Content) != 2 || env.Result.Content[1].Type != "image" || env.Result.Content[1].MimeType != "image/png" {
		t.Fatalf("expected multimodal text+image MCP response, got: %+v", env.Result)
	}

	// 3. Sensitive app (1Password) is blocked even over MCP
	be.front = computeruse.FrontmostInfo{AppName: "1Password", BundleID: "com.1password.1password"}
	out.Reset()
	in = strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"computer_click","arguments":{"action":"left","x":100,"y":200}}}` + "\n")
	if err := ServeStdioWithController(in, &out, ctrl); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"isError":true`) || !strings.Contains(out.String(), "敏感应用保护") {
		t.Fatalf("expected 1Password MCP click blocked, got: %s", out.String())
	}
}
