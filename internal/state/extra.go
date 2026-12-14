package state

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"omni/internal/editorx"
	"omni/internal/policy"
	"omni/internal/view/dock"
	"omni/internal/workspace"
)

// Extra state fields and workspace-collaboration logic for F-WS-03~26, F-NV, F-BL, F-SH, F-HT, F-RC, F-ST.

// WorkspaceBackNotice holds the F-WS-03 "右侧已切换到 … [返回]" toast/banner state.
type WorkspaceBackNotice struct {
	Visible    bool
	Message    string
	PrevWS     workspace.ID
	PrevThread string
}

// WriteGuardPrompt holds the F-WS-20 write-lock conflict dialog state.
type WriteGuardPrompt struct {
	TargetWS     workspace.ID
	HolderThread string
	HolderTitle  string
	PendingText  string
	FromNew      bool
}

// ParallelPrompt holds the F-WS-26 "并行尝试多个方案…" modal state.
type ParallelPrompt struct {
	ParentID string
	Count    int
	Ideas    [4]string
	Models   [4]string
}

// LangPackItem describes one of the 11 language packs in Settings › 语言与框架 (F-LG-04).
type LangPackItem struct {
	ID         string
	Name       string
	BuiltIn    bool
	Installed  bool
	LSP        string
	DAP        string
	TestRunner string
	Exts       string
	CompatNote string
}

// CustomAPIDraft holds the form fields for adding a custom API provider in Settings › 模型与接入 (F-PV-02).
type CustomAPIDraft struct {
	Name       string
	Protocol   string // "Anthropic Messages" | "OpenAI 兼容"
	BaseURL    string
	APIKey     string
	ModelsCSV  string
	TestStatus string
}

// SFTPModalState holds dialogs for SFTP Mkdir, Rename, and Chmod (F-SH-12).
type SFTPModalState struct {
	MkdirName  string
	RenameFrom string
	RenameTo   string
	ChmodName  string
	ChmodMode  int // e.g. 0644
}

// OpenContextMenu opens the floating context menu modal with the given title and items.
func (s *AppState) OpenContextMenu(title string, items []ContextMenuItem) {
	s.ContextMenuTitle = title
	s.ContextMenuItems = items
	s.ContextMenuX = s.PointerX
	s.ContextMenuY = s.PointerY
	s.ContextMenuAnchored = s.PointerValid
	s.Modal = ModalContextMenu
}

// RecordNav records a cursor location in the active workspace's navigation history (⌘[ / ⌘]).
func (s *AppState) RecordNav(file string, line int) {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.IDE == nil || file == "" {
		return
	}
	if line <= 0 {
		line = 1
	}
	h := ws.IDE.NavHistory
	if len(h) > 0 && ws.IDE.NavIdx >= 0 && ws.IDE.NavIdx < len(h) {
		cur := h[ws.IDE.NavIdx]
		if cur.File == file && cur.Line == line {
			return
		}
		h = h[:ws.IDE.NavIdx+1]
	}
	h = append(h, workspace.Pos{File: file, Line: line})
	if len(h) > 50 {
		h = h[len(h)-50:]
	}
	ws.IDE.NavHistory = h
	ws.IDE.NavIdx = len(h) - 1
}

// NavBack navigates back in the active workspace's code navigation history (⌘[).
func (s *AppState) NavBack() bool {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.IDE == nil || ws.IDE.NavIdx <= 0 || len(ws.IDE.NavHistory) == 0 {
		return false
	}
	ws.IDE.NavIdx--
	pos := ws.IDE.NavHistory[ws.IDE.NavIdx]
	s.openFileNoNav(pos.File, pos.Line)
	return true
}

// NavForward navigates forward in the active workspace's code navigation history (⌘]).
func (s *AppState) NavForward() bool {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.IDE == nil || ws.IDE.NavIdx+1 >= len(ws.IDE.NavHistory) {
		return false
	}
	ws.IDE.NavIdx++
	pos := ws.IDE.NavHistory[ws.IDE.NavIdx]
	s.openFileNoNav(pos.File, pos.Line)
	return true
}

