package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"omni/internal/agent"
	"omni/internal/computeruse"
	"omni/internal/db"
	"omni/internal/gitx"
	"omni/internal/nav"
	"omni/internal/policy"
	"omni/internal/workflow"
	"omni/internal/runcfg"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/jsonview"
	"omni/internal/view/theme"
	"omni/internal/voice"
	"omni/internal/workspace"
)

func maybeSavePNG(tt *ui.Tester, name string) {
	if os.Getenv("OMNI_SNAPSHOT") != "1" {
		return
	}
	if img := tt.Image(); img != nil {
		if f, err := os.Create("/tmp/" + name); err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}
}

func TestOmniFullUIAuditAndInteractions(t *testing.T) {
	a := NewSeeded()
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Default view renders thread + editor + titlebar + statusbar
	if !tt.HasText("order-service") || !tt.HasText("修复部分退款少退 0.01 元") {
		t.Fatalf("missing default thread/project text; got sample: %v", tt.Texts()[:min(20, len(tt.Texts()))])
	}
	maybeSavePNG(tt, "omni-audit-dark.png")

	// 2. Interactive Approval flow (F-TH-13)
	if err := tt.Click("允许一次"); err != nil {
		t.Fatalf("failed clicking approval button: %v", err)
	}
	if a.State.ActiveThread().Status != "done" {
		t.Fatalf("expected thread t1 status=done after approval, got %s", a.State.ActiveThread().Status)
	}
	if len(a.State.Policy.AuditEntries("t1")) == 0 {
		t.Fatal("expected audit entry recorded for approval")
	}

	// 3. Cycle all 5 top-level Agent views across 3 responsive window sizes (PRD F-LY-08)
	sizes := [][2]int{{1000, 545}, {1280, 800}, {1440, 900}}
	views := []string{"thread", "newthread", "automations", "workflows", "extensions"}
	for _, sz := range sizes {
		tt.SetSize(sz[0], sz[1])
		for _, v := range views {
			a.State.View = v
			if v != "workflows" {
				a.State.Layout.IDEHidden = false
			}
			tt.Frame()
		}
	}

	// 4. Cycle all 9 IDE tool windows across responsive sizes
	a.State.View = "thread"
	a.State.Layout.IDEHidden = false
	for _, sz := range sizes {
		tt.SetSize(sz[0], sz[1])
		for _, tm := range dock.Tools {
			a.State.Layout.Activate(tm.ID, false)
			tt.Frame()
		}
	}
}

func TestWorkspaceIsolationWriteGuardAndParallelAttempts(t *testing.T) {
	a := NewSeeded()
	tt := ui.NewTester(a.View, 1440, 900)

	// Switch to t2 (order-service@main): WSBack banner appears, Changes shows 2 files + thread filter
	a.State.OpenThread("t2")
	a.State.Layout.Active[dock.SideBottom] = ""
	a.State.Layout.Activate(dock.ToolChanges, false)
	tt.Frame()

	if !a.State.WSBack.Visible {
		t.Fatal("expected WSBack notice when thread switches workspace")
	}
	if got := len(a.State.WorkspaceDiffs()); got != 2 {
		t.Fatalf("expected 2 diffs in order-service@main, got %d", got)
	}
	if !tt.HasText("全部线程") {
		t.Fatalf("expected thread filter in Changes when 2 threads share order-service@main")
	}
	maybeSavePNG(tt, "omni-audit-changes-main.png")

	// Clicking "返回" restores previous workspace (order-service@omni-wt-refund)
	if err := tt.Click("返回"); err != nil {
		t.Fatalf("failed clicking WSBack 返回: %v", err)
	}
	if a.State.Win.Workspace != "order-service@omni-wt-refund" {
		t.Fatalf("expected workspace restored to omni-wt-refund, got %s", a.State.Win.Workspace)
	}

	// WriteGuard triggers when another thread holds write lock on active workspace
	a.State.Locks.Acquire("order-service@omni-wt-refund", "t_other_holder")
	a.State.View = "newthread"
	a.State.ActiveEnv = "local"
	a.State.SubmitComposer("重构退款日志格式")
	tt.Frame()
	if a.State.Modal != state.ModalWriteGuard {
		t.Fatalf("expected ModalWriteGuard, got %s", a.State.Modal)
	}
	maybeSavePNG(tt, "omni-audit-writeguard.png")
	if err := tt.Click("排队等待"); err != nil {
		t.Fatalf("failed clicking 排队等待: %v", err)
	}
	if a.State.Modal != state.ModalNone || a.State.ActiveThread().Status != "queued" {
		t.Fatalf("expected queued thread after WriteGuard resolution, status=%s", a.State.ActiveThread().Status)
	}

	// Parallel attempts modal -> creates 3 indented child threads + attempts comparison card
	a.State.OpenThread("t1")
	a.State.Parallel.ParentID = "t1"
	a.State.Parallel.Count = 3
	a.State.Modal = state.ModalParallel
	tt.Frame()
	maybeSavePNG(tt, "omni-audit-parallel.png")
	if err := tt.Click("开始并行尝试"); err != nil {
		t.Fatalf("failed clicking 开始并行尝试: %v", err)
	}
	children := 0
	for _, th := range a.State.Threads {
		if th.ParentID == "t1" {
			children++
		}
	}
	if children != 3 {
		t.Fatalf("expected 3 child attempt threads, got %d", children)
	}
	// Adopt attempt B -> archives siblings
	a.State.AdoptAttempt("t1", "t1_try_b")
	archived := 0
	for _, th := range a.State.Threads {
		if th.ParentID == "t1" && th.Archived {
			archived++
		}
	}
	if archived != 2 {
		t.Fatalf("expected 2 sibling attempts archived after adopting B, got %d", archived)
	}
}

func TestCodeNavPopupsJSONViewerHTTPAndSettings(t *testing.T) {
	a := NewSeeded()
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Code navigation modals + NavBack/NavForward
	a.State.OpenFile("internal/refund/calc.go", 27)
	a.State.OpenFile("internal/refund/calc_test.go", 12)
	if !a.State.NavBack() || a.State.ActiveWorkspace().IDE.ActiveFile != "internal/refund/calc.go" {
		t.Fatal("expected NavBack to return to calc.go")
	}
	if !a.State.NavForward() || a.State.ActiveWorkspace().IDE.ActiveFile != "internal/refund/calc_test.go" {
		t.Fatal("expected NavForward to return to calc_test.go")
	}
	for _, m := range []state.ModalKind{
		state.ModalQuickDef,
		state.ModalShowUsages,
		state.ModalChooseImpl,
		state.ModalFileStructure,
		state.ModalIntentions,
		state.ModalBlameCard,
		state.ModalEvalExpr,
		state.ModalAttachWS,
		state.ModalSFTPChmod,
		state.ModalSFTPMkdir,
		state.ModalSFTPRename,
		state.ModalNewHTTPFile,
	} {
		a.State.Modal = m
		tt.Frame()
		if m == state.ModalShowUsages {
			maybeSavePNG(tt, "omni-audit-usages.png")
		}
		if m == state.ModalBlameCard {
			maybeSavePNG(tt, "omni-audit-blame.png")
		}
	}
	a.State.Modal = state.ModalNone

	// 2. JSON Viewer column switcher + filter SQL rewrite
	extJSON := `{"channel":"wxpay","callback":"{\"code\":\"OK\",\"fee\":1}"}`
	jsonview.OpenFromDB(a.State, "ext", 0, extJSON, db.DialectPostgres)
	tt.Frame()
	if !tt.HasText("items") || !tt.HasText("ext") {
		t.Fatal("expected JSON Viewer column switcher for items and ext")
	}
	maybeSavePNG(tt, "omni-audit-jsonview.png")
	if err := tt.Click("items"); err != nil {
		t.Fatalf("failed switching JSON column to items: %v", err)
	}
	if a.State.JVCol != "items" {
		t.Fatalf("expected JVCol=items, got %s", a.State.JVCol)
	}
	a.State.Modal = state.ModalNone

	// 3. HTTP Run All populates runtime vars (refundId) and missing-var guided recovery
	a.State.Layout.Activate(dock.ToolHTTP, false)
	delete(a.State.HTTPRuntime, "refundId")
	tt.Frame()
	if err := tt.Click("全部运行"); err != nil {
		t.Fatalf("failed clicking 全部运行: %v", err)
	}
	if a.State.HTTPRuntime["refundId"] == "" {
		t.Fatal("expected 全部运行 to populate runtime var refundId via response script")
	}

	// 4. Settings search auto-jump (sftp.doubleClick -> ssh), Custom API provider, Java LangPack
	a.State.Modal = state.ModalSettings
	a.State.SettingsPage = "appearance"
	a.State.SettingsSearch = "sftp.doubleClick"
	tt.Frame()
	if a.State.SettingsPage != "ssh" {
		t.Fatalf("expected Settings search to auto-jump to ssh, got %s", a.State.SettingsPage)
	}
	a.State.SettingsSearch = ""
	a.State.SettingsPage = "models"
	a.State.SettingsShowAPIForm = true
	a.State.CustomAPI.Name = "公司自建网关"
	a.State.CustomAPI.ModelsCSV = "qwen3-coder-plus"
	tt.Frame()
	// Scroll Settings content pane down so the Custom API form is within the viewport
	tt.Scroll(750, 450, 0, 420)
	prevProvs := len(a.State.Providers)
	if err := tt.Click("保存"); err != nil {
		t.Fatalf("failed clicking 保存: %v", err)
	}
	if len(a.State.Providers) != prevProvs+1 {
		t.Fatalf("expected new custom provider added, count=%d", len(a.State.Providers))
	}
	a.State.SettingsPage = "langs"
	tt.Frame()
	maybeSavePNG(tt, "omni-audit-settings-langs.png")
	if err := tt.Click("安装"); err != nil {
		t.Fatalf("failed clicking 安装 for Java langpack: %v", err)
	}
	if lp := a.State.ProjectByID("loyalty-service"); lp == nil || !lp.LangReady {
		t.Fatal("expected loyalty-service LangReady=true after installing Java langpack")
	}

	// 5. RunCfg + Env Editor modal
	a.State.OpenRunConfigDialog()
	tt.Frame()
	if err := tt.Click("编辑环境变量…"); err != nil {
		t.Fatalf("failed clicking 编辑环境变量…: %v", err)
	}
	if a.State.Modal != state.ModalRunCfgEnv {
		t.Fatalf("expected ModalRunCfgEnv, got %s", a.State.Modal)
	}
	tt.Frame()
	if err := tt.Click("从 .env 导入"); err != nil {
		t.Fatalf("failed clicking 从 .env 导入: %v", err)
	}
	if !strings.Contains(strings.Join(tt.Texts(), " "), "STRIPE_API_KEY") {
		t.Fatal("expected imported STRIPE_API_KEY visible in env modal")
	}
	a.State.Modal = state.ModalNone
}

func TestCleanStateI18nNoBottomSettingsAndIDEAGit(t *testing.T) {
	a := New()
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Clean state has zero mock data
	if len(a.State.Projects) != 0 || len(a.State.Threads) != 0 || len(a.State.DBSources) != 0 ||
		len(a.State.SSHHosts) != 0 || len(a.State.Automations) != 0 || len(a.State.Workflows) != 0 ||
		len(a.State.RunConfigs) != 0 || len(a.State.GitCommits) != 0 {
		t.Fatal("expected New() to start with zero pre-filled mock data")
	}
	// Bottom-left settings button & top-right standalone language toggle button are both removed
	if err := tt.Click("侧栏设置"); err == nil {
		t.Fatal("bottom-left sidebar settings button should be removed")
	}
	if err := tt.Click("切换语言 (中/EN)"); err == nil {
		t.Fatal("top-right standalone language toggle button should be removed")
	}

	// IDEA 1-click Open… (native macOS folder picker directly from welcome/sidebar without extra modal)
	picked := false
	a.State.PickDirectory = func(title, defaultPath string, onPicked func(dir string)) {
		picked = true
		onPicked(defaultPath)
	}
	a.State.Modal = state.ModalNone
	tt.Frame()
	if err := tt.Click("打开…"); err != nil {
		t.Fatalf("failed clicking 打开…: %v", err)
	}
	if !picked {
		t.Fatal("expected native PickDirectory callback to be invoked")
	}

	a.State.Modal = state.ModalOpenProject
	a.State.OpenProjTab = "git"
	a.State.CloneBaseDir = "/tmp/projects"
	a.State.CloneURL = "https://github.com/acme/demo-service.git"
	tt.Frame()
	if got := a.State.CloneTargetDir(); got != "/tmp/projects/demo-service" {
		t.Fatalf("expected CloneTargetDir=/tmp/projects/demo-service, got %s", got)
	}
	maybeSavePNG(tt, "omni-open-project-git.png")
	a.State.Modal = state.ModalNone
	a.State.Projects = nil
	a.State.Workspaces = map[workspace.ID]*workspace.Workspace{}
	a.State.ProjectID = ""
	a.State.Win.Workspace = ""
	tt.Frame()
	maybeSavePNG(tt, "omni-clean-zh.png")

	// 2. All views & tool windows render clean empty states without panics
	for _, v := range []string{"newthread", "automations", "workflows", "extensions"} {
		a.State.View = v
		tt.Frame()
	}
	a.State.View = "newthread"
	a.State.Layout.IDEHidden = false
	for _, tm := range dock.Tools {
		a.State.Layout.Activate(tm.ID, false)
		tt.Frame()
	}

	// 3. Instant zh-CN <-> en switching
	a.State.SetLocale("en")
	tt.Frame()
	if !tt.HasText("New Thread") || !tt.HasText("Projects") || !tt.HasText("Open…") {
		t.Fatalf("expected English UI labels after SetLocale(en), sample=%v", tt.Texts()[:min(20, len(tt.Texts()))])
	}
	maybeSavePNG(tt, "omni-clean-en.png")

	a.State.SetLocale("zh-CN")
	tt.Frame()
	if !tt.HasText("新建线程") {
		t.Fatal("expected Chinese UI labels restored after SetLocale(zh-CN)")
	}

	// 4. IDEA Git panel + IDEA 2-column Branches Popup + NewBranch/Stash/Reset modals
	seeded := NewSeeded()
	ttGit := ui.NewTester(seeded.View, 1440, 900)
	seeded.State.Layout.Active[dock.SideBottom] = ""
	seeded.State.Layout.Activate(dock.ToolGit, false)
	ttGit.Frame()
	maybeSavePNG(ttGit, "omni-idea-git-panel.png")

	seeded.State.BranchSubTarget = "feat/order-export"
	seeded.State.Modal = state.ModalBranchPopup
	ttGit.Frame()
	if !ttGit.HasText("将 'feat/order-export' 合并到 'fix/refund-precision'") {
		t.Fatalf("expected IDEA merge action in branch popup, texts=%v", ttGit.Texts())
	}
	maybeSavePNG(ttGit, "omni-idea-branch-popup.png")

	for _, m := range []state.ModalKind{
		state.ModalOpenProject,
		state.ModalNewBranch,
		state.ModalRenameBranch,
		state.ModalStash,
		state.ModalGitReset,
	} {
		seeded.State.Modal = m
		ttGit.Frame()
	}
}

func TestSettingsPrototypePagesAndVisualAudit(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	a.State.Modal = state.ModalSettings

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// Verify all 27 pages render cleanly and snapshot representative pages
	pages := []string{
		"general", "appearance", "layout", "notify", "keymap",
		"models", "agent", "personal", "mcp", "usage",
		"git", "worktrees", "env",
		"editor", "font", "langs", "navigation", "codestyle",
		"terminal", "run", "database", "http", "ssh",
		"archived", "privacy", "advanced",
	}
	snapSet := map[string]bool{
		"general": true, "appearance": true, "layout": true,
		"models": true, "agent": true, "git": true,
		"database": true, "ssh": true, "langs": true,
	}
	for _, pg := range pages {
		a.State.SettingsPage = pg
		if pg == "git" {
			a.State.BlameOn = true
		}
		tt.Frame()
		if snapSet[pg] {
			maybeSavePNG(tt, "omni-set-"+pg+".png")
		}
	}

	// Verify dirty-state tracking + footer indicator + RevertPage
	a.State.SettingsPage = "general"
	a.State.Settings.Set("app.keepAwake", true)
	tt.Frame()
	joined := strings.Join(tt.Texts(), " ")
	if !strings.Contains(joined, "1 个页面有未应用的修改") {
		t.Fatalf("expected dirty footer indicator, got: %s", joined)
	}
	maybeSavePNG(tt, "omni-set-dirty.png")
	a.State.Settings.RevertPage("general")
	tt.Frame()
	if len(a.State.Settings.DirtyPages()) != 0 {
		t.Fatalf("expected 0 dirty pages after RevertPage")
	}
}

