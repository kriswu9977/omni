package nav

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// workspaceIndex caches parsed SymbolDefs per disk project root so Cmd+Hover and shortcut
// navigation resolve methods, classes, interfaces, and fields in <0.5ms without disk stalls.
type workspaceIndex struct {
	builtAt time.Time
	byName  map[string][]SymbolDef
	all     []SymbolDef
	files   map[string]string
}

var (
	indexMu    sync.RWMutex
	indexCache = map[string]*workspaceIndex{}
)

const indexTTL = 15 * time.Second

// InvalidateIndex drops any cached symbol index for rootDir (call after saving files or switching repos).
func InvalidateIndex(rootDir string) {
	if rootDir == "" {
		return
	}
	clean := filepath.Clean(rootDir)
	indexMu.Lock()
	delete(indexCache, clean)
	indexMu.Unlock()
}

func getWorkspaceIndex(memFiles map[string]string, rootDir string) *workspaceIndex {
	if rootDir != "" {
		clean := filepath.Clean(rootDir)
		indexMu.RLock()
		idx, ok := indexCache[clean]
		indexMu.RUnlock()
		if ok && time.Since(idx.builtAt) < indexTTL {
			return idx
		}
		if fi, err := os.Stat(clean); err == nil && fi.IsDir() {
			idx = buildDiskIndex(clean)
			indexMu.Lock()
			indexCache[clean] = idx
			indexMu.Unlock()
			return idx
		}
	}
	// In-memory project (tests / fixtures): build lightweight index directly
	idx := &workspaceIndex{
		builtAt: time.Now(),
		byName:  map[string][]SymbolDef{},
		files:   memFiles,
	}
	keys := make([]string, 0, len(memFiles))
	for k := range memFiles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		content := memFiles[rel]
		for _, sy := range ExtractFileSymbols(rel, content) {
			idx.byName[sy.Name] = append(idx.byName[sy.Name], sy)
			idx.all = append(idx.all, sy)
		}
	}
	return idx
}

func buildDiskIndex(rootDir string) *workspaceIndex {
	idx := &workspaceIndex{
		builtAt: time.Now(),
		byName:  map[string][]SymbolDef{},
		files:   map[string]string{},
	}
	var paths []string
	_ = filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			switch name {
			case ".git", "node_modules", "vendor", "target", "dist", "build", ".next", ".venv", "__pycache__", ".idea", ".gradle", "out", "coverage":
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(name)
		isMapperXML := strings.EqualFold(ext, ".xml") && strings.Contains(strings.ToLower(name), "mapper")
		if !isCodeNavExt(ext) && !isMapperXML {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Size() > 512*1024 {
			return nil
		}
		if rel, rerr := filepath.Rel(rootDir, p); rerr == nil {
			paths = append(paths, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(paths)
	for _, rel := range paths {
		raw, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		content := string(raw)
		idx.files[rel] = content
		for _, sy := range ExtractFileSymbols(rel, content) {
			idx.byName[sy.Name] = append(idx.byName[sy.Name], sy)
			idx.all = append(idx.all, sy)
		}
	}
	return idx
}

// FastCountUsages counts word-boundary references to symbol using the cached file map when available.
func FastCountUsages(symbol string, memFiles map[string]string, rootDir string) int {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return 0
	}
	idx := getWorkspaceIndex(memFiles, rootDir)
	count := 0
	for _, content := range idx.files {
		if !strings.Contains(content, symbol) {
			continue
		}
		for _, line := range strings.Split(content, "\n") {
			if findWordIndex(line, symbol) >= 0 {
				count++
				if count >= 200 {
					return count
				}
			}
		}
	}
	return count
}
