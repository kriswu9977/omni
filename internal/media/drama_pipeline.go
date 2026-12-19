package media

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DramaPipeline coordinates real media generation across the AI Short Drama workflow DAG:
// Cast & Scene Sheets -> Storyboard JSON -> Ref-Guided 9:16 Keyframes -> I2V Clips ->
// Multi-Character TTS + BGM + SRT/ASS -> Cross-Platform FFmpeg / AVF Edit + Jianying Draft!
type DramaPipeline struct {
	mu               sync.Mutex
	castMu           sync.Mutex
	kfMu             sync.Mutex
	videoMu          sync.Mutex
	audioMu          sync.Mutex
	WorkDir          string
	RunDir           string
	DramaDir         string // <WorkDir>/drama (or <RunDir>/drama when no local workspace)
	AssetsDir        string // <DramaDir>/assets
	OutputDir        string // <DramaDir>/output
	EpisodeNo        int
	RunStartedAt     time.Time
	ImageCfg         ImageAPIConfig
	VideoCfg         VideoGenConfig
	Cast             *CastDesign
	CastRes          *CastBuildResult
	Storyboard       *DramaStoryboard
	KeyframesRes     *KeyframeBuildResult
	AudioRes         *AudioBuildResult
	FinalRes         *ComposerResult
	FinalMP4Path     string // canonical path in DramaDir/output/ep01_final_9x16.mp4
	RunMP4Path       string // mirrored copy in RunDir/ep01_final_9x16.mp4
	CoverPath        string
	JianyingDraftDir string
	RerollShotIDs    map[string]bool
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
	_ = os.MkdirAll(filepath.Join(assetsDir, "characters"), 0o755)
	_ = os.MkdirAll(filepath.Join(assetsDir, "scenes"), 0o755)
	_ = os.MkdirAll(filepath.Join(assetsDir, "keyframes"), 0o755)
	_ = os.MkdirAll(filepath.Join(assetsDir, "clips"), 0o755)
	_ = os.MkdirAll(filepath.Join(assetsDir, "audio"), 0o755)
	_ = os.MkdirAll(outputDir, 0o755)

	return &DramaPipeline{
		WorkDir:   workDir,
		RunDir:    runDir,
		DramaDir:  dramaDir,
		AssetsDir: assetsDir,
		OutputDir:    outputDir,
		EpisodeNo:    1,
		RunStartedAt: time.Now(),
		ImageCfg:     imgCfg,
		VideoCfg:  DetectVideoAPIFromEnv(),
	}
}

func (p *DramaPipeline) episodePrefix() string {
	ep := p.EpisodeNo
	if ep <= 0 {
		ep = 1
	}
	return fmt.Sprintf("ep%02d", ep)
}

// InvalidateForReroll clears stale cached stages when a QA retry loop re-runs generation.
// When shotIDs is non-empty, only those shot IDs are marked for regeneration.
func (p *DramaPipeline) InvalidateForReroll(shotIDs []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.KeyframesRes = nil
	p.FinalRes = nil
	if len(shotIDs) == 0 {
		p.Storyboard = nil
		p.AudioRes = nil
		p.RerollShotIDs = nil
		return
	}
	p.RerollShotIDs = make(map[string]bool, len(shotIDs))
	for _, id := range shotIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			p.RerollShotIDs[id] = true
		}
	}
	if p.Storyboard != nil {
		for i := range p.Storyboard.Shots {
			if p.RerollShotIDs[p.Storyboard.Shots[i].ID] {
				p.Storyboard.Shots[i].NeedsReroll = true
			}
		}
	}
}

// EnsureCastDesign parses and persists drama/cast_design.json from character design outputs.
func (p *DramaPipeline) EnsureCastDesign(seriesID, brief, bibleText, designText string) *CastDesign {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Cast != nil && len(p.Cast.Characters) > 0 && designText == "" {
		cp := *p.Cast
		return &cp
	}
	cd := LoadOrParseCastDesignSince(p.WorkDir, seriesID, brief, bibleText, designText, p.RunStartedAt)
	p.Cast = cd
	_ = SaveCastDesignJSON(filepath.Join(p.DramaDir, "cast_design.json"), cd)
	if p.RunDir != "" {
		_ = SaveCastDesignJSON(filepath.Join(p.RunDir, "cast_design.json"), cd)
	}
	cp := *cd
	return &cp
}

// RunCastStage generates character turnaround reference sheets and scene concept art.
func (p *DramaPipeline) RunCastStage(ctx context.Context, seriesID, brief, bibleText, designText string, variants int, force bool) (CastBuildResult, error) {
	p.castMu.Lock()
	defer p.castMu.Unlock()

	cd := p.EnsureCastDesign(seriesID, brief, bibleText, designText)
	res, err := GenerateCharacterAndSceneAssets(ctx, cd, p.AssetsDir, p.ImageCfg, variants, force)
	if err != nil {
		return res, err
	}
	p.mu.Lock()
	p.Cast = cd
	p.CastRes = &res
	p.mu.Unlock()
	return res, nil
}

