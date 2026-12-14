package nav

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ============================================================================
// Winc-Inspired Multi-Language Definition & Local-Scope Usage Engine
// Ported and adapted for Omni from DEEIX-AI/Winc:
//   - crates/winc-editor/src/navigation/definition.rs
//   - crates/winc-editor/src/navigation/usages.rs
//   - crates/winc-app/src/app/editor/definition.rs
//
// Key capabilities:
//   1. Stateful multi-line lexical comment/string classifier (zero false hits in comments/strings).
//   2. Comprehensive multi-language declaration matcher with semantic post-checks:
//      onlyNames, returnsNothing, notAType, returnTypeAbove, inEnum.
//   3. Caret-aware local definition classification (Declaration / Binding / Assignment / Parameter):
//      - Distinguishes reassignment (`x = 2` after earlier `x := 1`) from definition.
//      - Scopes local variable / parameter usages strictly to the enclosing function.
//   4. Member-access receiver type inference (`.`, `::`, `->`, `?.`, `!.`) + Go struct-field lookup +
//      foreign-receiver disambiguation + Winc `NamedAfter` file-stem affinity + `IsRelatedLanguage`.
//   5. Live dirty-buffer overlay (searches unsaved edits across all open tabs immediately).
// ============================================================================

// DefKind mirrors Winc's definition::Kind.
type DefKind uint8

const (
	DefDeclaration DefKind = iota // func, method, class, interface, struct, type, const, field, enum
	DefBinding                    // let, var, val, local, :=, typed local init
	DefAssignment                 // bare `x = ...` (reassignment if defined earlier)
	DefParameter                  // function / method parameter
)

// LineDef is a single validated symbol definition found on a 0-based line.
type LineDef struct {
	Line     int     // 0-based line index
	RuneCol  int     // 0-based rune column of symbol start
	ByteCol  int     // 0-based byte column of symbol start
	Kind     DefKind
	Indented bool
	Text     string // trimmed line text
}

// IsLocal reports whether d is a local variable or parameter visible only inside its enclosing function.
func (d LineDef) IsLocal() bool {
	return d.Kind == DefParameter || (d.Indented && d.Kind != DefDeclaration)
}

// NameMatchKind indicates how strongly a file path stem matches a receiver type name (Winc named_after).
type NameMatchKind uint8

const (
	NameMatchNone     NameMatchKind = iota
	NameMatchContains               // e.g. UserServiceImpl.java for UserService or ISysUserService
	NameMatchExact                  // e.g. UserService.java for UserService
)

// WincResolveAction describes the structured outcome of Winc-style Go-to-Definition.
type WincResolveAction uint8

const (
	ActionNone WincResolveAction = iota
	ActionJump                   // unambiguous single target -> jump directly
	ActionChoose                 // multiple candidates -> open chooser popup
	ActionLocalUsages            // caret is on a local variable/parameter definition -> show function-scoped usages
	ActionProjectUsages          // caret is on a non-local declaration -> show project-wide usages
)

// WincResolveResult is returned by ResolveDefinitionWinc.
type WincResolveResult struct {
	Action      WincResolveAction
	Symbol      string
	Qualifier   string
	ReceiverTyp string
	Targets     []SymbolDef
	LocalUsages []Usage // populated when Action == ActionLocalUsages
}

var (
	wincNotReturnTypes = map[string]bool{
		"return": true, "new": true, "else": true, "throw": true, "await": true,
		"yield": true, "case": true, "go": true, "defer": true, "puts": true,
		"print": true, "echo": true, "not": true, "and": true, "or": true,
		"in": true, "of": true, "typeof": true, "delete": true, "raise": true,
		"do": true, "then": true, "when": true, "if": true, "while": true,
		"for": true, "switch": true, "catch": true, "using": true, "lock": true,
		"sizeof": true, "default": true, "export": true, "try": true,
		"co_await": true, "co_return": true, "co_yield": true,
	}

	wincNotTypes = map[string]bool{
		"return": true, "goto": true, "break": true, "continue": true, "throw": true,
		"delete": true, "new": true, "else": true, "case": true, "default": true,
		"import": true, "export": true, "package": true, "use": true, "using": true,
		"await": true, "yield": true, "typeof": true, "sizeof": true, "echo": true,
		"print": true, "puts": true, "from": true, "into": true, "table": true,
		"join": true, "as": true, "in": true, "of": true, "and": true, "or": true,
		"not": true, "do": true, "then": true, "set": true, "where": true,
		"on": true, "when": true, "update": true, "select": true, "by": true,
	}

	wincReferringWords = map[string]bool{
		"import": true, "use": true, "using": true, "friend": true,
		"drop": true, "alter": true, "sizeof": true, "typeof": true, "delete": true,
	}

	wincOwnReceivers = map[string]bool{
		"this": true, "self": true, "Self": true, "super": true, "base": true, "cls": true, "me": true,
	}
)

/* ── Language Family & File-Stem Affinity (Winc is_related / named_after) ── */

// LangFamily returns the canonical language family ID for a file path/extension so unrelated
// languages (e.g. .md/.json/.js when navigating from .java) are cleanly deprioritized/filtered.
func LangFamily(pathOrExt string) string {
	ext := strings.ToLower(pathOrExt)
	if !strings.HasPrefix(ext, ".") {
		ext = strings.ToLower(filepath.Ext(pathOrExt))
	}
	switch ext {
	case ".go":
		return "go"
	case ".java", ".kt", ".kts":
		return "jvm"
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte":
		return "js"
	case ".py", ".pyi":
		return "py"
	case ".rs":
		return "rust"
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".m", ".mm":
		return "c"
	case ".cs":
		return "cs"
	case ".rb":
		return "ruby"
	case ".php":
		return "php"
	case ".swift":
		return "swift"
	case ".dart":
		return "dart"
	case ".sql":
		return "sql"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".css", ".scss", ".less", ".html":
		return "web"
	case ".xml":
		return "xml"
	case ".proto":
		return "proto"
	default:
		return ext
	}
}

// IsRelatedLanguage mirrors Winc's Language::is_related.
func IsRelatedLanguage(fileA, fileB string) bool {
	fa := LangFamily(fileA)
	fb := LangFamily(fileB)
	if fa == "" || fb == "" {
		return true
	}
	if fa == fb {
		return true
	}
	// JVM + MyBatis XML mappers are related
	if (fa == "jvm" && fb == "xml") || (fa == "xml" && fb == "jvm") {
		return true
	}
	// JS/TS + HTML/CSS web templates
	if (fa == "js" && fb == "web") || (fa == "web" && fb == "js") {
		return true
	}
	return false
}

