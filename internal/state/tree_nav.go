package state

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"omni/internal/i18n"
	"omni/internal/nav"
	"omni/internal/view/dock"
)

// ============================================================================
// 1. Editor File Tree Exclusion Filter (IDEA Project View Exclusions)
// ============================================================================

// FileTreeExcludePreset defines common 1-click exclude patterns shown in the File Tree filter drawer.
type FileTreeExcludePreset struct {
	Pattern string
	Label   string
}

var FileTreeExcludePresets = []FileTreeExcludePreset{
	{Pattern: ".git", Label: ".git"},
	{Pattern: "node_modules", Label: "node_modules"},
	{Pattern: "target", Label: "target"},
	{Pattern: "build", Label: "build"},
	{Pattern: "dist", Label: "dist"},
	{Pattern: ".idea", Label: ".idea"},
	{Pattern: "*.log", Label: "*.log"},
	{Pattern: ".*", Label: ".* (隐藏)"},
}

// IsExcludedInTree reports whether a file/folder should be excluded based on FileTreeExcluded rules.
func (s *AppState) IsExcludedInTree(relPath, name string) bool {
	if len(s.FileTreeExcluded) == 0 {
		return false
	}
	rel := filepath.ToSlash(relPath)
	for _, raw := range s.FileTreeExcluded {
		pat := strings.TrimSpace(raw)
		if pat == "" {
			continue
		}
		if name == pat || rel == pat || strings.HasPrefix(rel, pat+"/") {
			return true
		}
		if pat == ".*" && strings.HasPrefix(name, ".") {
			return true
		}
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
		if ok, _ := filepath.Match(pat, rel); ok {
			return true
		}
	}
	return false
}

// HasFileTreeExclude reports whether pattern is currently active in FileTreeExcluded.
func (s *AppState) HasFileTreeExclude(pattern string) bool {
	pat := strings.TrimSpace(pattern)
	for _, p := range s.FileTreeExcluded {
		if p == pat {
			return true
		}
	}
	return false
}

// AddFileTreeExclude appends a unique exclude pattern (file name, path, or glob like *.log).
func (s *AppState) AddFileTreeExclude(pattern string) {
	pat := strings.TrimSpace(pattern)
	if pat == "" || s.HasFileTreeExclude(pat) {
		return
	}
	s.FileTreeExcluded = append(s.FileTreeExcluded, pat)
	s.Toast("ok", fmt.Sprintf(i18n.L("已在目录树排除「%s」", "Excluded %q from file tree"), pat))
}

// RemoveFileTreeExclude removes an exclude pattern from FileTreeExcluded.
func (s *AppState) RemoveFileTreeExclude(pattern string) {
	pat := strings.TrimSpace(pattern)
	var kept []string
	for _, p := range s.FileTreeExcluded {
		if p != pat {
			kept = append(kept, p)
		}
	}
	s.FileTreeExcluded = kept
}

// ToggleFileTreeExclude toggles an exclude pattern on or off.
func (s *AppState) ToggleFileTreeExclude(pattern string) {
	if s.HasFileTreeExclude(pattern) {
		s.RemoveFileTreeExclude(pattern)
	} else {
		s.AddFileTreeExclude(pattern)
	}
}

// ClearFileTreeExcludes clears all active file tree exclusion patterns.
func (s *AppState) ClearFileTreeExcludes() {
	s.FileTreeExcluded = nil
	s.FileTreeShowExcluded = false
	s.Toast("info", i18n.L("已清空文件树排除规则", "Cleared file tree exclusions"))
}

// ============================================================================
// 2. Java Project Package Tree (IDEA Compact Middle Packages & Flatten Packages)
// ============================================================================

// JavaPackageNode models a dot-separated Java/Kotlin package inside a source root.
type JavaPackageNode struct {
	PkgName  string // e.g. "com.acme.order.service" or "service"
	FullPath string // relative path from project root e.g. "src/main/java/com/acme/order/service"
	Files    []DiskEntry
	Children []*JavaPackageNode
}

// IsJavaProject detects whether proj is a Java/Kotlin project (including multi-module Maven/Gradle repos).
func IsJavaProject(proj *Project) bool {
	if proj == nil {
		return false
	}
	if proj.LangID == "java" || strings.EqualFold(proj.Lang, "java") || strings.EqualFold(proj.Lang, "kotlin") {
		return true
	}
	for rel := range proj.Files {
		lower := strings.ToLower(rel)
		if strings.HasSuffix(lower, ".java") || strings.HasSuffix(lower, ".kt") ||
			strings.HasSuffix(lower, "/pom.xml") || lower == "pom.xml" ||
			strings.Contains(lower, "src/main/java/") || strings.Contains(lower, "src/test/java/") {
			return true
		}
	}
	if proj.DiskBacked && proj.Path != "" {
		for _, f := range []string{"pom.xml", "build.gradle", "build.gradle.kts", "src/main/java", "src/test/java"} {
			if _, err := os.Stat(filepath.Join(proj.Path, filepath.FromSlash(f))); err == nil {
				return true
			}
		}
	}
	return false
}

