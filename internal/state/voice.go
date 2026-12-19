package state

import (
	"context"
	"os"
	"strings"
	"time"
	"unicode"

	"omni/internal/i18n"
	"omni/internal/voice"
)

const voiceCloudVaultKey = "voice.cloud.apiKey"

// EnsureVoice lazily initializes the Voice Controller and connects its UI callbacks.
func (s *AppState) EnsureVoice() *voice.Controller {
	if s.Voice == nil {
		ctrl := voice.NewController(nil, voice.DefaultConfig())
		s.wireVoiceCallbacks(ctrl)
		s.Voice = ctrl
	}
	return s.Voice
}

func (s *AppState) wireVoiceCallbacks(ctrl *voice.Controller) {
	ctrl.APIKeyFunc = func() string {
		if s.Vault != nil {
			if k, err := s.Vault.Get(voiceCloudVaultKey); err == nil && strings.TrimSpace(k) != "" {
				return strings.TrimSpace(k)
			}
		}
		return strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	}
	ctrl.OnStateChange = func() {
		s.dispatchAgentUI(func() {})
	}
	ctrl.OnDraftUpdate = func(text string, final bool) {
		s.dispatchAgentUI(func() {
			s.DraftText = joinVoiceDraft(s.VoiceDraftPrefix, text)
			if final {
				s.VoiceDraftPrefix = ""
				s.ComposerFocus = true
			}
		})
	}
	ctrl.OnSubmitUtterance = func(text string) {
		s.dispatchAgentUI(func() {
			s.DraftText = ""
			s.VoiceDraftPrefix = ""
			s.SubmitComposer(text)
			// If SubmitComposer did not start an Agent turn (e.g., slash command or error),
			// avoid leaving Voice Conversation stuck in PhaseThinking.
			th := s.ActiveThread()
			if th == nil || th.Status != "running" {
				go ctrl.OnAgentTurnEndedWithoutReply(false)
			}
		})
	}
	ctrl.OnNotify = func(level, msg string) {
		s.dispatchAgentUI(func() {
			s.Toast(level, msg)
		})
	}
}

// LoadVoice loads ~/.omni/voice.json into the Voice Controller and syncs Settings.
func (s *AppState) LoadVoice() {
	cfg := voice.LoadConfig()
	ctrl := s.EnsureVoice()
	ctrl.SetConfig(cfg)
	s.syncVoiceSettings(cfg)
}

func (s *AppState) syncVoiceSettings(cfg voice.Config) {
	if s.Settings == nil {
		return
	}
	if cur, ok := s.Settings.Get("voice.engine").(string); !ok || cur != cfg.Engine {
		s.Settings.Set("voice.engine", cfg.Engine)
	}
	if cur, ok := s.Settings.Get("voice.locale").(string); !ok || cur != cfg.Locale {
		s.Settings.Set("voice.locale", cfg.Locale)
	}
	if cur, ok := s.Settings.Get("voice.autoSpeak").(bool); !ok || cur != cfg.AutoSpeak {
		s.Settings.Set("voice.autoSpeak", cfg.AutoSpeak)
	}
}

// UpdateVoiceConfig mutates voice config, saves ~/.omni/voice.json, and syncs Settings.
func (s *AppState) UpdateVoiceConfig(fn func(*voice.Config)) {
	ctrl := s.EnsureVoice()
	cfg := ctrl.Config()
	fn(&cfg)
	cfg = cfg.Normalize()
	ctrl.SetConfig(cfg)
	_ = voice.SaveConfig(cfg)
	s.syncVoiceSettings(cfg)
}

// ToggleVoiceDictation starts or finishes voice-to-text input into the Composer draft.
func (s *AppState) ToggleVoiceDictation() {
	ctrl := s.EnsureVoice()
	st := ctrl.Status()
	if st.Mode != voice.ModeDictation {
		s.VoiceDraftPrefix = s.DraftText
	}
	ctrl.ToggleDictation()
}

// ToggleVoiceConversation starts or exits continuous hands-free Voice Conversation mode.
func (s *AppState) ToggleVoiceConversation() {
	ctrl := s.EnsureVoice()
	wasConv := ctrl.Status().Mode == voice.ModeConversation
	s.VoiceDraftPrefix = ""
	ctrl.ToggleConversation()
	if wasConv {
		s.Toast("info", i18n.L("已退出语音对话模式", "Exited voice conversation mode"))
	} else if ctrl.Status().Mode == voice.ModeConversation {
		s.Toast("ok", i18n.L("已开启语音对话模式（说话后停顿自动发送，按 Esc 可退出）", "Voice conversation started (pause to send, press Esc to exit)"))
	}
}

