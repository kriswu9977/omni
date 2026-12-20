package media

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ShotSpec describes one camera shot in a 9:16 vertical AI short drama episode.
type ShotSpec struct {
	ID             string   `json:"id"`
	Index          int      `json:"index"`
	Title          string   `json:"title"`
	Scene          string   `json:"scene,omitempty"`
	SceneID        string   `json:"scene_id,omitempty"`
	SceneGroup     string   `json:"scene_group,omitempty"`     // contiguous scene group ID for tail-frame chaining
	ContinuityMode string   `json:"continuity_mode,omitempty"` // "chain_tail" | "cut_same_scene" | "scene_switch"
	CharacterIDs   []string `json:"character_ids,omitempty"`   // 出镜角色 ID 列表（用于自动绑定定妆参考图）
	WardrobeState  string   `json:"wardrobe_state,omitempty"`  // 服饰/道具连续状态（如「外套淋湿、左手握U盘」）
	LightingAnchor string   `json:"lighting_anchor,omitempty"` // 场景光影与色调方向锚点
	Framing        string   `json:"framing,omitempty"`         // 特写 / 中景 / 全景 / 仰拍
	CameraMove     string   `json:"camera_move,omitempty"`     // zoom_in | zoom_out | pan_left | pan_right | tilt_up | static
	DurationSec    float64  `json:"duration_sec"`              // target clip duration in seconds (strictly bounded within 1..15s)
	VisualPrompt   string   `json:"visual_prompt"`             // bilingual visual prompt for AI image/video generation
	EndFramePrompt string   `json:"end_frame_prompt,omitempty"` // optional end-frame pose/action anchor for FLF2V continuity
	Mood           string   `json:"mood,omitempty"`            // suspense | romance | action | warm | ancient | cyber
	Speaker        string   `json:"speaker,omitempty"`         // character name or "旁白"
	SpeakerID      string   `json:"speaker_id,omitempty"`      // CharacterAsset.ID or "narrator"
	VoiceGender    string   `json:"voice_gender,omitempty"`    // female | male | narrator
	Emotion        string   `json:"emotion,omitempty"`         // tense | whisper | angry | crying | calm
	Dialogue       string   `json:"dialogue,omitempty"`        // spoken line + burned-in subtitle
	Subtitle       string   `json:"subtitle,omitempty"`        // optional override subtitle text
	SFXCues        []string `json:"sfx_cues,omitempty"`        // sound effect triggers e.g. ["rain_heavy","door_slam"]
	Transition     string   `json:"transition,omitempty"`      // cut | fade | flash
	KeyframePath   string   `json:"keyframe_path,omitempty"`
	TailFramePath  string   `json:"tail_frame_path,omitempty"` // previous clip's extracted last frame used as FLF2V/I2V first frame
	VideoClipPath  string   `json:"video_clip_path,omitempty"` // I2V/FLF2V or FFmpeg motion clip path
	ActualDurSec   float64  `json:"actual_dur_sec,omitempty"`  // probed actual duration of VideoClipPath
	LipSyncPath    string   `json:"lipsync_path,omitempty"`
	AudioPath      string   `json:"audio_path,omitempty"`
	AudioDurSec    float64  `json:"audio_dur_sec,omitempty"`
	StartTimeSec   float64  `json:"start_time_sec,omitempty"`
	EndTimeSec     float64  `json:"end_time_sec,omitempty"`
	QAScore        int      `json:"qa_score,omitempty"`
	QAIssues       []string `json:"qa_issues,omitempty"`
	NeedsReroll    bool     `json:"needs_reroll,omitempty"`
	PromptHash     string   `json:"prompt_hash,omitempty"`
}

// DramaStoryboard is the canonical structured production manifest consumed by Omni's media pipeline.
type DramaStoryboard struct {
	SeriesID           string           `json:"series_id,omitempty"`
	Title              string           `json:"title"`
	Episode            string           `json:"episode"`
	EpisodeNo          int              `json:"episode_no,omitempty"`
	Genre              string           `json:"genre"`
	Mood               string           `json:"mood"`
	Aspect             string           `json:"aspect"` // "9:16"
	Width              int              `json:"width"`
	Height             int              `json:"height"`
	FPS                int              `json:"fps"`
	TargetDurationSec  float64          `json:"target_duration_sec,omitempty"` // desired total episode duration (e.g. 120s / 150s / 180s)
	ClipMinSec         float64          `json:"clip_min_sec,omitempty"`        // single video clip min duration (1..15s)
	ClipMaxSec         float64          `json:"clip_max_sec,omitempty"`        // single video clip max duration (1..15s)
	ContinuityStrategy string           `json:"continuity_strategy,omitempty"` // "tail_chain" | "flf2v" | "fast_parallel"
	PlannedDurationSec float64          `json:"planned_duration_sec,omitempty"`
	ActualDurationSec  float64          `json:"actual_duration_sec,omitempty"`
	HookLine           string           `json:"hook_line,omitempty"`
	OutroLine          string           `json:"outro_line,omitempty"`
	Characters         []CharacterAsset `json:"characters,omitempty"`
	Scenes             []SceneAsset     `json:"scenes,omitempty"`
	Shots              []ShotSpec       `json:"shots"`
	MasterAudio        string           `json:"master_audio,omitempty"`
	SubtitleSRT        string           `json:"subtitle_srt,omitempty"`
	SubtitleASS        string           `json:"subtitle_ass,omitempty"`
	OutputMP4          string           `json:"output_mp4,omitempty"`
	CoverPNG           string           `json:"cover_png,omitempty"`
	JianyingDraftDir   string           `json:"jianying_draft_dir,omitempty"`
}

var (
	reJSONFence = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\}|\\[.*?\\])\\s*```")
	reShotLine  = regexp.MustCompile(`(?i)(?:镜头|分镜|Shot|Scene)\s*[#＃第]?\s*(\d+)[:：\.\s\-—]*(.*)`)
	reDialogue  = regexp.MustCompile(`^([^：:\n]{1,12})[：:]\s*[「“"']?(.+?)[」”"']?$`)
)