// IsJavaSourceRoot checks whether relPath is a Java/Kotlin source root such as
// src/main/java, src/test/java, module/src/main/java, src/main/kotlin, etc.
func IsJavaSourceRoot(relPath string) (isRoot bool, isTest bool) {
	p := filepath.ToSlash(strings.Trim(relPath, "/"))
	switch {
	case p == "src/main/java" || strings.HasSuffix(p, "/src/main/java") ||
		p == "src/main/kotlin" || strings.HasSuffix(p, "/src/main/kotlin"):
		return true, false
	case p == "src/test/java" || strings.HasSuffix(p, "/src/test/java") ||
		p == "src/test/kotlin" || strings.HasSuffix(p, "/src/test/kotlin"):
		return true, true
	}
	return false, false
}

// EffectiveJavaPkgMode returns "compact", "flat", or "dir" for proj.
func (s *AppState) EffectiveJavaPkgMode(proj *Project) string {
	switch s.FileTreeJavaPkgMode {
	case "compact", "flat", "dir":
		return s.FileTreeJavaPkgMode
	default:
		if IsJavaProject(proj) {
			return "compact"
		}
		return "dir"
	}
}

// CachedJavaPackageTree returns a cached JavaPackageNode tree for (sourceRootRel, flatten, excludeKey),
// avoiding per-frame recursive directory/package traversal. Cleared automatically by Project.InvalidateDirCache().
func CachedJavaPackageTree(proj *Project, sourceRootRel string, flatten bool, excludeKey string, isExcluded func(rel, name string) bool) []*JavaPackageNode {
	if proj == nil {
		return nil
	}
	key := fmt.Sprintf("%s|%v|%s|%d", sourceRootRel, flatten, excludeKey, len(proj.Files))
	if proj.JavaPkgCache != nil {
		if cached, ok := proj.JavaPkgCache[key]; ok {
			return cached
		}
	}
	res := BuildJavaPackageTree(proj, sourceRootRel, flatten, isExcluded)
	if proj.JavaPkgCache == nil {
		proj.JavaPkgCache = map[string][]*JavaPackageNode{}
	}
	proj.JavaPkgCache[key] = res
	return res
}