// NamedAfter mirrors Winc's definition::named_after with Java `I`-prefix interface awareness
// (e.g. `ISysUserService` matches `ISysUserService.java` exact and `SysUserServiceImpl.java` contains).
func NamedAfter(path, typeName string) NameMatchKind {
	typeName = strings.TrimSpace(typeName)
	if typeName == "" || path == "" {
		return NameMatchNone
	}
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		return NameMatchNone
	}
	if stem == typeName {
		return NameMatchExact
	}
	if strings.Contains(stem, typeName) {
		return NameMatchContains
	}
	// Java Spring convention: `ISysUserService` <-> `SysUserServiceImpl` / `SysUserService`
	if len(typeName) >= 3 && typeName[0] == 'I' && typeName[1] >= 'A' && typeName[1] <= 'Z' {
		stripped := typeName[1:]
		if stem == stripped || strings.Contains(stem, stripped) {
			return NameMatchContains
		}
	}
	// Go / Python snake_case stem matching PascalCase type (e.g. `order_service.go` for `OrderService`)
	normStem := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(stem, "_", ""), "-", ""))
	normType := strings.ToLower(strings.ReplaceAll(typeName, "_", ""))
	if normStem == normType {
		return NameMatchExact
	}
	if len(normType) >= 4 && strings.Contains(normStem, normType) {
		return NameMatchContains
	}
	return NameMatchNone
}

/* ── Stateful Multi-Line Lexer (Comment & String Exclusion) ───────────────── */

// lexTextMask returns a boolean slice of length len(lines) where each entry is a byte-level
// bitmask/slice (or helper) indicating whether (lineIdx, byteCol) falls inside a comment or string literal.
type fileLexer struct {
	lines       []string
	lineStartSt []uint8 // 0=normal, 1=block comment /*..*/, 2=backtick raw string (Go/JS), 3=triple-double (Py), 4=triple-single (Py)
	hashComment bool
	backtickStr bool
	tripleQuote bool
}

func newFileLexer(file string, lines []string) *fileLexer {
	fam := LangFamily(file)
	fl := &fileLexer{
		lines:       lines,
		lineStartSt: make([]uint8, len(lines)),
		hashComment: fam == "py" || fam == "shell" || fam == "ruby" || strings.HasSuffix(strings.ToLower(file), ".yaml") || strings.HasSuffix(strings.ToLower(file), ".yml") || strings.HasSuffix(strings.ToLower(file), ".toml"),
		backtickStr: fam == "go" || fam == "js",
		tripleQuote: fam == "py",
	}
	var st uint8
	for i, ln := range lines {
		fl.lineStartSt[i] = st
		st = fl.scanLineState(ln, st, -1, nil)
	}
	return fl
}

// isCommentOrString reports whether byteCol on 0-based lineIdx is inside a comment or string literal.
func (fl *fileLexer) isCommentOrString(lineIdx, byteCol int) bool {
	if lineIdx < 0 || lineIdx >= len(fl.lines) {
		return false
	}
	var inText bool
	fl.scanLineState(fl.lines[lineIdx], fl.lineStartSt[lineIdx], byteCol, &inText)
	return inText
}

