/* Omni · Agent-first IDE 原型 —— 模拟数据（全部为演示用假数据） */
'use strict';

// 把 4 空格缩进转成 Tab（Go 代码风格）
const tabify = s => s.replace(/^(?: {4})+/gm, m => '\t'.repeat(m.length / 4));

/* ---------------- 模型接入：官方 CLI + 自定义 API ---------------- */
const PROVIDERS = [
  { id: 'claude', kind: 'cli', name: 'Claude Code', cmd: 'claude', version: '2.1.12', path: '/opt/homebrew/bin/claude', auth: '已登录 · Max 订阅', color: '#d97757', letter: 'C', status: 'ok', protocol: 'ACP · stream-json',
    models: [{ id: 'claude-opus-5-5', label: 'Opus 5.5' }, { id: 'claude-sonnet-5-5', label: 'Sonnet 5.5' }, { id: 'claude-haiku-5-5', label: 'Haiku 5.5' }] },
  { id: 'codex', kind: 'cli', name: 'Codex CLI', cmd: 'codex', version: '0.71.0', path: '/opt/homebrew/bin/codex', auth: '已登录 · ChatGPT 账号', color: '#10a37f', letter: 'X', status: 'ok', protocol: 'app-server · JSON-RPC',
    models: [{ id: 'gpt-5-codex', label: 'gpt-5-codex' }, { id: 'gpt-5', label: 'gpt-5' }] },
  { id: 'gemini', kind: 'cli', name: 'Gemini CLI', cmd: 'gemini', version: '0.20.1', path: '/usr/local/bin/gemini', auth: '已登录 · Google 账号', color: '#4f8cf7', letter: 'G', status: 'ok', protocol: 'ACP',
    models: [{ id: 'gemini-2.5-pro', label: 'Gemini 2.5 Pro' }, { id: 'gemini-2.5-flash', label: 'Gemini 2.5 Flash' }] },
  { id: 'qwen', kind: 'cli', name: 'Qwen Code', cmd: 'qwen', version: '', path: '未检测到', auth: '未安装', color: '#7a5cff', letter: 'Q', status: 'missing', protocol: 'ACP', install: 'npm install -g @qwen-code/qwen-code',
    models: [{ id: 'qwen3-coder-plus', label: 'Qwen3 Coder Plus' }] },
  { id: 'corp', kind: 'api', name: '公司网关 · Claude', protocol: 'Anthropic Messages', baseUrl: 'https://llm-gateway.internal/anthropic', key: 'sk-gw-••••••••a91c', color: '#c9a26d', letter: '公', status: 'ok',
    models: [{ id: 'claude-sonnet-5-5', label: 'Sonnet 5.5' }, { id: 'claude-haiku-5-5', label: 'Haiku 5.5' }] },
  { id: 'deepseek', kind: 'api', name: 'DeepSeek 内网', protocol: 'OpenAI 兼容', baseUrl: 'https://deepseek.internal/v1', key: 'sk-••••••••3f9a', color: '#4d6bfe', letter: 'D', status: 'ok',
    models: [{ id: 'deepseek-chat', label: 'deepseek-chat' }, { id: 'deepseek-reasoner', label: 'deepseek-reasoner' }] },
  { id: 'ollama', kind: 'api', name: '本地 Ollama', protocol: 'OpenAI 兼容', baseUrl: 'http://localhost:11434/v1', key: '无需密钥', color: '#9aa0a6', letter: 'O', status: 'warn',
    models: [{ id: 'qwen2.5-coder:32b', label: 'qwen2.5-coder:32b' }] },
];

/* ---------------- 项目 ---------------- */
const PROJECTS = [
  { id: 'order-service', name: 'order-service', abbr: 'OS', color: '#5b8cff', path: '~/work/order-service', lang: 'Go 1.23', branch: 'fix/refund-precision', run: ['refund 单测', 'order-service (go build)', '集成测试 (docker compose)'] },
  { id: 'payment-gateway', name: 'payment-gateway', abbr: 'PG', color: '#4cc38a', path: '~/work/payment-gateway', lang: 'Go 1.23', branch: 'main', run: ['payment-gateway', '对账脚本'] },
  { id: 'loyalty-service', name: 'loyalty-service', abbr: 'LS', color: '#f0883e', path: '~/work/loyalty-service', lang: 'Java 21 · Spring Boot', branch: 'feat/points-expiry', run: [] },
  { id: 'risk-engine', name: 'risk-engine', abbr: 'RE', color: '#3fb6d3', path: '~/work/risk-engine', lang: 'Python 3.12 · FastAPI', branch: 'main', run: [] },
  { id: 'admin-web', name: 'admin-web', abbr: 'AW', color: '#e6b450', path: '~/work/admin-web', lang: 'TypeScript · React', branch: 'main', run: ['dev (vite)', 'storybook', 'vitest'] },
  { id: 'infra-scripts', name: 'infra-scripts', abbr: 'IS', color: '#a98bff', path: '~/work/infra-scripts', lang: 'Shell', branch: 'main', run: ['deploy.sh'] },
];

/* ---------------- 线程 ---------------- */
const THREADS = [
  { id: 't1', project: 'order-service', title: '修复部分退款少退 0.01 元', status: 'approval', provider: 'claude', model: 'claude-opus-5-5', env: 'worktree', ws: 'order-service@omni-wt-refund', branch: 'fix/refund-precision', time: '2 分钟' },
  { id: 't2', project: 'order-service', title: '订单导出接口改为游标分页', status: 'done', provider: 'codex', model: 'gpt-5-codex', env: 'local', ws: 'order-service@main', branch: 'feat/order-export', diff: [124, 38], time: '3 小时' },
  { id: 't7', project: 'order-service', title: '导出接口补充 HTTP 示例请求', status: 'done', provider: 'claude', model: 'claude-sonnet-5-5', env: 'local', ws: 'order-service@main', branch: 'feat/order-export', time: '1 小时' },
  { id: 't3', project: 'order-service', title: '升级 grpc-go 修复已知漏洞', status: 'done', provider: 'codex', model: 'gpt-5-codex', env: 'worktree', ws: 'order-service@omni-wt-grpc', branch: 'chore/grpc-1.67', diff: [3, 3], time: '09:04', from: '自动化 · 每日依赖安全巡检' },
  { id: 't4', project: 'payment-gateway', title: '对账脚本跨时区日期错位', status: 'done', provider: 'deepseek', model: 'deepseek-reasoner', env: 'local', ws: 'payment-gateway@main', branch: 'main', diff: [22, 9], time: '昨天' },
  { id: 't5', project: 'admin-web', title: '退款弹窗支持按商品部分退款', status: 'running', provider: 'corp', model: 'claude-sonnet-5-5', env: 'worktree', ws: 'admin-web@omni-wt-dialog', branch: 'feat/refund-dialog', time: '刚刚', attach: [{ ws: 'order-service@omni-wt-refund', mode: 'ro' }] },
  { id: 't6', project: 'admin-web', title: 'Storybook 8 迁移评估', status: 'idle', provider: 'gemini', model: 'gemini-2.5-pro', env: 'cloud', ws: 'admin-web@cloud-sb8', branch: 'main', time: '2 天' },
];

/* ---------------- 工作区 ----------------
   工作区 = 项目 + 工作目录（主工作树 / Worktree / 云端环境）。右侧 IDE 一次显示一个工作区，
   打开的标签、文件树、终端、运行与调试会话、未提交的改动都按工作区分别保存。 */
const WORKSPACES = [
  { id: 'order-service@main', project: 'order-service', kind: 'local', name: 'order-service', branch: 'feat/order-export', path: '~/work/order-service' },
  { id: 'order-service@omni-wt-refund', project: 'order-service', kind: 'worktree', name: 'omni-wt-refund', branch: 'fix/refund-precision', path: '~/.omni/worktrees/omni-wt-refund' },
  { id: 'order-service@omni-wt-grpc', project: 'order-service', kind: 'worktree', name: 'omni-wt-grpc', branch: 'chore/grpc-1.67', path: '~/.omni/worktrees/omni-wt-grpc' },
  { id: 'payment-gateway@main', project: 'payment-gateway', kind: 'local', name: 'payment-gateway', branch: 'main', path: '~/work/payment-gateway' },
  { id: 'loyalty-service@main', project: 'loyalty-service', kind: 'local', name: 'loyalty-service', branch: 'feat/points-expiry', path: '~/work/loyalty-service' },
  { id: 'risk-engine@main', project: 'risk-engine', kind: 'local', name: 'risk-engine', branch: 'main', path: '~/work/risk-engine' },
  { id: 'admin-web@main', project: 'admin-web', kind: 'local', name: 'admin-web', branch: 'main', path: '~/work/admin-web' },
  { id: 'admin-web@omni-wt-dialog', project: 'admin-web', kind: 'worktree', name: 'omni-wt-dialog', branch: 'feat/refund-dialog', path: '~/.omni/worktrees/omni-wt-dialog' },
  { id: 'admin-web@cloud-sb8', project: 'admin-web', kind: 'cloud', name: 'cloud-sb8', branch: 'main', path: 'cloud://omni/admin-web/sb8' },
  { id: 'infra-scripts@main', project: 'infra-scripts', kind: 'local', name: 'infra-scripts', branch: 'main', path: '~/work/infra-scripts' },
];

