package settings

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
)

// Scope indicates whether a setting lives in ~/.omni/settings.json or <project>/.omni/settings.json.
type Scope string

const (
	ScopeGlobal  Scope = "global"
	ScopeProject Scope = "project"
)

// Def registers a single setting item with its ID, page, default value, and apply mode (§4.21).
type Def struct {
	ID       string
	Page     string
	Title    string
	Desc     string
	Scope    Scope
	Default  any
	Instant  bool
	Secret   bool
	Keywords string
}

// Session implements the IDEA pending/apply + instant-preview model (F-ST-04/07/08).
type Session struct {
	defs    map[string]Def
	base    map[string]any
	pending map[string]any
	onApply func(id string, v any)
}

func NewSession(defs []Def, initial map[string]any, onApply func(id string, v any)) *Session {
	dm := make(map[string]Def, len(defs))
	base := make(map[string]any, len(defs))
	for _, d := range defs {
		dm[d.ID] = d
		base[d.ID] = d.Default
	}
	for k, v := range initial {
		base[k] = v
	}
	return &Session{
		defs:    dm,
		base:    base,
		pending: make(map[string]any),
		onApply: onApply,
	}
}

// Get returns the pending value if modified, otherwise the committed value.
func (s *Session) Get(id string) any {
	if v, ok := s.pending[id]; ok {
		return v
	}
	return s.base[id]
}

// Set updates id. Instant settings apply immediately; others remain pending until Apply().
// Reverting to base removes the pending marker (F-ST-07).
func (s *Session) Set(id string, v any) {
	d, ok := s.defs[id]
	if ok && d.Instant {
		s.base[id] = v
		delete(s.pending, id)
		if s.onApply != nil {
			s.onApply(id, v)
		}
		return
	}
	if reflect.DeepEqual(v, s.base[id]) {
		delete(s.pending, id)
	} else {
		s.pending[id] = v
	}
}

// IsModified reports whether id has an unapplied change.
func (s *Session) IsModified(id string) bool {
	_, ok := s.pending[id]
	return ok
}

// RevertOne cancels a single item's pending change.
func (s *Session) RevertOne(id string) {
	delete(s.pending, id)
}

// RevertPage cancels all pending changes on page.
func (s *Session) RevertPage(page string) {
	for id := range s.pending {
		if s.defs[id].Page == page {
			delete(s.pending, id)
		}
	}
}

// Discard cancels all pending changes.
func (s *Session) Discard() {
	clear(s.pending)
}

// ResetAllDefaults stages every registered setting back to its default value (F-ST-10).
func (s *Session) ResetAllDefaults() {
	for id, d := range s.defs {
		s.Set(id, d.Default)
	}
}

// Apply commits all pending changes.
func (s *Session) Apply() {
	for id, v := range s.pending {
		s.base[id] = v
		if s.onApply != nil {
			s.onApply(id, v)
		}
	}
	clear(s.pending)
}

// DirtyPages returns the set of pages with pending edits.
func (s *Session) DirtyPages() map[string]int {
	out := map[string]int{}
	for id := range s.pending {
		if d, ok := s.defs[id]; ok {
			out[d.Page]++
		}
	}
	return out
}

// Search matches query against setting ID, title, desc, and keywords, returning hit counts per page.
func (s *Session) Search(query string) map[string]int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	hits := map[string]int{}
	for _, d := range s.defs {
		hay := strings.ToLower(d.ID + " " + d.Title + " " + d.Desc + " " + d.Keywords)
		if strings.Contains(hay, q) {
			hits[d.Page]++
		}
	}
	return hits
}

// ExportJSON exports all non-secret settings as pretty JSON (F-ST-10).
func (s *Session) ExportJSON() (string, error) {
	out := make(map[string]any)
	keys := make([]string, 0, len(s.base))
	for k := range s.base {
		if s.defs[k].Secret {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out[k] = s.Get(k)
	}
	b, err := json.MarshalIndent(out, "", "  ")
	return string(b), err
}

// ImportJSON validates and stages settings from JSON text (F-ST-06/10).
func (s *Session) ImportJSON(raw string) error {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return errors.New("JSON 语法错误: " + err.Error())
	}
	for k, v := range parsed {
		if d, ok := s.defs[k]; ok && !d.Secret {
			s.Set(k, v)
		}
	}
	return nil
}