func (fl *fileLexer) scanLineState(ln string, st uint8, queryCol int, outInText *bool) uint8 {
	n := len(ln)
	inDouble, inSingle := false, false
	setQuery := func(col int, val bool) {
		if outInText != nil && col == queryCol {
			*outInText = val
		}
	}
	for i := 0; i < n; i++ {
		ch := ln[i]
		switch st {
		case 1: // inside /* ... */
			setQuery(i, true)
			if ch == '*' && i+1 < n && ln[i+1] == '/' {
				setQuery(i+1, true)
				i++
				st = 0
			}
			continue
		case 2: // inside backtick raw string
			setQuery(i, true)
			if ch == '`' {
				st = 0
			}
			continue
		case 3: // inside Python """
			setQuery(i, true)
			if ch == '"' && i+2 < n && ln[i+1] == '"' && ln[i+2] == '"' {
				setQuery(i+1, true)
				setQuery(i+2, true)
				i += 2
				st = 0
			}
			continue
		case 4: // inside Python '''
			setQuery(i, true)
			if ch == '\'' && i+2 < n && ln[i+1] == '\'' && ln[i+2] == '\'' {
				setQuery(i+1, true)
				setQuery(i+2, true)
				i += 2
				st = 0
			}
			continue
		}

		if inDouble {
			setQuery(i, true)
			if ch == '\\' && i+1 < n {
				setQuery(i+1, true)
				i++
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			setQuery(i, true)
			if ch == '\\' && i+1 < n {
				setQuery(i+1, true)
				i++
				continue
			}
			if ch == '\'' {
				inSingle = false
			}
			continue
		}

		// Line comments: // or #
		if ch == '/' && i+1 < n && ln[i+1] == '/' {
			if outInText != nil && queryCol >= i {
				*outInText = true
			}
			return st
		}
		if fl.hashComment && ch == '#' {
			if outInText != nil && queryCol >= i {
				*outInText = true
			}
			return st
		}
		// Block comment start: /*
		if ch == '/' && i+1 < n && ln[i+1] == '*' {
			setQuery(i, true)
			setQuery(i+1, true)
			i++
			st = 1
			continue
		}
		// Triple quotes in Python
		if fl.tripleQuote && ch == '"' && i+2 < n && ln[i+1] == '"' && ln[i+2] == '"' {
			setQuery(i, true)
			setQuery(i+1, true)
			setQuery(i+2, true)
			i += 2
			st = 3
			continue
		}
		if fl.tripleQuote && ch == '\'' && i+2 < n && ln[i+1] == '\'' && ln[i+2] == '\'' {
			setQuery(i, true)
			setQuery(i+1, true)
			setQuery(i+2, true)
			i += 2
			st = 4
			continue
		}
		// Backtick raw string
		if fl.backtickStr && ch == '`' {
			setQuery(i, true)
			st = 2
			continue
		}
		// Double / single string
		if ch == '"' {
			setQuery(i, true)
			inDouble = true
			continue
		}
		if ch == '\'' {
			setQuery(i, true)
			inSingle = true
			continue
		}
		setQuery(i, false)
	}
	return st
}

/* ── Winc Multi-Language Declaration Finder ───────────────────────────────── */

type wincCheck uint8

const (
	checkNone wincCheck = iota
	checkKeyword
	checkStatement
	checkCDeclaration
	checkUntypedFunc
	checkReturnTypeAbove
	checkEnumerator
)

type wincRule struct {
	re    *regexp.Regexp
	kind  DefKind
	check wincCheck
}

// WincFinder compiles Winc's multi-language declaration patterns for a specific target symbol name.
type WincFinder struct {
	name  string
	local bool
	rules []wincRule
}

// NewWincFinder compiles a Winc declaration finder for `name`.
// When `local` is true, indented assignments, local typed vars, and parameters are also recognized.
func NewWincFinder(name string, local bool) *WincFinder {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t\r\n") {
		return nil
	}
	esc := regexp.QuoteMeta(name)
	after := `(?:[^A-Za-z0-9_$'?!-]|$)`
	qual := `(?:[A-Za-z0-9_$]+(?:\.|::|:))*`
	sigil := `[$@%&]?`
	ty := `[A-Za-z_][A-Za-z0-9_.:]*(?:<[^;(){}=]*>)?(?:\[\])*[?*&]*`
	cTy := `(?:[A-Za-z_][A-Za-z0-9_]*[\s*&]+)+`
	dims := `(?:\s*\[[^\]]*\])*`

	var rules []wincRule
	add := func(pat string, kind DefKind, chk wincCheck) {
		if re, err := regexp.Compile(pat); err == nil {
			rules = append(rules, wincRule{re: re, kind: kind, check: chk})
		}
	}

	// 1. Keyword declarations (fn, func, def, class, interface, trait, type, struct, enum, record, module...)
	add(`\b(?:fn|trait|type|mod|def|defp|defmacro|defmodule|class|interface|func|function|fun|sub|object|protocol|extension|module|namespace|record|macro_rules!|macro)\s+(?:(?:mut|rec|mutable|inline|private|abstract|static|async)\s+|\*\s*)*`+qual+sigil+`(?P<NAME>`+esc+`)`+after, DefDeclaration, checkKeyword)
	// 2. C-family struct/enum/union/const/static/typedef (name not followed by another identifier or *&)
	add(`\b(?:struct|enum|union|const|static|typedef)\s+(?:(?:mut|inline|static|const)\s+)*`+qual+sigil+`(?P<NAME>`+esc+`)\s*(?:[^A-Za-z0-9_\s$*&'?!-]|$)`, DefDeclaration, checkKeyword)
	// 3. Go methods: `func (r *T) name(`
	add(`\bfunc\s*\([^)]*\)\s*(?P<NAME>`+esc+`)`+after, DefDeclaration, checkNone)
	// 4. C #define macro
	add(`#\s*define\s+(?P<NAME>`+esc+`)`+after, DefDeclaration, checkNone)
	// 5. Shell function: `name() {`
	add(`^(?P<NAME>`+esc+`)\s*\(\)\s*\{`, DefDeclaration, checkUntypedFunc)
	// 6. JS/TS function assignment or object method: `name: function`, `name = (a) =>`, `name: async (a) =>`
	add(`(?:^|[^A-Za-z0-9_$])(?P<NAME>`+esc+`)\s*[:=]\s*(?:async\s*)?(?:function\b|\([^)]*\)\s*(?::[^=]+)?=>|[A-Za-z0-9_$]+\s*=>)`, DefDeclaration, checkNone)
	// 7. Class/object method without return type: `async name(a, b) {` or `name(a, b): Ret {`
	add(`^\s*(?:(?:public|private|protected|static|async|override|get|set)\s+)*(?P<NAME>`+esc+`)\s*\([^)]*\)\s*(?::\s*[^={;]+)?\{`, DefDeclaration, checkUntypedFunc)
	// 8. Modifier-prefixed methods (Java, C#, C++, Kotlin): `public static List<Foo> name(` (allows multi-line params!)
	add(`^\s*(?:(?:public|private|protected|static|final|abstract|synchronized|override|virtual|inline|internal|open|async|extern|unsafe|sealed|partial|default)\s+)+(?:<[^>]+>\s+)?[A-Za-z0-9_<>\[\],.?*&:\s]*\b(?P<NAME>`+esc+`)\s*\(`, DefDeclaration, checkNone)
	// 9. Modifier-prefixed fields & properties: `private final UserMapper userMapper;`, `readonly size?: number`
	add(`^\s*(?:(?:public|private|protected|internal|static|final|readonly|const|volatile|transient|late|required|abstract|override|declare)\s+)+(?:[A-Za-z0-9_<>\[\],.?]+\s+)*?`+sigil+`(?P<NAME>`+esc+`)\??\s*(?:[:=;{]|$)`, DefDeclaration, checkNone)
	// 10. Primitive-return methods (Java/C#/C++): `void Update(`, `boolean isValid(`
	add(`^\s*(?:void|int|bool|boolean|string|String|float|double|long|char|short|byte|auto|unsigned)\s+[*&]*(?P<NAME>`+esc+`)\s*\(`, DefDeclaration, checkNone)
	// 11. C/C++ top-level function with return type on same line (`Type Class::name(`)
	add(`^[A-Za-z_][A-Za-z0-9_:<>,*&\s]*(?:[\s*&]|::)(?P<NAME>`+esc+`)\s*\([^;]*$`, DefDeclaration, checkStatement)
	// 12. C/C++ function with return type on the line above (`static int\nname(...)`)
	add(`^(?P<NAME>`+esc+`)\s*\(\s*(?:[A-Za-z0-9_)].*)?$`, DefDeclaration, checkReturnTypeAbove)
	// 13. Unmodified method with return type & body/throws/arrow: `Map.Entry<K, V> getEntry(Long id) {`
	add(`^\s*`+ty+`\s+[*&]*(?P<NAME>`+esc+`)\s*\([^;]*\)\s*(?:\{|=>|throws\b|const\b|noexcept\b|override\b|->)`, DefDeclaration, checkStatement)
	// 14. Interface / abstract method without body (Java/TS/C++): `Map.Entry<String, Object> getEntry(Long id);`
	add(`^\s+`+ty+`\s+[*&]*(?P<NAME>`+esc+`)\s*\(\s*(?:\)|(?:(?:final|const|@[A-Za-z0-9_]+(?:\([^()]*\))?)\s+)*`+ty+`(?:\.\.\.)?\s+[*&]*[A-Za-z0-9_]+\s*[,)])[^;{}]*;\s*$`, DefDeclaration, checkStatement)
	// 15. TS interface method signature: `verify(token: string): Promise<User>;`
	add(`^\s+(?:readonly\s+)?(?P<NAME>`+esc+`)\??\s*\([^)]*\)\s*:\s*[^;={]+[;,]?\s*$`, DefDeclaration, checkStatement)
	// 16. Go struct field or interface method: `\tSave(id string) error` or `\tState *AppState`
	add(`^\s+(?P<NAME>`+esc+`)\s*\([^)]*\)\s*(?:[A-Za-z0-9_*.\[\]() ,\t]+)?$`, DefDeclaration, checkStatement)
	// 17. SQL CREATE TABLE/VIEW/FUNCTION/PROCEDURE
	add(`(?i)\bcreate\s+(?:or\s+replace\s+)?(?:temp|temporary|unique|materialized\s+)?(?:table|view|function|procedure|index|trigger|type|schema|database|sequence)\s+(?:if\s+not\s+exists\s+)?(?:[A-Za-z0-9_"`+"`"+`]+\.)*["`+"`"+`]?(?P<NAME>`+esc+`)`+after, DefDeclaration, checkNone)
	// 18. Keyword variable binding (`let`, `var`, `val`, `local`, `my`)
	add(`\b(?:let|var|val|local|my|our|state)\s+(?:(?:mut|rec|mutable|inline|function)\s+)*`+sigil+`(?P<NAME>`+esc+`)`+after, DefBinding, checkNone)
	// 19. Go short variable declaration (`x := ...`, `x, err := ...`)
	add(`(?:^|[,(\s])(?P<NAME>`+esc+`)(?:\s*,\s*[A-Za-z0-9_]+)*\s*:=`, DefBinding, checkNone)
	// 20. C-family global / struct fields (`uint16_t len;`, `UserMapper userMapper;`)
	add(`^\s*`+cTy+`(?P<NAME>`+esc+`)`+dims+`\s*(?:[;,]|:\s*\d)`, DefDeclaration, checkCDeclaration)
	add(`^`+cTy+`(?P<NAME>`+esc+`)`+dims+`\s*=(?:[^=]|$)`, DefBinding, checkCDeclaration)
	add(`\btypedef\b[^;]*[\s*](?P<NAME>`+esc+`)`+dims+`\s*;`, DefDeclaration, checkNone)
	// 21. Top-level assignment (`FOO = 1`)
	add(`^(?P<NAME>`+esc+`)\s*(?::[^=]*)?=(?:[^=]|$)`, DefAssignment, checkNone)

	if local {
		// Indented local variable init / for loop / function parameter
		add(`^\s+`+cTy+`(?P<NAME>`+esc+`)`+dims+`\s*=(?:[^=]|$)`, DefBinding, checkCDeclaration)
		add(`\bfor\s*\(\s*`+cTy+`(?P<NAME>`+esc+`)\s*[=:]`, DefBinding, checkCDeclaration)
		// Go / TS / Rust / Python parameter `(name Type` or `(name: Type`
		add(`[(,]\s*(?P<NAME>`+esc+`)\s*(?::\s*[^,)=]+|\s+(?:\*|\[\]|[A-Za-z_][A-Za-z0-9_.*\[\]]*))\s*[,)]`, DefParameter, checkStatement)
		// C / Java parameter `(Type name,` or `(final Type name)`
		add(`[(,]\s*(?:(?:final|const|@[A-Za-z0-9_]+(?:\([^()]*\))?)\s+)*`+ty+`(?:\.\.\.)?\s+[*&]*(?P<NAME>`+esc+`)`+dims+`\s*[,)]`, DefParameter, checkCDeclaration)
		// Indented bare assignment (`x = 1`)
		add(`^\s+(?P<NAME>`+esc+`)\s*(?::[^=]*)?=(?:[^=]|$)`, DefAssignment, checkNone)
	}
	// 22. Multi-line enum member (checked via inEnum)
	add(`^\s*(?P<NAME>`+esc+`)\s*(?:=[^=,;{}][^,;{}]*)?\s*,?\s*(?://.*|/\*.*)?$`, DefDeclaration, checkEnumerator)

	return &WincFinder{name: name, local: local, rules: rules}
}

