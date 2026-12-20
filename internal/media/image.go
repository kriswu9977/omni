package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ImageAPIConfig configures an optional real AI Image Generation API (Gemini / OpenAI-compatible / Flux gateway).
// When empty/unconfigured, Omni automatically falls back to its built-in macOS CoreGraphics Cinema Storyboard Renderer.
type ImageAPIConfig struct {
	Kind    string // "" | "gemini" | "openai"
	BaseURL string
	APIKey  string
	Model   string
}

func (c ImageAPIConfig) IsConfigured() bool {
	return c.Kind != "" && strings.TrimSpace(c.APIKey) != ""
}

// DetectImageAPIFromEnv inspects standard environment variables for Gemini / OpenAI image generation keys.
func DetectImageAPIFromEnv() ImageAPIConfig {
	if key := firstNonEmptyStr(os.Getenv("GEMINI_API_KEY"), os.Getenv("GOOGLE_API_KEY")); key != "" {
		return ImageAPIConfig{
			Kind:    "gemini",
			BaseURL: "https://generativelanguage.googleapis.com",
			APIKey:  key,
			Model:   "gemini-2.5-flash-image",
		}
	}
	if key := strings.TrimSpace(os.Getenv("OPENAI_API_KEY")); key != "" {
		base := strings.TrimSpace(os.Getenv("OPENAI_BASE_URL"))
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		return ImageAPIConfig{
			Kind:    "openai",
			BaseURL: base,
			APIKey:  key,
			Model:   "gpt-image-1",
		}
	}
	return ImageAPIConfig{}
}

// KeyframeBuildResult summarizes the generated shot keyframe PNGs and poster cover.
type KeyframeBuildResult struct {
	KeyframePaths []string
	CoverPath     string
	AIGenerated   int
	NativeRendered int
	EngineLabel   string
}

// GenerateKeyframes generates a 9:16 PNG keyframe for every shot in sb + a poster cover image.
// Uses configured AI Image Generation API first (in parallel), then fills any remaining shots + poster
// via Omni's native macOS CoreGraphics Cinema Renderer (with pure-Go PNG fallback).
func GenerateKeyframes(ctx context.Context, sb *DramaStoryboard, assetsDir string, imgCfg ImageAPIConfig) (KeyframeBuildResult, error) {
	return GenerateKeyframesWithCast(ctx, sb, nil, assetsDir, imgCfg, nil)
}

