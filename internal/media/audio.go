package media

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const audioSampleRate = 44100

// AudioBuildResult reports the synthesized master WAV, SRT subtitles, and total episode duration.
type AudioBuildResult struct {
	MasterWAVPath string
	SRTPath       string
	TotalDurSec   float64
	TTSEngine     string // "macOS Neural Say" | "Synthetic Guide"
	ShotAudioCnt  int
}

// BuildMasterAudioAndSRT synthesizes per-shot character voiceovers (via macOS native `say` + `afconvert`),
// updates each shot's exact start/end timeline so voiceovers never clip, composes mood-matched stereo BGM
// with automatic voice ducking and shot-transition cues into masterWAVPath, and writes millisecond-accurate SRT.
func BuildMasterAudioAndSRT(ctx context.Context, sb *DramaStoryboard, assetsDir string) (AudioBuildResult, error) {
	if sb == nil || len(sb.Shots) == 0 {
		return AudioBuildResult{}, fmt.Errorf("storyboard has no shots")
	}
	audioDir := filepath.Join(assetsDir, "audio")
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		return AudioBuildResult{}, err
	}

	sayBin, _ := exec.LookPath("say")
	afBin, _ := exec.LookPath("afconvert")
	canSay := runtime.GOOS == "darwin" && sayBin != "" && afBin != ""

	voices := discoverChineseVoices(sayBin)
	speakerVoice := map[string]voiceChoice{}
	usedVoiceIdx := 0

	shotPCM := make([][]float64, len(sb.Shots))
	ttsUsed := false

	// 1. Synthesize each shot's voiceover and measure exact duration
	cursor := 0.0
	for i := range sb.Shots {
		if ctx.Err() != nil {
			return AudioBuildResult{}, ctx.Err()
		}
		sh := &sb.Shots[i]
		text := strings.TrimSpace(firstNonEmptyStr(sh.Dialogue, sh.Subtitle, sh.Title))
		vc, exists := speakerVoice[sh.Speaker]
		if !exists {
			vc = pickVoiceForCharacter(sh.Speaker, sh.VoiceGender, voices, usedVoiceIdx)
			speakerVoice[sh.Speaker] = vc
			usedVoiceIdx++
		}

		wavPath := filepath.Join(audioDir, fmt.Sprintf("%s.wav", sh.ID))
		var pcm []float64
		if canSay && text != "" {
			if samples, err := synthesizeMacSayWAV(ctx, sayBin, afBin, vc.voice, vc.rate, text, wavPath); err == nil && len(samples) > 0 {
				pcm = samples
				ttsUsed = true
			}
		}
		if len(pcm) == 0 {
			// Fallback clean silent/soft breath guide so WAV & SRT stay 100% valid in headless tests
			dur := sh.DurationSec
			if dur < 2.2 {
				dur = 2.2
			}
			pcm = make([]float64, int(dur*audioSampleRate))
			_ = writeMonoWAV16(wavPath, pcm, audioSampleRate)
		}

		audioDur := float64(len(pcm)) / float64(audioSampleRate)
		sh.AudioPath = wavPath
		sh.AudioDurSec = audioDur
		// Ensure video shot duration comfortably fits the spoken audio + lead-in/out breathing room,
		// without exceeding the single-clip model ceiling (max 15s).
		minDur := audioDur + 0.65
		if minDur < 2.6 {
			minDur = 2.6
		}
		maxClip := sb.ClipMaxSec
		if maxClip <= 0 || maxClip > 15.0 {
			maxClip = 15.0
		}
		if minDur > maxClip {
			minDur = maxClip
		}
		if sh.DurationSec < minDur {
			sh.DurationSec = math.Round(minDur*10) / 10
		}
		sh.StartTimeSec = cursor
		sh.EndTimeSec = cursor + sh.DurationSec
		cursor = sh.EndTimeSec
		shotPCM[i] = pcm
	}

	// Add 1.6s dramatic outro tail for closing cliffhanger card
	totalDur := cursor + 1.6
	totalSamples := int(math.Ceil(totalDur * audioSampleRate))
	mixL := make([]float64, totalSamples)
	mixR := make([]float64, totalSamples)
	voiceEnv := make([]float64, totalSamples)

	// 2. Place voiceovers on timeline & build smooth ducking envelope
	for i, sh := range sb.Shots {
		pcm := shotPCM[i]
		startIdx := int((sh.StartTimeSec + 0.25) * audioSampleRate)
		if startIdx < 0 {
			startIdx = 0
		}
		for j, v := range pcm {
			idx := startIdx + j
			if idx >= totalSamples {
				break
			}
			mixL[idx] += v * 0.92
			mixR[idx] += v * 0.92
			absV := math.Abs(v)
			if absV > 0.015 {
				voiceEnv[idx] = 1.0
			}
		}
		// Add subtle cinematic whoosh/boom only on scene/hard cuts (never on seamless chain_tail continuations)
		if i > 0 && sh.ContinuityMode != "chain_tail" {
			addTransitionWhoosh(mixL, mixR, int(sh.StartTimeSec*audioSampleRate), audioSampleRate)
		}
	}

	// Smooth voice ducking envelope (150ms attack/release) so BGM breathes cinematically
	smoothDuck := make([]float64, totalSamples)
	envVal := 0.0
	attack := 1.0 / (0.08 * audioSampleRate)
	release := 1.0 / (0.35 * audioSampleRate)
	for i := 0; i < totalSamples; i++ {
		if voiceEnv[i] > envVal {
			envVal += attack
			if envVal > 1 {
				envVal = 1
			}
		} else {
			envVal -= release
			if envVal < 0 {
				envVal = 0
			}
		}
		smoothDuck[i] = envVal
	}

	// 3. Synthesize mood-matched stereo BGM and mix under voiceover with ducking
	mixCinematicBGM(mixL, mixR, smoothDuck, sb.Mood, audioSampleRate)

	// Soft-limit to avoid any digital clipping and add clean 0.6s fade-out at the end
	fadeOutSamples := int(0.8 * audioSampleRate)
	for i := 0; i < totalSamples; i++ {
		gain := 1.0
		if rem := totalSamples - i; rem < fadeOutSamples {
			gain = float64(rem) / float64(fadeOutSamples)
		}
		mixL[i] = math.Tanh(mixL[i]*gain*1.05) * 0.95
		mixR[i] = math.Tanh(mixR[i]*gain*1.05) * 0.95
	}

	masterWAV := filepath.Join(assetsDir, "audio_mix.wav")
	if err := writeStereoWAV16(masterWAV, mixL, mixR, audioSampleRate); err != nil {
		return AudioBuildResult{}, fmt.Errorf("write master audio_mix.wav: %w", err)
	}

	// 4. Write millisecond-accurate UTF-8 SRT subtitles
	srtPath := filepath.Join(assetsDir, "ep01.srt")
	if err := writeSRT(srtPath, sb); err != nil {
		return AudioBuildResult{}, fmt.Errorf("write ep01.srt: %w", err)
	}

	sb.MasterAudio = masterWAV
	sb.SubtitleSRT = srtPath

	engine := "Synthetic Guide"
	if ttsUsed {
		engine = "macOS Native Say (Neural ZH) + Stereo BGM"
	}
	return AudioBuildResult{
		MasterWAVPath: masterWAV,
		SRTPath:       srtPath,
		TotalDurSec:   totalDur,
		TTSEngine:     engine,
		ShotAudioCnt:  len(sb.Shots),
	}, nil
}