// LoadOrParseStoryboard extracts structured shots from fresh Agent outputs (or disk JSON when
// no newer output is available) and guarantees a rich, playable multi-shot 9:16 storyboard.
func LoadOrParseStoryboard(workDir, brief, bibleText, scriptText, storyboardText string) *DramaStoryboard {
	return LoadOrParseStoryboardSince(workDir, brief, bibleText, scriptText, storyboardText, time.Time{})
}

// LoadOrParseStoryboardSince prevents stale drama/ep01_storyboard.json files from earlier runs
// from shadowing a new story: it checks disk first ONLY if modified during the current run,
// otherwise parses fresh Agent JSON / Markdown outputs from this run before any legacy fallback.
func LoadOrParseStoryboardSince(workDir, brief, bibleText, scriptText, storyboardText string, runStartedAt time.Time) *DramaStoryboard {
	// 1. If Agent wrote drama/ep01_storyboard.json during THIS run, prefer that canonical file.
	if workDir != "" && !runStartedAt.IsZero() {
		diskPath := filepath.Join(workDir, "drama", "ep01_storyboard.json")
		if fi, err := os.Stat(diskPath); err == nil && !fi.ModTime().Before(runStartedAt.Add(-time.Second)) {
			if raw, rerr := os.ReadFile(diskPath); rerr == nil {
				if sb := tryParseStoryboardJSON(string(raw)); sb != nil && len(sb.Shots) >= 2 {
					normalizeStoryboard(sb, brief, bibleText, scriptText)
					return sb
				}
			}
		}
	}

	// 2. Parse JSON block directly from current run Agent outputs (n7/n4 -> n6/n3).
	for _, txt := range []string{storyboardText, scriptText} {
		if sb := tryParseStoryboardJSON(txt); sb != nil && len(sb.Shots) >= 2 {
			normalizeStoryboard(sb, brief, bibleText, scriptText)
			return sb
		}
	}

	// 3. Parse structured Markdown shots / dialogues from current run Agent outputs.
	sb, usedFallback := parseMarkdownStoryboardWithFlag(brief, bibleText, scriptText, storyboardText)
	if !usedFallback {
		normalizeStoryboard(sb, brief, bibleText, scriptText)
		return sb
	}

	// 4. For direct legacy callers without runStartedAt, check pre-existing disk JSON before generic fallback.
	if workDir != "" && runStartedAt.IsZero() {
		diskPath := filepath.Join(workDir, "drama", "ep01_storyboard.json")
		if raw, err := os.ReadFile(diskPath); err == nil {
			if diskSB := tryParseStoryboardJSON(string(raw)); diskSB != nil && len(diskSB.Shots) >= 2 {
				normalizeStoryboard(diskSB, brief, bibleText, scriptText)
				return diskSB
			}
		}
	}

	normalizeStoryboard(sb, brief, bibleText, scriptText)
	return sb
}