/* ---------------- 文件 ---------------- */
const FILES = {
  'internal/refund/calc.go': tabify(`package refund

import (
    "errors"

    "github.com/shopspring/decimal"
)

var ErrExceedsPaid = errors.New("refund exceeds paid amount")

// RefundItem 表示一次部分退款中的单个商品行。
type RefundItem struct {
    SKU       string
    UnitPrice decimal.Decimal
    Qty       int
}

// CalcRefund 按商品小计占比分摊实付金额，结果四舍五入到分。
func CalcRefund(o *Order, items []RefundItem) (decimal.Decimal, error) {
    total := decimal.Zero
    for _, it := range items {
        line := it.UnitPrice.Mul(decimal.NewFromInt(int64(it.Qty)))
        total = total.Add(line)
    }

    ratio := total.DivRound(o.Subtotal, 16)
    refund := o.PaidAmount.Mul(ratio).Round(2)

    if refund.GreaterThan(o.PaidAmount) {
        return decimal.Zero, ErrExceedsPaid
    }
    return refund, nil
}`),

  'internal/refund/calc_test.go': tabify(`package refund

import (
    "testing"

    "github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestCalcRefund_Partial(t *testing.T) {
    o := &Order{ID: 10293, Subtotal: d("45.90"), PaidAmount: d("41.31")}
    items := []RefundItem{{SKU: "A-102", UnitPrice: d("15.30"), Qty: 1}}

    got, err := CalcRefund(o, items)
    if err != nil {
        t.Fatalf("unexpected error: %v", err)
    }
    if want := d("13.77"); !got.Equal(want) {
        t.Errorf("want %s, got %s", want, got)
    }
}

func TestCalcRefund_Table(t *testing.T) {
    cases := []struct {
        name  string
        paid  string
        items []RefundItem
        want  string
    }{
        {"全额退款", "45.90", allItems(), "45.90"},
        {"多件商品", "41.31", twoItems(), "27.54"},
        {"优惠券分摊", "38.00", oneItem(), "12.67"},
    }
    for _, c := range cases {
        t.Run(c.name, func(t *testing.T) {
            o := &Order{Subtotal: d("45.90"), PaidAmount: d(c.paid)}
            got, _ := CalcRefund(o, c.items)
            if !got.Equal(d(c.want)) {
                t.Errorf("want %s, got %s", c.want, got)
            }
        })
    }
}`),

  'internal/refund/handler.go': tabify(`package refund

import (
    "encoding/json"
    "errors"
    "net/http"

    "github.com/go-chi/chi/v5"
)

// Handler 退款接口的 HTTP 层（controller）：只做参数解析和响应编码，业务逻辑在 Service 中。
type Handler struct {
    svc Service
}

func NewHandler(svc Service) *Handler {
    return &Handler{svc: svc}
}

type refundReq struct {
    Items  []RefundItem \`json:"items"\`
    Reason string       \`json:"reason"\`
}

// HandleRefund POST /api/v1/orders/{id}/refund
func (h *Handler) HandleRefund(w http.ResponseWriter, r *http.Request) {
    id := chi.URLParam(r, "id")
    var req refundReq
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        http.Error(w, err.Error(), http.StatusBadRequest)
        return
    }
    res, err := h.svc.Refund(r.Context(), id, req.Items, req.Reason)
    if err != nil {
        writeErr(w, err)
        return
    }
    writeJSON(w, http.StatusOK, res)
}

// HandleGetRefund GET /api/v1/refunds/{refundID}
func (h *Handler) HandleGetRefund(w http.ResponseWriter, r *http.Request) {
    res, err := h.svc.Get(r.Context(), chi.URLParam(r, "refundID"))
    if err != nil {
        writeErr(w, err)
        return
    }
    writeJSON(w, http.StatusOK, res)
}

func writeErr(w http.ResponseWriter, err error) {
    status := http.StatusInternalServerError
    if errors.Is(err, ErrExceedsPaid) {
        status = http.StatusUnprocessableEntity
    }
    writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
    w.Header().Set("Content-Type", "application/json")
    w.WriteHeader(status)
    _ = json.NewEncoder(w).Encode(v)
}`),

  'internal/refund/handler_test.go': tabify(`package refund

import (
    "context"
    "net/http"
    "net/http/httptest"
    "strings"
    "testing"
)

// fakeService 是 Service 的测试替身：记录 Refund 收到的订单号，返回预设结果。
type fakeService struct {
    gotOrderID string
    res        *Result
    err        error
}

func (f *fakeService) Refund(ctx context.Context, orderID string, items []RefundItem, reason string) (*Result, error) {
    f.gotOrderID = orderID
    return f.res, f.err
}

func (f *fakeService) Get(ctx context.Context, refundID string) (*Result, error) {
    return f.res, f.err
}

func TestHandleRefund_OK(t *testing.T) {
    fake := &fakeService{res: &Result{OrderID: "10293", Amount: d("13.77")}}
    h := NewHandler(fake)

    body := strings.NewReader(\`{"items":[{"sku":"A-102","qty":1}],"reason":"七天无理由"}\`)
    rec := httptest.NewRecorder()
    h.HandleRefund(rec, withURLParam(httptest.NewRequest(http.MethodPost, "/api/v1/orders/10293/refund", body), "id", "10293"))

    if rec.Code != http.StatusOK || fake.gotOrderID != "10293" {
        t.Errorf("code = %d, orderID = %q", rec.Code, fake.gotOrderID)
    }
}`),

  'internal/refund/service.go': tabify(`package refund

import (
    "context"

    "github.com/shopspring/decimal"
)

// Service 退款领域服务。HTTP 层（Handler）和补偿任务（jobs.RetryRefund）都通过它发起退款。
type Service interface {
    // Refund 按商品部分退款：计算金额、记录退款单并调用支付渠道。
    Refund(ctx context.Context, orderID string, items []RefundItem, reason string) (*Result, error)
    // Get 查询退款单。
    Get(ctx context.Context, refundID string) (*Result, error)
}

// Store 退款单存储。
type Store interface {
    Save(ctx context.Context, res *Result) error
    Load(ctx context.Context, refundID string) (*Result, error)
}

// Result 退款单。
type Result struct {
    RefundID string
    OrderID  string
    Amount   decimal.Decimal
    Reason   string
}`),

  'internal/refund/service_impl.go': tabify(`package refund

import (
    "context"
    "fmt"

    "github.com/acme/order-service/internal/order"
)

// service 是 Service 的默认实现。
type service struct {
    orders order.Repository
    store  Store
}

func NewService(orders order.Repository, store Store) Service {
    return &service{orders: orders, store: store}
}

func (s *service) Refund(ctx context.Context, orderID string, items []RefundItem, reason string) (*Result, error) {
    o, err := s.orders.Get(ctx, orderID)
    if err != nil {
        return nil, fmt.Errorf("load order %s: %w", orderID, err)
    }
    amount, err := CalcRefund(o, items)
    if err != nil {
        return nil, err
    }
    // 先落库再调渠道：渠道超时后由 jobs.RetryRefund 重新调用 Refund，按订单号幂等
    res := &Result{OrderID: orderID, Amount: amount, Reason: reason}
    if err := s.store.Save(ctx, res); err != nil {
        return nil, err
    }
    return res, nil
}

func (s *service) Get(ctx context.Context, refundID string) (*Result, error) {
    return s.store.Load(ctx, refundID)
}`),

  'internal/refund/service_test.go': tabify(`package refund

import (
    "context"
    "testing"
)

type fakeOrders struct{ o *Order }

func (f fakeOrders) Get(ctx context.Context, id string) (*Order, error) { return f.o, nil }

// memStore 是 Store 的内存实现，只在测试中使用。
type memStore struct{ saved []*Result }

func (m *memStore) Save(ctx context.Context, res *Result) error {
    m.saved = append(m.saved, res)
    return nil
}

func (m *memStore) Load(ctx context.Context, refundID string) (*Result, error) {
    return m.saved[0], nil
}

func TestService_Refund(t *testing.T) {
    store := &memStore{}
    svc := NewService(fakeOrders{o: &Order{ID: 10293, Subtotal: d("45.90"), PaidAmount: d("41.31")}}, store)

    res, err := svc.Refund(context.Background(), "10293", []RefundItem{{SKU: "A-102", UnitPrice: d("15.30"), Qty: 1}}, "七天无理由")
    if err != nil {
        t.Fatal(err)
    }
    if !res.Amount.Equal(d("13.77")) || len(store.saved) != 1 {
        t.Errorf("unexpected result: %+v", res)
    }
}`),

  'internal/jobs/retry.go': tabify(`package jobs

import (
    "context"
    "log"

    "github.com/acme/order-service/internal/refund"
)

// RetryRefund 补偿任务：每 5 分钟重试一次渠道超时的退款。
type RetryRefund struct {
    svc refund.Service
}

type PendingRefund struct {
    OrderID string
    Items   []refund.RefundItem
}

func (j *RetryRefund) Run(ctx context.Context, pending []PendingRefund) {
    for _, p := range pending {
        // 幂等：同一订单重复调用 Refund 只会生成一张退款单
        if _, err := j.svc.Refund(ctx, p.OrderID, p.Items, "retry"); err != nil {
            log.Printf("Refund retry failed: order=%s err=%v", p.OrderID, err)
        }
    }
}`),

  'internal/order/model.go': tabify(`package order

import (
    "context"
    "time"

    "github.com/shopspring/decimal"
)

// Order 订单聚合根。
type Order struct {
    ID         int64
    Subtotal   decimal.Decimal
    PaidAmount decimal.Decimal
    Coupon     string
    Status     Status
    CreatedAt  time.Time
}

type Status string

const (
    StatusPaid     Status = "PAID"
    StatusRefunded Status = "REFUNDED"
)

// Repository 订单仓储。
type Repository interface {
    Get(ctx context.Context, id string) (*Order, error)
}`),

  'internal/order/export.go': tabify(`package order

import "context"

// Exporter 按游标分页导出订单。
type Exporter interface {
    Export(ctx context.Context, cursor string, limit int) (Page, error)
}

type Page struct {
    Items      []Order
    NextCursor string
}`),

  'cmd/server/main.go': tabify(`package main

import (
    "log"
    "net/http"

    "github.com/acme/order-service/internal/server"
)

func main() {
    srv := server.New()
    log.Println("order-service listening on :8080")
    log.Fatal(http.ListenAndServe(":8080", srv))
}`),

  'api/orders.http': `# 文件变量：只在本文件内生效，优先级高于环境变量
@orderId = 10293
@sku = A-102

### 部分退款
POST /api/{{apiVersion}}/orders/{{orderId}}/refund
Content-Type: application/json
Authorization: Bearer {{token}}
X-Tenant: {{tenant}}
X-Request-Id: {{$uuid}}

{
  "items": [{ "sku": "{{sku}}", "qty": 1 }],
  "reason": "菜品缺失"
}

> {%
  client.global.set("refundId", response.body.refund_id);
%}

### 查询订单
GET /api/{{apiVersion}}/orders/{{orderId}}
Authorization: Bearer {{token}}

### 退款详情（refundId 由「部分退款」的响应脚本设置）
GET /api/{{apiVersion}}/refunds/{{refundId}}
Authorization: Bearer {{token}}

### 支付网关健康检查（完整地址，不拼接请求前缀）
GET {{paymentHost}}/healthz`,

  'api/refunds.http': `# 退款相关接口
@refundId = rf_8KQ2M1

### 退款列表（按订单筛选）
GET /api/{{apiVersion}}/refunds?order_id=10293&limit=20
Authorization: Bearer {{token}}

### 取消退款
POST /api/{{apiVersion}}/refunds/{{refundId}}/cancel
Content-Type: application/json
Authorization: Bearer {{token}}

{ "reason": "顾客撤回申请" }

### 退款对账（按天）
GET /api/{{apiVersion}}/refunds/reconcile?date=2026-12-07
Authorization: Bearer {{token}}
X-Tenant: {{tenant}}`,

  'api/admin/stores.http': `# 门店后台接口（需要管理员 Token）

### 门店退款策略
GET /api/{{apiVersion}}/admin/stores/st_812/refund-policy
Authorization: Bearer {{token}}

### 更新门店退款策略
PATCH /api/{{apiVersion}}/admin/stores/st_812/refund-policy
Content-Type: application/json
Authorization: Bearer {{token}}

{ "auto_refund_limit": "50.00", "rounding": "half_up" }`,

  'test/http/smoke.http': `# 冒烟测试：发布后在 staging 上按顺序运行

### 存活检查
GET /healthz

### 版本信息
GET /version

### 下单冒烟
POST /api/{{apiVersion}}/orders
Content-Type: application/json
Authorization: Bearer {{token}}

{ "store_id": "st_812", "items": [{ "sku": "A-102", "qty": 1 }] }`,

  'AGENTS.md': `# order-service · Agent 指南

## 约定
- 金额一律使用 shopspring/decimal，禁止 float64 参与金额运算。
- 修改后必须运行 \`make test\`，refund 包覆盖率保持 ≥ 90%。
- 生产数据库只允许只读查询；任何写操作都需要人工审批。
- 提交信息遵循 Conventional Commits，PR 描述附测试结果。

## 常用命令
- \`make test\`  运行全部测试（-race -cover）
- \`make lint\`  golangci-lint`,

  'Makefile': tabify(`test:
    go test ./... -race -cover

lint:
    golangci-lint run ./...`),

  'go.mod': tabify(`module github.com/acme/order-service

go 1.23

require (
    github.com/go-chi/chi/v5 v5.1.0
    github.com/shopspring/decimal v1.4.0
    google.golang.org/grpc v1.67.1
)`),
};
const FILE_LIST = Object.keys(FILES);

