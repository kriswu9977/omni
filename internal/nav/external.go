package nav

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ExternalPrefix identifies virtual read-only SDK/dependency file paths opened in the editor.
const ExternalPrefix = "@lib/"

// IsExternalPath reports whether relPath is a virtual read-only SDK/library source path.
func IsExternalPath(relPath string) bool {
	return strings.HasPrefix(filepath.ToSlash(relPath), ExternalPrefix)
}

// FindExternalDefinitions resolves SDK, standard library, and third-party dependency symbols
// (Go stdlib/builtin/go.mod/vendor, Java JDK src.zip & Maven jars/sources, Node/TS node_modules)
// so ⌘B / ⌘+Click / ⌥Space can jump directly into read-only library source just like IDEA & GoLand.
func FindExternalDefinitions(symbol, qualifier string, isCall bool, curFile, curContent, rootDir string) []SymbolDef {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(curFile))
	switch ext {
	case ".go":
		return findGoExternalDefs(symbol, qualifier, isCall, curFile, curContent, rootDir)
	case ".java", ".kt", ".kts":
		return findJavaExternalDefs(symbol, qualifier, isCall, curFile, curContent, rootDir)
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue":
		return findNodeExternalDefs(symbol, qualifier, isCall, curFile, curContent, rootDir)
	}
	return nil
}

// FindExternalSuperSymbols resolves parent interfaces/superclasses in Go stdlib or Java JDK/Maven
// when pressing ⌘U on a method that implements an external interface (e.g. io.Reader, Runnable).
func FindExternalSuperSymbols(symbol, enclosingType, curFile, curContent, rootDir string) []SymbolDef {
	ext := strings.ToLower(filepath.Ext(curFile))
	switch ext {
	case ".java", ".kt", ".kts":
		// Parse enclosing class's extends / implements and look up `symbol` in those JDK/Maven types
		parents := parseJavaClassParents(curContent, enclosingType)
		var out []SymbolDef
		for _, pName := range parents {
			defs := findJavaExternalDefs(symbol, pName, true, curFile, curContent, rootDir)
			out = append(out, defs...)
		}
		return out
	case ".go":
		// Check well-known Go stdlib interfaces that declare this method (io.Reader, fmt.Stringer, error, http.Handler, etc.)
		for _, pair := range [][2]string{
			{"builtin", "error"},
			{"io", "Reader"}, {"io", "Writer"}, {"io", "Closer"}, {"io", "ReadWriter"}, {"io", "ReadCloser"}, {"io", "WriteCloser"}, {"io", "Seeker"},
			{"fmt", "Stringer"}, {"fmt", "GoStringer"},
			{"net/http", "Handler"}, {"net/http", "ResponseWriter"}, {"net/http", "RoundTripper"},
			{"encoding/json", "Marshaler"}, {"encoding/json", "Unmarshaler"},
			{"encoding", "TextMarshaler"}, {"encoding", "TextUnmarshaler"},
			{"sort", "Interface"},
			{"context", "Context"},
			{"database/sql", "Scanner"},
			{"database/sql/driver", "Valuer"},
		} {
			if defs := findGoStdlibInterfaceMethod(pair[0], pair[1], symbol); len(defs) > 0 {
				return defs
			}
		}
	}
	return nil
}

/* ── Go Stdlib + Builtin + Go Modules + Vendor Resolver ───────────────────── */

type goEnvInfo struct {
	goroot     string
	gomodcache string
	version    string
}

var (
	goEnvOnce sync.Once
	cachedGo  goEnvInfo

	goPkgMu    sync.RWMutex
	goPkgCache = map[string]*goPkgSymbols{}
)

type goPkgSymbols struct {
	dir     string
	badge   string
	kind    string
	vPrefix string
	syms    []SymbolDef
	files   map[string]string
}

func getGoEnv() goEnvInfo {
	goEnvOnce.Do(func() {
		gr := strings.TrimSpace(runtime.GOROOT())
		if gr == "" || !dirExists(filepath.Join(gr, "src")) {
			if out, err := exec.Command("go", "env", "GOROOT").Output(); err == nil {
				cand := strings.TrimSpace(string(out))
				if dirExists(filepath.Join(cand, "src")) {
					gr = cand
				}
			}
		}
		if gr == "" || !dirExists(filepath.Join(gr, "src")) {
			home, _ := os.UserHomeDir()
			var cands []string
			if home != "" {
				if matches, err := filepath.Glob(filepath.Join(home, "go", "pkg", "mod", "golang.org", "toolchain@*")); err == nil {
					sort.Sort(sort.Reverse(sort.StringSlice(matches)))
					cands = append(cands, matches...)
				}
			}
			cands = append(cands, "/opt/homebrew/opt/go/libexec", "/usr/local/go")
			for _, c := range cands {
				if dirExists(filepath.Join(c, "src")) {
					gr = c
					break
				}
			}
		}

		mc := strings.TrimSpace(os.Getenv("GOMODCACHE"))
		if mc == "" {
			if out, err := exec.Command("go", "env", "GOMODCACHE").Output(); err == nil {
				mc = strings.TrimSpace(string(out))
			}
		}
		if mc == "" {
			if gp := strings.TrimSpace(os.Getenv("GOPATH")); gp != "" {
				mc = filepath.Join(filepath.SplitList(gp)[0], "pkg", "mod")
			} else if home, err := os.UserHomeDir(); err == nil && home != "" {
				mc = filepath.Join(home, "go", "pkg", "mod")
			}
		}

		ver := strings.TrimPrefix(runtime.Version(), "go")
		if raw, err := os.ReadFile(filepath.Join(gr, "VERSION")); err == nil {
			line := strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
			if strings.HasPrefix(line, "go") {
				ver = strings.TrimPrefix(line, "go")
			}
		}
		cachedGo = goEnvInfo{goroot: gr, gomodcache: mc, version: ver}
	})
	return cachedGo
}

