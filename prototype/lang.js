/* ================= 多语言支持 =================
 * 1. 每个项目有自己的文件树与打开的标签页（切换项目时保存 / 恢复）
 * 2. 语言包 = 一组 VS Code 扩展（LSP 语言服务 + DAP 调试器 + 测试适配器），从 Open VSX 安装
 *    Go、TypeScript / JavaScript、Shell 内置；Java、Python、Rust、C/C++ 等通过语言包接入
 * 3. 打开项目时按标志文件自动识别语言，未安装语言包时在编辑器顶部提示安装
 * 安装状态持久化到 localStorage 'omni.lang.v1'。
 */
'use strict';

/* ---------- 示例项目文件 ---------- */
const PROJECT_FILES = {
  'loyalty-service': {
    'build.gradle.kts': `plugins {
    java
    id("org.springframework.boot") version "3.4.0"
    id("io.spring.dependency-management") version "1.1.6"
}

group = "com.acme"
version = "0.7.0"

java {
    toolchain { languageVersion = JavaLanguageVersion.of(21) }
}

dependencies {
    implementation("org.springframework.boot:spring-boot-starter-web")
    implementation("org.springframework.boot:spring-boot-starter-data-jpa")
    runtimeOnly("org.postgresql:postgresql")
    testImplementation("org.springframework.boot:spring-boot-starter-test")
}

tasks.test { useJUnitPlatform() }`,
    'src/main/java/com/acme/loyalty/LoyaltyApplication.java': `package com.acme.loyalty;

import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;

@SpringBootApplication
public class LoyaltyApplication {

    public static void main(String[] args) {
        SpringApplication.run(LoyaltyApplication.class, args);
    }
}`,
    'src/main/java/com/acme/loyalty/points/PointsService.java': `package com.acme.loyalty.points;

import java.math.BigDecimal;
import java.math.RoundingMode;
import java.time.Clock;
import java.time.LocalDate;
import java.util.List;
import org.springframework.stereotype.Service;

/** 积分发放与过期：每实付 1 元得 1 积分，积分在获得当月起第 12 个自然月末过期。 */
@Service
public class PointsService {

    private static final BigDecimal RATE = BigDecimal.ONE;
    private final PointsRepository repo;
    private final Clock clock;

    public PointsService(PointsRepository repo, Clock clock) {
        this.repo = repo;
        this.clock = clock;
    }

    public int earn(long memberId, BigDecimal paidAmount) {
        int points = paidAmount.multiply(RATE).setScale(0, RoundingMode.DOWN).intValue();
        repo.save(new PointsLedger(memberId, points, LocalDate.now(clock)));
        return points;
    }

    public LocalDate expiresAt(LocalDate earnedOn) {
        return earnedOn.plusMonths(12).withDayOfMonth(1).minusDays(1);
    }

    public int balance(long memberId) {
        LocalDate today = LocalDate.now(clock);
        List<PointsLedger> entries = repo.findByMemberId(memberId);
        return entries.stream()
                .filter(e -> !expiresAt(e.earnedOn()).isBefore(today))
                .mapToInt(PointsLedger::points)
                .sum();
    }
}`,
    'src/main/java/com/acme/loyalty/points/PointsController.java': `package com.acme.loyalty.points;

import java.math.BigDecimal;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

/** 积分接口（controller）：只做参数校验，业务逻辑在 PointsService。 */
@RestController
@RequestMapping("/api/v1/members/{memberId}/points")
public class PointsController {

    private final PointsService service;

    public PointsController(PointsService service) {
        this.service = service;
    }

    @PostMapping("/earn")
    public int earn(@PathVariable long memberId, @RequestParam BigDecimal paidAmount) {
        return service.earn(memberId, paidAmount);
    }

    @GetMapping
    public int balance(@PathVariable long memberId) {
        return service.balance(memberId);
    }
}`,
    'src/main/java/com/acme/loyalty/points/PointsRepository.java': `package com.acme.loyalty.points;

import java.util.List;

/** 积分流水仓储。生产环境用 JdbcPointsRepository，单测用 InMemoryPointsRepository。 */
public interface PointsRepository {

    /** 追加一条积分流水；save 不做去重，调用方保证幂等。 */
    void save(PointsLedger entry);

    List<PointsLedger> findByMemberId(long memberId);
}`,
    'src/main/java/com/acme/loyalty/points/JdbcPointsRepository.java': `package com.acme.loyalty.points;

import java.sql.Date;
import java.util.List;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Repository;

@Repository
public class JdbcPointsRepository implements PointsRepository {

    private final JdbcTemplate jdbc;

    public JdbcPointsRepository(JdbcTemplate jdbc) {
        this.jdbc = jdbc;
    }

    @Override
    public void save(PointsLedger entry) {
        jdbc.update("insert into points_ledger(member_id, points, earned_on) values (?, ?, ?)",
                entry.memberId(), entry.points(), Date.valueOf(entry.earnedOn()));
    }

    @Override
    public List<PointsLedger> findByMemberId(long memberId) {
        return jdbc.query("select member_id, points, earned_on from points_ledger where member_id = ?",
                (rs, i) -> new PointsLedger(rs.getLong(1), rs.getInt(2), rs.getDate(3).toLocalDate()), memberId);
    }
}`,
    'src/main/java/com/acme/loyalty/points/PointsLedger.java': `package com.acme.loyalty.points;

import java.time.LocalDate;

public record PointsLedger(long memberId, int points, LocalDate earnedOn) {
}`,
    'src/test/java/com/acme/loyalty/points/InMemoryPointsRepository.java': `package com.acme.loyalty.points;

import java.util.ArrayList;
import java.util.List;

/** PointsRepository 的内存实现，只在单测中使用。 */
class InMemoryPointsRepository implements PointsRepository {

    private final List<PointsLedger> rows = new ArrayList<>();

    @Override
    public void save(PointsLedger entry) {
        rows.add(entry);
    }

    @Override
    public List<PointsLedger> findByMemberId(long memberId) {
        return rows.stream().filter(r -> r.memberId() == memberId).toList();
    }
}`,
    'src/test/java/com/acme/loyalty/points/TestFixtures.java': `package com.acme.loyalty.points;

import java.time.Clock;
import java.time.LocalDate;
import java.time.ZoneOffset;

final class TestFixtures {

    static PointsService pointsService(String today) {
        PointsRepository repo = new InMemoryPointsRepository();
        // 会员 7：一条未过期、一条已过期（save 顺序与过期判断无关）
        repo.save(new PointsLedger(7L, 120, LocalDate.parse("2026-03-02")));
        repo.save(new PointsLedger(7L, 80, LocalDate.parse("2025-10-01")));
        Clock clock = Clock.fixed(LocalDate.parse(today).atStartOfDay().toInstant(ZoneOffset.UTC), ZoneOffset.UTC);
        return new PointsService(repo, clock);
    }
}`,
    'src/test/java/com/acme/loyalty/points/PointsServiceTest.java': `package com.acme.loyalty.points;

import static org.assertj.core.api.Assertions.assertThat;

import java.math.BigDecimal;
import java.time.LocalDate;
import org.junit.jupiter.api.Test;

class PointsServiceTest {

    private final PointsService service = TestFixtures.pointsService("2026-12-07");

    @Test
    void earnRoundsDownFractionalYuan() {
        assertThat(service.earn(42L, new BigDecimal("41.31"))).isEqualTo(41);
    }

    @Test
    void expiresAtEndOfTwelfthMonth() {
        assertThat(service.expiresAt(LocalDate.parse("2026-01-15")))
                .isEqualTo(LocalDate.parse("2026-12-31"));
    }

    @Test
    void balanceIgnoresExpiredPoints() {
        assertThat(service.balance(7L)).isEqualTo(120);
    }
}`,
    'src/main/resources/application.yml': `server:
  port: 8081
spring:
  application:
    name: loyalty-service
  datasource:
    url: jdbc:postgresql://localhost:5432/loyalty
    username: loyalty
    password: \${DB_PASSWORD}
loyalty:
  points:
    expiry-months: 12`,
  },
  'risk-engine': {
    'pyproject.toml': `[project]
name = "risk-engine"
version = "0.4.2"
requires-python = ">=3.12"
dependencies = [
    "fastapi>=0.115",
    "uvicorn[standard]>=0.32",
    "redis>=5.2",
]

[dependency-groups]
dev = ["pytest>=8.3", "ruff>=0.8"]

[tool.ruff]
line-length = 100`,
    'app/main.py': `from fastapi import FastAPI

from app.api.score import router

app = FastAPI(title="risk-engine")
app.include_router(router)


if __name__ == "__main__":
    import uvicorn

    uvicorn.run("app.main:app", host="127.0.0.1", port=8000, reload=True)`,
    'app/api/score.py': `from fastapi import APIRouter, Depends

from app.rules.blacklist import BlacklistRule
from app.rules.velocity import VelocityRule
from app.services.rule_scoring import RuleBasedScoring
from app.services.scoring import ScoringService

router = APIRouter()
_scoring = RuleBasedScoring([VelocityRule(max_orders=5, window_seconds=600), BlacklistRule({"u-fraud"})])


def get_scoring() -> ScoringService:
    return _scoring


@router.post("/v1/score")
async def score(order: dict, svc: ScoringService = Depends(get_scoring)) -> dict:
    decision = svc.evaluate(order)
    return {"order_id": order["id"], "risk": decision.level, "rules": decision.hits}`,
    'app/services/scoring.py': `from abc import ABC, abstractmethod
from dataclasses import dataclass


@dataclass
class Decision:
    level: str
    hits: list[str]


class ScoringService(ABC):
    """风控评分服务：接口层只依赖它，便于替换实现、在测试中打桩。"""

    @abstractmethod
    def evaluate(self, order: dict) -> Decision:
        """给订单打分：命中任一规则即为 high。evaluate 不修改订单。"""`,
    'app/services/rule_scoring.py': `from app.rules.base import Rule
from app.services.scoring import Decision, ScoringService


class RuleBasedScoring(ScoringService):
    """按规则列表逐条检查，规则之间相互独立。"""

    def __init__(self, rules: list[Rule]):
        self.rules = rules

    def evaluate(self, order: dict) -> Decision:
        hits: list[str] = []
        for rule in self.rules:
            hits += rule.check(order["user_id"], order["created_at"])
        return Decision(level="high" if hits else "low", hits=hits)`,
    'app/rules/base.py': `from abc import ABC, abstractmethod


class Rule(ABC):
    """风控规则的抽象基类。"""

    name: str

    @abstractmethod
    def check(self, user_id: str, ts: int) -> list[str]:
        """返回命中的规则名，未命中返回空列表。每次下单都会调用 check，必须很快。"""`,
    'app/rules/blacklist.py': `from app.rules.base import Rule


class BlacklistRule(Rule):
    """黑名单用户直接命中。"""

    name = "blacklist"

    def __init__(self, users: set[str]):
        self.users = users

    def check(self, user_id: str, ts: int) -> list[str]:
        return ["blacklist"] if user_id in self.users else []`,
    'app/rules/velocity.py': `from collections import defaultdict, deque
from dataclasses import dataclass, field

from app.rules.base import Rule


@dataclass
class VelocityRule(Rule):
    """同一用户在时间窗口内下单次数超过阈值即命中。"""

    max_orders: int
    window_seconds: int
    _seen: dict[str, deque[int]] = field(default_factory=lambda: defaultdict(deque))

    def check(self, user_id: str, ts: int) -> list[str]:
        q = self._seen[user_id]
        while q and ts - q[0] > self.window_seconds:
            q.popleft()
        q.append(ts)
        return ["velocity"] if len(q) > self.max_orders else []`,
    'tests/test_velocity.py': `from app.rules.velocity import VelocityRule


def test_allows_orders_under_threshold():
    rule = VelocityRule(max_orders=3, window_seconds=60)
    assert all(rule.check("u1", t) == [] for t in (0, 10, 20))


def test_flags_burst_within_window():
    rule = VelocityRule(max_orders=3, window_seconds=60)
    hits = [rule.check("u1", t) for t in (0, 5, 10, 15)]
    assert hits[-1] == ["velocity"]


def test_window_slides():
    rule = VelocityRule(max_orders=1, window_seconds=60)
    rule.check("u1", 0)
    assert rule.check("u1", 120) == []`,
    'tests/test_scoring.py': `from app.rules.base import Rule
from app.services.rule_scoring import RuleBasedScoring
from app.services.scoring import Decision, ScoringService


class AlwaysHit(Rule):
    """测试替身：check 永远命中。"""

    def check(self, user_id: str, ts: int) -> list[str]:
        return ["always"]


class StubScoring(ScoringService):
    """测试替身：evaluate 固定返回 low，用于测试接口层。"""

    def evaluate(self, order: dict) -> Decision:
        return Decision(level="low", hits=[])


def test_high_when_any_rule_hits():
    svc = RuleBasedScoring([AlwaysHit()])
    assert svc.evaluate({"user_id": "u1", "created_at": 0}).level == "high"


def test_low_without_rules():
    svc = RuleBasedScoring([])
    assert svc.evaluate({"user_id": "u1", "created_at": 0}).hits == []`,
  },
  'admin-web': {
    'package.json': `{
  "name": "admin-web",
  "version": "0.9.0",
  "private": true,
  "type": "module",
  "scripts": {
    "dev": "vite",
    "build": "tsc -b && vite build",
    "test": "vitest",
    "lint": "eslint .",
    "release": "node scripts/release.js"
  },
  "dependencies": { "react": "^19.0.0", "decimal.js": "^10.4.3" },
  "devDependencies": { "typescript": "^5.7.2", "vite": "^6.0.3", "vitest": "^2.1.8" }
}`,
    'src/features/refund/calc.ts': `import Decimal from 'decimal.js';

export interface RefundItem {
  sku: string;
  qty: number;
  unitPrice: string;
}

/** 按实付比例分摊优惠后计算退款金额，与后端 CalcRefund 保持一致 */
export function calcRefund(items: RefundItem[], subtotal: string, paid: string): string {
  const ratio = new Decimal(paid).div(subtotal);
  const total = items.reduce((sum, it) => sum.plus(new Decimal(it.unitPrice).times(it.qty)), new Decimal(0));
  return total.times(ratio).toDecimalPlaces(2, Decimal.ROUND_HALF_UP).toFixed(2);
}`,
    'src/features/refund/calc.test.ts': `import { describe, expect, it } from 'vitest';
import { calcRefund } from './calc';

describe('calcRefund', () => {
  it('按实付比例分摊优惠', () => {
    expect(calcRefund([{ sku: 'A-102', qty: 1, unitPrice: '15.30' }], '45.90', '41.31')).toBe('13.77');
  });

  it('全额退款', () => {
    expect(calcRefund([{ sku: 'B-210', qty: 3, unitPrice: '15.30' }], '45.90', '45.90')).toBe('45.90');
  });
});`,
    'src/features/refund/RefundDialog.tsx': `import { useState } from 'react';
import { calcRefund, type RefundItem } from './calc';
import { submitPartialRefund } from './submit';
import type { RefundApi } from '../../api/refundApi';
import type { Order } from '../../api/types';

interface Props {
  order: Order;
  api: RefundApi;
  onDone: (refundId: string) => void;
}

export function RefundDialog({ order, api, onDone }: Props) {
  const [items, setItems] = useState<RefundItem[]>([]);
  const amount = calcRefund(items, order.subtotal, order.paidAmount);
  const confirm = async () => onDone((await submitPartialRefund(api, order.id, items)).refundId);

  return (
    <Dialog title="部分退款" onConfirm={confirm}>
      <ItemPicker items={order.items} value={items} onChange={setItems} />
      <p className="refund-total">退款金额：¥{amount}</p>
    </Dialog>
  );
}`,
    'src/features/refund/submit.ts': `import type { RefundItem } from './calc';
import type { RefundApi, RefundResult } from '../../api/refundApi';

/** 校验后提交部分退款；金额以后端计算结果为准 */
export async function submitPartialRefund(api: RefundApi, orderId: string, items: RefundItem[]): Promise<RefundResult> {
  if (!items.length) throw new Error('至少选择一件商品');
  return api.submitRefund(orderId, items, 'partial');
}`,
    'src/features/refund/submit.test.ts': `import { describe, expect, it } from 'vitest';
import { submitPartialRefund } from './submit';
import type { RefundItem } from './calc';
import type { RefundApi, RefundResult } from '../../api/refundApi';

// 测试替身：记录 submitRefund 收到的订单号
class FakeRefundApi implements RefundApi {
  calls: string[] = [];

  async submitRefund(orderId: string, items: RefundItem[], reason: string): Promise<RefundResult> {
    this.calls.push(orderId);
    return { refundId: 'rf_1', amount: '13.77' };
  }

  async getRefund(refundId: string): Promise<RefundResult> {
    return { refundId, amount: '0.00' };
  }
}

describe('submitPartialRefund', () => {
  it('提交选中的商品', async () => {
    const api = new FakeRefundApi();
    await submitPartialRefund(api, '10293', [{ sku: 'A-102', qty: 1, unitPrice: '15.30' }]);
    expect(api.calls).toEqual(['10293']);
  });

  it('没有选择商品时不调用 submitRefund', async () => {
    const api = new FakeRefundApi();
    await expect(submitPartialRefund(api, '10293', [])).rejects.toThrow();
    expect(api.calls).toEqual([]);
  });
});`,
    'src/api/refundApi.ts': `import type { RefundItem } from '../features/refund/calc';

export interface RefundResult {
  refundId: string;
  amount: string;
}

/** 退款接口：页面只依赖这个接口，生产环境用 HTTP 实现，测试用内存实现 */
export interface RefundApi {
  /** 提交部分退款；submitRefund 按订单号幂等 */
  submitRefund(orderId: string, items: RefundItem[], reason: string): Promise<RefundResult>;
  getRefund(refundId: string): Promise<RefundResult>;
}`,
    'src/api/httpRefundApi.ts': `import type { RefundItem } from '../features/refund/calc';
import type { RefundApi, RefundResult } from './refundApi';

export class HttpRefundApi implements RefundApi {
  constructor(private readonly baseUrl: string) {}

  async submitRefund(orderId: string, items: RefundItem[], reason: string): Promise<RefundResult> {
    const res = await fetch(\`\${this.baseUrl}/v1/orders/\${orderId}/refund\`, { method: 'POST', body: JSON.stringify({ items, reason }) });
    if (!res.ok) throw new Error(\`submitRefund failed: \${res.status}\`);
    return res.json();
  }

  async getRefund(refundId: string): Promise<RefundResult> {
    return (await fetch(\`\${this.baseUrl}/v1/refunds/\${refundId}\`)).json();
  }
}`,
    'scripts/release.js': `#!/usr/bin/env node
// 发布脚本：打 tag 并输出变更摘要；--dry-run 只打印命令
import { execSync } from 'node:child_process';
import { readFileSync } from 'node:fs';

const pkg = JSON.parse(readFileSync('package.json', 'utf8'));
const dryRun = process.argv.includes('--dry-run');

function sh(cmd) {
  console.log(\`$ \${cmd}\`);
  return dryRun ? '' : execSync(cmd, { encoding: 'utf8' }).trim();
}

const last = sh('git describe --tags --abbrev=0');
console.log(\`releasing v\${pkg.version} (since \${last || 'n/a'})\`);
sh(\`git tag v\${pkg.version}\`);`,
  },
  'payment-gateway': {
    'cmd/gateway/main.go': tabify(`package main

import (
    "log"
    "net/http"

    "github.com/acme/payment-gateway/internal/capture"
)

func main() {
    mux := http.NewServeMux()
    mux.HandleFunc("POST /v1/capture", capture.Handle)
    log.Println("payment-gateway listening on :9090")
    log.Fatal(http.ListenAndServe(":9090", mux))
}`),
    'internal/capture/capture.go': tabify(`package capture

import (
    "encoding/json"
    "net/http"
)

type Request struct {
    OrderID string \`json:"order_id"\`
    Amount  string \`json:"amount"\`
}

func Handle(w http.ResponseWriter, r *http.Request) {
    var req Request
    if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
        http.Error(w, err.Error(), http.StatusBadRequest)
        return
    }
    json.NewEncoder(w).Encode(map[string]string{"status": "captured", "order_id": req.OrderID})
}`),
    'go.mod': `module github.com/acme/payment-gateway

go 1.23`,
  },
  'infra-scripts': {
    'deploy.sh': `#!/usr/bin/env bash
# 用法：./deploy.sh <staging|prod> [--dry-run]
set -euo pipefail

ENV="\${1:?需要指定环境}"
DRY_RUN="\${2:-}"

echo "deploying to \${ENV}"
terraform -chdir="envs/\${ENV}" plan -out=plan.tfplan
if [[ "\${DRY_RUN}" == "--dry-run" ]]; then
  echo "--dry-run：跳过 apply"
  exit 0
fi
terraform -chdir="envs/\${ENV}" apply plan.tfplan`,
    'scripts/rotate_certs.py': `"""轮换即将过期的 TLS 证书。"""
import datetime as dt
import sys


def main(days: int = 14) -> int:
    soon = dt.date.today() + dt.timedelta(days=days)
    print(f"checking certificates expiring before {soon}")
    return 0


if __name__ == "__main__":
    sys.exit(main())`,
    'README.md': `# infra-scripts

- \`deploy.sh\`：Terraform 部署（staging / prod）
- \`scripts/rotate_certs.py\`：证书轮换`,
  },
};
const WS_DEFAULT = {
  'loyalty-service': ['src/main/java/com/acme/loyalty/points/PointsController.java', 'src/main/java/com/acme/loyalty/points/PointsService.java', 'src/test/java/com/acme/loyalty/points/PointsServiceTest.java'],
  'risk-engine': ['app/api/score.py', 'app/services/scoring.py', 'app/rules/velocity.py', 'tests/test_velocity.py'],
  'admin-web': ['src/features/refund/submit.ts', 'src/api/refundApi.ts', 'src/features/refund/calc.ts', 'src/features/refund/calc.test.ts'],
  'payment-gateway': ['cmd/gateway/main.go', 'internal/capture/capture.go'],
  'infra-scripts': ['deploy.sh', 'scripts/rotate_certs.py'],
};
// 不同项目可能有同名文件（如 go.mod），用「项目/路径」作为 FILES 的键，树上显示原路径
const pkey = (pid, path) => pid === 'order-service' ? path : `${pid}/${path}`;
for (const [pid, files] of Object.entries(PROJECT_FILES)) for (const [path, src] of Object.entries(files)) FILES[pkey(pid, path)] = src;

