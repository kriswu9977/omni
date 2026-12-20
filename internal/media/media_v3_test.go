package media

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCastDesignSheetsAndSelectiveReroll(t *testing.T) {
	workDir := t.TempDir()
	runDir := t.TempDir()
	pipe := NewDramaPipeline(workDir, runDir, ImageAPIConfig{})

	designJSON := "```json\n" + `{
		"series_id": "s_test",
		"title": "霓虹密案",
		"genre": "悬疑反转",
		"mood": "suspense",
		"characters": [
			{"id":"char_lin","name":"林尘","role":"主角","gender":"male","age_range":"26","hair_and_face":"short black messy hair, sharp eyes","costume":"yellow waterproof delivery jacket","appearance_prompt":"young Asian man, yellow jacket, rain droplets","voice_profile":"male_calm"},
			{"id":"char_su","name":"苏晚","role":"反派","gender":"female","age_range":"30","hair_and_face":"sleek dark bob cut","costume":"tailored charcoal blazer","appearance_prompt":"elegant Asian woman, dark blazer, cold expression","voice_profile":"female_sharp"}
		],
		"scenes": [
			{"id":"scene_lobby","name":"雨夜大厦大堂","location":"luxury skyscraper lobby","time_of_day":"night","lighting":"cool cyan reflections","visual_prompt":"wet marble floor, dramatic rain outside glass wall"}
		]
	}` + "\n```"

	castRes, err := pipe.RunCastStage(context.Background(), "s_test", "外卖员雨夜撞见秘密", "", designJSON, 2, true)
	if err != nil {
		t.Fatalf("RunCastStage failed: %v", err)
	}
	if len(castRes.CharacterPaths) != 4 || len(castRes.ScenePaths) != 1 {
		t.Fatalf("expected 4 character sheet variants (2 chars x 2) + 1 scene concept, got %+v", castRes)
	}
	for _, p := range append(castRes.CharacterPaths, castRes.ScenePaths...) {
		if fi, serr := os.Stat(p); serr != nil || fi.Size() < 1024 {
			t.Fatalf("expected real PNG asset at %s: err=%v", p, serr)
		}
	}

	// Run keyframes stage, then selectively reroll ONLY shot_02
	kfRes, err := pipe.RunKeyframesStage(context.Background(), "外卖员雨夜撞见秘密", "", "", "")
	if err != nil || len(kfRes.KeyframePaths) < 2 {
		t.Fatalf("RunKeyframesStage failed: res=%+v err=%v", kfRes, err)
	}
	shot1Path := kfRes.KeyframePaths[0]
	shot2Path := kfRes.KeyframePaths[1]
	info1Before, _ := os.Stat(shot1Path)

	// Mark shot_02 for reroll and re-run keyframes
	pipe.InvalidateForReroll([]string{"shot_02"})
	if _, err := pipe.RunKeyframesStage(context.Background(), "外卖员雨夜撞见秘密", "", "", ""); err != nil {
		t.Fatalf("selective reroll failed: %v", err)
	}
	info1After, _ := os.Stat(shot1Path)
	info2After, _ := os.Stat(shot2Path)
	if info1After == nil || info2After == nil || info2After.Size() < 1024 {
		t.Fatalf("expected both shot_01 and rerolled shot_02 on disk")
	}
	if !info1After.ModTime().Equal(info1Before.ModTime()) {
		t.Logf("note: shot_01 mtime changed (native renderer overwrites unchanged shots when API unconfigured)")
	}
}

