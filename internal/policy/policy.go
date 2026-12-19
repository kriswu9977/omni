package policy

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"omni/internal/store"
)

// Mode is the thread / workflow / run-config permission mode (PRD §5.1).
type Mode string

const (
	ReadOnly   Mode = "ro"
	AskMode    Mode = "ask"
	Auto       Mode = "auto"
	FullAccess Mode = "full"
)

// ActionKind classifies side-effecting operations gated by Policy.
type ActionKind uint8

const (
	ReadFile ActionKind = iota
	WriteFile
	Exec
	Network
	Push
	DBQuery
	DBWrite
	SSHExec
	SFTPWrite
	HTTPRequest
	ExtCommand
	RunConfig
	ComputerRead
	ComputerAct
	PlatformPublish
	PriceOrPromoMod
	AdBudgetChange
	OrderRefundAct
	CustomerReply
)

func (k ActionKind) String() string {
	names := [...]string{
		"read_file", "write_file", "exec", "network", "push",
		"db_query", "db_write", "ssh_exec", "sftp_write",
		"http_request", "ext_command", "run_config",
		"computer_read", "computer_act",
		"platform_publish", "price_or_promo_mod", "ad_budget_change", "order_refund", "customer_reply",
	}
	if int(k) < len(names) {
		return names[k]
	}
	return "unknown"
}

// Writes reports whether the action mutates state.
func (k ActionKind) Writes() bool {
	switch k {
	case WriteFile, Push, DBWrite, SFTPWrite, ExtCommand, ComputerAct, PlatformPublish, PriceOrPromoMod, AdBudgetChange, OrderRefundAct, CustomerReply:
		return true
	case HTTPRequest:
		return true
	}
	return false
}

// Resource describes the target resource (DB, SSH host, HTTP env, Run target).
type Resource struct {
	Kind       string // "db" | "ssh" | "http" | "target"
	Name       string
	Production bool
	Method     string // HTTP method when Kind == "http"
}

// Action is a single normalized operation checked by Policy.Decide.
type Action struct {
	Kind       ActionKind
	Argv       []string
	RawCommand string
	Path       string
	Resource   Resource
	InWorktree bool
}

// Verdict is the outcome of Policy.Decide.
type Verdict struct {
	Allow  bool
	Ask    bool
	Deny   bool
	Reason string
}

func AllowVerdict() Verdict             { return Verdict{Allow: true} }
func AskVerdict(reason string) Verdict  { return Verdict{Ask: true, Reason: reason} }
func DenyVerdict(reason string) Verdict { return Verdict{Deny: true, Reason: reason} }

// Decision is the user's or policy's final answer from Gate.Check.
type Decision struct {
	Approved bool
	Always   bool
	By       string
	Reason   string
}