function buildTree(pid, paths) {
  const root = [];
  for (const p of [...paths].sort()) {
    const parts = p.split('/'); let lvl = root, acc = '';
    parts.forEach((name, i) => {
      acc = acc ? acc + '/' + name : name;
      if (i === parts.length - 1) { lvl.push({ name, path: pkey(pid, p) }); return; }
      let d = lvl.find(n => n.children && n.name === name);
      if (!d) { d = { name, dir: pkey(pid, acc), children: [] }; lvl.push(d); }
      lvl = d.children;
    });
  }
  const sort = nodes => { nodes.sort((a, b) => (!!b.children - !!a.children) || a.name.localeCompare(b.name)); nodes.forEach(n => n.children && sort(n.children)); return nodes; };
  return sort(root);
}
// 只有一个子目录的目录合并显示（如 src/main/java/com/acme/loyalty），与 IDEA 的「压缩空的中间包」一致
function compactTree(nodes) {
  return nodes.map(n => {
    if (!n.children) return n;
    let cur = n, name = n.name;
    while (cur.children.length === 1 && cur.children[0].children) { cur = cur.children[0]; name += '/' + cur.name; }
    return { name, dir: cur.dir, children: compactTree(cur.children) };
  });
}
const PROJECT_TREES = Object.fromEntries(Object.entries(PROJECT_FILES).map(([pid, f]) => [pid, compactTree(buildTree(pid, Object.keys(f)))]));
const projTree = (pid = S.project) => PROJECT_TREES[pid] || TREE;
function treePaths(nodes, out = []) { nodes.forEach(n => n.children ? treePaths(n.children, out) : out.push(n.path)); return out; }
const projFiles = (pid = S.project) => pid === 'order-service' ? FILE_LIST : treePaths(projTree(pid));
// 显示用：去掉「项目/」前缀
const relPath = p => p.replace(new RegExp(`^(${Object.keys(PROJECT_FILES).join('|')})/`), '');

