package nav

import (
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CompletionKind mirrors mygo/ui/editor.CompletionKind cleanly without importing UI packages.
type CompletionKind uint8

const (
	CompText CompletionKind = iota
	CompKeyword
	CompFunction
	CompMethod
	CompVariable
	CompField
	CompType
	CompModule
	CompConstant
	CompSnippet
)

// CompletionItem is one language-aware autocomplete suggestion returned by CompleteAt.
type CompletionItem struct {
	Label         string
	Detail        string
	Kind          CompletionKind
	Insert        string
	Documentation string
	Score         int
}

// CompleteAt returns context-aware code completions at byte offset `off` inside `relFile`,
// supporting dot-member completion (workspace types, inferred receiver types, Go SDK/modules,
// Java JDK src.zip & Maven, JS/TS globals), Java @annotations, file locals, workspace symbols,
// language keywords, and IDE code snippets.
func CompleteAt(relFile, content string, off int, explicit bool, memFiles map[string]string, rootDir string) (startOffset int, items []CompletionItem) {
	return CompleteAtWithDirty(relFile, content, off, explicit, nil, memFiles, rootDir)
}

// CompleteAtWithDirty is like CompleteAt and also overlays live unsaved dirty editor buffers so
// newly declared methods, fields, and classes appear in autocomplete immediately before saving.
func CompleteAtWithDirty(relFile, content string, off int, explicit bool, dirtyFiles, memFiles map[string]string, rootDir string) (startOffset int, items []CompletionItem) {
	if off < 0 {
		off = 0
	}
	if off > len(content) {
		off = len(content)
	}
	ext := strings.ToLower(filepath.Ext(relFile))

	// Find current line start and prefix before caret
	lineStart := strings.LastIndexByte(content[:off], '\n') + 1
	beforeCaret := content[lineStart:off]

	// Skip auto-completion inside line comments unless explicitly requested (⌃Space)
	trimmedBefore := strings.TrimSpace(beforeCaret)
	if !explicit {
		if strings.HasPrefix(trimmedBefore, "//") || (ext == ".py" && strings.HasPrefix(trimmedBefore, "#")) {
			return off, nil
		}
		if insideUnclosedString(beforeCaret) {
			return off, nil
		}
	}

	// Extract typed word prefix and check trigger character right before it
	wordStart := off
	for wordStart > lineStart {
		b := content[wordStart-1]
		if isASCIIWordByte(b) {
			wordStart--
		} else {
			break
		}
	}
	prefix := content[wordStart:off]
	prefixLow := strings.ToLower(prefix)

	// Check for Java/Kotlin `@Annotation` completion
	if (ext == ".java" || ext == ".kt" || ext == ".kts") && wordStart > lineStart && content[wordStart-1] == '@' {
		return wordStart - 1, completeJavaAnnotations("@"+prefix)
	}

	// Check for dot/scope member access (`obj.`, `pkg.`, `this.`, `std::`)
	isMember := false
	qualifier := ""
	if wordStart > lineStart && content[wordStart-1] == '.' {
		isMember = true
		qEnd := wordStart - 1
		qStart := qEnd
		for qStart > lineStart && isASCIIWordByte(content[qStart-1]) {
			qStart--
		}
		qualifier = content[qStart:qEnd]
	} else if wordStart-2 >= lineStart && content[wordStart-2:wordStart] == "::" {
		isMember = true
		qEnd := wordStart - 2
		qStart := qEnd
		for qStart > lineStart && isASCIIWordByte(content[qStart-1]) {
			qStart--
		}
		qualifier = content[qStart:qEnd]
	}

	if isMember {
		if qualifier == "" {
			return wordStart, nil
		}
		line0 := strings.Count(content[:wordStart], "\n")
		runeCol0 := utf8.RuneCountInString(content[lineStart:wordStart])
		return wordStart, completeMembers(relFile, content, ext, qualifier, prefixLow, line0, runeCol0, dirtyFiles, memFiles, rootDir)
	}

	// Don't pop up general completions on empty prefix unless explicitly asked (⌃Space)
	if !explicit && len(prefix) == 0 {
		return wordStart, nil
	}

	return wordStart, completeGeneral(relFile, content, ext, prefix, prefixLow, dirtyFiles, memFiles, rootDir)
}

func completeMembers(relFile, content, ext, qualifier, prefixLow string, line0, runeCol0 int, dirtyFiles, memFiles map[string]string, rootDir string) []CompletionItem {
	idx := getWorkspaceIndex(memFiles, rootDir)
	var out []CompletionItem
	seen := map[string]bool{}
	add := func(it CompletionItem) {
		if it.Label == "" {
			return
		}
		if prefixLow != "" && !fuzzyContains(strings.ToLower(it.Label), prefixLow) {
			return
		}
		key := strings.ToLower(it.Label)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, it)
	}

	// 1. `this.` / `self.` -> members & fields of the current file/class
	if qualifier == "this" || qualifier == "self" {
		for _, sy := range ExtractFileSymbols(relFile, content) {
			if sy.Kind == "method" || sy.Kind == "field" || sy.Kind == "var" {
				add(symToCompItem(sy, 260, ext))
			}
		}
		for _, fld := range extractLocalStructOrClassFields(content, ext) {
			add(fld)
		}
		return rankCompletions(out, prefixLow, 140)
	}

	// Infer variable type using BOTH Winc receiver inference (supports Java generics, Spring fields,
	// Go exported struct field chains `a.State.`) AND inferVarType (`strings.Builder`, etc.)
	inferredQual, inferredType := inferVarType(content, qualifier)
	targetTypes := []string{}
	addTargetType := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" {
			return
		}
		for _, ex := range targetTypes {
			if strings.EqualFold(ex, t) {
				return
			}
		}
		targetTypes = append(targetTypes, t)
	}
	if _, wincType, _ := InferReceiverTypeWinc(relFile, content, line0, runeCol0, "", idx); wincType != "" {
		addTargetType(wincType)
	}
	// Also run Winc receiver inference with a synthetic dummy member after the dot when caret is right on `obj.`
	if len(targetTypes) == 0 {
		lines := strings.Split(content, "\n")
		if line0 >= 0 && line0 < len(lines) {
			orig := lines[line0]
			r := []rune(orig)
			c0 := min(runeCol0, len(r))
			lines[line0] = string(r[:c0]) + "__x" + string(r[c0:])
			if _, wt, _ := InferReceiverTypeWinc(relFile, strings.Join(lines, "\n"), line0, c0, "__x", idx); wt != "" {
				addTargetType(wt)
			}
		}
	}
	addTargetType(inferredType)
	addTargetType(qualifier)

	// 2. Workspace + Dirty Buffer type members (methods & fields of matching class/struct/interface) + package exports
	imports := extractImportHints(content)
	qualImport := imports[qualifier]
	if qualImport == "" && inferredQual != "" {
		qualImport = imports[inferredQual]
	}

	curSlash := filepath.ToSlash(relFile)
	collectSyms := func(syms []SymbolDef, bonus int) {
		for _, sy := range syms {
			if !IsRelatedLanguage(curSlash, sy.File) {
				continue
			}
			rt := cleanReceiverType(sy.Receiver)
			matchedType := false
			for _, tt := range targetTypes {
				if rt != "" && strings.EqualFold(rt, tt) {
					matchedType = true
					break
				}
			}
			if matchedType && sy.Kind == "method" {
				sc := 250 + bonus
				if sy.SourceKind == "xml-mapper" {
					sc = 180
				}
				add(symToCompItem(sy, sc, ext))
				continue
			}
			// Go / TS package-qualified access (`svc.NewOrderService`, `runcfg.Detect`)
			if qualImport != "" || strings.EqualFold(sy.Pkg, qualifier) {
				relDir := filepath.ToSlash(filepath.Dir(sy.File))
				dirMatch := strings.EqualFold(filepath.Base(relDir), qualifier)
				if qualImport != "" {
					normImp := strings.ReplaceAll(qualImport, ".", "/")
					if strings.HasSuffix(normImp, "/"+relDir) || normImp == relDir || strings.Contains(normImp, "/"+filepath.Base(relDir)) {
						dirMatch = true
					}
				}
				if dirMatch && sy.Receiver == "" && sy.File != curSlash {
					if ext == ".go" && len(sy.Name) > 0 && !unicode.IsUpper([]rune(sy.Name)[0]) {
						continue
					}
					add(symToCompItem(sy, 220+bonus, ext))
				}
			}
		}
	}
	for dRel, dBody := range dirtyFiles {
		if IsExternalPath(dRel) || !IsRelatedLanguage(curSlash, dRel) {
			continue
		}
		collectSyms(ExtractFileSymbols(dRel, dBody), 12)
	}
	collectSyms(idx.all, 0)

	// Also inspect struct/class fields of matching workspace type directly
	for _, tt := range targetTypes {
		for _, def := range idx.byName[tt] {
			if def.Kind == "struct" || def.Kind == "class" || def.Kind == "interface" || def.Kind == "record" {
				if fContent := idx.files[def.File]; fContent != "" {
					for _, fld := range extractFieldsOfType(fContent, tt, ext) {
						add(fld)
					}
				}
			}
		}
	}

	// 3. External SDK & Dependency Member Completion (Go stdlib/modules, Java JDK src.zip, JS/TS globals)
	switch ext {
	case ".go":
		ge := getGoEnv()
		pkgImp := imports[qualifier]
		recvFilter := ""
		if pkgImp == "" && inferredQual != "" {
			pkgImp = imports[inferredQual]
			recvFilter = inferredType
		}
		if pkgImp != "" {
			if dir, badge, kind, vPrefix := resolveGoImportDir(pkgImp, relFile, rootDir, ge); dir != "" {
				if pkg := loadGoPkgDir(dir, badge, kind, vPrefix); pkg != nil {
					for _, sy := range pkg.syms {
						if len(sy.Name) == 0 || !unicode.IsUpper([]rune(sy.Name)[0]) {
							continue
						}
						if recvFilter != "" {
							if !strings.EqualFold(cleanReceiverType(sy.Receiver), recvFilter) {
								continue
							}
						} else if sy.Receiver != "" {
							continue
						}
						it := symToCompItem(sy, 210, ext)
						if it.Detail == "" {
							it.Detail = badge
						}
						add(it)
					}
				}
			}
		}
	case ".java", ".kt", ".kts":
		if jdk := getJDKSourceIndex(); jdk != nil {
			impMap, wilds, pkgName := extractJavaImports(content)
			var fqns []string
			for _, tt := range targetTypes {
				if f, ok := impMap[tt]; ok {
					fqns = append(fqns, f)
				}
				if pkgName != "" {
					fqns = append(fqns, pkgName+"."+tt)
				}
				fqns = append(fqns, "java.lang."+tt)
				for _, wc := range wilds {
					fqns = append(fqns, wc+"."+tt)
				}
			}
			for _, fqn := range fqns {
				if entry, ok := jdk.byFQN[fqn]; ok {
					vFile := ExternalPrefix + "jdk/" + stripJDKModulePrefix(entry)
					if src := readZipEntryCached(jdk.zipPath, entry, vFile); src != "" {
						for _, sy := range ExtractFileSymbols(vFile, src) {
							if sy.Kind == "method" && (strings.Contains(sy.Signature, "public ") || strings.Contains(sy.Signature, "default ") || !strings.Contains(sy.Signature, "private ")) {
								it := symToCompItem(sy, 200, ext)
								it.Documentation = jdk.jdkLabel + " · " + fqn
								add(it)
							}
						}
						break
					}
				}
			}
		}
		// Standard Java quick members for System / String / List / Map / Optional / Stream / Logger / etc.
		for _, tt := range targetTypes {
			for _, it := range javaBuiltinMembers(tt) {
				add(it)
			}
		}
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue":
		for _, tt := range targetTypes {
			for _, it := range jsBuiltinMembers(tt) {
				add(it)
			}
		}
	case ".py":
		for _, tt := range targetTypes {
			for _, it := range pyBuiltinMembers(tt) {
				add(it)
			}
		}
	}
	if ext == ".go" {
		for _, tt := range targetTypes {
			for _, it := range goBuiltinMembers(tt) {
				add(it)
			}
		}
	}

	return rankCompletions(out, prefixLow, 140)
}

