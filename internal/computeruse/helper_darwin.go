//go:build darwin

package computeruse

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"omni/internal/store"
)

//go:embed helper/omni-cu-helper.swift
var helperSwiftSource []byte

// NewDefaultBackend returns the macOS native Swift helper backend.
func NewDefaultBackend() Backend {
	return &SwiftHelperBackend{}
}

// OpenSystemSettings opens macOS System Settings directly to the Screen Recording or Accessibility pane.
func OpenSystemSettings(pane string) error {
	url := "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"
	if pane == "accessibility" {
		url = "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
	}
	return exec.Command("/usr/bin/open", url).Start()
}

// SwiftHelperBackend manages an isolated native macOS Swift helper process communicating over JSON-RPC stdio.
type SwiftHelperBackend struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	reader  *bufio.Reader
	nextID  int
	binPath string
}

// EnsureHelper ensures the native Swift helper binary matching the embedded source exists on disk,
// compiling it once via macOS `swiftc` into ~/.omni/bin/omni-cu-helper-<hash>.
func (b *SwiftHelperBackend) EnsureHelper(ctx context.Context) (string, error) {
	b.mu.Lock()
	cached := b.binPath
	b.mu.Unlock()
	if cached != "" {
		if st, err := os.Stat(cached); err == nil && !st.IsDir() {
			return cached, nil
		}
	}

	sum := sha256.Sum256(helperSwiftSource)
	shortHash := hex.EncodeToString(sum[:6])
	binDir := store.BinDir()
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", fmt.Errorf("create helper dir: %w", err)
	}
	outPath := filepath.Join(binDir, "omni-cu-helper-"+shortHash)
	if st, err := os.Stat(outPath); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
		b.mu.Lock()
		b.binPath = outPath
		b.mu.Unlock()
		return outPath, nil
	}

	// Compile from embedded source via swiftc
	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		swiftc = "/usr/bin/swiftc"
		if _, serr := os.Stat(swiftc); serr != nil {
			return "", errors.New("未检测到 swiftc（请安装 Xcode Command Line Tools: xcode-select --install）")
		}
	}

	srcPath := filepath.Join(binDir, "omni-cu-helper-"+shortHash+".swift")
	if err := os.WriteFile(srcPath, helperSwiftSource, 0o600); err != nil {
		return "", fmt.Errorf("write swift helper source: %w", err)
	}
	defer os.Remove(srcPath)

	tmpOut := outPath + ".tmp"
	modCache := filepath.Join(os.TempDir(), "omni-swift-modcache")
	_ = os.MkdirAll(modCache, 0o755)
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, swiftc, "-O", "-parse-as-library", "-module-cache-path", modCache, "-o", tmpOut, srcPath)
	cmd.Env = append(os.Environ(), "TMPDIR="+os.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(tmpOut)
		msg := strings.TrimSpace(string(out))
		if len(msg) > 400 {
			msg = msg[:400] + "…"
		}
		return "", fmt.Errorf("compile omni-cu-helper failed: %v (%s)", err, msg)
	}
	if err := os.Chmod(tmpOut, 0o755); err != nil {
		_ = os.Remove(tmpOut)
		return "", err
	}
	if err := os.Rename(tmpOut, outPath); err != nil {
		_ = os.Remove(tmpOut)
		return "", err
	}
	b.mu.Lock()
	b.binPath = outPath
	b.mu.Unlock()
	return outPath, nil
}

func (b *SwiftHelperBackend) startLocked(bin string) error {
	if b.cmd != nil && b.cmd.Process != nil && b.cmd.ProcessState == nil {
		return nil
	}
	cmd := exec.Command(bin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}
	b.cmd = cmd
	b.stdin = stdin
	b.reader = bufio.NewReaderSize(stdout, 8*1024*1024)
	return nil
}

func (b *SwiftHelperBackend) stopLocked() {
	if b.stdin != nil {
		_ = b.stdin.Close()
		b.stdin = nil
	}
	if b.cmd != nil && b.cmd.Process != nil {
		_ = syscall.Kill(-b.cmd.Process.Pid, syscall.SIGKILL)
		_ = b.cmd.Wait()
	}
	b.cmd = nil
	b.reader = nil
}

