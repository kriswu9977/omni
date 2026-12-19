//go:build darwin

package voice

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"omni/internal/store"
)

//go:embed helper/omni-voice-helper.swift
var helperSwiftSource []byte

const (
	helperBundleID   = "dev.omni.ide.voice-helper"
	helperAppName    = "OmniVoiceHelper.app"
	helperBinaryName = "omni-voice-helper"
)

const helperInfoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleIdentifier</key>
  <string>` + helperBundleID + `</string>
  <key>CFBundleName</key>
  <string>Omni Voice</string>
  <key>CFBundleDisplayName</key>
  <string>Omni 语音助手</string>
  <key>CFBundleExecutable</key>
  <string>` + helperBinaryName + `</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>1.0</string>
  <key>CFBundleVersion</key>
  <string>1</string>
  <key>LSUIElement</key>
  <true/>
  <key>NSMicrophoneUsageDescription</key>
  <string>Omni 需要访问麦克风以进行语音输入与实时语音对话。</string>
  <key>NSSpeechRecognitionUsageDescription</key>
  <string>Omni 需要使用 Apple 语音识别将您的语音转为文本。</string>
</dict>
</plist>
`

var helperSockSeq uint64

// NewDefaultBackend returns the macOS native voice backend (AVAudioEngine + SFSpeechRecognizer + say).
func NewDefaultBackend() Backend {
	return &DarwinBackend{}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type helperListenSession struct {
	mu            sync.Mutex
	ln            net.Listener
	conn          net.Conn
	openCmd       *exec.Cmd
	helperPID     int
	stopRequested bool
	killed        bool
	sockPath      string
	errPath       string
}

func (hs *helperListenSession) requestStop() {
	hs.mu.Lock()
	hs.stopRequested = true
	conn := hs.conn
	hs.mu.Unlock()
	if conn != nil {
		_, _ = io.WriteString(conn, "stop\n")
		if uc, ok := conn.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		}
	}
}

func (hs *helperListenSession) kill() {
	hs.mu.Lock()
	hs.killed = true
	ln := hs.ln
	conn := hs.conn
	pid := hs.helperPID
	openCmd := hs.openCmd
	hs.mu.Unlock()

	if ln != nil {
		_ = ln.Close()
	}
	if conn != nil {
		_ = conn.Close()
	}
	if pid > 1 {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	if openCmd != nil && openCmd.Process != nil {
		_ = syscall.Kill(-openCmd.Process.Pid, syscall.SIGKILL)
	}
}

// DarwinBackend drives the embedded Swift helper packaged as an LSUIElement .app bundle
// (so macOS TCC grants Microphone & Speech Recognition permissions cleanly regardless of
// whether Omni was launched from Terminal, IDE, or Omni.app) and uses macOS native `say` for TTS.
type DarwinBackend struct {
	buildMu sync.Mutex

	mu            sync.Mutex
	appPath       string
	activeSession *helperListenSession
	speakCmd      *exec.Cmd

	voiceCacheOnce sync.Once
	voiceByPrefix  map[string]string
}

func helperContentHash() string {
	h := sha256.New()
	h.Write(helperSwiftSource)
	h.Write([]byte("\n---\n"))
	h.Write([]byte(helperInfoPlist))
	return hex.EncodeToString(h.Sum(nil))
}

func helperAppExecutable(appPath string) string {
	return filepath.Join(appPath, "Contents", "MacOS", helperBinaryName)
}

func helperAppPlist(appPath string) string {
	return filepath.Join(appPath, "Contents", "Info.plist")
}

// EnsureHelper compiles helper/omni-voice-helper.swift once into a signed LSUIElement .app bundle
// at ~/.omni/bin/OmniVoiceHelper.app with NSMicrophoneUsageDescription and NSSpeechRecognitionUsageDescription.
func (b *DarwinBackend) EnsureHelper(ctx context.Context) (string, error) {
	wantHash := helperContentHash()
	binDir := store.BinDir()
	appPath := filepath.Join(binDir, helperAppName)
	stampPath := filepath.Join(binDir, "OmniVoiceHelper.sha256")

	b.mu.Lock()
	cached := b.appPath
	b.mu.Unlock()
	if cached == appPath && isValidHelperBundle(appPath, stampPath, wantHash) {
		return appPath, nil
	}

	b.buildMu.Lock()
	defer b.buildMu.Unlock()

	if isValidHelperBundle(appPath, stampPath, wantHash) {
		b.mu.Lock()
		b.appPath = appPath
		b.mu.Unlock()
		return appPath, nil
	}

	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", fmt.Errorf("create voice helper dir: %w", err)
	}

	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		swiftc = "/usr/bin/swiftc"
		if _, serr := os.Stat(swiftc); serr != nil {
			return "", errors.New("未检测到 swiftc（请安装 Xcode Command Line Tools: xcode-select --install）")
		}
	}

	tmpSuffix := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	tmpApp := filepath.Join(binDir, "OmniVoiceHelper-"+tmpSuffix+".app.tmp")
	_ = os.RemoveAll(tmpApp)
	defer os.RemoveAll(tmpApp)

	macosDir := filepath.Join(tmpApp, "Contents", "MacOS")
	if err := os.MkdirAll(macosDir, 0o755); err != nil {
		return "", fmt.Errorf("create voice helper bundle dirs: %w", err)
	}
	plistPath := helperAppPlist(tmpApp)
	if err := os.WriteFile(plistPath, []byte(helperInfoPlist), 0o644); err != nil {
		return "", fmt.Errorf("write voice helper Info.plist: %w", err)
	}

	srcPath := filepath.Join(binDir, "omni-voice-helper-"+tmpSuffix+".swift")
	if err := os.WriteFile(srcPath, helperSwiftSource, 0o600); err != nil {
		return "", fmt.Errorf("write voice helper source: %w", err)
	}
	defer os.Remove(srcPath)

	tmpBin := helperAppExecutable(tmpApp)
	modCache := filepath.Join(os.TempDir(), "omni-swift-modcache")
	_ = os.MkdirAll(modCache, 0o755)
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		cctx, swiftc,
		"-O",
		"-parse-as-library",
		"-module-cache-path", modCache,
		"-Xlinker", "-sectcreate",
		"-Xlinker", "__TEXT",
		"-Xlinker", "__info_plist",
		"-Xlinker", plistPath,
		"-o", tmpBin,
		srcPath,
	)
	cmd.Env = append(os.Environ(), "TMPDIR="+os.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 400 {
			msg = msg[:400] + "…"
		}
		return "", fmt.Errorf("编译 macOS 语音助手失败: %v (%s)", err, msg)
	}
	if err := os.Chmod(tmpBin, 0o755); err != nil {
		return "", err
	}

	// Ad-hoc sign the .app bundle with a stable bundle identifier so TCC binds Info.plist cleanly.
	if codesignBin, serr := exec.LookPath("codesign"); serr == nil && codesignBin != "" {
		sctx, scancel := context.WithTimeout(ctx, 15*time.Second)
		signOut, signErr := exec.CommandContext(
			sctx, codesignBin,
			"--force", "--deep", "--sign", "-",
			"--identifier", helperBundleID,
			tmpApp,
		).CombinedOutput()
		scancel()
		if signErr != nil {
			msg := strings.TrimSpace(string(signOut))
			return "", fmt.Errorf("签名 macOS 语音助手失败: %v (%s)", signErr, msg)
		}
	}

	// Atomically swap bundle into stable path ~/.omni/bin/OmniVoiceHelper.app
	backupApp := filepath.Join(binDir, "OmniVoiceHelper-"+tmpSuffix+".app.old")
	hadOld := false
	if _, statErr := os.Stat(appPath); statErr == nil {
		if rerr := os.Rename(appPath, backupApp); rerr == nil {
			hadOld = true
		} else {
			_ = os.RemoveAll(appPath)
		}
	}
	if err := os.Rename(tmpApp, appPath); err != nil {
		if hadOld {
			_ = os.Rename(backupApp, appPath)
		}
		return "", fmt.Errorf("安装语音助手 bundle 失败: %w", err)
	}
	if hadOld {
		_ = os.RemoveAll(backupApp)
	}
	_ = os.WriteFile(stampPath, []byte(wantHash+"\n"), 0o644)

	b.mu.Lock()
	b.appPath = appPath
	b.mu.Unlock()
	return appPath, nil
}

func isValidHelperBundle(appPath, stampPath, wantHash string) bool {
	stamp, err := os.ReadFile(stampPath)
	if err != nil || strings.TrimSpace(string(stamp)) != wantHash {
		return false
	}
	if st, err := os.Stat(helperAppExecutable(appPath)); err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		return false
	}
	if st, err := os.Stat(helperAppPlist(appPath)); err != nil || st.IsDir() {
		return false
	}
	return true
}

func newHelperIPCPaths() (sockPath, errPath string) {
	dir := os.TempDir()
	// macOS sockaddr_un.sun_path is limited to 104 bytes; fall back to /tmp if TempDir is long.
	if len(dir) > 60 {
		dir = "/tmp"
	}
	seq := atomic.AddUint64(&helperSockSeq, 1)
	base := fmt.Sprintf("omni-vh-%d-%d-%d", os.Getpid(), time.Now().UnixNano()%1_000_000, seq)
	sockPath = filepath.Join(dir, base+".sock")
	errPath = filepath.Join(dir, base+".err")
	return sockPath, errPath
}

func readHelperDiag(errPath string, openStderr string) string {
	var parts []string
	if b, err := os.ReadFile(errPath); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			parts = append(parts, s)
		}
	}
	if s := strings.TrimSpace(openStderr); s != "" {
		parts = append(parts, s)
	}
	msg := strings.Join(parts, "; ")
	if len(msg) > 360 {
		msg = msg[:360] + "…"
	}
	return msg
}

func (b *DarwinBackend) CheckPermissions(ctx context.Context, prompt bool) (Permissions, error) {
	appPath, err := b.EnsureHelper(ctx)
	if err != nil {
		return Permissions{HelperReady: false, Error: err.Error()}, err
	}

	sockPath, errPath := newHelperIPCPaths()
	_ = os.Remove(sockPath)
	_ = os.Remove(errPath)
	defer os.Remove(sockPath)
	defer os.Remove(errPath)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return Permissions{HelperReady: false, Error: err.Error()}, err
	}
	_ = os.Chmod(sockPath, 0o600)
	defer ln.Close()

	timeout := 20 * time.Second
	if prompt {
		timeout = 65 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	openArgs := []string{
		"-n", "-g", "-W",
		"--stderr", errPath,
		appPath,
		"--args", "permissions",
		"--sock", sockPath,
		"--parent-pid", strconv.Itoa(os.Getpid()),
	}
	if prompt {
		openArgs = append(openArgs, "--prompt")
	}

	cmd := exec.Command("/usr/bin/open", openArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var openErrBuf syncBuffer
	cmd.Stderr = &openErrBuf
	if err := cmd.Start(); err != nil {
		return Permissions{HelperReady: false, Error: err.Error()}, err
	}

	openDone := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(openDone)
		_ = ln.Close()
	}()

	var helperPID int
	var mu sync.Mutex
	var conn net.Conn

	// Cancel watcher
	watchDone := make(chan struct{})
	go func() {
		select {
		case <-cctx.Done():
			_ = ln.Close()
			mu.Lock()
			c := conn
			pid := helperPID
			mu.Unlock()
			if c != nil {
				_ = c.Close()
			}
			if pid > 1 {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
			if cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		case <-watchDone:
		}
	}()
	defer close(watchDone)

	if uln, ok := ln.(*net.UnixListener); ok {
		_ = uln.SetDeadline(time.Now().Add(12 * time.Second))
	}
	accepted, aerr := ln.Accept()
	if aerr != nil {
		<-openDone
		diag := readHelperDiag(errPath, openErrBuf.String())
		if diag != "" {
			return Permissions{HelperReady: false, Error: diag}, fmt.Errorf("语音助手启动失败: %s", diag)
		}
		return Permissions{HelperReady: false, Error: aerr.Error()}, fmt.Errorf("语音助手连接超时: %w", aerr)
	}
	mu.Lock()
	conn = accepted
	mu.Unlock()
	defer accepted.Close()

	sc := bufio.NewScanner(accepted)
	sc.Buffer(make([]byte, 16*1024), 256*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var envelope struct {
			Kind string `json:"kind"`
			PID  int    `json:"pid"`
		}
		if json.Unmarshal([]byte(line), &envelope) == nil && envelope.Kind == "ready" {
			mu.Lock()
			helperPID = envelope.PID
			mu.Unlock()
			continue
		}
		var perms Permissions
		if uerr := json.Unmarshal([]byte(line), &perms); uerr == nil && (perms.Microphone != "" || perms.Speech != "" || perms.HelperReady) {
			perms.HelperReady = true
			return perms, nil
		}
	}

	diag := readHelperDiag(errPath, openErrBuf.String())
	if diag == "" {
		diag = "语音权限检测进程未返回结果"
	}
	return Permissions{HelperReady: false, Error: diag}, errors.New(diag)
}

func (b *DarwinBackend) OpenPermissionSettings(pane string) error {
	url := "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone"
	if pane == "speech" {
		url = "x-apple.systempreferences:com.apple.preference.security?Privacy_SpeechRecognition"
	}
	return exec.Command("/usr/bin/open", url).Start()
}

func (b *DarwinBackend) StartListening(ctx context.Context, opts ListenOptions, onEvent func(Event)) error {
	appPath, err := b.EnsureHelper(ctx)
	if err != nil {
		return err
	}
	_ = b.StopListening()

	sockPath, errPath := newHelperIPCPaths()
	_ = os.Remove(sockPath)
	_ = os.Remove(errPath)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return fmt.Errorf("创建语音 IPC 通道失败: %w", err)
	}
	_ = os.Chmod(sockPath, 0o600)

	openArgs := []string{
		"-n", "-g", "-W",
		"--stderr", errPath,
		appPath,
		"--args", "listen",
		"--sock", sockPath,
		"--parent-pid", strconv.Itoa(os.Getpid()),
	}
	if opts.Locale != "" {
		openArgs = append(openArgs, "--locale", opts.Locale)
	}
	if opts.UseSpeechRecognizer {
		openArgs = append(openArgs, "--speech")
	}
	if opts.RecordWAVPath != "" {
		openArgs = append(openArgs, "--wav", opts.RecordWAVPath)
	}
	if opts.SilenceMs > 0 {
		openArgs = append(openArgs, "--silence-ms", strconv.Itoa(opts.SilenceMs))
	}

	cmd := exec.Command("/usr/bin/open", openArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var openErrBuf syncBuffer
	cmd.Stderr = &openErrBuf
	if err := cmd.Start(); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		_ = os.Remove(errPath)
		return fmt.Errorf("启动语音助手失败: %w", err)
	}

	sess := &helperListenSession{
		ln:       ln,
		openCmd:  cmd,
		sockPath: sockPath,
		errPath:  errPath,
	}

	b.mu.Lock()
	b.activeSession = sess
	b.mu.Unlock()

	openDone := make(chan struct{})
	var openMu sync.Mutex
	var openWaitErr error
	go func() {
		werr := cmd.Wait()
		openMu.Lock()
		openWaitErr = werr
		openMu.Unlock()
		close(openDone)
		_ = ln.Close()
	}()

	doneCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			sess.kill()
		case <-doneCh:
		}
	}()

	go func() {
		defer close(doneCh)
		defer func() {
			_ = ln.Close()
			_ = os.Remove(sockPath)
			_ = os.Remove(errPath)
			b.mu.Lock()
			if b.activeSession == sess {
				b.activeSession = nil
			}
			b.mu.Unlock()
		}()

		if uln, ok := ln.(*net.UnixListener); ok {
			_ = uln.SetDeadline(time.Now().Add(15 * time.Second))
		}
		conn, aerr := ln.Accept()
		_ = ln.Close()

		if aerr != nil {
			if ctx.Err() == nil && onEvent != nil {
				select {
				case <-openDone:
				case <-time.After(300 * time.Millisecond):
				}
				openMu.Lock()
				werr := openWaitErr
				openMu.Unlock()
				diag := readHelperDiag(errPath, openErrBuf.String())
				if diag != "" {
					onEvent(Event{Kind: EventError, Error: fmt.Sprintf("语音采集启动失败: %s", diag)})
				} else if werr != nil {
					onEvent(Event{Kind: EventError, Error: fmt.Sprintf("语音采集进程意外退出: %v", werr)})
				} else {
					onEvent(Event{Kind: EventError, Error: fmt.Sprintf("语音采集连接超时: %v", aerr)})
				}
			}
			return
		}
		defer conn.Close()

		sess.mu.Lock()
		if sess.killed {
			sess.mu.Unlock()
			return
		}
		sess.conn = conn
		needStop := sess.stopRequested
		sess.mu.Unlock()

		if needStop {
			_, _ = io.WriteString(conn, "stop\n")
			if uc, ok := conn.(*net.UnixConn); ok {
				_ = uc.CloseWrite()
			}
		}

		sc := bufio.NewScanner(conn)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		sawTerminal := false
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var wire struct {
				Event
				PID int `json:"pid,omitempty"`
			}
			if err := json.Unmarshal([]byte(line), &wire); err != nil {
				continue
			}
			if wire.Kind == "ready" {
				if wire.PID > 1 {
					sess.mu.Lock()
					sess.helperPID = wire.PID
					sess.mu.Unlock()
				}
				continue
			}
			ev := wire.Event
			if ev.Kind == EventFinal || ev.Kind == EventSilence || ev.Kind == EventError || ev.Kind == EventPermission {
				sawTerminal = true
			}
			if onEvent != nil {
				onEvent(ev)
			}
		}

		// Wait briefly for `open -W` to finish and flush stderr
		select {
		case <-openDone:
		case <-time.After(800 * time.Millisecond):
		}
		openMu.Lock()
		waitErr := openWaitErr
		openMu.Unlock()

		if !sawTerminal && ctx.Err() == nil && onEvent != nil {
			sess.mu.Lock()
			wasStopped := sess.stopRequested || sess.killed
			sess.mu.Unlock()
			if wasStopped {
				onEvent(Event{Kind: EventFinal, WAVPath: opts.RecordWAVPath})
				return
			}
			diag := readHelperDiag(errPath, openErrBuf.String())
			if diag != "" {
				onEvent(Event{Kind: EventError, Error: fmt.Sprintf("语音采集进程意外退出: %s", diag)})
			} else if waitErr != nil {
				onEvent(Event{Kind: EventError, Error: fmt.Sprintf("语音采集进程意外退出: %v", waitErr)})
			} else {
				onEvent(Event{Kind: EventError, Error: "语音采集连接意外中断，请检查系统「麦克风」与「语音识别」权限"})
			}
		}
	}()
	return nil
}

// StopListening requests a graceful flush from the Swift helper (delivering final transcript & WAV).
func (b *DarwinBackend) StopListening() error {
	b.mu.Lock()
	sess := b.activeSession
	b.mu.Unlock()
	if sess == nil {
		return nil
	}
	sess.requestStop()
	// Safety fallback kill if helper takes > 1.5s to flush
	go func(s *helperListenSession) {
		time.Sleep(1500 * time.Millisecond)
		b.mu.Lock()
		stillActive := (b.activeSession == s)
		b.mu.Unlock()
		if stillActive {
			s.kill()
		}
	}(sess)
	return nil
}

func (b *DarwinBackend) Speak(ctx context.Context, opts SpeakOptions) error {
	text := strings.TrimSpace(opts.Text)
	if text == "" {
		return nil
	}
	sayBin := "/usr/bin/say"
	if _, err := os.Stat(sayBin); err != nil {
		var lerr error
		sayBin, lerr = exec.LookPath("say")
		if lerr != nil {
			return fmt.Errorf("macOS say command not found: %w", lerr)
		}
	}

	args := make([]string, 0, 6)
	voiceName := strings.TrimSpace(opts.VoiceName)
	if voiceName == "" {
		voiceName = b.pickVoiceForLocale(sayBin, opts.Locale, text)
	}
	if voiceName != "" {
		args = append(args, "-v", voiceName)
	}
	if opts.Rate > 0 {
		args = append(args, "-r", strconv.Itoa(opts.Rate))
	}
	args = append(args, text)

	cmd := exec.CommandContext(ctx, sayBin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}

	b.mu.Lock()
	b.speakCmd = cmd
	b.mu.Unlock()

	err := cmd.Wait()

	b.mu.Lock()
	if b.speakCmd == cmd {
		b.speakCmd = nil
	}
	b.mu.Unlock()

	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (b *DarwinBackend) StopSpeaking() error {
	b.mu.Lock()
	cmd := b.speakCmd
	b.speakCmd = nil
	b.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return nil
}

func (b *DarwinBackend) Close() error {
	_ = b.StopSpeaking()
	b.mu.Lock()
	sess := b.activeSession
	b.activeSession = nil
	b.mu.Unlock()
	if sess != nil {
		sess.kill()
	}
	return nil
}

func (b *DarwinBackend) pickVoiceForLocale(sayBin, locale, text string) string {
	b.voiceCacheOnce.Do(func() {
		b.voiceByPrefix = discoverMacVoices(sayBin)
	})
	// If text contains CJK runes, prefer a Mandarin voice even when locale is auto/en
	hasCJK := false
	for _, r := range text {
		if r >= 0x4E00 && r <= 0x9FFF {
			hasCJK = true
			break
		}
	}
	if hasCJK {
		if v := b.voiceByPrefix["zh"]; v != "" {
			return v
		}
	}
	lang := localeToISO639(locale)
	if lang != "" {
		if v := b.voiceByPrefix[lang]; v != "" {
			return v
		}
	}
	if v := b.voiceByPrefix["en"]; v != "" {
		return v
	}
	return ""
}

func discoverMacVoices(sayBin string) map[string]string {
	out, err := exec.Command(sayBin, "-v", "?").Output()
	if err != nil {
		return map[string]string{}
	}
	preferred := map[string][]string{
		"zh": {"Tingting", "Meijia", "Sinji", "Li-Mu", "Yu-shu"},
		"en": {"Samantha", "Alex", "Daniel", "Karen"},
		"ja": {"Kyoko", "Otoya"},
	}
	available := map[string][]string{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		loc := strings.ToLower(fields[len(fields)-1])
		name := strings.Join(fields[:len(fields)-1], " ")
		lang := loc
		if p := strings.IndexAny(loc, "_-"); p > 0 {
			lang = loc[:p]
		}
		available[lang] = append(available[lang], name)
	}
	res := map[string]string{}
	for lang, list := range available {
		if len(list) == 0 {
			continue
		}
		picked := list[0]
		if prefs, ok := preferred[lang]; ok {
		outer:
			for _, want := range prefs {
				for _, cand := range list {
					if strings.EqualFold(cand, want) {
						picked = cand
						break outer
					}
				}
			}
		}
		res[lang] = picked
	}
	return res
}
