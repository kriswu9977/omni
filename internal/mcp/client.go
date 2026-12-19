package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ClientConfig describes how to connect to an external MCP server.
type ClientConfig struct {
	ID         string
	Name       string
	Transport  string // "stdio" | "http" | "sse"
	Command    string
	Args       string // shell-style argument string
	EnvText    string // newline-separated KEY=VALUE entries
	URL        string
	Headers    string // newline-separated Header: Value entries
	ExtraPATH  string
	HTTPClient *http.Client
}

// MCPToolDesc describes one tool returned by tools/list.
type MCPToolDesc struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

// MCPToolResult holds the normalized output of tools/call.
type MCPToolResult struct {
	Text    string           `json:"text"`
	Result  any              `json:"result,omitempty"`
	IsError bool             `json:"isError"`
	Content []map[string]any `json:"content,omitempty"`
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcErrorObj    `json:"error,omitempty"`
}

type rpcErrorObj struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Client is a real JSON-RPC 2.0 MCP client supporting Stdio, Streamable HTTP, and legacy HTTP+SSE.
type Client struct {
	cfg        ClientConfig
	httpClient *http.Client
	nextID     atomic.Int64

	mu          sync.Mutex
	closed      bool
	initialized bool

	// Stdio transport fields
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	pending map[int64]chan rpcEnvelope

	// HTTP / SSE transport fields
	sessionID    string
	postEndpoint string
	sseCancel    context.CancelFunc
	sseReady     chan struct{}
}

// NewClient constructs a Client from cfg (does not spawn processes or perform network I/O until Initialize).
func NewClient(cfg ClientConfig) *Client {
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 45 * time.Second}
	}
	return &Client{
		cfg:        cfg,
		httpClient: hc,
		pending:    map[int64]chan rpcEnvelope{},
	}
}

// SplitShellArgs tokenizes a shell-style argument string respecting single and double quotes.
func SplitShellArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	hasToken := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch {
		case inSingle:
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
		case inDouble:
			if ch == '\\' && i+1 < len(raw) {
				i++
				cur.WriteByte(raw[i])
			} else if ch == '"' {
				inDouble = false
			} else {
				cur.WriteByte(ch)
			}
		default:
			switch ch {
			case ' ', '\t', '\n', '\r':
				if hasToken {
					args = append(args, cur.String())
					cur.Reset()
					hasToken = false
				}
			case '\'':
				inSingle = true
				hasToken = true
			case '"':
				inDouble = true
				hasToken = true
			case '\\':
				if i+1 < len(raw) {
					i++
					cur.WriteByte(raw[i])
					hasToken = true
				}
			default:
				cur.WriteByte(ch)
				hasToken = true
			}
		}
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args
}

// ParseKeyValueLines parses newline-separated KEY=VAL (for env) or Key: Val (for headers) text.
func ParseKeyValueLines(raw, sep string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, sep)
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" {
			out[k] = v
		}
	}
	return out
}

func (c *Client) transportKind() string {
	t := strings.ToLower(strings.TrimSpace(c.cfg.Transport))
	if t == "stdio" || (t == "" && strings.TrimSpace(c.cfg.Command) != "") {
		return "stdio"
	}
	if t == "sse" {
		return "sse"
	}
	return "http"
}

// Initialize connects (spawning stdio process or opening SSE if needed) and performs the MCP initialize handshake.
func (c *Client) Initialize(ctx context.Context) error {
	c.mu.Lock()
	if c.initialized && !c.closed {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()

	switch c.transportKind() {
	case "stdio":
		if err := c.startStdio(); err != nil {
			return err
		}
	case "sse":
		if err := c.startLegacySSE(ctx); err != nil {
			// Gracefully fall back to Streamable HTTP POST if GET /sse is rejected (405/404)
			c.mu.Lock()
			c.postEndpoint = strings.TrimSpace(c.cfg.URL)
			c.mu.Unlock()
		}
	default:
		u := strings.TrimSpace(c.cfg.URL)
		if u == "" {
			return fmt.Errorf("mcp client: missing server URL")
		}
		c.mu.Lock()
		c.postEndpoint = u
		c.mu.Unlock()
	}

	initParams := map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "omni-workflow",
			"version": "2.0.0",
		},
	}
	if _, err := c.call(ctx, "initialize", initParams); err != nil {
		return fmt.Errorf("mcp initialize failed: %w", err)
	}
	// Send initialized notification (best-effort; some servers ignore notifications).
	_ = c.notify(ctx, "notifications/initialized", map[string]any{})

	c.mu.Lock()
	c.initialized = true
	c.mu.Unlock()
	return nil
}

