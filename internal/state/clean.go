package state

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"omni/internal/editorx"
	"omni/internal/gitx"
	"omni/internal/httpc"
	"omni/internal/i18n"
	"omni/internal/policy"
	"omni/internal/runcfg"
	"omni/internal/secrets"
	sshx "omni/internal/ssh"
	"omni/internal/view/dock"
	"omni/internal/workspace"
)

// NewCleanState returns a production-ready AppState with ZERO pre-filled mock data.
// Users open real local projects, connect real DB/SSH/HTTP resources, and start real threads.
func NewCleanState() *AppState {
	cwd, _ := os.Getwd()
	s := &AppState{
		Locale:               "zh-CN",
		Layout:               dock.DefaultLayout(),
		Policy:               policy.DefaultPolicy(),
		Vault:                secrets.NewVault("dev.omni.ide", false),
		Locks:                workspace.NewWriteLocks(),
		Changes:              editorx.NewChangeTracker(),
		View:                 "newthread",
		KeymapScheme:         "mac",
		Workspaces:           map[workspace.ID]*workspace.Workspace{},
		ExpandedProjs:        map[string]bool{},
		ActiveProv:           "claude",
		ActiveModel:          "claude-sonnet-4-6",
		ProvLastModel:        map[string]string{},
		ActiveEffort:         "高",
		ActivePerm:           policy.Auto,
		ActiveEnv:            "local",
		EditorStates:         map[string]*editor.State{},
		ExternalFiles:        map[string]ExternalFile{},
		NavPopupPreview:      true,
		EditorTreeOpen:        true,
		MDViewMode:            "preview",
		MDOutlineOpen:         true,
		MDActiveHeading:       -1,
		MDScrollTargetOrdinal: -1,
		FileTreeJavaPkgMode:   "auto",
		AgentBannerDismissed: map[string]bool{},
		BlameOn:              false,
		BlameScope:           "cur",
		BlameAuthor:          true,
		BlameDate:            true,
		BlameSummary:         true,
		BlameHash:            false,
		BlameDateFmt:         "rel",
		BlameAgent:           true,
		DiffsByWS:            map[workspace.ID][]*DiffFile{},
		ChangesTreeMode:      "dir",
		ChangesTreeW:         240,
		ChangesCollapsedDirs: map[string]bool{},
		PreCommitTest:        false,
		PreCommitAI:          false,
		GitTreeOpen:          true,
		GitDetailOpen:        true,
		GitBranchesW:         210,
		GitLogPct:            60,
		GitDetailVPct:        58,
		BranchGroupByPrefix:  true,
		BranchShowRecent:     true,
		BranchShowTags:       true,
		BranchCollapsed:      map[string]bool{},
		CheckoutChoice:       "smart",
		ResetMode:            "mixed",
		DebugActive:          false,
		DebugTopTab:          "debugger",
		DebugFramesPct:       38,
		DebugSubTab:          "vars",
		DebugLayout:          "auto",
		DebugSrcMode:         "auto",
		DebugWatchPane:       false,
		DebugConsolePane:     false,
		RunTestTreeW:         220,
		JVMode:               "tree",
		JVExpanded:           map[string]bool{"$": true},
		JVParsedStr:          map[string]bool{},
		SSHTab:               "term",
		SFTPPath:             "/",
		SFTPHistory:          []string{"/"},
		SFTPSortCol:          "name",
		SFTPSortAsc:          true,
		SFTPSelected:         map[string]bool{},
		SFTPFS:               map[string][]SFTPEntry{},
		HTTPTreeOpen:         true,
		HTTPTreeMode:         "dir",
		HTTPEnvs: []httpc.Environment{
			{Name: "dev", Color: "#6f8cff", Prefix: "http://localhost:8080", Vars: map[string]httpc.VarValue{}},
			{Name: "staging", Color: "#e6b450", Prefix: "https://staging.example.com", Vars: map[string]httpc.VarValue{}},
			{Name: "prod", Color: "#f2646a", Prefix: "https://api.example.com", Production: true, Vars: map[string]httpc.VarValue{}},
		},
		HTTPActiveEnv:  "dev",
		HTTPSharedVars: map[string]httpc.VarValue{},
		HTTPRuntime:    map[string]string{},
		HTTPRuntimeSrc: map[string]string{},
		HTTPResponses:  map[string]*httpc.Response{},
		HTTPReqStatus:  map[string]int{},
		HTTPRespTab:    "body",
		HTTPEnvMgrTab:  "dev",
		FindScope:         "all",
		FindGroupKind:     true,
		FindGroupDir:      true,
		FindShowTests:     true,
		FindShowComments:  true,
		FindShowPreview:   true,
		FindPreviewPct:    56,
		FindCollapsedGrps: map[string]bool{},
		TermSessions: []*TermSession{
			{ID: "term-1", Title: "Local", Cwd: cwd, Branch: detectTermGitBranch(cwd), FocusPrompt: true},
		},
		TermActiveID:      "term-1",
		AutoTab:           "sched",
		WfZoom:            1.0,
		WfSelectedEdge:    -1,
		WfSnapGrid:        true,
		WfPaletteOpen:     true,
		WfInspectorOpen:   true,
		ExtTab:             "market",
		MarketInstallScope: "全局",
		RunCfgTab:         "cfg",
		SettingsPage:          "general",
		SettingsCollapsedGrps: map[string]bool{},
		LangAutoDetect:        true,
		LangAgentLSP:          true,
		LangIdleSleep:         true,
		LangSDKByProj:         map[string]string{},
		ProjectSDKs:           map[string]map[string]string{},
		CustomSDKs:            map[string][]runcfg.SDKOption{},
		DetectedLangsCache:    map[string][]runcfg.DetectedProjectLang{},
		SETab:             "all",
		NewBranchCheckout: true,
		OpenProjTab:       "local",
		CloneBaseDir:      defaultCloneBaseDir(),
		Parallel: ParallelPrompt{
			Count:  2,
			Models: [4]string{"claude-opus-4-6", "gpt-5-codex", "gemini-3-pro", "claude-sonnet-4-6"},
		},
		CustomAPI: CustomAPIDraft{
			Protocol: "OpenAI 兼容",
		},
		SFTPModal: SFTPModalState{ChmodMode: 0o644},
	}

	// Start with only Editor visible in Main dock (no mock bottom debug dock open)
	s.Layout.Active[dock.SideBottom] = ""
	s.Layout.Hidden[dock.SideBottom] = true

	s.SFTPTxQueue = sshx.NewQueue(3, func() { s.Notify() })
	s.Providers = detectCLIProviders()
	s.syncDefaultProvider()
	s.LangPacks = defaultLangPacks()
	s.InitSkillMarketplace()
	s.Settings = initSettingsSession(s)
	return s
}

// SetLocale changes the active UI language immediately ("zh-CN" or "en").
func (s *AppState) SetLocale(loc string) {
	if loc == "en" || loc == "English" {
		s.Locale = "en"
		i18n.Set("en")
		if s.Settings != nil {
			s.Settings.Set("app.locale", "English")
		}
		return
	}
	s.Locale = "zh-CN"
	i18n.Set("zh-CN")
	if s.Settings != nil {
		s.Settings.Set("app.locale", "简体中文")
	}
}