func (s *AppState) openFileNoNav(relPath string, line int) {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.IDE == nil {
		return
	}
	s.ForeignFileWS = ""
	s.EditorCodeCollapsed = false
	s.EditorLastSubPane = ""
	ws.IDE.ActiveFile = relPath
	if line > 0 {
		ws.IDE.CursorLine = line
	}
	ed := s.EnsureEditorState(ws.Project, relPath)
	if ed != nil && line > 0 && line <= ed.Buffer.LineCount() {
		ed.GoTo(editor.Pos{Line: line - 1, Col: 0})
		ed.ScrollTo(line - 1)
	}
	s.ActivateTool(dock.ToolEditor, false)
}

// WorkspaceDiffs returns the uncommitted diffs belonging to the currently active workspace (F-CH-12).
func (s *AppState) WorkspaceDiffs() []*DiffFile {
	wsID := s.Win.Workspace
	if wsID == "" {
		return s.Diffs
	}
	if list, ok := s.DiffsByWS[wsID]; ok {
		return list
	}
	return nil
}

// FilteredWorkspaceDiffs applies the optional ChangesThreadFilter when multiple threads share a workspace.
func (s *AppState) FilteredWorkspaceDiffs() []*DiffFile {
	list := s.WorkspaceDiffs()
	if s.ChangesThreadFilter == "" || s.ChangesThreadFilter == "all" {
		return list
	}
	var out []*DiffFile
	for _, d := range list {
		if d.ThreadID == s.ChangesThreadFilter {
			out = append(out, d)
		}
	}
	return out
}

// WorkspaceThreads returns all non-archived threads sharing wsID.
func (s *AppState) WorkspaceThreads(wsID workspace.ID) []*Thread {
	var out []*Thread
	for _, t := range s.Threads {
		if !t.Archived && t.Workspace == wsID {
			out = append(out, t)
		}
	}
	return out
}

// BackgroundProcesses returns workspaces (other than active) that have active run/debug processes (F-WS-11).
func (s *AppState) BackgroundProcesses() []*workspace.Workspace {
	var out []*workspace.Workspace
	for _, ws := range s.Workspaces {
		if ws.ID == s.Win.Workspace || ws.IDE == nil || ws.IDE.RunningProc == "" {
			continue
		}
		out = append(out, ws)
	}
	return out
}