func findGoExternalDefs(symbol, qualifier string, isCall bool, curFile, curContent, rootDir string) []SymbolDef {
	ge := getGoEnv()
	if ge.goroot == "" && ge.gomodcache == "" {
		return nil
	}

	imports := extractImportHints(curContent)
	targetPkg := ""
	targetReceiver := ""

	// If currently browsing inside an external Go SDK / Go module file, resolve same-package symbols FIRST!
	if IsExternalPath(curFile) {
		if pkgDir := resolveExternalVirtualDir(curFile, ge); pkgDir != "" {
			badge, kind, vPrefix := externalPrefixMeta(curFile, ge)
			if defs := searchGoPkgDir(pkgDir, badge, kind, vPrefix, symbol, qualifier, isCall); len(defs) > 0 {
				return defs
			}
		}
	}

	if qualifier != "" {
		// Case 1: qualifier is an imported package alias (e.g. `fmt.Println`, `http.ListenAndServe`, `ui.Column`)
		if impPath, ok := imports[qualifier]; ok {
			targetPkg = impPath
		} else {
			// Case 2: qualifier is a local variable / field whose type belongs to an external package
			// e.g. `var buf strings.Builder; buf.WriteString(...)` or `ctx context.Context; ctx.Done()`
			tQual, tName := inferVarType(curContent, qualifier)
			if tQual != "" {
				if impPath, ok := imports[tQual]; ok {
					targetPkg = impPath
					targetReceiver = tName
				}
			} else if tName != "" {
				if impPath, ok := imports[tName]; ok {
					targetPkg = impPath
				}
			}
		}
	}

	// Case 3: Go builtin functions & types (`error`, `make`, `append`, `new`, `len`, `cap`, `any`, `close`, etc.)
	if targetPkg == "" && qualifier == "" && isGoBuiltinSymbol(symbol) && ge.goroot != "" {
		builtinDir := filepath.Join(ge.goroot, "src", "builtin")
		badge := "Go SDK"
		if ge.version != "" {
			badge = "Go " + ge.version
		}
		if defs := searchGoPkgDir(builtinDir, badge, "go-stdlib", ExternalPrefix+"go-sdk/builtin/", symbol, "", isCall); len(defs) > 0 {
			return defs
		}
	}

	// Case 4: Unqualified identifier might be a dot-imported or directly imported package name (e.g. Cmd+Click on `fmt` itself)
	if targetPkg == "" && qualifier == "" {
		if impPath, ok := imports[symbol]; ok {
			// Jumping on package alias opens the primary file of that package
			dir, badge, kind, vPrefix := resolveGoImportDir(impPath, curFile, rootDir, ge)
			if dir != "" {
				if pkg := loadGoPkgDir(dir, badge, kind, vPrefix); pkg != nil {
					for rel, content := range pkg.files {
						return []SymbolDef{{
							Name:        symbol,
							Kind:        "type",
							Signature:   "package " + filepath.Base(impPath),
							File:        rel,
							Line:        1,
							Col:         1,
							Pkg:         impPath,
							Excerpt:     excerptFromLines(strings.Split(content, "\n"), 1, 14),
							Score:       120,
							SourceKind:  kind,
							SourceBadge: badge,
							ReadOnly:    true,
							Content:     content,
						}}
					}
				}
			}
		}
		return nil
	}

	if targetPkg == "" {
		return nil
	}

	dir, badge, kind, vPrefix := resolveGoImportDir(targetPkg, curFile, rootDir, ge)
	if dir == "" {
		return nil
	}
	return searchGoPkgDir(dir, badge, kind, vPrefix, symbol, targetReceiver, isCall)
}

func findGoStdlibInterfaceMethod(pkgPath, ifaceName, methodName string) []SymbolDef {
	ge := getGoEnv()
	if ge.goroot == "" {
		return nil
	}
	dir := filepath.Join(ge.goroot, "src", filepath.FromSlash(pkgPath))
	if !dirExists(dir) {
		return nil
	}
	badge := "Go SDK"
	if ge.version != "" {
		badge = "Go " + ge.version
	}
	pkg := loadGoPkgDir(dir, badge, "go-stdlib", ExternalPrefix+"go-sdk/"+pkgPath+"/")
	if pkg == nil {
		return nil
	}
	var out []SymbolDef
	for _, sy := range pkg.syms {
		if sy.Name == methodName && sy.Kind == "method" && sy.Receiver == ifaceName {
			sy.Name = pkgPath + "." + ifaceName + "." + methodName
			sy.Kind = "interface"
			out = append(out, sy)
		}
	}
	return out
}

func resolveExternalVirtualDir(vPath string, ge goEnvInfo) string {
	slash := filepath.ToSlash(vPath)
	if strings.HasPrefix(slash, ExternalPrefix+"go-sdk/") && ge.goroot != "" {
		rel := strings.TrimPrefix(slash, ExternalPrefix+"go-sdk/")
		return filepath.Join(ge.goroot, "src", filepath.FromSlash(filepath.Dir(rel)))
	}
	if strings.HasPrefix(slash, ExternalPrefix+"go-mod/") && ge.gomodcache != "" {
		rel := strings.TrimPrefix(slash, ExternalPrefix+"go-mod/")
		return filepath.Join(ge.gomodcache, filepath.FromSlash(filepath.Dir(rel)))
	}
	return ""
}

func externalPrefixMeta(vPath string, ge goEnvInfo) (badge, kind, vPrefix string) {
	slash := filepath.ToSlash(vPath)
	dirSlash := filepath.ToSlash(filepath.Dir(slash)) + "/"
	if strings.HasPrefix(slash, ExternalPrefix+"go-sdk/") {
		b := "Go SDK"
		if ge.version != "" {
			b = "Go " + ge.version
		}
		return b, "go-stdlib", dirSlash
	}
	return "Go Module", "go-mod", dirSlash
}