func defaultLangPacks() []*LangPackItem {
	dirs := cliSearchDirs()
	hasJDK := len(runcfg.DiscoverLocalJDKs()) > 0
	if !hasJDK {
		_, mvnPath := findCLIBinary([]string{"mvn"}, dirs)
		hasJDK = mvnPath != ""
	}
	_, pyPath := findCLIBinary([]string{"python3", "python"}, dirs)
	_, cargoPath := findCLIBinary([]string{"cargo", "rustc"}, dirs)
	_, clangPath := findCLIBinary([]string{"clang", "gcc"}, dirs)
	return []*LangPackItem{
		{ID: "go", Name: "Go", BuiltIn: true, Installed: true, LSP: "gopls", DAP: "Delve (dlv)", TestRunner: "go test", Exts: "Built-in", CompatNote: "Built-in"},
		{ID: "ts", Name: "TypeScript / JavaScript", BuiltIn: true, Installed: true, LSP: "tsserver", DAP: "js-debug (9229)", TestRunner: "Vitest / Jest", Exts: "Built-in", CompatNote: "Built-in"},
		{ID: "shell", Name: "Shell / SQL / YAML / Proto", BuiltIn: true, Installed: true, LSP: "bash-ls / yaml-ls / buf", DAP: "—", TestRunner: "bats", Exts: "Built-in", CompatNote: "Built-in"},
		{ID: "java", Name: "Java / Kotlin", BuiltIn: false, Installed: hasJDK, LSP: "Eclipse JDT LS", DAP: "JDWP (5005)", TestRunner: "JUnit 5 / Maven / Gradle", Exts: "redhat.java + java-debug", CompatNote: "Open VSX"},
		{ID: "python", Name: "Python", BuiltIn: false, Installed: pyPath != "", LSP: "basedpyright + Ruff", DAP: "debugpy (5678)", TestRunner: "pytest / unittest", Exts: "basedpyright + debugpy", CompatNote: "Open VSX"},
		{ID: "rust", Name: "Rust", BuiltIn: false, Installed: cargoPath != "", LSP: "rust-analyzer", DAP: "CodeLLDB", TestRunner: "cargo test", Exts: "rust-analyzer + CodeLLDB", CompatNote: "Open VSX"},
		{ID: "cpp", Name: "C / C++", BuiltIn: false, Installed: clangPath != "", LSP: "clangd", DAP: "CodeLLDB", TestRunner: "CTest / GoogleTest", Exts: "vscode-clangd", CompatNote: "Open VSX"},
		{ID: "php", Name: "PHP", BuiltIn: false, Installed: false, LSP: "Intelephense", DAP: "Xdebug", TestRunner: "PHPUnit", Exts: "intelephense", CompatNote: "Open VSX"},
		{ID: "ruby", Name: "Ruby", BuiltIn: false, Installed: false, LSP: "Ruby LSP", DAP: "rdbg", TestRunner: "RSpec", Exts: "ruby-lsp", CompatNote: "Open VSX"},
		{ID: "csharp", Name: "C#", BuiltIn: false, Installed: false, LSP: "OmniSharp", DAP: "netcoredbg", TestRunner: "dotnet test", Exts: "OmniSharp + netcoredbg", CompatNote: "Open VSX"},
	}
}

// OpenLocalProject scans a real directory on disk, creates its workspace, and loads real Git metadata.
func (s *AppState) OpenLocalProject(dir string) error {
	return s.openLocalProject(dir, false)
}

func (s *AppState) openLocalProject(dir string, silent bool) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return fmt.Errorf("%s", i18n.L("请输入项目目录路径", "Please enter a project directory path"))
	}
	if strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, dir[2:])
		}
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf(i18n.L("目录不存在: %s", "Directory not found: %s"), absDir)
	}

	// If this exact directory is already open, switch to its existing workspace cleanly
	// instead of wiping open files and breakpoints.
	cleanAbs := filepath.Clean(absDir)
	for _, existing := range s.Projects {
		if existing != nil && existing.Path != "" && filepath.Clean(existing.Path) == cleanAbs {
			wsID := workspace.ID(existing.ID + "@main")
			if ws := s.Workspaces[wsID]; ws != nil {
				s.SwitchWorkspace(wsID)
				return nil
			}
		}
	}

	name := filepath.Base(absDir)
	id := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
	if existing := s.ProjectByID(id); existing != nil && existing.Path != "" && filepath.Clean(existing.Path) != cleanAbs {
		parent := strings.ToLower(strings.ReplaceAll(filepath.Base(filepath.Dir(cleanAbs)), " ", "-"))
		id = parent + "-" + id
	}
	abbr := makeProjectAbbr(name)
	colors := []string{"#6f8cff", "#4cc38a", "#a98bff", "#f08c4a", "#3fb6c8", "#f2646a"}
	col := colors[len(s.Projects)%len(colors)]

	langName, langID := detectProjectLang(absDir)
	langReady := false
	for _, lp := range s.LangPacks {
		if lp.ID == langID && lp.Installed {
			langReady = true
			break
		}
	}

	files := map[string]string{}
	var httpFiles []string
	var firstFile string
	totalCount := 0
	// Fast metadata walk for Search Everywhere / .http discovery (never reads file bytes eagerly).
	// The Project File Tree itself reads directories directly from disk via Project.ReadDir() so
	// 100% of files, subdirectories, dotfiles, binary/large files, and empty folders are always visible.
	_ = filepath.WalkDir(absDir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		base := d.Name()
		if d.IsDir() {
			if base == ".git" || base == "node_modules" || base == "vendor" || base == ".venv" || base == "target" || base == "dist" || base == "build" || base == ".next" {
				return filepath.SkipDir
			}
			return nil
		}
		if base == ".DS_Store" {
			return nil
		}
		rel, err := filepath.Rel(absDir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		totalCount++
		if len(files) < 5000 {
			files[rel] = ""
		}
		if strings.HasSuffix(rel, ".http") || strings.HasSuffix(rel, ".rest") {
			httpFiles = append(httpFiles, rel)
		}
		if firstFile == "" && !strings.HasPrefix(rel, ".") && (strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, ".ts") || strings.HasSuffix(rel, ".tsx") || strings.HasSuffix(rel, ".py") || strings.HasSuffix(rel, ".java") || strings.HasSuffix(rel, ".md") || strings.HasSuffix(rel, ".yaml") || strings.HasSuffix(rel, ".json")) {
			firstFile = rel
		}
		return nil
	})
	if firstFile == "" {
		for k := range files {
			firstFile = k
			break
		}
	}
	sort.Strings(httpFiles)

	branch := ""
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	gc := gitx.New(absDir)
	if b, err := gc.CurrentBranch(ctx); err == nil {
		branch = b
	}

	proj := s.ProjectByID(id)
	if proj == nil {
		proj = &Project{
			ID: id, Abbr: abbr, Name: name, Color: col, Path: absDir,
			Lang: langName, LangID: langID, Branch: branch,
			LangReady: langReady, LangBanner: !langReady,
			DiskBacked: true, DirCache: map[string][]DiskEntry{}, Files: files,
		}
		s.Projects = append(s.Projects, proj)
	} else {
		proj.Path = absDir
		proj.DiskBacked = true
		proj.DirCache = map[string][]DiskEntry{}
		proj.Files = files
		proj.Branch = branch
	}
	if s.DetectedLangsCache != nil {
		delete(s.DetectedLangsCache, proj.ID)
	}
	s.LoadProjectSDKsFor(proj)

	wsID := workspace.ID(id + "@main")
	openFiles := []string{}
	if firstFile != "" {
		openFiles = []string{firstFile}
	}
	openDirs := map[string]bool{}
	if firstFile != "" {
		parts := strings.Split(firstFile, "/")
		for i := 1; i < len(parts); i++ {
			openDirs[strings.Join(parts[:i], "/")] = true
		}
	}
	s.Workspaces[wsID] = &workspace.Workspace{
		ID: wsID, Project: id, Name: i18n.L("主工作树", "Main Tree"), Kind: workspace.KindLocal,
		Dir: absDir, Branch: branch, Tier: workspace.TierCurrent, LastUse: time.Now(),
		IDE: &workspace.IDEState{
			OpenFiles:   openFiles,
			ActiveFile:  firstFile,
			CursorLine:  1,
			OpenDirs:    openDirs,
			Breakpoints: map[string][]int{},
		},
	}

	// Preserve outgoing project's active Run/Debug selections before switching to newly opened project
	if prevProj := s.ProjectID; prevProj != "" && prevProj != id {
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

	s.ProjectID = id
	s.ClearCmdHover()
	s.ActiveRunID = ""
	s.RunActiveID = ""
	s.DebugActiveID = ""
	s.syncActiveDebugFields(nil)
	s.RunningProc = false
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
	s.Diffs = nil
	s.CommitMsg = ""
	if branch == "" && s.ActiveEnv != "local" {
		s.ActiveEnv = "local"
	}
	s.ExpandedProjs[id] = true
	s.Win.Workspace = wsID
	s.HTTPFiles = httpFiles
	if len(httpFiles) > 0 {
		s.HTTPActiveFile = httpFiles[0]
	}
	if firstFile != "" {
		s.EnsureEditorState(id, firstFile)
	}
	if len(s.TermSessions) > 0 && !s.TermSessions[0].Running && len(s.TermSessions[0].Blocks) == 0 {
		s.TermSessions[0].Cwd = absDir
		s.TermSessions[0].Branch = branch
	}
	if s.RunOnUI != nil {
		s.RefreshGitAsync(true)
	} else {
		s.RefreshGit()
	}
	// Refresh branch on proj after RefreshGit so RecentProjects captures the exact current branch.
	for _, b := range s.GitLocal {
		if b.Current {
			proj.Branch = b.Name
			break
		}
	}
	s.RecordRecentProject(proj)
	rcCnt := s.DetectProjectRunConfigs(id, absDir)
	if s.ActiveRunID != "" {
		if s.ActiveRunByProj == nil {
			s.ActiveRunByProj = map[string]string{}
		}
		s.ActiveRunByProj[id] = s.ActiveRunID
	}
	if !silent {
		if rcCnt > 0 {
			s.Toast("ok", fmt.Sprintf(i18n.L("已打开项目 %s（%d 个文件 · 自动检测到 %d 项运行配置）", "Opened %s (%d files · %d run configs detected)"), name, totalCount, rcCnt))
		} else {
			s.Toast("ok", fmt.Sprintf(i18n.L("已打开项目 %s（%d 个文件）", "Opened project %s (%d files)"), name, totalCount))
		}
	}
	return nil
}