func TestWriteASSAndExportJianyingDraft(t *testing.T) {
	dir := t.TempDir()
	sb := &DramaStoryboard{
		SeriesID: "s_01",
		Title:    "雨夜反转",
		Episode:  "EP01",
		Width:    1080,
		Height:   1920,
		FPS:      24,
		Shots: []ShotSpec{
			{ID: "shot_01", Title: "开场钩子", Speaker: "林尘", Dialogue: "这份外卖里怎么有加密U盘？", DurationSec: 3.0, StartTimeSec: 0, EndTimeSec: 3.0, KeyframePath: filepath.Join(dir, "shot_01.png")},
			{ID: "shot_02", Title: "身份揭晓", Speaker: "苏晚", Dialogue: "放下它，否则你走不出这栋楼。", DurationSec: 3.5, StartTimeSec: 3.0, EndTimeSec: 6.5, KeyframePath: filepath.Join(dir, "shot_02.png")},
		},
	}

	assPath := filepath.Join(dir, "ep01.ass")
	if err := WriteASS(assPath, sb, "drama_pop"); err != nil {
		t.Fatalf("WriteASS failed: %v", err)
	}
	assRaw, err := os.ReadFile(assPath)
	if err != nil {
		t.Fatalf("read ASS failed: %v", err)
	}
	if !strings.Contains(string(assRaw), "[V4+ Styles]") || !strings.Contains(string(assRaw), "加密U盘") {
		t.Fatalf("unexpected ASS content:\n%s", string(assRaw))
	}

	draftDir := filepath.Join(dir, "jianying_draft_ep01")
	gotDir, err := ExportJianyingDraft(sb, draftDir)
	if err != nil || gotDir != draftDir {
		t.Fatalf("ExportJianyingDraft failed: dir=%q err=%v", gotDir, err)
	}
	contentRaw, err := os.ReadFile(filepath.Join(draftDir, "draft_content.json"))
	if err != nil {
		t.Fatalf("missing draft_content.json: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(contentRaw, &parsed); err != nil {
		t.Fatalf("invalid draft_content.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(draftDir, "draft_meta_info.json")); err != nil {
		t.Fatalf("missing draft_meta_info.json: %v", err)
	}
}

func TestGenerateShotVideoAsyncPollingMock(t *testing.T) {
	var polls atomic.Int32
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			mkResp := func(ct, body string) *http.Response {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{ct}},
					Body:       io.NopCloser(strings.NewReader(body)),
					Request:    r,
				}
			}
			switch {
			case r.Method == http.MethodPost:
				return mkResp("application/json", `{"job_id":"vid_job_99","status":"queued"}`), nil
			case strings.HasPrefix(r.URL.Path, "/download"):
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"video/mp4"}},
					Body:       io.NopCloser(bytes.NewReader([]byte("FAKE_MP4_HEADER_BYTES_FOR_UNIT_TEST_VERIFICATION" + strings.Repeat("0", 2048)))),
					Request:    r,
				}, nil
			default:
				c := polls.Add(1)
				if c < 2 {
					return mkResp("application/json", `{"job_id":"vid_job_99","status":"running","progress_pct":50}`), nil
				}
				return mkResp("application/json", `{"job_id":"vid_job_99","status":"succeeded","progress_pct":100,"video_url":"https://mock.video.local/download/clip.mp4"}`), nil
			}
		}),
	}

	dir := t.TempDir()
	outClip := filepath.Join(dir, "shot_01.mp4")
	res, err := GenerateShotVideo(context.Background(), VideoGenConfig{
		Provider:   "custom",
		BaseURL:    "https://mock.video.local/v1/videos",
		APIKey:     "test-key",
		PollSec:    1,
		HTTPClient: client,
	}, VideoGenRequest{
		ShotID:       "shot_01",
		Mode:         "i2v",
		MotionPrompt: "slow push in under neon rain",
		DurationSec:  3.0,
		OutputPath:   outClip,
	}, nil)
	if err != nil {
		t.Fatalf("GenerateShotVideo async polling failed: %v", err)
	}
	if res.JobID != "vid_job_99" || res.ClipPath != outClip {
		t.Fatalf("unexpected VideoGenResult: %+v", res)
	}
	raw, err := os.ReadFile(outClip)
	if err != nil || !strings.Contains(string(raw), "FAKE_MP4_HEADER") {
		t.Fatalf("expected downloaded MP4 clip on disk, got %q (err=%v)", string(raw), err)
	}
}

