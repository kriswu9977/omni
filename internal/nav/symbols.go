package nav

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// SymbolDef describes a parsed declaration in a source file for IDEA/GoLand code navigation
// (Go to Declaration, Implementation, Type Declaration, Super Method, Quick Definition, File Structure).
type SymbolDef struct {
	Name        string
	Kind        string // "func" | "method" | "struct" | "interface" | "class" | "type" | "const" | "var" | "field"
	Receiver    string
	Signature   string
	File        string
	Line        int // 1-based
	Col         int // 1-based
	Pkg         string
	IsTest      bool
	Excerpt     string
	Score       int
	SourceKind  string // "" | "go-stdlib" | "go-mod" | "jdk" | "maven-src" | "maven-class" | "node-mod" | "xml-mapper"
	SourceBadge string // human badge e.g. "Go 1.27", "JDK 21", "Maven 源码", "MyBatis XML"
	ReadOnly    bool   // true for external SDK / dependency sources
	Content     string // cached file content for virtual external sources (zip/jar/javap)
}

// GutterNavMarker represents an IntelliJ IDEA / GoLand clickable gutter icon on a declaration line
// ("impl" = ↓ Go to Implementation(s), "super" = ↑ Go to Super Method / Interface).
type GutterNavMarker struct {
	Line    int // 1-based
	Kind    string // "impl" | "super"
	Symbol  string
	Count   int
	Targets []SymbolDef
}

// SymbolContext describes the exact symbol under a cursor or Cmd+Hover pointer position.
type SymbolContext struct {
	Qualifier string
	Name      string
	IsDecl    bool
	IsCall    bool
	DeclKind  string
	ByteStart int
	ByteEnd   int
}