// DetectProjectRunConfigs scans dir for project manifests (Go, Node, Flutter, Java, Python, Rust, Docker, Makefile, HTTP)
// and updates auto-detected RunConfigs for projectID while preserving manually created configs.
func (s *AppState) DetectProjectRunConfigs(projectID, dir string) int {
	detected := runcfg.Detect(projectID, dir)
	prefix := "auto_" + projectID + "_"
	kept := make([]runcfg.RunConfig, 0, len(s.RunConfigs)+len(detected))
	for _, rc := range s.RunConfigs {
		if rc.Project == projectID && strings.HasPrefix(rc.ID, prefix) {
			continue
		}
		kept = append(kept, rc)
	}
	s.RunConfigs = append(kept, detected...)
	if len(detected) > 0 && s.ProjectID == projectID {
		s.ActiveRunID = detected[0].ID
	}
	return len(detected)
}

// DetectActiveProjectRunConfigs re-runs project run-configuration auto-detection for the currently open project
// and refreshes RunCfgDraft when the Run Configurations modal is open.
func (s *AppState) DetectActiveProjectRunConfigs() int {
	pr := s.ActiveProject()
	if pr == nil || pr.Path == "" {
		s.Toast("info", i18n.L("请先打开一个本地项目", "Open a local project first"))
		return 0
	}
	n := s.DetectProjectRunConfigs(pr.ID, pr.Path)
	s.RunCfgDraft = make([]runcfg.RunConfig, len(s.RunConfigs))
	for i, c := range s.RunConfigs {
		s.RunCfgDraft[i] = runcfg.Clone(c)
	}
	if n > 0 {
		s.RunCfgSelID = s.ActiveRunID
		s.Toast("ok", fmt.Sprintf(i18n.L("已根据 %s 自动检测到 %d 项运行配置", "Auto-detected %d run config(s) for %s"), n, pr.Name))
	} else {
		s.Toast("info", i18n.L("未在当前目录检测到标准构建或运行脚本", "No standard build or run scripts detected in this directory"))
	}
	return n
}

// HasGitRepo reports whether the active workspace is a Git repository (real on disk or fixture branches).
func (s *AppState) HasGitRepo() bool {
	if _, ok := s.activeGitClient(); ok {
		return true
	}
	return len(s.GitLocal) > 0 || len(s.GitCommits) > 0
}

// ActiveGitState reports whether the active project/workspace has Git (purely from cached in-memory state,
// safe to call every UI frame) along with the current branch name and ahead/behind counts.
func (s *AppState) ActiveGitState() (hasGit bool, branch string, ahead, behind int) {
	proj := s.ActiveProject()
	ws := s.ActiveWorkspace()
	for _, b := range s.GitLocal {
		if b.Current {
			branch = b.Name
			ahead = b.Ahead
			behind = b.Behind
			break
		}
	}
	if branch == "" {
		if ws != nil && ws.Branch != "" {
			branch = ws.Branch
		} else if proj != nil && proj.Branch != "" {
			branch = proj.Branch
		}
	}
	hasGit = branch != "" || len(s.GitLocal) > 0 || len(s.GitCommits) > 0 || (proj != nil && len(proj.GitRepos) > 0)
	if hasGit && branch == "" {
		branch = "HEAD"
	}
	return hasGit, branch, ahead, behind
}

var multiRepoColors = []string{
	"#9d6b7d", // IDEA muted rose (e.g. crm-app)
	"#4f9468", // IDEA muted green (e.g. food-keeper)
	"#5a87d6", // IDEA muted blue
	"#c48b47", // IDEA muted amber
	"#8b6cc4", // IDEA muted violet
	"#499aa3", // IDEA muted teal
}

// restoreGitCacheOrRefreshAsync immediately restores a cached Git snapshot for wsID (zero UI blocking)
// and schedules a background stale-while-revalidate refresh when needed.
func (s *AppState) restoreGitCacheOrRefreshAsync(wsID workspace.ID, force bool) {
	var snap *WorkspaceGitSnapshot
	if s.GitCache != nil {
		snap = s.GitCache[wsID]
	}
	if snap != nil {
		s.applyGitSnapshot(wsID, snap)
		if !force && time.Since(snap.UpdatedAt) < 3*time.Second {
			return
		}
	}
	s.RefreshGitAsync(force)
}

