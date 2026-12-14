package media

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ShotSpec describes one camera shot in a 9:16 vertical AI short drama episode.
type ShotSpec struct {
	ID           string  `json:"id"`
	Index        int     `json:"index"`
	Title        string  `json:"title"`
	Scene        string  `json:"scene,omitempty"`
	Framing      string  `json:"framing,omitempty"`      // 特写 / 中景 / 全景 / 仰拍
	CameraMove   string  `json:"camera_move,omitempty"`  // zoom_in | zoom_out | pan_left | pan_right | tilt_up | static
	DurationSec  float64 `json:"duration_sec"`           // target duration in seconds (expanded automatically to fit TTS audio)
	VisualPrompt string  `json:"visual_prompt"`          // bilingual visual prompt for AI image/video generation
	Mood         string  `json:"mood,omitempty"`         // suspense | romance | action | warm | ancient | cyber
	Speaker      string  `json:"speaker,omitempty"`      // character name or "旁白"
	VoiceGender  string  `json:"voice_gender,omitempty"` // female | male | narrator
	Dialogue     string  `json:"dialogue,omitempty"`     // spoken line + burned-in subtitle
	Subtitle     string  `json:"subtitle,omitempty"`     // optional override subtitle text
	Transition   string  `json:"transition,omitempty"`   // cut | fade | flash
	KeyframePath string  `json:"keyframe_path,omitempty"`
	AudioPath    string  `json:"audio_path,omitempty"`
	AudioDurSec  float64 `json:"audio_dur_sec,omitempty"`
	StartTimeSec float64 `json:"start_time_sec,omitempty"`
	EndTimeSec   float64 `json:"end_time_sec,omitempty"`
}

// DramaStoryboard is the canonical structured production manifest consumed by Omni's media pipeline.
type DramaStoryboard struct {
	Title       string     `json:"title"`
	Episode     string     `json:"episode"`
	Genre       string     `json:"genre"`
	Mood        string     `json:"mood"`
	Aspect      string     `json:"aspect"` // "9:16"
	Width       int        `json:"width"`
	Height      int        `json:"height"`
	FPS         int        `json:"fps"`
	HookLine    string     `json:"hook_line,omitempty"`
	OutroLine   string     `json:"outro_line,omitempty"`
	Shots       []ShotSpec `json:"shots"`
	MasterAudio string     `json:"master_audio,omitempty"`
	SubtitleSRT string     `json:"subtitle_srt,omitempty"`
	OutputMP4   string     `json:"output_mp4,omitempty"`
	CoverPNG    string     `json:"cover_png,omitempty"`
}

var (
	reJSONFence = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\}|\\[.*?\\])\\s*```")
	reShotLine  = regexp.MustCompile(`(?i)(?:镜头|分镜|Shot|Scene)\s*[#＃第]?\s*(\d+)[:：\.\s\-—]*(.*)`)
	reDialogue  = regexp.MustCompile(`^([^：:\n]{1,12})[：:]\s*[「“"']?(.+?)[」”"']?$`)
)

// LoadOrParseStoryboard loads drama/ep01_storyboard.json if valid on disk, otherwise extracts
// structured shots from Agent markdown/JSON outputs (storyboardText, scriptText, bibleText)
// and guarantees a rich, playable multi-shot 9:16 storyboard.
func LoadOrParseStoryboard(workDir, brief, bibleText, scriptText, storyboardText string) *DramaStoryboard {
	// 1. Try existing disk storyboard JSON first (if n4 agent wrote a real file)
	if workDir != "" {
		diskPath := filepath.Join(workDir, "drama", "ep01_storyboard.json")
		if raw, err := os.ReadFile(diskPath); err == nil {
			if sb := tryParseStoryboardJSON(string(raw)); sb != nil && len(sb.Shots) >= 2 {
				normalizeStoryboard(sb, brief, bibleText, scriptText)
				return sb
			}
		}
	}

	// 2. Try parsing JSON block directly from Agent outputs (n4 -> n3)
	for _, txt := range []string{storyboardText, scriptText} {
		if sb := tryParseStoryboardJSON(txt); sb != nil && len(sb.Shots) >= 2 {
			normalizeStoryboard(sb, brief, bibleText, scriptText)
			return sb
		}
	}

	// 3. Parse structured Markdown shots / scenes / dialogues from n4 + n3 + n2
	sb := parseMarkdownStoryboard(brief, bibleText, scriptText, storyboardText)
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
	if dur <= 0 || dur > 15 {
		dur = 4.0
	}
	prompt := anyStr(m, "visual_prompt", "prompt", "image_prompt", "visual", "description", "scene_desc", "画面")
	dialogue := anyStr(m, "dialogue", "voiceover", "line", "lines", "text", "narration", "台词", "对白", "旁白")
	title := anyStr(m, "title", "scene", "shot_title", "name", "场次")
	if title == "" {
		title = fmt.Sprintf("镜头 %02d", idx)
	}
	return ShotSpec{
		ID:           firstNonEmptyStr(anyStr(m, "id", "shot_id"), fmt.Sprintf("shot_%02d", idx)),
		Index:        idx,
		Title:        title,
		Scene:        anyStr(m, "scene", "location", "setting"),
		Framing:      firstNonEmptyStr(anyStr(m, "framing", "shot_size", "景别"), defaultFraming(idx)),
		CameraMove:   normalizeCameraMove(anyStr(m, "camera_move", "camera", "motion", "运镜"), idx),
		DurationSec:  dur,
		VisualPrompt: prompt,
		Mood:         anyStr(m, "mood", "emotion", "atmosphere", "情绪"),
		Speaker:      anyStr(m, "speaker", "character", "role", "角色"),
		VoiceGender:  anyStr(m, "voice_gender", "gender"),
		Dialogue:     dialogue,
		Subtitle:     anyStr(m, "subtitle", "caption"),
		Transition:   firstNonEmptyStr(anyStr(m, "transition", "转场"), "fade"),
	}
}

func parseMarkdownStoryboard(brief, bibleText, scriptText, storyboardText string) *DramaStoryboard {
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
	if len(sb.Shots) < 3 {
		sb.Shots = buildFallbackDramaShots(sb.Title, sb.Mood, brief)
	}
	// Cap single-episode quick render to 12 shots so rendering stays fast (<20s) and punchy (~45-65s short drama)
	if len(sb.Shots) > 12 {
		sb.Shots = sb.Shots[:12]
	}
	return sb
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
		if sh.DurationSec <= 0.5 || sh.DurationSec > 15 {
			sh.DurationSec = 4.0
		}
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
			sh.Transition = "fade"
		}
	}
	if sb.HookLine == "" && len(sb.Shots) > 0 {
		sb.HookLine = sb.Shots[0].Dialogue
	}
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
