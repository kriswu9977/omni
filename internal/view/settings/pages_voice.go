package settingsview

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/voice"
)

func renderVoicePage(c *ui.Context, p theme.Palette, s *state.AppState) {
	ctrl := s.EnsureVoice()
	cfg := ctrl.Config()

	setPage(c, p, i18n.L("语音输入与对话", "Voice Input & Conversation"),
		i18n.L("默认采用零配置 macOS 原生语音引擎（AVAudioEngine + SFSpeechRecognizer + 系统语音播报），支持边说边输入与免提连续语音对话；也支持按需切换至云端 OpenAI 兼容 Whisper + TTS。",
			"Uses macOS native speech recognition and TTS out of the box (zero API keys needed) for dictation and hands-free voice conversation, with optional Cloud OpenAI-compatible Whisper + TTS."))

	// ── Card 1: Engine & Interaction ─────────────────────────────────────────
	setCard(c, p, i18n.L("语音引擎与交互", "Speech Engine & Interaction"), "", nil, func() {
		setRow(c, p, s, "voice.engine",
			i18n.L("语音引擎", "Speech engine"),
			i18n.L("macOS 原生引擎免配置即开即用；云端模式支持任意 OpenAI 兼容 Whisper/TTS 服务", "macOS Native works immediately without API keys; Cloud uses any OpenAI-compatible Whisper/TTS endpoint"),
			false, false, func() {
				next := widgets.Select(c, p, cfg.Engine, 210, []widgets.SelectOption{
					{Value: voice.EngineNative, Label: i18n.L("macOS 原生（免配置推荐）", "macOS Native (Recommended)")},
					{Value: voice.EngineCloud, Label: i18n.L("云端 Whisper + TTS API", "Cloud Whisper + TTS API")},
				}, i18n.L("语音引擎", "Speech engine"))
				if next != cfg.Engine {
					s.UpdateVoiceConfig(func(v *voice.Config) { v.Engine = next })
				}
			})

		setRow(c, p, s, "voice.locale",
			i18n.L("识别语言", "Recognition language"),
			i18n.L("用于听写与语音对话的语言偏好（自动模式跟随系统）", "Language used for speech recognition and default TTS voice"),
			false, false, func() {
				next := widgets.Select(c, p, cfg.Locale, 170, []widgets.SelectOption{
					{Value: "zh-CN", Label: "简体中文 (zh-CN)"},
					{Value: "en-US", Label: "English (en-US)"},
					{Value: "ja-JP", Label: "日本語 (ja-JP)"},
					{Value: "auto", Label: i18n.L("自动跟随系统", "Auto (System)")},
				}, i18n.L("识别语言", "Recognition language"))
				if next != cfg.Locale {
					s.UpdateVoiceConfig(func(v *voice.Config) { v.Locale = next })
				}
			})

		setRow(c, p, s, "voice.autoSpeak",
			i18n.L("语音对话自动播报 Agent 回复", "Auto-speak Agent replies in Voice Chat"),
			i18n.L("自动过滤代码块与 Markdown 符号后朗读，播报完成自动恢复聆听", "Strips Markdown & code blocks before speaking, then seamlessly resumes listening"),
			false, false, func() {
				next := widgets.ToggleSwitch(c, p, cfg.AutoSpeak, i18n.L("自动播报 Agent 回复", "Auto-speak Agent replies"))
				if next != cfg.AutoSpeak {
					s.UpdateVoiceConfig(func(v *voice.Config) { v.AutoSpeak = next })
				}
			})

		setRow(c, p, s, "",
			i18n.L("停顿自动发送时长 (VAD)", "Silence auto-send threshold"),
			i18n.L("语音对话模式下，停止说话超过此时长即自动发送给 Agent", "Pause duration in Voice Conversation mode before automatically submitting your utterance"),
			false, false, func() {
				cur := strconv.Itoa(cfg.SilenceMs)
				next := widgets.Select(c, p, cur, 150, []widgets.SelectOption{
					{Value: "1000", Label: "1.0 秒 (快速)"},
					{Value: "1500", Label: "1.5 秒 (推荐)"},
					{Value: "2000", Label: "2.0 秒 (从容)"},
					{Value: "3000", Label: "3.0 秒 (思考型)"},
				}, i18n.L("停顿自动发送时长", "Silence auto-send threshold"))
				if next != cur {
					if ms, err := strconv.Atoi(next); err == nil {
						s.UpdateVoiceConfig(func(v *voice.Config) { v.SilenceMs = ms })
					}
				}
			})

		setRow(c, p, s, "",
			i18n.L("原生播报语速", "Native TTS speech rate"),
			i18n.L("调节 macOS 系统朗读速度（词/分钟）", "Speech rate for macOS native TTS (words per minute)"),
			false, true, func() {
				cur := strconv.Itoa(cfg.SpeechRate)
				next := widgets.Select(c, p, cur, 150, []widgets.SelectOption{
					{Value: "160", Label: i18n.L("偏慢 (160)", "Slow (160)")},
					{Value: "195", Label: i18n.L("正常 (195 · 推荐)", "Normal (195)")},
					{Value: "235", Label: i18n.L("偏快 (235)", "Fast (235)")},
				}, i18n.L("原生播报语速", "Native TTS speech rate"))
				if next != cur {
					if r, err := strconv.Atoi(next); err == nil {
						s.UpdateVoiceConfig(func(v *voice.Config) { v.SpeechRate = r })
					}
				}
			})
	})

	// ── Card 2: macOS Privacy Permissions ────────────────────────────────────
	perms := s.VoicePerms
	setCard(c, p, i18n.L("macOS 系统权限", "macOS Permissions"), "", func() {
		lbl := i18n.L("检测权限", "Check Permissions")
		if s.VoiceProbing {
			lbl = i18n.L("检测中…", "Checking…")
		}
		if widgets.Btn(c, p, widgets.BtnDefault, 24, "refresh-cw", lbl, "").Clicked() && !s.VoiceProbing {
			s.ProbeVoicePermissionsAsync(true)
		}
	}, func() {
		setRow(c, p, s, "",
			i18n.L("麦克风 (Microphone)", "Microphone"),
			i18n.L("用于采集语音输入与实时音量波形", "Required for capturing microphone audio and live level bars"),
			false, false, func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					renderVoicePermTag(c, p, perms.Microphone)
					if widgets.Btn(c, p, widgets.BtnDefault, 24, "external-link", i18n.L("打开系统设置", "Open Settings"), "").Clicked() {
						s.OpenVoicePermissionSettings("microphone")
					}
				})
			})

		setRow(c, p, s, "",
			i18n.L("语音识别 (Speech Recognition)", "Speech Recognition"),
			i18n.L("用于 macOS 本地 SFSpeechRecognizer 实时流式识别", "Required for macOS native streaming speech recognition"),
			false, true, func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					renderVoicePermTag(c, p, perms.Speech)
					if widgets.Btn(c, p, widgets.BtnDefault, 24, "external-link", i18n.L("打开系统设置", "Open Settings"), "").Clicked() {
						s.OpenVoicePermissionSettings("speech")
					}
				})
			})
	})

	// ── Card 3: Cloud OpenAI-Compatible Whisper + TTS ────────────────────────
	setCard(c, p, i18n.L("云端 Whisper + TTS 配置（可选）", "Cloud Whisper + TTS (Optional)"), "", nil, func() {
		setRow(c, p, s, "",
			i18n.L("API Base URL", "API Base URL"),
			i18n.L("兼容 OpenAI /audio/transcriptions 与 /audio/speech 的接口地址", "OpenAI-compatible base URL supporting /audio/transcriptions and /audio/speech"),
			false, false, func() {
				val := cfg.CloudBaseURL
				inp := ui.TextInput(c, &val).Width(240).Height(28).Padding(0, 8).Radius(6).
					Background(p.BgInput).Border(1, p.Line2).FontSize(12).TextColor(p.Tx).
					Placeholder("https://api.openai.com/v1").Label("Cloud Voice Base URL")
				if inp.Changed() {
					next := strings.TrimSpace(val)
					s.UpdateVoiceConfig(func(v *voice.Config) { v.CloudBaseURL = next })
				}
			})

		setRow(c, p, s, "",
			i18n.L("转写模型 (STT)", "STT Model"),
			i18n.L("例如 whisper-1 / gpt-4o-mini-transcribe", "e.g. whisper-1 or gpt-4o-mini-transcribe"),
			false, false, func() {
				val := cfg.CloudSTTModel
				inp := ui.TextInput(c, &val).Width(180).Height(28).Padding(0, 8).Radius(6).
					Background(p.BgInput).Border(1, p.Line2).FontSize(12).TextColor(p.Tx).
					Placeholder("whisper-1").Label("Cloud STT Model")
				if inp.Changed() {
					next := strings.TrimSpace(val)
					s.UpdateVoiceConfig(func(v *voice.Config) { v.CloudSTTModel = next })
				}
			})

		setRow(c, p, s, "",
			i18n.L("播报模型与音色 (TTS)", "TTS Model & Voice"),
			i18n.L("用于云端语音对话朗读（失败时自动回退至 macOS 原生播报）", "Used for cloud TTS replies (falls back automatically to macOS native TTS on failure)"),
			false, false, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					mVal := cfg.CloudTTSModel
					inp := ui.TextInput(c, &mVal).Width(110).Height(28).Padding(0, 8).Radius(6).
						Background(p.BgInput).Border(1, p.Line2).FontSize(12).TextColor(p.Tx).
						Placeholder("tts-1").Label("Cloud TTS Model")
					if inp.Changed() {
						next := strings.TrimSpace(mVal)
						s.UpdateVoiceConfig(func(v *voice.Config) { v.CloudTTSModel = next })
					}
					nextV := widgets.Select(c, p, cfg.CloudTTSVoice, 100, []widgets.SelectOption{
						{Value: "alloy", Label: "alloy"},
						{Value: "nova", Label: "nova"},
						{Value: "shimmer", Label: "shimmer"},
						{Value: "echo", Label: "echo"},
						{Value: "onyx", Label: "onyx"},
						{Value: "fable", Label: "fable"},
					}, i18n.L("TTS 音色", "TTS Voice"))
					if nextV != cfg.CloudTTSVoice {
						s.UpdateVoiceConfig(func(v *voice.Config) { v.CloudTTSVoice = nextV })
					}
				})
			})

		hasKey := s.HasVoiceCloudAPIKey()
		keyDesc := i18n.L("加密保存于系统安全密钥库（留空时自动尝试环境变量 OPENAI_API_KEY）", "Stored encrypted in Vault (falls back to OPENAI_API_KEY env var when empty)")
		if hasKey {
			keyDesc = fmt.Sprintf("%s · %s", i18n.L("当前状态：已配置可用密钥", "Status: API key configured"), keyDesc)
		}
		setRow(c, p, s, "",
			i18n.L("云端 API Key", "Cloud API Key"),
			keyDesc,
			false, true, func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &s.VoiceCloudKeyInput).Width(180).Height(28).Padding(0, 8).Radius(6).
						Background(p.BgInput).Border(1, p.Line2).FontSize(12).TextColor(p.Tx).
						Placeholder("sk-…").Label("Cloud Voice API Key")
					if widgets.Btn(c, p, widgets.BtnAccent, 26, "", i18n.L("保存", "Save"), "").Clicked() {
						if strings.TrimSpace(s.VoiceCloudKeyInput) != "" {
							s.SaveVoiceCloudAPIKey(s.VoiceCloudKeyInput)
						}
					}
					if hasKey {
						if widgets.Btn(c, p, widgets.BtnDefault, 26, "", i18n.L("清除", "Clear"), "").Clicked() {
							s.SaveVoiceCloudAPIKey("")
						}
					}
				})
			})
	})
}

func renderVoicePermTag(c *ui.Context, p theme.Palette, status string) {
	switch status {
	case "authorized":
		widgets.Tag(c, p, i18n.L("已授权", "Granted"), p.Green, p.Green.Alpha(0.3), p.Green.Alpha(0.12))
	case "denied", "restricted":
		widgets.Tag(c, p, i18n.L("未授权", "Denied"), p.Red, p.Red.Alpha(0.3), p.Red.Alpha(0.12))
	default:
		widgets.Tag(c, p, i18n.L("未检测 / 待请求", "Not Checked"), p.Tx3, p.Line2, p.BgHover)
	}
}
