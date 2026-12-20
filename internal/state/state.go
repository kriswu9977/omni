package state

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"omni/internal/accounts"
	"omni/internal/agent"
	"omni/internal/browser"
	"omni/internal/computeruse"
	"omni/internal/db"
	"omni/internal/editorx"
	"omni/internal/gitx"
	"omni/internal/httpc"
	"omni/internal/i18n"
	"omni/internal/nav"
	"omni/internal/policy"
	"omni/internal/runcfg"
	"omni/internal/secrets"
	"omni/internal/settings"
	sshx "omni/internal/ssh"
	"omni/internal/view/dock"
	"omni/internal/voice"
	"omni/internal/workflow"
	"omni/internal/workspace"
)

// CLIInstallOption describes one selectable installation method (e.g. npm / curl / brew) for a CLI agent.
type CLIInstallOption struct {
	Label string
	Cmd   string
}

// Provider models an Official CLI Agent or Custom API provider (F-PV-01~06).
type Provider struct {
	ID             string
	Kind           string // "cli" | "api"
	Name           string
	Cmd            string
	AltCmds        []string
	Path           string
	Auth           string
	Version        string
	Color          string
	Letter         string
	Status         string // "ok" | "missing" | "warn" | "login" | "error"
	Protocol       string
	BaseURL        string
	KeyMask        string
	InstallCmd     string
	InstallOpts    []CLIInstallOption
	InstallOptIdx  int
	UpdateCmd      string
	LoginCmd       string
	Updating       bool
	ActionKind     string // "" | "install" | "update"
	UpdateStatus   string
	InstallFailed  bool
	InstallLogs    []string
	InstallLogOpen bool
	CancelAction   func()
	ModelsLoading  bool   `json:"-"`
	ModelsProbed   bool   `json:"-"`
	ModelsStatus   string `json:"-"`
	Models         []agent.ModelInfo
}

// SettingsEnvVar represents one project environment variable row in Settings › Environment.
type SettingsEnvVar struct {
	Key    string
	Value  string
	Secret bool
}

// DiskEntry represents one real file or directory inside a local project on disk.
type DiskEntry struct {
	Name    string
	RelPath string
	IsDir   bool
	Size    int64
}

// GitRepoInfo describes one Git repository discovered under an open project directory
// (supports both single-repo projects and multi-repo parent directories like IDEA).
type GitRepoInfo struct {
	Name             string
	RelPath          string // "" for project root, or e.g. "crm-app", "food-keeper"
	RootPath         string // absolute path to repository root
	Branch           string
	Color            string // hex color badge (IDEA repo color)
	DirtyCount       int
	UnversionedCount int
	Local            []gitx.BranchInfo
	Remote           []gitx.BranchInfo
	Tags             []string
	Stashes          []gitx.StashEntry
}

// Project represents a workspace repository in the sidebar (F-PJ-01).
type Project struct {
	ID         string
	Abbr       string
	Name       string
	Color      string
	Path       string
	Lang       string
	LangID     string // "go" | "java" | "python" | "ts" | "shell"
	Branch     string
	LangReady  bool
	LangBanner bool
	DiskBacked   bool
	GitRepos     []GitRepoInfo
	DirCache     map[string][]DiskEntry
	JavaPkgCache map[string][]*JavaPackageNode `json:"-"`
	Files        map[string]string             // relPath -> content (lazily loaded for DiskBacked projects)
	Symbols    []SymbolDef
}

// ReadDir returns all real subdirectories and files directly inside relDir ("" = project root),
// sorted directories-first case-insensitively. Only skips .git and .DS_Store.
func (p *Project) ReadDir(relDir string) []DiskEntry {
	if p == nil || p.Path == "" {
		return nil
	}
	if p.DirCache == nil {
		p.DirCache = map[string][]DiskEntry{}
	}
	if cached, ok := p.DirCache[relDir]; ok {
		return cached
	}
	full := p.Path
	if relDir != "" {
		full = filepath.Join(p.Path, filepath.FromSlash(relDir))
	}
	rawEntries, err := os.ReadDir(full)
	if err != nil {
		p.DirCache[relDir] = nil
		return nil
	}
	var dirs, files []DiskEntry
	for _, de := range rawEntries {
		name := de.Name()
		if name == ".git" || name == ".DS_Store" {
			continue
		}
		rp := name
		if relDir != "" {
			rp = relDir + "/" + name
		}
		isDir := de.IsDir()
		var sz int64
		if info, err := de.Info(); err == nil {
			sz = info.Size()
			// Follow symlink to directory if applicable
			if info.Mode()&os.ModeSymlink != 0 {
				if targetInfo, serr := os.Stat(filepath.Join(full, name)); serr == nil {
					isDir = targetInfo.IsDir()
					sz = targetInfo.Size()
				}
			}
		}
		entry := DiskEntry{Name: name, RelPath: rp, IsDir: isDir, Size: sz}
		if isDir {
			dirs = append(dirs, entry)
		} else {
			files = append(files, entry)
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
	sort.Slice(files, func(i, j int) bool { return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name) })
	out := append(dirs, files...)
	p.DirCache[relDir] = out
	return out
}

// InvalidateDirCache clears cached directory listings so the file tree re-reads disk contents.
func (p *Project) InvalidateDirCache() {
	if p != nil {
		p.DirCache = map[string][]DiskEntry{}
		p.JavaPkgCache = nil
	}
}

// ReadFile returns the UTF-8 contents of relPath from in-memory cache or disk.
func (p *Project) ReadFile(relPath string) (string, bool) {
	if p == nil || relPath == "" {
		return "", false
	}
	if v, ok := p.Files[relPath]; ok && v != "" {
		return v, true
	}
	if p.DiskBacked && p.Path != "" {
		full := filepath.Join(p.Path, filepath.FromSlash(relPath))
		if raw, err := os.ReadFile(full); err == nil {
			s := string(raw)
			if p.Files == nil {
				p.Files = map[string]string{}
			}
			p.Files[relPath] = s
			return s, true
		}
	}
	return "", false
}

// RecentProject represents a locally opened or cloned project persisted in ~/.omni/recent_projects.json.
type RecentProject struct {
	Path       string    `json:"path"`
	Name       string    `json:"name"`
	Abbr       string    `json:"abbr"`
	Color      string    `json:"color"`
	Lang       string    `json:"lang"`
	Branch     string    `json:"branch"`
	LastOpened time.Time `json:"lastOpened"`
	Pinned     bool      `json:"pinned,omitempty"`
}

// SymbolDef represents a code symbol for Search Everywhere, @ mentions, File Structure, and Nav.
type SymbolDef struct {
	Name   string
	Kind   string // "func" | "method" | "struct" | "interface" | "type" | "class" | "var"
	File   string
	Line   int
	Sig    string
	Doc    string
	Parent string
}

// MessageBlock is one typed item inside an Agent message (§4.6.1).
type MessageBlock struct {
	ItemID      string // stable stream event ID for incremental delta updates
	Kind        string // "text" | "thinking" | "explore" | "cmd" | "link" | "edit" | "plan" | "approval" | "attempts" | "changes" | "error"
	Title       string
	Text        string
	Icon        string
	Result      string
	ResultOK    bool
	Expanded    bool
	UserToggled bool      // true once user explicitly clicked collapse/expand (overrides auto-expand during streaming)
	Completed   bool      // true once EvItemCompleted or EvTurnEnded finalized this block
	Items       []string  // explore sub-steps
	Output      string    // cmd stdout/stderr
	Path        string    // edit file path or clickable artifact file path
	FolderPath  string    // optional artifact folder path for Reveal in Finder
	VideoPath   string    // optional rendered MP4 video path for 1-click playback
	VideoMeta   string    // e.g. "9:16 · 720×1280 · 24fps · 28.4s · 6.1 MB"
	Added       int
	Removed     int
	ToolTarget  dock.ToolID
	StartedAt   time.Time `json:"-"`
	DurationSec float64
	// Error / diagnostic action block
	ErrorAction string // "" | "install" | "login" | "settings" | "retry"
	ProviderID  string
	// Plan block
	PlanSteps []PlanStep
	// Approval block
	ApprovalID     string
	ApprovalCmd    string
	ApprovalReason string
	ApprovalState  string // "pending" | "approved" | "denied"
	// Parallel attempts block
	Attempts []AttemptItem
	// Changes summary block
	ChangeFiles []ChangeFileRef
	// Computer Use block (desktop screenshot thumbnail + click marker + target app)
	ImagePNG    []byte  `json:"-"`
	ImageWidth  int
	ImageHeight int
	LogicalW    float64
	LogicalH    float64
	ClickX      float64
	ClickY      float64
	HasClick    bool
	AppName     string
	// Subagent progress card metadata (Claude Code–style child agent dispatch)
	SubagentID        string
	SubagentType      string
	ChildThreadID     string
	SubagentSteps     int
	SubagentTools     int
	SubagentStatus    string // "running" | "done" | "failed" | "canceled"
	SubagentTokensIn  int64
	SubagentTokensOut int64
	// Inline generated media gallery (e.g. character turnaround sheets, scene concepts, shot keyframes)
	MediaImages []agent.ContextRef
}

type PlanStep struct {
	Text   string
	Status string // "done" | "active" | "todo"
}

type AttemptItem struct {
	Letter   string
	Idea     string
	Model    string
	Worktree string
	Status   string // "pass" | "running" | "fail"
	Added    int
	Removed  int
	ThreadID string
}

type ChangeFileRef struct {
	Path    string
	Added   int
	Removed int
}

// ThreadMessage is a user bubble, origin banner, or agent turn in a Thread.
type ThreadMessage struct {
	ID          string
	Role        string // "user" | "agent" | "origin"
	Text        string
	Contexts    []agent.ContextRef
	Provider    string
	Model       string
	Meta        string
	StartedAt   time.Time `json:"-"`
	DurationSec float64
	TokensIn    int64
	TokensOut   int64
	CopiedAt      time.Time    `json:"-"`
	GroupExpanded map[int]bool `json:"-"`
	Blocks        []MessageBlock
}

// QueuedPrompt holds a follow-up user message queued while a thread is actively processing a turn (Claude-style queue).
type QueuedPrompt struct {
	ID        string
	Text      string
	Contexts  []agent.ContextRef
	CreatedAt time.Time
}

var idSeq atomic.Uint64

func nextID(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UnixNano(), idSeq.Add(1))
}

// Thread models an Agent conversation thread (F-TH-01~16).
type Thread struct {
	ID            string
	Project       string
	Title         string
	Status        string // "running" | "approval" | "done" | "idle" | "queued" | "failed"
	RunningStage  string // live streaming phase label (e.g. "深度思考中…", "正在生成回复…")
	RunningFocus  string // high-level current focus from update_focus / update_plan.focus
	Provider      string
	Model         string
	Effort        string
	Perm          policy.Mode
	Env           string // "local" | "worktree" | "cloud"
	Workspace     workspace.ID
	Branch        string
	TimeLabel     string
	Added         int
	Removed       int
	TokensIn      int64
	TokensOut     int64
	CostUSD       float64
	CLISessionID       string // captured session/thread ID for CLI --resume continuation
	CLISessionProvider string // provider ID that owns CLISessionID (prevents cross-CLI resume mismatch)
	CLISessionMsgCount int    // len(Messages) when CLISessionID last finished (detects out-of-band workflow/subagent turns)
	LastPrompt         string
	LastError     string
	Pinned        bool
	Unread        bool
	Archived      bool
	ReadOnly      bool
	ParentID      string
	SubagentID    string
	SubagentType  string
	AttemptTag    string
	From          string
	Attached      []workspace.AttachedRef
	Messages          []ThreadMessage
	QueuedPrompts     []QueuedPrompt     `json:"-"`
	ScrollToBottomSeq uint64             `json:"-"`
	ActiveSession     agent.Session      `json:"-"`
	CancelTurn    context.CancelFunc `json:"-"`
	RunSeq        uint64             `json:"-"`
	TurnEdited    []ChangeFileRef    `json:"-"`
}

// ReviewComment is an inline code review comment on a diff line (F-CH-03).
type ReviewComment struct {
	ID     string
	File   string
	Line   int
	Author string // "你" | "Omni Agent"
	IsAI   bool
	Text   string
}

// DiffFile models an uncommitted change in the Changes tool window (F-CH-01~12).
type DiffFile struct {
	Path         string
	Status       string // "M" | "A" | "D"
	Added        int
	Removed      int
	Staged       bool
	Untracked    bool
	RepoName     string
	RepoRelPath  string
	RepoRoot     string
	RepoBranch   string
	RepoColor    string
	RepoFilePath string
	ThreadID     string
	AgentMade    bool
	OldText      string
	NewText      string
	Collapsed    bool
	DiffLoaded   bool
	DiffState    *editor.DiffState
}