func resolveGoImportDir(importPath, curFile, rootDir string, ge goEnvInfo) (dir, badge, kind, vPrefix string) {
	importPath = strings.TrimSpace(importPath)
	if importPath == "" {
		return "", "", "", ""
	}
	// 1. Check project vendor/<importPath> first if present
	if rootDir != "" {
		for _, base := range candidateModuleDirs(curFile, rootDir) {
			vd := filepath.Join(base, "vendor", filepath.FromSlash(importPath))
			if dirExists(vd) {
				return vd, "Vendor", "go-mod", ExternalPrefix + "vendor/" + importPath + "/"
			}
		}
	}

	// 2. Check GOROOT/src/<importPath> (Go standard library — packages without a dot in first segment)
	firstSeg := importPath
	if idx := strings.IndexByte(importPath, '/'); idx >= 0 {
		firstSeg = importPath[:idx]
	}
	if !strings.Contains(firstSeg, ".") && ge.goroot != "" {
		stdDir := filepath.Join(ge.goroot, "src", filepath.FromSlash(importPath))
		if dirExists(stdDir) {
			b := "Go SDK"
			if ge.version != "" {
				b = "Go " + ge.version
			}
			return stdDir, b, "go-stdlib", ExternalPrefix + "go-sdk/" + importPath + "/"
		}
	}

	// 3. Resolve third-party module via go.mod (requires + replaces) -> GOMODCACHE
	if ge.gomodcache != "" {
		reqs, replaces := parseGoModNear(curFile, rootDir)
		// Match longest module prefix
		bestMod := ""
		for mod := range replaces {
			if importPath == mod || strings.HasPrefix(importPath, mod+"/") {
				if len(mod) > len(bestMod) {
					bestMod = mod
				}
			}
		}
		if bestMod != "" {
			rep := replaces[bestMod]
			sub := strings.TrimPrefix(strings.TrimPrefix(importPath, bestMod), "/")
			if strings.HasPrefix(rep, ".") || strings.HasPrefix(rep, "/") {
				localDir := rep
				if !filepath.IsAbs(localDir) && rootDir != "" {
					localDir = filepath.Join(rootDir, localDir)
				}
				cand := filepath.Join(localDir, filepath.FromSlash(sub))
				if dirExists(cand) {
					return cand, "Go Module", "go-mod", ExternalPrefix + "go-mod/" + importPath + "/"
				}
			}
		}

		bestMod = ""
		bestVer := ""
		for mod, ver := range reqs {
			if importPath == mod || strings.HasPrefix(importPath, mod+"/") {
				if len(mod) > len(bestMod) {
					bestMod = mod
					bestVer = ver
				}
			}
		}
		if bestMod != "" && bestVer != "" {
			sub := strings.TrimPrefix(strings.TrimPrefix(importPath, bestMod), "/")
			escaped := escapeGoModPath(bestMod) + "@" + bestVer
			cand := filepath.Join(ge.gomodcache, filepath.FromSlash(escaped), filepath.FromSlash(sub))
			if dirExists(cand) {
				return cand, "Go Module", "go-mod", ExternalPrefix + "go-mod/" + escaped + "/" + subSlash(sub)
			}
		}

		// Fallback: probe GOMODCACHE by globbing `<escaped-prefix>@*`
		segs := strings.Split(importPath, "/")
		for n := len(segs); n >= 2; n-- {
			modPrefix := strings.Join(segs[:n], "/")
			sub := strings.Join(segs[n:], "/")
			pattern := filepath.Join(ge.gomodcache, filepath.FromSlash(escapeGoModPath(modPrefix))+"@*")
			matches, _ := filepath.Glob(pattern)
			if len(matches) > 0 {
				sort.Sort(sort.Reverse(sort.StringSlice(matches)))
				for _, mDir := range matches {
					cand := filepath.Join(mDir, filepath.FromSlash(sub))
					if dirExists(cand) {
						relCache, _ := filepath.Rel(ge.gomodcache, cand)
						return cand, "Go Module", "go-mod", ExternalPrefix + "go-mod/" + filepath.ToSlash(relCache) + "/"
					}
				}
			}
		}
	}
	return "", "", "", ""
}

func subSlash(s string) string {
	if s == "" {
		return ""
	}
	return strings.Trim(s, "/") + "/"
}

func escapeGoModPath(p string) string {
	var b strings.Builder
	for _, r := range p {
		if unicode.IsUpper(r) {
			b.WriteByte('!')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func candidateModuleDirs(curFile, rootDir string) []string {
	var dirs []string
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" {
			return
		}
		clean := filepath.Clean(d)
		if !seen[clean] {
			seen[clean] = true
			dirs = append(dirs, clean)
		}
	}
	if rootDir != "" && curFile != "" && !IsExternalPath(curFile) {
		cur := filepath.Dir(filepath.Join(rootDir, filepath.FromSlash(curFile)))
		rootClean := filepath.Clean(rootDir)
		for i := 0; i < 8; i++ {
			add(cur)
			if cur == rootClean || cur == filepath.Dir(cur) {
				break
			}
			cur = filepath.Dir(cur)
		}
	}
	add(rootDir)
	return dirs
}

func parseGoModNear(curFile, rootDir string) (requires map[string]string, replaces map[string]string) {
	requires = map[string]string{}
	replaces = map[string]string{}
	for _, d := range candidateModuleDirs(curFile, rootDir) {
		raw, err := os.ReadFile(filepath.Join(d, "go.mod"))
		if err != nil {
			continue
		}
		inReq := false
		inRep := false
		sc := bufio.NewScanner(strings.NewReader(string(raw)))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if idx := strings.Index(line, "//"); idx >= 0 {
				line = strings.TrimSpace(line[:idx])
			}
			if line == "" {
				continue
			}
			if line == ")" {
				inReq, inRep = false, false
				continue
			}
			if strings.HasPrefix(line, "require (") {
				inReq = true
				continue
			}
			if strings.HasPrefix(line, "replace (") {
				inRep = true
				continue
			}
			if strings.HasPrefix(line, "require ") {
				fields := strings.Fields(strings.TrimPrefix(line, "require "))
				if len(fields) >= 2 {
					requires[fields[0]] = fields[1]
				}
				continue
			}
			if strings.HasPrefix(line, "replace ") {
				if left, right, ok := strings.Cut(strings.TrimPrefix(line, "replace "), "=>"); ok {
					lf := strings.Fields(left)
					rf := strings.Fields(right)
					if len(lf) >= 1 && len(rf) >= 1 {
						replaces[lf[0]] = rf[0]
					}
				}
				continue
			}
			if inReq {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					requires[fields[0]] = fields[1]
				}
			} else if inRep {
				if left, right, ok := strings.Cut(line, "=>"); ok {
					lf := strings.Fields(left)
					rf := strings.Fields(right)
					if len(lf) >= 1 && len(rf) >= 1 {
						replaces[lf[0]] = rf[0]
					}
				}
			}
		}
		if len(requires) > 0 || len(replaces) > 0 {
			return requires, replaces
		}
	}
	return requires, replaces
}

