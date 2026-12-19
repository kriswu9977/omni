package media

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ExportJianyingDraft generates a standard JianyingPro / CapCut editable multi-track draft project
// (draft_content.json + draft_meta_info.json) containing video/keyframe tracks, voiceover & BGM audio tracks,
// and styled subtitle text tracks so creators can open and fine-tune directly inside JianyingPro.
func ExportJianyingDraft(sb *DramaStoryboard, draftDir string) (string, error) {
	if sb == nil || len(sb.Shots) == 0 {
		return "", fmt.Errorf("storyboard has no shots for Jianying draft export")
	}
	if draftDir == "" {
		return "", fmt.Errorf("draftDir is empty")
	}
	if err := os.MkdirAll(draftDir, 0o755); err != nil {
		return "", err
	}

	w := sb.Width
	if w <= 0 {
		w = 1080
	}
	h := sb.Height
	if h <= 0 {
		h = 1920
	}
	fps := sb.FPS
	if fps <= 0 {
		fps = 24
	}

	us := func(sec float64) int64 {
		if sec < 0 {
			sec = 0
		}
		return int64(math.Round(sec * 1_000_000))
	}

	var (
		videoMaterials []map[string]any
		audioMaterials []map[string]any
		textMaterials  []map[string]any
		videoSegments  []map[string]any
		audioSegments  []map[string]any
		textSegments   []map[string]any
		cursorUS       int64
	)

	for i, sh := range sb.Shots {
		durSec := sh.DurationSec
		if durSec <= 0.5 {
			durSec = 3.5
		}
		durUS := us(durSec)
		matID := fmt.Sprintf("mat_v_%02d", i+1)
		segID := fmt.Sprintf("seg_v_%02d", i+1)

		srcPath := sh.VideoClipPath
		matType := "video"
		if srcPath == "" {
			srcPath = sh.KeyframePath
			matType = "photo"
		}
		videoMaterials = append(videoMaterials, map[string]any{
			"id":            matID,
			"type":          matType,
			"path":          srcPath,
			"material_name": fmt.Sprintf("%s_%s", sh.ID, sh.Title),
			"duration":      durUS,
			"width":         w,
			"height":        h,
		})
		videoSegments = append(videoSegments, map[string]any{
			"id":          segID,
			"material_id": matID,
			"source_timerange": map[string]int64{
				"start":    0,
				"duration": durUS,
			},
			"target_timerange": map[string]int64{
				"start":    cursorUS,
				"duration": durUS,
			},
			"speed":  1.0,
			"volume": 1.0,
		})

		// Per-shot subtitle material & segment
		subText := strings.TrimSpace(firstNonEmptyStr(sh.Subtitle, sh.Dialogue))
		if subText != "" {
			tMatID := fmt.Sprintf("mat_t_%02d", i+1)
			tSegID := fmt.Sprintf("seg_t_%02d", i+1)
			displayLine := subText
			if sh.Speaker != "" && sh.Speaker != "旁白" {
				displayLine = sh.Speaker + "：" + subText
			}
			richContent, _ := json.Marshal(map[string]any{
				"text": displayLine,
				"styles": []map[string]any{{
					"fill": map[string]any{"content": map[string]any{"solid": map[string]any{"color": []float64{1, 1, 1}}}},
					"size": 7.5,
					"bold": true,
				}},
			})
			textMaterials = append(textMaterials, map[string]any{
				"id":        tMatID,
				"type":      "subtitle",
				"content":   string(richContent),
				"font_size": 7.5,
				"alignment": 1,
			})
			textSegments = append(textSegments, map[string]any{
				"id":          tSegID,
				"material_id": tMatID,
				"target_timerange": map[string]int64{
					"start":    cursorUS + us(0.15),
					"duration": max(int64(200_000), durUS-us(0.25)),
				},
			})
		}

		// Per-shot voiceover clip if master audio isn't used as single track
		if sh.AudioPath != "" && sb.MasterAudio == "" {
			aMatID := fmt.Sprintf("mat_a_%02d", i+1)
			aSegID := fmt.Sprintf("seg_a_%02d", i+1)
			aDur := us(firstPositiveFloat(sh.AudioDurSec, durSec))
			audioMaterials = append(audioMaterials, map[string]any{
				"id":            aMatID,
				"type":          "extract_music",
				"path":          sh.AudioPath,
				"material_name": filepath.Base(sh.AudioPath),
				"duration":      aDur,
			})
			audioSegments = append(audioSegments, map[string]any{
				"id":          aSegID,
				"material_id": aMatID,
				"source_timerange": map[string]int64{
					"start":    0,
					"duration": aDur,
				},
				"target_timerange": map[string]int64{
					"start":    cursorUS + us(0.20),
					"duration": aDur,
				},
				"volume": 1.0,
			})
		}
		cursorUS += durUS
	}

	// Master mixed audio track (voiceover + ducked BGM + SFX)
	if sb.MasterAudio != "" {
		audioMaterials = append(audioMaterials, map[string]any{
			"id":            "mat_audio_master",
			"type":          "music",
			"path":          sb.MasterAudio,
			"material_name": filepath.Base(sb.MasterAudio),
			"duration":      cursorUS,
		})
		audioSegments = append(audioSegments, map[string]any{
			"id":          "seg_audio_master",
			"material_id": "mat_audio_master",
			"source_timerange": map[string]int64{
				"start":    0,
				"duration": cursorUS,
			},
			"target_timerange": map[string]int64{
				"start":    0,
				"duration": cursorUS,
			},
			"volume": 1.0,
		})
	}

	nowUS := time.Now().UnixMicro()
	draftContent := map[string]any{
		"id":           fmt.Sprintf("omni_draft_%d", time.Now().Unix()),
		"name":         firstNonEmptyStr(sb.Title, "Omni AI 短剧"),
		"version":      360000,
		"fps":          float64(fps),
		"duration":     cursorUS,
		"create_time":  nowUS,
		"update_time":  nowUS,
		"canvas_config": map[string]any{
			"width":  w,
			"height": h,
			"ratio":  firstNonEmptyStr(sb.Aspect, "9:16"),
		},
		"materials": map[string]any{
			"videos": videoMaterials,
			"audios": audioMaterials,
			"texts":  textMaterials,
		},
		"tracks": []map[string]any{
			{"id": "track_video_main", "type": "video", "segments": videoSegments},
			{"id": "track_audio_main", "type": "audio", "segments": audioSegments},
			{"id": "track_text_sub", "type": "text", "segments": textSegments},
		},
	}

	contentBytes, err := json.MarshalIndent(draftContent, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(draftDir, "draft_content.json"), append(contentBytes, '\n'), 0o644); err != nil {
		return "", err
	}

	metaInfo := map[string]any{
		"draft_id":                draftContent["id"],
		"draft_name":              firstNonEmptyStr(sb.Title, "Omni AI 短剧"),
		"draft_fold_path":         draftDir,
		"draft_root_path":         filepath.Dir(draftDir),
		"draft_cover":             sb.CoverPNG,
		"tm_draft_create":         nowUS,
		"tm_draft_modified":       nowUS,
		"tm_duration":             cursorUS,
		"draft_removable_storage": false,
		"omni_generator":          "Omni Workflow Studio v3",
	}
	metaBytes, err := json.MarshalIndent(metaInfo, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(draftDir, "draft_meta_info.json"), append(metaBytes, '\n'), 0o644); err != nil {
		return "", err
	}

	sb.JianyingDraftDir = draftDir
	return draftDir, nil
}

func firstPositiveFloat(a, b float64) float64 {
	if a > 0 {
		return a
	}
	return b
}