// EnsureStoryboard parses and persists the canonical drama/ep01_storyboard.json from upstream Agent outputs.
func (p *DramaPipeline) EnsureStoryboard(brief, bibleText, scriptText, storyboardText string) *DramaStoryboard {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Storyboard != nil && len(p.Storyboard.Shots) > 0 {
		return cloneStoryboard(p.Storyboard)
	}
	sb := LoadOrParseStoryboardSince(p.WorkDir, brief, bibleText, scriptText, storyboardText, p.RunStartedAt)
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
	if p.KeyframesRes != nil && len(p.RerollShotIDs) == 0 {
		res := *p.KeyframesRes
		p.mu.Unlock()
		return res, nil
	}
	castCopy := p.Cast
	rerollCopy := map[string]bool{}
	for k, v := range p.RerollShotIDs {
		rerollCopy[k] = v
	}
	p.mu.Unlock()

	res, err := GenerateKeyframesWithCast(ctx, sbCopy, castCopy, p.AssetsDir, p.ImageCfg, rerollCopy)
	if err != nil {
		return res, err
	}
	p.mu.Lock()
	if p.Storyboard != nil {
		if castCopy != nil {
			p.Storyboard.Characters = append([]CharacterAsset(nil), castCopy.Characters...)
			p.Storyboard.Scenes = append([]SceneAsset(nil), castCopy.Scenes...)
		}
		for i := range p.Storyboard.Shots {
			if i < len(sbCopy.Shots) {
				if sbCopy.Shots[i].KeyframePath != "" {
					p.Storyboard.Shots[i].KeyframePath = sbCopy.Shots[i].KeyframePath
				}
				p.Storyboard.Shots[i].PromptHash = sbCopy.Shots[i].PromptHash
				p.Storyboard.Shots[i].NeedsReroll = false
			}
		}
		if sbCopy.CoverPNG != "" {
			p.Storyboard.CoverPNG = sbCopy.CoverPNG
		}
	}
	p.RerollShotIDs = nil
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
		_ = copyFile(res.SRTPath, filepath.Join(p.RunDir, p.episodePrefix()+".srt"))
	}
	// Also write stylized ASS subtitles for FFmpeg pop-caption burning
	assPath := filepath.Join(p.AssetsDir, p.episodePrefix()+".ass")
	if WriteASS(assPath, sbCopy, "drama_pop") == nil {
		p.mu.Lock()
		if p.Storyboard != nil {
			p.Storyboard.SubtitleASS = assPath
		}
		p.mu.Unlock()
		if p.RunDir != "" {
			_ = copyFile(assPath, filepath.Join(p.RunDir, p.episodePrefix()+".ass"))
		}
	}
	return res, nil
}

// RunVideoClipsStage generates dynamic per-shot MP4 clips via configured I2V API (Kling/Jimeng/etc.)
// or local FFmpeg Ken Burns motion rendering, persisting clip paths back into the storyboard manifest.
func (p *DramaPipeline) RunVideoClipsStage(ctx context.Context, brief, bible, script, storyboard string, mode string) ([]VideoGenResult, error) {
	p.videoMu.Lock()
	defer p.videoMu.Unlock()

	if _, err := p.RunKeyframesStage(ctx, brief, bible, script, storyboard); err != nil {
		return nil, err
	}
	p.mu.Lock()
	sb := cloneStoryboard(p.Storyboard)
	cfg := p.VideoCfg
	p.mu.Unlock()

	clipsDir := filepath.Join(p.AssetsDir, "clips")
	_ = os.MkdirAll(clipsDir, 0o755)
	results := make([]VideoGenResult, 0, len(sb.Shots))
	for i, sh := range sb.Shots {
		outClip := filepath.Join(clipsDir, fmt.Sprintf("%s.mp4", sh.ID))
		vr, err := GenerateShotVideo(ctx, cfg, VideoGenRequest{
			ShotID:       sh.ID,
			Mode:         firstNonEmptyStr(mode, "i2v"),
			FirstFrame:   sh.KeyframePath,
			AudioPath:    sh.AudioPath,
			MotionPrompt: sh.VisualPrompt,
			CameraMove:   sh.CameraMove,
			DurationSec:  sh.DurationSec,
			Width:        sb.Width,
			Height:       sb.Height,
			FPS:          sb.FPS,
			OutputPath:   outClip,
		}, nil)
		if err != nil {
			return results, err
		}
		results = append(results, vr)
		if vr.ClipPath != "" {
			p.mu.Lock()
			if p.Storyboard != nil && i < len(p.Storyboard.Shots) {
				p.Storyboard.Shots[i].VideoClipPath = vr.ClipPath
			}
			p.mu.Unlock()
		}
	}
	p.mu.Lock()
	sbUpdated := cloneStoryboard(p.Storyboard)
	p.mu.Unlock()
	_ = SaveStoryboardJSON(filepath.Join(p.AssetsDir, "manifest.json"), sbUpdated)
	return results, nil
}

