package state

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui/editor"

	"omni/internal/agent"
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

// NewSeedState constructs the initial AppState pre-populated with every authentic item
// from prototype/data.js so the app immediately renders the full interactive Omni experience.
func NewSeedState() *AppState {
	now := time.Now()
	s := &AppState{
		Layout:               dock.DefaultLayout(),
		Policy:               policy.DefaultPolicy(),
		Vault:                secrets.NewVault("dev.omni.ide", false),
		Locks:                workspace.NewWriteLocks(),
		Changes:              editorx.NewChangeTracker(),
		View:                 "thread",
		Locale:               "zh-CN",
		ProjectID:            "order-service",
		ThreadID:             "t1",
		Win:                  workspace.WindowState{Workspace: "order-service@omni-wt-refund"},
		KeymapScheme:         "mac",
		ExpandedProjs:        map[string]bool{"order-service": true, "admin-web": true},
		ActiveProv:           "claude",
		ActiveModel:          "claude-opus-5-5",
		ProvLastModel:        map[string]string{},
		ActiveEffort:         "高",
		ActivePerm:           policy.Auto,
		ActiveEnv:            "worktree",
		EditorStates:         map[string]*editor.State{},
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
		ChangesTreeMode:      "dir",
		ChangesTreeW:         240,
		ChangesCollapsedDirs: map[string]bool{},
		CommitMsg:            "fix(refund): allocate rounding remainder across partial refund items\n\nOmni-Thread: t1",
		PreCommitTest:        true,
		PreCommitAI:          true,
		BranchGroupByPrefix:  true,
		BranchShowRecent:     true,
		BranchShowTags:       true,
		GitTreeOpen:          true,
		GitDetailOpen:        true,
		GitBranchesW:         210,
		GitLogPct:            60,
		GitDetailVPct:        58,
		BranchCollapsed:      map[string]bool{},
		CheckoutChoice:       "wt",
		DebugActive:          true,
		DebugPaused:          true,
		DebugLine:            27,
		DebugFile:            "internal/refund/calc.go",
		DebugEngine:          "Delve (dlv)",
		DebugTopTab:          "debugger",
		DebugFramesPct:       38,
		DebugSubTab:          "vars",
		DebugLayout:          "auto",
		DebugSrcMode:         "auto",
		RunTestTreeW:         220,
		SettingsCollapsedGrps: map[string]bool{},
		LangAutoDetect:       true,
		LangAgentLSP:         true,
		LangIdleSleep:        true,
		LangSDKByProj:        map[string]string{},
		SettingsEnvVars: []SettingsEnvVar{
			{Key: "GOFLAGS", Value: "-mod=mod"},
			{Key: "DATABASE_URL", Value: "postgres://dev@localhost:5432/orders"},
			{Key: "SENTRY_DSN", Value: "••••••••", Secret: true},
		},
		DBActiveID:           "orders-prod-ro",
		DBSQLText:            "SELECT id, order_no, amount_cents, refunded_cents, diff_cents, items, ext\nFROM refund_audit\nWHERE created_at >= now() - interval '7 days'\nORDER BY id DESC\nLIMIT 100;",
		JVMode:               "tree",
		JVExpanded:           map[string]bool{"$": true, "$.operator": true, "$.tags": true},
		JVParsedStr:          map[string]bool{},
		SSHActiveID:          "prod-api-01",
		SSHTab:               "sftp",
		SFTPPath:             "/var/log/order-service",
		SFTPHistory:          []string{"/var/log/order-service"},
		SFTPHistIdx:          0,
		SFTPSortCol:          "name",
		SFTPSortAsc:          true,
		SFTPSelected:         map[string]bool{},
		HTTPActiveFile:       "api/orders.http",
		HTTPTreeOpen:         true,
		HTTPTreeMode:         "dir",
		HTTPActiveEnv:        "dev",
		HTTPResponses:        map[string]*httpc.Response{},
		HTTPReqStatus:        map[string]int{"api/orders.http#0": 200, "api/orders.http#1": 200, "api/refunds.http#0": 409},
		HTTPRespTab:          "body",
		HTTPEnvMgrTab:        "dev",
		FindScope:         "all",
		FindGroupKind:     true,
		FindGroupDir:      true,
		FindShowTests:     true,
		FindShowComments:  true,
		FindShowPreview:   true,
		FindPreviewPct:    56,
		FindCollapsedGrps: map[string]bool{},
		TermActiveID:         "term-wt",
		AutoTab:              "sched",
		ActiveWfID:           "wf1",
		WfZoom:               0.90,
		WfSelectedEdge:       -1,
		WfSnapGrid:           true,
		WfPaletteOpen:        true,
		WfInspectorOpen:      true,
		ExtTab:               "skills",
		ExtSelID:             "golang.go",
		ActiveRunID:          "rc_test_partial",
		RunCfgTab:            "cfg",
		SettingsPage:         "general",
		SETab:                "all",
		RecentFiles:          []string{"internal/refund/calc.go", "internal/refund/calc_test.go", "internal/refund/handler.go", "api/orders.http"},
	}

	s.SFTPTxQueue = sshx.NewQueue(3, func() { s.Notify() })

	seedProviders(s)
	seedProjectsAndWorkspaces(s, now)
	seedThreads(s)
	seedDiffsAndGit(s)
	seedDebugDBSSHHTTP(s)
	seedAutomationsWorkflowsExts(s)
	seedRunConfigsAndSettings(s)
	seedExtraState(s)

	// Mark Agent-modified lines in calc.go for gutter coloring (F-ED-04)
	for ln := 18; ln <= 34; ln++ {
		s.Changes.Mark("internal/refund/calc.go", ln, editorx.OriginAgent)
	}
	// Pre-warm initial editor state
	s.EnsureEditorState("order-service", "internal/refund/calc.go")

	// Acquire write lock for t1 since it is awaiting approval
	s.Locks.Acquire("order-service@omni-wt-refund", "t1")

	return s
}

