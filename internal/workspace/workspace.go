package workspace

import (
	"sync"
	"time"
)

// ID uniquely identifies a project + working directory (e.g. "order-service@omni-wt-refund").
type ID string

// Kind distinguishes MainTree (local), Worktree, and Cloud workspaces.
type Kind string

const (
	KindLocal    Kind = "local"
	KindWorktree Kind = "worktree"
	KindCloud    Kind = "cloud"
)

// Tier represents language server resource tiering (F-WS-13/14).
type Tier string

const (
	TierCurrent Tier = "hot"
	TierWarm    Tier = "warm"
	TierDormant Tier = "cold"
)

// Pos is a file cursor location in navigation history.
type Pos struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

// IDEState holds per-workspace in-memory IDE state for ≤100ms workspace switching (F-WS-10).
type IDEState struct {
	OpenFiles   []string         `json:"openFiles"`
	PinnedFiles map[string]bool  `json:"pinnedFiles,omitempty"`
	ActiveFile  string           `json:"activeFile"`
	CursorLine  int              `json:"cursorLine"`
	CursorCol   int              `json:"cursorCol"`
	OpenDirs    map[string]bool  `json:"openDirs,omitempty"`
	Breakpoints map[string][]int `json:"breakpoints,omitempty"`
	NavHistory  []Pos            `json:"navHistory,omitempty"`
	NavIdx      int              `json:"navIdx"`
	HTTPEnv     string           `json:"httpEnv,omitempty"`
	CommitMsg   string           `json:"commitMsg,omitempty"`
	RunningProc string           `json:"runningProc,omitempty"` // e.g. "调试中 · calc.go:27"
	Debugging   bool             `json:"debugging,omitempty"`
}

// Workspace models a project working tree (main tree, worktree, or cloud).
type Workspace struct {
	ID       ID        `json:"id"`
	Project  string    `json:"project"`
	Name     string    `json:"name"`
	Kind     Kind      `json:"kind"`
	Dir      string    `json:"dir"`
	Branch   string    `json:"branch"`
	Tier     Tier      `json:"tier"`
	MemMB    int       `json:"memMB"`
	LastUse  time.Time `json:"lastUse"`
	IDE      *IDEState `json:"ide,omitempty"`
	ReadOnly bool      `json:"readOnly,omitempty"`
}

// AttachedRef is a secondary workspace attached to a thread (F-WS-22).
type AttachedRef struct {
	Workspace ID   `json:"workspace"`
	Mode      string `json:"mode"` // "ro" | "rw"
}

// WindowState tracks the workspace shown on the right side of a window.
type WindowState struct {
	Workspace ID   `json:"workspace"`
	Locked    bool `json:"locked"`
	Back      []ID `json:"back,omitempty"`
}

// Switch moves the window to target and pushes the previous workspace onto Back.
func (w *WindowState) Switch(target ID) (changed bool) {
	if target == "" || target == w.Workspace {
		return false
	}
	if w.Workspace != "" {
		w.Back = append(w.Back, w.Workspace)
		if len(w.Back) > 20 {
			w.Back = w.Back[len(w.Back)-20:]
		}
	}
	w.Workspace = target
	return true
}

// PopBack returns to the previous workspace if available.
func (w *WindowState) PopBack() (ID, bool) {
	if len(w.Back) == 0 {
		return "", false
	}
	prev := w.Back[len(w.Back)-1]
	w.Back = w.Back[:len(w.Back)-1]
	w.Workspace = prev
	return prev, true
}

// WriteLocks enforces single-writer-per-workspace protection (F-WS-20, §4.8).
type WriteLocks struct {
	mu    sync.Mutex
	owner map[ID]string
	queue map[ID][]string
}

func NewWriteLocks() *WriteLocks {
	return &WriteLocks{
		owner: make(map[ID]string),
		queue: make(map[ID][]string),
	}
}

// Acquire grants the write lock on ws to threadID, or returns (false, currentHolder).
func (l *WriteLocks) Acquire(ws ID, threadID string) (ok bool, holder string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if h, busy := l.owner[ws]; busy && h != threadID {
		return false, h
	}
	l.owner[ws] = threadID
	return true, ""
}

// Owner returns the current write lock holder for ws, if any.
func (l *WriteLocks) Owner(ws ID) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.owner[ws]
}

// Enqueue adds threadID to ws's wait queue if not already queued.
func (l *WriteLocks) Enqueue(ws ID, threadID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, existing := range l.queue[ws] {
		if existing == threadID {
			return
		}
	}
	l.queue[ws] = append(l.queue[ws], threadID)
}

// Queue returns a copy of queued thread IDs for ws.
func (l *WriteLocks) Queue(ws ID) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	q := l.queue[ws]
	if len(q) == 0 {
		return nil
	}
	out := make([]string, len(q))
	copy(out, q)
	return out
}

// Release frees the write lock held by threadID and promotes the next queued thread.
func (l *WriteLocks) Release(ws ID, threadID string) (next string, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.owner[ws] != threadID {
		return "", false
	}
	delete(l.owner, ws)
	if q := l.queue[ws]; len(q) > 0 {
		next, l.queue[ws] = q[0], q[1:]
		l.owner[ws] = next
		return next, true
	}
	return "", false
}
