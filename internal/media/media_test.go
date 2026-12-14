package media

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDramaPipelineProducesRealPlayableMP4AudioSRTAndKeyframes(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())
	workDir := t.TempDir()
	runDir := filepath.Join(workDir, ".omni", "workflow-runs", "ai-short-drama-test")
	_ = os.MkdirAll(runDir, 0o755)

	sampleStoryboard := "```json\n" + `{
  "title": "暗夜逆袭",
  "episode": "第 1 集",
  "genre": "悬疑反转",
  "mood": "suspense",
  "outro_line": "未完待续 · 下一集揭晓真凶",
  "shots": [
    {
      "id": "shot_01",
      "title": "雨夜开场钩子",
      "framing": "特写",
      "camera_move": "zoom_in",
      "duration_sec": 2.2,
      "visual_prompt": "9:16 neon rain window, intense gaze",
      "speaker": "旁白",
      "dialogue": "三分钟前，所有人都以为他彻底输了。",
      "transition": "fade"
    },
    {
      "id": "shot_02",
      "title": "会议室反转",
      "framing": "中景",
      "camera_move": "pan_right",
      "duration_sec": 2.2,
      "visual_prompt": "9:16 dark boardroom confrontation",
      "speaker": "林渊",
      "dialogue": "看看股权协议最后一页的签名。",
      "transition": "flash"
    },
    {
      "id": "shot_03",
      "title": "真相揭晓",
      "framing": "近景",
      "camera_move": "zoom_out",
      "duration_sec": 2.2,
      "visual_prompt": "9:16 shocked heroine holding confidential file",
      "speaker": "苏晚",
      "dialogue": "不可能，匿名收购人竟然就是你！",
      "transition": "fade"
    }
  ]
}` + "\n```"

	pipe := NewDramaPipeline(workDir, runDir, ImageAPIConfig{})
	sb := pipe.EnsureStoryboard("雨夜逆袭", "# 暗夜逆袭", "", sampleStoryboard)
	if sb.Title != "暗夜逆袭" || len(sb.Shots) != 3 {
		t.Fatalf("unexpected parsed storyboard: %+v", sb)
	}
	if _, err := os.Stat(filepath.Join(workDir, "drama", "ep01_storyboard.json")); err != nil {
		t.Fatalf("expected drama/ep01_storyboard.json persisted: %v", err)
	}

	// Stage 1: Real 9:16 Keyframes + Cover PNG
	kfRes, err := pipe.RunKeyframesStage(context.Background(), "", "", "", sampleStoryboard)
	if err != nil {
		t.Fatalf("RunKeyframesStage failed: %v", err)
	}
	if len(kfRes.KeyframePaths) != 3 {
		t.Fatalf("expected 3 keyframes, got %d", len(kfRes.KeyframePaths))
	}
	for _, p := range kfRes.KeyframePaths {
		fi, serr := os.Stat(p)
		if serr != nil || fi.Size() < 1024 {
			t.Fatalf("expected valid PNG keyframe at %s (err=%v)", p, serr)
		}
	}
	if fi, serr := os.Stat(kfRes.CoverPath); serr != nil || fi.Size() < 1024 {
		t.Fatalf("expected valid cover_9x16.png at %s (err=%v)", kfRes.CoverPath, serr)
	}

	// Stage 2: Real Voiceover WAV + Mood BGM Mix + Millisecond SRT
	audioRes, err := pipe.RunAudioStage(context.Background(), "", "", "", sampleStoryboard)
	if err != nil {
		t.Fatalf("RunAudioStage failed: %v", err)
	}
	wavRaw, err := os.ReadFile(audioRes.MasterWAVPath)
	if err != nil || len(wavRaw) < 44100 || !bytes.HasPrefix(wavRaw, []byte("RIFF")) {
		t.Fatalf("expected valid stereo PCM WAV at %s (len=%d, err=%v)", audioRes.MasterWAVPath, len(wavRaw), err)
	}
	srtRaw, err := os.ReadFile(audioRes.SRTPath)
	if err != nil || !strings.Contains(string(srtRaw), "-->") || !strings.Contains(string(srtRaw), "林渊：") {
		t.Fatalf("expected valid SRT subtitles, got:\n%s (err=%v)", string(srtRaw), err)
	}

	// Stage 3: Real Native macOS Hardware H.264 + AAC MP4 Mastering
	if runtime.GOOS == "darwin" {
		compRes, err := pipe.RunMasterMP4Stage(context.Background(), "", "", "", sampleStoryboard)
		if err != nil {
			// Inside restricted sandboxes macOS blocks VideoToolbox hardware H.264 XPC ("Cannot Encode").
			if strings.Contains(err.Error(), "Cannot Encode") || strings.Contains(err.Error(), "sandbox") {
				t.Logf("Skipping hardware VideoToolbox MP4 assertion inside restricted sandbox: %v", err)
				return
			}
			t.Fatalf("RunMasterMP4Stage failed: %v", err)
		}
		if !compRes.OK || compRes.SizeBytes < 10_000 || compRes.Duration < 5.0 {
			t.Fatalf("unexpected MP4 composer result: %+v", compRes)
		}
		mp4Header, err := os.ReadFile(pipe.FinalMP4Path)
		if err != nil || len(mp4Header) < 10_000 || !bytes.Contains(mp4Header[:64], []byte("ftyp")) {
			t.Fatalf("expected valid ISO MP4 ftyp header in %s (len=%d, err=%v)", pipe.FinalMP4Path, len(mp4Header), err)
		}
		if _, err := os.Stat(pipe.RunMP4Path); err != nil {
			t.Fatalf("expected mirrored MP4 in runDir %s: %v", pipe.RunMP4Path, err)
		}
		t.Logf("SUCCESS! Rendered real 9:16 H.264+AAC MP4: %s (%.1fs, %d bytes, %dx%d @ %dfps)",
			pipe.FinalMP4Path, compRes.Duration, compRes.SizeBytes, compRes.Width, compRes.Height, compRes.FPS)
	}
}
