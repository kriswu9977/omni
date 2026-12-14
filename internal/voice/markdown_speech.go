package voice

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	reThinkTag      = regexp.MustCompile(`(?is)<think>.*?</think>`)
	reHTMLTag       = regexp.MustCompile(`<[^>]+>`)
	reMDImage       = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	reMDLink        = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	reBareURL       = regexp.MustCompile(`https?://\S+`)
	reInlineCode    = regexp.MustCompile("`([^`]+)`")
	reHeadingPrefix = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	reQuotePrefix   = regexp.MustCompile(`(?m)^>\s?`)
	reListPrefix    = regexp.MustCompile(`(?m)^\s*([-*+]|\d+\.)\s+`)
	reTableSep      = regexp.MustCompile(`^\s*\|?(\s*:?-+:?\s*\|)+\s*:?-+:?\s*\|?\s*$`)
	reDecor         = regexp.MustCompile(`[*_~]+`)
	reMultiSpace    = regexp.MustCompile(`[ \t]{2,}`)
)

// StripMarkdownForSpeech converts Markdown Agent replies into clean, natural spoken prose.
// Fenced code blocks, URLs, tables, and formatting symbols are stripped so TTS sounds clear.
func StripMarkdownForSpeech(md string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 900
	}
	s := reThinkTag.ReplaceAllString(md, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")

	// Filter out fenced code blocks and markdown table lines
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	sawCode := false

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			ch := trimmed[0]
			n := 0
			for n < len(trimmed) && trimmed[n] == ch {
				n++
			}
			if !inFence && n >= 3 {
				inFence = true
				fenceChar = ch
				fenceLen = n
				sawCode = true
				continue
			}
			if inFence && ch == fenceChar && n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				inFence = false
				continue
			}
		}
		if inFence {
			continue
		}
		if reTableSep.MatchString(trimmed) {
			continue
		}
		// Skip pure horizontal rules
		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			continue
		}
		// Flatten pipe-delimited table rows into comma-separated phrases
		if strings.HasPrefix(trimmed, "|") && strings.HasSuffix(trimmed, "|") && strings.Count(trimmed, "|") >= 2 {
			cells := strings.Split(strings.Trim(trimmed, "|"), "|")
			parts := make([]string, 0, len(cells))
			for _, cell := range cells {
				if ct := strings.TrimSpace(cell); ct != "" {
					parts = append(parts, ct)
				}
			}
			if len(parts) > 0 {
				out = append(out, strings.Join(parts, "，"))
			}
			continue
		}
		out = append(out, raw)
	}

	text := strings.Join(out, "\n")
	text = reMDImage.ReplaceAllString(text, "")
	text = reMDLink.ReplaceAllString(text, "$1")
	text = reBareURL.ReplaceAllString(text, "")
	text = reInlineCode.ReplaceAllString(text, "$1")
	text = reHeadingPrefix.ReplaceAllString(text, "")
	text = reQuotePrefix.ReplaceAllString(text, "")
	text = reListPrefix.ReplaceAllString(text, "")
	text = reHTMLTag.ReplaceAllString(text, "")
	text = reDecor.ReplaceAllString(text, "")

	// Collapse lines into natural pauses
	cleanLines := make([]string, 0, len(out))
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(reMultiSpace.ReplaceAllString(ln, " "))
		if ln != "" {
			cleanLines = append(cleanLines, ln)
		}
	}
	res := strings.TrimSpace(strings.Join(cleanLines, "。"))
	// Avoid double punctuation like "。。" or "？。"
	for _, pair := range [][2]string{
		{"。。", "。"}, {"！。", "！"}, {"？。", "？"}, {".。", "."}, {"!。", "!"}, {"?。", "?"},
		{"：。", "："}, {":。", ":"}, {"；。", "；"}, {"，。", "，"},
	} {
		for strings.Contains(res, pair[0]) {
			res = strings.ReplaceAll(res, pair[0], pair[1])
		}
	}

	if res == "" {
		if sawCode {
			return "代码已生成，请在界面中查看。"
		}
		return ""
	}

	// Cap at maxRunes cleanly on a sentence boundary when possible
	if utf8.RuneCountInString(res) > maxRunes {
		runes := []rune(res)
		cut := maxRunes
		for i := maxRunes; i >= maxRunes-120 && i > 0; i-- {
			switch runes[i-1] {
			case '。', '！', '？', '.', '!', '?':
				cut = i
				goto doneCut
			}
		}
	doneCut:
		res = strings.TrimSpace(string(runes[:cut]))
	}
	return res
}
