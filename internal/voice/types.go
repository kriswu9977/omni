package voice

import "context"

// EngineKind selects the speech recognition & synthesis backend.
const (
	EngineNative = "native" // macOS SFSpeechRecognizer + AVAudioEngine + say
	EngineCloud  = "cloud"  // OpenAI-compatible /audio/transcriptions + /audio/speech + afplay
)

// Mode represents the active user-facing voice workflow.
type Mode string

const (
	ModeIdle         Mode = "idle"
	ModeDictation    Mode = "dictation"    // Push/toggle to transcribe speech into composer draft (no auto-send)
	ModeConversation Mode = "conversation" // Hands-free loop: listen -> auto-submit -> Agent -> speak -> listen
)

// Phase represents the fine-grained state inside an active voice session.
type Phase string

const (
	PhaseIdle         Phase = "idle"
	PhaseListening    Phase = "listening"
	PhaseTranscribing Phase = "transcribing"
	PhaseThinking     Phase = "thinking"
	PhaseSpeaking     Phase = "speaking"
)

// Config is the persisted voice configuration stored in ~/.omni/voice.json.
type Config struct {
	Engine        string `json:"engine"`        // "native" | "cloud"
	Locale        string `json:"locale"`        // "zh-CN" | "en-US" | "ja-JP" | "auto"
	AutoSpeak     bool   `json:"autoSpeak"`     // speak Agent replies automatically in conversation mode
	SilenceMs     int    `json:"silenceMs"`     // VAD silence threshold for auto-sending in conversation mode
	VoiceName     string `json:"voiceName"`     // optional macOS `say` voice name (empty = auto by locale)
	SpeechRate    int    `json:"speechRate"`    // macOS `say` words-per-minute (120..320, default 195)
	CloudBaseURL  string `json:"cloudBaseUrl"`  // OpenAI-compatible API base URL
	CloudSTTModel string `json:"cloudSttModel"` // e.g. "whisper-1"
	CloudTTSModel string `json:"cloudTtsModel"` // e.g. "tts-1"
	CloudTTSVoice string `json:"cloudTtsVoice"` // e.g. "alloy"
}

// EventKind identifies streaming events emitted by a voice Backend while listening.
type EventKind string

const (
	EventPartial    EventKind = "partial"
	EventFinal      EventKind = "final"
	EventLevel      EventKind = "level"
	EventSilence    EventKind = "silence"
	EventError      EventKind = "error"
	EventPermission EventKind = "permission"
)

// Event is an asynchronous update emitted by a Backend during StartListening.
type Event struct {
	Kind       EventKind `json:"kind"`
	Text       string    `json:"text,omitempty"`
	Level      float32   `json:"level,omitempty"`
	WAVPath    string    `json:"wavPath,omitempty"`
	Permission string    `json:"permission,omitempty"` // "microphone" | "speech"
	Error      string    `json:"error,omitempty"`
}

// Permissions reports macOS Microphone and Speech Recognition authorization status.
type Permissions struct {
	Microphone  string `json:"microphone"`  // "authorized" | "denied" | "not_determined" | "restricted" | "unknown"
	Speech      string `json:"speech"`      // "authorized" | "denied" | "not_determined" | "restricted" | "unknown"
	HelperReady bool   `json:"helperReady"`
	Error       string `json:"error,omitempty"`
}

// Status is a thread-safe snapshot of the voice controller for UI rendering.
type Status struct {
	Mode             Mode    `json:"mode"`
	Phase            Phase   `json:"phase"`
	PartialText      string  `json:"partialText"`
	AudioLevel       float32 `json:"audioLevel"`
	ActiveEngine     string  `json:"activeEngine"`
	MicPerm          string  `json:"micPerm"`
	SpeechPerm       string  `json:"speechPerm"`
	PermissionNeeded string  `json:"permissionNeeded"` // "microphone" | "speech" | ""
	LastError        string  `json:"lastError"`
}

// ListenOptions configures a single listening session.
type ListenOptions struct {
	Locale              string
	UseSpeechRecognizer bool
	RecordWAVPath       string
	SilenceMs           int // 0 disables auto-stop on silence (manual dictation)
}

// SpeakOptions configures a single TTS utterance.
type SpeakOptions struct {
	Text      string
	Locale    string
	VoiceName string
	Rate      int
}

// Backend abstracts OS-level microphone capture, speech recognition, and speech synthesis
// so Controller can be tested deterministically without real audio hardware.
type Backend interface {
	StartListening(ctx context.Context, opts ListenOptions, onEvent func(Event)) error
	StopListening() error
	Speak(ctx context.Context, opts SpeakOptions) error
	StopSpeaking() error
	CheckPermissions(ctx context.Context, prompt bool) (Permissions, error)
	OpenPermissionSettings(pane string) error
	Close() error
}
