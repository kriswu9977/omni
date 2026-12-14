package dock

import "omni/internal/store"

// Side identifies where an IDE tool window is docked (F-LY-02, §4.5).
type Side string

const (
	SideMain   Side = "main"
	SideBottom Side = "bottom"
	SideRight  Side = "side"
	SideFloat  Side = "float"
)

// ToolID identifies one of the 9 IDE tool windows.
type ToolID string

const (
	ToolEditor   ToolID = "editor"
	ToolChanges  ToolID = "changes"
	ToolGit      ToolID = "git"
	ToolRun      ToolID = "run"
	ToolDebug    ToolID = "debug"
	ToolDatabase ToolID = "database"
	ToolSSH      ToolID = "ssh"
	ToolHTTP     ToolID = "http"
	ToolFind     ToolID = "find"
	ToolTerminal ToolID = "terminal"
)

// ToolMeta describes each tool window's label, Lucide icon, and shortcut.
type ToolMeta struct {
	ID       ToolID
	Title    string
	Icon     string
	Shortcut string
	Fixed    bool // editor stays in SideMain
}

var Tools = []ToolMeta{
	{ID: ToolEditor, Title: "项目 / 编辑器", Icon: "folder-tree", Shortcut: "⌘1", Fixed: true},
	{ID: ToolChanges, Title: "变更 / 审查", Icon: "git-compare", Shortcut: "⌘0"},
	{ID: ToolDatabase, Title: "数据库", Icon: "database", Shortcut: "⌘7"},
	{ID: ToolHTTP, Title: "HTTP 客户端", Icon: "globe", Shortcut: "⌘8"},
	{ID: ToolGit, Title: "Git", Icon: "git-branch", Shortcut: "⌘9"},
	{ID: ToolRun, Title: "运行", Icon: "play", Shortcut: "⌘4"},
	{ID: ToolDebug, Title: "调试", Icon: "bug", Shortcut: "⌘5"},
	{ID: ToolSSH, Title: "SSH 远程主机", Icon: "server", Shortcut: "⌘6"},
	{ID: ToolFind, Title: "查找", Icon: "search-code", Shortcut: "⌘3"},
	{ID: ToolTerminal, Title: "终端", Icon: "square-terminal", Shortcut: "⌥F12"},
}

func Meta(id ToolID) ToolMeta {
	for _, t := range Tools {
		if t.ID == id {
			return t
		}
	}
	return ToolMeta{ID: id, Title: string(id), Icon: "square"}
}

// Rect represents a floating tool window geometry.
type Rect struct {
	X, Y, W, H float32
}

// Size represents window dimensions in DIPs.
type Size struct {
	W, H float32
}

// Layout is the persistent dock & chrome layout model (§4.5, ~/.omni/layout.json).
type Layout struct {
	Version        int                `json:"version"`
	IDEDisabled    bool               `json:"ideDisabled,omitempty"`
	DisabledTools  map[ToolID]bool    `json:"disabledTools,omitempty"`
	AgentCollapsed bool               `json:"agentCollapsed"`
	SidebarHidden  bool               `json:"sidebarHidden"`
	IDEHidden      bool               `json:"ideHidden"`
	Docks          map[Side][]ToolID  `json:"docks"`
	Active         map[Side]ToolID    `json:"active"`
	Hidden         map[Side]bool      `json:"hidden"`
	Floating       map[ToolID]Rect    `json:"floating,omitempty"`
	FloatOpen      map[ToolID]bool    `json:"floatOpen,omitempty"`
	Maximized      ToolID             `json:"maximized,omitempty"`
	LastMain       ToolID             `json:"lastMain,omitempty"`
	LastBottom     ToolID             `json:"lastBottom,omitempty"`
	Sizes          map[string]float32 `json:"sizes"`
	Touched        map[string]bool    `json:"touched"`
	Theme          string             `json:"theme"`        // "dark" | "light"
	Accent         string             `json:"accent"`       // hex
	DiffMode       string             `json:"diffMode"`     // "unified" | "split"
	DebugArrange   string             `json:"debugArrange"` // "auto" | "h" | "v"
}

