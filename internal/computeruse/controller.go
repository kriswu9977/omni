package computeruse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"omni/internal/policy"
)

// ErrEmergencyStopped is returned when the user triggers the global Kill Switch (Esc / ⌘. / Take Over).
var ErrEmergencyStopped = errors.New("Computer Use aborted by user emergency stop")

// LiveStatus snapshots whether Computer Use is actively operating the desktop right now.
type LiveStatus struct {
	Active        bool
	CurrentAction string
	TargetApp     string
	StartedAt     time.Time
}

// Controller enforces sensitive-app blacklists, audit logging, and emergency stop around a Backend.
type Controller struct {
	mu      sync.Mutex
	backend Backend
	cfg     Config
	pol     *policy.Policy

	active        bool
	currentAction string
	targetApp     string
	startedAt     time.Time
	opCancel      context.CancelFunc

	OnStateChange func()
}

// NewController constructs a Controller with the given backend (or NewDefaultBackend if nil).
func NewController(backend Backend, cfg Config, pol *policy.Policy) *Controller {
	if backend == nil {
		backend = NewDefaultBackend()
	}
	if pol == nil {
		pol = policy.DefaultPolicy()
	}
	return &Controller{
		backend: backend,
		cfg:     cfg,
		pol:     pol,
	}
}

func (c *Controller) Config() Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := c.cfg
	cp.BlockedApps = append([]string(nil), c.cfg.BlockedApps...)
	return cp
}

func (c *Controller) SetConfig(cfg Config) {
	c.mu.Lock()
	c.cfg = cfg
	c.mu.Unlock()
}

func (c *Controller) Status() LiveStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return LiveStatus{
		Active:        c.active,
		CurrentAction: c.currentAction,
		TargetApp:     c.targetApp,
		StartedAt:     c.startedAt,
	}
}

func (c *Controller) notify() {
	if c.OnStateChange != nil {
		c.OnStateChange()
	}
}

func (c *Controller) beginOp(ctx context.Context, label string) (context.Context, func()) {
	opCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.active = true
	c.currentAction = label
	if c.startedAt.IsZero() {
		c.startedAt = time.Now()
	}
	c.opCancel = cancel
	c.mu.Unlock()
	c.notify()

	return opCtx, func() {
		cancel()
		c.mu.Lock()
		c.active = false
		c.currentAction = ""
		c.startedAt = time.Time{}
		c.opCancel = nil
		c.mu.Unlock()
		c.notify()
	}
}

// EmergencyStop immediately interrupts any in-flight Computer Use operation and kills the helper call.
func (c *Controller) EmergencyStop() {
	c.mu.Lock()
	cancel := c.opCancel
	c.active = false
	c.currentAction = ""
	c.startedAt = time.Time{}
	c.opCancel = nil
	b := c.backend
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if b != nil {
		_ = b.Abort()
	}
	c.audit("", "emergency_stop", "user_kill_switch", "aborted")
	c.notify()
}

func (c *Controller) audit(threadID, action, detail, verdict string) {
	c.mu.Lock()
	pol := c.pol
	c.mu.Unlock()
	if pol == nil {
		return
	}
	pol.RecordAudit(policy.AuditEntry{
		Thread:  threadID,
		Actor:   "computer_use",
		Action:  action,
		Detail:  detail,
		Verdict: verdict,
	})
}

