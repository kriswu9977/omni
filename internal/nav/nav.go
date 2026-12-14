package nav

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// UsageKind classifies code references per PRD 4.15 (F-NV-08/09/11).
type UsageKind string

const (
	KindImpl    UsageKind = "impl"
	KindProd    UsageKind = "code"
	KindTest    UsageKind = "test"
	KindComment UsageKind = "comment"
	KindString  UsageKind = "string"
)

// UsageScope controls IDEA-style Find Usages scope filtering:
// All, Production only (excludes unit tests), or Unit Tests only.
const (
	ScopeAll  = "all"
	ScopeProd = "prod"
	ScopeTest = "test"
)

// Usage is one reference match shown in Show Usages or the Find tool window.
type Usage struct {
	Kind      UsageKind
	File      string
	Line      int
	Col       int
	Text      string
	Enclosing string
	Write     bool
}

// IsTestFile implements PRD 4.15 test file detection across Go, Java/Kotlin, Python, Rust, and TS/JS.
func IsTestFile(path string) bool {
	p := filepath.ToSlash(strings.ToLower(path))
	base := filepath.Base(p)
	switch {
	case strings.HasSuffix(base, "_test.go"):
		return true
	case strings.Contains(p, "/src/test/") || strings.HasPrefix(p, "src/test/"):
		return true
	case strings.HasSuffix(base, "test.java") || strings.HasSuffix(base, "tests.java") || strings.HasSuffix(base, "test.kt") || strings.HasSuffix(base, "tests.kt"):
		return true
	case strings.Contains(p, "/tests/") || strings.HasPrefix(p, "tests/") || (strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py")):
		return true
	case strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") || strings.Contains(p, "/__tests__/"):
		return true
	}
	return false
}

// Classify splits references into ordered groups: Impl, Prod, Test, Comment, String.
func Classify(usages []Usage) map[UsageKind][]Usage {
	groups := map[UsageKind][]Usage{
		KindImpl:    {},
		KindProd:    {},
		KindTest:    {},
		KindComment: {},
		KindString:  {},
	}
	for _, u := range usages {
		k := u.Kind
		if k == "" {
			if IsTestFile(u.File) {
				k = KindTest
			} else {
				k = KindProd
			}
		}
		groups[k] = append(groups[k], u)
	}
	return groups
}

// FilterUsages filters usages according to scope ("all" | "prod" | "test") and showComments.
// "prod" removes all unit test usages (去单元测试 / 仅生产); "test" keeps only unit tests.
func FilterUsages(usages []Usage, scope string, showComments bool) []Usage {
	if scope == "" {
		scope = ScopeAll
	}
	var out []Usage
	for _, u := range usages {
		isCommentOrStr := u.Kind == KindComment || u.Kind == KindString
		if isCommentOrStr && !showComments {
			continue
		}
		isTest := u.Kind == KindTest || IsTestFile(u.File)
		switch scope {
		case ScopeProd:
			if isTest {
				continue
			}
		case ScopeTest:
			if !isTest {
				continue
			}
		}
		out = append(out, u)
	}
	return out
}

// ExtractSymbolAt returns the identifier under (line1, col0) in content, or the first
// declaration/call identifier on that line if the cursor rests on whitespace or punctuation.
func ExtractSymbolAt(content string, line1, col0 int) string {
	if content == "" || line1 < 1 {
		return ""
	}
	lines := strings.Split(content, "\n")
	if line1 > len(lines) {
		line1 = len(lines)
	}
	runes := []rune(lines[line1-1])
	if len(runes) == 0 {
		return ""
	}
	idx := col0
	if idx < 0 {
		idx = 0
	}
	if idx >= len(runes) {
		idx = len(runes) - 1
	}
	// If cursor is right after an identifier, step left one rune
	if !isIdentRune(runes[idx]) && idx > 0 && isIdentRune(runes[idx-1]) {
		idx--
	}
	if isIdentRune(runes[idx]) {
		lo, hi := idx, idx+1
		for lo > 0 && isIdentRune(runes[lo-1]) {
			lo--
		}
		for hi < len(runes) && isIdentRune(runes[hi]) {
			hi++
		}
		cand := string(runes[lo:hi])
		if !isStopKeyword(cand) {
			return cand
		}
	}
	// Fallback: pick first non-keyword identifier on the current line
	for i := 0; i < len(runes); i++ {
		if !isIdentStart(runes[i]) {
			continue
		}
		j := i + 1
		for j < len(runes) && isIdentRune(runes[j]) {
			j++
		}
		cand := string(runes[i:j])
		if !isStopKeyword(cand) && len(cand) >= 2 {
			return cand
		}
		i = j - 1
	}
	return ""
}

// SearchInFiles scans a real on-disk project (rootDir) or in-memory file map for word-boundary
// matches of symbol and classifies every match by UsageKind (impl / prod / test / comment / string).
func SearchInFiles(symbol string, memFiles map[string]string, rootDir string) []Usage {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return nil
	}
	const maxResults = 300
	var out []Usage

	scanContent := func(relPath, content string) {
		if len(out) >= maxResults || !strings.Contains(content, symbol) {
			return
		}
		isTest := IsTestFile(relPath)
		lines := strings.Split(content, "\n")
		curFn := ""
		inBlockComment := false
		for i, line := range lines {
			if len(out) >= maxResults {
				return
			}
			trimmed := strings.TrimSpace(line)
			if fn := quickEnclosingName(trimmed); fn != "" {
				curFn = fn
			}
			col := findWordIndex(line, symbol)
			if col >= 0 {
				kind := classifyLineUsage(line, col, symbol, isTest, inBlockComment)
				out = append(out, Usage{
					Kind:      kind,
					File:      relPath,
					Line:      i + 1,
					Col:       col + 1,
					Text:      trimmed,
					Enclosing: curFn,
				})
			}
			if strings.Contains(line, "/*") && !strings.Contains(line, "*/") {
				inBlockComment = true
			} else if strings.Contains(line, "*/") {
				inBlockComment = false
			}
		}
	}

	if rootDir != "" {
		if fi, err := os.Stat(rootDir); err == nil && fi.IsDir() {
			var paths []string
			_ = filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				name := d.Name()
				if d.IsDir() {
					switch name {
					case ".git", "node_modules", "vendor", "target", "dist", "build", ".next", ".venv", "__pycache__", ".idea", ".gradle":
						return filepath.SkipDir
					}
					return nil
				}
				if !isSearchableTextExt(filepath.Ext(name)) {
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
				if len(out) >= maxResults {
					break
				}
				if raw, err := os.ReadFile(filepath.Join(rootDir, filepath.FromSlash(rel))); err == nil {
					scanContent(rel, string(raw))
				}
			}
			return out
		}
	}

	// Fallback to in-memory files (e.g. seeded fixtures)
	keys := make([]string, 0, len(memFiles))
	for k := range memFiles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		if len(out) >= maxResults {
			break
		}
		scanContent(rel, memFiles[rel])
	}
	return out
}

func isSearchableTextExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".go", ".java", ".kt", ".kts", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs",
		".py", ".rs", ".c", ".cc", ".cpp", ".h", ".hpp", ".cs", ".rb", ".php", ".swift", ".dart",
		".sql", ".proto", ".graphql", ".vue", ".svelte", ".html", ".css", ".scss",
		".yaml", ".yml", ".json", ".toml", ".xml", ".gradle", ".sh", ".md":
		return true
	}
	return false
}

func findWordIndex(line, sym string) int {
	start := 0
	for {
		idx := strings.Index(line[start:], sym)
		if idx < 0 {
			return -1
		}
		pos := start + idx
		leftOK := pos == 0 || !isIdentRune(rune(line[pos-1]))
		end := pos + len(sym)
		rightOK := end >= len(line) || !isIdentRune(rune(line[end]))
		if leftOK && rightOK {
			return pos
		}
		start = pos + 1
	}
}

func classifyLineUsage(line string, col int, sym string, isTest, inBlockComment bool) UsageKind {
	trimmed := strings.TrimSpace(line)
	if inBlockComment || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") || strings.HasPrefix(trimmed, "#") {
		return KindComment
	}
	if lc := strings.Index(line, "//"); lc >= 0 && lc < col {
		return KindComment
	}
	// Check if match sits inside quotes on this line
	inDouble, inSingle, inBack := false, false, false
	for i := 0; i < col && i < len(line); i++ {
		ch := line[i]
		if ch == '\\' {
			i++
			continue
		}
		switch ch {
		case '"':
			if !inSingle && !inBack {
				inDouble = !inDouble
			}
		case '\'':
			if !inDouble && !inBack {
				inSingle = !inSingle
			}
		case '`':
			if !inDouble && !inSingle {
				inBack = !inBack
			}
		}
	}
	if inDouble || inSingle || inBack {
		return KindString
	}
	if isTest {
		return KindTest
	}
	// Declaration / implementation check (Go, Java/Kotlin, TS/JS, Python, Rust)
	prefix := strings.TrimSpace(line[:col])
	after := strings.TrimSpace(line[col+len(sym):])
	if strings.HasPrefix(trimmed, "func ") && (prefix == "func" || strings.HasSuffix(prefix, ")")) {
		return KindImpl
	}
	if strings.HasPrefix(trimmed, "type "+sym+" ") ||
		strings.Contains(prefix, "class") || strings.Contains(prefix, "interface") ||
		strings.Contains(prefix, "enum") || strings.Contains(prefix, "record") ||
		strings.HasPrefix(trimmed, "def "+sym) || strings.HasPrefix(trimmed, "async def "+sym) ||
		strings.HasPrefix(trimmed, "function "+sym) || strings.HasPrefix(trimmed, "export function "+sym) ||
		strings.HasPrefix(trimmed, "fn "+sym) || strings.Contains(prefix, " fn") {
		return KindImpl
	}
	// Java / Kotlin / TS method declaration: modifiers + returnType + sym(...) { or interface method;
	if strings.HasPrefix(after, "(") && prefix != "" && !strings.HasSuffix(prefix, ".") && !strings.HasSuffix(prefix, "::") &&
		!strings.Contains(prefix, "=") && !strings.HasPrefix(trimmed, "return ") &&
		!strings.HasPrefix(trimmed, "if ") && !strings.HasPrefix(trimmed, "if(") &&
		!strings.HasPrefix(trimmed, "for ") && !strings.HasPrefix(trimmed, "while ") &&
		!strings.HasPrefix(trimmed, "switch ") && !strings.HasPrefix(trimmed, "catch ") &&
		!strings.HasPrefix(trimmed, "new ") && !strings.HasPrefix(trimmed, "throw ") {
		for _, mod := range []string{"public ", "private ", "protected ", "static ", "abstract ", "override ", "final ", "synchronized ", "default ", "async ", "fun "} {
			if strings.Contains(prefix+" ", mod) {
				return KindImpl
			}
		}
		if strings.HasSuffix(trimmed, "{") || (strings.HasSuffix(trimmed, ")") && !strings.Contains(trimmed, ".")) {
			return KindImpl
		}
	}
	return KindProd
}

func quickEnclosingName(trimmed string) string {
	for _, pfx := range []string{"func ", "def ", "function ", "public ", "private ", "protected "} {
		if strings.HasPrefix(trimmed, pfx) {
			if idx := strings.IndexByte(trimmed, '('); idx > 0 {
				return strings.TrimSpace(trimmed[:idx])
			}
		}
	}
	return ""
}

func isIdentStart(r rune) bool {
	return unicode.IsLetter(r) || r == '_' || r == '$'
}

func isIdentRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

func isStopKeyword(s string) bool {
	switch s {
	case "func", "type", "var", "const", "package", "import", "return", "if", "else", "for", "range",
		"switch", "case", "default", "break", "continue", "defer", "go", "select", "struct", "interface", "map", "chan",
		"public", "private", "protected", "class", "static", "final", "void", "new", "this", "super", "extends", "implements",
		"def", "from", "with", "as", "async", "await", "let", "function", "export", "true", "false", "nil", "null", "int", "string", "bool":
		return true
	}
	return false
}