func loadGoPkgDir(dir, badge, kind, vPrefix string) *goPkgSymbols {
	clean := filepath.Clean(dir)
	goPkgMu.RLock()
	cached, ok := goPkgCache[clean]
	goPkgMu.RUnlock()
	if ok {
		return cached
	}
	entries, err := os.ReadDir(clean)
	if err != nil {
		return nil
	}
	pkg := &goPkgSymbols{
		dir:     clean,
		badge:   badge,
		kind:    kind,
		vPrefix: vPrefix,
		files:   map[string]string{},
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil || info.Size() > 1024*1024 {
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(clean, e.Name()))
		if rerr != nil {
			continue
		}
		content := string(raw)
		vFile := vPrefix + e.Name()
		pkg.files[vFile] = content
		lines := strings.Split(content, "\n")
		for _, sy := range ExtractFileSymbols(vFile, content) {
			sy.Excerpt = excerptFromLines(lines, sy.Line, 15)
			sy.SourceKind = kind
			sy.SourceBadge = badge
			sy.ReadOnly = true
			sy.Content = content
			pkg.syms = append(pkg.syms, sy)
		}
	}
	goPkgMu.Lock()
	goPkgCache[clean] = pkg
	goPkgMu.Unlock()
	return pkg
}

func searchGoPkgDir(dir, badge, kind, vPrefix, symbol, receiverHint string, isCall bool) []SymbolDef {
	pkg := loadGoPkgDir(dir, badge, kind, vPrefix)
	if pkg == nil {
		return nil
	}
	var out []SymbolDef
	for _, sy := range pkg.syms {
		if sy.Name != symbol {
			continue
		}
		sc := 90
		if isCall && (sy.Kind == "func" || sy.Kind == "method") {
			sc += 45
		}
		if receiverHint != "" {
			if strings.EqualFold(cleanReceiverType(sy.Receiver), receiverHint) {
				sc += 160
			} else if sy.Receiver == "" && sy.Kind == "func" {
				sc += 40
			}
		} else if sy.Receiver == "" {
			// Package-qualified call `fmt.Println` prefers top-level package funcs/types over methods
			sc += 70
		}
		sy.Score = sc
		out = append(out, sy)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].File < out[j].File
	})
	return out
}

func isGoBuiltinSymbol(name string) bool {
	switch name {
	case "append", "cap", "clear", "close", "complex", "copy", "delete", "imag", "len",
		"make", "max", "min", "new", "panic", "print", "println", "real", "recover",
		"any", "comparable", "error", "bool", "byte", "rune", "string",
		"int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
		"float32", "float64", "complex64", "complex128":
		return true
	}
	return false
}

/* ── Java JDK src.zip & Maven Local Repository Resolver ───────────────────── */

type jdkSrcIndex struct {
	zipPath  string
	jdkLabel string
	byFQN    map[string]string   // "java.lang.StringBuilder" -> zip entry name
	bySimple map[string][]string // "StringBuilder" -> zip entry names
}

var (
	jdkIdxOnce sync.Once
	cachedJDK  *jdkSrcIndex

	javaSrcMu    sync.RWMutex
	javaSrcCache = map[string]string{} // virtualPath -> source content

	mavenJarMu    sync.RWMutex
	mavenJarIndex = map[string]string{} // fqn -> jarPath (sources.jar preferred)
)

func getJDKSourceIndex() *jdkSrcIndex {
	jdkIdxOnce.Do(func() {
		zipPath, label := findJDKSourceZip()
		if zipPath == "" {
			return
		}
		zr, err := zip.OpenReader(zipPath)
		if err != nil {
			return
		}
		defer zr.Close()
		idx := &jdkSrcIndex{
			zipPath:  zipPath,
			jdkLabel: label,
			byFQN:    map[string]string{},
			bySimple: map[string][]string{},
		}
		for _, f := range zr.File {
			if !strings.HasSuffix(f.Name, ".java") || strings.HasSuffix(f.Name, "package-info.java") || strings.HasSuffix(f.Name, "module-info.java") {
				continue
			}
			// JDK 9+ entries look like `java.base/java/lang/StringBuilder.java`; JDK 8 looks like `java/lang/StringBuilder.java`
			rel := f.Name
			if idxSlash := strings.IndexByte(rel, '/'); idxSlash > 0 {
				first := rel[:idxSlash]
				if strings.Contains(first, ".") && (strings.HasPrefix(first, "java.") || strings.HasPrefix(first, "jdk.") || strings.HasPrefix(first, "javafx.")) {
					rel = rel[idxSlash+1:]
				}
			}
			fqn := strings.ReplaceAll(strings.TrimSuffix(rel, ".java"), "/", ".")
			simple := strings.TrimSuffix(filepath.Base(rel), ".java")
			idx.byFQN[fqn] = f.Name
			idx.bySimple[simple] = append(idx.bySimple[simple], f.Name)
		}
		cachedJDK = idx
	})
	return cachedJDK
}