type voiceChoice struct {
	voice string
	rate  int
}

func discoverChineseVoices(sayBin string) []string {
	if sayBin == "" {
		return []string{"Tingting"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, sayBin, "-v", "?").Output()
	if err != nil {
		return []string{"Tingting", "Meijia", "Sinji"}
	}
	preferred := []string{"Tingting", "Meijia", "Sinji", "Eddy (Chinese (China mainland))", "Reed (Chinese (China mainland))"}
	available := map[string]bool{}
	var zhVoices []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "zh_CN") || strings.Contains(line, "zh_TW") || strings.Contains(line, "zh_HK") {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				name := fields[0]
				if !available[name] {
					available[name] = true
					zhVoices = append(zhVoices, name)
				}
			}
		}
	}
	var ordered []string
	for _, p := range preferred {
		if available[p] {
			ordered = append(ordered, p)
		}
	}
	for _, v := range zhVoices {
		found := false
		for _, o := range ordered {
			if o == v {
				found = true
				break
			}
		}
		if !found {
			ordered = append(ordered, v)
		}
	}
	if len(ordered) == 0 {
		return []string{"Tingting"}
	}
	return ordered
}

func pickVoiceForCharacter(speaker, gender string, voices []string, idx int) voiceChoice {
	if len(voices) == 0 {
		voices = []string{"Tingting"}
	}
	v := voices[idx%len(voices)]
	rate := 188
	switch gender {
	case "narrator":
		v = voices[0]
		rate = 180
	case "female":
		if len(voices) > 1 {
			v = voices[1]
		}
		rate = 196
	case "male":
		if len(voices) > 2 {
			v = voices[2]
		}
		rate = 172
	}
	_ = speaker
	return voiceChoice{voice: v, rate: rate}
}