// SaveStoryboardJSON persists the canonical storyboard manifest to path.
func SaveStoryboardJSON(path string, sb *DramaStoryboard) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(sb, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func tryParseStoryboardJSON(raw string) *DramaStoryboard {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var candidates []string
	for _, m := range reJSONFence.FindAllStringSubmatch(raw, -1) {
		if len(m) > 1 {
			candidates = append(candidates, strings.TrimSpace(m[1]))
		}
	}
	if strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[") {
		candidates = append([]string{raw}, candidates...)
	}
	// Also try locating outermost {...} containing "shots"
	if idx := strings.Index(raw, "{"); idx >= 0 {
		if end := strings.LastIndex(raw, "}"); end > idx {
			sub := raw[idx : end+1]
			if strings.Contains(strings.ToLower(sub), "shot") {
				candidates = append(candidates, sub)
			}
		}
	}

	for _, cand := range candidates {
		// Shape A: {"title":..., "shots": [...]}
		var obj map[string]any
		if json.Unmarshal([]byte(cand), &obj) == nil && obj != nil {
			rawShots := firstSlice(obj, "shots", "scenes", "storyboard", "frames", "clips")
			if len(rawShots) > 0 {
				sb := &DramaStoryboard{
					Title:     anyStr(obj, "title", "drama_title", "name"),
					Episode:   anyStr(obj, "episode", "ep"),
					Genre:     anyStr(obj, "genre", "style"),
					Mood:      anyStr(obj, "mood", "tone"),
					HookLine:  anyStr(obj, "hook", "hook_line"),
					OutroLine: anyStr(obj, "outro", "outro_line", "cliffhanger"),
				}
				for i, item := range rawShots {
					if m, ok := item.(map[string]any); ok {
						sb.Shots = append(sb.Shots, shotFromMap(i+1, m))
					}
				}
				if len(sb.Shots) > 0 {
					return sb
				}
			}
		}
		// Shape B: top-level array [...]
		var arr []map[string]any
		if json.Unmarshal([]byte(cand), &arr) == nil && len(arr) > 0 {
			sb := &DramaStoryboard{}
			for i, m := range arr {
				sb.Shots = append(sb.Shots, shotFromMap(i+1, m))
			}
			return sb
		}
	}
	return nil
}

func shotFromMap(idx int, m map[string]any) ShotSpec {
	dur := anyFloat(m, "duration_sec", "duration", "seconds", "len")
	if dur <= 0 || dur > 120 {
		dur = 6.0
	}
	prompt := anyStr(m, "visual_prompt", "prompt", "image_prompt", "visual", "description", "scene_desc", "画面")
	dialogue := anyStr(m, "dialogue", "voiceover", "line", "lines", "text", "narration", "台词", "对白", "旁白")
	title := anyStr(m, "title", "scene", "shot_title", "name", "场次")
	if title == "" {
		title = fmt.Sprintf("镜头 %02d", idx)
	}
	contMode := normalizeContinuityMode(anyStr(m, "continuity_mode", "continuity", "连贯方式"))
	trans := anyStr(m, "transition", "转场")
	if trans == "" {
		if contMode == "chain_tail" {
			trans = "cut"
		} else {
			trans = "fade"
		}
	}
	return ShotSpec{
		ID:             firstNonEmptyStr(anyStr(m, "id", "shot_id"), fmt.Sprintf("shot_%02d", idx)),
		Index:          idx,
		Title:          title,
		Scene:          anyStr(m, "scene", "location", "setting"),
		SceneID:        anyStr(m, "scene_id", "sceneId"),
		SceneGroup:     anyStr(m, "scene_group", "sceneGroup", "group"),
		ContinuityMode: contMode,
		CharacterIDs:   anyStrSlice(m, "character_ids", "characterIds", "characters"),
		WardrobeState:  anyStr(m, "wardrobe_state", "wardrobeState", "costume_state", "道具状态"),
		LightingAnchor: anyStr(m, "lighting_anchor", "lightingAnchor", "lighting", "光影锚点"),
		Framing:        firstNonEmptyStr(anyStr(m, "framing", "shot_size", "景别"), defaultFraming(idx)),
		CameraMove:     normalizeCameraMove(anyStr(m, "camera_move", "camera", "motion", "运镜"), idx),
		DurationSec:    dur,
		VisualPrompt:   prompt,
		EndFramePrompt: anyStr(m, "end_frame_prompt", "endFramePrompt", "tail_prompt", "尾帧画面"),
		Mood:           anyStr(m, "mood", "emotion", "atmosphere", "情绪"),
		Speaker:        anyStr(m, "speaker", "character", "role", "角色"),
		SpeakerID:      anyStr(m, "speaker_id", "speakerId"),
		VoiceGender:    anyStr(m, "voice_gender", "gender"),
		Emotion:        anyStr(m, "emotion", "tone", "情绪标注"),
		Dialogue:       dialogue,
		Subtitle:       anyStr(m, "subtitle", "caption"),
		SFXCues:        anyStrSlice(m, "sfx_cues", "sfxCues", "sfx"),
		Transition:     trans,
	}
}

func parseMarkdownStoryboard(brief, bibleText, scriptText, storyboardText string) *DramaStoryboard {
	sb, _ := parseMarkdownStoryboardWithFlag(brief, bibleText, scriptText, storyboardText)
	return sb
}

func parseMarkdownStoryboardWithFlag(brief, bibleText, scriptText, storyboardText string) (*DramaStoryboard, bool) {
	combined := strings.TrimSpace(storyboardText)
	if combined == "" {
		combined = strings.TrimSpace(scriptText)
	}
	sb := &DramaStoryboard{
		Title: extractDramaTitle(bibleText, scriptText, storyboardText, brief),
		Mood:  detectMood(brief + "\n" + bibleText + "\n" + scriptText),
	}

	// Extract shots from headings/bullets in storyboard or script
	var current *ShotSpec
	flush := func() {
		if current != nil && (strings.TrimSpace(current.VisualPrompt) != "" || strings.TrimSpace(current.Dialogue) != "" || strings.TrimSpace(current.Title) != "") {
			sb.Shots = append(sb.Shots, *current)
		}
		current = nil
	}

	for _, rawLine := range strings.Split(combined, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "---") {
			continue
		}
		clean := strings.TrimSpace(strings.TrimLeft(line, "#*-•> "))
		if m := reShotLine.FindStringSubmatch(clean); len(m) >= 3 {
			flush()
			num, _ := strconv.Atoi(m[1])
			if num <= 0 {
				num = len(sb.Shots) + 1
			}
			rest := strings.TrimSpace(m[2])
			current = &ShotSpec{
				ID:          fmt.Sprintf("shot_%02d", num),
				Index:       num,
				Title:       firstNonEmptyStr(rest, fmt.Sprintf("镜头 %02d", num)),
				DurationSec: 4.0,
				CameraMove:  normalizeCameraMove(rest, num),
				Framing:     defaultFraming(num),
				Mood:        sb.Mood,
			}
			continue
		}
		if current != nil {
			lower := strings.ToLower(clean)
			switch {
			case strings.Contains(lower, "prompt") || strings.HasPrefix(clean, "画面") || strings.HasPrefix(clean, "视觉"):
				val := trimFieldLabel(clean)
				if current.VisualPrompt == "" {
					current.VisualPrompt = val
				} else {
					current.VisualPrompt += " " + val
				}
			case strings.HasPrefix(clean, "台词") || strings.HasPrefix(clean, "对白") || strings.HasPrefix(clean, "旁白") || strings.HasPrefix(lower, "dialogue") || strings.HasPrefix(lower, "voiceover"):
				val := trimFieldLabel(clean)
				if current.Dialogue == "" {
					current.Dialogue = val
				} else {
					current.Dialogue += " " + val
				}
			case strings.HasPrefix(clean, "运镜") || strings.HasPrefix(lower, "camera"):
				current.CameraMove = normalizeCameraMove(clean, current.Index)
			case strings.HasPrefix(clean, "景别") || strings.HasPrefix(lower, "framing"):
				current.Framing = trimFieldLabel(clean)
			default:
				if current.VisualPrompt == "" && len([]rune(clean)) >= 6 {
					current.VisualPrompt = clean
				}
			}
		}
	}
	flush()

	// Pull dialogue lines from scriptText to enrich shots that didn't capture spoken lines
	dialogues := extractScriptDialogues(scriptText)
	if len(sb.Shots) < 3 && len(dialogues) >= 3 {
		sb.Shots = nil
		limit := min(len(dialogues), 8)
		for i := 0; i < limit; i++ {
			d := dialogues[i]
			sb.Shots = append(sb.Shots, ShotSpec{
				ID:           fmt.Sprintf("shot_%02d", i+1),
				Index:        i + 1,
				Title:        fmt.Sprintf("第 %d 镜 · %s", i+1, d.speaker),
				Framing:      defaultFraming(i + 1),
				CameraMove:   normalizeCameraMove("", i+1),
				DurationSec:  4.0,
				VisualPrompt: fmt.Sprintf("cinematic 9:16 vertical short drama scene, %s speaking: %s", d.speaker, d.line),
				Mood:         sb.Mood,
				Speaker:      d.speaker,
				Dialogue:     d.line,
				Transition:   "fade",
			})
		}
	} else if len(dialogues) > 0 {
		dIdx := 0
		for i := range sb.Shots {
			if strings.TrimSpace(sb.Shots[i].Dialogue) == "" && dIdx < len(dialogues) {
				sb.Shots[i].Speaker = dialogues[dIdx].speaker
				sb.Shots[i].Dialogue = dialogues[dIdx].line
				dIdx++
			}
		}
	}

	// Fallback: if LLM output was ultra-short or abstract, synthesize a crisp 6-shot dramatic pilot episode
	// derived directly from the user's brief so the produced MP4 is ALWAYS a complete dramatic short!
	usedFallback := false
	if len(sb.Shots) < 3 {
		sb.Shots = buildFallbackDramaShots(sb.Title, sb.Mood, brief)
		usedFallback = true
	}
	// Cap single-episode quick render to 12 shots so rendering stays fast (<20s) and punchy (~45-65s short drama)
	if len(sb.Shots) > 12 {
		sb.Shots = sb.Shots[:12]
	}
	return sb, usedFallback
}

