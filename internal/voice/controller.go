package voice

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Controller orchestrates both one-shot Dictation (语音输入) and continuous hands-free
// Voice Conversation (语音对话) sessions over a pluggable Backend.
type Controller struct {
	mu      sync.Mutex
	cfg     Config
	backend Backend

	// Optional dynamic resolver for cloud OpenAI-compatible API key (Vault-backed).
	APIKeyFunc func() string

	// UI / AppState callbacks (always invoked outside c.mu).
	OnStateChange     func()
	OnDraftUpdate     func(text string, final bool)
	OnSubmitUtterance func(text string)
	OnNotify          func(level, msg string)

	mode            Mode
	phase           Phase
	partialText     string
	audioLevel      float32
	micPerm         string
	speechPerm      string
	permNeeded      string
	lastError       string
	waitingForReply bool

	sessionSeq   uint64
	listenCancel context.CancelFunc
	speakCancel  context.CancelFunc
}

// NewController constructs a voice Controller with cfg and backend (defaults to NewDefaultBackend).
func NewController(backend Backend, cfg Config) *Controller {
	if backend == nil {
		backend = NewDefaultBackend()
	}
	return &Controller{
		cfg:     cfg.Normalize(),
		backend: backend,
		mode:    ModeIdle,
		phase:   PhaseIdle,
	}
}

// SetBackend swaps the underlying audio/speech backend (primarily for tests).
func (c *Controller) SetBackend(b Backend) {
	if b == nil {
		return
	}
	c.mu.Lock()
	c.backend = b
	c.mu.Unlock()
}

// Config returns a copy of the active voice Config.
func (c *Controller) Config() Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// SetConfig updates the voice Config.
func (c *Controller) SetConfig(cfg Config) {
	c.mu.Lock()
	c.cfg = cfg.Normalize()
	c.mu.Unlock()
	c.emitStateChange()
}

// Status returns a thread-safe snapshot of current voice state.
func (c *Controller) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Status{
		Mode:             c.mode,
		Phase:            c.phase,
		PartialText:      c.partialText,
		AudioLevel:       c.audioLevel,
		ActiveEngine:     c.cfg.Engine,
		MicPerm:          c.micPerm,
		SpeechPerm:       c.speechPerm,
		PermissionNeeded: c.permNeeded,
		LastError:        c.lastError,
	}
}

// CheckPermissions queries macOS Microphone & Speech Recognition authorization status.
func (c *Controller) CheckPermissions(ctx context.Context, prompt bool) (Permissions, error) {
	c.mu.Lock()
	b := c.backend
	c.mu.Unlock()
	perms, err := b.CheckPermissions(ctx, prompt)
	c.mu.Lock()
	c.micPerm = perms.Microphone
	c.speechPerm = perms.Speech
	if perms.Microphone == "denied" || perms.Microphone == "restricted" {
		c.permNeeded = "microphone"
	} else if c.cfg.Engine == EngineNative && (perms.Speech == "denied" || perms.Speech == "restricted") {
		c.permNeeded = "speech"
	} else {
		c.permNeeded = ""
	}
	c.mu.Unlock()
	c.emitStateChange()
	return perms, err
}

// OpenPermissionSettings opens the relevant macOS System Settings privacy pane.
func (c *Controller) OpenPermissionSettings(pane string) error {
	c.mu.Lock()
	b := c.backend
	if pane == "" {
		pane = c.permNeeded
	}
	c.mu.Unlock()
	return b.OpenPermissionSettings(pane)
}

// ToggleDictation starts or stops one-shot voice-to-text dictation into the composer.
func (c *Controller) ToggleDictation() {
	c.mu.Lock()
	mode := c.mode
	phase := c.phase
	c.mu.Unlock()

	if mode == ModeDictation {
		if phase == PhaseListening {
			c.StopDictation()
		} else {
			c.StopAll()
		}
		return
	}
	_ = c.StartDictation()
}

// ToggleConversation starts or exits hands-free continuous voice conversation mode.
func (c *Controller) ToggleConversation() {
	c.mu.Lock()
	mode := c.mode
	c.mu.Unlock()

	if mode == ModeConversation {
		c.StopAll()
		return
	}
	_ = c.StartConversation()
}