// RefreshGitAsync refreshes Git metadata off the main UI thread (in live desktop mode)
// with sequence gating so rapid project/thread switches never stutter or apply stale results.
func (s *AppState) RefreshGitAsync(force bool) {
	if s.RunOnUI == nil {
		// Headless tests run synchronously so assertions remain deterministic.
		if !force {
			ws := s.ActiveWorkspace()
			if ws != nil && s.GitCache != nil {
				if snap := s.GitCache[ws.ID]; snap != nil && time.Since(snap.UpdatedAt) < 3*time.Second {
					return
				}
			}
		}
		s.RefreshGit()
		return
	}
	ws := s.ActiveWorkspace()
	if ws == nil || ws.Dir == "" {
		return
	}
	wsID := ws.ID
	dir := ws.Dir
	activeRepo := s.ActiveGitRepo
	branchFilter := s.GitBranchFilter
	prevStaged := map[string]bool{}
	for _, d := range s.DiffsByWS[wsID] {
		if d.Staged {
			prevStaged[d.Path] = true
		}
	}
	var cachedRoots []string
	if !force && s.GitRepoRootsCache != nil {
		cachedRoots = s.GitRepoRootsCache[dir]
	}
	s.gitRefreshSeq++
	seq := s.gitRefreshSeq

	go func() {
		snap := collectGitSnapshot(wsID, dir, activeRepo, branchFilter, prevStaged, cachedRoots)
		s.dispatchAgentUI(func() {
			if s.GitCache == nil {
				s.GitCache = map[workspace.ID]*WorkspaceGitSnapshot{}
			}
			s.GitCache[wsID] = snap
			if s.GitRepoRootsCache == nil {
				s.GitRepoRootsCache = map[string][]string{}
			}
			if len(snap.RepoRoots) > 0 {
				s.GitRepoRootsCache[dir] = snap.RepoRoots
			}
			// Only mutate visible UI fields if the user is still on this workspace & no newer refresh started.
			if s.Win.Workspace == wsID && s.gitRefreshSeq == seq {
				s.applyGitSnapshot(wsID, snap)
			}
		})
	}()
}

// EnsureDiffLoaded lazily loads file contents and constructs editor.DiffState for a single DiffFile
// on demand, avoiding O(N) `git show` subprocesses during RefreshGit().
func (s *AppState) EnsureDiffLoaded(df *DiffFile) {
	if df == nil || df.DiffLoaded {
		return
	}
	df.DiffLoaded = true
	if df.DiffState != nil && (df.OldText != "" || df.NewText != "") {
		return
	}
	root := df.RepoRoot
	if root == "" {
		if ws := s.ActiveWorkspace(); ws != nil {
			root = ws.Dir
		}
	}
	relFile := df.RepoFilePath
	if relFile == "" {
		relFile = df.Path
	}
	oldT, newT := df.OldText, df.NewText
	if root != "" && relFile != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if !df.Untracked {
			gc := gitx.New(root)
			oldT, newT = gc.FileDiffPair(ctx, relFile)
		} else {
			if raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relFile))); err == nil {
				if len(raw) > 128*1024 {
					newT = string(raw[:128*1024]) + "\n... (文件过大，已截断预览)"
				} else if isBinaryContent(raw) {
					newT = fmt.Sprintf("// 二进制文件 (%d bytes)", len(raw))
				} else {
					newT = string(raw)
				}
			}
		}
	}
	df.OldText = oldT
	df.NewText = newT
	lang := editorx.LanguageForFile(df.Path)
	ob := editor.NewBuffer(oldT)
	nb := editor.NewBuffer(newT)
	if lang != nil {
		ob.SetLanguage(lang)
		nb.SetLanguage(lang)
	}
	df.DiffState = &editor.DiffState{Old: ob, New: nb, Layout: editor.DiffSplit, HunkActions: true, FitContent: true}
}

// RefreshGit reloads branches, tags, stashes, commits, and working-tree diff metadata synchronously
// for the active workspace (parallelizing independent git calls and deferring heavy per-file diffs).
func (s *AppState) RefreshGit() {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.Dir == "" {
		return
	}
	prevStaged := map[string]bool{}
	for _, d := range s.DiffsByWS[ws.ID] {
		if d.Staged {
			prevStaged[d.Path] = true
		}
	}
	snap := collectGitSnapshot(ws.ID, ws.Dir, s.ActiveGitRepo, s.GitBranchFilter, prevStaged, nil)
	if s.GitCache == nil {
		s.GitCache = map[workspace.ID]*WorkspaceGitSnapshot{}
	}
	s.GitCache[ws.ID] = snap
	if s.GitRepoRootsCache == nil {
		s.GitRepoRootsCache = map[string][]string{}
	}
	if len(snap.RepoRoots) > 0 {
		s.GitRepoRootsCache[ws.Dir] = snap.RepoRoots
	}
	s.gitRefreshSeq++
	s.applyGitSnapshot(ws.ID, snap)
}