type scriptDialogue struct {
	speaker string
	line    string
}

func extractScriptDialogues(scriptText string) []scriptDialogue {
	var out []scriptDialogue
	for _, raw := range strings.Split(scriptText, "\n") {
		line := strings.TrimSpace(strings.TrimLeft(raw, "*-•> "))
		line = strings.ReplaceAll(line, "**", "")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := reDialogue.FindStringSubmatch(line); len(m) == 3 {
			sp := strings.TrimSpace(m[1])
			txt := strings.TrimSpace(m[2])
			// Skip metadata field labels
			skipLabels := []string{"景别", "运镜", "时长", "画面", "情绪", "转场", "镜头", "场次", "时间", "地点", "人物", "提示词", "工作流", "状态", "节点", "产物", "命令"}
			isMeta := false
			for _, sk := range skipLabels {
				if strings.Contains(sp, sk) {
					isMeta = true
					break
				}
			}
			if !isMeta && len([]rune(txt)) >= 4 {
				out = append(out, scriptDialogue{speaker: sp, line: txt})
			}
		}
	}
	return out
}

func buildFallbackDramaShots(title, mood, brief string) []ShotSpec {
	topic := strings.TrimSpace(brief)
	if topic == "" || strings.Contains(topic, "创意题材 → 世界观") {
		topic = "雨夜逆袭悬疑短剧"
	}
	if r := []rune(topic); len(r) > 36 {
		topic = string(r[:36])
	}
	return []ShotSpec{
		{
			ID: "shot_01", Index: 1, Title: "黄金 3 秒开场钩子", Framing: "特写", CameraMove: "zoom_in",
			DurationSec: 4.2, Mood: mood, Speaker: "旁白", VoiceGender: "narrator",
			VisualPrompt: fmt.Sprintf("9:16 vertical cinematic opening close-up, neon rain reflections on glass, dramatic rim light, %s", topic),
			Dialogue:     "三分钟前，所有人都以为他已经输光了最后一张底牌。", Transition: "fade",
		},
		{
			ID: "shot_02", Index: 2, Title: "风暴前夜的对峙", Framing: "中景", CameraMove: "pan_right",
			DurationSec: 4.5, Mood: mood, Speaker: "林渊", VoiceGender: "male",
			VisualPrompt: "9:16 moody luxury penthouse boardroom at night, city skyline glowing outside rain-streaked windows, tense confrontation",
			Dialogue:     "这份股权转让协议，你确定不再看一眼最后一页的签名？", Transition: "cut",
		},
		{
			ID: "shot_03", Index: 3, Title: "身份揭晓的瞬间", Framing: "近景", CameraMove: "zoom_in",
			DurationSec: 4.2, Mood: mood, Speaker: "苏晚", VoiceGender: "female",
			VisualPrompt: "9:16 dramatic close-up of sharp confident heroine holding confidential dossier under cool spotlight, shallow depth of field",
			Dialogue:     "不可能……三年前那场并购案背后的匿名收购人，竟然就是你！", Transition: "flash",
		},
		{
			ID: "shot_04", Index: 4, Title: "关键证据投影", Framing: "特写", CameraMove: "zoom_out",
			DurationSec: 4.5, Mood: mood, Speaker: "旁白", VoiceGender: "narrator",
			VisualPrompt: "9:16 glowing holographic ledger and encrypted audit timestamps illuminating a dark conference table, cinematic suspense",
			Dialogue:     "一条尘封三年的加密转账记录，瞬间彻底改写了整场赌局的走向。", Transition: "fade",
		},
		{
			ID: "shot_05", Index: 5, Title: "全面反击宣言", Framing: "仰拍", CameraMove: "tilt_up",
			DurationSec: 4.5, Mood: mood, Speaker: "林渊", VoiceGender: "male",
			VisualPrompt: "9:16 heroic low-angle portrait in crisp tailored dark coat against golden sunrise breaking through storm clouds",
			Dialogue:     "游戏现在才真正开始，欠我们的，今晚加倍奉还。", Transition: "fade",
		},
		{
			ID: "shot_06", Index: 6, Title: "片尾卡点悬念", Framing: "远景", CameraMove: "zoom_in",
			DurationSec: 4.0, Mood: mood, Speaker: "旁白", VoiceGender: "narrator",
			VisualPrompt: "9:16 mysterious silhouette stepping out of elevator into bright hallway, glowing phone screen incoming call, cliffhanger",
			Dialogue:     "就在此时，一通来自境外未知号码的来电，突然响了起来……", Transition: "fade",
		},
	}
}