var (
	reGoFuncDecl   = regexp.MustCompile(`^func\s+(?:\(([^)]+)\)\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*(?:\[[^\]]+\])?\s*\(`)
	reGoTypeDecl   = regexp.MustCompile(`^type\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:\[[^\]]+\])?\s+(struct|interface|\S+)`)
	reGoVarConst   = regexp.MustCompile(`^(?:var|const)\s+([A-Za-z_][A-Za-z0-9_]*)\b`)
	reGoIfaceMeth  = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reGoImportLine = regexp.MustCompile(`^\s*(?:import\s+)?(?:([A-Za-z_.][A-Za-z0-9_]*)\s+)?"([^"]+)"`)

	reJavaTypeDecl   = regexp.MustCompile(`\b(class|interface|enum|record)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reJavaImportLine = regexp.MustCompile(`^\s*import\s+(?:static\s+)?([A-Za-z0-9_$.]+);`)
	reJavaAnnotLead  = regexp.MustCompile(`^(?:@[A-Za-z_][A-Za-z0-9_.]*(?:\([^)]*\))?\s+)+`)
	reJavaMethDecl   = regexp.MustCompile(`^(?:(?:public|private|protected|static|final|synchronized|abstract|default|native|strictfp|override|suspend|inline)\s+)*(?:<[^>]+>\s+)?(?:[A-Za-z_][A-Za-z0-9_$.<>\[\],?\s]*?)\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reJavaCtorDecl   = regexp.MustCompile(`^(?:(?:public|private|protected)\s+)?([A-Z][A-Za-z0-9_]*)\s*\(`)
	reKotlinFun      = regexp.MustCompile(`^(?:(?:public|private|protected|internal|override|suspend|inline|open|abstract)\s+)*fun\s+(?:<[^>]+>\s*)?(?:[A-Za-z0-9_.]+\.)?([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reMyBatisNS      = regexp.MustCompile(`namespace\s*=\s*"([^"]+)"`)
	reMyBatisStmt    = regexp.MustCompile(`<(select|insert|update|delete)\b[^>]*\bid\s*=\s*"([A-Za-z_][A-Za-z0-9_]*)"`)

	reTSFuncDecl   = regexp.MustCompile(`^(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:<[^>]+>)?\s*\(`)
	reTSClassDecl  = regexp.MustCompile(`^(?:export\s+)?(?:default\s+)?(?:abstract\s+)?(class|interface|type|enum)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSConstArrow = regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?::[^=]+)?=\s*(?:async\s+)?(?:\([^)]*\)|[A-Za-z_$][A-Za-z0-9_$]*)\s*=>`)
	reTSConstVal   = regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\b`)
	reTSClassMeth  = regexp.MustCompile(`^(?:(?:public|private|protected|static|readonly|override|abstract|async|get|set)\s+)*([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:<[^>]+>)?\s*\([^)]*\)\s*(?::\s*[^{;]+)?\s*[{;]`)
	reTSImportLine = regexp.MustCompile(`import\s+(?:\{([^}]+)\}|([A-Za-z_$][A-Za-z0-9_$]*))\s+from\s+['"]([^'"]+)['"]`)

	rePyClassDecl  = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rePyDefDecl    = regexp.MustCompile(`^(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	rePyFromImport = regexp.MustCompile(`^\s*from\s+([A-Za-z0-9_.]+)\s+import\s+(.+)`)

	reRustFnDecl   = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reRustTypeDecl = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(struct|enum|trait|type)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reRustImplHead = regexp.MustCompile(`^impl(?:<[^>]+>)?\s+(?:[A-Za-z0-9_:<>]+\s+for\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
)

// ExtractSymbolContext inspects the EXACT identifier under (line1, col0) without falling back to
// unrelated identifiers when hovering whitespace (strict=true for Cmd+Hover, strict=false for ⌘B).
func ExtractSymbolContext(relFile, content string, line1, col0 int, strict bool) SymbolContext {
	if content == "" || line1 < 1 {
		return SymbolContext{}
	}
	lines := strings.Split(content, "\n")
	if line1 > len(lines) {
		if strict {
			return SymbolContext{}
		}
		line1 = len(lines)
	}
	lineStartByte := 0
	for i := 0; i < line1-1; i++ {
		lineStartByte += len(lines[i]) + 1
	}
	line := lines[line1-1]
	runes := []rune(line)
	if len(runes) == 0 {
		return SymbolContext{}
	}
	idx := col0
	if idx < 0 {
		if strict {
			return SymbolContext{}
		}
		idx = 0
	}
	if idx >= len(runes) {
		if strict {
			return SymbolContext{}
		}
		idx = len(runes) - 1
	}
	// Allow stepping 1 rune left when cursor rests right at the end of a word (e.g. before `(` or `.`)
	if !isIdentRune(runes[idx]) && idx > 0 && isIdentRune(runes[idx-1]) {
		idx--
	}

	lo, hi := -1, -1
	name := ""
	if isIdentRune(runes[idx]) {
		lo, hi = idx, idx+1
		for lo > 0 && isIdentRune(runes[lo-1]) {
			lo--
		}
		for hi < len(runes) && isIdentRune(runes[hi]) {
			hi++
		}
		cand := string(runes[lo:hi])
		if !isStopKeyword(cand) && isIdentStart([]rune(cand)[0]) {
			name = cand
		} else {
			lo, hi = -1, -1
		}
	}

	if name == "" && !strict {
		// Fallback for keyboard shortcuts when cursor rests on whitespace/punctuation of a line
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
				lo, hi = i, j
				name = cand
				break
			}
			i = j - 1
		}
	}
	if name == "" || lo < 0 {
		return SymbolContext{}
	}

	ctx := SymbolContext{
		Name:      name,
		ByteStart: lineStartByte + len(string(runes[:lo])),
		ByteEnd:   lineStartByte + len(string(runes[:hi])),
	}

	// Skip comments and string literals on strict hover so we don't highlight random prose
	byteCol := len(string(runes[:lo]))
	if strict {
		kind := classifyLineUsage(line, byteCol, name, false, false)
		if kind == KindComment || kind == KindString {
			return SymbolContext{}
		}
	}

	// Detect qualifier immediately before "." or "::" (e.g. LogUtils.getBlock, userService.findById, this.run)
	if lo >= 2 && (runes[lo-1] == '.' || (lo >= 3 && runes[lo-1] == ':' && runes[lo-2] == ':')) {
		qEnd := lo - 1
		if runes[lo-1] == ':' {
			qEnd = lo - 2
		}
		qStart := qEnd
		for qStart > 0 && isIdentRune(runes[qStart-1]) {
			qStart--
		}
		if qStart < qEnd {
			ctx.Qualifier = string(runes[qStart:qEnd])
		}
	}

	// Detect call site: followed by `(` or generic `<...>` then `(`
	k := hi
	for k < len(runes) && (runes[k] == ' ' || runes[k] == '\t') {
		k++
	}
	if k < len(runes) && runes[k] == '(' {
		ctx.IsCall = true
	}

	// Check whether this exact line declares `name` via ExtractFileSymbols (100% accurate for methods, interfaces, classes, funcs!)
	if relFile != "" {
		for _, sy := range ExtractFileSymbols(relFile, content) {
			if sy.Line == line1 && sy.Name == name {
				ctx.IsDecl = true
				ctx.DeclKind = sy.Kind
				break
			}
		}
	}
	if !ctx.IsDecl {
		if classifyLineUsage(line, byteCol, name, false, false) == KindImpl {
			ctx.IsDecl = true
		}
	}
	return ctx
}

// ExtractQualifiedSymbolAt extracts the identifier under (line1, col0), any preceding qualifier
// (e.g. "app" in "app.InitApp"), and whether the cursor already rests on that symbol's declaration.
func ExtractQualifiedSymbolAt(content string, line1, col0 int) (qualifier, name string, isDecl bool) {
	sc := ExtractSymbolContext("", content, line1, col0, false)
	return sc.Qualifier, sc.Name, sc.IsDecl
}

// ExtractFileSymbols parses declarations (functions, methods, interface methods, constructors,
// structs, interfaces, classes, types, consts, vars) from a single file across Go, Java/Kotlin,
// TypeScript/JavaScript, Python, and Rust.
func ExtractFileSymbols(relPath, content string) []SymbolDef {
	if content == "" {
		return nil
	}
	rel := filepath.ToSlash(relPath)
	ext := strings.ToLower(filepath.Ext(rel))
	pkg := filepath.Base(filepath.Dir(rel))
	if pkg == "." || pkg == "/" {
		pkg = ""
	}
	isTest := IsTestFile(rel)
	lines := strings.Split(content, "\n")
	var out []SymbolDef

	add := func(name, kind, recv, sig string, lineIdx int) {
		if name == "" || (!strings.HasSuffix(rel, "builtin/builtin.go") && isStopKeyword(name)) || !isValidIdent(name) {
			return
		}
		col := findWordIndex(lines[lineIdx], name) + 1
		if col < 1 {
			col = 1
		}
		out = append(out, SymbolDef{
			Name:      name,
			Kind:      kind,
			Receiver:  recv,
			Signature: strings.TrimSpace(sig),
			File:      rel,
			Line:      lineIdx + 1,
			Col:       col,
			Pkg:       pkg,
			IsTest:    isTest,
		})
	}

	inGoConstBlock := false
	inGoVarBlock := false
	inGoTypeBlock := false
	goIfaceName := ""
	goIfaceDepth := 0
	mybatisNS := ""

	curTypeName := ""
	curTypeDepth := 0
	inBlockComment := false

	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		if inBlockComment {
			if strings.Contains(t, "*/") {
				inBlockComment = false
			}
			continue
		}
		if strings.HasPrefix(t, "/*") {
			if !strings.Contains(t, "*/") {
				inBlockComment = true
			}
			continue
		}
		if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "*") || strings.HasPrefix(t, "#") {
			continue
		}

		switch ext {
		case ".go":
			if goIfaceName != "" {
				if m := reGoIfaceMeth.FindStringSubmatch(t); len(m) == 2 && !strings.HasPrefix(t, "type ") {
					add(m[1], "method", goIfaceName, t, i)
				}
				goIfaceDepth += strings.Count(t, "{") - strings.Count(t, "}")
				if goIfaceDepth <= 0 {
					goIfaceName = ""
				}
				continue
			}
			if strings.HasPrefix(t, "const (") {
				inGoConstBlock = true
				continue
			}
			if strings.HasPrefix(t, "var (") {
				inGoVarBlock = true
				continue
			}
			if strings.HasPrefix(t, "type (") {
				inGoTypeBlock = true
				continue
			}
			if t == ")" {
				inGoConstBlock, inGoVarBlock, inGoTypeBlock = false, false, false
				continue
			}
			if inGoTypeBlock {
				if m := reGoTypeDecl.FindStringSubmatch("type " + t); len(m) == 3 {
					k := "type"
					if m[2] == "struct" || m[2] == "interface" {
						k = m[2]
					}
					add(m[1], k, "", "type "+t, i)
					if k == "interface" && strings.Contains(t, "{") && !strings.Contains(t, "}") {
						goIfaceName = m[1]
						goIfaceDepth = strings.Count(t, "{") - strings.Count(t, "}")
					}
					continue
				}
			}
			if m := reGoFuncDecl.FindStringSubmatch(t); len(m) == 3 {
				recv := strings.TrimSpace(m[1])
				kind := "func"
				if recv != "" {
					kind = "method"
				}
				add(m[2], kind, recv, t, i)
			} else if m := reGoTypeDecl.FindStringSubmatch(t); len(m) == 3 {
				k := "type"
				if m[2] == "struct" || m[2] == "interface" {
					k = m[2]
				}
				add(m[1], k, "", t, i)
				if k == "interface" && strings.Contains(t, "{") && !strings.Contains(t, "}") {
					goIfaceName = m[1]
					goIfaceDepth = strings.Count(t, "{") - strings.Count(t, "}")
				}
			} else if m := reGoVarConst.FindStringSubmatch(t); len(m) == 2 && !strings.HasPrefix(raw, "\t") && !strings.HasPrefix(raw, " ") {
				k := "var"
				if strings.HasPrefix(t, "const ") {
					k = "const"
				}
				add(m[1], k, "", t, i)
			} else if (inGoConstBlock || inGoVarBlock) && (strings.Contains(t, "=") || strings.Contains(t, "iota")) {
				fields := strings.Fields(t)
				if len(fields) > 0 && isValidIdent(fields[0]) {
					k := "var"
					if inGoConstBlock {
						k = "const"
					}
					add(fields[0], k, "", t, i)
				}
			}

		case ".xml":
			if m := reMyBatisNS.FindStringSubmatch(t); len(m) == 2 {
				ns := m[1]
				if idxDot := strings.LastIndex(ns, "."); idxDot >= 0 {
					mybatisNS = ns[idxDot+1:]
				} else {
					mybatisNS = ns
				}
			}
			if m := reMyBatisStmt.FindStringSubmatch(t); len(m) == 3 {
				sy := SymbolDef{
					Name:        m[2],
					Kind:        "method",
					Receiver:    mybatisNS,
					Signature:   fmt.Sprintf("<%s id=\"%s\">", m[1], m[2]),
					File:        rel,
					Line:        i + 1,
					Col:         max(1, findWordIndex(raw, m[2])+1),
					Pkg:         pkg,
					IsTest:      isTest,
					SourceKind:  "xml-mapper",
					SourceBadge: "MyBatis XML",
				}
				out = append(out, sy)
			}

		case ".java", ".kt", ".kts":
			// Strip leading inline annotations like `@Override public void run()`
			clean := strings.TrimSpace(reJavaAnnotLead.ReplaceAllString(t, ""))
			if clean == "" || strings.HasPrefix(clean, "@") {
				continue
			}
			if m := reJavaTypeDecl.FindStringSubmatch(clean); len(m) == 3 {
				add(m[2], m[1], "", clean, i)
				curTypeName = m[2]
				curTypeDepth = strings.Count(t, "{") - strings.Count(t, "}")
			} else if m := reKotlinFun.FindStringSubmatch(clean); len(m) == 2 {
				add(m[1], "method", curTypeName, clean, i)
			} else if isJavaMethodLine(clean) {
				if m := reJavaCtorDecl.FindStringSubmatch(clean); len(m) == 2 && curTypeName != "" && m[1] == curTypeName {
					add(m[1], "method", curTypeName, clean, i)
				} else if m := reJavaMethDecl.FindStringSubmatch(clean); len(m) == 2 {
					add(m[1], "method", curTypeName, clean, i)
				} else if m := reJavaCtorDecl.FindStringSubmatch(clean); len(m) == 2 && (strings.HasPrefix(clean, "public ") || strings.HasPrefix(clean, "protected ") || strings.HasPrefix(clean, "private ")) {
					add(m[1], "method", curTypeName, clean, i)
				}
			}
			if curTypeName != "" {
				curTypeDepth += strings.Count(t, "{") - strings.Count(t, "}")
				if curTypeDepth < 0 {
					curTypeDepth = 0
				}
			}

		case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte":
			if m := reTSFuncDecl.FindStringSubmatch(t); len(m) == 2 {
				add(m[1], "func", "", t, i)
			} else if m := reTSClassDecl.FindStringSubmatch(t); len(m) == 3 {
				add(m[2], m[1], "", t, i)
				curTypeName = m[2]
				curTypeDepth = strings.Count(t, "{") - strings.Count(t, "}")
			} else if m := reTSConstArrow.FindStringSubmatch(t); len(m) == 2 {
				add(m[1], "func", "", t, i)
			} else if curTypeName != "" && (strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")) && !isControlStmt(t) {
				if m := reTSClassMeth.FindStringSubmatch(t); len(m) == 2 && m[1] != "constructor" {
					add(m[1], "method", curTypeName, t, i)
				}
			} else if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
				if m := reTSConstVal.FindStringSubmatch(t); len(m) == 2 {
					add(m[1], "const", "", t, i)
				}
			}
			if curTypeName != "" {
				curTypeDepth += strings.Count(t, "{") - strings.Count(t, "}")
				if curTypeDepth <= 0 {
					curTypeName = ""
					curTypeDepth = 0
				}
			}

		case ".py":
			if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
				curTypeName = ""
			}
			if m := rePyClassDecl.FindStringSubmatch(t); len(m) == 2 {
				add(m[1], "class", "", t, i)
				curTypeName = m[1]
			} else if m := rePyDefDecl.FindStringSubmatch(t); len(m) == 2 {
				k := "func"
				recv := ""
				if strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t") {
					k = "method"
					recv = curTypeName
				}
				add(m[1], k, recv, t, i)
			}

		case ".rs":
			if m := reRustTypeDecl.FindStringSubmatch(t); len(m) == 3 {
				add(m[2], m[1], "", t, i)
			} else if m := reRustImplHead.FindStringSubmatch(t); len(m) == 2 {
				curTypeName = m[1]
				curTypeDepth = strings.Count(t, "{") - strings.Count(t, "}")
			} else if m := reRustFnDecl.FindStringSubmatch(t); len(m) == 2 {
				k := "func"
				if curTypeName != "" {
					k = "method"
				}
				add(m[1], k, curTypeName, t, i)
			}
			if curTypeName != "" {
				curTypeDepth += strings.Count(t, "{") - strings.Count(t, "}")
				if curTypeDepth <= 0 {
					curTypeName = ""
					curTypeDepth = 0
				}
			}
		}
	}
	return out
}

func isControlStmt(t string) bool {
	for _, pfx := range []string{"if ", "if(", "else", "for ", "for(", "while ", "while(", "switch ", "switch(", "catch ", "catch(", "return ", "return;", "throw ", "try ", "try{", "case ", "new ", "super(", "this("} {
		if strings.HasPrefix(t, pfx) {
			return true
		}
	}
	return false
}

func isJavaMethodLine(clean string) bool {
	if isControlStmt(clean) || strings.HasPrefix(clean, "package ") || strings.HasPrefix(clean, "import ") {
		return false
	}
	paren := strings.IndexByte(clean, '(')
	if paren <= 0 {
		return false
	}
	beforeParen := strings.TrimSpace(clean[:paren])
	if beforeParen == "" {
		return false
	}
	// Assignments (`x = foo(`) are never method declarations
	if strings.Contains(beforeParen, "=") {
		return false
	}
	// Reject qualified calls like `obj.foo(` or `LogUtils.getBlock(` where `.` immediately precedes the method identifier,
	// while ALLOWING qualified return types like `Map.Entry<K, V> getEntry(` or `java.util.List<String> list(`!
	tokEnd := len(beforeParen)
	tokStart := tokEnd
	for tokStart > 0 && isIdentRune(rune(beforeParen[tokStart-1])) {
		tokStart--
	}
	if tokStart == tokEnd {
		return false
	}
	if tokStart > 0 && beforeParen[tokStart-1] == '.' {
		return false
	}
	// Must have either a return type / modifier before the method name (separated by whitespace),
	// OR be a constructor starting with an uppercase identifier.
	lead := strings.TrimSpace(beforeParen[:tokStart])
	methName := beforeParen[tokStart:tokEnd]
	if lead == "" {
		// Bare `foo(` on its own line is a method call unless uppercase constructor with `{`
		if len(methName) == 0 || methName[0] < 'A' || methName[0] > 'Z' || !strings.Contains(clean, "{") {
			return false
		}
	}
	// Interface/abstract methods end with `;`, concrete methods end with `{` or `)` or `throws ...` or multi-line params
	if strings.HasSuffix(clean, ";") {
		return strings.Contains(clean[paren:], ")")
	}
	return true
}

func cleanReceiverType(recv string) string {
	recv = strings.TrimSpace(recv)
	if recv == "" {
		return ""
	}
	// Go receiver `(s *OrderService)` or `s *OrderService[T]` -> `OrderService`
	recv = strings.Trim(recv, "()")
	fields := strings.Fields(recv)
	if len(fields) == 0 {
		return ""
	}
	t := fields[len(fields)-1]
	t = strings.TrimPrefix(t, "*")
	if idx := strings.IndexByte(t, '['); idx >= 0 {
		t = t[:idx]
	}
	if idx := strings.LastIndexByte(t, '.'); idx >= 0 {
		t = t[idx+1:]
	}
	return strings.TrimSpace(t)
}

// FindDefinitions locates declarations of symbol across the cached disk project or in-memory files,
// ranking matches by import path affinity, receiver/variable type inference, call-site preference,
// same file, and same package.
func FindDefinitions(symbol, qualifier, curFile, curContent string, memFiles map[string]string, rootDir string) []SymbolDef {
	return FindDefinitionsWithHint(symbol, qualifier, false, curFile, curContent, memFiles, rootDir)
}

// FindDefinitionsWithHint is like FindDefinitions with an explicit isCall hint (true when followed by `(`)
// so method/function declarations beat fields or variables with the same name.
func FindDefinitionsWithHint(symbol, qualifier string, isCall bool, curFile, curContent string, memFiles map[string]string, rootDir string) []SymbolDef {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return nil
	}
	idx := getWorkspaceIndex(memFiles, rootDir)
	importHints := extractImportHints(curContent)
	qualPathHint := ""
	if qualifier != "" {
		qualPathHint = importHints[qualifier]
	}
	// Infer receiver type for instance method calls like `userService.getUserById(id)` or `application.Run()`!
	inferredQual, inferredType := "", ""
	if qualifier != "" && qualifier != "this" && qualifier != "self" && qualifier != "super" {
		inferredQual, inferredType = inferVarType(curContent, qualifier)
		if inferredType != "" && qualPathHint == "" {
			if h, ok := importHints[inferredType]; ok {
				qualPathHint = h
			} else if inferredQual != "" {
				if h, ok := importHints[inferredQual]; ok {
					qualPathHint = h
				}
			}
		}
	}

	curSlash := filepath.ToSlash(curFile)
	curDir := filepath.ToSlash(filepath.Dir(curSlash))

	type scored struct {
		def   SymbolDef
		score int
	}
	var cands []scored

	// 1. Check local variable / parameter declaration inside curFile when unqualified and NOT a call site
	if qualifier == "" && !isCall && curFile != "" && curContent != "" {
		if loc, ok := findLocalDecl(curFile, curContent, symbol); ok {
			loc.Score = 55
			cands = append(cands, scored{def: loc, score: 55})
		}
	}

	// 2. Fast O(1) lookup from workspace symbol index (plus fresh symbols from curContent in case edited unsaved)
	seenFile := map[string]bool{}
	scoreSym := func(sy SymbolDef, content string) {
		sc := 10
		if !sy.IsTest {
			sc += 20
		}
		if isCall {
			if sy.Kind == "method" || sy.Kind == "func" {
				sc += 45
			}
		} else {
			switch sy.Kind {
			case "func", "method", "struct", "interface", "class", "type":
				sc += 18
			}
		}

		relDir := filepath.ToSlash(filepath.Dir(sy.File))
		baseNoExt := strings.TrimSuffix(filepath.Base(sy.File), filepath.Ext(sy.File))

		if qualPathHint != "" {
			normHint := strings.ReplaceAll(qualPathHint, ".", "/")
			if strings.HasSuffix(normHint, "/"+baseNoExt) || strings.HasSuffix(normHint, "/"+relDir) ||
				normHint == relDir || (relDir != "." && strings.Contains(normHint, relDir)) {
				sc += 130
			}
		}

		if qualifier == "this" || qualifier == "self" {
			if sy.File == curSlash {
				sc += 170
			}
		} else if qualifier != "" {
			qLow := strings.ToLower(qualifier)
			cleanRecv := cleanReceiverType(sy.Receiver)
			if cleanRecv != "" {
				if strings.EqualFold(cleanRecv, qualifier) {
					sc += 165
				} else if strings.Contains(strings.ToLower(cleanRecv), qLow) {
					sc += 110
				}
			}
			if strings.EqualFold(baseNoExt, qualifier) {
				sc += 135
			}
			if strings.EqualFold(filepath.Base(relDir), qualifier) {
				sc += 85
			}
			// Boost when receiver variable's inferred type (e.g. `userService` -> `UserService`) matches!
			if inferredType != "" {
				if cleanRecv != "" && strings.EqualFold(cleanRecv, inferredType) {
					sc += 185
				} else if cleanRecv != "" && strings.Contains(strings.ToLower(cleanRecv), strings.ToLower(inferredType)) {
					sc += 120
				}
				if strings.EqualFold(baseNoExt, inferredType) {
					sc += 145
				}
			}
		} else {
			if sy.File == curSlash {
				sc += 95
			} else if relDir == curDir {
				sc += 50
			}
			// Check if `symbol` itself was directly imported (e.g. `import com.foo.LogUtils;`)
			if h, ok := importHints[symbol]; ok {
				normHint := strings.ReplaceAll(h, ".", "/")
				if strings.HasSuffix(normHint, "/"+baseNoExt) || strings.Contains(normHint, relDir) {
					sc += 130
				}
			}
		}

		if content != "" {
			sy.Excerpt = excerptFromLines(strings.Split(content, "\n"), sy.Line, 15)
		}
		sy.Score = sc
		cands = append(cands, scored{def: sy, score: sc})
	}

	// Score symbols in current buffer first (covers unsaved edits!)
	if curSlash != "" && curContent != "" {
		seenFile[curSlash] = true
		for _, sy := range ExtractFileSymbols(curSlash, curContent) {
			if sy.Name == symbol {
				scoreSym(sy, curContent)
			}
		}
	}

	// Score indexed symbols across the entire project in O(matches)
	for _, sy := range idx.byName[symbol] {
		if seenFile[sy.File] {
			continue
		}
		scoreSym(sy, idx.files[sy.File])
	}

	// 3. Fallback: struct/class field declarations when no method/class matched (or qualifier != "")
	if len(cands) == 0 && !isCall {
		fieldRe := regexp.MustCompile(`^\s+(?:(?:public|private|protected|final|static|readonly)\s+)?(?:[A-Za-z0-9_<>\[\].*]+\s+)?` + regexp.QuoteMeta(symbol) + `\b`)
		checkFields := func(rel, content string) {
			if !strings.Contains(content, symbol) {
				return
			}
			lines := strings.Split(content, "\n")
			relDir := filepath.ToSlash(filepath.Dir(rel))
			for i, ln := range lines {
				if fieldRe.MatchString(ln) && !strings.Contains(ln, ":=") && !strings.Contains(ln, "(") && !strings.HasPrefix(strings.TrimSpace(ln), "//") {
					trimmed := strings.TrimSpace(ln)
					if isControlStmt(trimmed) {
						continue
					}
					sc := 25
					if rel == curSlash {
						sc += 35
					}
					cands = append(cands, scored{
						def: SymbolDef{
							Name: symbol, Kind: "field", Signature: trimmed,
							File: rel, Line: i + 1, Col: max(1, findWordIndex(ln, symbol)+1),
							Pkg: filepath.Base(relDir), IsTest: IsTestFile(rel),
							Excerpt: excerptFromLines(lines, i+1, 12),
							Score:   sc,
						},
						score: sc,
					})
					break
				}
			}
		}
		if curSlash != "" && curContent != "" {
			checkFields(curSlash, curContent)
		}
		if len(cands) == 0 {
			for rel, content := range idx.files {
				if rel == curSlash {
					continue
				}
				checkFields(rel, content)
				if len(cands) >= 12 {
					break
				}
			}
		}
	}

	// 4. Resolve SDK / standard library / third-party dependency sources (Go SDK/modules, JDK src.zip, Maven, node_modules)
	// when inside an external file, when no workspace symbol matched, OR when qualifier points to an external import!
	topWorkspaceScore := 0
	for _, c := range cands {
		if c.score > topWorkspaceScore {
			topWorkspaceScore = c.score
		}
	}
	shouldTryExternal := IsExternalPath(curFile) || len(cands) == 0 || (qualifier != "" && topWorkspaceScore < 150) || (qualPathHint != "" && topWorkspaceScore < 160)
	if shouldTryExternal {
		extDefs := FindExternalDefinitions(symbol, qualifier, isCall, curFile, curContent, rootDir)
		for _, ed := range extDefs {
			sc := ed.Score
			if sc == 0 {
				sc = 110
			}
			if IsExternalPath(curFile) {
				sc += 40
			}
			cands = append(cands, scored{def: ed, score: sc})
		}
	}

	// Sort by score descending, deduplicate by file+line
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		if cands[i].def.File != cands[j].def.File {
			return cands[i].def.File < cands[j].def.File
		}
		return cands[i].def.Line < cands[j].def.Line
	})
	seen := map[string]bool{}
	var out []SymbolDef
	for _, c := range cands {
		key := c.def.File + ":" + strconv.Itoa(c.def.Line)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c.def)
		if len(out) >= 30 {
			break
		}
	}
	return out
}

// FindImplementations resolves concrete implementations of an interface/trait/class OR all
// concrete method implementations matching a method name (⌥⌘B).
func FindImplementations(symbol, curFile, curContent string, memFiles map[string]string, rootDir string) []SymbolDef {
	return FindImplementationsWithContext(symbol, "", curFile, curContent, memFiles, rootDir)
}

// FindImplementationsWithContext implements IDEA / GoLand Go to Implementation(s) (⌥⌘B) with:
//   - Qualifier receiver type inference (`userService.findById()` -> concrete impls of `UserService.findById`)
//   - Go structural interface satisfaction (structs implementing ALL methods of interface `I`)
//   - Java / Kotlin / TypeScript transitive `implements` & `extends` class hierarchy resolution
//   - MyBatis XML Mapper statement linkage (`UserMapper.selectById` -> `UserMapper.xml`)
func FindImplementationsWithContext(symbol, qualifier, curFile, curContent string, memFiles map[string]string, rootDir string) []SymbolDef {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return nil
	}
	idx := getWorkspaceIndex(memFiles, rootDir)

	// Merge unsaved curContent into lookup map so live edits are always reflected
	allFiles := idx.files
	curSlash := filepath.ToSlash(curFile)
	allSymsByName := idx.byName
	if curSlash != "" && curContent != "" && idx.files[curSlash] != curContent {
		tmpFiles := make(map[string]string, len(idx.files)+1)
		for k, v := range idx.files {
			tmpFiles[k] = v
		}
		tmpFiles[curSlash] = curContent
		allFiles = tmpFiles
		tmpSyms := make(map[string][]SymbolDef, len(idx.byName))
		for k, v := range idx.byName {
			for _, sy := range v {
				if sy.File != curSlash {
					tmpSyms[k] = append(tmpSyms[k], sy)
				}
			}
		}
		for _, sy := range ExtractFileSymbols(curSlash, curContent) {
			tmpSyms[sy.Name] = append(tmpSyms[sy.Name], sy)
		}
		allSymsByName = tmpSyms
	}

	isConcreteImpl := func(sy SymbolDef) bool {
		if sy.Kind != "method" {
			return false
		}
		if sy.SourceKind == "xml-mapper" {
			return true
		}
		sig := strings.TrimSpace(sy.Signature)
		if strings.HasSuffix(sig, ";") || strings.Contains(sig, " abstract ") || strings.HasPrefix(sig, "abstract ") {
			return false
		}
		if strings.HasSuffix(strings.ToLower(sy.File), ".go") && !strings.HasPrefix(sig, "func ") {
			return false
		}
		recvType := cleanReceiverType(sy.Receiver)
		if recvType != "" {
			for _, owner := range allSymsByName[recvType] {
				if owner.Kind == "interface" || owner.Kind == "trait" {
					return false
				}
			}
		}
		return true
	}

	// Resolve owner interface/base type when invoked on a method call (`svc.CreateOrder`) or interface method declaration
	ownerType := ""
	if qualifier != "" && qualifier != "this" && qualifier != "self" {
		_, inferred := inferVarType(curContent, qualifier)
		if inferred != "" {
			ownerType = inferred
		} else {
			ownerType = qualifier
		}
	}
	if ownerType == "" && curSlash != "" && curContent != "" {
		// Check if `symbol` is an interface method declared in curContent -> pick its enclosing interface!
		for _, sy := range ExtractFileSymbols(curSlash, curContent) {
			if sy.Name == symbol && sy.Kind == "method" && sy.Receiver != "" {
				ownerType = cleanReceiverType(sy.Receiver)
				break
			}
		}
	}

	// Build concrete subtype map (Java/TS/Kotlin/Rust `implements`/`extends`/`impl ... for ...`)
	findSubtypes := func(base string) map[string]SymbolDef {
		subs := map[string]SymbolDef{}
		if base == "" {
			return subs
		}
		queue := []string{base}
		visited := map[string]bool{base: true}
		for hop := 0; hop < 2 && len(queue) > 0; hop++ {
			nextQ := []string{}
			for _, target := range queue {
				reImpl := regexp.MustCompile(`\b(?:implements|extends)\s+[^{]*\b` + regexp.QuoteMeta(target) + `\b`)
				reRustImpl := regexp.MustCompile(`\bimpl\s+(?:<[^>]+>\s*)?` + regexp.QuoteMeta(target) + `\s+for\s+([A-Za-z_][A-Za-z0-9_]*)`)
				for rel, content := range allFiles {
					if !strings.Contains(content, target) {
						continue
					}
					lines := strings.Split(content, "\n")
					for i, raw := range lines {
						t := strings.TrimSpace(raw)
						cleanT := stripBalancedAngles(t)
						if reImpl.MatchString(cleanT) {
							if m := reJavaTypeDecl.FindStringSubmatch(cleanT); len(m) == 3 {
								if _, ok := subs[m[2]]; !ok {
									subs[m[2]] = SymbolDef{Name: m[2], Kind: m[1], Signature: t, File: rel, Line: i + 1, Col: max(1, findWordIndex(raw, m[2])+1), Pkg: filepath.Base(filepath.Dir(rel)), IsTest: IsTestFile(rel), Excerpt: excerptFromLines(lines, i+1, 14)}
								}
								if !visited[m[2]] {
									visited[m[2]] = true
									nextQ = append(nextQ, m[2])
								}
							} else if m := reTSClassDecl.FindStringSubmatch(cleanT); len(m) == 3 {
								if _, ok := subs[m[2]]; !ok {
									subs[m[2]] = SymbolDef{Name: m[2], Kind: m[1], Signature: t, File: rel, Line: i + 1, Col: max(1, findWordIndex(raw, m[2])+1), Pkg: filepath.Base(filepath.Dir(rel)), IsTest: IsTestFile(rel), Excerpt: excerptFromLines(lines, i+1, 14)}
								}
								if !visited[m[2]] {
									visited[m[2]] = true
									nextQ = append(nextQ, m[2])
								}
							}
						} else if m := reRustImpl.FindStringSubmatch(t); len(m) == 2 {
							if _, ok := subs[m[1]]; !ok {
								subs[m[1]] = SymbolDef{Name: m[1], Kind: "struct", Signature: t, File: rel, Line: i + 1, Col: max(1, findWordIndex(raw, m[1])+1), Pkg: filepath.Base(filepath.Dir(rel)), IsTest: IsTestFile(rel), Excerpt: excerptFromLines(lines, i+1, 14)}
							}
						}
					}
				}
			}
			queue = nextQ
		}
		return subs
	}

	// Build Go structural implementer set for an interface `ifaceName`: structs whose methods cover all interface methods!
	findGoInterfaceImplementers := func(ifaceName string) map[string]bool {
		reqMethods := findInterfaceMethods(ifaceName, curContent, idx)
		if len(reqMethods) == 0 {
			return nil
		}
		// Count how many required methods each receiver struct implements
		recvMethods := map[string]map[string]bool{}
		for mName := range reqMethods {
			for _, sy := range allSymsByName[mName] {
				if !isConcreteImpl(sy) || !strings.HasSuffix(strings.ToLower(sy.File), ".go") {
					continue
				}
				rt := cleanReceiverType(sy.Receiver)
				if rt == "" {
					continue
				}
				if recvMethods[rt] == nil {
					recvMethods[rt] = map[string]bool{}
				}
				recvMethods[rt][mName] = true
			}
		}
		impls := map[string]bool{}
		for rt, have := range recvMethods {
			if len(have) == len(reqMethods) {
				impls[rt] = true
			}
		}
		return impls
	}

	var out []SymbolDef
	seen := map[string]bool{}
	add := func(sy SymbolDef) {
		k := sy.File + "#" + sy.Name + "#" + strconv.Itoa(sy.Line)
		if seen[k] {
			return
		}
		seen[k] = true
		if sy.Excerpt == "" {
			if content := allFiles[sy.File]; content != "" {
				sy.Excerpt = excerptFromLines(strings.Split(content, "\n"), sy.Line, 14)
			}
		}
		out = append(out, sy)
	}

	// Case 1: `symbol` itself is a type (interface / class / trait / abstract class)
	ifaceMethods := findInterfaceMethods(symbol, curContent, idx)
	subtypes := findSubtypes(symbol)
	for _, sub := range subtypes {
		sub.Score = 200
		add(sub)
	}
	if len(ifaceMethods) > 0 {
		// Go structural interface implementers:
		//   - Single-method interface (e.g. Calculator{CalcTotal}, io.Reader{Read}): return the concrete method directly
		//   - Multi-method interface (e.g. Store{Save, Load}): return 1 clean entry per implementing struct (just like GoLand!)
		goImplStructs := findGoInterfaceImplementers(symbol)
		if len(ifaceMethods) > 1 {
			for stName := range goImplStructs {
				for _, sy := range allSymsByName[stName] {
					if sy.Kind == "struct" || sy.Kind == "type" {
						sy.Score = 210
						add(sy)
					}
				}
			}
		} else {
			for mName := range ifaceMethods {
				for _, sy := range allSymsByName[mName] {
					if !isConcreteImpl(sy) {
						continue
					}
					rt := cleanReceiverType(sy.Receiver)
					if len(goImplStructs) > 0 && strings.HasSuffix(strings.ToLower(sy.File), ".go") && !goImplStructs[rt] {
						continue
					}
					if len(subtypes) > 0 && !strings.HasSuffix(strings.ToLower(sy.File), ".go") {
						if _, ok := subtypes[rt]; !ok && sy.SourceKind != "xml-mapper" {
							continue
						}
					}
					sy.Score = 180
					add(sy)
				}
			}
		}
	}

	// Case 2: `symbol` is a method (on an interface, abstract class, Mapper, or call site `svc.Method()`)
	if len(out) == 0 || ownerType != "" {
		ownerSubs := findSubtypes(ownerType)
		ownerGoImpls := findGoInterfaceImplementers(ownerType)

		var exactMatches, fallbackMatches []SymbolDef
		for _, sy := range allSymsByName[symbol] {
			if !isConcreteImpl(sy) {
				continue
			}
			// Skip self declaration line
			if sy.File == curSlash && strings.Contains(curContent, sy.Signature) {
				// Keep if there are no other impls; handled via scoring
			}
			rt := cleanReceiverType(sy.Receiver)
			matchedOwner := false
			if ownerType != "" {
				if _, ok := ownerSubs[rt]; ok {
					matchedOwner = true
					sy.Score = 220
				} else if ownerGoImpls[rt] {
					matchedOwner = true
					sy.Score = 220
				} else if sy.SourceKind == "xml-mapper" && strings.EqualFold(rt, ownerType) {
					matchedOwner = true
					sy.Score = 230
				} else if strings.EqualFold(rt, ownerType) {
					matchedOwner = true
					sy.Score = 180
				}
			}
			if matchedOwner {
				exactMatches = append(exactMatches, sy)
			} else {
				sy.Score = 100
				fallbackMatches = append(fallbackMatches, sy)
			}
		}
		if len(exactMatches) > 0 {
			for _, sy := range exactMatches {
				add(sy)
			}
		} else {
			for _, sy := range fallbackMatches {
				add(sy)
			}
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].IsTest != out[j].IsTest {
			return !out[i].IsTest
		}
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// FindTypeDeclaration infers the type of variable/parameter `symbol` in curContent and jumps to that type (⇧⌘B).
func FindTypeDeclaration(symbol, curFile, curContent string, memFiles map[string]string, rootDir string) []SymbolDef {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return nil
	}
	typeQual, typeName := inferVarType(curContent, symbol)
	if typeName == "" {
		typeName = symbol
	}
	defs := FindDefinitions(typeName, typeQual, curFile, curContent, memFiles, rootDir)
	var types []SymbolDef
	for _, d := range defs {
		if d.Kind == "struct" || d.Kind == "interface" || d.Kind == "class" || d.Kind == "type" || d.Kind == "enum" || d.Kind == "trait" || d.Kind == "record" {
			types = append(types, d)
		}
	}
	if len(types) > 0 {
		return types
	}
	return defs
}

// FindSuperSymbols finds the parent interface/trait/superclass for a method or class (⌘U).
func FindSuperSymbols(symbol, curFile, curContent string, memFiles map[string]string, rootDir string) []SymbolDef {
	return FindSuperSymbolsAt(symbol, 0, curFile, curContent, memFiles, rootDir)
}

// FindSuperSymbolsAt finds the parent interface/trait/superclass for a method or class at line1 (⌘U),
// prioritizing the enclosing class's actual `extends`/`implements` hierarchy (including JDK/Go stdlib!).
func FindSuperSymbolsAt(symbol string, line1 int, curFile, curContent string, memFiles map[string]string, rootDir string) []SymbolDef {
	symbol = strings.TrimSpace(symbol)
	if symbol == "" {
		return nil
	}
	idx := getWorkspaceIndex(memFiles, rootDir)
	var out []SymbolDef
	seen := map[string]bool{}
	add := func(sy SymbolDef) {
		k := sy.File + ":" + strconv.Itoa(sy.Line)
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, sy)
	}

	// Determine enclosing class/receiver in curContent around line1
	enclosingType := findEnclosingTypeAtLine(curFile, curContent, line1)

	// 1. Check if `symbol` itself is a class/interface with `extends` / `implements`
	if parents := parseJavaClassParents(curContent, symbol); len(parents) > 0 {
		for _, tok := range parents {
			for _, d := range FindDefinitions(tok, "", curFile, curContent, memFiles, rootDir) {
				add(d)
			}
		}
		if len(out) > 0 {
			return out
		}
	}

	// 2. If inside a Java/Kotlin/TS class with explicit `extends`/`implements`, look for `symbol` on THOSE parents first!
	if enclosingType != "" {
		if parents := parseJavaClassParents(curContent, enclosingType); len(parents) > 0 {
			for _, pName := range parents {
				for _, sy := range idx.byName[symbol] {
					if strings.EqualFold(cleanReceiverType(sy.Receiver), pName) {
						if content := idx.files[sy.File]; content != "" {
							sy.Excerpt = excerptFromLines(strings.Split(content, "\n"), sy.Line, 14)
						}
						add(sy)
					}
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}

	// 3. Search workspace interfaces/traits declaring method `symbol(` (preferring interfaces satisfied by enclosing Go receiver!)
	methRe := regexp.MustCompile(`^\s*(?:[A-Za-z0-9_$.<>\[\],?\s]+\s+)?` + regexp.QuoteMeta(symbol) + `\s*\(`)
	for rel, content := range idx.files {
		if len(out) >= 20 {
			break
		}
		if !strings.Contains(content, symbol) || (!strings.Contains(content, "interface") && !strings.Contains(content, "trait")) {
			continue
		}
		lines := strings.Split(content, "\n")
		inIface := ""
		braceDepth := 0
		for i, raw := range lines {
			t := strings.TrimSpace(raw)
			if inIface == "" {
				if m := reGoTypeDecl.FindStringSubmatch(t); len(m) == 3 && m[2] == "interface" {
					inIface = m[1]
					braceDepth = strings.Count(t, "{") - strings.Count(t, "}")
					continue
				}
				if m := reJavaTypeDecl.FindStringSubmatch(t); len(m) == 3 && m[1] == "interface" {
					inIface = m[2]
					braceDepth = strings.Count(t, "{") - strings.Count(t, "}")
					continue
				}
				if m := reRustTypeDecl.FindStringSubmatch(t); len(m) == 3 && m[1] == "trait" {
					inIface = m[2]
					braceDepth = strings.Count(t, "{") - strings.Count(t, "}")
					continue
				}
			} else {
				if methRe.MatchString(t) {
					add(SymbolDef{
						Name: inIface + "." + symbol, Kind: "interface", Receiver: inIface, Signature: t,
						File: rel, Line: i + 1, Col: max(1, findWordIndex(raw, symbol)+1),
						Pkg: filepath.Base(filepath.Dir(rel)), IsTest: IsTestFile(rel),
						Excerpt: excerptFromLines(lines, i+1, 14),
					})
				}
				braceDepth += strings.Count(t, "{") - strings.Count(t, "}")
				if braceDepth <= 0 {
					inIface = ""
				}
			}
		}
	}

	// 4. External SDK / library super-interfaces (e.g. Go `io.Reader` / `error` / `fmt.Stringer` or Java `Runnable` / `BaseMapper`!)
	if len(out) == 0 {
		for _, extSuper := range FindExternalSuperSymbols(symbol, enclosingType, curFile, curContent, rootDir) {
			add(extSuper)
		}
	}
	return out
}

func findEnclosingTypeAtLine(relFile, content string, line1 int) string {
	if content == "" {
		return ""
	}
	syms := ExtractFileSymbols(relFile, content)
	best := ""
	for _, sy := range syms {
		if line1 > 0 && sy.Line > line1 {
			break
		}
		if sy.Kind == "class" || sy.Kind == "interface" || sy.Kind == "struct" || sy.Kind == "enum" || sy.Kind == "record" {
			best = sy.Name
		} else if sy.Kind == "method" && sy.Line == line1 && sy.Receiver != "" {
			return cleanReceiverType(sy.Receiver)
		}
	}
	return best
}

// ComputeGutterNavMarkers computes IDEA / GoLand clickable gutter navigation icons for a source file:
//   - "impl" (↓): on interfaces, abstract classes, interface methods, and overridden methods with implementations
//   - "super" (↑): on concrete methods implementing an interface or overriding a parent method
func ComputeGutterNavMarkers(relFile, content string, memFiles map[string]string, rootDir string) []GutterNavMarker {
	if relFile == "" || content == "" || IsExternalPath(relFile) {
		return nil
	}
	syms := ExtractFileSymbols(relFile, content)
	if len(syms) == 0 {
		return nil
	}
	idx := getWorkspaceIndex(memFiles, rootDir)
	isGo := strings.HasSuffix(strings.ToLower(relFile), ".go")
	curSlash := filepath.ToSlash(relFile)

	var markers []GutterNavMarker
	seenLine := map[int]bool{}
	for _, sy := range syms {
		if len(markers) >= 35 {
			break
		}
		if seenLine[sy.Line] {
			continue
		}
		// 1. Interface / trait / abstract class -> ↓ Go to Implementations
		if sy.Kind == "interface" || sy.Kind == "trait" || (sy.Kind == "class" && strings.Contains(sy.Signature, "abstract ")) {
			impls := FindImplementationsWithContext(sy.Name, "", relFile, content, memFiles, rootDir)
			if len(impls) > 0 {
				markers = append(markers, GutterNavMarker{Line: sy.Line, Kind: "impl", Symbol: sy.Name, Count: len(impls), Targets: impls})
				seenLine[sy.Line] = true
			}
			continue
		}
		// 2. Method declarations
		if sy.Kind == "method" {
			sig := strings.TrimSpace(sy.Signature)
			isAbstract := strings.HasSuffix(sig, ";") || strings.Contains(sig, " abstract ") || (isGo && !strings.HasPrefix(sig, "func "))
			if isAbstract {
				impls := FindImplementationsWithContext(sy.Name, cleanReceiverType(sy.Receiver), relFile, content, memFiles, rootDir)
				if len(impls) > 0 {
					markers = append(markers, GutterNavMarker{Line: sy.Line, Kind: "impl", Symbol: sy.Name, Count: len(impls), Targets: impls})
					seenLine[sy.Line] = true
				}
			} else {
				// Concrete method: check if it implements a workspace interface method (fast check via idx)
				supers := findFastWorkspaceSupers(sy.Name, sy.Line, relFile, content, idx)
				// Exclude self
				var filtered []SymbolDef
				for _, sp := range supers {
					if sp.File != curSlash || sp.Line != sy.Line {
						filtered = append(filtered, sp)
					}
				}
				if len(filtered) > 0 {
					markers = append(markers, GutterNavMarker{Line: sy.Line, Kind: "super", Symbol: sy.Name, Count: len(filtered), Targets: filtered})
					seenLine[sy.Line] = true
				}
			}
		}
	}
	return markers
}

func findFastWorkspaceSupers(methodName string, line1 int, relFile, content string, idx *workspaceIndex) []SymbolDef {
	if idx == nil {
		return nil
	}
	var out []SymbolDef
	enclosing := findEnclosingTypeAtLine(relFile, content, line1)
	parents := map[string]bool{}
	for _, p := range parseJavaClassParents(content, enclosing) {
		parents[p] = true
	}
	for _, sy := range idx.byName[methodName] {
		if sy.Kind != "method" {
			continue
		}
		sig := strings.TrimSpace(sy.Signature)
		isGo := strings.HasSuffix(strings.ToLower(sy.File), ".go")
		isIfaceMethod := strings.HasSuffix(sig, ";") || strings.Contains(sig, " abstract ") || (isGo && !strings.HasPrefix(sig, "func "))
		if !isIfaceMethod {
			continue
		}
		rt := cleanReceiverType(sy.Receiver)
		if len(parents) > 0 && !parents[rt] {
			continue
		}
		if content := idx.files[sy.File]; content != "" {
			sy.Excerpt = excerptFromLines(strings.Split(content, "\n"), sy.Line, 12)
		}
		out = append(out, sy)
	}
	return out
}

// SearchWorkspaceSymbols searches symbols across the cached disk project or in-memory files
// for Go to Class (⌘O) and Go to Symbol (⌥⌘O).
func SearchWorkspaceSymbols(query string, classesOnly bool, memFiles map[string]string, rootDir string, limit int) []SymbolDef {
	if limit <= 0 {
		limit = 30
	}
	q := strings.ToLower(strings.TrimSpace(query))
	idx := getWorkspaceIndex(memFiles, rootDir)
	var out []SymbolDef
	for _, sy := range idx.all {
		if classesOnly && sy.Kind != "struct" && sy.Kind != "interface" && sy.Kind != "class" && sy.Kind != "type" && sy.Kind != "enum" && sy.Kind != "trait" && sy.Kind != "record" {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(sy.Name), q) || strings.Contains(strings.ToLower(sy.Signature), q) {
			out = append(out, sy)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func isCodeNavExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".go", ".java", ".kt", ".kts", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs",
		".py", ".rs", ".c", ".cc", ".cpp", ".h", ".hpp", ".cs", ".rb", ".php", ".swift", ".dart", ".vue", ".svelte":
		return true
	}
	return false
}

func extractImportHints(content string) map[string]string {
	hints := map[string]string{}
	for _, raw := range strings.Split(content, "\n") {
		if m := reGoImportLine.FindStringSubmatch(raw); len(m) == 3 {
			alias := m[1]
			impPath := m[2]
			if alias == "" || alias == "import" || alias == "." || alias == "_" {
				alias = filepath.Base(impPath)
			}
			hints[alias] = impPath
			continue
		}
		if m := reJavaImportLine.FindStringSubmatch(raw); len(m) == 2 {
			fqn := m[1]
			parts := strings.Split(fqn, ".")
			if last := parts[len(parts)-1]; last != "*" && last != "" {
				hints[last] = fqn
			}
			continue
		}
		if m := reTSImportLine.FindStringSubmatch(raw); len(m) == 4 {
			src := m[3]
			if m[2] != "" {
				hints[m[2]] = src
			}
			if m[1] != "" {
				for _, tok := range strings.Split(m[1], ",") {
					tok = strings.TrimSpace(tok)
					if idx := strings.Index(tok, " as "); idx >= 0 {
						tok = strings.TrimSpace(tok[idx+4:])
					}
					if tok != "" {
						hints[tok] = src
					}
				}
			}
			continue
		}
		if m := rePyFromImport.FindStringSubmatch(raw); len(m) == 3 {
			mod := m[1]
			for _, tok := range strings.Split(m[2], ",") {
				tok = strings.TrimSpace(tok)
				if idx := strings.Index(tok, " as "); idx >= 0 {
					tok = strings.TrimSpace(tok[idx+4:])
				}
				if tok != "" {
					hints[tok] = mod
				}
			}
		}
	}
	return hints
}

func findLocalDecl(relFile, content, symbol string) (SymbolDef, bool) {
	lines := strings.Split(content, "\n")
	q := regexp.QuoteMeta(symbol)
	reShort := regexp.MustCompile(`\b` + q + `\s*(?:,\s*[A-Za-z0-9_]+\s*)?:=`)
	reParam := regexp.MustCompile(`[\(,\s]` + q + `\s+\*?[A-Za-z_][A-Za-z0-9_.\[\]]*`)
	reJavaLocal := regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_<>\[\].]*\s+` + q + `\s*(?:=|,|\)|;)`)
	for i, raw := range lines {
		t := strings.TrimSpace(raw)
		if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "return ") {
			continue
		}
		if reShort.MatchString(raw) || (strings.HasPrefix(t, "func ") && reParam.MatchString(raw)) || reJavaLocal.MatchString(raw) {
			return SymbolDef{
				Name: symbol, Kind: "var", Signature: t,
				File: filepath.ToSlash(relFile), Line: i + 1, Col: max(1, findWordIndex(raw, symbol)+1),
				Pkg: filepath.Base(filepath.Dir(relFile)), IsTest: IsTestFile(relFile),
				Excerpt: excerptFromLines(lines, i+1, 10),
			}, true
		}
	}
	return SymbolDef{}, false
}

func inferVarType(content, varName string) (qual, typeName string) {
	if content == "" || varName == "" {
		return "", ""
	}
	// Strip balanced generic type arguments `<...>` so nested generics like `Map<String, List<User>> map` match cleanly!
	cleaned := stripBalancedAngles(content)
	q := regexp.QuoteMeta(varName)
	patterns := []*regexp.Regexp{
		// Go param/var: `x *pkg.Type` / `var x pkg.Type` / `x []pkg.Type`
		regexp.MustCompile(`\b` + q + `\s+(?:var\s+)?(?:\[\])?\*?(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Z][A-Za-z0-9_]*)`),
		// TypeScript / Python / Rust annotation: `x: Type`
		regexp.MustCompile(`\b` + q + `\s*:\s*(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Z][A-Za-z0-9_]*)`),
		// Java / C# field, param, local var: `private UserService userService;` / `Map<K,List<V>> map = ...`
		regexp.MustCompile(`\b(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Z][A-Za-z0-9_]*)\s+` + q + `\b`),
		// Go composite literal: `x := &pkg.Type{`
		regexp.MustCompile(`\b` + q + `\s*:?=\s*&?(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Z][A-Za-z0-9_]*)\s*\{`),
		// Java / TS constructor call: `x = new UserService(`
		regexp.MustCompile(`\b` + q + `\s*=\s*new\s+(?:([A-Za-z_][A-Za-z0-9_]*)\.)?([A-Z][A-Za-z0-9_]*)\s*\(`),
		// Go constructor heuristic: `x, err := pkg.NewService(` / `x := pkg.InitApp(`
		regexp.MustCompile(`\b` + q + `(?:\s*,\s*[A-Za-z0-9_]+)?\s*:?=\s*([A-Za-z_][A-Za-z0-9_]*)\.(?:New|Init|Create|Open)([A-Z][A-Za-z0-9_]*)\s*\(`),
	}
	for _, re := range patterns {
		if m := re.FindStringSubmatch(cleaned); len(m) == 3 {
			return m[1], m[2]
		}
	}
	return "", ""
}

func findInterfaceMethods(ifaceName, curContent string, idx *workspaceIndex) map[string]bool {
	methods := map[string]bool{}
	collect := func(content string) {
		if !strings.Contains(content, ifaceName) || !strings.Contains(content, "interface") {
			return
		}
		lines := strings.Split(content, "\n")
		inBody := false
		depth := 0
		for _, raw := range lines {
			t := strings.TrimSpace(raw)
			if !inBody {
				if strings.Contains(t, "type "+ifaceName+" interface") || strings.Contains(t, "interface "+ifaceName) {
					inBody = true
					depth = strings.Count(t, "{") - strings.Count(t, "}")
					continue
				}
			} else {
				if idxP := strings.IndexByte(t, '('); idxP > 0 {
					fields := strings.Fields(t[:idxP])
					if len(fields) > 0 {
						name := fields[len(fields)-1]
						if isValidIdent(name) && !isStopKeyword(name) {
							methods[name] = true
						}
					}
				}
				depth += strings.Count(t, "{") - strings.Count(t, "}")
				if depth <= 0 {
					inBody = false
				}
			}
		}
	}
	collect(curContent)
	if len(methods) == 0 && idx != nil {
		for _, content := range idx.files {
			if len(methods) == 0 {
				collect(content)
			}
		}
	}
	return methods
}

func excerptFromLines(lines []string, line1, count int) string {
	if len(lines) == 0 {
		return ""
	}
	lo := max(0, line1-2)
	hi := min(len(lines), lo+count)
	return strings.Join(lines[lo:hi], "\n")
}

func isValidIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 && !isIdentStart(r) {
			return false
		}
		if !isIdentRune(r) {
			return false
		}
	}
	return true
}