// FindInText finds all validated definitions of f.name in content (ignoring comments & strings).
func (f *WincFinder) FindInText(file, content string) []LineDef {
	if f == nil || content == "" || !strings.Contains(content, f.name) {
		return nil
	}
	lines := strings.Split(content, "\n")
	var lex *fileLexer
	var out []LineDef
	fam := LangFamily(file)

	for i, raw := range lines {
		if !strings.Contains(raw, f.name) {
			continue
		}
		d, ok := f.matchLineAt(lines, i, raw, fam)
		if !ok {
			continue
		}
		if lex == nil {
			lex = newFileLexer(file, lines)
		}
		if lex.isCommentOrString(i, d.ByteCol) {
			continue
		}
		out = append(out, d)
	}
	return out
}

func (f *WincFinder) matchLineAt(lines []string, idx int, raw, fam string) (LineDef, bool) {
	line := strings.TrimRight(raw, "\r\n")
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
		return LineDef{}, false
	}
	indented := len(line) > 0 && (line[0] == ' ' || line[0] == '\t')

	for _, rule := range f.rules {
		loc := rule.re.FindStringSubmatchIndex(line)
		if loc == nil {
			continue
		}
		// Extract the named `NAME` group (group 1 in all our patterns)
		nameIdx := rule.re.SubexpIndex("NAME")
		if nameIdx < 0 || 2*nameIdx+1 >= len(loc) || loc[2*nameIdx] < 0 {
			continue
		}
		matchStart := loc[0]
		nameStart := loc[2*nameIdx]
		nameEnd := loc[2*nameIdx+1]
		before := line[:nameStart]

		// Rule 16 (Go interface method) should only fire inside Go files and inside `interface { ... }`
		if rule.check == checkStatement && fam != "go" && strings.HasPrefix(rule.re.String(), `^\s+(?P<NAME>`) {
			continue
		}
		if rule.check == checkStatement && fam == "go" && strings.HasPrefix(rule.re.String(), `^\s+(?P<NAME>`) {
			if !wincInInterface(lines, idx) {
				continue
			}
		}

		rejected := false
		switch rule.check {
		case checkKeyword:
			if fam == "shell" && strings.HasPrefix(trimmed, "type ") {
				rejected = true
			} else {
				rejected = wincOnlyNames(line, matchStart, nameEnd)
			}
		case checkStatement:
			rejected = wincReturnsNothing(before)
		case checkCDeclaration:
			if strings.TrimSpace(before) == "type" {
				rejected = wincOnlyNames(line, len(before)-len(strings.TrimLeft(before, " \t")), nameEnd)
			} else {
				rejected = wincNotAType(before) || wincRefers(before)
			}
		case checkUntypedFunc:
			if fam == "c" {
				rejected = indented || !wincReturnTypeAbove(lines, idx)
			}
			// Reject control-flow blocks like `if (x) {`, `for (...) {`, `catch (e) {`
			if !rejected && wincNotReturnTypes[f.name] {
				rejected = true
			}
		case checkReturnTypeAbove:
			rejected = fam != "c" || !wincReturnTypeAbove(lines, idx)
		case checkEnumerator:
			rejected = !wincInEnum(lines, idx)
		}
		if rejected {
			continue
		}

		kind := rule.kind
		if kind == DefAssignment && indented && wincInEnum(lines, idx) {
			kind = DefDeclaration
		}
		return LineDef{
			Line:     idx,
			RuneCol:  utf8.RuneCountInString(before),
			ByteCol:  nameStart,
			Kind:     kind,
			Indented: indented,
			Text:     trimmed,
		}, true
	}
	return LineDef{}, false
}

func wincRefers(before string) bool {
	fields := strings.FieldsFunc(before, func(r rune) bool { return !isIdentRune(r) })
	for _, w := range fields {
		if wincReferringWords[w] || (w == strings.ToUpper(w) && wincReferringWords[strings.ToLower(w)]) {
			return true
		}
	}
	return false
}

func wincOnlyNames(line string, start, end int) bool {
	before := line[:start]
	after := strings.TrimSpace(line[end:])
	if wincRefers(before) {
		return true
	}
	kw := ""
	for i := start; i < len(line); i++ {
		if !isIdentRune(rune(line[i])) {
			break
		}
		kw += string(line[i])
	}
	tb := strings.TrimRight(before, " \t")
	switch kw {
	case "class", "struct", "enum", "union":
		if len(tb) > 0 && (tb[len(tb)-1] == '<' || tb[len(tb)-1] == '(' || tb[len(tb)-1] == ',') {
			return true
		}
	case "const", "static":
		if len(before) > 0 && (before[len(before)-1] == '*' || before[len(before)-1] == '&' || before[len(before)-1] == '\'') {
			return true
		}
	case "type":
		if strings.HasPrefix(after, ",") || strings.HasPrefix(after, "}") || strings.HasPrefix(after, "as ") ||
			(after == "" && len(line) > 0 && (line[0] == ' ' || line[0] == '\t')) {
			return true
		}
	}
	return false
}