func findJDKSourceZip() (string, string) {
	var homes []string
	if jh := strings.TrimSpace(os.Getenv("JAVA_HOME")); jh != "" {
		homes = append(homes, jh)
	}
	if matches, err := filepath.Glob("/Library/Java/JavaVirtualMachines/*/Contents/Home"); err == nil {
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		homes = append(homes, matches...)
	}
	if matches, err := filepath.Glob("/opt/homebrew/opt/openjdk*/libexec/openjdk.jdk/Contents/Home"); err == nil {
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		homes = append(homes, matches...)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, pat := range []string{
			filepath.Join(home, "Library", "Java", "JavaVirtualMachines", "*", "Contents", "Home"),
			filepath.Join(home, ".sdkman", "candidates", "java", "*"),
		} {
			if matches, merr := filepath.Glob(pat); merr == nil {
				sort.Sort(sort.Reverse(sort.StringSlice(matches)))
				homes = append(homes, matches...)
			}
		}
	}
	seen := map[string]bool{}
	for _, h := range homes {
		clean := filepath.Clean(h)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		for _, sub := range []string{filepath.Join("lib", "src.zip"), "src.zip"} {
			cand := filepath.Join(clean, sub)
			if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
				label := "JDK"
				if raw, rerr := os.ReadFile(filepath.Join(clean, "release")); rerr == nil {
					for _, ln := range strings.Split(string(raw), "\n") {
						if strings.HasPrefix(ln, "JAVA_VERSION=") {
							v := strings.Trim(strings.TrimPrefix(ln, "JAVA_VERSION="), `"`)
							if major := strings.SplitN(strings.TrimPrefix(v, "1."), ".", 2)[0]; major != "" {
								label = "JDK " + major
							}
							break
						}
					}
				}
				return cand, label
			}
		}
	}
	return "", ""
}

func findJavaExternalDefs(symbol, qualifier string, isCall bool, curFile, curContent, rootDir string) []SymbolDef {
	imports, wildcards, pkgName := extractJavaImports(curContent)

	// Candidate target classes to inspect for `symbol`
	var targetClasses []string
	addTarget := func(fqn string) {
		fqn = strings.TrimSpace(fqn)
		if fqn == "" {
			return
		}
		for _, existing := range targetClasses {
			if existing == fqn {
				return
			}
		}
		targetClasses = append(targetClasses, fqn)
	}

	resolveSimpleToFQN := func(simple string) []string {
		if simple == "" {
			return nil
		}
		var out []string
		if strings.Contains(simple, ".") {
			return []string{simple}
		}
		if fqn, ok := imports[simple]; ok {
			out = append(out, fqn)
		}
		if pkgName != "" {
			out = append(out, pkgName+"."+simple)
		}
		// Implicit java.lang.*
		out = append(out, "java.lang."+simple)
		for _, wc := range wildcards {
			out = append(out, wc+"."+simple)
		}
		return out
	}

	wantMember := false
	if qualifier != "" {
		wantMember = true
		if qualifier == "this" {
			// Already handled by workspace or current file
			if IsExternalPath(curFile) {
				if defs := searchInVirtualJavaContent(curFile, curContent, symbol, isCall); len(defs) > 0 {
					return defs
				}
			}
		} else if qualifier == "super" {
			enclosing := findJavaEnclosingType(curContent)
			for _, p := range parseJavaClassParents(curContent, enclosing) {
				for _, fqn := range resolveSimpleToFQN(p) {
					addTarget(fqn)
				}
			}
		} else if unicode.IsUpper([]rune(qualifier)[0]) {
			// Static call or nested class: `Objects.requireNonNull`, `SpringApplication.run`, `Collectors.toList`
			for _, fqn := range resolveSimpleToFQN(qualifier) {
				addTarget(fqn)
			}
		} else {
			// Instance variable: `sb.append(...)`, `list.stream()`, `log.info(...)`, `userAgent.getOperatingSystem()`
			_, tName := inferVarType(curContent, qualifier)
			if tName != "" {
				for _, fqn := range resolveSimpleToFQN(tName) {
					addTarget(fqn)
				}
			}
		}
	} else {
		// Unqualified: class/interface/annotation name itself (e.g. `StringBuilder`, `List`, `RestController`, `Override`)
		for _, fqn := range resolveSimpleToFQN(symbol) {
			addTarget(fqn)
		}
		// Or unqualified method call inherited from a JDK/Maven superclass (e.g. `toString()`, `getClass()`)
		if isCall {
			wantMember = true
			enclosing := findJavaEnclosingType(curContent)
			for _, p := range parseJavaClassParents(curContent, enclosing) {
				for _, fqn := range resolveSimpleToFQN(p) {
					addTarget(fqn)
				}
			}
			addTarget("java.lang.Object")
		}
	}

	// 1. Try JDK src.zip (including up to 3 superclass/interface hops for inherited methods like List.stream -> Collection.stream!)
	if jdk := getJDKSourceIndex(); jdk != nil {
		for _, fqn := range targetClasses {
			if defs := lookupInJDKHierarchy(jdk, fqn, symbol, wantMember, isCall, 0, map[string]bool{}); len(defs) > 0 {
				return defs
			}
		}
		// Last-resort lookup by simple class name in JDK when not imported explicitly (e.g. from wildcard or annotation)
		if !wantMember {
			if entries := jdk.bySimple[symbol]; len(entries) > 0 {
				if defs := readJDKEntryDefs(jdk, entries[0], symbol, false, isCall); len(defs) > 0 {
					return defs
				}
			}
		}
	}

	// 2. Try Maven ~/.m2/repository (`*-sources.jar` first, then `javap -p` decompiled stub!)
	for _, fqn := range targetClasses {
		if strings.HasPrefix(fqn, "java.") || strings.HasPrefix(fqn, "javax.") && !strings.Contains(fqn, "servlet") {
			continue
		}
		if defs := lookupInMavenRepo(fqn, symbol, wantMember, isCall, curFile, rootDir); len(defs) > 0 {
			return defs
		}
	}

	return nil
}