// WorkspaceGitSnapshot caches a workspace's Git metadata in memory so project/thread switching
// restores branches, commits, and changes instantaneously (<0.1ms) without blocking the UI thread.
type WorkspaceGitSnapshot struct {
	WorkspaceID workspace.ID
	Dir         string
	RepoRoots   []string
	Repos       []GitRepoInfo
	Branch      string
	Local       []gitx.BranchInfo
	Remote      []gitx.BranchInfo
	Tags        []string
	Stashes     []gitx.StashEntry
	Commits     []gitx.Commit
	Diffs       []*DiffFile
	UpdatedAt   time.Time
}

// DebugFrame & DebugVar model the Debug tool window (F-DB-01~07).
type DebugFrame struct {
	ID   int
	Func string
	File string
	Line int
	Lib  bool
}

type DebugVar struct {
	Name     string
	Type     string
	Value    string
	Changed  bool
	Expanded bool
	Children []DebugVar
}

// TestCaseResult represents one parsed test case inside a RunSession (IDEA Test Runner tree).
type TestCaseResult struct {
	Name       string
	Status     string // "running" | "pass" | "fail" | "skip"
	DurationMs int64
	Output     []TermLine
}

// RunSession models one live or completed IDEA Run tool window tab.
type RunSession struct {
	ID           string
	ProjectID    string
	ProjectName  string
	ConfigID     string
	ConfigName   string
	ConfigType   string
	CommandLine  string
	WorkDir      string
	Target       string
	Running      bool
	ExitCode     int
	HasExit      bool
	DurationMs   int64
	StartedAt    time.Time
	Lines        []TermLine
	Tests        []TestCaseResult
	SelTestIdx   int // -1 = all output
	SoftWrap     bool
	FilterFailed bool
	Cancel       context.CancelFunc
}

// DebugSession models one IDEA Debug tool window tab with real process output, frames, variables, and breakpoints.
type DebugSession struct {
	ID          string
	ProjectID   string
	ProjectName string
	ConfigID    string
	ConfigName  string
	ConfigType  string
	Engine      string // "Delve (dlv)" | "Node Inspector" | "debugpy" | "JDWP"
	CommandLine string
	WorkDir     string
	Active      bool
	Running     bool
	Paused      bool
	File        string
	Line        int
	Goroutine   string
	Frames      []DebugFrame
	SelFrame    int
	Vars        []DebugVar
	Console     []TermLine
	ExitCode    int
	HasExit     bool
	DurationMs  int64
	StartedAt   time.Time
	Cancel      context.CancelFunc
}

// DBSource, DBTable, DBResult model the Database tool window (F-DS-01~10).
// DBQueryHistoryItem records one executed SQL/Redis query for DataGrip-style history recall.
type DBQueryHistoryItem struct {
	SQL        string
	Time       string
	Rows       int
	DurationMs int
	OK         bool
	ErrMsg     string
}

type DBSource struct {
	ID              string
	Name            string
	Badge           string // "PG" | "My" | "Rd" | "CH" | "SQ"
	Color           string
	Dialect         db.Dialect
	Host            string // display host:port or file path
	Port            string
	User            string
	Database        string
	Databases       []string // discovered / available databases on this server
	ActiveSchema    string   // currently selected schema for SQL execution context
	Env             string   // "prod" | "staging" | "local"
	Access          db.AccessLevel
	Policy          string
	Connected       bool
	Expanded        bool
	OpenTab         bool
	SQLText         string
	SQLEditor       *editor.State `json:"-"`
	SQLEditorSync   string        `json:"-"`
	SQLDiagVer      uint64        `json:"-"`
	SQLDiagErrCnt   int           `json:"-"`
	NLQuery         string
	ShowNLBar       bool
	RowLimit        int // default 100
	ResultTab       string // "data" | "ddl" | "history"
	ResultFilter    string
	SelectedTable   string
	SelectedCellCol string
	SelectedCellVal string
	SelectedCellRow int
	ExplorerClosed  bool
	EditorTall      bool
	SQLHistory      []DBQueryHistoryItem
	Result          DBResult
	StatusMsg       string
	Schemas         []DBSchema
}

type DBSchema struct {
	Name           string
	Expanded       bool
	Tables         []string
	Columns        map[string][]DBColumn // tableName -> introspected columns
	ExpandedTables map[string]bool       // tableName -> expanded in DataGrip tree
}

type DBColumn struct {
	Name     string
	Type     string
	IsJSON   bool
	Nullable bool
	IsPK     bool
}

type DBResult struct {
	Columns    []DBColumn
	Rows       [][]any
	DurationMs int
	ReadOnly   bool
}

// SSHHostGroup, SSHHost, SFTPEntry, PortForward model the SSH/SFTP tool window (F-SH-01~13).
type SSHHost struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Addr         string        `json:"addr"`
	Port         int           `json:"port,omitempty"`
	User         string        `json:"user"`
	Group        string        `json:"group"`
	Color        string        `json:"color,omitempty"`
	AuthType     string        `json:"authType,omitempty"` // "password" | "key" | "agent"
	KeyMode      string        `json:"keyMode,omitempty"`  // "file" | "text"
	KeyPath      string        `json:"keyPath,omitempty"`
	Prod         bool          `json:"prod,omitempty"`
	Policy       string        `json:"policy,omitempty"`
	JumpEnabled  bool          `json:"jumpEnabled,omitempty"`
	JumpHostID   string        `json:"jumpHostId,omitempty"`
	JumpHost     string        `json:"jumpHost,omitempty"`
	JumpPort     int           `json:"jumpPort,omitempty"`
	JumpUser     string        `json:"jumpUser,omitempty"`
	JumpAuthType string        `json:"jumpAuthType,omitempty"` // "agent" | "password" | "key"
	JumpKeyPath  string        `json:"jumpKeyPath,omitempty"`
	ProxyType    string        `json:"proxyType,omitempty"` // "" | "direct" | "socks5" | "http"
	ProxyHost    string        `json:"proxyHost,omitempty"`
	ProxyPort    int           `json:"proxyPort,omitempty"`
	ProxyUser    string        `json:"proxyUser,omitempty"`
	InitPath     string        `json:"initPath,omitempty"`
	Charset      string        `json:"charset,omitempty"`
	KeepAliveSec int           `json:"keepAliveSec,omitempty"`
	TimeoutSec   int           `json:"timeoutSec,omitempty"`
	StartupCmd   string        `json:"startupCmd,omitempty"`
	Notes        string        `json:"notes,omitempty"`
	Connected    bool          `json:"-"`
	DiskFree     string        `json:"-"`
	TermLines    []TermLine    `json:"-"`
	Forwards     []PortForward `json:"forwards,omitempty"`
}

type PortForward struct {
	Kind   string // "L" | "R"
	Local  string
	Remote string
	Active bool
}

type SFTPEntry struct {
	Name     string
	IsDir    bool
	IsLink   bool
	Target   string
	Size     int64
	ModTime  string
	Octal    int
	Owner    string
	Content  string // preview content
	Binary   bool
	NoAccess bool
}

// TermLine, TermBlock & TermSession model the IDEA-style Terminal tool window (F-TM-01/02).
type TermLine struct {
	Kind string // "" | "dim" | "cmd" | "ok" | "warn" | "err"
	Text string
}

type TermBlock struct {
	ID         string
	Cwd        string
	Branch     string
	Command    string
	Output     []TermLine
	ExitCode   int
	DurationMs int64
	Running    bool
	StartedAt  time.Time
}

type TermSession struct {
	ID          string
	Title       string
	User        string
	Host        string
	LoginLine   string
	Cwd         string
	PrevCwd     string
	Branch      string
	NoInput     bool
	Lines       []TermLine
	Blocks      []TermBlock
	History     []string
	HistIdx     int // len(History) means editing fresh draft
	HistDraft   string
	Input       string
	Running     bool
	LastExit    int
	FocusPrompt bool
	ScrollEnd   bool
	Cancel      context.CancelFunc
}

// AutomationRunRecord captures one historical execution of a scheduled automation (timestamp, status, duration, session & thread link).
type AutomationRunRecord struct {
	ID         string `json:"id"`
	StartedAt  string `json:"startedAt"`  // "2006-01-02 15:04:05"
	FinishedAt string `json:"finishedAt"` // "2006-01-02 15:04:05"
	DurationMs int64  `json:"durationMs"`
	Status     string `json:"status"`  // "ok" | "error" | "running"
	Trigger    string `json:"trigger"` // "manual" | "cron"
	NewSession bool   `json:"newSession"`
	ThreadID   string `json:"threadId,omitempty"`
	WorkflowID string `json:"workflowId,omitempty"`
	OutputDir  string `json:"outputDir,omitempty"`
	ReportPath string `json:"reportPath,omitempty"`
	VideoPath  string `json:"videoPath,omitempty"`
	Summary    string `json:"summary"`
	Error      string `json:"error,omitempty"`
}

// Automation, Trigger, BotIntegration, InboxItem model Automations (F-AU/TR/IB).
type Automation struct {
	ID               string                `json:"id"`
	Name             string                `json:"name"`
	Projects         []string              `json:"projects,omitempty"`
	Desc             string                `json:"desc"`
	Mode             string                `json:"mode"` // "workflow" | "prompt"
	WorkflowID       string                `json:"workflowId,omitempty"`
	WorkflowName     string                `json:"workflowName,omitempty"`
	Human            string                `json:"human"`
	Cron             string                `json:"cron"`
	Provider         string                `json:"provider"`
	Model            string                `json:"model"`
	Env              string                `json:"env"`
	Out              string                `json:"out"`
	NewSession       bool                  `json:"newSession"` // true = 每次执行新建独立会话; false = 复用固定会话
	ReusableThreadID string                `json:"reusableThreadId,omitempty"`
	Enabled          bool                  `json:"enabled"`
	LastOK           bool                  `json:"lastOk"`
	LastText         string                `json:"lastText"`
	NextText         string                `json:"nextText"`
	RunHistory       []AutomationRunRecord `json:"runHistory,omitempty"`
	HistoryExpanded  bool                  `json:"-"`
}

type Trigger struct {
	ID       string
	Name     string
	Icon     string
	When     string
	Then     string
	Provider string
	Model    string
	Webhook  string
	Enabled  bool
}

type BotIntegration struct {
	ID        string
	Name      string
	Color     string
	Status    string
	Connected bool
}

type InboxItem struct {
	ID         string
	Title      string
	Source     string
	Time       string
	OK         bool
	Unread     bool
	ThreadID   string
	WorkflowID string
}

// Skill, VSCodeExt, MCPServer model Agent Skills & MCP Servers (F-EX-01~05).
type Skill struct {
	ID           string
	Name         string
	Desc         string
	Category     string
	Author       string
	Version      string
	MarketID     string
	Scope        string
	Source       string
	Instructions string
	Enabled      bool
}

// SkillMarketSource describes a built-in or user-added Skills Marketplace registry.
type SkillMarketSource struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // "builtin" | "url" | "github" | "local"
	URL         string `json:"url"`  // HTTP JSON URL, GitHub owner/repo, or local dir/file
	Description string `json:"description,omitempty"`
	Builtin     bool   `json:"builtin,omitempty"`
	Enabled     bool   `json:"enabled"`
	HasToken    bool   `json:"has_token,omitempty"`
	SkillCount  int    `json:"skill_count,omitempty"`
	LastSynced  string `json:"last_synced,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

// MarketSkill is an installable Agent Skill entry offered by a Skills Marketplace.
type MarketSkill struct {
	ID           string   `json:"id"`
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Desc         string   `json:"description"`
	Category     string   `json:"category"`
	Author       string   `json:"author"`
	Version      string   `json:"version"`
	MarketID     string   `json:"market_id"`
	MarketName   string   `json:"market_name"`
	Icon         string   `json:"icon,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Downloads    string   `json:"downloads,omitempty"`
	Homepage     string   `json:"homepage,omitempty"`
	Instructions string   `json:"instructions"`
	SourceURL    string   `json:"source_url,omitempty"`
}

type VSCodeExt struct {
	ID        string
	Name      string
	Publisher string
	Abbr      string
	Color     string
	Desc      string
	Downloads string
	Rating    string
	Verified  bool
	Installed bool
	Enabled   bool
	Compat    string // "full" | "partial" | "webview"
	CompatMsg string
	Contribs  []string
	Lang      string
}

type MCPServer struct {
	ID        string
	Name      string
	Transport string // "stdio" | "HTTP" | "SSE"
	Command   string
	Args      string
	URL       string
	EnvText   string
	Headers   string
	Tools     int
	ToolNames []string
	Scope     string
	Status    string // "connected" | "auth" | "stopped" | "error"
	StatusMsg string
	Enabled   bool
}

// FindTab represents one result tab in the Find tool window (F-NV-09~11).
type FindTab struct {
	ID        string
	ProjectID string
	Symbol    string
	SubNote   string
	Usages    []nav.Usage
	SelIdx    int
}

// Toast is a transient bottom-right notification.
type Toast struct {
	ID      int
	Message string
	Kind    string // "info" | "ok" | "warn" | "err"
	Until   time.Time
}

// ContextMenuItem defines one menu entry (supports nested submenus & danger styling).
type ContextMenuItem struct {
	Sep      bool
	Header   string
	Icon     string
	Label    string
	Hint     string
	Kbd      string
	Accent   bool
	Danger   bool
	Disabled bool
	Checked  bool
	OnClick  func()
}

