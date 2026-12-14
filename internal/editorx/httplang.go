package editorx

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui/editor"
)

// HTTPLanguage implements the custom JetBrains .http syntax highlighter (§4.9).
var HTTPLanguage = &editor.Language{
	Name:        "HTTP",
	Extensions:  []string{".http", ".rest"},
	LineComment: "#",
	Tokenizer: editor.TokenizerFunc(func(line string, state uint64, tokens []editor.Token) ([]editor.Token, uint64) {
		trimmed := strings.TrimSpace(line)
		n := len(line)
		if n == 0 {
			return tokens, state
		}
		if strings.HasPrefix(trimmed, "###") {
			return append(tokens, editor.Token{End: n, Kind: editor.TokenHeading}), 0
		}
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			return append(tokens, editor.Token{End: n, Kind: editor.TokenComment}), state
		}
		if strings.HasPrefix(trimmed, "> {%") {
			return append(tokens, editor.Token{End: n, Kind: editor.TokenMeta}), 1
		}
		if state == 1 {
			next := uint64(1)
			if strings.Contains(trimmed, "%}") {
				next = 0
			}
			return append(tokens, editor.Token{End: n, Kind: editor.TokenCode}), next
		}
		if strings.HasPrefix(trimmed, "@") && strings.Contains(trimmed, "=") {
			eq := strings.IndexByte(line, '=')
			tokens = append(tokens, editor.Token{End: eq, Kind: editor.TokenProperty})
			tokens = append(tokens, editor.Token{End: eq + 1, Kind: editor.TokenOperator})
			return tokenizeVars(line, eq+1, editor.TokenString, tokens), 0
		}
		for _, m := range []string{"GET ", "POST ", "PUT ", "PATCH ", "DELETE ", "HEAD ", "OPTIONS "} {
			if strings.HasPrefix(trimmed, m) {
				idx := strings.Index(line, m)
				if idx > 0 {
					tokens = append(tokens, editor.Token{End: idx, Kind: editor.TokenText})
				}
				tokens = append(tokens, editor.Token{End: idx + len(m) - 1, Kind: editor.TokenKeyword})
				return tokenizeVars(line, idx+len(m)-1, editor.TokenLink, tokens), 0
			}
		}
		// Header line: Key: Value
		if colon := strings.IndexByte(line, ':'); colon > 0 && !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "\"") {
			key := line[:colon]
			if !strings.ContainsAny(key, " \t{}\"") {
				tokens = append(tokens, editor.Token{End: colon, Kind: editor.TokenProperty})
				tokens = append(tokens, editor.Token{End: colon + 1, Kind: editor.TokenOperator})
				return tokenizeVars(line, colon+1, editor.TokenString, tokens), 0
			}
		}
		// JSON body or plain text with {{var}} interpolation
		return tokenizeVars(line, 0, editor.TokenText, tokens), 0
	}),
}

func tokenizeVars(line string, start int, base editor.TokenKind, tokens []editor.Token) []editor.Token {
	i := start
	n := len(line)
	for i < n {
		open := strings.Index(line[i:], "{{")
		if open < 0 {
			tokens = append(tokens, editor.Token{End: n, Kind: base})
			break
		}
		if open > 0 {
			tokens = append(tokens, editor.Token{End: i + open, Kind: base})
		}
		closeIdx := strings.Index(line[i+open+2:], "}}")
		if closeIdx < 0 {
			tokens = append(tokens, editor.Token{End: n, Kind: editor.TokenInvalid})
			break
		}
		end := i + open + 2 + closeIdx + 2
		tokens = append(tokens, editor.Token{End: end, Kind: editor.TokenAttribute})
		i = end
	}
	return tokens
}

// LanguageForFile returns the mygo editor.Language, adding custom .http support.
func LanguageForFile(filename string) *editor.Language {
	lower := strings.ToLower(filename)
	if strings.HasSuffix(lower, ".http") || strings.HasSuffix(lower, ".rest") {
		return HTTPLanguage
	}
	return editor.LanguageFor(filename)
}

// ChangeOrigin distinguishes Agent edits from User edits in the gutter (F-ED-04).
type ChangeOrigin uint8

const (
	OriginNone ChangeOrigin = iota
	OriginUser
	OriginAgent
)

// ChangeTracker tracks per-file, per-line change origin.
type ChangeTracker struct {
	mu    sync.RWMutex
	lines map[string]map[int]ChangeOrigin
}

func NewChangeTracker() *ChangeTracker {
	return &ChangeTracker{lines: make(map[string]map[int]ChangeOrigin)}
}

func (ct *ChangeTracker) Mark(file string, line int, origin ChangeOrigin) {
	ct.mu.Lock()
	defer ct.mu.Unlock()
	if ct.lines[file] == nil {
		ct.lines[file] = make(map[int]ChangeOrigin)
	}
	ct.lines[file][line] = origin
}

func (ct *ChangeTracker) Origin(file string, line int) ChangeOrigin {
	ct.mu.RLock()
	defer ct.mu.RUnlock()
	return ct.lines[file][line]
}