const TREE = [
  { name: 'api', children: [
    { name: 'admin', children: [{ name: 'stores.http', path: 'api/admin/stores.http' }] },
    { name: 'orders.http', path: 'api/orders.http' },
    { name: 'refunds.http', path: 'api/refunds.http' },
  ] },
  { name: 'cmd', children: [{ name: 'server', children: [{ name: 'main.go', path: 'cmd/server/main.go' }] }] },
  { name: 'internal', children: [
    { name: 'jobs', children: [{ name: 'retry.go', path: 'internal/jobs/retry.go' }] },
    { name: 'order', children: [{ name: 'export.go', path: 'internal/order/export.go' }, { name: 'model.go', path: 'internal/order/model.go' }] },
    { name: 'refund', children: [
      { name: 'calc.go', path: 'internal/refund/calc.go' },
      { name: 'calc_test.go', path: 'internal/refund/calc_test.go' },
      { name: 'handler.go', path: 'internal/refund/handler.go' },
      { name: 'handler_test.go', path: 'internal/refund/handler_test.go' },
      { name: 'service.go', path: 'internal/refund/service.go' },
      { name: 'service_impl.go', path: 'internal/refund/service_impl.go' },
      { name: 'service_test.go', path: 'internal/refund/service_test.go' },
    ] },
  ] },
  { name: 'test', children: [{ name: 'http', children: [{ name: 'smoke.http', path: 'test/http/smoke.http' }] }] },
  { name: 'AGENTS.md', path: 'AGENTS.md' },
  { name: 'Makefile', path: 'Makefile' },
  { name: 'go.mod', path: 'go.mod' },
];

const SYMBOLS = [
  { name: 'CalcRefund', kind: 'func', file: 'internal/refund/calc.go', line: 19 },
  { name: 'RefundItem', kind: 'struct', file: 'internal/refund/calc.go', line: 12 },
  { name: 'ErrExceedsPaid', kind: 'var', file: 'internal/refund/calc.go', line: 9 },
  { name: 'Handler', kind: 'struct', file: 'internal/refund/handler.go', line: 12 },
  { name: 'HandleRefund', kind: 'method', file: 'internal/refund/handler.go', line: 26 },
  { name: 'HandleGetRefund', kind: 'method', file: 'internal/refund/handler.go', line: 42 },
  { name: 'refundReq', kind: 'struct', file: 'internal/refund/handler.go', line: 20 },
  { name: 'Service', kind: 'interface', file: 'internal/refund/service.go', line: 10 },
  { name: 'Store', kind: 'interface', file: 'internal/refund/service.go', line: 18 },
  { name: 'Result', kind: 'struct', file: 'internal/refund/service.go', line: 24 },
  { name: 'NewService', kind: 'func', file: 'internal/refund/service_impl.go', line: 16 },
  { name: 'RetryRefund', kind: 'struct', file: 'internal/jobs/retry.go', line: 11 },
  { name: 'Repository', kind: 'interface', file: 'internal/order/model.go', line: 27 },
  { name: 'TestCalcRefund_Partial', kind: 'func', file: 'internal/refund/calc_test.go', line: 11 },
  { name: 'TestCalcRefund_Table', kind: 'func', file: 'internal/refund/calc_test.go', line: 24 },
  { name: 'Order', kind: 'struct', file: 'internal/order/model.go', line: 10 },
  { name: 'Status', kind: 'type', file: 'internal/order/model.go', line: 20 },
  { name: 'Exporter', kind: 'interface', file: 'internal/order/export.go', line: 6 },
  { name: 'Page', kind: 'struct', file: 'internal/order/export.go', line: 10 },
  { name: 'main', kind: 'func', file: 'cmd/server/main.go', line: 10 },
];

/* ---------------- Agent 改动 Diff ---------------- */
const DIFFS = [
  { file: 'internal/refund/calc.go', status: 'M', text: `@@ -1,31 +1,33 @@
 package refund

 import (
     "errors"
-    "math"
+
+    "github.com/shopspring/decimal"
 )

 var ErrExceedsPaid = errors.New("refund exceeds paid amount")

 // RefundItem 表示一次部分退款中的单个商品行。
 type RefundItem struct {
     SKU       string
-    UnitPrice float64
+    UnitPrice decimal.Decimal
     Qty       int
 }

-// CalcRefund 按比例计算部分退款金额。
-func CalcRefund(o *Order, items []RefundItem) (float64, error) {
-    var total float64
+// CalcRefund 按商品小计占比分摊实付金额，结果四舍五入到分。
+func CalcRefund(o *Order, items []RefundItem) (decimal.Decimal, error) {
+    total := decimal.Zero
     for _, it := range items {
-        total += it.UnitPrice * float64(it.Qty)
+        line := it.UnitPrice.Mul(decimal.NewFromInt(int64(it.Qty)))
+        total = total.Add(line)
     }

-    ratio := total / o.Subtotal
-    refund := math.Floor(o.PaidAmount*ratio*100) / 100
+    ratio := total.DivRound(o.Subtotal, 16)
!你|为什么比例精度取 16 位？
!Omni Agent|与 decimal 默认的 DivisionPrecision 一致；显式传入是为了避免全局变量被其他包修改后影响金额计算。
+    refund := o.PaidAmount.Mul(ratio).Round(2)

-    if refund > o.PaidAmount {
-        return 0, ErrExceedsPaid
+    if refund.GreaterThan(o.PaidAmount) {
+        return decimal.Zero, ErrExceedsPaid
     }
     return refund, nil
 }` },
  { file: 'internal/refund/calc_test.go', status: 'A', text: '' },
  { file: 'go.mod', status: 'M', text: `@@ -3,6 +3,7 @@
 go 1.23

 require (
     github.com/go-chi/chi/v5 v5.1.0
+    github.com/shopspring/decimal v1.4.0
     google.golang.org/grpc v1.67.1
 )` },
  { file: 'internal/refund/service.go', status: 'M', text: `@@ -1,4 +1,8 @@
 package refund

-import "context"
+import (
+    "context"
+
+    "github.com/shopspring/decimal"
+)

@@ -20,6 +24,6 @@ type Result struct {
 type Result struct {
     RefundID string
     OrderID  string
-    Amount   float64
+    Amount   decimal.Decimal
     Reason   string
 }` },
  { file: 'internal/refund/handler.go', status: 'M', text: `@@ -51,5 +51,5 @@ func writeErr(w http.ResponseWriter, err error) {
 func writeErr(w http.ResponseWriter, err error) {
     status := http.StatusInternalServerError
-    if err == ErrExceedsPaid {
+    if errors.Is(err, ErrExceedsPaid) {
         status = http.StatusUnprocessableEntity
     }` },
  { file: 'internal/refund/round.go', status: 'D', text: `@@ -1,8 +0,0 @@
-package refund
-
-import "math"
-
-// roundDown 截断到分。float64 计算会丢精度，已由 decimal.Round 取代。
-func roundDown(v float64) float64 {
-    return math.Floor(v*100) / 100
-}` },
  { file: 'internal/jobs/retry.go', status: 'M', text: `@@ -21,5 +21,6 @@ func (j *RetryRefund) Run(ctx context.Context, pending []PendingRefund) {
     for _, p := range pending {
+        // 幂等：同一订单重复调用 Refund 只会生成一张退款单
         if _, err := j.svc.Refund(ctx, p.OrderID, p.Items, "retry"); err != nil {
-            log.Printf("refund retry failed: %v", err)
+            log.Printf("Refund retry failed: order=%s err=%v", p.OrderID, err)
         }
     }` },
];
{
  const t = FILES['internal/refund/calc_test.go'].split('\n');
  DIFFS[1].text = `@@ -0,0 +1,${t.length} @@\n` + t.map(l => '+' + l).join('\n');
}

