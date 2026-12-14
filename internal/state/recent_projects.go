package state

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"omni/internal/i18n"
	"omni/internal/store"
)

const maxRecentProjects = 20

type recentProjectsDisk struct {
	Recent            []RecentProject `json:"recent"`
	OpenProjectPaths  []string        `json:"openProjectPaths,omitempty"`
	ActiveProjectPath string          `json:"activeProjectPath,omitempty"`
}

// LoadRecentProjects reads ~/.omni/recent_projects.json, enables persistence on future changes,
// and restores previously opened projects if "app.reopenLast" is enabled.
func (s *AppState) LoadRecentProjects() {
	s.PersistProjects = true
	var disk recentProjectsDisk
	if err := store.ReadJSON(store.RecentProjectsPath(), &disk); err != nil {
		return
	}

	seen := map[string]bool{}
	var valid []RecentProject
	for _, rp := range disk.Recent {
		p := filepath.Clean(strings.TrimSpace(rp.Path))
		if p == "" || seen[p] {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || !info.IsDir() {
			continue
		}
		seen[p] = true
		rp.Path = p
		if rp.Name == "" {
			rp.Name = filepath.Base(p)
		}
		if rp.Abbr == "" {
			rp.Abbr = makeProjectAbbr(rp.Name)
		}
		if rp.Color == "" {
			rp.Color = "#6f8cff"
		}
		valid = append(valid, rp)
	}
	sortRecentProjects(valid)
	if len(valid) > maxRecentProjects {
		valid = valid[:maxRecentProjects]
	}
	s.RecentProjects = valid

	// Respect "app.reopenLast" (defaults to true) when restoring open projects on startup.
	reopen := true
	if s.Settings != nil {
		if v, ok := s.Settings.Get("app.reopenLast").(bool); ok {
			reopen = v
		}
	}
	if !reopen {
		return
	}

	// Suppress intermediate disk writes while restoring multiple open projects.
	s.PersistProjects = false
	defer func() {
		s.PersistProjects = true
		s.SaveRecentProjects()
	}()

	var toOpen []string
	for _, p := range disk.OpenProjectPaths {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			toOpen = append(toOpen, p)
		}
	}
	activePath := filepath.Clean(strings.TrimSpace(disk.ActiveProjectPath))
	if activePath == "." {
		activePath = ""
	}
	for _, p := range toOpen {
		_ = s.openLocalProject(p, true)
	}
	if activePath != "" {
		if info, err := os.Stat(activePath); err == nil && info.IsDir() {
			_ = s.openLocalProject(activePath, true)
		}
	}
}

// RecordRecentProject upserts pr at the top of RecentProjects and persists to disk if enabled.
func (s *AppState) RecordRecentProject(pr *Project) {
	if pr == nil || strings.TrimSpace(pr.Path) == "" {
		return
	}
	cleanPath := filepath.Clean(pr.Path)
	pinned := false
	var kept []RecentProject
	for _, rp := range s.RecentProjects {
		if filepath.Clean(rp.Path) == cleanPath {
			pinned = rp.Pinned
			continue
		}
		kept = append(kept, rp)
	}
	entry := RecentProject{
		Path:       cleanPath,
		Name:       pr.Name,
		Abbr:       pr.Abbr,
		Color:      pr.Color,
		Lang:       pr.Lang,
		Branch:     pr.Branch,
		LastOpened: time.Now(),
		Pinned:     pinned,
	}
	s.RecentProjects = append([]RecentProject{entry}, kept...)
	sortRecentProjects(s.RecentProjects)
	if len(s.RecentProjects) > maxRecentProjects {
		s.RecentProjects = s.RecentProjects[:maxRecentProjects]
	}
	if s.PersistProjects {
		s.SaveRecentProjects()
	}
}