// StartDictation starts listening and streaming live recognized text into OnDraftUpdate (never auto-sends).
func (c *Controller) StartDictation() error {
	c.mu.Lock()
	c.cancelActiveLocked()
	c.sessionSeq++
	seq := c.sessionSeq
	c.mode = ModeDictation
	c.phase = PhaseListening
	c.partialText = ""
	c.audioLevel = 0
	c.lastError = ""
	c.permNeeded = ""
	c.waitingForReply = false
	err := c.startListeningLocked(seq, 0)
	c.mu.Unlock()

	c.emitStateChange()
	if err != nil {
		c.failSession(seq, "", err.Error())
		return err
	}
	return nil
}

// StopDictation gracefully stops recording so the final transcript (or Cloud Whisper result) flushes into DraftText.
func (c *Controller) StopDictation() {
	c.mu.Lock()
	if c.mode != ModeDictation || c.phase != PhaseListening {
		c.mu.Unlock()
		return
	}
	b := c.backend
	c.mu.Unlock()
	_ = b.StopListening()
}

// StartConversation enters hands-free voice conversation mode:
// Listen (with VAD silence) -> Submit to Agent -> Speak reply -> Auto-return to Listen.
func (c *Controller) StartConversation() error {
	c.mu.Lock()
	c.cancelActiveLocked()
	c.sessionSeq++
	seq := c.sessionSeq
	c.mode = ModeConversation
	c.phase = PhaseListening
	c.partialText = ""
	c.audioLevel = 0
	c.lastError = ""
	c.permNeeded = ""
	c.waitingForReply = false
	silenceMs := c.cfg.SilenceMs
	err := c.startListeningLocked(seq, silenceMs)
	c.mu.Unlock()

	c.emitStateChange()
	if err != nil {
		c.failSession(seq, "", err.Error())
		return err
	}
	return nil
}

// InterruptSpeaking skips the current TTS reply and immediately returns to listening in conversation mode.
func (c *Controller) InterruptSpeaking() {
	c.mu.Lock()
	if c.mode != ModeConversation || c.phase != PhaseSpeaking {
		c.mu.Unlock()
		return
	}
	if c.speakCancel != nil {
		c.speakCancel()
		c.speakCancel = nil
	}
	b := c.backend
	c.sessionSeq++
	seq := c.sessionSeq
	c.phase = PhaseListening
	c.partialText = ""
	c.audioLevel = 0
	silenceMs := c.cfg.SilenceMs
	c.mu.Unlock()

	_ = b.StopSpeaking()

	c.mu.Lock()
	if c.sessionSeq != seq || c.mode != ModeConversation {
		c.mu.Unlock()
		return
	}
	err := c.startListeningLocked(seq, silenceMs)
	c.mu.Unlock()

	c.emitStateChange()
	if err != nil {
		c.failSession(seq, "", err.Error())
	}
}

// OnAgentReplyComplete is called when the active Agent turn completes cleanly.
// In ModeConversation, it strips Markdown from replyText, speaks it via TTS (when AutoSpeak is enabled),
// and automatically resumes listening for the next user turn.
func (c *Controller) OnAgentReplyComplete(replyMarkdown string) {
	c.mu.Lock()
	if c.mode != ModeConversation || !c.waitingForReply {
		c.mu.Unlock()
		return
	}
	c.waitingForReply = false
	seq := c.sessionSeq
	cfg := c.cfg
	b := c.backend
	apiKeyFn := c.APIKeyFunc

	if !cfg.AutoSpeak {
		c.phase = PhaseListening
		c.partialText = ""
		err := c.startListeningLocked(seq, cfg.SilenceMs)
		c.mu.Unlock()
		c.emitStateChange()
		if err != nil {
			c.failSession(seq, "", err.Error())
		}
		return
	}

	spoken := StripMarkdownForSpeech(replyMarkdown, 900)
	if spoken == "" {
		c.phase = PhaseListening
		c.partialText = ""
		err := c.startListeningLocked(seq, cfg.SilenceMs)
		c.mu.Unlock()
		c.emitStateChange()
		if err != nil {
			c.failSession(seq, "", err.Error())
		}
		return
	}

	speakCtx, cancel := context.WithCancel(context.Background())
	c.speakCancel = cancel
	c.phase = PhaseSpeaking
	c.partialText = ""
	c.audioLevel = 0
	c.mu.Unlock()

	c.emitStateChange()

	go func() {
		defer cancel()
		var speakErr error
		if cfg.Engine == EngineCloud && apiKeyFn != nil {
			if key := strings.TrimSpace(apiKeyFn()); key != "" {
				if audioBytes, err := SynthesizeSpeech(speakCtx, cfg, key, spoken); err == nil && len(audioBytes) > 0 {
					tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("omni-tts-%d.mp3", time.Now().UnixNano()))
					if werr := os.WriteFile(tmpFile, audioBytes, 0o600); werr == nil {
						defer os.Remove(tmpFile)
						speakErr = PlayAudioFile(speakCtx, tmpFile)
					} else {
						speakErr = b.Speak(speakCtx, SpeakOptions{Text: spoken, Locale: cfg.Locale, VoiceName: cfg.VoiceName, Rate: cfg.SpeechRate})
					}
				} else {
					// Fallback gracefully to native macOS TTS if cloud TTS fails
					speakErr = b.Speak(speakCtx, SpeakOptions{Text: spoken, Locale: cfg.Locale, VoiceName: cfg.VoiceName, Rate: cfg.SpeechRate})
				}
			} else {
				speakErr = b.Speak(speakCtx, SpeakOptions{Text: spoken, Locale: cfg.Locale, VoiceName: cfg.VoiceName, Rate: cfg.SpeechRate})
			}
		} else {
			speakErr = b.Speak(speakCtx, SpeakOptions{
				Text:      spoken,
				Locale:    cfg.Locale,
				VoiceName: cfg.VoiceName,
				Rate:      cfg.SpeechRate,
			})
		}

		c.mu.Lock()
		if c.sessionSeq != seq || c.mode != ModeConversation {
			c.mu.Unlock()
			return
		}
		c.speakCancel = nil
		if speakErr != nil && speakCtx.Err() == nil {
			c.lastError = speakErr.Error()
		}
		// Seamlessly resume listening for next user utterance!
		c.phase = PhaseListening
		c.partialText = ""
		c.audioLevel = 0
		err := c.startListeningLocked(seq, c.cfg.SilenceMs)
		c.mu.Unlock()

		c.emitStateChange()
		if err != nil {
			c.failSession(seq, "", err.Error())
		}
	}()
}