// BuildJavaPackageTree builds either a Compact Middle Packages tree (flatten=false)
// or a Flatten Packages list (flatten=true) under sourceRootRel (e.g. "src/main/java").
func BuildJavaPackageTree(proj *Project, sourceRootRel string, flatten bool, isExcluded func(rel, name string) bool) []*JavaPackageNode {
	if proj == nil {
		return nil
	}
	readChildren := func(relDir string) []DiskEntry {
		var entries []DiskEntry
		if proj.DiskBacked && proj.Path != "" {
			entries = proj.ReadDir(relDir)
		} else {
			// Synthesize immediate directory entries from in-memory proj.Files
			prefix := strings.TrimSuffix(relDir, "/") + "/"
			seenDirs := map[string]bool{}
			for f := range proj.Files {
				if !strings.HasPrefix(f, prefix) {
					continue
				}
				rest := strings.TrimPrefix(f, prefix)
				if idx := strings.IndexByte(rest, '/'); idx > 0 {
					dName := rest[:idx]
					if !seenDirs[dName] {
						seenDirs[dName] = true
						entries = append(entries, DiskEntry{Name: dName, RelPath: prefix + dName, IsDir: true})
					}
				} else if rest != "" {
					entries = append(entries, DiskEntry{Name: rest, RelPath: f, IsDir: false})
				}
			}
			sort.Slice(entries, func(i, j int) bool {
				if entries[i].IsDir != entries[j].IsDir {
					return entries[i].IsDir
				}
				return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
			})
		}
		if isExcluded == nil {
			return entries
		}
		var kept []DiskEntry
		for _, e := range entries {
			if !isExcluded(e.RelPath, e.Name) {
				kept = append(kept, e)
			}
		}
		return kept
	}

	if flatten {
		var flat []*JavaPackageNode
		var collect func(relDir, pkgPrefix string)
		collect = func(relDir, pkgPrefix string) {
			entries := readChildren(relDir)
			var dirs, files []DiskEntry
			for _, e := range entries {
				if e.IsDir {
					dirs = append(dirs, e)
				} else {
					files = append(files, e)
				}
			}
			// Include package if it has files OR is an empty leaf package
			if pkgPrefix != "" && (len(files) > 0 || len(dirs) == 0) {
				flat = append(flat, &JavaPackageNode{
					PkgName:  pkgPrefix,
					FullPath: relDir,
					Files:    files,
				})
			}
			for _, d := range dirs {
				nextPkg := d.Name
				if pkgPrefix != "" {
					nextPkg = pkgPrefix + "." + d.Name
				}
				collect(d.RelPath, nextPkg)
			}
		}
		collect(sourceRootRel, "")
		sort.Slice(flat, func(i, j int) bool {
			return strings.ToLower(flat[i].PkgName) < strings.ToLower(flat[j].PkgName)
		})
		return flat
	}

	// Compact Middle Packages (IDEA default): compact chains of single-child empty package directories
	// e.g. com -> acme -> order -> { controller, service } becomes com.acme.order -> { controller, service }.
	var buildCompact func(relDir string) []*JavaPackageNode
	buildCompact = func(relDir string) []*JavaPackageNode {
		entries := readChildren(relDir)
		var nodes []*JavaPackageNode
		for _, e := range entries {
			if !e.IsDir {
				continue
			}
			curName := e.Name
			curPath := e.RelPath
			for {
				sub := readChildren(curPath)
				var subDirs, subFiles []DiskEntry
				for _, se := range sub {
					if se.IsDir {
						subDirs = append(subDirs, se)
					} else {
						subFiles = append(subFiles, se)
					}
				}
				if len(subFiles) == 0 && len(subDirs) == 1 {
					curName = curName + "." + subDirs[0].Name
					curPath = subDirs[0].RelPath
					continue
				}
				nodes = append(nodes, &JavaPackageNode{
					PkgName:  curName,
					FullPath: curPath,
					Files:    subFiles,
					Children: buildCompact(curPath),
				})
				break
			}
		}
		return nodes
	}
	return buildCompact(sourceRootRel)
}

// ============================================================================
// 3. IntelliJ IDEA Find Usages (Follow Popup + Pin to Bottom + Scope/Dir Grouping)
// ============================================================================

// FindUsagesAtEditorCursor extracts the symbol under the active editor cursor and opens Find Usages.
// When pinToBottom is false (default), opens the cursor-following IDEA Show Usages popup;
// when true, opens directly in the bottom Find tool window.
func (s *AppState) FindUsagesAtEditorCursor(pinToBottom bool) {
	sym := ""
	ws := s.ActiveWorkspace()
	proj := s.ActiveProject()
	if ws != nil && ws.IDE != nil && ws.IDE.ActiveFile != "" && proj != nil {
		if content, ok := proj.ReadFile(ws.IDE.ActiveFile); ok {
			sym = nav.ExtractSymbolAt(content, ws.IDE.CursorLine, ws.IDE.CursorCol)
		}
	}
	if sym == "" && s.NavPopupSymbol != "" {
		sym = s.NavPopupSymbol
	}
	if sym == "" && len(s.FindTabs) > 0 && s.FindActiveTab < len(s.FindTabs) {
		sym = s.FindTabs[s.FindActiveTab].Symbol
	}
	if sym == "" {
		s.Toast("info", i18n.L("请将光标移至代码符号上再查找用法", "Place cursor on a symbol to find usages"))
		return
	}
	s.FindUsagesForSymbol(sym, pinToBottom)
}