func collectGitSnapshot(wsID workspace.ID, dir, activeGitRepo, branchFilter string, prevStaged map[string]bool, cachedRoots []string) *WorkspaceGitSnapshot {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	repoRoots := cachedRoots
	if len(repoRoots) == 0 {
		repoRoots = gitx.DiscoverGitRepos(dir)
	}
	snap := &WorkspaceGitSnapshot{
		WorkspaceID: wsID,
		Dir:         dir,
		RepoRoots:   repoRoots,
		UpdatedAt:   time.Now(),
	}
	if len(repoRoots) == 0 {
		return snap
	}

	cleanBase := filepath.Clean(dir)
	perRepoCommitLimit := 60
	if len(repoRoots) > 1 {
		perRepoCommitLimit = 30
	}

	type repoResult struct {
		info    GitRepoInfo
		commits []gitx.Commit
		diffs   []*DiffFile
	}
	results := make([]repoResult, len(repoRoots))
	var reposWG sync.WaitGroup

	for idx, root := range repoRoots {
		reposWG.Add(1)
		go func(i int, rRoot string) {
			defer reposWG.Done()
			rel := ""
			if filepath.Clean(rRoot) != cleanBase {
				if r, err := filepath.Rel(cleanBase, rRoot); err == nil && r != "." {
					rel = filepath.ToSlash(r)
				}
			}
			repoName := filepath.Base(rRoot)
			if rel != "" {
				repoName = rel
			}
			repoCol := multiRepoColors[i%len(multiRepoColors)]
			gc := gitx.New(rRoot)

			var (
				curBranch string
				local     []gitx.BranchInfo
				remote    []gitx.BranchInfo
				tags      []string
				stashes   []gitx.StashEntry
				commits   []gitx.Commit
				statuses  []gitx.FileStatus
			)
			ref := ""
			if len(repoRoots) == 1 || activeGitRepo == rel {
				ref = branchFilter
			}

			// Run independent git queries concurrently per repo (cuts wall time ~4x)
			var qwg sync.WaitGroup
			qwg.Add(6)
			go func() {
				defer qwg.Done()
				if br, err := gc.CurrentBranch(ctx); err == nil && br != "" {
					curBranch = br
				}
			}()
			go func() {
				defer qwg.Done()
				local, remote, _ = gc.Branches(ctx)
			}()
			go func() {
				defer qwg.Done()
				tags, _ = gc.Tags(ctx)
			}()
			go func() {
				defer qwg.Done()
				stashes, _ = gc.Stashes(ctx)
			}()
			go func() {
				defer qwg.Done()
				if cList, err := gc.LogForRef(ctx, ref, perRepoCommitLimit); err == nil {
					commits = cList
				}
			}()
			go func() {
				defer qwg.Done()
				if stList, err := gc.Status(ctx); err == nil {
					statuses = stList
				}
			}()
			qwg.Wait()

			if len(local) == 0 && curBranch != "" {
				local = []gitx.BranchInfo{{Name: curBranch, Current: true}}
			}

			// Fetch CommitFiles concurrently for top 5 commits only
			if len(commits) > 0 {
				limit := min(5, len(commits))
				var cwg sync.WaitGroup
				for ci := 0; ci < limit; ci++ {
					cwg.Add(1)
					go func(k int) {
						defer cwg.Done()
						commits[k].Files = gc.CommitFiles(ctx, commits[k].Hash)
					}(ci)
				}
				cwg.Wait()
				for ci := range commits {
					commits[ci].RepoName = repoName
					commits[ci].RepoRelPath = rel
					commits[ci].RepoColor = repoCol
				}
			}

			dirtyCnt := 0
			unverCnt := 0
			diffs := make([]*DiffFile, 0, len(statuses))
			for _, st := range statuses {
				fullRel := st.Path
				if rel != "" {
					fullRel = rel + "/" + st.Path
				}
				if !st.Untracked {
					dirtyCnt++
				} else {
					unverCnt++
				}
				// Lightweight metadata only! Per-file content & LCS diff are loaded lazily on demand.
				diffs = append(diffs, &DiffFile{
					Path:         fullRel,
					Status:       st.Status,
					Added:        st.Added,
					Removed:      st.Removed,
					Staged:       st.Staged || prevStaged[fullRel],
					Untracked:    st.Untracked,
					RepoName:     repoName,
					RepoRelPath:  rel,
					RepoRoot:     rRoot,
					RepoBranch:   curBranch,
					RepoColor:    repoCol,
					RepoFilePath: st.Path,
					Collapsed:    len(statuses) > 1,
					DiffLoaded:   false,
				})
			}

			results[i] = repoResult{
				info: GitRepoInfo{
					Name:             repoName,
					RelPath:          rel,
					RootPath:         rRoot,
					Branch:           curBranch,
					Color:            repoCol,
					DirtyCount:       dirtyCnt,
					UnversionedCount: unverCnt,
					Local:            local,
					Remote:           remote,
					Tags:             tags,
					Stashes:          stashes,
				},
				commits: commits,
				diffs:   diffs,
			}
		}(idx, root)
	}
	reposWG.Wait()

	for _, rr := range results {
		snap.Repos = append(snap.Repos, rr.info)
		snap.Commits = append(snap.Commits, rr.commits...)
		snap.Diffs = append(snap.Diffs, rr.diffs...)
	}
	if len(snap.Repos) > 0 {
		snap.Branch = snap.Repos[0].Branch
		snap.Local = snap.Repos[0].Local
		snap.Remote = snap.Repos[0].Remote
		snap.Tags = snap.Repos[0].Tags
		snap.Stashes = snap.Repos[0].Stashes
	}
	return snap
}

func (s *AppState) applyGitSnapshot(wsID workspace.ID, snap *WorkspaceGitSnapshot) {
	ws := s.Workspaces[wsID]
	if ws == nil || snap == nil {
		return
	}
	pr := s.ProjectByID(ws.Project)
	if len(snap.Repos) == 0 {
		ws.Branch = ""
		if pr != nil {
			pr.Branch = ""
			pr.GitRepos = nil
		}
		if s.Win.Workspace == wsID {
			s.ActiveGitRepo = ""
			s.GitRepoFilter = ""
			s.GitLocal = nil
			s.GitRemote = nil
			s.GitTags = nil
			s.GitStashes = nil
			s.GitCommits = nil
			s.GitCompareTitle = ""
			s.GitCompareDiff = ""
			if s.DiffsByWS == nil {
				s.DiffsByWS = map[workspace.ID][]*DiffFile{}
			}
			s.DiffsByWS[wsID] = nil
			s.Diffs = nil
			s.DiffSelected = ""
			if s.ActiveEnv != "local" {
				s.ActiveEnv = "local"
			}
		}
		return
	}

	if pr != nil {
		pr.GitRepos = snap.Repos
	}

	activeIdx := 0
	foundActive := false
	for i, rp := range snap.Repos {
		if rp.RelPath == s.ActiveGitRepo {
			activeIdx = i
			foundActive = true
			break
		}
	}
	if !foundActive {
		s.ActiveGitRepo = snap.Repos[0].RelPath
		activeIdx = 0
	}

	activeRepo := snap.Repos[activeIdx]
	ws.Branch = activeRepo.Branch
	if pr != nil {
		pr.Branch = activeRepo.Branch
	}
	s.GitLocal = activeRepo.Local
	s.GitRemote = activeRepo.Remote
	s.GitTags = activeRepo.Tags
	s.GitStashes = activeRepo.Stashes
	s.GitCommits = snap.Commits

	// Auto-select IDEA "Group by Repository" when multiple Git repos exist in this workspace!
	if len(snap.Repos) > 1 && (s.ChangesTreeMode == "" || s.ChangesTreeMode == "dir") {
		s.ChangesTreeMode = "repo"
	} else if len(snap.Repos) <= 1 && s.ChangesTreeMode == "repo" {
		s.ChangesTreeMode = "dir"
	}

	if len(snap.Commits) > 0 {
		found := false
		for _, c := range snap.Commits {
			if c.Hash == s.GitSelHash {
				found = true
				break
			}
		}
		if !found {
			s.GitSelHash = snap.Commits[0].Hash
		}
	}

	if s.DiffsByWS == nil {
		s.DiffsByWS = map[workspace.ID][]*DiffFile{}
	}
	s.DiffsByWS[wsID] = snap.Diffs
	s.Diffs = snap.Diffs
	if len(snap.Diffs) > 0 {
		keepSel := false
		for _, d := range snap.Diffs {
			if d.Path == s.DiffSelected {
				keepSel = true
				break
			}
		}
		if !keepSel {
			// Prefer selecting first tracked change over untracked files
			s.DiffSelected = snap.Diffs[0].Path
			for _, d := range snap.Diffs {
				if !d.Untracked {
					s.DiffSelected = d.Path
					break
				}
			}
		}
		// Keep selected file expanded (and lazily loaded if Changes view is currently visible)
		for _, d := range snap.Diffs {
			if d.Path == s.DiffSelected {
				d.Collapsed = false
				if s.Layout.Active[dock.SideMain] == dock.ToolChanges && s.Layout.IsToolEnabled(dock.ToolChanges) {
					s.EnsureDiffLoaded(d)
				}
				break
			}
		}
	} else {
		s.DiffSelected = ""
	}
}