// OnAgentTurnEndedWithoutReply is called if an Agent turn failed or was canceled while in ModeConversation.
func (c *Controller) OnAgentTurnEndedWithoutReply(canceled bool) {
	c.mu.Lock()
	if c.mode != ModeConversation || !c.waitingForReply {
		c.mu.Unlock()
		return
	}
	c.waitingForReply = false
	if canceled {
		c.cancelActiveLocked()
		c.mode = ModeIdle
		c.phase = PhaseIdle
		c.mu.Unlock()
		c.emitStateChange()
		return
	}
	// On transient error, resume listening so the user can retry by voice
	seq := c.sessionSeq
	c.phase = PhaseListening
	c.partialText = ""
	err := c.startListeningLocked(seq, c.cfg.SilenceMs)
	c.mu.Unlock()

	c.emitStateChange()
	if err != nil {
		c.failSession(seq, "", err.Error())
	}
}

// StopAll immediately exits any active Dictation or Voice Conversation session.
func (c *Controller) StopAll() {
	c.mu.Lock()
	wasActive := c.mode != ModeIdle || c.phase != PhaseIdle
	c.sessionSeq++
	c.cancelActiveLocked()
	c.mode = ModeIdle
	c.phase = PhaseIdle
	c.partialText = ""
	c.audioLevel = 0
	c.waitingForReply = false
	c.mu.Unlock()

	if wasActive {
		c.emitStateChange()
	}
}

// Close releases any running helper processes.
func (c *Controller) Close() error {
	c.StopAll()
	c.mu.Lock()
	b := c.backend
	c.mu.Unlock()
	return b.Close()
}

func (c *Controller) cancelActiveLocked() {
	if c.listenCancel != nil {
		c.listenCancel()
		c.listenCancel = nil
	}
	if c.speakCancel != nil {
		c.speakCancel()
		c.speakCancel = nil
	}
	if c.backend != nil {
		_ = c.backend.StopListening()
		_ = c.backend.StopSpeaking()
	}
}

