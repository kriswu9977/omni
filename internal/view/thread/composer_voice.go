package thread

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/voice"
)

// renderVoiceBanner displays the live Dictation / Voice Conversation status strip inside the Composer card.
func renderVoiceBanner(c *ui.Context, p theme.Palette, s *state.AppState) {
	if s.Voice == nil {
		return
	}
	st := s.Voice.Status()
	active := st.Mode != voice.ModeIdle || st.Phase != voice.PhaseIdle
	hasPermErr := st.PermissionNeeded != ""
	if !active && !hasPermErr {
		return
	}

	accent := p.Green
	bg := p.Green.Alpha(0.10)
	border := p.Green.Alpha(0.32)
	iconName := "audio-lines"
	title := ""

	if hasPermErr && !active {
		accent = p.Yellow
		bg = p.Yellow.Alpha(0.12)
		border = p.Yellow.Alpha(0.35)
		iconName = "mic-off"
		if st.PermissionNeeded == "speech" {
			title = i18n.L("需要「语音识别」权限", "Speech Recognition permission required")
		} else {
			title = i18n.L("需要「麦克风」权限", "Microphone permission required")
		}
	} else if st.Mode == voice.ModeDictation {
		accent = p.Red
		bg = p.Red.Alpha(0.10)
		border = p.Red.Alpha(0.32)
		iconName = "mic"
		switch st.Phase {
		case voice.PhaseTranscribing:
			title = i18n.L("语音输入 · 正在转写…", "Dictation · Transcribing…")
		default:
			title = i18n.L("语音输入中 · 请说话", "Dictation · Listening…")
		}
	} else {
		// ModeConversation
		switch st.Phase {
		case voice.PhaseListening:
			title = i18n.L("语音对话 · 正在聆听（停顿自动发送）", "Voice Chat · Listening (pause to send)")
		case voice.PhaseTranscribing:
			title = i18n.L("语音对话 · 正在识别语音…", "Voice Chat · Transcribing…")
		case voice.PhaseThinking:
			accent = p.Accent
			bg = p.Accent.Alpha(0.10)
			border = p.Accent.Alpha(0.32)
			title = i18n.L("语音对话 · Agent 思考中…", "Voice Chat · Agent thinking…")
		case voice.PhaseSpeaking:
			accent = p.Purple
			bg = p.Purple.Alpha(0.11)
			border = p.Purple.Alpha(0.34)
			iconName = "volume-2"
			title = i18n.L("语音对话 · 正在播报回复", "Voice Chat · Speaking reply…")
		default:
			title = i18n.L("语音对话模式已开启", "Voice Chat active")
		}
	}

	// Only schedule subtle pulse ticks while actively capturing or speaking
	if st.Phase == voice.PhaseListening || st.Phase == voice.PhaseSpeaking {
		c.After(90 * time.Millisecond)
	}

	c.Key("cmp-voice-banner")
	ui.Row(c).FillWidth().Padding(5, 8).Margin(0, 0, 4, 0).Radius(8).
		Background(bg).Border(1, border).AlignItems(ui.Center).Gap(7).Children(func() {
		widgets.Icon(c, iconName, 13.5, accent)

		// Live 5-bar equalizer while listening or speaking
		if st.Phase == voice.PhaseListening || st.Phase == voice.PhaseSpeaking {
			renderVoiceLevelBars(c, accent, st.AudioLevel, st.Phase == voice.PhaseSpeaking)
		}

		// Title + live partial transcript in conversation mode
		ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Text(c, title).FontSize(11.5).FontWeight(600).TextColor(accent).SingleLine().Shrink(0)
			if st.Mode == voice.ModeConversation && st.Phase == voice.PhaseListening && strings.TrimSpace(st.PartialText) != "" {
				ui.Text(c, "“"+strings.TrimSpace(st.PartialText)+"”").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			} else if hasPermErr && !active && st.LastError != "" {
				ui.Text(c, st.LastError).FontSize(11).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			}
		})

		// Contextual action buttons
		if hasPermErr && !active {
			if widgets.Btn(c, p, widgets.BtnDefault, 22, "external-link", i18n.L("打开系统设置", "Open Settings"), "").Clicked() {
				s.OpenVoicePermissionSettings(st.PermissionNeeded)
			}
		} else if st.Mode == voice.ModeDictation && st.Phase == voice.PhaseListening {
			if widgets.Btn(c, p, widgets.BtnDefault, 22, "check", i18n.L("完成输入", "Done"), "").Clicked() {
				s.ToggleVoiceDictation()
			}
		} else if st.Mode == voice.ModeConversation && st.Phase == voice.PhaseSpeaking {
			if widgets.Btn(c, p, widgets.BtnDefault, 22, "volume-x", i18n.L("跳过播报", "Skip Speech"), "").Clicked() {
				s.InterruptVoiceSpeaking()
			}
		}

		// Settings shortcut
		if widgets.IconBtn(c, p, "settings", i18n.L("语音设置", "Voice Settings"), 22, p.Tx3, false).Clicked() {
			s.SettingsPage = "voice"
			s.Modal = state.ModalSettings
			s.ProbeVoicePermissionsAsync(false)
		}

		// Cancel / exit voice button
		closeLbl := i18n.L("取消语音输入", "Cancel Voice Input")
		if st.Mode == voice.ModeConversation {
			closeLbl = i18n.L("退出语音对话", "Exit Voice Conversation")
		}
		if widgets.IconBtn(c, p, "x", closeLbl, 22, p.Tx2, false).Clicked() {
			s.StopVoice()
		}
	})
}

