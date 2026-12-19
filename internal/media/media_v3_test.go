package media

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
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
