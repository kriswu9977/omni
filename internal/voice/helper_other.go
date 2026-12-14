//go:build !darwin

package voice

import (
	"context"
	"errors"
)

// NewDefaultBackend returns an unsupported stub on non-macOS platforms.
func NewDefaultBackend() Backend {
	return &stubBackend{}
}

type stubBackend struct{}

func (s *stubBackend) StartListening(_ context.Context, _ ListenOptions, _ func(Event)) error {
	return errors.New("native voice input is currently supported on macOS only")
}

func (s *stubBackend) StopListening() error { return nil }

func (s *stubBackend) Speak(_ context.Context, _ SpeakOptions) error {
	return errors.New("native voice synthesis is currently supported on macOS only")
}

func (s *stubBackend) StopSpeaking() error { return nil }

func (s *stubBackend) CheckPermissions(_ context.Context, _ bool) (Permissions, error) {
	return Permissions{Microphone: "unknown", Speech: "unknown", HelperReady: false, Error: "macOS only"}, nil
}

func (s *stubBackend) OpenPermissionSettings(_ string) error { return nil }

func (s *stubBackend) Close() error { return nil }
