package nav

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"path/filepath"
	"strings"
)

// SyntaxDiag is one live syntax diagnostic (error or warning) with exact byte range [Start, End].
type SyntaxDiag struct {
	Start    int
	End      int
	Severity string // "error" | "warning"
	Message  string
	Source   string
}

// CheckSyntax runs fast (<1ms) in-process syntax checking for Go (via go/parser), JSON (via encoding/json),
// and bracket/quote/statement validation for Java/Kotlin/TypeScript/JavaScript/Python/Rust.
func CheckSyntax(relFile, content string) []SyntaxDiag {
	if relFile == "" || strings.TrimSpace(content) == "" || len(content) > 512*1024 {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(relFile))
	switch ext {
	case ".go":
		return checkGoSyntax(relFile, content)
	case ".json":
		return checkJSONSyntax(content)
	case ".java", ".kt", ".kts", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".rs", ".c", ".cc", ".cpp", ".h", ".cs", ".css":
		return checkCStyleBracketsAndQuotes(content, ext)
	case ".py":
		return checkPythonSyntax(content)
	}
	return nil
}

func checkGoSyntax(relFile, content string) []SyntaxDiag {
	fset := token.NewFileSet()
	_, err := parser.ParseFile(fset, relFile, content, parser.AllErrors)
	if err == nil {
		return nil
	}
	var out []SyntaxDiag
	if el, ok := err.(scanner.ErrorList); ok {
		for _, e := range el {
			if len(out) >= 20 {
				break
			}
			off := e.Pos.Offset
			if off < 0 {
				off = 0
			}
			if off > len(content) {
				off = len(content)
			}
			start, end := expandDiagRange(content, off)
			out = append(out, SyntaxDiag{
				Start:    start,
				End:      end,
				Severity: "error",
				Message:  e.Msg,
				Source:   "go/parser",
			})
		}
		return out
	}
	return []SyntaxDiag{{
		Start:    0,
		End:      min(len(content), 16),
		Severity: "error",
		Message:  err.Error(),
		Source:   "go/parser",
	}}
}

func checkJSONSyntax(content string) []SyntaxDiag {
	var v any
	err := json.Unmarshal([]byte(content), &v)
	if err == nil {
		return nil
	}
	off := 0
	if se, ok := err.(*json.SyntaxError); ok && se.Offset > 0 {
		off = int(se.Offset) - 1
	}
	start, end := expandDiagRange(content, off)
	return []SyntaxDiag{{
		Start:    start,
		End:      end,
		Severity: "error",
		Message:  err.Error(),
		Source:   "json",
	}}
}

func checkCStyleBracketsAndQuotes(content, ext string) []SyntaxDiag {
	type openTok struct {
		ch  byte
		off int
	}
	var stack []openTok
	var diags []SyntaxDiag
	srcLabel := strings.TrimPrefix(ext, ".") + "-syntax"

	n := len(content)
	inLineCmt := false
	inBlockCmt := false
	inStr := byte(0)
	strStart := 0

	for i := 0; i < n; i++ {
		ch := content[i]
		if inLineCmt {
			if ch == '\n' {
				inLineCmt = false
			}
			continue
		}
		if inBlockCmt {
			if ch == '*' && i+1 < n && content[i+1] == '/' {
				inBlockCmt = false
				i++
			}
			continue
		}
		if inStr != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if ch == '\n' && inStr != '`' {
				diags = append(diags, SyntaxDiag{
					Start:    strStart,
					End:      i,
					Severity: "error",
					Message:  fmt.Sprintf("未闭合的字符串字面量 (%c)", inStr),
					Source:   srcLabel,
				})
				inStr = 0
				continue
			}
			if ch == inStr {
				inStr = 0
			}
			continue
		}

		// Comments
		if ch == '/' && i+1 < n {
			if content[i+1] == '/' {
				inLineCmt = true
				i++
				continue
			}
			if content[i+1] == '*' {
				inBlockCmt = true
				i++
				continue
			}
		}

		// Quotes (skip single quotes in Rust lifetimes `'a`)
		if ch == '"' || (ch == '\'' && ext != ".rs") || (ch == '`' && (ext == ".ts" || ext == ".tsx" || ext == ".js" || ext == ".jsx")) {
			inStr = ch
			strStart = i
			continue
		}

		switch ch {
		case '(', '[', '{':
			stack = append(stack, openTok{ch: ch, off: i})
		case ')', ']', '}':
			want := matchingOpen(ch)
			if len(stack) == 0 {
				diags = append(diags, SyntaxDiag{
					Start:    i,
					End:      min(n, i+1),
					Severity: "error",
					Message:  fmt.Sprintf("多余的闭合符号 '%c'", ch),
					Source:   srcLabel,
				})
			} else if stack[len(stack)-1].ch != want {
				top := stack[len(stack)-1]
				diags = append(diags, SyntaxDiag{
					Start:    i,
					End:      min(n, i+1),
					Severity: "error",
					Message:  fmt.Sprintf("括号不匹配：期望 '%c' 来闭合 '%c'，实际为 '%c'", matchingClose(top.ch), top.ch, ch),
					Source:   srcLabel,
				})
				stack = stack[:len(stack)-1]
			} else {
				stack = stack[:len(stack)-1]
			}
		}
		if len(diags) >= 15 {
			break
		}
	}

	if inBlockCmt && len(diags) < 15 {
		diags = append(diags, SyntaxDiag{
			Start:    max(0, n-2),
			End:      n,
			Severity: "error",
			Message:  "未闭合的块注释 /* ... */",
			Source:   srcLabel,
		})
	}
	if inStr != 0 && len(diags) < 15 {
		diags = append(diags, SyntaxDiag{
			Start:    strStart,
			End:      n,
			Severity: "error",
			Message:  fmt.Sprintf("未闭合的字符串字面量 (%c)", inStr),
			Source:   srcLabel,
		})
	}
	for _, unclosed := range stack {
		if len(diags) >= 15 {
			break
		}
		diags = append(diags, SyntaxDiag{
			Start:    unclosed.off,
			End:      min(n, unclosed.off+1),
			Severity: "error",
			Message:  fmt.Sprintf("未闭合的 '%c'，缺少 '%c'", unclosed.ch, matchingClose(unclosed.ch)),
			Source:   srcLabel,
		})
	}
	return diags
}

