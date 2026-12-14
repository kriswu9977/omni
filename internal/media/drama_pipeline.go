package media

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DramaPipeline coordinates real media generation across the AI Short Drama workflow DAG:
// Storyboard JSON -> 9:16 Keyframes (PNG) -> Character TTS + BGM + SRT -> Hardware H.264 + AAC MP4!
type DramaPipeline struct {
	mu           sync.Mutex
	kfMu         sync.Mutex
	audioMu      sync.Mutex
	WorkDir      string
	RunDir       string
	DramaDir     string // <WorkDir>/drama (or <RunDir>/drama when no local workspace)
	AssetsDir    string // <DramaDir>/assets
	OutputDir    string // <DramaDir>/output
	ImageCfg     ImageAPIConfig
	Storyboard   *DramaStoryboard
	KeyframesRes *KeyframeBuildResult
	AudioRes     *AudioBuildResult
	FinalRes     *ComposerResult
	FinalMP4Path string // canonical path in DramaDir/output/ep01_final_9x16.mp4
	RunMP4Path   string // mirrored copy in RunDir/ep01_final_9x16.mp4
	CoverPath    string
}

func cloneStoryboard(sb *DramaStoryboard) *DramaStoryboard {
	if sb == nil {
		return nil
	}
	cp := *sb
	if len(sb.Shots) > 0 {
		cp.Shots = make([]ShotSpec, len(sb.Shots))
		copy(cp.Shots, sb.Shots)
	}
	return &cp
}

// NewDramaPipeline initializes output folders for an AI Short Drama workflow run.
func NewDramaPipeline(workDir, runDir string, imgCfg ImageAPIConfig) *DramaPipeline {
	dramaDir := filepath.Join(runDir, "drama")
	if workDir != "" {
		if fi, err := os.Stat(workDir); err == nil && fi.IsDir() {
			dramaDir = filepath.Join(workDir, "drama")
		}
	}
	assetsDir := filepath.Join(dramaDir, "assets")
	outputDir := filepath.Join(dramaDir, "output")
	_ = os.MkdirAll(filepath.Join(assetsDir, "keyframes"), 0o755)
	_ = os.MkdirAll(filepath.Join(assetsDir, "clips"), 0o755)
	_ = os.MkdirAll(filepath.Join(assetsDir, "audio"), 0o755)
	_ = os.MkdirAll(outputDir, 0o755)

	return &DramaPipeline{
		WorkDir:   workDir,
		RunDir:    runDir,
		DramaDir:  dramaDir,
		AssetsDir: assetsDir,
		OutputDir: outputDir,
		ImageCfg:  imgCfg,
	}
}

// EnsureStoryboard parses and persists the canonical drama/ep01_storyboard.json from upstream Agent outputs.
func (p *DramaPipeline) EnsureStoryboard(brief, bibleText, scriptText, storyboardText string) *DramaStoryboard {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Storyboard != nil && len(p.Storyboard.Shots) > 0 {
		return cloneStoryboard(p.Storyboard)
	}
	sb := LoadOrParseStoryboard(p.WorkDir, brief, bibleText, scriptText, storyboardText)
	p.Storyboard = sb
	_ = SaveStoryboardJSON(filepath.Join(p.DramaDir, "ep01_storyboard.json"), sb)
	if p.RunDir != "" {
		_ = SaveStoryboardJSON(filepath.Join(p.RunDir, "ep01_storyboard.json"), sb)
	}
	return cloneStoryboard(sb)
}

// RunKeyframesStage generates 9:16 keyframe PNGs and poster cover for all shots in the storyboard.
func (p *DramaPipeline) RunKeyframesStage(ctx context.Context, brief, bible, script, storyboard string) (KeyframeBuildResult, error) {
	p.kfMu.Lock()
	defer p.kfMu.Unlock()

	sbCopy := p.EnsureStoryboard(brief, bible, script, storyboard)
	p.mu.Lock()
	if p.KeyframesRes != nil {
		res := *p.KeyframesRes
		p.mu.Unlock()
		return res, nil
	}
	p.mu.Unlock()

	res, err := GenerateKeyframes(ctx, sbCopy, p.AssetsDir, p.ImageCfg)
	if err != nil {
		return res, err
	}
	p.mu.Lock()
	if p.Storyboard != nil {
		for i := range p.Storyboard.Shots {
			if i < len(sbCopy.Shots) && sbCopy.Shots[i].KeyframePath != "" {
				p.Storyboard.Shots[i].KeyframePath = sbCopy.Shots[i].KeyframePath
			}
		}
		if sbCopy.CoverPNG != "" {
			p.Storyboard.CoverPNG = sbCopy.CoverPNG
		}
	}
	p.KeyframesRes = &res
	p.CoverPath = res.CoverPath
	p.mu.Unlock()
	if p.RunDir != "" && res.CoverPath != "" {
		_ = copyFile(res.CoverPath, filepath.Join(p.RunDir, "cover_9x16.png"))
	}
	return res, nil
}

