package nav

import (
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// SignatureHint represents live parameter-info / syntax hint when the caret is inside `fn(arg1, |)`.
type SignatureHint struct {
	Callee      string
	Signature   string
	Params      []string
	ActiveParam int
	Source      string
}

// ComputeSignatureHint inspects the text before `byteOff` to detect an enclosing function/method call
// `callee(a, b, |)` and resolves its full signature and parameter list (workspace + dirty buffers + SDK/stdlib).
func ComputeSignatureHint(relFile, content string, byteOff int, dirtyFiles, memFiles map[string]string, rootDir string) (SignatureHint, bool) {
	if relFile == "" || content == "" || byteOff <= 0 {
		return SignatureHint{}, false
	}
	if byteOff > len(content) {
		byteOff = len(content)
	}
	// Limit backward scan to 600 bytes so typing stays <0.2ms on massive files
	scanStart := byteOff - 600
	if scanStart < 0 {
		scanStart = 0
	}
	parenDepth := 0
	bracketDepth := 0
	braceDepth := 0
	commas := 0
	openParen := -1
	inStr := byte(0)

	for i := byteOff - 1; i >= scanStart; i-- {
		ch := content[i]
		if inStr != 0 {
			if ch == inStr && (i == 0 || content[i-1] != '\\') {
				inStr = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			continue
		}
		switch ch {
		case ')':
			parenDepth++
		case '(':
			if parenDepth > 0 {
				parenDepth--
			} else {
				openParen = i
			}
		case ']':
			bracketDepth++
		case '[':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case '}':
			braceDepth++
		case '{':
			if braceDepth > 0 {
				braceDepth--
			} else {
				// Crossed out of a block statement -> not inside a call
				return SignatureHint{}, false
			}
		case ';':
			if parenDepth == 0 && bracketDepth == 0 {
				return SignatureHint{}, false
			}
		case ',':
			if parenDepth == 0 && bracketDepth == 0 && braceDepth == 0 {
				commas++
			}
		}
		if openParen >= 0 {
			break
		}
	}
	if openParen <= 0 {
		return SignatureHint{}, false
	}

	// Extract callee identifier directly before `(` (skipping optional spaces or generic `<...>`)
	end := openParen
	for end > 0 && (content[end-1] == ' ' || content[end-1] == '\t') {
		end--
	}
	start := end
	for start > 0 && isASCIIWordByte(content[start-1]) {
		start--
	}
	callee := content[start:end]
	if callee == "" || isStopKeyword(callee) || wincNotReturnTypes[callee] {
		return SignatureHint{}, false
	}

	// Compute 1-based line and 0-based rune column of `callee` so Winc resolver can infer its receiver!
	line1 := strings.Count(content[:start], "\n") + 1
	lineStart := strings.LastIndexByte(content[:start], '\n') + 1
	runeCol0 := utf8.RuneCountInString(content[lineStart:start])

	// Check if preceded by `.` / `::` / `->`
	qualifier := ""
	if start > lineStart && content[start-1] == '.' {
		qEnd := start - 1
		qStart := qEnd
		for qStart > lineStart && isASCIIWordByte(content[qStart-1]) {
			qStart--
		}
		qualifier = content[qStart:qEnd]
	}

	// Don't show signature hint if we are actually editing a function/method DECLARATION line itself!
	lineEnd := strings.IndexByte(content[lineStart:], '\n')
	if lineEnd < 0 {
		lineEnd = len(content)
	} else {
		lineEnd += lineStart
	}
	curLine := strings.TrimSpace(content[lineStart:lineEnd])
	if strings.HasPrefix(curLine, "func ") || strings.HasPrefix(curLine, "def ") ||
		strings.HasPrefix(curLine, "function ") || strings.HasPrefix(curLine, "public ") ||
		strings.HasPrefix(curLine, "private ") || strings.HasPrefix(curLine, "protected ") {
		if start-lineStart < strings.IndexByte(content[lineStart:lineEnd], '(')+1 {
			// Verify whether the cursor is in the declaration header's own parameter list
			if f := NewWincFinder(callee, false); f != nil {
				if defs := f.FindInText(relFile, content[lineStart:lineEnd]); len(defs) > 0 && defs[0].ByteCol == start-lineStart {
					return SignatureHint{}, false
				}
			}
		}
	}

	// 1. Resolve via Winc definition engine (project + dirty buffers + Go SDK + JDK src.zip!)
	res := ResolveDefinitionWinc(relFile, content, line1, runeCol0, dirtyFiles, memFiles, rootDir)
	for _, d := range res.Targets {
		sig := cleanCallableSignature(d.Signature, callee)
		if sig != "" {
			params := extractParamsFromSig(sig)
			src := filepath.Base(d.File)
			if d.SourceBadge != "" {
				src = d.SourceBadge + " · " + src
			}
			return SignatureHint{
				Callee:      callee,
				Signature:   sig,
				Params:      params,
				ActiveParam: commas,
				Source:      src,
			}, true
		}
	}

	// 2. Fallback to built-in stdlib signatures (Java/Go/JS/Python common APIs)
	ext := strings.ToLower(filepath.Ext(relFile))
	if sig, src, ok := builtinCallSignature(ext, qualifier, callee); ok {
		return SignatureHint{
			Callee:      callee,
			Signature:   sig,
			Params:      extractParamsFromSig(sig),
			ActiveParam: commas,
			Source:      src,
		}, true
	}

	return SignatureHint{}, false
}

func cleanCallableSignature(raw, callee string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, '{'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	s = strings.TrimSuffix(s, ";")
	if !strings.Contains(s, "(") {
		return ""
	}
	if len([]rune(s)) > 120 {
		s = string([]rune(s)[:120]) + "…"
	}
	return s
}

func extractParamsFromSig(sig string) []string {
	// Skip Go receiver `(r *T)` if signature starts with `func (`
	searchFrom := 0
	if strings.HasPrefix(sig, "func (") || strings.HasPrefix(sig, "func(") {
		if closeRecv := strings.IndexByte(sig, ')'); closeRecv > 0 {
			searchFrom = closeRecv + 1
		}
	}
	open := strings.IndexByte(sig[searchFrom:], '(')
	if open < 0 {
		return nil
	}
	open += searchFrom
	depth := 0
	closeIdx := -1
	for i := open; i < len(sig); i++ {
		if sig[i] == '(' {
			depth++
		} else if sig[i] == ')' {
			depth--
			if depth == 0 {
				closeIdx = i
				break
			}
		}
	}
	if closeIdx <= open+1 {
		return nil
	}
	inner := strings.TrimSpace(sig[open+1 : closeIdx])
	if inner == "" {
		return nil
	}
	var params []string
	var cur strings.Builder
	ang, par, brk := 0, 0, 0
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		switch ch {
		case '<':
			ang++
		case '>':
			if ang > 0 {
				ang--
			}
		case '(':
			par++
		case ')':
			if par > 0 {
				par--
			}
		case '[':
			brk++
		case ']':
			if brk > 0 {
				brk--
			}
		case ',':
			if ang == 0 && par == 0 && brk == 0 {
				if p := strings.TrimSpace(cur.String()); p != "" {
					params = append(params, p)
				}
				cur.Reset()
				continue
			}
		}
		cur.WriteByte(ch)
	}
	if p := strings.TrimSpace(cur.String()); p != "" {
		params = append(params, p)
	}
	return params
}

func builtinCallSignature(ext, qualifier, callee string) (sig, src string, ok bool) {
	switch ext {
	case ".go":
		for _, it := range goBuiltinMembers(qualifier) {
			if it.Label == callee {
				return it.Detail, "Go stdlib", true
			}
		}
		switch callee {
		case "append":
			return "func append(slice []T, elems ...T) []T", "Go builtin", true
		case "make":
			return "func make(t Type, size ...int) Type", "Go builtin", true
		case "len":
			return "func len(v Type) int", "Go builtin", true
		case "copy":
			return "func copy(dst, src []T) int", "Go builtin", true
		case "delete":
			return "func delete(m map[K]V, key K)", "Go builtin", true
		}
	case ".java", ".kt", ".kts":
		for _, it := range javaBuiltinMembers(qualifier) {
			if it.Label == callee {
				return it.Detail, "Java JDK", true
			}
		}
	case ".ts", ".tsx", ".js", ".jsx", ".vue":
		for _, it := range jsBuiltinMembers(qualifier) {
			if it.Label == callee {
				return it.Detail, "JS/TS stdlib", true
			}
		}
	case ".py":
		for _, it := range pyBuiltinMembers(qualifier) {
			if it.Label == callee {
				return it.Detail, "Python stdlib", true
			}
		}
	}
	return "", "", false
}