// DefaultLayout returns the exact prototype initial layout.
func DefaultLayout() Layout {
	return Layout{
		Version:        1,
		IDEDisabled:    false,
		DisabledTools:  map[ToolID]bool{},
		AgentCollapsed: false,
		SidebarHidden:  false,
		IDEHidden:      false,
		Docks: map[Side][]ToolID{
			SideMain:   {ToolEditor, ToolChanges, ToolDatabase, ToolHTTP},
			SideBottom: {ToolGit, ToolRun, ToolDebug, ToolSSH, ToolFind, ToolTerminal},
			SideRight:  {},
			SideFloat:  {},
		},
		Active: map[Side]ToolID{
			SideMain:   ToolEditor,
			SideBottom: "",
			SideRight:  "",
		},
		Hidden:    map[Side]bool{},
		Floating:  map[ToolID]Rect{},
		FloatOpen: map[ToolID]bool{},
		Sizes: map[string]float32{
			"ide.width":   580,
			"dock.bottom": 280,
			"dock.right":  360,
		},
		Touched:      map[string]bool{},
		Theme:        "dark",
		Accent:       "#6f8cff",
		DiffMode:     "split",
		DebugArrange: "auto",
	}
}

// Load reads ~/.omni/layout.json or falls back to DefaultLayout.
func Load() Layout {
	l := DefaultLayout()
	_ = store.ReadJSON(store.LayoutPath(), &l)
	if l.Docks == nil {
		return DefaultLayout()
	}
	if l.Active == nil {
		l.Active = map[Side]ToolID{SideMain: ToolEditor}
	}
	if l.Hidden == nil {
		l.Hidden = map[Side]bool{}
	}
	if l.Sizes == nil {
		l.Sizes = DefaultLayout().Sizes
	}
	if l.Touched == nil {
		l.Touched = map[string]bool{}
	}
	if l.Floating == nil {
		l.Floating = map[ToolID]Rect{}
	}
	if l.FloatOpen == nil {
		l.FloatOpen = map[ToolID]bool{}
	}
	if l.DisabledTools == nil {
		l.DisabledTools = map[ToolID]bool{}
	}
	if l.IDEDisabled {
		l.AgentCollapsed = false
		if l.Active[SideMain] != "" && !l.IsToolEnabled(l.Active[SideMain]) {
			l.Active[SideMain] = ToolEditor
		}
		if !l.IsToolEnabled(l.Active[SideBottom]) {
			l.Active[SideBottom] = ""
		}
		if !l.IsToolEnabled(l.Active[SideRight]) {
			l.Active[SideRight] = ""
		}
		if !l.IsToolEnabled(l.Maximized) {
			l.Maximized = ""
		}
		for id := range l.FloatOpen {
			if !l.IsToolEnabled(id) {
				l.FloatOpen[id] = false
			}
		}
	}
	if l.IDEHidden && l.AgentCollapsed {
		l.AgentCollapsed = false
	}
	// Ensure newly added ToolRun exists in persisted layouts.
	hasRun := false
	for _, list := range l.Docks {
		for _, id := range list {
			if id == ToolRun {
				hasRun = true
				break
			}
		}
	}
	if !hasRun {
		bottom := l.Docks[SideBottom]
		inserted := false
		out := make([]ToolID, 0, len(bottom)+1)
		for _, id := range bottom {
			if id == ToolDebug && !inserted {
				out = append(out, ToolRun)
				inserted = true
			}
			out = append(out, id)
		}
		if !inserted {
			out = append(out, ToolRun)
		}
		l.Docks[SideBottom] = out
	}
	return l
}

// Save atomically persists Layout to ~/.omni/layout.json.
func (l Layout) Save() error {
	return store.WriteJSONAtomic(store.LayoutPath(), l)
}

// SideOf returns which dock currently owns tool.
func (l *Layout) SideOf(id ToolID) Side {
	for s, list := range l.Docks {
		for _, item := range list {
			if item == id {
				return s
			}
		}
	}
	return SideMain
}

