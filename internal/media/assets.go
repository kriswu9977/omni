package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// CharacterAsset defines a persistent short-drama character anchor used across episodes
// to keep appearance, wardrobe, and voice consistent across all shots.
type CharacterAsset struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	Role                string            `json:"role"` // protagonist | antagonist | supporting | narrator
	GenderAge           string            `json:"gender_age,omitempty"`
	VoiceGender         string            `json:"voice_gender,omitempty"` // male | female | narrator
	HairAndFace         string            `json:"hair_and_face,omitempty"`
	Costume             string            `json:"costume,omitempty"`
	DistinctiveFeatures string            `json:"distinctive_features,omitempty"`
	AppearancePrompt    string            `json:"appearance_prompt"`
	NegativePrompt      string            `json:"negative_prompt,omitempty"`
	ColorHex            string            `json:"color_hex,omitempty"`
	WardrobeVariants    map[string]string `json:"wardrobe_variants,omitempty"`
	RefSheetPaths       []string          `json:"ref_sheet_paths,omitempty"`
	SelectedRefPath     string            `json:"selected_ref_path,omitempty"`
	Seed                int64             `json:"seed,omitempty"`
	VoiceProvider       string            `json:"voice_provider,omitempty"` // doubao | minimax | fish | elevenlabs | mac_say
	VoiceID             string            `json:"voice_id,omitempty"`
	VoiceStyle          string            `json:"voice_style,omitempty"`
	Locked              bool              `json:"locked"`
}

// AnchorSummary builds a compact, deterministic visual identity anchor string combining face,
// hair, costume, distinctive traits, and base appearance prompt so every shot stays consistent.
func (c CharacterAsset) AnchorSummary() string {
	var parts []string
	if s := strings.TrimSpace(c.GenderAge); s != "" {
		parts = append(parts, s)
	}
	if s := strings.TrimSpace(c.HairAndFace); s != "" {
		parts = append(parts, "face/hair: "+s)
	}
	if s := strings.TrimSpace(c.Costume); s != "" {
		parts = append(parts, "costume: "+s)
	}
	if s := strings.TrimSpace(c.DistinctiveFeatures); s != "" {
		parts = append(parts, "traits: "+s)
	}
	if s := strings.TrimSpace(c.AppearancePrompt); s != "" {
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return c.Name
	}
	return fmt.Sprintf("[%s: %s]", firstNonEmptyStr(c.Name, c.ID), strings.Join(parts, "; "))
}

// SceneAsset defines a reusable environment/location concept sheet for lighting & prop continuity.
type SceneAsset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Location     string `json:"location,omitempty"`
	TimeOfDay    string `json:"time_of_day,omitempty"`
	Lighting     string `json:"lighting,omitempty"`
	EnvPrompt    string `json:"env_prompt"`
	RefImagePath string `json:"ref_image_path,omitempty"`
}

// CastDesign bundles all characters and core scenes for a drama series.
type CastDesign struct {
	SeriesID   string           `json:"series_id"`
	Title      string           `json:"title"`
	Genre      string           `json:"genre"`
	Mood       string           `json:"mood"`
	Characters []CharacterAsset `json:"characters"`
	Scenes     []SceneAsset     `json:"scenes"`
}