// ModalKind enumerates active overlays in z-order.
type ModalKind string

const (
	ModalNone          ModalKind = ""
	ModalSearchEvery   ModalKind = "se"
	ModalSwitcher      ModalKind = "switcher"
	ModalCheatsheet    ModalKind = "cheat"
	ModalSettings      ModalKind = "settings"
	ModalRunCfg        ModalKind = "runcfg"
	ModalRunMenu       ModalKind = "runmenu"
	ModalJSONViewer    ModalKind = "jsonview"
	ModalHTTPEnvMgr     ModalKind = "httpenv"
	ModalHTTPEnvPicker  ModalKind = "httpenvpicker"
	ModalHTTPFilePicker ModalKind = "httpfilepicker"
	ModalBranchPopup   ModalKind = "branch"
	ModalProjectMenu   ModalKind = "project"
	ModalLayoutMenu    ModalKind = "layout"
	ModalAgentMenu     ModalKind = "agent_picker"
	ModalModelMenu     ModalKind = "model"
	ModalPermMenu      ModalKind = "perm"
	ModalEffortMenu    ModalKind = "effort"
	ModalNewAutomation ModalKind = "newauto"
	ModalNewDBSource   ModalKind = "newdb"
	ModalCheckoutConf  ModalKind = "checkout"
	ModalReviewComment ModalKind = "reviewcmt"
	ModalConfirmProd   ModalKind = "confirmprod"
	ModalSFTPPreview   ModalKind = "sftppreview"
	ModalSFTPChmod     ModalKind = "sftpchmod"
	ModalNotifications ModalKind = "notifications"
	ModalWSResources   ModalKind = "wsres"
	ModalContextMenu   ModalKind = "ctxmenu"
	ModalSettingsJSON  ModalKind = "settingsjson"
	ModalWriteGuard    ModalKind = "writeguard"
	ModalParallel      ModalKind = "parallel"
	ModalAttachWS      ModalKind = "attachws"
	ModalQuickDef      ModalKind = "quickdef"
	ModalShowUsages    ModalKind = "showusages"
	ModalChooseImpl    ModalKind = "chooseimpl"
	ModalFileStructure ModalKind = "filestructure"
	ModalIntentions    ModalKind = "intentions"
	ModalBlameCard     ModalKind = "blamecard"
	ModalEvalExpr      ModalKind = "evalexpr"
	ModalRunCfgEnv     ModalKind = "runcfgenv"
	ModalSFTPMkdir     ModalKind = "sftpmkdir"
	ModalSFTPRename    ModalKind = "sftprename"
	ModalNewHTTPFile   ModalKind = "newhttpfile"
	ModalOpenProject   ModalKind = "openproject"
	ModalNewBranch     ModalKind = "newbranch"
	ModalRenameBranch  ModalKind = "renamebranch"
	ModalStash         ModalKind = "stash"
	ModalGitReset      ModalKind = "gitreset"
	ModalGitUpdate     ModalKind = "gitupdate"
	ModalGitPush       ModalKind = "gitpush"
	ModalGoToLine      ModalKind = "gotoline"
	ModalNavChooser    ModalKind = "navchooser"
	ModalAddSkill       ModalKind = "addskill"
	ModalAddSkillMarket ModalKind = "addskillmarket"
	ModalSkillPreview   ModalKind = "skillpreview"
	ModalAddMCP         ModalKind = "addmcp"
	ModalFileOp         ModalKind = "fileop"
	ModalNewSSHHost     ModalKind = "newsshhost"
	ModalImagePreview   ModalKind = "imgpreview"
)

// ExternalFile caches read-only SDK / dependency source files opened via code navigation
// (Go stdlib/modules, Java JDK src.zip, Maven sources/javap stubs, node_modules).
type ExternalFile struct {
	Path    string
	Badge   string
	Kind    string
	Content string
}

// NavTarget describes one resolved code navigation target (definition, implementation, type, or super).
type NavTarget struct {
	Name        string
	Kind        string
	Receiver    string
	Signature   string
	File        string
	Line        int
	Col         int
	Pkg         string
	IsTest      bool
	Excerpt     string
	SourceKind  string
	SourceBadge string
	ReadOnly    bool
	Content     string
}