// IsToolEnabled reports whether tool id is enabled (both globally and individually).
// When the IDE module is disabled, heavy IDE tools (Debug, Run, Terminal, Database, HTTP, SSH, Find)
// are all turned off, while ToolEditor (Project File Tree & Viewer), ToolChanges (Git Diff/Commit),
// and ToolGit (Git Log/Branches) remain enabled.
func (l *Layout) IsToolEnabled(id ToolID) bool {
	if l == nil {
		return false
	}
	if l.IDEDisabled {
		return id == ToolEditor || id == ToolChanges || id == ToolGit
	}
	if l.DisabledTools != nil && l.DisabledTools[id] {
		return false
	}
	return true
}

// HasAnyEnabledTool reports whether at least one IDE tool window is currently enabled.
func (l *Layout) HasAnyEnabledTool() bool {
	if l == nil {
		return false
	}
	for _, t := range Tools {
		if l.IsToolEnabled(t.ID) {
			return true
		}
	}
	return false
}

// SetIDEDisabled toggles the IDE module on or off.
// When disabled, Debug/Run/Terminal/Database/HTTP/SSH/Find are closed and disabled,
// while preserving the Project Directory Tree, File Content Viewer, and Git (Changes + Log).
func (l *Layout) SetIDEDisabled(disabled bool) {
	l.IDEDisabled = disabled
	if disabled {
		l.AgentCollapsed = false
		l.IDEHidden = false
		if !l.IsToolEnabled(l.Active[SideMain]) {
			l.Active[SideMain] = ToolEditor
		}
		if !l.IsToolEnabled(l.Active[SideBottom]) {
			l.Active[SideBottom] = ""
		}
		if !l.IsToolEnabled(l.Active[SideRight]) {
			l.Active[SideRight] = ""
		}
		if !l.IsToolEnabled(l.Maximized) {
			l.Maximized = ""
		}
		for id := range l.FloatOpen {
			if !l.IsToolEnabled(id) {
				l.FloatOpen[id] = false
			}
		}
		return
	}
	l.IDEHidden = false
	if cur := l.Active[SideMain]; cur == "" || !l.IsToolEnabled(cur) {
		l.Active[SideMain] = l.firstEnabledInSide(SideMain)
	}
}

// SetToolEnabled enables or disables an individual IDE tool window.
func (l *Layout) SetToolEnabled(id ToolID, enabled bool) {
	if l.DisabledTools == nil {
		l.DisabledTools = map[ToolID]bool{}
	}
	if enabled {
		delete(l.DisabledTools, id)
		if !l.IDEDisabled && l.SideOf(id) == SideMain && l.Active[SideMain] == "" {
			l.Active[SideMain] = id
		}
		return
	}
	l.DisabledTools[id] = true
	if l.Maximized == id {
		l.Maximized = ""
	}
	if l.FloatOpen != nil {
		l.FloatOpen[id] = false
	}
	side := l.SideOf(id)
	if l.Active[side] == id {
		if side == SideMain {
			l.Active[SideMain] = l.firstEnabledInSide(SideMain)
		} else {
			l.Active[side] = ""
		}
	}
}

func (l *Layout) firstEnabledInSide(side Side) ToolID {
	for _, tid := range l.Docks[side] {
		if l.IsToolEnabled(tid) {
			return tid
		}
	}
	return ""
}

// ActiveTool returns the active, visible, enabled tool in side, or "".
func (l *Layout) ActiveTool(side Side) ToolID {
	if l == nil || side == SideFloat {
		return ""
	}
	id := l.Active[side]
	if id == "" || l.Hidden[side] || !l.IsToolEnabled(id) {
		return ""
	}
	return id
}

// DockedOpenCount returns how many docked areas (SideMain, SideBottom, SideRight) currently have an active visible tool.
func (l *Layout) DockedOpenCount() int {
	if l == nil {
		return 0
	}
	n := 0
	if l.ActiveTool(SideMain) != "" {
		n++
	}
	if l.ActiveTool(SideBottom) != "" {
		n++
	}
	if l.ActiveTool(SideRight) != "" {
		n++
	}
	return n
}

