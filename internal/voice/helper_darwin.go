//go:build darwin

package voice

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"omni/internal/store"
)

//go:embed helper/omni-voice-helper.swift
var helperSwiftSource []byte

// NewDefaultBackend returns the macOS native voice backend (AVAudioEngine + SFSpeechRecognizer + say).
func NewDefaultBackend() Backend {
	return &DarwinBackend{}
}

// DarwinBackend drives the embedded Swift helper for mic capture / Apple Speech Recognition
// and uses macOS native `say` for crisp, low-latency, instantly interruptible TTS.
type DarwinBackend struct {
	mu          sync.Mutex
	binPath     string
	listenCmd   *exec.Cmd
	listenStdin io.WriteCloser
	speakCmd    *exec.Cmd

	voiceCacheOnce sync.Once
	voiceByPrefix  map[string]string
}

// EnsureHelper compiles helper/omni-voice-helper.swift once into ~/.omni/bin/omni-voice-helper-<hash>.
func (b *DarwinBackend) EnsureHelper(ctx context.Context) (string, error) {
	b.mu.Lock()
	cached := b.binPath
	b.mu.Unlock()
	if cached != "" {
		if st, err := os.Stat(cached); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return cached, nil
		}
	}

	sum := sha256.Sum256(helperSwiftSource)
	shortHash := hex.EncodeToString(sum[:6])
	binDir := store.BinDir()
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", fmt.Errorf("create voice helper dir: %w", err)
	}
	outPath := filepath.Join(binDir, "omni-voice-helper-"+shortHash)
	if st, err := os.Stat(outPath); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
		b.mu.Lock()
		b.binPath = outPath
		b.mu.Unlock()
		return outPath, nil
	}

	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		swiftc = "/usr/bin/swiftc"
		if _, serr := os.Stat(swiftc); serr != nil {
			return "", errors.New("未检测到 swiftc（请安装 Xcode Command Line Tools: xcode-select --install）")
		}
	}

	srcPath := filepath.Join(binDir, "omni-voice-helper-"+shortHash+".swift")
	if err := os.WriteFile(srcPath, helperSwiftSource, 0o600); err != nil {
		return "", fmt.Errorf("write voice helper source: %w", err)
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
		return "", fmt.Errorf("编译 macOS 语音助手失败: %v (%s)", err, msg)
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

func (b *DarwinBackend) CheckPermissions(ctx context.Context, prompt bool) (Permissions, error) {
	bin, err := b.EnsureHelper(ctx)
	if err != nil {
		return Permissions{HelperReady: false, Error: err.Error()}, err
	}
	args := []string{"permissions"}
	if prompt {
		args = append(args, "--prompt")
	}
	cctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, bin, args...).CombinedOutput()
	if err != nil {
		return Permissions{HelperReady: false, Error: strings.TrimSpace(string(out))}, err
	}
	var perms Permissions
	if uerr := json.Unmarshal(bytesTrimSpace(out), &perms); uerr != nil {
		return Permissions{HelperReady: false, Error: uerr.Error()}, uerr
	}
	perms.HelperReady = true
	return perms, nil
}

func (b *DarwinBackend) OpenPermissionSettings(pane string) error {
	url := "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone"
	if pane == "speech" {
		url = "x-apple.systempreferences:com.apple.preference.security?Privacy_SpeechRecognition"
	}
	return exec.Command("/usr/bin/open", url).Start()
}

func (b *DarwinBackend) StartListening(ctx context.Context, opts ListenOptions, onEvent func(Event)) error {
	bin, err := b.EnsureHelper(ctx)
	if err != nil {
		return err
	}
	_ = b.StopListening()

	args := []string{"listen"}
	if opts.Locale != "" {
		args = append(args, "--locale", opts.Locale)
	}
	if opts.UseSpeechRecognizer {
		args = append(args, "--speech")
	}
	if opts.RecordWAVPath != "" {
		args = append(args, "--wav", opts.RecordWAVPath)
	}
	if opts.SilenceMs > 0 {
		args = append(args, "--silence-ms", strconv.Itoa(opts.SilenceMs))
	}

	cmd := exec.Command(bin, args...)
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

	b.mu.Lock()
	b.listenCmd = cmd
	b.listenStdin = stdin
	b.mu.Unlock()

	// Cancel watcher: kill subprocess if ctx is canceled
	doneCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			b.killListenProcess(cmd)
		case <-doneCh:
		}
	}()

	// Stream JSON lines from helper stdout
	go func() {
		defer close(doneCh)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		sawTerminal := false
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var ev Event
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				continue
			}
			if ev.Kind == EventFinal || ev.Kind == EventSilence || ev.Kind == EventError || ev.Kind == EventPermission {
				sawTerminal = true
			}
			if onEvent != nil {
				onEvent(ev)
			}
		}
		waitErr := cmd.Wait()
		b.mu.Lock()
		if b.listenCmd == cmd {
			b.listenCmd = nil
			b.listenStdin = nil
		}
		b.mu.Unlock()

		if !sawTerminal && ctx.Err() == nil && onEvent != nil {
			if waitErr != nil {
				onEvent(Event{Kind: EventError, Error: fmt.Sprintf("语音采集进程意外退出: %v", waitErr)})
			} else {
				onEvent(Event{Kind: EventFinal, WAVPath: opts.RecordWAVPath})
			}
		}
	}()
	return nil
}

// StopListening requests a graceful flush from the Swift helper (delivering final transcript & WAV).
func (b *DarwinBackend) StopListening() error {
	b.mu.Lock()
	stdin := b.listenStdin
	cmd := b.listenCmd
	b.listenStdin = nil
	b.mu.Unlock()

	if stdin != nil {
		_, _ = io.WriteString(stdin, "stop\n")
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		// Safety fallback kill if helper takes > 1.5s to flush
		go func(c *exec.Cmd) {
			time.Sleep(1500 * time.Millisecond)
			b.killListenProcess(c)
		}(cmd)
	}
	return nil
}

func (b *DarwinBackend) killListenProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	b.mu.Lock()
	active := (b.listenCmd == cmd)
	b.mu.Unlock()
	if active {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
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
	cmd := b.listenCmd
	stdin := b.listenStdin
	b.listenCmd = nil
	b.listenStdin = nil
	b.mu.Unlock()
	if stdin != nil {
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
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

func bytesTrimSpace(in []byte) []byte {
	return []byte(strings.TrimSpace(string(in)))
}