// EpisodeMemory tracks cross-episode continuity (summaries, character arcs, unresolved cliffhangers).
type EpisodeMemory struct {
	SeriesID        string            `json:"series_id"`
	Title           string            `json:"title"`
	LastEpisode     int               `json:"last_episode"`
	EpisodeHistory  []string          `json:"episode_history,omitempty"`
	CharacterStates map[string]string `json:"character_states,omitempty"`
	OpenHooks       []string          `json:"open_hooks,omitempty"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// CastBuildResult summarizes generated character reference sheets and scene concept art.
type CastBuildResult struct {
	CastJSONPath   string
	CharacterPaths []string
	ScenePaths     []string
	AIGenerated    int
	NativeRendered int
	EngineLabel    string
}

// LoadOrParseCastDesign loads cast design, prioritizing fresh Agent text outputs over disk files.
func LoadOrParseCastDesign(workDir, seriesID, brief, bibleText, designText string) *CastDesign {
	return LoadOrParseCastDesignSince(workDir, seriesID, brief, bibleText, designText, time.Time{})
}

// LoadOrParseCastDesignSince parses structured characters/scenes from current run outputs first
// (or a freshly written drama/cast_design.json modified at or after runStartedAt), preventing
// stale cast files from earlier stories from overriding a new run.
func LoadOrParseCastDesignSince(workDir, seriesID, brief, bibleText, designText string, runStartedAt time.Time) *CastDesign {
	// 1. Prefer freshly written disk file if Agent wrote drama/cast_design.json during THIS run.
	if workDir != "" && !runStartedAt.IsZero() {
		cutoff := runStartedAt.Add(-time.Second)
		for _, cand := range []string{
			filepath.Join(workDir, "drama", "cast_design.json"),
			filepath.Join(workDir, "drama", "ep01_cast.json"),
		} {
			if fi, err := os.Stat(cand); err == nil && !fi.ModTime().Before(cutoff) {
				if raw, rerr := os.ReadFile(cand); rerr == nil {
					if cd := tryParseCastJSON(string(raw)); cd != nil && len(cd.Characters) > 0 {
						normalizeCastDesign(cd, seriesID, brief, bibleText)
						return cd
					}
				}
			}
		}
	}
	// 2. Parse structured JSON directly from current run Agent outputs (designText -> bibleText).
	for _, txt := range []string{designText, bibleText} {
		if cd := tryParseCastJSON(txt); cd != nil && len(cd.Characters) > 0 {
			normalizeCastDesign(cd, seriesID, brief, bibleText)
			return cd
		}
	}
	// 3. Only fall back to pre-existing disk file when runStartedAt is unset (direct legacy callers).
	if workDir != "" && runStartedAt.IsZero() {
		for _, cand := range []string{
			filepath.Join(workDir, "drama", "cast_design.json"),
			filepath.Join(workDir, "drama", "ep01_cast.json"),
		} {
			if raw, err := os.ReadFile(cand); err == nil {
				if cd := tryParseCastJSON(string(raw)); cd != nil && len(cd.Characters) > 0 {
					normalizeCastDesign(cd, seriesID, brief, bibleText)
					return cd
				}
			}
		}
	}
	cd := buildDefaultCastDesign(seriesID, brief, bibleText)
	normalizeCastDesign(cd, seriesID, brief, bibleText)
	return cd
}

func tryParseCastJSON(raw string) *CastDesign {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var cands []string
	for _, m := range reJSONFence.FindAllStringSubmatch(raw, -1) {
		if len(m) > 1 {
			cands = append(cands, strings.TrimSpace(m[1]))
		}
	}
	if strings.HasPrefix(raw, "{") {
		cands = append([]string{raw}, cands...)
	}
	if idx := strings.Index(raw, "{"); idx >= 0 {
		if end := strings.LastIndex(raw, "}"); end > idx {
			sub := raw[idx : end+1]
			if strings.Contains(strings.ToLower(sub), "character") {
				cands = append(cands, sub)
			}
		}
	}
	for _, cand := range cands {
		var obj map[string]any
		if json.Unmarshal([]byte(cand), &obj) != nil || obj == nil {
			continue
		}
		rawChars := firstSlice(obj, "characters", "cast", "roles")
		if len(rawChars) == 0 {
			continue
		}
		cd := &CastDesign{
			SeriesID: anyStr(obj, "series_id", "seriesId"),
			Title:    anyStr(obj, "title", "drama_title"),
			Genre:    anyStr(obj, "genre"),
			Mood:     anyStr(obj, "mood"),
		}
		for i, item := range rawChars {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name := firstNonEmptyStr(anyStr(m, "name", "character", "角色名"), fmt.Sprintf("角色%d", i+1))
			id := firstNonEmptyStr(anyStr(m, "id", "char_id"), fmt.Sprintf("char_%02d", i+1))
			vg := firstNonEmptyStr(anyStr(m, "voice_gender", "gender"), inferVoiceGender(name))
			hairFace := anyStr(m, "hair_and_face", "face_hair", "五官发型")
			costume := anyStr(m, "costume", "outfit", "wardrobe", "服装")
			traits := anyStr(m, "distinctive_features", "signature_traits", "features", "特征锚点")
			neg := anyStr(m, "negative_prompt", "negative", "反向提示词")
			colorHex := anyStr(m, "color_hex", "theme_color")
			genderAge := firstNonEmptyStr(anyStr(m, "gender_age", "age_range", "age", "年龄性别"), strings.TrimSpace(anyStr(m, "gender")+" "+anyStr(m, "age_range")))
			var wardrobe map[string]string
			if rawW, ok := m["wardrobe_variants"].(map[string]any); ok && len(rawW) > 0 {
				wardrobe = make(map[string]string, len(rawW))
				for k, v := range rawW {
					if vs := strings.TrimSpace(fmt.Sprintf("%v", v)); vs != "" {
						wardrobe[k] = vs
					}
				}
			}
			var seed int64
			if sf := anyFloat(m, "seed"); sf > 0 {
				seed = int64(sf)
			}
			cd.Characters = append(cd.Characters, CharacterAsset{
				ID:                  id,
				Name:                name,
				Role:                firstNonEmptyStr(anyStr(m, "role", "定位"), "protagonist"),
				GenderAge:           genderAge,
				VoiceGender:         vg,
				HairAndFace:         hairFace,
				Costume:             costume,
				DistinctiveFeatures: traits,
				AppearancePrompt:    firstNonEmptyStr(anyStr(m, "appearance_prompt", "visual_anchor", "appearance", "外貌"), fmt.Sprintf("East Asian film character %s, consistent facial structure, cinematic portrait", name)),
				NegativePrompt:      neg,
				ColorHex:            colorHex,
				WardrobeVariants:    wardrobe,
				Seed:                seed,
				VoiceProvider:       firstNonEmptyStr(anyStr(m, "voice_provider"), "auto"),
				VoiceID:             firstNonEmptyStr(anyStr(m, "voice_id", "voice", "声线"), anyStr(m, "voice_profile")),
				VoiceStyle:          anyStr(m, "voice_style", "tone", "情绪风格"),
			})
		}
		for i, item := range firstSlice(obj, "scenes", "locations", "settings") {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			sname := firstNonEmptyStr(anyStr(m, "name", "scene", "场景名"), fmt.Sprintf("场景%d", i+1))
			cd.Scenes = append(cd.Scenes, SceneAsset{
				ID:        firstNonEmptyStr(anyStr(m, "id", "scene_id"), fmt.Sprintf("scene_%02d", i+1)),
				Name:      sname,
				Location:  anyStr(m, "location", "地点"),
				TimeOfDay: anyStr(m, "time_of_day", "time", "时段"),
				Lighting:  firstNonEmptyStr(anyStr(m, "lighting", "光影"), "dramatic cinematic rim light"),
				EnvPrompt: firstNonEmptyStr(anyStr(m, "env_prompt", "visual_prompt", "prompt", "description", "环境描述"), fmt.Sprintf("9:16 cinematic film location: %s, atmospheric volumetric lighting, no text", sname)),
			})
		}
		if len(cd.Characters) > 0 {
			return cd
		}
	}
	return nil
}

func buildDefaultCastDesign(seriesID, brief, bibleText string) *CastDesign {
	mood := detectMood(brief + "\n" + bibleText)
	title := extractDramaTitle(bibleText, "", "", brief)
	return &CastDesign{
		SeriesID: firstNonEmptyStr(seriesID, "series_01"),
		Title:    title,
		Genre:    moodToGenreLabel(mood),
		Mood:     mood,
		Characters: []CharacterAsset{
			{
				ID:               "char_male_lead",
				Name:             "林渊",
				Role:             "protagonist",
				GenderAge:        "男, 28岁",
				VoiceGender:      "male",
				AppearancePrompt: "28yo East Asian male lead, sharp jawline, calm intense eyes, neat short black hair, tailored charcoal coat over crisp black turtleneck, cinematic film lighting, character turnaround sheet",
				WardrobeVariants: map[string]string{
					"default":  "tailored charcoal wool coat, black turtleneck, subtle silver watch",
					"delivery": "dark rain-slicked windbreaker jacket, understated cap",
				},
				Seed:          420101,
				VoiceProvider: "auto",
				VoiceID:       "male_deep_calm",
				VoiceStyle:    "沉稳克制、压迫感强",
			},
			{
				ID:               "char_female_lead",
				Name:             "苏晚",
				Role:             "co-protagonist",
				GenderAge:        "女, 26岁",
				VoiceGender:      "female",
				AppearancePrompt: "26yo East Asian female executive lead, expressive sharp eyes, sleek dark chestnut shoulder-length hair, ivory structured blazer, pearl stud earrings, cinematic portrait turnaround sheet",
				WardrobeVariants: map[string]string{
					"default": "ivory tailored blazer, silk blouse, leather dossier",
					"evening": "emerald satin evening dress, dramatic rim light",
				},
				Seed:          420202,
				VoiceProvider: "auto",
				VoiceID:       "female_crisp_confident",
				VoiceStyle:    "干练果断、情绪张力强",
			},
		},
		Scenes: []SceneAsset{
			{
				ID:        "scene_penthouse",
				Name:      "顶层董事会议室（雨夜）",
				Lighting:  "冷蓝霓虹窗光 + 暖琥珀桌面重点光",
				EnvPrompt: "9:16 luxury skyscraper penthouse boardroom at night, rain-streaked floor-to-ceiling glass overlooking glowing neon skyline, polished dark marble table, dramatic film noir lighting, no text",
			},
			{
				ID:        "scene_alley",
				Name:      "雨夜街角霓虹廊道",
				Lighting:  "潮湿地面霓虹反射 + 强烈轮廓逆光",
				EnvPrompt: "9:16 cinematic rainy urban street corner at night, wet asphalt reflecting cyan and amber neon signs, misty depth of field, moody suspense drama location, no text",
			},
		},
	}
}

func normalizeCastDesign(cd *CastDesign, seriesID, brief, bibleText string) {
	if cd.SeriesID == "" {
		cd.SeriesID = firstNonEmptyStr(seriesID, "series_01")
	}
	if cd.Title == "" {
		cd.Title = extractDramaTitle(bibleText, "", "", brief)
	}
	if cd.Mood == "" {
		cd.Mood = detectMood(cd.Title + " " + brief + " " + bibleText)
	}
	if cd.Genre == "" {
		cd.Genre = moodToGenreLabel(cd.Mood)
	}
	for i := range cd.Characters {
		ch := &cd.Characters[i]
		if ch.ID == "" {
			ch.ID = fmt.Sprintf("char_%02d", i+1)
		}
		if ch.VoiceGender == "" {
			ch.VoiceGender = inferVoiceGender(ch.Name)
		}
		if ch.Seed == 0 {
			ch.Seed = int64(420100 + (i+1)*101)
		}
		if ch.VoiceProvider == "" {
			ch.VoiceProvider = "auto"
		}
		if ch.VoiceID == "" {
			ch.VoiceID = ch.VoiceGender + "_default"
		}
	}
	if len(cd.Scenes) == 0 {
		cd.Scenes = buildDefaultCastDesign(cd.SeriesID, brief, bibleText).Scenes
	}
	for i := range cd.Scenes {
		if cd.Scenes[i].ID == "" {
			cd.Scenes[i].ID = fmt.Sprintf("scene_%02d", i+1)
		}
	}
}

// SaveCastDesignJSON persists cast_design.json atomically.
func SaveCastDesignJSON(path string, cd *CastDesign) error {
	if cd == nil || path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cd, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// FindCharacter looks up a character by ID or exact Name.
func (cd *CastDesign) FindCharacter(idOrName string) *CharacterAsset {
	if cd == nil || strings.TrimSpace(idOrName) == "" {
		return nil
	}
	q := strings.TrimSpace(idOrName)
	for i := range cd.Characters {
		if strings.EqualFold(cd.Characters[i].ID, q) || strings.EqualFold(cd.Characters[i].Name, q) {
			return &cd.Characters[i]
		}
	}
	return nil
}

// FindScene looks up a scene by ID or Name.
func (cd *CastDesign) FindScene(idOrName string) *SceneAsset {
	if cd == nil || strings.TrimSpace(idOrName) == "" {
		return nil
	}
	q := strings.TrimSpace(idOrName)
	for i := range cd.Scenes {
		if strings.EqualFold(cd.Scenes[i].ID, q) || strings.EqualFold(cd.Scenes[i].Name, q) {
			return &cd.Scenes[i]
		}
	}
	return nil
}

// GenerateCharacterAndSceneAssets renders character turnaround/定妆 reference sheets (with candidate variants)
// and scene concept reference images into assetsDir/characters and assetsDir/scenes.
func GenerateCharacterAndSceneAssets(
	ctx context.Context,
	cd *CastDesign,
	assetsDir string,
	imgCfg ImageAPIConfig,
	variants int,
	forceRegen bool,
) (CastBuildResult, error) {
	if cd == nil || len(cd.Characters) == 0 {
		return CastBuildResult{}, fmt.Errorf("cast design has no characters")
	}
	if variants <= 0 {
		variants = 1
	}
	if variants > 4 {
		variants = 4
	}
	charDir := filepath.Join(assetsDir, "characters")
	sceneDir := filepath.Join(assetsDir, "scenes")
	if err := os.MkdirAll(charDir, 0o755); err != nil {
		return CastBuildResult{}, err
	}
	if err := os.MkdirAll(sceneDir, 0o755); err != nil {
		return CastBuildResult{}, err
	}

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		sem      = make(chan struct{}, 3)
		aiCount  int
		natCount int
	)

	genImage := func(outPath, prompt, mood string, seedIdx int) {
		defer func() {
			<-sem
			wg.Done()
		}()
		if !forceRegen {
			if fi, err := os.Stat(outPath); err == nil && fi.Size() > 512 {
				return
			}
		}
		if imgCfg.IsConfigured() {
			var pngBytes []byte
			var err error
			if imgCfg.Kind == "gemini" {
				pngBytes, err = callGeminiImageAPI(ctx, imgCfg, prompt)
			} else {
				pngBytes, err = callOpenAIImageAPI(ctx, imgCfg, prompt)
			}
			if err == nil && len(pngBytes) > 1024 {
				if os.WriteFile(outPath, pngBytes, 0o644) == nil {
					mu.Lock()
					aiCount++
					mu.Unlock()
					return
				}
			}
		}
		if err := renderGoFallbackKeyframePNG(outPath, 720, 1280, mood, seedIdx); err == nil {
			mu.Lock()
			natCount++
			mu.Unlock()
		}
	}

	var charPaths []string
	for ci := range cd.Characters {
		ch := &cd.Characters[ci]
		ch.RefSheetPaths = nil
		for v := 1; v <= variants; v++ {
			outPath := filepath.Join(charDir, fmt.Sprintf("%s_ref_v%d.png", sanitizeAssetID(ch.ID), v))
			ch.RefSheetPaths = append(ch.RefSheetPaths, outPath)
			charPaths = append(charPaths, outPath)
			prompt := fmt.Sprintf("Character reference sheet & costume turnaround (front, 3/4, profile) for Chinese vertical short drama, ultra-consistent face, studio neutral rim lighting, NO text or watermark. %s",
				ch.AnchorSummary())
			if strings.TrimSpace(ch.NegativePrompt) != "" {
				prompt += " Avoid: " + strings.TrimSpace(ch.NegativePrompt)
			}
			wg.Add(1)
			sem <- struct{}{}
			go genImage(outPath, prompt, cd.Mood, ci*10+v)
		}
		if ch.SelectedRefPath == "" && len(ch.RefSheetPaths) > 0 {
			ch.SelectedRefPath = ch.RefSheetPaths[0]
		}
	}

	var scenePaths []string
	for si := range cd.Scenes {
		sc := &cd.Scenes[si]
		outPath := filepath.Join(sceneDir, fmt.Sprintf("%s_concept.png", sanitizeAssetID(sc.ID)))
		sc.RefImagePath = outPath
		scenePaths = append(scenePaths, outPath)
		prompt := fmt.Sprintf("9:16 cinematic film environment concept sheet, empty scene background for short drama continuity, %s. Lighting: %s. NO text, NO people.",
			sc.EnvPrompt, sc.Lighting)
		wg.Add(1)
		sem <- struct{}{}
		go genImage(outPath, prompt, cd.Mood, 50+si)
	}

	wg.Wait()

	castPath := filepath.Join(filepath.Dir(assetsDir), "cast_design.json")
	_ = SaveCastDesignJSON(castPath, cd)

	engine := "内置角色/场景占位渲染器 (9:16 PNG)"
	if aiCount > 0 && natCount == 0 {
		engine = fmt.Sprintf("AI 生图 API (%s · %s)", imgCfg.Kind, imgCfg.Model)
	} else if aiCount > 0 {
		engine = fmt.Sprintf("AI 生图 (%d 张) + 内置渲染 (%d 张)", aiCount, natCount)
	}
	return CastBuildResult{
		CastJSONPath:   castPath,
		CharacterPaths: charPaths,
		ScenePaths:     scenePaths,
		AIGenerated:    aiCount,
		NativeRendered: natCount,
		EngineLabel:    engine,
	}, nil
}

// SaveEpisodeMemory persists series-level continuity memory into drama/memory.json.
func SaveEpisodeMemory(dramaDir string, mem EpisodeMemory) error {
	if dramaDir == "" {
		return nil
	}
	mem.UpdatedAt = time.Now().UTC()
	if err := os.MkdirAll(dramaDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(mem, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dramaDir, "memory.json"), append(raw, '\n'), 0o644)
}

// LoadEpisodeMemory reads drama/memory.json if present.
func LoadEpisodeMemory(dramaDir string) *EpisodeMemory {
	if dramaDir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dramaDir, "memory.json"))
	if err != nil {
		return nil
	}
	var mem EpisodeMemory
	if json.Unmarshal(raw, &mem) != nil {
		return nil
	}
	return &mem
}

func computeShotPromptHash(prompt string, refPaths []string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(strings.TrimSpace(prompt)))
	for _, rp := range refPaths {
		_, _ = h.Write([]byte("|" + strings.TrimSpace(rp)))
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func sanitizeAssetID(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_-")
	if out == "" {
		return "asset"
	}
	return out
}