/* ---------- 每个工作区（项目 + 工作目录）的 IDE 状态 ---------- */
const WS = {};
let WS_KEY = 'order-service@omni-wt-refund';
function wsDefault(pid) {
  // 工作区有未提交的改动时，默认打开改动的文件；否则打开项目的常用文件
  const changed = DIFFS.filter(d => d.status !== 'D' && FILES[d.file]).map(d => d.file).slice(0, 3);
  const files = changed.length ? changed : (WS_DEFAULT[pid] || []).map(p => pkey(pid, p)).filter(p => FILES[p]);
  const dirs = new Set();
  files.forEach(f => { const parts = f.split('/'); for (let i = 1; i < parts.length; i++) dirs.add(parts.slice(0, i).join('/')); });
  // 压缩后的目录键也展开
  const walk = nodes => nodes.forEach(n => { if (n.children) { dirs.add(n.dir); walk(n.children); } });
  walk(projTree(pid));
  return { openFiles: files.length ? files : ['AGENTS.md'], activeFile: files[0] || 'AGENTS.md', cursorLine: 1, cursorCol: null, openDirs: dirs, navStack: [], navFwd: [], recent: files, staged: new Set(), commitMsg: '' };
}
// 切换工作区：保存当前工作区的标签、文件树、改动和后台进程，换入目标工作区的（见 workspace.js）
function syncWorkspace() {
  if (WS_KEY === S.ws) return;
  const bg = S.debug || S.running ? { debug: S.debug, running: S.running, runName: S.runName, runServing: S.runServing } : null;
  WS[WS_KEY] = { openFiles: S.openFiles, activeFile: S.activeFile, cursorLine: S.cursorLine, cursorCol: S.cursorCol, openDirs: S.openDirs, navStack: S.navStack, navFwd: S.navFwd, recent: S.recent, staged: S.staged, commitMsg: S.commitMsg, bg };
  const prev = WS_KEY; WS_KEY = S.ws;
  wsSwapData(prev, S.ws);
  const snap = WS[S.ws] || wsDefault(S.project);
  const { bg: back, ...rest } = snap;
  Object.assign(S, rest);
  // 进程在后台继续运行；切换回来时恢复到前台
  S.debug = back?.debug || null; S.running = !!back?.running; S.runName = back?.runName; S.runServing = !!back?.runServing;
  if (WS[S.ws]) WS[S.ws].bg = null;
}

