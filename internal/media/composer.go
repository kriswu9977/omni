package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"omni/internal/store"
)

//go:embed helper/omni-video-composer.swift
var videoComposerSwiftSource []byte

// ComposerResult is the JSON summary emitted by omni-video-composer.
type ComposerResult struct {
	OK        bool    `json:"ok"`
	Output    string  `json:"output"`
	Cover     string  `json:"cover,omitempty"`
	Duration  float64 `json:"duration"`
	SizeBytes int64   `json:"size_bytes"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	FPS       int     `json:"fps"`
	Shots     int     `json:"shots"`
	Error     string  `json:"error,omitempty"`
}

var (
	composerMu  sync.Mutex
	composerBin string
)

// EnsureVideoComposer compiles and caches the native macOS AVFoundation video composer binary
// at ~/.omni/bin/omni-video-composer-<hash>. Subsequent calls return instantly (<1ms).
func EnsureVideoComposer(ctx context.Context) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("native AVFoundation video composer is only supported on macOS")
	}
	sum := sha256.Sum256(videoComposerSwiftSource)
	shortHash := hex.EncodeToString(sum[:6])

	binDir := filepath.Join(store.HomeDir(), "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", fmt.Errorf("create bin dir: %w", err)
	}
	outPath := filepath.Join(binDir, "omni-video-composer-"+shortHash)

	composerMu.Lock()
	if composerBin == outPath {
		if fi, err := os.Stat(outPath); err == nil && !fi.IsDir() {
			composerMu.Unlock()
			return outPath, nil
		}
	}
	composerMu.Unlock()

	if fi, err := os.Stat(outPath); err == nil && !fi.IsDir() {
		composerMu.Lock()
		composerBin = outPath
		composerMu.Unlock()
		return outPath, nil
	}

	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		swiftc = "/usr/bin/swiftc"
		if _, serr := os.Stat(swiftc); serr != nil {
			return "", errors.New("未检测到 swiftc（请安装 Xcode Command Line Tools: xcode-select --install）")
		}
	}

	composerMu.Lock()
	defer composerMu.Unlock()
	if fi, err := os.Stat(outPath); err == nil && !fi.IsDir() {
		composerBin = outPath
		return outPath, nil
	}

	srcPath := filepath.Join(binDir, "omni-video-composer-"+shortHash+".swift")
	if err := os.WriteFile(srcPath, videoComposerSwiftSource, 0o600); err != nil {
		return "", fmt.Errorf("write swift composer source: %w", err)
	}
	defer os.Remove(srcPath)

	tmpOut := outPath + ".tmp"
	modCache := filepath.Join(os.TempDir(), "omni-swift-modcache")
	_ = os.MkdirAll(modCache, 0o755)
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, swiftc, "-O", "-parse-as-library", "-module-cache-path", modCache, "-o", tmpOut, srcPath)
	cmd.Env = append(os.Environ(), "TMPDIR="+os.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(tmpOut)
		msg := strings.TrimSpace(string(out))
		if len(msg) > 500 {
			msg = msg[:500] + "…"
		}
		return "", fmt.Errorf("compile omni-video-composer failed: %v (%s)", err, msg)
	}
	if err := os.Chmod(tmpOut, 0o755); err != nil {
		_ = os.Remove(tmpOut)
		return "", err
	}
	if err := os.Rename(tmpOut, outPath); err != nil {
		_ = os.Remove(tmpOut)
		return "", err
	}
	composerBin = outPath
	return outPath, nil
}

// RunVideoComposer runs `omni-video-composer <keyframes|compose> <manifestPath>`.
func RunVideoComposer(ctx context.Context, subcmd, manifestPath string) (ComposerResult, error) {
	return runVideoComposerArgs(ctx, subcmd, manifestPath)
}

func runVideoComposerArgs(ctx context.Context, args ...string) (ComposerResult, error) {
	bin, err := EnsureVideoComposer(ctx)
	if err != nil {
		return ComposerResult{}, err
	}
	timeout := 180 * time.Second
	if len(args) > 0 && (args[0] == "keyframes" || args[0] == "lastframe" || args[0] == "probe") {
		timeout = 60 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var res ComposerResult
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "{") {
			if json.Unmarshal([]byte(line), &res) == nil {
				break
			}
		}
	}
	if runErr != nil {
		errTxt := firstNonEmptyStr(res.Error, strings.TrimSpace(stderr.String()), runErr.Error())
		return res, errors.New(errTxt)
	}
	if !res.OK {
		return res, errors.New(firstNonEmptyStr(res.Error, "video composer returned ok=false"))
	}
	return res, nil
}

// ExtractLastFrame extracts the final video frame of videoPath into outPNG.
// It uses cross-platform FFmpeg when available and falls back to macOS native AVFoundation.
func ExtractLastFrame(ctx context.Context, videoPath, outPNG string) error {
	if DiscoverFFmpeg().Available {
		if err := FFmpegExtractLastFrame(ctx, videoPath, outPNG); err == nil {
			return nil
		}
	}
	if runtime.GOOS == "darwin" {
		if err := os.MkdirAll(filepath.Dir(outPNG), 0o755); err != nil {
			return err
		}
		_, err := runVideoComposerArgs(ctx, "lastframe", videoPath, outPNG)
		return err
	}
	return FFmpegExtractLastFrame(ctx, videoPath, outPNG)
}

// ProbeClipDuration probes a media clip's actual duration in seconds using ffprobe
// when installed, or macOS native AVFoundation otherwise.
func ProbeClipDuration(ctx context.Context, videoPath string) (float64, error) {
	if pr, err := FFmpegProbe(ctx, videoPath); err == nil && pr.DurationSec > 0 {
		return pr.DurationSec, nil
	}
	if runtime.GOOS == "darwin" {
		res, err := runVideoComposerArgs(ctx, "probe", videoPath)
		if err == nil && res.Duration > 0 {
			return res.Duration, nil
		}
		if err != nil {
			return 0, err
		}
	}
	return 0, errors.New("unable to probe video duration")
}

// renderGoFallbackKeyframePNG writes a clean 9:16 cinema gradient PNG in pure Go if swiftc is unavailable.
func renderGoFallbackKeyframePNG(path string, w, h int, mood string, shotIdx int) error {
	if w <= 0 {
		w = 720
	}
	if h <= 0 {
		h = 1280
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	topR, topG, topB := 16.0, 24.0, 48.0
	accR, accG, accB := 112.0, 152.0, 255.0
	switch strings.ToLower(mood) {
	case "romance":
		topR, topG, topB = 48, 22, 58
		accR, accG, accB = 246, 138, 174
	case "ancient":
		topR, topG, topB = 18, 36, 40
		accR, accG, accB = 232, 184, 92
	case "action":
		topR, topG, topB = 44, 20, 22
		accR, accG, accB = 248, 132, 58
	case "cyber":
		topR, topG, topB = 12, 18, 44
		accR, accG, accB = 46, 224, 245
	}
	cx := float64(w) * (0.35 + 0.30*float64(shotIdx%3)/2.0)
	cy := float64(h) * 0.38
	maxRad := float64(w) * 0.78

	for y := 0; y < h; y++ {
		t := float64(y) / float64(h)
		for x := 0; x < w; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Sqrt(dx*dx + dy*dy)
			glow := math.Max(0, 1.0-dist/maxRad)
			glow = glow * glow * 0.45
			r := topR*(1-0.55*t) + accR*glow
			g := topG*(1-0.55*t) + accG*glow
			b := topB*(1-0.55*t) + accB*glow
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(math.Min(255, math.Max(0, r))),
				G: uint8(math.Min(255, math.Max(0, g))),
				B: uint8(math.Min(255, math.Max(0, b))),
				A: 255,
			})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