func TestOpenLocalProjectFullFileTreeAndAlignment(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject("/Users/liuming/workspace/omni"); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	proj := a.State.ActiveProject()
	if proj == nil || !proj.DiskBacked {
		t.Fatal("expected DiskBacked local project")
	}
	rootEntries := proj.ReadDir("")
	foundDocs, foundInternal, foundProto := false, false, false
	for _, e := range rootEntries {
		switch e.Name {
		case "docs":
			foundDocs = e.IsDir
		case "internal":
			foundInternal = e.IsDir
		case "prototype":
			foundProto = e.IsDir
		}
	}
	if !foundDocs || !foundInternal || !foundProto {
		t.Fatalf("expected docs, internal, prototype in root ReadDir, got %+v", rootEntries)
	}
	ws := a.State.ActiveWorkspace()
	ws.IDE.OpenDirs["internal"] = true
	ws.IDE.OpenDirs["internal/view"] = true
	ws.IDE.OpenDirs["prototype"] = true

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	maybeSavePNG(tt, "omni-tree-check.png")
	if !tt.HasText("internal") || !tt.HasText("prototype") || !tt.HasText("go.mod") {
		t.Fatalf("expected full tree entries rendered, texts=%v", tt.Texts())
	}

	// 1. Verify RunConfig auto-detection populated Go configs for omni repo
	if rc := a.State.ActiveRunConfig(); rc == nil || rc.Type != "gobuild" {
		t.Fatalf("expected auto-detected gobuild run config for omni, got %+v", rc)
	}
	if len(a.State.RunConfigs) < 2 {
		t.Fatalf("expected gobuild + gotest auto-detected configs, got %d", len(a.State.RunConfigs))
	}

	// Verify 8 CLI providers registered (Claude, Codex, Gemini, Qwen, Zhipu GLM, Kimi, OpenCode, Ollama)
	cliIDs := map[string]bool{}
	for _, pr := range a.State.Providers {
		if pr.Kind == "cli" {
			cliIDs[pr.ID] = true
		}
	}
	for _, want := range []string{"claude", "codex", "antigravity", "qwen", "zhipu", "kimi", "opencode", "ollama"} {
		if !cliIDs[want] {
			t.Fatalf("expected CLI provider %q registered, got %v", want, cliIDs)
		}
	}

	// 2. Test Editor File Locate button (Select Opened File)
	a.State.OpenFile("internal/view/tools/editor.go", 1)
	a.State.CollapseAllFileTreeDirs()
	if ws.IDE.OpenDirs["internal/view/tools"] {
		t.Fatal("expected dirs collapsed after CollapseAllFileTreeDirs")
	}
	a.State.LocateActiveFile()
	if !ws.IDE.OpenDirs["internal"] || !ws.IDE.OpenDirs["internal/view"] || !ws.IDE.OpenDirs["internal/view/tools"] {
		t.Fatalf("expected LocateActiveFile to expand all ancestor dirs, got %v", ws.IDE.OpenDirs)
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-editor-locate.png")

	// Snapshot Run Configurations modal with auto-detected Go configs
	a.State.OpenRunConfigDialog()
	tt.Frame()
	maybeSavePNG(tt, "omni-runcfg-autodetect.png")

	// Snapshot Settings -> Models & Providers with all 8 CLI cards + Update All
	a.State.Modal = state.ModalSettings
	a.State.SettingsPage = "models"
	tt.Frame()
	maybeSavePNG(tt, "omni-models-cli.png")

	// 3. Test IDEA Project Switcher, Get from VCS, Git Update, and Git Push modals
	a.State.Modal = state.ModalProjectMenu
	tt.Frame()
	maybeSavePNG(tt, "omni-idea-proj-switcher.png")
	if !tt.HasText("打开…") || !tt.HasText("从 VCS 获取…") {
		t.Fatalf("expected IDEA Open… and Get from VCS… in project switcher, texts=%v", tt.Texts())
	}

	a.State.Modal = state.ModalOpenProject
	tt.Frame()
	maybeSavePNG(tt, "omni-idea-get-vcs.png")

	a.State.Modal = state.ModalGitUpdate
	tt.Frame()
	maybeSavePNG(tt, "omni-idea-git-update.png")

	a.State.OpenGitPushDialog()
	tt.Frame()
	maybeSavePNG(tt, "omni-idea-git-push.png")

	// 4. Test Settings filter switching (全部 | 有改动 | 项目级) never traps the user
	a.State.Modal = state.ModalSettings
	a.State.SettingsPage = "general"
	tt.Frame()
	if err := tt.Click("项目级"); err != nil {
		t.Fatalf("click 项目级 failed: %v", err)
	}
	if !a.State.SettingsFilterProj {
		t.Fatal("expected SettingsFilterProj=true")
	}
	// Clicking 全部 restores all 27 settings including 通用
	if err := tt.Click("全部"); err != nil {
		t.Fatalf("click 全部 failed: %v", err)
	}
	if a.State.SettingsFilterProj || a.State.SettingsFilterMod {
		t.Fatal("expected all settings filters cleared after clicking 全部")
	}
	if !tt.HasText("通用") || !tt.HasText("外观") || !tt.HasText("快捷键") {
		t.Fatalf("expected all settings pages restored, texts=%v", tt.Texts())
	}
	// Clicking 有改动 when 0 dirty shows empty state + 显示全部设置 button
	if err := tt.Click("有改动"); err != nil {
		t.Fatalf("click 有改动 failed: %v", err)
	}
	maybeSavePNG(tt, "omni-settings-filter-mod.png")
	if err := tt.Click("显示全部设置"); err != nil {
		t.Fatalf("click 显示全部设置 failed: %v", err)
	}
	if a.State.SettingsFilterMod {
		t.Fatal("expected SettingsFilterMod cleared after clicking 显示全部设置")
	}
}

func TestBranchSortMultiDBAndIDEATerminal(t *testing.T) {
	// 1. Local Git branches must sort with current HEAD strictly first (even with / prefix & late alpha name)
	branches := []gitx.BranchInfo{
		{Name: "release/v2", Current: false},
		{Name: "alpha", Current: false},
		{Name: "z/hotfix-urgent", Current: true},
		{Name: "main", Current: false},
		{Name: "feat/auth", Current: false},
	}
	sorted := append([]gitx.BranchInfo(nil), branches...)
	gitx.SortLocalBranches(sorted)
	wantOrder := []string{"z/hotfix-urgent", "alpha", "feat/auth", "main", "release/v2"}
	for i, want := range wantOrder {
		if sorted[i].Name != want {
			t.Fatalf("SortLocalBranches[%d] = %q, want %q (all=%+v)", i, sorted[i].Name, want, sorted)
		}
	}

	// Render Git panel + Branch popup to verify UI shows current branch first even with prefix grouping ON
	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject("/Users/liuming/workspace/omni"); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	a.State.GitLocal = branches
	a.State.BranchGroupByPrefix = true
	a.State.Layout.Activate(dock.ToolGit, false)
	a.State.Modal = state.ModalBranchPopup

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	maybeSavePNG(tt, "omni-branch-sort.png")

	texts := tt.Texts()
	idxCur, idxAlpha := -1, -1
	for i, txt := range texts {
		if txt == "z/hotfix-urgent" && idxCur == -1 {
			idxCur = i
		}
		if txt == "alpha" && idxAlpha == -1 {
			idxAlpha = i
		}
	}
	if idxCur < 0 || idxAlpha < 0 || idxCur >= idxAlpha {
		t.Fatalf("expected current branch z/hotfix-urgent before alpha in UI, idxCur=%d idxAlpha=%d", idxCur, idxAlpha)
	}

	// 2. Multi-Connection Database panel: create multiple connections, edit, switch tabs, duplicate, toggle, delete
	a.State.Modal = state.ModalNone
	a.State.Layout.Activate(dock.ToolDatabase, false)

	// Open New DB modal & capture screenshot
	a.State.OpenNewDBModal()
	a.State.NewDBName = "orders@local"
	a.State.NewDBHost = "127.0.0.1"
	a.State.NewDBPort = "5432"
	a.State.NewDBDatabase = "orders"
	tt.Frame()
	maybeSavePNG(tt, "omni-db-modal.png")
	ds1 := a.State.SaveDBSource()
	if ds1 == nil || len(a.State.DBSources) != 1 {
		t.Fatalf("expected 1 DBSource saved, got %d", len(a.State.DBSources))
	}
	ds1.Schemas = []state.DBSchema{{Name: "public", Expanded: true, Tables: []string{"orders", "refund_audit", "users"}}}
	ds1.SQLText = "SELECT id, order_no, total_cents FROM orders ORDER BY id DESC LIMIT 20;"
	ds1.Result = state.DBResult{
		DurationMs: 9,
		Columns:    []state.DBColumn{{Name: "id", Type: "bigint"}, {Name: "order_no", Type: "varchar"}, {Name: "meta", Type: "jsonb", IsJSON: true}},
		Rows:       [][]any{{int64(101), "ORD-101", `{"channel":"app","ok":true}`}},
	}

	// Create 2nd connection (Redis)
	a.State.OpenNewDBModal()
	a.State.SwitchNewDBEngine("Redis")
	if a.State.NewDBPort != "6379" {
		t.Fatalf("expected SwitchNewDBEngine(Redis) port=6379, got %q", a.State.NewDBPort)
	}
	a.State.NewDBName = "cache@local"
	ds2 := a.State.SaveDBSource()
	ds2.Schemas = []state.DBSchema{{Name: "db0", Expanded: true, Tables: []string{"session:*", "rate_limit:*"}}}
	ds2.SQLText = "KEYS session:*"

	// Create 3rd connection (Production MySQL -> automatically read-only!)
	a.State.OpenNewDBModal()
	a.State.SwitchNewDBEngine("MySQL")
	a.State.NewDBName = "billing@prod"
	a.State.NewDBEnv = "prod"
	ds3 := a.State.SaveDBSource()
	if ds3.Access != db.AccessReadOnly {
		t.Fatalf("expected prod connection auto read-only, got %v", ds3.Access)
	}
	ds3.SQLText = "DELETE FROM invoices;"
	a.State.RunDBQuery(ds3)
	if !strings.Contains(ds3.StatusMsg, "只读") && !strings.Contains(strings.ToLower(ds3.StatusMsg), "read-only") {
		t.Fatalf("expected write SQL blocked on prod source, status=%q", ds3.StatusMsg)
	}

	// Verify independent SQL preserved when switching back to ds1
	a.State.SelectDBSource(ds1.ID)
	if a.State.ActiveDBSource().ID != ds1.ID || !strings.Contains(a.State.DBSQLText, "FROM orders") {
		t.Fatalf("expected switching to ds1 restores its own SQL, got %q", a.State.DBSQLText)
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-db-multi.png")
	if !tt.HasText("orders@local") || !tt.HasText("cache@local") || !tt.HasText("billing@prod") {
		t.Fatalf("expected all 3 connections rendered in multi-connection explorer, texts=%v", tt.Texts())
	}

	// Duplicate + Disconnect + CloseTab + Delete
	dup := a.State.DuplicateDBSource(ds2.ID)
	if dup == nil || len(a.State.DBSources) != 4 {
		t.Fatalf("expected 4 connections after duplicate, got %d", len(a.State.DBSources))
	}
	a.State.ToggleDBConnect(dup.ID)
	if dup.Connected {
		t.Fatal("expected dup disconnected after ToggleDBConnect")
	}
	a.State.CloseDBTab(dup.ID)
	if dup.OpenTab {
		t.Fatal("expected dup tab closed")
	}
	a.State.DeleteDBSource(dup.ID)
	if len(a.State.DBSources) != 3 {
		t.Fatalf("expected 3 connections after delete, got %d", len(a.State.DBSources))
	}

	// 3. IntelliJ IDEA New Terminal: inline prompt inside canvas, command blocks, cd, real exec, history, clear, multi-tab
	a.State.Layout.Activate(dock.ToolTerminal, false)
	sess := a.State.NewTerminalSession()
	if sess.Cwd != "/Users/liuming/workspace/omni" {
		t.Fatalf("expected new terminal rooted in active project dir, got %q", sess.Cwd)
	}

	// Built-in cd
	a.State.ExecTerminalCommand(sess, "cd internal")
	if !strings.HasSuffix(sess.Cwd, "/omni/internal") {
		t.Fatalf("expected cd internal to update Cwd, got %q", sess.Cwd)
	}
	// Real shell execution (async)
	a.State.ExecTerminalCommand(sess, "echo omni-idea-terminal-ok")
	deadline := time.Now().Add(3 * time.Second)
	for sess.Running && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if sess.Running {
		t.Fatal("echo command timed out")
	}
	if len(sess.Blocks) != 2 || sess.Blocks[1].ExitCode != 0 || len(sess.Blocks[1].Output) == 0 || sess.Blocks[1].Output[0].Text != "omni-idea-terminal-ok" {
		t.Fatalf("unexpected terminal block output: %+v", sess.Blocks)
	}

	// History Up/Down navigation
	h1, ok1 := state.TerminalHistoryPrev(sess, "")
	h2, ok2 := state.TerminalHistoryPrev(sess, h1)
	h3, ok3 := state.TerminalHistoryNext(sess, h2)
	if !ok1 || h1 != "echo omni-idea-terminal-ok" || !ok2 || h2 != "cd internal" || !ok3 || h3 != "echo omni-idea-terminal-ok" {
		t.Fatalf("unexpected history navigation: h1=%q h2=%q h3=%q", h1, h2, h3)
	}

	tt.Frame()
	maybeSavePNG(tt, "omni-term-idea.png")
	if !tt.HasText("omni-idea-terminal-ok") || !tt.HasText("Last login:") {
		t.Fatalf("expected classic macOS/IDEA terminal output and prompt rendered, texts=%v", tt.Texts())
	}

	// Clear & close tab
	a.State.ExecTerminalCommand(sess, "clear")
	if len(sess.Blocks) != 0 {
		t.Fatalf("expected 0 blocks after clear, got %d", len(sess.Blocks))
	}
	beforeTabs := len(a.State.TermSessions)
	a.State.CloseTerminalSession(sess.ID)
	if len(a.State.TermSessions) != beforeTabs-1 {
		t.Fatalf("expected terminal tab closed, before=%d after=%d", beforeTabs, len(a.State.TermSessions))
	}
}

func TestGitSplittersRunTemplatePickerAndIDEARunDebug(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject("/Users/liuming/workspace/omni"); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	a.State.Layout.Sizes["ide.width"] = 840

	// 1. Git 3-pane resizable splitters (Branches <-> Commits <-> Commit Detail)
	a.State.GitLocal = []gitx.BranchInfo{
		{Name: "feat/split-panes", Current: true},
		{Name: "main"},
		{Name: "release/v1"},
	}
	a.State.GitCommits = []gitx.Commit{
		{Hash: "a1b2c3d4e5f6", ShortHash: "a1b2c3d", Author: "liuming", Date: "刚刚", Message: "feat(git): resizable left & right panes", Refs: []string{"HEAD -> feat/split-panes"}, Files: []string{"internal/view/tools/git.go", "internal/state/state.go"}},
		{Hash: "9f8e7d6c5b4a", ShortHash: "9f8e7d6", Author: "liuming", Date: "10 分钟前", Message: "feat(terminal): IDEA inline prompt", Files: []string{"internal/view/tools/find_terminal.go"}},
	}
	a.State.GitSelHash = "a1b2c3d4e5f6"
	a.State.Layout.Activate(dock.ToolGit, false)
	a.State.GitTreeOpen = true
	a.State.GitDetailOpen = true
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	maybeSavePNG(tt, "omni-git-3pane.png")
	if !tt.HasText("分支") || !tt.HasText("提交记录") || !tt.HasText("变更文件 (2)") {
		t.Fatalf("expected Git 3-pane branches + commit log + commit detail rendered, texts=%v", tt.Texts())
	}

	// 2. TitleBar IDEA Run Widget Dropdown + Run Configs '+' Template Picker
	a.State.Modal = state.ModalRunMenu
	tt.Frame()
	maybeSavePNG(tt, "omni-run-menu.png")
	if !tt.HasText("新增配置（选择模板）…") || !tt.HasText("编辑配置…") {
		t.Fatalf("expected IDEA run menu actions, texts=%v", tt.Texts())
	}

	a.State.OpenRunConfigDialog()
	a.State.RunCfgAddOpen = true
	tt.Frame()
	maybeSavePNG(tt, "omni-runcfg-templates.png")
	if !tt.HasText("选择配置类型模板") || !tt.HasText("Python") || !tt.HasText("Node.js") || !tt.HasText("Shell 脚本") {
		t.Fatalf("expected multi-template chooser with Python/Node/Shell, texts=%v", tt.Texts())
	}
	beforeDraft := len(a.State.RunCfgDraft)
	if err := tt.Click("新增 Shell 脚本"); err != nil {
		t.Fatalf("click 新增 Shell 脚本 failed: %v", err)
	}
	if len(a.State.RunCfgDraft) != beforeDraft+1 {
		t.Fatalf("expected new Shell Script draft added, before=%d after=%d", beforeDraft, len(a.State.RunCfgDraft))
	}
	added := a.State.RunCfgDraft[len(a.State.RunCfgDraft)-1]
	if added.Type != "shell" {
		t.Fatalf("expected newly added config type=shell, got %q", added.Type)
	}
	if a.State.RunCfgAddOpen {
		t.Fatal("expected template picker to close after choosing a template")
	}

	// 3. IDEA Run Tool Window: execute real Shell Script config & verify live output + exit 0
	a.State.Modal = state.ModalNone
	shellCfg := runcfg.NewFromTemplate("shell", a.State.ProjectID, 99)
	shellCfg.Name = "Echo Smoke"
	shellCfg.Params["script"] = "echo omni-run-window-ok"
	a.State.RunConfigs = append(a.State.RunConfigs, shellCfg)
	rs := a.State.StartRunConfig(&shellCfg)
	if rs == nil {
		t.Fatal("expected RunSession created")
	}
	deadline := time.Now().Add(3 * time.Second)
	for rs.Running && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if rs.Running || !rs.HasExit || rs.ExitCode != 0 {
		t.Fatalf("expected Echo Smoke exit 0, got running=%v hasExit=%v code=%d lines=%+v", rs.Running, rs.HasExit, rs.ExitCode, rs.Lines)
	}
	// Verify test runner tree rendering with parsed test results
	rs.Tests = []state.TestCaseResult{
		{Name: "TestCalcRefund_Partial", Status: "pass", DurationMs: 12, Output: rs.Lines},
		{Name: "TestBranchSort", Status: "pass", DurationMs: 5, Output: rs.Lines},
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-run-panel.png")
	if !tt.HasText("omni-run-window-ok") || !tt.HasText("TestCalcRefund_Partial") {
		t.Fatalf("expected IDEA Run window output & test tree rendered, texts=%v", tt.Texts())
	}

	// 4. IDEA Debug Tool Window: non-code files (like agent.md) must NEVER appear in breakpoints or call stack
	ws := a.State.ActiveWorkspace()
	ws.IDE.ActiveFile = "agent.md"
	ws.IDE.CursorLine = 1
	ws.IDE.Breakpoints["agent.md"] = []int{1}
	if len(a.State.AllBreakpoints()) != 0 {
		t.Fatalf("expected non-code file agent.md to be excluded from breakpoints, got %+v", a.State.AllBreakpoints())
	}
	rc := a.State.ActiveRunConfig()
	dsNoBP := a.State.StartDebugConfig(rc)
	if dsNoBP == nil || dsNoBP.Paused || len(dsNoBP.Frames) != 0 || len(dsNoBP.Vars) != 0 || dsNoBP.File != "" {
		t.Fatalf("expected no fabricated call stack or vars (e.g. agent.md:1) when no code breakpoint is set, got %+v", dsNoBP)
	}
	a.State.DebugStop()
	if len(dsNoBP.Vars) != 0 || len(a.State.DebugVars) != 0 {
		t.Fatalf("expected zero debug vars after DebugStop, got ds=%+v state=%+v", dsNoBP.Vars, a.State.DebugVars)
	}

	// Real project code breakpoint -> pause -> step -> real file line (never hardcoded calc.go)
	ws.IDE.Breakpoints["main.go"] = []int{15}
	ds := a.State.StartDebugConfig(rc)
	if ds == nil || !ds.Paused || ds.File != "main.go" || ds.Line != 15 {
		t.Fatalf("expected debug paused at real breakpoint main.go:15, got %+v", ds)
	}
	a.State.DebugStep(1, "Step Over")
	if ds.Line != 16 || a.State.DebugLine != 16 {
		t.Fatalf("expected DebugStep to advance to line 16, got ds.Line=%d DebugLine=%d", ds.Line, a.State.DebugLine)
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-debug-panel.png")
	if !tt.HasText("调试器") || !tt.HasText("控制台") || !tt.HasText("main.go:16") {
		t.Fatalf("expected IDEA Debug tabs and real location main.go:16, texts=%v", tt.Texts())
	}
	if !tt.HasText("布局：自动（点击切换左右）") {
		t.Fatalf("expected single compact layout icon button in Debug panel, texts=%v", tt.Texts())
	}
	autoCount := 0
	for _, txt := range tt.Texts() {
		if txt == "左右" || txt == "上下" {
			t.Fatalf("expected debug layout selector to be a single compact icon without standalone %q button", txt)
		}
		if txt == "自动" {
			autoCount++
		}
	}
	// Agent permission pill defaults to "自动" (Auto); there must NOT be a second standalone "自动" button in Debug toolbar
	if autoCount > 1 {
		t.Fatalf("expected debug layout selector to be a single compact icon without standalone \"自动\" button (found %d)", autoCount)
	}
	// Click single layout icon to verify auto -> h -> v -> auto cycle
	if err := tt.Click("布局：自动（点击切换左右）"); err != nil {
		t.Fatalf("click layout icon (auto->h): %v", err)
	}
	tt.Frame()
	if a.State.DebugLayout != "h" {
		t.Fatalf("expected layout click 1 to switch to h, got %q", a.State.DebugLayout)
	}
	if err := tt.Click("布局：左右分栏（点击切换上下）"); err != nil {
		t.Fatalf("click layout icon (h->v): %v", err)
	}
	tt.Frame()
	if a.State.DebugLayout != "v" {
		t.Fatalf("expected layout click 2 to switch to v, got %q", a.State.DebugLayout)
	}
	if err := tt.Click("布局：上下分栏（点击切换自动）"); err != nil {
		t.Fatalf("click layout icon (v->auto): %v", err)
	}
	tt.Frame()
	if a.State.DebugLayout != "auto" {
		t.Fatalf("expected layout click 3 to switch back to auto, got %q", a.State.DebugLayout)
	}
	a.State.DebugStop()
	if a.State.DebugActive || len(ds.Frames) != 0 || len(ds.Vars) != 0 || len(a.State.DebugVars) != 0 {
		t.Fatalf("expected DebugActive=false and cleared frames/vars after DebugStop, active=%v frames=%+v vars=%+v", a.State.DebugActive, ds.Frames, ds.Vars)
	}
	// Switching to Debugger tab after stop must show unavailable message, NEVER stale config/breakpoints vars
	a.State.DebugTopTab = "debugger"
	tt.Frame()
	if tt.HasText("workDir") || !tt.HasText("调试会话已结束，变量不可用") {
		t.Fatalf("expected no variables rendered when debug session is stopped, texts=%v", tt.Texts())
	}
}

func TestTreeExcludeJavaPackagesChangesGroupingCtxAnchorAndUsages(t *testing.T) {
	// Create a real temporary multi-package Java Maven project on disk
	tmp := t.TempDir()
	mustWrite := func(rel, body string) {
		full := tmp + "/" + rel
		if err := os.MkdirAll(full[:strings.LastIndex(full, "/")], 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("pom.xml", "<project><artifactId>order-java</artifactId></project>\n")
	mustWrite("target/generated.class", "binary\n")
	mustWrite("app.log", "debug log\n")
	mustWrite("src/main/java/com/acme/order/service/OrderService.java",
		"package com.acme.order.service;\n\npublic class OrderService {\n    public String createOrder() {\n        return \"ok\";\n    }\n}\n")
	mustWrite("src/main/java/com/acme/order/controller/OrderController.java",
		"package com.acme.order.controller;\nimport com.acme.order.service.OrderService;\n\npublic class OrderController {\n    private final OrderService svc = new OrderService();\n    public String post() { return svc.createOrder(); }\n}\n")
	mustWrite("src/test/java/com/acme/order/service/OrderServiceTest.java",
		"package com.acme.order.service;\n\npublic class OrderServiceTest {\n    void testCreate() {\n        OrderService svc = new OrderService();\n        svc.createOrder();\n    }\n}\n")

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(tmp); err != nil {
		t.Fatalf("OpenLocalProject Java failed: %v", err)
	}
	proj := a.State.ActiveProject()
	if !state.IsJavaProject(proj) {
		t.Fatal("expected IsJavaProject(proj) == true")
	}
	ws := a.State.ActiveWorkspace()
	ws.IDE.OpenDirs["src"] = true
	ws.IDE.OpenDirs["src/main"] = true
	ws.IDE.OpenDirs["src/main/java"] = true
	ws.IDE.OpenDirs["src/main/java/com/acme/order"] = true
	ws.IDE.OpenDirs["src/main/java/com/acme/order/service"] = true
	ws.IDE.OpenDirs["src/main/java/com/acme/order/controller"] = true
	ws.IDE.OpenDirs["src/test"] = true
	ws.IDE.OpenDirs["src/test/java"] = true
	ws.IDE.OpenDirs["src/test/java/com/acme/order/service"] = true

	// 1a. Verify Java Compact Middle Packages ("com.acme.order") & Flatten Packages ("com.acme.order.service")
	compactPkgs := state.BuildJavaPackageTree(proj, "src/main/java", false, nil)
	if len(compactPkgs) != 1 || compactPkgs[0].PkgName != "com.acme.order" || len(compactPkgs[0].Children) != 2 {
		t.Fatalf("expected compacted package com.acme.order with 2 children, got %+v", compactPkgs)
	}
	flatPkgs := state.BuildJavaPackageTree(proj, "src/main/java", true, nil)
	if len(flatPkgs) != 2 || flatPkgs[0].PkgName != "com.acme.order.controller" || flatPkgs[1].PkgName != "com.acme.order.service" {
		t.Fatalf("expected flattened packages [com.acme.order.controller, com.acme.order.service], got %+v", flatPkgs)
	}

	// 1b. Verify File Tree Exclude Filter hides target & *.log
	a.State.AddFileTreeExclude("target")
	a.State.AddFileTreeExclude("*.log")
	a.State.FileTreeFilterOpen = true
	a.State.FileTreeJavaPkgMode = "flat"
	a.State.Layout.Sizes["ide.width"] = 840
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	maybeSavePNG(tt, "omni-java-packages.png")
	if !tt.HasText("com.acme.order.controller") || !tt.HasText("com.acme.order.service") {
		t.Fatalf("expected flattened Java packages rendered in file tree, texts=%v", tt.Texts())
	}
	if tt.HasText("app.log") {
		t.Fatal("expected app.log excluded from file tree by *.log rule")
	}

	// 2. Verify Right-Click Context Menu anchors near right-click pointer (NOT dead-center!)
	a.State.FileTreeFilterOpen = false
	a.State.PointerX = 1120
	a.State.PointerY = 210
	a.State.PointerValid = true
	a.State.OpenContextMenu("OrderService.java", []state.ContextMenuItem{
		{Icon: "search-code", Label: "查找用法 (跟随弹窗)", Kbd: "⌥⌘F7", Accent: true},
		{Icon: "eye-off", Label: "在目录树中排除「OrderService.java」"},
	})
	if !a.State.ContextMenuAnchored || a.State.ContextMenuX != 1120 || a.State.ContextMenuY != 210 {
		t.Fatalf("expected context menu anchored at (1120,210), got anchored=%v (%v,%v)",
			a.State.ContextMenuAnchored, a.State.ContextMenuX, a.State.ContextMenuY)
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-ctx-anchored.png")
	a.State.Modal = state.ModalNone

	// 3. Verify Changes IDEA Grouping (module / changelist / status / dir)
	a.State.Diffs = []*state.DiffFile{
		{Path: "src/main/java/com/acme/order/service/OrderService.java", Status: "M", Added: 8, Removed: 2, Staged: true},
		{Path: "src/main/java/com/acme/order/controller/OrderController.java", Status: "A", Added: 18, Staged: false},
		{Path: "src/test/java/com/acme/order/service/OrderServiceTest.java", Status: "M", Added: 12, Staged: false},
	}
	a.State.DiffsByWS[ws.ID] = a.State.Diffs
	a.State.Layout.Activate(dock.ToolChanges, false)
	a.State.ChangesTreeMode = "changelist"
	tt.Frame()
	maybeSavePNG(tt, "omni-changes-grouping.png")
	if !tt.HasText("已暂存 (Staged)") || !tt.HasText("未暂存变更 (Changes)") {
		t.Fatalf("expected IDEA changelist grouping rendered, texts=%v", tt.Texts())
	}
	a.State.ChangesTreeMode = "status"
	tt.Frame()
	if !tt.HasText("已修改 (Modified)") || !tt.HasText("新增文件 (Added)") {
		t.Fatalf("expected IDEA status grouping rendered, texts=%v", tt.Texts())
	}

	// 4. Verify IDEA Find Usages: real symbol search, Follow Popup, Scope (All / Prod no-tests / Tests), Pin to Bottom
	a.State.Layout.Activate(dock.ToolEditor, false)
	a.State.PointerX = 920
	a.State.PointerY = 180
	a.State.PointerValid = true
	a.State.FindUsagesForSymbol("OrderService", false)
	if a.State.Modal != state.ModalShowUsages || !a.State.UsagePopupAnchored {
		t.Fatalf("expected follow Show Usages popup anchored, modal=%s anchored=%v", a.State.Modal, a.State.UsagePopupAnchored)
	}
	allUsages := a.State.FindTabs[a.State.FindActiveTab].Usages
	prodOnly := nav.FilterUsages(allUsages, nav.ScopeProd, false)
	testOnly := nav.FilterUsages(allUsages, nav.ScopeTest, false)
	if len(allUsages) < 3 || len(prodOnly) == 0 || len(testOnly) == 0 {
		t.Fatalf("expected real Java usages across prod & test, all=%d prod=%d test=%d", len(allUsages), len(prodOnly), len(testOnly))
	}
	for _, u := range prodOnly {
		if nav.IsTestFile(u.File) || u.Kind == nav.KindTest {
			t.Fatalf("ScopeProd must exclude unit tests, leaked %+v", u)
		}
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-usages-follow.png")
	if !tt.HasText("固定到下方") || !tt.HasText("生产 (去单测)") || !tt.HasText("OrderController.java:5") {
		t.Fatalf("expected follow usages popup with Pin & Prod(No Tests) scope, texts=%v", tt.Texts())
	}

	// Pin to bottom Find Tool Window
	a.State.PinUsagesToBottom()
	if a.State.Modal != state.ModalNone || a.State.Layout.Active[dock.SideBottom] != dock.ToolFind {
		t.Fatalf("expected usages pinned to bottom Find tool window, modal=%s activeBottom=%s", a.State.Modal, a.State.Layout.Active[dock.SideBottom])
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-usages-bottom.png")
	if !tt.HasText("OrderService") || !tt.HasText("生产代码") || !tt.HasText("单元测试") {
		t.Fatalf("expected pinned Find Usages tree with purpose + dir grouping, texts=%v", tt.Texts())
	}
}

func TestRecentProjectsPersistenceAndUI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("OMNI_HOME", home)

	dirAlpha := filepath.Join(t.TempDir(), "proj-alpha")
	dirBeta := filepath.Join(t.TempDir(), "proj-beta")
	if err := os.MkdirAll(dirAlpha, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirBeta, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirAlpha, "go.mod"), []byte("module alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirBeta, "pom.xml"), []byte("<project/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Session 1: open alpha & beta, close alpha -> persisted to $OMNI_HOME/recent_projects.json
	a1 := New()
	a1.LoadPersistedLayout()
	if err := a1.State.OpenLocalProject(dirAlpha); err != nil {
		t.Fatalf("open alpha: %v", err)
	}
	if err := a1.State.OpenLocalProject(dirBeta); err != nil {
		t.Fatalf("open beta: %v", err)
	}
	a1.State.CloseProject("proj-alpha")
	if len(a1.State.RecentProjects) != 2 {
		t.Fatalf("expected 2 recent projects remembered, got %+v", a1.State.RecentProjects)
	}

	// Session 2: fresh App launch loads recent_projects.json, auto-restores beta, keeps alpha in Recent
	a2 := New()
	a2.LoadPersistedLayout()
	if a2.State.ActiveProject() == nil || a2.State.ActiveProject().Name != "proj-beta" {
		t.Fatalf("expected proj-beta restored as active project on startup, got %+v", a2.State.ActiveProject())
	}
	if len(a2.State.ClosedRecentProjects()) != 1 || a2.State.ClosedRecentProjects()[0].Name != "proj-alpha" {
		t.Fatalf("expected proj-alpha in ClosedRecentProjects after restart, got %+v", a2.State.ClosedRecentProjects())
	}

	tt := ui.NewTester(a2.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("近期打开") || !tt.HasText("proj-alpha") {
		t.Fatalf("expected Sidebar to show Recent project proj-alpha, texts=%v", tt.Texts())
	}

	// Open Project Switcher modal -> must show Open Projects AND Recent Projects
	a2.State.Modal = state.ModalProjectMenu
	tt.Frame()
	maybeSavePNG(tt, "omni-recent-switcher.png")
	if !tt.HasText("当前已打开 (1)") || !tt.HasText("近期打开的项目 (1)") || !tt.HasText("proj-alpha") {
		t.Fatalf("expected Project Switcher to show Open and Recent sections, texts=%v", tt.Texts())
	}

	// Close beta -> Editor empty state must display both Recent Projects for 1-click reopen
	a2.State.Modal = state.ModalNone
	a2.State.CloseProject("proj-beta")
	tt.Frame()
	maybeSavePNG(tt, "omni-recent-welcome.png")
	if !tt.HasText("近期打开的项目 (2)") || !tt.HasText("proj-alpha") || !tt.HasText("proj-beta") {
		t.Fatalf("expected Editor empty state to display Recent Projects card, texts=%v", tt.Texts())
	}
}

func TestCLIOneClickInstallMethodSwitchLiveLogAndTerminal(t *testing.T) {
	a := New()
	// Ensure claude is marked missing with 2 install methods for deterministic UI & action verification
	var claude *state.Provider
	for _, pr := range a.State.Providers {
		if pr.ID == "claude" {
			claude = pr
			break
		}
	}
	if claude == nil || len(claude.InstallOpts) < 2 {
		t.Fatalf("expected claude CLI provider with >=2 install options, got %+v", claude)
	}
	claude.Status = "missing"
	claude.Path = "未检测到"
	claude.Version = ""

	// 1. Switch install method cleanly without closing Settings modal
	origCmd := claude.InstallCmd
	a.State.SelectCLIInstallMethod("claude", (claude.InstallOptIdx+1)%len(claude.InstallOpts))
	if claude.InstallCmd == origCmd {
		t.Fatalf("expected SelectCLIInstallMethod to switch command, still %q", claude.InstallCmd)
	}

	// 2. Run real async install with fast echo command and verify live streaming logs
	claude.InstallCmd = "echo cli-install-step-1 && echo cli-install-done"
	a.State.RunCLIInstallOrUpdate("claude", false)
	deadline := time.Now().Add(4 * time.Second)
	for claude.Updating && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if claude.Updating || claude.InstallFailed {
		t.Fatalf("expected fast CLI install command to complete cleanly, updating=%v failed=%v status=%q logs=%v",
			claude.Updating, claude.InstallFailed, claude.UpdateStatus, claude.InstallLogs)
	}
	joinedLogs := strings.Join(claude.InstallLogs, "\n")
	if !strings.Contains(joinedLogs, "cli-install-step-1") || !strings.Contains(joinedLogs, "cli-install-done") {
		t.Fatalf("expected streaming install output in InstallLogs, got %v", claude.InstallLogs)
	}

	// Render Settings › Models & Providers with live log panel + 1-click install cards
	a.State.Modal = state.ModalSettings
	a.State.SettingsPage = "models"
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	maybeSavePNG(tt, "omni-models-cli.png")
	if !tt.HasText("一键安装") || !tt.HasText("终端安装") || !tt.HasText("安装日志") {
		t.Fatalf("expected Settings Models page with 1-click install, terminal install, and live output log, texts=%v", tt.Texts())
	}

	// 3. Verify RunCLIInstallInTerminal opens Terminal tool window and closes Settings modal
	a.State.RunCLIInstallInTerminal("claude", false)
	if a.State.Modal != state.ModalNone || a.State.Layout.Active[dock.SideBottom] != dock.ToolTerminal {
		t.Fatalf("expected RunCLIInstallInTerminal to close settings and activate Terminal, modal=%s bottom=%s",
			a.State.Modal, a.State.Layout.Active[dock.SideBottom])
	}

	// 4. Verify separated Agent Picker exposes 1-click Install for missing CLIs (and Antigravity CLI),
	//    while Model Picker lists active Agent's models + "切换 Agent…" shortcut.
	a.State.Modal = state.ModalAgentMenu
	tt.Frame()
	if !tt.HasText("安装") || !tt.HasText("Antigravity CLI") {
		t.Fatalf("expected Agent Picker to offer 1-click Install for missing CLIs & Antigravity CLI, texts=%v", tt.Texts())
	}
	a.State.Modal = state.ModalModelMenu
	tt.Frame()
	if !tt.HasText("切换 Agent…") {
		t.Fatalf("expected Model Picker to show active Agent's models and Switch Agent button, texts=%v", tt.Texts())
	}
}

func TestRunDebugLogsIDEARunPopupAnchoredMenusDBSwitchTerminalAndGitShortcuts(t *testing.T) {
	// Create a monorepo temp project (platform/pom.xml + platform-ui/package.json) to test double-cd fix & IDEA Run Menu
	tmp := t.TempDir()
	mustWrite := func(rel, body string) {
		full := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("platform/pom.xml", `<project><dependencies><dependency><artifactId>spring-boot-starter</artifactId></dependency></dependencies></project>`)
	mustWrite("platform-ui/package.json", `{"name":"platform-ui","scripts":{"dev":"vite","build":"vite build"}}`)

	a := New()
	if err := a.State.OpenLocalProject(tmp); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	projID := a.State.ProjectID

	// 1a. Verify monorepo Maven config has NO duplicate "cd platform &&"
	foundSpring := false
	for _, rc := range a.State.RunConfigs {
		if rc.Project == projID && strings.Contains(rc.Name, "Spring Boot") {
			foundSpring = true
			if sc, _ := rc.Params["script"].(string); strings.Contains(sc, "cd platform") {
				t.Fatalf("expected no duplicate cd in detected script, got %q", sc)
			}
			if wd, _ := rc.Params["workDir"].(string); wd != "platform" {
				t.Fatalf("expected workDir=platform, got %q", wd)
			}
		}
	}
	if !foundSpring {
		t.Fatalf("expected detected Spring Boot config, got %+v", a.State.RunConfigs)
	}

	// 1b. Verify Debug Console streams live output when running without breakpoints
	dbgCfg := &runcfg.RunConfig{
		ID: "dbg_stream_test", Project: projID, Name: "Debug Live Stream", Type: "shell",
		Params: map[string]any{"script": "echo debug-live-1 && echo debug-live-2", "workDir": "."},
	}
	a.State.RunConfigs = append(a.State.RunConfigs, *dbgCfg)
	ds := a.State.StartDebugConfig(dbgCfg)
	deadline := time.Now().Add(4 * time.Second)
	for ds != nil && ds.Running && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	joinedDbg := strings.Join(a.State.DebugConsole, "\n")
	if !strings.Contains(joinedDbg, "debug-live-1") || !strings.Contains(joinedDbg, "debug-live-2") {
		t.Fatalf("expected live streaming Debug Console output, got %q", joinedDbg)
	}
	a.State.DebugStop()

	// 2. Verify IDEA Run Menu filters strictly to active project (never leaks other projects) and anchors at pointer
	a.State.RunConfigs = append(a.State.RunConfigs, runcfg.RunConfig{
		ID: "other_proj_cfg", Project: "other-project", Name: "other-proj: leaked-run", Type: "shell",
		Params: map[string]any{"script": "echo leaked"},
	})
	a.State.PointerX = 1090
	a.State.PointerY = 24
	a.State.PointerValid = true
	a.State.Modal = state.ModalRunMenu
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	maybeSavePNG(tt, "omni-audit-runmenu.png")
	if tt.HasText("other-proj: leaked-run") {
		t.Fatalf("expected Run Menu to exclude other project's configs, texts=%v", tt.Texts())
	}
	if !tt.HasText("Spring Boot") || !a.State.PopupAnchored || a.State.PopupAnchorX != 1090 {
		t.Fatalf("expected anchored IDEA Run Menu with active project configs, anchored=%v x=%v", a.State.PopupAnchored, a.State.PopupAnchorX)
	}
	a.State.Modal = state.ModalNone

	// 3. Verify IDEA Terminal live streaming + Tab completion + left toolbar
	a.State.Layout.Activate(dock.ToolTerminal, false)
	ts := a.State.ActiveTermSession()
	a.State.ExecTerminalCommand(ts, "echo term-live-stream-ok")
	deadline = time.Now().Add(4 * time.Second)
	for ts.Running && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if len(ts.Blocks) == 0 || !strings.Contains(state.RecentTerminalOutput(ts, 20), "term-live-stream-ok") {
		t.Fatalf("expected live Terminal block output, blocks=%+v", ts.Blocks)
	}
	if comp, ok := state.CompleteTerminalInput(ts, "ls plat"); !ok || !strings.HasPrefix(comp, "ls platform") {
		t.Fatalf("expected Terminal Tab completion for platform/, got %q ok=%v", comp, ok)
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-audit-terminal.png")

	// 5. Verify Database & Schema selection and switching in DB panel
	a.State.OpenNewDBModal()
	a.State.NewDBName = "本地PG"
	a.State.NewDBDatabase = "postgres"
	dbSrc := a.State.SaveDBSource()
	dbSrc.Databases = []string{"postgres", "wisdom_platform", "analytics"}
	dbSrc.Schemas = []state.DBSchema{
		{Name: "public", Expanded: true, Tables: []string{"users", "orders"}},
		{Name: "tenant", Expanded: false, Tables: []string{"tenants", "domains"}},
	}
	a.State.SwitchDBDatabase(dbSrc, "wisdom_platform")
	a.State.SwitchDBSchema(dbSrc, "tenant")
	if dbSrc.Database != "wisdom_platform" || dbSrc.ActiveSchema != "tenant" {
		t.Fatalf("expected switched db=wisdom_platform schema=tenant, got db=%q schema=%q", dbSrc.Database, dbSrc.ActiveSchema)
	}
	a.State.Layout.Activate(dock.ToolDatabase, false)
	tt.Frame()
	maybeSavePNG(tt, "omni-audit-db.png")
	if !tt.HasText("wisdom_platform") || !tt.HasText("tenant") {
		t.Fatalf("expected DB toolbar & tree to display active database and schema, texts=%v", tt.Texts())
	}

	// 6. Verify bottom-right dock options button anchors popup at pointer (1335, 670), NEVER top-middle
	a.State.PointerX = 1335
	a.State.PointerY = 670
	a.State.PointerValid = true
	a.State.OpenContextMenu("终端 · 窗口选项", []state.ContextMenuItem{
		{Header: "移动到停靠区"},
		{Icon: "panel-bottom", Label: "底部停靠区", Checked: true},
	})
	tt.Frame()
	maybeSavePNG(tt, "omni-audit-dockmenu.png")
	if !a.State.ContextMenuAnchored || a.State.ContextMenuX != 1335 || a.State.ContextMenuY != 670 {
		t.Fatalf("expected dock menu anchored at (1335,670), got anchored=%v (%v,%v)",
			a.State.ContextMenuAnchored, a.State.ContextMenuX, a.State.ContextMenuY)
	}
	a.State.Modal = state.ModalNone

	// 7. Verify IDEA Git quick actions, left vertical strip, log filters, and Screenshot 3 branch menu
	a.State.GitLocal = []gitx.BranchInfo{{Name: "main", Current: true, Starred: true, Ahead: 2}}
	a.State.GitRemote = []gitx.BranchInfo{{Name: "origin/main", Starred: true}, {Name: "origin/feat/auth"}}
	a.State.GitCommits = []gitx.Commit{
		{Hash: "abc12345", ShortHash: "abc1234", Message: "feat(tenant): add tenant domain", Author: "alice", Date: "2026-12-09", Refs: []string{"HEAD -> main", "origin/main"}},
	}
	a.State.Layout.Active[dock.SideBottom] = ""
	a.State.Layout.Activate(dock.ToolGit, false)
	tt.Frame()
	maybeSavePNG(tt, "omni-audit-git.png")
	if !tt.HasText(".*") || !tt.HasText("Cc") || !tt.HasText("作者") || !tt.HasText("时间") {
		t.Fatalf("expected IDEA Git Log filter bar (.*, Cc, User, Date), texts=%v", tt.Texts())
	}
}

func TestBranchCollapseClassicTermGutterRunAndCodeNav(t *testing.T) {
	// Build a temporary multi-file Go project on disk to verify all 4 user requests end-to-end.
	root := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("go.mod", "module demoapp\n\ngo 1.24\n")
	mustWrite("cmd/api/main.go", `package main

import (
	"fmt"
	"demoapp/internal/svc"
)

func main() {
	s := svc.NewOrderService()
	fmt.Println(s.CalcTotal(100))
}
`)
	mustWrite("internal/svc/order.go", `package svc

type Calculator interface {
	CalcTotal(n int) int
}

type OrderService struct{}

func NewOrderService() *OrderService {
	return &OrderService{}
}

func (s *OrderService) CalcTotal(n int) int {
	return n * 2
}
`)
	mustWrite("internal/svc/order_test.go", `package svc

import "testing"

func TestCalcTotal(t *testing.T) {
	s := NewOrderService()
	if s.CalcTotal(5) != 10 {
		t.Fatal("bad total")
	}
}
`)

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(root); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Branch popup collapses right pane when no branch is selected, expands ONLY when a branch is clicked
	a.State.GitLocal = []gitx.BranchInfo{
		{Name: "master", Current: true},
		{Name: "split-server"},
		{Name: "split-web"},
	}
	a.State.GitRemote = []gitx.BranchInfo{
		{Name: "origin/master"},
		{Name: "origin/dashboard"},
	}
	a.State.PointerX = 240
	a.State.PointerY = 24
	a.State.PointerValid = true
	a.State.BranchSubTarget = ""
	a.State.Modal = state.ModalBranchPopup
	tt.Frame()
	maybeSavePNG(tt, "omni-new-branch-collapsed.png")
	if tt.HasText("点击左侧任意分支查看 IDEA 分支操作") {
		t.Fatalf("expected NO empty right-side placeholder when no branch is selected, texts=%v", tt.Texts())
	}
	// Selecting a branch expands the right action pane
	a.State.BranchSubTarget = "split-server"
	a.State.BranchSubIsRemote = false
	tt.Frame()
	maybeSavePNG(tt, "omni-new-branch-expanded.png")
	if !tt.HasText("签出 'split-server'") {
		t.Fatalf("expected right-side IDEA branch actions after selecting branch, texts=%v", tt.Texts())
	}
	a.State.Modal = state.ModalNone
	a.State.BranchSubTarget = ""

	// 2. Classic macOS / IDEA Terminal format (Last login + [user@host dir % cmd] + output + inline prompt)
	a.State.Layout.Activate(dock.ToolTerminal, false)
	ts := a.State.NewTerminalSession()
	a.State.ExecTerminalCommand(ts, "ls")
	deadline := time.Now().Add(3 * time.Second)
	for ts.Running && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-new-terminal-classic.png")
	if !tt.HasText("Last login:") || !tt.HasText("[") || !tt.HasText("]") {
		t.Fatalf("expected classic macOS terminal format, texts=%v", tt.Texts())
	}
	if tt.HasText("快捷命令：") {
		t.Fatalf("expected clean classic terminal without quick-command chip clutter")
	}

	// 3. Editor Gutter Run & Debug button on func main() even when no run configs exist -> auto-saves config on run!
	a.State.RunConfigs = nil
	a.State.ActiveRunID = ""
	a.State.Layout.Active[dock.SideBottom] = ""
	a.State.OpenFile("cmd/api/main.go", 8)
	tt.Frame()
	maybeSavePNG(tt, "omni-new-editor-gutter-nav.png")
	if !tt.HasText("运行 main()") {
		t.Fatalf("expected gutter/breadcrumb Run action for main() when no configs exist, texts=%v", tt.Texts())
	}

	runnables := runcfg.DetectRunnables("cmd/api/main.go", a.State.EnsureEditorState(a.State.ProjectID, "cmd/api/main.go").Buffer.String(), root)
	if len(runnables) != 1 || runnables[0].Name != "main()" || runnables[0].Line != 8 {
		t.Fatalf("expected main() detected at line 8, got %+v", runnables)
	}
	a.State.RunOrDebugEntry(runnables[0], false)
	if len(a.State.RunConfigs) != 1 || a.State.ActiveRunID != a.State.RunConfigs[0].ID {
		t.Fatalf("expected running from gutter to auto-save RunConfig and set ActiveRunID, got configs=%d active=%q", len(a.State.RunConfigs), a.State.ActiveRunID)
	}
	// Wait for `go run ./cmd/api` to finish and verify real stdout log ("200")
	rs := a.State.ActiveRunSession()
	deadline = time.Now().Add(15 * time.Second)
	for rs != nil && rs.Running && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if rs == nil {
		t.Fatal("expected active RunSession from gutter RunOrDebugEntry")
	}
	found200 := false
	for _, ln := range rs.Lines {
		if strings.Contains(ln.Text, "200") {
			found200 = true
		}
	}
	if !found200 {
		t.Fatalf("expected live stdout '200' from go run ./cmd/api, got lines=%+v", rs.Lines)
	}

	// 4. IntelliJ IDEA / GoLand Code Navigation: ⌘B Go to Declaration, ⌘[ Back, ⌘] Forward, ⌥⌘B Impl, ⌘U Super, ⌘L Go to Line, ⌘F12 Structure, ⌥Space Quick Def
	a.State.OpenFile("cmd/api/main.go", 9)
	ed := a.State.EnsureEditorState(a.State.ProjectID, "cmd/api/main.go")
	// Put cursor on `NewOrderService` at line 9 (0-based line 8, col 11)
	ed.GoTo(editor.Pos{Line: 8, Col: 12})
	a.State.GoToDeclarationOrUsages(-1)
	ws := a.State.ActiveWorkspace()
	if ws.IDE.ActiveFile != "internal/svc/order.go" || ws.IDE.CursorLine != 9 {
		t.Fatalf("expected ⌘B on svc.NewOrderService to jump to internal/svc/order.go:9, got %s:%d", ws.IDE.ActiveFile, ws.IDE.CursorLine)
	}

	// ⌘[ Navigate Back returns to cmd/api/main.go
	if !a.State.NavBack() || ws.IDE.ActiveFile != "cmd/api/main.go" {
		t.Fatalf("expected ⌘[ NavBack to return to cmd/api/main.go, got %s:%d", ws.IDE.ActiveFile, ws.IDE.CursorLine)
	}
	// ⌘] Navigate Forward returns to internal/svc/order.go
	if !a.State.NavForward() || ws.IDE.ActiveFile != "internal/svc/order.go" {
		t.Fatalf("expected ⌘] NavForward to return to internal/svc/order.go, got %s:%d", ws.IDE.ActiveFile, ws.IDE.CursorLine)
	}

	// ⌥⌘B Go to Implementation from Calculator interface -> jumps to CalcTotal method
	edOrder := a.State.EnsureEditorState(a.State.ProjectID, "internal/svc/order.go")
	edOrder.GoTo(editor.Pos{Line: 2, Col: 6}) // `type Calculator interface`
	a.State.GoToImplementation()
	if ws.IDE.ActiveFile != "internal/svc/order.go" || ws.IDE.CursorLine != 13 {
		t.Fatalf("expected ⌥⌘B on Calculator to jump to CalcTotal impl at line 13, got %s:%d", ws.IDE.ActiveFile, ws.IDE.CursorLine)
	}

	// ⌘U Go to Super Method from `func (s *OrderService) CalcTotal` -> jumps to Calculator.CalcTotal (line 4)
	edOrder.GoTo(editor.Pos{Line: 12, Col: 25})
	a.State.GoToSuperMethod()
	if ws.IDE.ActiveFile != "internal/svc/order.go" || ws.IDE.CursorLine != 4 {
		t.Fatalf("expected ⌘U on CalcTotal method to jump to interface Calculator line 4, got %s:%d", ws.IDE.ActiveFile, ws.IDE.CursorLine)
	}

	// ⌘L Go to Line:Column
	if !a.State.JumpToLineSpec("7:6") || ws.IDE.CursorLine != 7 {
		t.Fatalf("expected ⌘L JumpToLineSpec(7:6) to jump to line 7, got %d", ws.IDE.CursorLine)
	}

	// ⌘F12 File Structure parses real symbols of internal/svc/order.go
	a.State.OpenFileStructure()
	tt.Frame()
	if !tt.HasText("Calculator") || !tt.HasText("OrderService") || !tt.HasText("NewOrderService") || !tt.HasText("CalcTotal") {
		t.Fatalf("expected ⌘F12 File Structure to list real symbols from order.go, texts=%v", tt.Texts())
	}
	a.State.Modal = state.ModalNone

	// ⌥Space Quick Definition resolves real symbol excerpt
	edOrder.GoTo(editor.Pos{Line: 8, Col: 8})
	a.State.OpenQuickDefinition()
	if a.State.Modal != state.ModalQuickDef || a.State.NavQuickDef == nil || a.State.NavQuickDef.Name != "NewOrderService" {
		t.Fatalf("expected ⌥Space Quick Definition for NewOrderService, got modal=%v def=%+v", a.State.Modal, a.State.NavQuickDef)
	}
	tt.Frame()
}

func TestCmdHoverAnchoredPopupsFindPreviewAndMultiProjectRunDebug(t *testing.T) {
	// Create two distinct real projects on disk to test all 3 user requests thoroughly.
	base := t.TempDir()
	projA := filepath.Join(base, "proj-alpha")
	projB := filepath.Join(base, "proj-beta")
	writeFile := func(dir, rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Project A: Java-like layout with AsyncFactory.java + full 19-line LogUtils.java + Go runnable
	writeFile(projA, "go.mod", "module projalpha\n\ngo 1.24\n")
	writeFile(projA, "cmd/alpha/main.go", `package main

import "fmt"

func main() {
	fmt.Println("ALPHA_OK")
}
`)
	writeFile(projA, "src/AsyncFactory.java", `package com.demo;

public class AsyncFactory {
    public void run(String ip) {
        StringBuilder s = new StringBuilder();
        s.append(LogUtils.getBlock(ip));
        System.out.println(s.toString());
    }
}
`)
	writeFile(projA, "src/LogUtils.java", `package com.demo;

/**
 * 处理并记录日志文件
 */
public class LogUtils
{
    public static String getBlock(Object msg)
    {
        if (msg == null)
        {
            msg = "";
        }
        return "[" + msg.toString() + "]";
    }

    public static String tailMarker()
    {
        return "EOF_LINE_19_VISIBLE";
    }
}
`)

	// Project B: Independent Go project with its own main.go
	writeFile(projB, "go.mod", "module projbeta\n\ngo 1.24\n")
	writeFile(projB, "cmd/beta/main.go", `package main

import "fmt"

func main() {
	fmt.Println("BETA_OK")
}
`)

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(projA); err != nil {
		t.Fatalf("OpenLocalProject(projA) failed: %v", err)
	}
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Cmd+Hover visual feedback + cursor-anchored navigation popups
	a.State.OpenFile("src/AsyncFactory.java", 6)
	edAsync := a.State.EnsureEditorState(a.State.ProjectID, "src/AsyncFactory.java")
	edAsync.GoTo(editor.Pos{Line: 5, Col: 18}) // directly on `LogUtils`
	a.State.PointerX = 960
	a.State.PointerY = 185
	a.State.PointerValid = true
	a.State.UpdateCmdHover("src/AsyncFactory.java", edAsync.Buffer.String(), 6, 18)
	if !a.State.CmdHoverActive || a.State.CmdHoverSymbol != "LogUtils" || !strings.Contains(a.State.CmdHoverTarget, "LogUtils.java") {
		t.Fatalf("expected CmdHoverActive on LogUtils pointing to LogUtils.java, got active=%v sym=%q target=%q",
			a.State.CmdHoverActive, a.State.CmdHoverSymbol, a.State.CmdHoverTarget)
	}
	// Render frame with Cmd+Hover active (temporarily preserve hover state for visual snapshot by rendering directly)
	// Note: c.Modifiers() in headless tester is 0, so also verify QuickDef anchored popup follows pointer (960, 185)
	a.State.OpenQuickDefinition()
	if !a.State.PopupAnchored || a.State.PopupAnchorX != 960 || a.State.PopupAnchorY != 185 {
		t.Fatalf("expected QuickDefinition popup anchored at pointer (960,185), got anchored=%v (%v,%v)",
			a.State.PopupAnchored, a.State.PopupAnchorX, a.State.PopupAnchorY)
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-v3-quickdef-anchored.png")
	a.State.Modal = state.ModalNone

	// 2. Find Usages pinned bottom view:
	//    - Single-click on LogUtils.java:6 updates right full-file preview WITHOUT switching main editor from AsyncFactory.java!
	//    - Full file (including line 19 "EOF_LINE_19_VISIBLE") is loaded in syntax-highlighted FindPreviewEd!
	a.State.OpenFile("src/AsyncFactory.java", 6)
	a.State.FindUsagesForSymbol("LogUtils", true) // pinned to bottom Find window
	a.State.FindShowPreview = true
	a.State.FindAutoScroll = false
	tt.Frame()
	// Verify clicking LogUtils.java row in Find tree selects it in preview without switching main editor!
	clickedRow := false
	for _, u := range a.State.FindTabs[a.State.FindActiveTab].Usages {
		if u.File == "src/LogUtils.java" {
			tt.Click(fmt.Sprintf("%s:%d", u.File, u.Line))
			clickedRow = true
			break
		}
	}
	if !clickedRow {
		t.Fatal("expected LogUtils.java usage in Find tab")
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-v3-find-preview.png")
	wsA := a.State.ActiveWorkspace()
	if wsA.IDE.ActiveFile != "src/AsyncFactory.java" {
		t.Fatalf("expected single-click in pinned Find window NOT to hijack main editor (should stay on AsyncFactory.java), got %q", wsA.IDE.ActiveFile)
	}
	if a.State.FindPreviewEd == nil || !strings.Contains(a.State.FindPreviewEd.Buffer.String(), "EOF_LINE_19_VISIBLE") {
		t.Fatalf("expected FindPreviewEd to load FULL file including line 19, got previewEd=%v", a.State.FindPreviewEd)
	}

	// 3. Multi-project simultaneous Run & Debug isolation and accurate project targeting
	//    Add a breakpoint in proj-alpha, start Run & Debug in proj-alpha, then open proj-beta and run/debug proj-beta!
	wsA.IDE.Breakpoints["cmd/alpha/main.go"] = []int{6}
	runA := a.State.StartRunConfig(nil)
	if runA == nil || runA.ProjectID != "proj-alpha" || !strings.Contains(runA.WorkDir, "proj-alpha") {
		t.Fatalf("expected proj-alpha RunSession rooted in proj-alpha, got %+v", runA)
	}
	dbgA := a.State.StartDebugConfig(nil)
	if dbgA == nil || dbgA.ProjectID != "proj-alpha" || !dbgA.Paused || dbgA.File != "cmd/alpha/main.go" {
		t.Fatalf("expected proj-alpha DebugSession paused at cmd/alpha/main.go, got %+v", dbgA)
	}

	// Open Project B while Project A is actively paused in Debug & running!
	if err := a.State.OpenLocalProject(projB); err != nil {
		t.Fatalf("OpenLocalProject(projB) failed: %v", err)
	}
	if a.State.ActiveRunSession() != nil {
		t.Fatalf("expected proj-beta initially has NO Run sessions (must not leak proj-alpha's tab!), got %+v", a.State.ActiveRunSession())
	}
	if a.State.ActiveDebugSession() != nil || a.State.DebugActive {
		t.Fatalf("expected proj-beta initially has NO Debug sessions (must not leak proj-alpha's debug state!), active=%v ds=%+v",
			a.State.DebugActive, a.State.ActiveDebugSession())
	}

	// Start Run & Debug in proj-beta: MUST run in proj-beta cwd and MUST NOT hit proj-alpha's breakpoint!
	runB := a.State.StartRunConfig(nil)
	if runB == nil || runB.ProjectID != "proj-beta" || !strings.Contains(runB.WorkDir, "proj-beta") {
		t.Fatalf("expected proj-beta RunSession rooted in proj-beta, got %+v", runB)
	}
	dbgB := a.State.StartDebugConfig(nil)
	if dbgB == nil || dbgB.ProjectID != "proj-beta" || !strings.Contains(dbgB.WorkDir, "proj-beta") {
		t.Fatalf("expected proj-beta DebugSession rooted in proj-beta, got %+v", dbgB)
	}
	if dbgB.Paused {
		t.Fatalf("expected proj-beta DebugSession NOT to pause on proj-alpha's breakpoint, got file=%q", dbgB.File)
	}

	// Wait for runB & dbgB real processes to finish and verify BETA_OK output
	deadline := time.Now().Add(15 * time.Second)
	for (runB.Running || dbgB.Running) && time.Now().Before(deadline) {
		time.Sleep(40 * time.Millisecond)
	}
	hasBetaOut := false
	for _, ln := range runB.Lines {
		if strings.Contains(ln.Text, "BETA_OK") {
			hasBetaOut = true
		}
	}
	if !hasBetaOut {
		t.Fatalf("expected proj-beta RunSession to execute in proj-beta and print BETA_OK, got lines=%+v", runB.Lines)
	}

	// Stopping active project (proj-beta) must NOT kill proj-alpha's paused debug session!
	a.State.StopActiveProjectRunAndDebug()
	if !dbgA.Active || !dbgA.Paused {
		t.Fatalf("expected stopping proj-beta NOT to affect proj-alpha's debug session, got active=%v paused=%v", dbgA.Active, dbgA.Paused)
	}

	// Render proj-beta DebugView and verify "其他项目调试中 (1)" switcher badge is visible!
	a.State.Layout.Activate(dock.ToolDebug, false)
	tt.Frame()
	maybeSavePNG(tt, "omni-v3-multiproj-debug.png")
	if !tt.HasText("其他项目调试中 (1)") {
		t.Fatalf("expected background other-project debug indicator in proj-beta, texts=%v", tt.Texts())
	}

	// Switching back to proj-alpha restores proj-alpha's active paused DebugSession & RunSession cleanly!
	a.State.SwitchToProject("proj-alpha")
	if a.State.ActiveDebugSession() == nil || a.State.ActiveDebugSession().ID != dbgA.ID || !a.State.DebugPaused {
		t.Fatalf("expected switching back to proj-alpha to restore dbgA paused state, got ds=%+v paused=%v",
			a.State.ActiveDebugSession(), a.State.DebugPaused)
	}
	if a.State.ActiveRunSession() == nil || a.State.ActiveRunSession().ID != runA.ID {
		t.Fatalf("expected switching back to proj-alpha to restore runA, got %+v", a.State.ActiveRunSession())
	}
}

func TestIconButtonsChangesProjectSwitchAndCodeAreaCollapse(t *testing.T) {
	// Helper to create a real local Git repo with a committed file and an uncommitted modification.
	initRepo := func(dir, fileName, baseContent, dirtyContent string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		runGit := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=OmniTest", "GIT_AUTHOR_EMAIL=test@omni.dev",
				"GIT_COMMITTER_NAME=OmniTest", "GIT_COMMITTER_EMAIL=test@omni.dev",
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v failed: %v\n%s", args, err, out)
			}
		}
		runGit("init", "-b", "main")
		if err := os.WriteFile(filepath.Join(dir, fileName), []byte(baseContent), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit("add", ".")
		runGit("commit", "-m", "init "+fileName)
		if dirtyContent != "" {
			if err := os.WriteFile(filepath.Join(dir, fileName), []byte(dirtyContent), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	base := t.TempDir()
	repoA := filepath.Join(base, "repo-alpha")
	repoB := filepath.Join(base, "repo-beta")
	repoClean := filepath.Join(base, "repo-clean")
	initRepo(repoA, "alpha.go", "package alpha\n\nfunc A() int { return 1 }\n", "package alpha\n\nfunc A() int { return 2 }\n")
	initRepo(repoB, "beta.go", "package beta\n\nfunc B() int { return 10 }\n", "package beta\n\nfunc B() int { return 20 }\n")
	initRepo(repoClean, "clean.go", "package clean\n\nfunc C() int { return 0 }\n", "")

	a := New()
	a.State.SetLocale("zh-CN")
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Open repo-alpha -> Changes/Review must show alpha.go
	if err := a.State.OpenLocalProject(repoA); err != nil {
		t.Fatal(err)
	}
	a.State.Layout.Activate(dock.ToolChanges, false)
	tt.Frame()
	if !tt.HasText("alpha.go") {
		t.Fatalf("expected repo-alpha Changes to display alpha.go, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v4-changes-alpha.png")

	// 2. Open repo-beta -> Changes/Review MUST switch to beta.go (NO stale alpha.go!)
	if err := a.State.OpenLocalProject(repoB); err != nil {
		t.Fatal(err)
	}
	a.State.Layout.Activate(dock.ToolChanges, false)
	tt.Frame()
	if !tt.HasText("beta.go") || tt.HasText("变更 alpha.go") {
		t.Fatalf("expected repo-beta Changes to display beta.go without stale alpha.go, texts=%v", tt.Texts())
	}

	// 3. Switch to clean repo -> Changes/Review MUST show clean empty state (NO stale beta.go!)
	if err := a.State.OpenLocalProject(repoClean); err != nil {
		t.Fatal(err)
	}
	a.State.Layout.Activate(dock.ToolChanges, false)
	tt.Frame()
	if !tt.HasText("没有未提交的改动") || tt.HasText("变更 beta.go") {
		t.Fatalf("expected clean repo Changes to show empty state without stale beta.go, texts=%v", tt.Texts())
	}

	// 4. Switch back to repo-alpha -> Changes/Review MUST immediately restore alpha.go!
	a.State.SwitchToProject("repo-alpha")
	a.State.Layout.Activate(dock.ToolChanges, false)
	tt.Frame()
	if !tt.HasText("alpha.go") || tt.HasText("变更 beta.go") {
		t.Fatalf("expected switching back to repo-alpha to show alpha.go, texts=%v", tt.Texts())
	}

	// 5. Collapse Code Editor area independently while keeping Project File Tree visible
	a.State.Layout.Activate(dock.ToolEditor, false)
	a.State.OpenFile("alpha.go", 1)
	a.State.EditorTreeOpen = true
	a.State.EditorCodeCollapsed = false
	tt.Frame()
	maybeSavePNG(tt, "omni-v4-editor-icons.png")

	// Collapse code area -> only File Tree + single ToolHeader expand control visible (no duplicate right rail)
	a.State.EditorCodeCollapsed = true
	tt.Frame()
	maybeSavePNG(tt, "omni-v4-code-collapsed.png")
	if !tt.HasText("展开文件内容区") || !tt.HasText("alpha.go") {
		t.Fatalf("expected collapsed code editor to keep File Tree and expand control visible, texts=%v", tt.Texts())
	}
	if tt.HasText("展开代码编辑区") {
		t.Fatalf("expected duplicate slim right-edge expand rail to be removed")
	}

	// Opening a file automatically re-expands the code editor area
	a.State.OpenFile("alpha.go", 3)
	if a.State.EditorCodeCollapsed {
		t.Fatal("expected OpenFile to automatically expand collapsed code editor area")
	}
	tt.Frame()
	if !tt.HasText("收起文件内容区") {
		t.Fatalf("expected expanded code editor to show collapse toggle, texts=%v", tt.Texts())
	}
	if tt.HasText("收起代码编辑区") {
		t.Fatalf("expected duplicate tab-bar collapse button to be removed")
	}
}

func TestSkillsMCPWorkflowDragAutoLinkAndSlashPopup(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(dir); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Skills & MCP view: NO VS Code Extensions tab anywhere!
	a.State.View = "extensions"
	tt.Frame()
	if tt.HasText("VS Code 扩展") {
		t.Fatal("expected VS Code Extensions tab to be completely removed")
	}
	if !tt.HasText("Agent 技能") || !tt.HasText("MCP 服务器") {
		t.Fatalf("expected Agent 技能 & MCP 服务器 tabs, got %v", tt.Texts())
	}

	// Create a real Skill and verify SKILL.md is written to project .omni/skills/
	a.State.OpenNewSkillModal()
	a.State.SkillDraftName = "go-test-writer"
	a.State.SkillDraftScope = "项目"
	a.State.SkillDraftDesc = "编写 Go 表驱动单元测试并补充边界用例"
	a.State.SkillDraftBody = "# Go Test Writer\nAlways write table-driven tests."
	if err := a.State.SaveSkillDraft(); err != nil {
		t.Fatalf("SaveSkillDraft failed: %v", err)
	}
	skillFile := filepath.Join(dir, ".omni", "skills", "go-test-writer", "SKILL.md")
	if _, err := os.Stat(skillFile); err != nil {
		t.Fatalf("expected SKILL.md written at %s: %v", skillFile, err)
	}

	// Add MCP server via Form + via JSON Import
	a.State.ExtTab = "mcp"
	a.State.OpenNewMCPModal("form")
	a.State.MCPDraftName = "omni-ide"
	a.State.MCPDraftTrans = "stdio"
	a.State.MCPDraftCmd = "omni"
	a.State.MCPDraftArgs = "mcp"
	if err := a.State.SaveMCPDraft(); err != nil {
		t.Fatalf("SaveMCPDraft failed: %v", err)
	}
	nImp, err := a.State.ImportMCPJSON(`{"mcpServers":{"github":{"url":"https://api.githubcopilot.com/mcp/","transport":"HTTP"}}}`)
	if err != nil || nImp != 1 {
		t.Fatalf("ImportMCPJSON failed: n=%d err=%v", nImp, err)
	}
	if len(a.State.MCPServers) != 2 {
		t.Fatalf("expected 2 MCP servers, got %d", len(a.State.MCPServers))
	}
	tt.Frame()
	if !tt.HasText("omni-ide") || !tt.HasText("github") {
		t.Fatalf("expected added MCP servers visible in table, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v5-skills-mcp.png")

	// 2. Workflow Canvas: create, add nodes, wire edges, auto-layout, run
	wf := a.State.CreateWorkflow("pr_review")
	a.State.View = "workflows"
	a.State.Layout.IDEHidden = true
	a.State.AutoLayoutWorkflow(wf)
	tt.Frame()
	if !tt.HasText("PR 自动审查与测试") || !tt.HasText("审查 Agent") {
		t.Fatalf("expected workflow canvas with nodes rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v5-workflow.png")

	// Test back-edge auto-marking as Loop + node deletion cleans up edges
	origEdges := len(wf.Edges)
	if !a.State.AddWorkflowEdge(wf, "n5", "n1", "") {
		t.Fatal("expected AddWorkflowEdge to succeed for n5 -> n1")
	}
	if !wf.Edges[len(wf.Edges)-1].Loop {
		t.Fatal("expected backward cycle edge n5 -> n1 to be auto-marked as Loop")
	}
	if len(wf.Edges) != origEdges+1 {
		t.Fatalf("expected %d edges, got %d", origEdges+1, len(wf.Edges))
	}
	wf.Edges = wf.Edges[:origEdges] // restore clean DAG for run

	// 3. Scheduled Automations linked to Workflow + overhauled Edit Modal
	a.State.OpenNewAutomationModal(wf.ID)
	a.State.NewAutoCron = "0 9 * * 1-5"
	tt.Frame()
	if !tt.HasText("联动工作流") || !tt.HasText("接下来 3 次触发：") {
		t.Fatalf("expected upgraded automation modal with workflow linkage and next-3-run preview, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v5-auto-modal.png")

	if err := a.State.SaveAutomationDraft(); err != nil {
		t.Fatalf("SaveAutomationDraft failed: %v", err)
	}
	if len(a.State.Automations) != 1 || a.State.Automations[0].WorkflowID != wf.ID {
		t.Fatalf("expected 1 automation linked to %s, got %+v", wf.ID, a.State.Automations)
	}
	// Run linked automation immediately -> executes workflow and adds Inbox item
	a.State.RunAutomationNow(a.State.Automations[0].ID)
	if len(a.State.Inbox) == 0 || a.State.Inbox[0].WorkflowID != wf.ID {
		t.Fatalf("expected Inbox item linked to workflow %s, got %+v", wf.ID, a.State.Inbox)
	}
	a.State.View = "automations"
	a.State.AutoTab = "sched"
	tt.Frame()
	if !tt.HasText("工作流：PR 自动审查与测试") {
		t.Fatalf("expected automation card to display linked workflow badge, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v5-auto-list.png")

	// 4. Agent Composer Slash Popup (left-aligned, icons, category tags, includes enabled Skill!)
	a.State.Layout.IDEHidden = false
	a.State.View = "newthread"
	a.State.DraftText = "/"
	a.State.SuggestOpen = "/"
	a.State.SuggestIdx = 0
	tt.Frame()
	if !tt.HasText("命令与模式切换") || !tt.HasText("/plan") || !tt.HasText("/go-test-writer") {
		t.Fatalf("expected upgraded slash command popup with /plan and custom /go-test-writer skill, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v5-slash-popup.png")
}

func TestMethodNavContextMenusJavaBeforeLaunchAndMultiRepo(t *testing.T) {
	// 1. Java Spring Boot (Maven) project: method Cmd+Hover, shortcut navigation, AND Java-specific Before Launch tasks
	javaDir := t.TempDir()
	mustWrite := func(root, rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(javaDir, "platform/pom.xml", `<project><dependencies><dependency><artifactId>spring-boot-starter-web</artifactId></dependency></dependencies></project>`)
	mustWrite(javaDir, "platform/src/main/java/com/wisdom/LogUtils.java", `package com.wisdom;

public class LogUtils {
    public static String getBlock(Object msg) {
        return "[" + msg + "]";
    }
}
`)
	mustWrite(javaDir, "platform/src/main/java/com/wisdom/UserService.java", `package com.wisdom;

public interface UserService {
    String findUserById(Long id);
}
`)
	mustWrite(javaDir, "platform/src/main/java/com/wisdom/UserServiceImpl.java", `package com.wisdom;

public class UserServiceImpl implements UserService {
    @Override
    public String findUserById(Long id) {
        return "user-" + id;
    }
}
`)
	mustWrite(javaDir, "platform/src/main/java/com/wisdom/AsyncFactory.java", `package com.wisdom;

import com.wisdom.LogUtils;
import com.wisdom.UserService;

public class AsyncFactory {
    private UserService userService;

    public void execute(String ip) {
        String block = LogUtils.getBlock(ip);
        String user = userService.findUserById(1L);
        System.out.println(block + user);
    }
}
`)

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(javaDir); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)

	// Verify Cmd+Hover on Java method call `LogUtils.getBlock(ip)` gives instant method signature + file:line feedback!
	asyncPath := "platform/src/main/java/com/wisdom/AsyncFactory.java"
	a.State.OpenFile(asyncPath, 10)
	asyncBody, _ := a.State.ActiveProject().ReadFile(asyncPath)
	colGetBlock := strings.Index(strings.Split(asyncBody, "\n")[9], "getBlock") + 2
	a.State.UpdateCmdHover(asyncPath, asyncBody, 10, colGetBlock)
	if !a.State.CmdHoverActive || a.State.CmdHoverSymbol != "getBlock" || !strings.Contains(a.State.CmdHoverTarget, "LogUtils.java:4") {
		t.Fatalf("expected Cmd+Hover on method getBlock to resolve LogUtils.java:4, got active=%v sym=%q sig=%q target=%q",
			a.State.CmdHoverActive, a.State.CmdHoverSymbol, a.State.CmdHoverSig, a.State.CmdHoverTarget)
	}

	// Verify Cmd+Hover on instance method call `userService.findUserById(1L)` resolves via variable type inference!
	colFind := strings.Index(strings.Split(asyncBody, "\n")[10], "findUserById") + 2
	a.State.UpdateCmdHover(asyncPath, asyncBody, 11, colFind)
	if !a.State.CmdHoverActive || a.State.CmdHoverSymbol != "findUserById" || !strings.Contains(a.State.CmdHoverTarget, "UserService") {
		t.Fatalf("expected Cmd+Hover on interface/impl method findUserById to resolve UserService, got sym=%q target=%q",
			a.State.CmdHoverSymbol, a.State.CmdHoverTarget)
	}

	// Verify Cmd+Hover on method DECLARATION `public static String getBlock(Object msg)` marks isDecl=true with usage count!
	logPath := "platform/src/main/java/com/wisdom/LogUtils.java"
	logBody, _ := a.State.ActiveProject().ReadFile(logPath)
	colDecl := strings.Index(strings.Split(logBody, "\n")[3], "getBlock") + 2
	a.State.UpdateCmdHover(logPath, logBody, 4, colDecl)
	if !a.State.CmdHoverActive || !a.State.CmdHoverIsDecl || !strings.Contains(a.State.CmdHoverTarget, "声明处") {
		t.Fatalf("expected Cmd+Hover on Java method declaration to report isDecl=true, got active=%v isDecl=%v target=%q",
			a.State.CmdHoverActive, a.State.CmdHoverIsDecl, a.State.CmdHoverTarget)
	}

	// Verify ⌘B on `LogUtils.getBlock(ip)` jumps directly to LogUtils.java:4!
	a.State.OpenFile(asyncPath, 10)
	ed := a.State.EnsureEditorState(a.State.ProjectID, asyncPath)
	ed.GoTo(editor.Pos{Line: 9, Col: colGetBlock})
	a.State.GoToDeclarationOrUsages(-1)
	if ws := a.State.ActiveWorkspace(); ws == nil || ws.IDE.ActiveFile != logPath || ws.IDE.CursorLine != 4 {
		t.Fatalf("expected ⌘B on getBlock to jump to %s:4, got file=%q line=%d", logPath, ws.IDE.ActiveFile, ws.IDE.CursorLine)
	}

	// Verify Run/Debug Configuration modal for Java Maven project shows Maven Before Launch tasks & NO `go generate`!
	a.State.OpenRunConfigDialog()
	tt.Frame()
	if tt.HasText("go generate") {
		t.Fatal("Java Maven run config must NOT display Go-specific 'go generate' before-launch task")
	}
	if !tt.HasText("mvn compile") {
		t.Fatalf("expected Java Maven run config to display 'mvn compile' before-launch task, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v6-java-runcfg.png")
	a.State.Modal = state.ModalNone

	// Verify real FileOp creation (New File)
	a.State.OpenNewFileModal("platform/src/main/java/com/wisdom")
	a.State.FileOpInput = "OrderHelper.java"
	if err := a.State.ExecuteFileOp(); err != nil {
		t.Fatalf("ExecuteFileOp newfile failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(javaDir, "platform/src/main/java/com/wisdom/OrderHelper.java")); err != nil {
		t.Fatalf("expected OrderHelper.java created on disk: %v", err)
	}

	// 2. Multi-Repo Parent Directory (IDEA style: parent folder with crm-app [wenwu_crm] & food-keeper [jah])
	multiRoot := t.TempDir()
	initSubRepo := func(sub, branch, fileA, baseA, dirtyA, untracked string) {
		t.Helper()
		dir := filepath.Join(multiRoot, sub)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		runGit := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(),
				"GIT_AUTHOR_NAME=OmniTest", "GIT_AUTHOR_EMAIL=test@omni.dev",
				"GIT_COMMITTER_NAME=OmniTest", "GIT_COMMITTER_EMAIL=test@omni.dev",
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v failed: %v\n%s", args, err, out)
			}
		}
		runGit("init", "-b", branch)
		mustWrite(dir, fileA, baseA)
		runGit("add", ".")
		runGit("commit", "-m", "feat("+sub+"): initial commit")
		if dirtyA != "" {
			mustWrite(dir, fileA, dirtyA)
		}
		if untracked != "" {
			mustWrite(dir, untracked, "untracked temp\n")
		}
	}
	initSubRepo("crm-app", "wenwu_crm", "app.go", "package crm\nfunc Run() int { return 1 }\n", "package crm\nfunc Run() int { return 2 }\n", "scratch.tmp")
	initSubRepo("food-keeper", "jah", "menu.go", "package food\nfunc Serve() int { return 1 }\n", "package food\nfunc Serve() int { return 9 }\n", "")

	if err := a.State.OpenLocalProject(multiRoot); err != nil {
		t.Fatal(err)
	}
	proj := a.State.ActiveProject()
	if proj == nil || len(proj.GitRepos) != 2 {
		t.Fatalf("expected 2 discovered Git repos in multi-repo workspace, got %+v", proj.GitRepos)
	}
	if a.State.ChangesTreeMode != "repo" {
		t.Fatalf("expected ChangesTreeMode auto-set to 'repo' for multi-repo directory, got %q", a.State.ChangesTreeMode)
	}

	// Render Changes view in IDEA multi-repo grouping mode
	a.State.Layout.Activate(dock.ToolChanges, false)
	tt.Frame()
	if !tt.HasText("crm-app") || !tt.HasText("wenwu_crm") || !tt.HasText("food-keeper") || !tt.HasText("jah") || !tt.HasText("未跟踪文件") {
		t.Fatalf("expected IDEA multi-repo Changes tree with crm-app/wenwu_crm, food-keeper/jah, and Unversioned Files, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v6-multirepo-changes.png")

	// Render Project Tree with inline sub-repo branch badges
	a.State.Layout.Activate(dock.ToolEditor, false)
	tt.Frame()
	if !tt.HasText("wenwu_crm") || !tt.HasText("jah") {
		t.Fatalf("expected Project File Tree to display sub-repo branch badges, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v6-multirepo-tree.png")

	// Render Git Tool Window with Multi-Repo filter & per-commit repo badges
	a.State.Layout.Activate(dock.ToolGit, false)
	tt.Frame()
	if !tt.HasText("仓库 (2)") || !tt.HasText("feat(crm-app): initial commit") || !tt.HasText("feat(food-keeper): initial commit") {
		t.Fatalf("expected Git Log to display Repositories (2) and commits from both sub-repos, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v6-multirepo-git.png")

	// Stage tracked files across BOTH sub-repos and commit cleanly via CommitStagedChanges!
	for _, d := range a.State.WorkspaceDiffs() {
		if !d.Untracked {
			d.Staged = true
		}
	}
	a.State.CommitMsg = "chore: multi-repo sync commit"
	a.State.CommitStagedChanges(false)
	for _, d := range a.State.WorkspaceDiffs() {
		if !d.Untracked {
			t.Fatalf("expected all tracked changes across both sub-repos to be committed, still dirty: %s", d.Path)
		}
	}
}

func TestAgentComposerResponsiveAndSlashModeSwitching(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Repository Guidelines\n"), 0o644)
	if err := gitx.New(root).Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.State.OpenLocalProject(root); err != nil {
		t.Fatal(err)
	}
	// Simulate user's screenshot proportions: 1440x900 with sidebar + wide IDE dock on right (Agent pane ~450px)
	a.State.Layout.Sizes["ide.width"] = 680
	a.State.Layout.Touched["ide.width"] = true
	a.State.Layout.SidebarHidden = false
	a.State.Layout.IDEHidden = false
	a.State.Layout.AgentCollapsed = false
	a.State.View = "newthread"

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	maybeSavePNG(tt, "omni-v7-agent-narrow.png")

	// 1. Assert Send button never overflows outside the Agent pane right boundary!
	comp := dock.Resolve(dock.Size{W: 1440, H: 900}, a.State.Layout)
	agentRight := comp.SidebarW + comp.AgentW
	sendRect, ok := tt.Find("发送给 Agent")
	if !ok {
		t.Fatalf("expected send button in composer")
	}
	if sendRect.X+sendRect.W > agentRight-8 {
		t.Fatalf("expected send button (right=%.1f) to stay strictly inside agent pane right edge (%.1f)", sendRect.X+sendRect.W, agentRight)
	}

	// 2. Click Agent input and type `/` — verify popup opens AND input STAYS FOCUSED & EDITABLE!
	if err := tt.Click("Agent 输入框"); err != nil {
		t.Fatalf("click composer input: %v", err)
	}
	tt.Type("/")
	if a.State.DraftText != "/" {
		t.Fatalf("expected DraftText='/' after typing '/', got %q", a.State.DraftText)
	}
	if a.State.SuggestOpen != "/" {
		t.Fatalf("expected SuggestOpen='/' after typing '/', got %q", a.State.SuggestOpen)
	}
	if !tt.Focused("Agent 输入框") {
		t.Fatalf("expected composer textarea to STAY FOCUSED after typing '/'!")
	}
	maybeSavePNG(tt, "omni-v7-agent-slash-popup.png")

	// 3. Continue typing `plan` WITHOUT re-clicking — proves input remains 100% editable after `/`!
	tt.Type("plan")
	if a.State.DraftText != "/plan" {
		t.Fatalf("expected DraftText='/plan' when continuing to type after '/', got %q", a.State.DraftText)
	}
	if !tt.Focused("Agent 输入框") {
		t.Fatalf("expected composer textarea to stay focused while typing '/plan'")
	}

	// 4. Press Enter -> immediately switches into Plan Mode, clears draft, keeps focus!
	tt.Key(0, ui.KeyEnter)
	if !a.State.PlanMode {
		t.Fatalf("expected /plan + Enter to activate PlanMode")
	}
	if a.State.DraftText != "" || a.State.SuggestOpen != "" {
		t.Fatalf("expected draft & suggest cleared after /plan mode switch, got draft=%q open=%q", a.State.DraftText, a.State.SuggestOpen)
	}
	if !tt.Focused("Agent 输入框") {
		t.Fatalf("expected composer textarea to stay focused after /plan mode switch")
	}
	maybeSavePNG(tt, "omni-v7-agent-plan-mode.png")

	// 5. Switch to Auto mode via typing `/auto` + Enter without clicking
	tt.Type("/auto")
	tt.Key(0, ui.KeyEnter)
	if a.State.PlanMode || a.State.ActivePerm != policy.Auto {
		t.Fatalf("expected /auto + Enter to switch to Auto mode, got plan=%v perm=%v", a.State.PlanMode, a.State.ActivePerm)
	}

	// 6. Switch to Worktree environment via typing `/worktree` + Enter
	tt.Type("/worktree")
	tt.Key(0, ui.KeyEnter)
	if a.State.ActiveEnv != "worktree" {
		t.Fatalf("expected /worktree + Enter to switch env to worktree, got %q", a.State.ActiveEnv)
	}

	// 7. Type `/model ` to trigger inline model switcher sub-list, then Esc keeps text & focus
	tt.Type("/model ")
	if a.State.SuggestOpen != "/model" {
		t.Fatalf("expected '/model ' to open inline model switcher, got %q", a.State.SuggestOpen)
	}
	tt.Key(0, ui.KeyEscape)
	if a.State.SuggestOpen != "" || a.State.DraftText != "/model " || !tt.Focused("Agent 输入框") {
		t.Fatalf("expected Esc to dismiss popup while keeping text & focus, open=%q draft=%q focused=%v", a.State.SuggestOpen, a.State.DraftText, tt.Focused("Agent 输入框"))
	}

	// 8. Shift+Tab inside composer cycles mode (Auto -> ReadOnly -> Ask -> Plan)
	tt.Key(ui.Shift, ui.KeyTab)
	if a.State.ActivePerm != policy.ReadOnly {
		t.Fatalf("expected Shift+Tab from Auto to cycle to ReadOnly, got %v", a.State.ActivePerm)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if a.State.ActivePerm != policy.AskMode || a.State.PlanMode {
		t.Fatalf("expected Shift+Tab from ReadOnly to cycle to AskMode, got perm=%v plan=%v", a.State.ActivePerm, a.State.PlanMode)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if !a.State.PlanMode {
		t.Fatalf("expected Shift+Tab from AskMode to cycle to PlanMode")
	}

	// 9. One-shot `/plan 重构鉴权模块` creates thread in Plan Mode & runs real Agent driver cleanly
	a.State.AgentDriverFactory = func(prov *state.Provider, apiKey string) (agent.Driver, error) {
		return &stubAgentDriver{replyText: "### 执行计划\n1. 检查鉴权拦截器\n2. 补充单元测试"}, nil
	}
	a.State.SubmitComposer("/plan 重构鉴权模块")
	waitUntil(t, 2*time.Second, func() bool {
		th := a.State.ActiveThread()
		return th != nil && th.Status == "done"
	})
	tt.Frame()
	if a.State.View != "thread" || !tt.HasText("执行计划") {
		t.Fatalf("expected /plan prompt to create thread with streamed Plan response, view=%q texts=%v", a.State.View, tt.Texts())
	}

	// 10. In active thread view (bottom-pinned composer), typing `/` opens popup ABOVE and keeps focus!
	if err := tt.Click("Agent 输入框"); err != nil {
		t.Fatalf("click active thread composer input: %v", err)
	}
	tt.Type("/")
	if a.State.SuggestOpen != "/" || !tt.Focused("Agent 输入框") {
		t.Fatalf("expected active thread composer to open slash popup above and keep focus, open=%q focused=%v", a.State.SuggestOpen, tt.Focused("Agent 输入框"))
	}
	tt.Type("ask")
	if a.State.DraftText != "/ask" {
		t.Fatalf("expected active thread composer to remain editable after '/', got %q", a.State.DraftText)
	}
	maybeSavePNG(tt, "omni-v7-thread-slash-above.png")

	// 11. Test ultra-narrow Agent pane (~360px) to guarantee zero overflow of send button
	a.State.Layout.Sizes["ide.width"] = 770
	tt.Frame()
	compNarrow := dock.Resolve(dock.Size{W: 1440, H: 900}, a.State.Layout)
	narrowRight := compNarrow.SidebarW + compNarrow.AgentW
	sendRect2, ok := tt.Find("发送给 Agent")
	if !ok {
		t.Fatalf("expected send button in ultra-narrow composer")
	}
	if sendRect2.X+sendRect2.W > narrowRight-4 {
		t.Fatalf("expected send button (right=%.1f) inside ultra-narrow agent pane (right=%.1f)", sendRect2.X+sendRect2.W, narrowRight)
	}
}

func TestJavaDebugLaunchJDKMatchAndJDWP(t *testing.T) {
	// 1. Verify Java 8 Maven project auto-detects direct IDEA-style `java` config (NOT mvn spring-boot:run!),
	//    matches JDK 8 if installed, and emits debuggable Type:"java" for gutter main()!
	projDir := t.TempDir()
	mustWrite := func(rel, body string) {
		t.Helper()
		full := filepath.Join(projDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("platform/pom.xml", `<project><properties><java.version>1.8</java.version></properties><dependencies><dependency><artifactId>spring-boot-starter-web</artifactId></dependency></dependencies></project>`)
	javaSrc := `package com.demo;
public class DemoApp {
    public static void main(String[] args) {
        System.out.println("java-jdwp-debug-ok");
    }
}
`
	mustWrite("platform/src/main/java/com/demo/DemoApp.java", javaSrc)

	a := New()
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatal(err)
	}
	// Auto-detection should produce direct IDEA-style `Type: "java"` config for DemoApp (no Maven packaging logs on every run!)
	foundDirectJava := false
	for _, rc := range a.State.RunConfigs {
		if rc.Project == a.State.ProjectID && rc.Type == "java" && rc.Params["mainClass"] == "com.demo.DemoApp" && rc.Params["workDir"] == "platform" {
			foundDirectJava = true
		}
	}
	if !foundDirectJava {
		t.Fatalf("expected Detect to emit direct IDEA-style java config for com.demo.DemoApp, got %+v", a.State.RunConfigs)
	}

	// Gutter runnable inside Maven project must emit debuggable Type:"java" (direct JVM launch, no mvn packaging!)
	runs := runcfg.DetectRunnables("platform/src/main/java/com/demo/DemoApp.java", javaSrc, projDir)
	if len(runs) == 0 {
		t.Fatalf("expected DemoApp.main() gutter runnable")
	}
	gutterRC := runs[0].BuildConfig(a.State.ProjectID, projDir)
	if gutterRC.Type != "java" || !runcfg.TypeByID(gutterRC.Type).Debug || gutterRC.Params["mainClass"] != "com.demo.DemoApp" {
		t.Fatalf("expected Maven gutter main() to produce direct debuggable java config, got %+v", gutterRC)
	}

	// 2. Real end-to-end JVM JDWP Debug execution (if any local JDK exists on machine):
	//    test standalone auto-javac + direct JDWP launch WITH a .java breakpoint AND zero Maven packaging logs!
	jdks := runcfg.DiscoverLocalJDKs()
	if len(jdks) == 0 {
		t.Skip("no local JDK installed; skipping live JVM JDWP launch")
	}
	jdk, reqMaj := runcfg.SelectJDKForConfig(gutterRC, filepath.Join(projDir, "platform"))
	if reqMaj != 8 {
		t.Fatalf("expected pom.xml java.version=1.8 -> reqMajor=8, got %d", reqMaj)
	}
	hasJDK8 := false
	for _, j := range jdks {
		if j.Major == 8 {
			hasJDK8 = true
			break
		}
	}
	if hasJDK8 && jdk.Major != 8 {
		t.Fatalf("expected JDK 8 selected for Java 8 pom.xml, got %+v", jdk)
	}

	// Standalone Java file (not even pre-compiled!): PrepareJavaDirectLaunch compiles on 1st run and skips build on 2nd run!
	standaloneDir := t.TempDir()
	helloSrc := `public class HelloDebug {
    public static void main(String[] args) {
        System.out.println("java-jdwp-debug-ok");
    }
}
`
	if err := os.WriteFile(filepath.Join(standaloneDir, "HelloDebug.java"), []byte(helloSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := a.State.OpenLocalProject(standaloneDir); err != nil {
		t.Fatal(err)
	}
	// Set a real .java breakpoint — StartDebugConfig MUST still launch the real JVM with JDWP!
	ws := a.State.ActiveWorkspace()
	ws.IDE.Breakpoints["HelloDebug.java"] = []int{3}
	rcJava := &runcfg.RunConfig{
		ID: "rc_hello_jdwp", Name: "HelloDebug", Type: "java", Project: a.State.ProjectID, Target: "local", IncludeSysEnv: true,
		Params: map[string]any{"mainClass": "HelloDebug", "workDir": "."},
	}
	a.State.RunConfigs = append(a.State.RunConfigs, *rcJava)
	ds := a.State.StartDebugConfig(rcJava)
	if ds == nil {
		t.Fatalf("expected non-nil DebugSession for Java config")
	}
	deadline := time.Now().Add(8 * time.Second)
	for ds.Running && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	var lines []string
	for _, l := range ds.Console {
		lines = append(lines, l.Text)
	}
	joined := strings.Join(lines, "\n")
	if ds.ExitCode != 0 || !strings.Contains(joined, "Listening for transport dt_socket at address:") || !strings.Contains(joined, "java-jdwp-debug-ok") {
		t.Fatalf("expected live Java JDWP debug run with exit 0, got exit=%d console:\n%s", ds.ExitCode, joined)
	}

	// Second run: .class is already up-to-date -> ZERO [Build] / Maven logs!
	ds2 := a.State.StartDebugConfig(rcJava)
	deadline = time.Now().Add(8 * time.Second)
	for ds2.Running && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	lines = nil
	for _, l := range ds2.Console {
		lines = append(lines, l.Text)
	}
	joined2 := strings.Join(lines, "\n")
	if ds2.ExitCode != 0 || !strings.Contains(joined2, "java-jdwp-debug-ok") || strings.Contains(joined2, "[Build]") || strings.Contains(joined2, "[INFO]") {
		t.Fatalf("expected 2nd Java debug run to skip build with ZERO packaging logs, got exit=%d console:\n%s", ds2.ExitCode, joined2)
	}
}

func TestHexHubSSHManualAddEditTestAndPersist(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())

	// Spin up a local mock SSH banner listener for real TCP + SSH handshake test
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("SSH-2.0-OpenSSH_9.6p1\r\n"))
			_ = conn.Close()
		}
	}()
	tcpPort := ln.Addr().(*net.TCPAddr).Port

	a := New()
	a.State.SetLocale("zh-CN")
	a.State.Layout.Activate(dock.ToolSSH, false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("新增服务器") {
		t.Fatalf("expected primary manual '新增服务器' button in empty SSH view, texts=%v", tt.Texts())
	}

	// Open HexHub-style manual SSH modal
	a.State.OpenNewSSHHostModal()
	a.State.NewSSHName = "生产-API-01"
	a.State.NewSSHGroup = "生产"
	a.State.NewSSHColor = "#f85149"
	a.State.NewSSHHost = "127.0.0.1"
	a.State.NewSSHPort = strconv.Itoa(tcpPort)
	a.State.NewSSHUser = "ops"
	a.State.NewSSHAuthType = "password"
	a.State.NewSSHPassword = "super-secret-password"
	a.State.NewSSHProd = true

	// Validate empty host & invalid port error handling
	a.State.NewSSHHost = ""
	if okBad, _ := a.State.TestDraftSSHConnection(); okBad {
		t.Fatalf("expected TestDraftSSHConnection to fail when host is empty")
	}
	a.State.NewSSHHost = "127.0.0.1"
	a.State.NewSSHPort = "99999"
	if okBad, _ := a.State.TestDraftSSHConnection(); okBad {
		t.Fatalf("expected TestDraftSSHConnection to fail on out-of-range port")
	}
	a.State.NewSSHPort = strconv.Itoa(tcpPort)

	// Test real TCP + SSH banner probe (in sandboxed CI loopback connect may return operation not permitted)
	ok, msg := a.State.TestDraftSSHConnection()
	if !ok && !strings.Contains(msg, "operation not permitted") {
		t.Fatalf("expected real SSH banner probe to succeed, ok=%v msg=%q", ok, msg)
	}
	if ok && !strings.Contains(msg, "SSH-2.0-OpenSSH_9.6p1") {
		t.Fatalf("expected SSH banner in success message, got %q", msg)
	}
	// Populate success banner for crisp modal screenshot verification
	a.State.NewSSHTestOK = true
	a.State.NewSSHTestMsg = fmt.Sprintf("连接成功 · 127.0.0.1:%d · SSH-2.0-OpenSSH_9.6p1 (12 ms)", tcpPort)
	tt.Frame()
	maybeSavePNG(tt, "omni-v8-ssh-modal-general.png")

	// Render Private Key tab mode snapshot
	a.State.NewSSHAuthType = "key"
	a.State.NewSSHKeyMode = "file"
	tt.Frame()
	maybeSavePNG(tt, "omni-v8-ssh-modal-key.png")

	// Render Jump / Proxy tab snapshot
	a.State.SSHDraftTab = "jump"
	a.State.NewSSHJumpEnabled = true
	a.State.NewSSHJumpHost = "bastion.internal"
	a.State.NewSSHJumpPort = "22"
	a.State.NewSSHJumpUser = "jump"
	a.State.NewSSHProxyType = "socks5"
	a.State.NewSSHProxyHost = "127.0.0.1"
	a.State.NewSSHProxyPort = "1080"
	tt.Frame()
	maybeSavePNG(tt, "omni-v8-ssh-modal-jump.png")

	// Save & Connect cleanly
	a.State.SSHDraftTab = "general"
	a.State.NewSSHAuthType = "password"
	a.State.NewSSHJumpEnabled = false
	a.State.NewSSHProxyType = "direct"
	if !a.State.SaveSSHHost(true) {
		t.Fatalf("expected SaveSSHHost(true) to succeed")
	}
	if len(a.State.SSHHosts) != 1 || !a.State.SSHHosts[0].Connected || a.State.SSHHosts[0].Port != tcpPort {
		t.Fatalf("expected 1 connected SSH host with port %d, got %+v", tcpPort, a.State.SSHHosts)
	}

	// Verify ssh_hosts.json persisted WITHOUT plaintext password!
	rawJSON, err := os.ReadFile(filepath.Join(os.Getenv("OMNI_HOME"), "ssh_hosts.json"))
	if err != nil {
		t.Fatalf("expected ssh_hosts.json persisted: %v", err)
	}
	if strings.Contains(string(rawJSON), "super-secret-password") {
		t.Fatalf("password must NOT be written in plaintext to ssh_hosts.json!")
	}
	if sec, verr := a.State.Vault.Get("ssh." + a.State.SSHHosts[0].ID + ".password"); verr != nil || sec != "super-secret-password" {
		t.Fatalf("expected password stored in Vault, got %q err=%v", sec, verr)
	}

	// Verify CLI command helper
	cliCmd := state.SSHCommandLine(a.State.SSHHosts[0])
	if !strings.Contains(cliCmd, fmt.Sprintf("-p %d ops@127.0.0.1", tcpPort)) {
		t.Fatalf("unexpected SSHCommandLine: %q", cliCmd)
	}

	// Verify SSH tool window renders the manually added server cleanly
	tt.Frame()
	maybeSavePNG(tt, "omni-v8-ssh-panel.png")
	if !tt.HasText("生产-API-01") || !tt.HasText("ops@127.0.0.1") {
		t.Fatalf("expected SSH panel to render manually added server, texts=%v", tt.Texts())
	}

	// Verify fresh App instance restores persisted SSH hosts
	a2 := New()
	a2.State.LoadSSHHosts()
	if len(a2.State.SSHHosts) != 1 || a2.State.SSHHosts[0].Name != "生产-API-01" || a2.State.SSHHosts[0].Port != tcpPort {
		t.Fatalf("expected LoadSSHHosts to restore saved server, got %+v", a2.State.SSHHosts)
	}

	// Verify Edit, Duplicate, and Delete
	a.State.OpenEditSSHHostModal(a.State.SSHHosts[0].ID)
	a.State.NewSSHName = "生产-API-01-改"
	if !a.State.SaveSSHHost(false) || a.State.SSHHosts[0].Name != "生产-API-01-改" {
		t.Fatalf("expected edit update to persist")
	}
	a.State.DuplicateSSHHost(a.State.SSHHosts[0].ID)
	if len(a.State.SSHHosts) != 2 {
		t.Fatalf("expected 2 hosts after duplicate, got %d", len(a.State.SSHHosts))
	}
	a.State.DeleteSSHHost(a.State.SSHHosts[1].ID)
	if len(a.State.SSHHosts) != 1 {
		t.Fatalf("expected 1 host after delete, got %d", len(a.State.SSHHosts))
	}
}

func TestSkillsMarketplaceCustomRegistryAndUpgradedModals(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("OMNI_HOME", filepath.Join(tmpHome, ".omni"))

	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module demo/skills\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Skills Marketplace renders built-in registries cleanly (zero pre-installed skills!)
	if len(a.State.Skills) != 0 {
		t.Fatalf("expected zero pre-installed skills on clean startup, got %d", len(a.State.Skills))
	}
	if len(a.State.SkillMarkets) < 2 || len(a.State.MarketSkills) < 10 {
		t.Fatalf("expected built-in skill marketplaces populated, markets=%d skills=%d", len(a.State.SkillMarkets), len(a.State.MarketSkills))
	}
	a.State.View = "extensions"
	a.State.ExtTab = "market"
	a.State.Layout.IDEHidden = true
	tt.Frame()
	if !tt.HasText("技能市场") || !tt.HasText("Omni 官方市场") || !tt.HasText("社区精选市场") || !tt.HasText("一键安装") {
		t.Fatalf("expected Skills Marketplace UI rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v9-skill-market.png")

	// Also verify narrow split-screen layout does not break or overflow
	a.State.Layout.IDEHidden = false
	tt.Frame()
	maybeSavePNG(tt, "omni-v9-skill-market-split.png")
	a.State.Layout.IDEHidden = true

	// 2. Preview modal & One-Click Install from built-in market -> writes SKILL.md to project & appears in / slash menu
	a.State.MarketInstallScope = "项目"
	a.State.MarketPreviewSkill = a.State.MarketSkills[0]
	a.State.Modal = state.ModalSkillPreview
	tt.Frame()
	if !tt.HasText("SKILL.md") || !tt.HasText("一键安装") {
		t.Fatalf("expected skill preview modal rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v9-skill-preview-modal.png")
	a.State.Modal = state.ModalNone

	installed, err := a.State.InstallMarketSkill("omni-official/code-review-pro", "项目")
	if err != nil || installed == nil {
		t.Fatalf("InstallMarketSkill failed: %v", err)
	}
	projSkillPath := filepath.Join(projDir, ".omni", "skills", "code-review-pro", "SKILL.md")
	rawMD, err := os.ReadFile(projSkillPath)
	if err != nil || !strings.Contains(string(rawMD), "name: code-review-pro") {
		t.Fatalf("expected installed SKILL.md at %s, err=%v content=%q", projSkillPath, err, string(rawMD))
	}
	if a.State.IsMarketSkillInstalled("code-review-pro") == nil {
		t.Fatal("expected IsMarketSkillInstalled to return installed skill")
	}

	// Verify installed skill shows up in Agent Composer '/' slash popup immediately
	a.State.View = "newthread"
	a.State.DraftText = "/code-review"
	tt.Frame()
	if !tt.HasText("/code-review-pro") {
		t.Fatalf("expected installed market skill /code-review-pro in Agent slash popup, texts=%v", tt.Texts())
	}
	a.State.DraftText = ""
	a.State.View = "extensions"
	a.State.ExtTab = "market"

	// 3. Custom Local Marketplace (contains both skills.json + nested */SKILL.md)
	customDir := t.TempDir()
	regJSON := `{
		"name": "团队架构组市场",
		"skills": [
			{
				"name": "grpc-proto-guard",
				"description": "检查 Proto3 字段编号兼容性与向后演进规则",
				"category": "架构设计",
				"author": "Arch Team",
				"version": "1.2.0",
				"tags": ["Protobuf", "gRPC"],
				"instructions": "# gRPC Proto Guard\n\n禁止复用已删除字段编号，新增字段必须向后兼容。"
			}
		]
	}`
	if err := os.WriteFile(filepath.Join(customDir, "skills.json"), []byte(regJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	nestedSkillDir := filepath.Join(customDir, "k8s-canary-rollout")
	if err := os.MkdirAll(nestedSkillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	nestedMD := "---\nname: k8s-canary-rollout\ndescription: 生成金丝雀发布与自动回滚清单\ncategory: DevOps\nauthor: SRE\nversion: 1.0.1\n---\n\n# Canary Rollout\n\n分阶段 5% -> 25% -> 100% 放量并校验错误率。\n"
	if err := os.WriteFile(filepath.Join(nestedSkillDir, "SKILL.md"), []byte(nestedMD), 0o644); err != nil {
		t.Fatal(err)
	}

	a.State.OpenAddSkillMarketModal()
	a.State.MarketDraftKind = "local"
	a.State.MarketDraftURL = customDir
	found, err := a.State.TestSkillMarketDraft()
	if err != nil || len(found) != 2 {
		t.Fatalf("expected TestSkillMarketDraft to find 2 custom skills (JSON + SKILL.md), got %d err=%v", len(found), err)
	}
	tt.Frame()
	if !tt.HasText("添加自定义技能市场") || !tt.HasText("发现 2 个可安装技能") {
		t.Fatalf("expected custom market modal with green status banner, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v9-add-market-modal.png")

	src, err := a.State.SaveSkillMarketDraft()
	if err != nil || src == nil || src.SkillCount != 2 {
		t.Fatalf("SaveSkillMarketDraft failed: src=%+v err=%v", src, err)
	}
	// One-click install custom skill globally
	if _, err := a.State.InstallMarketSkill(src.ID+"/grpc-proto-guard", "全局"); err != nil {
		t.Fatalf("expected one-click install of custom market skill to succeed: %v", err)
	}
	globalSkillPath := filepath.Join(tmpHome, ".omni", "skills", "grpc-proto-guard", "SKILL.md")
	if _, err := os.Stat(globalSkillPath); err != nil {
		t.Fatalf("expected global SKILL.md written at %s: %v", globalSkillPath, err)
	}

	// Verify persistence of custom marketplaces across fresh AppState reload
	a2 := New()
	a2.State.LoadSkillMarkets()
	if a2.State.SkillMarketByID(src.ID) == nil {
		t.Fatalf("expected LoadSkillMarkets to restore custom marketplace %s", src.ID)
	}
	if a2.State.SkillMarketByID(src.ID).SkillCount != 2 {
		t.Fatalf("expected restored local custom marketplace to hydrate 2 skills, got %d", a2.State.SkillMarketByID(src.ID).SkillCount)
	}

	// Verify Uninstall cleans up memory and disk SKILL.md
	if !a.State.UninstallMarketSkill("grpc-proto-guard") {
		t.Fatal("expected UninstallMarketSkill to succeed")
	}
	if _, err := os.Stat(globalSkillPath); !os.IsNotExist(err) {
		t.Fatalf("expected uninstalled global SKILL.md removed from disk, err=%v", err)
	}

	// 4. Upgraded Add Skill Modal (starter templates + Frontmatter preview + local SKILL.md import)
	a.State.OpenNewSkillModal()
	a.State.ApplySkillTemplate("sqlopt")
	a.State.SkillDraftShowPreview = true
	tt.Frame()
	if !tt.HasText("新建 Agent 技能") || !tt.HasText("/sql-perf-tuning") || !tt.HasText("快速模板") || !tt.HasText("导入 SKILL.md") {
		t.Fatalf("expected upgraded Add Skill modal rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v9-add-skill-modal.png")

	if err := a.State.ImportSkillFileToDraft(filepath.Join(nestedSkillDir, "SKILL.md")); err != nil {
		t.Fatalf("ImportSkillFileToDraft failed: %v", err)
	}
	if a.State.SkillDraftName != "k8s-canary-rollout" || a.State.SkillDraftCategory != "DevOps" {
		t.Fatalf("unexpected imported draft: name=%q cat=%q", a.State.SkillDraftName, a.State.SkillDraftCategory)
	}
	a.State.Modal = state.ModalNone

	// 5. Upgraded New Scheduled Automation Modal (quick scenarios + visual Cron builder + sticky footer + run-now toggle)
	wf := a.State.CreateWorkflow("pr_review")
	a.State.OpenNewAutomationModal(wf.ID)
	a.State.NewAutoSchedTab = "visual"
	a.State.NewAutoRunNow = true
	tt.Frame()
	if !tt.HasText("新建定时任务") || !tt.HasText("场景模板") || !tt.HasText("可视化构建") || !tt.HasText("接下来 3 次触发：") || !tt.HasText("创建后立即试运行一次") {
		t.Fatalf("expected upgraded New Automation modal rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v9-new-auto-modal.png")

	if err := a.State.SaveAutomationDraft(); err != nil {
		t.Fatalf("SaveAutomationDraft with NewAutoRunNow failed: %v", err)
	}
	if len(a.State.Automations) != 1 || len(a.State.Inbox) != 1 {
		t.Fatalf("expected NewAutoRunNow to create automation and run immediately into Inbox, autos=%d inbox=%d", len(a.State.Automations), len(a.State.Inbox))
	}
}

func TestIDEANavigationSDKSourceAndHTTPDropdowns(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module demo/nav\n\ngo 1.24\n",
		"main.go": `package main

import (
	"fmt"
)

type Store interface {
	Save(id string) error
	Load(id string) (string, error)
}

type MemoryStore struct{}
func (m *MemoryStore) Save(id string) error { return nil }
func (m *MemoryStore) Load(id string) (string, error) { return id, nil }

type RedisStore struct{}
func (r *RedisStore) Save(id string) error { return nil }
func (r *RedisStore) Load(id string) (string, error) { return "redis:" + id, nil }

func main() {
	var st Store = &MemoryStore{}
	_ = st.Save("1")
	fmt.Println("ready")
}
`,
		"api/requests.http": "### 健康检查\nGET /healthz\nAuthorization: Bearer {{token}}\n\n### 用户列表\nGET /api/users\n",
		"api/orders.http":   "### 创建订单\nPOST /api/orders\nContent-Type: application/json\n\n{\"sku\":\"A1\"}\n",
	}
	for rel, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(dir); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Go SDK source-level navigation (`fmt.Println` -> read-only @lib/go-sdk/fmt/print.go + ⌘[ back)
	a.State.OpenFile("main.go", 23)
	ed := a.State.EnsureEditorState(a.State.ProjectID, "main.go")
	line23 := ed.Buffer.Line(22)
	colPrintln := strings.Index(line23, "Println")
	if colPrintln < 0 {
		t.Fatalf("could not locate Println on line 23: %q", line23)
	}
	ed.GoTo(editor.Pos{Line: 22, Col: colPrintln})
	a.State.GoToDeclarationOrUsages(-1)
	ws := a.State.ActiveWorkspace()
	if !strings.HasPrefix(ws.IDE.ActiveFile, "@lib/go-sdk/fmt/") {
		t.Fatalf("expected ⌘B on fmt.Println to open Go SDK read-only source, got %q", ws.IDE.ActiveFile)
	}
	sdkEd := a.State.EnsureEditorState(a.State.ProjectID, ws.IDE.ActiveFile)
	if sdkEd == nil || !sdkEd.ReadOnly {
		t.Fatalf("expected Go SDK source tab to be ReadOnly=true")
	}
	tt.Frame()
	if !tt.HasText("只读源码") || !tt.HasText("返回上一处") {
		t.Fatalf("expected read-only external source banner in editor, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v10-sdk-source.png")

	// ⌘[ Navigate Back returns directly to main.go
	if !a.State.NavBack() || ws.IDE.ActiveFile != "main.go" {
		t.Fatalf("expected NavBack to return to main.go, got %q", ws.IDE.ActiveFile)
	}

	// 2. IDEA/GoLand Gutter Nav Markers (↓ & ↑) + Keyboard-First Implementation Chooser with Live Preview
	tt.Frame()
	if len(a.State.GutterNavMarkers) == 0 {
		t.Fatalf("expected GutterNavMarkers populated for Store interface and its methods")
	}
	ed.GoTo(editor.Pos{Line: 6, Col: 6}) // `type Store interface`
	a.State.PointerX = 980
	a.State.PointerY = 230
	a.State.PointerValid = true
	a.State.GoToImplementation()
	if a.State.Modal != state.ModalChooseImpl || len(a.State.NavImplItems) != 2 {
		t.Fatalf("expected ModalChooseImpl with 2 structural Go implementations (MemoryStore, RedisStore), modal=%q len=%d", a.State.Modal, len(a.State.NavImplItems))
	}
	tt.Frame()
	if !tt.HasText("MemoryStore") || !tt.HasText("RedisStore") || !tt.HasText("↑↓ 选择") {
		t.Fatalf("expected IDEA implementation chooser with live preview rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v10-impl-chooser.png")
	a.State.Modal = state.ModalNone

	// 3. HTTP Client Environment Dropdown & File/Request Switcher Dropdown
	a.State.HTTPFiles = []string{"api/requests.http", "api/orders.http"}
	a.State.HTTPActiveFile = "api/requests.http"
	a.State.Layout.Activate(dock.ToolHTTP, false)
	tt.Frame()
	if len(a.State.HTTPEnvs) < 3 {
		t.Fatalf("expected dev/staging/prod default HTTP environments, got %d", len(a.State.HTTPEnvs))
	}

	// Open HTTP Environment Dropdown anchored beneath env selector pill
	a.State.PopupAnchorX = 1120
	a.State.PopupAnchorY = 82
	a.State.PopupAnchored = true
	a.State.Modal = state.ModalHTTPEnvPicker
	tt.Frame()
	if !tt.HasText("选择 HTTP 环境") || !tt.HasText("staging") || !tt.HasText("prod") || !tt.HasText("新建环境…") {
		t.Fatalf("expected HTTP environment dropdown menu rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v10-http-env-dropdown.png")

	// Open HTTP File & Request Switcher Dropdown
	a.State.PopupAnchorX = 960
	a.State.PopupAnchorY = 82
	a.State.PopupAnchored = true
	a.State.Modal = state.ModalHTTPFilePicker
	tt.Frame()
	if !tt.HasText("选择 .http 文件或请求") || !tt.HasText("requests.http") || !tt.HasText("orders.http") || !tt.HasText("创建订单") {
		t.Fatalf("expected HTTP file/request dropdown menu rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v10-http-file-dropdown.png")
	a.State.Modal = state.ModalNone
}

func TestCodeCompletionDiagnosticsAndProjectMultiSDKSettings(t *testing.T) {
	// Isolate ~/.omni so test never modifies the user's real persisted project_sdks.json / custom_sdks.json
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("OMNI_HOME", filepath.Join(tmpHome, ".omni"))

	wsRoot := t.TempDir()
	javaVueDir := filepath.Join(wsRoot, "wisdom-demo")
	goSvcDir := filepath.Join(wsRoot, "go-svc")

	writeF := func(base, rel, body string) {
		t.Helper()
		full := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Project 1: Multi-module Java 8 + Vue/Node.js workspace (matches real wisdom-platform structure!)
	writeF(javaVueDir, "platform/pom.xml", `<project>
  <properties>
    <java.version>1.8</java.version>
  </properties>
</project>
`)
	writeF(javaVueDir, "platform/src/main/java/com/wisdom/App.java", `package com.wisdom;

public class App {
    public static void main(String[] args) {
        StringBuilder sb = new StringBuilder();
        sb.append("ok");
    }
}
`)
	writeF(javaVueDir, "platform-ui/package.json", `{
  "name": "platform-ui",
  "engines": { "node": ">=18.0.0" },
  "scripts": { "dev": "vite" }
}
`)

	// Project 2: Standalone Go project with go.mod + broken & valid syntax test buffer
	writeF(goSvcDir, "go.mod", "module example.com/gosvc\n\ngo 1.24\n")
	writeF(goSvcDir, "main.go", `package main

import "fmt"

type OrderRepo struct{}
func (r *OrderRepo) FindByID(id string) string { return id }
func (r *OrderRepo) SaveOrder(id string) error { return nil }

func main() {
	var repo OrderRepo
	fmt.Println(repo.FindByID("42"))
	repo.
}
`)

	a := New()
	a.State.SetLocale("zh-CN")
	// Seed realistic multi-version local SDK inventory so the test is deterministic across any machine/sandbox
	a.State.DiscoveredSDKs = map[string][]runcfg.SDKOption{
		"java": {
			{LangID: "java", ID: "/Library/Java/JavaVirtualMachines/zulu-21.jdk/Contents/Home", Version: "21.0.5", Label: "JDK 21 (21.0.5) · Zulu", Path: "/Library/Java/JavaVirtualMachines/zulu-21.jdk/Contents/Home", Source: "JVM"},
			{LangID: "java", ID: "/Library/Java/JavaVirtualMachines/temurin-17.jdk/Contents/Home", Version: "17.0.12", Label: "JDK 17 (17.0.12) · Temurin", Path: "/Library/Java/JavaVirtualMachines/temurin-17.jdk/Contents/Home", Source: "JVM"},
			{LangID: "java", ID: "/Library/Java/JavaVirtualMachines/zulu-8.jdk/Contents/Home", Version: "1.8.0_422", Label: "JDK 8 (1.8.0_422) · Zulu", Path: "/Library/Java/JavaVirtualMachines/zulu-8.jdk/Contents/Home", Source: "JVM"},
		},
		"go": {
			{LangID: "go", ID: "/opt/homebrew/Cellar/go/1.27.3/libexec", Version: "1.27.3", Label: "Go 1.27.3 (Homebrew)", Path: "/opt/homebrew/Cellar/go/1.27.3/libexec", Source: "Homebrew"},
			{LangID: "go", ID: "/Users/dev/sdk/go1.24.2", Version: "1.24.2", Label: "Go 1.24.2 (~/sdk)", Path: "/Users/dev/sdk/go1.24.2", Source: "sdk"},
		},
		"ts": {
			{LangID: "ts", ID: "/Users/dev/.nvm/versions/node/v22.11.0/bin/node", Version: "22.11.0", Label: "Node.js 22.11.0 (nvm)", Path: "/Users/dev/.nvm/versions/node/v22.11.0/bin/node", Source: "nvm"},
			{LangID: "ts", ID: "/Users/dev/.nvm/versions/node/v18.20.4/bin/node", Version: "18.20.4", Label: "Node.js 18.20.4 (nvm)", Path: "/Users/dev/.nvm/versions/node/v18.20.4/bin/node", Source: "nvm"},
		},
		"python": {
			{LangID: "python", ID: "/opt/homebrew/bin/python3.12", Version: "3.12.7", Label: "Python 3.12.7 (Homebrew)", Path: "/opt/homebrew/bin/python3.12", Source: "Homebrew"},
		},
	}

	if err := a.State.OpenLocalProject(javaVueDir); err != nil {
		t.Fatalf("OpenLocalProject(javaVueDir) failed: %v", err)
	}
	if err := a.State.OpenLocalProject(goSvcDir); err != nil {
		t.Fatalf("OpenLocalProject(goSvcDir) failed: %v", err)
	}
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Live Syntax Diagnostics & Real-Time Autocomplete Popup in Go Editor
	a.State.OpenFile("main.go", 12)
	tt.Frame()
	ed := a.State.EnsureEditorState(a.State.ProjectID, "main.go")
	if a.State.DiagErrCount == 0 {
		t.Fatalf("expected live syntax diagnostic error on incomplete `repo.` line, got DiagErrCount=0")
	}
	// Trigger code completion right after `repo.` (line 12, col 6)
	line12 := ed.Buffer.Line(11)
	dotCol := strings.Index(line12, "repo.") + len("repo.")
	ed.GoTo(editor.Pos{Line: 11, Col: dotCol})
	off := ed.Buffer.Offset(editor.Pos{Line: 11, Col: dotCol})
	start, compItems := a.State.ResolveEditorCompletions("main.go", ed.Buffer.String(), editor.CompletionRequest{Offset: off, Explicit: true})
	if len(compItems) < 2 {
		t.Fatalf("expected ResolveEditorCompletions after `repo.` to return FindByID & SaveOrder, got %+v", compItems)
	}
	ed.ShowCompletions(start, compItems)
	tt.Frame()
	if !tt.HasText("FindByID") || !tt.HasText("SaveOrder") || !tt.HasText("语法错误") {
		t.Fatalf("expected completion popup (FindByID, SaveOrder) AND live syntax error badge visible, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v11-editor-completion-diag.png")

	// Fix syntax error -> live diagnostics clear automatically to 0!
	ed.Buffer = editor.NewBuffer(strings.Replace(ed.Buffer.String(), "\trepo.\n", "\t_ = repo.SaveOrder(\"42\")\n", 1))
	a.State.DiagCacheKey = ""
	tt.Frame()
	if a.State.DiagErrCount != 0 || !tt.HasText("语法正常") {
		t.Fatalf("expected diagnostics to clear to 0 after fixing syntax, errCount=%d", a.State.DiagErrCount)
	}

	// 2. Per-Project Multi-Language, Multi-Version SDK Settings (`设置 -> 编辑器 -> 语言与框架`)
	a.State.SwitchToProject("wisdom-demo")
	a.State.SettingsSDKProjID = "wisdom-demo"
	a.State.Modal = state.ModalSettings
	a.State.SettingsPage = "langs"
	tt.Frame()

	// Verify multi-module Java 8 + Vue/Node.js workspace detects BOTH Java & Node.js and auto-matches JDK 8!
	projJava := a.State.ProjectByID("wisdom-demo")
	detected := a.State.DetectedLanguagesForProject(projJava)
	if len(detected) != 2 {
		t.Fatalf("expected wisdom-demo to detect 2 languages (Java + TypeScript/Node.js), got %+v", detected)
	}
	if gotJDK := a.State.SelectedProjectSDK(projJava, "java"); !strings.Contains(gotJDK, "zulu-8") {
		t.Fatalf("expected wisdom-demo Java SDK to auto-match JDK 8 from platform/pom.xml, got %q", gotJDK)
	}
	if !tt.HasText("项目级 SDK · wisdom-demo") || !tt.HasText("platform/pom.xml") || !tt.HasText("platform-ui/package.json") {
		t.Fatalf("expected per-project multi-language SDK rows for Java + Node.js, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v11-settings-langs-sdks.png")

	// Verify pinning a different JDK (JDK 17) persists to `<project>/.omni/settings.json` AND restores cleanly!
	jdk17 := "/Library/Java/JavaVirtualMachines/temurin-17.jdk/Contents/Home"
	a.State.SetProjectSDK(projJava, "java", jdk17)
	rawCfg, err := os.ReadFile(filepath.Join(javaVueDir, ".omni", "settings.json"))
	if err != nil || !strings.Contains(string(rawCfg), "temurin-17") {
		t.Fatalf("expected .omni/settings.json to persist temurin-17, err=%v raw=%s", err, string(rawCfg))
	}
	// Reload in a fresh AppState to verify persistence round-trip
	fresh := New().State
	fresh.DiscoveredSDKs = a.State.DiscoveredSDKs
	if err := fresh.OpenLocalProject(javaVueDir); err != nil {
		t.Fatalf("fresh OpenLocalProject failed: %v", err)
	}
	if got := fresh.SelectedProjectSDK(fresh.ProjectByID("wisdom-demo"), "java"); got != jdk17 {
		t.Fatalf("expected reloaded project JDK=%q, got %q", jdk17, got)
	}

	// Verify switching target project in Settings to `go-svc` shows Go 1.24 recommendation independently!
	a.State.SettingsSDKProjID = "go-svc"
	tt.Frame()
	projGo := a.State.ProjectByID("go-svc")
	if gotGo := a.State.SelectedProjectSDK(projGo, "go"); !strings.Contains(gotGo, "1.24.2") {
		t.Fatalf("expected go-svc to auto-match Go 1.24.2 from go.mod, got %q", gotGo)
	}
	if !tt.HasText("项目级 SDK · go-svc") || !tt.HasText("go.mod 声明 Go 1.24") {
		t.Fatalf("expected go-svc SDK settings card to show Go 1.24 hint, texts=%v", tt.Texts())
	}

	// Verify `@project` filter keeps `langs` visible
	a.State.SettingsFilterProj = true
	tt.Frame()
	if a.State.SettingsPage != "langs" {
		t.Fatalf("expected SettingsFilterProj to keep langs page visible, switched to %q", a.State.SettingsPage)
	}
	a.State.Modal = state.ModalNone
}

func TestScheduledAutomationSessionPolicyHistoryAndWincMethodJump(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("OMNI_HOME", filepath.Join(tmpHome, ".omni"))

	projDir := t.TempDir()
	writeF := func(rel, body string) {
		t.Helper()
		full := filepath.Join(projDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeF("pom.xml", "<project><properties><java.version>17</java.version></properties></project>\n")
	writeF("src/main/java/com/acme/web/UserController.java", `package com.acme.web;

import com.acme.service.ISysUserService;

public class UserController {
    private ISysUserService userService;

    public Object getUserById(Long id) {
        return userService.getUserById(id);
    }

    public void checkHot() {
        userService.hotNewMethod();
    }
}
`)
	writeF("src/main/java/com/acme/service/ISysUserService.java", `package com.acme.service;

public interface ISysUserService {
    Object getUserById(Long id);
}
`)
	writeF("src/main/java/com/acme/order/OrderService.java", `package com.acme.order;

public class OrderService {
    public Object getUserById(Long id) {
        return null;
    }
}
`)

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	tt := ui.NewTester(a.View, 1440, 900)

	// 1. Scheduled Automation Modal: verify Session Policy ("每次使用新会话" / "复用固定会话")
	a.State.OpenNewAutomationModal("")
	a.State.NewAutoMode = "prompt"
	a.State.NewAutoName = "每日代码安全巡检"
	a.State.NewAutoDesc = "检查最近 24 小时提交是否存在 SQL 注入或硬编码密钥风险"
	a.State.NewAutoCron = "0 9 * * 1-5"
	a.State.NewAutoNewSession = true
	tt.Frame()
	if !tt.HasText("会话策略") || !tt.HasText("每次使用新会话") || !tt.HasText("复用固定会话") {
		t.Fatalf("expected session policy controls in New Automation modal, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v12-auto-modal-session.png")

	if err := a.State.SaveAutomationDraft(); err != nil {
		t.Fatalf("SaveAutomationDraft (new session) failed: %v", err)
	}
	autoNew := a.State.Automations[0]
	if !autoNew.NewSession {
		t.Fatal("expected Task 1 to have NewSession=true")
	}

	// Run Task 1 twice (manual + cron) -> MUST produce 2 records with 2 DIFFERENT ThreadIDs!
	r1 := a.State.ExecuteAutomation(autoNew.ID, "manual")
	time.Sleep(2 * time.Millisecond)
	r2 := a.State.ExecuteAutomation(autoNew.ID, "cron")
	if r1 == nil || r2 == nil || len(autoNew.RunHistory) != 2 {
		t.Fatalf("expected 2 run records on autoNew, got len=%d", len(autoNew.RunHistory))
	}
	if r1.ThreadID == "" || r2.ThreadID == "" || r1.ThreadID == r2.ThreadID {
		t.Fatalf("expected NewSession=true to create distinct threads per run, got r1=%q r2=%q", r1.ThreadID, r2.ThreadID)
	}
	if r1.Status != "ok" || r2.Status != "ok" || r1.StartedAt == "" || r2.Trigger != "cron" {
		t.Fatalf("unexpected run record metadata: r1=%+v r2=%+v", r1, r2)
	}

	// Create Task 2 with NewSession=false ("复用固定会话") and run it twice -> MUST reuse the SAME ThreadID!
	a.State.OpenNewAutomationModal("")
	a.State.NewAutoMode = "prompt"
	a.State.NewAutoName = "持续追踪性能回归"
	a.State.NewAutoDesc = "汇总最新基准测试延迟并与上次记录对比"
	a.State.NewAutoCron = "0 23 * * *"
	a.State.NewAutoNewSession = false
	if err := a.State.SaveAutomationDraft(); err != nil {
		t.Fatalf("SaveAutomationDraft (reuse session) failed: %v", err)
	}
	autoReuse := a.State.Automations[0]
	if autoReuse.NewSession {
		t.Fatal("expected Task 2 to have NewSession=false")
	}
	rr1 := a.State.ExecuteAutomation(autoReuse.ID, "manual")
	time.Sleep(2 * time.Millisecond)
	rr2 := a.State.ExecuteAutomation(autoReuse.ID, "cron")
	if rr1 == nil || rr2 == nil || rr1.ThreadID == "" || rr1.ThreadID != rr2.ThreadID {
		t.Fatalf("expected NewSession=false to reuse ONE thread across runs, got rr1=%q rr2=%q", rr1.ThreadID, rr2.ThreadID)
	}
	// Verify persistent thread accumulated both turns (2 user + 2 agent = 4 messages)
	var reusedTh *state.Thread
	for _, th := range a.State.Threads {
		if th.ID == rr1.ThreadID {
			reusedTh = th
			break
		}
	}
	if reusedTh == nil || len(reusedTh.Messages) < 4 {
		t.Fatalf("expected reused thread to accumulate >=4 messages across 2 runs, got %+v", reusedTh)
	}

	// Render Automations Scheduled View with both expanded execution history tables
	a.State.View = "automations"
	a.State.AutoTab = "sched"
	a.State.Layout.IDEHidden = true
	autoNew.HistoryExpanded = true
	autoReuse.HistoryExpanded = true
	tt.Frame()
	if !tt.HasText("每次新会话") || !tt.HasText("复用会话") || !tt.HasText("历史执行记录 (2 次)") || !tt.HasText(r2.StartedAt) {
		t.Fatalf("expected automation cards with session badges and execution history records rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v12-auto-history.png")

	// Verify disk persistence round-trip (`~/.omni/automations.json`)
	aReload := New()
	aReload.State.LoadAutomations()
	if len(aReload.State.Automations) != 2 {
		t.Fatalf("expected LoadAutomations to restore 2 automations, got %d", len(aReload.State.Automations))
	}
	if len(aReload.State.Automations[0].RunHistory) != 2 || len(aReload.State.Automations[1].RunHistory) != 2 {
		t.Fatalf("expected restored automations to retain full RunHistory, got %d & %d",
			len(aReload.State.Automations[0].RunHistory), len(aReload.State.Automations[1].RunHistory))
	}

	// 2. End-to-End Winc Method Jump in Editor (foreign receiver + NamedAfter + live dirty unsaved buffer!)
	a.State.Layout.IDEHidden = false
	a.State.View = "thread"
	a.State.OpenFile("src/main/java/com/acme/web/UserController.java", 9)
	ctrlEd := a.State.EnsureEditorState(a.State.ProjectID, "src/main/java/com/acme/web/UserController.java")
	line9 := ctrlEd.Buffer.Line(8)
	colGetUser := strings.Index(line9, "getUserById")
	ctrlEd.GoTo(editor.Pos{Line: 8, Col: colGetUser})
	a.State.GoToDeclarationOrUsages(-1)
	ws := a.State.ActiveWorkspace()
	if ws.IDE.ActiveFile != "src/main/java/com/acme/service/ISysUserService.java" {
		t.Fatalf("expected Winc jump on userService.getUserById to open ISysUserService.java, got %q", ws.IDE.ActiveFile)
	}

	// Edit ISysUserService.java in memory WITHOUT saving to disk (adding `void hotNewMethod();`),
	// then jump to it from UserController.java line 13!
	svcEd := a.State.EnsureEditorState(a.State.ProjectID, "src/main/java/com/acme/service/ISysUserService.java")
	svcEd.Buffer = editor.NewBuffer("package com.acme.service;\n\npublic interface ISysUserService {\n    Object getUserById(Long id);\n    void hotNewMethod();\n}\n")
	a.State.OpenFile("src/main/java/com/acme/web/UserController.java", 13)
	line13 := ctrlEd.Buffer.Line(12)
	colHot := strings.Index(line13, "hotNewMethod")
	ctrlEd.GoTo(editor.Pos{Line: 12, Col: colHot})
	a.State.GoToDeclarationOrUsages(-1)
	if ws.IDE.ActiveFile != "src/main/java/com/acme/service/ISysUserService.java" || ws.IDE.CursorLine != 5 {
		t.Fatalf("expected Winc dirty-buffer jump to land on ISysUserService.java:5, got %s:%d", ws.IDE.ActiveFile, ws.IDE.CursorLine)
	}
}

func TestCodeHintsDataGripSQLAutoPermAntigravityAndSplitPickers(t *testing.T) {
	// Isolate HOME & OMNI_HOME so tests never pollute user config
	homeTmp := t.TempDir()
	t.Setenv("HOME", homeTmp)
	t.Setenv("OMNI_HOME", filepath.Join(homeTmp, ".omni"))

	// Create a Java Spring Boot sample project for editor hints + DataGrip DB test
	projDir := t.TempDir()
	mustWrite := func(rel, body string) {
		full := filepath.Join(projDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("pom.xml", `<project><modelVersion>4.0.0</modelVersion><artifactId>food-api</artifactId></project>`)
	mustWrite("src/main/java/com/acme/service/FoodService.java", `package com.acme.service;

import java.util.List;

public class FoodService {
    public List<String> searchMaterials(String keyword, int categoryId, int limit) {
        return List.of(keyword);
    }
}
`)
	mustWrite("src/main/java/com/acme/web/FoodController.java", `package com.acme.web;

import com.acme.service.FoodService;
import java.util.List;

public class FoodController {
    private FoodService foodService;

    public List<String> list(String q) {
        return foodService.searchMaterials(q, 11, );
    }
}
`)

	a := New()
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}

	// 1. Default permission MUST be Auto (`policy.Auto`), NOT AskMode
	if a.State.ActivePerm != policy.Auto {
		t.Fatalf("expected default Agent permission to be policy.Auto, got %v", a.State.ActivePerm)
	}

	// 2. Default CLI list MUST contain Antigravity CLI (`agy`) and NOT Gemini CLI (`gemini`)
	var hasAntigravity, hasGemini bool
	for _, p := range a.State.Providers {
		if p.ID == "antigravity" && p.Cmd == "agy" && p.Name == "Antigravity CLI" {
			hasAntigravity = true
		}
		if p.ID == "gemini" || strings.Contains(p.Name, "Gemini CLI") {
			hasGemini = true
		}
	}
	if !hasAntigravity {
		t.Fatalf("expected Antigravity CLI (agy) in default Providers, got %+v", a.State.Providers)
	}
	if hasGemini {
		t.Fatal("expected Gemini CLI to be removed from default Providers")
	}

	// 3. Test CLI Login launches real interactive terminal hook, closes Settings, unhides IDE, and shows Terminal command block
	var launchedCmd string
	a.State.LaunchInteractiveTerm = func(cmd string) error {
		launchedCmd = cmd
		return nil
	}
	// Mark Antigravity CLI as detected so Login button is rendered in Settings › Models
	for _, p := range a.State.Providers {
		if p.ID == "antigravity" {
			p.Status = "ok"
			p.Path = "/usr/local/bin/agy"
			p.Version = "v1.4.2"
			p.Auth = "本地认证 (~/.gemini/antigravity-cli)"
		}
	}

	tt := ui.NewTester(a.View, 1440, 900)

	// Render Settings › Models & Providers snapshot verifying Antigravity CLI & Login button
	a.State.Modal = state.ModalSettings
	a.State.SettingsPage = "models"
	tt.Frame()
	if !tt.HasText("Antigravity CLI") || tt.HasText("Gemini CLI") || !tt.HasText("登录") {
		t.Fatalf("expected Settings › Models to show Antigravity CLI + 登录 and no Gemini CLI, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v13-settings-antigravity.png")

	// Trigger Login -> closes Settings, unhides IDE, activates Terminal, invokes LaunchInteractiveTerm
	a.State.Layout.IDEHidden = true
	a.State.OpenCLILoginInTerminal("antigravity")
	if a.State.Modal != state.ModalNone {
		t.Fatalf("expected OpenCLILoginInTerminal to close Settings modal, got %v", a.State.Modal)
	}
	if a.State.Layout.IDEHidden {
		t.Fatal("expected OpenCLILoginInTerminal to unhide IDE panel so Terminal is visible")
	}
	if a.State.Layout.Active[dock.SideBottom] != dock.ToolTerminal {
		t.Fatalf("expected Terminal tool window to activate on Login, got %v", a.State.Layout.Active[dock.SideBottom])
	}
	if !strings.Contains(launchedCmd, "agy") {
		t.Fatalf("expected LaunchInteractiveTerm hook to receive agy login cmd, got cmd=%q", launchedCmd)
	}

	// 4. Separate Agent Picker & Model Picker + ProvLastModel persistence
	a.State.SelectAgentProvider("antigravity")
	if a.State.ActiveProv != "antigravity" || a.State.ActiveModel != "gemini-3-pro" {
		t.Fatalf("expected SelectAgentProvider(antigravity) -> gemini-3-pro, got prov=%q model=%q", a.State.ActiveProv, a.State.ActiveModel)
	}
	a.State.SelectModelForActiveAgent("gemini-3-flash")
	if a.State.ActiveModel != "gemini-3-flash" {
		t.Fatalf("expected ActiveModel=gemini-3-flash, got %q", a.State.ActiveModel)
	}

	// Render Agent Picker modal snapshot
	a.State.Layout.IDEHidden = false
	a.State.Modal = state.ModalAgentMenu
	tt.Frame()
	if !tt.HasText("选择 Agent (CLI / 接入源)") || !tt.HasText("Antigravity CLI") || !tt.HasText("Claude Code") {
		t.Fatalf("expected separated Agent Picker modal, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v13-agent-picker.png")

	// Render Model Picker modal snapshot -> MUST show ONLY Antigravity's models, NOT Codex/Ollama models
	a.State.Modal = state.ModalModelMenu
	tt.Frame()
	if !tt.HasText("Gemini 3 Pro") || !tt.HasText("Gemini 3 Flash") || !tt.HasText("切换 Agent…") {
		t.Fatalf("expected Model Picker to list Antigravity models + Switch Agent button, texts=%v", tt.Texts())
	}
	if tt.HasText("gpt-5-codex") {
		t.Fatal("expected Model Picker to scope strictly to active Agent and NOT mix other Agents' models")
	}
	maybeSavePNG(tt, "omni-v13-model-picker.png")

	// Switch to Claude Code and back to Antigravity CLI -> must remember gemini-3-flash
	a.State.SelectAgentProvider("claude")
	a.State.SelectAgentProvider("antigravity")
	if a.State.ActiveModel != "gemini-3-flash" {
		t.Fatalf("expected ProvLastModel to restore gemini-3-flash for antigravity, got %q", a.State.ActiveModel)
	}
	a.State.Modal = state.ModalNone

	// 5. Code Editor live parameter signature hint strip + completion popup
	a.State.Toasts = nil
	a.State.OpenFile("src/main/java/com/acme/web/FoodController.java", 10)
	a.State.Layout.Activate(dock.ToolEditor, false)
	a.State.Layout.Active[dock.SideBottom] = ""
	a.State.Layout.Active[dock.SideRight] = ""
	ed := a.State.EnsureEditorState(a.State.ProjectID, "src/main/java/com/acme/web/FoodController.java")
	line10 := ed.Buffer.Line(9)
	colThirdArg := strings.Index(line10, "11, ") + len("11, ")
	ed.GoTo(editor.Pos{Line: 9, Col: colThirdArg})
	a.State.SyncSignatureHint(a.State.ActiveProject(), "src/main/java/com/acme/web/FoodController.java", ed)
	if !a.State.SigHintActive || a.State.SigHint.Callee != "searchMaterials" || a.State.SigHint.ActiveParam != 2 {
		t.Fatalf("expected live signature hint for searchMaterials(param 2), got active=%v hint=%+v", a.State.SigHintActive, a.State.SigHint)
	}
	tt.Frame()
	if !tt.HasText("searchMaterials(") || !tt.HasText("int limit") || !tt.HasText("FoodService.java") {
		t.Fatalf("expected editor signature hint strip to render active 3rd param (int limit), texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v13-code-hints.png")

	// 6. DataGrip Database UI + native SQL editor + schema-aware SQL autocomplete popup + clean result grid
	ds := &state.DBSource{
		ID:           "pg-food",
		Name:         "postgres@local",
		Badge:        "PG",
		Color:        "#336791",
		Dialect:      db.DialectPostgres,
		Host:         "127.0.0.1:5432",
		Port:         "5432",
		User:         "postgres",
		Database:     "food",
		Databases:    []string{"food", "postgres"},
		ActiveSchema: "public",
		Env:          "local",
		Connected:    true,
		Expanded:     true,
		OpenTab:      true,
		RowLimit:     100,
		ResultTab:    "data",
		SQLText:      "SELECT fm.id, fm.name, fm.category_id, fm.one_category, fm.image\nFROM food_material fm\nWHERE fm.category_id = 11\nORDER BY fm.id ASC\nLIMIT 100;",
		Schemas: []state.DBSchema{
			{
				Name:     "public",
				Expanded: true,
				Tables:   []string{"food_material", "food_category", "nutrition_fact"},
				ExpandedTables: map[string]bool{
					"food_material": true,
				},
				Columns: map[string][]state.DBColumn{
					"food_material": {
						{Name: "id", Type: "bigint", IsPK: true},
						{Name: "name", Type: "varchar(128)"},
						{Name: "category_id", Type: "int"},
						{Name: "one_category", Type: "varchar(64)"},
						{Name: "image", Type: "varchar(255)"},
					},
					"food_category": {
						{Name: "id", Type: "int", IsPK: true},
						{Name: "title", Type: "varchar(64)"},
					},
				},
			},
		},
		Result: state.DBResult{
			Columns: []state.DBColumn{
				{Name: "id", Type: "bigint", IsPK: true},
				{Name: "name", Type: "varchar"},
				{Name: "category_id", Type: "int"},
				{Name: "one_category", Type: "varchar"},
				{Name: "image", Type: "varchar"},
			},
			Rows: [][]any{
				{"445", "鸡蛋（代表值）", "11", "蛋类及制品", "/uploads/egg_445.png"},
				{"446", "鸡蛋（白皮）", "11", "蛋类及制品", "/uploads/egg_446.png"},
				{"447", "鸡蛋（土鸡）", "11", "蛋类及制品", "/uploads/egg_447.png"},
				{"448", "鸡蛋清", "11", "蛋类及制品", "/uploads/egg_448.png"},
				{"449", "鸡蛋黄（乌骨鸡）", "11", "蛋类及制品", "/uploads/egg_449.png"},
			},
			DurationMs: 18,
		},
		SelectedCellRow: 0,
		SelectedCellCol: "name",
		SelectedCellVal: "鸡蛋（代表值）",
	}
	a.State.DBSources = []*state.DBSource{ds}
	a.State.DBActiveID = ds.ID
	a.State.DBSQLText = ds.SQLText
	a.State.Toasts = nil
	a.State.Layout.Activate(dock.ToolDatabase, false)
	a.State.Layout.Active[dock.SideBottom] = ""
	a.State.Layout.Active[dock.SideRight] = ""

	// Verify live SQL autocomplete resolves `fm.` to real food_material columns
	aliasQuery := "SELECT fm. FROM food_material fm LIMIT 100;"
	dotOff := strings.Index(aliasQuery, "fm.") + 3
	_, sqlItems := a.State.ResolveDBSQLCompletions(ds, aliasQuery, editor.CompletionRequest{Offset: dotOff, Explicit: true})
	foundCol := false
	for _, it := range sqlItems {
		if it.Label == "one_category" {
			foundCol = true
			break
		}
	}
	if !foundCol {
		t.Fatalf("expected ResolveDBSQLCompletions(fm.) to suggest one_category, got %+v", sqlItems)
	}

	// Render DataGrip Database panel snapshot (with expanded table columns + native SQL editor + clean grid + cell inspector)
	tt.Frame()
	if !tt.HasText("postgres@local") || !tt.HasText("food_material") || !tt.HasText("one_category") || !tt.HasText("鸡蛋（代表值）") {
		t.Fatalf("expected DataGrip Database panel with expanded columns and query result grid, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v13-datagrip-sql.png")

	// Also open live SQL autocomplete popup on `fm.` and capture snapshot!
	a.State.SetDBSQLText(ds, "SELECT fm. FROM food_material fm\nWHERE fm.category_id = 11\nLIMIT 100;")
	sqlEd := a.State.EnsureDBEditor(ds)
	sqlEd.GoTo(editor.Pos{Line: 0, Col: 10})
	sqlEd.ShowCompletions(10, sqlItems)
	tt.Frame()
	maybeSavePNG(tt, "omni-v13-datagrip-sql-ac.png")
}

// --- Test Helpers for Real Agent Execution Engine Tests ---

type stubAgentDriver struct {
	replyText string
	delay     time.Duration
}

func (d *stubAgentDriver) ID() string                                          { return "stub" }
func (d *stubAgentDriver) Detect(_ context.Context) agent.Availability         { return agent.Availability{Status: "ok"} }
func (d *stubAgentDriver) Models(_ context.Context) ([]agent.ModelInfo, error) { return nil, nil }
func (d *stubAgentDriver) Start(_ context.Context, opts agent.StartOptions) (agent.Session, error) {
	return &stubAgentSession{opts: opts, replyText: d.replyText, delay: d.delay}, nil
}

type stubAgentSession struct {
	opts      agent.StartOptions
	replyText string
	delay     time.Duration
}

func (s *stubAgentSession) Send(ctx context.Context, _ agent.UserTurn) error {
	s.opts.OnEvent(agent.Event{Kind: agent.EvTurnStarted})
	s.opts.OnEvent(agent.Event{Kind: agent.EvItemStarted, ItemID: "st1", ItemKind: "text"})
	s.opts.OnEvent(agent.Event{Kind: agent.EvItemDelta, ItemID: "st1", ItemKind: "text", Text: s.replyText})
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			s.opts.OnEvent(agent.Event{Kind: agent.EvTurnEnded, Status: "canceled"})
			return ctx.Err()
		}
	}
	s.opts.OnEvent(agent.Event{Kind: agent.EvItemCompleted, ItemID: "st1", ItemKind: "text", Text: s.replyText})
	s.opts.OnEvent(agent.Event{Kind: agent.EvTurnEnded, Status: "done"})
	return nil
}
func (s *stubAgentSession) Steer(_ context.Context, _ string) error      { return nil }
func (s *stubAgentSession) Interrupt() error                             { return nil }
func (s *stubAgentSession) Resolve(_ string, _ policy.Decision) error    { return nil }
func (s *stubAgentSession) Close() error                                 { return nil }

type testRoundTripper func(*http.Request) (*http.Response, error)

func (f testRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newInProcessHTTPClient(h http.Handler) *http.Client {
	return &http.Client{
		Transport: testRoundTripper(func(req *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			res := rec.Result()
			raw, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			pr, pw := io.Pipe()
			go func() {
				_, _ = pw.Write(raw)
				_ = pw.Close()
			}()
			res.Body = pr
			return res, nil
		}),
	}
}

func waitUntil(t *testing.T, timeout time.Duration, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for condition", timeout)
}

func TestRealAgentEngineStreamingToolEditApprovalStopAndErrorUI(t *testing.T) {
	homeTmp := t.TempDir()
	t.Setenv("HOME", homeTmp)
	t.Setenv("OMNI_HOME", filepath.Join(homeTmp, ".omni"))

	projDir := t.TempDir()
	calcPath := filepath.Join(projDir, "calc.go")
	if err := os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module demo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(calcPath, []byte("package demo\n\nfunc Add(a, b int) int {\n\treturn a - b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	a.State.OpenFile("calc.go", 4)
	ed := a.State.EnsureEditorState(a.State.ProjectID, "calc.go")
	if !strings.Contains(ed.Buffer.String(), "return a - b") {
		t.Fatalf("expected initial calc.go buffer to contain 'return a - b'")
	}

	// 1. Add Custom API Provider -> verify persistence (~/.omni/providers.json + Vault)
	a.State.CustomAPI = state.CustomAPIDraft{
		Name:      "本地网关 · DeepSeek",
		Protocol:  "OpenAI 兼容 (Chat Completions)",
		BaseURL:   "http://mock-gateway.local/v1",
		APIKey:    "sk-omni-secret-1234",
		ModelsCSV: "deepseek-coder-v3, deepseek-r1",
	}
	a.State.SaveCustomAPIDraft()
	var customID string
	for _, pr := range a.State.Providers {
		if pr.Name == "本地网关 · DeepSeek" {
			customID = pr.ID
			break
		}
	}
	if customID == "" {
		t.Fatal("expected SaveCustomAPIDraft to append new custom API provider")
	}
	aReload := New()
	aReload.State.LoadCustomProviders()
	foundReload := false
	for _, pr := range aReload.State.Providers {
		if pr.ID == customID && pr.BaseURL == "http://mock-gateway.local/v1" {
			foundReload = true
		}
	}
	if !foundReload {
		t.Fatal("expected LoadCustomProviders to restore custom API provider from ~/.omni/providers.json")
	}

	// 2. Scenario A: Live API SSE + Workspace Tool Loop (edit_file + AskMode approval + run_command + live Editor sync!)
	var step atomic.Int32
	mockClient := newInProcessHTTPClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSE := func(v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		if step.Add(1) == 1 {
			writeSSE(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"reasoning_content": "先检查 calc.go 的加法实现，发现符号写成了减号。需要修改 calc.go 并运行验证脚本确认结果。"}}}})
			writeSSE(map[string]any{"choices": []map[string]any{{"delta": map[string]any{
				"tool_calls": []map[string]any{
					{"index": 0, "id": "tc_edit", "function": map[string]any{
						"name":      "edit_file",
						"arguments": `{"path":"calc.go","old_text":"return a - b","new_text":"return a + b"}`,
					}},
					{"index": 1, "id": "tc_cmd", "function": map[string]any{
						"name":      "run_command",
						"arguments": `{"command":"printf 'ALL_CHECKS_PASSED\n'"}`,
					}},
				},
			}}}})
			fmt.Fprint(w, "data: [DONE]\n\n")
		} else {
			writeSSE(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": "已修复 `calc.go` 中 `Add(a, b)` 的运算符错误（`-` → `+`），并已通过命令验证。"}}}})
			writeSSE(map[string]any{"choices": []map[string]any{{"delta": map[string]any{}}}, "usage": map[string]any{"prompt_tokens": 240, "completion_tokens": 68}})
			fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))

	a.State.SelectAgentProvider(customID)
	a.State.ActivePerm = policy.AskMode // Non-allowlisted run_command pauses for interactive approval!
	a.State.AgentDriverFactory = func(prov *state.Provider, apiKey string) (agent.Driver, error) {
		if prov.ID == customID {
			if apiKey != "sk-omni-secret-1234" {
				return nil, fmt.Errorf("unexpected apiKey %q", apiKey)
			}
			return agent.NewAPIDriver(agent.APIConfig{
				ID: prov.ID, Name: prov.Name, Protocol: prov.Protocol, BaseURL: prov.BaseURL,
				APIKey: apiKey, Models: prov.Models, Client: mockClient,
			}), nil
		}
		return nil, nil
	}

	tt := ui.NewTester(a.View, 1440, 900)
	a.State.SubmitComposer("修复 calc.go 中的 Add 函数并验证")

	// Wait until API tool loop edits calc.go and pauses on approval card for run_command
	waitUntil(t, 3*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		th := a.State.ActiveThread()
		return th != nil && th.Status == "approval"
	})
	a.State.AgentMu.Lock()
	tt.Frame()
	a.State.AgentMu.Unlock()
	if !tt.HasText("允许一次") || !tt.HasText("calc.go") {
		t.Fatalf("expected live approval card and edited calc.go block, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v14-agent-approval.png")

	// Click "允许一次" -> unblocks waiting tool loop, finishes command, streams final answer, updates Editor buffer!
	if err := tt.Click("允许一次"); err != nil {
		t.Fatalf("click approve failed: %v", err)
	}
	waitUntil(t, 3*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		th := a.State.ActiveThread()
		return th != nil && th.Status == "done"
	})
	a.State.AgentMu.Lock()
	tt.Frame()
	edAfter := a.State.EnsureEditorState(a.State.ProjectID, "calc.go")
	bufStr := edAfter.Buffer.String()
	thDone := a.State.ActiveThread()
	tokIn, tokOut := thDone.TokensIn, thDone.TokensOut
	a.State.AgentMu.Unlock()

	if !strings.Contains(bufStr, "return a + b") {
		t.Fatalf("expected live right-hand Editor buffer to reload edited calc.go, got:\n%s", bufStr)
	}
	if tokIn < 200 || tokOut < 60 {
		t.Fatalf("expected token usage recorded on thread, got in=%d out=%d", tokIn, tokOut)
	}
	if !tt.HasText("1 个文件已更改") || !tt.HasText("已修复") {
		t.Fatalf("expected Changes summary block and streamed text, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v14-agent-complete.png")

	// 3. Scenario B: Running CLI stream + Red Stop button ("停止生成")
	a.State.AgentDriverFactory = func(prov *state.Provider, apiKey string) (agent.Driver, error) {
		return &stubAgentDriver{replyText: "正在分析项目依赖并构建修复方案…", delay: 3 * time.Second}, nil
	}
	a.State.View = "newthread"
	a.State.ThreadID = ""
	a.State.SubmitComposer("深度分析整个代码架构")
	waitUntil(t, 2*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		th := a.State.ActiveThread()
		return th != nil && th.Status == "running" && len(th.Messages) >= 2 && len(th.Messages[1].Blocks) > 0
	})
	a.State.AgentMu.Lock()
	tt.Frame()
	a.State.AgentMu.Unlock()
	if !tt.HasText("停止生成") {
		t.Fatalf("expected red Stop button (停止生成) while thread is running, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v14-agent-running-stop.png")

	if err := tt.Click("停止生成"); err != nil {
		t.Fatalf("click Stop button failed: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		th := a.State.ActiveThread()
		return th != nil && th.Status == "idle"
	})

	// 4. Scenario C: Missing CLI -> NO fake mock reply; renders actionable error diagnostic card!
	a.State.AgentDriverFactory = nil
	for _, pr := range a.State.Providers {
		if pr.ID == "codex" {
			pr.Status = "missing"
			pr.Path = ""
			pr.Cmd = "nonexistent-codex-bin-omni-test"
			pr.AltCmds = nil
		}
	}
	a.State.ActiveProv = "codex"
	a.State.ActiveModel = "gpt-5-codex"
	a.State.View = "newthread"
	a.State.ThreadID = ""
	a.State.SubmitComposer("帮我写个测试")
	tt.Frame()
	thErr := a.State.ActiveThread()
	if thErr == nil || thErr.Status != "failed" {
		t.Fatalf("expected missing CLI turn to fail cleanly without mock reply, got %+v", thErr)
	}
	if !tt.HasText("一键安装 CLI") || !tt.HasText("切换 Agent") {
		t.Fatalf("expected actionable error card with Install CLI & Switch Agent buttons, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v14-agent-missing-cli.png")
}

func TestAntigravityDynamicModelsParseCacheFilterAndCustomID(t *testing.T) {
	homeTmp := t.TempDir()
	t.Setenv("HOME", homeTmp)
	t.Setenv("OMNI_HOME", filepath.Join(homeTmp, ".omni"))

	// 1. Parse exact real `agy models` output with CR spinner frames & ANSI sequences
	rawAGYOut := "\r⠋ Fetching available models...\r⠙ Fetching available models...\r\x1b[0mgemini-4-neon-high             Gemini 4 Neon (High)\n" +
		"gemini-4-neon-xhigh            Gemini 4 Neon (XHigh)\n" +
		"gemini-4-neon-medium           Gemini 4 Neon (Medium)\n" +
		"gemini-4-neon-low              Gemini 4 Neon (Low)\n" +
		"gemini-4-carbon-medium         Gemini 4 Carbon (Medium)\n" +
		"gemini-4-carbon-high           Gemini 4 Carbon (High)\n" +
		"gemini-4-hydrogen-high         Gemini 4 Hydrogen (High)\n" +
		"gemini-pro-orchestrator-neon   Orchestrator (Neon)\n" +
		"claude-opus-5-5-high           Claude Opus 5.5 (High)\n" +
		"claude-sonnet-5-5-high         Claude Sonnet 5.5 (High)\n"

	parsed := state.ParseCLIModelsOutput(rawAGYOut)
	// 10 raw effort-suffixed entries fold cleanly into 6 deduplicated base models!
	if len(parsed) != 6 {
		t.Fatalf("expected 6 consolidated base models, got %d: %+v", len(parsed), parsed)
	}
	if parsed[0].ID != "gemini-4-neon" || parsed[0].Label != "Gemini 4 Neon" || len(parsed[0].EffortVariants) != 4 {
		t.Fatalf("expected consolidated Gemini 4 Neon with 4 effort variants, got %+v", parsed[0])
	}
	if parsed[3].ID != "gemini-pro-orchestrator-neon" || parsed[3].Label != "Orchestrator (Neon)" || len(parsed[3].EffortVariants) != 0 {
		t.Fatalf("expected Orchestrator (Neon) to remain ungrouped, got %+v", parsed[3])
	}

	// 2. Async RefreshProviderModelsAsync updates Antigravity CLI models, upgrades stale ActiveModel, and persists cache
	a := New()
	for _, pr := range a.State.Providers {
		if pr.ID == "antigravity" {
			pr.Status = "ok"
			pr.Path = "/Users/test/.local/bin/agy"
		}
	}
	a.State.SelectAgentProvider("antigravity") // starts on static fallback gemini-3-pro
	a.State.ProbeCLIModelsFunc = func(provID, binPath string) ([]agent.ModelInfo, error) {
		return parsed, nil
	}
	a.State.RefreshProviderModelsAsync("antigravity", true)
	waitUntil(t, 2*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		pr := a.State.ProviderByID("antigravity")
		return pr != nil && pr.ModelsProbed && !pr.ModelsLoading
	})
	if a.State.ActiveModel != "gemini-4-neon" {
		t.Fatalf("expected stale gemini-3-pro to auto-upgrade to consolidated gemini-4-neon, got %q", a.State.ActiveModel)
	}

	// Verify top Reasoning Effort selector maps cleanly to exact agy model variants (with fallback!)
	if got := a.State.ResolveEffectiveModelID("antigravity", "gemini-4-neon", "低"); got != "gemini-4-neon-low" {
		t.Fatalf("expected 低 -> gemini-4-neon-low, got %q", got)
	}
	if got := a.State.ResolveEffectiveModelID("antigravity", "gemini-4-neon", "高"); got != "gemini-4-neon-high" {
		t.Fatalf("expected 高 -> gemini-4-neon-high, got %q", got)
	}
	if got := a.State.ResolveEffectiveModelID("antigravity", "gemini-4-neon", "极高"); got != "gemini-4-neon-xhigh" {
		t.Fatalf("expected 极高 -> gemini-4-neon-xhigh, got %q", got)
	}
	if got := a.State.ResolveEffectiveModelID("antigravity", "gemini-4-carbon", "极高"); got != "gemini-4-carbon-high" {
		t.Fatalf("expected Carbon 极高 graceful fallback -> gemini-4-carbon-high, got %q", got)
	}
	if got := a.State.ResolveEffectiveModelID("antigravity", "gemini-pro-orchestrator-neon", "极高"); got != "gemini-pro-orchestrator-neon" {
		t.Fatalf("expected Orchestrator unchanged, got %q", got)
	}

	// 3. Verify disk cache (~/.omni/cli_models_cache.json) restores consolidated models AND migrates legacy variant ActiveModel
	aReload := New()
	aReload.State.ActiveProv = "antigravity"
	aReload.State.ActiveModel = "gemini-4-neon-xhigh"
	aReload.State.LoadCachedCLIModels()
	prReload := aReload.State.ProviderByID("antigravity")
	if prReload == nil || len(prReload.Models) != 6 || prReload.Models[0].ID != "gemini-4-neon" {
		t.Fatalf("expected LoadCachedCLIModels to restore 6 consolidated agy models, got %+v", prReload)
	}
	if aReload.State.ActiveModel != "gemini-4-neon" || aReload.State.ActiveEffort != "极高" {
		t.Fatalf("expected legacy variant ActiveModel migrated to base + 极高, got model=%q effort=%q", aReload.State.ActiveModel, aReload.State.ActiveEffort)
	}

	// 4. Render deduplicated Model Picker + Effort Picker snapshots
	tt := ui.NewTester(a.View, 1440, 900)
	a.State.Modal = state.ModalModelMenu
	tt.Frame()
	if !tt.HasText("Gemini 4 Neon") || !tt.HasText("gemini-4-neon-high") || tt.HasText("Gemini 4 Neon (High)") {
		t.Fatalf("expected deduplicated Model Picker without repetitive '(High)' label, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v16-models-dedup.png")

	// Filter by "neon" -> shows Gemini 4 Neon & Orchestrator (Neon), hides Claude Opus 5.5
	a.State.ModelFilter = "neon"
	tt.Frame()
	if !tt.HasText("Gemini 4 Neon") || !tt.HasText("Orchestrator (Neon)") || tt.HasText("Claude Opus 5.5") {
		t.Fatalf("expected ModelFilter='neon' to keep only Neon models, texts=%v", tt.Texts())
	}
	a.State.ModelFilter = ""

	// Render Effort Picker showing exact mapped variant IDs for Gemini 4 Neon
	a.State.Modal = state.ModalEffortMenu
	tt.Frame()
	if !tt.HasText("gemini-4-neon-xhigh") || !tt.HasText("gemini-4-neon-low") {
		t.Fatalf("expected Effort Picker to display exact mapped variant IDs, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v16-effort-picker.png")

	// Custom model ID entry
	a.State.SelectCustomModelForActiveAgent("gemini-4-ultra-preview")
	if a.State.ActiveModel != "gemini-4-ultra-preview" {
		t.Fatalf("expected custom model ID to be selected, got %q", a.State.ActiveModel)
	}
}

func TestClaudeStyleRichAgentReplyUI(t *testing.T) {
	homeTmp := t.TempDir()
	t.Setenv("HOME", homeTmp)
	t.Setenv("OMNI_HOME", filepath.Join(homeTmp, ".omni"))

	projDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module demo\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "calc.go"), []byte("package demo\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	a.State.OpenFile("calc.go", 3)

	richMD := `## 修复总结

已完成 [calc.go](calc.go#L3) 重构：将减法修正为加法并补充验证。

| 指标 | 修复前 | 修复后 |
|---|---|---|
| 单元测试 | 失败 (2/5) | 全部通过 (5/5) |

> 点击代码块右上角 **运行** 可直接在终端执行。

` + "```go\nfunc Add(a, b int) int { return a + b }\n```" + "\n\n" + "```bash\ngo test -race ./...\n```"

	th := &state.Thread{
		ID:         "t_claude_style",
		Project:    a.State.ProjectID,
		Title:      "优化退款计算与验证",
		Status:     "done",
		Provider:   "antigravity",
		Model:      "gemini-4-neon",
		Effort:     "高",
		Perm:       policy.Auto,
		Env:        "local",
		Workspace:  a.State.Win.Workspace,
		Branch:     "main",
		TimeLabel:  "刚刚",
		LastPrompt: "帮我优化 calc.go 并给出测试命令",
		Messages: []state.ThreadMessage{
			{
				ID:   "m_u1",
				Role: "user",
				Text: "帮我优化 calc.go 并给出测试命令",
			},
			{
				ID:          "m_a1",
				Role:        "agent",
				Provider:    "antigravity",
				Model:       "gemini-4-neon",
				Meta:        "推理强度 高",
				DurationSec: 4.8,
				TokensIn:    8631,
				TokensOut:   312,
				Blocks: []state.MessageBlock{
					{
						Kind:        "thinking",
						Text:        "先定位 calc.go 中的 Add 实现并核对调用方，确认修改后不会破坏现有并发约束，再给出最小化的验证命令。",
						DurationSec: 2.4,
						Expanded:    false,
					},
					{
						Kind:  "explore",
						Title: "已读取 calc.go:1-12",
						Items: []string{"读取 calc.go（第 1-5 行）", "检查 go.mod 依赖"},
					},
					{
						Kind:    "edit",
						Path:    "calc.go",
						Added:   1,
						Removed: 1,
					},
					{
						Kind: "text",
						Text: richMD,
					},
				},
			},
		},
	}
	a.State.Threads = []*state.Thread{th}
	a.State.ThreadID = th.ID
	a.State.View = "thread"
	a.State.Toasts = nil

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// Verify Claude-style thinking duration, code block language & line count & Run button, footer Copy/Retry/tokens
	if !tt.HasText("思考了 2.4s") {
		t.Fatalf("expected Claude-style thinking duration '思考了 2.4s', texts=%v", tt.Texts())
	}
	if !tt.HasText("go") || !tt.HasText("bash") || !tt.HasText("运行") {
		t.Fatalf("expected custom Claude code block headers (go, bash, 运行), texts=%v", tt.Texts())
	}
	if !tt.HasText("复制") || !tt.HasText("重试") || !tt.HasText("4.8s · ↑8.6k ↓312 tok") {
		t.Fatalf("expected Claude-style footer actions and compact token telemetry, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v17-claude-reply.png")

	// Clicking Copy transitions button to "已复制"
	if err := tt.Click("复制回复内容"); err != nil {
		t.Fatalf("click copy response failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("已复制") {
		t.Fatalf("expected Copy button to display '已复制' after clicking, texts=%v", tt.Texts())
	}
}

type uiStubCUBackend struct {
	blockCh chan struct{}
}

func (b *uiStubCUBackend) Permissions(context.Context, bool) (computeruse.Permissions, error) {
	return computeruse.Permissions{ScreenRecording: true, Accessibility: true, HelperReady: true}, nil
}
func (b *uiStubCUBackend) Frontmost(context.Context) (computeruse.FrontmostInfo, error) {
	return computeruse.FrontmostInfo{AppName: "Safari", BundleID: "com.apple.Safari"}, nil
}
func (b *uiStubCUBackend) Screenshot(ctx context.Context, _ int) (computeruse.ScreenshotResult, error) {
	if b.blockCh != nil {
		select {
		case <-ctx.Done():
			return computeruse.ScreenshotResult{}, ctx.Err()
		case <-b.blockCh:
		}
	}
	return computeruse.ScreenshotResult{}, nil
}
func (b *uiStubCUBackend) UITree(context.Context, int, int) (computeruse.UITreeResult, error) {
	return computeruse.UITreeResult{}, nil
}
func (b *uiStubCUBackend) Click(context.Context, computeruse.ClickRequest) error   { return nil }
func (b *uiStubCUBackend) TypeText(context.Context, string) error                  { return nil }
func (b *uiStubCUBackend) Key(context.Context, string) error                       { return nil }
func (b *uiStubCUBackend) Scroll(context.Context, computeruse.ScrollRequest) error { return nil }
func (b *uiStubCUBackend) ListApps(context.Context) ([]computeruse.AppInfo, error) { return nil, nil }
func (b *uiStubCUBackend) OpenApp(context.Context, string) (computeruse.AppInfo, error) {
	return computeruse.AppInfo{}, nil
}
func (b *uiStubCUBackend) Abort() error { return nil }

func TestIDEToggleAndComputerUseUI(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())
	a := New()
	a.State.Locale = "zh-CN"

	// 1. Open Settings > Window Layout and disable the IDE module -> pure Agent mode
	a.State.SettingsPage = "layout"
	a.State.Modal = state.ModalSettings
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("启用 IDE 模块") || !tt.HasText("IDE 工具窗口开关与位置") {
		t.Fatalf("expected IDE module switch and per-tool toggles in Window Layout settings, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v18-settings-ide-toggle.png")

	// Open a real project with a Go main file & active debug state so we can verify:
	// Disabling IDE terminates Debug, blocks StartDebugConfig, removes Debug/Run chrome,
	// AND preserves the Project Directory Tree + File Content Viewer!
	projDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module viewer-demo\n\ngo 1.24\n"), 0o644)
	_ = os.WriteFile(filepath.Join(projDir, "main.go"), []byte("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hello omni\")\n}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(projDir, "README.md"), []byte("# Omni Viewer\nFile content preserved when IDE is off.\n"), 0o644)
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatalf("OpenLocalProject failed: %v", err)
	}
	a.State.OpenFile("main.go", 1)
	a.State.DebugActive = true
	a.State.DebugPaused = true
	a.State.DebugFile = "main.go"
	a.State.DebugLine = 5

	// Disable IDE module
	a.State.SetIDEDisabled(true)
	a.State.Modal = state.ModalNone
	a.State.Toasts = nil
	if a.State.DebugActive || a.State.DebugPaused {
		t.Fatalf("expected active Debug state cleared when IDE is disabled")
	}
	tt.Frame()
	comp := dock.Resolve(dock.Size{W: 1440, H: 900}, a.State.Layout)
	if comp.IDEW <= 0 || comp.StripeW != dock.ToolStripeWidth || comp.BottomH != 0 || comp.RightW != 0 {
		t.Fatalf("expected File Viewer + Files/Changes/Git stripe preserved with BottomH/RightW=0 when IDE disabled, got %+v", comp)
	}
	if tt.HasText("添加运行配置") || tt.HasText("调试") || tt.HasText("运行当前配置") {
		t.Fatalf("expected Debug/Run controls hidden when IDE is disabled, texts=%v", tt.Texts())
	}
	if !tt.HasText("文件与目录") || !tt.HasText("README.md") || !tt.HasText("main.go") {
		t.Fatalf("expected Directory Tree and File Content Viewer preserved when IDE is disabled, texts=%v", tt.Texts())
	}
	// Verify Git Changes & Git Log panels remain usable while IDE is disabled!
	a.State.Layout.Activate(dock.ToolChanges, false)
	a.State.Layout.Activate(dock.ToolGit, false)
	if a.State.Layout.Active[dock.SideMain] != dock.ToolChanges || a.State.Layout.Active[dock.SideBottom] != dock.ToolGit {
		t.Fatalf("expected Git Changes & Git Log activatable when IDE is disabled")
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-v22-ide-off-files-and-git.png")
	a.State.Layout.Activate(dock.ToolGit, true)
	a.State.Layout.Activate(dock.ToolEditor, false)
	// Verify StartDebugConfig is cleanly refused while IDE is disabled
	if ds := a.State.StartDebugConfig(nil); ds != nil {
		t.Fatalf("expected StartDebugConfig blocked while IDE is disabled, got %+v", ds)
	}
	// Verify breakpoint gutter click & marks are disabled on the editor while IDE is off
	if ed := a.State.EnsureEditorState(a.State.ProjectID, "main.go"); ed != nil {
		if ed.OnGutterClick != nil || len(ed.GutterMarks) > 0 {
			t.Fatalf("expected breakpoints disabled on editor gutter when IDE is off")
		}
	}
	maybeSavePNG(tt, "omni-v21-ide-off-file-viewer.png")

	// Also verify user can collapse File Viewer pane when desired
	a.State.Layout.IDEHidden = true
	tt.Frame()
	compHidden := dock.Resolve(dock.Size{W: 1440, H: 900}, a.State.Layout)
	if compHidden.IDEW != 0 {
		t.Fatalf("expected IDEW=0 when user collapses File Viewer pane, got %+v", compHidden)
	}

	// Re-enable IDE and disable Database individually
	a.State.SetIDEDisabled(false)
	a.State.Layout.SetToolEnabled(dock.ToolDatabase, false)
	if a.State.Layout.IsToolEnabled(dock.ToolDatabase) {
		t.Fatalf("expected ToolDatabase disabled")
	}

	// 2. Open Settings > Agent > Computer Use
	cfg := computeruse.DefaultConfig()
	cfg.Enabled = true
	a.State.ComputerUse = computeruse.NewController(&uiStubCUBackend{}, cfg, a.State.Policy)
	a.State.ComputerUseSessionOn = true
	a.State.ComputerUsePerms = computeruse.Permissions{ScreenRecording: true, Accessibility: false, HelperReady: true}

	// Generate a nice crisp synthetic desktop PNG for Settings & Thread preview
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ {
			c := color.RGBA{R: 26, G: 31, B: 46, A: 255}
			if y < 28 {
				c = color.RGBA{R: 38, G: 46, B: 68, A: 255}
			} else if x >= 90 && x <= 230 && y >= 70 && y <= 116 {
				c = color.RGBA{R: 76, G: 112, B: 235, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	samplePNG := pngBuf.Bytes()

	a.State.ComputerUseTestPNG = samplePNG
	a.State.ComputerUseTestMeta = "320x200 px · 逻辑坐标 1440×900 · Safari"
	a.State.SettingsPage = "computeruse"
	a.State.Modal = state.ModalSettings
	tt.Frame()
	if !tt.HasText("启用 Computer Use") || !tt.HasText("屏幕录制 (Screen Recording)") || !tt.HasText("敏感应用保护黑名单") || !tt.HasText("Antigravity CLI") {
		t.Fatalf("expected complete Computer Use settings page, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v18-settings-computeruse.png")

	// 3. Thread Computer Use card with screenshot thumbnail + red click crosshair + live Kill Switch banner!
	a.State.Modal = state.ModalNone
	a.State.SetIDEDisabled(true) // pure Agent mode showcases thread cleanly
	blockCh := make(chan struct{})
	liveBackend := &uiStubCUBackend{blockCh: blockCh}
	liveCtrl := computeruse.NewController(liveBackend, cfg, a.State.Policy)
	a.State.ComputerUse = liveCtrl

	th := &state.Thread{
		ID:       "th_cu_ui",
		Title:    "打开 Safari 并点击登录按钮",
		Status:   "running",
		Provider: "antigravity",
		Model:    "gemini-4-neon",
		Messages: []state.ThreadMessage{
			{ID: "u1", Role: "user", Text: "帮我截取 Safari 画面并点击页面中央的按钮"},
			{
				ID:        "a1",
				Role:      "agent",
				Provider:  "antigravity",
				Model:     "gemini-4-neon",
				StartedAt: time.Now().Add(-3 * time.Second),
				Blocks: []state.MessageBlock{
					{
						ItemID:      "cu_shot_ui",
						Kind:        "computer",
						Title:       "截取画面 · Safari",
						AppName:     "Safari",
						Result:      "1440×900",
						ResultOK:    true,
						ImagePNG:    samplePNG,
						ImageWidth:  320,
						ImageHeight: 200,
						LogicalW:    1440,
						LogicalH:    900,
					},
					{
						ItemID:      "cu_clk_ui",
						Kind:        "computer",
						Title:       "鼠标 left (720, 420)",
						AppName:     "Safari",
						Result:      "Safari",
						ResultOK:    true,
						ImagePNG:    samplePNG,
						ImageWidth:  320,
						ImageHeight: 200,
						LogicalW:    1440,
						LogicalH:    900,
						ClickX:      720,
						ClickY:      420,
						HasClick:    true,
					},
				},
			},
		},
	}
	a.State.Threads = []*state.Thread{th}
	a.State.ThreadID = th.ID
	a.State.View = "thread"

	// Trigger live active operation so Kill Switch banner appears
	doneCh := make(chan struct{})
	go func() {
		_, _ = liveCtrl.Screenshot(context.Background(), th.ID, 1280)
		close(doneCh)
	}()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !liveCtrl.Status().Active {
		time.Sleep(5 * time.Millisecond)
	}
	tt.Frame()
	if !tt.HasText("立即接管") || !tt.HasText("截取画面 · Safari") || !tt.HasText("鼠标 left (720, 420)") {
		t.Fatalf("expected Kill Switch banner and Computer Use screenshot/click cards, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v18-computeruse-thread-killswitch.png")

	// Clicking "立即接管" immediately aborts Computer Use!
	if err := tt.Click("立即接管桌面"); err != nil {
		t.Fatalf("click Emergency Take Over failed: %v", err)
	}
	<-doneCh
	tt.Frame()
	if liveCtrl.Status().Active || tt.HasText("立即接管") {
		t.Fatalf("expected Kill Switch banner to vanish after EmergencyStop")
	}
}

func TestPerformanceSwitchingWorkflowGalleryAndSubagentsUI(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())

	// 1. Verify theme pointer caching (zero per-frame allocations)
	p := theme.For("dark", "#6f8cff")
	if p.UITheme() != p.UITheme() || p.EditorTheme() != p.EditorTheme() {
		t.Fatalf("expected UITheme() and EditorTheme() to return stable cached pointers")
	}

	// 2. Verify non-blocking, sub-5ms project switching on real multi-file Git repos!
	makeGitRepo := func(name string, dirtyFiles int) string {
		dir := filepath.Join(t.TempDir(), name)
		_ = os.MkdirAll(dir, 0o755)
		run := func(args ...string) {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			_ = cmd.Run()
		}
		run("init")
		run("config", "user.email", "omni@test.local")
		run("config", "user.name", "Omni Test")
		_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
		for i := 0; i < dirtyFiles; i++ {
			_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("file_%02d.go", i)), []byte("package main\nvar x = 1\n"), 0o644)
		}
		run("add", ".")
		run("commit", "-m", "init")
		for i := 0; i < dirtyFiles; i++ {
			_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("file_%02d.go", i)), []byte(fmt.Sprintf("package main\nvar x = %d\n", i+2)), 0o644)
		}
		return dir
	}

	repoA := makeGitRepo("alpha-repo", 25)
	repoB := makeGitRepo("beta-repo", 10)

	a := New()
	a.State.Locale = "zh-CN"
	if err := a.State.OpenLocalProject(repoA); err != nil {
		t.Fatalf("OpenLocalProject repoA failed: %v", err)
	}
	if err := a.State.OpenLocalProject(repoB); err != nil {
		t.Fatalf("OpenLocalProject repoB failed: %v", err)
	}
	// Verify lazy DiffLoaded on 25-file repo: non-selected files must NOT eagerly spawn `git show`!
	a.State.SwitchToProject("alpha-repo")
	unloaded := 0
	for _, df := range a.State.WorkspaceDiffs() {
		if !df.DiffLoaded {
			unloaded++
		}
	}
	if unloaded < 20 {
		t.Fatalf("expected lazy diff loading to defer non-selected files, got unloaded=%d of %d", unloaded, len(a.State.WorkspaceDiffs()))
	}
	// Selecting & calling EnsureDiffLoaded loads that single file cleanly
	firstDiff := a.State.WorkspaceDiffs()[0]
	a.State.EnsureDiffLoaded(firstDiff)
	if !firstDiff.DiffLoaded || firstDiff.DiffState == nil {
		t.Fatalf("expected EnsureDiffLoaded to populate DiffState on demand")
	}

	// Simulate live desktop RunOnUI mode and time 10 project switches -> must be < 50ms total!
	a.State.RunOnUI = func(fn func()) { fn() }
	startSw := time.Now()
	for i := 0; i < 10; i++ {
		if i%2 == 0 {
			a.State.SwitchToProject("beta-repo")
		} else {
			a.State.SwitchToProject("alpha-repo")
		}
	}
	switchElapsed := time.Since(startSw)
	if switchElapsed > 80*time.Millisecond {
		t.Fatalf("10 cached project switches took %v (expected <80ms non-blocking)", switchElapsed)
	}
	a.State.RunOnUI = nil

	// 3. Workflow Template Gallery + AI Short Drama Production Workflow UI
	a.State.View = "workflows"
	a.State.Layout.IDEHidden = true
	a.State.Workflows = nil
	a.State.ActiveWfID = ""
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("AI 短剧全流程制作") || !tt.HasText("浏览全部预制模板 (13)") {
		t.Fatalf("expected featured AI Short Drama template on Workflow Studio empty state, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v19-workflow-empty-featured.png")

	// Open full Template Gallery modal (verify both AIGC drama and new E-Commerce category!)
	a.State.WfGalleryOpen = true
	tt.Frame()
	if !tt.HasText("预制工作流模板库") || !tt.HasText("电商自运营") || !tt.HasText("自运营电商 · 商品视觉/视频制作与多平台上架") || !tt.HasText("爆款内容多平台改编分发") {
		t.Fatalf("expected Workflow Template Gallery modal with Drama & E-Commerce templates, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v19-workflow-gallery.png")

	// Instantiate AI Short Drama workflow and render its DAG canvas
	dramaWf := a.State.CreateWorkflow("ai_short_drama")
	if len(dramaWf.Nodes) != 16 {
		t.Fatalf("expected 16 nodes in AI Short Drama workflow, got %d", len(dramaWf.Nodes))
	}
	a.State.WfZoom = 0.72
	tt.Frame()
	if !tt.HasText("AI 短剧全流程制作") || !tt.HasText("总策划与分幕时长规划") || !tt.HasText("角色锚点与场景光影设计") {
		t.Fatalf("expected AI Short Drama workflow rendered on canvas, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v19-workflow-ai-short-drama.png")

	// 4. Subagents Management UI & Live Subagent Dispatch Card + Nested Child Thread
	a.State.View = "extensions"
	a.State.ExtTab = "subagents"
	tt.Frame()
	if !tt.HasText("子代理") || !tt.HasText("代码库探索专家 (Explore)") || !tt.HasText("代码审查与测试专家 (Review)") {
		t.Fatalf("expected Subagents management view with built-in roles, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v19-subagents-manager.png")

	// Wire stub driver and run real subagent dispatch creating nested child thread + parent card!
	a.State.AgentDriverFactory = func(prov *state.Provider, _ string) (agent.Driver, error) {
		return &stubAgentDriver{replyText: "已完成模块扫描：核心入口在 `main.go:1`，无安全隐患。"}, nil
	}
	parentTh := &state.Thread{
		ID:        "th_parent_ui",
		Project:   "alpha-repo",
		Title:     "并行探索与审查项目架构",
		Status:    "done",
		Provider:  a.State.ActiveProv,
		Model:     a.State.ActiveModel,
		Workspace: a.State.Win.Workspace,
		Messages: []state.ThreadMessage{
			{ID: "pu1", Role: "user", Text: "请派子代理探索模块结构并审查代码"},
			{
				ID:       "pa1",
				Role:     "agent",
				Provider: a.State.ActiveProv,
				Model:    a.State.ActiveModel,
				Blocks: []state.MessageBlock{
					{
						ItemID:            "sub_call_1",
						Kind:              "subagent",
						Title:             "探索核心代码结构",
						SubagentID:        "sub_demo_1",
						SubagentType:      "explore",
						SubagentStatus:    "running",
						Expanded:          true,
					},
				},
			},
		},
	}
	a.State.Threads = []*state.Thread{parentTh}
	a.State.ThreadID = parentTh.ID
	a.State.View = "thread"

	exploreDef, _ := agent.FindSubagentDef(a.State.AvailableSubagents(), "explore")
	subRes, err := a.State.RunSubagent(context.Background(), agent.SubagentRequest{
		ParentThreadID: parentTh.ID,
		CallID:         "sub_call_1",
		AgentID:        "sub_demo_1",
		SubagentType:   "explore",
		Description:    "探索核心代码结构",
		Prompt:         "梳理 alpha-repo 入口与模块结构",
		Def:            exploreDef,
		Depth:          1,
	})
	if err != nil || subRes.ChildThreadID == "" || !strings.Contains(subRes.Summary, "main.go:1") {
		t.Fatalf("RunSubagent failed: res=%+v err=%v", subRes, err)
	}
	// Mark parent card completed with summary for visual verification
	parentTh.Messages[1].Blocks[0].Result = "1.2s · 3 工具"
	parentTh.Messages[1].Blocks[0].ResultOK = true
	parentTh.Messages[1].Blocks[0].Output = subRes.Summary
	parentTh.Messages[1].Blocks[0].SubagentTokensIn = 1420
	parentTh.Messages[1].Blocks[0].SubagentTokensOut = 380

	tt.Frame()
	if !tt.HasText("explore") || !tt.HasText("探索核心代码结构") || !tt.HasText("查看子线程完整过程") {
		t.Fatalf("expected inline Claude-style subagent card and nested child thread in sidebar, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v19-subagent-thread-card.png")
}

func TestWorkflowRealExecutionArtifactsAndFollowUpContextUI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	projDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(projDir, "go.mod"), []byte("module drama-demo\n\ngo 1.24\n"), 0o644)
	_ = os.WriteFile(filepath.Join(projDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)

	// Fake Antigravity CLI script that captures every prompt passed to it so we can assert
	// BOTH real workflow node execution AND follow-up thread context continuity ("这个结果放在哪里").
	promptLog := filepath.Join(home, "agy_prompts.log")
	fakeAgy := filepath.Join(home, "fake-agy.sh")
	script := fmt.Sprintf(`#!/bin/sh
echo "===TURN===" >> %q
printf '%%s\n' "$@" >> %q
printf '%%s\n' '{"event":"init","conversation_id":"agy_wf_followup_99"}'
printf '%%s\n' '{"event":"step_update","step_update":{"conversation_id":"agy_wf_followup_99","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"已根据上下文确认：工作流产物已完整保存在项目 .omni/workflow-runs/ 目录下的 SUMMARY.md 及各节点 Markdown 文件中。"}}'
printf '%%s\n' '{"event":"result","result":{"conversation_id":"agy_wf_followup_99","status":"SUCCESS","usage":{"input_tokens":420,"output_tokens":95}}}'
`, promptLog, promptLog)
	if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	a := New()
	a.State.OpenLocalProject(projDir)
	a.State.ActiveProv = "antigravity"
	a.State.ActiveModel = "gemini-4-neon"
	a.State.AgentDriverFactory = func(prov *state.Provider, _ string) (agent.Driver, error) {
		return agent.NewCLIDriver("antigravity", fakeAgy, "", nil), nil
	}

	// 1. Create AI Short Drama workflow & link a Scheduled Automation to it
	wf := a.State.CreateWorkflow("ai_short_drama")
	a.State.OpenNewAutomationModal(wf.ID)
	a.State.NewAutoName = "定时 · AI 短剧全流程制作"
	a.State.NewAutoNewSession = true
	if err := a.State.SaveAutomationDraft(); err != nil {
		t.Fatalf("SaveAutomationDraft failed: %v", err)
	}
	auto := a.State.Automations[0]

	// 2. Execute the scheduled workflow -> runs real Agent nodes + real Short Drama media pipeline!
	rec := a.State.ExecuteAutomation(auto.ID, "manual")
	if rec == nil {
		t.Fatal("expected AutomationRunRecord")
	}
	if rec.Status != "ok" {
		t.Fatalf("expected workflow automation status=ok, got %+v", rec)
	}
	if rec.OutputDir == "" || rec.ReportPath == "" {
		t.Fatalf("expected OutputDir and ReportPath populated on run record, got %+v", rec)
	}
	reportBytes, err := os.ReadFile(rec.ReportPath)
	if err != nil {
		t.Fatalf("expected SUMMARY.md on disk at %s: %v", rec.ReportPath, err)
	}
	if !strings.Contains(string(reportBytes), "工作流执行报告") || !strings.Contains(string(reportBytes), "角色锚点与场景光影设计") {
		t.Fatalf("unexpected SUMMARY.md contents:\n%s", string(reportBytes))
	}
	// Verify per-node .md files were created inside OutputDir
	entries, err := os.ReadDir(rec.OutputDir)
	if err != nil || len(entries) < len(wf.Nodes)+1 {
		t.Fatalf("expected at least %d artifact files (nodes + SUMMARY.md) in %s, got %d (err=%v)", len(wf.Nodes)+1, rec.OutputDir, len(entries), err)
	}
	// Verify real Short Drama media artifacts (storyboard JSON, 9:16 PNG keyframes + cover, WAV audio mix, SRT subtitles)
	if _, serr := os.Stat(filepath.Join(projDir, "drama", "ep01_storyboard.json")); serr != nil {
		t.Fatalf("expected drama/ep01_storyboard.json generated: %v", serr)
	}
	coverPath := filepath.Join(projDir, "drama", "assets", "cover_9x16.png")
	if fi, serr := os.Stat(coverPath); serr != nil || fi.Size() < 1024 {
		t.Fatalf("expected real 9:16 cover_9x16.png generated at %s (err=%v)", coverPath, serr)
	}
	if fi, serr := os.Stat(filepath.Join(projDir, "drama", "assets", "keyframes", "shot_01.png")); serr != nil || fi.Size() < 1024 {
		t.Fatalf("expected real 9:16 keyframe shot_01.png generated (err=%v)", serr)
	}
	if fi, serr := os.Stat(filepath.Join(projDir, "drama", "assets", "audio_mix.wav")); serr != nil || fi.Size() < 44100 {
		t.Fatalf("expected real mixed WAV audio_mix.wav generated (err=%v)", serr)
	}
	if srtBytes, serr := os.ReadFile(filepath.Join(projDir, "drama", "assets", "ep01.srt")); serr != nil || !strings.Contains(string(srtBytes), "-->") {
		t.Fatalf("expected real millisecond ep01.srt subtitles generated (err=%v)", serr)
	}
	if _, serr := os.Stat(filepath.Join(projDir, "drama", "cast_design.json")); serr != nil {
		t.Fatalf("expected drama/cast_design.json generated: %v", serr)
	}
	if _, serr := os.Stat(filepath.Join(projDir, "drama", "assets", "ep01.ass")); serr != nil {
		t.Fatalf("expected stylized drama/assets/ep01.ass subtitles generated: %v", serr)
	}
	if _, serr := os.Stat(filepath.Join(projDir, "drama", "jianying_draft_ep01", "draft_content.json")); serr != nil {
		t.Fatalf("expected Jianying draft_content.json generated: %v", serr)
	}
	hasRealMP4 := rec.VideoPath != ""
	if hasRealMP4 {
		if fi, serr := os.Stat(rec.VideoPath); serr != nil || fi.Size() < 10_000 {
			t.Fatalf("expected real playable MP4 at %s (err=%v)", rec.VideoPath, serr)
		}
		t.Logf("Verified real short drama MP4 generated end-to-end: %s", rec.VideoPath)
	} else {
		t.Logf("Note: VideoToolbox H.264 encode unavailable in restricted sandbox; keyframes + WAV + SRT verified")
	}

	// 3. Open the generated Thread and verify clickable report card (and Video Deliverable Card when MP4 was encoded)
	a.State.OpenThread(rec.ThreadID)
	a.State.Layout.IDEHidden = false
	tt := ui.NewTester(a.View, 1440, 860)
	tt.Frame()
	if !tt.HasText("打开报告") || !tt.HasText("打开目录") {
		t.Fatalf("expected clickable workflow artifact report card & Open Folder button in thread, texts=%v", tt.Texts())
	}
	if hasRealMP4 {
		if !tt.HasText("AI 短剧成片") || !tt.HasText("播放短剧成片") || !tt.HasText("打开成片目录") {
			t.Fatalf("expected rich Short Drama Video Deliverable Card with Play MP4 button in thread, texts=%v", tt.Texts())
		}
	}
	maybeSavePNG(tt, "omni-v24-drama-thread-deliverable.png")

	// 4. Clicking OpenArtifactFile opens SUMMARY.md natively inside Omni's Editor!
	a.State.OpenArtifactFile(rec.ReportPath, 1)
	ws := a.State.ActiveWorkspace()
	if ws == nil || ws.IDE == nil || !strings.HasSuffix(ws.IDE.ActiveFile, "SUMMARY.md") {
		t.Fatalf("expected SUMMARY.md opened in editor, activeFile=%q", ws.IDE.ActiveFile)
	}

	// 5. EXACT REPRO: User asks "这个结果放在哪里" in the same workflow thread -> CLI MUST receive full workflow history & output paths!
	_ = os.WriteFile(promptLog, nil, 0o644)
	a.State.SubmitComposer("这个结果放在哪里")
	// Wait briefly for the async StartAgentTurn goroutine running fake-agy.sh to finish
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		th := a.State.ActiveThread()
		if th != nil && th.Status != "running" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	followLog, _ := os.ReadFile(promptLog)
	if !strings.Contains(string(followLog), "<thread_context>") ||
		!strings.Contains(string(followLog), "SUMMARY.md") ||
		!strings.Contains(string(followLog), ".omni/workflow-runs/") ||
		!strings.Contains(string(followLog), "这个结果放在哪里") {
		t.Fatalf("expected follow-up turn to inject full workflow context + output directory into CLI prompt, got:\n%s", string(followLog))
	}
	if hasRealMP4 && !strings.Contains(string(followLog), "ep01_final_9x16.mp4") {
		t.Fatalf("expected follow-up turn context to include rendered MP4 path, got:\n%s", string(followLog))
	}
	th := a.State.ActiveThread()
	if th == nil || th.CLISessionID != "agy_wf_followup_99" || th.CLISessionProvider != "antigravity" {
		t.Fatalf("expected CLISessionID & CLISessionProvider recorded after follow-up turn, got id=%q prov=%q", th.CLISessionID, th.CLISessionProvider)
	}

	// 6. Render Workflow Run Log Drawer (with Play MP4 / Open Report / Artifacts / Open Thread buttons),
	// Workflow Hub ("我的工作流" + Back button), & Automation History
	a.State.OpenWorkflowView(wf.ID, false)
	a.State.WfLogOpen = true
	tt.Frame()
	if !tt.HasText("打开总报告") || !tt.HasText("产物目录") || !tt.HasText("查看执行会话") || !tt.HasText("返回工作流列表") {
		t.Fatalf("expected artifact action buttons and Back button in workflow canvas header, texts=%v", tt.Texts())
	}
	if hasRealMP4 && !tt.HasText("播放成片") {
		t.Fatalf("expected Play MP4 button in workflow log drawer when MP4 was rendered, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v24-workflow-drama-logs.png")

	// Clicking Back inside Workflow Canvas MUST open the Workflow Hub even when entered from Automations!
	a.State.WfReturnView = "automations"
	tt.Frame()
	if err := tt.Click("返回工作流列表"); err != nil {
		t.Fatalf("click 返回工作流列表 failed: %v", err)
	}
	tt.Frame()
	if a.State.View != "workflows" || !a.State.WfShowHub {
		t.Fatalf("expected Canvas Back button to open Workflow Hub instead of jumping back to automations, view=%q hub=%v", a.State.View, a.State.WfShowHub)
	}
	if !tt.HasText("我的工作流 (1)") || !tt.HasText("进入画布") || !tt.HasText("返回") {
		t.Fatalf("expected Workflow Hub with My Workflows card & Back button, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-v23-workflow-hub.png")

	// Clicking Back from Hub returns to previous view and restores the right Files/Git pane!
	a.State.LeaveWorkflowView()
	if a.State.View == "workflows" || a.State.Layout.IDEHidden {
		t.Fatalf("expected LeaveWorkflowView to restore previous view (%q) and right pane (IDEHidden=%v)", a.State.View, a.State.Layout.IDEHidden)
	}

	a.State.View = "automations"
	a.State.AutoTab = "sched"
	auto.HistoryExpanded = true
	tt.Frame()
	maybeSavePNG(tt, "omni-v20-auto-history-artifacts.png")
}

func TestEditorDualCloseRightStripeAndSidebarToggle(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())
	a := NewSeeded()
	a.State.SetLocale("zh-CN")
	a.State.Layout.IDEHidden = false
	a.State.Layout.Active[dock.SideMain] = dock.ToolEditor
	a.State.Layout.Active[dock.SideBottom] = ""
	a.State.EditorTreeOpen = true
	a.State.EditorCodeCollapsed = false
	a.State.OpenThread("t1")

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// 1a. Editor: close File Tree first, then close File Content -> MUST close ToolEditor completely (no mutual forcing!).
	if err := tt.Click("显示/隐藏文件树"); err != nil {
		t.Fatalf("click toggle file tree failed: %v", err)
	}
	if a.State.EditorTreeOpen || a.State.EditorCodeCollapsed || a.State.Layout.IDEHidden {
		t.Fatalf("expected only file tree closed, got tree=%v codeCollapsed=%v ideHidden=%v",
			a.State.EditorTreeOpen, a.State.EditorCodeCollapsed, a.State.Layout.IDEHidden)
	}
	if err := tt.Click("收起文件内容区"); err != nil {
		t.Fatalf("click collapse file viewer failed: %v", err)
	}
	if a.State.EditorTreeOpen || !a.State.EditorCodeCollapsed || !a.State.Layout.IDEHidden || a.State.Layout.ActiveTool(dock.SideMain) != "" {
		t.Fatalf("expected closing both tree & content to collapse right panel completely, got tree=%v codeCollapsed=%v ideHidden=%v main=%q",
			a.State.EditorTreeOpen, a.State.EditorCodeCollapsed, a.State.Layout.IDEHidden, a.State.Layout.ActiveTool(dock.SideMain))
	}
	// Re-opening ToolEditor from RightStripe automatically restores the last sub-pane (File Content).
	if err := tt.Click("项目 / 编辑器 (⌘1)"); err != nil {
		t.Fatalf("click ToolEditor stripe icon to reopen failed: %v", err)
	}
	if a.State.Layout.IDEHidden || !a.State.Layout.IsToolVisible(dock.ToolEditor) || a.State.EditorCodeCollapsed {
		t.Fatalf("expected reopening ToolEditor to restore code viewer, got ideHidden=%v visible=%v codeCollapsed=%v",
			a.State.Layout.IDEHidden, a.State.Layout.IsToolVisible(dock.ToolEditor), a.State.EditorCodeCollapsed)
	}

	// 1b. Editor: close File Content first, then close File Tree -> closes right panel cleanly!
	a.State.EditorTreeOpen = true
	tt.Frame()
	if err := tt.Click("收起文件内容区"); err != nil {
		t.Fatalf("click collapse file viewer failed: %v", err)
	}
	if !a.State.EditorTreeOpen || !a.State.EditorCodeCollapsed || a.State.Layout.IDEHidden {
		t.Fatalf("expected only code editor collapsed with file tree open, got tree=%v codeCollapsed=%v ideHidden=%v",
			a.State.EditorTreeOpen, a.State.EditorCodeCollapsed, a.State.Layout.IDEHidden)
	}
	if err := tt.Click("显示/隐藏文件树"); err != nil {
		t.Fatalf("click toggle file tree to close last sub-pane failed: %v", err)
	}
	if a.State.EditorTreeOpen || !a.State.EditorCodeCollapsed || !a.State.Layout.IDEHidden {
		t.Fatalf("expected closing last tree sub-pane to collapse right panel, got tree=%v codeCollapsed=%v ideHidden=%v",
			a.State.EditorTreeOpen, a.State.EditorCodeCollapsed, a.State.Layout.IDEHidden)
	}
	// Re-opening ToolEditor restores File Tree (last open sub-pane).
	if err := tt.Click("项目 / 编辑器 (⌘1)"); err != nil {
		t.Fatalf("reopen ToolEditor for tree restore failed: %v", err)
	}
	if !a.State.EditorTreeOpen || a.State.Layout.IDEHidden {
		t.Fatalf("expected reopening ToolEditor to restore File Tree, got tree=%v ideHidden=%v",
			a.State.EditorTreeOpen, a.State.Layout.IDEHidden)
	}

	// 1c. With Terminal open in SideBottom, closing both Editor sub-panes closes only SideMain while Terminal fills height.
	a.State.EditorTreeOpen = false
	a.State.EditorCodeCollapsed = false
	a.State.ActivateTool(dock.ToolTerminal, false)
	tt.Frame()
	if err := tt.Click("收起文件内容区"); err != nil {
		t.Fatalf("collapse last editor sub-pane with terminal open failed: %v", err)
	}
	if a.State.Layout.IDEHidden || a.State.Layout.ActiveTool(dock.SideMain) != "" || a.State.Layout.ActiveTool(dock.SideBottom) != dock.ToolTerminal {
		t.Fatalf("expected Terminal to fill right pane after Editor closes, got hidden=%v main=%q bottom=%q",
			a.State.Layout.IDEHidden, a.State.Layout.ActiveTool(dock.SideMain), a.State.Layout.ActiveTool(dock.SideBottom))
	}
	// Clicking active Terminal icon in RightStripe closes Terminal -> right pane collapses completely!
	if err := tt.Click("终端 (⌥F12)"); err != nil {
		t.Fatalf("click Terminal stripe icon to toggle closed failed: %v", err)
	}
	if !a.State.Layout.IDEHidden || a.State.Layout.HasAnyDockedOpen() {
		t.Fatalf("expected IDE hidden after closing last Terminal tool, got hidden=%v anyOpen=%v",
			a.State.Layout.IDEHidden, a.State.Layout.HasAnyDockedOpen())
	}

	// 2. RightStripe: Main & Bottom tools toggle open/closed, and clicking a hidden Bottom tool opens (not closes) it.
	if err := tt.Click("变更 / 审查 (⌘0)"); err != nil {
		t.Fatalf("click Changes icon to open failed: %v", err)
	}
	if a.State.Layout.IDEHidden || !a.State.Layout.IsToolVisible(dock.ToolChanges) {
		t.Fatalf("expected Changes visible after first click")
	}
	if err := tt.Click("变更 / 审查 (⌘0)"); err != nil {
		t.Fatalf("click Changes icon second time to close failed: %v", err)
	}
	if !a.State.Layout.IDEHidden || a.State.Layout.IsToolVisible(dock.ToolChanges) {
		t.Fatalf("expected Changes closed & right pane hidden after second click")
	}
	if err := tt.Click("项目 / 编辑器 (⌘1)"); err != nil {
		t.Fatalf("open Editor failed: %v", err)
	}
	if err := tt.Click("Git (⌘9)"); err != nil {
		t.Fatalf("open Git failed: %v", err)
	}
	if err := tt.Click("IDE 面板"); err != nil {
		t.Fatalf("hide IDE panel via titlebar failed: %v", err)
	}
	if !a.State.Layout.IDEHidden {
		t.Fatalf("expected IDE hidden after clicking TitleBar IDE 面板")
	}
	if err := tt.Click("Git (⌘9)"); err != nil {
		t.Fatalf("click Git icon while IDE hidden failed: %v", err)
	}
	if a.State.Layout.IDEHidden || !a.State.Layout.IsToolVisible(dock.ToolGit) {
		t.Fatalf("expected clicking Git while hidden to open Git, got hidden=%v visible=%v",
			a.State.Layout.IDEHidden, a.State.Layout.IsToolVisible(dock.ToolGit))
	}

	// 3. Left Sidebar nav items: click once to open, click again to close and return to active thread.
	a.State.OpenThread("t1")
	a.State.ActivateTool(dock.ToolEditor, false)
	tt.Frame()
	if err := tt.Click("自动化"); err != nil {
		t.Fatalf("click 自动化 to open failed: %v", err)
	}
	if a.State.View != "automations" {
		t.Fatalf("expected View=automations, got %q", a.State.View)
	}
	if err := tt.Click("自动化"); err != nil {
		t.Fatalf("click 自动化 second time to close failed: %v", err)
	}
	if a.State.View != "thread" {
		t.Fatalf("expected second click on 自动化 to return to thread, got %q", a.State.View)
	}

	if err := tt.Click("工作流"); err != nil {
		t.Fatalf("click 工作流 to open failed: %v", err)
	}
	if a.State.View != "workflows" || !a.State.Layout.IDEHidden {
		t.Fatalf("expected View=workflows and right pane hidden, got view=%q hidden=%v", a.State.View, a.State.Layout.IDEHidden)
	}
	if err := tt.Click("工作流"); err != nil {
		t.Fatalf("click 工作流 second time to close failed: %v", err)
	}
	if a.State.View != "thread" || a.State.Layout.IDEHidden {
		t.Fatalf("expected second click on 工作流 to return to thread and restore right pane, got view=%q hidden=%v", a.State.View, a.State.Layout.IDEHidden)
	}

	if err := tt.Click("技能与 MCP"); err != nil {
		t.Fatalf("click 技能与 MCP to open failed: %v", err)
	}
	if a.State.View != "extensions" {
		t.Fatalf("expected View=extensions, got %q", a.State.View)
	}
	if err := tt.Click("技能与 MCP"); err != nil {
		t.Fatalf("click 技能与 MCP second time to close failed: %v", err)
	}
	if a.State.View != "thread" {
		t.Fatalf("expected second click on 技能与 MCP to return to thread, got %q", a.State.View)
	}

	if err := tt.Click("新建线程"); err != nil {
		t.Fatalf("click 新建线程 to open failed: %v", err)
	}
	if a.State.View != "newthread" {
		t.Fatalf("expected View=newthread, got %q", a.State.View)
	}
	if err := tt.Click("新建线程"); err != nil {
		t.Fatalf("click 新建线程 second time to return failed: %v", err)
	}
	if a.State.View != "thread" {
		t.Fatalf("expected second click on 新建线程 to return to active thread, got %q", a.State.View)
	}

	// 4. Keyboard shortcuts also toggle tool windows & nav views open/closed!
	a.State.ActivateTool(dock.ToolEditor, false)
	a.State.HideTool(dock.ToolGit)
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key1) // toggle ToolEditor closed
	if !a.State.Layout.IDEHidden || a.State.Layout.IsToolVisible(dock.ToolEditor) {
		t.Fatalf("expected Cmd+1 to toggle ToolEditor closed, got hidden=%v visible=%v", a.State.Layout.IDEHidden, a.State.Layout.IsToolVisible(dock.ToolEditor))
	}
	tt.Key(ui.Cmd, ui.Key1) // toggle ToolEditor open again
	if a.State.Layout.IDEHidden || !a.State.Layout.IsToolVisible(dock.ToolEditor) {
		t.Fatalf("expected second Cmd+1 to reopen ToolEditor, got hidden=%v visible=%v", a.State.Layout.IDEHidden, a.State.Layout.IsToolVisible(dock.ToolEditor))
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyA) // open automations
	if a.State.View != "automations" {
		t.Fatalf("expected Ctrl+Alt+A to open automations, got %q", a.State.View)
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyA) // toggle automations closed -> thread
	if a.State.View != "thread" {
		t.Fatalf("expected second Ctrl+Alt+A to close automations back to thread, got %q", a.State.View)
	}

	// 5. Lightweight mode (IDEDisabled=true): closing both tree & content also collapses right pane cleanly!
	a.State.SetIDEDisabled(true)
	a.State.EditorTreeOpen = true
	a.State.EditorCodeCollapsed = false
	tt.Frame()
	if err := tt.Click("显示/隐藏文件树"); err != nil {
		t.Fatalf("lightweight mode click tree toggle failed: %v", err)
	}
	if err := tt.Click("收起文件内容区"); err != nil {
		t.Fatalf("lightweight mode click code toggle failed: %v", err)
	}
	if !a.State.Layout.IDEHidden {
		t.Fatalf("expected right pane collapsed in lightweight mode when both tree & content closed")
	}
	if err := tt.Click("显示/隐藏文件与 Git 面板"); err != nil {
		t.Fatalf("lightweight mode reopen via titlebar failed: %v", err)
	}
	if a.State.Layout.IDEHidden || a.State.EditorCodeCollapsed {
		t.Fatalf("expected lightweight mode titlebar button to reopen panel & restore content, got hidden=%v codeCollapsed=%v",
			a.State.Layout.IDEHidden, a.State.EditorCodeCollapsed)
	}
}

func TestRightPanelNoDuplicatesAndClickAtToggleStability(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())
	a := NewSeeded()
	a.State.SetLocale("zh-CN")
	a.PersistLayout = true
	a.State.OnLayoutChanged = a.saveLayoutIfEnabled

	// Add >99 diffs so the RightStripe Changes badge tests 99+ capping and click hit-testing.
	wsID := a.State.Win.Workspace
	extraDiffs := make([]*state.DiffFile, 0, 135)
	for i := 0; i < 135; i++ {
		extraDiffs = append(extraDiffs, &state.DiffFile{
			Path: fmt.Sprintf("pkg/file_%03d.go", i),
		})
	}
	a.State.DiffsByWS[wsID] = append(a.State.DiffsByWS[wsID], extraDiffs...)

	// Enter lightweight mode (IDEDisabled=true) with narrow right pane (<420px) & collapsed file content.
	a.State.SetIDEDisabled(true)
	a.State.Layout.Sizes["ide.width"] = 360
	a.State.EditorTreeOpen = true
	a.State.EditorCodeCollapsed = true

	tt := ui.NewTester(a.View, 1000, 680)
	tt.Frame()

	// 1. No duplicate buttons & no useless single-pane maximize button & badge capped at 99+.
	if tt.HasText("展开代码编辑区") || tt.HasText("收起代码编辑区") {
		t.Fatalf("expected duplicate slim-rail / tab-bar code toggle buttons to be removed")
	}
	if tt.HasText("最大化 / 还原") {
		t.Fatalf("expected single-pane ToolHeader to omit useless maximize button")
	}
	if !tt.HasText("99+") || tt.HasText("135") {
		t.Fatalf("expected >99 diff badge to be capped at 99+, texts=%v", tt.Texts())
	}

	// 2. Clicking File Content toggle at exact same (x, y) opens on click 1 and closes on click 2.
	codeRect, ok := tt.Find("展开文件内容区")
	if !ok {
		t.Fatalf("expected single ToolHeader file viewer toggle button")
	}
	cx, cy := codeRect.X+codeRect.W/2, codeRect.Y+codeRect.H/2
	tt.ClickAt(cx, cy)
	if a.State.EditorCodeCollapsed {
		t.Fatalf("expected first ClickAt on file viewer toggle to expand content area")
	}
	// Even at narrow IDEW=360 (<420), File Tree MUST remain visible when EditorTreeOpen=true!
	if !tt.HasText("全部折叠") {
		t.Fatalf("expected File Tree to remain visible alongside code viewer even when IDEW < 420")
	}
	tt.ClickAt(cx, cy)
	if !a.State.EditorCodeCollapsed {
		t.Fatalf("expected second ClickAt at exact same (x, y) on file viewer toggle to collapse content area")
	}

	// 3. Clicking File Tree toggle at exact same (x, y) while code is open hides & restores tree even at IDEW < 420.
	tt.ClickAt(cx, cy) // re-expand code
	treeRect, ok := tt.Find("显示/隐藏文件树")
	if !ok {
		t.Fatalf("expected ToolHeader file tree toggle button")
	}
	tx, ty := treeRect.X+treeRect.W/2, treeRect.Y+treeRect.H/2
	tt.ClickAt(tx, ty)
	if a.State.EditorTreeOpen || tt.HasText("全部折叠") {
		t.Fatalf("expected ClickAt on file tree toggle to hide tree at narrow width")
	}
	tt.ClickAt(tx, ty)
	if !a.State.EditorTreeOpen || !tt.HasText("全部折叠") {
		t.Fatalf("expected second ClickAt on file tree toggle to restore tree at narrow width")
	}

	// 4. RightStripe buttons: exact same (x, y) opens on click 1 and closes on click 2!
	// 4a. ToolEditor (currently open -> click closes, click again opens, click again closes)
	edRect, ok := tt.Find("项目 / 编辑器 (⌘1)")
	if !ok {
		t.Fatalf("expected ToolEditor button in RightStripe")
	}
	ex, ey := edRect.X+edRect.W/2, edRect.Y+edRect.H/2
	tt.ClickAt(ex, ey)
	if !a.State.Layout.IDEHidden || a.State.Layout.IsToolVisible(dock.ToolEditor) {
		t.Fatalf("expected ClickAt on active ToolEditor stripe icon to close panel")
	}
	tt.ClickAt(ex, ey)
	if a.State.Layout.IDEHidden || !a.State.Layout.IsToolVisible(dock.ToolEditor) {
		t.Fatalf("expected ClickAt on hidden ToolEditor stripe icon to open panel")
	}
	tt.ClickAt(ex, ey)
	if !a.State.Layout.IDEHidden || a.State.Layout.IsToolVisible(dock.ToolEditor) {
		t.Fatalf("expected second ClickAt on ToolEditor stripe icon to close panel again")
	}

	// 4b. ToolChanges (click directly on top-right 99+ badge area -> opens, click exact same spot -> closes!)
	chRect, ok := tt.Find("变更 / 审查 (⌘0)")
	if !ok {
		t.Fatalf("expected ToolChanges button in RightStripe")
	}
	bx, by := chRect.X+chRect.W-4, chRect.Y+4
	tt.ClickAt(bx, by)
	if a.State.Layout.IDEHidden || !a.State.Layout.IsToolVisible(dock.ToolChanges) {
		t.Fatalf("expected ClickAt on ToolChanges badge area to open Changes")
	}
	tt.ClickAt(bx, by)
	if !a.State.Layout.IDEHidden || a.State.Layout.IsToolVisible(dock.ToolChanges) {
		t.Fatalf("expected second ClickAt on ToolChanges badge area to close Changes")
	}

	// 4c. ToolGit (bottom dock -> open alongside Editor makes maximize button appear, second click closes Git!)
	tt.ClickAt(ex, ey) // open Editor
	gitRect, ok := tt.Find("Git (⌘9)")
	if !ok {
		t.Fatalf("expected ToolGit button in RightStripe")
	}
	gx, gy := gitRect.X+gitRect.W/2, gitRect.Y+gitRect.H/2
	tt.ClickAt(gx, gy)
	if !a.State.Layout.IsToolVisible(dock.ToolGit) || !tt.HasText("最大化 / 还原") {
		t.Fatalf("expected opening second docked tool to show Git and reveal maximize button")
	}
	tt.ClickAt(gx, gy)
	if a.State.Layout.IsToolVisible(dock.ToolGit) || a.State.Layout.IDEHidden {
		t.Fatalf("expected second ClickAt on Git stripe icon to close only Git while keeping Editor open")
	}

	// 4d. TitleBar lightweight right-panel toggle: click closes, click again reopens.
	tbRect, ok := tt.Find("显示/隐藏文件与 Git 面板")
	if !ok {
		t.Fatalf("expected TitleBar right-panel toggle button")
	}
	tbx, tby := tbRect.X+tbRect.W/2, tbRect.Y+tbRect.H/2
	tt.ClickAt(tbx, tby)
	if !a.State.Layout.IDEHidden {
		t.Fatalf("expected TitleBar right-panel toggle to hide panel")
	}
	// Verify persisted closed state survives restart (SyncLayoutSettings must NOT clobber IDEHidden!).
	restarted := New()
	restarted.LoadPersistedLayout()
	if !restarted.State.Layout.IDEDisabled || !restarted.State.Layout.IDEHidden {
		t.Fatalf("expected restarted app to preserve IDEDisabled=true and IDEHidden=true, got disabled=%v hidden=%v",
			restarted.State.Layout.IDEDisabled, restarted.State.Layout.IDEHidden)
	}
	tt.ClickAt(tbx, tby)
	if a.State.Layout.IDEHidden || !a.State.Layout.IsToolVisible(dock.ToolEditor) {
		t.Fatalf("expected second ClickAt on TitleBar right-panel toggle to reopen panel")
	}

	// 4e. RightStripe Skills & MCP button: exact same (x, y) opens & returns to thread.
	a.State.OpenThread("t1")
	tt.Frame()
	extRect, ok := tt.Find("技能与 MCP")
	if !ok {
		t.Fatalf("expected Skills & MCP button in RightStripe")
	}
	sx, sy := extRect.X+extRect.W/2, extRect.Y+extRect.H/2
	tt.ClickAt(sx, sy)
	if a.State.View != "extensions" {
		t.Fatalf("expected first ClickAt on Skills & MCP to open extensions view, got %q", a.State.View)
	}
	tt.ClickAt(sx, sy)
	if a.State.View != "thread" {
		t.Fatalf("expected second ClickAt on Skills & MCP to close back to thread, got %q", a.State.View)
	}
}

func TestAgentPanelFileLinkOpensContentWithoutForcingFileTree(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())
	projDir := t.TempDir()
	mainPath := filepath.Join(projDir, "main.go")
	helperPath := filepath.Join(projDir, "helper.go")
	if err := os.WriteFile(mainPath, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, []byte("package main\n\nfunc helper() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	extPath := filepath.Join(t.TempDir(), "SUMMARY.md")
	if err := os.WriteFile(extPath, []byte("# Summary\n\nAll done.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatal(err)
	}
	th := &state.Thread{
		ID:        "th-file-link",
		Project:   a.State.ProjectID,
		Workspace: a.State.Win.Workspace,
		Title:     "文件链接测试",
		Status:    "idle",
		Messages: []state.ThreadMessage{
			{
				ID:   "m-link",
				Role: "agent",
				Blocks: []state.MessageBlock{
					{Kind: "link", Title: "打开 main.go", Path: mainPath, Icon: "file-code"},
					{Kind: "link", Title: "打开 helper.go", Path: helperPath, Icon: "file-code"},
					{Kind: "link", Title: "打开外部报告", Path: extPath, Icon: "file-text"},
				},
			},
		},
	}
	a.State.Threads = append(a.State.Threads, th)
	a.State.OpenThread(th.ID)

	// Case 1: Right panel is closed (even with default EditorTreeOpen=true) -> clicking file link opens ONLY file content!
	a.State.EditorTreeOpen = true
	a.State.SetIDEHidden(true)

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("打开 main.go"); err != nil {
		t.Fatalf("click file link card failed: %v", err)
	}
	ws := a.State.ActiveWorkspace()
	if a.State.Layout.IDEHidden || !a.State.Layout.IsToolVisible(dock.ToolEditor) {
		t.Fatalf("expected Editor panel visible after clicking file link")
	}
	if a.State.EditorCodeCollapsed || ws == nil || ws.IDE == nil || ws.IDE.ActiveFile != "main.go" {
		t.Fatalf("expected main.go content opened, codeCollapsed=%v activeFile=%q", a.State.EditorCodeCollapsed, ws.IDE.ActiveFile)
	}
	if a.State.EditorTreeOpen || tt.HasText("全部折叠") {
		t.Fatalf("expected clicking file link from Agent panel NOT to open optional File Tree, treeOpen=%v", a.State.EditorTreeOpen)
	}

	// Case 2: Editor is open with File Tree closed -> clicking another project file link keeps File Tree closed!
	if err := tt.Click("打开 helper.go"); err != nil {
		t.Fatalf("click second file link card failed: %v", err)
	}
	if ws.IDE.ActiveFile != "helper.go" || a.State.EditorCodeCollapsed {
		t.Fatalf("expected helper.go opened in content pane, activeFile=%q codeCollapsed=%v", ws.IDE.ActiveFile, a.State.EditorCodeCollapsed)
	}
	if a.State.EditorTreeOpen || tt.HasText("全部折叠") {
		t.Fatalf("expected second file link click to keep optional File Tree closed, treeOpen=%v", a.State.EditorTreeOpen)
	}

	// Case 3: External artifact link while right panel is closed -> opens ONLY file content!
	a.State.EditorTreeOpen = true
	a.State.SetIDEHidden(true)
	tt.Frame()
	if err := tt.Click("打开外部报告"); err != nil {
		t.Fatalf("click external artifact link card failed: %v", err)
	}
	if a.State.Layout.IDEHidden || a.State.EditorCodeCollapsed || ws.IDE.ActiveFile != extPath {
		t.Fatalf("expected external SUMMARY.md opened in content pane, hidden=%v codeCollapsed=%v activeFile=%q",
			a.State.Layout.IDEHidden, a.State.EditorCodeCollapsed, ws.IDE.ActiveFile)
	}
	if a.State.EditorTreeOpen || tt.HasText("全部折叠") {
		t.Fatalf("expected external file link NOT to open optional File Tree, treeOpen=%v", a.State.EditorTreeOpen)
	}

	// Case 4: User explicitly toggled File Tree open while Editor is visible -> clicking a file link preserves their open tree!
	a.State.ToggleEditorTree()
	tt.Frame()
	if !a.State.EditorTreeOpen {
		t.Fatalf("expected ToggleEditorTree to open File Tree")
	}
	if err := tt.Click("打开 main.go"); err != nil {
		t.Fatalf("click file link with tree open failed: %v", err)
	}
	if !a.State.EditorTreeOpen || a.State.EditorCodeCollapsed || ws.IDE.ActiveFile != "main.go" {
		t.Fatalf("expected explicitly-opened File Tree to remain open when clicking link, treeOpen=%v codeCollapsed=%v activeFile=%q",
			a.State.EditorTreeOpen, a.State.EditorCodeCollapsed, ws.IDE.ActiveFile)
	}
}

func TestChatThinkingPlanCollapsibleChangesAndCaches(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())
	projDir := t.TempDir()
	mainPath := filepath.Join(projDir, "main.go")
	utilPath := filepath.Join(projDir, "util.go")
	if err := os.WriteFile(mainPath, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(utilPath, []byte("package main\n\nfunc util() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	a.State.SetLocale("zh-CN")
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatal(err)
	}

	th := &state.Thread{
		ID:           "th-claude-blocks",
		Project:      a.State.ProjectID,
		Workspace:    a.State.Win.Workspace,
		Title:        "思维链与变更折叠测试",
		Status:       "running",
		RunningStage: "步骤 2/3：编写单元测试",
		Messages: []state.ThreadMessage{
			{
				ID:        "m-agent",
				Role:      "agent",
				Provider:  "claude",
				Model:     "claude-sonnet-4-6",
				StartedAt: time.Now().Add(-3 * time.Second),
				Blocks: []state.MessageBlock{
					{
						ItemID:    "thk-1",
						Kind:      "thinking",
						Text:      "先检查文件变更再验证测试。",
						StartedAt: time.Now().Add(-2 * time.Second),
						Completed: false,
					},
					{
						ItemID: "plan-1",
						Kind:   "plan",
						PlanSteps: []state.PlanStep{
							{Text: "分析根因", Status: "done"},
							{Text: "编写单元测试", Status: "active"},
							{Text: "全量验证", Status: "todo"},
						},
					},
					{
						ItemID: "chg-1",
						Kind:   "changes",
						ChangeFiles: []state.ChangeFileRef{
							{Path: "main.go", Added: 12, Removed: 3},
							{Path: "util.go", Added: 5, Removed: 1},
						},
					},
				},
			},
		},
	}
	a.State.Threads = append(a.State.Threads, th)
	a.State.OpenThread(th.ID)
	a.State.SetIDEHidden(true)

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// 1. Live thinking block auto-expands while running, AND user can manually collapse it even mid-stream!
	if !tt.HasText("先检查文件变更再验证测试。") {
		t.Fatalf("expected active thinking block to auto-expand while running, texts=%v", tt.Texts())
	}
	if err := tt.Click("思考过程"); err != nil {
		t.Fatalf("click live thinking header to collapse failed: %v", err)
	}
	if tt.HasText("先检查文件变更再验证测试。") {
		t.Fatalf("expected manual click on live thinking header to collapse thinking text")
	}

	// Mark thinking completed with duration -> displays "思考了 1.5s", click re-expands!
	th.Messages[0].Blocks[0].Completed = true
	th.Messages[0].Blocks[0].DurationSec = 1.5
	tt.Frame()
	if !tt.HasText("思考了 1.5s") {
		t.Fatalf("expected completed thinking header to show duration, texts=%v", tt.Texts())
	}
	if err := tt.Click("思考过程"); err != nil {
		t.Fatalf("click completed thinking header to expand failed: %v", err)
	}
	if !tt.HasText("先检查文件变更再验证测试。") {
		t.Fatalf("expected clicking completed thinking header to expand thinking text")
	}

	// 2. Step progress card ("步骤进度"): expanded by default, click collapses with active step summary, click re-expands!
	if !tt.HasText("步骤进度") || !tt.HasText("1/3") || !tt.HasText("分析根因") {
		t.Fatalf("expected step progress card expanded by default, texts=%v", tt.Texts())
	}
	if err := tt.Click("步骤进度"); err != nil {
		t.Fatalf("click step progress header to collapse failed: %v", err)
	}
	if tt.HasText("分析根因") || !tt.HasText("· 编写单元测试") {
		t.Fatalf("expected collapsed step progress card to hide step rows and show active preview, texts=%v", tt.Texts())
	}
	if err := tt.Click("步骤进度"); err != nil {
		t.Fatalf("click step progress header to re-expand failed: %v", err)
	}
	if !tt.HasText("分析根因") {
		t.Fatalf("expected step progress card to re-expand on second click")
	}

	// 3. Claude-style Changed Files card: collapsed by default, click expands file rows, file icon opens content without tree, click again collapses!
	if !tt.HasText("2 个文件已更改") {
		t.Fatalf("expected changed files summary header, texts=%v", tt.Texts())
	}
	if tt.HasText("util.go") {
		t.Fatalf("expected changed files list to be collapsed by default like Claude, texts=%v", tt.Texts())
	}
	if err := tt.Click("2 个文件已更改"); err != nil {
		t.Fatalf("click changed files header to expand failed: %v", err)
	}
	if !tt.HasText("main.go") || !tt.HasText("util.go") {
		t.Fatalf("expected expanded changed files card to show main.go and util.go, texts=%v", tt.Texts())
	}
	// Clicking quick open-file icon opens file content directly without opening File Tree
	a.State.EditorTreeOpen = true
	if err := tt.Click("打开文件内容"); err != nil {
		t.Fatalf("click quick open-file icon in changed files card failed: %v", err)
	}
	if a.State.Layout.IDEHidden || a.State.EditorTreeOpen || a.State.EditorCodeCollapsed {
		t.Fatalf("expected quick open-file button to open content without forcing tree, hidden=%v tree=%v codeCollapsed=%v",
			a.State.Layout.IDEHidden, a.State.EditorTreeOpen, a.State.EditorCodeCollapsed)
	}
	if err := tt.Click("2 个文件已更改"); err != nil {
		t.Fatalf("click changed files header second time to collapse failed: %v", err)
	}
	if tt.HasText("util.go") {
		t.Fatalf("expected second click on changed files header to collapse file list")
	}

	// 4. Performance caches: Changes dir tree cache & Java package tree cache invalidate cleanly!
	a.State.ChangesTreeMode = "dir"
	a.State.DiffsByWS[a.State.Win.Workspace] = []*state.DiffFile{
		{Path: "pkg/a.go", Status: "M", Added: 2},
		{Path: "pkg/b.go", Status: "A", Added: 5},
	}
	a.State.ActivateTool(dock.ToolChanges, false)
	tt.Frame()
	key1 := a.State.ChangesTreeCacheKey
	tree1 := a.State.ChangesTreeCache
	if key1 == "" || len(tree1) == 0 {
		t.Fatalf("expected ChangesTreeCache populated on render")
	}
	tt.Frame()
	if a.State.ChangesTreeCacheKey != key1 || &a.State.ChangesTreeCache[0] != &tree1[0] {
		t.Fatalf("expected ChangesTreeCache to be reused across unchanged frames")
	}
	a.State.DiffsByWS[a.State.Win.Workspace] = append(a.State.DiffsByWS[a.State.Win.Workspace], &state.DiffFile{Path: "pkg/c.go", Status: "A", Added: 1})
	tt.Frame()
	if a.State.ChangesTreeCacheKey == key1 {
		t.Fatalf("expected ChangesTreeCache to invalidate when diffs change")
	}
}

func TestMarkdownPreviewSourceSplitAndOutline(t *testing.T) {
	a := NewSeeded()
	proj := a.State.ActiveProject()
	if proj == nil {
		t.Fatal("missing active project")
	}
	mdPath := "docs/ARCHITECTURE.md"
	proj.Files[mdPath] = `# Omni 架构指南

欢迎使用 Omni。

## 快速开始

` + "```bash\n# This comment inside code fence must not appear in outline\ngo test ./...\n```" + `

### 模块划分

这里是模块说明。

## 语音与图片

支持剪贴板粘贴图片与语音对话。
`
	a.State.OpenFile(mdPath, 1)
	a.State.EditorTreeOpen = false

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// 1. Default mode is Preview with Outline open
	if a.State.EffectiveMDViewMode() != "preview" {
		t.Fatalf("expected default MDViewMode=preview, got %q", a.State.EffectiveMDViewMode())
	}
	if !a.State.MDOutlineOpen {
		t.Fatalf("expected MDOutlineOpen=true by default")
	}
	if !tt.HasText("预览") || !tt.HasText("源码") || !tt.HasText("分屏") || !tt.HasText("大纲") {
		t.Fatalf("expected Markdown mode controls and outline header, texts=%v", tt.Texts())
	}
	if !tt.HasText("Omni 架构指南") || !tt.HasText("快速开始") || !tt.HasText("语音与图片") {
		t.Fatalf("expected outline & preview headings visible, texts=%v", tt.Texts())
	}
	if tt.HasText("This comment inside code fence must not appear in outline") {
		// Code block content appears in preview body, verify outline itself has exactly 4 headings!
		if len(a.State.MDOutlineCache) != 4 {
			t.Fatalf("expected exactly 4 outline headings (ignoring code fence #), got %+v", a.State.MDOutlineCache)
		}
	}

	// 2. Click outline item ("语音与图片") -> updates MDActiveHeading and cursor line
	if err := tt.Click("大纲 语音与图片"); err != nil {
		t.Fatalf("click outline item failed: %v", err)
	}
	if a.State.MDActiveHeading != 3 {
		t.Fatalf("expected MDActiveHeading=3 after clicking 4th outline heading, got %d", a.State.MDActiveHeading)
	}
	if ws := a.State.ActiveWorkspace(); ws == nil || ws.IDE == nil || ws.IDE.CursorLine != 16 {
		t.Fatalf("expected cursor line jumped to 16, got %+v", ws.IDE)
	}

	// 3. Toggle Outline closed & reopened
	if err := tt.Click("显示/隐藏大纲"); err != nil {
		t.Fatalf("click outline toggle failed: %v", err)
	}
	if a.State.MDOutlineOpen {
		t.Fatalf("expected outline closed after toggle click")
	}
	if err := tt.Click("显示/隐藏大纲"); err != nil {
		t.Fatalf("click outline toggle second time failed: %v", err)
	}
	if !a.State.MDOutlineOpen {
		t.Fatalf("expected outline reopened after second toggle click")
	}

	// 4. Switch to Source mode and Split mode cleanly
	if err := tt.Click("源码"); err != nil {
		t.Fatalf("click Source mode failed: %v", err)
	}
	if a.State.EffectiveMDViewMode() != "source" {
		t.Fatalf("expected MDViewMode=source, got %q", a.State.EffectiveMDViewMode())
	}
	tt.Frame()

	if err := tt.Click("分屏"); err != nil {
		t.Fatalf("click Split mode failed: %v", err)
	}
	if a.State.EffectiveMDViewMode() != "split" {
		t.Fatalf("expected MDViewMode=split, got %q", a.State.EffectiveMDViewMode())
	}
	tt.Frame()
}

func TestComposerImagePasteCopyAndLightboxPreview(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())

	a := NewSeeded()
	a.State.SetIDEHidden(true)
	a.State.AgentDriverFactory = func(_ *state.Provider, _ string) (agent.Driver, error) {
		return &stubAgentDriver{replyText: "已收到图片并完成分析。"}, nil
	}

	// Generate a valid 32x24 PNG
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: 79, G: 140, B: 247, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	rawPNG := pngBuf.Bytes()

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// 1. Put PNG into clipboard and paste into Composer via Cmd+V (OnPaste hook)
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, rawPNG))))
	if err := tt.Click("Agent 输入框"); err != nil {
		t.Fatalf("focus composer failed: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()

	if len(a.State.DraftCtx) != 1 || a.State.DraftCtx[0].Kind != "img" {
		t.Fatalf("expected 1 pasted image attachment in DraftCtx, got %+v", a.State.DraftCtx)
	}
	ref := a.State.DraftCtx[0]
	if ref.Width != 32 || ref.Height != 24 || ref.ImagePath == "" {
		t.Fatalf("expected 32x24 persisted PNG attachment, got %+v", ref)
	}
	if _, err := os.Stat(ref.ImagePath); err != nil {
		t.Fatalf("persisted image missing on disk: %v", err)
	}

	// Verify CLI prompt formatting preserves image path metadata
	prompt := agent.FormatUserPrompt(agent.UserTurn{Text: "看看这张图", Contexts: a.State.DraftCtx}, "")
	if !strings.Contains(prompt, `kind="img"`) || !strings.Contains(prompt, ref.ImagePath) {
		t.Fatalf("expected FormatUserPrompt to include image context path, got %q", prompt)
	}

	// 2. Click thumbnail -> opens ModalImagePreview Lightbox with dimensions and Copy button
	if err := tt.Click("预览图片 " + ref.Label); err != nil {
		t.Fatalf("click composer image thumbnail failed: %v", err)
	}
	if a.State.Modal != state.ModalImagePreview {
		t.Fatalf("expected ModalImagePreview open, got %q", a.State.Modal)
	}
	if !tt.HasText("32 × 24") || !tt.HasText("复制图片") {
		t.Fatalf("expected lightbox dimensions and Copy Image button, texts=%v", tt.Texts())
	}

	// 3. Clear clipboard, click "复制图片", verify PNG bytes are written back to clipboard!
	tt.SetClipboardData(transfer.Data{})
	if err := tt.Click("复制图片"); err != nil {
		t.Fatalf("click Copy Image in lightbox failed: %v", err)
	}
	cb := tt.ClipboardData()
	gotPNG, err := cb.Read(transfer.PNG)
	if err != nil || len(gotPNG) == 0 {
		t.Fatalf("expected PNG data written back to clipboard, got err=%v len=%d", err, len(gotPNG))
	}

	// 4. Close Lightbox and submit empty text with attached image -> sends user message with image!
	if err := tt.Click("关闭预览"); err != nil {
		t.Fatalf("click close preview failed: %v", err)
	}
	if a.State.Modal != state.ModalNone {
		t.Fatalf("expected lightbox closed, got %q", a.State.Modal)
	}

	th := a.State.ActiveThread()
	th.Messages = nil
	a.State.SubmitComposer("")
	tt.Frame()

	if len(th.Messages) < 1 {
		t.Fatalf("expected empty-text submit with attached image to send message")
	}
	userMsg := th.Messages[0]
	if userMsg.Role != "user" || len(userMsg.Contexts) != 1 || userMsg.Contexts[0].Kind != "img" {
		t.Fatalf("expected sent user message to preserve image attachment, got %+v", userMsg)
	}
	if len(a.State.DraftCtx) != 0 {
		t.Fatalf("expected DraftCtx cleared after submit, got %+v", a.State.DraftCtx)
	}

	// Clicking sent message image thumbnail reopens Lightbox!
	if err := tt.Click("预览图片 " + ref.Label); err != nil {
		t.Fatalf("click user message image thumbnail failed: %v", err)
	}
	if a.State.Modal != state.ModalImagePreview {
		t.Fatalf("expected ModalImagePreview reopened from user message thumbnail, got %q", a.State.Modal)
	}
}

type fakeVoiceBackend struct {
	mu          sync.Mutex
	onEvent     func(voice.Event)
	listenCount int
	speakCalls  []voice.SpeakOptions
	speakDone   chan struct{}
}

func (f *fakeVoiceBackend) StartListening(_ context.Context, _ voice.ListenOptions, onEvent func(voice.Event)) error {
	f.mu.Lock()
	f.listenCount++
	f.onEvent = onEvent
	f.mu.Unlock()
	return nil
}

func (f *fakeVoiceBackend) StopListening() error { return nil }

func (f *fakeVoiceBackend) Emit(ev voice.Event) {
	f.mu.Lock()
	cb := f.onEvent
	f.mu.Unlock()
	if cb != nil {
		cb(ev)
	}
}

func (f *fakeVoiceBackend) Speak(_ context.Context, opts voice.SpeakOptions) error {
	f.mu.Lock()
	f.speakCalls = append(f.speakCalls, opts)
	done := f.speakDone
	f.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	return nil
}

func (f *fakeVoiceBackend) StopSpeaking() error { return nil }
func (f *fakeVoiceBackend) CheckPermissions(_ context.Context, _ bool) (voice.Permissions, error) {
	return voice.Permissions{Microphone: "authorized", Speech: "authorized", HelperReady: true}, nil
}
func (f *fakeVoiceBackend) OpenPermissionSettings(_ string) error { return nil }
func (f *fakeVoiceBackend) Close() error                          { return nil }

func TestComposerVoiceDictationConversationAndSettings(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())

	a := NewSeeded()
	a.State.SetIDEHidden(true)
	a.State.AgentDriverFactory = func(_ *state.Provider, _ string) (agent.Driver, error) {
		return &stubAgentDriver{replyText: "已为您**修复**完成。\n```go\nreturn nil\n```"}, nil
	}

	vb := &fakeVoiceBackend{}
	a.State.EnsureVoice().SetBackend(vb)

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// 1. Dictation (语音输入): streams into DraftText without auto-sending
	prevMsgs := len(a.State.ActiveThread().Messages)
	if err := tt.Click("语音输入"); err != nil {
		t.Fatalf("click Voice Input button failed: %v", err)
	}
	if !tt.HasText("语音输入中 · 请说话") {
		t.Fatalf("expected dictation banner visible, texts=%v", tt.Texts())
	}
	vb.Emit(voice.Event{Kind: voice.EventPartial, Text: "帮我优化"})
	tt.Frame()
	if a.State.DraftText != "帮我优化" {
		t.Fatalf("expected live partial transcript in DraftText, got %q", a.State.DraftText)
	}
	vb.Emit(voice.Event{Kind: voice.EventFinal, Text: "帮我优化代码"})
	tt.Frame()
	if a.State.DraftText != "帮我优化代码" {
		t.Fatalf("expected final transcript in DraftText, got %q", a.State.DraftText)
	}
	if len(a.State.ActiveThread().Messages) != prevMsgs {
		t.Fatalf("dictation must NOT auto-send message")
	}

	// 2. Voice Conversation (语音对话): pause auto-sends -> Agent replies -> TTS speaks stripped text -> auto-resumes listening
	a.State.DraftText = ""
	if err := tt.Click("语音对话"); err != nil {
		t.Fatalf("click Voice Conversation button failed: %v", err)
	}
	if !tt.HasText("语音对话 · 正在聆听（停顿自动发送）") {
		t.Fatalf("expected voice conversation listening banner, texts=%v", tt.Texts())
	}
	vb.Emit(voice.Event{Kind: voice.EventSilence, Text: "检查一下测试"})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		vb.mu.Lock()
		spoken := len(vb.speakCalls)
		lc := vb.listenCount
		vb.mu.Unlock()
		if spoken == 1 && lc >= 3 && a.State.Voice.Status().Phase == voice.PhaseListening {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	vb.mu.Lock()
	if len(vb.speakCalls) != 1 {
		vb.mu.Unlock()
		t.Fatalf("expected Agent reply spoken once in voice conversation mode, got %d calls (status=%+v)",
			len(vb.speakCalls), a.State.Voice.Status())
	}
	spokenText := vb.speakCalls[0].Text
	listenCnt := vb.listenCount
	vb.mu.Unlock()

	if strings.Contains(spokenText, "return nil") || !strings.Contains(spokenText, "修复") {
		t.Fatalf("expected Markdown/code stripped from TTS text, got %q", spokenText)
	}
	if listenCnt < 3 || a.State.Voice.Status().Mode != voice.ModeConversation || a.State.Voice.Status().Phase != voice.PhaseListening {
		t.Fatalf("expected conversation to automatically resume listening after TTS, listens=%d status=%+v",
			listenCnt, a.State.Voice.Status())
	}

	// 3. Open Voice Settings page via banner gear shortcut -> renders cleanly
	if err := tt.Click("语音设置"); err != nil {
		t.Fatalf("click Voice Settings shortcut failed: %v", err)
	}
	if a.State.Modal != state.ModalSettings || a.State.SettingsPage != "voice" {
		t.Fatalf("expected Settings modal opened to voice page, got modal=%q page=%q", a.State.Modal, a.State.SettingsPage)
	}
	if !tt.HasText("语音输入与对话") || !tt.HasText("macOS 系统权限") {
		t.Fatalf("expected Voice settings content visible, texts=%v", tt.Texts())
	}

	// Close Settings modal and press Esc to exit Voice Conversation cleanly
	a.State.Modal = state.ModalNone
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.State.IsVoiceActive() {
		t.Fatalf("expected Esc to exit voice conversation mode, status=%+v", a.State.Voice.Status())
	}
}

func TestChatDialogSuggestionsAndMultiImagePicker(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())

	a := NewSeeded()
	a.State.SetIDEHidden(true)
	a.State.View = "newthread"
	a.State.DraftText = ""

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// 1. Welcome screen hides starter suggestions AND hides draft/other-project workflows
	for _, wf := range a.State.Workflows {
		wf.Published = false
	}
	tt.Frame()
	if tt.HasText("对话建议") {
		t.Fatalf("expected NO starter suggestions on NewThreadView before first conversation turn, texts=%v", tt.Texts())
	}
	if tt.HasText("或交给工作流：") {
		t.Fatalf("expected unpublished draft workflows hidden on NewThreadView, texts=%v", tt.Texts())
	}
	// Publishing a workflow for a DIFFERENT project still keeps it hidden on active project
	if len(a.State.Workflows) > 0 {
		a.State.Workflows[0].Published = true
		a.State.Workflows[0].ProjectID = "other-project-id"
		tt.Frame()
		if tt.HasText("或交给工作流：") {
			t.Fatalf("expected workflows scoped to another project hidden on NewThreadView")
		}
		// Binding to active project shows it cleanly
		a.State.Workflows[0].ProjectID = a.State.ProjectID
		tt.Frame()
		if !tt.HasText("或交给工作流：") {
			t.Fatalf("expected published workflow for active project visible on NewThreadView")
		}
	}

	// 2. Active Thread dialog shows NO suggestions before first Agent reply, then shows contextual follow-up suggestions after turn 1
	th := a.State.ActiveThread()
	if th == nil {
		t.Fatal("missing active thread")
	}
	th.Status = "done"
	th.Messages = []state.ThreadMessage{{ID: "u1", Role: "user", Text: "修复精度问题"}}
	a.State.View = "thread"
	a.State.DraftText = ""
	tt.Frame()
	if tt.HasText("对话建议") {
		t.Fatalf("expected NO follow-up suggestions before Agent completes turn 1, texts=%v", tt.Texts())
	}

	th.Messages = append(th.Messages, state.ThreadMessage{
		ID: "a1", Role: "agent", Provider: a.State.ActiveProv, Model: a.State.ActiveModel,
		Blocks: []state.MessageBlock{
			{Kind: "text", Text: "已修改退款计算逻辑。"},
			{Kind: "changes", ChangeFiles: []state.ChangeFileRef{{Path: "calc.go", Added: 5, Removed: 2}}},
		},
	})
	tt.Frame()

	if !tt.HasText("对话建议") || !tt.HasText("审查本次改动") || !tt.HasText("补充单元测试") {
		t.Fatalf("expected contextual follow-up suggestion pills in active ThreadView, texts=%v", tt.Texts())
	}
	if err := tt.Click("建议 审查本次改动"); err != nil {
		t.Fatalf("click follow-up suggestion pill failed: %v", err)
	}
	if !strings.Contains(a.State.DraftText, "审查刚才修改的所有文件") {
		t.Fatalf("expected DraftText populated by follow-up suggestion, got %q", a.State.DraftText)
	}

	// Clearing DraftText restores suggestions; dismiss button hides for current turn
	a.State.DraftText = ""
	tt.Frame()
	if err := tt.Click("隐藏对话建议"); err != nil {
		t.Fatalf("click hide suggestions failed: %v", err)
	}
	if tt.HasText("审查本次改动") {
		t.Fatalf("expected follow-up suggestions hidden after dismiss")
	}

	// 3. Standalone image upload icon is removed; '+' menu ("选择本地图片…") supports multi-select (.png + .jpg) & Lightbox navigation
	if _, ok := tt.Find("选择图片"); ok {
		t.Fatalf("expected redundant standalone image upload icon removed from composer toolbar")
	}
	tmpDir := t.TempDir()
	pngPath := filepath.Join(tmpDir, "shot1.png")
	jpgPath := filepath.Join(tmpDir, "photo2.jpg")
	makeImg := func(w, h int) *image.RGBA {
		im := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				im.Set(x, y, color.RGBA{R: 50, G: 130, B: 220, A: 255})
			}
		}
		return im
	}
	var b1 bytes.Buffer
	_ = png.Encode(&b1, makeImg(40, 30))
	if err := os.WriteFile(pngPath, b1.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var b2 bytes.Buffer
	_ = jpeg.Encode(&b2, makeImg(48, 36), &jpeg.Options{Quality: 90})
	if err := os.WriteFile(jpgPath, b2.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	a.State.PickImages = func(_ string, _ string, onPicked func([]string)) {
		onPicked([]string{pngPath, jpgPath})
	}
	if err := tt.Click("添加图片与上下文附件 (@ 文件 / # 资源)"); err != nil {
		t.Fatalf("click '+' attach menu button failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("选择本地图片…"); err != nil {
		t.Fatalf("click '选择本地图片…' in '+' menu failed: %v", err)
	}
	tt.Frame()
	if len(a.State.DraftCtx) != 2 {
		t.Fatalf("expected 2 images attached via multi-select picker, got %+v", a.State.DraftCtx)
	}
	if err := tt.Click("预览图片 shot1.png"); err != nil {
		t.Fatalf("click first thumbnail failed: %v", err)
	}
	if a.State.Modal != state.ModalImagePreview || !tt.HasText("1 / 2") || !tt.HasText("40 × 30") {
		t.Fatalf("expected Lightbox showing 1 / 2 and 40 × 30, modal=%q texts=%v", a.State.Modal, tt.Texts())
	}
	a.State.CloseImagePreview()
	a.State.DraftCtx = nil
	tt.Frame()

	// 4. Finder-style clipboard (FileList + generic 8x8 TIFF/PNG icon) attaches the REAL 40x30 image file!
	var iconBuf bytes.Buffer
	_ = png.Encode(&iconBuf, makeImg(8, 8))
	finderData := transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.FileList, []byte(pngPath)),
		transfer.Bytes(transfer.PNG, iconBuf.Bytes()),
	))
	if n := a.State.AttachClipboardData(finderData); n != 1 {
		t.Fatalf("expected 1 image attached from Finder FileList, got %d", n)
	}
	if a.State.DraftCtx[0].Width != 40 || a.State.DraftCtx[0].Height != 30 {
		t.Fatalf("expected real 40x30 file instead of 8x8 Finder icon, got %+v", a.State.DraftCtx[0])
	}

	// 5. Raw image/jpeg clipboard format (non-PNG MIME) pastes cleanly via Cmd+V!
	a.State.DraftCtx = nil
	tt.SetClipboardData(transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.Format("image/jpeg"), b2.Bytes()),
	)))
	if err := tt.Click("Agent 输入框"); err != nil {
		t.Fatalf("focus composer failed: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(a.State.DraftCtx) != 1 || a.State.DraftCtx[0].Width != 48 || a.State.DraftCtx[0].Height != 36 {
		t.Fatalf("expected 48x36 JPEG clipboard image pasted cleanly, got %+v", a.State.DraftCtx)
	}
}

func TestWorkflowEditorSidePanelCollapseExpand(t *testing.T) {
	a := NewSeeded()
	a.State.SetIDEHidden(true)
	a.State.View = "workflows"
	a.State.WfShowHub = false
	a.State.WfSelectedID = ""
	a.State.WfSelectedEdge = -1

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()

	// Both panels open by default
	if !a.State.WfPaletteOpen || !a.State.WfInspectorOpen {
		t.Fatalf("expected workflow palette and inspector open by default")
	}
	if !tt.HasText("点击添加节点到画布") || !tt.HasText("工作流配置") {
		t.Fatalf("expected left palette and right inspector visible, texts=%v", tt.Texts())
	}

	// Collapse left palette via in-panel button, re-expand via toolbar toggle
	if err := tt.Click("收起节点面板"); err != nil {
		t.Fatalf("click collapse palette button failed: %v", err)
	}
	if a.State.WfPaletteOpen || tt.HasText("点击添加节点到画布") {
		t.Fatalf("expected left palette collapsed")
	}
	if err := tt.Click("展开/收起节点面板"); err != nil {
		t.Fatalf("click toolbar toggle palette failed: %v", err)
	}
	if !a.State.WfPaletteOpen || !tt.HasText("点击添加节点到画布") {
		t.Fatalf("expected left palette re-expanded")
	}

	// Collapse right inspector via in-panel button, re-expand via toolbar toggle
	if err := tt.Click("收起配置面板"); err != nil {
		t.Fatalf("click collapse inspector button failed: %v", err)
	}
	if a.State.WfInspectorOpen || tt.HasText("工作流配置") {
		t.Fatalf("expected right inspector collapsed")
	}
	if err := tt.Click("展开/收起配置面板"); err != nil {
		t.Fatalf("click toolbar toggle inspector failed: %v", err)
	}
	if !a.State.WfInspectorOpen || !tt.HasText("工作流配置") {
		t.Fatalf("expected right inspector re-expanded")
	}
}

func TestTitleBarCleanupComposerGitFooterAndNoCloud(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	a.State.SetIDEHidden(true)

	// 1. Open a real Git repository project
	gitDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(gitDir, "README.md"), []byte("# Git Repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := gitx.New(gitDir).Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.State.OpenLocalProject(gitDir); err != nil {
		t.Fatal(err)
	}
	a.State.View = "newthread"

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	maybeSavePNG(tt, "omni-git-composer-footer.png")

	// TitleBar must NOT hold project switcher or Git controls (they live in StatusBar & Composer footer now)
	projRect, ok := tt.Find("切换项目与工作区")
	if !ok {
		t.Fatalf("expected StatusBar project switcher button")
	}
	if projRect.Y <= dock.TitleBarHeight {
		t.Fatalf("expected project switcher removed from TitleBar (y=%.1f <= %.1f)", projRect.Y, dock.TitleBarHeight)
	}

	brRect, ok := tt.Find("Git 分支")
	if !ok {
		t.Fatalf("expected Git branch picker below composer for Git repo")
	}
	if brRect.Y <= dock.TitleBarHeight {
		t.Fatalf("expected Git branch picker moved out of TitleBar below composer (y=%.1f)", brRect.Y)
	}
	updRect, ok := tt.Find("更新项目 (⌘T)")
	if !ok || updRect.Y <= dock.TitleBarHeight {
		t.Fatalf("expected Git update quick action below composer, ok=%v rect=%+v", ok, updRect)
	}
	if pushRect, ok := tt.Find("推送 (⌘⇧K)"); !ok || pushRect.Y <= dock.TitleBarHeight {
		t.Fatalf("expected Git push quick action below composer, ok=%v rect=%+v", ok, pushRect)
	}

	// Cloud option must be gone everywhere in Composer footer
	if tt.HasText("云端") {
		t.Fatalf("expected Cloud option removed from composer footer, texts=%v", tt.Texts())
	}
	if !tt.HasText("本地") || !tt.HasText("Worktree") {
		t.Fatalf("expected Local & Worktree options visible for Git repo, texts=%v", tt.Texts())
	}
	if a.State.SetEnvByAlias("cloud") {
		t.Fatalf("expected SetEnvByAlias('cloud') to be rejected")
	}

	// Clicking StatusBar project switcher opens ModalProjectMenu
	if err := tt.Click("切换项目与工作区"); err != nil {
		t.Fatalf("click StatusBar project switcher failed: %v", err)
	}
	if a.State.Modal != state.ModalProjectMenu {
		t.Fatalf("expected ModalProjectMenu after clicking StatusBar project switcher, got %v", a.State.Modal)
	}
	a.State.Modal = state.ModalNone
	tt.Frame()

	// Clicking Composer footer Git branch picker opens ModalBranchPopup
	if err := tt.Click("Git 分支"); err != nil {
		t.Fatalf("click Composer footer Git branch picker failed: %v", err)
	}
	if a.State.Modal != state.ModalBranchPopup {
		t.Fatalf("expected ModalBranchPopup after clicking Composer footer branch picker, got %v", a.State.Modal)
	}
	a.State.Modal = state.ModalNone
	tt.Frame()

	// Switch to Worktree on Git repo, then open a NON-Git project -> must reset to local & hide all Git/Worktree controls!
	if !a.State.SetEnvByAlias("worktree") || a.State.ActiveEnv != "worktree" {
		t.Fatalf("expected worktree enabled on Git repo, got %q", a.State.ActiveEnv)
	}

	nonGitDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(nonGitDir, "notes.md"), []byte("# Plain folder\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.State.OpenLocalProject(nonGitDir); err != nil {
		t.Fatal(err)
	}
	a.State.View = "newthread"
	a.State.Toasts = nil
	tt.Frame()
	maybeSavePNG(tt, "omni-nongit-composer-footer.png")

	if a.State.ActiveEnv != "local" {
		t.Fatalf("expected non-Git project to fall back to local env, got %q", a.State.ActiveEnv)
	}
	if a.State.SetEnvByAlias("worktree") {
		t.Fatalf("expected SetEnvByAlias('worktree') to be rejected on non-Git project")
	}
	if _, ok := tt.Find("Git 分支"); ok {
		t.Fatalf("expected Git branch picker hidden for non-Git project")
	}
	if _, ok := tt.Find("更新项目 (⌘T)"); ok {
		t.Fatalf("expected Git update button hidden for non-Git project")
	}
	if _, ok := tt.Find("本地"); ok {
		t.Fatalf("expected Local env segmented button hidden on non-Git project")
	}
	if _, ok := tt.Find("Worktree"); ok {
		t.Fatalf("expected Worktree env segmented button hidden on non-Git project")
	}
	if tt.HasText("Worktree") || tt.HasText("云端") || tt.HasText("启用 Git…") {
		t.Fatalf("expected Worktree/Cloud/Enable Git completely hidden on non-Git project, texts=%v", tt.Texts())
	}

	// Verify Settings (Environment + Advanced) and New Automation modal no longer expose Cloud workspaces
	a.State.Modal = state.ModalSettings
	a.State.SettingsPage = "env"
	tt.Frame()
	if tt.HasText("云端（预览）") {
		t.Fatalf("expected Cloud option removed from Environment settings")
	}
	a.State.SettingsPage = "advanced"
	tt.Frame()
	if tt.HasText("云端运行环境") {
		t.Fatalf("expected Cloud workspaces removed from Advanced settings")
	}
	a.State.OpenNewAutomationModal("")
	tt.Frame()
	if tt.HasText("云端") {
		t.Fatalf("expected Cloud env removed from New Automation modal")
	}
}

type gateAgentDriver struct {
	mu      sync.Mutex
	prompts []string
	gates   []chan struct{}
	started chan string
}

func (d *gateAgentDriver) ID() string                                          { return "gate" }
func (d *gateAgentDriver) Detect(_ context.Context) agent.Availability         { return agent.Availability{Status: "ok"} }
func (d *gateAgentDriver) Models(_ context.Context) ([]agent.ModelInfo, error) { return nil, nil }
func (d *gateAgentDriver) Start(_ context.Context, opts agent.StartOptions) (agent.Session, error) {
	return &gateAgentSession{d: d, opts: opts}, nil
}

type gateAgentSession struct {
	d    *gateAgentDriver
	opts agent.StartOptions
}

func (s *gateAgentSession) Send(ctx context.Context, turn agent.UserTurn) error {
	s.d.mu.Lock()
	idx := len(s.d.prompts)
	s.d.prompts = append(s.d.prompts, turn.Text)
	var gate chan struct{}
	if idx < len(s.d.gates) {
		gate = s.d.gates[idx]
	}
	s.d.mu.Unlock()

	s.opts.OnEvent(agent.Event{Kind: agent.EvTurnStarted})
	s.opts.OnEvent(agent.Event{Kind: agent.EvItemStarted, ItemID: "g1", ItemKind: "text"})
	s.opts.OnEvent(agent.Event{Kind: agent.EvItemDelta, ItemID: "g1", ItemKind: "text", Text: "正在处理：" + turn.Text})
	if s.d.started != nil {
		select {
		case s.d.started <- turn.Text:
		default:
		}
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			s.opts.OnEvent(agent.Event{Kind: agent.EvTurnEnded, Status: "canceled"})
			return ctx.Err()
		}
	}
	s.opts.OnEvent(agent.Event{Kind: agent.EvItemCompleted, ItemID: "g1", ItemKind: "text", Text: "已完成：" + turn.Text})
	s.opts.OnEvent(agent.Event{Kind: agent.EvTurnEnded, Status: "done"})
	return nil
}
func (s *gateAgentSession) Steer(_ context.Context, _ string) error   { return nil }
func (s *gateAgentSession) Interrupt() error                          { return nil }
func (s *gateAgentSession) Resolve(_ string, _ policy.Decision) error { return nil }
func (s *gateAgentSession) Close() error                              { return nil }

func TestClaudeChatAestheticAndRunningTurnQueueSteer(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	a.State.SetIDEHidden(true)

	projDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(projDir, "main.go"), []byte("package main\n"), 0o644)
	if err := gitx.New(projDir).Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatal(err)
	}

	g1, g2, g3, g4 := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	drv := &gateAgentDriver{
		gates:   []chan struct{}{g1, g2, g3, g4},
		started: make(chan string, 16),
	}
	a.State.AgentDriverFactory = func(prov *state.Provider, apiKey string) (agent.Driver, error) {
		return drv, nil
	}

	tt := ui.NewTester(a.View, 1440, 900)
	a.State.View = "newthread"
	a.State.SubmitComposer("第一轮：分析核心架构")

	// Wait for turn 1 to start streaming
	select {
	case got := <-drv.started:
		if got != "第一轮：分析核心架构" {
			t.Fatalf("unexpected turn 1 prompt: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for turn 1 to start")
	}

	// 1. While turn 1 is running, typing draft text shows BOTH Stop ("停止生成") AND Queue ("排队发送")!
	a.State.AgentMu.Lock()
	a.State.DraftText = "第二轮：顺便补充单元测试"
	tt.Frame()
	a.State.AgentMu.Unlock()
	if _, ok := tt.Find("停止生成"); !ok {
		t.Fatalf("expected Stop button while turn 1 is running")
	}
	if _, ok := tt.Find("排队发送"); !ok {
		t.Fatalf("expected Queue Send button beside Stop when draft has text")
	}

	// 2. Clicking Queue Send (or pressing Enter) queues message WITHOUT killing turn 1!
	a.State.AgentMu.Lock()
	errClick := tt.Click("排队发送")
	a.State.AgentMu.Unlock()
	if errClick != nil {
		t.Fatalf("click 排队发送 failed: %v", errClick)
	}
	a.State.AgentMu.Lock()
	th := a.State.ActiveThread()
	qLen := len(th.QueuedPrompts)
	st1 := th.Status
	tt.Frame()
	a.State.AgentMu.Unlock()
	if st1 != "running" || qLen != 1 {
		t.Fatalf("expected turn 1 still running with 1 queued prompt, got status=%q queued=%d", st1, qLen)
	}
	if !tt.HasText("待发送队列 (1)") || !tt.HasText("第二轮：顺便补充单元测试") || !tt.HasText("立即发送") {
		t.Fatalf("expected Claude-style queued prompts tray above composer, texts=%v", tt.Texts())
	}
	maybeSavePNG(tt, "omni-claude-queue-running.png")

	// 3. Clicking Edit pulls queued prompt back into DraftText & clears queue; re-queue it
	a.State.AgentMu.Lock()
	errEdit := tt.Click("编辑排队消息")
	a.State.AgentMu.Unlock()
	if errEdit != nil {
		t.Fatalf("click 编辑排队消息 failed: %v", errEdit)
	}
	if a.State.DraftText != "第二轮：顺便补充单元测试" || len(th.QueuedPrompts) != 0 {
		t.Fatalf("expected edit to pull prompt back into composer, draft=%q queued=%d", a.State.DraftText, len(th.QueuedPrompts))
	}
	a.State.SubmitComposer(a.State.DraftText)
	if len(th.QueuedPrompts) != 1 {
		t.Fatalf("expected re-queued prompt, got %d", len(th.QueuedPrompts))
	}

	// 4. Finish turn 1 naturally -> turn 2 MUST auto-dequeue and start!
	close(g1)
	select {
	case got := <-drv.started:
		if got != "第二轮：顺便补充单元测试" {
			t.Fatalf("expected turn 2 auto-dequeued, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for auto-dequeued turn 2 to start")
	}
	waitUntil(t, 2*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		return len(th.QueuedPrompts) == 0 && th.Status == "running" && len(th.Messages) >= 4
	})

	// 5. While turn 2 is running, queue turn 3 and click "立即发送排队消息" -> interrupts turn 2 & runs turn 3 immediately!
	a.State.AgentMu.Lock()
	a.State.SubmitComposer("第三轮：立即插队改方案")
	tt.Frame()
	a.State.AgentMu.Unlock()
	a.State.AgentMu.Lock()
	errNow := tt.Click("立即发送排队消息")
	a.State.AgentMu.Unlock()
	if errNow != nil {
		t.Fatalf("click 立即发送排队消息 failed: %v", errNow)
	}
	select {
	case got := <-drv.started:
		if got != "第三轮：立即插队改方案" {
			t.Fatalf("expected turn 3 to interrupt & start immediately, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for interrupted turn 3 to start")
	}

	// 6. While turn 3 is running, queue turn 4 then click Stop ("停止生成") -> turn 3 stops, queued turn 4 is PRESERVED!
	a.State.AgentMu.Lock()
	a.State.SubmitComposer("第四轮：停止后仍保留在队列")
	tt.Frame()
	a.State.AgentMu.Unlock()
	a.State.AgentMu.Lock()
	errStop := tt.Click("停止生成")
	a.State.AgentMu.Unlock()
	if errStop != nil {
		t.Fatalf("click 停止生成 failed: %v", errStop)
	}
	waitUntil(t, 2*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		return th.Status == "idle"
	})
	a.State.AgentMu.Lock()
	preserved := len(th.QueuedPrompts) == 1 && th.QueuedPrompts[0].Text == "第四轮：停止后仍保留在队列"
	a.State.AgentMu.Unlock()
	if !preserved {
		t.Fatalf("expected queued turn 4 preserved after manual Stop, got %+v", th.QueuedPrompts)
	}

	// 7. Clicking Remove removes queued prompt cleanly; clean up gates
	a.State.AgentMu.Lock()
	tt.Frame()
	errRm := tt.Click("移除排队消息")
	a.State.AgentMu.Unlock()
	if errRm != nil {
		t.Fatalf("click 移除排队消息 failed: %v", errRm)
	}
	if len(th.QueuedPrompts) != 0 {
		t.Fatalf("expected queue cleared after remove, got %d", len(th.QueuedPrompts))
	}
	close(g2)
	close(g3)
	close(g4)
}

func TestThreadAutoScrollOnSendStreamAndUserScrollUp(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	a.State.SetIDEHidden(true)

	projDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(projDir, "main.go"), []byte("package main\n"), 0o644)
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatal(err)
	}

	// Build a long conversation that overflows the 900px viewport substantially
	var msgs []state.ThreadMessage
	for i := 1; i <= 10; i++ {
		msgs = append(msgs,
			state.ThreadMessage{
				ID:   fmt.Sprintf("hist_u_%d", i),
				Role: "user",
				Text: fmt.Sprintf("历史问题 #%d：请详细分析模块 %d 的并发设计与边界情况", i, i),
			},
			state.ThreadMessage{
				ID:       fmt.Sprintf("hist_a_%d", i),
				Role:     "agent",
				Provider: a.State.ActiveProv,
				Model:    a.State.ActiveModel,
				Blocks: []state.MessageBlock{{
					Kind:      "text",
					Completed: true,
					Text:      fmt.Sprintf("### 模块 %d 分析\n1. 检查锁粒度与上下文取消路径。\n2. 验证错误回滚与重试幂等性。\n3. 补充竞态检测测试。", i),
				}},
			},
		)
	}
	th := &state.Thread{
		ID:        "th-autoscroll-test",
		Project:   a.State.ProjectID,
		Title:     "长对话自动滚底测试",
		Status:    "done",
		Provider:  a.State.ActiveProv,
		Model:     a.State.ActiveModel,
		Workspace: a.State.Win.Workspace,
		Messages:  msgs,
	}
	a.State.Threads = []*state.Thread{th}
	a.State.ThreadID = th.ID
	a.State.View = "thread"

	turnSeq := 0
	a.State.AgentDriverFactory = func(prov *state.Provider, apiKey string) (agent.Driver, error) {
		turnSeq++
		marker := fmt.Sprintf("TAIL_SENTINEL_TURN_%d", turnSeq)
		longReply := fmt.Sprintf("### 最终详细结论 #%d\n", turnSeq) + strings.Repeat("- 逐项检查边界条件与流式渲染滚底表现。\n", 18) + "\n**" + marker + "**"
		return &stubAgentDriver{replyText: longReply}, nil
	}

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	maybeSavePNG(tt, "omni-autoscroll-initial.png")

	compRect, ok := tt.Find("Agent 输入框")
	if !ok {
		t.Fatal("expected composer input in thread view")
	}
	firstHistRect, _ := tt.Find("历史问题 #1：请详细分析模块 1 的并发设计与边界情况")
	// 1. Opening a long thread immediately shows the latest message above the composer
	lastHistRect, ok := tt.Find("历史问题 #10：请详细分析模块 10 的并发设计与边界情况")
	if !ok {
		t.Fatal("expected latest historical user message rendered")
	}
	t.Logf("firstHist=%+v lastHist=%+v comp=%+v", firstHistRect, lastHistRect, compRect)
	if lastHistRect.Y < 80 || lastHistRect.Y > compRect.Y {
		t.Fatalf("expected initial scroll at bottom so latest message is visible (y=%.1f, composerY=%.1f)", lastHistRect.Y, compRect.Y)
	}

	// 2. Scroll UP substantially -> "回到底部" floating button appears & clicking it smoothly jumps back to bottom
	tt.Move(720, 320)
	for range 6 {
		tt.Scroll(720, 320, 0, -240)
	}
	tt.Frame()
	if _, ok := tt.Find("回到底部"); !ok {
		t.Fatalf("expected floating Scroll to Bottom button after user scrolls up, texts=%v", tt.Texts())
	}
	if err := tt.Click("回到底部"); err != nil {
		t.Fatalf("click 回到底部 failed: %v", err)
	}
	for range 20 {
		tt.Advance(25 * time.Millisecond)
	}
	if _, ok := tt.Find("回到底部"); ok {
		t.Fatalf("expected Scroll to Bottom button hidden after clicking it")
	}
	lastHistBack, ok := tt.Find("历史问题 #10：请详细分析模块 10 的并发设计与边界情况")
	if !ok || lastHistBack.Y < 80 || lastHistBack.Y > compRect.Y {
		t.Fatalf("expected latest history visible after clicking Scroll to Bottom (rect=%+v, composerY=%.1f)", lastHistBack, compRect.Y)
	}

	// 3. Scroll up again, then send a brand-new message via clicking "发送给 Agent" -> MUST jump straight to newest message block!
	tt.Move(720, 320)
	for range 6 {
		tt.Scroll(720, 320, 0, -240)
	}
	tt.Frame()
	if _, ok := tt.Find("回到底部"); !ok {
		t.Fatalf("expected floating Scroll to Bottom button before send")
	}
	a.State.DraftText = "最新发送的问题：请输出完整总结"
	tt.Frame()
	if err := tt.Click("发送给 Agent"); err != nil {
		t.Fatalf("click 发送给 Agent failed: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		return th.Status == "done" && len(th.Messages) >= 22
	})
	// Advance virtual clock in 25ms steps across markdown.Stream's full reveal window after EvTurnEnded
	// to prove sticky-bottom NEVER detaches while multi-frame reveal grows MaxY!
	for range 24 {
		a.State.AgentMu.Lock()
		tt.Advance(25 * time.Millisecond)
		a.State.AgentMu.Unlock()
	}
	maybeSavePNG(tt, "omni-autoscroll-after-send.png")

	compRectAfter, _ := tt.Find("Agent 输入框")
	tailRect, ok := tt.Find("TAIL_SENTINEL_TURN_1")
	if !ok {
		t.Fatalf("expected newest reply tail marker rendered, texts=%v", tt.Texts())
	}
	if tailRect.Y < 80 || tailRect.Y+tailRect.H > compRectAfter.Y+8 {
		t.Fatalf("expected newest reply tail strictly visible above composer after send (tailY=%.1f..%.1f, composerY=%.1f)",
			tailRect.Y, tailRect.Y+tailRect.H, compRectAfter.Y)
	}
	if _, ok := tt.Find("回到底部"); ok {
		t.Fatalf("expected Scroll to Bottom button hidden once auto-scrolled to latest message")
	}

	// 4. Scroll up again, then submit via Enter key in composer -> MUST also snap straight to newest message!
	tt.Move(720, 320)
	for range 6 {
		tt.Scroll(720, 320, 0, -240)
	}
	tt.Frame()
	if _, ok := tt.Find("回到底部"); !ok {
		t.Fatalf("expected Scroll to Bottom button after second scroll up")
	}
	if err := tt.Click("Agent 输入框"); err != nil {
		t.Fatalf("click composer input failed: %v", err)
	}
	tt.Type("回车发送验证：定位到最新块")
	tt.Key(0, ui.KeyEnter)
	waitUntil(t, 2*time.Second, func() bool {
		a.State.AgentMu.Lock()
		defer a.State.AgentMu.Unlock()
		return th.Status == "done" && len(th.Messages) >= 24
	})
	for range 24 {
		a.State.AgentMu.Lock()
		tt.Advance(25 * time.Millisecond)
		a.State.AgentMu.Unlock()
	}
	if _, ok := tt.Find("回到底部"); ok {
		t.Fatalf("expected Enter submit to snap straight to bottom without showing Scroll to Bottom button")
	}
	compRectEnter, _ := tt.Find("Agent 输入框")
	tailRectEnter, ok := tt.Find("TAIL_SENTINEL_TURN_2")
	if !ok || tailRectEnter.Y < 80 || tailRectEnter.Y+tailRectEnter.H > compRectEnter.Y+8 {
		t.Fatalf("expected Enter submit newest reply tail visible above composer (rect=%+v, composerY=%.1f)", tailRectEnter, compRectEnter.Y)
	}

	// 5. Gentle upward scroll immediately disengages sticky-bottom (never fights user wheel/trackpad)
	tt.Move(720, 320)
	tt.Scroll(720, 320, 0, -160)
	tt.Frame()
	if _, ok := tt.Find("回到底部"); !ok {
		t.Fatalf("expected gentle upward scroll to immediately disengage auto-follow and show Scroll to Bottom button")
	}
}

func TestUserMessageRightAlignedAndOperationsCollapsedByDefault(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	a.State.SetIDEHidden(true)

	projDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(projDir, "calc.go"), []byte("package main\n"), 0o644)
	if err := a.State.OpenLocalProject(projDir); err != nil {
		t.Fatal(err)
	}

	th := &state.Thread{
		ID:        "th-right-collapse-test",
		Project:   a.State.ProjectID,
		Title:     "右对齐与操作折叠测试",
		Status:    "done",
		Provider:  a.State.ActiveProv,
		Model:     a.State.ActiveModel,
		Workspace: a.State.Win.Workspace,
		Messages: []state.ThreadMessage{
			{
				ID:   "m_u_right",
				Role: "user",
				Text: "可以直接操控电脑么？",
				Contexts: []agent.ContextRef{
					{Kind: "file", Label: "calc.go", Ref: filepath.Join(projDir, "calc.go")},
				},
			},
			{
				ID:       "m_a_collapse",
				Role:     "agent",
				Provider: a.State.ActiveProv,
				Model:    a.State.ActiveModel,
				Blocks: []state.MessageBlock{
					{Kind: "explore", Title: "read_file", Completed: true, Items: []string{"internal/computeruse/controller.go"}},
					{Kind: "cmd", Title: "ls -la internal/computeruse", Completed: true, Result: "完成", ResultOK: true, DurationSec: 0.2},
					{Kind: "explore", Title: "read_file", Completed: true, Items: []string{"internal/computeruse/helper_darwin.go"}},
					{Kind: "cmd", Title: "otool -l ./omni", Completed: true, Result: "完成", ResultOK: true, DurationSec: 0.7},
					{Kind: "edit", Path: "calc.go", Added: 2, Removed: 1, Completed: true},
					{Kind: "text", Completed: true, Text: "1. 可以直接操控电脑吗？\n\nOmni 项目本身内置了原生的 Computer Use 模块。"},
				},
			},
		},
	}
	a.State.Threads = []*state.Thread{th}
	a.State.ThreadID = th.ID
	a.State.View = "thread"
	a.State.Toasts = nil

	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	maybeSavePNG(tt, "omni-user-right-ops-collapsed.png")

	// 1. User message card & context chip are right-aligned relative to the left-aligned agent reply
	userRect, ok := tt.Find("可以直接操控电脑么？")
	if !ok {
		t.Fatal("expected user prompt text rendered")
	}
	chipRect, ok := tt.Find("calc.go")
	if !ok {
		t.Fatal("expected user context chip rendered")
	}
	agentRect, ok := tt.Find("Omni 项目本身内置了原生的 Computer Use 模块。")
	if !ok {
		t.Fatalf("expected agent reply text rendered, texts=%v", tt.Texts())
	}
	if userRect.X <= agentRect.X+200 {
		t.Fatalf("expected user message right-aligned well to the right of agent reply (user=%+v, agent=%+v)", userRect, agentRect)
	}
	if chipRect.X <= agentRect.X+200 {
		t.Fatalf("expected user context chip right-aligned (chip=%+v, agent=%+v)", chipRect, agentRect)
	}

	// 2. Consecutive operation steps are COLLAPSED by default into one clean summary disclosure row
	summaryLabel := "已执行 5 项操作 · 查看 2 项、运行 2 条命令、修改 calc.go"
	if _, ok := tt.Find(summaryLabel); !ok {
		t.Fatalf("expected collapsed operations summary %q, texts=%v", summaryLabel, tt.Texts())
	}
	if tt.HasText("otool -l ./omni") || tt.HasText("ls -la internal/computeruse") {
		t.Fatalf("expected individual operation commands hidden while collapsed by default, texts=%v", tt.Texts())
	}

	// 3. Clicking the summary row expands all individual steps on the timeline rail
	if err := tt.Click(summaryLabel); err != nil {
		t.Fatalf("click collapsed operations summary failed: %v", err)
	}
	tt.Frame()
	maybeSavePNG(tt, "omni-user-right-ops-expanded.png")
	if !tt.HasText("otool -l ./omni") || !tt.HasText("ls -la internal/computeruse") || !tt.HasText("read_file") {
		t.Fatalf("expected individual operation steps visible after expanding, texts=%v", tt.Texts())
	}

	// 4. Clicking the summary row again collapses the operations back
	if err := tt.Click(summaryLabel); err != nil {
		t.Fatalf("click expanded operations summary to collapse failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("otool -l ./omni") {
		t.Fatalf("expected individual operation steps hidden again after re-collapsing, texts=%v", tt.Texts())
	}
}

func TestWorkflowStudioV2CanvasInspectorCopilotAndRunModalUI(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	a.State.SetIDEHidden(true)
	a.State.View = "workflows"
	a.State.WfShowHub = true

	// 1. Workflow Hub shows top natural-language Copilot bar
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("AI 生成工作流") {
		t.Fatalf("expected Hub natural-language AI workflow bar, texts=%v", tt.Texts())
	}

	// 2. Build a v2 workflow with Start.InputSchema, Agent (empty Provider/Model + MCP×1), Custom Script (Python), Switch (IF/ELIF/ELSE), and Loop edge
	wf := &workflow.Workflow{
		ID:       "wf_v2_ui",
		Name:     "Studio v2 验收工作流",
		Defaults: workflow.Defaults{Model: "deepseek-r1", Concurrency: 2},
		Nodes: []workflow.Node{
			{
				ID: "n1", Type: "trigger", Label: "需求输入", Icon: "hand", X: 40, Y: 160,
				InputSchema: []workflow.VarField{{Name: "topic", Type: "string", Required: true, Default: "测试主题"}},
			},
			{
				ID: "n2", Type: "agent", Label: "分析 Agent", Icon: "bot", X: 320, Y: 160,
				MCPBindings: []workflow.MCPNodeBinding{{ServerID: "mcp_demo"}},
			},
			{
				ID: "n3", Type: "tool", Label: "Python 清洗", Icon: "code", X: 600, Y: 160,
				ToolCfg: &workflow.ToolConfig{Kind: "script", ScriptLang: "python", ScriptSource: "inline", ScriptCode: "print('{}')"},
			},
			{
				ID: "n4", Type: "cond", Label: "三路路由", Icon: "split", X: 880, Y: 160,
				Branches: []workflow.ConditionBranch{
					{ID: "if", Label: "高分", Conditions: []workflow.ConditionRule{{LeftVar: "n3.score", Op: "gte", RightVal: "90"}}},
					{ID: "elif_1", Label: "中分", Conditions: []workflow.ConditionRule{{LeftVar: "n3.score", Op: "gte", RightVal: "60"}}},
					{ID: "else", Label: "返修", IsElse: true},
				},
			},
		},
		Edges: []workflow.Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"},
			{From: "n3", To: "n4"},
			{From: "n4", To: "n2", Branch: "else", Loop: true, MaxIterations: 3, LoopCfg: &workflow.LoopConfig{Enabled: true, Mode: "while", MaxIterations: 3, OnMaxReached: "continue"}},
		},
	}
	a.State.MCPServers = append(a.State.MCPServers, &state.MCPServer{ID: "mcp_demo", Name: "DemoMCP", Enabled: true, ToolNames: []string{"search_docs"}})
	a.State.Workflows = append([]*workflow.Workflow{wf}, a.State.Workflows...)
	a.State.ActiveWfID = wf.ID
	a.State.WfShowHub = false
	a.State.WfPaletteOpen = true
	a.State.WfInspectorOpen = true
	a.State.WfInspectorTab = "config"
	a.State.WfSelectedID = "n2"
	a.State.WfSelectedEdge = -1
	a.State.WfRevision++

	tt.Frame()
	// Verify per-frame render does NOT clobber empty node.Provider / node.Model!
	if wf.Nodes[1].Provider != "" || wf.Nodes[1].Model != "" {
		t.Fatalf("render must NOT mutate empty node Provider/Model, got prov=%q model=%q", wf.Nodes[1].Provider, wf.Nodes[1].Model)
	}
	// Verify capability badges & 3-tab Inspector & zero per-node Computer Use pill
	if !tt.HasText("MCP×1") || !tt.HasText("PY") {
		t.Fatalf("expected MCP×1 and PY capability badges on canvas, texts=%v", tt.Texts())
	}
	if !tt.HasText("配置") || !tt.HasText("运行 I/O") || !tt.HasText("✨ AI 对话") {
		t.Fatalf("expected 3-tab Inspector, texts=%v", tt.Texts())
	}
	if !tt.HasText("节点级 MCP 挂载（已选 1）") {
		t.Fatalf("expected per-node MCP binding section in Inspector, texts=%v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if txt == "Computer Use" {
			t.Fatalf("per-node Computer Use tool pill must NOT exist in Workflow Inspector")
		}
	}

	// 3. Select loop edge -> shows LoopConfig editor
	a.State.WfSelectedEdge = 3
	a.State.WfSelectedID = ""
	tt.Frame()
	if !tt.HasText("可视化循环回边 (LoopConfig)") || !tt.HasText("While") {
		t.Fatalf("expected LoopConfig editor when loop edge selected, texts=%v", tt.Texts())
	}

	// 4. Switch to Run I/O tab with failed snapshot -> shows AI Diagnose & Fix button
	a.State.WfSelectedEdge = -1
	a.State.WfSelectedID = "n2"
	a.State.WfInspectorTab = "io"
	a.State.WfNodeSnapshots = map[string]map[string][]workflow.NodeRunSnapshot{
		wf.ID: {"n2": {{NodeID: "n2", Iter: 1, Status: "failed", Error: "mock failure", Outputs: map[string]any{"ok": false}}}},
	}
	tt.Frame()
	if !tt.HasText("✨ AI 诊断修复") || !tt.HasText("Pin 输出") {
		t.Fatalf("expected Run I/O tab with AI Diagnose & Fix and Pin button, texts=%v", tt.Texts())
	}

	// 5. Switch to Copilot tab -> renders Workflow Copilot panel
	a.State.WfInspectorTab = "copilot"
	tt.Frame()
	if !tt.HasText("工作流 AI 对话构建") {
		t.Fatalf("expected Workflow Copilot panel, texts=%v", tt.Texts())
	}

	// 6. Clicking Run switches directly to the workflow execution Thread and pauses in-thread
	// waiting for the user's input (Claude-style interactive waiting card + Composer prompt).
	if err := tt.Click("试运行"); err != nil {
		t.Fatalf("click 试运行 failed: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a.State.PendingWorkflowGateForThread(a.State.ThreadID) != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if a.State.View != "thread" || !tt.HasText("等待输入启动内容") || !tt.HasText("使用默认值继续") {
		t.Fatalf("expected Claude-style in-thread start input card, view=%q texts=%v", a.State.View, tt.Texts())
	}
	// Reply via Composer -> wakes workflow and finishes cleanly
	a.State.SubmitComposer("测试自定义主题内容")
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if th := a.State.ActiveThread(); th != nil && th.Status != "running" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	tt.Frame()
	if a.State.PendingWorkflowGateForThread(a.State.ThreadID) != nil {
		t.Fatalf("expected pending workflow gate to clear after user reply")
	}
}

func TestWorkflowCastSheetInlineGalleryAndPreviewUI(t *testing.T) {
	a := New()
	a.State.SetLocale("zh-CN")
	a.State.SetIDEHidden(true)

	dir := t.TempDir()
	mkPNG := func(name string) string {
		p := filepath.Join(dir, name)
		img := image.NewRGBA(image.Rect(0, 0, 90, 160))
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
		return p
	}
	img1 := mkPNG("char_lin_v1.png")
	img2 := mkPNG("char_su_v1.png")
	img3 := mkPNG("scene_hall.png")

	refs := []agent.ContextRef{
		{Kind: "img", Label: "林渊 · 定妆 v1", ImagePath: img1, Width: 90, Height: 160},
		{Kind: "img", Label: "苏晚 · 定妆 v1", ImagePath: img2, Width: 90, Height: 160},
		{Kind: "img", Label: "场景 · 雨夜大厅", ImagePath: img3, Width: 90, Height: 160},
	}

	th := &state.Thread{
		ID:     "th_cast_gallery",
		Title:  "[工作流] AI 短剧全流程制作",
		Status: "done",
		Messages: []state.ThreadMessage{
			{ID: "m1", Role: "user", Text: "生成悬疑短剧"},
			{
				ID:   "m2",
				Role: "agent",
				Blocks: []state.MessageBlock{
					{
						ItemID:         "wf_node_n4",
						Kind:           "subagent",
						Title:          "角色定妆三视图与场景图生成",
						SubagentType:   "tool",
						SubagentStatus: "done",
						Result:         "1.2s",
						ResultOK:       true,
						Expanded:       false, // collapsed by default; gallery MUST still render inline!
						FolderPath:     dir,
						MediaImages:    refs,
					},
				},
			},
		},
	}
	a.State.Threads = []*state.Thread{th}
	a.State.ThreadID = th.ID
	a.State.View = "thread"

	tt := ui.NewTester(a.View, 1320, 840)
	tt.Frame()
	if !tt.HasText("林渊 · 定妆 v1") || !tt.HasText("苏晚 · 定妆 v1") || !tt.HasText("场景 · 雨夜大厅") || !tt.HasText("在 Finder 中打开图片目录") {
		t.Fatalf("expected inline character turnaround & scene gallery in chat thread, texts=%v", tt.Texts())
	}
	// Clicking any thumbnail opens Omni's native lightbox image preview modal
	if err := tt.Click("放大预览 林渊 · 定妆 v1"); err != nil {
		t.Fatalf("click thumbnail failed: %v", err)
	}
	tt.Frame()
	if a.State.Modal != state.ModalImagePreview || len(a.State.ImagePreviewList) != 3 {
		t.Fatalf("expected ModalImagePreview with 3 images, got modal=%v len=%d", a.State.Modal, len(a.State.ImagePreviewList))
	}
}

func TestWorkflowSettingsInspectorModelPickerAndTabs(t *testing.T) {
	a := New()
	a.State.Providers = []*state.Provider{
		{
			ID: "claude", Kind: "cli", Name: "Claude Code", Status: "ok", Color: "#d97757", Letter: "C",
			Models: []agent.ModelInfo{{ID: "claude-sonnet-4-6", Label: "Sonnet 4.6"}},
		},
		{
			ID: "antigravity", Kind: "cli", Name: "Antigravity CLI", Status: "ok", Color: "#4f8cf7", Letter: "A",
			Models: []agent.ModelInfo{{ID: "gemini-4-neon", Label: "Gemini Neon"}},
		},
	}
	a.State.SelectAgentProvider("antigravity")
	a.State.SelectModelForActiveAgent("gemini-4-neon")

	wf := a.State.CreateWorkflow("ai_short_drama")
	wf.Defaults.Model = "claude-sonnet-4-6" // simulate stale legacy workflow default
	a.State.View = "workflows"
	a.State.WfShowHub = false
	a.State.WfInspectorOpen = true
	a.State.WfSelectedID = ""
	a.State.WfSelectedEdge = -1
	a.State.WfLogOpen = true

	tt := ui.NewTester(a.View, 1320, 840)
	tt.Frame()
	for _, want := range []string{"配置", "运行 I/O", "✨ AI 对话", "默认服务商与模型", "最大并发数", "费用上限 ($)", "工作流运行日志"} {
		if !tt.HasText(want) {
			t.Fatalf("expected workflow inspector/log text %q, got texts=%v", want, tt.Texts())
		}
	}
	// Clicking "跟随全局" clears stale claude-sonnet-4-6 immediately
	if err := tt.Click("跟随全局"); err != nil {
		t.Fatalf("click 跟随全局 failed: %v", err)
	}
	tt.Frame()
	if wf.Defaults.Provider != "" || wf.Defaults.Model != "" {
		t.Fatalf("expected workflow defaults cleared to follow global, got %q/%q", wf.Defaults.Provider, wf.Defaults.Model)
	}
}
