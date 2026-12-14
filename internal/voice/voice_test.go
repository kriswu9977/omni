package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type mockBackend struct {
	mu          sync.Mutex
	listenCount int
	lastOpts    ListenOptions
	onEvent     func(Event)
	stopCount   int

	speakCalls     []SpeakOptions
	speakGate      chan struct{} // if non-nil, Speak blocks until gate closes or ctx done
	stopSpeakCount int
	perms          Permissions
}

func (m *mockBackend) StartListening(_ context.Context, opts ListenOptions, onEvent func(Event)) error {
	m.mu.Lock()
	m.listenCount++
	m.lastOpts = opts
	m.onEvent = onEvent
	m.mu.Unlock()
	return nil
}

func (m *mockBackend) StopListening() error {
	m.mu.Lock()
	m.stopCount++
	cb := m.onEvent
	opts := m.lastOpts
	m.mu.Unlock()
	if cb != nil && opts.RecordWAVPath != "" {
		// Create dummy WAV so cloud transcription can read it
		_ = os.WriteFile(opts.RecordWAVPath, []byte("RIFFmockwav"), 0o600)
		go cb(Event{Kind: EventFinal, WAVPath: opts.RecordWAVPath})
	}
	return nil
}

func (m *mockBackend) Emit(ev Event) {
	m.mu.Lock()
	cb := m.onEvent
	m.mu.Unlock()
	if cb != nil {
		cb(ev)
	}
}