func (b *SwiftHelperBackend) call(ctx context.Context, method string, params map[string]any, dst any) error {
	bin, err := b.EnsureHelper(ctx)
	if err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if err := b.startLocked(bin); err != nil {
		return fmt.Errorf("start omni-cu-helper: %w", err)
	}
	b.nextID++
	reqID := b.nextID
	reqBody, err := json.Marshal(map[string]any{
		"id":     reqID,
		"method": method,
		"params": params,
	})
	if err != nil {
		return err
	}
	reqBody = append(reqBody, '\n')
	if _, err := b.stdin.Write(reqBody); err != nil {
		b.stopLocked()
		return fmt.Errorf("write helper request: %w", err)
	}

	type readRes struct {
		line []byte
		err  error
	}
	ch := make(chan readRes, 1)
	rd := b.reader
	go func() {
		line, rerr := rd.ReadBytes('\n')
		ch <- readRes{line: line, err: rerr}
	}()

	select {
	case <-ctx.Done():
		b.stopLocked()
		return ctx.Err()
	case rr := <-ch:
		if rr.err != nil {
			b.stopLocked()
			return fmt.Errorf("helper read error: %w", rr.err)
		}
		var env struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  string          `json:"error"`
		}
		if err := json.Unmarshal(rr.line, &env); err != nil {
			return fmt.Errorf("decode helper response: %w", err)
		}
		if env.Error != "" {
			return errors.New(env.Error)
		}
		if dst != nil && len(env.Result) > 0 {
			if err := json.Unmarshal(env.Result, dst); err != nil {
				return fmt.Errorf("decode helper result: %w", err)
			}
		}
		return nil
	}
}

func (b *SwiftHelperBackend) Abort() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopLocked()
	return nil
}

func (b *SwiftHelperBackend) Permissions(ctx context.Context, prompt bool) (Permissions, error) {
	bin, err := b.EnsureHelper(ctx)
	if err != nil {
		return Permissions{HelperReady: false, Error: err.Error()}, err
	}
	var out Permissions
	if err := b.call(ctx, "permissions", map[string]any{"prompt": prompt}, &out); err != nil {
		return Permissions{HelperReady: false, HelperPath: bin, Error: err.Error()}, err
	}
	out.HelperReady = true
	out.HelperPath = bin
	return out, nil
}

func (b *SwiftHelperBackend) Frontmost(ctx context.Context) (FrontmostInfo, error) {
	var out FrontmostInfo
	err := b.call(ctx, "frontmost", nil, &out)
	return out, err
}

func (b *SwiftHelperBackend) Screenshot(ctx context.Context, maxDim int) (ScreenshotResult, error) {
	var out ScreenshotResult
	if err := b.call(ctx, "screenshot", map[string]any{"maxDim": maxDim}, &out); err != nil {
		return out, err
	}
	if out.Base64 != "" {
		raw, err := base64.StdEncoding.DecodeString(out.Base64)
		if err != nil {
			return out, fmt.Errorf("decode screenshot png: %w", err)
		}
		out.PNG = raw
	}
	return out, nil
}

func (b *SwiftHelperBackend) UITree(ctx context.Context, maxDepth, maxNodes int) (UITreeResult, error) {
	var out UITreeResult
	err := b.call(ctx, "ui_tree", map[string]any{"maxDepth": maxDepth, "maxNodes": maxNodes}, &out)
	return out, err
}

func (b *SwiftHelperBackend) Click(ctx context.Context, req ClickRequest) error {
	return b.call(ctx, "click", map[string]any{
		"action": req.Action,
		"x":      req.X,
		"y":      req.Y,
		"toX":    req.ToX,
		"toY":    req.ToY,
	}, nil)
}

func (b *SwiftHelperBackend) TypeText(ctx context.Context, text string) error {
	return b.call(ctx, "type", map[string]any{"text": text}, nil)
}

func (b *SwiftHelperBackend) Key(ctx context.Context, combo string) error {
	return b.call(ctx, "key", map[string]any{"combo": combo}, nil)
}

func (b *SwiftHelperBackend) Scroll(ctx context.Context, req ScrollRequest) error {
	return b.call(ctx, "scroll", map[string]any{
		"x":  req.X,
		"y":  req.Y,
		"dx": req.DX,
		"dy": req.DY,
	}, nil)
}

func (b *SwiftHelperBackend) ListApps(ctx context.Context) ([]AppInfo, error) {
	var out []AppInfo
	err := b.call(ctx, "apps", nil, &out)
	return out, err
}

func (b *SwiftHelperBackend) OpenApp(ctx context.Context, name string) (AppInfo, error) {
	var out AppInfo
	err := b.call(ctx, "open_app", map[string]any{"name": name}, &out)
	return out, err
}