func completeGeneral(relFile, content, ext, prefix, prefixLow string, dirtyFiles, memFiles map[string]string, rootDir string) []CompletionItem {
	var out []CompletionItem
	seen := map[string]bool{}
	add := func(it CompletionItem) {
		if it.Label == "" {
			return
		}
		if prefixLow != "" && !fuzzyContains(strings.ToLower(it.Label), prefixLow) {
			return
		}
		key := strings.ToLower(it.Label)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, it)
	}

	// 1. Symbols declared in the current file (methods, funcs, classes, structs, consts, vars)
	for _, sy := range ExtractFileSymbols(relFile, content) {
		add(symToCompItem(sy, 260, ext))
	}

	// 2. Imported package aliases & imported class/symbol names in current file
	for alias, impPath := range extractImportHints(content) {
		add(CompletionItem{
			Label:  alias,
			Detail: impPath,
			Kind:   CompModule,
			Score:  240,
		})
	}

	// 3. Local variables, parameters, and identifiers used in current file
	for _, id := range extractCurrentFileIdentifiers(content) {
		if id == prefix || isStopKeyword(id) {
			continue
		}
		add(CompletionItem{
			Label:  id,
			Detail: "local",
			Kind:   CompVariable,
			Score:  195,
		})
	}

	// 4. Language keywords & high-value IDE snippets
	for _, it := range langKeywordsAndSnippets(ext) {
		add(it)
	}

	// 5. Dirty open buffers + full related-language workspace symbols
	// NOTE: Do NOT prematurely cut off at 50 items before ranking! mygo's editor filters the returned
	// candidate list locally on subsequent keystrokes for the same word, so we must return a rich
	// ranked pool (up to 260 items) so typing 2nd/3rd/4th chars always finds every workspace symbol!
	if len(prefix) >= 1 {
		idx := getWorkspaceIndex(memFiles, rootDir)
		curSlash := filepath.ToSlash(relFile)
		curDir := filepath.ToSlash(filepath.Dir(curSlash))
		addWS := func(syms []SymbolDef, bonus int) {
			for _, sy := range syms {
				if sy.Kind == "method" && sy.Receiver != "" {
					continue
				}
				if !IsRelatedLanguage(curSlash, sy.File) {
					continue
				}
				if prefixLow != "" && !fuzzyContains(strings.ToLower(sy.Name), prefixLow) {
					continue
				}
				sc := 165 + bonus
				if filepath.ToSlash(filepath.Dir(sy.File)) == curDir {
					sc += 45
				}
				if sy.IsTest {
					sc -= 30
				}
				add(symToCompItem(sy, sc, ext))
			}
		}
		for dRel, dBody := range dirtyFiles {
			if IsExternalPath(dRel) || filepath.ToSlash(dRel) == curSlash || !IsRelatedLanguage(curSlash, dRel) {
				continue
			}
			addWS(ExtractFileSymbols(dRel, dBody), 12)
		}
		addWS(idx.all, 0)
	}

	return rankCompletions(out, prefixLow, 260)
}