// SaveRecentProjects atomically writes RecentProjects and currently open project paths to ~/.omni/recent_projects.json.
func (s *AppState) SaveRecentProjects() {
	if !s.PersistProjects {
		return
	}
	var openPaths []string
	seenOpen := map[string]bool{}
	for _, pr := range s.Projects {
		if pr == nil || strings.TrimSpace(pr.Path) == "" {
			continue
		}
		cp := filepath.Clean(pr.Path)
		if !seenOpen[cp] {
			seenOpen[cp] = true
			openPaths = append(openPaths, cp)
		}
	}
	activePath := ""
	if pr := s.ActiveProject(); pr != nil && strings.TrimSpace(pr.Path) != "" {
		activePath = filepath.Clean(pr.Path)
	}
	payload := recentProjectsDisk{
		Recent:            append([]RecentProject(nil), s.RecentProjects...),
		OpenProjectPaths:  openPaths,
		ActiveProjectPath: activePath,
	}
	if s.RunOnUI == nil {
		_ = store.WriteJSONAtomic(store.RecentProjectsPath(), payload)
		return
	}
	// Coalesced background write so switching projects NEVER blocks the UI thread on APFS fsync!
	s.recentSaveMu.Lock()
	s.recentSaveData = payload
	s.recentSaveDirty = true
	if !s.recentSaveRunning {
		s.recentSaveRunning = true
		go func() {
			for {
				time.Sleep(120 * time.Millisecond)
				s.recentSaveMu.Lock()
				if !s.recentSaveDirty {
					s.recentSaveRunning = false
					s.recentSaveMu.Unlock()
					return
				}
				data := s.recentSaveData
				s.recentSaveDirty = false
				s.recentSaveMu.Unlock()
				_ = store.WriteJSONAtomic(store.RecentProjectsPath(), data)
			}
		}()
	}
	s.recentSaveMu.Unlock()
}

// RemoveRecentProject removes path from RecentProjects and persists if enabled.
func (s *AppState) RemoveRecentProject(path string) {
	clean := filepath.Clean(strings.TrimSpace(path))
	var kept []RecentProject
	for _, rp := range s.RecentProjects {
		if filepath.Clean(rp.Path) != clean {
			kept = append(kept, rp)
		}
	}
	s.RecentProjects = kept
	if s.PersistProjects {
		s.SaveRecentProjects()
	}
}

// TogglePinRecentProject pins or unpins a recent project and re-sorts the list.
func (s *AppState) TogglePinRecentProject(path string) {
	clean := filepath.Clean(strings.TrimSpace(path))
	for i := range s.RecentProjects {
		if filepath.Clean(s.RecentProjects[i].Path) == clean {
			s.RecentProjects[i].Pinned = !s.RecentProjects[i].Pinned
			break
		}
	}
	sortRecentProjects(s.RecentProjects)
	if s.PersistProjects {
		s.SaveRecentProjects()
	}
}

// ClearRecentProjects removes all unpinned entries (or all entries if none are pinned).
func (s *AppState) ClearRecentProjects() {
	var pinned []RecentProject
	for _, rp := range s.RecentProjects {
		if rp.Pinned {
			pinned = append(pinned, rp)
		}
	}
	if len(pinned) == len(s.RecentProjects) {
		s.RecentProjects = nil
	} else {
		s.RecentProjects = pinned
	}
	if s.PersistProjects {
		s.SaveRecentProjects()
	}
}

// ClosedRecentProjects returns recent projects that are not currently open in s.Projects.
func (s *AppState) ClosedRecentProjects() []RecentProject {
	openSet := map[string]bool{}
	for _, pr := range s.Projects {
		if pr != nil && pr.Path != "" {
			openSet[filepath.Clean(pr.Path)] = true
		}
	}
	var out []RecentProject
	for _, rp := range s.RecentProjects {
		if !openSet[filepath.Clean(rp.Path)] {
			out = append(out, rp)
		}
	}
	return out
}

// ShortProjectPath replaces the user's home directory prefix with ~ for compact UI display.
func ShortProjectPath(p string) string {
	return ShortTermPath(p)
}

// FormatRelativeTime renders a concise bilingual relative timestamp for recent projects.
func FormatRelativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return i18n.L("刚刚", "just now")
	case d < time.Hour:
		return fmt.Sprintf(i18n.L("%d 分钟前", "%dm ago"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(i18n.L("%d 小时前", "%dh ago"), int(d.Hours()))
	case d < 48*time.Hour:
		return i18n.L("昨天", "yesterday")
	case d < 7*24*time.Hour:
		return fmt.Sprintf(i18n.L("%d 天前", "%dd ago"), int(d.Hours()/24))
	default:
		return t.Format("01-02")
	}
}

func sortRecentProjects(list []RecentProject) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Pinned != list[j].Pinned {
			return list[i].Pinned
		}
		return list[i].LastOpened.After(list[j].LastOpened)
	})
}