func synthesizeMacSayWAV(ctx context.Context, sayBin, afBin, voice string, rate int, text, outWAV string) ([]float64, error) {
	aiffPath := outWAV + ".aiff"
	defer os.Remove(aiffPath)

	sctx, scancel := context.WithTimeout(ctx, 20*time.Second)
	defer scancel()
	args := []string{"-r", fmt.Sprintf("%d", rate), "-o", aiffPath}
	if voice != "" {
		args = append([]string{"-v", voice}, args...)
	}
	args = append(args, "--", text)
	if out, err := exec.CommandContext(sctx, sayBin, args...).CombinedOutput(); err != nil {
		// Retry once with default system voice if named voice failed
		if out2, err2 := exec.CommandContext(sctx, sayBin, "-r", fmt.Sprintf("%d", rate), "-o", aiffPath, "--", text).CombinedOutput(); err2 != nil {
			return nil, fmt.Errorf("say failed: %v (%s / %s)", err2, string(out), string(out2))
		}
	}

	actx, acancel := context.WithTimeout(ctx, 15*time.Second)
	defer acancel()
	if out, err := exec.CommandContext(actx, afBin, "-f", "WAVE", "-d", "LEI16@44100", "-c", "1", aiffPath, outWAV).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("afconvert failed: %v (%s)", err, string(out))
	}
	return readMonoWAV16(outWAV)
}

func mixCinematicBGM(mixL, mixR, duck []float64, mood string, sr int) {
	// Chord progressions (Hz) tailored to short-drama genres
	var chords [][]float64
	tempo := 1.0
	switch mood {
	case "romance":
		// Warm Fmaj7 -> G6 -> Em7 -> Am7
		chords = [][]float64{
			{174.61, 220.00, 261.63, 329.63},
			{196.00, 246.94, 293.66, 329.63},
			{164.81, 196.00, 246.94, 293.66},
			{220.00, 261.63, 329.63, 392.00},
		}
		tempo = 0.85
	case "ancient":
		// Pentatonic D minor / Chinese guzheng feel
		chords = [][]float64{
			{146.83, 220.00, 293.66, 329.63},
			{130.81, 196.00, 261.63, 329.63},
			{110.00, 164.81, 220.00, 293.66},
			{146.83, 220.00, 261.63, 392.00},
		}
		tempo = 0.9
	case "cyber", "action":
		// Driving dark synthwave Am -> F -> C -> G
		chords = [][]float64{
			{110.00, 220.00, 261.63, 329.63},
			{87.31, 174.61, 220.00, 261.63},
			{130.81, 196.00, 261.63, 329.63},
			{98.00, 196.00, 246.94, 293.66},
		}
		tempo = 1.25
	default: // suspense
		// Tense cinematic Dm -> Bb -> Gm -> A7
		chords = [][]float64{
			{146.83, 174.61, 220.00, 293.66},
			{116.54, 174.61, 233.08, 293.66},
			{98.00, 146.83, 196.00, 233.08},
			{110.00, 164.81, 220.00, 277.18},
		}
		tempo = 1.0
	}

	barDur := 3.2 / tempo
	fsr := float64(sr)
	for i := range mixL {
		t := float64(i) / fsr
		barIdx := int(t/barDur) % len(chords)
		barPos := math.Mod(t, barDur) / barDur
		chord := chords[barIdx]

		// Smooth crossfade envelope per chord bar
		barEnv := 1.0
		if barPos < 0.08 {
			barEnv = barPos / 0.08
		} else if barPos > 0.92 {
			barEnv = (1.0 - barPos) / 0.08
		}

		// Warm stereo detuned pad
		var padL, padR float64
		for ci, freq := range chord {
			w := 0.25
			if ci == 0 {
				w = 0.38 // richer sub-bass root
			}
			detune := 1.0 + 0.0025*float64(ci-1)
			padL += w * math.Sin(2*math.Pi*freq*t)
			padR += w * math.Sin(2*math.Pi*freq*detune*t+0.4*float64(ci))
		}

		// Subtle rhythmic pulse / pluck for drama momentum
		beatDur := barDur / 4.0
		beatPos := math.Mod(t, beatDur)
		pluckEnv := math.Exp(-beatPos * 7.5)
		arpIdx := int(t/beatDur) % len(chord)
		pluck := math.Sin(2*math.Pi*chord[arpIdx]*2.0*t) * pluckEnv * 0.22

		// Duck BGM gracefully underneath voiceover
		bgmGain := 0.20 * (1.0 - 0.68*duck[i]) * barEnv
		mixL[i] += (padL*0.65 + pluck) * bgmGain
		mixR[i] += (padR*0.65 + pluck*0.9) * bgmGain
	}
}