// AppState is the single source of truth for Omni (§4.4).
type AppState struct {
	mu sync.Mutex

	Layout   dock.Layout
	Policy   *policy.Policy
	Vault    *secrets.Vault
	Locks    *workspace.WriteLocks
	Changes  *editorx.ChangeTracker
	Settings *settings.Session

	// Navigation & active selections
	Locale       string // "zh-CN" | "en"
	View         string // "thread" | "newthread" | "automations" | "workflows" | "extensions"
	ProjectID    string
	ThreadID     string
	Win           workspace.WindowState
	IDEBeforeWf   bool
	NavReturnView string
	KeymapScheme  string // "mac" | "win"

	// Core collections
	Projects    []*Project
	Workspaces  map[workspace.ID]*workspace.Workspace
	Providers   []*Provider
	Threads     []*Thread
	ExpandedProjs map[string]bool

	// Composer state
	DraftText     string
	DraftCtx      []agent.ContextRef
	ActiveProv            string
	ActiveModel           string
	ProvLastModel         map[string]string
	AgentPrefsLoaded      bool `json:"-"`
	WfCostCapDraft        string `json:"-"`
	WfCostCapWfID         string `json:"-"`
	ModelFilter           string
	LaunchInteractiveTerm func(cmd string) error                            `json:"-"`
	ProbeCLIModelsFunc    func(provID, binPath string) ([]agent.ModelInfo, error) `json:"-"`
	ActiveEffort          string
	ActivePerm    policy.Mode
	PlanMode      bool // Claude/Codex Plan mode (plan first before editing)
	ActiveEnv     string // "local" | "worktree" | "cloud"
	SuggestOpen          string // "" | "@" | "#" | "/"
	SuggestIdx           int
	SuggestDismissedText       string             // keeps Esc-dismissed popup closed until DraftText changes
	ComposerFocus              bool               // request focus return to composer textarea on next frame
	PendingClipboardImagePaste       bool
	PendingSilentClipboardImagePaste bool
	ChatSuggestDismissedKey          string               // triggers one-shot clipboard image paste from '+' attach menu
	ImagePreviewList           []agent.ContextRef // image attachments shown in full-screen ModalImagePreview
	ImagePreviewIdx            int                // active image index in ModalImagePreview

	// Editor runtime state (cached per project:file)
	EditorStates          map[string]*editor.State
	EditorTreeOpen        bool
	EditorCodeCollapsed   bool
	EditorLastSubPane     string // "" | "tree" | "code"
	EditorTreeW           float32
	MDViewMode            string // "preview" | "source" | "split" (default "preview")
	MDOutlineOpen         bool
	MDSplitW              float32
	MDOutlineCacheKey     string      `json:"-"`
	MDOutlineCache        []MDHeading `json:"-"`
	MDActiveHeading       int
	MDScrollTargetOrdinal int
	TreeLocatedFile      string
	FileTreeExcluded     []string
	FileTreeShowExcluded bool
	FileTreeFilterOpen   bool
	FileTreeNewExclude   string
	FileTreeJavaPkgMode  string // "auto" | "compact" | "flat" | "dir"
	AgentBannerDismissed map[string]bool
	BlameOn       bool
	BlameScope    string // "cur" | "all"
	BlameAuthor   bool
	BlameDate     bool
	BlameSummary  bool
	BlameHash     bool
	BlameDateFmt  string // "rel" | "abs"
	BlameAgent    bool
	BlameCardLine int // 0 if closed

	// Changes tool state
	Diffs                []*DiffFile
	DiffsByWS            map[workspace.ID][]*DiffFile
	DiffSelected         string
	ChangesTreeMode        string // "repo" | "dir" | "module" | "status" | "changelist" | "flat"
	ChangesTreeW           float32
	ChangesThreadFilter    string
	ChangesCollapsedDirs   map[string]bool
	ChangesUnversionedOpen bool
	ChangesTreeCacheKey    string               `json:"-"`
	ChangesTreeCache       []*CompactedTreeNode `json:"-"`
	ReviewComments         []ReviewComment
	CommitMsg            string
	PreCommitTest        bool
	PreCommitAI          bool

	// Workspace collaboration, Nav, Blame, LangPacks, Debug Eval, SFTP/HTTP modals
	WSBack        WorkspaceBackNotice
	WriteGuard    WriteGuardPrompt
	Parallel      ParallelPrompt
	LangPacks     []*LangPackItem
	CustomAPI     CustomAPIDraft
	SFTPModal     SFTPModalState
	SFTPPathEdit  bool
	SFTPPathDraft string
	DebugEvalExpr   string
	DebugEvalResult string
	NewWatchExpr    string
	NewHTTPFileName string
	HTTPNewVarName  string
	HTTPNewVarVal   string
	HTTPNewVarSec   bool
	NavPopupSymbol  string
	BlameCardHash   string
	ForeignFileWS   workspace.ID
	RunCfgEnvNewK   string
	RunCfgEnvNewV   string
	RunCfgEnvNewSec bool

	// Git tool state
	ActiveGitRepo       string // RelPath of focused repo in multi-repo mode ("" = primary / all)
	GitRepoFilter       string // "" = all repos, or RelPath of one sub-repo in Git Log
	GitCommits          []gitx.Commit
	GitSelHash          string
	GitFilterText       string
	GitFilterRegex      bool
	GitFilterCase       bool
	GitFilterUser       string
	GitFilterDate       string // "" | "today" | "7d" | "30d"
	GitFilterPath       string
	GitBranchFilter     string // "" = all branches, "HEAD" = current, or branch name
	GitOnlyAgent        bool
	GitOnlyStarred      bool
	GitCompareTitle     string
	GitCompareDiff      string
	GitTreeOpen         bool
	GitDetailOpen       bool
	GitBranchesW        float32
	GitLogPct           float32
	GitDetailVPct       float32
	GitLocal            []gitx.BranchInfo
	GitRemote           []gitx.BranchInfo
	GitTags             []string
	GitStashes          []gitx.StashEntry
	BranchSearch        string
	BranchGroupByPrefix bool
	BranchShowRecent    bool
	BranchShowTags      bool
	BranchCollapsed     map[string]bool
	BranchSubTarget     string
	BranchSubIsRemote   bool
	CheckoutBranch      string
	CheckoutChoice      string // "smart" | "wt" | "force"
	NewBranchName       string
	NewBranchBase       string
	NewBranchCheckout   bool
	NewBranchWorktree   bool
	RenameBranchFrom    string
	RenameBranchTo      string
	StashDraftMsg       string
	ResetTargetHash     string
	ResetMode           string // "soft" | "mixed" | "hard"
	GitUpdateRebase     bool
	GitPushForce        bool
	GitPushUpstream     string
	GitPushCommits      []gitx.Commit
	ProjectMenuQuery    string
	OpenProjTab         string // "git" | "local"
	CloneVCSHost        string // "url" | "github" | "gitlab"
	CloneURL            string
	CloneBaseDir        string
	CloneRunning        bool
	CloneError          string
	PickDirectory       func(title, defaultPath string, onPicked func(dir string))
	PickFile            func(title, defaultPath string, onPicked func(path string))
	PickImages          func(title, defaultPath string, onPicked func(paths []string))
	RunOnUI             func(fn func())

	// Debug tool state
	DebugActive          bool
	DebugPaused          bool
	DebugLine            int
	DebugFile            string
	DebugEngine          string
	DebugTopTab          string // "debugger" | "console"
	DebugFramesPct       float32
	DebugShowBreakpoints bool
	DebugMuted           bool
	DebugSubTab          string // "vars" | "watch" | "console"
	DebugLayout          string // "auto" | "h" | "v"
	DebugSrcMode         string // "auto" | "show" | "hide"
	DebugWatchPane       bool
	DebugConsolePane     bool
	DebugFrames          []DebugFrame
	DebugSelFrame        int
	DebugVars            []DebugVar
	DebugWatches         []string
	DebugConsole         []string
	DebugSessions        []*DebugSession
	DebugActiveID        string

	// Run tool state (IDEA Run Tool Window, ⌘4)
	RunSessions  []*RunSession
	RunActiveID  string
	RunTestTreeW float32

	// Database tool state
	DBSources     []*DBSource
	DBActiveID    string
	DBFilter      string
	DBEditID      string
	DBSQLText     string
	DBNLQuery     string
	DBResult      DBResult
	DBRawJSON     bool

	// JSON Viewer modal state
	JVTitle     string
	JVCol       string
	JVDialect   db.Dialect
	JVRowIdx    int
	JVMode      string // "tree" | "table" | "text"
	JVSearch    string
	JVRawJSON   string
	JVExpanded  map[string]bool
	JVParsedStr map[string]bool
	JVSelected  []db.Seg
	JVSelType   db.JSONType
	JVSelVal    any
	JVDrillPath []db.Seg

	// SSH & SFTP tool state
	SSHHosts      []*SSHHost
	SSHActiveID   string
	SSHSearch     string
	SSHTab        string // "term" | "sftp" | "fwd"
	SSHTermInput  string
	SFTPPath      string
	SFTPHistory   []string
	SFTPHistIdx   int
	SFTPFilter    string
	SFTPShowHidden bool
	SFTPSortCol   string
	SFTPSortAsc   bool
	SFTPSelected  map[string]bool
	SFTPFS        map[string][]SFTPEntry
	SFTPTxQueue   *sshx.Queue
	SFTPTxOpen    bool
	SFTPPreview   *SFTPEntry
	SFTPChmodItem *SFTPEntry
	SFTPChmodOct  string

	// HexHub-style manual SSH server creation / edit modal draft
	SSHEditID           string
	SSHDraftTab         string // "general" | "jump" | "advanced"
	NewSSHName          string
	NewSSHGroup         string
	NewSSHColor         string
	NewSSHHost          string
	NewSSHPort          string
	NewSSHUser          string
	NewSSHAuthType      string // "password" | "key" | "agent"
	NewSSHPassword      string
	NewSSHKeyMode       string // "file" | "text"
	NewSSHKeyPath       string
	NewSSHKeyText       string
	NewSSHKeyPassphrase string
	NewSSHProd          bool
	NewSSHPolicy        string
	NewSSHJumpEnabled   bool
	NewSSHJumpHostID    string
	NewSSHJumpHost      string
	NewSSHJumpPort      string
	NewSSHJumpUser      string
	NewSSHJumpAuthType  string // "agent" | "password" | "key"
	NewSSHJumpPassword  string
	NewSSHJumpKeyPath   string
	NewSSHProxyType     string // "direct" | "socks5" | "http"
	NewSSHProxyHost     string
	NewSSHProxyPort     string
	NewSSHProxyUser     string
	NewSSHProxyPass     string
	NewSSHInitPath      string
	NewSSHCharset       string
	NewSSHKeepAlive     string
	NewSSHTimeout       string
	NewSSHStartupCmd    string
	NewSSHNotes         string
	NewSSHTestOK        bool
	NewSSHTestMsg       string
	ProdConfirmTitle string
	ProdConfirmDesc  string
	ProdConfirmFn    func()

	// HTTP tool state
	HTTPFiles      []string
	HTTPActiveFile string
	HTTPTreeOpen   bool
	HTTPTreeMode   string // "dir" | "file"
	HTTPFilter     string
	HTTPEnvs       []httpc.Environment
	HTTPActiveEnv  string
	HTTPSharedVars map[string]httpc.VarValue
	HTTPRuntime    map[string]string
	HTTPRuntimeSrc map[string]string
	HTTPResponses  map[string]*httpc.Response
	HTTPReqStatus  map[string]int
	HTTPRespTab         string // "body" | "headers" | "req" | "timeline"
	HTTPActiveReqIdx    int
	HTTPMissingVars     []string
	HTTPMissingProducer string
	HTTPMissingProdIdx  int
	HTTPEnvMgrTab       string // env name | "$shared" | "$file" | "$runtime"
	HTTPEnvMgrJSON bool

	// Find tool state
	FindTabs          []FindTab
	FindActiveTab     int
	FindScope         string // "all" | "prod" | "test"
	FindGroupKind     bool
	FindGroupDir      bool
	FindShowTests     bool
	FindShowComments  bool
	FindShowPreview   bool
	FindAutoScroll    bool
	FindPreviewPct    float32
	FindCollapsedGrps map[string]bool
	FindLastClickIdx  int
	FindLastClickAt   time.Time
	FindPreviewEd     *editor.State
	FindPreviewKey    string
	UsagePopupSearch  string

	// Editor Cmd+Hover & IDEA/GoLand navigation state
	ExternalFiles    map[string]ExternalFile
	EditorCaretX     float32
	EditorCaretY     float32
	EditorCaretValid bool
	EditorCodeLeftX  float32
	GutterNavKey     string
	FileRunnablesKey string
	FileRunnables    []runcfg.RunnableEntry `json:"-"`
	GutterNavMarkers []nav.GutterNavMarker
	DiagCacheKey         string
	DiagErrCount         int
	DiagWarnCount        int
	DiagFirstOffset      int
	SigHintCacheKey      string
	SigHintActive        bool
	SigHint              nav.SignatureHint
	TriggerCompNextFrame bool
	CmdHoverActive   bool
	CmdHoverFile     string
	CmdHoverStart    int
	CmdHoverEnd      int
	CmdHoverSymbol   string
	CmdHoverSig      string
	CmdHoverTarget   string
	CmdHoverBadge    string
	CmdHoverMode     string // "decl" | "impl" | "type"
	CmdHoverImplCnt  int
	CmdHoverIsDecl   bool

	// Terminal tool state
	TermSessions  []*TermSession
	TermActiveID  string

	// Automations, Workflows, Extensions
	AutoTab      string // "sched" | "trig" | "inbox"
	Automations  []*Automation
	Triggers     []*Trigger
	Bots         []*BotIntegration
	Inbox        []*InboxItem
	Workflows       []*workflow.Workflow
	ActiveWfID      string
	WfSelectedID    string
	WfSelectedEdge  int // -1 when no edge selected
	WfConnectFrom   string
	WfConnectBranch string
	WfConnectCurX   float32
	WfConnectCurY   float32
	WfSnapGrid      bool
	WfZoom          float32
	WfPanX          float32
	WfPanY          float32
	WfPaletteOpen   bool
	WfInspectorOpen bool
	WfLogOpen       bool
	WfLogs           []string
	WfRunning        bool
	WfLastRunDir         string
	WfLastReportPath     string
	WfLastVideoPath      string
	WfLastDraftDir       string
	WfLastCheckpointPath string
	WfLastThreadID       string
	WfCancel             context.CancelFunc `json:"-"`
	WfShowHub        bool
	WfReturnView     string
	WfGalleryOpen    bool
	WfGalleryCat     string // "" | "aigc" | "dev" | "research"
	WfGalleryQuery   string
	// Workflow Studio v2 state
	WfInspectorTab        string                                                // "config" | "io" | "copilot"
	WfRunModalOpen        bool                                                  `json:"-"`
	WfRunModalNodeID      string                                                `json:"-"` // empty = full run; non-empty = single node test
	WfLastRunInputs       map[string]map[string]string                          `json:"-"` // wfID -> varName -> text value
	WfNodeSnapshots       map[string]map[string][]workflow.NodeRunSnapshot      `json:"-"` // wfID -> nodeID -> ordered iter snapshots
	WfSelectedSnapIter    map[string]int                                        `json:"-"` // nodeID -> selected iter index (0-based)
	WfLoopEdgeStatus      map[string]string                                     `json:"-"` // "from->to" -> live loop badge text
	WfUndoStacks          map[string]*workflow.WorkflowUndoStack                `json:"-"`
	WfCopilotMessages     map[string][]WfCopilotMsg                             `json:"-"`
	WfCopilotInput        string                                                `json:"-"`
	WfCopilotHubInput     string                                                `json:"-"`
	WfCopilotBusy         bool                                                  `json:"-"`
	WfCopilotPreviewMode  bool                                                  `json:"-"`
	WfCopilotPendingPatch *workflow.WorkflowPatch                               `json:"-"`
	WfHighlightNodes      map[string]time.Time                                  `json:"-"`
	WfVarPickerOpen       bool                                                  `json:"-"`
	WfVarPickerTarget     string                                                `json:"-"` // target field key for inserting {{var}}
	WfRevision            uint64                                                `json:"-"`
	WfCachedValRev        uint64                                                `json:"-"`
	WfCachedValWfID       string                                                `json:"-"`
	WfCachedValidation    []workflow.ValidationIssue                            `json:"-"`
	WfCachedVarRev        uint64                                                `json:"-"`
	WfCachedVarKey        string                                                `json:"-"`
	WfCachedVars          []workflow.VarGroup                                   `json:"-"`
	WfRunsMu              sync.Mutex                                            `json:"-"`
	WfActiveRuns          map[string]context.CancelFunc                         `json:"-"`
	WfHumanGates          map[string]chan WfHumanDecision                       `json:"-"`
	WfPendingHuman        *WfPendingHumanGate                                   `json:"-"`
	WfPendingGates        map[string]*WfPendingHumanGate                        `json:"-"`
	WfTestHTTPClient      *http.Client                                          `json:"-"`
	AccountStore          *accounts.Store                                       `json:"-"`
	BrowserBackend        browser.Backend                                       `json:"-"`
	wfSaveMu              sync.Mutex                                            `json:"-"`
	wfSaveTimer           *time.Timer                                           `json:"-"`
	ExtTab             string // "market" | "skills" | "mcp" | "subagents"
	ExtSearch          string
	ExtSelID           string
	Skills             []*Skill
	SkillMarkets       []*SkillMarketSource
	MarketSkills       []*MarketSkill
	MarketFilterSource string // "" = all, or SkillMarketSource.ID
	MarketFilterCat    string // "" = all, or category name
	MarketInstallScope string // "全局" | "项目"
	MarketPreviewSkill *MarketSkill
	Extensions         []*VSCodeExt
	MCPServers         []*MCPServer

	// Run Configs & per-project active session tracking
	RunConfigs        []runcfg.RunConfig
	ActiveRunID       string
	ActiveRunByProj   map[string]string
	RunActiveByProj   map[string]string
	DebugActiveByProj map[string]string
	RunningProc       bool
	RunCfgDraft    []runcfg.RunConfig
	RunCfgSelID    string
	RunCfgTab      string // "cfg" | "logs" | "agent"
	RunCfgDirty    bool
	RunCfgAddOpen  bool
	RunCfgAddQuery string

	// Settings dialog state
	SettingsPage          string
	SettingsSearch        string
	SettingsFilterMod     bool
	SettingsFilterProj    bool
	SettingsCollapsedGrps map[string]bool
	SettingsShowAPIForm   bool
	SettingsKeymapQuery   string
	SettingsKeymapCapture string
	SettingsMoreOpen      bool
	SettingsRowMenuKey    string
	SettingsRowMenuTitle  string
	SettingsEnvVars       []SettingsEnvVar
	SettingsNewEnvK       string
	SettingsNewEnvV       string
	SettingsNewEnvSecret  bool
	SettingsJSONBuf       string
	SettingsJSONErr       string
	LangAutoDetect        bool
	LangAgentLSP          bool
	LangIdleSleep         bool
	LangSDKByProj         map[string]string
	ProjectSDKs           map[string]map[string]string // projID -> langID -> sdkPath
	CustomSDKs            map[string][]runcfg.SDKOption
	DiscoveredSDKs        map[string][]runcfg.SDKOption
	DetectedLangsCache    map[string][]runcfg.DetectedProjectLang
	SettingsSDKProjID     string

	// Overlays & modals
	Modal           ModalKind
	SETab           string // "all" | "classes" | "files" | "symbols" | "actions" | "threads" | "text"
	SEQuery         string
	SESelIdx        int
	SwitcherIdx     int
	RecentFiles     []string
	RecentProjects  []RecentProject
	PersistProjects bool
	ReviewTargetFile string
	ReviewTargetLine int
	ReviewDraftText  string
	ContextMenuTitle    string
	ContextMenuItems    []ContextMenuItem
	PointerX            float32
	PointerY            float32
	PointerValid        bool
	PopupAnchorX        float32
	PopupAnchorY        float32
	PopupAnchored       bool
	PopupFromKey        bool
	RunMenuQuery        string
	ContextMenuX        float32
	ContextMenuY        float32
	ContextMenuAnchored bool
	UsagePopupX         float32
	UsagePopupY         float32
	UsagePopupAnchored  bool
	NavChooserTitle     string
	NavChooserItems     []NavTarget
	NavImplSymbol       string
	NavImplItems        []NavTarget
	NavQuickDef         *NavTarget
	NavPopupSelIdx      int
	NavPopupQuery       string
	NavPopupPreview     bool
	FileStructQuery     string
	GoToLineInput       string
	AutoEditID       string
	NewAutoName      string
	NewAutoDesc      string
	NewAutoCron      string
	NewAutoMode      string // "workflow" | "prompt"
	NewAutoWfID      string
	NewAutoProject   string
	NewAutoEnv       string
	NewAutoOut       string
	NewAutoProv       string
	NewAutoModel      string
	NewAutoNewSession bool   // true = create a fresh Agent thread on each run; false = reuse one thread
	NewAutoSchedTab   string // "visual" | "cron"
	NewAutoRunNow     bool
	NewAutoError      string
	// Skill add/edit modal drafts
	SkillEditID           string
	SkillDraftName        string
	SkillDraftDesc        string
	SkillDraftCategory    string
	SkillDraftScope       string
	SkillDraftBody        string
	SkillDraftShowPreview bool
	SkillDraftError       string
	// Custom Skill Marketplace modal drafts
	MarketEditID      string
	MarketDraftName   string
	MarketDraftKind   string // "url" | "github" | "local"
	MarketDraftURL    string
	MarketDraftToken  string
	MarketDraftDesc   string
	MarketDraftErr    string
	MarketDraftStatus string
	MarketDraftOK     bool
	MarketDraftCount  int
	// MCP add/edit modal drafts
	MCPEditID        string
	MCPDraftTab      string // "form" | "json"
	MCPDraftName     string
	MCPDraftTrans    string // "stdio" | "HTTP" | "SSE"
	MCPDraftCmd      string
	MCPDraftArgs     string
	MCPDraftURL      string
	MCPDraftEnv      string
	MCPDraftHeaders  string
	MCPDraftScope    string
	MCPDraftJSON     string
	MCPDraftError    string
	// Project Tree File Op modal (New File / New Folder / Rename)
	FileOpKind       string // "newfile" | "newfolder" | "rename"
	FileOpBaseDir    string // relative dir path ("" = project root)
	FileOpTargetPath string // relative path being renamed
	FileOpInput      string
	FileOpError      string
	NewDBName        string
	NewDBHost        string
	NewDBPort        string
	NewDBUser        string
	NewDBPassword    string
	NewDBDatabase    string
	NewDBEngine      string
	NewDBEnv         string
	NewDBReadOnly    bool
	NewDBTestMsg     string
	NewDBTestOK      bool
	Toasts           []Toast
	nextToastID      int

	// UI refresh hook (set by mygo Window.Update)
	OnChange        func()
	OnLayoutChanged func() `json:"-"`

	// Real Agent Runtime hooks & metrics
	AgentMu            sync.Mutex                                               `json:"-"`
	AgentDriverFactory func(prov *Provider, apiKey string) (agent.Driver, error) `json:"-"`
	UsageTokensIn      int64
	UsageTokensOut     int64

	// Computer Use (macOS desktop observation & control)
	ComputerUse           *computeruse.Controller `json:"-"`
	ComputerUseSessionOn  bool
	ComputerUsePerms      computeruse.Permissions
	ComputerUseProbing    bool
	ComputerUseTestPNG    []byte `json:"-"`
	ComputerUseTestMeta   string
	ComputerUseTestErr    string
	ComputerUseNewBlocked string
	ComputerUseCLISynced map[string]bool
	ComputerUseCLIMsg    map[string]string

	// Voice Input (Dictation) & Hands-Free Voice Conversation
	Voice              *voice.Controller `json:"-"`
	VoicePerms         voice.Permissions
	VoiceProbing       bool
	VoiceDraftPrefix   string
	VoiceCloudKeyInput string

	// Per-workspace Git snapshot cache & async refresh coordination (eliminates UI stalls on switch)
	GitCache          map[workspace.ID]*WorkspaceGitSnapshot `json:"-"`
	GitRepoRootsCache map[string][]string                    `json:"-"`
	gitRefreshSeq     uint64
	recentSaveMu      sync.Mutex
	recentSaveRunning bool
	recentSaveDirty   bool
	recentSaveData    recentProjectsDisk

	// Claude-style Subagent registry, resume histories & custom subagent editor draft
	Subagents             []agent.SubagentDef              `json:"-"`
	SubagentHistories     map[string][]agent.HistoryMessage `json:"-"`
	subagentHistMu        sync.Mutex
	SubagentModalOpen     bool
	SubagentDraftName     string
	SubagentDraftDisplay  string
	SubagentDraftDesc     string
	SubagentDraftModel    string
	SubagentDraftTools    string
	SubagentDraftScope    string // "project" | "user"
	SubagentDraftReadOnly bool
	SubagentDraftPrompt   string
	SubagentDraftErr      string
}