func searchInVirtualJavaContent(vFile, content, symbol string, isCall bool) []SymbolDef {
	lines := strings.Split(content, "\n")
	badge := "JDK"
	kind := "jdk"
	if strings.Contains(vFile, "/maven") {
		badge = "Maven 源码"
		kind = "maven-src"
	}
	var out []SymbolDef
	for _, sy := range ExtractFileSymbols(vFile, content) {
		if sy.Name != symbol {
			continue
		}
		sy.Excerpt = excerptFromLines(lines, sy.Line, 15)
		sy.Score = 110
		if isCall && sy.Kind == "method" {
			sy.Score += 40
		}
		sy.SourceKind = kind
		sy.SourceBadge = badge
		sy.ReadOnly = true
		sy.Content = content
		out = append(out, sy)
	}
	return out
}

func lookupInJDKHierarchy(jdk *jdkSrcIndex, fqn, symbol string, wantMember, isCall bool, depth int, visited map[string]bool) []SymbolDef {
	if depth > 3 || visited[fqn] {
		return nil
	}
	visited[fqn] = true
	entry, ok := jdk.byFQN[fqn]
	if !ok {
		return nil
	}
	defs := readJDKEntryDefs(jdk, entry, symbol, wantMember, isCall)
	if len(defs) > 0 {
		return defs
	}
	if !wantMember {
		return nil
	}
	// Method not declared directly on `fqn` (e.g. `List.stream()` is on `Collection`, `StringBuilder.length()` on `AbstractStringBuilder`) -> walk parents!
	vFile := ExternalPrefix + "jdk/" + stripJDKModulePrefix(entry)
	content := readZipEntryCached(jdk.zipPath, entry, vFile)
	if content == "" {
		return nil
	}
	simple := fqn[strings.LastIndex(fqn, ".")+1:]
	impMap, wilds, pkg := extractJavaImports(content)
	for _, parent := range parseJavaClassParents(content, simple) {
		var pFQNs []string
		if f, ok := impMap[parent]; ok {
			pFQNs = append(pFQNs, f)
		}
		if pkg != "" {
			pFQNs = append(pFQNs, pkg+"."+parent)
		}
		pFQNs = append(pFQNs, "java.lang."+parent)
		for _, wc := range wilds {
			pFQNs = append(pFQNs, wc+"."+parent)
		}
		for _, pf := range pFQNs {
			if found := lookupInJDKHierarchy(jdk, pf, symbol, true, isCall, depth+1, visited); len(found) > 0 {
				return found
			}
		}
	}
	return nil
}

func stripJDKModulePrefix(entry string) string {
	if idx := strings.IndexByte(entry, '/'); idx > 0 {
		first := entry[:idx]
		if strings.Contains(first, ".") {
			return entry[idx+1:]
		}
	}
	return entry
}

func readJDKEntryDefs(jdk *jdkSrcIndex, entry, symbol string, wantMember, isCall bool) []SymbolDef {
	vFile := ExternalPrefix + "jdk/" + stripJDKModulePrefix(entry)
	content := readZipEntryCached(jdk.zipPath, entry, vFile)
	if content == "" {
		return nil
	}
	return extractExternalJavaMatches(vFile, content, symbol, wantMember, isCall, "jdk", jdk.jdkLabel)
}

