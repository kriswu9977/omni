package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// cloudHTTPClient is used for OpenAI-compatible STT/TTS requests (swappable in tests).
var cloudHTTPClient = &http.Client{Timeout: 60 * time.Second}

// TranscribeWAV uploads a recorded WAV file to an OpenAI-compatible /audio/transcriptions endpoint.
func TranscribeWAV(ctx context.Context, cfg Config, apiKey, wavPath string) (string, error) {
	cfg = cfg.Normalize()
	if strings.TrimSpace(apiKey) == "" {
		return "", errors.New("云端语音 API Key 未配置，请在「设置 → 语音」中填写或切换为 macOS 本地引擎")
	}
	f, err := os.Open(wavPath)
	if err != nil {
		return "", fmt.Errorf("open recorded audio: %w", err)
	}
	defer f.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filepath.Base(wavPath))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", cfg.CloudSTTModel)
	if lang := localeToISO639(cfg.Locale); lang != "" {
		_ = mw.WriteField("language", lang)
	}
	_ = mw.WriteField("response_format", "json")
	if err := mw.Close(); err != nil {
		return "", err
	}

	endpoint := strings.TrimRight(cfg.CloudBaseURL, "/") + "/audio/transcriptions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := cloudHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("cloud STT request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("cloud STT HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &out); err == nil {
		return strings.TrimSpace(out.Text), nil
	}
	return strings.TrimSpace(string(raw)), nil
}

// SynthesizeSpeech calls an OpenAI-compatible /audio/speech endpoint and returns MP3 bytes.
func SynthesizeSpeech(ctx context.Context, cfg Config, apiKey, text string) ([]byte, error) {
	cfg = cfg.Normalize()
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("云端语音 API Key 未配置")
	}
	payload, err := json.Marshal(map[string]any{
		"model":           cfg.CloudTTSModel,
		"input":           text,
		"voice":           cfg.CloudTTSVoice,
		"response_format": "mp3",
	})
	if err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(cfg.CloudBaseURL, "/") + "/audio/speech"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	req.Header.Set("Content-Type", "application/json")

	resp, err := cloudHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cloud TTS request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("cloud TTS HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

// PlayAudioFile plays an audio file using macOS `afplay` (interruptible via ctx).
func PlayAudioFile(ctx context.Context, path string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("audio playback is only supported on macOS")
	}
	bin := "/usr/bin/afplay"
	if _, err := os.Stat(bin); err != nil {
		var lerr error
		bin, lerr = exec.LookPath("afplay")
		if lerr != nil {
			return fmt.Errorf("afplay not found: %w", lerr)
		}
	}
	cmd := exec.CommandContext(ctx, bin, path)
	return cmd.Run()
}

func localeToISO639(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	if l == "" || l == "auto" {
		return ""
	}
	if idx := strings.IndexAny(l, "-_"); idx > 0 {
		return l[:idx]
	}
	return l
}