// FindUsagesForSymbol runs a real project-wide symbol usage search and opens either the
// pointer-following Show Usages popup (pinToBottom=false) or the bottom Find tool window (pinToBottom=true).
func (s *AppState) FindUsagesForSymbol(symbol string, pinToBottom bool) {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return
	}
	proj := s.ActiveProject()
	var usages []nav.Usage
	if proj != nil {
		usages = nav.SearchInFiles(symbol, proj.Files, proj.Path)
		// Winc language-family filtering: drop unrelated languages (.md/.json/etc.) when related code hits exist
		if ws := s.ActiveWorkspace(); ws != nil && ws.IDE != nil && ws.IDE.ActiveFile != "" && len(usages) > 0 {
			activeFile := ws.IDE.ActiveFile
			hasRelated := false
			for _, u := range usages {
				if nav.IsRelatedLanguage(activeFile, u.File) {
					hasRelated = true
					break
				}
			}
			if hasRelated {
				kept := usages[:0]
				for _, u := range usages {
					if nav.IsRelatedLanguage(activeFile, u.File) {
						kept = append(kept, u)
					}
				}
				usages = kept
			}
		}
	}
	// Preserve seeded fixture FindTab if no disk project & seeded tab matches symbol
	if len(usages) == 0 {
		for _, t := range s.FindTabs {
			if t.Symbol == symbol && len(t.Usages) > 0 {
				usages = t.Usages
				break
			}
		}
	}

	subNote := ""
	projID := s.ProjectID
	if proj != nil {
		subNote = proj.Name
		projID = proj.ID
	}

	// Update existing tab for same symbol & project or append a new tab
	tabIdx := -1
	for i := range s.FindTabs {
		if s.FindTabs[i].Symbol == symbol && (s.FindTabs[i].ProjectID == "" || s.FindTabs[i].ProjectID == projID) {
			s.FindTabs[i].ProjectID = projID
			s.FindTabs[i].Usages = usages
			s.FindTabs[i].SubNote = subNote
			s.FindTabs[i].SelIdx = 0
			tabIdx = i
			break
		}
	}
	if tabIdx < 0 {
		s.FindTabs = append(s.FindTabs, FindTab{
			ID:        fmt.Sprintf("find_%s_%d", symbol, len(s.FindTabs)+1),
			ProjectID: projID,
			Symbol:    symbol,
			SubNote:   subNote,
			Usages:    usages,
			SelIdx:    0,
		})
		tabIdx = len(s.FindTabs) - 1
	}
	s.FindActiveTab = tabIdx
	s.NavPopupSymbol = symbol
	s.UsagePopupSearch = symbol
	if s.FindScope == "" {
		s.FindScope = nav.ScopeAll
	}
	if s.FindCollapsedGrps == nil {
		s.FindCollapsedGrps = map[string]bool{}
	}

	if pinToBottom {
		s.Modal = ModalNone
		s.Layout.Activate(dock.ToolFind, false)
	} else {
		s.UsagePopupX = s.PointerX
		s.UsagePopupY = s.PointerY
		s.UsagePopupAnchored = s.PointerValid
		s.PopupAnchorX = s.PointerX
		s.PopupAnchorY = s.PointerY
		s.PopupAnchored = s.PointerValid
		s.PopupFromKey = false
		s.Modal = ModalShowUsages
	}
}

// ShowScopedUsagesPopup opens the Show Usages popup populated with an explicit pre-filtered
// usage list (e.g., Winc's function-scoped local variable / parameter usages).
func (s *AppState) ShowScopedUsagesPopup(symbol, subNote string, usages []nav.Usage, fromKeyboard bool) {
	projID := s.ProjectID
	tabIdx := -1
	for i := range s.FindTabs {
		if s.FindTabs[i].Symbol == symbol && (s.FindTabs[i].ProjectID == "" || s.FindTabs[i].ProjectID == projID) {
			s.FindTabs[i].ProjectID = projID
			s.FindTabs[i].Usages = usages
			s.FindTabs[i].SubNote = subNote
			s.FindTabs[i].SelIdx = 0
			tabIdx = i
			break
		}
	}
	if tabIdx < 0 {
		s.FindTabs = append(s.FindTabs, FindTab{
			ID:        fmt.Sprintf("find_local_%s_%d", symbol, len(s.FindTabs)+1),
			ProjectID: projID,
			Symbol:    symbol,
			SubNote:   subNote,
			Usages:    usages,
			SelIdx:    0,
		})
		tabIdx = len(s.FindTabs) - 1
	}
	s.FindActiveTab = tabIdx
	s.NavPopupSymbol = symbol
	s.UsagePopupSearch = symbol
	if s.FindScope == "" {
		s.FindScope = nav.ScopeAll
	}
	if s.FindCollapsedGrps == nil {
		s.FindCollapsedGrps = map[string]bool{}
	}
	s.anchorNavPopup(fromKeyboard)
	s.UsagePopupX = s.PopupAnchorX
	s.UsagePopupY = s.PopupAnchorY
	s.UsagePopupAnchored = s.PopupAnchored
	s.Modal = ModalShowUsages
}

// PinUsagesToBottom pins the currently active Show Usages popup directly to the bottom Find tool window.
func (s *AppState) PinUsagesToBottom() {
	s.Modal = ModalNone
	s.Layout.Activate(dock.ToolFind, false)
}

// CloseFindTab closes a pinned Find Usages tab by index.
func (s *AppState) CloseFindTab(idx int) {
	if idx < 0 || idx >= len(s.FindTabs) {
		return
	}
	s.FindTabs = append(s.FindTabs[:idx], s.FindTabs[idx+1:]...)
	if s.FindActiveTab >= len(s.FindTabs) {
		s.FindActiveTab = max(0, len(s.FindTabs)-1)
	}
}