func seedProviders(s *AppState) {
	s.Providers = []*Provider{
		{
			ID: "claude", Kind: "cli", Name: "Claude Code", Version: "2.1.12", Color: "#d97757", Letter: "C",
			Status: "ok", Protocol: "ACP · stream-json",
			Models: []agent.ModelInfo{
				{ID: "claude-opus-5-5", Label: "Opus 5.5", InputPer1M: 15, OutputPer1M: 75},
				{ID: "claude-sonnet-5-5", Label: "Sonnet 5.5", InputPer1M: 3, OutputPer1M: 15},
				{ID: "claude-haiku-5-5", Label: "Haiku 5.5", InputPer1M: 0.8, OutputPer1M: 4},
			},
		},
		{
			ID: "codex", Kind: "cli", Name: "Codex CLI", Version: "0.71.0", Color: "#10a37f", Letter: "X",
			Status: "ok", Protocol: "app-server · JSON-RPC",
			Models: []agent.ModelInfo{
				{ID: "gpt-5-codex", Label: "gpt-5-codex"},
				{ID: "gpt-5", Label: "gpt-5"},
			},
		},
		{
			ID: "antigravity", Kind: "cli", Name: "Antigravity CLI", Cmd: "agy", Version: "2.0.0", Color: "#4f8cf7", Letter: "A",
			Status: "ok", Protocol: "ACP · AGY", LoginCmd: "agy",
			Models: []agent.ModelInfo{
				{ID: "gemini-3-pro", Label: "Gemini 3 Pro"},
				{ID: "gemini-3-flash", Label: "Gemini 3 Flash"},
				{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6"},
			},
		},
		{
			ID: "qwen", Kind: "cli", Name: "Qwen Code", Color: "#7a5cff", Letter: "Q",
			Status: "missing", Protocol: "ACP", InstallCmd: "npm i -g @qwen-code/qwen-code",
			Models: []agent.ModelInfo{{ID: "qwen3-coder-plus", Label: "Qwen3 Coder Plus"}},
		},
		{
			ID: "corp", Kind: "api", Name: "公司网关 · Claude", Color: "#c9a26d", Letter: "公",
			Status: "ok", Protocol: "Anthropic Messages", BaseURL: "https://llm-gw.acme.internal",
			Models: []agent.ModelInfo{
				{ID: "claude-sonnet-5-5", Label: "Sonnet 5.5"},
				{ID: "claude-haiku-5-5", Label: "Haiku 5.5"},
			},
		},
		{
			ID: "deepseek", Kind: "api", Name: "DeepSeek 内网", Color: "#4d6bfe", Letter: "D",
			Status: "ok", Protocol: "OpenAI 兼容", BaseURL: "https://deepseek.acme.internal/v1",
			Models: []agent.ModelInfo{
				{ID: "deepseek-chat", Label: "deepseek-chat"},
				{ID: "deepseek-reasoner", Label: "deepseek-reasoner"},
			},
		},
		{
			ID: "ollama", Kind: "api", Name: "本地 Ollama", Color: "#9aa0a6", Letter: "O",
			Status: "warn", Protocol: "OpenAI 兼容", BaseURL: "http://127.0.0.1:11434/v1",
			Models: []agent.ModelInfo{{ID: "qwen2.5-coder:32b", Label: "qwen2.5-coder:32b"}},
		},
	}
}

const calcGoNew = `package refund

import "errors"

// Item represents a line item eligible for partial refund.
type Item struct {
	SKU      string
	Qty      int
	UnitCent int64
	Discount int64
}

// CalcRefund computes the refundable amount in cents using largest-remainder
// allocation so partial refunds never lose 0.01 CNY due to integer truncation.
func CalcRefund(orderTotal, discountTotal int64, items []Item) (int64, error) {
	if orderTotal <= 0 || len(items) == 0 {
		return 0, errors.New("invalid refund request")
	}
	var gross int64
	for _, it := range items {
		gross += int64(it.Qty) * it.UnitCent
	}
	if gross == 0 {
		return 0, nil
	}
	// Allocate discount proportionally with remainder tracking
	alloc := (discountTotal * gross) / orderTotal
	rem := (discountTotal * gross) % orderTotal
	if rem*2 >= orderTotal {
		alloc++
	}
	refundable := gross - alloc
	if refundable < 0 {
		return 0, nil
	}
	return refundable, nil
}
`

const calcGoOld = `package refund

import "errors"

// Item represents a line item eligible for partial refund.
type Item struct {
	SKU      string
	Qty      int
	UnitCent int64
	Discount int64
}

func CalcRefund(orderTotal, discountTotal int64, items []Item) (int64, error) {
	if orderTotal <= 0 || len(items) == 0 {
		return 0, errors.New("invalid refund request")
	}
	var total int64
	for _, it := range items {
		share := (discountTotal * int64(it.Qty) * it.UnitCent) / orderTotal
		total += int64(it.Qty)*it.UnitCent - share
	}
	return total, nil
}
`

const calcTestGoNew = `package refund

import "testing"

func TestCalcRefund_Partial(t *testing.T) {
	cases := []struct {
		name     string
		total    int64
		discount int64
		items    []Item
		want     int64
	}{
		{
			name:     "three equal items 100 cent discount",
			total:    300,
			discount: 100,
			items:    []Item{{SKU: "A-1", Qty: 1, UnitCent: 100}},
			want:     67,
		},
		{
			name:     "remainder rounds up at half",
			total:    200,
			discount: 1,
			items:    []Item{{SKU: "C-007", Qty: 1, UnitCent: 100}},
			want:     99,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CalcRefund(tc.total, tc.discount, tc.items)
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
`

const handlerGoNew = `package refund

import (
	"encoding/json"
	"net/http"
)

type Service interface {
	Refund(orderID string, items []Item) (int64, error)
}

type Handler struct {
	svc Service
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID string ` + "`json:\"order_id\"`" + `
		Items   []Item ` + "`json:\"items\"`" + `
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	amt, err := h.svc.Refund(req.OrderID, req.Items)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"refund_id": "rf_90821", "amount_cents": amt})
}
`

const ordersHTTP = `@orderId = 10293

### 部分退款
POST /orders/{{orderId}}/refund
Authorization: Bearer {{token}}
X-Tenant: {{tenant}}
X-Request-Id: {{$uuid}}
Content-Type: application/json

{
  "items": [{ "sku": "C-007", "qty": 1 }],
  "reason": "partial_return"
}

> {% client.global.set("refundId", response.body.refund_id); %}

### 查询退款结果
GET /refunds/{{refundId}}
Authorization: Bearer {{token}}
X-Tenant: {{tenant}}

### 支付网关健康检查
GET {{paymentHost}}/healthz
`

const refundsHTTP = `### 取消退款
DELETE /refunds/{{refundId}}
Authorization: Bearer {{token}}
`

const smokeHTTP = `### 订单服务健康检查
GET /healthz

### 版本信息
GET /version
`

func seedProjectsAndWorkspaces(s *AppState, now time.Time) {
	s.Projects = []*Project{
		{
			ID: "order-service", Abbr: "OS", Name: "order-service", Color: "#5b8cff",
			Path: "~/work/order-service", Lang: "Go 1.23", LangID: "go", Branch: "fix/refund-precision",
			LangReady: true,
			Files: map[string]string{
				"internal/refund/calc.go":      calcGoNew,
				"internal/refund/calc_test.go": calcTestGoNew,
				"internal/refund/handler.go":   handlerGoNew,
				"internal/refund/service.go":   "package refund\n\ntype service struct{}\n\nfunc (s *service) Refund(orderID string, items []Item) (int64, error) {\n\treturn CalcRefund(300, 100, items)\n}\n",
				"internal/jobs/reconcile.go":   "package jobs\n\nfunc ReconcileDaily() error { return nil }\n",
				"go.mod":                       "module acme.internal/order-service\n\ngo 1.23\n\nrequire google.golang.org/grpc v1.67.1\n",
				"Makefile":                     "test:\n\tgo test -race ./...\n\nlint:\n\tgolangci-lint run\n",
				"AGENTS.md":                    "# order-service Agent 指令\n\n- 金额一律使用 int64 分，禁止 float64。\n- 修改 internal/refund 后必须运行 `go test -race ./internal/refund/...`。\n",
				"api/orders.http":              ordersHTTP,
				"api/refunds.http":             refundsHTTP,
				"api/admin/stores.http":        "### 门店列表\nGET /admin/stores\nAuthorization: Bearer {{token}}\n",
				"test/http/smoke.http":         smokeHTTP,
			},
			Symbols: []SymbolDef{
				{Name: "CalcRefund", Kind: "func", File: "internal/refund/calc.go", Line: 15, Sig: "func CalcRefund(orderTotal, discountTotal int64, items []Item) (int64, error)"},
				{Name: "Item", Kind: "struct", File: "internal/refund/calc.go", Line: 6, Sig: "type Item struct"},
				{Name: "Service", Kind: "interface", File: "internal/refund/handler.go", Line: 8, Sig: "type Service interface"},
				{Name: "Handler", Kind: "struct", File: "internal/refund/handler.go", Line: 12, Sig: "type Handler struct"},
				{Name: "Refund", Kind: "method", File: "internal/refund/service.go", Line: 5, Sig: "func (s *service) Refund(orderID string, items []Item) (int64, error)", Parent: "Service"},
				{Name: "TestCalcRefund_Partial", Kind: "func", File: "internal/refund/calc_test.go", Line: 5, Sig: "func TestCalcRefund_Partial(t *testing.T)"},
				{Name: "ReconcileDaily", Kind: "func", File: "internal/jobs/reconcile.go", Line: 3, Sig: "func ReconcileDaily() error"},
			},
		},
		{
			ID: "payment-gateway", Abbr: "PG", Name: "payment-gateway", Color: "#4cc38a",
			Path: "~/work/payment-gateway", Lang: "Go 1.23", LangID: "go", Branch: "main", LangReady: true,
			Files: map[string]string{
				"cmd/gateway/main.go": "package main\n\nfunc main() {}\n",
				"internal/settle/tz.go": "package settle\n\nimport \"time\"\n\nfunc SettlementDay(t time.Time) string { return t.UTC().Format(\"2006-01-02\") }\n",
			},
			Symbols: []SymbolDef{
				{Name: "SettlementDay", Kind: "func", File: "internal/settle/tz.go", Line: 5, Sig: "func SettlementDay(t time.Time) string"},
			},
		},
		{
			ID: "loyalty-service", Abbr: "LS", Name: "loyalty-service", Color: "#f0883e",
			Path: "~/work/loyalty-service", Lang: "Java 21 · Spring Boot", LangID: "java", Branch: "feat/points-expiry",
			LangReady: false, LangBanner: true,
			Files: map[string]string{
				"build.gradle.kts": "plugins { java; id(\"org.springframework.boot\") version \"3.3.0\" }\n",
				"src/main/java/com/acme/loyalty/PointsService.java": "package com.acme.loyalty;\n\npublic class PointsService {\n    public int expire(String userId) { return 0; }\n}\n",
			},
			Symbols: []SymbolDef{
				{Name: "PointsService", Kind: "class", File: "src/main/java/com/acme/loyalty/PointsService.java", Line: 3, Sig: "public class PointsService"},
			},
		},
		{
			ID: "risk-engine", Abbr: "RE", Name: "risk-engine", Color: "#3fb6d3",
			Path: "~/work/risk-engine", Lang: "Python 3.12 · FastAPI", LangID: "python", Branch: "main", LangReady: true,
			Files: map[string]string{
				"pyproject.toml": "[project]\nname = \"risk-engine\"\nrequires-python = \">=3.12\"\n",
				"app/scoring.py": "def score_refund(amount: int, count_7d: int) -> float:\n    return min(1.0, count_7d * 0.15)\n",
			},
		},
		{
			ID: "admin-web", Abbr: "AW", Name: "admin-web", Color: "#e6b450",
			Path: "~/work/admin-web", Lang: "TypeScript · React", LangID: "ts", Branch: "main", LangReady: true,
			Files: map[string]string{
				"package.json":                         "{\n  \"name\": \"admin-web\",\n  \"scripts\": { \"dev\": \"vite\", \"test\": \"vitest\" }\n}\n",
				"src/features/refund/RefundDialog.tsx": "export function RefundDialog({ orderId }: { orderId: string }) {\n  return <dialog data-order={orderId}>部分退款</dialog>;\n}\n",
			},
			Symbols: []SymbolDef{
				{Name: "RefundDialog", Kind: "func", File: "src/features/refund/RefundDialog.tsx", Line: 1, Sig: "export function RefundDialog({ orderId })"},
			},
		},
		{
			ID: "infra-scripts", Abbr: "IS", Name: "infra-scripts", Color: "#a98bff",
			Path: "~/work/infra-scripts", Lang: "Shell", LangID: "shell", Branch: "main", LangReady: true,
			Files: map[string]string{
				"scripts/rotate-logs.sh": "#!/usr/bin/env bash\nset -euo pipefail\nfind /var/log/order-service -mtime +14 -delete\n",
			},
		},
	}

	s.Workspaces = map[workspace.ID]*workspace.Workspace{
		"order-service@omni-wt-refund": {
			ID: "order-service@omni-wt-refund", Project: "order-service", Name: "wt-refund", Kind: workspace.KindWorktree,
			Dir: "~/.omni/worktrees/omni-wt-refund", Branch: "fix/refund-precision", Tier: workspace.TierCurrent, MemMB: 312, LastUse: now,
			IDE: &workspace.IDEState{
				OpenFiles:   []string{"internal/refund/calc.go", "internal/refund/calc_test.go", "internal/refund/handler.go"},
				PinnedFiles: map[string]bool{},
				ActiveFile:  "internal/refund/calc.go",
				CursorLine:  27,
				CursorCol:   8,
				OpenDirs:    map[string]bool{"internal": true, "internal/refund": true},
				Breakpoints: map[string][]int{"internal/refund/calc.go": {20, 27}},
				HTTPEnv:     "dev",
				Debugging:   true,
				RunningProc: "调试中 · calc.go:27",
			},
		},
		"order-service@main": {
			ID: "order-service@main", Project: "order-service", Name: "主工作树", Kind: workspace.KindLocal,
			Dir: "~/work/order-service", Branch: "feat/order-export", Tier: workspace.TierWarm, MemMB: 245, LastUse: now.Add(-12 * time.Minute),
			IDE: &workspace.IDEState{
				OpenFiles: []string{"internal/refund/handler.go", "api/orders.http"}, ActiveFile: "internal/refund/handler.go", CursorLine: 14,
				OpenDirs: map[string]bool{"internal": true, "internal/refund": true},
			},
		},
		"order-service@omni-wt-grpc": {
			ID: "order-service@omni-wt-grpc", Project: "order-service", Name: "wt-grpc", Kind: workspace.KindWorktree,
			Dir: "~/.omni/worktrees/omni-wt-grpc", Branch: "chore/grpc-1.67", Tier: workspace.TierDormant, MemMB: 0, LastUse: now.Add(-2 * time.Hour),
			IDE: &workspace.IDEState{OpenFiles: []string{"go.mod"}, ActiveFile: "go.mod", CursorLine: 5},
		},
		"payment-gateway@main": {
			ID: "payment-gateway@main", Project: "payment-gateway", Name: "主工作树", Kind: workspace.KindLocal,
			Dir: "~/work/payment-gateway", Branch: "main", Tier: workspace.TierDormant, MemMB: 0, LastUse: now.Add(-24 * time.Hour),
			IDE: &workspace.IDEState{OpenFiles: []string{"internal/settle/tz.go"}, ActiveFile: "internal/settle/tz.go", CursorLine: 5},
		},
		"loyalty-service@main": {
			ID: "loyalty-service@main", Project: "loyalty-service", Name: "主工作树", Kind: workspace.KindLocal,
			Dir: "~/work/loyalty-service", Branch: "feat/points-expiry", Tier: workspace.TierDormant, MemMB: 0, LastUse: now.Add(-4 * time.Hour),
			IDE: &workspace.IDEState{OpenFiles: []string{"src/main/java/com/acme/loyalty/PointsService.java"}, ActiveFile: "src/main/java/com/acme/loyalty/PointsService.java", CursorLine: 4},
		},
		"risk-engine@main": {
			ID: "risk-engine@main", Project: "risk-engine", Name: "主工作树", Kind: workspace.KindLocal,
			Dir: "~/work/risk-engine", Branch: "main", Tier: workspace.TierDormant, MemMB: 0, LastUse: now.Add(-6 * time.Hour),
			IDE: &workspace.IDEState{OpenFiles: []string{"app/scoring.py"}, ActiveFile: "app/scoring.py", CursorLine: 1},
		},
		"admin-web@main": {
			ID: "admin-web@main", Project: "admin-web", Name: "主工作树", Kind: workspace.KindLocal,
			Dir: "~/work/admin-web", Branch: "main", Tier: workspace.TierWarm, MemMB: 198, LastUse: now.Add(-5 * time.Minute),
			IDE: &workspace.IDEState{OpenFiles: []string{"src/features/refund/RefundDialog.tsx"}, ActiveFile: "src/features/refund/RefundDialog.tsx", CursorLine: 1},
		},
		"admin-web@omni-wt-dialog": {
			ID: "admin-web@omni-wt-dialog", Project: "admin-web", Name: "wt-dialog", Kind: workspace.KindWorktree,
			Dir: "~/.omni/worktrees/omni-wt-dialog", Branch: "feat/refund-dialog", Tier: workspace.TierWarm, MemMB: 184, LastUse: now.Add(-1 * time.Minute),
			IDE: &workspace.IDEState{OpenFiles: []string{"src/features/refund/RefundDialog.tsx"}, ActiveFile: "src/features/refund/RefundDialog.tsx", CursorLine: 2, RunningProc: "运行中 · vitest"},
		},
		"admin-web@cloud-sb8": {
			ID: "admin-web@cloud-sb8", Project: "admin-web", Name: "cloud-sb8", Kind: workspace.KindCloud,
			Dir: "cloud://sb-8f2a/admin-web", Branch: "main", Tier: workspace.TierDormant, ReadOnly: true, LastUse: now.Add(-48 * time.Hour),
		},
		"infra-scripts@main": {
			ID: "infra-scripts@main", Project: "infra-scripts", Name: "主工作树", Kind: workspace.KindLocal,
			Dir: "~/work/infra-scripts", Branch: "main", Tier: workspace.TierDormant, LastUse: now.Add(-72 * time.Hour),
			IDE: &workspace.IDEState{OpenFiles: []string{"scripts/rotate-logs.sh"}, ActiveFile: "scripts/rotate-logs.sh", CursorLine: 1},
		},
	}
}

func seedThreads(s *AppState) {
	s.Threads = []*Thread{
		{
			ID: "t1", Project: "order-service", Title: "修复部分退款少退 0.01 元",
			Status: "approval", Provider: "claude", Model: "claude-opus-5-5", Effort: "高", Perm: policy.AskMode,
			Env: "worktree", Workspace: "order-service@omni-wt-refund", Branch: "fix/refund-precision",
			TimeLabel: "2 分钟", Added: 64, Removed: 18, Pinned: true,
			Messages: []ThreadMessage{
				{
					ID: "m1", Role: "user",
					Text: "线上对账发现部分退款偶尔少退 0.01 元，排查 #orders@prod-ro 最近 7 天的差异记录并修复 @internal/refund/calc.go，补齐表驱动单测。",
					Contexts: []agent.ContextRef{
						{Kind: "db", Label: "orders@prod-ro"},
						{Kind: "file", Label: "internal/refund/calc.go"},
					},
				},
				{
					ID: "m2", Role: "agent", Provider: "claude", Model: "claude-opus-5-5", Meta: "Worktree · 推理强度 高",
					Blocks: []MessageBlock{
						{
							Kind: "explore", Title: "已探索 4 个文件并查询只读库",
							Items: []string{
								"读取 internal/refund/calc.go:1-25 — 发现逐项整除导致余数丢弃",
								"读取 internal/refund/calc_test.go — 缺少三等分折让边界用例",
								"查询 orders@prod-ro (只读事务) — 命中 12 条 1 分钱差异记录",
							},
						},
						{
							Kind: "plan",
							PlanSteps: []PlanStep{
								{Text: "在只读库确认差异样本并复现 1 分钱舍入偏差", Status: "done"},
								{Text: "改用最大余数分摊算法重写 CalcRefund 并更新单测", Status: "done"},
								{Text: "运行完整回归测试与竞态检测 (-race)", Status: "active"},
							},
						},
						{Kind: "edit", Path: "internal/refund/calc.go", Added: 21, Removed: 7},
						{Kind: "edit", Path: "internal/refund/calc_test.go", Added: 32, Removed: 4},
						{
							Kind: "link", Icon: "database", ToolTarget: dock.ToolDatabase,
							Title: "已在 orders@prod-ro 验证 12 条退款差异样本", Result: "12 行 · 只读事务", ResultOK: true,
						},
						{
							Kind: "text",
							Text: "已将逐项整除改为**整单汇总后按半入余数分摊**，并补充了 `TestCalcRefund_Partial` 表驱动用例。接下来需要运行集成回归测试（含 `-race` 标记），请批准执行：",
						},
						{
							Kind:           "approval",
							ApprovalID:     "ap_1",
							ApprovalCmd:    "go test -race -count=1 ./internal/refund/... ./internal/jobs/...",
							ApprovalReason: "命令含多包并发测试标记，不在默认只读白名单内（当前模式：需批准）",
							ApprovalState:  "pending",
						},
						{
							Kind: "changes",
							ChangeFiles: []ChangeFileRef{
								{Path: "internal/refund/calc.go", Added: 21, Removed: 7},
								{Path: "internal/refund/calc_test.go", Added: 32, Removed: 4},
								{Path: "internal/refund/handler.go", Added: 8, Removed: 2},
							},
						},
					},
				},
			},
		},
		{
			ID: "t2", Project: "order-service", Title: "订单导出接口改为游标分页",
			Status: "done", Provider: "codex", Model: "gpt-5-codex", Effort: "高", Perm: policy.AskMode,
			Env: "local", Workspace: "order-service@main", Branch: "feat/order-export",
			TimeLabel: "3 小时", Added: 124, Removed: 38,
			Messages: []ThreadMessage{
				{ID: "t2m1", Role: "user", Text: "把 `/orders/export` 从 OFFSET 分页改为基于 `(created_at, id)` 的游标分页，避免深分页慢查询。"},
				{ID: "t2m2", Role: "agent", Provider: "codex", Model: "gpt-5-codex", Meta: "本地 · 完成", Blocks: []MessageBlock{
					{Kind: "text", Text: "已完成游标分页改造并补充索引提示，`EXPLAIN ANALYZE` 扫描行数从 180k 降至 200。"},
					{Kind: "cmd", Title: "已运行 go test ./internal/export/...", Result: "PASS · 8/8", ResultOK: true, Output: "PASS\nok\torder-service/internal/export\t0.142s"},
				}},
			},
		},
		{
			ID: "t7", Project: "order-service", Title: "导出接口补充 HTTP 示例请求",
			Status: "done", Provider: "claude", Model: "claude-sonnet-5-5", Effort: "中", Perm: policy.AskMode,
			Env: "local", Workspace: "order-service@main", Branch: "feat/order-export", TimeLabel: "1 小时",
			Messages: []ThreadMessage{
				{ID: "t7m1", Role: "user", Text: "在 `api/orders.http` 中补充游标分页导出请求与变量脚本。"},
				{ID: "t7m2", Role: "agent", Provider: "claude", Model: "claude-sonnet-5-5", Meta: "本地 · 完成", Blocks: []MessageBlock{
					{Kind: "text", Text: "已在 `api/orders.http` 中添加请求并配置 `client.global.set(\"nextCursor\", ...)`。"},
				}},
			},
		},
		{
			ID: "t3", Project: "order-service", Title: "升级 grpc-go 修复已知漏洞",
			Status: "done", Provider: "codex", Model: "gpt-5-codex", Effort: "中", Perm: policy.Auto,
			Env: "worktree", Workspace: "order-service@omni-wt-grpc", Branch: "chore/grpc-1.67",
			TimeLabel: "09:04", Added: 3, Removed: 3, Unread: true, From: "自动化 · 每日依赖安全巡检",
			Messages: []ThreadMessage{
				{ID: "t3o", Role: "origin", Text: "由定时自动化「每日依赖安全巡检」在独立 Worktree 自动触发"},
				{ID: "t3m1", Role: "agent", Provider: "codex", Model: "gpt-5-codex", Meta: "Worktree · 自动", Blocks: []MessageBlock{
					{Kind: "text", Text: "检测到 `google.golang.org/grpc` CVE 风险，已升级至 `v1.67.1` 并通过全部单测，PR #418 待审查。"},
				}},
			},
		},
		{
			ID: "t4", Project: "payment-gateway", Title: "对账脚本跨时区日期错位",
			Status: "done", Provider: "deepseek", Model: "deepseek-reasoner", Effort: "高", Perm: policy.AskMode,
			Env: "local", Workspace: "payment-gateway@main", Branch: "main", TimeLabel: "昨天", Added: 22, Removed: 9,
			Messages: []ThreadMessage{
				{ID: "t4m1", Role: "user", Text: "排查对账任务在 UTC+8 零点前后少算一小时订单的问题。"},
				{ID: "t4m2", Role: "agent", Provider: "deepseek", Model: "deepseek-reasoner", Meta: "本地 · 完成", Blocks: []MessageBlock{
					{Kind: "text", Text: "已统一在 `SettlementDay` 中使用 UTC 截断并补充夏令时边界测试。"},
				}},
			},
		},
		{
			ID: "t5", Project: "admin-web", Title: "退款弹窗支持按商品部分退款",
			Status: "running", Provider: "corp", Model: "claude-sonnet-5-5", Effort: "高", Perm: policy.AskMode,
			Env: "worktree", Workspace: "admin-web@omni-wt-dialog", Branch: "feat/refund-dialog", TimeLabel: "刚刚",
			Attached: []workspace.AttachedRef{{Workspace: "order-service@omni-wt-refund", Mode: "ro"}},
			Messages: []ThreadMessage{
				{ID: "t5m1", Role: "user", Text: "对照 order-service 的新退款接口，在 `RefundDialog.tsx` 中支持按商品勾选数量与实时试算。"},
				{ID: "t5m2", Role: "agent", Provider: "corp", Model: "claude-sonnet-5-5", Meta: "Worktree · 运行中", Blocks: []MessageBlock{
					{Kind: "thinking", Text: "正在对照 order-service@wt-refund 中的 handler.go 请求体定义更新 RefundDialog.tsx…"},
				}},
			},
		},
		{
			ID: "t6", Project: "admin-web", Title: "Storybook 8 迁移评估",
			Status: "idle", Provider: "antigravity", Model: "gemini-3-pro", Effort: "中", Perm: policy.ReadOnly,
			Env: "cloud", Workspace: "admin-web@cloud-sb8", Branch: "main", TimeLabel: "2 天",
			Messages: []ThreadMessage{
				{ID: "t6m1", Role: "user", Text: "评估 admin-web 升级到 Storybook 8 的破坏性变更清单。"},
			},
		},
	}
}

func seedDiffsAndGit(s *AppState) {
	makeDiff := func(path, status string, add, del int, staged, agentMade bool, oldT, newT string) *DiffFile {
		lang := editorx.LanguageForFile(path)
		ob := editor.NewBuffer(oldT)
		nb := editor.NewBuffer(newT)
		if lang != nil {
			ob.SetLanguage(lang)
			nb.SetLanguage(lang)
		}
		ds := &editor.DiffState{
			Old:           ob,
			New:           nb,
			Layout:        editor.DiffSplit,
			HunkActions:   true,
			LineSelection: true,
			FitContent:    true,
		}
		return &DiffFile{
			Path: path, Status: status, Added: add, Removed: del,
			Staged: staged, ThreadID: "t1", AgentMade: agentMade,
			OldText: oldT, NewText: newT, DiffState: ds,
		}
	}

	// Exact 7 files matching PRD F-CH acceptance criteria!
	s.Diffs = []*DiffFile{
		makeDiff("internal/jobs/reconcile.go", "M", 5, 1, false, true,
			"package jobs\n\nfunc ReconcileDaily() error {\n\treturn nil\n}\n",
			"package jobs\n\nimport \"log\"\n\nfunc ReconcileDaily() error {\n\tlog.Println(\"reconcile refund remainder check\")\n\treturn nil\n}\n"),
		makeDiff("internal/refund/calc.go", "M", 21, 7, true, true, calcGoOld, calcGoNew),
		makeDiff("internal/refund/calc_test.go", "A", 32, 0, true, true, "", calcTestGoNew),
		makeDiff("internal/refund/handler.go", "M", 8, 2, true, true,
			"package refund\n\nfunc (h *Handler) ServeHTTP() {}\n", handlerGoNew),
		makeDiff("internal/refund/round.go", "D", 0, 14, false, true,
			"package refund\n\n// deprecated float rounding helper\nfunc roundCents(v float64) int64 { return int64(v + 0.5) }\n", ""),
		makeDiff("internal/refund/service.go", "M", 6, 2, false, true,
			"package refund\n\nfunc (s *service) Refund(orderID string) (int64, error) { return 0, nil }\n",
			"package refund\n\ntype service struct{}\n\nfunc (s *service) Refund(orderID string, items []Item) (int64, error) {\n\treturn CalcRefund(300, 100, items)\n}\n"),
		makeDiff("go.mod", "M", 1, 1, false, false,
			"module acme.internal/order-service\n\ngo 1.23\n\nrequire google.golang.org/grpc v1.66.0\n",
			"module acme.internal/order-service\n\ngo 1.23\n\nrequire google.golang.org/grpc v1.67.1\n"),
	}
	s.DiffSelected = "internal/refund/calc.go"

	s.ReviewComments = []ReviewComment{
		{
			ID: "rc1", File: "internal/refund/calc.go", Line: 27,
			Author: "你", Text: "这里如果多次部分退款累计余数超过 1 分，需要和已退金额做差值校验吗？",
		},
	}

	s.GitCommits = []gitx.Commit{
		{Hash: "a91f3c8e", ShortHash: "a91f3c8", Author: "Omni Agent (Opus 5.5)", Date: "2 分钟前", Message: "fix(refund): largest-remainder allocation for partial refunds", Refs: []string{"HEAD", "fix/refund-precision"}, IsAgent: true, Lane: 0, Files: []string{"internal/refund/calc.go", "internal/refund/calc_test.go"}},
		{Hash: "7c4d210b", ShortHash: "7c4d210", Author: "liuming", Date: "2 小时前", Message: "refactor(refund): extract Service interface for handler tests", Refs: []string{"origin/fix/refund-precision"}, IsAgent: false, Lane: 0, Files: []string{"internal/refund/handler.go", "internal/refund/service.go"}},
		{Hash: "3e8a19f4", ShortHash: "3e8a19f", Author: "Omni Agent (Codex)", Date: "3 小时前", Message: "feat(export): switch /orders/export to keyset cursor pagination", Refs: []string{"feat/order-export"}, IsAgent: true, Lane: 1, Files: []string{"internal/export/cursor.go"}},
		{Hash: "f12b09c1", ShortHash: "f12b09c", Author: "Omni Agent (Auto)", Date: "今天 09:04", Message: "chore(deps): bump google.golang.org/grpc to v1.67.1", Refs: []string{"chore/grpc-1.67"}, IsAgent: true, Lane: 2, Files: []string{"go.mod", "go.sum"}},
		{Hash: "9d5e67a0", ShortHash: "9d5e67a", Author: "liuming", Date: "昨天", Message: "Merge pull request #412 from acme/feat/idempotency-key", Refs: []string{"main", "origin/main", "v2.14.0"}, IsAgent: false, Lane: 0, Parents: []string{"8b1a", "6f02"}, Files: []string{"internal/middleware/idem.go"}},
	}
	s.GitSelHash = "a91f3c8e"

	s.GitLocal = []gitx.BranchInfo{
		{Name: "fix/refund-precision", Current: true, Upstream: "origin/fix/refund-precision", Ahead: 2, Worktree: "wt-refund", Recent: true, Starred: true},
		{Name: "main", Upstream: "origin/main", Behind: 1, Recent: true, Starred: true},
		{Name: "feat/order-export", Upstream: "origin/feat/order-export", Ahead: 1, Worktree: "主工作树", Recent: true},
		{Name: "chore/grpc-1.67", Worktree: "wt-grpc"},
		{Name: "feat/refund-audit-log"},
	}
	s.GitRemote = []gitx.BranchInfo{
		{Name: "origin/main", Remote: "origin"},
		{Name: "origin/fix/refund-precision", Remote: "origin"},
		{Name: "origin/feat/order-export", Remote: "origin"},
		{Name: "origin/release/2.14", Remote: "origin"},
	}
	s.GitTags = []string{"v2.14.0", "v2.13.4", "v2.13.3"}
}

func seedDebugDBSSHHTTP(s *AppState) {
	s.DebugFrames = []DebugFrame{
		{ID: 0, Func: "refund.CalcRefund", File: "internal/refund/calc.go", Line: 27},
		{ID: 1, Func: "refund.(*service).Refund", File: "internal/refund/service.go", Line: 6},
		{ID: 2, Func: "refund.TestCalcRefund_Partial.func1", File: "internal/refund/calc_test.go", Line: 28},
		{ID: 3, Func: "testing.tRunner", File: "testing/testing.go", Line: 1690, Lib: true},
	}
	s.DebugVars = []DebugVar{
		{Name: "orderTotal", Type: "int64", Value: "300"},
		{Name: "discountTotal", Type: "int64", Value: "100"},
		{Name: "gross", Type: "int64", Value: "100"},
		{Name: "alloc", Type: "int64", Value: "33", Changed: true},
		{Name: "rem", Type: "int64", Value: "100", Changed: true},
		{
			Name: "items", Type: "[]refund.Item", Value: "len=1, cap=1", Expanded: true,
			Children: []DebugVar{
				{Name: "[0].SKU", Type: "string", Value: `"A-1"`},
				{Name: "[0].Qty", Type: "int", Value: "1"},
				{Name: "[0].UnitCent", Type: "int64", Value: "100"},
			},
		},
	}
	s.DebugWatches = []string{"rem * 2 >= orderTotal  →  true", "gross - alloc  →  67"}
	s.DebugConsole = []string{
		"API server listening at: 127.0.0.1:53812",
		"=== RUN   TestCalcRefund_Partial",
		"=== RUN   TestCalcRefund_Partial/three_equal_items_100_cent_discount",
		"[delve] paused at internal/refund/calc.go:27 (breakpoint #2)",
	}

	s.DBSources = []*DBSource{
		{
			ID: "orders-prod-ro", Name: "orders@prod-ro", Badge: "PG", Color: "#5b8cff",
			Dialect: db.DialectPostgres, Host: "pg-ro.prod.acme.internal:5432", Port: "5432", User: "readonly", Database: "orders", Env: "prod",
			Access: db.AccessReadOnly, Policy: "只读（生产）", Connected: true, Expanded: true, OpenTab: true,
			SQLText: s.DBSQLText,
			Schemas: []DBSchema{
				{Name: "public", Expanded: true, Tables: []string{"orders", "refund_audit", "refund_items", "outbox_events"}},
			},
		},
		{
			ID: "legacy-staging", Name: "legacy@staging", Badge: "My", Color: "#f08c4a",
			Dialect: db.DialectMySQL, Host: "mysql.staging.acme.internal:3306", Port: "3306", User: "staging_rw", Database: "legacy_orders", Env: "staging",
			Access: db.AccessWriteNeedsApproval, Policy: "写操作需审批", Connected: true, Expanded: false, OpenTab: true,
			SQLText: "SELECT id, order_no, status FROM t_refund ORDER BY id DESC LIMIT 20;",
			Schemas: []DBSchema{
				{Name: "legacy_orders", Expanded: true, Tables: []string{"t_order", "t_refund"}},
			},
		},
		{
			ID: "cache-local", Name: "cache@local", Badge: "Rd", Color: "#f2646a",
			Dialect: db.DialectRedis, Host: "127.0.0.1:6379", Port: "6379", Database: "0", Env: "local",
			Access: db.AccessUnrestricted, Policy: "无限制", Connected: true, Expanded: false, OpenTab: false,
			SQLText: "KEYS refund:lock:*",
			Schemas: []DBSchema{{Name: "db0", Expanded: true, Tables: []string{"refund:lock:*", "order:cache:*"}}},
		},
		{
			ID: "analytics-ch", Name: "analytics@clickhouse", Badge: "CH", Color: "#e6b450",
			Dialect: db.DialectClickHouse, Host: "ch.prod.acme.internal:9000", Port: "9000", User: "bi_ro", Database: "dw", Env: "prod",
			Access: db.AccessSchemaOnly, Policy: "仅开放 Schema", Connected: false, Expanded: false, OpenTab: false,
			SQLText: "SELECT toDate(ts) AS d, count() FROM dwd_refund_events GROUP BY d ORDER BY d DESC LIMIT 7;",
			Schemas: []DBSchema{{Name: "dw", Expanded: true, Tables: []string{"dwd_refund_events", "ads_daily_gmv"}}},
		},
	}

	// Exact DB result with JSON/JSONB columns, NULL, and double-encoded callback JSON (PRD F-DS-06~10)!
	s.DBResult = DBResult{
		DurationMs: 18,
		ReadOnly:   true,
		Columns: []DBColumn{
			{Name: "id", Type: "bigint"},
			{Name: "order_no", Type: "varchar"},
			{Name: "amount_cents", Type: "bigint"},
			{Name: "refunded_cents", Type: "bigint"},
			{Name: "diff_cents", Type: "integer"},
			{Name: "items", Type: "jsonb", IsJSON: true},
			{Name: "ext", Type: "jsonb", IsJSON: true},
		},
		Rows: [][]any{
			{
				int64(90821), "ORD-20261208-10293", int64(30000), int64(19999), -1,
				`[{"sku":"A-101","name":"机械键盘","qty":1,"unit":15000},{"sku":"B-204","name":"手托","qty":1,"unit":5000}]`,
				`{"operator":{"id":"u_42","name":"chenwei"},"channel":"app","tags":["partial","manual","priority"],"callback":"{\"pay_id\":\"wx_9812\",\"status\":\"SUCCESS\",\"fee_cents\":12}","reason":"7天无理由","retry":0,"verified":true}`,
			},
			{
				int64(90820), "ORD-20261208-10287", int64(20000), int64(9999), -1,
				`[{"sku":"A-101","name":"机械键盘","qty":1,"unit":10000},{"sku":"C-007","name":"定制键帽","qty":2,"unit":5000}]`,
				`{"operator":{"id":"u_18","name":"liuxin"},"channel":"web","tags":["auto"],"callback":"{\"pay_id\":\"ali_7731\",\"status\":\"SUCCESS\"}","reason":"缺货部分退","retry":1,"verified":true}`,
			},
			{
				int64(90819), "ORD-20261208-10251", int64(15000), int64(15000), 0,
				`[{"sku":"D-009","name":"数据线","qty":3,"unit":5000}]`,
				nil, // NULL test case for PRD F-DS-06!
			},
		},
	}

	s.DBSources[0].Result = s.DBResult

	s.SSHHosts = []*SSHHost{
		{
			ID: "prod-api-01", Name: "prod-api-01", Addr: "10.24.18.11:22", User: "ops", Group: "生产",
			Prod: true, Policy: "只读白名单（生产）", Connected: true, DiskFree: "48.2 GB",
			TermLines: []TermLine{
				{Kind: "dim", Text: "Connected to ops@10.24.18.11 (Ubuntu 24.04 LTS · Production Read-Only Guard)"},
				{Kind: "cmd", Text: "ops@prod-api-01:~$ tail -n 3 /var/log/order-service/error.log"},
				{Kind: "err", Text: "2026-12-08T10:29:44Z ERROR refund amount mismatch order=10293 expected=20000 actual=19999"},
				{Kind: "warn", Text: "2026-12-08T10:30:01Z WARN  retry queue depth=4 host=prod-api-01"},
			},
			Forwards: []PortForward{
				{Kind: "L", Local: "127.0.0.1:15432", Remote: "pg-ro.prod.acme.internal:5432", Active: true},
				{Kind: "L", Local: "127.0.0.1:16379", Remote: "redis.prod.acme.internal:6379", Active: false},
			},
		},
		{
			ID: "staging-api", Name: "staging-api", Addr: "10.24.9.20:22", User: "deploy", Group: "预发",
			Prod: false, Policy: "写操作需审批", Connected: true, DiskFree: "112 GB",
			TermLines: []TermLine{
				{Kind: "dim", Text: "Connected to deploy@10.24.9.20 (Staging)"},
			},
		},
		{
			ID: "bastion-hz", Name: "bastion-hz", Addr: "bastion.acme.internal:2222", User: "jump", Group: "跳板机",
			Prod: true, Policy: "仅端口转发", Connected: false, DiskFree: "22 GB",
		},
	}

	s.SFTPFS = map[string][]SFTPEntry{
		"/var/log/order-service": {
			{Name: "error.log", Size: 248320, ModTime: "今天 10:30", Octal: 0o644, Owner: "app:app", Content: "2026-12-08T10:28:11Z INFO  started refund worker\n2026-12-08T10:29:44Z ERROR refund amount mismatch order=10293 diff=-1\n2026-12-08T10:30:01Z WARN  slow query 412ms table=refund_audit\n"},
			{Name: "access.log", Size: 1843200, ModTime: "今天 10:31", Octal: 0o644, Owner: "app:app", Content: "POST /orders/10293/refund 200 18ms\nGET /refunds/rf_90821 200 4ms\n"},
			{Name: "archive", IsDir: true, Size: 4096, ModTime: "昨天 23:59", Octal: 0o755, Owner: "app:app"},
			{Name: ".rotate.state", Size: 128, ModTime: "今天 00:00", Octal: 0o600, Owner: "app:app"},
		},
		"/var/log": {
			{Name: "order-service", IsDir: true, Size: 4096, ModTime: "今天 10:30", Octal: 0o755, Owner: "app:app"},
			{Name: "nginx", IsDir: true, Size: 4096, ModTime: "今天 09:00", Octal: 0o755, Owner: "www-data"},
		},
		"/opt/order-service": {
			{Name: "current", IsDir: true, IsLink: true, Target: "/opt/order-service/releases/2026-12-07_0912", Size: 42, ModTime: "昨天 09:12", Octal: 0o777, Owner: "deploy"},
			{Name: "releases", IsDir: true, Size: 4096, ModTime: "昨天 09:12", Octal: 0o755, Owner: "deploy"},
		},
		"/opt/order-service/releases/2026-12-07_0912": {
			{Name: "order-service", Size: 24117248, ModTime: "昨天 09:12", Octal: 0o755, Owner: "deploy", Binary: true},
			{Name: "config.yaml", Size: 1420, ModTime: "昨天 09:12", Octal: 0o644, Owner: "deploy", Content: "server:\n  port: 8080\nrefund:\n  precision: cents\n"},
		},
		"/etc/order-service": {
			{Name: "secrets.env", Size: 512, ModTime: "12月1日", Octal: 0o600, Owner: "root:root", NoAccess: true},
			{Name: "app.yaml", Size: 1024, ModTime: "12月5日", Octal: 0o644, Owner: "root:app", Content: "env: production\nlog_level: info\n"},
		},
	}

	s.HTTPFiles = []string{"api/orders.http", "api/refunds.http", "api/admin/stores.http", "test/http/smoke.http"}
	s.HTTPEnvs = []httpc.Environment{
		{
			Name: "local", Color: "#4cc38a", Prefix: "http://127.0.0.1:8080",
			Vars: map[string]httpc.VarValue{
				"token":       {Value: "local-dev-tok-1234", Secret: true, KeychainRef: "http/local/token", Note: "本地调试令牌"},
				"paymentHost": {Value: "http://127.0.0.1:8081", Note: "本地支付网关"},
			},
		},
		{
			Name: "dev", Color: "#6f8cff", Prefix: "https://dev-api.acme.internal/order",
			Vars: map[string]httpc.VarValue{
				"tenant":      {Value: "acme-dev", Note: "覆盖共享变量 tenant"},
				"token":       {Value: "dev-secret-9981", Secret: true, KeychainRef: "http/dev/token", Note: "开发鉴权 Token"},
				"paymentHost": {Value: "https://dev-pay.acme.internal", Note: "开发支付服务"},
			},
		},
		{
			Name: "staging", Color: "#e6b450", Prefix: "https://stg-api.acme.internal/order",
			Vars: map[string]httpc.VarValue{
				"token":       {Value: "stg-secret-5521", Secret: true, KeychainRef: "http/staging/token"},
				"paymentHost": {Value: "https://stg-pay.acme.internal"},
			},
		},
		{
			Name: "prod", Color: "#f2646a", Prefix: "https://api.acme.com/order", Production: true,
			Vars: map[string]httpc.VarValue{
				"token":       {Value: "prod-secret-0001", Secret: true, KeychainRef: "http/prod/token"},
				"paymentHost": {Value: "https://pay.acme.com"},
			},
		},
	}
	s.HTTPSharedVars = map[string]httpc.VarValue{
		"tenant": {Value: "acme-default", Note: "所有环境默认租户"},
	}
	s.HTTPRuntime = map[string]string{"refundId": "rf_90821"}
	s.HTTPRuntimeSrc = map[string]string{"refundId": "部分退款"}
	s.HTTPResponses["api/orders.http"] = &httpc.Response{
		Status: 200, StatusText: "200 OK", DurationMs: 42, SizeBytes: 186,
		Headers: [][2]string{{"Content-Type", "application/json"}, {"X-Trace-Id", "tr_8f91c2a0"}},
		Body:    "{\n  \"refund_id\": \"rf_90821\",\n  \"order_id\": \"10293\",\n  \"amount_cents\": 67,\n  \"status\": \"SUCCEEDED\"\n}",
		SetVars: map[string]string{"refundId": "rf_90821"},
	}
	s.HTTPResponses["api/refunds.http"] = &httpc.Response{
		Status: 409, StatusText: "409 Conflict", DurationMs: 28, SizeBytes: 94,
		Headers: [][2]string{{"Content-Type", "application/json"}},
		Body:    "{\n  \"error\": \"REFUND_ALREADY_SETTLED\",\n  \"message\": \"该退款单已进入清算，无法取消\"\n}",
	}

	// Seed Find Usages tab (PRD 4.15)
	s.FindTabs = []FindTab{
		{
			ID: "ft1", Symbol: "Service.Refund", SubNote: "由 (*service).Refund 转到接口方法",
			Usages: []nav.Usage{
				{Kind: nav.KindImpl, File: "internal/refund/service.go", Line: 5, Col: 18, Text: "func (s *service) Refund(orderID string, items []Item) (int64, error)", Enclosing: "(*service).Refund"},
				{Kind: nav.KindProd, File: "internal/refund/handler.go", Line: 25, Col: 14, Text: "amt, err := h.svc.Refund(req.OrderID, req.Items)", Enclosing: "(*Handler).ServeHTTP"},
				{Kind: nav.KindTest, File: "internal/refund/calc_test.go", Line: 28, Col: 12, Text: "got, err := CalcRefund(tc.total, tc.discount, tc.items)", Enclosing: "TestCalcRefund_Partial"},
				{Kind: nav.KindComment, File: "internal/refund/calc.go", Line: 13, Col: 4, Text: "// CalcRefund computes the refundable amount in cents", Enclosing: "CalcRefund"},
				{Kind: nav.KindString, File: "internal/jobs/reconcile.go", Line: 6, Col: 18, Text: "log.Println(\"reconcile refund remainder check\")", Enclosing: "ReconcileDaily"},
			},
		},
	}

	s.TermSessions = []*TermSession{
		{
			ID: "term-wt", Title: "Local", Cwd: "~/.omni/worktrees/omni-wt-refund", Branch: "fix/refund-precision",
			Blocks: []TermBlock{
				{
					ID: "blk-seed-1", Cwd: "~/.omni/worktrees/omni-wt-refund", Branch: "fix/refund-precision",
					Command: "go test -race ./internal/refund/...", ExitCode: 0, DurationMs: 184,
					Output: []TermLine{
						{Kind: "ok", Text: "ok  \tacme.internal/order-service/internal/refund\t0.184s"},
					},
				},
			},
			History: []string{"go test -race ./internal/refund/..."},
			HistIdx: 1,
		},
		{
			ID: "term-run", Title: "运行: TestCalcRefund_Partial", Cwd: "~/.omni/worktrees/omni-wt-refund", Branch: "fix/refund-precision", NoInput: true,
			Blocks: []TermBlock{
				{
					ID: "blk-seed-2", Cwd: "~/.omni/worktrees/omni-wt-refund", Branch: "fix/refund-precision",
					Command: "go test -race -count=1 ./internal/refund -run ^TestCalcRefund_Partial$", ExitCode: 0, DurationMs: 42,
					Output: []TermLine{
						{Kind: "ok", Text: "--- PASS: TestCalcRefund_Partial (0.00s)"},
						{Kind: "ok", Text: "PASS (exit code 0)"},
					},
				},
			},
		},
	}
}

func seedAutomationsWorkflowsExts(s *AppState) {
	s.Automations = []*Automation{
		{ID: "a1", Name: "每日依赖安全巡检", Projects: []string{"order-service", "payment-gateway"}, Desc: "检查 Go 模块 CVE 漏洞并在独立 Worktree 自动修复与提 PR", Human: "工作日 09:00", Cron: "0 9 * * 1-5", Provider: "codex", Model: "gpt-5-codex", Env: "Worktree", Out: "开 PR + 收件箱", Enabled: true, LastOK: true, LastText: "今天 09:00 · 修复 1 个漏洞", NextText: "明天 09:00"},
		{ID: "a2", Name: "夜间失败测试修复", Projects: []string{"order-service"}, Desc: "拉取 main 最新代码跑全量单测，定位并尝试修复失败用例", Human: "每天 02:00", Cron: "0 2 * * *", Provider: "claude", Model: "claude-sonnet-5-5", Env: "Worktree", Out: "收件箱", Enabled: true, LastOK: true, LastText: "今天 02:00 · 无失败用例", NextText: "明天 02:00"},
		{ID: "a3", Name: "线上错误日志巡检", Projects: []string{"order-service"}, Desc: "只读巡检 prod-api-01 最近 30 分钟错误日志，聚合新异常类型", Human: "每 30 分钟", Cron: "*/30 * * * *", Provider: "corp", Model: "claude-haiku-5-5", Env: "只读 · SSH", Out: "Slack #order-alerts", Enabled: true, LastOK: false, LastText: "10:30 · 新错误 1 类", NextText: "11:00"},
		{ID: "a4", Name: "周五 PR 周报", Projects: []string{"order-service", "admin-web"}, Desc: "汇总本周已合并 PR、关键风险点与未解决评论", Human: "每周五 17:30", Cron: "30 17 * * 5", Provider: "deepseek", Model: "deepseek-chat", Env: "只读", Out: "Slack #team-order", Enabled: false, LastOK: true, LastText: "上周五 · 已发送", NextText: "已暂停"},
	}

	s.Bots = []*BotIntegration{
		{ID: "slack", Name: "Slack", Color: "#4a154b", Status: "已连接 · Socket Mode", Connected: true},
		{ID: "feishu", Name: "飞书", Color: "#3370ff", Status: "已连接 · 长连接", Connected: true},
		{ID: "dingtalk", Name: "钉钉", Color: "#0089ff", Status: "未连接", Connected: false},
		{ID: "wecom", Name: "企业微信", Color: "#07c160", Status: "未连接", Connected: false},
		{ID: "github", Name: "GitHub App", Color: "#24292f", Status: "已安装 · 6 个仓库", Connected: true},
	}

	s.Triggers = []*Trigger{
		{ID: "g1", Name: "GitHub", Icon: "git-pull-request", When: "PR 评论中 @omni", Then: "运行工作流「PR 多模型审查」并回复评论", Provider: "antigravity", Model: "gemini-3-pro", Enabled: true},
		{ID: "g2", Name: "Slack / 飞书 Bot", Icon: "bot", When: "频道中 @Omni 或私信 Bot", Then: "在对应项目创建线程，结果回帖到原消息", Provider: "claude", Model: "claude-sonnet-5-5", Enabled: true},
		{ID: "g3", Name: "Sentry Webhook", Icon: "siren", When: "order-service 出现新的 error 级问题", Then: "运行工作流「线上告警诊断」", Provider: "claude", Model: "claude-opus-5-5", Webhook: "https://relay.acme.internal/hooks/omni/wh_9a2f", Enabled: true},
		{ID: "g4", Name: "Git Hook", Icon: "git-commit-horizontal", When: "推送到 main", Then: "生成变更摘要并更新 CHANGELOG", Provider: "deepseek", Model: "deepseek-chat", Enabled: false},
		{ID: "g5", Name: "文件监听", Icon: "file-search", When: "migrations/*.sql 发生变更", Then: "让 Agent 检查迁移脚本的锁表风险", Provider: "corp", Model: "claude-sonnet-5-5", Enabled: true},
	}

	s.Inbox = []*InboxItem{
		{ID: "i1", Title: "发现新错误：refund amount mismatch（12 次）", Source: "线上错误日志巡检", Time: "10:30", OK: false, Unread: true, ThreadID: "t1"},
		{ID: "i2", Title: "已修复 grpc-go 已知漏洞，PR 等待审查", Source: "每日依赖安全巡检", Time: "09:04", OK: true, Unread: true, ThreadID: "t3"},
		{ID: "i3", Title: "main 分支无失败用例", Source: "夜间失败测试修复", Time: "02:01", OK: true, Unread: true},
		{ID: "i4", Title: "本周合并 14 个 PR，2 个风险项", Source: "周五 PR 周报", Time: "上周五", OK: true, Unread: false},
	}

	s.Workflows = []*workflow.Workflow{
		{
			ID: "wf1", Name: "需求到 PR 流水线", Desc: "从需求拆解、编码、自测重试到人工审批与自动开 PR 的标准研发工作流", Version: 3, Published: true, LastRun: "12 分钟前 · 成功",
			Defaults: workflow.Defaults{Model: "claude-opus-5-5", Concurrency: 3, CostCapUSD: 5.0},
			Nodes: []workflow.Node{
				{ID: "n1", Type: "trigger", Label: "需求触发", Icon: "hand", X: 260, Y: 30, Detail: "手动 / /workflow"},
				{ID: "n2", Type: "agent", Label: "架构规划 Agent", Icon: "map", X: 260, Y: 120, Provider: "claude", Model: "claude-opus-5-5", Effort: "极高", Prompt: "分析需求并输出改动计划与风险评估", Tools: []string{"读文件", "搜索", "Git"}, Perm: "ro", Env: "worktree"},
				{ID: "n3", Type: "agent", Label: "编码实现 Agent", Icon: "bot", X: 260, Y: 220, Provider: "codex", Model: "gpt-5-codex", Effort: "高", Prompt: "按 {{n2.plan}} 在独立 Worktree 实现代码与单测", Tools: []string{"读文件", "写文件", "Shell", "Git"}, Perm: "auto", Env: "worktree"},
				{ID: "n4", Type: "tool", Label: "运行 go test -race", Icon: "square-terminal", X: 260, Y: 320, Detail: "go test -race ./..."},
				{ID: "n5", Type: "cond", Label: "测试全部通过？", Icon: "split", X: 260, Y: 420, Expr: "n4.exitCode == 0"},
				{ID: "n6", Type: "agent", Label: "自动修复 Agent", Icon: "flask-conical", X: 530, Y: 320, Provider: "claude", Model: "claude-sonnet-5-5", Effort: "高", Prompt: "根据失败日志 {{n4.output}} 修复代码"},
				{ID: "n7", Type: "human", Label: "人工审查审批", Icon: "user-check", X: 260, Y: 530, Detail: "审批人 @tech-lead · 超时 30m"},
				{ID: "n8", Type: "output", Label: "创建 PR 并通知", Icon: "git-pull-request-arrow", X: 260, Y: 630, Detail: "GitHub PR + Slack"},
			},
			Edges: []workflow.Edge{
				{From: "n1", To: "n2"},
				{From: "n2", To: "n3"},
				{From: "n3", To: "n4"},
				{From: "n4", To: "n5"},
				{From: "n5", To: "n7", Label: "是", Branch: "yes"},
				{From: "n5", To: "n6", Label: "否", Branch: "no"},
				{From: "n6", To: "n4", Label: "重试", Loop: true, MaxIterations: 2},
				{From: "n7", To: "n8"},
			},
		},
		{
			ID: "wf2", Name: "线上告警诊断", Desc: "Sentry Webhook 触发：只读排查 SSH 日志与只读库并给出根因报告", Version: 5, Published: true, LastRun: "昨天 · 成功",
			Defaults: workflow.Defaults{Model: "claude-opus-5-5", Concurrency: 2, CostCapUSD: 3.0},
			Nodes: []workflow.Node{
				{ID: "a1", Type: "trigger", Label: "Sentry Webhook", Icon: "webhook", X: 220, Y: 30},
				{ID: "a2", Type: "agent", Label: "日志与 DB 诊断", Icon: "scan-search", X: 220, Y: 130, Provider: "claude", Model: "claude-opus-5-5", Effort: "高", Perm: "ro"},
				{ID: "a3", Type: "human", Label: "值班确认方案", Icon: "user-check", X: 220, Y: 240},
				{ID: "a4", Type: "output", Label: "回帖到告警群", Icon: "bell", X: 220, Y: 350},
			},
			Edges: []workflow.Edge{{From: "a1", To: "a2"}, {From: "a2", To: "a3"}, {From: "a3", To: "a4"}},
		},
		{
			ID: "wf3", Name: "PR 多模型审查", Desc: "并行调用 Claude、Codex、Gemini 三个模型审查同一 PR 并汇总结论", Version: 2, Published: true, LastRun: "35 分钟前 · 成功",
			Defaults: workflow.Defaults{Model: "gemini-2.5-pro", Concurrency: 3, CostCapUSD: 2.0},
			Nodes: []workflow.Node{
				{ID: "r1", Type: "trigger", Label: "PR @omni 评论", Icon: "git-pull-request", X: 280, Y: 30},
				{ID: "r2", Type: "agent", Label: "Claude 安全审查", Icon: "bot", X: 40, Y: 150, Provider: "claude", Model: "claude-opus-5-5"},
				{ID: "r3", Type: "agent", Label: "Codex 边界审查", Icon: "bot", X: 280, Y: 150, Provider: "codex", Model: "gpt-5-codex"},
				{ID: "r4", Type: "agent", Label: "Antigravity 架构审查", Icon: "bot", X: 520, Y: 150, Provider: "antigravity", Model: "gemini-3-pro"},
				{ID: "r5", Type: "output", Label: "汇总并回帖 PR", Icon: "bell", X: 280, Y: 280},
			},
			Edges: []workflow.Edge{{From: "r1", To: "r2"}, {From: "r1", To: "r3"}, {From: "r1", To: "r4"}, {From: "r2", To: "r5"}, {From: "r3", To: "r5"}, {From: "r4", To: "r5"}},
		},
	}

	s.Skills = []*Skill{
		{ID: "s1", Name: "go-table-test", Desc: "生成符合项目规范的 Go 表驱动单元测试与子测试命名", Scope: "团队", Source: "~/.omni/skills/go-table-test/SKILL.md", Enabled: true},
		{ID: "s2", Name: "money-safety", Desc: "检查金额字段是否使用 int64 分、禁止浮点舍入误差", Scope: "项目 · order-service", Source: ".omni/skills/money-safety/SKILL.md", Enabled: true},
		{ID: "s3", Name: "conventional-commit", Desc: "按 Conventional Commits 规范自动生成提交信息与作用域", Scope: "全局", Source: "~/.omni/skills/conventional-commit/SKILL.md", Enabled: true},
		{ID: "s4", Name: "sql-readonly-guard", Desc: "在生产数据源上只生成带 LIMIT 的只读诊断查询", Scope: "全局", Source: "~/.omni/skills/sql-readonly-guard/SKILL.md", Enabled: true},
		{ID: "s5", Name: "incident-triage", Desc: "按 SRE 排障手册分析 5xx 告警与慢查询指标", Scope: "团队", Source: "~/.omni/skills/incident-triage/SKILL.md", Enabled: false},
	}
	s.InitSkillMarketplace()

	s.Extensions = []*VSCodeExt{
		{ID: "golang.go", Name: "Go", Publisher: "Go Team", Abbr: "Go", Color: "#00add8", Desc: "gopls 语言服务、Delve 调试适配器与测试运行支持", Downloads: "15.2M", Rating: "4.8", Verified: true, Installed: true, Enabled: true, Compat: "full", CompatMsg: "完全兼容（原生 LSP + DAP）", Contribs: []string{"gopls LSP", "dlv DAP", "测试发现"}, Lang: "go"},
		{ID: "redhat.vscode-yaml", Name: "YAML", Publisher: "Red Hat", Abbr: "YM", Color: "#cb171e", Desc: "YAML Schema 校验、自动补全与悬停文档", Downloads: "19.8M", Rating: "4.6", Verified: true, Installed: true, Enabled: true, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"YAML LSP", "Schema 校验"}},
		{ID: "eamodio.gitlens", Name: "GitLens", Publisher: "GitKraken", Abbr: "GL", Color: "#a98bff", Desc: "Git 增强命令、文件历史树与提交装饰", Downloads: "34.1M", Rating: "4.5", Verified: true, Installed: true, Enabled: true, Compat: "partial", CompatMsg: "部分兼容：命令与树视图可用；图形 Webview 面板在原生模式下不可用", Contribs: []string{"命令", "树视图", "装饰"}},
		{ID: "usernamehw.errorlens", Name: "Error Lens", Publisher: "Alexander", Abbr: "EL", Color: "#f2646a", Desc: "在行尾实时高亮显示诊断错误与警告", Downloads: "11.4M", Rating: "4.9", Verified: true, Installed: true, Enabled: true, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"行内诊断装饰"}},
		{ID: "ms-python.python", Name: "Python", Publisher: "Open VSX", Abbr: "Py", Color: "#3776ab", Desc: "Python 虚拟环境识别、测试发现与任务集成", Downloads: "120M", Rating: "4.6", Verified: true, Installed: true, Enabled: true, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"解释器管理", "pytest"}, Lang: "python"},
		{ID: "detachhead.basedpyright", Name: "basedpyright", Publisher: "DetachHead", Abbr: "BP", Color: "#3fb6c8", Desc: "开源 Python 静态类型检查与语言服务器（替代 Pylance）", Downloads: "1.9M", Rating: "4.9", Verified: true, Installed: true, Enabled: true, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"Python LSP"}, Lang: "python"},
		{ID: "ms-python.debugpy", Name: "Python Debugger", Publisher: "Open VSX", Abbr: "DB", Color: "#4cc38a", Desc: "基于 debugpy 的 Python DAP 调试适配器", Downloads: "24.5M", Rating: "4.7", Verified: true, Installed: true, Enabled: true, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"debugpy DAP"}, Lang: "python"},
		{ID: "charliermarsh.ruff", Name: "Ruff", Publisher: "Astral", Abbr: "Rf", Color: "#e6b450", Desc: "极速 Python Linter 与格式化语言服务器", Downloads: "6.2M", Rating: "4.9", Verified: true, Installed: true, Enabled: true, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"Ruff LSP", "格式化"}, Lang: "python"},
		{ID: "vitest.explorer", Name: "Vitest", Publisher: "Vitest", Abbr: "Vt", Color: "#729b1b", Desc: "Vitest 测试装订区运行与覆盖率支持", Downloads: "3.4M", Rating: "4.8", Verified: true, Installed: true, Enabled: true, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"测试运行", "覆盖率"}, Lang: "ts"},
		{ID: "redhat.java", Name: "Language Support for Java", Publisher: "Red Hat", Abbr: "Jv", Color: "#f0883e", Desc: "Eclipse JDT.LS Java 语言服务器（含 Spring Boot 识别）", Downloads: "28.4M", Rating: "4.5", Verified: true, Installed: false, Compat: "full", CompatMsg: "完全兼容（语言包清单）", Contribs: []string{"jdtls LSP", "Maven/Gradle"}, Lang: "java"},
		{ID: "vscjava.vscode-java-debug", Name: "Debugger for Java", Publisher: "Open VSX", Abbr: "JD", Color: "#e6b450", Desc: "Java DAP 调试插件（默认端口 5005）", Downloads: "24.1M", Rating: "4.6", Verified: true, Installed: false, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"java-debug DAP"}, Lang: "java"},
		{ID: "rust-lang.rust-analyzer", Name: "rust-analyzer", Publisher: "rust-lang", Abbr: "Rs", Color: "#dea584", Desc: "Rust 语言服务器与宏展开支持", Downloads: "8.9M", Rating: "4.9", Verified: true, Installed: false, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"rust-analyzer LSP"}, Lang: "rust"},
		{ID: "zxh404.vscode-proto3", Name: "vscode-proto3", Publisher: "zxh404", Abbr: "Pb", Color: "#6f8cff", Desc: "Protocol Buffers 语法与跳转支持", Downloads: "2.3M", Rating: "4.5", Verified: false, Installed: false, Compat: "full", CompatMsg: "完全兼容", Contribs: []string{"Protobuf 高亮"}},
	}

	s.MCPServers = []*MCPServer{
		{ID: "mcp-gh", Name: "GitHub", Transport: "HTTP", Tools: 42, Scope: "全局", Status: "connected", Enabled: true},
		{ID: "mcp-jira", Name: "Jira", Transport: "HTTP", Tools: 18, Scope: "全局", Status: "connected", Enabled: true},
		{ID: "mcp-sentry", Name: "Sentry", Transport: "HTTP", Tools: 12, Scope: "order-service", Status: "auth", Enabled: true},
		{ID: "mcp-pg", Name: "Postgres（只读）", Transport: "stdio", Tools: 4, Scope: "order-service", Status: "connected", Enabled: true},
		{ID: "mcp-pw", Name: "Playwright", Transport: "stdio", Tools: 21, Scope: "admin-web", Status: "stopped", Enabled: false},
		{ID: "mcp-slack", Name: "Slack", Transport: "HTTP", Tools: 9, Scope: "全局", Status: "connected", Enabled: true},
	}
}