// SelectGitRepo switches the active sub-repository in a multi-repo workspace and syncs its branch lists.
func (s *AppState) SelectGitRepo(relPath string) {
	s.ActiveGitRepo = relPath
	s.BranchSubTarget = ""
	pr := s.ActiveProject()
	ws := s.ActiveWorkspace()
	if pr == nil {
		return
	}
	for _, rp := range pr.GitRepos {
		if rp.RelPath == relPath {
			s.GitLocal = rp.Local
			s.GitRemote = rp.Remote
			s.GitTags = rp.Tags
			s.GitStashes = rp.Stashes
			pr.Branch = rp.Branch
			if ws != nil {
				ws.Branch = rp.Branch
			}
			return
		}
	}
}

// CommitStagedChanges stages and commits checked DiffFiles inside EACH affected Git repository
// (single-repo or multi-repo), and optionally pushes each committed repo.
func (s *AppState) CommitStagedChanges(push bool) {
	diffs := s.FilteredWorkspaceDiffs()
	byRepo := map[string][]*DiffFile{}
	var repoOrder []string
	totalStaged := 0
	for _, d := range diffs {
		if !d.Staged {
			continue
		}
		totalStaged++
		root := d.RepoRoot
		if root == "" {
			if ws := s.ActiveWorkspace(); ws != nil {
				root = ws.Dir
			}
		}
		if _, ok := byRepo[root]; !ok {
			repoOrder = append(repoOrder, root)
		}
		byRepo[root] = append(byRepo[root], d)
	}
	if totalStaged == 0 {
		s.Toast("warn", i18n.L("请先勾选要提交的文件", "Select files to commit first"))
		return
	}
	msg := strings.TrimSpace(s.CommitMsg)
	if msg == "" {
		msg = fmt.Sprintf("chore: update %d file(s)", totalStaged)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var committedRepos []string
	var errs []string
	for _, root := range repoOrder {
		files := byRepo[root]
		if root == "" {
			continue
		}
		gc := gitx.New(root)
		if !gc.IsRepo(ctx) {
			continue
		}
		var paths []string
		for _, f := range files {
			p := f.RepoFilePath
			if p == "" {
				p = f.Path
			}
			paths = append(paths, p)
		}
		if err := gc.Stage(ctx, paths...); err != nil {
			errs = append(errs, filepath.Base(root)+": "+err.Error())
			continue
		}
		if _, err := gc.Commit(ctx, msg); err != nil {
			errs = append(errs, filepath.Base(root)+": "+err.Error())
			continue
		}
		if push {
			if _, err := gc.Push(ctx); err != nil {
				errs = append(errs, filepath.Base(root)+" push: "+err.Error())
			}
		}
		label := files[0].RepoName
		if label == "" {
			label = filepath.Base(root)
		}
		if files[0].RepoBranch != "" {
			label += " (" + files[0].RepoBranch + ")"
		}
		committedRepos = append(committedRepos, label)
	}

	if len(errs) > 0 {
		s.Toast("err", strings.Join(errs, "; "))
		s.RefreshGit()
		return
	}
	s.CommitMsg = ""
	if len(committedRepos) > 0 {
		s.RefreshGit()
		verb := i18n.L("已提交", "Committed")
		if push {
			verb = i18n.L("已提交并推送", "Committed & pushed")
		}
		s.Toast("ok", fmt.Sprintf("%s %d 个文件 → %s", verb, totalStaged, strings.Join(committedRepos, ", ")))
	} else {
		// In-memory / seeded fallback
		s.Toast("ok", fmt.Sprintf(i18n.L("已提交 %d 个文件", "Committed %d file(s)"), totalStaged))
	}
}

func (s *AppState) activeGitClient() (*gitx.Client, bool) {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.Dir == "" {
		return nil, false
	}
	// In multi-repo mode, route Git commands to the currently selected sub-repository!
	if pr := s.ActiveProject(); pr != nil && len(pr.GitRepos) > 0 {
		targetRoot := pr.GitRepos[0].RootPath
		for _, rp := range pr.GitRepos {
			if rp.RelPath == s.ActiveGitRepo {
				targetRoot = rp.RootPath
				break
			}
		}
		if targetRoot != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			gc := gitx.New(targetRoot)
			if gc.IsRepo(ctx) {
				return gc, true
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	gc := gitx.New(ws.Dir)
	if !gc.IsRepo(ctx) {
		return nil, false
	}
	return gc, true
}

// GitInit runs `git init` in the active project directory (IDEA "Create Git Repository").
func (s *AppState) GitInit() {
	ws := s.ActiveWorkspace()
	if ws == nil || ws.Dir == "" {
		s.Toast("warn", i18n.L("请先打开一个本地项目", "Open a local project first"))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	gc := gitx.New(ws.Dir)
	if err := gc.Init(ctx); err != nil {
		s.Toast("err", err.Error())
		return
	}
	s.RefreshGit()
	s.Toast("ok", i18n.L("已初始化 Git 仓库", "Initialized Git repository"))
}

// OpenGitPushDialog loads outgoing commits and opens the IDEA Push Commits dialog (⌘⇧K).
func (s *AppState) OpenGitPushDialog() {
	s.GitPushForce = false
	s.GitPushCommits = nil
	s.GitPushUpstream = ""
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		s.GitPushCommits, s.GitPushUpstream = gc.OutgoingCommits(ctx)
	} else if ws := s.ActiveWorkspace(); ws != nil && ws.Branch != "" {
		s.GitPushUpstream = "origin/" + ws.Branch
		if len(s.GitCommits) > 0 {
			s.GitPushCommits = s.GitCommits[:min(3, len(s.GitCommits))]
		}
	}
	s.Modal = ModalGitPush
}

// GitPushWithOptions pushes commits with optional --force-with-lease.
func (s *AppState) GitPushWithOptions(forceWithLease bool) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := gc.PushWithOptions(ctx, forceWithLease); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", i18n.L("已推送到远程分支", "Pushed commits to remote"))
		return
	}
	s.Toast("ok", i18n.L("已推送到远程分支", "Pushed commits to remote"))
}

// CloseProject removes a project from the open workspace list cleanly (IDEA Close Project).
func (s *AppState) CloseProject(projectID string) {
	// Stop & remove Run/Debug sessions belonging to the closed project
	for _, rs := range s.ProjectRunSessions(projectID) {
		if rs.ProjectID == projectID {
			s.CloseRunSession(rs.ID)
		}
	}
	for _, ds := range s.ProjectDebugSessions(projectID) {
		if ds.ProjectID == projectID {
			s.CloseDebugSession(ds.ID)
		}
	}
	var kept []*Project
	for _, pr := range s.Projects {
		if pr.ID != projectID {
			kept = append(kept, pr)
		}
	}
	s.Projects = kept
	for wid, w := range s.Workspaces {
		if w != nil && w.Project == projectID {
			delete(s.Workspaces, wid)
		}
	}
	if s.ProjectID == projectID {
		if len(s.Projects) > 0 {
			s.SwitchToProject(s.Projects[0].ID)
		} else {
			s.ProjectID = ""
			s.Win.Workspace = ""
			s.ActiveRunID = ""
			s.RunActiveID = ""
			s.DebugActiveID = ""
			s.syncActiveDebugFields(nil)
			s.RunningProc = false
			s.GitLocal = nil
			s.GitRemote = nil
			s.GitTags = nil
			s.GitStashes = nil
			s.GitCommits = nil
			s.Diffs = nil
			s.ActiveEnv = "local"
		}
	}
	s.SaveRecentProjects()
}

// GitExecAction runs IDEA-grade branch/repo operations on the real git repo (or in-memory state for fixtures).
func (s *AppState) GitCheckoutBranch(branch string, isRemote bool) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		if isRemote {
			err = gc.CheckoutRemote(ctx, branch)
		} else {
			err = gc.Checkout(ctx, branch)
		}
		if err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", fmt.Sprintf(i18n.L("已签出分支 %s", "Checked out branch %s"), branch))
		return
	}
	localName := branch
	if isRemote {
		if idx := strings.IndexByte(branch, '/'); idx >= 0 {
			localName = branch[idx+1:]
		}
	}
	found := false
	for i := range s.GitLocal {
		s.GitLocal[i].Current = s.GitLocal[i].Name == localName
		if s.GitLocal[i].Current {
			found = true
			s.GitLocal[i].Recent = true
		}
	}
	if !found {
		s.GitLocal = append([]gitx.BranchInfo{{Name: localName, Current: true, Recent: true}}, s.GitLocal...)
	}
	if ws := s.ActiveWorkspace(); ws != nil {
		ws.Branch = localName
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已签出分支 %s", "Checked out branch %s"), localName))
}