// HasAnyDockedOpen reports whether at least one docked (non-floating) tool window is active.
func (l *Layout) HasAnyDockedOpen() bool {
	if l == nil {
		return false
	}
	if l.DockedOpenCount() > 0 {
		return true
	}
	return l.Maximized != "" && l.IsToolEnabled(l.Maximized) && l.SideOf(l.Maximized) != SideFloat
}

// IsToolVisible reports whether tool id is currently rendered on screen.
func (l *Layout) IsToolVisible(id ToolID) bool {
	if l == nil || !l.IsToolEnabled(id) {
		return false
	}
	side := l.SideOf(id)
	if side == SideFloat {
		return l.FloatOpen != nil && l.FloatOpen[id]
	}
	if l.IDEHidden {
		return false
	}
	if l.Maximized != "" && l.IsToolEnabled(l.Maximized) {
		return l.Maximized == id
	}
	return l.ActiveTool(side) == id
}

// PreferredBottomTool returns the best bottom-dock tool to open when toggling the bottom dock on.
func (l *Layout) PreferredBottomTool() ToolID {
	if l == nil {
		return ""
	}
	if l.LastBottom != "" && l.IsToolEnabled(l.LastBottom) && l.SideOf(l.LastBottom) == SideBottom {
		return l.LastBottom
	}
	if l.IsToolEnabled(ToolTerminal) && l.SideOf(ToolTerminal) == SideBottom {
		return ToolTerminal
	}
	return l.firstEnabledInSide(SideBottom)
}

// SetIDEHidden shows or hides the docked right IDE pane while preserving layout invariants
// (never collapsing Agent and hiding IDE at the same time; restoring a tool when unhiding an empty dock).
func (l *Layout) SetIDEHidden(hidden bool) {
	if l == nil {
		return
	}
	if hidden {
		l.IDEHidden = true
		l.Maximized = ""
		l.AgentCollapsed = false
		return
	}
	l.IDEHidden = false
	if !l.HasAnyDockedOpen() {
		target := l.LastMain
		if target == "" || !l.IsToolEnabled(target) || l.SideOf(target) != SideMain {
			target = l.firstEnabledInSide(SideMain)
		}
		if target == "" {
			target = l.PreferredBottomTool()
		}
		if target == "" {
			target = l.firstEnabledInSide(SideRight)
		}
		if target != "" {
			side := l.SideOf(target)
			if l.Active == nil {
				l.Active = map[Side]ToolID{}
			}
			if l.Hidden == nil {
				l.Hidden = map[Side]bool{}
			}
			l.Active[side] = target
			l.Hidden[side] = false
		}
	}
}

// SetAgentCollapsed collapses or expands the Agent pane, ensuring the IDE pane is open when collapsed.
func (l *Layout) SetAgentCollapsed(collapsed bool) {
	if l == nil {
		return
	}
	if l.IDEDisabled || !l.HasAnyEnabledTool() {
		l.AgentCollapsed = false
		return
	}
	if collapsed {
		l.AgentCollapsed = true
		if l.IDEHidden || !l.HasAnyDockedOpen() {
			l.SetIDEHidden(false)
		}
		return
	}
	l.AgentCollapsed = false
}

// HideTool closes tool id in its dock. If no docked tools remain open, collapses the right IDE pane.
func (l *Layout) HideTool(id ToolID) {
	if l == nil || id == "" {
		return
	}
	if l.Maximized == id {
		l.Maximized = ""
	}
	side := l.SideOf(id)
	if side == SideFloat {
		if l.FloatOpen != nil {
			l.FloatOpen[id] = false
		}
		return
	}
	if l.Active[side] == id {
		if side == SideMain {
			l.LastMain = id
		} else if side == SideBottom {
			l.LastBottom = id
		}
		l.Active[side] = ""
	}
	if !l.HasAnyDockedOpen() {
		l.SetIDEHidden(true)
	}
}