func seedRunConfigsAndSettings(s *AppState) {
	s.RunConfigs = []runcfg.RunConfig{
		{
			ID: "rc_test_partial", Name: "TestCalcRefund_Partial", Type: "gotest", Project: "order-service",
			Target: "local", Shared: true, IncludeSysEnv: true,
			Env:          []runcfg.EnvVar{{Name: "DB_DSN", Value: "••••", Secret: true}},
			BeforeLaunch: []runcfg.BeforeTask{{Kind: "gotool", Args: "generate ./..."}},
			Log:          runcfg.LogOptions{ShowStdout: true, ShowStderr: true},
			Agent:        runcfg.AgentAccess{AllowRun: true, AllowDebugRead: true, Approve: "remoteOnly", AutoAnalyzeOnFail: true},
			Params:       map[string]any{"kind": "package", "package": "./internal/refund", "pattern": "^TestCalcRefund_Partial$", "toolArgs": "-race -count=1"},
		},
		{
			ID: "rc_build_order", Name: "order-service (main)", Type: "gobuild", Project: "order-service",
			Target: "local", AllowParallel: false, IncludeSysEnv: true,
			Agent:  runcfg.AgentAccess{AllowRun: true, AllowDebugRead: true, Approve: "never"},
			Params: map[string]any{"package": "./cmd/order-service", "progArgs": "--port=8080"},
		},
		{
			ID: "rc_remote_dlv", Name: "Remote Delve (staging)", Type: "remote", Project: "order-service",
			Target: "ssh:staging-api",
			Agent:  runcfg.AgentAccess{AllowRun: false, AllowDebugRead: true, Approve: "always"},
			Params: map[string]any{"host": "10.24.9.20", "port": "2345"},
		},
		{
			ID: "rc_http_refund", Name: "HTTP: 部分退款回归", Type: "http", Project: "order-service",
			Target: "local",
			Params: map[string]any{"file": "api/orders.http", "env": "dev", "request": "部分退款"},
		},
		{
			ID: "rc_compose", Name: "docker-compose (deps)", Type: "compose", Project: "order-service",
			Target: "local",
			Params: map[string]any{"file": "docker-compose.yml", "services": "postgres redis"},
		},
		{
			ID: "rc_npm_web", Name: "admin-web: dev", Type: "npm", Project: "admin-web",
			Target: "local",
			Params: map[string]any{"script": "dev"},
		},
		{
			ID: "rc_junit", Name: "PointsServiceTest", Type: "junit", Project: "loyalty-service",
			Target: "local",
			Params: map[string]any{"class": "com.acme.loyalty.PointsServiceTest"},
		},
		{
			ID: "rc_pytest", Name: "pytest: scoring", Type: "pytest", Project: "risk-engine",
			Target: "local",
			Params: map[string]any{"target": "tests/test_scoring.py", "args": "-v"},
		},
	}

	s.Settings = initSettingsSession(s)
}