// ListTools discovers tools exposed by the connected MCP server.
func (c *Client) ListTools(ctx context.Context) ([]MCPToolDesc, error) {
	if err := c.Initialize(ctx); err != nil {
		return nil, err
	}
	raw, err := c.call(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Tools []MCPToolDesc `json:"tools"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("mcp tools/list decode failed: %w", err)
	}
	return resp.Tools, nil
}

// CallTool invokes a named tool on the MCP server with structured JSON arguments.
func (c *Client) CallTool(ctx context.Context, name string, args map[string]any) (MCPToolResult, error) {
	if err := c.Initialize(ctx); err != nil {
		return MCPToolResult{IsError: true, Text: err.Error()}, err
	}
	if args == nil {
		args = map[string]any{}
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return MCPToolResult{IsError: true, Text: err.Error()}, err
	}
	var parsed struct {
		Content []map[string]any `json:"content"`
		IsError bool             `json:"isError"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return MCPToolResult{Text: string(raw)}, nil
	}
	var texts []string
	for _, blk := range parsed.Content {
		if t, ok := blk["text"].(string); ok && t != "" {
			texts = append(texts, t)
		}
	}
	combined := strings.Join(texts, "\n")
	var structured any
	if combined != "" {
		var tmp any
		if err := json.Unmarshal([]byte(strings.TrimSpace(combined)), &tmp); err == nil {
			structured = tmp
		}
	}
	if structured == nil && len(parsed.Content) > 0 {
		structured = parsed.Content
	}
	return MCPToolResult{
		Text:    combined,
		Result:  structured,
		IsError: parsed.IsError,
		Content: parsed.Content,
	}, nil
}

// Close shuts down any spawned stdio subprocess or SSE stream cleanly.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	stdin := c.stdin
	cmd := c.cmd
	sseCancel := c.sseCancel
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()

	if sseCancel != nil {
		sseCancel()
	}
	if stdin != nil {
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		pid := cmd.Process.Pid
		terminateMCPProc(pid)
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(600 * time.Millisecond):
			_ = cmd.Process.Kill()
		}
	}
	return nil
}

func (c *Client) startStdio() error {
	c.mu.Lock()
	if c.cmd != nil {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()

	bin := strings.TrimSpace(c.cfg.Command)
	if bin == "" {
		return fmt.Errorf("mcp stdio: missing command")
	}
	args := SplitShellArgs(c.cfg.Args)
	cmd := exec.Command(bin, args...)
	configureMCPProc(cmd)

	env := append([]string(nil), os.Environ()...)
	if c.cfg.ExtraPATH != "" {
		env = append(env, "PATH="+c.cfg.ExtraPATH+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	for k, v := range ParseKeyValueLines(c.cfg.EnvText, "=") {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	cmd.Stderr = io.Discard

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("mcp stdio start %q failed: %w", bin, err)
	}

	c.mu.Lock()
	c.cmd = cmd
	c.stdin = stdin
	c.mu.Unlock()

	go c.readStdioLoop(stdout)
	return nil
}

func (c *Client) readStdioLoop(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			// Tolerate non-JSON banner/log lines emitted by npx/node/python MCP servers.
			continue
		}
		var env rpcEnvelope
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			continue
		}
		c.dispatchEnvelope(env)
	}
	c.failAllPending()
}

func (c *Client) startLegacySSE(ctx context.Context) error {
	baseURL := strings.TrimSpace(c.cfg.URL)
	if baseURL == "" {
		return fmt.Errorf("mcp sse: missing URL")
	}
	sseCtx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(sseCtx, http.MethodGet, baseURL, nil)
	if err != nil {
		cancel()
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	for k, v := range ParseKeyValueLines(c.cfg.Headers, ":") {
		req.Header.Set(k, v)
	}
	// Use a client without overall request timeout for streaming SSE
	streamClient := &http.Client{Transport: c.httpClient.Transport}
	resp, err := streamClient.Do(req)
	if err != nil {
		cancel()
		return err
	}
	if resp.StatusCode >= 300 || !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		_ = resp.Body.Close()
		cancel()
		return fmt.Errorf("sse handshake status %d", resp.StatusCode)
	}

	ready := make(chan struct{})
	c.mu.Lock()
	c.sseCancel = cancel
	c.sseReady = ready
	c.mu.Unlock()

	go c.readSSELoop(resp.Body, baseURL, ready)

	waitCtx, wcancel := context.WithTimeout(ctx, 5*time.Second)
	defer wcancel()
	select {
	case <-ready:
		return nil
	case <-waitCtx.Done():
		cancel()
		return waitCtx.Err()
	}
}