// LaunchParallelAttempts creates 2–4 child threads in independent worktrees and appends
// an interactive "并行方案" card to the parent thread (F-WS-26).
func (s *AppState) LaunchParallelAttempts() {
	var parent *Thread
	for _, t := range s.Threads {
		if t.ID == s.Parallel.ParentID {
			parent = t
			break
		}
	}
	if parent == nil {
		parent = s.ActiveThread()
	}
	if parent == nil {
		return
	}
	n := s.Parallel.Count
	if n < 2 {
		n = 2
	}
	if n > 4 {
		n = 4
	}
	letters := []string{"A", "B", "C", "D"}
	var attempts []AttemptItem
	for i := 0; i < n; i++ {
		idea := strings.TrimSpace(s.Parallel.Ideas[i])
		if idea == "" {
			idea = fmt.Sprintf("方案 %s 实现思路", letters[i])
		}
		modelID := s.Parallel.Models[i]
		if modelID == "" {
			modelID = s.ActiveModel
		}
		wtName := fmt.Sprintf("wt-%s-%s", parent.ID, strings.ToLower(letters[i]))
		wsID := workspace.ID(parent.Project + "@" + wtName)
		s.Workspaces[wsID] = &workspace.Workspace{
			ID: wsID, Project: parent.Project, Name: wtName, Kind: workspace.KindWorktree,
			Dir: "~/.omni/worktrees/omni-" + wtName, Branch: fmt.Sprintf("omni/try-%s-%s", parent.ID, strings.ToLower(letters[i])),
			Tier: workspace.TierWarm, MemMB: 160, LastUse: time.Now(),
			IDE: &workspace.IDEState{OpenFiles: []string{"internal/refund/calc.go"}, ActiveFile: "internal/refund/calc.go", CursorLine: 20},
		}
		childID := fmt.Sprintf("%s_try_%s", parent.ID, strings.ToLower(letters[i]))
		st := "pass"
		if i == 2 {
			st = "fail"
		}
		add, del := 18+i*7, 4+i*2
		child := &Thread{
			ID: childID, Project: parent.Project, Title: fmt.Sprintf("方案 %s · %s", letters[i], idea),
			Status: "done", Provider: s.ActiveProv, Model: modelID, Effort: s.ActiveEffort, Perm: policy.Auto,
			Env: "worktree", Workspace: wsID, Branch: s.Workspaces[wsID].Branch,
			TimeLabel: "刚刚", Added: add, Removed: del, ParentID: parent.ID, AttemptTag: letters[i],
			Messages: []ThreadMessage{
				{ID: childID + "_o", Role: "origin", Text: fmt.Sprintf("并行方案 %s · 独立 Worktree %s", letters[i], wtName)},
				{ID: childID + "_a", Role: "agent", Provider: s.ActiveProv, Model: modelID, Meta: "Worktree · 完成", Blocks: []MessageBlock{
					{Kind: "text", Text: fmt.Sprintf("已完成方案 %s（%s），改动 +%d −%d。", letters[i], idea, add, del)},
				}},
			},
		}
		s.Threads = append(s.Threads, child)
		attempts = append(attempts, AttemptItem{
			Letter: letters[i], Idea: idea, Model: modelID, Worktree: wtName,
			Status: st, Added: add, Removed: del, ThreadID: childID,
		})
	}
	parent.Messages = append(parent.Messages, ThreadMessage{
		ID: fmt.Sprintf("att_%d", time.Now().UnixNano()), Role: "agent",
		Provider: parent.Provider, Model: parent.Model, Meta: fmt.Sprintf("并行尝试 %d 个方案", n),
		Blocks: []MessageBlock{{Kind: "attempts", Title: "并行方案对比", Attempts: attempts}},
	})
	s.Modal = ModalNone
	s.Toast("ok", fmt.Sprintf("已在 %d 个独立 Worktree 中完成并行方案对比（右侧未切换）", n))
}

// AdoptAttempt merges the chosen attempt into parent workspace, archives sibling attempts, and recycles worktrees (F-WS-26).
func (s *AppState) AdoptAttempt(parentID, chosenThreadID string) {
	archived := 0
	for _, t := range s.Threads {
		if t.ParentID == parentID {
			if t.ID != chosenThreadID {
				t.Archived = true
				archived++
			}
			// Recycle temporary attempt worktrees
			if ws, ok := s.Workspaces[t.Workspace]; ok && ws.Kind == workspace.KindWorktree {
				delete(s.Workspaces, t.Workspace)
			}
		}
	}
	s.Toast("ok", fmt.Sprintf("已采用所选方案并合并到主工作区，其余 %d 个方案已归档、Worktree 已回收", archived))
}

// AttachWorkspaceToActiveThread attaches wsID (ro or rw) to the active thread (F-WS-22).
func (s *AppState) AttachWorkspaceToActiveThread(wsID workspace.ID, mode string) {
	th := s.ActiveThread()
	if th == nil || wsID == th.Workspace {
		return
	}
	for i := range th.Attached {
		if th.Attached[i].Workspace == wsID {
			th.Attached[i].Mode = mode
			return
		}
	}
	th.Attached = append(th.Attached, workspace.AttachedRef{Workspace: wsID, Mode: mode})
	s.Toast("ok", fmt.Sprintf("已以 %s 方式附加工作区 %s", mode, wsID))
}