/* ---------------- 线程消息 ---------------- */
const MSGS = {
  t1: [
    { role: 'user', text: '退款接口 `POST /api/v1/orders/{id}/refund` 部分退款时偶发少退 0.01 元（线上数据见 #orders@prod-ro）。帮我定位原因并修复，补充单测，测试通过后推送分支。',
      ctx: [['file', 'internal/refund/calc.go'], ['db', 'orders@prod-ro'], ['ssh', 'prod-api-01 · app.log']] },
    { role: 'agent', provider: 'claude', model: 'claude-opus-5-5', meta: '思考 14 秒', blocks: [
      { t: 'text', text: '先看一下退款计算逻辑，再对照线上数据确认偏差规律。' },
      { t: 'explore', title: '已探索 · 读取 5 个文件，搜索 2 次', items: [['file-text', '读取 internal/refund/calc.go'], ['file-text', '读取 internal/refund/handler.go'], ['file-text', '读取 internal/order/model.go'], ['search', '搜索 "float64" · internal/refund'], ['search', '搜索 "math.Floor"'], ['file-text', '读取 AGENTS.md']] },
      { t: 'link', icon: 'database', tool: 'database', title: '查询 <b>orders@prod-ro</b>（只读）· 最近 7 天退款偏差', result: '5 行' },
      { t: 'link', icon: 'server', tool: 'ssh', title: '在 <b>prod-api-01</b> 执行只读命令 <code>grep "amount mismatch" app.log</code>', result: '12 条' },
      { t: 'text', text: '原因已定位：`CalcRefund` 用 `float64` 计算分摊比例，再用 `math.Floor` 截断到分。以订单 10293 为例：41.31 × (15.30 / 45.90) 在浮点下等于 13.769999…，截断后变成 **13.76**，少退 0.01 元。项目 AGENTS.md 也要求金额一律使用 decimal。' },
      { t: 'plan', items: [['复现：补充失败用例 TestCalcRefund_Partial', 'done'], ['改用 decimal 按比例分摊，并 Round(2) 四舍五入', 'done'], ['补充边界用例：全额、多件、优惠券分摊', 'done'], ['推送分支并创建 PR', 'active']] },
      { t: 'cmd', cmd: 'go test ./internal/refund/...', status: 'fail', result: '1 失败', output: '--- FAIL: TestCalcRefund_Partial (0.00s)\n    calc_test.go:20: want 13.77, got 13.76\nFAIL\nFAIL\tgithub.com/acme/order-service/internal/refund\t0.214s' },
      { t: 'edit', file: 'internal/refund/calc.go' },
      { t: 'edit', file: 'internal/refund/calc_test.go' },
      { t: 'edit', file: 'go.mod' },
      { t: 'cmd', cmd: 'make test', status: 'ok', result: '128 通过', output: 'go test ./... -race -cover\nok  \tgithub.com/acme/order-service/internal/order\t0.912s\tcoverage: 84.1% of statements\nok  \tgithub.com/acme/order-service/internal/refund\t0.388s\tcoverage: 96.4% of statements\nok  \tgithub.com/acme/order-service/cmd/server\t0.120s\tcoverage: 61.0% of statements' },
      { t: 'text', text: '测试全部通过。下一步要推送到远程，这超出了当前「需批准」权限范围：' },
      { t: 'approval', id: 'ap1', cmd: 'git push -u origin fix/refund-precision', reason: '网络访问 + 写入远程仓库' },
    ] },
  ],
  t2: [
    { role: 'user', text: '订单导出接口 `GET /api/v1/orders/export` 改成游标分页，单页最多 500 条，旧的 page/size 参数要兼容。' },
    { role: 'agent', provider: 'codex', model: 'gpt-5-codex', meta: '用时 6 分 12 秒', blocks: [
      { t: 'explore', title: '已探索 · 读取 7 个文件，搜索 3 次', items: [['file-text', '读取 internal/order/export.go'], ['file-text', '读取 internal/order/repo.go'], ['search', '搜索 "page_size"']] },
      { t: 'edit', file: 'internal/order/export.go', add: 88, del: 31, nodiff: true },
      { t: 'edit', file: 'internal/order/export_test.go', add: 36, del: 7, nodiff: true },
      { t: 'cmd', cmd: 'make test', status: 'ok', result: '131 通过', output: 'ok  \tgithub.com/acme/order-service/internal/order\t1.204s\tcoverage: 87.9% of statements' },
      { t: 'text', text: '已完成：新增 `cursor` / `limit` 参数，旧的 `page` / `size` 会被转换为等价游标，并在响应头返回 `Deprecation`。PR 已合并到 main。' },
    ] },
  ],
  t3: [
    { role: 'origin', text: '由自动化「每日依赖安全巡检」于今天 09:00 创建 · Worktree omni-wt-grpc' },
    { role: 'agent', provider: 'codex', model: 'gpt-5-codex', meta: '用时 3 分 40 秒', blocks: [
      { t: 'cmd', cmd: 'govulncheck ./...', status: 'fail', result: '1 个漏洞', output: 'Vulnerability #1: GO-2026-XXXX（示例）\n  Found in: google.golang.org/grpc@v1.66.0\n  Fixed in: google.golang.org/grpc@v1.67.1' },
      { t: 'edit', file: 'go.mod', add: 1, del: 1, nodiff: true },
      { t: 'cmd', cmd: 'make test', status: 'ok', result: '128 通过', output: 'ok  \t(省略)' },
      { t: 'text', text: '已将 grpc-go 升级到 v1.67.1 并通过全部测试，已创建 PR 等待审查。' },
    ] },
  ],
  t4: [
    { role: 'user', text: '对账脚本在北京时间凌晨跑的时候会把前一天的订单算进来，帮我查一下。' },
    { role: 'agent', provider: 'deepseek', model: 'deepseek-reasoner', meta: '用时 4 分 03 秒', blocks: [
      { t: 'explore', title: '已探索 · 读取 4 个文件', items: [['file-text', '读取 cmd/reconcile/main.go'], ['file-text', '读取 internal/clock/clock.go']] },
      { t: 'text', text: '问题在 `time.Now().Truncate(24 * time.Hour)`：它按 UTC 截断，在 UTC+8 的 0–8 点会得到前一天。已改为 `time.Date(y, m, d, 0, 0, 0, 0, loc)` 并显式传入 `Asia/Shanghai`。' },
      { t: 'edit', file: 'cmd/reconcile/main.go', add: 22, del: 9, nodiff: true },
      { t: 'cmd', cmd: 'go test ./cmd/reconcile/...', status: 'ok', result: '通过', output: 'ok  \tgithub.com/acme/payment-gateway/cmd/reconcile\t0.311s' },
    ] },
  ],
  t5: [
    { role: 'user', text: '退款弹窗改成按商品勾选部分退款，金额由后端 `/refund/preview` 计算，前端不要自己算。' },
    { role: 'agent', provider: 'corp', model: 'claude-sonnet-5-5', meta: '运行中', blocks: [
      { t: 'explore', title: '已探索 · 读取 9 个文件', items: [['file-text', '读取 src/pages/order/RefundDialog.tsx'], ['file-text', '读取 src/api/order.ts'], ['search', '搜索 "toFixed("']] },
      { t: 'plan', items: [['梳理现有弹窗与接口', 'done'], ['新增 preview 接口调用与防抖', 'active'], ['商品勾选表格 + 金额展示', 'todo'], ['补充组件测试', 'todo']] },
      { t: 'edit', file: 'src/api/order.ts', add: 24, del: 2, nodiff: true },
      { t: 'thinking', text: '正在编辑 RefundDialog.tsx…' },
    ] },
  ],
  t6: [
    { role: 'user', text: '评估一下 Storybook 7 → 8 的迁移成本，先不要改代码。' },
    { role: 'agent', provider: 'gemini', model: 'gemini-2.5-pro', meta: '用时 2 分 10 秒', blocks: [
      { t: 'text', text: '共 42 个 stories，其中 6 个使用了已移除的 `storiesOf` API，需要改写为 CSF3；其余可通过官方 codemod 自动迁移。预计 0.5 人日。需要我开始吗？' },
    ] },
  ],
};