func (c *Controller) guardFrontmost(ctx context.Context, threadID, action string) (FrontmostInfo, error) {
	info, err := c.backend.Frontmost(ctx)
	if err != nil {
		// If frontmost query fails, do not block non-sensitive metadata errors silently; return info empty
		return info, nil
	}
	c.mu.Lock()
	cfg := c.cfg
	c.targetApp = info.AppName
	c.mu.Unlock()
	if blocked, rule := cfg.IsAppBlocked(info.AppName, info.BundleID); blocked {
		c.audit(threadID, action, fmt.Sprintf("blocked_app=%s(%s) rule=%s", info.AppName, info.BundleID, rule), "denied")
		return info, fmt.Errorf("敏感应用保护：禁止对「%s」执行桌面操作（命中规则：%s）", firstNonEmpty(info.AppName, info.BundleID), rule)
	}
	return info, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// CheckPermissions queries macOS Screen Recording & Accessibility TCC authorization state.
func (c *Controller) CheckPermissions(ctx context.Context, prompt bool) (Permissions, error) {
	return c.backend.Permissions(ctx, prompt)
}

// Screenshot captures the desktop after verifying the frontmost app is not on the sensitive blacklist.
func (c *Controller) Screenshot(ctx context.Context, threadID string, maxDim int) (ScreenshotResult, error) {
	if maxDim <= 0 {
		maxDim = c.Config().MaxImageDim
	}
	if maxDim <= 0 {
		maxDim = 1280
	}
	opCtx, done := c.beginOp(ctx, "截取桌面画面")
	defer done()

	if _, err := c.guardFrontmost(opCtx, threadID, "computer_screenshot"); err != nil {
		return ScreenshotResult{}, err
	}
	res, err := c.backend.Screenshot(opCtx, maxDim)
	if err != nil {
		if errors.Is(opCtx.Err(), context.Canceled) {
			return ScreenshotResult{}, ErrEmergencyStopped
		}
		c.audit(threadID, "computer_screenshot", err.Error(), "error")
		return ScreenshotResult{}, err
	}
	// Double-check frontmost reported alongside screenshot
	if blocked, rule := c.Config().IsAppBlocked(res.AppName, res.BundleID); blocked {
		c.audit(threadID, "computer_screenshot", fmt.Sprintf("blocked_app=%s rule=%s", res.AppName, rule), "denied")
		return ScreenshotResult{}, fmt.Errorf("敏感应用保护：禁止截取「%s」（命中规则：%s）", firstNonEmpty(res.AppName, res.BundleID), rule)
	}
	c.audit(threadID, "computer_screenshot", fmt.Sprintf("%dx%d app=%s", res.Width, res.Height, res.AppName), "allowed")
	return res, nil
}

// UITree extracts the macOS Accessibility element hierarchy of the frontmost window.
func (c *Controller) UITree(ctx context.Context, threadID string, maxDepth, maxNodes int) (UITreeResult, error) {
	opCtx, done := c.beginOp(ctx, "读取窗口 UI 控件树")
	defer done()

	if _, err := c.guardFrontmost(opCtx, threadID, "computer_ui_tree"); err != nil {
		return UITreeResult{}, err
	}
	res, err := c.backend.UITree(opCtx, maxDepth, maxNodes)
	if err != nil {
		if errors.Is(opCtx.Err(), context.Canceled) {
			return UITreeResult{}, ErrEmergencyStopped
		}
		c.audit(threadID, "computer_ui_tree", err.Error(), "error")
		return UITreeResult{}, err
	}
	c.audit(threadID, "computer_ui_tree", fmt.Sprintf("app=%s nodes=%d", res.AppName, res.NodeCount), "allowed")
	return res, nil
}

// Click performs a mouse click/double-click/right-click/move/drag at logical coordinates.
func (c *Controller) Click(ctx context.Context, threadID string, req ClickRequest) (FrontmostInfo, error) {
	if req.Action == "" {
		req.Action = "left"
	}
	label := fmt.Sprintf("鼠标 %s (%.0f, %.0f)", req.Action, req.X, req.Y)
	opCtx, done := c.beginOp(ctx, label)
	defer done()

	info, err := c.guardFrontmost(opCtx, threadID, "computer_click")
	if err != nil {
		return info, err
	}
	if err := c.backend.Click(opCtx, req); err != nil {
		if errors.Is(opCtx.Err(), context.Canceled) {
			return info, ErrEmergencyStopped
		}
		c.audit(threadID, "computer_click", err.Error(), "error")
		return info, err
	}
	c.audit(threadID, "computer_click", fmt.Sprintf("action=%s x=%.1f y=%.1f app=%s", req.Action, req.X, req.Y, info.AppName), "allowed")
	return info, nil
}

// TypeText injects text into the frontmost focused element.
func (c *Controller) TypeText(ctx context.Context, threadID, text string) (FrontmostInfo, error) {
	opCtx, done := c.beginOp(ctx, fmt.Sprintf("输入文本 (%d 字符)", len([]rune(text))))
	defer done()

	info, err := c.guardFrontmost(opCtx, threadID, "computer_type")
	if err != nil {
		return info, err
	}
	if err := c.backend.TypeText(opCtx, text); err != nil {
		if errors.Is(opCtx.Err(), context.Canceled) {
			return info, ErrEmergencyStopped
		}
		c.audit(threadID, "computer_type", err.Error(), "error")
		return info, err
	}
	c.audit(threadID, "computer_type", fmt.Sprintf("chars=%d app=%s", len([]rune(text)), info.AppName), "allowed")
	return info, nil
}

// Key sends a key press or shortcut combination (e.g. "return", "cmd+l").
func (c *Controller) Key(ctx context.Context, threadID, combo string) (FrontmostInfo, error) {
	opCtx, done := c.beginOp(ctx, "发送按键 "+combo)
	defer done()

	info, err := c.guardFrontmost(opCtx, threadID, "computer_key")
	if err != nil {
		return info, err
	}
	if err := c.backend.Key(opCtx, combo); err != nil {
		if errors.Is(opCtx.Err(), context.Canceled) {
			return info, ErrEmergencyStopped
		}
		c.audit(threadID, "computer_key", err.Error(), "error")
		return info, err
	}
	c.audit(threadID, "computer_key", fmt.Sprintf("combo=%s app=%s", combo, info.AppName), "allowed")
	return info, nil
}

// Scroll sends a scroll wheel event at (X, Y).
func (c *Controller) Scroll(ctx context.Context, threadID string, req ScrollRequest) (FrontmostInfo, error) {
	opCtx, done := c.beginOp(ctx, fmt.Sprintf("滚动画面 (dx=%d, dy=%d)", req.DX, req.DY))
	defer done()

	info, err := c.guardFrontmost(opCtx, threadID, "computer_scroll")
	if err != nil {
		return info, err
	}
	if err := c.backend.Scroll(opCtx, req); err != nil {
		if errors.Is(opCtx.Err(), context.Canceled) {
			return info, ErrEmergencyStopped
		}
		c.audit(threadID, "computer_scroll", err.Error(), "error")
		return info, err
	}
	c.audit(threadID, "computer_scroll", fmt.Sprintf("x=%.0f y=%.0f dx=%d dy=%d app=%s", req.X, req.Y, req.DX, req.DY, info.AppName), "allowed")
	return info, nil
}

// ListApps returns all visible running GUI apps.
func (c *Controller) ListApps(ctx context.Context, threadID string) ([]AppInfo, error) {
	opCtx, done := c.beginOp(ctx, "读取运行中的应用列表")
	defer done()
	apps, err := c.backend.ListApps(opCtx)
	if err != nil {
		return nil, err
	}
	c.audit(threadID, "computer_apps", fmt.Sprintf("list count=%d", len(apps)), "allowed")
	return apps, nil
}

// OpenApp launches or activates a macOS application, blocking any app on the sensitive blacklist.
func (c *Controller) OpenApp(ctx context.Context, threadID, name string) (AppInfo, error) {
	if blocked, rule := c.Config().IsAppBlocked(name, name); blocked {
		c.audit(threadID, "computer_apps", fmt.Sprintf("open blocked=%s rule=%s", name, rule), "denied")
		return AppInfo{}, fmt.Errorf("敏感应用保护：禁止通过 Computer Use 打开或切换到「%s」（命中规则：%s）", name, rule)
	}
	opCtx, done := c.beginOp(ctx, "打开应用 "+name)
	defer done()
	app, err := c.backend.OpenApp(opCtx, name)
	if err != nil {
		if errors.Is(opCtx.Err(), context.Canceled) {
			return AppInfo{}, ErrEmergencyStopped
		}
		c.audit(threadID, "computer_apps", err.Error(), "error")
		return AppInfo{}, err
	}
	c.audit(threadID, "computer_apps", fmt.Sprintf("open=%s(%s)", app.Name, app.BundleID), "allowed")
	return app, nil
}

// FormatUITreeCompact formats a UITreeResult into a concise token-efficient JSON/text summary for LLMs.
func FormatUITreeCompact(res UITreeResult) string {
	b, err := json.Marshal(res)
	if err != nil {
		return fmt.Sprintf("app=%s window=%s nodes=%d", res.AppName, res.WindowTitle, res.NodeCount)
	}
	s := string(b)
	if len(s) > 16000 {
		s = s[:16000] + "…(truncated)"
	}
	return s
}

// CLIMCPServerName is the canonical MCP server name registered into local CLIs (agy / claude).
const CLIMCPServerName = "omni-computer-use"

// CLIMCPSyncResult reports registration status of omni-computer-use MCP in a local CLI.
type CLIMCPSyncResult struct {
	ProviderID string
	Installed  bool
	Registered bool
	Message    string
}

// SyncCLIMCP registers or unregisters Omni's `omni mcp` server inside Antigravity (`agy`) or Claude Code (`claude`).
func SyncCLIMCP(ctx context.Context, providerID, cliBin string, enable bool) CLIMCPSyncResult {
	res := CLIMCPSyncResult{ProviderID: providerID}
	if strings.TrimSpace(cliBin) == "" {
		res.Message = "CLI 未安装"
		return res
	}
	res.Installed = true
	omniBin, err := os.Executable()
	if err != nil || omniBin == "" {
		res.Message = "无法定位 Omni 可执行文件路径"
		return res
	}

	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	var args []string
	switch providerID {
	case "antigravity":
		if enable {
			args = []string{"mcp", "add", CLIMCPServerName, omniBin, "mcp"}
		} else {
			args = []string{"mcp", "remove", CLIMCPServerName}
		}
	case "claude":
		if enable {
			args = []string{"mcp", "add", CLIMCPServerName, "--", omniBin, "mcp"}
		} else {
			args = []string{"mcp", "remove", CLIMCPServerName}
		}
	default:
		res.Message = "该 CLI 暂不支持自动注册 MCP"
		return res
	}
	out, err := exec.CommandContext(cctx, cliBin, args...).CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		if !enable && strings.Contains(strings.ToLower(msg), "not found") {
			res.Registered = false
			res.Message = "已移除"
			return res
		}
		res.Message = firstNonEmpty(msg, err.Error())
		return res
	}
	res.Registered = enable
	if enable {
		res.Message = "已注册 MCP (" + CLIMCPServerName + ")"
	} else {
		res.Message = "已移除 MCP"
	}
	return res
}

// CheckCLIMCPRegistered checks if omni-computer-use is currently registered in `agy mcp list` or `claude mcp list`.
func CheckCLIMCPRegistered(ctx context.Context, providerID, cliBin string) bool {
	if strings.TrimSpace(cliBin) == "" {
		return false
	}
	if providerID != "antigravity" && providerID != "claude" {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, cliBin, "mcp", "list").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), CLIMCPServerName)
}