// ResolveWriteGuard handles the user's choice in the F-WS-20 write-lock protection dialog:
// "worktree" (new worktree), "queue" (enqueue after holder), or "readonly" (read-only turn).
func (s *AppState) ResolveWriteGuard(choice string) {
	wg := s.WriteGuard
	s.Modal = ModalNone
	if wg.PendingText == "" {
		return
	}
	switch choice {
	case "worktree":
		wtName := fmt.Sprintf("wt-auto-%d", time.Now().Unix()%1000)
		wsID := workspace.ID(s.ProjectID + "@" + wtName)
		s.Workspaces[wsID] = &workspace.Workspace{
			ID: wsID, Project: s.ProjectID, Name: wtName, Kind: workspace.KindWorktree,
			Dir: "~/.omni/worktrees/omni-" + wtName, Branch: "omni/" + wtName,
			Tier: workspace.TierCurrent, MemMB: 180, LastUse: time.Now(),
			IDE: &workspace.IDEState{OpenFiles: []string{"internal/refund/calc.go"}, ActiveFile: "internal/refund/calc.go", CursorLine: 1},
		}
		s.ActiveEnv = "worktree"
		s.Win.Switch(wsID)
		s.SubmitComposer(wg.PendingText)
		s.Toast("ok", "已在新 Worktree "+wtName+" 中独立启动任务")
	case "queue":
		th := &Thread{
			ID: fmt.Sprintf("t_q_%d", time.Now().UnixNano()%10000), Project: s.ProjectID,
			Title: wg.PendingText, Status: "queued", Provider: s.ActiveProv, Model: s.ActiveModel,
			Effort: s.ActiveEffort, Perm: s.ActivePerm, Env: "local", Workspace: wg.TargetWS,
			Branch: "fix/refund-precision", TimeLabel: "刚刚",
			Messages: []ThreadMessage{{ID: "qm1", Role: "user", Text: wg.PendingText}},
		}
		s.Threads = append([]*Thread{th}, s.Threads...)
		s.Locks.Enqueue(wg.TargetWS, th.ID)
		s.ThreadID = th.ID
		s.View = "thread"
		s.DraftText = ""
		s.Toast("info", "已加入工作区写入队列，前一个线程完成后自动开始")
	case "readonly":
		oldPerm := s.ActivePerm
		s.ActivePerm = policy.ReadOnly
		s.SubmitComposer(wg.PendingText)
		if th := s.ActiveThread(); th != nil {
			th.ReadOnly = true
		}
		s.ActivePerm = oldPerm
		s.Toast("info", "本轮以只读模式运行，不修改工作区文件")
	}
}