func renderVoiceLevelBars(c *ui.Context, col ui.Color, level float32, speakingPulse bool) {
	nowSec := float64(time.Now().UnixMilli()) / 220.0
	weights := [5]float32{0.55, 0.90, 1.0, 0.85, 0.50}
	ui.Row(c).AlignItems(ui.Center).Gap(2).Height(14).Shrink(0).Children(func() {
		for i, w := range weights {
			var lv float32
			if speakingPulse {
				lv = 0.30 + 0.55*float32(0.5+0.5*math.Sin(nowSec+float64(i)*0.85))
			} else {
				base := level * w
				ripple := 0.14 * float32(0.5+0.5*math.Sin(nowSec*1.2+float64(i)*0.9))
				lv = base + ripple
			}
			if lv < 0.2 {
				lv = 0.2
			}
			if lv > 1.0 {
				lv = 1.0
			}
			barH := float32(3) + lv*10
			ui.Box(c).Size(2.5, barH).Radius(1.5).Background(col)
		}
	})
}

// renderVoiceButtons renders the Dictation (Mic) and Hands-Free Voice Conversation buttons next to Send.
func renderVoiceButtons(c *ui.Context, p theme.Palette, s *state.AppState) {
	var mode voice.Mode
	var phase voice.Phase
	if s.Voice != nil {
		st := s.Voice.Status()
		mode = st.Mode
		phase = st.Phase
	}

	// 1. Dictation (Voice-to-Text into Composer)
	dictOn := mode == voice.ModeDictation
	micIcon := "mic"
	micCol := p.Tx2
	micLbl := i18n.L("语音输入", "Voice Input")
	micTip := i18n.L("语音输入：边说边转写到输入框（不自动发送）", "Voice Input: dictate speech into the composer (does not auto-send)")
	if dictOn {
		micIcon = "mic-off"
		micCol = p.Red
		micLbl = i18n.L("停止语音输入", "Stop Voice Input")
		micTip = i18n.L("点击停止语音输入并填入输入框（按 Esc 取消）", "Click to finish dictation (press Esc to cancel)")
	}
	micBtn := ui.ButtonBase(c).Size(26, 26).Radius(7).Center().Shrink(0).Cursor(ui.CursorPointer).Label(micLbl)
	if dictOn {
		micBtn.Background(p.Red.Alpha(0.16))
	} else if micBtn.Hovered() {
		micBtn.Background(p.BgHover)
	}
	micBtn.Children(func() {
		widgets.Icon(c, micIcon, 14, micCol)
	})
	widgets.AttachTooltip(c, p, micBtn, micTip)
	if micBtn.Clicked() {
		s.ToggleVoiceDictation()
	}

	// 2. Voice Conversation (Hands-Free Continuous Loop)
	convOn := mode == voice.ModeConversation
	convCol := p.Tx2
	convLbl := i18n.L("语音对话", "Voice Conversation")
	convTip := i18n.L("语音对话：免提连续对话（停顿自动发送 · 自动语音播报回复 · 播报完继续听）", "Voice Conversation: hands-free continuous voice chat with auto-send and TTS replies")
	if convOn {
		convCol = p.Green
		if phase == voice.PhaseSpeaking {
			convCol = p.Purple
		} else if phase == voice.PhaseThinking {
			convCol = p.Accent
		}
		convLbl = i18n.L("退出语音对话", "Exit Voice Conversation")
		convTip = i18n.L("语音对话进行中（点击退出，或按 Esc）", "Voice conversation active (click or press Esc to exit)")
	}
	convBtn := ui.ButtonBase(c).Size(26, 26).Radius(7).Center().Shrink(0).Cursor(ui.CursorPointer).Label(convLbl)
	if convOn {
		convBtn.Background(convCol.Alpha(0.16))
	} else if convBtn.Hovered() {
		convBtn.Background(p.BgHover)
	}
	convBtn.Children(func() {
		widgets.Icon(c, "audio-lines", 14.5, convCol)
	})
	widgets.AttachTooltip(c, p, convBtn, convTip)
	if convBtn.Clicked() {
		s.ToggleVoiceConversation()
	}
}