func (s *AppState) GitCreateBranch(name, base string, checkout, newWorktree bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if newWorktree {
			ws := s.ActiveWorkspace()
			pool := gitx.NewWorktreePool(filepath.Join(filepath.Dir(ws.Dir), ".omni-worktrees"), 8)
			targetDir := pool.TargetPath(name)
			if err := gc.AddWorktree(ctx, targetDir, name, true); err != nil {
				s.Toast("err", err.Error())
				return
			}
			s.RefreshGit()
			s.Toast("ok", fmt.Sprintf(i18n.L("已在新 Worktree 中创建分支 %s", "Created branch %s in new worktree"), name))
			return
		}
		if err := gc.CreateBranch(ctx, name, base, checkout); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", fmt.Sprintf(i18n.L("已创建分支 %s", "Created branch %s"), name))
		return
	}
	if checkout {
		for i := range s.GitLocal {
			s.GitLocal[i].Current = false
		}
		if ws := s.ActiveWorkspace(); ws != nil {
			ws.Branch = name
		}
	}
	s.GitLocal = append([]gitx.BranchInfo{{Name: name, Current: checkout, Recent: true}}, s.GitLocal...)
	s.Toast("ok", fmt.Sprintf(i18n.L("已创建分支 %s", "Created branch %s"), name))
}

func (s *AppState) GitRenameBranch(oldName, newName string) {
	newName = strings.TrimSpace(newName)
	if newName == "" || newName == oldName {
		return
	}
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := gc.RenameBranch(ctx, oldName, newName); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", fmt.Sprintf(i18n.L("已将分支 %s 重命名为 %s", "Renamed branch %s to %s"), oldName, newName))
		return
	}
	for i := range s.GitLocal {
		if s.GitLocal[i].Name == oldName {
			s.GitLocal[i].Name = newName
			if s.GitLocal[i].Current {
				if ws := s.ActiveWorkspace(); ws != nil {
					ws.Branch = newName
				}
			}
		}
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已将分支 %s 重命名为 %s", "Renamed branch %s to %s"), oldName, newName))
}

func (s *AppState) GitDeleteBranch(name string, force bool) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := gc.DeleteBranch(ctx, name, force); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", fmt.Sprintf(i18n.L("已删除分支 %s", "Deleted branch %s"), name))
		return
	}
	var kept []gitx.BranchInfo
	for _, b := range s.GitLocal {
		if b.Name != name {
			kept = append(kept, b)
		}
	}
	s.GitLocal = kept
	s.Toast("ok", fmt.Sprintf(i18n.L("已删除分支 %s", "Deleted branch %s"), name))
}

func (s *AppState) GitMergeBranch(branch string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := gc.Merge(ctx, branch); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已将 %s 合并到当前分支", "Merged %s into current branch"), branch))
}

func (s *AppState) GitRebaseBranch(onto string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := gc.Rebase(ctx, onto); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已将当前分支变基到 %s", "Rebased current branch onto %s"), onto))
}

func (s *AppState) GitFetch() {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := gc.Fetch(ctx); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", i18n.L("已拉取全部远程引用 (fetch --all --prune)", "Fetched all remotes (--prune)"))
		return
	}
	s.Toast("info", i18n.L("当前无本地 Git 仓库", "No local Git repository open"))
}

func (s *AppState) GitPull(rebase bool) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := gc.Pull(ctx, rebase); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", i18n.L("已更新当前分支", "Updated current branch"))
		return
	}
	s.Toast("info", i18n.L("当前无本地 Git 仓库", "No local Git repository open"))
}

func (s *AppState) GitPush() {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := gc.Push(ctx); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", i18n.L("已推送提交至远程", "Pushed commits to remote"))
		return
	}
	s.Toast("info", i18n.L("当前无本地 Git 仓库", "No local Git repository open"))
}

func (s *AppState) GitStashPush(msg string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := gc.StashPush(ctx, msg); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", i18n.L("已储藏当前工作区改动", "Stashed working tree changes"))
		return
	}
	if strings.TrimSpace(msg) == "" {
		msg = "WIP on current branch"
	}
	s.GitStashes = append([]gitx.StashEntry{{Ref: fmt.Sprintf("stash@{%d}", len(s.GitStashes)), Message: msg}}, s.GitStashes...)
	s.Toast("ok", i18n.L("已储藏改动", "Changes stashed"))
}

func (s *AppState) GitStashPop(ref string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := gc.StashPop(ctx, ref); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("ok", i18n.L("已恢复并移除储藏", "Popped stash"))
		return
	}
	if len(s.GitStashes) > 0 {
		s.GitStashes = s.GitStashes[1:]
		s.Toast("ok", i18n.L("已恢复储藏", "Popped stash"))
	}
}

func (s *AppState) GitStashApply(ref string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := gc.StashApply(ctx, ref); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
	}
	s.Toast("ok", i18n.L("已应用储藏 "+ref, "Applied stash "+ref))
}

func (s *AppState) GitStashDrop(ref string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := gc.StashDrop(ctx, ref); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
		s.Toast("warn", i18n.L("已丢弃储藏 "+ref, "Dropped stash "+ref))
		return
	}
	var kept []gitx.StashEntry
	for _, st := range s.GitStashes {
		if st.Ref != ref {
			kept = append(kept, st)
		}
	}
	s.GitStashes = kept
	s.Toast("warn", i18n.L("已丢弃储藏 "+ref, "Dropped stash "+ref))
}

func (s *AppState) GitCherryPick(hash string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := gc.CherryPick(ctx, hash); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
	}
	s.Toast("ok", fmt.Sprintf(i18n.L("已 Cherry-Pick 提交 %s", "Cherry-picked commit %s"), shortHash(hash)))
}

func (s *AppState) GitRevertCommit(hash string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := gc.Revert(ctx, hash); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
	}
	s.Toast("warn", fmt.Sprintf(i18n.L("已撤销提交 %s", "Reverted commit %s"), shortHash(hash)))
}

