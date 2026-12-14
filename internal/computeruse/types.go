package computeruse

import "context"

// Permissions reports macOS TCC permission status and native helper readiness.
type Permissions struct {
	ScreenRecording bool   `json:"screenRecording"`
	Accessibility   bool   `json:"accessibility"`
	HelperReady     bool   `json:"helperReady"`
	HelperPath      string `json:"helperPath,omitempty"`
	Error           string `json:"error,omitempty"`
}

// FrontmostInfo identifies the currently focused macOS application and window.
type FrontmostInfo struct {
	AppName     string `json:"appName"`
	BundleID    string `json:"bundleId"`
	PID         int    `json:"pid"`
	WindowTitle string `json:"windowTitle,omitempty"`
}

// AppInfo describes a running GUI macOS application.
type AppInfo struct {
	Name     string `json:"name"`
	BundleID string `json:"bundleId"`
	PID      int    `json:"pid"`
	Active   bool   `json:"active"`
}

// ScreenshotResult contains a captured desktop image and coordinate mapping metadata.
type ScreenshotResult struct {
	PNG           []byte  `json:"-"`
	Base64        string  `json:"base64,omitempty"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	LogicalWidth  float64 `json:"logicalWidth"`
	LogicalHeight float64 `json:"logicalHeight"`
	Scale         float64 `json:"scale"`
	AppName       string  `json:"appName,omitempty"`
	BundleID      string  `json:"bundleId,omitempty"`
	WindowTitle   string  `json:"windowTitle,omitempty"`
}

// UIElement is one node in the macOS Accessibility (AXUIElement) tree.
type UIElement struct {
	Role        string      `json:"role"`
	Subrole     string      `json:"subrole,omitempty"`
	Title       string      `json:"title,omitempty"`
	Description string      `json:"description,omitempty"`
	Value       string      `json:"value,omitempty"`
	X           float64     `json:"x"`
	Y           float64     `json:"y"`
	W           float64     `json:"w"`
	H           float64     `json:"h"`
	Enabled     bool        `json:"enabled,omitempty"`
	Children    []UIElement `json:"children,omitempty"`
}

// UITreeResult is the semantic accessibility snapshot of the frontmost window.
type UITreeResult struct {
	AppName     string      `json:"appName"`
	BundleID    string      `json:"bundleId"`
	WindowTitle string      `json:"windowTitle,omitempty"`
	Elements    []UIElement `json:"elements"`
	NodeCount   int         `json:"nodeCount"`
	Truncated   bool        `json:"truncated,omitempty"`
}

// ClickRequest describes a mouse action in logical screen coordinates.
type ClickRequest struct {
	Action string  `json:"action"` // "left" | "right" | "double" | "move" | "drag"
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	ToX    float64 `json:"toX,omitempty"`
	ToY    float64 `json:"toY,omitempty"`
}

// ScrollRequest describes a scroll wheel action at logical coordinates (X, Y).
type ScrollRequest struct {
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	DX int     `json:"dx"`
	DY int     `json:"dy"`
}

// Backend abstracts OS-level screen capture, accessibility, and HID injection
// so production uses the isolated macOS Swift helper while unit tests inject a mock.
type Backend interface {
	Permissions(ctx context.Context, prompt bool) (Permissions, error)
	Frontmost(ctx context.Context) (FrontmostInfo, error)
	Screenshot(ctx context.Context, maxDim int) (ScreenshotResult, error)
	UITree(ctx context.Context, maxDepth, maxNodes int) (UITreeResult, error)
	Click(ctx context.Context, req ClickRequest) error
	TypeText(ctx context.Context, text string) error
	Key(ctx context.Context, combo string) error
	Scroll(ctx context.Context, req ScrollRequest) error
	ListApps(ctx context.Context) ([]AppInfo, error)
	OpenApp(ctx context.Context, name string) (AppInfo, error)
	Abort() error
}