func (c *Controller) startListeningLocked(seq uint64, silenceMs int) error {
	if c.listenCancel != nil {
		c.listenCancel()
		c.listenCancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.listenCancel = cancel

	opts := ListenOptions{
		Locale:              c.cfg.Locale,
		UseSpeechRecognizer: c.cfg.Engine != EngineCloud,
		SilenceMs:           silenceMs,
	}
	if c.cfg.Engine == EngineCloud {
		opts.RecordWAVPath = filepath.Join(os.TempDir(), fmt.Sprintf("omni-voice-%d-%d.wav", seq, time.Now().UnixNano()))
	}

	b := c.backend
	return b.StartListening(ctx, opts, func(ev Event) {
		c.handleBackendEvent(seq, opts, ev)
	})
}

func (c *Controller) handleBackendEvent(seq uint64, opts ListenOptions, ev Event) {
	c.mu.Lock()
	if c.sessionSeq != seq || c.mode == ModeIdle {
		c.mu.Unlock()
		return
	}
	mode := c.mode
	phase := c.phase

	switch ev.Kind {
	case EventLevel:
		if phase != PhaseListening {
			c.mu.Unlock()
			return
		}
		c.audioLevel = ev.Level
		c.mu.Unlock()
		c.emitStateChange()
		return

	case EventPartial:
		if phase != PhaseListening {
			c.mu.Unlock()
			return
		}
		c.partialText = ev.Text
		draftCb := c.OnDraftUpdate
		c.mu.Unlock()
		if mode == ModeDictation && draftCb != nil {
			draftCb(ev.Text, false)
		}
		c.emitStateChange()
		return

	case EventPermission:
		c.mu.Unlock()
		c.failSession(seq, ev.Permission, ev.Error)
		return

	case EventError:
		c.mu.Unlock()
		c.failSession(seq, "", ev.Error)
		return

	case EventFinal, EventSilence:
		if phase != PhaseListening {
			c.mu.Unlock()
			return
		}
		text := strings.TrimSpace(ev.Text)
		if text == "" {
			text = strings.TrimSpace(c.partialText)
		}
		wavPath := ev.WAVPath
		if wavPath == "" {
			wavPath = opts.RecordWAVPath
		}
		useCloud := c.cfg.Engine == EngineCloud
		cfg := c.cfg
		apiKeyFn := c.APIKeyFunc

		if useCloud && wavPath != "" {
			c.phase = PhaseTranscribing
			c.audioLevel = 0
			c.mu.Unlock()
			c.emitStateChange()

			go func() {
				defer os.Remove(wavPath)
				key := ""
				if apiKeyFn != nil {
					key = apiKeyFn()
				}
				tctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				transcribed, err := TranscribeWAV(tctx, cfg, key, wavPath)
				if err != nil {
					c.failSession(seq, "", err.Error())
					return
				}
				c.finishUtterance(seq, mode, strings.TrimSpace(transcribed))
			}()
			return
		}

		c.mu.Unlock()
		c.finishUtterance(seq, mode, text)
	}
}

func (c *Controller) finishUtterance(seq uint64, mode Mode, text string) {
	c.mu.Lock()
	if c.sessionSeq != seq || c.mode != mode {
		c.mu.Unlock()
		return
	}

	if mode == ModeDictation {
		c.mode = ModeIdle
		c.phase = PhaseIdle
		c.partialText = ""
		c.audioLevel = 0
		draftCb := c.OnDraftUpdate
		c.mu.Unlock()
		if draftCb != nil {
			draftCb(text, true)
		}
		c.emitStateChange()
		return
	}

	// ModeConversation
	if text == "" {
		// Nothing recognized — keep listening seamlessly
		c.phase = PhaseListening
		c.partialText = ""
		c.audioLevel = 0
		err := c.startListeningLocked(seq, c.cfg.SilenceMs)
		c.mu.Unlock()
		c.emitStateChange()
		if err != nil {
			c.failSession(seq, "", err.Error())
		}
		return
	}

	c.phase = PhaseThinking
	c.partialText = ""
	c.audioLevel = 0
	c.waitingForReply = true
	submitCb := c.OnSubmitUtterance
	c.mu.Unlock()

	c.emitStateChange()
	if submitCb != nil {
		submitCb(text)
	}
}

func (c *Controller) failSession(seq uint64, permNeeded, errMsg string) {
	c.mu.Lock()
	if c.sessionSeq != seq {
		c.mu.Unlock()
		return
	}
	c.cancelActiveLocked()
	c.mode = ModeIdle
	c.phase = PhaseIdle
	c.partialText = ""
	c.audioLevel = 0
	c.waitingForReply = false
	c.permNeeded = permNeeded
	c.lastError = errMsg
	if permNeeded == "microphone" {
		c.micPerm = "denied"
	} else if permNeeded == "speech" {
		c.speechPerm = "denied"
	}
	notify := c.OnNotify
	c.mu.Unlock()

	c.emitStateChange()
	if notify != nil && errMsg != "" {
		notify("warn", errMsg)
	}
}

func (c *Controller) emitStateChange() {
	c.mu.Lock()
	cb := c.OnStateChange
	c.mu.Unlock()
	if cb != nil {
		cb()
	}
}
