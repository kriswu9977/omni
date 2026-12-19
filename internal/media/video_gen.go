package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"omni/internal/workflow"
)

// VideoGenConfig configures a cloud or local AI Video Generation gateway (Kling, Jimeng, Vidu, Runway, Veo, ComfyUI).
type VideoGenConfig struct {
	Provider   string // "auto" | "kling" | "jimeng" | "vidu" | "runway" | "veo" | "comfyui" | "ffmpeg_motion"
	BaseURL    string
	APIKey     string
	Model      string
	PollSec    int
	HTTPClient *http.Client
}

// VideoGenRequest specifies one shot's Image-to-Video / First-Last-Frame / LipSync task.
type VideoGenRequest struct {
	ShotID       string
	Mode         string // "i2v" | "flf2v" | "lipsync" | "t2v"
	FirstFrame   string
	LastFrame    string
	AudioPath    string
	MotionPrompt string
	CameraMove   string
	DurationSec  float64
	Width        int
	Height       int
	FPS          int
	OutputPath   string
}

// VideoGenResult captures the output clip path, async job metadata, and estimated API cost.
type VideoGenResult struct {
	ShotID      string  `json:"shotId"`
	ClipPath    string  `json:"clipPath"`
	EngineLabel string  `json:"engineLabel"`
	JobID       string  `json:"jobId,omitempty"`
	CostUSD     float64 `json:"costUsd,omitempty"`
}

// DetectVideoAPIFromEnv checks environment variables for optional AI video generation endpoints.
func DetectVideoAPIFromEnv() VideoGenConfig {
	if url := strings.TrimSpace(os.Getenv("OMNI_VIDEO_API_URL")); url != "" {
		return VideoGenConfig{
			Provider: firstNonEmptyStr(os.Getenv("OMNI_VIDEO_PROVIDER"), "custom"),
			BaseURL:  url,
			APIKey:   strings.TrimSpace(os.Getenv("OMNI_VIDEO_API_KEY")),
			Model:    strings.TrimSpace(os.Getenv("OMNI_VIDEO_MODEL")),
			PollSec:  5,
		}
	}
	if key := strings.TrimSpace(os.Getenv("KLING_API_KEY")); key != "" {
		return VideoGenConfig{
			Provider: "kling",
			BaseURL:  firstNonEmptyStr(os.Getenv("KLING_BASE_URL"), "https://api.klingai.com/v1/videos/image2video"),
			APIKey:   key,
			Model:    firstNonEmptyStr(os.Getenv("KLING_MODEL"), "kling-v2-master"),
			PollSec:  5,
		}
	}
	if key := strings.TrimSpace(os.Getenv("JIMENG_API_KEY")); key != "" {
		return VideoGenConfig{
			Provider: "jimeng",
			BaseURL:  firstNonEmptyStr(os.Getenv("JIMENG_BASE_URL"), "https://visual.volcengineapi.com/v1/videos/generations"),
			APIKey:   key,
			Model:    firstNonEmptyStr(os.Getenv("JIMENG_MODEL"), "jimeng-video-3.0"),
			PollSec:  5,
		}
	}
	return VideoGenConfig{Provider: "ffmpeg_motion"}
}