func initSettingsSession(s *AppState) *settings.Session {
	defs := []settings.Def{
		// Omni · general
		{ID: "app.reopenLast", Page: "general", Title: "启动时恢复上次的项目与线程", Desc: "包括打开的文件、工具窗口布局与 Agent 会话", Scope: settings.ScopeGlobal, Default: true, Keywords: "startup reopen restore session"},
		{ID: "app.defaultProjectDir", Page: "general", Title: "默认项目目录", Desc: "「打开」与「克隆」时默认使用的位置", Scope: settings.ScopeGlobal, Default: "~/work", Keywords: "directory clone open folder"},
		{ID: "app.locale", Page: "general", Title: "界面语言", Desc: "即时切换简体中文 / English", Scope: settings.ScopeGlobal, Default: "简体中文", Instant: true, Keywords: "language locale 中文 English"},
		{ID: "app.openFileWith", Page: "general", Title: "打开文件的方式", Desc: "点击线程中的文件或 Diff 时", Scope: settings.ScopeGlobal, Default: "omni", Keywords: "editor goland vscode cursor"},
		{ID: "composer.send", Page: "general", Title: "发送消息", Desc: "多行输入时可以改为 ⌘⏎ 发送，避免误发", Scope: settings.ScopeGlobal, Default: "enter", Instant: true, Keywords: "enter cmd send message"},
		{ID: "app.keepAwake", Page: "general", Title: "保持唤醒", Desc: "有 Agent 或自动化运行时阻止系统休眠", Scope: settings.ScopeGlobal, Default: false, Keywords: "sleep caffeinate awake"},
		{ID: "app.menuBar", Page: "general", Title: "在菜单栏显示 Omni", Desc: "显示运行中的线程数量，可以快速批准请求", Scope: settings.ScopeGlobal, Default: true, Keywords: "menubar tray status"},
		{ID: "app.updateChannel", Page: "general", Title: "更新通道", Desc: "稳定版或预览版", Scope: settings.ScopeGlobal, Default: "稳定版", Keywords: "update channel beta stable"},

		// Omni · appearance
		{ID: "ui.theme", Page: "appearance", Title: "主题", Desc: "深色 / 浅色 / 跟随系统", Scope: settings.ScopeGlobal, Default: "dark", Instant: true, Keywords: "theme dark light system workbench.theme"},
		{ID: "ui.accent", Page: "appearance", Title: "强调色", Desc: "主按钮、选中态与活动工作区标识色", Scope: settings.ScopeGlobal, Default: "#6f8cff", Instant: true, Keywords: "accent color"},
		{ID: "ui.codeScheme", Page: "appearance", Title: "代码配色", Desc: "编辑器、Diff 与终端", Scope: settings.ScopeGlobal, Default: "Omni Dark", Keywords: "darcula github one dark scheme"},
		{ID: "ui.density", Page: "appearance", Title: "界面密度", Desc: "紧凑模式缩小行高与间距，接近 GoLand 的密度", Scope: settings.ScopeGlobal, Default: "normal", Instant: true, Keywords: "compact density"},
		{ID: "ui.fontSize", Page: "appearance", Title: "界面字号", Desc: "界面基础字体大小", Scope: settings.ScopeGlobal, Default: "13", Keywords: "font size ui"},
		{ID: "ui.chatWidth", Page: "appearance", Title: "对话区最大宽度", Desc: "对话流最大宽度", Scope: settings.ScopeGlobal, Default: "760px", Keywords: "chat width thread"},
		{ID: "ui.threadDetail", Page: "appearance", Title: "线程详细程度", Desc: "工具调用、命令输出在对话中的展示方式", Scope: settings.ScopeGlobal, Default: "normal", Instant: true, Keywords: "thread detail brief full"},
		{ID: "ui.showThinking", Page: "appearance", Title: "显示 Agent 的推理过程", Desc: "默认折叠，点击展开", Scope: settings.ScopeGlobal, Default: true, Keywords: "thinking reasoning"},

		// Omni · layout
		{ID: "ide.enabled", Page: "layout", Title: "启用 IDE 模块", Desc: "关闭后隐藏右侧编辑器、工具条与运行/调试区，切换为纯 Agent 极简工作台", Scope: settings.ScopeGlobal, Default: true, Instant: true, Keywords: "ide module disable hide pure agent mode"},
		{ID: "layout.followThread", Page: "layout", Title: "切换线程时", Desc: "右侧 IDE 切到线程所在的工作区（项目 + Worktree）", Scope: settings.ScopeGlobal, Default: "follow", Keywords: "workspace follow lock thread"},
		{ID: "layout.kbDelay", Page: "layout", Title: "在侧栏用键盘浏览线程时", Desc: "停留片刻或按回车后才切换右侧，避免频繁切换", Scope: settings.ScopeGlobal, Default: "停留 300 毫秒后", Keywords: "keyboard delay sidebar"},

		// Omni · notify
		{ID: "notify.system", Page: "notify", Title: "发送系统通知", Desc: "系统通知在 Omni 不在前台时发送", Scope: settings.ScopeGlobal, Default: "unfocused", Instant: true, Keywords: "notifications.system"},
		{ID: "notify.agentDone", Page: "notify", Title: "Agent 完成任务", Desc: "后台线程完成时提醒", Scope: settings.ScopeGlobal, Default: true},
		{ID: "notify.agentApproval", Page: "notify", Title: "Agent 需要批准", Desc: "包括命令执行、网络访问与生产资源操作", Scope: settings.ScopeGlobal, Default: true},
		{ID: "notify.autoFail", Page: "notify", Title: "自动化运行失败", Desc: "定时任务、事件触发的运行出错时", Scope: settings.ScopeGlobal, Default: true},
		{ID: "notify.reviewComment", Page: "notify", Title: "有新的审查评论", Desc: "PR 上的评论与 @omni 提及", Scope: settings.ScopeGlobal, Default: false},
		{ID: "notify.sound", Page: "notify", Title: "播放提示音", Desc: "收到通知时播放提示音", Scope: settings.ScopeGlobal, Default: false},
		{ID: "notify.dndStart", Page: "notify", Title: "勿扰时段开始", Desc: "这段时间内只记录到收件箱", Scope: settings.ScopeGlobal, Default: "22:00", Keywords: "dnd quiet hours"},
		{ID: "notify.dndEnd", Page: "notify", Title: "勿扰时段结束", Desc: "这段时间内只记录到收件箱", Scope: settings.ScopeGlobal, Default: "08:00", Keywords: "dnd quiet hours"},

		// Omni · keymap
		{ID: "keymap.scheme", Page: "keymap", Title: "快捷键方案", Desc: "默认采用 GoLand 键位，并为 Agent 能力补充了专属快捷键", Scope: settings.ScopeGlobal, Default: "GoLand (macOS)", Instant: true, Keywords: "goland macos windows linux shortcut"},

		// Agent · models
		{ID: "models.route.chat", Page: "models", Title: "对话 / 编码默认模型", Desc: "新线程默认使用的 Agent", Scope: settings.ScopeGlobal, Default: "claude|claude-sonnet-5-5", Instant: true, Keywords: "agent.defaultProvider model routing"},
		{ID: "models.route.plan", Page: "models", Title: "规划与方案默认模型", Desc: "规划模式默认模型", Scope: settings.ScopeGlobal, Default: "claude|claude-opus-5-5"},
		{ID: "models.route.review", Page: "models", Title: "代码审查默认模型", Desc: "PR 与变更审查默认模型", Scope: settings.ScopeGlobal, Default: "antigravity|gemini-3-pro"},
		{ID: "models.route.commit", Page: "models", Title: "提交信息 / 摘要默认模型", Desc: "生成提交信息默认模型", Scope: settings.ScopeGlobal, Default: "claude|claude-haiku-5-5"},
		{ID: "models.route.complete", Page: "models", Title: "行内补全默认模型", Desc: "低延迟补全模型", Scope: settings.ScopeGlobal, Default: "codex|gpt-5-codex"},

		// Agent · agent
		{ID: "agent.defaultPerm", Page: "agent", Title: "审批策略", Desc: "只读 / 需批准 / 自动 / 完全访问", Scope: settings.ScopeGlobal, Default: "auto", Instant: true, Keywords: "agent.approval permission"},
		{ID: "agent.sandbox", Page: "agent", Title: "隔离方式", Desc: "Agent 执行命令时使用", Scope: settings.ScopeGlobal, Default: "macOS Seatbelt", Keywords: "sandbox seatbelt docker"},
		{ID: "agent.network", Page: "agent", Title: "允许访问网络", Desc: "关闭时，需要联网的命令（go mod download、npm install…）会请求批准", Scope: settings.ScopeGlobal, Default: false, Keywords: "network proxy internet"},
		{ID: "agent.writableDirs", Page: "agent", Title: "可写目录", Desc: "工作区之外，Agent 还可以写入的目录", Scope: settings.ScopeGlobal, Default: "/tmp, ~/.cache/go-build"},
		{ID: "agent.protectedPaths", Page: "agent", Title: "受保护路径", Desc: "Agent 不可写", Scope: settings.ScopeGlobal, Default: ".env*, **/secrets/**, deploy/prod/**, go.sum"},
		{ID: "agent.autoApproveCmds", Page: "agent", Title: "无需批准的命令", Desc: "白名单只读/测试命令", Scope: settings.ScopeGlobal, Default: "go test, make test, make lint, git status, git diff, go vet"},
		{ID: "agent.alwaysDenyCmds", Page: "agent", Title: "始终拒绝", Desc: "高危破坏性命令", Scope: settings.ScopeGlobal, Default: "rm -rf /, git push --force, kubectl delete, DROP TABLE"},

		// Agent · personal
		{ID: "personal.instructions", Page: "personal", Title: "自定义指令", Desc: "保存在 ~/.omni/AGENTS.md；每个线程开始时提供给 Agent", Scope: settings.ScopeGlobal, Default: "", Keywords: "AGENTS.md prompt custom"},
		{ID: "personal.replyLang", Page: "personal", Title: "回复语言", Desc: "Agent 回复语言偏好", Scope: settings.ScopeGlobal, Default: "跟随界面语言"},
		{ID: "personal.replyStyle", Page: "personal", Title: "回复风格", Desc: "简洁 / 均衡 / 详细", Scope: settings.ScopeGlobal, Default: "均衡"},
		{ID: "personal.rememberPrefs", Page: "personal", Title: "记住我的偏好", Desc: "Agent 从对话中总结偏好（如命名风格、常用命令），下次直接使用", Scope: settings.ScopeGlobal, Default: true},

		// Agent · mcp
		{ID: "mcp.requireApproval", Page: "mcp", Title: "Agent 调用 MCP 工具前需要批准", Desc: "只读工具（列表、查询）除外", Scope: settings.ScopeGlobal, Default: true, Keywords: "mcp approval tools"},

		// Agent · computeruse
		{ID: "computerUse.enabled", Page: "computeruse", Title: "启用 Computer Use（桌面感知与操控）", Desc: "允许 Agent 截取屏幕、读取前台窗口 UI 控件树并执行键鼠操作（受敏感应用黑名单与 Esc 急停保护）", Scope: settings.ScopeGlobal, Default: false, Instant: true, Keywords: "computer use desktop screen screenshot ax click macos"},
		{ID: "computerUse.requireApproval", Page: "computeruse", Title: "键鼠操控前始终要求人工确认", Desc: "开启后即使处于自动模式，点击/输入/快捷键也会先弹窗审批", Scope: settings.ScopeGlobal, Default: false, Instant: true, Keywords: "computer use approval confirm click type"},

		// Agent · voice
		{ID: "voice.engine", Page: "voice", Title: "语音识别与播报引擎", Desc: "默认使用 macOS 原生语音引擎（免配置），也支持切换至云端 OpenAI 兼容 Whisper + TTS", Scope: settings.ScopeGlobal, Default: "native", Instant: true, Keywords: "voice speech stt tts dictation whisper mic 语音 听写 对话"},
		{ID: "voice.locale", Page: "voice", Title: "语音识别语言", Desc: "用于语音输入与语音对话的识别语言", Scope: settings.ScopeGlobal, Default: "zh-CN", Instant: true, Keywords: "voice locale language chinese english 语音 语言"},
		{ID: "voice.autoSpeak", Page: "voice", Title: "语音对话自动播报 Agent 回复", Desc: "开启后，在语音对话模式下 Agent 回复完成将自动朗读，并在播报结束后继续聆听", Scope: settings.ScopeGlobal, Default: true, Instant: true, Keywords: "voice tts speak conversation auto 语音对话 播报"},

		// Agent · usage
		{ID: "usage.monthlyBudget", Page: "usage", Title: "每月预算上限", Desc: "所有按量计费的接入合计", Scope: settings.ScopeGlobal, Default: "3000", Keywords: "agent.budgetUSD budget cost"},
		{ID: "usage.alertAt", Page: "usage", Title: "达到预算的多少时提醒", Desc: "预算预警阈值", Scope: settings.ScopeGlobal, Default: "80%"},
		{ID: "usage.overBudget", Page: "usage", Title: "超出预算后", Desc: "超支处理策略", Scope: settings.ScopeGlobal, Default: "warn"},
		{ID: "usage.threadTokenLimit", Page: "usage", Title: "单个线程的 token 上限", Desc: "超过时暂停并询问是否继续，避免 Agent 陷入循环", Scope: settings.ScopeGlobal, Default: "1M"},
		{ID: "usage.automationDailyLimit", Page: "usage", Title: "自动化每天的花费上限", Desc: "定时任务和工作流单独计算", Scope: settings.ScopeGlobal, Default: "50"},

		// VCS · git
		{ID: "git.agentBranchPrefix", Page: "git", Title: "Agent 分支前缀", Desc: "Agent 新建分支和 Worktree 时使用，例如 omni/refund-precision", Scope: settings.ScopeGlobal, Default: "omni/"},
		{ID: "git.checkoutPolicy", Page: "git", Title: "签出时有未提交的改动", Desc: "在分支弹窗中签出其他分支时", Scope: settings.ScopeGlobal, Default: "ask", Instant: true, Keywords: "git.checkoutWithChanges smart worktree"},
		{ID: "git.update", Page: "git", Title: "更新项目的方式", Desc: "「更新项目」（⌘T）时", Scope: settings.ScopeGlobal, Default: "rebase", Instant: true, Keywords: "merge rebase pull"},
		{ID: "git.autoFetch", Page: "git", Title: "自动获取（fetch）", Desc: "后台更新远程分支，分支弹窗中的 ↓ 传入提交数更及时", Scope: settings.ScopeGlobal, Default: "每 15 分钟"},
		{ID: "git.commitInstr", Page: "git", Title: "提交信息指令", Desc: "Agent 生成提交信息时遵循", Scope: settings.ScopeGlobal, Default: ""},
		{ID: "git.prInstr", Page: "git", Title: "PR 说明指令", Desc: "Agent 生成 PR 说明时遵循", Scope: settings.ScopeGlobal, Default: ""},
		{ID: "git.preCommitCheck", Page: "git", Title: "提交前检查", Desc: "提交前运行 go vet / make lint，失败时阻止提交", Scope: settings.ScopeGlobal, Default: true},
		{ID: "git.draftPrAfterPush", Page: "git", Title: "推送后创建草稿 PR", Desc: "推送新分支后自动创建 Draft PR", Scope: settings.ScopeGlobal, Default: true},
		{ID: "git.blame.enabled", Page: "git", Title: "在代码行内显示 Git Blame", Desc: "在行尾显示最后修改这一行的作者、时间和提交信息，点击查看提交详情", Scope: settings.ScopeGlobal, Default: false, Instant: true, Keywords: "editor.inlineBlame blame"},

		// VCS · worktrees
		{ID: "worktree.dir", Page: "worktrees", Title: "位置", Desc: "Worktree 存放目录", Scope: settings.ScopeGlobal, Default: "~/.omni/worktrees"},
		{ID: "worktree.autoCleanMerged", Page: "worktrees", Title: "分支合并后自动清理", Desc: "删除 Worktree 目录，保留分支", Scope: settings.ScopeGlobal, Default: true},
		{ID: "worktree.idlePrompt", Page: "worktrees", Title: "闲置多久后提示清理", Desc: "自动清理提示周期", Scope: settings.ScopeGlobal, Default: "14 天"},
		{ID: "worktree.maxPool", Page: "worktrees", Title: "同时存在的 Worktree 上限", Desc: "达到上限时，新线程优先复用已合并的 Worktree", Scope: settings.ScopeGlobal, Default: "8"},
		{ID: "worktree.reuseMerged", Page: "worktrees", Title: "复用已合并的 Worktree", Desc: "重置到新分支后给下一个线程使用，保留依赖和构建缓存", Scope: settings.ScopeGlobal, Default: true},
		{ID: "worktree.writeConflict", Page: "worktrees", Title: "同一工作区有线程在写入时", Desc: "新线程或新消息要修改同一个工作区时", Scope: settings.ScopeGlobal, Default: "ask"},

		// VCS · env (project-scoped)
		{ID: "env.initScript", Page: "env", Title: "初始化脚本", Desc: "在新 Worktree 的根目录执行；失败时线程会显示日志并暂停", Scope: settings.ScopeProject, Default: ""},
		{ID: "env.defaultRun", Page: "env", Title: "新线程默认在哪里运行", Desc: "本地工作区 / 新 Worktree", Scope: settings.ScopeProject, Default: "local"},
		{ID: "env.afterWorktree", Page: "env", Title: "Worktree 线程完成后", Desc: "保留等待审查或自动合并", Scope: settings.ScopeProject, Default: "保留，等待审查"},

		// Editor · editor
		{ID: "editor.inlineComplete", Page: "editor", Title: "Agent 行内补全", Desc: "按 Tab 接受，⌥] 下一条建议", Scope: settings.ScopeGlobal, Default: true},
		{ID: "editor.completeModel", Page: "editor", Title: "补全模型", Desc: "低延迟优先，可选本地模型", Scope: settings.ScopeGlobal, Default: "codex|gpt-5-codex"},
		{ID: "editor.formatOnSave", Page: "editor", Title: "保存时运行 gofmt / goimports", Desc: "其他语言使用对应的格式化工具（prettier、ruff…）", Scope: settings.ScopeGlobal, Default: true},
		{ID: "editor.autoSave", Page: "editor", Title: "自动保存", Desc: "自动保存触发时机", Scope: settings.ScopeGlobal, Default: "切换窗口时"},
		{ID: "editor.agentMarkers", Page: "editor", Title: "显示 Agent 修改标记", Desc: "在装订区用颜色区分 Agent 与你自己的改动", Scope: settings.ScopeGlobal, Default: true},
		{ID: "editor.debugInlineValues", Page: "editor", Title: "调试时显示行内变量值", Desc: "在代码行尾显示当前变量值", Scope: settings.ScopeGlobal, Default: true},
		{ID: "editor.renderWhitespace", Page: "editor", Title: "显示空白字符", Desc: "渲染空格与制表符", Scope: settings.ScopeGlobal, Default: false},

		// Editor · font
		{ID: "editor.fontFamily", Page: "font", Title: "字体", Desc: "代码编辑器等宽字体", Scope: settings.ScopeGlobal, Default: "JetBrains Mono"},
		{ID: "editor.fontSize", Page: "font", Title: "字号", Desc: "代码编辑器与 Diff 视图字号", Scope: settings.ScopeGlobal, Default: "13"},
		{ID: "editor.lineHeight", Page: "font", Title: "行高", Desc: "代码行高倍率", Scope: settings.ScopeGlobal, Default: "1.6"},
		{ID: "editor.fontLigatures", Page: "font", Title: "连字", Desc: "例如 != 显示为 ≠", Scope: settings.ScopeGlobal, Default: false},
		{ID: "editor.colorScheme", Page: "font", Title: "编辑器配色", Desc: "与界面主题分开设置", Scope: settings.ScopeGlobal, Default: "跟随界面主题"},
		{ID: "editor.semanticHighlight", Page: "font", Title: "语义高亮", Desc: "按 LSP 的语义区分参数、字段和局部变量", Scope: settings.ScopeGlobal, Default: true},

		// Editor · navigation
		{ID: "nav.findBaseMethod", Page: "navigation", Title: "在实现方法上查找时按基方法查找", Desc: "例如在 (*service).Refund 上查找，改为查找接口方法 Service.Refund", Scope: settings.ScopeGlobal, Default: true},
		{ID: "nav.showTests", Page: "navigation", Title: "默认显示测试中的用法", Desc: "查找用法结果默认包含测试文件", Scope: settings.ScopeGlobal, Default: true},
		{ID: "nav.showComments", Page: "navigation", Title: "默认显示注释和字符串中的用法", Desc: "只做文本匹配，结果可能不是同一个符号", Scope: settings.ScopeGlobal, Default: true},
		{ID: "nav.gutterImplIcons", Page: "navigation", Title: "装订区显示实现图标", Desc: "接口方法旁的 ↓「有实现」，实现方法旁的 ↑「实现了」", Scope: settings.ScopeGlobal, Default: true},
		{ID: "nav.cmdHover", Page: "navigation", Title: "按住 ⌘ 悬停时显示浮层", Desc: "签名、所在位置和实现数量", Scope: settings.ScopeGlobal, Default: true},
		{ID: "nav.highlightUsages", Page: "navigation", Title: "光标停在符号上时高亮文件中的用法", Desc: "高亮当前文件内读写位置", Scope: settings.ScopeGlobal, Default: true},
		{ID: "nav.testDirs", Page: "navigation", Title: "额外的测试目录", Desc: "在 _test.go、tests/、*.test.ts 等默认约定之外", Scope: settings.ScopeProject, Default: "integration/, e2e/"},

		// Editor · codestyle
		{ID: "codestyle.formatOnSave", Page: "codestyle", Title: "格式化代码", Desc: "保存时自动格式化", Scope: settings.ScopeGlobal, Default: true, Keywords: "editor.formatOnSave"},
		{ID: "editor.formatOnSave.modifiedOnly", Page: "codestyle", Title: "只格式化修改过的行", Desc: "避免在老文件上产生大量无关的格式化改动", Scope: settings.ScopeGlobal, Default: false},
		{ID: "editor.organizeImportsOnSave", Page: "codestyle", Title: "整理导入", Desc: "删除未使用的导入，按分组排序", Scope: settings.ScopeGlobal, Default: true},
		{ID: "files.trimTrailingWhitespace", Page: "codestyle", Title: "删除行尾空格", Desc: "保存时清理多余尾随空格", Scope: settings.ScopeGlobal, Default: true},
		{ID: "files.insertFinalNewline", Page: "codestyle", Title: "文件末尾保留一个空行", Desc: "符合 POSIX 行尾规范", Scope: settings.ScopeGlobal, Default: true},
		{ID: "files.autoSave", Page: "codestyle", Title: "自动保存", Desc: "自动保存策略", Scope: settings.ScopeGlobal, Default: "focus"},
		{ID: "codestyle.go.fmt", Page: "codestyle", Title: "Go 格式化工具", Desc: "gofmt / gofumpt", Scope: settings.ScopeProject, Default: "gofmt"},
		{ID: "codestyle.go.imp", Page: "codestyle", Title: "Go 导入整理", Desc: "goimports / gopls", Scope: settings.ScopeProject, Default: "goimports"},
		{ID: "codestyle.go.lint", Page: "codestyle", Title: "Go 检查工具", Desc: "go vet / golangci-lint", Scope: settings.ScopeProject, Default: "golangci-lint"},
		{ID: "codestyle.java.fmt", Page: "codestyle", Title: "Java 格式化工具", Scope: settings.ScopeGlobal, Default: "google-java-format"},
		{ID: "codestyle.java.lint", Page: "codestyle", Title: "Java 检查工具", Scope: settings.ScopeGlobal, Default: "Checkstyle"},
		{ID: "codestyle.py.fmt", Page: "codestyle", Title: "Python 格式化工具", Scope: settings.ScopeGlobal, Default: "ruff format"},
		{ID: "codestyle.py.imp", Page: "codestyle", Title: "Python 导入整理", Scope: settings.ScopeGlobal, Default: "ruff (isort)"},
		{ID: "codestyle.py.lint", Page: "codestyle", Title: "Python 检查工具", Scope: settings.ScopeGlobal, Default: "ruff"},
		{ID: "codestyle.ts.fmt", Page: "codestyle", Title: "TypeScript 格式化工具", Scope: settings.ScopeGlobal, Default: "prettier"},
		{ID: "codestyle.ts.imp", Page: "codestyle", Title: "TypeScript 导入整理", Scope: settings.ScopeGlobal, Default: "eslint --fix"},
		{ID: "codestyle.ts.lint", Page: "codestyle", Title: "TypeScript 检查工具", Scope: settings.ScopeGlobal, Default: "eslint"},
		{ID: "agent.applySaveActions", Page: "codestyle", Title: "Agent 修改代码后也执行保存动作", Desc: "Agent 的改动和手写代码风格一致，Diff 中不会出现格式噪音", Scope: settings.ScopeGlobal, Default: true},
		{ID: "editor.saveActions.onError", Page: "codestyle", Title: "格式化或检查失败时", Desc: "保存或阻止保存", Scope: settings.ScopeGlobal, Default: "warn"},

		// Tools · extensions
		{ID: "extensions.source", Page: "extensions", Title: "扩展来源", Desc: "微软官方市场的使用条款限定在微软产品内，默认使用 Open VSX；也可配置企业私有市场", Scope: settings.ScopeGlobal, Default: "Open VSX Registry"},
		{ID: "extensions.host", Page: "extensions", Title: "扩展宿主", Desc: "独立 Node.js 进程运行，崩溃自动重启，不影响 Agent", Scope: settings.ScopeGlobal, Default: "独立进程"},
		{ID: "extensions.exposeToAgent", Page: "extensions", Title: "把扩展贡献的命令暴露给 Agent", Desc: "Agent 可调用扩展命令（如 Go: Generate Tests），默认需批准", Scope: settings.ScopeGlobal, Default: true},

		// Tools · terminal
		{ID: "term.shell", Page: "terminal", Title: "Shell", Desc: "默认终端 Shell", Scope: settings.ScopeGlobal, Default: "/bin/zsh"},
		{ID: "term.startDir", Page: "terminal", Title: "启动目录", Desc: "新终端默认工作目录", Scope: settings.ScopeGlobal, Default: "项目根目录"},
		{ID: "term.fontSize", Page: "terminal", Title: "字号", Desc: "终端等宽字号", Scope: settings.ScopeGlobal, Default: "12.5"},
		{ID: "term.agentRead", Page: "terminal", Title: "Agent 可以读取终端输出", Desc: "把最近的输出作为上下文（@终端），不会自动执行命令", Scope: settings.ScopeGlobal, Default: true},

		// Tools · run
		{ID: "run.saveBeforeRun", Page: "run", Title: "运行前保存所有文件", Scope: settings.ScopeGlobal, Default: true},
		{ID: "run.buildBeforeRun", Page: "run", Title: "运行前构建", Scope: settings.ScopeGlobal, Default: "changed"},
		{ID: "run.rerunPolicy", Page: "run", Title: "再次运行同一个配置时", Scope: settings.ScopeGlobal, Default: "restart", Keywords: "run.relaunch"},
		{ID: "run.onExit", Page: "run", Title: "进程退出后", Scope: settings.ScopeGlobal, Default: "keep"},
		{ID: "run.openBrowser", Page: "run", Title: "服务启动后打开浏览器", Desc: "运行配置检测到 HTTP 端口时", Scope: settings.ScopeGlobal, Default: false},
		{ID: "debug.adapter", Page: "run", Title: "调试器", Desc: "Go 使用 Delve；Java、Python、Node 使用 VS Code 扩展中的调试适配器", Scope: settings.ScopeGlobal, Default: "自动选择"},
		{ID: "debug.stopOnEntry", Page: "run", Title: "在程序入口暂停", Scope: settings.ScopeGlobal, Default: false},
		{ID: "debug.inlineValues", Page: "run", Title: "在代码行内显示变量值", Scope: settings.ScopeGlobal, Default: true},
		{ID: "debug.breakOnPanic", Page: "run", Title: "未捕获的异常 / panic 时暂停", Scope: settings.ScopeGlobal, Default: true},
		{ID: "agent.debugContext", Page: "run", Title: "Agent 可以读取调试状态", Desc: "调用栈、变量和断点可以作为上下文（# 引用断点）；Agent 不能自行继续执行", Scope: settings.ScopeGlobal, Default: true},
		{ID: "test.runOnSave", Page: "run", Title: "保存后运行相关测试", Desc: "只运行修改的文件所在包的测试", Scope: settings.ScopeGlobal, Default: false},
		{ID: "test.onFailure", Page: "run", Title: "测试失败时", Scope: settings.ScopeGlobal, Default: "notify"},
		{ID: "test.coverageGutter", Page: "run", Title: "显示覆盖率", Desc: "在编辑器行号旁标出未覆盖的行", Scope: settings.ScopeGlobal, Default: true},

		// Tools · database
		{ID: "database.result.jsonCell", Page: "database", Title: "JSON / JSONB 列", Desc: "「预览」显示类型徽标和紧凑预览，点击在 JSON 查看器中按树 / 表格 / 文本展开", Scope: settings.ScopeGlobal, Default: "preview", Instant: true, Keywords: "db.jsonPreview json"},
		{ID: "database.jsonViewer.defaultView", Page: "database", Title: "JSON 查看器默认视图", Desc: "对象数组适合「表格」", Scope: settings.ScopeGlobal, Default: "tree"},
		{ID: "database.result.pageSize", Page: "database", Title: "每次获取的行数", Desc: "滚动到底部时继续加载", Scope: settings.ScopeGlobal, Default: "500"},
		{ID: "database.result.nullText", Page: "database", Title: "NULL 显示为", Scope: settings.ScopeGlobal, Default: "NULL"},
		{ID: "database.result.timezone", Page: "database", Title: "时间显示", Scope: settings.ScopeGlobal, Default: "数据库原值"},
		{ID: "database.result.thousandsSeparator", Page: "database", Title: "数字使用千位分隔符", Scope: settings.ScopeGlobal, Default: false},
		{ID: "database.autoLimit", Page: "database", Title: "没有 LIMIT 的 SELECT 自动加上", Desc: "只影响控制台中的查询，不改 SQL 文件", Scope: settings.ScopeGlobal, Default: "LIMIT 500"},
		{ID: "database.transactionMode", Page: "database", Title: "默认事务模式", Scope: settings.ScopeGlobal, Default: "自动提交"},
		{ID: "database.confirmDml", Page: "database", Title: "执行 UPDATE / DELETE 前确认", Desc: "显示预计影响的行数；没有 WHERE 时始终确认", Scope: settings.ScopeGlobal, Default: true},
		{ID: "database.queryTimeout", Page: "database", Title: "查询超时", Scope: settings.ScopeGlobal, Default: "60 秒"},
		{ID: "database.agent.prodAccess", Page: "database", Title: "prod 默认访问级别", Scope: settings.ScopeGlobal, Default: "只读查询"},
		{ID: "database.agent.prodMask", Page: "database", Title: "prod 查询结果发给模型前", Scope: settings.ScopeGlobal, Default: "脱敏后发送"},
		{ID: "database.agent.stagingAccess", Page: "database", Title: "staging 默认访问级别", Scope: settings.ScopeGlobal, Default: "读写（需审批）"},
		{ID: "database.agent.stagingMask", Page: "database", Title: "staging 查询结果发给模型前", Scope: settings.ScopeGlobal, Default: "原样发送"},
		{ID: "database.agent.localAccess", Page: "database", Title: "local 默认访问级别", Scope: settings.ScopeGlobal, Default: "读写"},
		{ID: "database.agent.localMask", Page: "database", Title: "local 查询结果发给模型前", Scope: settings.ScopeGlobal, Default: "原样发送"},
		{ID: "database.agent.maskColumns", Page: "database", Title: "脱敏的列", Desc: "结果中这些列的值在发给模型前替换为 ***；支持通配符", Scope: settings.ScopeProject, Default: "phone, id_card, email, address, *_token, *_secret"},

		// Tools · http
		{ID: "http.tree.groupBy", Page: "http", Title: "文件树默认分组", Desc: "HTTP 客户端左侧的请求文件树", Scope: settings.ScopeGlobal, Default: "dir", Instant: true},
		{ID: "http.scan.include", Page: "http", Title: "扫描范围", Desc: "在这些位置查找 .http / .rest 文件", Scope: settings.ScopeProject, Default: "api/**, test/http/**, **/*.rest", Keywords: "http.scanGlob"},
		{ID: "http.tree.showStatus", Page: "http", Title: "在文件树中显示请求的最近状态", Scope: settings.ScopeGlobal, Default: true},
		{ID: "http.defaultEnv", Page: "http", Title: "默认环境", Desc: "打开项目时使用", Scope: settings.ScopeProject, Default: "dev"},
		{ID: "http.timeout", Page: "http", Title: "请求超时", Scope: settings.ScopeGlobal, Default: "30 秒"},
		{ID: "http.followRedirects", Page: "http", Title: "跟随重定向", Scope: settings.ScopeGlobal, Default: true},
		{ID: "http.verifySsl", Page: "http", Title: "校验 SSL 证书", Desc: "使用自签名证书的内部服务可以关闭", Scope: settings.ScopeGlobal, Default: true},
		{ID: "http.proxy", Page: "http", Title: "代理", Scope: settings.ScopeGlobal, Default: "跟随系统"},
		{ID: "http.cookies", Page: "http", Title: "保存 Cookie", Desc: "同一环境的请求之间共享 Cookie", Scope: settings.ScopeGlobal, Default: true},
		{ID: "http.history", Page: "http", Title: "响应历史", Desc: "保存在 ~/.omni/http-history", Scope: settings.ScopeGlobal, Default: "最近 50 次"},
		{ID: "http.response.formatJson", Page: "http", Title: "JSON 响应自动格式化", Scope: settings.ScopeGlobal, Default: true},
		{ID: "http.response.foldSize", Page: "http", Title: "响应体超过多大时折叠", Scope: settings.ScopeGlobal, Default: "5 MB"},

		// Tools · ssh
		{ID: "ssh.auth", Page: "ssh", Title: "认证方式", Scope: settings.ScopeGlobal, Default: "SSH Agent（推荐）"},
		{ID: "ssh.keepAlive", Page: "ssh", Title: "保持连接", Desc: "每 30 秒发送一次 keepalive", Scope: settings.ScopeGlobal, Default: true},
		{ID: "ssh.reconnect", Page: "ssh", Title: "断线后自动重连", Scope: settings.ScopeGlobal, Default: true},
		{ID: "sftp.doubleClick", Page: "ssh", Title: "双击文件时", Desc: "双击目录总是进入目录", Scope: settings.ScopeGlobal, Default: "preview", Instant: true, Keywords: "sftp doubleClick ssh preview"},
		{ID: "sftp.showHidden", Page: "ssh", Title: "默认显示隐藏文件", Desc: "以 . 开头的文件和目录", Scope: settings.ScopeGlobal, Default: false},
		{ID: "sftp.downloadDir", Page: "ssh", Title: "下载位置", Scope: settings.ScopeGlobal, Default: "~/Downloads"},
		{ID: "sftp.conflict", Page: "ssh", Title: "遇到同名文件", Desc: "上传或下载时", Scope: settings.ScopeGlobal, Default: "keep"},
		{ID: "sftp.parallel", Page: "ssh", Title: "同时传输的文件数", Scope: settings.ScopeGlobal, Default: "2"},
		{ID: "sftp.downloadFolder", Page: "ssh", Title: "下载目录时", Scope: settings.ScopeGlobal, Default: "tar"},
		{ID: "ssh.agentPolicy", Page: "ssh", Title: "新主机的 Agent 策略", Desc: "每台主机可以单独设置", Scope: settings.ScopeGlobal, Default: "需审批"},
		{ID: "ssh.audit", Page: "ssh", Title: "记录操作审计日志", Desc: "保存在 ~/.omni/logs/ssh-audit.log", Scope: settings.ScopeGlobal, Default: true},

		// Data · privacy
		{ID: "privacy.telemetry", Page: "privacy", Title: "使用统计", Desc: "仅匿名功能使用次数，不含代码与提示词", Scope: settings.ScopeGlobal, Default: false},
		{ID: "privacy.retentionDays", Page: "privacy", Title: "线程记录保留", Scope: settings.ScopeGlobal, Default: "90 天"},

		// Data · advanced
		{ID: "advanced.maxFileMB", Page: "advanced", Title: "可以打开的最大文件", Desc: "超过后以只读、无高亮的方式打开", Scope: settings.ScopeGlobal, Default: "20"},
		{ID: "advanced.excludeDirs", Page: "advanced", Title: "索引时排除的目录", Scope: settings.ScopeGlobal, Default: "node_modules, vendor, .venv, dist"},
		{ID: "advanced.indexCores", Page: "advanced", Title: "后台索引使用的 CPU 核数", Scope: settings.ScopeGlobal, Default: "自动"},
		{ID: "advanced.warmWorkspaces", Page: "advanced", Title: "保持运行的语言服务", Desc: "当前工作区始终运行；其余工作区的语言服务休眠，只用缓存的索引支持搜索和跳转", Scope: settings.ScopeGlobal, Default: "2", Keywords: "worktree.warmLSP"},
		{ID: "advanced.lspMemoryBudget", Page: "advanced", Title: "语言服务内存预算", Desc: "超出时先停掉最久没用的工作区", Scope: settings.ScopeGlobal, Default: "3 GB"},
		{ID: "advanced.shareBaseIndex", Page: "advanced", Title: "同一项目的 Worktree 共用基础索引", Desc: "按文件内容哈希缓存；每个 Worktree 只额外索引与 main 不同的文件", Scope: settings.ScopeGlobal, Default: true},
		{ID: "advanced.bgDiagnostics", Page: "advanced", Title: "后台工作区的诊断", Scope: settings.ScopeGlobal, Default: "Agent 需要时再计算"},
		{ID: "advanced.contextBudget", Page: "advanced", Title: "单个线程的上下文预算", Desc: "超过后自动压缩较早的对话", Scope: settings.ScopeGlobal, Default: "自动"},
		{ID: "advanced.maxConcurrentThreads", Page: "advanced", Title: "同时运行的 Agent 线程上限", Scope: settings.ScopeGlobal, Default: "4"},
		{ID: "advanced.toolCallLogs", Page: "advanced", Title: "记录完整的工具调用日志", Desc: "用于排查问题，日志保存在 ~/.omni/logs", Scope: settings.ScopeGlobal, Default: false},
		{ID: "advanced.multiAgentWorkflow", Page: "advanced", Title: "多 Agent 协作（工作流画布中的并行节点）", Scope: settings.ScopeGlobal, Default: true},
	}

	return settings.NewSession(defs, nil, func(id string, v any) {
		switch id {
		case "app.locale":
			if str, ok := v.(string); ok {
				if str == "English" || str == "en" {
					s.Locale = "en"
				} else {
					s.Locale = "zh-CN"
				}
				i18n.Set(s.Locale)
			}
		case "ui.theme":
			if str, ok := v.(string); ok {
				if str == "light" {
					s.Layout.Theme = "light"
				} else {
					s.Layout.Theme = "dark"
				}
			}
		case "ide.enabled":
			if b, ok := v.(bool); ok && s.Layout.IDEDisabled != !b {
				s.Layout.SetIDEDisabled(!b)
				s.SaveLayout()
			}
		case "computerUse.enabled":
			if b, ok := v.(bool); ok {
				s.SetComputerUseEnabled(b)
			}
		case "computerUse.requireApproval":
			if b, ok := v.(bool); ok {
				s.SetComputerUseRequireApproval(b)
			}
		case "voice.engine":
			if str, ok := v.(string); ok {
				s.UpdateVoiceConfig(func(c *voice.Config) { c.Engine = str })
			}
		case "voice.locale":
			if str, ok := v.(string); ok {
				s.UpdateVoiceConfig(func(c *voice.Config) { c.Locale = str })
			}
		case "voice.autoSpeak":
			if b, ok := v.(bool); ok {
				s.UpdateVoiceConfig(func(c *voice.Config) { c.AutoSpeak = b })
			}
		case "ui.accent":
			if str, ok := v.(string); ok {
				s.Layout.Accent = str
			}
		case "git.blame.enabled":
			if b, ok := v.(bool); ok {
				s.BlameOn = b
			}
		case "git.checkoutPolicy":
			if str, ok := v.(string); ok {
				s.CheckoutChoice = str
			}
		case "database.result.jsonCell":
			if str, ok := v.(string); ok {
				s.DBRawJSON = (str == "raw")
			}
		case "http.tree.groupBy":
			if str, ok := v.(string); ok {
				s.HTTPTreeMode = str
			}
		case "sftp.showHidden":
			if b, ok := v.(bool); ok {
				s.SFTPShowHidden = b
			}
		case "agent.defaultPerm":
			if str, ok := v.(string); ok {
				s.ActivePerm = policy.Mode(str)
			}
		case "models.route.chat":
			if str, ok := v.(string); ok {
				if pID, mID, found := strings.Cut(str, "|"); found && pID != "" {
					if s.ActiveProv != pID || s.ActiveModel != mID {
						s.SelectAgentProvider(pID)
						if mID != "" {
							s.SelectModelForActiveAgent(mID)
						}
					}
				}
			}
		case "keymap.scheme":
			if str, ok := v.(string); ok {
				if str == "GoLand (Windows / Linux)" {
					s.KeymapScheme = "win"
				} else {
					s.KeymapScheme = "mac"
				}
			}
		}
	})
}