// GenerateKeyframesWithCast renders shot keyframes grounded in locked CharacterAsset & SceneAsset reference
// images, skipping already-rendered unchanged shots unless listed in rerollShotIDs.
func GenerateKeyframesWithCast(
	ctx context.Context,
	sb *DramaStoryboard,
	cast *CastDesign,
	assetsDir string,
	imgCfg ImageAPIConfig,
	rerollShotIDs map[string]bool,
) (KeyframeBuildResult, error) {
	if sb == nil || len(sb.Shots) == 0 {
		return KeyframeBuildResult{}, fmt.Errorf("storyboard has no shots")
	}
	kfDir := filepath.Join(assetsDir, "keyframes")
	if err := os.MkdirAll(kfDir, 0o755); err != nil {
		return KeyframeBuildResult{}, err
	}
	coverPath := filepath.Join(assetsDir, "cover_9x16.png")
	sb.CoverPNG = coverPath

	paths := make([]string, len(sb.Shots))
	for i := range sb.Shots {
		p := filepath.Join(kfDir, fmt.Sprintf("%s.png", sb.Shots[i].ID))
		sb.Shots[i].KeyframePath = p
		paths[i] = p
		// Remove stale file when explicitly rerolling this shot
		if len(rerollShotIDs) > 0 && (rerollShotIDs[sb.Shots[i].ID] || sb.Shots[i].NeedsReroll) {
			_ = os.Remove(p)
		}
	}

	aiCount := 0
	if imgCfg.IsConfigured() {
		// Group contiguous shots by SceneGroup: run different scene groups concurrently while
		// executing shots within the same SceneGroup sequentially so each shot can inherit the
		// previous same-scene keyframe as a lighting/composition/axis continuity reference.
		groups := groupShotIndicesByScene(sb.Shots)
		var (
			wg  sync.WaitGroup
			mu  sync.Mutex
			sem = make(chan struct{}, 3)
		)
		for _, grp := range groups {
			indices := grp
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer func() {
					<-sem
					wg.Done()
				}()
				prevGroupKeyframe := ""
				for pos, idx := range indices {
					sh := sb.Shots[idx]
					var refImages []string
					var anchorNotes []string
					var negNotes []string
					seenRef := map[string]bool{}
					addRef := func(p string) {
						p = strings.TrimSpace(p)
						if p == "" || seenRef[p] {
							return
						}
						if fi, err := os.Stat(p); err == nil && fi.Size() > 512 {
							seenRef[p] = true
							refImages = append(refImages, p)
						}
					}

					if cast != nil {
						for _, cid := range sh.CharacterIDs {
							if ch := cast.FindCharacter(cid); ch != nil {
								addRef(ch.SelectedRefPath)
								anchorNotes = append(anchorNotes, ch.AnchorSummary())
								if strings.TrimSpace(ch.NegativePrompt) != "" {
									negNotes = append(negNotes, strings.TrimSpace(ch.NegativePrompt))
								}
							}
						}
						if len(refImages) == 0 && sh.Speaker != "" && sh.Speaker != "旁白" {
							if ch := cast.FindCharacter(firstNonEmptyStr(sh.SpeakerID, sh.Speaker)); ch != nil {
								addRef(ch.SelectedRefPath)
								anchorNotes = append(anchorNotes, ch.AnchorSummary())
								if strings.TrimSpace(ch.NegativePrompt) != "" {
									negNotes = append(negNotes, strings.TrimSpace(ch.NegativePrompt))
								}
							}
						}
						if sh.SceneID != "" {
							if sc := cast.FindScene(sh.SceneID); sc != nil {
								addRef(sc.RefImagePath)
							}
						}
					}
					// Attach previous same-scene keyframe for visual continuity (lighting, palette, spatial axis)
					if pos > 0 && prevGroupKeyframe != "" && sh.ContinuityMode != "scene_switch" {
						addRef(prevGroupKeyframe)
					}

					fullPrompt := fmt.Sprintf("Vertical 9:16 cinematic film still for Chinese short drama, photorealistic lighting, shallow depth of field, strictly preserve exact character faces, hair, costume and environment continuity from reference images, NO text or watermarks. %s", sh.VisualPrompt)
					if len(anchorNotes) > 0 {
						fullPrompt += " Character anchors: " + strings.Join(anchorNotes, " ")
					}
					if strings.TrimSpace(sh.WardrobeState) != "" {
						fullPrompt += " Wardrobe & prop state: " + strings.TrimSpace(sh.WardrobeState) + "."
					}
					if strings.TrimSpace(sh.LightingAnchor) != "" {
						fullPrompt += " Lighting continuity: " + strings.TrimSpace(sh.LightingAnchor) + "."
					}
					if len(negNotes) > 0 {
						fullPrompt += " Strictly avoid: " + strings.Join(negNotes, "; ")
					}

					h := computeShotPromptHash(fullPrompt, refImages)
					if fi, serr := os.Stat(sh.KeyframePath); serr == nil && fi.Size() > 1024 && sh.PromptHash == h && !rerollShotIDs[sh.ID] && !sh.NeedsReroll {
						prevGroupKeyframe = sh.KeyframePath
						continue
					}
					mu.Lock()
					sb.Shots[idx].PromptHash = h
					mu.Unlock()

					var pngBytes []byte
					var err error
					if imgCfg.Kind == "gemini" {
						pngBytes, err = callGeminiImageWithRefs(ctx, imgCfg, fullPrompt, refImages)
					} else {
						pngBytes, err = callOpenAIImageAPI(ctx, imgCfg, fullPrompt)
					}
					if err == nil && len(pngBytes) > 1024 {
						if werr := os.WriteFile(sh.KeyframePath, pngBytes, 0o644); werr == nil {
							mu.Lock()
							aiCount++
							mu.Unlock()
							prevGroupKeyframe = sh.KeyframePath
						}
					}
				}
			}()
		}
		wg.Wait()
	}

	// Render remaining shots + poster cover via macOS native CoreGraphics cinema renderer
	manifestPath := filepath.Join(assetsDir, "manifest.json")
	if err := SaveStoryboardJSON(manifestPath, sb); err != nil {
		return KeyframeBuildResult{}, err
	}
	if _, err := RunVideoComposer(ctx, "keyframes", manifestPath); err != nil {
		// Pure-Go fallback if swiftc is unavailable or failed
		for i, sh := range sb.Shots {
			if _, serr := os.Stat(sh.KeyframePath); serr != nil {
				_ = renderGoFallbackKeyframePNG(sh.KeyframePath, sb.Width, sb.Height, sh.Mood, i+1)
			}
		}
		if _, serr := os.Stat(coverPath); serr != nil {
			_ = renderGoFallbackKeyframePNG(coverPath, sb.Width, sb.Height, sb.Mood, 0)
		}
	}

	nativeCount := len(sb.Shots) - aiCount
	engine := "Omni 内置电影分镜渲染器 (CoreGraphics 9:16)"
	if aiCount == len(sb.Shots) {
		engine = fmt.Sprintf("AI 生图 API (%s · %s)", imgCfg.Kind, imgCfg.Model)
	} else if aiCount > 0 {
		engine = fmt.Sprintf("AI 生图 API (%d 张) + 内置电影分镜渲染 (%d 张)", aiCount, nativeCount)
	}
	return KeyframeBuildResult{
		KeyframePaths:  paths,
		CoverPath:      coverPath,
		AIGenerated:    aiCount,
		NativeRendered: nativeCount,
		EngineLabel:    engine,
	}, nil
}