// RunEditAndExportStage executes cross-platform FFmpeg (or macOS AVFoundation fallback) final editing,
// optionally exports an editable JianyingPro draft project (draft_content.json), and updates series memory.
func (p *DramaPipeline) RunEditAndExportStage(
	ctx context.Context,
	brief, bible, script, storyboard string,
	engine, subtitleStyle string,
	exportJianying, antiDup, fastTestMode bool,
) (ComposerResult, string, error) {
	if _, err := p.RunKeyframesStage(ctx, brief, bible, script, storyboard); err != nil {
		return ComposerResult{}, "", fmt.Errorf("keyframes stage failed: %w", err)
	}
	if _, err := p.RunAudioStage(ctx, brief, bible, script, storyboard); err != nil {
		return ComposerResult{}, "", fmt.Errorf("audio stage failed: %w", err)
	}

	p.mu.Lock()
	epName := p.episodePrefix() + "_final_9x16.mp4"
	outMP4 := filepath.Join(p.OutputDir, epName)
	p.Storyboard.OutputMP4 = outMP4
	sb := cloneStoryboard(p.Storyboard)
	p.mu.Unlock()

	if sb.SubtitleASS == "" {
		assPath := filepath.Join(p.AssetsDir, p.episodePrefix()+".ass")
		if WriteASS(assPath, sb, subtitleStyle) == nil {
			sb.SubtitleASS = assPath
		}
	}

	draftDir := ""
	if exportJianying || strings.EqualFold(engine, "jianying_draft") {
		targetDraft := filepath.Join(p.DramaDir, "jianying_draft_"+p.episodePrefix())
		if d, derr := ExportJianyingDraft(sb, targetDraft); derr == nil {
			draftDir = d
			p.mu.Lock()
			p.JianyingDraftDir = d
			if p.Storyboard != nil {
				p.Storyboard.JianyingDraftDir = d
			}
			p.mu.Unlock()
		}
	}

	manifestPath := filepath.Join(p.AssetsDir, "manifest.json")
	_ = SaveStoryboardJSON(manifestPath, sb)

	if fastTestMode {
		return ComposerResult{OK: true, Output: outMP4, Cover: sb.CoverPNG, Shots: len(sb.Shots)}, draftDir, nil
	}

	var res ComposerResult
	var err error
	eng := strings.ToLower(strings.TrimSpace(engine))
	switch eng {
	case "ffmpeg":
		res, err = FFmpegAssembleDrama(ctx, sb, outMP4, subtitleStyle, antiDup)
	case "native_avf":
		res, err = RunVideoComposer(ctx, "compose", manifestPath)
	case "jianying_draft":
		res = ComposerResult{OK: true, Output: draftDir, Cover: sb.CoverPNG, Shots: len(sb.Shots)}
	default: // auto: prefer cross-platform FFmpeg when available, gracefully fall back to macOS AVFoundation
		if DiscoverFFmpeg().Available {
			res, err = FFmpegAssembleDrama(ctx, sb, outMP4, subtitleStyle, antiDup)
			if err != nil {
				if avRes, avErr := RunVideoComposer(ctx, "compose", manifestPath); avErr == nil {
					res, err = avRes, nil
				}
			}
		} else {
			res, err = RunVideoComposer(ctx, "compose", manifestPath)
		}
	}
	if err != nil {
		return res, draftDir, err
	}

	runMP4 := ""
	if p.RunDir != "" && res.Output != "" && strings.HasSuffix(strings.ToLower(res.Output), ".mp4") {
		runMP4 = filepath.Join(p.RunDir, epName)
		_ = copyFile(res.Output, runMP4)
		if res.Cover != "" {
			_ = copyFile(res.Cover, filepath.Join(p.RunDir, "cover_9x16.png"))
		}
	}

	p.mu.Lock()
	p.FinalRes = &res
	if strings.HasSuffix(strings.ToLower(res.Output), ".mp4") {
		p.FinalMP4Path = res.Output
		p.RunMP4Path = runMP4
	}
	if res.Cover != "" {
		p.CoverPath = res.Cover
	}
	p.mu.Unlock()

	// Persist series episode continuity memory
	_ = SaveEpisodeMemory(p.DramaDir, EpisodeMemory{
		SeriesID:       firstNonEmptyStr(sb.SeriesID, "series_01"),
		Title:          sb.Title,
		LastEpisode:    max(1, p.EpisodeNo),
		EpisodeHistory: []string{fmt.Sprintf("%s: %s (%d 镜头)", p.episodePrefix(), sb.Title, len(sb.Shots))},
		OpenHooks:      []string{sb.OutroLine},
	})
	return res, draftDir, nil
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