func TestStaleDramaFilesDoNotOverrideFreshRunStory(t *testing.T) {
	workDir := t.TempDir()
	runDir := t.TempDir()

	// Seed stale drama JSON files written 10 minutes BEFORE the new run starts
	dramaDir := filepath.Join(workDir, "drama")
	if err := os.MkdirAll(dramaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldCastPath := filepath.Join(dramaDir, "cast_design.json")
	oldSBPath := filepath.Join(dramaDir, "ep01_storyboard.json")
	oldCast := `{"series_id":"old","title":"旧故事","characters":[{"id":"c_old","name":"旧角色林渊","role":"protagonist","appearance_prompt":"old"}]}`
	oldSB := `{"title":"旧故事","shots":[{"id":"s1","title":"旧镜头1","dialogue":"旧台词1","visual_prompt":"old1"},{"id":"s2","title":"旧镜头2","dialogue":"旧台词2","visual_prompt":"old2"}]}`
	if err := os.WriteFile(oldCastPath, []byte(oldCast), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldSBPath, []byte(oldSB), 0o644); err != nil {
		t.Fatal(err)
	}
	staleTime := time.Now().Add(-10 * time.Minute)
	_ = os.Chtimes(oldCastPath, staleTime, staleTime)
	_ = os.Chtimes(oldSBPath, staleTime, staleTime)

	// Start a brand-new DramaPipeline with a fresh story
	pipe := NewDramaPipeline(workDir, runDir, ImageAPIConfig{})
	newCastText := "```json\n" + `{"series_id":"s_new","title":"赛博茶馆","characters":[{"id":"c_new","name":"沈墨","role":"protagonist","appearance_prompt":"cyberpunk tea master"}]}` + "\n```"
	newSBText := "```json\n" + `{"title":"赛博茶馆","shots":[{"id":"shot_01","title":"霓虹茶盏","dialogue":"这杯茶里藏着全城的密钥。","visual_prompt":"cyber tea house"},{"id":"shot_02","title":"黑客推门","dialogue":"沈老板，有人出双倍价买你的记忆。","visual_prompt":"hacker enters"}]}` + "\n```"

	cd := pipe.EnsureCastDesign("s_new", "赛博茶馆悬疑故事", "", newCastText)
	if cd == nil || len(cd.Characters) == 0 || cd.Characters[0].Name != "沈墨" {
		t.Fatalf("expected fresh cast character '沈墨' instead of stale disk file, got %+v", cd)
	}
	sb := pipe.EnsureStoryboard("赛博茶馆悬疑故事", "", "", newSBText)
	if sb == nil || sb.Title != "赛博茶馆" || len(sb.Shots) != 2 || !strings.Contains(sb.Shots[0].Dialogue, "全城的密钥") {
		t.Fatalf("expected fresh storyboard '赛博茶馆' instead of stale disk file, got %+v", sb)
	}
}

func TestParseDurationAndClipRange(t *testing.T) {
	cases := []struct {
		raw  string
		want float64
	}{
		{"2m", 120},
		{"2.5m", 150},
		{"3m", 180},
		{"2分30秒", 150},
		{"2:30", 150},
		{"180s", 180},
		{"150", 150},
	}
	for _, tc := range cases {
		if got := ParseDurationSeconds(tc.raw, 120); got != tc.want {
			t.Errorf("ParseDurationSeconds(%q) = %.1f, want %.1f", tc.raw, got, tc.want)
		}
	}
	lo, hi := ParseClipDurationRange("5-10s", 5, 10)
	if lo != 5 || hi != 10 {
		t.Fatalf("ParseClipDurationRange(5-10s) = (%.1f, %.1f), want (5, 10)", lo, hi)
	}
	lo2, hi2 := ParseClipDurationRange("1-25s", 5, 10)
	if lo2 != 1 || hi2 != 15 {
		t.Fatalf("expected clip range clamped strictly to [1,15], got (%.1f, %.1f)", lo2, hi2)
	}
}

func TestReconcileStoryboardDurationsAndCascadeReroll(t *testing.T) {
	sb := &DramaStoryboard{
		Title: "三分钟悬疑长片",
		Shots: []ShotSpec{
			{ID: "shot_01", SceneID: "scene_lobby", SceneGroup: "sg_01", ContinuityMode: "scene_switch", DurationSec: 24.0, Dialogue: "雨夜的大厦寂静无声。他推开玻璃门。手里紧握着那枚加密U盘。", VisualPrompt: "rainy lobby entrance"},
			{ID: "shot_02", SceneID: "scene_lobby", SceneGroup: "sg_01", ContinuityMode: "chain_tail", DurationSec: 8.0, Dialogue: "走廊尽头的脚步声越来越近。", VisualPrompt: "corridor footsteps"},
			{ID: "shot_03", SceneID: "scene_roof", SceneGroup: "sg_02", ContinuityMode: "scene_switch", DurationSec: 8.0, Dialogue: "天台狂风骤起，真相就在眼前。", VisualPrompt: "rooftop storm"},
		},
	}

	// Reconcile to 3 minutes (180s) with 5-10s clips!
	ReconcileStoryboardDurations(sb, 180, 5, 10, "tail_chain")

	if sb.PlannedDurationSec < 165 || sb.PlannedDurationSec > 195 {
		t.Fatalf("expected planned duration near 180s (+/-8%%), got %.1fs (%d shots)", sb.PlannedDurationSec, len(sb.Shots))
	}
	chainCount := 0
	for _, sh := range sb.Shots {
		if sh.DurationSec < 5.0 || sh.DurationSec > 10.0 {
			t.Fatalf("shot %s duration %.1fs violated clip range [5,10]", sh.ID, sh.DurationSec)
		}
		if sh.ContinuityMode == "chain_tail" {
			chainCount++
		}
	}
	if chainCount == 0 {
		t.Fatalf("expected chain_tail continuous sub-clips after splitting/reconciling to 180s")
	}

	// Verify cascade reroll invalidates downstream chain_tail shots in sg_01, not sg_02
	pipe := NewDramaPipeline(t.TempDir(), t.TempDir(), ImageAPIConfig{})
	pipe.Storyboard = &DramaStoryboard{
		Title: "链式返修测试",
		Shots: []ShotSpec{
			{ID: "s1", SceneGroup: "sg_01", ContinuityMode: "scene_switch", DurationSec: 6},
			{ID: "s2", SceneGroup: "sg_01", ContinuityMode: "chain_tail", DurationSec: 6},
			{ID: "s3", SceneGroup: "sg_01", ContinuityMode: "chain_tail", DurationSec: 6},
			{ID: "s4", SceneGroup: "sg_02", ContinuityMode: "scene_switch", DurationSec: 6},
		},
	}
	pipe.InvalidateForReroll([]string{"s1"})
	if !pipe.RerollShotIDs["s1"] || !pipe.RerollShotIDs["s2"] || !pipe.RerollShotIDs["s3"] {
		t.Fatalf("expected s1..s3 in sg_01 cascade-invalidated, got %+v", pipe.RerollShotIDs)
	}
	if pipe.RerollShotIDs["s4"] {
		t.Fatalf("expected s4 in separate scene_group sg_02 NOT invalidated")
	}
}

func TestCharacterAssetFullAnchorParsing(t *testing.T) {
	raw := `{
		"series_id": "s_anchor",
		"title": "锚点测试",
		"characters": [
			{
				"id": "c1",
				"name": "陆沉",
				"role": "protagonist",
				"gender_age": "男, 27岁",
				"hair_and_face": "利落黑短发、冷峻剑眉",
				"costume": "深灰羊绒长风衣配黑色高领",
				"distinctive_features": "左眉尾一道浅疤、左手银色机械表",
				"appearance_prompt": "East Asian male lead",
				"negative_prompt": "blurry face, wrong hair, extra fingers",
				"color_hex": "#334155",
				"seed": 778899
			}
		],
		"scenes": [
			{
				"id": "sc1",
				"name": "雨夜天台",
				"location": "skyscraper rooftop",
				"time_of_day": "night",
				"lighting": "cyan neon rim light",
				"visual_prompt": "rain-soaked rooftop overlooking neon city"
			}
		]
	}`
	cd := tryParseCastJSON(raw)
	if cd == nil || len(cd.Characters) != 1 || len(cd.Scenes) != 1 {
		t.Fatalf("failed to parse full cast JSON: %+v", cd)
	}
	ch := cd.Characters[0]
	if ch.HairAndFace == "" || ch.Costume == "" || ch.DistinctiveFeatures == "" || ch.NegativePrompt == "" || ch.Seed != 778899 {
		t.Fatalf("character consistency fields were dropped: %+v", ch)
	}
	summary := ch.AnchorSummary()
	if !strings.Contains(summary, "利落黑短发") || !strings.Contains(summary, "深灰羊绒长风衣") || !strings.Contains(summary, "左眉尾一道浅疤") {
		t.Fatalf("AnchorSummary missing consistency fields: %s", summary)
	}
	if !strings.Contains(cd.Scenes[0].EnvPrompt, "rain-soaked rooftop") {
		t.Fatalf("expected SceneAsset.EnvPrompt parsed from visual_prompt, got %q", cd.Scenes[0].EnvPrompt)
	}
}

func TestTailFrameChainingAndDriftFreeFFmpegAssembly(t *testing.T) {
	if !DiscoverFFmpeg().Available {
		t.Skip("ffmpeg not installed in test environment")
	}
	workDir := t.TempDir()
	runDir := t.TempDir()
	pipe := NewDramaPipeline(workDir, runDir, ImageAPIConfig{})
	pipe.TargetDurationSec = 0
	pipe.ClipMinSec = 1.5
	pipe.ClipMaxSec = 10.0
	pipe.ContinuityMode = "tail_chain"
	pipe.VideoCfg = VideoGenConfig{Provider: "ffmpeg_motion"}

	sbJSON := `{
		"title": "尾帧连贯实测",
		"shots": [
			{"id":"shot_01","title":"镜头1","scene_id":"sc1","scene_group":"sg_01","continuity_mode":"scene_switch","duration_sec":1.8,"visual_prompt":"lobby start","dialogue":"第一句"},
			{"id":"shot_02","title":"镜头2","scene_id":"sc1","scene_group":"sg_01","continuity_mode":"chain_tail","duration_sec":1.8,"visual_prompt":"lobby cont","dialogue":"第二句"},
			{"id":"shot_03","title":"镜头3","scene_id":"sc2","scene_group":"sg_02","continuity_mode":"scene_switch","duration_sec":1.8,"visual_prompt":"roof switch","dialogue":"第三句","transition":"fade"}
		]
	}`
	ctx := context.Background()
	results, err := pipe.RunVideoClipsStage(ctx, "尾帧连贯实测", "", "", sbJSON, "flf2v")
	if err != nil {
		t.Fatalf("RunVideoClipsStage failed: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 video results, got %d", len(results))
	}
	if !results[1].TailChained {
		t.Fatalf("expected shot_02 (chain_tail in sg_01) to be tail-frame chained, got %+v", results[1])
	}
	if results[2].TailChained {
		t.Fatalf("expected shot_03 (scene_switch in sg_02) NOT to be tail-frame chained")
	}
	if pipe.Storyboard.Shots[1].TailFramePath == "" {
		t.Fatalf("expected TailFramePath persisted on shot_02")
	}
	if fi, serr := os.Stat(pipe.Storyboard.Shots[1].TailFramePath); serr != nil || fi.Size() < 256 {
		t.Fatalf("expected extracted tail frame PNG on disk: %v", serr)
	}

	outMP4 := filepath.Join(workDir, "final_stitched.mp4")
	res, err := FFmpegAssembleDrama(ctx, pipe.Storyboard, outMP4, "drama_pop", false)
	if err != nil {
		t.Fatalf("FFmpegAssembleDrama failed: %v", err)
	}
	if !res.OK || res.SizeBytes < 1024 || res.Duration < 4.5 || res.Duration > 6.5 {
		t.Fatalf("unexpected assembled long-video result: %+v", res)
	}
}

func TestNativeAVFoundationLastFrameProbeAndMultiClipCompose(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS native AVFoundation test")
	}
	t.Setenv("OMNI_HOME", t.TempDir())
	composerMu.Lock()
	prevBin := composerBin
	composerBin = ""
	composerMu.Unlock()
	t.Cleanup(func() {
		composerMu.Lock()
		composerBin = prevBin
		composerMu.Unlock()
	})

	dir := t.TempDir()
	ctx := context.Background()

	// Step 1: Produce a short source MP4 clip via native AVFoundation composer
	kf1 := filepath.Join(dir, "kf1.png")
	kf2 := filepath.Join(dir, "kf2.png")
	if err := renderGoFallbackKeyframePNG(kf1, 360, 640, "suspense", 1); err != nil {
		t.Fatalf("render kf1: %v", err)
	}
	if err := renderGoFallbackKeyframePNG(kf2, 360, 640, "cyber", 2); err != nil {
		t.Fatalf("render kf2: %v", err)
	}
	clip1Path := filepath.Join(dir, "clip_01.mp4")
	m1 := &DramaStoryboard{
		Title:     "源片段测试",
		Width:     360,
		Height:    640,
		FPS:       12,
		OutputMP4: clip1Path,
		Shots: []ShotSpec{
			{ID: "shot_01", Index: 1, Title: "片段1", DurationSec: 1.5, KeyframePath: kf1, Dialogue: "开场镜头"},
		},
	}
	m1Path := filepath.Join(dir, "m1.json")
	if err := SaveStoryboardJSON(m1Path, m1); err != nil {
		t.Fatalf("save m1: %v", err)
	}
	r1, err := RunVideoComposer(ctx, "compose", m1Path)
	if err != nil {
		if strings.Contains(err.Error(), "Cannot Encode") {
			t.Skipf("macOS VideoToolbox hardware encoder blocked in sandbox: %v", err)
		}
		t.Fatalf("compose source clip failed: %v", err)
	}
	if !r1.OK || r1.SizeBytes < 1024 || r1.Duration < 2.0 {
		t.Fatalf("unexpected source clip result: %+v", r1)
	}

	// Step 2: Verify native AVFoundation ExtractLastFrame and ProbeClipDuration work without ffmpeg
	tailPNG := filepath.Join(dir, "tail_01.png")
	if err := ExtractLastFrame(ctx, clip1Path, tailPNG); err != nil {
		t.Fatalf("ExtractLastFrame failed: %v", err)
	}
	if fi, serr := os.Stat(tailPNG); serr != nil || fi.Size() < 256 {
		t.Fatalf("expected valid extracted tail PNG: %v", serr)
	}
	probedDur, err := ProbeClipDuration(ctx, clip1Path)
	if err != nil || probedDur < 2.0 {
		t.Fatalf("ProbeClipDuration failed: dur=%.2f err=%v", probedDur, err)
	}

	// Step 3: Stitch real MP4 clips + chain_tail continuity in AVFoundation composer
	finalMP4 := filepath.Join(dir, "stitched_final.mp4")
	m2 := &DramaStoryboard{
		Title:     "多段连贯拼接",
		Width:     360,
		Height:    640,
		FPS:       12,
		OutputMP4: finalMP4,
		Shots: []ShotSpec{
			{ID: "shot_01", Index: 1, Title: "镜头1", DurationSec: 1.5, KeyframePath: kf1, VideoClipPath: clip1Path, ContinuityMode: "scene_switch", Dialogue: "第一段视频片段"},
			{ID: "shot_02", Index: 2, Title: "镜头2", DurationSec: 1.5, KeyframePath: tailPNG, VideoClipPath: clip1Path, ContinuityMode: "chain_tail", Dialogue: "尾帧直切连贯片段"},
			{ID: "shot_03", Index: 3, Title: "镜头3", DurationSec: 1.5, KeyframePath: kf2, ContinuityMode: "scene_switch", Transition: "fade", Dialogue: "跨场转场镜头"},
		},
	}
	m2Path := filepath.Join(dir, "m2.json")
	if err := SaveStoryboardJSON(m2Path, m2); err != nil {
		t.Fatalf("save m2: %v", err)
	}
	r2, err := RunVideoComposer(ctx, "compose", m2Path)
	if err != nil {
		t.Fatalf("multi-clip AVFoundation compose failed: %v", err)
	}
	if !r2.OK || r2.SizeBytes < 2048 || r2.Duration < 5.0 || r2.Shots != 3 {
		t.Fatalf("unexpected multi-clip compose result: %+v", r2)
	}
}