func (m *mockBackend) Speak(ctx context.Context, opts SpeakOptions) error {
	m.mu.Lock()
	m.speakCalls = append(m.speakCalls, opts)
	gate := m.speakGate
	m.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (m *mockBackend) StopSpeaking() error {
	m.mu.Lock()
	m.stopSpeakCount++
	m.mu.Unlock()
	return nil
}

func (m *mockBackend) CheckPermissions(_ context.Context, _ bool) (Permissions, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.perms, nil
}

func (m *mockBackend) OpenPermissionSettings(_ string) error { return nil }
func (m *mockBackend) Close() error                          { return nil }

func waitUntil(t *testing.T, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestStripMarkdownForSpeech(t *testing.T) {
	md := `<think>hidden reasoning</think>
## 修复总结
已修复 **退款精度** 问题，详见 [calc.go](https://example.com/calc.go) 中的 ` + "`CalcRefund`" + `。

` + "```go\nfunc main() { fmt.Println(\"skip me\") }\n```" + `

- 第一项完成
- 第二项完成`

	got := StripMarkdownForSpeech(md, 500)
	if strings.Contains(got, "hidden reasoning") {
		t.Fatalf("think block leaked into speech: %q", got)
	}
	if strings.Contains(got, "skip me") || strings.Contains(got, "```") {
		t.Fatalf("code fence leaked into speech: %q", got)
	}
	if strings.Contains(got, "https://") || strings.Contains(got, "**") || strings.Contains(got, "##") {
		t.Fatalf("markdown syntax leaked into speech: %q", got)
	}
	if !strings.Contains(got, "修复总结") || !strings.Contains(got, "退款精度") || !strings.Contains(got, "calc.go") || !strings.Contains(got, "CalcRefund") {
		t.Fatalf("expected core prose preserved, got: %q", got)
	}

	codeOnly := "```python\nprint('hello')\n```"
	if gotCode := StripMarkdownForSpeech(codeOnly, 500); gotCode != "代码已生成，请在界面中查看。" {
		t.Fatalf("expected code-only fallback cue, got %q", gotCode)
	}
}

func TestControllerDictationFlow(t *testing.T) {
	mb := &mockBackend{}
	ctrl := NewController(mb, DefaultConfig())

	var mu sync.Mutex
	var drafts []string
	var finals []string
	submitted := 0

	ctrl.OnDraftUpdate = func(text string, final bool) {
		mu.Lock()
		defer mu.Unlock()
		drafts = append(drafts, text)
		if final {
			finals = append(finals, text)
		}
	}
	ctrl.OnSubmitUtterance = func(_ string) {
		mu.Lock()
		submitted++
		mu.Unlock()
	}

	if err := ctrl.StartDictation(); err != nil {
		t.Fatalf("StartDictation failed: %v", err)
	}
	if st := ctrl.Status(); st.Mode != ModeDictation || st.Phase != PhaseListening {
		t.Fatalf("expected dictation/listening, got %+v", st)
	}
	if mb.lastOpts.SilenceMs != 0 {
		t.Fatalf("dictation should not set auto-send silence timer, got %d", mb.lastOpts.SilenceMs)
	}

	mb.Emit(Event{Kind: EventLevel, Level: 0.65})
	if st := ctrl.Status(); st.AudioLevel < 0.6 {
		t.Fatalf("expected audio level updated, got %v", st.AudioLevel)
	}

	mb.Emit(Event{Kind: EventPartial, Text: "帮我看下"})
	mb.Emit(Event{Kind: EventFinal, Text: "帮我看下这个报错"})

	if st := ctrl.Status(); st.Mode != ModeIdle || st.Phase != PhaseIdle {
		t.Fatalf("expected idle after final dictation event, got %+v", st)
	}
	mu.Lock()
	defer mu.Unlock()
	if submitted != 0 {
		t.Fatalf("dictation must NEVER auto-submit, submitted=%d", submitted)
	}
	if len(finals) != 1 || finals[0] != "帮我看下这个报错" {
		t.Fatalf("expected final transcript, got finals=%v drafts=%v", finals, drafts)
	}
}

func TestControllerConversationFullLoopAndInterrupt(t *testing.T) {
	mb := &mockBackend{speakGate: make(chan struct{})}
	cfg := DefaultConfig()
	cfg.SilenceMs = 1200
	ctrl := NewController(mb, cfg)

	var mu sync.Mutex
	var submitted []string
	ctrl.OnSubmitUtterance = func(text string) {
		mu.Lock()
		submitted = append(submitted, text)
		mu.Unlock()
	}

	if err := ctrl.StartConversation(); err != nil {
		t.Fatalf("StartConversation failed: %v", err)
	}
	if mb.lastOpts.SilenceMs != 1200 {
		t.Fatalf("expected SilenceMs=1200, got %d", mb.lastOpts.SilenceMs)
	}

	// Turn 1: user speaks and pauses -> VAD emits silence -> auto-submit -> Thinking
	mb.Emit(Event{Kind: EventPartial, Text: "运行单元测试"})
	mb.Emit(Event{Kind: EventSilence, Text: "运行单元测试"})

	if st := ctrl.Status(); st.Mode != ModeConversation || st.Phase != PhaseThinking {
		t.Fatalf("expected conversation/thinking, got %+v", st)
	}
	mu.Lock()
	if len(submitted) != 1 || submitted[0] != "运行单元测试" {
		mu.Unlock()
		t.Fatalf("expected auto-submitted utterance, got %v", submitted)
	}
	mu.Unlock()

	// Agent finishes replying -> Voice transitions to Speaking
	ctrl.OnAgentReplyComplete("所有 **测试** 都通过了！\n```sh\ngo test ./...\n```")
	waitUntil(t, 2*time.Second, func() bool {
		mb.mu.Lock()
		defer mb.mu.Unlock()
		return len(mb.speakCalls) == 1 && ctrl.Status().Phase == PhaseSpeaking
	}, "speak call and PhaseSpeaking")

	mb.mu.Lock()
	spokenText := mb.speakCalls[0].Text
	mb.mu.Unlock()
	if strings.Contains(spokenText, "go test") || !strings.Contains(spokenText, "测试") {
		t.Fatalf("unexpected TTS text: %q", spokenText)
	}

	// Complete TTS -> automatically resumes Listening!
	close(mb.speakGate)
	waitUntil(t, 2*time.Second, func() bool {
		st := ctrl.Status()
		mb.mu.Lock()
		lc := mb.listenCount
		mb.mu.Unlock()
		return st.Mode == ModeConversation && st.Phase == PhaseListening && lc == 2
	}, "auto-resume listening after TTS")

	// Turn 2: barge-in / InterruptSpeaking skips TTS immediately and resumes listening
	mb.mu.Lock()
	mb.speakGate = make(chan struct{})
	mb.mu.Unlock()

	mb.Emit(Event{Kind: EventSilence, Text: "继续解释一下"})
	ctrl.OnAgentReplyComplete("这里是一段较长的说明文字。")
	waitUntil(t, 2*time.Second, func() bool {
		return ctrl.Status().Phase == PhaseSpeaking
	}, "second speaking phase")

	ctrl.InterruptSpeaking()
	waitUntil(t, 2*time.Second, func() bool {
		st := ctrl.Status()
		mb.mu.Lock()
		lc := mb.listenCount
		sc := mb.stopSpeakCount
		mb.mu.Unlock()
		return st.Mode == ModeConversation && st.Phase == PhaseListening && lc == 3 && sc >= 1
	}, "interrupt speaking back to listening")

	ctrl.StopAll()
	if st := ctrl.Status(); st.Mode != ModeIdle || st.Phase != PhaseIdle {
		t.Fatalf("expected idle after StopAll, got %+v", st)
	}
}

func TestCloudTranscribeAndSynthesize(t *testing.T) {
	var gotAuthSTT, gotModelSTT, gotAuthTTS, gotVoiceTTS string
	prevClient := cloudHTTPClient
	cloudHTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/v1/audio/transcriptions":
				gotAuthSTT = r.Header.Get("Authorization")
				if err := r.ParseMultipartForm(4 << 20); err != nil {
					return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(err.Error()))}, nil
				}
				gotModelSTT = r.FormValue("model")
				file, _, err := r.FormFile("file")
				if err != nil {
					return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(err.Error()))}, nil
				}
				_, _ = io.ReadAll(file)
				_ = file.Close()
				return &http.Response{
					StatusCode: 200,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewBufferString(`{"text":"云端语音转写成功"}`)),
				}, nil
			case "/v1/audio/speech":
				gotAuthTTS = r.Header.Get("Authorization")
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				gotVoiceTTS, _ = body["voice"].(string)
				return &http.Response{
					StatusCode: 200,
					Header:     http.Header{"Content-Type": []string{"audio/mpeg"}},
					Body:       io.NopCloser(bytes.NewBufferString("ID3mockmp3")),
				}, nil
			default:
				return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("not found"))}, nil
			}
		}),
	}
	defer func() { cloudHTTPClient = prevClient }()

	cfg := DefaultConfig()
	cfg.Engine = EngineCloud
	cfg.CloudBaseURL = "https://mock.voice.local/v1"
	cfg.CloudSTTModel = "whisper-1"
	cfg.CloudTTSVoice = "nova"

	// 1. Direct TranscribeWAV & SynthesizeSpeech
	wav := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(wav, []byte("RIFF0000"), 0o600); err != nil {
		t.Fatal(err)
	}
	txt, err := TranscribeWAV(context.Background(), cfg, "sk-test-voice", wav)
	if err != nil || txt != "云端语音转写成功" {
		t.Fatalf("TranscribeWAV got (%q, %v)", txt, err)
	}
	if gotAuthSTT != "Bearer sk-test-voice" || gotModelSTT != "whisper-1" {
		t.Fatalf("unexpected STT headers/model: auth=%q model=%q", gotAuthSTT, gotModelSTT)
	}

	mp3, err := SynthesizeSpeech(context.Background(), cfg, "sk-test-voice", "你好世界")
	if err != nil || string(mp3) != "ID3mockmp3" {
		t.Fatalf("SynthesizeSpeech got (%q, %v)", string(mp3), err)
	}
	if gotAuthTTS != "Bearer sk-test-voice" || gotVoiceTTS != "nova" {
		t.Fatalf("unexpected TTS headers/voice: auth=%q voice=%q", gotAuthTTS, gotVoiceTTS)
	}

	// 2. End-to-end Cloud Dictation via Controller
	mb := &mockBackend{}
	ctrl := NewController(mb, cfg)
	ctrl.APIKeyFunc = func() string { return "sk-test-voice" }
	gotFinal := make(chan string, 1)
	ctrl.OnDraftUpdate = func(text string, final bool) {
		if final {
			gotFinal <- text
		}
	}
	if err := ctrl.StartDictation(); err != nil {
		t.Fatal(err)
	}
	if mb.lastOpts.UseSpeechRecognizer || mb.lastOpts.RecordWAVPath == "" {
		t.Fatalf("cloud mode should record WAV without Apple speech recognizer: %+v", mb.lastOpts)
	}
	ctrl.StopDictation()
	select {
	case res := <-gotFinal:
		if res != "云端语音转写成功" {
			t.Fatalf("unexpected cloud dictation result: %q", res)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for cloud dictation final text")
	}
}
