package state

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// MDHeading represents a single heading entry in a Markdown document's Outline (TOC).
type MDHeading struct {
	Level   int    // 1..6
	Title   string // cleaned display title
	Line    int    // 1-based line number in source buffer
	Ordinal int    // 0-based heading index in document order (matches parser.Heading order)
}

// IsMarkdownFile reports whether path has a Markdown file extension.
func IsMarkdownFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	switch ext {
	case ".md", ".markdown", ".mdx", ".mdown", ".mkd":
		return true
	}
	return false
}

// EffectiveMDViewMode returns the normalized Markdown editor view mode ("preview" | "source" | "split").
// Defaults to "preview".
func (s *AppState) EffectiveMDViewMode() string {
	switch s.MDViewMode {
	case "source", "split", "preview":
		return s.MDViewMode
	default:
		return "preview"
	}
}

// MarkdownOutline returns the cached Outline headings for (projID, filePath, buf),
// reparsing only when the active file or buffer version changes.
func (s *AppState) MarkdownOutline(projID, filePath string, buf *editor.Buffer) []MDHeading {
	if buf == nil {
		return nil
	}
	key := fmt.Sprintf("%s:%s:%d", projID, filePath, buf.Version())
	if s.MDOutlineCacheKey == key {
		return s.MDOutlineCache
	}
	headings := ParseMarkdownOutline(buf.String())
	s.MDOutlineCacheKey = key
	s.MDOutlineCache = headings
	if s.MDActiveHeading >= len(headings) {
		s.MDActiveHeading = -1
	}
	return headings
}

// ParseMarkdownOutline extracts ATX (# .. ######) and Setext (=== / ---) headings from Markdown source,
// skipping fenced code blocks (``` or ~~~) so shell/python comments never pollute the outline.
func ParseMarkdownOutline(src string) []MDHeading {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out []MDHeading
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0

	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		trimmed := strings.TrimLeft(raw, " \t")

		// Track fenced code blocks (``` or ~~~)
		if ch, n := leadingFence(trimmed); n >= 3 {
			if !inFence {
				inFence = true
				fenceChar = ch
				fenceLen = n
				continue
			}
			if ch == fenceChar && n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				continue
			}
		}
		if inFence {
			continue
		}

		// ATX heading: 1..6 '#' followed by space/tab or end of line
		if len(trimmed) > 0 && trimmed[0] == '#' {
			lvl := 0
			for lvl < len(trimmed) && lvl < 6 && trimmed[lvl] == '#' {
				lvl++
			}
			if lvl >= 1 && (lvl == len(trimmed) || trimmed[lvl] == ' ' || trimmed[lvl] == '\t') {
				title := cleanHeadingTitle(trimmed[lvl:])
				if title != "" {
					out = append(out, MDHeading{
						Level:   lvl,
						Title:   title,
						Line:    i + 1,
						Ordinal: len(out),
					})
				}
				continue
			}
		}

		// Setext heading: non-empty paragraph line followed by === or ---
		if trimmed != "" && i+1 < len(lines) && !strings.HasPrefix(trimmed, ">") && !strings.HasPrefix(trimmed, "- ") && !strings.HasPrefix(trimmed, "* ") {
			next := strings.TrimSpace(lines[i+1])
			if isSetextUnderline(next, '=') {
				title := cleanHeadingTitle(trimmed)
				if title != "" {
					out = append(out, MDHeading{
						Level:   1,
						Title:   title,
						Line:    i + 1,
						Ordinal: len(out),
					})
				}
				i++
				continue
			}
			if isSetextUnderline(next, '-') {
				title := cleanHeadingTitle(trimmed)
				if title != "" {
					out = append(out, MDHeading{
						Level:   2,
						Title:   title,
						Line:    i + 1,
						Ordinal: len(out),
					})
				}
				i++
				continue
			}
		}
	}
	return out
}

func leadingFence(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0
	}
	return ch, n
}

func isSetextUnderline(s string, ch byte) bool {
	if len(s) < 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != ch {
			return false
		}
	}
	return true
}

func cleanHeadingTitle(s string) string {
	s = strings.TrimSpace(s)
	// Strip optional closing ATX hashes ("## Title ##")
	if strings.HasSuffix(s, "#") {
		trimRight := strings.TrimRight(s, "#")
		if trimRight == "" || strings.HasSuffix(trimRight, " ") || strings.HasSuffix(trimRight, "\t") {
			s = strings.TrimSpace(trimRight)
		}
	}
	// Strip simple markdown emphasis/code wrappers so outline text reads cleanly
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	// Replace inline markdown links [label](url) -> label
	for {
		lb := strings.IndexByte(s, '[')
		if lb < 0 {
			break
		}
		rb := strings.Index(s[lb:], "](")
		if rb < 0 {
			break
		}
		rb += lb
		rp := strings.IndexByte(s[rb+2:], ')')
		if rp < 0 {
			break
		}
		rp += rb + 2
		s = s[:lb] + s[lb+1:rb] + s[rp+1:]
	}
	return strings.TrimSpace(s)
}