/* ---------- 符号（搜索、@ 引用、文件结构） ---------- */
const SYM_RULES = {
  java: [[/^\s*(?:public\s+|final\s+|abstract\s+)*(class|interface|record|enum)\s+(\w+)/, m => [m[1] === 'record' ? 'record' : 'class', m[2]]],
    [/^\s+(?:public|private|protected)\s+(?:static\s+)?(?:final\s+)?[\w<>\[\],\s]+?\s+(\w+)\s*\(/, m => ['method', m[1]]],
    [/^\s+void\s+(\w+)\s*\(/, m => ['method', m[1]]]],
  py: [[/^class\s+(\w+)/, m => ['class', m[1]]], [/^\s*(?:async\s+)?def\s+(\w+)/, m => ['func', m[1]]]],
  ts: [[/^export\s+(?:default\s+)?(interface|type|class)\s+(\w+)/, m => [m[1] === 'class' ? 'class' : 'type', m[2]]], [/^(?:export\s+)?(?:async\s+)?function\s+(\w+)/, m => ['func', m[1]]], [/^(?:export\s+)?const\s+(\w+)\s*=/, m => ['var', m[1]]]],
  sh: [[/^(\w+)\s*\(\)\s*\{/, m => ['func', m[1]]]],
};
SYM_RULES.js = SYM_RULES.ts;
const symIconName = k => ({ func: 'square-function', method: 'square-function', struct: 'box', class: 'box', record: 'box', interface: 'component', var: 'variable', type: 'type' }[k] || 'braces');
function langSymbols(path) {
  const rules = SYM_RULES[langOf(path)]; if (!rules) return [];
  const out = [];
  (FILES[path] || '').split('\n').forEach((l, i) => { for (const [re, f] of rules) { const m = l.match(re); if (m) { const [kind, name] = f(m); if (!['if', 'for', 'while', 'switch', 'return'].includes(name)) out.push({ name, kind, file: path, line: i + 1 }); break; } } });
  return out;
}
const projSymbols = (pid = S.project) => pid === 'order-service' ? SYMBOLS : projFiles(pid).flatMap(langSymbols);

/* ---------- 编辑器装订区的运行图标 ---------- */
function gutterRunOf(lang, lines, i) {
  const l = lines[i];
  if (!langReady(LANG_OF_HL[lang])) return null;
  let m;
  if (lang === 'go') { m = l.match(/^func (Test\w+|main)\(/); return m && { name: m[1], kind: m[1] === 'main' ? 'main' : 'test' }; }
  if (lang === 'java') {
    if (/^\s*(?:public\s+)?static\s+void\s+main\s*\(/.test(l)) return { name: 'main', kind: 'main' };
    m = l.match(/^\s*(?:public\s+)?(?:final\s+)?class\s+(\w+Tests?)\b/); if (m) return { name: m[1], kind: 'class' };
    if (i > 0 && /^\s*@Test\b/.test(lines[i - 1])) { m = l.match(/^\s*(?:public\s+)?void\s+(\w+)\s*\(/); if (m) return { name: m[1], kind: 'test' }; }
  }
  if (lang === 'py') {
    m = l.match(/^(?:async\s+)?def\s+(test_\w+)\s*\(/); if (m) return { name: m[1], kind: 'test' };
    if (/^if __name__ == ["']__main__["']:/.test(l)) return { name: 'main', kind: 'main' };
  }
  if (lang === 'ts' || lang === 'js') {
    m = l.match(/^\s*(describe|it|test)\(\s*['"`]([^'"`]+)/); if (m) return { name: m[2], kind: m[1] === 'describe' ? 'class' : 'test' };
    if (i === 0 && /^#!.*\bnode\b/.test(l)) return { name: 'main', kind: 'main' };
  }
  if (lang === 'sh' && i === 0 && /^#!/.test(l)) return { name: 'main', kind: 'main' };
  return null;
}

/* ---------- 语言包 ---------- */
// ext：组成语言包的 VS Code 扩展（Open VSX）；builtin：Omni 内置
const LANGS = [
  { id: 'go', name: 'Go', letter: 'Go', color: '#00add8', builtin: true, lsp: 'gopls', dap: 'Delve', test: 'go test', fmt: 'gofmt · goimports', marker: 'go.mod', sdk: ['Go 1.23.4', 'Go 1.22.10'], ext: ['golang.go'] },
  { id: 'java', name: 'Java / Kotlin', letter: 'J', color: '#f0883e', lsp: 'Eclipse JDT LS', dap: 'java-debug', test: 'JUnit 5 · TestNG', fmt: 'google-java-format', marker: 'build.gradle(.kts) / pom.xml', sdk: ['Temurin 21.0.5', 'Corretto 17.0.13'], build: 'Gradle 8.11 · Maven 3.9',
    ext: ['redhat.java', 'vscjava.vscode-java-debug', 'vscjava.vscode-java-test', 'vscjava.vscode-gradle'] },
  { id: 'python', name: 'Python', letter: 'Py', color: '#3776ab', lsp: 'basedpyright', dap: 'debugpy', test: 'pytest · unittest', fmt: 'Ruff', marker: 'pyproject.toml / requirements.txt', sdk: ['.venv · Python 3.12.7（uv）', 'Python 3.11.9（系统）'],
    ext: ['ms-python.python', 'detachhead.basedpyright', 'ms-python.debugpy', 'charliermarsh.ruff'], note: 'Pylance 的许可只允许在微软产品中使用，Omni 默认用 basedpyright 提供同等的类型检查与补全' },
  { id: 'ts', name: 'TypeScript / JavaScript', letter: 'TS', color: '#3178c6', builtin: true, lsp: 'tsserver', dap: 'js-debug', test: 'Vitest · Jest', fmt: 'Prettier · ESLint', marker: 'package.json / tsconfig.json', sdk: ['Node 22.11.0（项目 .nvmrc）', 'Node 20.18.0'], ext: ['vitest.explorer', 'dbaeumer.vscode-eslint', 'esbenp.prettier-vscode'] },
  { id: 'sh', name: 'Shell', letter: 'sh', color: '#4eaa25', builtin: true, lsp: 'bash-language-server', dap: '—', test: 'bats', fmt: 'shfmt · ShellCheck', marker: '*.sh' },
  { id: 'rust', name: 'Rust', letter: 'Rs', color: '#ce422b', lsp: 'rust-analyzer', dap: 'CodeLLDB', test: 'cargo test', fmt: 'rustfmt', marker: 'Cargo.toml', ext: ['rust-lang.rust-analyzer', 'vadimcn.vscode-lldb'] },
  { id: 'cpp', name: 'C / C++', letter: 'C', color: '#3a75b0', lsp: 'clangd', dap: 'CodeLLDB', test: 'CTest · GoogleTest', fmt: 'clang-format', marker: 'CMakeLists.txt', ext: ['llvm-vs-code-extensions.vscode-clangd', 'vadimcn.vscode-lldb'] },
  { id: 'csharp', name: 'C#', letter: 'C#', color: '#9b4f96', lsp: 'Roslyn（OmniSharp）', dap: 'netcoredbg', test: 'dotnet test', fmt: 'dotnet format', marker: '*.csproj', ext: ['muhammad-sammy.csharp'], partial: true, note: 'C# Dev Kit 仅限微软产品使用，改用开源的 OmniSharp + netcoredbg；部分重构不可用' },
  { id: 'php', name: 'PHP', letter: 'PHP', color: '#777bb4', lsp: 'Intelephense', dap: 'Xdebug', test: 'PHPUnit', fmt: 'php-cs-fixer', marker: 'composer.json', ext: ['bmewburn.vscode-intelephense-client', 'xdebug.php-debug'] },
  { id: 'ruby', name: 'Ruby', letter: 'Rb', color: '#cc342d', lsp: 'Ruby LSP', dap: 'rdbg', test: 'RSpec · Minitest', fmt: 'RuboCop', marker: 'Gemfile', ext: ['Shopify.ruby-lsp'] },
  { id: 'data', name: 'SQL · YAML · JSON · TOML · Proto · Dockerfile', letter: '{}', color: '#8a8f98', builtin: true, lsp: 'yaml-ls · json-ls · buf', dap: '—', test: '—', fmt: 'Prettier · buf format', marker: '—' },
];
const LANG_OF_HL = { go: 'go', gomod: 'go', java: 'java', py: 'python', ts: 'ts', js: 'ts', sh: 'sh' };
const PROJECT_LANG = { 'order-service': 'go', 'payment-gateway': 'go', 'loyalty-service': 'java', 'risk-engine': 'python', 'admin-web': 'ts', 'infra-scripts': 'sh' };
const PROJECT_MARKER = { 'order-service': 'go.mod', 'payment-gateway': 'go.mod', 'loyalty-service': 'build.gradle.kts', 'risk-engine': 'pyproject.toml', 'admin-web': 'package.json', 'infra-scripts': 'deploy.sh' };
const LANG_KEY = 'omni.lang.v1';
const LANG_ST = { installed: new Set(['python']), installing: new Set(), dismissed: new Set(), sdk: {}, autoDetect: true, agentLsp: true };
(function langLoad() {
  try {
    const d = JSON.parse(localStorage.getItem(LANG_KEY) || 'null');
    if (d && d.v === 1) {
      if (Array.isArray(d.installed)) LANG_ST.installed = new Set(d.installed.filter(id => LANGS.some(l => l.id === id)));
      if (d.sdk && typeof d.sdk === 'object') LANG_ST.sdk = d.sdk;
      if (typeof d.autoDetect === 'boolean') LANG_ST.autoDetect = d.autoDetect;
      if (typeof d.agentLsp === 'boolean') LANG_ST.agentLsp = d.agentLsp;
    }
  } catch { /* 回退到默认 */ }
})();
function langSave() { try { localStorage.setItem(LANG_KEY, JSON.stringify({ v: 1, installed: [...LANG_ST.installed], sdk: LANG_ST.sdk, autoDetect: LANG_ST.autoDetect, agentLsp: LANG_ST.agentLsp })); } catch { } }
const langById = id => LANGS.find(l => l.id === id);
const langReady = id => { const l = langById(id); return !l || !!l.builtin || LANG_ST.installed.has(id) || !!EXTENSIONS.find(e => e.id === l.ext?.[0])?.installed; };
const projLang = (pid = S.project) => langById(PROJECT_LANG[pid]);
const langTile = (l, cls = '') => `<span class="lang-tile ${cls}" style="--c:${l.color}">${esc(l.letter)}</span>`;
const extName = id => EXTENSIONS.find(e => e.id === id)?.name || id;

function langInstall(id) {
  const l = langById(id); if (!l || langReady(id) || LANG_ST.installing.has(id)) return;
  LANG_ST.installing.add(id); langRefresh();
  toast(`正在从 Open VSX 安装「${esc(l.name)}」语言包：${l.ext.map(extName).map(esc).join('、')}`, 'info', 'download');
  setTimeout(() => {
    LANG_ST.installing.delete(id); LANG_ST.installed.add(id); langSave();
    EXTENSIONS.forEach(e => { if (l.ext.includes(e.id)) e.installed = true; });
    langRefresh();
    toast(`「${esc(l.name)}」语言包已安装 · ${esc(l.lsp)} 正在索引${id === 'java' ? ' Gradle 项目' : ''}…完成后即可补全、跳转、调试和运行测试`, 'ok', 'circle-check');
  }, 1600);
}
function langUninstall(id) {
  const l = langById(id); if (!l || l.builtin) return;
  LANG_ST.installed.delete(id); langSave();
  EXTENSIONS.forEach(e => { if (l.ext.includes(e.id)) e.installed = false; });
  langRefresh(); toast(`已卸载「${esc(l.name)}」语言包`, 'info', 'trash-2');
}
function langRefresh() {
  if (isShown('editor')) paintTool('editor');
  renderStatusbar();
  rerenderSettings?.();
  if (S.view === 'extensions' && S.extTab === 'vscode' && $('#extBody')) { $('#extBody').innerHTML = extVscode(); icons(); }
}

// 编辑器顶部：检测到项目语言但没有安装语言包
function langBannerHTML(path) {
  const id = LANG_OF_HL[langOf(path)] || PROJECT_LANG[S.project], l = langById(id);
  if (!l || langReady(id) || !LANG_ST.autoDetect || LANG_ST.dismissed.has(id + S.project)) return '';
  const busy = LANG_ST.installing.has(id);
  return `<div class="lang-banner">${langTile(l)}<div class="lb-main"><b>检测到 ${esc(l.name.split(' /')[0])} 项目</b><span class="muted">（${esc(PROJECT_MARKER[S.project] || l.marker)}）· 当前只有语法高亮。安装语言包后可以补全、跳转、重构、调试和运行测试：</span>
    <div class="lb-exts">${l.ext.map(x => `<span class="tag mono">${esc(extName(x))}</span>`).join('')}<span class="muted sm">来自 Open VSX</span></div></div>
    <div class="lb-act">${busy ? `<button class="btn sm" disabled><span class="spinner xs"></span>安装中…</button>` : `<button class="btn sm primary" data-act="langInstall" data-id="${l.id}">${ic('download')}安装语言包</button>`}<button class="btn sm ghost" data-act="langDetails">详情</button><button class="icon-btn sm" data-act="langDismiss" data-id="${l.id}" data-tip="本项目不再提示">${ic('x')}</button></div></div>`;
}
// 状态栏：语言服务状态
function langStatusHTML(p) {
  const l = projLang(p.id); if (!l) return `<span class="sb-i">${esc(p.lang)}</span>`;
  const ready = langReady(l.id), busy = LANG_ST.installing.has(l.id);
  return `<button class="sb-i ${ready ? '' : 'warn'}" data-act="langDetails" data-tip="${esc(ready ? `${l.lsp} 已就绪 · 调试 ${l.dap} · 测试 ${l.test}` : '未安装语言包：只有语法高亮')}">${busy ? '<span class="spinner xs"></span>' : `<span class="lsp-dot ${ready ? 'on' : ''}"></span>`}${esc(p.lang)}${ready ? '' : ' · 未安装语言包'}</button>`;
}

/* ---------- 设置：语言与框架 ---------- */
function langRowHTML(l) {
  const ready = langReady(l.id), busy = LANG_ST.installing.has(l.id);
  const cap = [['语言服务', l.lsp], ['调试', l.dap], ['测试', l.test], ['格式化', l.fmt]].filter(x => x[1] && x[1] !== '—');
  const status = l.builtin ? '<span class="chip sm ok">内置</span>'
    : busy ? '<button class="btn xs" disabled><span class="spinner xs"></span>安装中</button>'
    : ready ? `<span class="chip sm ok">已安装</span><button class="icon-btn xs" data-act="langUninstall" data-id="${l.id}" data-tip="卸载语言包">${ic('trash-2')}</button>`
    : `<button class="btn xs primary" data-act="langInstall" data-id="${l.id}">${ic('download')}安装</button>`;
  return `<div class="lang-row ${ready ? '' : 'off'}">${langTile(l)}<div class="lr-main"><div class="lr-title"><b>${esc(l.name)}</b>${l.partial ? '<span class="chip sm warn">部分兼容</span>' : ''}${PROJECT_LANG[S.project] === l.id ? '<span class="chip sm">当前项目</span>' : ''}</div>
    <div class="lr-cap">${cap.map(([k, v]) => `<span><span class="muted">${k}</span> ${esc(v)}</span>`).join('')}</div>
    ${l.ext?.length && !l.builtin ? `<div class="lr-ext">${l.ext.map(x => `<span class="tag mono sm">${esc(x)}</span>`).join('')}</div>` : ''}
    ${l.note ? `<div class="lr-note muted sm">${ic('info')}${esc(l.note)}</div>` : ''}</div>
    <div class="lr-side">${status}</div></div>`;
}
function langSettingsHTML() {
  const p = curProject(), l = projLang(p.id);
  const sdkSel = l?.sdk ? `<select class="inp" data-change="langSdk" data-id="${l.id}">${l.sdk.map(x => `<option ${LANG_ST.sdk[p.id] === x ? 'selected' : ''}>${esc(x)}</option>`).join('')}</select>` : '<span class="muted">不需要 SDK</span>';
  const sw = (k, on) => `<label class="switch"><input type="checkbox" data-change="langOpt" data-k="${k}" ${on ? 'checked' : ''}><span></span></label>`;
  return `<h2>语言与框架</h2>
    <p class="muted">Go、TypeScript / JavaScript、Shell 以及常见配置文件由 Omni 内置支持。其他语言通过「语言包」接入：一个语言包就是一组 VS Code 扩展（语言服务器 LSP + 调试适配器 DAP + 测试适配器），从 Open VSX 安装，运行在独立的扩展宿主进程里。语法高亮不依赖语言包。</p>
    ${l ? `<div class="set-sec"><div class="set-sec-h"><h3>当前项目 · ${esc(p.name)}</h3><span class="muted sm">根据 ${esc(PROJECT_MARKER[p.id] || l.marker)} 识别为 ${esc(l.name)}</span></div>
      ${setRow(l.id === 'java' ? 'JDK' : l.id === 'python' ? 'Python 解释器' : l.id === 'ts' ? 'Node.js' : 'SDK', '运行配置、语言服务和调试器默认使用它', sdkSel)}
      ${l.build ? setRow('构建工具', '自动导入构建脚本中的依赖与源码目录', `<span class="mono sm">${esc(l.build)}</span>`) : ''}
      ${setRow('语言服务状态', langReady(l.id) ? `${esc(l.lsp)} · 已索引` : '未安装语言包，只有语法高亮', langReady(l.id) ? '<span class="chip sm ok">就绪</span>' : `<button class="btn xs primary" data-act="langInstall" data-id="${l.id}">${ic('download')}安装</button>`)}</div>` : ''}
    <div class="set-sec"><div class="set-sec-h"><h3>语言包</h3><span class="muted sm">至少保证 Go、Java、Python、JavaScript、TypeScript 的补全、调试与测试</span></div>
      <div class="lang-list">${LANGS.map(langRowHTML).join('')}</div></div>
    <div class="set-sec"><div class="set-sec-h"><h3>行为</h3></div>
      ${setRow('打开项目时自动识别语言并推荐语言包', '按 go.mod、build.gradle、pom.xml、pyproject.toml、package.json 等标志文件识别', sw('autoDetect', LANG_ST.autoDetect))}
      ${setRow('Agent 可以调用语言服务', '查找引用、重命名、诊断、类型信息作为 Agent 工具，比全文搜索更准确', sw('agentLsp', LANG_ST.agentLsp))}
      ${setRow('语言服务空闲 15 分钟后休眠', '切换回项目时自动唤醒，减少内存占用', sw('sleep', true))}</div>`;
}
SETTINGS_NAV.splice(SETTINGS_NAV.findIndex(x => x[0] === 'font') + 1, 0, ['langs', '语言与框架', 'languages', 'editor']);
SET_RENDER.langs = langSettingsHTML;

Object.assign(ACT, {
  langInstall: el => langInstall(el.dataset.id),
  langUninstall: el => langUninstall(el.dataset.id),
  langDismiss: el => { LANG_ST.dismissed.add(el.dataset.id + S.project); paintTool('editor'); toast('本项目不再提示。可在「设置 → 语言与框架」中安装', 'info', 'languages'); },
  langDetails: () => openSettings('langs'),
});
Object.assign(CHG, {
  langSdk: el => { LANG_ST.sdk[S.project] = el.value; langSave(); toast(`${esc(curProject().name)} 改用 ${esc(el.value)}`, 'ok', 'settings-2'); },
  langOpt: el => { if (el.dataset.k in LANG_ST) { LANG_ST[el.dataset.k] = el.checked; langSave(); if (isShown('editor')) paintTool('editor'); } },
});