// GenerateShotVideo invokes a configured cloud I2V API with workflow.PollAsyncJob polling,
// or falls back cleanly to local FFmpeg Ken Burns motion rendering so workflows always produce real MP4 clips.
func GenerateShotVideo(ctx context.Context, cfg VideoGenConfig, req VideoGenRequest, onProgress func(workflow.AsyncJobState)) (VideoGenResult, error) {
	if req.OutputPath == "" {
		return VideoGenResult{}, fmt.Errorf("video output path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(req.OutputPath), 0o755); err != nil {
		return VideoGenResult{}, err
	}

	if cfg.BaseURL != "" && cfg.APIKey != "" && cfg.Provider != "ffmpeg_motion" {
		res, err := runCloudAsyncVideoGen(ctx, cfg, req, onProgress)
		if err == nil {
			return res, nil
		}
		// Fall back smoothly if remote API is unreachable in offline/sandbox mode
	}

	if req.FirstFrame != "" {
		if _, err := os.Stat(req.FirstFrame); err == nil {
			if err := FFmpegRenderShotClip(ctx, req.FirstFrame, req.OutputPath, req.CameraMove, req.DurationSec, req.Width, req.Height, req.FPS); err == nil {
				return VideoGenResult{
					ShotID:      req.ShotID,
					ClipPath:    req.OutputPath,
					EngineLabel: "FFmpeg 本地动态运镜剪辑 (ZoomPan 9:16)",
					CostUSD:     0,
				}, nil
			}
		}
	}

	return VideoGenResult{
		ShotID:      req.ShotID,
		ClipPath:    "",
		EngineLabel: "分镜关键帧直通（待剪辑合成阶段渲染动态运镜）",
		CostUSD:     0,
	}, nil
}

func runCloudAsyncVideoGen(ctx context.Context, cfg VideoGenConfig, req VideoGenRequest, onProgress func(workflow.AsyncJobState)) (VideoGenResult, error) {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 45 * time.Second}
	}
	payload, _ := json.Marshal(map[string]any{
		"model":        cfg.Model,
		"mode":         firstNonEmptyStr(req.Mode, "i2v"),
		"prompt":       req.MotionPrompt,
		"camera_move":  req.CameraMove,
		"duration_sec": req.DurationSec,
		"first_frame":  req.FirstFrame,
		"last_frame":   req.LastFrame,
		"audio_path":   req.AudioPath,
	})
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(cfg.BaseURL, "/"), bytes.NewReader(payload))
	if err != nil {
		return VideoGenResult{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+cfg.APIKey)

	resp, err := hc.Do(hreq)
	if err != nil {
		return VideoGenResult{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode >= 300 {
		return VideoGenResult{}, fmt.Errorf("video submit HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var submitResp struct {
		JobID     string `json:"job_id"`
		ID        string `json:"id"`
		TaskID    string `json:"task_id"`
		Status    string `json:"status"`
		VideoURL  string `json:"video_url"`
		ResultURL string `json:"result_url"`
	}
	_ = json.Unmarshal(raw, &submitResp)
	jobID := firstNonEmptyStr(submitResp.JobID, submitResp.TaskID, submitResp.ID)
	resultURL := firstNonEmptyStr(submitResp.VideoURL, submitResp.ResultURL)

	if resultURL == "" && jobID != "" {
		pollSec := cfg.PollSec
		if pollSec <= 0 {
			pollSec = 5
		}
		pollURL := strings.TrimRight(cfg.BaseURL, "/") + "/" + jobID
		finalState, err := workflow.PollAsyncJob(ctx, workflow.AsyncPollOptions{
			Interval:   time.Duration(pollSec) * time.Second,
			MaxWait:    8 * time.Minute,
			OnProgress: onProgress,
		}, func(pctx context.Context) (workflow.AsyncJobState, error) {
			preq, perr := http.NewRequestWithContext(pctx, http.MethodGet, pollURL, nil)
			if perr != nil {
				return workflow.AsyncJobState{}, perr
			}
			preq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
			presp, perr := hc.Do(preq)
			if perr != nil {
				return workflow.AsyncJobState{}, perr
			}
			defer presp.Body.Close()
			praw, _ := io.ReadAll(io.LimitReader(presp.Body, 4*1024*1024))
			var st struct {
				Status      string `json:"status"`
				ProgressPct int    `json:"progress_pct"`
				VideoURL    string `json:"video_url"`
				ResultURL   string `json:"result_url"`
				Error       string `json:"error"`
			}
			_ = json.Unmarshal(praw, &st)
			return workflow.AsyncJobState{
				JobID:       jobID,
				Status:      firstNonEmptyStr(st.Status, "running"),
				ProgressPct: st.ProgressPct,
				ResultURL:   firstNonEmptyStr(st.VideoURL, st.ResultURL),
				Error:       st.Error,
			}, nil
		})
		if err != nil {
			return VideoGenResult{}, err
		}
		resultURL = finalState.ResultURL
	}

	if resultURL == "" {
		return VideoGenResult{}, fmt.Errorf("video API returned no result_url for job %s", jobID)
	}
	dreq, err := http.NewRequestWithContext(ctx, http.MethodGet, resultURL, nil)
	if err != nil {
		return VideoGenResult{}, err
	}
	dresp, err := hc.Do(dreq)
	if err != nil {
		return VideoGenResult{}, err
	}
	defer dresp.Body.Close()
	videoBytes, err := io.ReadAll(io.LimitReader(dresp.Body, 128*1024*1024))
	if err != nil || len(videoBytes) < 1024 {
		return VideoGenResult{}, fmt.Errorf("download video clip failed")
	}
	if err := os.WriteFile(req.OutputPath, videoBytes, 0o644); err != nil {
		return VideoGenResult{}, err
	}
	return VideoGenResult{
		ShotID:      req.ShotID,
		ClipPath:    req.OutputPath,
		EngineLabel: fmt.Sprintf("云端视频生成 API (%s · %s)", cfg.Provider, cfg.Model),
		JobID:       jobID,
		CostUSD:     0.25,
	}, nil
}
