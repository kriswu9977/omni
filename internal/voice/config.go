package voice

import (
	"os"
	"strings"

	"omni/internal/store"
)

// DefaultConfig returns sensible macOS-first defaults (zero external API keys required).
func DefaultConfig() Config {
	return Config{
		Engine:        EngineNative,
		Locale:        "zh-CN",
		AutoSpeak:     true,
		SilenceMs:     1500,
		VoiceName:     "",
		SpeechRate:    195,
		CloudBaseURL:  "https://api.openai.com/v1",
		CloudSTTModel: "whisper-1",
		CloudTTSModel: "tts-1",
		CloudTTSVoice: "alloy",
	}
}

// Normalize ensures all config fields have valid bounded values.
func (c Config) Normalize() Config {
	def := DefaultConfig()
	if c.Engine != EngineNative && c.Engine != EngineCloud {
		c.Engine = def.Engine
	}
	c.Locale = strings.TrimSpace(c.Locale)
	if c.Locale == "" {
		c.Locale = def.Locale
	}
	if c.SilenceMs < 600 || c.SilenceMs > 6000 {
		c.SilenceMs = def.SilenceMs
	}
	if c.SpeechRate < 110 || c.SpeechRate > 340 {
		c.SpeechRate = def.SpeechRate
	}
	c.CloudBaseURL = strings.TrimRight(strings.TrimSpace(c.CloudBaseURL), "/")
	if c.CloudBaseURL == "" {
		c.CloudBaseURL = def.CloudBaseURL
	}
	c.CloudSTTModel = strings.TrimSpace(c.CloudSTTModel)
	if c.CloudSTTModel == "" {
		c.CloudSTTModel = def.CloudSTTModel
	}
	c.CloudTTSModel = strings.TrimSpace(c.CloudTTSModel)
	if c.CloudTTSModel == "" {
		c.CloudTTSModel = def.CloudTTSModel
	}
	c.CloudTTSVoice = strings.TrimSpace(c.CloudTTSVoice)
	if c.CloudTTSVoice == "" {
		c.CloudTTSVoice = def.CloudTTSVoice
	}
	return c
}

// LoadConfig loads ~/.omni/voice.json or falls back to DefaultConfig.
func LoadConfig() Config {
	cfg := DefaultConfig()
	if err := store.ReadJSON(store.VoicePath(), &cfg); err != nil {
		if os.IsNotExist(err) {
			return cfg
		}
		return cfg
	}
	return cfg.Normalize()
}

// SaveConfig atomically persists cfg to ~/.omni/voice.json.
func SaveConfig(cfg Config) error {
	return store.WriteJSONAtomic(store.VoicePath(), cfg.Normalize())
}