func checkPythonSyntax(content string) []SyntaxDiag {
	type openTok struct {
		ch  byte
		off int
	}
	var stack []openTok
	var diags []SyntaxDiag
	n := len(content)
	inLineCmt := false
	inQuote := byte(0)
	triple := false

	for i := 0; i < n; i++ {
		ch := content[i]
		if inLineCmt {
			if ch == '\n' {
				inLineCmt = false
			}
			continue
		}
		if inQuote != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if triple {
				if ch == inQuote && i+2 < n && content[i+1] == inQuote && content[i+2] == inQuote {
					inQuote = 0
					triple = false
					i += 2
				}
			} else if ch == inQuote || ch == '\n' {
				if ch == '\n' {
					diags = append(diags, SyntaxDiag{Start: max(0, i-1), End: i, Severity: "error", Message: "未闭合的字符串", Source: "python-syntax"})
				}
				inQuote = 0
			}
			continue
		}
		if ch == '#' {
			inLineCmt = true
			continue
		}
		if ch == '"' || ch == '\'' {
			if i+2 < n && content[i+1] == ch && content[i+2] == ch {
				inQuote = ch
				triple = true
				i += 2
			} else {
				inQuote = ch
				triple = false
			}
			continue
		}
		switch ch {
		case '(', '[', '{':
			stack = append(stack, openTok{ch: ch, off: i})
		case ')', ']', '}':
			if len(stack) == 0 || stack[len(stack)-1].ch != matchingOpen(ch) {
				diags = append(diags, SyntaxDiag{Start: i, End: min(n, i+1), Severity: "error", Message: fmt.Sprintf("括号不匹配 '%c'", ch), Source: "python-syntax"})
			} else {
				stack = stack[:len(stack)-1]
			}
		}
	}
	for _, un := range stack {
		diags = append(diags, SyntaxDiag{Start: un.off, End: min(n, un.off+1), Severity: "error", Message: fmt.Sprintf("未闭合的 '%c'", un.ch), Source: "python-syntax"})
	}
	return diags
}

func matchingOpen(c byte) byte {
	switch c {
	case ')':
		return '('
	case ']':
		return '['
	case '}':
		return '{'
	}
	return 0
}

func matchingClose(c byte) byte {
	switch c {
	case '(':
		return ')'
	case '[':
		return ']'
	case '{':
		return '}'
	}
	return 0
}

func expandDiagRange(content string, off int) (int, int) {
	n := len(content)
	if n == 0 {
		return 0, 0
	}
	if off < 0 {
		off = 0
	}
	if off >= n {
		off = n - 1
	}
	start := off
	end := off + 1
	if isASCIIWordByte(content[off]) {
		for start > 0 && isASCIIWordByte(content[start-1]) {
			start--
		}
		for end < n && isASCIIWordByte(content[end]) {
			end++
		}
	}
	return start, end
}
