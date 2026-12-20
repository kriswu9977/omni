package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// FFmpegInfo reports discovered local ffmpeg / ffprobe binaries.
type FFmpegInfo struct {
	FFmpegPath  string `json:"ffmpegPath"`
	FFprobePath string `json:"ffprobePath"`
	Available   bool   `json:"available"`
}

// MediaProbeResult holds probed stream metadata returned by ffprobe.
type MediaProbeResult struct {
	Path        string  `json:"path"`
	DurationSec float64 `json:"durationSec"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	FPS         float64 `json:"fps"`
	HasAudio    bool    `json:"hasAudio"`
	VideoCodec  string  `json:"videoCodec"`
	AudioCodec  string  `json:"audioCodec"`
	SizeBytes   int64   `json:"sizeBytes"`
}

// DiscoverFFmpeg locates ffmpeg and ffprobe on PATH or common Homebrew / Windows paths.
func DiscoverFFmpeg() FFmpegInfo {
	find := func(name string) string {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
		for _, cand := range []string{
			"/opt/homebrew/bin/" + name,
			"/usr/local/bin/" + name,
			"/usr/bin/" + name,
		} {
			if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
				return cand
			}
		}
		return ""
	}
	ff := find("ffmpeg")
	fp := find("ffprobe")
	return FFmpegInfo{
		FFmpegPath:  ff,
		FFprobePath: fp,
		Available:   ff != "",
	}
}

// FFmpegProbe inspects a video or audio file via ffprobe.
func FFmpegProbe(ctx context.Context, mediaPath string) (MediaProbeResult, error) {
	info := DiscoverFFmpeg()
	if info.FFprobePath == "" {
		return MediaProbeResult{}, fmt.Errorf("未检测到 ffprobe，请安装 FFmpeg")
	}
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, info.FFprobePath,
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		mediaPath,
	)
	out, err := cmd.Output()
	if err != nil {
		return MediaProbeResult{}, fmt.Errorf("ffprobe failed: %w", err)
	}
	var raw struct {
		Format struct {
			Duration string `json:"duration"`
			Size     string `json:"size"`
		} `json:"format"`
		Streams []struct {
			CodecType  string `json:"codec_type"`
			CodecName  string `json:"codec_name"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			RFrameRate string `json:"r_frame_rate"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return MediaProbeResult{}, err
	}
	res := MediaProbeResult{Path: mediaPath}
	res.DurationSec, _ = strconv.ParseFloat(raw.Format.Duration, 64)
	res.SizeBytes, _ = strconv.ParseInt(raw.Format.Size, 10, 64)
	for _, st := range raw.Streams {
		switch st.CodecType {
		case "video":
			res.Width = st.Width
			res.Height = st.Height
			res.VideoCodec = st.CodecName
			if parts := strings.Split(st.RFrameRate, "/"); len(parts) == 2 {
				num, _ := strconv.ParseFloat(parts[0], 64)
				den, _ := strconv.ParseFloat(parts[1], 64)
				if den > 0 {
					res.FPS = num / den
				}
			}
		case "audio":
			res.HasAudio = true
			res.AudioCodec = st.CodecName
		}
	}
	return res, nil
}

// FFmpegExtractFrames extracts representative PNG frames from videoPath for VLM visual consistency QA.
func FFmpegExtractFrames(ctx context.Context, videoPath, outDir string, intervalSec float64, maxFrames int) ([]string, error) {
	info := DiscoverFFmpeg()
	if !info.Available {
		return nil, fmt.Errorf("未检测到 ffmpeg，无法抽帧")
	}
	if intervalSec <= 0 {
		intervalSec = 2.0
	}
	if maxFrames <= 0 {
		maxFrames = 12
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	pattern := filepath.Join(outDir, "frame_%03d.png")
	fpsFilter := fmt.Sprintf("fps=1/%.3f", intervalSec)
	fctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(fctx, info.FFmpegPath,
		"-y", "-i", videoPath,
		"-vf", fpsFilter,
		"-frames:v", strconv.Itoa(maxFrames),
		pattern,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg extract frames failed: %v (%s)", err, strings.TrimSpace(stderr.String()))
	}
	matches, _ := filepath.Glob(filepath.Join(outDir, "frame_*.png"))
	return matches, nil
}

// FFmpegExtractLastFrame extracts the final rendered frame of videoPath into outPNG so the
// next continuous shot in the same scene group can chain directly from it (tail-frame continuity).
func FFmpegExtractLastFrame(ctx context.Context, videoPath, outPNG string) error {
	info := DiscoverFFmpeg()
	if !info.Available {
		return fmt.Errorf("未检测到 ffmpeg，无法抽取尾帧")
	}
	if _, err := os.Stat(videoPath); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPNG), 0o755); err != nil {
		return err
	}
	runExtract := func(args ...string) error {
		fctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(fctx, info.FFmpegPath, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%v (%s)", err, firstLineErr(stderr.String()))
		}
		fi, err := os.Stat(outPNG)
		if err != nil || fi.Size() < 256 {
			return fmt.Errorf("extracted tail frame is empty")
		}
		return nil
	}
	// Primary: fast reverse-seek near EOF to grab exact last frame
	if err := runExtract("-y", "-sseof", "-0.12", "-i", videoPath, "-update", "1", "-frames:v", "1", outPNG); err == nil {
		return nil
	}
	// Fallback for ultra-short clips (<0.12s): grab first/only frame
	return runExtract("-y", "-i", videoPath, "-update", "1", "-frames:v", "1", outPNG)
}

// FFmpegRenderFLFClip renders a smooth 9:16 H.264 clip transitioning continuously from firstImg
// (e.g. previous clip's tail frame) into lastImg (target shot keyframe) with subtle camera motion.
func FFmpegRenderFLFClip(ctx context.Context, firstImg, lastImg, outClipPath, cameraMove string, durSec float64, w, h, fps int) error {
	info := DiscoverFFmpeg()
	if !info.Available {
		return fmt.Errorf("未检测到 ffmpeg")
	}
	if w <= 0 {
		w = 720
	}
	if h <= 0 {
		h = 1280
	}
	if fps <= 0 {
		fps = 24
	}
	if durSec <= 0.8 {
		durSec = 4.0
	}
	if err := os.MkdirAll(filepath.Dir(outClipPath), 0o755); err != nil {
		return err
	}
	fadeDur := math.Min(0.65, durSec*0.32)
	offset := math.Max(0.15, durSec*0.42-fadeDur*0.5)
	firstDur := offset + fadeDur + 0.1
	secondDur := math.Max(0.5, durSec-offset+0.1)

	scaleCrop := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,fps=%d,format=yuv420p,setsar=1", w, h, w, h, fps)
	filter := fmt.Sprintf(
		"[0:v]%s,trim=duration=%.3f,setpts=PTS-STARTPTS[v0];[1:v]%s,trim=duration=%.3f,setpts=PTS-STARTPTS[v1];[v0][v1]xfade=transition=fade:duration=%.3f:offset=%.3f,trim=duration=%.3f,setpts=PTS-STARTPTS[vout]",
		scaleCrop, firstDur, scaleCrop, secondDur, fadeDur, offset, durSec,
	)
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, info.FFmpegPath,
		"-y",
		"-loop", "1", "-t", fmt.Sprintf("%.3f", firstDur), "-i", firstImg,
		"-loop", "1", "-t", fmt.Sprintf("%.3f", secondDur), "-i", lastImg,
		"-filter_complex", filter,
		"-map", "[vout]",
		"-t", fmt.Sprintf("%.3f", durSec),
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "veryfast", "-crf", "22",
		"-an", outClipPath,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// Fall back cleanly to standard single-frame zoompan on firstImg
		return FFmpegRenderShotClip(ctx, firstImg, outClipPath, cameraMove, durSec, w, h, fps)
	}
	return nil
}

// WriteASS writes a stylized ASS subtitle file suitable for Douyin / Reels / TikTok short dramas
// with bold pop styling, speaker prefix, dark outline/shadow, and vertical safe-zone margin.
func WriteASS(path string, sb *DramaStoryboard, style string) error {
	if sb == nil {
		return fmt.Errorf("storyboard is nil")
	}
	w := sb.Width
	if w <= 0 {
		w = 720
	}
	h := sb.Height
	if h <= 0 {
		h = 1280
	}
	primaryColor := "&H00FFFFFF"
	outlineColor := "&H00141414"
	fontSize := 42
	marginV := 210
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "ecommerce_bold":
		primaryColor = "&H0000E5FF" // vibrant gold-yellow in ASS BGR
		outlineColor = "&H00000000"
		fontSize = 48
		marginV = 230
	case "clean":
		fontSize = 36
		marginV = 180
	}

	var b strings.Builder
	b.WriteString("[Script Info]\n")
	b.WriteString("ScriptType: v4.00+\n")
	b.WriteString(fmt.Sprintf("PlayResX: %d\n", w))
	b.WriteString(fmt.Sprintf("PlayResY: %d\n", h))
	b.WriteString("WrapStyle: 1\n\n")
	b.WriteString("[V4+ Styles]\n")
	b.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	b.WriteString(fmt.Sprintf("Style: Default,PingFang SC,%d,%s,&H000000FF,%s,&H80000000,-1,0,0,0,100,100,1,0,1,3,2,2,42,42,%d,1\n\n",
		fontSize, primaryColor, outlineColor, marginV))
	b.WriteString("[Events]\n")
	b.WriteString("Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")

	for _, sh := range sb.Shots {
		txt := strings.TrimSpace(firstNonEmptyStr(sh.Subtitle, sh.Dialogue))
		if txt == "" {
			continue
		}
		start := sh.StartTimeSec + 0.15
		end := sh.EndTimeSec - 0.10
		if end <= start {
			end = sh.StartTimeSec + math.Max(1.0, sh.DurationSec)
		}
		line := strings.ReplaceAll(txt, "\n", `\N`)
		if sh.Speaker != "" && sh.Speaker != "旁白" {
			line = fmt.Sprintf(`{\c&H008CFF&}%s：{\r}%s`, sh.Speaker, line)
		}
		b.WriteString(fmt.Sprintf("Dialogue: 0,%s,%s,Default,%s,0,0,0,,%s\n",
			formatASSTime(start), formatASSTime(end), sh.Speaker, line))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func formatASSTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	cs := int64(math.Round(sec * 100))
	h := cs / 360000
	m := (cs % 360000) / 6000
	s := (cs % 6000) / 100
	c := cs % 100
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, c)
}

// FFmpegRenderShotClip converts a single keyframe image into a smooth animated 9:16 H.264 clip
// using zoompan camera motion (used as deterministic local video_gen backend when no cloud I2V API is set).
func FFmpegRenderShotClip(ctx context.Context, imgPath, outClipPath, cameraMove string, durSec float64, w, h, fps int) error {
	info := DiscoverFFmpeg()
	if !info.Available {
		return fmt.Errorf("未检测到 ffmpeg")
	}
	if w <= 0 {
		w = 720
	}
	if h <= 0 {
		h = 1280
	}
	if fps <= 0 {
		fps = 24
	}
	if durSec <= 0.5 {
		durSec = 3.0
	}
	frames := max(fps, int(math.Round(durSec*float64(fps))))
	zp := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,zoompan=z='min(zoom+0.0015,1.14)':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=%d:s=%dx%d:fps=%d",
		w, h, w, h, frames, w, h, fps)
	switch strings.ToLower(cameraMove) {
	case "zoom_out":
		zp = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,zoompan=z='if(lte(on,1),1.14,max(1.0,zoom-0.0015))':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=%d:s=%dx%d:fps=%d",
			w, h, w, h, frames, w, h, fps)
	case "pan_right":
		zp = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,zoompan=z='1.12':x='(iw-iw/zoom)*on/%d':y='ih/2-(ih/zoom/2)':d=%d:s=%dx%d:fps=%d",
			w, h, w, h, frames, frames, w, h, fps)
	case "pan_left":
		zp = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,zoompan=z='1.12':x='(iw-iw/zoom)*(1-on/%d)':y='ih/2-(ih/zoom/2)':d=%d:s=%dx%d:fps=%d",
			w, h, w, h, frames, frames, w, h, fps)
	}
	if err := os.MkdirAll(filepath.Dir(outClipPath), 0o755); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, info.FFmpegPath,
		"-y", "-loop", "1", "-i", imgPath,
		"-vf", zp,
		"-t", fmt.Sprintf("%.2f", durSec),
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "veryfast", "-crf", "22",
		"-an", outClipPath,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg shot clip failed: %v (%s)", err, firstLineErr(stderr.String()))
	}
	return nil
}

// FFmpegAssembleDrama performs cross-platform multi-track video editing:
// concatenating per-shot video clips (or animated keyframes), muxing master audio,
// optionally applying subtle anti-duplication color/scale tweaks, and burning stylized subtitles.
func FFmpegAssembleDrama(ctx context.Context, sb *DramaStoryboard, outMP4, subtitleStyle string, antiDup bool) (ComposerResult, error) {
	info := DiscoverFFmpeg()
	if !info.Available {
		return ComposerResult{}, fmt.Errorf("未检测到本地 ffmpeg，请安装后重试 (brew install ffmpeg / winget install Gyan.FFmpeg)")
	}
	if sb == nil || len(sb.Shots) == 0 {
		return ComposerResult{}, fmt.Errorf("storyboard has no shots")
	}
	w := sb.Width
	if w <= 0 {
		w = 720
	}
	h := sb.Height
	if h <= 0 {
		h = 1280
	}
	fps := sb.FPS
	if fps <= 0 {
		fps = 24
	}
	if err := os.MkdirAll(filepath.Dir(outMP4), 0o755); err != nil {
		return ComposerResult{}, err
	}

	tmpDir, err := os.MkdirTemp("", "omni-ffmpeg-edit-*")
	if err != nil {
		return ComposerResult{}, err
	}
	defer os.RemoveAll(tmpDir)

	var segs []assembledSeg
	totalDur := 0.0
	for i := range sb.Shots {
		sh := &sb.Shots[i]
		dur := sh.DurationSec
		if dur <= 0.5 {
			dur = 4.0
		}
		if sh.VideoClipPath != "" {
			if fi, serr := os.Stat(sh.VideoClipPath); serr == nil && fi.Size() > 1024 {
				// Probe actual clip duration and reconcile drift-free to exact target duration `dur`
				normPath := filepath.Join(tmpDir, fmt.Sprintf("seg_%03d.mp4", i+1))
				vf := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,fps=%d,setsar=1", w, h, w, h, fps)
				if pr, perr := FFmpegProbe(ctx, sh.VideoClipPath); perr == nil && pr.DurationSec > 0.1 {
					sh.ActualDurSec = math.Round(pr.DurationSec*100) / 100
					if pr.DurationSec < dur-0.06 {
						if pr.DurationSec >= dur*0.90 {
							// Subtle imperceptible tempo stretch (<= 1.11x) to match audio/timeline cleanly
							factor := dur / pr.DurationSec
							vf += fmt.Sprintf(",setpts=%.4f*PTS", factor)
						} else {
							// Pad remaining duration smoothly using cloned last frame so audio never drifts
							pad := dur - pr.DurationSec + 0.15
							vf += fmt.Sprintf(",tpad=stop_mode=clone:stop_duration=%.3f", pad)
						}
					}
				}
				nctx, ncancel := context.WithTimeout(ctx, 60*time.Second)
				ncmd := exec.CommandContext(nctx, info.FFmpegPath,
					"-y", "-i", sh.VideoClipPath,
					"-t", fmt.Sprintf("%.3f", dur),
					"-vf", vf,
					"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "veryfast", "-crf", "21", "-an", normPath,
				)
				nerr := ncmd.Run()
				ncancel()
				if nerr == nil {
					segs = append(segs, assembledSeg{path: normPath, dur: dur, transition: sh.Transition, contMode: sh.ContinuityMode})
					totalDur += dur
					continue
				}
			}
		}
		if sh.KeyframePath != "" {
			segPath := filepath.Join(tmpDir, fmt.Sprintf("seg_%03d.mp4", i+1))
			if err := FFmpegRenderShotClip(ctx, sh.KeyframePath, segPath, sh.CameraMove, dur, w, h, fps); err != nil {
				return ComposerResult{}, fmt.Errorf("shot %s render: %w", sh.ID, err)
			}
			sh.ActualDurSec = dur
			segs = append(segs, assembledSeg{path: segPath, dur: dur, transition: sh.Transition, contMode: sh.ContinuityMode})
			totalDur += dur
		}
	}
	if len(segs) == 0 {
		return ComposerResult{}, fmt.Errorf("no valid shot video clips or keyframes to assemble")
	}

	// Stitch segments: use smooth xfade only on scene_switch transitions when segment count is moderate,
	// keeping frame-accurate cuts on chain_tail continuations, with automatic concat demuxer fallback.
	stitchedVideo := filepath.Join(tmpDir, "stitched.mp4")
	hasSceneSwitchFade := false
	for idx := 1; idx < len(segs); idx++ {
		if segs[idx].contMode == "scene_switch" && (segs[idx].transition == "fade" || segs[idx].transition == "dissolve" || segs[idx].transition == "flash") {
			hasSceneSwitchFade = true
			break
		}
	}
	usedXfade := false
	if hasSceneSwitchFade && len(segs) >= 2 && len(segs) <= 36 {
		if err := ffmpegStitchWithTransitions(ctx, info.FFmpegPath, segs, stitchedVideo); err == nil {
			usedXfade = true
		}
	}

	var baseInputArgs []string
	if usedXfade {
		baseInputArgs = []string{"-y", "-i", stitchedVideo}
	} else {
		concatList := filepath.Join(tmpDir, "concat.txt")
		var clSB strings.Builder
		for _, sg := range segs {
			escaped := strings.ReplaceAll(filepath.ToSlash(sg.path), "'", `'\''`)
			clSB.WriteString(fmt.Sprintf("file '%s'\n", escaped))
		}
		if err := os.WriteFile(concatList, []byte(clSB.String()), 0o644); err != nil {
			return ComposerResult{}, err
		}
		baseInputArgs = []string{"-y", "-f", "concat", "-safe", "0", "-i", concatList}
	}

	args := baseInputArgs
	hasAudio := false
	if sb.MasterAudio != "" {
		if fi, serr := os.Stat(sb.MasterAudio); serr == nil && fi.Size() > 44 {
			args = append(args, "-i", sb.MasterAudio)
			hasAudio = true
		}
	}

	var vfParts []string
	if antiDup {
		vfParts = append(vfParts, "eq=contrast=1.02:saturation=1.03")
	}
	// Burn ASS subtitles if libass filter is available (fallback cleanly without subtitles if unavailable)
	assPath := sb.SubtitleASS
	if assPath == "" && sb.SubtitleSRT != "" {
		assPath = strings.TrimSuffix(sb.SubtitleSRT, filepath.Ext(sb.SubtitleSRT)) + ".ass"
		_ = WriteASS(assPath, sb, subtitleStyle)
		sb.SubtitleASS = assPath
	}

	runAssemble := func(withSub bool) error {
		runArgs := append([]string(nil), args...)
		filters := append([]string(nil), vfParts...)
		if withSub && assPath != "" {
			if _, serr := os.Stat(assPath); serr == nil {
				esc := strings.ReplaceAll(filepath.ToSlash(assPath), ":", `\:`)
				esc = strings.ReplaceAll(esc, "'", `\'`)
				filters = append(filters, fmt.Sprintf("ass='%s'", esc))
			}
		}
		if len(filters) > 0 {
			runArgs = append(runArgs, "-vf", strings.Join(filters, ","))
		}
		if hasAudio {
			runArgs = append(runArgs, "-map", "0:v:0", "-map", "1:a:0", "-c:a", "aac", "-b:a", "192k", "-shortest")
		} else {
			runArgs = append(runArgs, "-an")
		}
		runArgs = append(runArgs, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "veryfast", "-crf", "21", "-movflags", "+faststart", outMP4)
		ectx, ecancel := context.WithTimeout(ctx, 240*time.Second)
		defer ecancel()
		cmd := exec.CommandContext(ectx, info.FFmpegPath, runArgs...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%v (%s)", err, firstLineErr(stderr.String()))
		}
		return nil
	}

	if err := runAssemble(true); err != nil {
		// Retry once without libass burn-in in case local ffmpeg wasn't compiled with libass
		if err2 := runAssemble(false); err2 != nil {
			return ComposerResult{}, fmt.Errorf("ffmpeg assemble failed: %w", err2)
		}
	}

	fi, err := os.Stat(outMP4)
	if err != nil {
		return ComposerResult{}, err
	}
	actualDur := totalDur
	if pr, perr := FFmpegProbe(ctx, outMP4); perr == nil && pr.DurationSec > 0.1 {
		actualDur = math.Round(pr.DurationSec*10) / 10
	}
	sb.ActualDurationSec = actualDur
	return ComposerResult{
		OK:        true,
		Output:    outMP4,
		Cover:     sb.CoverPNG,
		Duration:  actualDur,
		SizeBytes: fi.Size(),
		Width:     w,
		Height:    h,
		FPS:       fps,
		Shots:     len(sb.Shots),
	}, nil
}