// SeedExtraData populates per-workspace diffs, language packs, blame entries, and navigation history.
func seedExtraState(s *AppState) {
	s.DiffsByWS = map[workspace.ID][]*DiffFile{
		"order-service@omni-wt-refund": s.Diffs,
		"order-service@main": {
			makeSimpleDiff("internal/export/cursor.go", "M", 98, 28, true, "t2",
				"package export\n\nfunc ListOrders(offset, limit int) []Order { return nil }\n",
				"package export\n\n// Keyset cursor pagination avoids deep OFFSET scans.\nfunc ListOrdersByCursor(afterTime int64, afterID int64, limit int) ([]Order, string) {\n\treturn nil, \"\"\n}\n"),
			makeSimpleDiff("api/orders.http", "M", 26, 10, false, "t7",
				"### 导出订单\nGET /orders/export?page=1\n",
				"### 游标分页导出订单\nGET /orders/export?cursor={{nextCursor}}&limit=50\nAuthorization: Bearer {{token}}\n"),
		},
		"order-service@omni-wt-grpc": {
			makeSimpleDiff("go.mod", "M", 3, 3, true, "t3",
				"require google.golang.org/grpc v1.65.0\n",
				"require google.golang.org/grpc v1.67.1\n"),
		},
		"admin-web@omni-wt-dialog": {
			makeSimpleDiff("src/features/refund/RefundDialog.tsx", "M", 44, 12, false, "t5",
				"export function RefundDialog() { return <dialog>全额退款</dialog>; }\n",
				"export function RefundDialog({ items }: Props) {\n  return <dialog>支持按商品勾选部分退款 ({items.length})</dialog>;\n}\n"),
		},
	}

	s.LangPacks = []*LangPackItem{
		{ID: "go", Name: "Go", BuiltIn: true, Installed: true, LSP: "gopls", DAP: "Delve (dlv)", TestRunner: "go test", Exts: "内置", CompatNote: "完全兼容"},
		{ID: "ts", Name: "TypeScript / JavaScript", BuiltIn: true, Installed: true, LSP: "tsserver", DAP: "js-debug (9229)", TestRunner: "Vitest / Jest", Exts: "内置", CompatNote: "完全兼容"},
		{ID: "java", Name: "Java / Kotlin", BuiltIn: false, Installed: false, LSP: "Eclipse JDT LS", DAP: "java-debug (5005)", TestRunner: "JUnit 5 / Gradle", Exts: "redhat.java + vscjava.vscode-java-debug + test + gradle", CompatNote: "完全兼容（Open VSX 启动清单）"},
		{ID: "python", Name: "Python", BuiltIn: false, Installed: true, LSP: "basedpyright + Ruff", DAP: "debugpy (5678)", TestRunner: "pytest / unittest", Exts: "detachhead.basedpyright + ms-python.debugpy + charliermarsh.ruff", CompatNote: "开源替代 Pylance，完全兼容"},
		{ID: "shell", Name: "Shell / SQL / YAML / Proto", BuiltIn: true, Installed: true, LSP: "bash-ls / yaml-ls / buf", DAP: "—", TestRunner: "bats", Exts: "内置", CompatNote: "完全兼容"},
		{ID: "rust", Name: "Rust", BuiltIn: false, Installed: false, LSP: "rust-analyzer", DAP: "CodeLLDB", TestRunner: "cargo test", Exts: "rust-lang.rust-analyzer + vadimcn.vscode-lldb", CompatNote: "完全兼容"},
		{ID: "cpp", Name: "C / C++", BuiltIn: false, Installed: false, LSP: "clangd", DAP: "CodeLLDB", TestRunner: "CTest / GoogleTest", Exts: "llvm-vs-code-extensions.vscode-clangd", CompatNote: "完全兼容"},
		{ID: "php", Name: "PHP", BuiltIn: false, Installed: false, LSP: "Intelephense", DAP: "Xdebug", TestRunner: "PHPUnit", Exts: "bmewburn.vscode-intelephense-client", CompatNote: "完全兼容"},
		{ID: "ruby", Name: "Ruby", BuiltIn: false, Installed: false, LSP: "Ruby LSP", DAP: "rdbg", TestRunner: "RSpec", Exts: "shopify.ruby-lsp", CompatNote: "完全兼容"},
		{ID: "csharp", Name: "C#", BuiltIn: false, Installed: false, LSP: "OmniSharp", DAP: "netcoredbg", TestRunner: "dotnet test", Exts: "OmniSharp + netcoredbg（开源替代 C# Dev Kit）", CompatNote: "部分兼容（不含微软专有重构）"},
	}

	s.Parallel = ParallelPrompt{
		Count: 3,
		Ideas: [4]string{
			"整单汇总后按最大余数法分摊折让",
			"引入 decimal.Decimal 定点数计算器",
			"在数据库侧用 NUMERIC(12,2) 视图校验",
			"逐项分摊并把尾差归入最后一件商品",
		},
		Models: [4]string{"claude-opus-5-5", "gpt-5-codex", "gemini-2.5-pro", "claude-sonnet-5-5"},
	}

	s.CustomAPI = CustomAPIDraft{
		Protocol:  "OpenAI 兼容",
		BaseURL:   "https://gateway.company.internal/v1",
		ModelsCSV: "qwen3-coder-plus, deepseek-r1",
	}

	s.SFTPModal = SFTPModalState{ChmodMode: 0o644}
	s.DebugEvalExpr = "rem * 2 >= orderTotal"
	s.DebugEvalResult = "true (bool)"
}

func makeSimpleDiff(path, status string, add, del int, staged bool, threadID, oldT, newT string) *DiffFile {
	lang := editorx.LanguageForFile(path)
	ob := editor.NewBuffer(oldT)
	nb := editor.NewBuffer(newT)
	if lang != nil {
		ob.SetLanguage(lang)
		nb.SetLanguage(lang)
	}
	ds := &editor.DiffState{Old: ob, New: nb, Layout: editor.DiffSplit, HunkActions: true, FitContent: true}
	return &DiffFile{
		Path: path, Status: status, Added: add, Removed: del, Staged: staged,
		ThreadID: threadID, AgentMade: threadID != "", OldText: oldT, NewText: newT,
		DiffLoaded: true, DiffState: ds,
	}
}