// Activate opens or focuses a tool window in its current dock.
// When toggleIfActive is true and id is currently visible on screen, it closes id
// (collapsing the entire right IDE pane automatically when no docked tools remain open).
func (l *Layout) Activate(id ToolID, toggleIfActive bool) {
	if !l.IsToolEnabled(id) {
		return
	}
	side := l.SideOf(id)
	if side == SideFloat {
		if l.FloatOpen == nil {
			l.FloatOpen = map[ToolID]bool{}
		}
		if toggleIfActive && l.FloatOpen[id] {
			l.FloatOpen[id] = false
		} else {
			l.FloatOpen[id] = true
			if _, ok := l.Floating[id]; !ok {
				l.Floating[id] = Rect{X: 160, Y: 90, W: 640, H: 420}
			}
		}
		return
	}
	// Check visibility BEFORE mutating IDEHidden so clicking a hidden tool always opens it.
	if toggleIfActive && l.IsToolVisible(id) {
		l.HideTool(id)
		return
	}
	if l.Maximized != "" && l.Maximized != id {
		l.Maximized = ""
	}
	if l.Active == nil {
		l.Active = map[Side]ToolID{}
	}
	if l.Hidden == nil {
		l.Hidden = map[Side]bool{}
	}
	l.IDEHidden = false
	l.Active[side] = id
	l.Hidden[side] = false
	if side == SideMain {
		l.LastMain = id
	} else if side == SideBottom {
		l.LastBottom = id
	}
}

// MoveTo moves a non-fixed tool window to targetSide.
func (l *Layout) MoveTo(id ToolID, target Side) {
	if id == ToolEditor {
		return
	}
	old := l.SideOf(id)
	if old == target {
		l.Activate(id, false)
		return
	}
	// Remove from old dock
	filtered := make([]ToolID, 0, len(l.Docks[old]))
	for _, x := range l.Docks[old] {
		if x != id {
			filtered = append(filtered, x)
		}
	}
	l.Docks[old] = filtered
	if l.Active[old] == id {
		if old == SideMain {
			l.Active[old] = l.firstEnabledInSide(SideMain)
		} else {
			l.Active[old] = ""
		}
	}
	if old == SideFloat && l.FloatOpen != nil {
		l.FloatOpen[id] = false
	}
	l.Docks[target] = append(l.Docks[target], id)
	l.Activate(id, false)
}

// ApplyPreset applies one of the 5 named layout presets from prototype/layout.js.
func (l *Layout) ApplyPreset(preset string) {
	l.Maximized = ""
	if preset == "reset" {
		*l = DefaultLayout()
		return
	}
	if l.IDEDisabled {
		l.AgentCollapsed = false
		if !l.IsToolEnabled(l.Active[SideMain]) {
			l.Active[SideMain] = ToolEditor
		}
		if !l.IsToolEnabled(l.Active[SideBottom]) {
			l.Active[SideBottom] = ""
		}
		if !l.IsToolEnabled(l.Active[SideRight]) {
			l.Active[SideRight] = ""
		}
		if preset == "focus" {
			l.SidebarHidden = false
			l.IDEHidden = true
		} else {
			l.IDEHidden = false
		}
		return
	}
	switch preset {
	case "agent": // Agent 优先
		l.AgentCollapsed = false
		l.SidebarHidden = false
		l.IDEHidden = false
		l.Sizes["ide.width"] = 460
		l.Active[SideMain] = l.firstEnabledInSide(SideMain)
		l.Active[SideBottom] = ""
		l.Active[SideRight] = ""
	case "balanced": // 均衡
		l.AgentCollapsed = false
		l.SidebarHidden = false
		l.IDEHidden = false
		l.Sizes["ide.width"] = 620
		l.Active[SideMain] = l.firstEnabledInSide(SideMain)
		if l.IsToolEnabled(ToolTerminal) {
			l.Active[SideBottom] = ToolTerminal
		} else {
			l.Active[SideBottom] = l.firstEnabledInSide(SideBottom)
		}
	case "ide": // IDE 优先
		l.AgentCollapsed = true
		l.IDEHidden = false
		l.Active[SideMain] = l.firstEnabledInSide(SideMain)
		if l.IsToolEnabled(ToolTerminal) {
			l.Active[SideBottom] = ToolTerminal
		} else {
			l.Active[SideBottom] = l.firstEnabledInSide(SideBottom)
		}
	case "debug": // 调试
		l.AgentCollapsed = false
		l.SidebarHidden = true
		l.IDEHidden = false
		l.Sizes["ide.width"] = 660
		l.Active[SideMain] = l.firstEnabledInSide(SideMain)
		if l.IsToolEnabled(ToolDebug) {
			l.Active[SideBottom] = ToolDebug
		} else {
			l.Active[SideBottom] = l.firstEnabledInSide(SideBottom)
		}
	case "focus": // 专注对话
		l.AgentCollapsed = false
		l.SidebarHidden = false
		l.IDEHidden = true
	}
}