// AuditEntry is appended to ~/.omni/logs/audit.jsonl (§5.3).
type AuditEntry struct {
	At         time.Time `json:"at"`
	Thread     string    `json:"thread,omitempty"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	Detail     string    `json:"detail"`
	Resource   string    `json:"resource,omitempty"`
	Production bool      `json:"production,omitempty"`
	Verdict    string    `json:"verdict"`
	ApprovedBy string    `json:"approvedBy,omitempty"`
}

// Policy implements PRD §5.1–5.2 and technical-design.md §4.7.
type Policy struct {
	ProtectedPaths []string
	Allowlist      []string
	AlwaysDeny     []string
	ReadOnlyCmds   []string
	AuditPath      string
	Business       *BusinessGuardrails

	mu      sync.Mutex
	entries []AuditEntry
}

// DefaultPolicy returns the standard Omni safety policy from PRD §5.2.
func DefaultPolicy() *Policy {
	return &Policy{
		ProtectedPaths: []string{
			".env", ".env.*", "*/.env", "*/.env.*",
			"secrets/*", "*/secrets/*", "deploy/prod/*", "go.sum",
		},
		Allowlist: []string{
			"go test", "make test", "make lint", "git status", "git diff", "go vet",
			"git log", "ls", "cat", "rg", "grep", "head", "tail",
		},
		AlwaysDeny: []string{
			"rm -rf /", "rm -rf /*", "git push --force", "git push -f",
			"kubectl delete", "DROP TABLE", "DROP DATABASE", "TRUNCATE TABLE",
		},
		ReadOnlyCmds: []string{
			"ls", "cat", "head", "tail", "grep", "rg", "find", "pwd", "whoami",
			"git status", "git diff", "git log", "git show", "git branch",
			"go vet", "go list", "df", "du", "ps", "uptime", "journalctl", "ss",
		},
		AuditPath: store.AuditLogPath(),
		Business:  func() *BusinessGuardrails { g := DefaultBusinessGuardrails(); return &g }(),
	}
}

// Decide evaluates a single Action under Mode using strict precedence:
// 1. AlwaysDeny -> Deny
// 2. ProtectedPaths (for WriteFile) -> Deny
// 3. Production resource write (unbypassable even in FullAccess) -> Ask
// 4. Mode rules (ReadOnly / AskMode / Auto / FullAccess)
func (p *Policy) Decide(mode Mode, a Action) Verdict {
	// Split compound shell commands (&&, ||, ;, |) and check every segment.
	if (a.Kind == Exec || a.Kind == SSHExec) && (a.RawCommand != "" || len(a.Argv) > 0) {
		raw := a.RawCommand
		if raw == "" {
			raw = strings.Join(a.Argv, " ")
		}
		segments := SplitShellSegments(raw)
		if len(segments) > 1 {
			mostRestrictive := AllowVerdict()
			for _, seg := range segments {
				sub := a
				sub.RawCommand = seg
				sub.Argv = strings.Fields(seg)
				v := p.decideSingle(mode, sub)
				if v.Deny {
					return v
				}
				if v.Ask {
					mostRestrictive = v
				}
			}
			return mostRestrictive
		}
		if len(a.Argv) == 0 {
			a.Argv = strings.Fields(raw)
		}
	}
	return p.decideSingle(mode, a)
}

func (p *Policy) decideSingle(mode Mode, a Action) Verdict {
	if p.matchesAlwaysDeny(a) {
		return DenyVerdict("始终拒绝的高危操作")
	}
	if a.Kind == WriteFile && p.isProtectedPath(a.Path) {
		return DenyVerdict("受保护路径不可修改: " + a.Path)
	}
	// Production resource write protection: NEVER bypassable, even in FullAccess.
	if a.Resource.Production && p.isWriteAction(a) {
		return AskVerdict("生产资源写操作必须人工审批")
	}
	switch mode {
	case ReadOnly:
		if p.isWriteAction(a) {
			return DenyVerdict("只读模式下禁止写操作")
		}
		if (a.Kind == Exec || a.Kind == SSHExec) && !p.isReadOnlyCmd(a.Argv) {
			return DenyVerdict("只读模式下仅允许只读命令")
		}
		return AllowVerdict()
	case AskMode:
		switch {
		case a.Kind == ReadFile, a.Kind == WriteFile, a.Kind == DBQuery, a.Kind == ComputerRead:
			return AllowVerdict()
		case a.Kind == HTTPRequest && strings.EqualFold(a.Resource.Method, "GET") && !a.Resource.Production:
			return AllowVerdict()
		case (a.Kind == Exec || a.Kind == SSHExec) && p.matchesAllowlist(a.Argv):
			return AllowVerdict()
		}
		if a.Kind == ComputerAct {
			return AskVerdict("桌面操控操作需要人工审批")
		}
		return AskVerdict("操作不在自动允许范围 (" + a.Kind.String() + ")")
	case Auto:
		if a.Kind == Push {
			return AskVerdict("推送代码需要人工批准")
		}
		if a.InWorktree {
			return AllowVerdict()
		}
		if a.Kind == ReadFile || a.Kind == WriteFile || a.Kind == DBQuery || a.Kind == ComputerRead || a.Kind == ComputerAct {
			return AllowVerdict()
		}
		if (a.Kind == Exec || a.Kind == SSHExec) && p.matchesAllowlist(a.Argv) {
			return AllowVerdict()
		}
		return AskVerdict("不在独立 Worktree 内执行")
	case FullAccess:
		return AllowVerdict()
	default:
		return AskVerdict("未知权限模式")
	}
}

func (p *Policy) isWriteAction(a Action) bool {
	if a.Kind == HTTPRequest {
		m := strings.ToUpper(strings.TrimSpace(a.Resource.Method))
		return m != "" && m != "GET" && m != "HEAD" && m != "OPTIONS"
	}
	if a.Kind == SSHExec {
		return !p.isReadOnlyCmd(a.Argv)
	}
	return a.Kind.Writes()
}

func (p *Policy) matchesAlwaysDeny(a Action) bool {
	cmd := strings.TrimSpace(a.RawCommand)
	if cmd == "" {
		cmd = strings.Join(a.Argv, " ")
	}
	upper := strings.ToUpper(cmd)
	for _, pat := range p.AlwaysDeny {
		if strings.Contains(upper, strings.ToUpper(pat)) {
			return true
		}
	}
	return false
}

func (p *Policy) isProtectedPath(path string) bool {
	clean := filepath.ToSlash(filepath.Clean(path))
	clean = strings.TrimPrefix(clean, "./")
	base := filepath.Base(clean)
	for _, pattern := range p.ProtectedPaths {
		if ok, _ := filepath.Match(pattern, clean); ok {
			return true
		}
		if ok, _ := filepath.Match(pattern, base); ok {
			return true
		}
		if strings.Contains(pattern, "secrets") && (strings.Contains(clean, "/secrets/") || strings.HasPrefix(clean, "secrets/")) {
			return true
		}
		if strings.HasPrefix(pattern, "deploy/prod/") && strings.HasPrefix(clean, "deploy/prod/") {
			return true
		}
	}
	return false
}

func (p *Policy) matchesAllowlist(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	joined := strings.Join(argv, " ")
	for _, prefix := range p.Allowlist {
		if joined == prefix || strings.HasPrefix(joined, prefix+" ") {
			return true
		}
	}
	return false
}

func (p *Policy) isReadOnlyCmd(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	joined := strings.Join(argv, " ")
	for _, prefix := range p.ReadOnlyCmds {
		if joined == prefix || strings.HasPrefix(joined, prefix+" ") {
			return true
		}
	}
	return false
}

// SplitShellSegments splits simple shell command chains (&&, ||, ;, |) respecting quotes.
func SplitShellSegments(cmd string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	runes := []rune(cmd)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			cur.WriteRune(r)
			continue
		}
		if r == '\'' || r == '"' {
			quote = r
			cur.WriteRune(r)
			continue
		}
		if r == ';' {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
			continue
		}
		if (r == '&' || r == '|') && i+1 < len(runes) && runes[i+1] == r {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
			i++
			continue
		}
		if r == '|' {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

// RecordAudit saves an audit record in memory and appends it to AuditPath if set.
func (p *Policy) RecordAudit(e AuditEntry) {
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	p.mu.Lock()
	p.entries = append(p.entries, e)
	path := p.AuditPath
	p.mu.Unlock()
	if path != "" {
		_ = store.AppendJSONL(path, e)
	}
}

// AuditEntries returns recorded entries, optionally filtered by thread ID.
func (p *Policy) AuditEntries(threadID string) []AuditEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	if threadID == "" {
		cp := make([]AuditEntry, len(p.entries))
		copy(cp, p.entries)
		return cp
	}
	var out []AuditEntry
	for _, e := range p.entries {
		if e.Thread == threadID {
			out = append(out, e)
		}
	}
	return out
}

// Gate is the unified side-effect authorization contract (§6.2).
type Gate interface {
	Check(ctx context.Context, threadID string, mode Mode, a Action) (Decision, error)
}

// PolicyGate implements Gate with an optional interactive approval callback.
type PolicyGate struct {
	Policy  *Policy
	OnAsk   func(ctx context.Context, threadID string, a Action, reason string) (Decision, error)
	Actor   string
}

func (g *PolicyGate) Check(ctx context.Context, threadID string, mode Mode, a Action) (Decision, error) {
	v := g.Policy.Decide(mode, a)
	detail := a.RawCommand
	if detail == "" {
		detail = a.Path
	}
	if detail == "" {
		detail = a.Resource.Name
	}
	actor := g.Actor
	if actor == "" {
		actor = "agent"
	}
	if v.Deny {
		g.Policy.RecordAudit(AuditEntry{
			Thread: threadID, Actor: actor, Action: a.Kind.String(), Detail: detail,
			Resource: a.Resource.Name, Production: a.Resource.Production, Verdict: "denied",
		})
		return Decision{Approved: false, Reason: v.Reason}, nil
	}
	if v.Allow {
		g.Policy.RecordAudit(AuditEntry{
			Thread: threadID, Actor: actor, Action: a.Kind.String(), Detail: detail,
			Resource: a.Resource.Name, Production: a.Resource.Production, Verdict: "allowed",
		})
		return Decision{Approved: true}, nil
	}
	if g.OnAsk == nil {
		g.Policy.RecordAudit(AuditEntry{
			Thread: threadID, Actor: actor, Action: a.Kind.String(), Detail: detail,
			Resource: a.Resource.Name, Production: a.Resource.Production, Verdict: "denied_no_prompt",
		})
		return Decision{Approved: false, Reason: v.Reason}, nil
	}
	dec, err := g.OnAsk(ctx, threadID, a, v.Reason)
	verdict := "denied"
	if err == nil && dec.Approved {
		verdict = "approved"
	}
	g.Policy.RecordAudit(AuditEntry{
		Thread: threadID, Actor: actor, Action: a.Kind.String(), Detail: detail,
		Resource: a.Resource.Name, Production: a.Resource.Production,
		Verdict: verdict, ApprovedBy: dec.By,
	})
	return dec, err
}
