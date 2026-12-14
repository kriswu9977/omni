package httpc

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Source identifies which of the 5 priority tiers resolved a variable (F-HT-04).
type Source uint8

const (
	SourceDynamic Source = iota + 1
	SourceRuntime
	SourceFile
	SourceEnv
	SourceShared
)

func (s Source) Label() string {
	switch s {
	case SourceDynamic:
		return "动态变量"
	case SourceRuntime:
		return "运行时变量"
	case SourceFile:
		return "文件变量"
	case SourceEnv:
		return "环境变量"
	case SourceShared:
		return "公共变量"
	default:
		return "未定义"
	}
}

// VarValue represents an environment or shared variable (secrets stay masked in UI/logs).
type VarValue struct {
	Value       string `json:"value"`
	Secret      bool   `json:"secret,omitempty"`
	KeychainRef string `json:"keychainRef,omitempty"`
	Note        string `json:"note,omitempty"`
}

// Environment models one HTTP client environment (F-HT-02/03/09/10).
type Environment struct {
	Name       string              `json:"name"`
	Color      string              `json:"color"`
	Prefix     string              `json:"prefix"`
	Production bool                `json:"production,omitempty"`
	Vars       map[string]VarValue `json:"vars"`
}

// ParsedRequest is one HTTP request block parsed from a JetBrains .http file (F-HT-01).
type ParsedRequest struct {
	Index    int
	Name     string
	Line     int // 1-based line number of the request line
	Method   string
	RawURL   string
	Headers  [][2]string
	Body     string
	Script   string
	SetsVars []string // variable names set via client.global.set("k", ...)
}

// ParsedFile is a parsed .http file including @name = value file variables.
type ParsedFile struct {
	Path     string
	FileVars map[string]string
	Requests []ParsedRequest
}