type assembledSeg struct {
	path       string
	dur        float64
	transition string
	contMode   string
}

// ffmpegStitchWithTransitions joins normalized segments into a single H.264 stream,
// applying smooth xfade transitions only on scene_switch boundaries while keeping
// frame-accurate cuts on chain_tail continuations.
func ffmpegStitchWithTransitions(ctx context.Context, ffmpegBin string, segs []assembledSeg, outPath string) error {
	if len(segs) < 2 {
		return fmt.Errorf("need >=2 segments")
	}
	args := []string{"-y"}
	for _, sg := range segs {
		args = append(args, "-i", sg.path)
	}
	var filterParts []string
	for i := range segs {
		filterParts = append(filterParts, fmt.Sprintf("[%d:v]settb=AVTB,setpts=PTS-STARTPTS[v%d]", i, i))
	}
	curLabel := "[v0]"
	curTimeline := segs[0].dur
	for i := 1; i < len(segs); i++ {
		nextIn := fmt.Sprintf("[v%d]", i)
		outLbl := fmt.Sprintf("[m%d]", i)
		if i == len(segs)-1 {
			outLbl = "[vout]"
		}
		isSwitchFade := segs[i].contMode == "scene_switch" &&
			(segs[i].transition == "fade" || segs[i].transition == "dissolve" || segs[i].transition == "flash")
		if isSwitchFade && curTimeline > 0.6 && segs[i].dur > 0.6 {
			fadeDur := 0.35
			if segs[i].transition == "flash" {
				fadeDur = 0.20
			}
			offset := math.Max(0.05, curTimeline-fadeDur)
			xfType := "fade"
			if segs[i].transition == "flash" {
				xfType = "fadewhite"
			}
			filterParts = append(filterParts, fmt.Sprintf("%s%sxfade=transition=%s:duration=%.3f:offset=%.3f%s",
				curLabel, nextIn, xfType, fadeDur, offset, outLbl))
			curTimeline = offset + segs[i].dur
		} else {
			// Seamless frame-accurate cut (no overlap loss for tail-chained clips!)
			filterParts = append(filterParts, fmt.Sprintf("%s%sconcat=n=2:v=1:a=0%s", curLabel, nextIn, outLbl))
			curTimeline += segs[i].dur
		}
		curLabel = outLbl
	}
	args = append(args,
		"-filter_complex", strings.Join(filterParts, ";"),
		"-map", "[vout]",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-preset", "veryfast", "-crf", "21", "-an", outPath,
	)
	sctx, scancel := context.WithTimeout(ctx, 240*time.Second)
	defer scancel()
	cmd := exec.CommandContext(sctx, ffmpegBin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("xfade stitch failed: %v (%s)", err, firstLineErr(stderr.String()))
	}
	return nil
}

func firstLineErr(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l != "" {
			if len(l) > 180 {
				return l[:180] + "…"
			}
			return l
		}
	}
	return ""
}