func wincReturnsNothing(before string) bool {
	trimmed := strings.TrimRight(before, " \t*&")
	if trimmed == "" {
		return false
	}
	end := len(trimmed)
	start := end
	for start > 0 && isIdentRune(rune(trimmed[start-1])) {
		start--
	}
	word := trimmed[start:end]
	return wincNotReturnTypes[word]
}

func wincNotAType(before string) bool {
	words := strings.TrimRight(before, " \t*&")
	end := len(words)
	start := end
	for start > 0 && isIdentRune(rune(words[start-1])) {
		start--
	}
	last := strings.ToLower(words[start:end])
	if wincNotTypes[last] {
		return true
	}
	// Reject multiplication `a * b` or bitwise AND `a & b`
	op := before[len(words):]
	cleanW := strings.TrimLeftFunc(words, func(r rune) bool { return !isIdentRune(r) })
	if len(strings.Fields(cleanW)) == 1 && (strings.HasPrefix(op, " * ") || strings.HasPrefix(op, " & ")) {
		return true
	}
	return false
}

func wincReturnTypeAbove(lines []string, idx int) bool {
	if idx <= 0 {
		return false
	}
	above := lines[idx-1]
	if lc := strings.Index(above, "//"); lc >= 0 {
		above = above[:lc]
	}
	code := strings.TrimRight(above, " \t\r\n")
	if strings.HasSuffix(code, "*/") {
		if open := strings.LastIndex(code, "/*"); open >= 0 {
			code = strings.TrimRight(code[:open], " \t")
		}
	}
	if code == "" || code[0] == ' ' || code[0] == '\t' || code[0] == '#' {
		return false
	}
	if strings.ContainsAny(code, ";={}") {
		return false
	}
	last := code[len(code)-1]
	if !(isIdentRune(rune(last)) || last == '*' || last == '&' || last == '>') {
		return false
	}
	return !wincReturnsNothing(code)
}

func wincInBlockKeyword(lines []string, lineIdx int, keyword string) bool {
	depth := 0
	first := lineIdx - 256
	if first < 0 {
		first = 0
	}
	for i := lineIdx - 1; i >= first; i-- {
		code := lines[i]
		if lc := strings.Index(code, "//"); lc >= 0 {
			code = code[:lc]
		}
		for j := len(code) - 1; j >= 0; j-- {
			switch code[j] {
			case '}':
				depth++
			case '{':
				if depth > 0 {
					depth--
				} else {
					head := strings.TrimSpace(code[:j])
					if head == "" && i > 0 {
						head = lines[i-1]
					}
					for _, w := range strings.FieldsFunc(head, func(r rune) bool { return !isIdentRune(r) }) {
						if w == keyword {
							return true
						}
					}
					return false
				}
			}
		}
	}
	return false
}

func wincInEnum(lines []string, lineIdx int) bool      { return wincInBlockKeyword(lines, lineIdx, "enum") }
func wincInInterface(lines []string, lineIdx int) bool { return wincInBlockKeyword(lines, lineIdx, "interface") }

/* ── Winc Receiver Type Inference (`.` / `::` / `->` / `?.` / `!.` + Go Fields) ── */

// InferReceiverTypeWinc extracts the receiver type of a member access right before (line0, col0),
// e.g. `userService.getUserById(` -> `ISysUserService`, `LogUtils.getBlock` -> `LogUtils`,
// `a.State.OpenFile` -> `AppState` (resolving Go exported struct field types!).
// Returns (qualifierIdent, inferredTypeName, isOwnReceiver).
func InferReceiverTypeWinc(file, content string, line0, runeCol0 int, name string, idx *workspaceIndex) (qualifier, typeName string, isOwn bool) {
	lines := strings.Split(content, "\n")
	if line0 < 0 || line0 >= len(lines) || name == "" {
		return "", "", false
	}
	runes := []rune(lines[line0])
	nameRunes := []rune(name)
	nLen := len(nameRunes)

	// Locate the exact start rune index of `name` covering runeCol0
	start := -1
	lo := runeCol0 - nLen
	if lo < 0 {
		lo = 0
	}
	hi := runeCol0
	if hi > len(runes) {
		hi = len(runes)
	}
	for at := lo; at <= hi; at++ {
		if at+nLen > len(runes) {
			break
		}
		match := true
		for k := 0; k < nLen; k++ {
			if runes[at+k] != nameRunes[k] {
				match = false
				break
			}
		}
		if match && (at == 0 || !isIdentRune(runes[at-1])) && (at+nLen == len(runes) || !isIdentRune(runes[at+nLen])) {
			start = at
			break
		}
	}
	if start <= 0 {
		return "", "", false
	}

	before := runes[:start]
	// Detect access operator `.`, `::`, `->`
	access := -1
	if len(before) >= 2 && ((before[len(before)-2] == ':' && before[len(before)-1] == ':') || (before[len(before)-2] == '-' && before[len(before)-1] == '>')) {
		access = len(before) - 2
	} else if before[len(before)-1] == '.' {
		access = len(before) - 1
	}
	if access <= 0 {
		return "", "", false
	}
	// Strip optional chaining `?.` or non-null `!.`
	end := access
	if end > 0 && (before[end-1] == '?' || before[end-1] == '!') {
		end--
	}
	from := end
	for from > 0 && isIdentRune(before[from-1]) {
		from--
	}
	recv := string(before[from:end])
	if recv == "" {
		return "", "", false
	}
	if wincOwnReceivers[recv] {
		return recv, "", true
	}

	fam := LangFamily(file)

	// Uppercase receiver: in Java/Rust/C#/TS it's a class/type directly (`LogUtils.getBlock`),
	// while in Go it may be an exported struct field (`a.State.OpenFile`, `s.Layout.Activate`)!
	firstR, _ := utf8.DecodeRuneInString(recv)
	if unicode.IsUpper(firstR) {
		if fam == "go" && from > 0 && before[from-1] == '.' {
			// Check if `recv` is a struct field whose declared type owns methods (e.g. `State *AppState`)
			if ft := lookupGoFieldType(recv, content, idx); ft != "" {
				return recv, ft, false
			}
		}
		return recv, recv, false
	}

	// Lowercase receiver variable: scan current file (preferring nearest declaration BEFORE caret, else first AFTER)
	// Supports:
	//   - Java/C#/C++: `ISysUserService userService;`, `List<User> users`, `UserService* svc`
	//   - TS/Rust/Py:  `svc: OrderService`, `svc: &mut OrderService`
	//   - Go:          `var svc OrderService`, `svc *OrderService`, `svc := &OrderService{}`, `svc := NewOrderService(`
	//   - JS/Java:     `svc = new UserService(`
	escRecv := regexp.QuoteMeta(recv)
	reDecl := regexp.MustCompile(
		`(?:\b(?P<a>[A-Z][A-Za-z0-9_]*)(?:<[^;(){}=]*>)?(?:\[\])?[*&\s]+` + escRecv + `\s*(?:[;=,)]|$)` +
			`|\b` + escRecv + `\s*:\s*(?:&\s*(?:mut\s+)?|\*)?(?:[A-Za-z0-9_]+(?:::|\.))*(?P<b>[A-Z][A-Za-z0-9_]*)` +
			`|\b` + escRecv + `\s*:?=\s*(?:new\s+|&)?(?:[A-Za-z0-9_]+(?:::|\.))*(?P<c>[A-Z][A-Za-z0-9_]*)\s*[(:{<]` +
			`|\b` + escRecv + `\s+\*?(?:[A-Za-z0-9_]+\.)*(?P<d>[A-Z][A-Za-z0-9_]*)\b` +
			`|\b` + escRecv + `\s*:=\s*(?:[A-Za-z0-9_]+\.)?New(?P<e>[A-Z][A-Za-z0-9_]*)\s*\()`,
	)
	var found string
	for i, ln := range lines {
		if i > line0 && found != "" {
			break
		}
		if !strings.Contains(ln, recv) {
			continue
		}
		if m := reDecl.FindStringSubmatch(ln); m != nil {
			for _, gName := range []string{"a", "b", "c", "d", "e"} {
				gi := reDecl.SubexpIndex(gName)
				if gi > 0 && gi < len(m) && m[gi] != "" {
					found = m[gi]
					break
				}
			}
		}
	}
	if found != "" {
		return recv, found, false
	}

	// Fallback to existing inferVarType (handles Go `var b strings.Builder`, `s := &Foo{}`, etc.)
	_, inferred := inferVarType(content, recv)
	if inferred != "" {
		return recv, inferred, false
	}
	return recv, "", false
}