const T1_AFTER = [
  { t: 'cmd', cmd: 'git push -u origin fix/refund-precision', status: 'ok', result: '已推送', output: 'Enumerating objects: 14, done.\nWriting objects: 100% (9/9), 2.31 KiB | 2.31 MiB/s, done.\nTo github.com:acme/order-service.git\n * [new branch]      fix/refund-precision -> fix/refund-precision\nbranch \'fix/refund-precision\' set up to track \'origin/fix/refund-precision\'.' },
  { t: 'text', text: '分支已推送。改动摘要：\n- `CalcRefund` 改用 decimal，比例保留 16 位，最终 `Round(2)` 四舍五入\n- `RefundItem.UnitPrice` 改为 `decimal.Decimal`，JSON 解析保持兼容\n- 新增 4 个用例，覆盖部分退款、全额、多件与优惠券分摊' },
  { t: 'changes' },
];

/* ---------------- 调试会话（Delve） ---------------- */
const V_O = { n: 'o', t: '*order.Order', v: '{ID: 10293, Subtotal: 45.90, PaidAmount: 41.31, …}', c: [
  { n: 'ID', t: 'int64', v: '10293' }, { n: 'Subtotal', t: 'decimal.Decimal', v: '45.90' }, { n: 'PaidAmount', t: 'decimal.Decimal', v: '41.31' },
  { n: 'Coupon', t: 'string', v: '"NEW10"' }, { n: 'Status', t: 'order.Status', v: '"PAID"' }] };
const V_ITEMS = { n: 'items', t: '[]refund.RefundItem', v: 'len: 1, cap: 1', c: [
  { n: '[0]', t: 'refund.RefundItem', v: '{SKU: "A-102", UnitPrice: 15.30, Qty: 1}', c: [
    { n: 'SKU', t: 'string', v: '"A-102"' }, { n: 'UnitPrice', t: 'decimal.Decimal', v: '15.30' }, { n: 'Qty', t: 'int', v: '1' }] }] };
const dv = (n, t, v) => ({ n, t, v });
const V_IT = dv('it', 'refund.RefundItem', '{SKU: "A-102", UnitPrice: 15.30, Qty: 1}');
const DEBUG_STEPS = [
  { line: 20, vars: [V_O, V_ITEMS] },
  { line: 21, vars: [V_O, V_ITEMS, dv('total', 'decimal.Decimal', '0')], changed: ['total'] },
  { line: 22, vars: [V_O, V_ITEMS, dv('total', 'decimal.Decimal', '0'), V_IT], changed: ['it'] },
  { line: 23, vars: [V_O, V_ITEMS, dv('total', 'decimal.Decimal', '0'), V_IT, dv('line', 'decimal.Decimal', '15.30')], changed: ['line'] },
  { line: 21, vars: [V_O, V_ITEMS, dv('total', 'decimal.Decimal', '15.30'), V_IT, dv('line', 'decimal.Decimal', '15.30')], changed: ['total'] },
  { line: 26, vars: [V_O, V_ITEMS, dv('total', 'decimal.Decimal', '15.30')] },
  { line: 27, vars: [V_O, V_ITEMS, dv('total', 'decimal.Decimal', '15.30'), dv('ratio', 'decimal.Decimal', '0.3333333333333333')], changed: ['ratio'] },
  { line: 29, vars: [V_O, V_ITEMS, dv('total', 'decimal.Decimal', '15.30'), dv('ratio', 'decimal.Decimal', '0.3333333333333333'), dv('refund', 'decimal.Decimal', '13.77')], changed: ['refund'] },
  { line: 32, vars: [V_O, V_ITEMS, dv('total', 'decimal.Decimal', '15.30'), dv('ratio', 'decimal.Decimal', '0.3333333333333333'), dv('refund', 'decimal.Decimal', '13.77')] },
];
// 行号 → 该行赋值的变量（用于行内值显示）
const DEBUG_ASSIGN = { 20: 'total', 22: 'line', 23: 'total', 26: 'ratio', 27: 'refund' };

/* ---------------- Git ---------------- */
const GIT = {
  local: ['main', 'fix/refund-precision', 'feat/order-export', 'chore/grpc-1.67', 'feat/coupon-stacking', 'fix/payment-callback-timeout', 'release/2026.12'],
  remote: ['origin/main', 'origin/release/2026.12', 'origin/feat/order-export', 'origin/chore/grpc-1.67', 'origin/feat/coupon-stacking', 'origin/fix/payment-callback-timeout', 'origin/hotfix/refund-rounding'],
  tags: ['v2026.12.1', 'v2026.11.4', 'v2026.11.3'],
  recent: ['fix/refund-precision', 'feat/order-export', 'main', 'chore/grpc-1.67'], // 最近签出的分支
  track: { 'main': 'origin/main', 'feat/order-export': 'origin/feat/order-export', 'chore/grpc-1.67': 'origin/chore/grpc-1.67', 'feat/coupon-stacking': 'origin/feat/coupon-stacking', 'fix/payment-callback-timeout': 'origin/fix/payment-callback-timeout', 'release/2026.12': 'origin/release/2026.12' },
  ab: { 'fix/refund-precision': [2, 0], 'main': [0, 3], 'feat/coupon-stacking': [1, 2] }, // [未推送, 传入]
  // here：IDE 当前打开的就是这个 Worktree（线程 t1 的工作区）
  // worktrees：由 WORKSPACES 派生（见 workspace.js）
  commits: [
    { h: 'a3f91c2', msg: 'test(refund): 补充部分退款精度与边界用例', refs: ['HEAD', 'fix/refund-precision'], author: 'Omni Agent', agent: true, date: '2 分钟前', lane: 1, parents: ['9b27e10'], files: ['internal/refund/calc_test.go'] },
    { h: '9b27e10', msg: 'fix(refund): 使用 decimal 按比例分摊退款金额', author: 'Omni Agent', agent: true, date: '4 分钟前', lane: 1, parents: ['5c0d8ab'], files: ['internal/refund/calc.go', 'go.mod'] },
    { h: '5c0d8ab', msg: "Merge branch 'feat/order-export'", refs: ['main', 'origin/main'], author: 'zhang.wei', date: '3 小时前', lane: 0, parents: ['77d2c1e', 'e41a77f'], files: [] },
    { h: 'e41a77f', msg: 'feat(order): 导出接口支持游标分页', refs: ['feat/order-export'], author: 'Omni Agent', agent: true, date: '3 小时前', lane: 2, parents: ['0f3b6d9'], files: ['internal/order/export.go', 'internal/order/export_test.go'] },
    { h: '77d2c1e', msg: 'fix(payment): 回调验签兼容新证书链', author: 'li.na', date: '昨天 18:20', lane: 0, parents: ['c8e5a03'], files: ['internal/payment/callback.go'] },
    { h: '0f3b6d9', msg: 'refactor(order): 抽取 Exporter 接口', author: 'zhang.wei', date: '昨天 15:02', lane: 2, parents: ['c8e5a03'], files: ['internal/order/export.go'] },
    { h: 'c8e5a03', msg: 'chore(deps): grpc-go 升级至 1.66.0', author: 'Omni Agent', agent: true, date: '12月4日', lane: 0, parents: ['1a2b3c4'], files: ['go.mod', 'go.sum'] },
    { h: '1a2b3c4', msg: 'release: 2026.12.1', refs: ['v2026.12.1'], author: 'release-bot', date: '12月3日', lane: 0, parents: [], files: ['CHANGELOG.md'] },
  ],
};