// Computed holds the per-frame resolved dimensions without mutating saved Sizes (§4.5).
type Computed struct {
	TitleH          float32
	StatusH         float32
	BodyH           float32
	StripeW         float32
	RailW           float32
	SidebarW        float32
	AgentW          float32
	IDEW            float32
	MainH           float32
	BottomH         float32
	RightW          float32
	RightH          float32
	RightBelowMain  bool // Rule ⑥: IDEW < 600 -> right dock stacks below main
	IconOnlyHeaders bool // Rule ③: tool width <= 520 -> icon-only header buttons
	HideHeaderSub   bool // tool width <= 470 -> hide .tw-sub
	CompactSearch   bool // win.W <= 1280 -> collapse search bar text
	StatusLevel     int  // Rule ⑤: 0=all, 1=(<=1280), 2=(<=1100)
	CompactCommit   bool // Rule ⑧: height <= 380 -> compact commit box
}

const (
	TitleBarHeight  float32 = 42
	StatusBarHeight float32 = 26
	ToolStripeWidth float32 = 42
	AgentRailWidth  float32 = 44
	AgentMinWidth   float32 = 340
	IDEMinWidth     float32 = 340
	MainMinHeight   float32 = 120
	MainMinWidth    float32 = 220
	BottomMinHeight float32 = 96
)