// lookupGoFieldType resolves an exported Go struct field name like `State` -> `AppState`
// by inspecting struct definitions in the current file and workspace index.
func lookupGoFieldType(fieldName, curContent string, idx *workspaceIndex) string {
	reField := regexp.MustCompile(`(?m)^\s+` + regexp.QuoteMeta(fieldName) + `\s+\*?(?:[A-Za-z0-9_]+\.)*([A-Z][A-Za-z0-9_]*)\b`)
	if m := reField.FindStringSubmatch(curContent); len(m) == 2 {
		return m[1]
	}
	if idx == nil {
		return ""
	}
	for rel, body := range idx.files {
		if !strings.HasSuffix(strings.ToLower(rel), ".go") || !strings.Contains(body, fieldName) {
			continue
		}
		if m := reField.FindStringSubmatch(body); len(m) == 2 {
			return m[1]
		}
	}
	return ""
}

/* ── Function-Scoped Local Usages (Winc show_local_usages) ────────────────── */

// FindEnclosingFunctionRange returns the inclusive 0-based [startLine, endLine] of the enclosing
// function/method around declLine0, or (0, len(lines)-1) if none can be determined.
func FindEnclosingFunctionRange(file, content string, declLine0 int) (int, int) {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 {
		return 0, 0
	}
	if declLine0 < 0 {
		declLine0 = 0
	}
	if declLine0 >= len(lines) {
		declLine0 = len(lines) - 1
	}

	fam := LangFamily(file)
	if fam == "py" {
		// Python: find nearest `def ` / `async def ` at or above declLine0 with strictly smaller indentation
		declIndent := leadingIndent(lines[declLine0])
		start := -1
		fnIndent := -1
		for i := declLine0; i >= 0; i-- {
			tr := strings.TrimSpace(lines[i])
			ind := leadingIndent(lines[i])
			if (strings.HasPrefix(tr, "def ") || strings.HasPrefix(tr, "async def ")) && (i == declLine0 || ind < declIndent) {
				start = i
				fnIndent = ind
				break
			}
		}
		if start < 0 {
			return 0, len(lines) - 1
		}
		end := start
		for i := start + 1; i < len(lines); i++ {
			tr := strings.TrimSpace(lines[i])
			if tr == "" || strings.HasPrefix(tr, "#") {
				end = i
				continue
			}
			if leadingIndent(lines[i]) <= fnIndent {
				break
			}
			end = i
		}
		return start, end
	}

	// Brace-delimited languages (Go, Java, Kotlin, TS/JS, Rust, C/C++, C#):
	// Walk upward to find the enclosing function/method header (using ExtractFileSymbols)
	syms := ExtractFileSymbols(file, content)
	start := -1
	for _, sy := range syms {
		if (sy.Kind == "func" || sy.Kind == "method") && sy.Line-1 <= declLine0 {
			if sy.Line-1 > start {
				start = sy.Line - 1
			}
		}
	}
	if start < 0 {
		return 0, len(lines) - 1
	}
	// Scan forward from `start` tracking brace depth to find the matching closing `}`
	depth := 0
	seenOpen := false
	end := len(lines) - 1
	for i := start; i < len(lines); i++ {
		ln := lines[i]
		if lc := strings.Index(ln, "//"); lc >= 0 {
			ln = ln[:lc]
		}
		for j := 0; j < len(ln); j++ {
			if ln[j] == '{' {
				depth++
				seenOpen = true
			} else if ln[j] == '}' {
				depth--
				if seenOpen && depth <= 0 {
					return start, i
				}
			}
		}
	}
	return start, end
}