func (c *Client) readSSELoop(body io.ReadCloser, baseURL string, ready chan struct{}) {
	defer body.Close()
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	eventName := ""
	readyClosed := false
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if eventName == "endpoint" && data != "" {
				resolved := resolveRelativeURL(baseURL, data)
				c.mu.Lock()
				c.postEndpoint = resolved
				c.mu.Unlock()
				if !readyClosed {
					close(ready)
					readyClosed = true
				}
				eventName = ""
				continue
			}
			if strings.HasPrefix(data, "{") {
				var env rpcEnvelope
				if err := json.Unmarshal([]byte(data), &env); err == nil {
					c.dispatchEnvelope(env)
				}
			}
		} else if strings.TrimSpace(line) == "" {
			eventName = ""
		}
	}
	if !readyClosed {
		close(ready)
	}
	c.failAllPending()
}

func resolveRelativeURL(baseStr, relStr string) string {
	if strings.HasPrefix(relStr, "http://") || strings.HasPrefix(relStr, "https://") {
		return relStr
	}
	bu, err := url.Parse(baseStr)
	if err != nil {
		return relStr
	}
	ru, err := url.Parse(relStr)
	if err != nil {
		return relStr
	}
	return bu.ResolveReference(ru).String()
}

func (c *Client) dispatchEnvelope(env rpcEnvelope) {
	if len(env.ID) == 0 {
		return
	}
	var id int64
	if err := json.Unmarshal(env.ID, &id); err != nil {
		return
	}
	c.mu.Lock()
	ch, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
	}
	c.mu.Unlock()
	if ok {
		ch <- env
	}
}

func (c *Client) failAllPending() {
	c.mu.Lock()
	for id, ch := range c.pending {
		delete(c.pending, id)
		close(ch)
	}
	c.mu.Unlock()
}