/* ---------------- 数据库 ---------------- */
const DB = {
  sources: [
    { id: 'pg', name: 'orders@prod-ro', kind: 'PG', color: '#5b8cff', type: 'PostgreSQL 16', ro: true, env: 'prod', host: 'pg-ro.internal:5432 · 经 bastion 隧道', agent: '只读查询',
      schemas: [{ name: 'public', tables: ['orders', 'order_items', 'refunds', 'payments', 'coupons'] }] },
    { id: 'my', name: 'legacy@staging', kind: 'My', color: '#f08c4a', type: 'MySQL 8.0', env: 'staging', host: '10.2.0.21:3306', agent: '读写需审批',
      schemas: [{ name: 'legacy', tables: ['t_order', 't_refund_log'] }] },
    { id: 'rd', name: 'cache@local', kind: 'Rd', color: '#f2646a', type: 'Redis 7', env: 'local', host: 'localhost:6379', agent: '只读', schemas: [{ name: 'db0', tables: ['order:*', 'refund:lock:*'] }] },
    { id: 'ch', name: 'analytics@clickhouse', kind: 'CH', color: '#e6b450', type: 'ClickHouse 24', env: 'prod', ro: true, host: 'ch.internal:8123', agent: '仅 Schema', schemas: [{ name: 'dw', tables: ['fact_refund', 'dim_store'] }] },
  ],
  query: `SELECT o.id, o.subtotal, o.paid_amount,
       round(o.paid_amount * r.ratio, 2) AS expected,
       r.amount AS refund_amount,
       r.amount - round(o.paid_amount * r.ratio, 2) AS diff,
       r.items, o.ext,
       r.created_at
FROM orders o
JOIN refunds r ON r.order_id = o.id
WHERE r.created_at >= now() - interval '7 days'
  AND r.amount <> round(o.paid_amount * r.ratio, 2)
ORDER BY r.created_at DESC
LIMIT 50;`,
  columns: ['id', 'subtotal', 'paid_amount', 'expected', 'refund_amount', 'diff', 'items', 'ext', 'created_at'],
  types: ['bigint', 'numeric', 'numeric', 'numeric', 'numeric', 'numeric', 'jsonb', 'jsonb', 'timestamptz'],
  rows: [
    [10293, '45.90', '41.31', '13.77', '13.76', '-0.01',
      [{ sku: 'A-102', name: '招牌牛肉饭', qty: 1, unit_price: '15.30', ratio: 0.3333, refund: '13.76' }],
      { channel: 'wechat_pay', coupon: { code: 'NEW10', type: 'percent', off: 0.1 }, operator: { id: 'u_2041', name: '王敏', role: 'store_manager' }, reason: '菜品缺失', tags: ['partial', 'manual'], trace_id: '7f3c9b2e41aa4c1e', callback: '{"return_code":"SUCCESS","transaction_id":"4200002031202612071066","refund_fee":1376}' },
      '2026-12-07 10:42:13'],
    [10288, '88.00', '79.20', '26.40', '26.39', '-0.01',
      [{ sku: 'B-210', name: '冰美式', qty: 2, unit_price: '18.00', ratio: 0.3333, refund: '11.99' }, { sku: 'C-007', name: '提拉米苏', qty: 1, unit_price: '22.00', ratio: 0.3333, refund: '14.40' }],
      { channel: 'alipay', coupon: null, operator: { id: 'u_1187', name: '李响', role: 'cs_agent' }, reason: '出餐超时', tags: ['partial'], trace_id: 'a91d0c55e3b2470f' },
      '2026-12-07 10:44:30'],
    [10271, '32.50', '29.25', '9.75', '9.74', '-0.01',
      [{ sku: 'A-118', name: '番茄肥牛面', qty: 1, unit_price: '32.50', ratio: 0.3, refund: '9.74' }],
      null,
      '2026-12-06 19:12:08'],
    [10255, '120.00', '108.00', '35.64', '35.63', '-0.01',
      [{ sku: 'D-301', name: '家庭套餐', qty: 1, unit_price: '96.00', ratio: 0.33, refund: '28.51' }, { sku: 'B-210', name: '冰美式', qty: 1, unit_price: '18.00', ratio: 0.33, refund: '5.35' }, { sku: 'X-001', name: '餐盒费', qty: 3, unit_price: '2.00', ratio: 0.33, refund: '1.77' }],
      { channel: 'wechat_pay', coupon: { code: 'VIP12', type: 'amount', off: 12 }, operator: { id: 'sys', name: '自动退款', role: 'system' }, reason: '骑手取消', tags: ['auto', 'partial', 'rider'], trace_id: '0be7713f9c8d4a12' },
      '2026-12-05 12:30:51'],
    [10249, '64.80', '58.32', '19.44', '19.43', '-0.01',
      [{ sku: 'E-020', name: '酸菜鱼（小份）', qty: 1, unit_price: '64.80', ratio: 0.3, refund: '19.43' }],
      { channel: 'unionpay', coupon: { code: 'NEW10', type: 'percent', off: 0.1 }, operator: { id: 'u_2041', name: '王敏', role: 'store_manager' }, reason: '口味问题', tags: [], trace_id: '5c21e8f07ab94d33' },
      '2026-12-04 20:03:17'],
  ],
};

/* ---------------- SSH ---------------- */
const SSH_GROUPS = [
  { name: '生产', hosts: [
    { id: 'p1', name: 'prod-api-01', addr: 'deploy@10.0.1.12', status: 'connected', policy: '只读命令白名单' },
    { id: 'p2', name: 'prod-api-02', addr: 'deploy@10.0.1.13', status: 'idle', policy: '只读命令白名单' }] },
  { name: '预发', hosts: [{ id: 's1', name: 'staging-api', addr: 'ubuntu@10.2.0.8', status: 'idle', policy: '需审批' }] },
  { name: '跳板机', hosts: [{ id: 'b1', name: 'bastion', addr: 'ops@bastion.example.com:2222', status: 'connected', policy: '仅端口转发' }] },
];
const SSH_LOG = [
  ['dim', 'Welcome to Ubuntu 22.04.4 LTS (GNU/Linux 5.15.0-1062-aws x86_64)'],
  ['dim', 'Last login: Mon Dec  7 10:21:44 2026 from 10.0.0.5 (bastion)'],
  ['cmd', 'tail -n 6 /var/log/order-service/app.log'],
  ['', '2026-12-07T10:42:13.218+08:00 INFO  http    POST /api/v1/orders/10293/refund 200 31ms'],
  ['warn', '2026-12-07T10:42:13.219+08:00 WARN  refund  amount mismatch order_id=10293 expected=13.77 got=13.76'],
  ['', '2026-12-07T10:43:02.771+08:00 INFO  http    GET /api/v1/orders/10301 200 8ms'],
  ['warn', '2026-12-07T10:44:30.105+08:00 WARN  refund  amount mismatch order_id=10288 expected=26.40 got=26.39'],
  ['', '2026-12-07T10:45:11.640+08:00 INFO  http    POST /api/v1/orders/10305/pay 200 112ms'],
  ['err', '2026-12-07T10:45:58.002+08:00 ERROR grpc    payment.Capture deadline exceeded (2.0s) order_id=10306'],
];

/* ---------------- HTTP 客户端 ---------------- */
const HTTP_RESP = [
  { status: 200, text: 'OK', time: 84, size: '186 B', headers: [['Content-Type', 'application/json; charset=utf-8'], ['X-Request-Id', '7f3c9b2e-41aa-4c1e-9d0f-2b1c8e7a0d55'], ['Date', 'Mon, 07 Dec 2026 02:46:11 GMT']],
    body: { order_id: '10293', refund_id: 'rf_8KQ2M1', amount: '13.77', currency: 'CNY', status: 'PENDING' } },
  { status: 200, text: 'OK', time: 12, size: '402 B', headers: [['Content-Type', 'application/json; charset=utf-8'], ['Cache-Control', 'no-store']],
    body: { id: 10293, status: 'PARTIALLY_REFUNDED', subtotal: '45.90', paid_amount: '41.31', coupon: 'NEW10', items: [{ sku: 'A-102', qty: 1, unit_price: '15.30' }, { sku: 'B-210', qty: 2, unit_price: '15.30' }] } },
  { status: 200, text: 'OK', time: 15, size: '248 B', headers: [['Content-Type', 'application/json; charset=utf-8']],
    body: { refund_id: 'rf_8KQ2M1', order_id: '10293', amount: '13.77', currency: 'CNY', status: 'SUCCEEDED', channel: 'wechat_pay', created_at: '2026-12-07T10:46:11+08:00' } },
  { status: 200, text: 'OK', time: 31, size: '96 B', headers: [['Content-Type', 'application/json'], ['X-Region', 'cn-shanghai']],
    body: { status: 'ok', service: 'payment-gateway', version: '2.14.0' } },
];

// 其他 .http 文件的演示响应（按文件、按请求顺序）
const HTTP_RESP_BY_FILE = {
  'api/refunds.http': [
    { status: 200, text: 'OK', time: 23, size: '612 B', headers: [['Content-Type', 'application/json; charset=utf-8'], ['X-Total-Count', '2']],
      body: { total: 2, items: [{ refund_id: 'rf_8KQ2M1', amount: '13.77', status: 'SUCCEEDED', items: [{ sku: 'A-102', qty: 1 }] }, { refund_id: 'rf_7HD1Q9', amount: '4.20', status: 'REJECTED', reject_reason: { code: 'OVER_LIMIT', message: '超过可退金额' } }] } },
    { status: 409, text: 'Conflict', time: 18, size: '131 B', headers: [['Content-Type', 'application/json; charset=utf-8']],
      body: { error: { code: 'REFUND_ALREADY_SUCCEEDED', message: '退款已成功，不能取消', refund_id: 'rf_8KQ2M1' } } },
    { status: 200, text: 'OK', time: 146, size: '1.2 KB', headers: [['Content-Type', 'application/json; charset=utf-8']],
      body: { date: '2026-12-07', matched: 39, mismatched: 2, diffs: [{ order_id: 10293, expected: '13.77', actual: '13.76', diff: '-0.01' }, { order_id: 10288, expected: '26.40', actual: '26.39', diff: '-0.01' }] } },
  ],
  'api/admin/stores.http': [
    { status: 200, text: 'OK', time: 11, size: '188 B', headers: [['Content-Type', 'application/json; charset=utf-8']],
      body: { store_id: 'st_812', auto_refund_limit: '30.00', rounding: 'truncate', channels: ['wechat_pay', 'alipay'], updated_by: { id: 'u_2041', name: '王敏' } } },
    { status: 200, text: 'OK', time: 27, size: '160 B', headers: [['Content-Type', 'application/json; charset=utf-8']],
      body: { store_id: 'st_812', auto_refund_limit: '50.00', rounding: 'half_up', changed: ['auto_refund_limit', 'rounding'] } },
  ],
  'test/http/smoke.http': [
    { status: 200, text: 'OK', time: 4, size: '15 B', headers: [['Content-Type', 'application/json']], body: { status: 'ok' } },
    { status: 200, text: 'OK', time: 5, size: '92 B', headers: [['Content-Type', 'application/json']], body: { version: '1.42.0', commit: '9c1e2ab', built_at: '2026-12-07T09:12:44+08:00' } },
    { status: 201, text: 'Created', time: 61, size: '140 B', headers: [['Content-Type', 'application/json; charset=utf-8'], ['Location', '/api/v1/orders/10312']], body: { id: 10312, status: 'CREATED', amount: '15.30' } },
  ],
};