// RunAudioStage synthesizes multi-character TTS voiceovers, mixes stereo mood BGM with ducking,
// and generates millisecond-accurate drama/assets/ep01.srt.
func (p *DramaPipeline) RunAudioStage(ctx context.Context, brief, bible, script, storyboard string) (AudioBuildResult, error) {
	p.audioMu.Lock()
	defer p.audioMu.Unlock()

	sbCopy := p.EnsureStoryboard(brief, bible, script, storyboard)
	p.mu.Lock()
	if p.AudioRes != nil {
		res := *p.AudioRes
		p.mu.Unlock()
		return res, nil
	}
	p.mu.Unlock()

	res, err := BuildMasterAudioAndSRT(ctx, sbCopy, p.AssetsDir)
	if err != nil {
		return res, err
	}
	p.mu.Lock()
	if p.Storyboard != nil {
		for i := range p.Storyboard.Shots {
			if i < len(sbCopy.Shots) {
				p.Storyboard.Shots[i].AudioPath = sbCopy.Shots[i].AudioPath
				p.Storyboard.Shots[i].AudioDurSec = sbCopy.Shots[i].AudioDurSec
				p.Storyboard.Shots[i].StartTimeSec = sbCopy.Shots[i].StartTimeSec
				p.Storyboard.Shots[i].EndTimeSec = sbCopy.Shots[i].EndTimeSec
				if sbCopy.Shots[i].DurationSec > 0 {
					p.Storyboard.Shots[i].DurationSec = sbCopy.Shots[i].DurationSec
				}
			}
		}
		p.Storyboard.MasterAudio = sbCopy.MasterAudio
		p.Storyboard.SubtitleSRT = sbCopy.SubtitleSRT
	}
	p.AudioRes = &res
	p.mu.Unlock()
	if p.RunDir != "" {
		_ = copyFile(res.SRTPath, filepath.Join(p.RunDir, "ep01.srt"))
	}
	return res, nil
}

// RunClipsPrepStage prepares the per-shot motion manifest & clip list ready for mastering.
func (p *DramaPipeline) RunClipsPrepStage(ctx context.Context, brief, bible, script, storyboard string) (string, error) {
	kfRes, err := p.RunKeyframesStage(ctx, brief, bible, script, storyboard)
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	sb := cloneStoryboard(p.Storyboard)
	p.mu.Unlock()

	var listSB strings.Builder
	for _, sh := range sb.Shots {
		listSB.WriteString(fmt.Sprintf("# %s (%s · %.1fs · %s)\nfile '%s'\nduration %.2f\n",
			sh.ID, sh.Title, sh.DurationSec, sh.CameraMove, sh.KeyframePath, sh.DurationSec))
	}
	listPath := filepath.Join(p.AssetsDir, "clips", "list.txt")
	_ = os.WriteFile(listPath, []byte(listSB.String()), 0o644)

	manifestPath := filepath.Join(p.AssetsDir, "manifest.json")
	_ = SaveStoryboardJSON(manifestPath, sb)

	return fmt.Sprintf("已完成 %d 个 9:16 分镜视觉与运镜轨道编排（引擎：%s）\n- 关键帧目录：`%s`\n- 运镜清单：`%s`",
		len(sb.Shots), kfRes.EngineLabel, filepath.Join(p.AssetsDir, "keyframes"), listPath), nil
}

// RunMasterMP4Stage ensures keyframes + audio + SRT are ready, then hardware-encodes a real
// QuickTime/Douyin-playable 9:16 H.264 + AAC .mp4 short drama video!
func (p *DramaPipeline) RunMasterMP4Stage(ctx context.Context, brief, bible, script, storyboard string) (ComposerResult, error) {
	if _, err := p.RunKeyframesStage(ctx, brief, bible, script, storyboard); err != nil {
		return ComposerResult{}, fmt.Errorf("keyframes stage failed: %w", err)
	}
	if _, err := p.RunAudioStage(ctx, brief, bible, script, storyboard); err != nil {
		return ComposerResult{}, fmt.Errorf("audio stage failed: %w", err)
	}

	p.mu.Lock()
	outMP4 := filepath.Join(p.OutputDir, "ep01_final_9x16.mp4")
	p.Storyboard.OutputMP4 = outMP4
	sb := cloneStoryboard(p.Storyboard)
	p.mu.Unlock()

	manifestPath := filepath.Join(p.AssetsDir, "manifest.json")
	if err := SaveStoryboardJSON(manifestPath, sb); err != nil {
		return ComposerResult{}, err
	}

	res, err := RunVideoComposer(ctx, "compose", manifestPath)
	if err != nil {
		return res, err
	}

	runMP4 := ""
	if p.RunDir != "" {
		runMP4 = filepath.Join(p.RunDir, "ep01_final_9x16.mp4")
		_ = copyFile(outMP4, runMP4)
		if res.Cover != "" {
			_ = copyFile(res.Cover, filepath.Join(p.RunDir, "cover_9x16.png"))
		}
	}

	p.mu.Lock()
	p.FinalRes = &res
	p.FinalMP4Path = outMP4
	p.RunMP4Path = runMP4
	if res.Cover != "" {
		p.CoverPath = res.Cover
	}
	p.mu.Unlock()

	return res, nil
}

func copyFile(src, dst string) error {
	if src == "" || dst == "" || src == dst {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