func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	idRaw, _ := json.Marshal(id)
	reqBody := rpcEnvelope{
		JSONRPC: "2.0",
		ID:      idRaw,
		Method:  method,
		Params:  params,
	}

	if c.transportKind() == "stdio" {
		ch := make(chan rpcEnvelope, 1)
		c.mu.Lock()
		if c.closed || c.stdin == nil {
			c.mu.Unlock()
			return nil, errors.New("mcp stdio client closed")
		}
		c.pending[id] = ch
		stdin := c.stdin
		c.mu.Unlock()

		b, err := json.Marshal(reqBody)
		if err != nil {
			return nil, err
		}
		b = append(b, '\n')
		c.mu.Lock()
		_, werr := stdin.Write(b)
		c.mu.Unlock()
		if werr != nil {
			c.mu.Lock()
			delete(c.pending, id)
			c.mu.Unlock()
			return nil, werr
		}
		select {
		case resp, ok := <-ch:
			if !ok {
				return nil, errors.New("mcp stdio stream closed before response")
			}
			if resp.Error != nil {
				return nil, fmt.Errorf("mcp error %d: %s", resp.Error.Code, resp.Error.Message)
			}
			return resp.Result, nil
		case <-ctx.Done():
			c.mu.Lock()
			delete(c.pending, id)
			c.mu.Unlock()
			return nil, ctx.Err()
		}
	}

	// HTTP / Streamable HTTP / Legacy HTTP+SSE POST
	c.mu.Lock()
	endpoint := c.postEndpoint
	if endpoint == "" {
		endpoint = strings.TrimSpace(c.cfg.URL)
	}
	hasSSE := c.sseCancel != nil
	sessionID := c.sessionID
	var sseCh chan rpcEnvelope
	if hasSSE {
		sseCh = make(chan rpcEnvelope, 1)
		c.pending[id] = sseCh
	}
	c.mu.Unlock()

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", sessionID)
	}
	for k, v := range ParseKeyValueLines(c.cfg.Headers, ":") {
		httpReq.Header.Set(k, v)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if hasSSE {
			c.mu.Lock()
			delete(c.pending, id)
			c.mu.Unlock()
		}
		return nil, err
	}
	defer resp.Body.Close()

	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		c.mu.Lock()
		c.sessionID = sid
		c.mu.Unlock()
	}
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if hasSSE {
			c.mu.Lock()
			delete(c.pending, id)
			c.mu.Unlock()
		}
		return nil, fmt.Errorf("mcp HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	// Legacy SSE returns 202 Accepted on POST and delivers JSON-RPC result on the SSE channel.
	if hasSSE && (resp.StatusCode == http.StatusAccepted || resp.ContentLength == 0) {
		select {
		case env, ok := <-sseCh:
			if !ok {
				return nil, errors.New("mcp sse stream closed")
			}
			if env.Error != nil {
				return nil, fmt.Errorf("mcp error %d: %s", env.Error.Code, env.Error.Message)
			}
			return env.Result, nil
		case <-ctx.Done():
			c.mu.Lock()
			delete(c.pending, id)
			c.mu.Unlock()
			return nil, ctx.Err()
		}
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		// Streamable HTTP SSE response: extract JSON-RPC data line
		for _, line := range strings.Split(string(bodyBytes), "\n") {
			if strings.HasPrefix(line, "data:") {
				data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if strings.HasPrefix(data, "{") {
					var env rpcEnvelope
					if err := json.Unmarshal([]byte(data), &env); err == nil && (len(env.Result) > 0 || env.Error != nil) {
						if env.Error != nil {
							return nil, fmt.Errorf("mcp error %d: %s", env.Error.Code, env.Error.Message)
						}
						return env.Result, nil
					}
				}
			}
		}
		return nil, errors.New("mcp streamable HTTP SSE contained no JSON-RPC result")
	}

	var env rpcEnvelope
	if err := json.Unmarshal(bodyBytes, &env); err != nil {
		return nil, fmt.Errorf("mcp HTTP decode failed: %w", err)
	}
	if env.Error != nil {
		return nil, fmt.Errorf("mcp error %d: %s", env.Error.Code, env.Error.Message)
	}
	return env.Result, nil
}

func (c *Client) notify(ctx context.Context, method string, params any) error {
	env := rpcEnvelope{JSONRPC: "2.0", Method: method, Params: params}
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if c.transportKind() == "stdio" {
		c.mu.Lock()
		stdin := c.stdin
		closed := c.closed
		if !closed && stdin != nil {
			_, err = stdin.Write(append(payload, '\n'))
		}
		c.mu.Unlock()
		return err
	}
	c.mu.Lock()
	endpoint := c.postEndpoint
	if endpoint == "" {
		endpoint = strings.TrimSpace(c.cfg.URL)
	}
	sessionID := c.sessionID
	c.mu.Unlock()
	if endpoint == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		req.Header.Set("Mcp-Session-Id", sessionID)
	}
	for k, v := range ParseKeyValueLines(c.cfg.Headers, ":") {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient.Do(req)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
	return err
}

// ClientPool manages run-scoped reusable MCP client connections keyed by ServerID.
type ClientPool struct {
	mu      sync.Mutex
	clients map[string]*Client
}

// NewClientPool creates an empty ClientPool.
func NewClientPool() *ClientPool {
	return &ClientPool{clients: map[string]*Client{}}
}

// Get returns a cached initialized Client for cfg.ID, initializing one on first access.
func (p *ClientPool) Get(ctx context.Context, cfg ClientConfig) (*Client, error) {
	p.mu.Lock()
	cl, ok := p.clients[cfg.ID]
	if !ok {
		cl = NewClient(cfg)
		p.clients[cfg.ID] = cl
	}
	p.mu.Unlock()
	if err := cl.Initialize(ctx); err != nil {
		return nil, err
	}
	return cl, nil
}

// Close terminates all pooled MCP clients cleanly.
func (p *ClientPool) Close() {
	p.mu.Lock()
	list := make([]*Client, 0, len(p.clients))
	for k, cl := range p.clients {
		list = append(list, cl)
		delete(p.clients, k)
	}
	p.mu.Unlock()
	for _, cl := range list {
		_ = cl.Close()
	}
}