/* ---------------- 自动化 ---------------- */
const AUTOMATIONS = [
  { id: 'a1', name: '每日依赖安全巡检', desc: '运行 govulncheck / npm audit；能自动修复的在独立 Worktree 中修复并开 PR。', cron: '0 9 * * 1-5', human: '工作日 09:00', projects: ['order-service', 'payment-gateway'], provider: 'codex', model: 'gpt-5-codex', env: 'Worktree', out: '开 PR + 收件箱', last: { ok: true, text: '今天 09:00 · 修复 1 个漏洞' }, next: '明天 09:00', on: true },
  { id: 'a2', name: '夜间失败测试修复', desc: '拉取 main 上 CI 失败的用例尝试修复；无法修复时写入收件箱并附根因分析。', cron: '0 2 * * *', human: '每天 02:00', projects: ['order-service'], provider: 'claude', model: 'claude-sonnet-5-5', env: 'Worktree', out: '收件箱', last: { ok: true, text: '今天 02:00 · 无失败用例' }, next: '明天 02:00', on: true },
  { id: 'a3', name: '线上错误日志巡检', desc: '通过 SSH 读取 prod-api-* 最近 30 分钟错误日志，聚类后仅在出现新错误时通知。', cron: '*/30 * * * *', human: '每 30 分钟', projects: ['order-service'], provider: 'corp', model: 'claude-haiku-5-5', env: '只读 · SSH', out: 'Slack #order-alerts', last: { ok: false, text: '10:30 · 新错误 1 类' }, next: '11:00', on: true },
  { id: 'a4', name: '周五 PR 周报', desc: '汇总本周合并的 PR、未关闭的 Review 与风险项，发送到团队频道。', cron: '30 17 * * 5', human: '每周五 17:30', projects: ['order-service', 'admin-web'], provider: 'deepseek', model: 'deepseek-chat', env: '只读', out: 'Slack #team-order', last: { ok: true, text: '上周五 · 已发送' }, next: '本周五 17:30', on: false },
];
const TRIGGERS = [
  { id: 'g1', src: 'GitHub', icon: 'git-pull-request', when: 'PR 评论中 @omni', then: '运行工作流「PR 多模型审查」并回复评论', provider: 'gemini', model: 'gemini-2.5-pro', on: true },
  { id: 'g2', src: 'Slack / 飞书 Bot', icon: 'bot', when: '频道中 @Omni 或私信 Bot', then: '在对应项目创建线程，结果回帖到原消息', provider: 'claude', model: 'claude-sonnet-5-5', on: true },
  { id: 'g3', src: 'Sentry Webhook', icon: 'siren', when: 'order-service 出现新的 error 级问题', then: '运行工作流「线上告警诊断」', provider: 'claude', model: 'claude-opus-5-5', on: true },
  { id: 'g4', src: 'Git Hook', icon: 'git-commit-horizontal', when: '推送到 main', then: '生成变更摘要并更新 CHANGELOG', provider: 'deepseek', model: 'deepseek-chat', on: false },
  { id: 'g5', src: '文件监听', icon: 'file-search', when: 'migrations/*.sql 发生变更', then: '让 Agent 检查迁移脚本的锁表风险', provider: 'corp', model: 'claude-sonnet-5-5', on: true },
];
const INBOX = [
  { id: 'i1', unread: true, title: '发现新错误：refund amount mismatch（12 次）', auto: '线上错误日志巡检', time: '10:30', ok: false, thread: 't1' },
  { id: 'i2', unread: true, title: '已修复 grpc-go 已知漏洞，PR 等待审查', auto: '每日依赖安全巡检', time: '09:04', ok: true, thread: 't3' },
  { id: 'i3', unread: true, title: 'main 分支无失败用例', auto: '夜间失败测试修复', time: '02:01', ok: true },
  { id: 'i4', unread: false, title: '本周合并 14 个 PR，2 个风险项', auto: '周五 PR 周报', time: '上周五', ok: true },
];

/* ---------------- 扩展 / 技能 / MCP ---------------- */
const EXTENSIONS = [
  { id: 'golang.go', name: 'Go', pub: 'Go Team at Google', verified: true, installed: true, color: '#00add8', letter: 'Go', desc: 'Go 语言支持：gopls、Delve 调试、测试、代码导航', dl: '1,200万+', rating: 4.6, compat: 'full', contrib: ['语言：Go', '调试器：go (Delve)', '命令 46 个', '设置 120 项'] },
  { id: 'redhat.vscode-yaml', name: 'YAML', pub: 'Red Hat', verified: true, installed: true, color: '#cc0000', letter: 'Y', desc: 'YAML 语言支持，内置 Kubernetes Schema', dl: '2,000万+', rating: 4.5, compat: 'full', contrib: ['语言：YAML', 'JSON Schema 关联'] },
  { id: 'eamodio.gitlens', name: 'GitLens', pub: 'GitKraken', verified: true, installed: true, color: '#4b9fe1', letter: 'GL', desc: '行内 Blame、代码作者、提交历史可视化', dl: '3,000万+', rating: 4.4, compat: 'partial', note: '行内 Blame、悬停与命令可用；提交图等 Webview 面板不可用（Omni 不支持 Webview）；与内置 Git 工具窗口并存', contrib: ['命令 210 个', '视图 9 个（Webview）', '编辑器装饰'] },
  { id: 'usernamehw.errorlens', name: 'Error Lens', pub: 'usernamehw', installed: true, color: '#e5484d', letter: 'EL', desc: '在行尾内联显示诊断信息', dl: '1,000万+', rating: 4.8, compat: 'full', contrib: ['编辑器装饰', '设置 40 项'] },
  { id: 'redhat.java', name: 'Language Support for Java™', pub: 'Red Hat', verified: true, color: '#f0883e', letter: 'J', lang: 'java', desc: 'Eclipse JDT 语言服务器：补全、导航、重构、Maven / Gradle 项目导入', dl: '3,000万+', rating: 4.3, compat: 'full', contrib: ['语言：Java', '语言服务器：JDT LS', '命令 60+ 项'] },
  { id: 'vscjava.vscode-java-debug', name: 'Debugger for Java', pub: 'Microsoft', verified: true, color: '#e76f00', letter: 'JD', lang: 'java', desc: '基于 java-debug 的调试适配器（DAP），支持热替换', dl: '2,500万+', rating: 4.4, compat: 'full', contrib: ['调试器：java'] },
  { id: 'vscjava.vscode-java-test', name: 'Test Runner for Java', pub: 'Microsoft', verified: true, color: '#c25e00', letter: 'JT', lang: 'java', desc: '运行和调试 JUnit 4 / 5、TestNG 测试', dl: '2,000万+', rating: 4.2, compat: 'full', contrib: ['测试适配器：JUnit / TestNG'] },
  { id: 'vscjava.vscode-gradle', name: 'Gradle for Java', pub: 'Microsoft', verified: true, color: '#02303a', letter: 'G', lang: 'java', desc: 'Gradle 任务、依赖视图与构建', dl: '1,500万+', rating: 4.0, compat: 'partial', note: '任务树视图以内置「运行配置」呈现；依赖图（Webview）不可用', contrib: ['任务提供者：gradle'] },
  { id: 'ms-python.python', name: 'Python', pub: 'Microsoft', verified: true, installed: true, color: '#3776ab', letter: 'Py', lang: 'python', desc: 'Python 解释器选择、虚拟环境、测试（pytest / unittest）', dl: '1.5亿+', rating: 4.2, compat: 'full', contrib: ['语言：Python', '测试适配器：pytest'] },
  { id: 'detachhead.basedpyright', name: 'basedpyright', pub: 'detachhead', installed: true, color: '#5b8cff', letter: 'BP', lang: 'python', desc: 'Pyright 的社区分支：类型检查、补全与导航（替代仅限微软产品使用的 Pylance）', dl: '50万+', rating: 4.7, compat: 'full', contrib: ['语言服务器：basedpyright'] },
  { id: 'ms-python.debugpy', name: 'Python Debugger', pub: 'Microsoft', verified: true, installed: true, color: '#ffd43b', letter: 'PD', lang: 'python', desc: '基于 debugpy 的调试适配器', dl: '6,000万+', rating: 4.5, compat: 'full', contrib: ['调试器：debugpy'] },
  { id: 'charliermarsh.ruff', name: 'Ruff', pub: 'Astral', verified: true, installed: true, color: '#d7ff64', letter: 'R', lang: 'python', desc: '极快的 Python Lint 与格式化', dl: '400万+', rating: 4.8, compat: 'full', contrib: ['格式化器：ruff', '诊断'] },
  { id: 'vitest.explorer', name: 'Vitest', pub: 'Vitest', verified: true, installed: true, color: '#729b1b', letter: 'Vi', lang: 'ts', desc: '在编辑器内运行和调试 Vitest 测试', dl: '100万+', rating: 4.4, compat: 'full', contrib: ['测试适配器：vitest'] },
  { id: 'rust-lang.rust-analyzer', name: 'rust-analyzer', pub: 'The Rust Programming Language', verified: true, color: '#ce422b', letter: 'Rs', lang: 'rust', desc: 'Rust 语言服务器', dl: '500万+', rating: 4.6, compat: 'full', contrib: ['语言：Rust', '语言服务器：rust-analyzer'] },
  { id: 'llvm-vs-code-extensions.vscode-clangd', name: 'clangd', pub: 'LLVM', verified: true, color: '#3a75b0', letter: 'C', lang: 'cpp', desc: 'C / C++ 补全、导航与诊断', dl: '300万+', rating: 4.5, compat: 'full', contrib: ['语言：C / C++', '语言服务器：clangd'] },
  { id: 'zxh404.vscode-proto3', name: 'vscode-proto3', pub: 'zxh404', color: '#7b61ff', letter: 'PB', desc: 'Protobuf 3 语法高亮、补全与格式化', dl: '100万+', rating: 4.3, compat: 'full', contrib: ['语言：proto3', '格式化器'] },
  { id: 'ms-azuretools.vscode-docker', name: 'Docker', pub: 'Microsoft', verified: true, color: '#2496ed', letter: 'D', desc: '构建、管理与部署容器化应用', dl: '3,000万+', rating: 4.5, compat: 'partial', note: '树视图完全支持；Webview 视图不可用', contrib: ['视图 5 个', '任务提供者', '调试配置'] },
  { id: 'humao.rest-client', name: 'REST Client', pub: 'Huachao Mao', color: '#d6492f', letter: 'RC', desc: '发送 HTTP 请求；.http 格式与内置 HTTP 客户端互通', dl: '500万+', rating: 4.7, compat: 'full', contrib: ['语言：http', '命令 12 个'] },
  { id: 'vscodevim.vim', name: 'Vim', pub: 'vscodevim', color: '#019833', letter: 'V', desc: 'Vim 键位模拟（可与 GoLand Keymap 叠加）', dl: '600万+', rating: 4.2, compat: 'full', contrib: ['按键绑定', '设置 90 项'] },
  { id: 'dbaeumer.vscode-eslint', name: 'ESLint', pub: 'Microsoft', verified: true, color: '#4b32c3', letter: 'ES', desc: '将 ESLint 集成到编辑器', dl: '3,000万+', rating: 4.5, compat: 'full', contrib: ['诊断', '代码操作'] },
  { id: 'esbenp.prettier-vscode', name: 'Prettier', pub: 'Prettier', verified: true, color: '#56b3b4', letter: 'P', desc: '有主见的代码格式化工具', dl: '4,000万+', rating: 4.0, compat: 'full', contrib: ['格式化器'] },
];
const SKILLS = [
  { name: 'go-table-test', desc: '为 Go 函数生成表驱动单测，覆盖边界与错误分支', scope: '团队', src: 'git@github.com:acme/omni-skills', on: true },
  { name: 'money-safety', desc: '检查金额计算是否使用 decimal，禁止 float 参与金额运算', scope: '项目 · order-service', src: '.omni/skills/money-safety', on: true },
  { name: 'conventional-commit', desc: '按 Conventional Commits 生成提交信息与 PR 描述', scope: '全局', src: '~/.omni/skills', on: true },
  { name: 'sql-readonly-guard', desc: '对生产数据源的 SQL 做只读校验与 EXPLAIN 成本检查', scope: '全局', src: '~/.omni/skills', on: true },
  { name: 'incident-triage', desc: '线上告警分诊：拉日志、关联最近发布、给出回滚建议', scope: '团队', src: 'git@github.com:acme/omni-skills', on: false },
];
const MCPS = [
  { name: 'GitHub', type: 'HTTP', status: 'connected', tools: 42, scope: '全局' },
  { name: 'Jira', type: 'HTTP', status: 'connected', tools: 18, scope: '全局' },
  { name: 'Sentry', type: 'HTTP', status: 'auth', tools: 12, scope: 'order-service' },
  { name: 'Postgres（只读）', type: 'stdio', status: 'connected', tools: 4, scope: 'order-service' },
  { name: 'Playwright', type: 'stdio', status: 'stopped', tools: 21, scope: 'admin-web' },
  { name: 'Slack', type: 'HTTP', status: 'connected', tools: 9, scope: '全局' },
];