func leadingIndent(ln string) int {
	n := 0
	for _, r := range ln {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

// FindLocalUsagesWinc finds all lexical usages of a local variable/parameter inside its enclosing function,
// excluding comments, strings, and the declaration line itself (mirroring Winc show_local_usages).
func FindLocalUsagesWinc(file, content, name string, declLine0 int) []Usage {
	lines := strings.Split(content, "\n")
	startLn, endLn := FindEnclosingFunctionRange(file, content, declLine0)
	lex := newFileLexer(file, lines)
	isTest := IsTestFile(file)
	var out []Usage
	for i := startLn; i <= endLn && i < len(lines); i++ {
		if i == declLine0 {
			continue
		}
		ln := lines[i]
		if !strings.Contains(ln, name) {
			continue
		}
		pos := 0
		for {
			rel := findWordIndex(ln[pos:], name)
			if rel < 0 {
				break
			}
			col := pos + rel
			pos = col + len(name)
			if lex.isCommentOrString(i, col) {
				continue
			}
			kind := KindProd
			if isTest {
				kind = KindTest
			}
			out = append(out, Usage{
				Kind: kind,
				File: filepath.ToSlash(file),
				Line: i + 1,
				Col:  utf8.RuneCountInString(ln[:col]) + 1,
				Text: strings.TrimSpace(ln),
			})
			break // merge multiple occurrences on the same line (Winc merge_lines)
		}
	}
	return out
}

/* ── Main Winc-Style Go-to-Definition Orchestrator ────────────────────────── */

// ResolveDefinitionWinc implements Winc's full Go-to-Definition decision pipeline combined with
// Omni's workspace symbol index, live dirty buffers, and external SDK/library source resolution:
//
//  1. Inspects definitions of `symbol` in the current file (via WincFinder + lexical filter).
//  2. If caret sits on a definition:
//     - Reassignment (`x = 2` after an earlier definition) -> jumps UP to the earlier definition!
//     - Local binding / parameter -> returns ActionLocalUsages scoped to the enclosing function!
//     - Non-local declaration -> returns ActionProjectUsages!
//  3. Detects member-access receiver (`InferReceiverTypeWinc`) and checks whether receiver type is foreign:
//     - If NOT foreign and current file has an earlier/other definition -> jumps directly to nearest local definition!
//     - If foreign -> searches project (including live dirty buffers!) via BOTH indexed symbols AND
//       WincFinder live scan, prioritizing exact receiver match + Winc `NamedAfter` file-stem match +
//       `IsRelatedLanguage` + same directory!
//  4. If project search yields 0 hits or external import matches strongly -> seamlessly falls back to
//     external SDKs & dependencies (Go GOROOT/GOMODCACHE, Java JDK src.zip, Maven, node_modules)!
func ResolveDefinitionWinc(relFile, content string, line1, runeCol0 int, dirtyFiles, memFiles map[string]string, rootDir string) WincResolveResult {
	if relFile == "" || content == "" || line1 < 1 {
		return WincResolveResult{}
	}
	sc := ExtractSymbolContext(relFile, content, line1, runeCol0, false)
	if sc.Name == "" {
		return WincResolveResult{}
	}
	name := sc.Name
	line0 := line1 - 1
	curSlash := filepath.ToSlash(relFile)
	curDir := filepath.ToSlash(filepath.Dir(curSlash))
	isExternal := IsExternalPath(relFile)

	// 1. Find all definitions of `name` inside the current file using WincFinder (lexical-filtered!)
	localFinder := NewWincFinder(name, true)
	here := localFinder.FindInText(curSlash, content)

	nameRunes := utf8.RuneCountInString(name)
	atCaret := func(d LineDef) bool {
		return d.Line == line0 && runeCol0 >= d.RuneCol && runeCol0 <= d.RuneCol+nameRunes
	}

	var caretDef *LineDef
	for i := range here {
		if atCaret(here[i]) {
			d := here[i]
			caretDef = &d
			break
		}
	}

	// Check Winc's reassignment rule: `x = 2` after an earlier definition of `x` is NOT a definition!
	reassigned := false
	if caretDef != nil && caretDef.Kind == DefAssignment {
		for _, other := range here {
			if other.Line < caretDef.Line {
				reassigned = true
				break
			}
		}
	}

	if caretDef != nil && !reassigned && !isExternal {
		if caretDef.IsLocal() {
			localUsages := FindLocalUsagesWinc(curSlash, content, name, caretDef.Line)
			if len(localUsages) == 1 {
				u := localUsages[0]
				return WincResolveResult{
					Action: ActionJump,
					Symbol: name,
					Targets: []SymbolDef{{
						Name: name, Kind: "var", File: u.File, Line: u.Line, Col: u.Col, Signature: u.Text,
					}},
				}
			}
			return WincResolveResult{
				Action:      ActionLocalUsages,
				Symbol:      name,
				LocalUsages: localUsages,
			}
		}
		return WincResolveResult{
			Action: ActionProjectUsages,
			Symbol: name,
		}
	}

	// 2. Collect other definitions in current file (`nearest`: closest at/before caret, else first)
	var elsewhere []LineDef
	for _, d := range here {
		if !atCaret(d) {
			elsewhere = append(elsewhere, d)
		}
	}
	var nearest *LineDef
	for i := range elsewhere {
		d := elsewhere[i]
		if d.Line <= line0 {
			if nearest == nil || d.Line > nearest.Line {
				cp := d
				nearest = &cp
			}
		}
	}
	if nearest == nil && len(elsewhere) > 0 {
		cp := elsewhere[0]
		nearest = &cp
	}

	// 3. Receiver type inference (Winc `receiver_type` + Go exported struct field support)
	idx := getWorkspaceIndex(memFiles, rootDir)
	qual, recvType, isOwnRecv := InferReceiverTypeWinc(curSlash, content, line0, runeCol0, name, idx)
	if qual == "" && sc.Qualifier != "" {
		qual = sc.Qualifier
		if wincOwnReceivers[qual] {
			isOwnRecv = true
		}
	}

	// Check whether `recvType` is defined in the current file (`own`) or in another file (`foreign`)
	foreign := false
	if recvType != "" && !isOwnRecv {
		own := NamedAfter(curSlash, recvType) == NameMatchExact
		if !own {
			if tf := NewWincFinder(recvType, false); tf != nil && len(tf.FindInText(curSlash, content)) > 0 {
				own = true
			}
		}
		foreign = !own
	}

	// If we have a local definition in current file AND this is NOT a foreign receiver member call
	// (and NOT a package-qualified call like `fmt.Println` / `runcfg.Detect`), jump immediately!
	isPkgQualified := qual != "" && !isOwnRecv && recvType == ""
	if nearest != nil && !foreign && !isPkgQualified {
		// Prefer non-assignment/non-local when calling a method (`foo()`) unless the nearest is a func/method/binding
		if !sc.IsCall || nearest.Kind == DefDeclaration || nearest.Kind == DefBinding {
			lines := strings.Split(content, "\n")
			return WincResolveResult{
				Action: ActionJump,
				Symbol: name,
				Targets: []SymbolDef{{
					Name:      name,
					Kind:      defKindLabel(nearest.Kind),
					Signature: nearest.Text,
					File:      curSlash,
					Line:      nearest.Line + 1,
					Col:       nearest.RuneCol + 1,
					Excerpt:   excerptFromLines(lines, nearest.Line+1, 15),
				}},
			}
		}
	}

	// 4. Project-wide + Dirty-Buffer + External SDK search combining Omni's symbol index AND WincFinder!
	defs := searchDefinitionsCombinedWinc(name, qual, recvType, isOwnRecv, foreign, sc.IsCall, curSlash, curDir, content, dirtyFiles, memFiles, rootDir, idx)

	// If foreign receiver yielded no file named after `recvType`, include current-file `nearest` as safety fallback (Winc line 650)
	if len(defs) == 0 && nearest != nil {
		lines := strings.Split(content, "\n")
		defs = append(defs, SymbolDef{
			Name:      name,
			Kind:      defKindLabel(nearest.Kind),
			Signature: nearest.Text,
			File:      curSlash,
			Line:      nearest.Line + 1,
			Col:       nearest.RuneCol + 1,
			Excerpt:   excerptFromLines(lines, nearest.Line+1, 15),
			Score:     80,
		})
	}

	if len(defs) == 0 {
		// If caret itself was a declaration in an external file or fallback
		if sc.IsDecl && !isExternal {
			return WincResolveResult{Action: ActionProjectUsages, Symbol: name}
		}
		return WincResolveResult{Action: ActionNone, Symbol: name, Qualifier: qual, ReceiverTyp: recvType}
	}

	// Unambiguous single target OR clear top-ranked winner (exact receiver / exact NamedAfter / exact import match)
	if len(defs) == 1 || (len(defs) > 1 && defs[0].Score >= defs[1].Score+35) {
		target := defs[0]
		if target.File == curSlash && target.Line == line1 && !isExternal {
			return WincResolveResult{Action: ActionProjectUsages, Symbol: name}
		}
		return WincResolveResult{
			Action:      ActionJump,
			Symbol:      name,
			Qualifier:   qual,
			ReceiverTyp: recvType,
			Targets:     []SymbolDef{target},
		}
	}

	return WincResolveResult{
		Action:      ActionChoose,
		Symbol:      name,
		Qualifier:   qual,
		ReceiverTyp: recvType,
		Targets:     defs,
	}
}

func defKindLabel(k DefKind) string {
	switch k {
	case DefDeclaration:
		return "method"
	case DefParameter:
		return "param"
	default:
		return "var"
	}
}

func searchDefinitionsCombinedWinc(
	symbol, qualifier, recvType string,
	isOwnRecv, foreign, isCall bool,
	curSlash, curDir, curContent string,
	dirtyFiles, memFiles map[string]string,
	rootDir string,
	idx *workspaceIndex,
) []SymbolDef {
	// Start from existing Omni symbol-index + external SDK engine
	baseDefs := FindDefinitionsWithHint(symbol, qualifier, isCall, curSlash, curContent, memFiles, rootDir)

	// Supplement with WincFinder across live dirty buffers + workspace files so declaration styles
	// missed by per-language regexes (TS arrow/interface methods, C return-type-above, Java multi-line
	// signatures, unsaved open tabs, etc.) are ALWAYS found!
	projFinder := NewWincFinder(symbol, false)
	type locKey struct {
		file string
		line int
	}
	seen := map[locKey]bool{}
	var all []SymbolDef
	for _, d := range baseDefs {
		k := locKey{filepath.ToSlash(d.File), d.Line}
		if !seen[k] {
			seen[k] = true
			all = append(all, d)
		}
	}

	addFromWinc := func(rel, body string, fromDirty bool) {
		if projFinder == nil || !strings.Contains(body, symbol) {
			return
		}
		relSlash := filepath.ToSlash(rel)
		if foreign && relSlash == curSlash {
			return
		}
		found := projFinder.FindInText(relSlash, body)
		if len(found) == 0 {
			return
		}
		lines := strings.Split(body, "\n")
		relDir := filepath.ToSlash(filepath.Dir(relSlash))
		for _, ld := range found {
			k := locKey{relSlash, ld.Line + 1}
			if seen[k] {
				continue
			}
			seen[k] = true
			kind := "func"
			if ld.Indented {
				kind = "method"
			}
			sc := 35
			if fromDirty {
				sc += 10
			}
			if !IsTestFile(relSlash) {
				sc += 20
			}
			if isCall && (kind == "method" || kind == "func") {
				sc += 40
			}
			if relDir == curDir {
				sc += 45
			}
			all = append(all, SymbolDef{
				Name:      symbol,
				Kind:      kind,
				Signature: ld.Text,
				File:      relSlash,
				Line:      ld.Line + 1,
				Col:       ld.RuneCol + 1,
				Pkg:       filepath.Base(relDir),
				IsTest:    IsTestFile(relSlash),
				Excerpt:   excerptFromLines(lines, ld.Line+1, 15),
				Score:     sc,
			})
		}
	}

	// 1. Scan all live unsaved/open dirty buffers first (Winc `dirty_ropes()`!)
	for rel, body := range dirtyFiles {
		if IsExternalPath(rel) {
			continue
		}
		addFromWinc(rel, body, true)
	}
	// 2. Scan indexed workspace files (capped cleanly — only files containing `symbol` run regexes!)
	if idx != nil {
		wincChecked := 0
		for rel, body := range idx.files {
			if _, isDirty := dirtyFiles[rel]; isDirty {
				continue
			}
			if !strings.Contains(body, symbol) {
				continue
			}
			addFromWinc(rel, body, false)
			wincChecked++
			if wincChecked >= 200 {
				break
			}
		}
	}

	if len(all) == 0 {
		return nil
	}

	// Winc Filter #1: Related Language Filtering (definition.rs:641)
	// If any match is in a related language (or external SDK of same language), drop unrelated languages (e.g. .md/.json/.js when in .java)
	hasRelated := false
	for _, d := range all {
		if IsRelatedLanguage(curSlash, d.File) {
			hasRelated = true
			break
		}
	}
	if hasRelated {
		kept := all[:0]
		for _, d := range all {
			if IsRelatedLanguage(curSlash, d.File) {
				kept = append(kept, d)
			}
		}
		all = kept
	}

	// Winc Filter #2: Foreign Receiver Disambiguation & `NamedAfter` Filtering (definition.rs:644-666)
	if foreign && recvType != "" {
		// Exclude same-file same-named methods when we have external project/SDK candidates!
		hasOtherFile := false
		for _, d := range all {
			if filepath.ToSlash(d.File) != curSlash {
				hasOtherFile = true
				break
			}
		}
		if hasOtherFile {
			kept := all[:0]
			for _, d := range all {
				if filepath.ToSlash(d.File) != curSlash {
					kept = append(kept, d)
				}
			}
			all = kept
		}

		// Check if any candidate matches `recvType` directly (by Go/Java receiver type OR Winc `NamedAfter` file stem)
		hasTypeMatch := false
		for _, d := range all {
			if strings.EqualFold(cleanReceiverType(d.Receiver), recvType) || NamedAfter(d.File, recvType) != NameMatchNone {
				hasTypeMatch = true
				break
			}
		}
		if hasTypeMatch {
			kept := all[:0]
			for _, d := range all {
				rc := cleanReceiverType(d.Receiver)
				nm := NamedAfter(d.File, recvType)
				if strings.EqualFold(rc, recvType) || nm != NameMatchNone {
					switch {
					case strings.EqualFold(rc, recvType) && nm == NameMatchExact:
						d.Score += 220
					case strings.EqualFold(rc, recvType):
						d.Score += 190
					case nm == NameMatchExact:
						d.Score += 175
					case nm == NameMatchContains:
						d.Score += 110
					}
					kept = append(kept, d)
				}
			}
			all = kept
		}
	}

	// Boost exact same-dir & non-test & exact non-external workspace matches cleanly
	for i := range all {
		d := &all[i]
		relDir := filepath.ToSlash(filepath.Dir(d.File))
		if isOwnRecv && filepath.ToSlash(d.File) == curSlash {
			d.Score += 200
		}
		if relDir == curDir && filepath.ToSlash(d.File) != curSlash {
			d.Score += 25
		}
	}

	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Score != all[j].Score {
			return all[i].Score > all[j].Score
		}
		if all[i].IsTest != all[j].IsTest {
			return !all[i].IsTest
		}
		if all[i].File != all[j].File {
			return all[i].File < all[j].File
		}
		return all[i].Line < all[j].Line
	})
	if len(all) > 25 {
		all = all[:25]
	}
	return all
}