// Notify triggers a UI redraw.
func (s *AppState) Notify() {
	if s.OnChange != nil {
		s.OnChange()
	}
}

// SaveLayout persists the current dock layout when persistence is enabled.
func (s *AppState) SaveLayout() {
	if s.OnLayoutChanged != nil {
		s.OnLayoutChanged()
	}
}

// RestoreEditorSubPaneIfBothClosed restores the last active Editor sub-pane (tree or code)
// when the Editor tool window is re-opened after both sub-panes were closed.
func (s *AppState) RestoreEditorSubPaneIfBothClosed() {
	if s.EditorTreeOpen || !s.EditorCodeCollapsed {
		return
	}
	switch s.EditorLastSubPane {
	case "tree":
		s.EditorTreeOpen = true
	case "code":
		s.EditorCodeCollapsed = false
	default:
		s.EditorTreeOpen = true
		s.EditorCodeCollapsed = false
	}
	s.EditorLastSubPane = ""
}

// ActivateTool opens or focuses an IDE tool window (toggling it closed when toggleIfActive is true
// and the tool is currently visible), restores Editor sub-panes if both were previously closed,
// and persists the updated layout.
func (s *AppState) ActivateTool(id dock.ToolID, toggleIfActive bool) {
	if !s.Layout.IsToolEnabled(id) {
		return
	}
	if s.View == "workflows" {
		s.IDEBeforeWf = false
	}
	s.Layout.Activate(id, toggleIfActive)
	if id == dock.ToolEditor && s.Layout.IsToolVisible(dock.ToolEditor) {
		s.RestoreEditorSubPaneIfBothClosed()
	}
	s.SaveLayout()
}

// HideTool closes an IDE tool window (auto-collapsing the right pane when no docked tools remain)
// and persists the updated layout.
func (s *AppState) HideTool(id dock.ToolID) {
	if s.View == "workflows" {
		s.IDEBeforeWf = false
	}
	s.Layout.HideTool(id)
	s.SaveLayout()
}

// SetIDEHidden shows or hides the docked right IDE pane, restoring Editor sub-panes if needed,
// and persists the updated layout.
func (s *AppState) SetIDEHidden(hidden bool) {
	if s.View == "workflows" {
		s.IDEBeforeWf = false
	}
	s.Layout.SetIDEHidden(hidden)
	if !hidden && s.Layout.IsToolVisible(dock.ToolEditor) {
		s.RestoreEditorSubPaneIfBothClosed()
	}
	s.SaveLayout()
}

// SetAgentCollapsed collapses or expands the Agent pane (auto-opening the right IDE pane if needed)
// and persists the updated layout.
func (s *AppState) SetAgentCollapsed(collapsed bool) {
	if collapsed && s.View == "workflows" {
		s.IDEBeforeWf = false
	}
	s.Layout.SetAgentCollapsed(collapsed)
	if collapsed && s.Layout.IsToolVisible(dock.ToolEditor) {
		s.RestoreEditorSubPaneIfBothClosed()
	}
	s.SaveLayout()
}

// ToggleSidebar shows or hides the left threads sidebar (expanding Agent first if collapsed)
// and persists the updated layout.
func (s *AppState) ToggleSidebar() {
	if s.Layout.AgentCollapsed && !s.Layout.IDEDisabled {
		s.Layout.SetAgentCollapsed(false)
		s.Layout.SidebarHidden = false
	} else {
		s.Layout.SidebarHidden = !s.Layout.SidebarHidden
	}
	s.SaveLayout()
}

// ToggleEditorTree toggles the Project File Tree inside ToolEditor.
// Closing the file tree when the code viewer is already collapsed closes the ToolEditor panel
// (letting any other docked tool fill the right pane, or collapsing the right pane completely).
func (s *AppState) ToggleEditorTree() {
	if s.EditorTreeOpen {
		s.EditorTreeOpen = false
		if s.EditorCodeCollapsed {
			s.EditorLastSubPane = "tree"
			s.HideTool(dock.ToolEditor)
		}
		return
	}
	s.EditorTreeOpen = true
	s.EditorLastSubPane = ""
	if !s.Layout.IsToolVisible(dock.ToolEditor) {
		s.ActivateTool(dock.ToolEditor, false)
	}
}

// ToggleEditorCode toggles the File Content / Code Viewer inside ToolEditor.
// Collapsing the code viewer when the file tree is already closed closes the ToolEditor panel
// (letting any other docked tool fill the right pane, or collapsing the right pane completely).
func (s *AppState) ToggleEditorCode() {
	if !s.EditorCodeCollapsed {
		s.EditorCodeCollapsed = true
		if !s.EditorTreeOpen {
			s.EditorLastSubPane = "code"
			s.HideTool(dock.ToolEditor)
		}
		return
	}
	s.EditorCodeCollapsed = false
	s.EditorLastSubPane = ""
	if !s.Layout.IsToolVisible(dock.ToolEditor) {
		s.ActivateTool(dock.ToolEditor, false)
	}
}

func (s *AppState) hasReturnableThread() bool {
	if s.ThreadID == "" {
		return false
	}
	for _, t := range s.Threads {
		if t.ID == s.ThreadID && !t.Archived {
			return true
		}
	}
	return false
}

func (s *AppState) defaultReturnView() string {
	if s.hasReturnableThread() {
		return "thread"
	}
	return "newthread"
}

// OpenNavView switches the main Agent pane to target ("newthread" | "automations" | "workflows" | "extensions"),
// expanding Agent if collapsed and restoring the right pane when leaving workflows.
func (s *AppState) OpenNavView(target string) {
	if s.Layout.AgentCollapsed {
		s.Layout.SetAgentCollapsed(false)
		s.SaveLayout()
	}
	if target == "workflows" {
		s.OpenWorkflowView("", false)
		return
	}
	if s.View == "workflows" {
		if s.IDEBeforeWf {
			s.IDEBeforeWf = false
			s.Layout.SetIDEHidden(false)
			if s.Layout.IsToolVisible(dock.ToolEditor) {
				s.RestoreEditorSubPaneIfBothClosed()
			}
			s.SaveLayout()
		}
		s.WfReturnView = ""
	}
	if s.View == "thread" || s.View == "newthread" {
		s.NavReturnView = s.View
	}
	s.View = target
}

// ToggleNavView opens target if it is not currently visible; if target is already the active
// visible Agent view, closes it and returns to the prior thread / newthread view.
func (s *AppState) ToggleNavView(target string) {
	visible := !s.Layout.AgentCollapsed && s.View == target
	if !visible {
		s.OpenNavView(target)
		return
	}
	switch target {
	case "workflows":
		s.LeaveWorkflowView()
	case "newthread":
		if s.hasReturnableThread() {
			s.View = "thread"
		}
	default:
		ret := s.NavReturnView
		s.NavReturnView = ""
		if ret == "thread" && s.hasReturnableThread() {
			s.View = "thread"
		} else if ret == "newthread" {
			s.View = "newthread"
		} else {
			s.View = s.defaultReturnView()
		}
	}
}

// SetIDEDisabled toggles the IDE module and keeps Settings + layout.json in sync.
// When disabled, immediately terminates any active Debug/Run sessions while preserving
// the Project Directory Tree & File Content Viewer.
func (s *AppState) SetIDEDisabled(disabled bool) {
	if disabled {
		s.StopAllRunAndDebug()
		s.DebugActive = false
		s.DebugPaused = false
		s.DebugFrames = nil
		s.DebugVars = nil
		s.EditorTreeOpen = true
		s.EditorCodeCollapsed = false
	}
	s.Layout.SetIDEDisabled(disabled)
	if s.Settings != nil {
		if cur, ok := s.Settings.Get("ide.enabled").(bool); !ok || cur != !disabled {
			s.Settings.Set("ide.enabled", !disabled)
		}
	}
	s.SaveLayout()
}

// SyncLayoutSettings aligns Settings values with a freshly loaded ~/.omni/layout.json.
func (s *AppState) SyncLayoutSettings() {
	if s.Settings != nil {
		s.Settings.Set("ide.enabled", !s.Layout.IDEDisabled)
	}
}

// Toast pushes a transient toast notification.
func (s *AppState) Toast(kind, msg string) {
	s.nextToastID++
	s.Toasts = append(s.Toasts, Toast{
		ID:      s.nextToastID,
		Kind:    kind,
		Message: msg,
		Until:   time.Now().Add(4 * time.Second),
	})
	if len(s.Toasts) > 4 {
		s.Toasts = s.Toasts[len(s.Toasts)-4:]
	}
}

// ActiveProject returns the currently selected Project.
func (s *AppState) ActiveProject() *Project {
	for _, p := range s.Projects {
		if p.ID == s.ProjectID {
			return p
		}
	}
	if len(s.Projects) > 0 {
		return s.Projects[0]
	}
	return nil
}

