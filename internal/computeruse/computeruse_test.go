package computeruse

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"omni/internal/policy"
)

type mockBackend struct {
	mu           sync.Mutex
	frontmost    FrontmostInfo
	perms        Permissions
	png          []byte
	clicks       []ClickRequest
	typed        []string
	keys         []string
	scrolls      []ScrollRequest
	openedApps   []string
	aborted      bool
	blockUntilCh chan struct{}
}

func makeTestPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 128, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 128; x++ {
			img.Set(x, y, color.RGBA{R: 32, G: 48, B: 82, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func (m *mockBackend) Permissions(_ context.Context, _ bool) (Permissions, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.perms, nil
}
func (m *mockBackend) Frontmost(_ context.Context) (FrontmostInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.frontmost, nil
}
func (m *mockBackend) Screenshot(ctx context.Context, _ int) (ScreenshotResult, error) {
	m.mu.Lock()
	ch := m.blockUntilCh
	fm := m.frontmost
	raw := m.png
	m.mu.Unlock()
	if ch != nil {
		select {
		case <-ctx.Done():
			return ScreenshotResult{}, ctx.Err()
		case <-ch:
		}
	}
	return ScreenshotResult{
		PNG:           raw,
		Base64:        base64.StdEncoding.EncodeToString(raw),
		Width:         128,
		Height:        80,
		LogicalWidth:  1440,
		LogicalHeight: 900,
		Scale:         128.0 / 1440.0,
		AppName:       fm.AppName,
		BundleID:      fm.BundleID,
		WindowTitle:   fm.WindowTitle,
	}, nil
}
func (m *mockBackend) UITree(_ context.Context, _, _ int) (UITreeResult, error) {
	m.mu.Lock()
	fm := m.frontmost
	m.mu.Unlock()
	return UITreeResult{
		AppName:     fm.AppName,
		BundleID:    fm.BundleID,
		WindowTitle: fm.WindowTitle,
		Elements:    []UIElement{{Role: "AXButton", Title: "Search", X: 320, Y: 120, W: 90, H: 28, Enabled: true}},
		NodeCount:   1,
	}, nil
}
func (m *mockBackend) Click(_ context.Context, req ClickRequest) error {
	m.mu.Lock()
	m.clicks = append(m.clicks, req)
	m.mu.Unlock()
	return nil
}
func (m *mockBackend) TypeText(_ context.Context, text string) error {
	m.mu.Lock()
	m.typed = append(m.typed, text)
	m.mu.Unlock()
	return nil
}
func (m *mockBackend) Key(_ context.Context, combo string) error {
	m.mu.Lock()
	m.keys = append(m.keys, combo)
	m.mu.Unlock()
	return nil
}
func (m *mockBackend) Scroll(_ context.Context, req ScrollRequest) error {
	m.mu.Lock()
	m.scrolls = append(m.scrolls, req)
	m.mu.Unlock()
	return nil
}
func (m *mockBackend) ListApps(_ context.Context) ([]AppInfo, error) {
	return []AppInfo{{Name: "Safari", BundleID: "com.apple.Safari", PID: 101, Active: true}}, nil
}
func (m *mockBackend) OpenApp(_ context.Context, name string) (AppInfo, error) {
	m.mu.Lock()
	m.openedApps = append(m.openedApps, name)
	m.mu.Unlock()
	return AppInfo{Name: name, BundleID: "com.example." + strings.ToLower(name), PID: 202, Active: true}, nil
}
func (m *mockBackend) Abort() error {
	m.mu.Lock()
	m.aborted = true
	m.mu.Unlock()
	return nil
}

func TestConfigPersistenceAndCoreSensitiveAppBlocking(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("OMNI_HOME", tmp)

	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.RequireApprovalForAct = true
	cfg.BlockedApps = []string{"WeChat"} // even if user removes System Settings, CoreProtectedApps remain!
	if err := SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	loaded := LoadConfig()
	if !loaded.Enabled || !loaded.RequireApprovalForAct || len(loaded.BlockedApps) != 1 || loaded.BlockedApps[0] != "WeChat" {
		t.Fatalf("unexpected loaded config: %+v", loaded)
	}

	// Immutable core protection cannot be bypassed
	if blocked, rule := loaded.IsAppBlocked("1Password", "com.1password.1password"); !blocked || rule == "" {
		t.Fatalf("expected 1Password to always be blocked")
	}
	if blocked, _ := loaded.IsAppBlocked("Keychain Access", "com.apple.keychainaccess"); !blocked {
		t.Fatalf("expected Keychain Access to always be blocked")
	}
	// Custom blocked app matches case-insensitively
	if blocked, _ := loaded.IsAppBlocked("wechat", "com.tencent.xinWeChat"); !blocked {
		t.Fatalf("expected WeChat to be blocked")
	}
	// Normal app allowed
	if blocked, _ := loaded.IsAppBlocked("Safari", "com.apple.Safari"); blocked {
		t.Fatalf("expected Safari not to be blocked")
	}
}

func TestControllerBlockingActionsAuditAndEmergencyStop(t *testing.T) {
	tmp := t.TempDir()
	pol := policy.DefaultPolicy()
	pol.AuditPath = filepath.Join(tmp, "audit.jsonl")

	mb := &mockBackend{
		frontmost: FrontmostInfo{AppName: "1Password", BundleID: "com.1password.1password", PID: 99, WindowTitle: "Vault"},
		png:       makeTestPNG(),
	}
	cfg := DefaultConfig()
	cfg.Enabled = true
	ctrl := NewController(mb, cfg, pol)

	// 1. Blocked app must fail screenshot, click, type, and open_app
	if _, err := ctrl.Screenshot(context.Background(), "t1", 1280); err == nil || !strings.Contains(err.Error(), "敏感应用保护") {
		t.Fatalf("expected 1Password screenshot blocked, got %v", err)
	}
	if _, err := ctrl.Click(context.Background(), "t1", ClickRequest{Action: "left", X: 100, Y: 100}); err == nil {
		t.Fatalf("expected 1Password click blocked")
	}
	if _, err := ctrl.OpenApp(context.Background(), "t1", "1Password"); err == nil {
		t.Fatalf("expected opening 1Password blocked")
	}

	// 2. Non-blocked app succeeds across all operations
	mb.mu.Lock()
	mb.frontmost = FrontmostInfo{AppName: "Safari", BundleID: "com.apple.Safari", PID: 101, WindowTitle: "Docs"}
	mb.mu.Unlock()

	shot, err := ctrl.Screenshot(context.Background(), "t1", 1280)
	if err != nil || len(shot.PNG) == 0 || shot.LogicalWidth != 1440 {
		t.Fatalf("expected Safari screenshot success, got shot=%+v err=%v", shot, err)
	}
	tree, err := ctrl.UITree(context.Background(), "t1", 6, 100)
	if err != nil || tree.NodeCount != 1 {
		t.Fatalf("expected UITree success, got tree=%+v err=%v", tree, err)
	}
	if _, err := ctrl.Click(context.Background(), "t1", ClickRequest{Action: "left", X: 365, Y: 134}); err != nil {
		t.Fatalf("Click failed: %v", err)
	}
	if _, err := ctrl.TypeText(context.Background(), "t1", "你好 Omni"); err != nil {
		t.Fatalf("TypeText failed: %v", err)
	}
	if _, err := ctrl.Key(context.Background(), "t1", "return"); err != nil {
		t.Fatalf("Key failed: %v", err)
	}
	if _, err := ctrl.Scroll(context.Background(), "t1", ScrollRequest{X: 300, Y: 300, DY: -4}); err != nil {
		t.Fatalf("Scroll failed: %v", err)
	}
	if _, err := ctrl.OpenApp(context.Background(), "t1", "Notes"); err != nil {
		t.Fatalf("OpenApp failed: %v", err)
	}
	if len(mb.clicks) != 1 || len(mb.typed) != 1 || len(mb.keys) != 1 || len(mb.scrolls) != 1 || len(mb.openedApps) != 1 {
		t.Fatalf("expected all backend calls recorded")
	}

	// 3. EmergencyStop cancels an active blocking call and aborts backend
	mb.mu.Lock()
	mb.blockUntilCh = make(chan struct{})
	mb.mu.Unlock()

	errCh := make(chan error, 1)
	go func() {
		_, serr := ctrl.Screenshot(context.Background(), "t1", 1280)
		errCh <- serr
	}()
	// Wait briefly until controller marks active
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !ctrl.Status().Active {
		time.Sleep(5 * time.Millisecond)
	}
	if !ctrl.Status().Active {
		t.Fatalf("expected controller Status().Active=true during in-flight screenshot")
	}
	ctrl.EmergencyStop()
	serr := <-errCh
	if !errors.Is(serr, ErrEmergencyStopped) {
		t.Fatalf("expected ErrEmergencyStopped, got %v", serr)
	}
	if ctrl.Status().Active || !mb.aborted {
		t.Fatalf("expected controller inactive and backend aborted after EmergencyStop")
	}
}