func normalizeStoryboard(sb *DramaStoryboard, brief, bibleText, scriptText string) {
	if strings.TrimSpace(sb.Title) == "" {
		sb.Title = extractDramaTitle(bibleText, scriptText, "", brief)
	}
	if sb.Episode == "" {
		sb.Episode = "第 1 集"
	}
	if sb.Aspect == "" {
		sb.Aspect = "9:16"
	}
	if sb.Width <= 0 {
		sb.Width = 720
	}
	if sb.Height <= 0 {
		sb.Height = 1280
	}
	if sb.FPS <= 0 {
		sb.FPS = 24
	}
	if sb.Mood == "" {
		sb.Mood = detectMood(sb.Title + " " + brief + " " + bibleText)
	}
	if sb.Genre == "" {
		sb.Genre = moodToGenreLabel(sb.Mood)
	}
	if sb.OutroLine == "" {
		sb.OutroLine = "未完待续 · 锁定下一集高能反转"
	}
	for i := range sb.Shots {
		sh := &sb.Shots[i]
		sh.Index = i + 1
		if sh.ID == "" {
			sh.ID = fmt.Sprintf("shot_%02d", i+1)
		}
		if sh.Title == "" {
			sh.Title = fmt.Sprintf("第 %02d 镜", i+1)
		}
		if sh.Framing == "" {
			sh.Framing = defaultFraming(i + 1)
		}
		sh.CameraMove = normalizeCameraMove(sh.CameraMove, i+1)
		if sh.DurationSec <= 0.5 || sh.DurationSec > 120 {
			sh.DurationSec = 6.0
		}
		sh.ContinuityMode = normalizeContinuityMode(sh.ContinuityMode)
		if sh.Mood == "" {
			sh.Mood = sb.Mood
		}
		if sh.Speaker == "" {
			sh.Speaker = "旁白"
		}
		if sh.VoiceGender == "" {
			sh.VoiceGender = inferVoiceGender(sh.Speaker)
		}
		if strings.TrimSpace(sh.Dialogue) == "" {
			sh.Dialogue = firstNonEmptyStr(sh.Subtitle, sh.Title)
		}
		if strings.TrimSpace(sh.Subtitle) == "" {
			sh.Subtitle = sh.Dialogue
		}
		if strings.TrimSpace(sh.VisualPrompt) == "" {
			sh.VisualPrompt = fmt.Sprintf("9:16 cinematic vertical drama frame, %s, %s, %s", sh.Framing, sh.Title, sh.Dialogue)
		}
		if sh.Transition == "" {
			if sh.ContinuityMode == "chain_tail" {
				sh.Transition = "cut"
			} else {
				sh.Transition = "fade"
			}
		}
	}
	assignSceneGroupsAndContinuity(sb)
	if sb.HookLine == "" && len(sb.Shots) > 0 {
		sb.HookLine = sb.Shots[0].Dialogue
	}
}