// ProjectByID finds a project by ID.
func (s *AppState) ProjectByID(id string) *Project {
	for _, p := range s.Projects {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// ActiveThread returns the currently selected Thread.
func (s *AppState) ActiveThread() *Thread {
	for _, t := range s.Threads {
		if t.ID == s.ThreadID {
			return t
		}
	}
	if len(s.Threads) > 0 {
		return s.Threads[0]
	}
	return nil
}

// ProviderByID returns a Provider by ID.
func (s *AppState) ProviderByID(id string) *Provider {
	for _, p := range s.Providers {
		if p.ID == id {
			return p
		}
	}
	if len(s.Providers) > 0 {
		return s.Providers[0]
	}
	return nil
}

// ModelLabel finds the human-readable model label for (providerID, modelID).
func (s *AppState) ModelLabel(provID, modelID string) string {
	p := s.ProviderByID(provID)
	if p != nil {
		for _, m := range p.Models {
			if m.ID == modelID {
				return m.Label
			}
		}
	}
	return modelID
}

// ActiveWorkspace returns the workspace displayed on the right IDE pane.
func (s *AppState) ActiveWorkspace() *workspace.Workspace {
	if w, ok := s.Workspaces[s.Win.Workspace]; ok {
		return w
	}
	for _, w := range s.Workspaces {
		return w
	}
	return nil
}

// ActiveRunConfig returns the active RunConfig for the title bar.
// ActiveRunConfig returns the active run configuration, prioritizing configs for the active project.
func (s *AppState) ActiveRunConfig() *runcfg.RunConfig {
	for i := range s.RunConfigs {
		rc := &s.RunConfigs[i]
		if rc.ID == s.ActiveRunID && (rc.Project == "" || (s.ProjectID != "" && rc.Project == s.ProjectID)) {
			return rc
		}
	}
	if s.ProjectID != "" {
		for i := range s.RunConfigs {
			if s.RunConfigs[i].Project == s.ProjectID {
				return &s.RunConfigs[i]
			}
		}
	}
	for i := range s.RunConfigs {
		if s.RunConfigs[i].Project == "" {
			return &s.RunConfigs[i]
		}
	}
	return nil
}

// Counts returns live running thread count, pending approvals count, and unread inbox count.
func (s *AppState) Counts() (running, approvals, unreadInbox int) {
	for _, t := range s.Threads {
		if t.Archived {
			continue
		}
		if t.Status == "running" {
			running++
		}
		if t.Status == "approval" {
			approvals++
		}
	}
	for _, it := range s.Inbox {
		if it.Unread {
			unreadInbox++
		}
	}
	return
}

// OpenThread switches to threadID, marks it read, and follows its workspace if unlocked (F-WS-03).
func (s *AppState) OpenThread(id string) {
	var target *Thread
	for _, t := range s.Threads {
		if t.ID == id {
			target = t
			break
		}
	}
	if target == nil {
		return
	}
	prevTh := s.ThreadID
	if s.View == "workflows" && s.IDEBeforeWf {
		s.IDEBeforeWf = false
		s.Layout.SetIDEHidden(false)
		if s.Layout.IsToolVisible(dock.ToolEditor) {
			s.RestoreEditorSubPaneIfBothClosed()
		}
		s.SaveLayout()
	}
	s.WfReturnView = ""
	s.NavReturnView = ""
	s.ProjectID = target.Project
	s.View = "thread"
	target.Unread = false
	s.ExpandedProjs[target.Project] = true
	if !s.Win.Locked && target.Workspace != "" && target.Workspace != s.Win.Workspace {
		prevWS := s.Win.Workspace
		s.Win.Switch(target.Workspace)
		if ws := s.Workspaces[target.Workspace]; ws != nil {
			ws.LastUse = time.Now()
			s.WSBack = WorkspaceBackNotice{
				Visible:    true,
				Message:    fmt.Sprintf("右侧已切换到 %s › %s", ws.Project, ws.Name),
				PrevWS:     prevWS,
				PrevThread: prevTh,
			}
		}
		s.ChangesThreadFilter = "all"
		s.ChangesUnversionedOpen = false
		s.ActiveGitRepo = ""
		s.GitRepoFilter = ""
		s.GitBranchFilter = ""
		s.GitCompareTitle = ""
		s.GitCompareDiff = ""
		if ws := s.Workspaces[target.Workspace]; ws != nil {
			if pr := s.ProjectByID(ws.Project); pr != nil && pr.DiskBacked && ws.Dir != "" {
				s.restoreGitCacheOrRefreshAsync(ws.ID, false)
			}
		}
		if diffs := s.WorkspaceDiffs(); len(diffs) > 0 {
			s.DiffSelected = diffs[0].Path
		} else {
			s.DiffSelected = ""
		}
	}
	s.ThreadID = target.ID
}

// SwitchWorkspace explicitly switches the right IDE pane to wsID (F-WS-04).
func (s *AppState) SwitchWorkspace(wsID workspace.ID) {
	ws, ok := s.Workspaces[wsID]
	if !ok {
		return
	}
	// Preserve outgoing project's active Run/Debug selections and commit draft
	prevProj := s.ProjectID
	if prevWS := s.ActiveWorkspace(); prevWS != nil && prevWS.IDE != nil {
		prevWS.IDE.CommitMsg = s.CommitMsg
	}
	if prevProj != "" && prevProj != ws.Project {
		if s.ActiveRunByProj == nil {
			s.ActiveRunByProj = map[string]string{}
		}
		if s.RunActiveByProj == nil {
			s.RunActiveByProj = map[string]string{}
		}
		if s.DebugActiveByProj == nil {
			s.DebugActiveByProj = map[string]string{}
		}
		if s.ActiveRunID != "" {
			s.ActiveRunByProj[prevProj] = s.ActiveRunID
		}
		if s.RunActiveID != "" {
			s.RunActiveByProj[prevProj] = s.RunActiveID
		}
		if s.DebugActiveID != "" {
			s.DebugActiveByProj[prevProj] = s.DebugActiveID
		}
	}

	s.Win.Switch(wsID)
	s.ProjectID = ws.Project
	s.ClearCmdHover()
	ws.LastUse = time.Now()
	s.ExpandedProjs[ws.Project] = true
	if ws.IDE != nil {
		s.CommitMsg = ws.IDE.CommitMsg
	} else {
		s.CommitMsg = ""
	}
	// Reset Changes / Git view filters so old project diffs & branches NEVER linger after switching projects
	if prevProj != ws.Project {
		s.ChangesThreadFilter = "all"
		s.ChangesCollapsedDirs = map[string]bool{}
		s.ChangesUnversionedOpen = false
		s.ActiveGitRepo = ""
		s.GitRepoFilter = ""
		s.GitBranchFilter = ""
		s.GitLocal = nil
		s.GitRemote = nil
		s.GitTags = nil
		s.GitStashes = nil
		s.GitCommits = nil
		s.GitCompareTitle = ""
		s.GitCompareDiff = ""
		s.DiffSelected = ""
	}
	if list, ok := s.DiffsByWS[wsID]; ok {
		s.Diffs = list
	} else {
		s.Diffs = nil
	}
	if len(s.Diffs) > 0 {
		s.DiffSelected = s.Diffs[0].Path
	} else {
		s.DiffSelected = ""
	}
	if pr := s.ProjectByID(ws.Project); pr != nil && pr.DiskBacked && ws.Dir != "" {
		s.restoreGitCacheOrRefreshAsync(ws.ID, false)
	}
	if s.ActiveEnv != "local" {
		if hasGit, _, _, _ := s.ActiveGitState(); !hasGit || s.ActiveEnv != "worktree" {
			s.ActiveEnv = "local"
		}
	}
	// Open most recent thread belonging to this workspace
	for _, t := range s.Threads {
		if !t.Archived && t.Workspace == wsID {
			s.ThreadID = t.ID
			break
		}
	}
	// Reset active file to project's first open file
	if ws.IDE != nil && ws.IDE.ActiveFile != "" {
		s.EnsureEditorState(ws.Project, ws.IDE.ActiveFile)
	}
	// Restore incoming project's Run Configuration, Run Session, and Debug Session cleanly
	if savedRC, ok := s.ActiveRunByProj[ws.Project]; ok && savedRC != "" {
		s.ActiveRunID = savedRC
	}
	curRC := s.ActiveRunConfig()
	if curRC == nil || (curRC.Project != "" && curRC.Project != ws.Project) {
		s.ActiveRunID = ""
		for _, rc := range s.RunConfigs {
			if rc.Project == ws.Project {
				s.ActiveRunID = rc.ID
				break
			}
		}
	}
	s.RunActiveID = ""
	if savedRun, ok := s.RunActiveByProj[ws.Project]; ok {
		s.RunActiveID = savedRun
	}
	if activeRS := s.ActiveRunSession(); activeRS != nil {
		s.RunActiveID = activeRS.ID
	}
	s.DebugActiveID = ""
	if savedDbg, ok := s.DebugActiveByProj[ws.Project]; ok {
		s.DebugActiveID = savedDbg
	}
	if activeDS := s.ActiveDebugSession(); activeDS != nil {
		s.DebugActiveID = activeDS.ID
		s.syncActiveDebugFields(activeDS)
	} else {
		s.syncActiveDebugFields(nil)
	}
	s.RunningProc = s.HasRunningRunSessionInProject(ws.Project)

	// If first terminal tab hasn't executed commands yet, follow switched project's dir
	if len(s.TermSessions) > 0 && ws.Dir != "" && !s.TermSessions[0].Running && len(s.TermSessions[0].Blocks) == 0 {
		s.TermSessions[0].Cwd = ws.Dir
		s.TermSessions[0].Branch = ws.Branch
	}
	if pr := s.ProjectByID(ws.Project); pr != nil && pr.Path != "" {
		s.RecordRecentProject(pr)
	}
}

// OpenFile opens relPath in the active workspace's editor and activates the Editor tool window.
func (s *AppState) OpenFile(relPath string, line int) {
	ws := s.ActiveWorkspace()
	if ws == nil {
		return
	}
	if ws.IDE == nil {
		ws.IDE = &workspace.IDEState{OpenDirs: map[string]bool{}, Breakpoints: map[string][]int{}}
	}
	found := false
	for _, f := range ws.IDE.OpenFiles {
		if f == relPath {
			found = true
			break
		}
	}
	if !found {
		ws.IDE.OpenFiles = append(ws.IDE.OpenFiles, relPath)
	}
	ws.IDE.ActiveFile = relPath
	s.ForeignFileWS = ""
	s.EditorCodeCollapsed = false
	s.EditorLastSubPane = ""
	if line > 0 {
		ws.IDE.CursorLine = line
	}
	s.RecordNav(relPath, ws.IDE.CursorLine)
	// Track in recent files
	rec := []string{relPath}
	for _, r := range s.RecentFiles {
		if r != relPath {
			rec = append(rec, r)
		}
	}
	if len(rec) > 15 {
		rec = rec[:15]
	}
	s.RecentFiles = rec
	st := s.EnsureEditorState(ws.Project, relPath)
	if st != nil && line > 0 {
		st.GoTo(editor.Pos{Line: line - 1, Col: 0})
		st.ScrollTo(line - 1)
	}
	s.ActivateTool(dock.ToolEditor, false)
}

// LocateActiveFile reveals the active editor file inside the Project File Tree
// by opening the tree (if hidden) and expanding all ancestor directories (IDEA Select Opened File).
func (s *AppState) LocateActiveFile() {
	ws := s.ActiveWorkspace()
	proj := s.ActiveProject()
	if ws == nil || ws.IDE == nil || proj == nil || ws.IDE.ActiveFile == "" {
		s.Toast("info", "当前未打开文件")
		return
	}
	s.EditorTreeOpen = true
	s.EditorLastSubPane = ""
	if !s.Layout.IsToolVisible(dock.ToolEditor) {
		s.ActivateTool(dock.ToolEditor, false)
	}
	if ws.IDE.OpenDirs == nil {
		ws.IDE.OpenDirs = map[string]bool{}
	}
	parts := strings.Split(filepath.ToSlash(ws.IDE.ActiveFile), "/")
	for i := 1; i < len(parts); i++ {
		dir := strings.Join(parts[:i], "/")
		ws.IDE.OpenDirs[dir] = true
		if proj.DiskBacked {
			proj.ReadDir(dir)
		}
	}
	s.TreeLocatedFile = ws.IDE.ActiveFile
	s.Toast("ok", "已定位到文件："+ws.IDE.ActiveFile)
}

// CollapseAllFileTreeDirs collapses all expanded folders in the active workspace's file tree.
func (s *AppState) CollapseAllFileTreeDirs() {
	ws := s.ActiveWorkspace()
	if ws != nil && ws.IDE != nil {
		ws.IDE.OpenDirs = map[string]bool{}
		s.TreeLocatedFile = ""
	}
}

// EnsureEditorState returns or lazily creates an *editor.State for projectID:relPath.
func (s *AppState) EnsureEditorState(projectID, relPath string) *editor.State {
	key := projectID + ":" + relPath
	if st, ok := s.EditorStates[key]; ok {
		return st
	}
	p := s.ProjectByID(projectID)
	if p == nil {
		return nil
	}
	readOnly := false
	content, ok := "", false
	if nav.IsExternalPath(relPath) {
		if ef, exists := s.ExternalFiles[relPath]; exists {
			content = ef.Content
			ok = true
			readOnly = true
		}
	} else if filepath.IsAbs(relPath) {
		if ef, exists := s.ExternalFiles[relPath]; exists {
			content = ef.Content
			ok = true
			readOnly = true
		} else if raw, rerr := os.ReadFile(relPath); rerr == nil {
			content = string(raw)
			ok = true
		}
	}
	if !ok {
		content, ok = p.Files[relPath]
	}
	if !readOnly && (!ok || (p.DiskBacked && content == "")) && p.Path != "" {
		diskPath := filepath.Join(p.Path, filepath.FromSlash(relPath))
		if fi, err := os.Stat(diskPath); err == nil && !fi.IsDir() {
			if fi.Size() > 2*1024*1024 {
				content = fmt.Sprintf("// %s (%.2f MB — 文件过大，已跳过完整加载)\n", relPath, float64(fi.Size())/(1024*1024))
				ok = true
			} else if raw, rerr := os.ReadFile(diskPath); rerr == nil {
				if isBinaryContent(raw) {
					content = fmt.Sprintf("// %s (%d bytes — 二进制文件，不支持文本编辑)\n", relPath, len(raw))
				} else {
					content = string(raw)
				}
				if p.Files == nil {
					p.Files = map[string]string{}
				}
				p.Files[relPath] = content
				ok = true
			}
		}
	}
	if !ok {
		content = "// " + relPath + "\n"
	}
	buf := editor.NewBuffer(content)
	if lang := editorx.LanguageForFile(relPath); lang != nil {
		buf.SetLanguage(lang)
	}
	st := &editor.State{
		Buffer:     buf,
		ReadOnly:   readOnly,
		WrapGuides: []int{100},
	}
	// If this file has an active diff in the current workspace, attach DiffBase so gutter shows VCS change bars.
	for _, d := range s.WorkspaceDiffs() {
		if d.Path == relPath && d.OldText != "" {
			oldBuf := editor.NewBuffer(d.OldText)
			if lang := editorx.LanguageForFile(relPath); lang != nil {
				oldBuf.SetLanguage(lang)
			}
			st.DiffBase = oldBuf
			break
		}
	}
	s.EditorStates[key] = st
	return st
}

// SetAgentMode switches the active composer interaction/permission mode (Codex / Claude Desktop style).
func (s *AppState) SetAgentMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "plan", "规划", "规划模式":
		s.PlanMode = true
		s.Toast("ok", i18n.L("已切换到 规划模式 (Plan) · 先制定计划确认后再改动代码", "Switched to Plan mode · Plan before editing"))
		return true
	case "code", "default", "build", "edit", "需批准", "默认":
		s.PlanMode = false
		s.ActivePerm = policy.AskMode
		s.Toast("ok", i18n.L("已切换到 默认代码模式 (需批准)", "Switched to Default Ask mode"))
		return true
	case "auto", "accept", "accept-edits", "自动", "自动编辑":
		s.PlanMode = false
		s.ActivePerm = policy.Auto
		s.Toast("ok", i18n.L("已切换到 自动编辑模式 (Auto)", "Switched to Auto-edit mode"))
		return true
	case "ask", "ro", "readonly", "read-only", "只读", "只读问答":
		s.PlanMode = false
		s.ActivePerm = policy.ReadOnly
		s.Toast("ok", i18n.L("已切换到 只读问答模式 (Read-only)", "Switched to Read-only Ask mode"))
		return true
	case "full", "full-auto", "yolo", "full-access", "完全访问":
		s.PlanMode = false
		s.ActivePerm = policy.FullAccess
		s.Toast("warn", i18n.L("已切换到 完全访问模式 (Full Access · 生产写操作仍需确认)", "Switched to Full Access mode"))
		return true
	}
	return false
}