func symToCompItem(sy SymbolDef, score int, ext string) CompletionItem {
	kind := CompVariable
	insert := sy.Name
	switch sy.Kind {
	case "func":
		kind = CompFunction
		insert = sy.Name + "()"
	case "method":
		kind = CompMethod
		insert = sy.Name + "()"
	case "struct", "interface", "class", "type", "enum", "trait", "record":
		kind = CompType
	case "const":
		kind = CompConstant
	case "field":
		kind = CompField
	}
	fullSig := strings.TrimSpace(sy.Signature)
	detail := fullSig
	if idx := strings.IndexByte(detail, '{'); idx >= 0 {
		detail = strings.TrimSpace(detail[:idx])
	}
	if sy.Kind == "method" || sy.Kind == "func" {
		if idx := strings.Index(detail, sy.Name+"("); idx >= 0 {
			detail = strings.TrimSpace(detail[idx+len(sy.Name):])
		}
	}
	if len([]rune(detail)) > 36 {
		detail = string([]rune(detail)[:36]) + "…"
	}
	doc := sy.File
	if sy.SourceBadge != "" {
		doc = sy.SourceBadge + " · " + filepath.Base(sy.File)
	}
	if fullSig != "" && fullSig != detail {
		sigClean := fullSig
		if idx := strings.IndexByte(sigClean, '{'); idx >= 0 {
			sigClean = strings.TrimSpace(sigClean[:idx])
		}
		if sigClean != "" {
			doc = sigClean + "  (" + doc + ")"
		}
	}
	return CompletionItem{
		Label:         sy.Name,
		Detail:        detail,
		Kind:          kind,
		Insert:        insert,
		Documentation: doc,
		Score:         score,
	}
}