var (
	reMinSecCN   = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(?:分|分钟|min|m)\s*(?:(\d+(?:\.\d+)?)\s*(?:秒|sec|s)?)?`)
	reColonClock = regexp.MustCompile(`^(\d+)\s*[:：]\s*(\d+(?:\.\d+)?)$`)
	reNumFloat   = regexp.MustCompile(`\d+(?:\.\d+)?`)
)

// ParseDurationSeconds parses human-friendly episode duration specs like "2m", "2.5m", "3m",
// "2分30秒", "2:30", "150s", or "180" into seconds (bounded within 15..600s).
func ParseDurationSeconds(raw string, defSec float64) float64 {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return defSec
	}
	if m := reColonClock.FindStringSubmatch(s); len(m) == 3 {
		mins, _ := strconv.ParseFloat(m[1], 64)
		secs, _ := strconv.ParseFloat(m[2], 64)
		total := mins*60 + secs
		return clampDuration(total, 15, 600, defSec)
	}
	if m := reMinSecCN.FindStringSubmatch(s); len(m) >= 2 {
		mins, _ := strconv.ParseFloat(m[1], 64)
		secs := 0.0
		if len(m) >= 3 && m[2] != "" {
			secs, _ = strconv.ParseFloat(m[2], 64)
		}
		total := mins*60 + secs
		return clampDuration(total, 15, 600, defSec)
	}
	if numStr := reNumFloat.FindString(s); numStr != "" {
		val, err := strconv.ParseFloat(numStr, 64)
		if err == nil && val > 0 {
			// Bare numbers <= 10 like "2" or "3" with no unit might be ambiguous; treat explicit <=10 only if "m"/"分" matched above.
			return clampDuration(val, 15, 600, defSec)
		}
	}
	return defSec
}

// ParseClipDurationRange parses a per-clip duration window such as "5-10s", "4~8", or "8s"
// and strictly clamps it to [1.0, 15.0] seconds to match AI video model clip limits.
func ParseClipDurationRange(raw string, defMin, defMax float64) (minSec, maxSec float64) {
	if defMin < 1 {
		defMin = 5
	}
	if defMax < defMin || defMax > 15 {
		defMax = 10
	}
	nums := reNumFloat.FindAllString(strings.TrimSpace(raw), 2)
	if len(nums) == 0 {
		return defMin, defMax
	}
	a, _ := strconv.ParseFloat(nums[0], 64)
	b := a
	if len(nums) >= 2 {
		b, _ = strconv.ParseFloat(nums[1], 64)
	} else {
		// Single value like "8s" -> +/-2s flexible window clamped to 1..15s
		a = math.Max(1.0, b-2.0)
		b = math.Min(15.0, b+2.0)
	}
	if a > b {
		a, b = b, a
	}
	a = math.Max(1.0, math.Min(15.0, a))
	b = math.Max(a, math.Min(15.0, b))
	return math.Round(a*10) / 10, math.Round(b*10) / 10
}

func clampDuration(v, lo, hi, def float64) float64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return def
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return math.Round(v*10) / 10
}

func normalizeContinuityMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "chain_tail", "tail_chain", "tail", "continuous", "continue", "连贯", "尾帧接续":
		return "chain_tail"
	case "cut_same_scene", "same_scene", "shot_reverse", "同场切镜":
		return "cut_same_scene"
	case "scene_switch", "new_scene", "switch", "切场":
		return "scene_switch"
	default:
		return ""
	}
}

func assignSceneGroupsAndContinuity(sb *DramaStoryboard) {
	if sb == nil || len(sb.Shots) == 0 {
		return
	}
	groupNum := 0
	prevSceneKey := ""
	prevGroup := ""
	for i := range sb.Shots {
		sh := &sb.Shots[i]
		sceneKey := strings.ToLower(strings.TrimSpace(firstNonEmptyStr(sh.SceneID, sh.Scene)))
		explicitGroup := strings.TrimSpace(sh.SceneGroup)
		if explicitGroup != "" {
			if i == 0 || explicitGroup != prevGroup {
				if sh.ContinuityMode == "" {
					sh.ContinuityMode = "scene_switch"
				}
			} else if sh.ContinuityMode == "" {
				sh.ContinuityMode = "chain_tail"
			}
			prevGroup = explicitGroup
			prevSceneKey = sceneKey
			continue
		}

		sameAsPrev := false
		if i > 0 {
			if sceneKey != "" && sceneKey == prevSceneKey && sh.ContinuityMode != "scene_switch" {
				sameAsPrev = true
			} else if sceneKey == "" && prevSceneKey == "" && sh.ContinuityMode == "chain_tail" {
				sameAsPrev = true
			} else if sceneKey == "" && prevSceneKey == "" && i%2 == 1 && sh.ContinuityMode != "scene_switch" {
				// Group pairs of unlabeled fallback shots into continuous 2-shot beats
				sameAsPrev = true
			}
		}

		if !sameAsPrev || prevGroup == "" {
			groupNum++
			sh.SceneGroup = fmt.Sprintf("sg_%02d", groupNum)
			if sh.ContinuityMode == "" {
				sh.ContinuityMode = "scene_switch"
			}
		} else {
			sh.SceneGroup = prevGroup
			if sh.ContinuityMode == "" {
				sh.ContinuityMode = "chain_tail"
			}
		}
		if sh.ContinuityMode == "chain_tail" && (sh.Transition == "" || sh.Transition == "fade") {
			sh.Transition = "cut"
		}
		prevGroup = sh.SceneGroup
		prevSceneKey = sceneKey
	}
}

// ReconcileStoryboardDurations enforces single-clip duration constraints (1..15s) by splitting
// oversized shots into sequential chain_tail sub-clips, and reconciles total planned duration
// to match targetSec (e.g. 120s / 150s / 180s) for seamless multi-segment long-video assembly.
func ReconcileStoryboardDurations(sb *DramaStoryboard, targetSec, clipMin, clipMax float64, strategy string) {
	if sb == nil || len(sb.Shots) == 0 {
		return
	}
	if clipMin < 1.0 {
		clipMin = 5.0
	}
	if clipMax <= 0 || clipMax > 15.0 {
		clipMax = 10.0
	}
	if clipMin > clipMax {
		clipMin = math.Max(1.0, clipMax-2.0)
	}
	if strategy == "" {
		strategy = "tail_chain"
	}
	sb.ClipMinSec = clipMin
	sb.ClipMaxSec = clipMax
	sb.ContinuityStrategy = strategy
	if targetSec > 0 {
		sb.TargetDurationSec = targetSec
	}

	assignSceneGroupsAndContinuity(sb)

	// 1. Split any shot exceeding clipMax (e.g., >10s or >15s) into sequential chain_tail clips
	idealChunk := math.Round(((clipMin+clipMax)/2.0)*10) / 10
	if idealChunk < clipMin {
		idealChunk = clipMin
	}
	expanded := make([]ShotSpec, 0, len(sb.Shots)+8)
	for _, sh := range sb.Shots {
		if sh.DurationSec <= 0.5 {
			sh.DurationSec = idealChunk
		}
		if sh.DurationSec <= clipMax+0.05 {
			if sh.DurationSec > clipMax {
				sh.DurationSec = clipMax
			}
			expanded = append(expanded, sh)
			continue
		}
		parts := int(math.Ceil(sh.DurationSec / clipMax))
		if parts < 2 {
			parts = 2
		}
		if parts > 8 {
			parts = 8
		}
		perDur := math.Round((sh.DurationSec/float64(parts))*10) / 10
		if perDur < clipMin {
			perDur = clipMin
		}
		if perDur > clipMax {
			perDur = clipMax
		}
		lines := splitDialogueEvenly(sh.Dialogue, parts)
		for p := 0; p < parts; p++ {
			sub := sh
			sub.ID = fmt.Sprintf("%s_p%d", sh.ID, p+1)
			sub.DurationSec = perDur
			if parts > 1 {
				sub.Title = fmt.Sprintf("%s (%d/%d)", sh.Title, p+1, parts)
			}
			if p < len(lines) && strings.TrimSpace(lines[p]) != "" {
				sub.Dialogue = lines[p]
				sub.Subtitle = lines[p]
			} else if p > 0 {
				sub.Dialogue = ""
				sub.Subtitle = ""
			}
			if p > 0 {
				sub.ContinuityMode = "chain_tail"
				sub.Transition = "cut"
				if sub.EndFramePrompt != "" && p == parts-1 {
					sub.VisualPrompt = strings.TrimSpace(sub.VisualPrompt + "; " + sub.EndFramePrompt)
				} else {
					sub.VisualPrompt = strings.TrimSpace(sub.VisualPrompt + fmt.Sprintf(", seamless continuation beat %d/%d from previous frame, identical character face, costume and lighting", p+1, parts))
				}
			}
			expanded = append(expanded, sub)
		}
	}
	sb.Shots = expanded

	// 2. Reconcile total planned duration against targetSec (when specified)
	if targetSec > 0 {
		sumDur := func() float64 {
			t := 0.0
			for _, s := range sb.Shots {
				t += s.DurationSec
			}
			return t
		}

		cur := sumDur()
		// 2a. If under budget, first stretch existing shots smoothly within clipMax
		if cur < targetSec*0.92 && cur > 0 {
			ratio := targetSec / cur
			for i := range sb.Shots {
				nd := math.Round(sb.Shots[i].DurationSec*ratio*10) / 10
				if nd > clipMax {
					nd = clipMax
				}
				if nd < clipMin {
					nd = clipMin
				}
				sb.Shots[i].DurationSec = nd
			}
			cur = sumDur()
		}

		// 2b. If still under 90% of targetSec (e.g. 6-8 shots for a 2m/3m episode), insert continuous
		// chain_tail action/reaction/detail beats evenly across existing shots so total duration matches!
		const maxShots = 60
		if cur < targetSec*0.90 && len(sb.Shots) > 0 && len(sb.Shots) < maxShots {
			deficit := targetSec - cur
			addCount := int(math.Ceil(deficit / idealChunk))
			if len(sb.Shots)+addCount > maxShots {
				addCount = maxShots - len(sb.Shots)
			}
			if addCount > 0 {
				orig := sb.Shots
				perShotAdd := make([]int, len(orig))
				for k := 0; k < addCount; k++ {
					// Distribute evenly across interior/dramatic shots
					slot := (k * len(orig)) / addCount
					perShotAdd[slot]++
				}
				beatFramings := []string{"特写", "反打近景", "动作跟随", "环境情绪空镜"}
				beatMoves := []string{"zoom_in", "pan_right", "pan_left", "zoom_out"}
				rebuilt := make([]ShotSpec, 0, len(orig)+addCount)
				for idx, base := range orig {
					rebuilt = append(rebuilt, base)
					for b := 0; b < perShotAdd[idx]; b++ {
						rem := targetSec - cur
						if rem < clipMin*0.6 {
							break
						}
						segDur := idealChunk
						if rem < segDur {
							segDur = math.Max(clipMin, math.Min(clipMax, math.Round(rem*10)/10))
						}
						ext := base
						ext.ID = fmt.Sprintf("%s_cont%d", base.ID, b+1)
						ext.Title = fmt.Sprintf("%s · 连贯延展 %d", base.Title, b+1)
						ext.ContinuityMode = "chain_tail"
						ext.Transition = "cut"
						ext.DurationSec = segDur
						ext.Framing = beatFramings[(idx+b)%len(beatFramings)]
						ext.CameraMove = beatMoves[(idx+b)%len(beatMoves)]
						ext.Dialogue = ""
						ext.Subtitle = ""
						ext.VisualPrompt = strings.TrimSpace(fmt.Sprintf(
							"%s, continuous reaction & motion beat (%s) seamlessly continuing from the exact previous frame, preserve identical character face, hair, costume and lighting",
							base.VisualPrompt, ext.Framing))
						rebuilt = append(rebuilt, ext)
						cur += segDur
					}
				}
				sb.Shots = rebuilt
			}
		}

		// 2c. If significantly over targetSec (>112%), trim durations proportionally within [clipMin, clipMax]
		cur = sumDur()
		if cur > targetSec*1.12 && cur > 0 {
			ratio := targetSec / cur
			for i := range sb.Shots {
				nd := math.Round(sb.Shots[i].DurationSec*ratio*10) / 10
				if nd < clipMin {
					nd = clipMin
				}
				if nd > clipMax {
					nd = clipMax
				}
				sb.Shots[i].DurationSec = nd
			}
		}
	}

	// 3. Re-index timeline sequentially
	cursor := 0.0
	for i := range sb.Shots {
		sb.Shots[i].Index = i + 1
		if sb.Shots[i].DurationSec < 1.0 {
			sb.Shots[i].DurationSec = math.Max(1.0, clipMin)
		}
		if sb.Shots[i].DurationSec > 15.0 {
			sb.Shots[i].DurationSec = 15.0
		}
		sb.Shots[i].StartTimeSec = math.Round(cursor*100) / 100
		cursor += sb.Shots[i].DurationSec
		sb.Shots[i].EndTimeSec = math.Round(cursor*100) / 100
	}
	sb.PlannedDurationSec = math.Round(cursor*10) / 10
}

func splitDialogueEvenly(text string, parts int) []string {
	text = strings.TrimSpace(text)
	if text == "" || parts <= 1 {
		return []string{text}
	}
	// Split along Chinese/English sentence punctuation first
	var clauses []string
	var cur strings.Builder
	for _, r := range text {
		cur.WriteRune(r)
		if r == '。' || r == '！' || r == '？' || r == '，' || r == '；' || r == '.' || r == '!' || r == '?' || r == ',' {
			if s := strings.TrimSpace(cur.String()); s != "" {
				clauses = append(clauses, s)
			}
			cur.Reset()
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		clauses = append(clauses, s)
	}
	if len(clauses) >= parts {
		out := make([]string, parts)
		for i, cl := range clauses {
			bucket := (i * parts) / len(clauses)
			out[bucket] += cl
		}
		return out
	}
	// Otherwise split by runes cleanly
	runes := []rune(text)
	if len(runes) < parts*2 {
		out := make([]string, parts)
		out[0] = text
		return out
	}
	out := make([]string, parts)
	for i := 0; i < parts; i++ {
		start := (i * len(runes)) / parts
		end := ((i + 1) * len(runes)) / parts
		out[i] = strings.TrimSpace(string(runes[start:end]))
	}
	return out
}

func extractDramaTitle(bibleText, scriptText, storyboardText, brief string) string {
	for _, src := range []string{bibleText, scriptText, storyboardText} {
		for _, line := range strings.Split(src, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "#") {
				t := strings.TrimSpace(strings.TrimLeft(line, "# "))
				t = strings.TrimPrefix(t, "剧名：")
				t = strings.TrimPrefix(t, "片名：")
				t = strings.Trim(t, "《》\"' ")
				if t != "" && !strings.Contains(t, "工作流") && !strings.Contains(t, "故事大纲与角色人设") && !strings.Contains(t, "分集剧本") {
					if r := []rune(t); len(r) > 22 {
						t = string(r[:22])
					}
					return t
				}
			}
			if strings.Contains(line, "《") && strings.Contains(line, "》") {
				s := strings.Index(line, "《")
				e := strings.Index(line[s:], "》")
				if s >= 0 && e > len("《") {
					cand := strings.TrimSpace(line[s+len("《") : s+e])
					if len([]rune(cand)) >= 2 && len([]rune(cand)) <= 20 {
						return cand
					}
				}
			}
		}
	}
	b := strings.TrimSpace(brief)
	if b != "" && !strings.Contains(b, "创意题材 → 世界观") && len([]rune(b)) <= 24 {
		return b
	}
	return "暗夜反转 · AI 短剧"
}

func detectMood(txt string) string {
	l := strings.ToLower(txt)
	switch {
	case strings.Contains(l, "甜宠") || strings.Contains(l, "恋爱") || strings.Contains(l, "romance") || strings.Contains(l, "暖"):
		return "romance"
	case strings.Contains(l, "古风") || strings.Contains(l, "仙侠") || strings.Contains(l, "宫廷") || strings.Contains(l, "ancient"):
		return "ancient"
	case strings.Contains(l, "赛博") || strings.Contains(l, "科幻") || strings.Contains(l, "cyber") || strings.Contains(l, "ai"):
		return "cyber"
	case strings.Contains(l, "动作") || strings.Contains(l, "复仇") || strings.Contains(l, "逆袭") || strings.Contains(l, "action"):
		return "action"
	default:
		return "suspense"
	}
}

func moodToGenreLabel(mood string) string {
	switch mood {
	case "romance":
		return "都市甜宠"
	case "ancient":
		return "古风权谋"
	case "cyber":
		return "赛博科幻"
	case "action":
		return "高能逆袭"
	default:
		return "悬疑反转"
	}
}

func inferVoiceGender(speaker string) string {
	s := strings.ToLower(strings.TrimSpace(speaker))
	if s == "" || strings.Contains(s, "旁白") || strings.Contains(s, "narrator") {
		return "narrator"
	}
	for _, kw := range []string{"女", "晚", "雪", "琳", "瑶", "晴", "薇", "姐", "母", "queen", "heroine", "female", "苏", "林清"} {
		if strings.Contains(s, kw) {
			return "female"
		}
	}
	return "male"
}

func normalizeCameraMove(raw string, idx int) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(l, "zoom_in") || strings.Contains(l, "推") || strings.Contains(l, "特写"):
		return "zoom_in"
	case strings.Contains(l, "zoom_out") || strings.Contains(l, "拉"):
		return "zoom_out"
	case strings.Contains(l, "pan_left") || strings.Contains(l, "左"):
		return "pan_left"
	case strings.Contains(l, "pan_right") || strings.Contains(l, "右") || strings.Contains(l, "摇"):
		return "pan_right"
	case strings.Contains(l, "tilt") || strings.Contains(l, "仰") || strings.Contains(l, "升"):
		return "tilt_up"
	default:
		moves := []string{"zoom_in", "pan_right", "zoom_out", "pan_left", "tilt_up"}
		return moves[(idx-1)%len(moves)]
	}
}

func defaultFraming(idx int) string {
	list := []string{"特写", "中景", "近景", "全景", "仰拍", "特写"}
	return list[(idx-1)%len(list)]
}

func trimFieldLabel(s string) string {
	for _, sep := range []string{"：", ":"} {
		if i := strings.Index(s, sep); i >= 0 && i < 24 {
			return strings.TrimSpace(s[i+len(sep):])
		}
	}
	return strings.TrimSpace(s)
}

func firstSlice(m map[string]any, keys ...string) []any {
	for _, k := range keys {
		if v, ok := m[k].([]any); ok && len(v) > 0 {
			return v
		}
	}
	return nil
}

func anyStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return strings.TrimSpace(t)
				}
			case float64:
				return strconv.FormatFloat(t, 'f', -1, 64)
			}
		}
	}
	return ""
}

func anyFloat(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case float64:
				return t
			case string:
				clean := strings.TrimRight(strings.TrimSpace(t), "sS秒")
				if f, err := strconv.ParseFloat(clean, 64); err == nil {
					return f
				}
			}
		}
	}
	return 0
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func anyStrSlice(m map[string]any, keys ...string) []string {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || raw == nil {
			continue
		}
		switch arr := raw.(type) {
		case []any:
			var out []string
			for _, it := range arr {
				if s := strings.TrimSpace(fmt.Sprint(it)); s != "" {
					out = append(out, s)
				}
			}
			if len(out) > 0 {
				return out
			}
		case []string:
			if len(arr) > 0 {
				return append([]string(nil), arr...)
			}
		case string:
			if strings.TrimSpace(arr) != "" {
				var out []string
				for _, part := range strings.Split(arr, ",") {
					if p := strings.TrimSpace(part); p != "" {
						out = append(out, p)
					}
				}
				return out
			}
		}
	}
	return nil
}