// CycleAgentMode cycles modes on Shift+Tab inside the composer (Ask -> Plan -> Auto -> Read-only -> Ask).
func (s *AppState) CycleAgentMode() {
	switch {
	case s.PlanMode:
		s.SetAgentMode("auto")
	case s.ActivePerm == policy.Auto:
		s.SetAgentMode("ask")
	case s.ActivePerm == policy.ReadOnly:
		s.SetAgentMode("code")
	default:
		s.SetAgentMode("plan")
	}
}

// SetEffortByAlias sets reasoning effort via slash command (/low, /medium, /high, /max).
func (s *AppState) SetEffortByAlias(arg string) bool {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "low", "l", "低":
		s.ActiveEffort = "低"
	case "medium", "med", "m", "中":
		s.ActiveEffort = "中"
	case "high", "h", "高":
		s.ActiveEffort = "高"
	case "max", "xhigh", "highest", "极高":
		s.ActiveEffort = "极高"
	default:
		return false
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("推理强度已切换为：%s", "Reasoning effort set to: %s"), s.ActiveEffort))
	return true
}

// SetEnvByAlias sets execution environment via slash command (/local, /worktree).
func (s *AppState) SetEnvByAlias(arg string) bool {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "local", "本地":
		s.ActiveEnv = "local"
		s.Toast("ok", i18n.L("执行环境已切换为：本地 (Local)", "Environment switched to Local"))
		return true
	case "worktree", "wt":
		if hasGit, _, _, _ := s.ActiveGitState(); !hasGit {
			s.ActiveEnv = "local"
			s.Toast("warn", i18n.L("当前项目未使用 Git，仅支持本地模式", "Current project is not a Git repository; only Local mode is supported"))
			return false
		}
		s.ActiveEnv = "worktree"
		s.Toast("ok", i18n.L("执行环境已切换为：Worktree 独立分支", "Environment switched to Worktree"))
		return true
	}
	return false
}

// SwitchModelByQuery switches ActiveProv & ActiveModel by fuzzy matching model ID/label or provider name.
func (s *AppState) SwitchModelByQuery(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return false
	}
	for _, pv := range s.Providers {
		for _, m := range pv.Models {
			hay := strings.ToLower(pv.ID + " " + pv.Name + " " + m.ID + " " + m.Label)
			if strings.EqualFold(m.ID, q) || strings.EqualFold(m.Label, q) || strings.Contains(hay, q) {
				s.SelectAgentProvider(pv.ID)
				s.SelectModelForActiveAgent(m.ID)
				s.Toast("ok", fmt.Sprintf(i18n.L("已切换模型：%s · %s", "Switched model: %s · %s"), pv.Name, m.Label))
				return true
			}
		}
	}
	return false
}

// IsThreadBusy reports whether th has a live in-flight Agent turn (running or actively awaiting approval).
func (s *AppState) IsThreadBusy(th *Thread) bool {
	if th == nil {
		return false
	}
	if th.ActiveSession != nil || th.CancelTurn != nil {
		return true
	}
	return th.Status == "running"
}

// SubmitComposer sends a user message in the active thread (or creates a new thread when on newthread view).
// When the active thread is already processing a turn, the follow-up message is queued (Claude style)
// instead of killing the in-flight Agent run.
func (s *AppState) SubmitComposer(text string) {
	s.submitComposerWithMode(text, false)
}

// SubmitComposerImmediate submits text immediately — if the active thread is busy, it interrupts
// the current turn cleanly (preserving partial output) and starts the new prompt right away (⌘⏎).
func (s *AppState) SubmitComposerImmediate(text string) {
	s.submitComposerWithMode(text, true)
}

func (s *AppState) submitComposerWithMode(text string, interruptIfBusy bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		hasImg := false
		for _, ctx := range s.DraftCtx {
			if ctx.Kind == "img" {
				hasImg = true
				break
			}
		}
		if !hasImg {
			return
		}
		text = i18n.L("请查看并分析附加的图片内容", "Please inspect and analyze the attached image(s)")
	}
	// Handle Codex / Claude Desktop style slash commands for instant mode, env, effort, and model switching.
	if strings.HasPrefix(text, "/") {
		cmdToken := text
		rest := ""
		if sp := strings.IndexAny(text, " \t\n"); sp >= 0 {
			cmdToken = text[:sp]
			rest = strings.TrimSpace(text[sp+1:])
		}
		cmd := strings.ToLower(cmdToken)
		finishCmdOnly := func() {
			s.DraftText = ""
			s.SuggestOpen = ""
			s.SuggestIdx = 0
			s.ComposerFocus = true
		}
		switch cmd {
		case "/plan":
			s.SetAgentMode("plan")
			if rest == "" {
				finishCmdOnly()
				return
			}
			text = rest
		case "/subagent", "/agent-task":
			if rest == "" {
				s.ExtTab = "subagents"
				s.View = "extensions"
				finishCmdOnly()
				return
			}
			role := "general"
			prompt := rest
			if sp := strings.IndexAny(rest, " \t\n"); sp >= 0 {
				cand := strings.ToLower(strings.TrimSpace(rest[:sp]))
				if _, matched := agent.FindSubagentDef(s.AvailableSubagents(), cand); matched {
					role = cand
					prompt = strings.TrimSpace(rest[sp+1:])
				}
			}
			if prompt == "" {
				s.Toast("info", i18n.L("用法：/subagent <explore|plan|general|review> <任务描述>", "Usage: /subagent <explore|plan|general|review> <task>"))
				finishCmdOnly()
				return
			}
			finishCmdOnly()
			s.DispatchManualSubagent(role, prompt)
			return
		case "/code", "/default", "/build":
			s.SetAgentMode("code")
			if rest == "" {
				finishCmdOnly()
				return
			}
			text = rest
		case "/auto", "/accept", "/accept-edits":
			s.SetAgentMode("auto")
			if rest == "" {
				finishCmdOnly()
				return
			}
			text = rest
		case "/ask", "/ro", "/readonly":
			s.SetAgentMode("ask")
			if rest == "" {
				finishCmdOnly()
				return
			}
			text = rest
		case "/full", "/full-auto", "/yolo":
			s.SetAgentMode("full")
			if rest == "" {
				finishCmdOnly()
				return
			}
			text = rest
		case "/mode":
			if rest == "" {
				s.Modal = ModalPermMenu
				finishCmdOnly()
				return
			}
			if sp := strings.IndexAny(rest, " \t\n"); sp >= 0 {
				if s.SetAgentMode(rest[:sp]) {
					text = strings.TrimSpace(rest[sp+1:])
					if text == "" {
						finishCmdOnly()
						return
					}
					break
				}
			} else if s.SetAgentMode(rest) {
				finishCmdOnly()
				return
			}
			s.Modal = ModalPermMenu
			finishCmdOnly()
			return
		case "/local", "/worktree":
			s.SetEnvByAlias(strings.TrimPrefix(cmd, "/"))
			if rest == "" {
				finishCmdOnly()
				return
			}
			text = rest
		case "/env":
			if rest != "" && s.SetEnvByAlias(rest) {
				finishCmdOnly()
				return
			}
			finishCmdOnly()
			return
		case "/low", "/medium", "/high", "/max":
			s.SetEffortByAlias(strings.TrimPrefix(cmd, "/"))
			if rest == "" {
				finishCmdOnly()
				return
			}
			text = rest
		case "/effort":
			if rest == "" {
				s.Modal = ModalEffortMenu
				finishCmdOnly()
				return
			}
			if s.SetEffortByAlias(rest) {
				finishCmdOnly()
				return
			}
			s.Modal = ModalEffortMenu
			finishCmdOnly()
			return
		case "/agent":
			if rest != "" {
				q := strings.ToLower(strings.TrimSpace(rest))
				for _, pv := range s.Providers {
					if pv.Status == "missing" {
						continue
					}
					if strings.EqualFold(pv.ID, q) || strings.Contains(strings.ToLower(pv.Name), q) {
						s.SelectAgentProvider(pv.ID)
						finishCmdOnly()
						return
					}
				}
			}
			s.Modal = ModalAgentMenu
			finishCmdOnly()
			return
		case "/model":
			if rest == "" || !s.SwitchModelByQuery(rest) {
				s.Modal = ModalModelMenu
			}
			finishCmdOnly()
			return
		case "/new", "/clear":
			s.View = "newthread"
			s.ThreadID = ""
			s.DraftCtx = nil
			finishCmdOnly()
			s.Toast("ok", i18n.L("已开启新对话线程", "Started a new thread"))
			return
		case "/compact":
			finishCmdOnly()
			s.Toast("ok", i18n.L("已压缩当前线程上下文缓存", "Compacted thread context"))
			return
		case "/schedule":
			s.OpenNewAutomationModal("")
			if rest != "" {
				s.NewAutoMode = "prompt"
				s.NewAutoDesc = rest
			}
			finishCmdOnly()
			return
		case "/workflow":
			finishCmdOnly()
			if rest != "" {
				lowRest := strings.ToLower(rest)
				for _, wf := range s.Workflows {
					lowName := strings.ToLower(wf.Name)
					if lowName != "" && (lowRest == lowName || strings.HasPrefix(lowRest, lowName+" ") || strings.HasPrefix(lowRest, lowName+"\t") || strings.HasPrefix(lowRest, lowName+"\n")) {
						extra := strings.TrimSpace(rest[len(wf.Name):])
						s.ActiveWfID = wf.ID
						s.StartWorkflowInteractive(wf, extra, nil, "chat")
						return
					}
				}
			}
			s.View = "workflows"
			return
		}
	}

	var th *Thread
	if s.View == "newthread" {
		if s.ActiveEnv != "local" {
			if hasGit, _, _, _ := s.ActiveGitState(); !hasGit || s.ActiveEnv != "worktree" {
				s.ActiveEnv = "local"
			}
		}
		ws := s.ActiveWorkspace()
		wsID := s.Win.Workspace
		branch := ""
		if p := s.ActiveProject(); p != nil {
			branch = p.Branch
		}
		if ws != nil {
			branch = ws.Branch
		}
		title := text
		if len([]rune(title)) > 26 {
			title = string([]rune(title)[:26]) + "…"
		}
		th = &Thread{
			ID:        nextID("t"),
			Project:   s.ProjectID,
			Title:     title,
			Status:    "done",
			Provider:  s.ActiveProv,
			Model:     s.ActiveModel,
			Effort:    s.ActiveEffort,
			Perm:      s.ActivePerm,
			Env:       s.ActiveEnv,
			Workspace: wsID,
			Branch:    branch,
			TimeLabel: "刚刚",
		}
		s.Threads = append([]*Thread{th}, s.Threads...)
		s.ThreadID = th.ID
		s.View = "thread"
	} else {
		th = s.ActiveThread()
	}
	if th == nil {
		return
	}

	// Claude-style workflow input waiting: if the active thread has a suspended workflow node waiting
	// for user input or approval, deliver this message directly to wake the workflow instead of queueing.
	if s.ResolveThreadWorkflowInput(th, text) {
		return
	}

	// Claude-style mid-turn handling: when the active thread is already running or awaiting approval,
	// default submission queues the follow-up message cleanly without killing the in-flight run;
	// explicit interrupt mode (⌘⏎) stops the active turn (preserving partial output) and dispatches immediately.
	if s.IsThreadBusy(th) {
		ctxCopy := make([]agent.ContextRef, len(s.DraftCtx))
		copy(ctxCopy, s.DraftCtx)
		if !interruptIfBusy {
			th.QueuedPrompts = append(th.QueuedPrompts, QueuedPrompt{
				ID:        nextID("q"),
				Text:      text,
				Contexts:  ctxCopy,
				CreatedAt: time.Now(),
			})
			th.ScrollToBottomSeq++
			s.DraftText = ""
			s.DraftCtx = nil
			s.SuggestOpen = ""
			s.SuggestDismissedText = ""
			s.ComposerFocus = true
			s.Notify()
			return
		}
		s.stopThreadLocked(th, false)
	}

	// Enforce WriteLocks (F-WS-20): when another live thread holds the write lock on target workspace,
	// open the interactive WriteGuard dialog unless caller already chose a resolution.
	targetWS := th.Workspace
	if s.View == "newthread" && s.ActiveEnv == "local" {
		targetWS = s.Win.Workspace
	}
	if holder := s.Locks.Owner(targetWS); holder != "" && holder != th.ID && th.Perm != policy.ReadOnly {
		holderTitle := holder
		for _, t := range s.Threads {
			if t.ID == holder {
				holderTitle = t.Title
				break
			}
		}
		s.WriteGuard = WriteGuardPrompt{
			TargetWS:     targetWS,
			HolderThread: holder,
			HolderTitle:  holderTitle,
			PendingText:  text,
			FromNew:      s.View == "newthread",
		}
		s.Modal = ModalWriteGuard
		return
	}
	s.Locks.Acquire(th.Workspace, th.ID)

	ctxCopy := make([]agent.ContextRef, len(s.DraftCtx))
	copy(ctxCopy, s.DraftCtx)
	th.Messages = append(th.Messages, ThreadMessage{
		ID:       nextID("m"),
		Role:     "user",
		Text:     text,
		Contexts: ctxCopy,
	})
	th.ScrollToBottomSeq++
	s.DraftText = ""
	s.DraftCtx = nil
	s.SuggestOpen = ""
	s.SuggestDismissedText = ""

	// Dispatch to the real Agent execution engine (CLI subprocess stream or API/Ollama tool loop)
	s.StartAgentTurn(th, text, ctxCopy)
}