// InterruptVoiceSpeaking skips the current TTS reply and immediately resumes listening.
func (s *AppState) InterruptVoiceSpeaking() {
	if s.Voice != nil {
		s.Voice.InterruptSpeaking()
	}
}

// StopVoice immediately stops any active dictation or voice conversation.
func (s *AppState) StopVoice() {
	s.VoiceDraftPrefix = ""
	if s.Voice != nil {
		s.Voice.StopAll()
	}
}

// IsVoiceActive reports whether voice dictation or conversation mode is currently running.
func (s *AppState) IsVoiceActive() bool {
	if s.Voice == nil {
		return false
	}
	st := s.Voice.Status()
	return st.Mode != voice.ModeIdle || st.Phase != voice.PhaseIdle
}

// SaveVoiceCloudAPIKey stores the cloud Whisper/TTS API key securely in Vault.
func (s *AppState) SaveVoiceCloudAPIKey(key string) {
	key = strings.TrimSpace(key)
	if s.Vault == nil {
		return
	}
	if key == "" {
		_ = s.Vault.Delete(voiceCloudVaultKey)
		s.Toast("info", i18n.L("已清除云端语音 API Key", "Cleared cloud voice API key"))
	} else {
		_ = s.Vault.Set(voiceCloudVaultKey, key)
		s.Toast("ok", i18n.L("已保存云端语音 API Key 至安全密钥库", "Saved cloud voice API key to Vault"))
	}
	s.VoiceCloudKeyInput = ""
	s.Notify()
}

// HasVoiceCloudAPIKey reports whether a cloud voice API key is configured in Vault or OPENAI_API_KEY.
func (s *AppState) HasVoiceCloudAPIKey() bool {
	if s.Vault != nil {
		if k, err := s.Vault.Get(voiceCloudVaultKey); err == nil && strings.TrimSpace(k) != "" {
			return true
		}
	}
	return strings.TrimSpace(os.Getenv("OPENAI_API_KEY")) != ""
}

// ProbeVoicePermissionsAsync checks macOS Microphone & Speech Recognition permissions in the background.
func (s *AppState) ProbeVoicePermissionsAsync(prompt bool) {
	ctrl := s.EnsureVoice()
	if s.VoiceProbing {
		return
	}
	s.VoiceProbing = true
	s.Notify()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		perms, err := ctrl.CheckPermissions(ctx, prompt)
		if err != nil && perms.Error == "" {
			perms.Error = err.Error()
		}
		s.dispatchAgentUI(func() {
			s.VoicePerms = perms
			s.VoiceProbing = false
		})
	}()
}

// OpenVoicePermissionSettings opens macOS System Settings directly to Microphone or Speech Recognition.
func (s *AppState) OpenVoicePermissionSettings(pane string) {
	_ = s.EnsureVoice().OpenPermissionSettings(pane)
}

// NotifyVoiceAgentTurnEnded hooks Agent turn completion into continuous Voice Conversation mode.
func (s *AppState) NotifyVoiceAgentTurnEnded(th *Thread, msg *ThreadMessage, status string) {
	if s.Voice == nil || th == nil {
		return
	}
	st := s.Voice.Status()
	if st.Mode != voice.ModeConversation {
		return
	}
	if active := s.ActiveThread(); active != nil && th.ID != active.ID {
		return
	}
	switch status {
	case "canceled":
		go s.Voice.OnAgentTurnEndedWithoutReply(true)
	case "failed":
		go s.Voice.OnAgentTurnEndedWithoutReply(false)
	default:
		var parts []string
		if msg != nil {
			for _, b := range msg.Blocks {
				if b.Kind == "text" {
					if t := strings.TrimSpace(b.Text); t != "" {
						parts = append(parts, t)
					}
				}
			}
		}
		reply := strings.Join(parts, "\n\n")
		if strings.TrimSpace(reply) == "" {
			reply = i18n.L("任务已执行完成。", "Task completed.")
		}
		go s.Voice.OnAgentReplyComplete(reply)
	}
}

func joinVoiceDraft(prefix, spoken string) string {
	spoken = strings.TrimSpace(spoken)
	if spoken == "" {
		return prefix
	}
	if strings.TrimSpace(prefix) == "" {
		return spoken
	}
	// Add a space only when joining two ASCII/Latin word characters
	last := []rune(prefix)
	first := []rune(spoken)
	if len(last) > 0 && len(first) > 0 {
		l, f := last[len(last)-1], first[0]
		if !unicode.IsSpace(l) && l < 128 && f < 128 && (unicode.IsLetter(l) || unicode.IsDigit(l)) && (unicode.IsLetter(f) || unicode.IsDigit(f)) {
			return prefix + " " + spoken
		}
	}
	return prefix + spoken
}