// GenerateSingleImage invokes the configured AI Image Generation API (Gemini with optional
// reference images or OpenAI-compatible images/generations) and returns raw PNG/image bytes.
func GenerateSingleImage(ctx context.Context, cfg ImageAPIConfig, prompt string, refImages []string) ([]byte, error) {
	if !cfg.IsConfigured() {
		return nil, fmt.Errorf("image generation API is not configured")
	}
	if strings.EqualFold(cfg.Kind, "openai") {
		return callOpenAIImageAPI(ctx, cfg, prompt)
	}
	return callGeminiImageWithRefs(ctx, cfg, prompt, refImages)
}

func callGeminiImageAPI(ctx context.Context, cfg ImageAPIConfig, prompt string) ([]byte, error) {
	return callGeminiImageWithRefs(ctx, cfg, prompt, nil)
}

func callGeminiImageWithRefs(ctx context.Context, cfg ImageAPIConfig, prompt string, refImagePaths []string) ([]byte, error) {
	model := firstNonEmptyStr(cfg.Model, "gemini-2.5-flash-image")
	base := strings.TrimRight(firstNonEmptyStr(cfg.BaseURL, "https://generativelanguage.googleapis.com"), "/")
	url := fmt.Sprintf("%s/v1beta/models/%s:generateContent?key=%s", base, model, cfg.APIKey)
	parts := []map[string]any{{"text": prompt}}
	// Attach up to 3 character/scene reference PNGs for identity consistency
	attached := 0
	for _, rp := range refImagePaths {
		if attached >= 3 || strings.TrimSpace(rp) == "" {
			continue
		}
		if raw, err := os.ReadFile(rp); err == nil && len(raw) > 512 && len(raw) <= 8*1024*1024 {
			mime := "image/png"
			low := strings.ToLower(rp)
			if strings.HasSuffix(low, ".jpg") || strings.HasSuffix(low, ".jpeg") {
				mime = "image/jpeg"
			} else if strings.HasSuffix(low, ".webp") {
				mime = "image/webp"
			}
			parts = append(parts, map[string]any{
				"inlineData": map[string]any{
					"mimeType": mime,
					"data":     base64.StdEncoding.EncodeToString(raw),
				},
			})
			attached++
		}
	}
	body, _ := json.Marshal(map[string]any{
		"contents": []map[string]any{{
			"parts": parts,
		}},
		"generationConfig": map[string]any{
			"responseModalities": []string{"IMAGE"},
		},
	})
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 45 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gemini image HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData *struct {
						Data string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	for _, cand := range parsed.Candidates {
		for _, part := range cand.Content.Parts {
			if part.InlineData != nil && part.InlineData.Data != "" {
				return base64.StdEncoding.DecodeString(part.InlineData.Data)
			}
		}
	}
	return nil, fmt.Errorf("gemini image response contained no inlineData")
}

func callOpenAIImageAPI(ctx context.Context, cfg ImageAPIConfig, prompt string) ([]byte, error) {
	base := strings.TrimRight(firstNonEmptyStr(cfg.BaseURL, "https://api.openai.com/v1"), "/")
	if !strings.HasSuffix(base, "/images/generations") {
		if strings.HasSuffix(base, "/v1") {
			base += "/images/generations"
		} else {
			base += "/v1/images/generations"
		}
	}
	model := firstNonEmptyStr(cfg.Model, "gpt-image-1")
	body, _ := json.Marshal(map[string]any{
		"model":           model,
		"prompt":          prompt,
		"n":               1,
		"size":            "1024x1536",
		"response_format": "b64_json",
	})
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, base, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	resp, err := (&http.Client{Timeout: 45 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openai image HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Data) == 0 {
		return nil, fmt.Errorf("invalid openai image response")
	}
	if parsed.Data[0].B64JSON != "" {
		return base64.StdEncoding.DecodeString(parsed.Data[0].B64JSON)
	}
	if parsed.Data[0].URL != "" {
		dreq, derr := http.NewRequestWithContext(cctx, http.MethodGet, parsed.Data[0].URL, nil)
		if derr != nil {
			return nil, derr
		}
		dresp, derr := (&http.Client{Timeout: 30 * time.Second}).Do(dreq)
		if derr != nil {
			return nil, derr
		}
		defer dresp.Body.Close()
		return io.ReadAll(io.LimitReader(dresp.Body, 20*1024*1024))
	}
	return nil, fmt.Errorf("empty image payload")
}