// SendQueuedNow interrupts any active run on threadID (preserving partial output) and immediately dispatches queueID.
func (s *AppState) SendQueuedNow(threadID, queueID string) bool {
	var th *Thread
	for _, t := range s.Threads {
		if t.ID == threadID {
			th = t
			break
		}
	}
	if th == nil {
		return false
	}
	idx := -1
	for i := range th.QueuedPrompts {
		if th.QueuedPrompts[i].ID == queueID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	item := th.QueuedPrompts[idx]
	th.QueuedPrompts = append(th.QueuedPrompts[:idx], th.QueuedPrompts[idx+1:]...)
	if s.IsThreadBusy(th) {
		s.stopThreadLocked(th, false)
	}
	s.Locks.Acquire(th.Workspace, th.ID)
	th.Messages = append(th.Messages, ThreadMessage{
		ID:       nextID("m"),
		Role:     "user",
		Text:     item.Text,
		Contexts: item.Contexts,
	})
	th.ScrollToBottomSeq++
	s.StartAgentTurn(th, item.Text, item.Contexts)
	return true
}

// EditQueuedPrompt pulls a queued prompt back into the Composer input for editing and removes it from the queue.
func (s *AppState) EditQueuedPrompt(threadID, queueID string) bool {
	var th *Thread
	for _, t := range s.Threads {
		if t.ID == threadID {
			th = t
			break
		}
	}
	if th == nil {
		return false
	}
	idx := -1
	for i := range th.QueuedPrompts {
		if th.QueuedPrompts[i].ID == queueID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	item := th.QueuedPrompts[idx]
	th.QueuedPrompts = append(th.QueuedPrompts[:idx], th.QueuedPrompts[idx+1:]...)
	if strings.TrimSpace(s.DraftText) == "" {
		s.DraftText = item.Text
	} else if strings.TrimSpace(item.Text) != "" {
		s.DraftText = item.Text + "\n" + s.DraftText
	}
	if len(item.Contexts) > 0 {
		s.DraftCtx = append(s.DraftCtx, item.Contexts...)
	}
	s.ComposerFocus = true
	s.Notify()
	return true
}

// RemoveQueuedPrompt deletes a queued follow-up prompt without affecting the active Agent run.
func (s *AppState) RemoveQueuedPrompt(threadID, queueID string) bool {
	for _, th := range s.Threads {
		if th.ID != threadID {
			continue
		}
		for i := range th.QueuedPrompts {
			if th.QueuedPrompts[i].ID == queueID {
				th.QueuedPrompts = append(th.QueuedPrompts[:i], th.QueuedPrompts[i+1:]...)
				s.Notify()
				return true
			}
		}
	}
	return false
}

// ResolveApproval approves or denies a pending approval card in threadID (F-TH-13).
func (s *AppState) ResolveApproval(threadID, approvalID string, approved, always bool) {
	for _, th := range s.Threads {
		if th.ID != threadID {
			continue
		}
		for mi := range th.Messages {
			for bi := range th.Messages[mi].Blocks {
				blk := &th.Messages[mi].Blocks[bi]
				if blk.Kind == "approval" && blk.ApprovalID == approvalID && blk.ApprovalState == "pending" {
					if approved {
						blk.ApprovalState = "approved"
						if always {
							th.Perm = policy.Auto
							s.ActivePerm = policy.Auto
						}
						if th.ActiveSession != nil {
							th.Status = "running"
							th.RunningStage = i18n.L("已批准，继续执行…", "Approved, resuming…")
							sess := th.ActiveSession
							go func() {
								_ = sess.Resolve(approvalID, policy.Decision{
									Approved: true,
									Always:   always,
									By:       "local-user",
								})
							}()
							s.Toast("ok", i18n.L("已批准执行，Agent 继续运行", "Approved — Agent resuming"))
							s.Notify()
							return
						}
						// Static / seeded approval fixture fallback (no live session attached)
						th.Status = "done"
						s.Policy.RecordAudit(policy.AuditEntry{
							Thread: th.ID, Actor: "agent:" + th.Provider, Action: "exec",
							Detail: blk.ApprovalCmd, Verdict: "approved", ApprovedBy: "local-user",
						})
						th.Messages[mi].Blocks = append(th.Messages[mi].Blocks, MessageBlock{
							Kind:     "cmd",
							Title:    "已运行 " + blk.ApprovalCmd,
							Result:   "退出码 0 · 0.42s",
							ResultOK: true,
							Output:   "=== RUN   TestCalcRefund_Partial\n--- PASS: TestCalcRefund_Partial (0.00s)\n=== RUN   TestCalcRefund_RoundingRemainder\n--- PASS: TestCalcRefund_RoundingRemainder (0.00s)\nPASS\nok  \torder-service/internal/refund\t0.421s",
						})
						s.Locks.Release(th.Workspace, th.ID)
						s.Toast("ok", "已批准执行并记录审计日志")
					} else {
						blk.ApprovalState = "denied"
						if th.ActiveSession != nil {
							th.Status = "running"
							th.RunningStage = i18n.L("已拒绝操作，等待 Agent 响应…", "Denied — notifying Agent…")
							sess := th.ActiveSession
							go func() {
								_ = sess.Resolve(approvalID, policy.Decision{
									Approved: false,
									By:       "local-user",
									Reason:   "user denied",
								})
							}()
							s.Toast("warn", i18n.L("已拒绝该操作请求", "Rejected action request"))
							s.Notify()
							return
						}
						th.Status = "idle"
						s.Policy.RecordAudit(policy.AuditEntry{
							Thread: th.ID, Actor: "agent:" + th.Provider, Action: "exec",
							Detail: blk.ApprovalCmd, Verdict: "denied", ApprovedBy: "local-user",
						})
						s.Locks.Release(th.Workspace, th.ID)
						s.Toast("warn", "已拒绝该命令执行请求")
					}
					return
				}
			}
		}
	}
}

// AddContext attaches a unique ContextRef chip to the composer.
func (s *AppState) AddContext(ref agent.ContextRef) {
	for _, existing := range s.DraftCtx {
		if ref.Kind == "img" && ref.ImagePath != "" {
			if existing.Kind == "img" && existing.ImagePath == ref.ImagePath {
				return
			}
			continue
		}
		if existing.Kind == ref.Kind && existing.Label == ref.Label {
			return
		}
	}
	s.DraftCtx = append(s.DraftCtx, ref)
}

// CompactedTreeNode represents a directory/file node with single-child dir chain merging (F-ED-01, F-CH-07).
type CompactedTreeNode struct {
	Name     string
	FullPath string
	IsDir    bool
	Count    int
	Children []*CompactedTreeNode
}

// BuildFileTree builds a sorted, single-child-compacted directory tree from file paths.
func BuildFileTree(paths []string) []*CompactedTreeNode {
	type rawNode struct {
		name     string
		fullPath string
		isDir    bool
		children map[string]*rawNode
	}
	root := &rawNode{isDir: true, children: map[string]*rawNode{}}
	for _, p := range paths {
		parts := strings.Split(filepath.ToSlash(p), "/")
		cur := root
		acc := ""
		for i, part := range parts {
			if acc == "" {
				acc = part
			} else {
				acc += "/" + part
			}
			isDir := i < len(parts)-1
			child, ok := cur.children[part]
			if !ok {
				child = &rawNode{name: part, fullPath: acc, isDir: isDir, children: map[string]*rawNode{}}
				cur.children[part] = child
			}
			cur = child
		}
	}

	var convert func(r *rawNode) *CompactedTreeNode
	convert = func(r *rawNode) *CompactedTreeNode {
		node := &CompactedTreeNode{Name: r.name, FullPath: r.fullPath, IsDir: r.isDir}
		if !r.isDir {
			node.Count = 1
			return node
		}
		// Compact single-child directory chains (e.g. internal/refund or src/features/refund)
		cur := r
		for cur.isDir && len(cur.children) == 1 {
			var only *rawNode
			for _, ch := range cur.children {
				only = ch
			}
			if !only.isDir {
				break
			}
			node.Name = node.Name + "/" + only.name
			node.FullPath = only.fullPath
			cur = only
		}
		var dirs, files []*CompactedTreeNode
		for _, ch := range cur.children {
			cn := convert(ch)
			node.Count += cn.Count
			if cn.IsDir {
				dirs = append(dirs, cn)
			} else {
				files = append(files, cn)
			}
		}
		sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name < dirs[j].Name })
		sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
		node.Children = append(dirs, files...)
		return node
	}

	var topDirs, topFiles []*CompactedTreeNode
	for _, ch := range root.children {
		cn := convert(ch)
		if cn.IsDir {
			topDirs = append(topDirs, cn)
		} else {
			topFiles = append(topFiles, cn)
		}
	}
	sort.Slice(topDirs, func(i, j int) bool { return topDirs[i].Name < topDirs[j].Name })
	sort.Slice(topFiles, func(i, j int) bool { return topFiles[i].Name < topFiles[j].Name })
	return append(topDirs, topFiles...)
}

// ActiveDiffStats returns total changed files, +added, and -removed lines for the active workspace.
func (s *AppState) ActiveDiffStats() (files, added, removed int) {
	for _, d := range s.WorkspaceDiffs() {
		files++
		added += d.Added
		removed += d.Removed
	}
	return
}

// StagedCount returns (staged, total) counts for the active workspace in Changes panel.
func (s *AppState) StagedCount() (staged, total int) {
	diffs := s.WorkspaceDiffs()
	total = len(diffs)
	for _, d := range diffs {
		if d.Staged {
			staged++
		}
	}
	return
}