/* ---------------- 工作流（画布） ---------------- */
const WORKFLOWS = [
  { id: 'wf1', name: '需求到 PR 流水线', ver: 'v3', desc: 'Jira Story 指派后自动：方案 → 前后端并行实现 → 测试（失败自动修复）→ 审查 → 人工审批 → PR', last: '12 分钟前 · 成功',
    nodes: [
      { id: 'n1', type: 'trigger', title: 'Jira Story 指派给我', sub: 'project = ORD AND assignee = currentUser()', x: 240, y: 20 },
      { id: 'n2', type: 'agent', title: '需求分析 & 技术方案', provider: 'claude', model: 'claude-opus-5-5', effort: '高', tools: ['读文件', '搜索', 'Jira'], x: 240, y: 138 },
      { id: 'n3', type: 'agent', title: '后端实现', provider: 'codex', model: 'gpt-5-codex', effort: '中', tools: ['读文件', '写文件', 'Shell'], x: 80, y: 256 },
      { id: 'n4', type: 'agent', title: '前端实现', provider: 'corp', model: 'claude-sonnet-5-5', effort: '中', tools: ['读文件', '写文件', 'Shell'], x: 400, y: 256 },
      { id: 'n5', type: 'tool', title: '运行测试', sub: 'Shell · make test && pnpm test', x: 240, y: 374 },
      { id: 'n6', type: 'cond', title: '测试通过？', sub: '{{n5.exitCode}} == 0', x: 240, y: 492 },
      { id: 'n8', type: 'agent', title: '代码审查', provider: 'gemini', model: 'gemini-2.5-pro', effort: '高', tools: ['读文件', 'Git'], x: 80, y: 610 },
      { id: 'n7', type: 'agent', title: '修复失败用例', provider: 'deepseek', model: 'deepseek-reasoner', effort: '高', tools: ['读文件', '写文件', 'Shell'], x: 400, y: 610 },
      { id: 'n9', type: 'human', title: '人工审批', sub: '审批人：我 · 超时 24h', x: 80, y: 728 },
      { id: 'n10', type: 'output', title: '创建 PR 并通知', sub: 'GitHub PR · Slack #team-order', x: 400, y: 728 },
    ],
    edges: [['n1', 'n2'], ['n2', 'n3'], ['n2', 'n4'], ['n3', 'n5'], ['n4', 'n5'], ['n5', 'n6'], ['n6', 'n8', '是'], ['n6', 'n7', '否'], ['n7', 'n5', '重试 ≤ 3'], ['n8', 'n9'], ['n9', 'n10']],
    run: ['n1', 'n2', ['n3', 'n4'], 'n5', 'n6:否', 'n7', 'n5', 'n6:是', 'n8', 'n9', 'n10'],
    logs: { 'n5#1': '运行测试 → ✗ exit 1（2 个用例失败）', 'n5#2': '运行测试 → ✓ exit 0（131 通过）' } },
  { id: 'wf2', name: '线上告警诊断', ver: 'v5', desc: 'Sentry 告警 → 采集日志与发布记录 → 根因分析 → 需要时生成热修复', last: '昨天 · 成功',
    nodes: [
      { id: 'n1', type: 'trigger', title: 'Sentry 新 error 告警', sub: 'project: order-service · level ≥ error', x: 240, y: 20 },
      { id: 'n2', type: 'tool', title: '采集上下文', sub: 'SSH 日志 · 最近发布 · Sentry 事件', x: 240, y: 138 },
      { id: 'n3', type: 'agent', title: '根因分析', provider: 'claude', model: 'claude-opus-5-5', effort: '高', tools: ['读文件', 'SSH', '数据库'], x: 240, y: 256 },
      { id: 'n4', type: 'cond', title: '需要代码修复？', sub: '{{n3.verdict}} == "code"', x: 240, y: 374 },
      { id: 'n5', type: 'agent', title: '生成热修复', provider: 'codex', model: 'gpt-5-codex', effort: '中', tools: ['读文件', '写文件', 'Shell'], x: 80, y: 492 },
      { id: 'n6', type: 'output', title: '通知值班', sub: 'Slack #order-oncall', x: 400, y: 492 },
      { id: 'n7', type: 'human', title: '值班审批', sub: '审批人：值班表 · 超时 30m', x: 80, y: 610 },
      { id: 'n8', type: 'output', title: '发布热修复 PR', sub: 'GitHub PR · hotfix/*', x: 80, y: 728 },
    ],
    edges: [['n1', 'n2'], ['n2', 'n3'], ['n3', 'n4'], ['n4', 'n5', '是'], ['n4', 'n6', '否'], ['n5', 'n7'], ['n7', 'n8']],
    run: ['n1', 'n2', 'n3', 'n4:是', 'n5', 'n7', 'n8'], logs: {} },
  { id: 'wf3', name: 'PR 多模型审查', ver: 'v2', desc: '三个模型并行从不同角度审查，再由另一个模型汇总去重后回帖', last: '35 分钟前 · 成功',
    nodes: [
      { id: 'n1', type: 'trigger', title: 'PR 评论 @omni review', sub: 'GitHub · acme/*', x: 240, y: 20 },
      { id: 'n2', type: 'tool', title: '获取 Diff 与上下文', sub: 'Git · gh pr diff', x: 240, y: 138 },
      { id: 'n3', type: 'agent', title: '逻辑与正确性', provider: 'claude', model: 'claude-opus-5-5', effort: '高', tools: ['读文件'], x: 0, y: 268 },
      { id: 'n4', type: 'agent', title: '安全审查', provider: 'gemini', model: 'gemini-2.5-pro', effort: '高', tools: ['读文件'], x: 240, y: 268 },
      { id: 'n5', type: 'agent', title: '风格与规范', provider: 'corp', model: 'claude-haiku-5-5', effort: '低', tools: ['读文件'], x: 480, y: 268 },
      { id: 'n6', type: 'agent', title: '汇总去重', provider: 'deepseek', model: 'deepseek-chat', effort: '中', tools: [], x: 240, y: 398 },
      { id: 'n7', type: 'output', title: '发布 Review 评论', sub: 'GitHub Review · 行内评论', x: 240, y: 516 },
    ],
    edges: [['n1', 'n2'], ['n2', 'n3'], ['n2', 'n4'], ['n2', 'n5'], ['n3', 'n6'], ['n4', 'n6'], ['n5', 'n6'], ['n6', 'n7']],
    run: ['n1', 'n2', ['n3', 'n4', 'n5'], 'n6', 'n7'], logs: {} },
];