func rankCompletions(items []CompletionItem, prefixLow string, limit int) []CompletionItem {
	if prefixLow != "" {
		for i := range items {
			lbl := strings.ToLower(items[i].Label)
			switch {
			case lbl == prefixLow:
				items[i].Score += 200
			case strings.HasPrefix(lbl, prefixLow):
				items[i].Score += 120
			case strings.Contains(lbl, prefixLow):
				items[i].Score += 50
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		if len(items[i].Label) != len(items[j].Label) {
			return len(items[i].Label) < len(items[j].Label)
		}
		return items[i].Label < items[j].Label
	})
	if limit > 0 && len(items) > limit {
		return items[:limit]
	}
	return items
}

func fuzzyContains(text, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(text, query) {
		return true
	}
	qi := 0
	qr := []rune(query)
	for _, r := range text {
		if r == qr[qi] {
			qi++
			if qi == len(qr) {
				return true
			}
		}
	}
	return false
}

func insideUnclosedString(beforeCaret string) bool {
	inDbl, inSgl, inTick := false, false, false
	esc := false
	for _, r := range beforeCaret {
		if esc {
			esc = false
			continue
		}
		if r == '\\' && (inDbl || inSgl) {
			esc = true
			continue
		}
		switch r {
		case '"':
			if !inSgl && !inTick {
				inDbl = !inDbl
			}
		case '\'':
			if !inDbl && !inTick {
				inSgl = !inSgl
			}
		case '`':
			if !inDbl && !inSgl {
				inTick = !inTick
			}
		}
	}
	return inDbl || inSgl || inTick
}

func isASCIIWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

func extractCurrentFileIdentifiers(content string) []string {
	seen := map[string]bool{}
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() >= 2 {
			id := cur.String()
			if !seen[id] && isIdentStart([]rune(id)[0]) {
				seen[id] = true
				out = append(out, id)
			}
		}
		cur.Reset()
	}
	for _, r := range content {
		if isIdentRune(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
		if len(out) >= 160 {
			break
		}
	}
	flush()
	return out
}

func extractLocalStructOrClassFields(content, ext string) []CompletionItem {
	var out []CompletionItem
	for _, raw := range strings.Split(content, "\n") {
		t := strings.TrimSpace(raw)
		if t == "" || strings.HasPrefix(t, "//") || strings.Contains(t, "(") {
			continue
		}
		if ext == ".java" || ext == ".kt" || ext == ".ts" || ext == ".tsx" {
			if (strings.HasPrefix(t, "private ") || strings.HasPrefix(t, "protected ") || strings.HasPrefix(t, "public ")) && strings.HasSuffix(t, ";") {
				clean := strings.TrimSuffix(stripBalancedAngles(t), ";")
				if idxEq := strings.IndexByte(clean, '='); idxEq > 0 {
					clean = clean[:idxEq]
				}
				fields := strings.Fields(clean)
				if len(fields) >= 2 {
					nm := fields[len(fields)-1]
					if isValidIdent(nm) {
						out = append(out, CompletionItem{Label: nm, Detail: t, Kind: CompField, Score: 245})
					}
				}
			}
		}
	}
	return out
}

func extractFieldsOfType(content, typeName, ext string) []CompletionItem {
	lines := strings.Split(content, "\n")
	inBody := false
	depth := 0
	var out []CompletionItem
	for _, raw := range lines {
		t := strings.TrimSpace(raw)
		if !inBody {
			if strings.Contains(t, "type "+typeName+" struct") || strings.Contains(t, "class "+typeName) || strings.Contains(t, "interface "+typeName) {
				inBody = true
				depth = strings.Count(t, "{") - strings.Count(t, "}")
				continue
			}
			continue
		}
		depth += strings.Count(t, "{") - strings.Count(t, "}")
		if depth <= 0 {
			break
		}
		if t == "" || strings.HasPrefix(t, "//") || strings.Contains(t, "(") {
			continue
		}
		if ext == ".go" {
			fields := strings.Fields(t)
			if len(fields) >= 2 && isValidIdent(fields[0]) {
				out = append(out, CompletionItem{Label: fields[0], Detail: fields[1], Kind: CompField, Score: 235})
			}
		} else if strings.HasSuffix(t, ";") {
			clean := strings.TrimSuffix(stripBalancedAngles(t), ";")
			if idxEq := strings.IndexByte(clean, '='); idxEq > 0 {
				clean = clean[:idxEq]
			}
			fields := strings.Fields(clean)
			if len(fields) >= 2 {
				nm := fields[len(fields)-1]
				if isValidIdent(nm) {
					out = append(out, CompletionItem{Label: nm, Detail: t, Kind: CompField, Score: 235})
				}
			}
		}
	}
	return out
}

func completeJavaAnnotations(prefix string) []CompletionItem {
	prefixLow := strings.ToLower(prefix)
	annots := []struct{ lbl, detail string }{
		{"@Override", "java.lang.Override"},
		{"@Autowired", "Spring DI injection"},
		{"@Resource", "JSR-250 resource injection"},
		{"@Service", "Spring service bean"},
		{"@Component", "Spring component bean"},
		{"@Repository", "Spring repository bean"},
		{"@RestController", "Spring REST controller"},
		{"@Controller", "Spring MVC controller"},
		{"@RequestMapping", "HTTP route mapping"},
		{"@GetMapping", "HTTP GET route"},
		{"@PostMapping", "HTTP POST route"},
		{"@PutMapping", "HTTP PUT route"},
		{"@DeleteMapping", "HTTP DELETE route"},
		{"@PathVariable", "Path parameter binding"},
		{"@RequestParam", "Query parameter binding"},
		{"@RequestBody", "JSON request body binding"},
		{"@Transactional", "Spring transaction boundary"},
		{"@Valid", "Bean validation trigger"},
		{"@Configuration", "Spring configuration class"},
		{"@Bean", "Spring bean producer"},
		{"@Value", "Property placeholder injection"},
		{"@Data", "Lombok getter/setter/toString/equals"},
		{"@Getter", "Lombok getter"},
		{"@Setter", "Lombok setter"},
		{"@Builder", "Lombok builder pattern"},
		{"@Slf4j", "Lombok SLF4J logger field"},
		{"@RequiredArgsConstructor", "Lombok constructor injection"},
		{"@PreAuthorize", "Spring Security SpEL guard"},
		{"@Test", "JUnit test method"},
		{"@BeforeEach", "JUnit setup hook"},
		{"@Deprecated", "java.lang.Deprecated"},
		{"@SuppressWarnings", "Suppress compiler warnings"},
	}
	var out []CompletionItem
	for _, a := range annots {
		if fuzzyContains(strings.ToLower(a.lbl), prefixLow) {
			out = append(out, CompletionItem{
				Label:  a.lbl,
				Detail: a.detail,
				Kind:   CompType,
				Insert: a.lbl,
				Score:  240,
			})
		}
	}
	return rankCompletions(out, prefixLow, 30)
}

func jsBuiltinMembers(qualifier string) []CompletionItem {
	switch qualifier {
	case "console":
		return []CompletionItem{
			{Label: "log", Detail: "console.log(...data)", Kind: CompMethod, Insert: "log()", Score: 240},
			{Label: "error", Detail: "console.error(...data)", Kind: CompMethod, Insert: "error()", Score: 230},
			{Label: "warn", Detail: "console.warn(...data)", Kind: CompMethod, Insert: "warn()", Score: 225},
			{Label: "table", Detail: "console.table(tabularData)", Kind: CompMethod, Insert: "table()", Score: 215},
		}
	case "JSON":
		return []CompletionItem{
			{Label: "stringify", Detail: "JSON.stringify(value, replacer?, space?)", Kind: CompMethod, Insert: "stringify()", Score: 240},
			{Label: "parse", Detail: "JSON.parse(text)", Kind: CompMethod, Insert: "parse()", Score: 235},
		}
	case "Object":
		return []CompletionItem{
			{Label: "keys", Detail: "Object.keys(o): string[]", Kind: CompMethod, Insert: "keys()", Score: 240},
			{Label: "values", Detail: "Object.values(o)", Kind: CompMethod, Insert: "values()", Score: 235},
			{Label: "entries", Detail: "Object.entries(o)", Kind: CompMethod, Insert: "entries()", Score: 230},
			{Label: "assign", Detail: "Object.assign(target, ...sources)", Kind: CompMethod, Insert: "assign()", Score: 225},
		}
	case "Promise":
		return []CompletionItem{
			{Label: "all", Detail: "Promise.all(values)", Kind: CompMethod, Insert: "all()", Score: 240},
			{Label: "allSettled", Detail: "Promise.allSettled(values)", Kind: CompMethod, Insert: "allSettled()", Score: 230},
			{Label: "resolve", Detail: "Promise.resolve(value)", Kind: CompMethod, Insert: "resolve()", Score: 225},
			{Label: "reject", Detail: "Promise.reject(reason)", Kind: CompMethod, Insert: "reject()", Score: 220},
		}
	}
	return nil
}

func langKeywordsAndSnippets(ext string) []CompletionItem {
	kw := func(words ...string) []CompletionItem {
		out := make([]CompletionItem, 0, len(words))
		for _, w := range words {
			out = append(out, CompletionItem{Label: w, Detail: "keyword", Kind: CompKeyword, Score: 140})
		}
		return out
	}
	switch ext {
	case ".go":
		items := kw("func", "return", "if", "else", "for", "range", "switch", "case", "default", "select",
			"defer", "go", "type", "struct", "interface", "package", "import", "const", "var", "map", "chan",
			"break", "continue", "fallthrough", "nil", "true", "false", "iota",
			"string", "int", "int64", "uint64", "float64", "bool", "byte", "rune", "error", "any")
		items = append(items,
			CompletionItem{Label: "append", Detail: "func append(slice []Type, elems ...Type) []Type", Kind: CompFunction, Insert: "append()", Score: 165},
			CompletionItem{Label: "make", Detail: "func make(t Type, size ...IntegerType) Type", Kind: CompFunction, Insert: "make()", Score: 165},
			CompletionItem{Label: "len", Detail: "func len(v Type) int", Kind: CompFunction, Insert: "len()", Score: 165},
			CompletionItem{Label: "cap", Detail: "func cap(v Type) int", Kind: CompFunction, Insert: "cap()", Score: 155},
			CompletionItem{Label: "delete", Detail: "func delete(m map[K]V, key K)", Kind: CompFunction, Insert: "delete()", Score: 155},
			CompletionItem{Label: "iferr", Detail: "if err != nil { return err }", Kind: CompSnippet, Insert: "if err != nil {\n\treturn err\n}", Score: 185},
			CompletionItem{Label: "forr", Detail: "for _, v := range items { ... }", Kind: CompSnippet, Insert: "for _, v := range items {\n\t\n}", Score: 180},
			CompletionItem{Label: "fori", Detail: "for i := 0; i < n; i++ { ... }", Kind: CompSnippet, Insert: "for i := 0; i < n; i++ {\n\t\n}", Score: 175},
			CompletionItem{Label: "tfunc", Detail: "func TestName(t *testing.T)", Kind: CompSnippet, Insert: "func TestName(t *testing.T) {\n\t\n}", Score: 175},
		)
		return items

	case ".java", ".kt", ".kts":
		items := kw("public", "private", "protected", "class", "interface", "enum", "record", "extends", "implements",
			"static", "final", "void", "return", "if", "else", "for", "while", "do", "switch", "case", "default",
			"try", "catch", "finally", "throw", "throws", "new", "this", "super", "import", "package",
			"synchronized", "abstract", "boolean", "int", "long", "double", "null", "true", "false")
		for _, typ := range []string{"String", "Integer", "Long", "Boolean", "Object", "List", "ArrayList", "Map", "HashMap", "Set", "HashSet", "Optional", "StringBuilder", "Collections", "Collectors", "Objects", "ResponseEntity", "LocalDateTime"} {
			items = append(items, CompletionItem{Label: typ, Detail: "Java standard type", Kind: CompType, Score: 155})
		}
		items = append(items,
			CompletionItem{Label: "psvm", Detail: "public static void main(String[] args)", Kind: CompSnippet, Insert: "public static void main(String[] args) {\n    \n}", Score: 185},
			CompletionItem{Label: "sout", Detail: "System.out.println()", Kind: CompSnippet, Insert: "System.out.println()", Score: 185},
			CompletionItem{Label: "fori", Detail: "for (int i = 0; i < n; i++)", Kind: CompSnippet, Insert: "for (int i = 0; i < n; i++) {\n    \n}", Score: 175},
			CompletionItem{Label: "trycatch", Detail: "try { ... } catch (Exception e) { ... }", Kind: CompSnippet, Insert: "try {\n    \n} catch (Exception e) {\n    \n}", Score: 175},
		)
		return items

	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte":
		items := kw("const", "let", "var", "function", "async", "await", "return", "import", "export", "default",
			"interface", "type", "enum", "class", "extends", "implements", "if", "else", "for", "of", "in",
			"while", "switch", "case", "try", "catch", "finally", "throw", "new", "this", "typeof", "keyof",
			"readonly", "null", "undefined", "true", "false", "void", "string", "number", "boolean", "unknown", "any")
		items = append(items,
			CompletionItem{Label: "console", Detail: "Global Console", Kind: CompModule, Score: 165},
			CompletionItem{Label: "Promise", Detail: "Promise<T>", Kind: CompType, Score: 160},
			CompletionItem{Label: "Record", Detail: "Record<K, V>", Kind: CompType, Score: 155},
			CompletionItem{Label: "clg", Detail: "console.log()", Kind: CompSnippet, Insert: "console.log()", Score: 180},
			CompletionItem{Label: "afn", Detail: "async () => { ... }", Kind: CompSnippet, Insert: "async () => {\n  \n}", Score: 175},
		)
		return items

	case ".py":
		items := kw("def", "async", "await", "class", "return", "if", "elif", "else", "for", "in", "while",
			"try", "except", "finally", "raise", "with", "as", "import", "from", "lambda", "yield", "pass",
			"break", "continue", "and", "or", "not", "is", "None", "True", "False", "self",
			"str", "int", "float", "bool", "list", "dict", "set", "tuple")
		items = append(items,
			CompletionItem{Label: "print", Detail: "print(*values)", Kind: CompFunction, Insert: "print()", Score: 165},
			CompletionItem{Label: "len", Detail: "len(obj) -> int", Kind: CompFunction, Insert: "len()", Score: 160},
			CompletionItem{Label: "range", Detail: "range(stop)", Kind: CompFunction, Insert: "range()", Score: 160},
			CompletionItem{Label: "ifmain", Detail: "if __name__ == '__main__':", Kind: CompSnippet, Insert: "if __name__ == \"__main__\":\n    ", Score: 180},
		)
		return items

	case ".rs":
		items := kw("fn", "pub", "struct", "enum", "trait", "impl", "let", "mut", "const", "static", "match",
			"if", "else", "for", "in", "while", "loop", "return", "use", "mod", "crate", "async", "await",
			"self", "Self", "where", "true", "false", "Some", "None", "Ok", "Err", "Result", "Option", "Vec", "String")
		items = append(items,
			CompletionItem{Label: "println!", Detail: "println!(\"{}\", val)", Kind: CompSnippet, Insert: "println!(\"{}\", )", Score: 175},
		)
		return items

	case ".sql":
		return kw("SELECT", "FROM", "WHERE", "JOIN", "LEFT JOIN", "INNER JOIN", "ON", "GROUP BY", "ORDER BY",
			"HAVING", "LIMIT", "OFFSET", "INSERT INTO", "VALUES", "UPDATE", "SET", "DELETE FROM",
			"CREATE TABLE", "CREATE INDEX", "ALTER TABLE", "EXPLAIN", "DISTINCT", "COUNT(*)", "AS", "AND", "OR", "IN", "IS NULL", "NOT NULL")

	case ".http":
		return []CompletionItem{
			{Label: "GET", Detail: "HTTP GET request", Kind: CompKeyword, Insert: "GET ", Score: 190},
			{Label: "POST", Detail: "HTTP POST request", Kind: CompKeyword, Insert: "POST ", Score: 190},
			{Label: "PUT", Detail: "HTTP PUT request", Kind: CompKeyword, Insert: "PUT ", Score: 185},
			{Label: "PATCH", Detail: "HTTP PATCH request", Kind: CompKeyword, Insert: "PATCH ", Score: 180},
			{Label: "DELETE", Detail: "HTTP DELETE request", Kind: CompKeyword, Insert: "DELETE ", Score: 185},
			{Label: "Authorization", Detail: "Bearer token header", Kind: CompField, Insert: "Authorization: Bearer {{token}}", Score: 180},
			{Label: "Content-Type", Detail: "JSON content type", Kind: CompField, Insert: "Content-Type: application/json", Score: 180},
			{Label: "Accept", Detail: "JSON accept header", Kind: CompField, Insert: "Accept: application/json", Score: 175},
		}

	case ".xml":
		return []CompletionItem{
			{Label: "select", Detail: "MyBatis <select id=\"...\" resultType=\"...\">", Kind: CompSnippet, Insert: "<select id=\"\" resultType=\"\">\n    \n</select>", Score: 190},
			{Label: "insert", Detail: "MyBatis <insert id=\"...\">", Kind: CompSnippet, Insert: "<insert id=\"\">\n    \n</insert>", Score: 185},
			{Label: "update", Detail: "MyBatis <update id=\"...\">", Kind: CompSnippet, Insert: "<update id=\"\">\n    \n</update>", Score: 185},
			{Label: "delete", Detail: "MyBatis <delete id=\"...\">", Kind: CompSnippet, Insert: "<delete id=\"\">\n    \n</delete>", Score: 185},
			{Label: "resultMap", Detail: "MyBatis <resultMap id=\"...\" type=\"...\">", Kind: CompSnippet, Insert: "<resultMap id=\"\" type=\"\">\n    \n</resultMap>", Score: 180},
			{Label: "if", Detail: "MyBatis <if test=\"... != null\">", Kind: CompSnippet, Insert: "<if test=\" != null\"></if>", Score: 180},
			{Label: "foreach", Detail: "MyBatis <foreach collection=\"...\" item=\"...\">", Kind: CompSnippet, Insert: "<foreach collection=\"\" item=\"item\" open=\"(\" separator=\",\" close=\")\">#{item}</foreach>", Score: 175},
			{Label: "where", Detail: "MyBatis <where> block", Kind: CompSnippet, Insert: "<where>\n    \n</where>", Score: 175},
		}

	case ".yml", ".yaml":
		return []CompletionItem{
			{Label: "spring", Detail: "Spring Boot config root", Kind: CompKeyword, Insert: "spring:\n  ", Score: 185},
			{Label: "datasource", Detail: "Spring datasource block", Kind: CompField, Insert: "datasource:\n  url: \n  username: \n  password: ", Score: 180},
			{Label: "server", Detail: "HTTP server config", Kind: CompKeyword, Insert: "server:\n  port: 8080", Score: 180},
			{Label: "logging", Detail: "Logging level config", Kind: CompKeyword, Insert: "logging:\n  level:\n    root: INFO", Score: 175},
			{Label: "profiles", Detail: "Active profile selector", Kind: CompField, Insert: "profiles:\n  active: dev", Score: 175},
		}

	case ".sh", ".bash", ".zsh":
		return kw("if", "then", "else", "elif", "fi", "for", "in", "do", "done", "while", "case", "esac",
			"function", "local", "export", "return", "exit", "echo", "printf", "set", "grep", "awk", "sed", "curl", "jq")
	}
	return nil
}

func javaBuiltinMembers(t string) []CompletionItem {
	switch t {
	case "System":
		return []CompletionItem{
			{Label: "out", Detail: "PrintStream", Kind: CompField, Score: 235},
			{Label: "err", Detail: "PrintStream", Kind: CompField, Score: 225},
			{Label: "currentTimeMillis", Detail: "long currentTimeMillis()", Kind: CompMethod, Insert: "currentTimeMillis()", Score: 220},
			{Label: "nanoTime", Detail: "long nanoTime()", Kind: CompMethod, Insert: "nanoTime()", Score: 215},
			{Label: "getenv", Detail: "String getenv(String name)", Kind: CompMethod, Insert: "getenv()", Score: 215},
			{Label: "getProperty", Detail: "String getProperty(String key)", Kind: CompMethod, Insert: "getProperty()", Score: 210},
		}
	case "out", "err":
		return []CompletionItem{
			{Label: "println", Detail: "void println(Object x)", Kind: CompMethod, Insert: "println()", Score: 240},
			{Label: "printf", Detail: "PrintStream printf(String fmt, Object... args)", Kind: CompMethod, Insert: "printf()", Score: 230},
			{Label: "print", Detail: "void print(Object x)", Kind: CompMethod, Insert: "print()", Score: 225},
		}
	case "log", "logger", "Logger", "sys_user_logger":
		return []CompletionItem{
			{Label: "info", Detail: "void info(String format, Object... args)", Kind: CompMethod, Insert: "info()", Score: 240},
			{Label: "error", Detail: "void error(String format, Object... args)", Kind: CompMethod, Insert: "error()", Score: 235},
			{Label: "warn", Detail: "void warn(String format, Object... args)", Kind: CompMethod, Insert: "warn()", Score: 230},
			{Label: "debug", Detail: "void debug(String format, Object... args)", Kind: CompMethod, Insert: "debug()", Score: 225},
		}
	case "String":
		return []CompletionItem{
			{Label: "length", Detail: "int length()", Kind: CompMethod, Insert: "length()", Score: 230},
			{Label: "isEmpty", Detail: "boolean isEmpty()", Kind: CompMethod, Insert: "isEmpty()", Score: 225},
			{Label: "trim", Detail: "String trim()", Kind: CompMethod, Insert: "trim()", Score: 225},
			{Label: "equals", Detail: "boolean equals(Object anObject)", Kind: CompMethod, Insert: "equals()", Score: 225},
			{Label: "contains", Detail: "boolean contains(CharSequence s)", Kind: CompMethod, Insert: "contains()", Score: 220},
			{Label: "startsWith", Detail: "boolean startsWith(String prefix)", Kind: CompMethod, Insert: "startsWith()", Score: 215},
			{Label: "endsWith", Detail: "boolean endsWith(String suffix)", Kind: CompMethod, Insert: "endsWith()", Score: 215},
			{Label: "substring", Detail: "String substring(int beginIndex, int endIndex)", Kind: CompMethod, Insert: "substring()", Score: 215},
			{Label: "split", Detail: "String[] split(String regex)", Kind: CompMethod, Insert: "split()", Score: 215},
			{Label: "replace", Detail: "String replace(CharSequence target, CharSequence replacement)", Kind: CompMethod, Insert: "replace()", Score: 215},
			{Label: "format", Detail: "static String format(String fmt, Object... args)", Kind: CompMethod, Insert: "format()", Score: 220},
			{Label: "valueOf", Detail: "static String valueOf(Object obj)", Kind: CompMethod, Insert: "valueOf()", Score: 215},
		}
	case "List", "ArrayList", "LinkedList", "Set", "HashSet", "Collection":
		return []CompletionItem{
			{Label: "add", Detail: "boolean add(E e)", Kind: CompMethod, Insert: "add()", Score: 235},
			{Label: "get", Detail: "E get(int index)", Kind: CompMethod, Insert: "get()", Score: 230},
			{Label: "size", Detail: "int size()", Kind: CompMethod, Insert: "size()", Score: 230},
			{Label: "isEmpty", Detail: "boolean isEmpty()", Kind: CompMethod, Insert: "isEmpty()", Score: 225},
			{Label: "contains", Detail: "boolean contains(Object o)", Kind: CompMethod, Insert: "contains()", Score: 220},
			{Label: "remove", Detail: "boolean remove(Object o)", Kind: CompMethod, Insert: "remove()", Score: 220},
			{Label: "stream", Detail: "Stream<E> stream()", Kind: CompMethod, Insert: "stream()", Score: 225},
			{Label: "forEach", Detail: "void forEach(Consumer<? super E> action)", Kind: CompMethod, Insert: "forEach()", Score: 220},
			{Label: "clear", Detail: "void clear()", Kind: CompMethod, Insert: "clear()", Score: 210},
		}
	case "Map", "HashMap", "ConcurrentHashMap", "LinkedHashMap":
		return []CompletionItem{
			{Label: "get", Detail: "V get(Object key)", Kind: CompMethod, Insert: "get()", Score: 235},
			{Label: "put", Detail: "V put(K key, V value)", Kind: CompMethod, Insert: "put()", Score: 235},
			{Label: "getOrDefault", Detail: "V getOrDefault(Object key, V defaultValue)", Kind: CompMethod, Insert: "getOrDefault()", Score: 225},
			{Label: "containsKey", Detail: "boolean containsKey(Object key)", Kind: CompMethod, Insert: "containsKey()", Score: 225},
			{Label: "remove", Detail: "V remove(Object key)", Kind: CompMethod, Insert: "remove()", Score: 220},
			{Label: "keySet", Detail: "Set<K> keySet()", Kind: CompMethod, Insert: "keySet()", Score: 220},
			{Label: "entrySet", Detail: "Set<Map.Entry<K, V>> entrySet()", Kind: CompMethod, Insert: "entrySet()", Score: 220},
			{Label: "computeIfAbsent", Detail: "V computeIfAbsent(K key, Function<K, V> fn)", Kind: CompMethod, Insert: "computeIfAbsent()", Score: 215},
		}
	case "Optional":
		return []CompletionItem{
			{Label: "ofNullable", Detail: "static Optional<T> ofNullable(T value)", Kind: CompMethod, Insert: "ofNullable()", Score: 235},
			{Label: "of", Detail: "static Optional<T> of(T value)", Kind: CompMethod, Insert: "of()", Score: 230},
			{Label: "empty", Detail: "static Optional<T> empty()", Kind: CompMethod, Insert: "empty()", Score: 225},
			{Label: "orElse", Detail: "T orElse(T other)", Kind: CompMethod, Insert: "orElse()", Score: 230},
			{Label: "orElseThrow", Detail: "T orElseThrow(Supplier<X> ex)", Kind: CompMethod, Insert: "orElseThrow()", Score: 225},
			{Label: "map", Detail: "Optional<U> map(Function<T, U> mapper)", Kind: CompMethod, Insert: "map()", Score: 225},
			{Label: "isPresent", Detail: "boolean isPresent()", Kind: CompMethod, Insert: "isPresent()", Score: 220},
		}
	case "Objects":
		return []CompletionItem{
			{Label: "nonNull", Detail: "static boolean nonNull(Object obj)", Kind: CompMethod, Insert: "nonNull()", Score: 235},
			{Label: "isNull", Detail: "static boolean isNull(Object obj)", Kind: CompMethod, Insert: "isNull()", Score: 230},
			{Label: "equals", Detail: "static boolean equals(Object a, Object b)", Kind: CompMethod, Insert: "equals()", Score: 225},
			{Label: "requireNonNull", Detail: "static T requireNonNull(T obj, String msg)", Kind: CompMethod, Insert: "requireNonNull()", Score: 225},
		}
	case "Collections":
		return []CompletionItem{
			{Label: "emptyList", Detail: "static List<T> emptyList()", Kind: CompMethod, Insert: "emptyList()", Score: 235},
			{Label: "emptyMap", Detail: "static Map<K, V> emptyMap()", Kind: CompMethod, Insert: "emptyMap()", Score: 230},
			{Label: "singletonList", Detail: "static List<T> singletonList(T o)", Kind: CompMethod, Insert: "singletonList()", Score: 225},
			{Label: "sort", Detail: "static void sort(List<T> list)", Kind: CompMethod, Insert: "sort()", Score: 220},
		}
	case "Arrays":
		return []CompletionItem{
			{Label: "asList", Detail: "static List<T> asList(T... a)", Kind: CompMethod, Insert: "asList()", Score: 235},
			{Label: "stream", Detail: "static Stream<T> stream(T[] array)", Kind: CompMethod, Insert: "stream()", Score: 230},
			{Label: "copyOf", Detail: "static T[] copyOf(T[] original, int newLength)", Kind: CompMethod, Insert: "copyOf()", Score: 220},
		}
	case "StringBuilder", "StringBuffer":
		return []CompletionItem{
			{Label: "append", Detail: "StringBuilder append(Object obj)", Kind: CompMethod, Insert: "append()", Score: 240},
			{Label: "toString", Detail: "String toString()", Kind: CompMethod, Insert: "toString()", Score: 230},
			{Label: "length", Detail: "int length()", Kind: CompMethod, Insert: "length()", Score: 220},
			{Label: "delete", Detail: "StringBuilder delete(int start, int end)", Kind: CompMethod, Insert: "delete()", Score: 215},
		}
	}
	return nil
}

func goBuiltinMembers(pkg string) []CompletionItem {
	switch pkg {
	case "fmt":
		return []CompletionItem{
			{Label: "Println", Detail: "func Println(a ...any) (n int, err error)", Kind: CompFunction, Insert: "Println()", Score: 235},
			{Label: "Printf", Detail: "func Printf(format string, a ...any) (n int, err error)", Kind: CompFunction, Insert: "Printf()", Score: 235},
			{Label: "Sprintf", Detail: "func Sprintf(format string, a ...any) string", Kind: CompFunction, Insert: "Sprintf()", Score: 235},
			{Label: "Errorf", Detail: "func Errorf(format string, a ...any) error", Kind: CompFunction, Insert: "Errorf()", Score: 230},
		}
	case "strings":
		return []CompletionItem{
			{Label: "Contains", Detail: "func Contains(s, substr string) bool", Kind: CompFunction, Insert: "Contains()", Score: 235},
			{Label: "HasPrefix", Detail: "func HasPrefix(s, prefix string) bool", Kind: CompFunction, Insert: "HasPrefix()", Score: 230},
			{Label: "HasSuffix", Detail: "func HasSuffix(s, suffix string) bool", Kind: CompFunction, Insert: "HasSuffix()", Score: 230},
			{Label: "TrimSpace", Detail: "func TrimSpace(s string) string", Kind: CompFunction, Insert: "TrimSpace()", Score: 230},
			{Label: "Split", Detail: "func Split(s, sep string) []string", Kind: CompFunction, Insert: "Split()", Score: 225},
			{Label: "Join", Detail: "func Join(elems []string, sep string) string", Kind: CompFunction, Insert: "Join()", Score: 225},
			{Label: "ReplaceAll", Detail: "func ReplaceAll(s, old, new string) string", Kind: CompFunction, Insert: "ReplaceAll()", Score: 220},
			{Label: "Builder", Detail: "type Builder struct", Kind: CompType, Score: 220},
		}
	case "context":
		return []CompletionItem{
			{Label: "Background", Detail: "func Background() Context", Kind: CompFunction, Insert: "Background()", Score: 235},
			{Label: "WithTimeout", Detail: "func WithTimeout(parent Context, timeout time.Duration) (Context, CancelFunc)", Kind: CompFunction, Insert: "WithTimeout()", Score: 235},
			{Label: "WithCancel", Detail: "func WithCancel(parent Context) (Context, CancelFunc)", Kind: CompFunction, Insert: "WithCancel()", Score: 230},
			{Label: "TODO", Detail: "func TODO() Context", Kind: CompFunction, Insert: "TODO()", Score: 220},
		}
	case "time":
		return []CompletionItem{
			{Label: "Now", Detail: "func Now() Time", Kind: CompFunction, Insert: "Now()", Score: 235},
			{Label: "Since", Detail: "func Since(t Time) Duration", Kind: CompFunction, Insert: "Since()", Score: 230},
			{Label: "Second", Detail: "const Second Duration", Kind: CompConstant, Score: 225},
			{Label: "Millisecond", Detail: "const Millisecond Duration", Kind: CompConstant, Score: 225},
		}
	case "json":
		return []CompletionItem{
			{Label: "Marshal", Detail: "func Marshal(v any) ([]byte, error)", Kind: CompFunction, Insert: "Marshal()", Score: 235},
			{Label: "Unmarshal", Detail: "func Unmarshal(data []byte, v any) error", Kind: CompFunction, Insert: "Unmarshal()", Score: 235},
			{Label: "MarshalIndent", Detail: "func MarshalIndent(v any, prefix, indent string) ([]byte, error)", Kind: CompFunction, Insert: "MarshalIndent()", Score: 225},
		}
	case "errors":
		return []CompletionItem{
			{Label: "New", Detail: "func New(text string) error", Kind: CompFunction, Insert: "New()", Score: 235},
			{Label: "Is", Detail: "func Is(err, target error) bool", Kind: CompFunction, Insert: "Is()", Score: 230},
			{Label: "As", Detail: "func As(err error, target any) bool", Kind: CompFunction, Insert: "As()", Score: 230},
		}
	}
	return nil
}

func pyBuiltinMembers(mod string) []CompletionItem {
	switch mod {
	case "os":
		return []CompletionItem{
			{Label: "getenv", Detail: "getenv(key, default=None)", Kind: CompFunction, Insert: "getenv()", Score: 230},
			{Label: "path", Detail: "os.path module", Kind: CompModule, Score: 230},
			{Label: "listdir", Detail: "listdir(path='.')", Kind: CompFunction, Insert: "listdir()", Score: 220},
			{Label: "makedirs", Detail: "makedirs(name, exist_ok=False)", Kind: CompFunction, Insert: "makedirs()", Score: 220},
		}
	case "json":
		return []CompletionItem{
			{Label: "loads", Detail: "loads(s: str) -> Any", Kind: CompFunction, Insert: "loads()", Score: 235},
			{Label: "dumps", Detail: "dumps(obj, indent=None) -> str", Kind: CompFunction, Insert: "dumps()", Score: 235},
			{Label: "load", Detail: "load(fp) -> Any", Kind: CompFunction, Insert: "load()", Score: 225},
			{Label: "dump", Detail: "dump(obj, fp)", Kind: CompFunction, Insert: "dump()", Score: 225},
		}
	}
	return nil
}