func clampf(v, lo, hi float32) float32 {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Resolve is the pure layout solver implementing technical-design.md §4.5 and PRD F-LY-03/08.
// It guarantees no overlapping sibling panes at 1000×545, 1280×800, 1440×900, and never overwrites l.Sizes.
func Resolve(win Size, l Layout) Computed {
	c := Computed{
		TitleH:  TitleBarHeight,
		StatusH: StatusBarHeight,
		StripeW: ToolStripeWidth,
	}
	if !l.HasAnyEnabledTool() {
		c.StripeW = 0
	}
	if win.W < 600 {
		win.W = 600
	}
	if win.H < 360 {
		win.H = 360
	}
	c.BodyH = win.H - c.TitleH - c.StatusH
	c.CompactSearch = win.W <= 1280
	switch {
	case win.W <= 1100:
		c.StatusLevel = 2
	case win.W <= 1280:
		c.StatusLevel = 1
	}

	hasMain := l.ActiveTool(SideMain) != ""
	hasBottom := l.ActiveTool(SideBottom) != ""
	hasRight := l.ActiveTool(SideRight) != ""
	hasMax := l.Maximized != "" && l.IsToolEnabled(l.Maximized) && l.SideOf(l.Maximized) != SideFloat
	ideHidden := l.IDEHidden || (!hasMain && !hasBottom && !hasRight && !hasMax)

	// Sidebar width: 268 (>1280), 232 (<=1280), 0 when collapsed or hidden.
	agentCollapsed := l.AgentCollapsed && !l.IDEDisabled && !ideHidden
	if !agentCollapsed && !l.SidebarHidden {
		if win.W <= 1280 {
			c.SidebarW = 232
		} else {
			c.SidebarW = 268
		}
	}
	if agentCollapsed {
		c.RailW = AgentRailWidth
	}

	avail := win.W - c.StripeW - c.RailW - c.SidebarW
	if avail < 200 {
		avail = 200
	}

	// Rule ①: Both Agent and IDE/File-Viewer can narrow to 340px (or share proportionally on ultra-narrow windows).
	switch {
	case ideHidden:
		c.AgentW = avail
		c.IDEW = 0
	case agentCollapsed:
		c.AgentW = 0
		c.IDEW = avail
	default:
		savedIDE := l.Sizes["ide.width"]
		if savedIDE <= 0 {
			savedIDE = clampf(win.W*0.41, 380, 780)
		}
		maxIDE := avail - AgentMinWidth
		if maxIDE < IDEMinWidth {
			// Very narrow window with sidebar open: split available space cleanly without overflow
			if c.SidebarW > 0 && avail < AgentMinWidth+IDEMinWidth {
				// Auto-shrink sidebar proportionally only in computed layout so IDE + Agent stay visible
				need := (AgentMinWidth + IDEMinWidth) - avail
				if c.SidebarW-need >= 180 {
					c.SidebarW -= need
				} else {
					c.SidebarW = 0
				}
				avail = win.W - c.StripeW - c.RailW - c.SidebarW
				maxIDE = avail - AgentMinWidth
			}
			if maxIDE < IDEMinWidth {
				c.IDEW = avail * 0.5
				c.AgentW = avail - c.IDEW
			} else {
				c.IDEW = clampf(savedIDE, IDEMinWidth, maxIDE)
				c.AgentW = avail - c.IDEW
			}
		} else {
			c.IDEW = clampf(savedIDE, IDEMinWidth, maxIDE)
			c.AgentW = avail - c.IDEW
		}
	}

	// IDE dock geometry
	if c.IDEW > 0 {
		ideH := c.BodyH
		switch {
		case !hasMain && !hasBottom && hasRight:
			c.RightW = c.IDEW
			c.RightH = ideH
		case !hasMain && hasBottom && !hasRight:
			c.BottomH = ideH
		default:
			// Rule ⑥: IDEW < 600 -> right dock moves below main
			c.RightBelowMain = hasRight && c.IDEW < 600

			if hasRight && !c.RightBelowMain {
				savedR := l.Sizes["dock.right"]
				if savedR <= 0 {
					savedR = 360
				}
				maxR := c.IDEW - MainMinWidth
				if c.IDEW-300 < maxR {
					maxR = c.IDEW - 300
				}
				c.RightW = clampf(savedR, 180, maxR)
			}

			if hasBottom {
				if !hasMain && !c.RightBelowMain {
					c.BottomH = ideH
				} else {
					b := l.Sizes["dock.bottom"]
					if !l.Touched["dock.bottom"] || b <= 0 {
						b = min(float32(320), ideH*0.42)
					}
					maxB := ideH - MainMinHeight
					if maxB < 0 {
						maxB = 0
					}
					c.BottomH = clampf(b, min(BottomMinHeight, maxB), maxB)
				}
			}

			remH := ideH - c.BottomH
			if hasMain {
				if c.RightBelowMain {
					c.RightH = clampf(remH*0.44, min(float32(120), remH-MainMinHeight), max(float32(0), remH-MainMinHeight))
					c.MainH = remH - c.RightH
				} else {
					c.MainH = remH
				}
			} else if c.RightBelowMain {
				c.RightH = remH
			}
		}

		mainW := c.IDEW
		if hasRight && !c.RightBelowMain && (hasMain || hasBottom) {
			mainW = c.IDEW - c.RightW
		}
		c.IconOnlyHeaders = mainW <= 520
		c.HideHeaderSub = mainW <= 470
		topH := c.MainH
		if topH <= 0 {
			topH = c.BottomH
		}
		if topH <= 0 {
			topH = c.RightH
		}
		c.CompactCommit = topH <= 380
	}

	return c
}