func (s *AppState) GitResetToCommit(hash, mode string) {
	if gc, ok := s.activeGitClient(); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := gc.Reset(ctx, hash, mode); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.RefreshGit()
	}
	s.Toast("warn", fmt.Sprintf(i18n.L("已执行 git reset --%s %s", "Executed git reset --%s %s"), mode, shortHash(hash)))
}

// ImportSSHConfig reads real host entries from ~/.ssh/config if present.
func (s *AppState) ImportSSHConfig() int {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0
	}
	f, err := os.Open(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		return 0
	}
	defer f.Close()

	existing := map[string]bool{}
	for _, h := range s.SSHHosts {
		existing[h.Name] = true
	}
	var cur *SSHHost
	added := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		k, v := strings.ToLower(fields[0]), fields[1]
		switch k {
		case "host":
			if strings.Contains(v, "*") || existing[v] {
				cur = nil
				continue
			}
			cur = &SSHHost{
				ID: v, Name: v, Addr: v, Port: 22, User: "root", Group: "SSH Config",
				Color: "#6f8cff", AuthType: "agent", Charset: "UTF-8", KeepAliveSec: 30, TimeoutSec: 10,
				Policy: i18n.L("只读", "Read-only"),
			}
			s.SSHHosts = append(s.SSHHosts, cur)
			existing[v] = true
			added++
		case "hostname":
			if cur != nil {
				cur.Addr = v
			}
		case "user":
			if cur != nil {
				cur.User = v
			}
		case "port":
			if cur != nil {
				if p, perr := strconv.Atoi(v); perr == nil && p > 0 {
					cur.Port = p
				}
			}
		case "identityfile":
			if cur != nil {
				cur.AuthType = "key"
				cur.KeyMode = "file"
				cur.KeyPath = v
			}
		case "proxyjump":
			if cur != nil {
				cur.JumpEnabled = true
				cur.JumpHost = v
				cur.JumpPort = 22
			}
		}
	}
	if s.SSHActiveID == "" && len(s.SSHHosts) > 0 {
		s.SSHActiveID = s.SSHHosts[0].ID
	}
	if added > 0 {
		s.SaveSSHHosts()
	}
	return added
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

func makeProjectAbbr(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	if len(parts) >= 2 {
		r1 := []rune(parts[0])
		r2 := []rune(parts[1])
		if len(r1) > 0 && len(r2) > 0 {
			return strings.ToUpper(string(r1[0]) + string(r2[0]))
		}
	}
	runes := []rune(name)
	if len(runes) >= 2 {
		return strings.ToUpper(string(runes[:2]))
	}
	if len(runes) == 1 {
		return strings.ToUpper(string(runes[0]))
	}
	return "PR"
}

func detectProjectLang(dir string) (string, string) {
	exists := func(f string) bool {
		_, err := os.Stat(filepath.Join(dir, f))
		return err == nil
	}
	switch {
	case exists("go.mod"):
		return "Go", "go"
	case exists("tsconfig.json") || exists("package.json"):
		return "TypeScript", "ts"
	case exists("pom.xml") || exists("build.gradle") || exists("build.gradle.kts"):
		return "Java", "java"
	case exists("pyproject.toml") || exists("requirements.txt"):
		return "Python", "python"
	case exists("Cargo.toml"):
		return "Rust", "rust"
	default:
		return "Workspace", "shell"
	}
}

func isBinaryContent(b []byte) bool {
	n := min(len(b), 512)
	for i := 0; i < n; i++ {
		if b[i] == 0 {
			return true
		}
	}
	return false
}

func defaultCloneBaseDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Projects")
	}
	cwd, _ := os.Getwd()
	return cwd
}

// RepoNameFromURL extracts the repository directory name from a Git HTTPS or SSH URL.
func RepoNameFromURL(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	u = strings.TrimRight(u, "/")
	if u == "" {
		return ""
	}
	if idx := strings.LastIndexAny(u, "/:"); idx >= 0 && idx+1 < len(u) {
		u = u[idx+1:]
	}
	u = strings.TrimSuffix(u, ".git")
	return strings.TrimSpace(u)
}

// CloneTargetDir returns the full destination directory for cloning CloneURL under CloneBaseDir.
func (s *AppState) CloneTargetDir() string {
	base := strings.TrimSpace(s.CloneBaseDir)
	if base == "" {
		base = defaultCloneBaseDir()
	}
	if repo := RepoNameFromURL(s.CloneURL); repo != "" {
		return filepath.Join(base, repo)
	}
	return base
}

// ChooseAndOpenLocalProject opens the native OS directory picker and opens the chosen folder.
func (s *AppState) ChooseAndOpenLocalProject() {
	if s.PickDirectory == nil {
		s.Toast("warn", i18n.L("系统目录选择器不可用", "System folder picker unavailable"))
		return
	}
	startDir := s.CloneBaseDir
	if pr := s.ActiveProject(); pr != nil && pr.Path != "" {
		startDir = filepath.Dir(pr.Path)
	} else if len(s.RecentProjects) > 0 && s.RecentProjects[0].Path != "" {
		startDir = filepath.Dir(s.RecentProjects[0].Path)
	}
	s.PickDirectory(i18n.L("选择本地项目目录", "Open Local Project Directory"), startDir, func(dir string) {
		if dir == "" {
			return
		}
		if err := s.OpenLocalProject(dir); err != nil {
			s.Toast("err", err.Error())
			return
		}
		s.Modal = ModalNone
	})
}

// ChooseCloneBaseDir opens the native OS directory picker to choose the parent directory for git clone.
func (s *AppState) ChooseCloneBaseDir() {
	if s.PickDirectory == nil {
		s.Toast("warn", i18n.L("系统目录选择器不可用", "System folder picker unavailable"))
		return
	}
	s.PickDirectory(i18n.L("选择克隆目标目录", "Choose Clone Directory"), s.CloneBaseDir, func(dir string) {
		if dir != "" {
			s.CloneBaseDir = dir
		}
	})
}

// CloneAndOpenProject clones a Git repository into CloneTargetDir asynchronously and opens it on success.
func (s *AppState) CloneAndOpenProject() {
	rawURL := strings.TrimSpace(s.CloneURL)
	if rawURL == "" {
		s.CloneError = i18n.L("请输入 Git 仓库 URL", "Please enter a Git repository URL")
		return
	}
	targetDir := s.CloneTargetDir()
	if targetDir == "" {
		s.CloneError = i18n.L("请选择克隆目标目录", "Please choose a target directory")
		return
	}
	s.CloneError = ""
	s.CloneRunning = true
	runUI := func(fn func()) {
		if s.RunOnUI != nil {
			s.RunOnUI(fn)
		} else {
			fn()
			s.Notify()
		}
	}
	go func() {
		if err := os.MkdirAll(filepath.Dir(targetDir), 0o755); err != nil {
			runUI(func() {
				s.CloneRunning = false
				s.CloneError = err.Error()
			})
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", "clone", rawURL, targetDir)
		out, err := cmd.CombinedOutput()
		runUI(func() {
			s.CloneRunning = false
			if err != nil {
				msg := strings.TrimSpace(string(out))
				if msg == "" {
					msg = err.Error()
				}
				s.CloneError = msg
				return
			}
			s.CloneURL = ""
			s.CloneError = ""
			if oerr := s.OpenLocalProject(targetDir); oerr != nil {
				s.CloneError = oerr.Error()
				return
			}
			s.Modal = ModalNone
		})
	}()
}