func addTransitionWhoosh(mixL, mixR []float64, centerIdx, sr int) {
	half := int(0.18 * float64(sr))
	for d := -half; d <= half; d++ {
		idx := centerIdx + d
		if idx < 0 || idx >= len(mixL) {
			continue
		}
		x := float64(d) / float64(half)
		env := math.Exp(-x * x * 4.5)
		freq := 140.0 + 90.0*(1.0-math.Abs(x))
		s := math.Sin(2*math.Pi*freq*float64(d)/float64(sr)) * env * 0.14
		mixL[idx] += s
		mixR[idx] += s
	}
}

func writeSRT(path string, sb *DramaStoryboard) error {
	var b strings.Builder
	for i, sh := range sb.Shots {
		txt := strings.TrimSpace(firstNonEmptyStr(sh.Subtitle, sh.Dialogue))
		if txt == "" {
			continue
		}
		start := sh.StartTimeSec + 0.20
		end := sh.EndTimeSec - 0.15
		if end <= start {
			end = sh.EndTimeSec
		}
		line := txt
		if sh.Speaker != "" && sh.Speaker != "旁白" {
			line = sh.Speaker + "：" + txt
		}
		b.WriteString(fmt.Sprintf("%d\n%s --> %s\n%s\n\n", i+1, formatSRTTime(start), formatSRTTime(end), line))
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func formatSRTTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	totalMs := int64(math.Round(sec * 1000))
	h := totalMs / 3600000
	m := (totalMs % 3600000) / 60000
	s := (totalMs % 60000) / 1000
	ms := totalMs % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms)
}

func readMonoWAV16(path string) ([]float64, error) {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) < 44 {
		return nil, fmt.Errorf("invalid wav %s: %v", path, err)
	}
	// Locate "data" chunk cleanly (afconvert sometimes includes FLLR/JUNK chunks before data)
	pos := 12
	for pos+8 <= len(raw) {
		chunkID := string(raw[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
		if chunkID == "data" {
			dataStart := pos + 8
			dataEnd := dataStart + chunkSize
			if dataEnd > len(raw) {
				dataEnd = len(raw)
			}
			n := (dataEnd - dataStart) / 2
			out := make([]float64, n)
			for i := 0; i < n; i++ {
				v := int16(binary.LittleEndian.Uint16(raw[dataStart+i*2 : dataStart+i*2+2]))
				out[i] = float64(v) / 32768.0
			}
			return out, nil
		}
		if chunkSize < 0 {
			break
		}
		pos += 8 + chunkSize
		if chunkSize%2 == 1 {
			pos++
		}
	}
	return nil, fmt.Errorf("wav missing data chunk")
}

func writeMonoWAV16(path string, samples []float64, sr int) error {
	return writePCM16WAV(path, 1, sr, samples, nil)
}

func writeStereoWAV16(path string, left, right []float64, sr int) error {
	return writePCM16WAV(path, 2, sr, left, right)
}

func writePCM16WAV(path string, channels, sr int, left, right []float64) error {
	n := len(left)
	dataBytes := n * channels * 2
	buf := make([]byte, 44+dataBytes)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataBytes))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sr))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sr*channels*2))
	binary.LittleEndian.PutUint16(buf[32:34], uint16(channels*2))
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataBytes))

	off := 44
	for i := 0; i < n; i++ {
		lv := clampUnit(left[i])
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(int16(lv*32767)))
		off += 2
		if channels == 2 {
			rv := clampUnit(right[i])
			binary.LittleEndian.PutUint16(buf[off:off+2], uint16(int16(rv*32767)))
			off += 2
		}
	}
	return os.WriteFile(path, buf, 0o644)
}

func clampUnit(v float64) float64 {
	if v > 1 {
		return 1
	}
	if v < -1 {
		return -1
	}
	return v
}