var (
	varRefRe      = regexp.MustCompile(`\{\{([^}]+)\}\}`)
	globalSetRe   = regexp.MustCompile(`client\.global\.set\(\s*["']([^"']+)["']\s*,\s*([^)]+)\)`)
	requestLineRe = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(\S+)`)
)

// Parse parses JetBrains HTTP Client format (.http).
func Parse(path, content string) ParsedFile {
	pf := ParsedFile{Path: path, FileVars: make(map[string]string)}
	lines := strings.Split(content, "\n")

	var cur *ParsedRequest
	inBody := false
	inScript := false
	var bodyLines, scriptLines []string
	pendingName := ""

	flush := func() {
		if cur == nil {
			return
		}
		cur.Body = strings.TrimSpace(strings.Join(bodyLines, "\n"))
		cur.Script = strings.TrimSpace(strings.Join(scriptLines, "\n"))
		for _, m := range globalSetRe.FindAllStringSubmatch(cur.Script, -1) {
			cur.SetsVars = append(cur.SetsVars, m[1])
		}
		if cur.Name == "" {
			cur.Name = cur.Method + " " + cur.RawURL
		}
		pf.Requests = append(pf.Requests, *cur)
		cur = nil
		inBody = false
		inScript = false
		bodyLines = nil
		scriptLines = nil
		pendingName = ""
	}

	for i, raw := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "###") {
			flush()
			pendingName = strings.TrimSpace(strings.TrimPrefix(trimmed, "###"))
			continue
		}
		if inScript {
			if strings.Contains(trimmed, "%}") {
				before, _, _ := strings.Cut(raw, "%}")
				scriptLines = append(scriptLines, before)
				inScript = false
			} else {
				scriptLines = append(scriptLines, raw)
			}
			continue
		}
		if strings.HasPrefix(trimmed, "> {%") {
			after := strings.TrimPrefix(trimmed, "> {%")
			if before, _, ok := strings.Cut(after, "%}"); ok {
				scriptLines = append(scriptLines, before)
			} else {
				scriptLines = append(scriptLines, after)
				inScript = true
			}
			continue
		}
		if cur == nil {
			if strings.HasPrefix(trimmed, "@") {
				if k, v, ok := strings.Cut(strings.TrimPrefix(trimmed, "@"), "="); ok {
					pf.FileVars[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
				continue
			}
			if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") || trimmed == "" {
				continue
			}
			if m := requestLineRe.FindStringSubmatch(trimmed); m != nil {
				cur = &ParsedRequest{
					Index:  len(pf.Requests),
					Name:   pendingName,
					Line:   lineNo,
					Method: m[1],
					RawURL: m[2],
				}
			}
			continue
		}
		if !inBody {
			if trimmed == "" {
				inBody = true
				continue
			}
			if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
				continue
			}
			if k, v, ok := strings.Cut(raw, ":"); ok {
				cur.Headers = append(cur.Headers, [2]string{strings.TrimSpace(k), strings.TrimSpace(v)})
			}
		} else {
			bodyLines = append(bodyLines, raw)
		}
	}
	flush()
	return pf
}

// LookupResult holds a resolved variable along with its source and secrecy.
type LookupResult struct {
	Value    string
	Source   Source
	Secret   bool
	Producer string // request name that set a runtime variable
	Found    bool
}

// Resolver implements 5-level variable precedence (Dynamic > Runtime > File > Env > Shared).
type Resolver struct {
	Runtime          map[string]string
	RuntimeProducers map[string]string
	File             map[string]string
	Env              Environment
	Shared           map[string]VarValue
}

func (r *Resolver) Lookup(name string) LookupResult {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "$") {
		if v, ok := dynamicVar(name); ok {
			return LookupResult{Value: v, Source: SourceDynamic, Found: true}
		}
	}
	if v, ok := r.Runtime[name]; ok {
		return LookupResult{Value: v, Source: SourceRuntime, Producer: r.RuntimeProducers[name], Found: true}
	}
	if v, ok := r.File[name]; ok {
		return LookupResult{Value: v, Source: SourceFile, Found: true}
	}
	if v, ok := r.Env.Vars[name]; ok {
		return LookupResult{Value: v.Value, Source: SourceEnv, Secret: v.Secret, Found: true}
	}
	if v, ok := r.Shared[name]; ok {
		return LookupResult{Value: v.Value, Source: SourceShared, Secret: v.Secret, Found: true}
	}
	return LookupResult{Found: false}
}

func dynamicVar(name string) (string, bool) {
	switch name {
	case "$uuid":
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		b[6] = (b[6] & 0x0f) | 0x40
		b[8] = (b[8] & 0x3f) | 0x80
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), true
	case "$timestamp":
		return fmt.Sprintf("%d", time.Now().Unix()), true
	case "$isoTimestamp":
		return time.Now().UTC().Format(time.RFC3339), true
	case "$randomInt":
		n, _ := rand.Int(rand.Reader, big.NewInt(10000))
		return fmt.Sprintf("%d", n.Int64()), true
	default:
		return "", false
	}
}

func (r *Resolver) expand(s string, maskSecrets bool) (string, []string) {
	var missing []string
	seen := map[string]bool{}
	out := varRefRe.ReplaceAllStringFunc(s, func(match string) string {
		name := strings.TrimSpace(match[2 : len(match)-2])
		res := r.Lookup(name)
		if !res.Found {
			if !seen[name] {
				seen[name] = true
				missing = append(missing, name)
			}
			return match
		}
		if maskSecrets && res.Secret {
			return "••••"
		}
		return res.Value
	})
	return out, missing
}

// ResolvedRequest is ready to inspect (with masked secrets) or send over net/http.
type ResolvedRequest struct {
	Method        string
	URL           string
	MaskedURL     string
	Headers       [][2]string
	MaskedHeaders [][2]string
	Body          string
	MaskedBody    string
	Missing       []string
}

// Resolve applies URL prefix concatenation (only when RawURL starts with "/") and expands all variables.
func (r *Resolver) Resolve(req ParsedRequest) ResolvedRequest {
	rawURL := req.RawURL
	if strings.HasPrefix(rawURL, "/") && r.Env.Prefix != "" {
		rawURL = strings.TrimRight(r.Env.Prefix, "/") + rawURL
	}
	u, m1 := r.expand(rawURL, false)
	mu, _ := r.expand(rawURL, true)

	var hdrs, mhdrs [][2]string
	var missing []string
	seen := map[string]bool{}
	addMissing := func(ms []string) {
		for _, x := range ms {
			if !seen[x] {
				seen[x] = true
				missing = append(missing, x)
			}
		}
	}
	addMissing(m1)
	for _, h := range req.Headers {
		v, m2 := r.expand(h[1], false)
		mv, _ := r.expand(h[1], true)
		addMissing(m2)
		hdrs = append(hdrs, [2]string{h[0], v})
		mhdrs = append(mhdrs, [2]string{h[0], mv})
	}
	body, m3 := r.expand(req.Body, false)
	mbody, _ := r.expand(req.Body, true)
	addMissing(m3)

	return ResolvedRequest{
		Method:        req.Method,
		URL:           u,
		MaskedURL:     mu,
		Headers:       hdrs,
		MaskedHeaders: mhdrs,
		Body:          body,
		MaskedBody:    mbody,
		Missing:       missing,
	}
}

// Response captures HTTP execution results and variables extracted by response scripts.
type Response struct {
	Status     int
	StatusText string
	DurationMs int64
	SizeBytes  int
	Headers    [][2]string
	Body       string
	SetVars    map[string]string
}

// Send executes a resolved HTTP request and runs simple response.body.* script extractions.
func Send(ctx context.Context, resolved ResolvedRequest, script string) (*Response, error) {
	if len(resolved.Missing) > 0 {
		return nil, fmt.Errorf("存在未定义变量: %s", strings.Join(resolved.Missing, ", "))
	}
	req, err := http.NewRequestWithContext(ctx, resolved.Method, resolved.URL, strings.NewReader(resolved.Body))
	if err != nil {
		return nil, err
	}
	for _, h := range resolved.Headers {
		req.Header.Add(h[0], h[1])
	}
	start := time.Now()
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	var hdrs [][2]string
	for k, vals := range resp.Header {
		for _, v := range vals {
			hdrs = append(hdrs, [2]string{k, v})
		}
	}
	out := &Response{
		Status:     resp.StatusCode,
		StatusText: resp.Status,
		DurationMs: time.Since(start).Milliseconds(),
		SizeBytes:  len(bodyBytes),
		Headers:    hdrs,
		Body:       string(bodyBytes),
		SetVars:    ExtractScriptVars(script, bodyBytes),
	}
	return out, nil
}

// ExtractScriptVars evaluates client.global.set("key", response.body.field) statements from response scripts.
func ExtractScriptVars(script string, body []byte) map[string]string {
	if strings.TrimSpace(script) == "" {
		return nil
	}
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	out := map[string]string{}
	for _, m := range globalSetRe.FindAllStringSubmatch(script, -1) {
		key := m[1]
		expr := strings.TrimSpace(m[2])
		if strings.HasPrefix(expr, "response.body.") && parsed != nil {
			path := strings.Split(strings.TrimPrefix(expr, "response.body."), ".")
			var cur any = parsed
			for _, seg := range path {
				if mp, ok := cur.(map[string]any); ok {
					cur = mp[seg]
				} else {
					cur = nil
					break
				}
			}
			if cur != nil {
				out[key] = fmt.Sprint(cur)
			}
		} else {
			out[key] = strings.Trim(expr, `"'`)
		}
	}
	return out
}