func extractExternalJavaMatches(vFile, content, symbol string, wantMember, isCall bool, srcKind, badge string) []SymbolDef {
	lines := strings.Split(content, "\n")
	syms := ExtractFileSymbols(vFile, content)
	var out []SymbolDef
	for _, sy := range syms {
		if sy.Name != symbol {
			continue
		}
		sc := 100
		if wantMember && sy.Kind == "method" {
			sc += 60
		} else if !wantMember && (sy.Kind == "class" || sy.Kind == "interface" || sy.Kind == "enum" || sy.Kind == "record") {
			sc += 70
		}
		if isCall && sy.Kind == "method" {
			sc += 35
		}
		sy.Excerpt = excerptFromLines(lines, sy.Line, 15)
		sy.Score = sc
		sy.SourceKind = srcKind
		sy.SourceBadge = badge
		sy.ReadOnly = true
		sy.Content = content
		out = append(out, sy)
	}
	// Fallback: if searching for a member (e.g. `System.out` static field or annotation element) that isn't a method
	if len(out) == 0 && wantMember {
		for i, raw := range lines {
			t := strings.TrimSpace(raw)
			if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "/*") {
				continue
			}
			if idx := findWordIndex(raw, symbol); idx >= 0 {
				if strings.Contains(t, "public ") || strings.Contains(t, "protected ") || strings.Contains(t, symbol+"(") {
					out = append(out, SymbolDef{
						Name:        symbol,
						Kind:        "field",
						Signature:   t,
						File:        vFile,
						Line:        i + 1,
						Col:         idx + 1,
						Pkg:         filepath.Base(filepath.Dir(vFile)),
						Excerpt:     excerptFromLines(lines, i+1, 12),
						Score:       85,
						SourceKind:  srcKind,
						SourceBadge: badge,
						ReadOnly:    true,
						Content:     content,
					})
					break
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

func readZipEntryCached(zipPath, entryName, cacheKey string) string {
	javaSrcMu.RLock()
	if s, ok := javaSrcCache[cacheKey]; ok {
		javaSrcMu.RUnlock()
		return s
	}
	javaSrcMu.RUnlock()

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return ""
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == entryName {
			rc, err := f.Open()
			if err != nil {
				return ""
			}
			defer rc.Close()
			raw, err := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
			if err != nil {
				return ""
			}
			txt := string(raw)
			javaSrcMu.Lock()
			javaSrcCache[cacheKey] = txt
			javaSrcMu.Unlock()
			return txt
		}
	}
	return ""
}

func lookupInMavenRepo(fqn, symbol string, wantMember, isCall bool, curFile, rootDir string) []SymbolDef {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	m2 := filepath.Join(home, ".m2", "repository")
	if !dirExists(m2) {
		return nil
	}
	entryJava := strings.ReplaceAll(fqn, ".", "/") + ".java"
	entryClass := strings.ReplaceAll(fqn, ".", "/") + ".class"

	// Check cache first
	mavenJarMu.RLock()
	cachedJar := mavenJarIndex[fqn]
	mavenJarMu.RUnlock()

	jarCandidates := findMavenCandidateJars(m2, fqn)
	if cachedJar != "" {
		jarCandidates = append([]string{cachedJar}, jarCandidates...)
	}

	// Pass 1: try *-sources.jar for REAL Java source code!
	for _, jp := range jarCandidates {
		if !strings.HasSuffix(jp, "-sources.jar") {
			continue
		}
		vFile := ExternalPrefix + "maven-src/" + entryJava
		if content := readZipEntryCached(jp, entryJava, vFile); content != "" {
			mavenJarMu.Lock()
			mavenJarIndex[fqn] = jp
			mavenJarMu.Unlock()
			if defs := extractExternalJavaMatches(vFile, content, symbol, wantMember, isCall, "maven-src", "Maven 源码"); len(defs) > 0 {
				return defs
			}
		}
	}

	// Pass 2: binary .jar containing .class -> run `javap -p` (cached!) for IDEA-style decompiled stub!
	for _, jp := range jarCandidates {
		if strings.HasSuffix(jp, "-sources.jar") || strings.HasSuffix(jp, "-javadoc.jar") {
			continue
		}
		if !zipContainsEntry(jp, entryClass) {
			continue
		}
		mavenJarMu.Lock()
		mavenJarIndex[fqn] = jp
		mavenJarMu.Unlock()

		vFile := ExternalPrefix + "maven-decompiled/" + entryJava
		stub := decompileClassWithJavap(jp, fqn, vFile)
		if stub == "" {
			continue
		}
		if defs := extractExternalJavaMatches(vFile, stub, symbol, wantMember, isCall, "maven-class", "Maven 反编译"); len(defs) > 0 {
			return defs
		}
		// Fallback to class header line if symbol wasn't directly matched (e.g. inherited method)
		lines := strings.Split(stub, "\n")
		for i, ln := range lines {
			if strings.Contains(ln, "class ") || strings.Contains(ln, "interface ") || strings.Contains(ln, "enum ") {
				return []SymbolDef{{
					Name:        fqn[strings.LastIndex(fqn, ".")+1:],
					Kind:        "class",
					Signature:   strings.TrimSpace(ln),
					File:        vFile,
					Line:        i + 1,
					Col:         1,
					Pkg:         filepath.Base(filepath.Dir(vFile)),
					Excerpt:     excerptFromLines(lines, i+1, 15),
					Score:       80,
					SourceKind:  "maven-class",
					SourceBadge: "Maven 反编译",
					ReadOnly:    true,
					Content:     stub,
				}}
			}
		}
	}
	return nil
}

func findMavenCandidateJars(m2, fqn string) []string {
	parts := strings.Split(fqn, ".")
	if len(parts) < 3 {
		return nil
	}
	// Search matching package prefix folders inside ~/.m2/repository (e.g. org/springframework/boot, org/slf4j, com/baomidou)
	var roots []string
	if len(parts) >= 4 {
		roots = append(roots, filepath.Join(m2, parts[0], parts[1], parts[2]))
	}
	roots = append(roots, filepath.Join(m2, parts[0], parts[1]))

	var sourcesJars, binJars []string
	seen := map[string]bool{}
	for _, r := range roots {
		if !dirExists(r) {
			continue
		}
		count := 0
		_ = filepath.WalkDir(r, func(p string, d os.DirEntry, err error) error {
			if err != nil || count > 180 {
				return filepath.SkipDir
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".jar") || strings.HasSuffix(name, "-javadoc.jar") || strings.HasSuffix(name, "-tests.jar") {
				return nil
			}
			if seen[p] {
				return nil
			}
			seen[p] = true
			count++
			if strings.HasSuffix(name, "-sources.jar") {
				sourcesJars = append(sourcesJars, p)
			} else {
				binJars = append(binJars, p)
			}
			return nil
		})
		if len(sourcesJars)+len(binJars) > 0 {
			break
		}
	}
	// Prefer latest versions first
	sort.Sort(sort.Reverse(sort.StringSlice(sourcesJars)))
	sort.Sort(sort.Reverse(sort.StringSlice(binJars)))
	return append(sourcesJars, binJars...)
}

func zipContainsEntry(zipPath, entry string) bool {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return false
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == entry {
			return true
		}
	}
	return false
}

func decompileClassWithJavap(jarPath, fqn, cacheKey string) string {
	javaSrcMu.RLock()
	if s, ok := javaSrcCache[cacheKey]; ok {
		javaSrcMu.RUnlock()
		return s
	}
	javaSrcMu.RUnlock()

	javapBin := findJavapBinary()
	if javapBin == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, javapBin, "-p", "-cp", jarPath, fqn).Output()
	if err != nil || len(out) == 0 {
		return ""
	}
	header := fmt.Sprintf("// Decompiled class signature via javap (Read-Only)\n// Source JAR: %s\n// Class: %s\n\n", filepath.Base(jarPath), fqn)
	txt := header + string(out)
	javaSrcMu.Lock()
	javaSrcCache[cacheKey] = txt
	javaSrcMu.Unlock()
	return txt
}

func findJavapBinary() string {
	if p, err := exec.LookPath("javap"); err == nil {
		return p
	}
	if jh := strings.TrimSpace(os.Getenv("JAVA_HOME")); jh != "" {
		cand := filepath.Join(jh, "bin", "javap")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	if matches, err := filepath.Glob("/Library/Java/JavaVirtualMachines/*/Contents/Home/bin/javap"); err == nil && len(matches) > 0 {
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		return matches[0]
	}
	return ""
}

func extractJavaImports(content string) (exact map[string]string, wildcards []string, pkgName string) {
	exact = map[string]string{}
	for _, raw := range strings.Split(content, "\n") {
		t := strings.TrimSpace(raw)
		if strings.HasPrefix(t, "package ") && strings.HasSuffix(t, ";") {
			pkgName = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "package "), ";"))
			continue
		}
		if strings.HasPrefix(t, "import ") && strings.HasSuffix(t, ";") {
			imp := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "import "), ";"))
			imp = strings.TrimSpace(strings.TrimPrefix(imp, "static "))
			if strings.HasSuffix(imp, ".*") {
				wildcards = append(wildcards, strings.TrimSuffix(imp, ".*"))
			} else if idx := strings.LastIndex(imp, "."); idx > 0 {
				exact[imp[idx+1:]] = imp
			}
		}
	}
	return exact, wildcards, pkgName
}

