//go:build !darwin

package computeruse

import (
	"context"
	"errors"
)

var errUnsupportedOS = errors.New("Computer Use is currently supported on macOS only")

func NewDefaultBackend() Backend { return &stubBackend{} }

func OpenSystemSettings(_ string) error { return errUnsupportedOS }

type stubBackend struct{}

func (*stubBackend) Permissions(context.Context, bool) (Permissions, error) {
	return Permissions{Error: errUnsupportedOS.Error()}, errUnsupportedOS
}
func (*stubBackend) Frontmost(context.Context) (FrontmostInfo, error)         { return FrontmostInfo{}, errUnsupportedOS }
func (*stubBackend) Screenshot(context.Context, int) (ScreenshotResult, error) { return ScreenshotResult{}, errUnsupportedOS }
func (*stubBackend) UITree(context.Context, int, int) (UITreeResult, error)    { return UITreeResult{}, errUnsupportedOS }
func (*stubBackend) Click(context.Context, ClickRequest) error                 { return errUnsupportedOS }
func (*stubBackend) TypeText(context.Context, string) error                    { return errUnsupportedOS }
func (*stubBackend) Key(context.Context, string) error                         { return errUnsupportedOS }
func (*stubBackend) Scroll(context.Context, ScrollRequest) error               { return errUnsupportedOS }
func (*stubBackend) ListApps(context.Context) ([]AppInfo, error)               { return nil, errUnsupportedOS }
func (*stubBackend) OpenApp(context.Context, string) (AppInfo, error)          { return AppInfo{}, errUnsupportedOS }
func (*stubBackend) Abort() error                                              { return nil }