func findJavaEnclosingType(content string) string {
	for _, raw := range strings.Split(content, "\n") {
		t := strings.TrimSpace(reJavaAnnotLead.ReplaceAllString(strings.TrimSpace(raw), ""))
		if m := reJavaTypeDecl.FindStringSubmatch(t); len(m) == 3 {
			return m[2]
		}
	}
	return ""
}

func parseJavaClassParents(content, className string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(content, "\n") {
		t := strings.TrimSpace(raw)
		if className != "" && !strings.Contains(t, " "+className) {
			continue
		}
		if !strings.Contains(t, "extends ") && !strings.Contains(t, "implements ") {
			continue
		}
		// Strip generic parameters `<...>` cleanly before splitting
		stripped := stripBalancedAngles(t)
		for _, kw := range []string{"extends ", "implements "} {
			if idx := strings.Index(stripped, kw); idx >= 0 {
				rest := stripped[idx+len(kw):]
				for _, stop := range []string{"implements ", "extends ", "{", "permits "} {
					if si := strings.Index(rest, stop); si >= 0 {
						rest = rest[:si]
					}
				}
				for _, tok := range strings.Split(rest, ",") {
					nm := strings.TrimSpace(tok)
					if nm != "" && isValidIdent(nm) && !seen[nm] {
						seen[nm] = true
						out = append(out, nm)
					}
				}
			}
		}
	}
	return out
}

func stripBalancedAngles(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

/* ── Node / TypeScript node_modules (.d.ts / .ts) Resolver ────────────────── */

func findNodeExternalDefs(symbol, qualifier string, isCall bool, curFile, curContent, rootDir string) []SymbolDef {
	if rootDir == "" {
		return nil
	}
	imports := extractImportHints(curContent)
	pkgSpec := imports[symbol]
	if pkgSpec == "" && qualifier != "" {
		pkgSpec = imports[qualifier]
	}
	if pkgSpec == "" || strings.HasPrefix(pkgSpec, ".") {
		return nil
	}
	// Walk up to nearest node_modules/<pkgSpec>
	for _, base := range candidateModuleDirs(curFile, rootDir) {
		for _, candPkg := range []string{
			filepath.Join(base, "node_modules", filepath.FromSlash(pkgSpec)),
			filepath.Join(base, "node_modules", "@types", filepath.FromSlash(pkgSpec)),
		} {
			entry := resolveNodePkgEntry(candPkg)
			if entry == "" {
				continue
			}
			raw, err := os.ReadFile(entry)
			if err != nil {
				continue
			}
			content := string(raw)
			vFile := ExternalPrefix + "node/" + pkgSpec + "/" + filepath.Base(entry)
			lines := strings.Split(content, "\n")
			for _, sy := range ExtractFileSymbols(vFile, content) {
				if sy.Name == symbol {
					sy.Excerpt = excerptFromLines(lines, sy.Line, 15)
					sy.Score = 105
					sy.SourceKind = "node-mod"
					sy.SourceBadge = "node_modules"
					sy.ReadOnly = true
					sy.Content = content
					return []SymbolDef{sy}
				}
			}
			// Fallback regex line search in .d.ts (`export declare function foo`, `foo(`)
			for i, ln := range lines {
				if findWordIndex(ln, symbol) >= 0 && (strings.Contains(ln, "declare ") || strings.Contains(ln, "export ") || strings.Contains(ln, "interface ") || strings.Contains(ln, symbol+"(")) {
					return []SymbolDef{{
						Name:        symbol,
						Kind:        "func",
						Signature:   strings.TrimSpace(ln),
						File:        vFile,
						Line:        i + 1,
						Col:         max(1, findWordIndex(ln, symbol)+1),
						Pkg:         pkgSpec,
						Excerpt:     excerptFromLines(lines, i+1, 14),
						Score:       95,
						SourceKind:  "node-mod",
						SourceBadge: "node_modules",
						ReadOnly:    true,
						Content:     content,
					}}
				}
			}
		}
	}
	return nil
}

func resolveNodePkgEntry(pkgDir string) string {
	if !dirExists(pkgDir) {
		return ""
	}
	if raw, err := os.ReadFile(filepath.Join(pkgDir, "package.json")); err == nil {
		var meta struct {
			Types   string `json:"types"`
			Typings string `json:"typings"`
			Main    string `json:"main"`
		}
		if json.Unmarshal(raw, &meta) == nil {
			for _, rel := range []string{meta.Types, meta.Typings, meta.Main} {
				if rel == "" {
					continue
				}
				full := filepath.Join(pkgDir, filepath.FromSlash(rel))
				if fi, serr := os.Stat(full); serr == nil && !fi.IsDir() {
					return full
				}
			}
		}
	}
	for _, f := range []string{"index.d.ts", "index.ts", "index.js"} {
		full := filepath.Join(pkgDir, f)
		if fi, serr := os.Stat(full); serr == nil && !fi.IsDir() {
			return full
		}
	}
	return ""
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
