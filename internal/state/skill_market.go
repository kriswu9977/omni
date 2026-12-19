package state

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"omni/internal/i18n"
	"omni/internal/store"
)

func skillMarketsFilePath() string {
	return filepath.Join(store.HomeDir(), "skill_markets.json")
}

// InitSkillMarketplace populates built-in curated skill marketplaces and their catalog entries.
// Note: catalog entries are NOT pre-installed into s.Skills, preserving zero-mock clean startup.
func (s *AppState) InitSkillMarketplace() {
	s.SkillMarkets = defaultSkillMarkets()
	s.MarketSkills = builtinMarketSkills()
	if s.MarketInstallScope == "" {
		s.MarketInstallScope = "全局"
	}
	s.recomputeMarketCounts()
}

func defaultSkillMarkets() []*SkillMarketSource {
	return []*SkillMarketSource{
		{
			ID:          "omni-official",
			Name:        "Omni 官方市场",
			Kind:        "builtin",
			URL:         "builtin://omni-official",
			Description: "Omni 团队精选并验证的高频开发、代码审查、测试与架构规范技能",
			Builtin:     true,
			Enabled:     true,
			LastSynced:  "内置",
		},
		{
			ID:          "community-skills",
			Name:        "社区精选市场",
			Kind:        "builtin",
			URL:         "builtin://community-skills",
			Description: "社区贡献的前端、DevOps、性能排障与工程规范 Agent 技能包",
			Builtin:     true,
			Enabled:     true,
			LastSynced:  "内置",
		},
	}
}

func builtinMarketSkills() []*MarketSkill {
	return []*MarketSkill{
		{
			ID:         "omni-official/code-review-pro",
			Slug:       "code-review-pro",
			Name:       "code-review-pro",
			Desc:       "深度代码审查专家：系统排查并发竞争、安全漏洞、边界条件、错误处理与可维护性风险，并按严重级别输出可落地修复建议。",
			Category:   "代码质量",
			Author:     "Omni Team",
			Version:    "1.4.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "scan-search",
			Tags:       []string{"PR 审查", "并发安全", "最佳实践"},
			Downloads:  "18.4k",
			Instructions: `# Code Review Pro

当审查 Diff、PR 或代码模块时，按以下维度逐项检查并给出精确到文件行号的反馈：

## 1. 正确性与边界条件
- 检查空指针/nil、切片越界、整数溢出、时区与浮点精度问题。
- 验证失败分支、重试幂等性与事务回滚语义是否完整。

## 2. 并发与资源管理
- 检查锁顺序、数据竞争、goroutine/线程泄漏与未关闭的文件/连接句柄。
- 确认 Context 超时与取消信号被正确传递。

## 3. 安全性
- 严禁拼接 SQL、命令注入、SSRF、越权访问与硬编码密钥。

## 4. 输出格式
按 **[Blocker] / [Major] / [Minor] / [Nit]** 分级列出问题，并附最小可应用补丁。`,
		},
		{
			ID:         "omni-official/go-test-writer",
			Slug:       "go-test-writer",
			Name:       "go-test-writer",
			Desc:       "Go 单元测试编写专家：自动生成表驱动测试、子测试分组、Mock 注入、边界用例与 -race 竞态验证。",
			Category:   "测试",
			Author:     "Omni Team",
			Version:    "1.3.2",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "flask-conical",
			Tags:       []string{"Go", "表驱动测试", "竞态检测"},
			Downloads:  "14.2k",
			Instructions: `# Go Test Writer

为指定 Go 函数或包补充高质量单元测试：

1. 使用标准库 ` + "`testing`" + ` 与表驱动测试（` + "`[]struct{ name string; ... }`" + ` + ` + "`t.Run`" + `）。
2. 覆盖正常路径、空输入、错误返回、并发调用与边界值。
3. 使用 ` + "`t.TempDir()`" + ` 隔离磁盘操作，避免污染仓库或依赖外部网络。
4. 编写完成后执行 ` + "`go test -race -count=1 ./...`" + ` 验证全部通过。`,
		},
		{
			ID:         "omni-official/spring-boot-architect",
			Slug:       "spring-boot-architect",
			Name:       "spring-boot-architect",
			Desc:       "Java / Spring Boot 架构与编码规范：明确 Controller/Service/Repository 分层、事务边界、DTO 校验与统一异常处理。",
			Category:   "架构设计",
			Author:     "Omni Team",
			Version:    "1.5.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "layers",
			Tags:       []string{"Java", "Spring Boot", "DDD"},
			Downloads:  "16.9k",
			Instructions: `# Spring Boot Architect

在 Spring Boot 项目中新增或重构模块时严格遵守：

1. **分层边界**：Controller 仅做参数校验、鉴权与响应封装，禁止直接调用 Mapper/Repository。
2. **DTO 隔离**：入参使用独立 Request DTO（配合 ` + "`@Valid`" + `），出参使用 Response VO，不直接暴露 Entity。
3. **事务管理**：` + "`@Transactional(rollbackFor = Exception.class)`" + ` 仅放在 Service 层，避免在事务内调用外部 RPC/HTTP。
4. **异常处理**：统一通过 ` + "`@RestControllerAdvice`" + ` 映射业务错误码，禁止吞掉异常。`,
		},
		{
			ID:         "omni-official/sql-query-optimizer",
			Slug:       "sql-query-optimizer",
			Name:       "sql-query-optimizer",
			Desc:       "SQL 性能诊断与索引设计专家：分析执行计划、识别慢查询与 N+1、设计最左前缀联合索引并重写深分页查询。",
			Category:   "数据库",
			Author:     "Omni Team",
			Version:    "1.2.1",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "database",
			Tags:       []string{"MySQL", "PostgreSQL", "索引优化"},
			Downloads:  "11.7k",
			Instructions: `# SQL Query Optimizer

优化 SQL 语句或 ORM 查询时遵循以下步骤：

1. 检查 ` + "`EXPLAIN`" + ` / ` + "`EXPLAIN ANALYZE`" + ` 中的全表扫描、回表次数与临时排序（Using filesort / temporary）。
2. 按等值列优先、范围列在后、兼顾覆盖索引的原则给出精准 ` + "`CREATE INDEX`" + ` 建议。
3. 将 ` + "`OFFSET`" + ` 深分页重写为游标分页（Keyset Pagination）。
4. 排查循环内查询（N+1），改为批量 ` + "`IN`" + ` 或 ` + "`JOIN`" + ` 加载。`,
		},
		{
			ID:         "omni-official/openapi-spec-writer",
			Slug:       "openapi-spec-writer",
			Name:       "openapi-spec-writer",
			Desc:       "OpenAPI 3.1 接口文档生成器：从路由与代码结构提取完整契约、鉴权方案、错误码与可执行请求示例。",
			Category:   "文档",
			Author:     "Omni Team",
			Version:    "1.1.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "book-open",
			Tags:       []string{"OpenAPI", "REST", "API 文档"},
			Downloads:  "9.8k",
			Instructions: `# OpenAPI Spec Writer

根据后端 Handler / Controller 自动生成或更新 OpenAPI 3.1 文档：

1. 准确提取 HTTP Method、路径参数、Query 参数、Header 与 JSON Body Schema。
2. 明确每个字段的类型、必填性、枚举值、格式约束与真实示例值。
3. 补全 200/400/401/403/404/409/500 响应结构与业务错误码说明。
4. 同步提供 ` + "`.http`" + ` 可直接发送的接口调试示例。`,
		},
		{
			ID:         "omni-official/git-commit-craft",
			Slug:       "git-commit-craft",
			Name:       "git-commit-craft",
			Desc:       "规范化 Git Commit 与 PR 描述：遵循 Conventional Commits，自动提炼变更摘要、影响范围、测试验证与回滚方案。",
			Category:   "工程效率",
			Author:     "Omni Team",
			Version:    "1.3.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "git-pull-request",
			Tags:       []string{"Git", "Commit", "PR"},
			Downloads:  "21.3k",
			Instructions: `# Git Commit Craft

生成提交信息或 PR 描述时遵循：

1. 标题格式：` + "`<type>(<scope>): <concise summary>`" + `（type 取 feat/fix/refactor/perf/test/docs/chore）。
2. 正文说明 **Why（背景与动机）**、**What（核心改动）** 与 **Verification（已运行的测试命令与结果）**。
3. 如有破坏性变更或数据库迁移，显式标注 ` + "`BREAKING CHANGE`" + ` 与回滚步骤。`,
		},
		{
			ID:         "omni-official/security-auditor",
			Slug:       "security-auditor",
			Name:       "security-auditor",
			Desc:       "安全漏洞与密钥审计：对照 OWASP Top 10 扫描注入、越权、XSS/CSRF、敏感日志泄露与硬编码凭据。",
			Category:   "安全",
			Author:     "Omni Team",
			Version:    "1.2.4",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "shield-check",
			Tags:       []string{"OWASP", "密钥扫描", "鉴权"},
			Downloads:  "12.5k",
			Instructions: `# Security Auditor

对目标目录或本次变更执行安全审计：

1. **注入风险**：SQL 拼接、OS 命令执行、模板注入、路径遍历（` + "`../`" + `）。
2. **认证与授权**：校验水平越权（IDOR）、垂直越权、JWT 验签与会话过期策略。
3. **密钥与隐私**：排查 API Key、私钥、密码硬编码及日志打印敏感字段。
4. 为每项风险给出 CVSS 等级、利用路径与最小修复补丁。`,
		},
		{
			ID:         "omni-official/debug-root-cause",
			Slug:       "debug-root-cause",
			Name:       "debug-root-cause",
			Desc:       "系统化排障与根因定位：先复现再假设验证，结合堆栈、日志与配置快速收敛真正原因并补充防回归测试。",
			Category:   "调试排障",
			Author:     "Omni Team",
			Version:    "1.4.1",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "bug",
			Tags:       []string{"排障", "根因分析", "回归测试"},
			Downloads:  "15.1k",
			Instructions: `# Debug Root Cause

排查任何 Bug 或运行时故障时坚持证据驱动：

1. **先复现**：构造最小复现命令或失败单元测试，记录完整错误堆栈。
2. **定位证据链**：沿着调用栈检查真实状态、环境变量、依赖版本与外部返回，不凭空猜测。
3. **最小修复**：仅修复根因，不顺带做无关大改。
4. **防回归**：补充覆盖该故障场景的自动化测试并运行验证。`,
		},
		// Community Skills Market
		{
			ID:         "community-skills/react-ui-polish",
			Slug:       "react-ui-polish",
			Name:       "react-ui-polish",
			Desc:       "前端 UI/UX 与响应式打磨：检查视觉层级、间距对齐、窄屏溢出、深浅色对比度、键盘可达性与微交互状态。",
			Category:   "前端",
			Author:     "Frontend Guild",
			Version:    "2.0.1",
			MarketID:   "community-skills",
			MarketName: "社区精选市场",
			Icon:       "palette",
			Tags:       []string{"React", "CSS", "响应式"},
			Downloads:  "13.6k",
			Instructions: `# React UI Polish

审查或构建前端界面组件时检查以下要点：

1. **布局稳健性**：验证 375px / 768px / 1440px 宽度下无文字裁切、无横向溢出、长标题正确省略。
2. **状态完整**：补齐 Loading 骨架屏、空状态、错误回退、Hover/Focus/Disabled 状态。
3. **可访问性**：确保表单 label 关联、按钮语义标签与键盘 Tab/Esc 操作正常。`,
		},
		{
			ID:         "community-skills/docker-k8s-hardener",
			Slug:       "docker-k8s-hardener",
			Name:       "docker-k8s-hardener",
			Desc:       "Docker & Kubernetes 生产级加固：多阶段精简构建、非 root 用户、健康探针、资源限额与优雅停机配置。",
			Category:   "DevOps",
			Author:     "CloudNativeCN",
			Version:    "1.1.3",
			MarketID:   "community-skills",
			MarketName: "社区精选市场",
			Icon:       "container",
			Tags:       []string{"Docker", "Kubernetes", "SRE"},
			Downloads:  "8.9k",
			Instructions: `# Docker & K8s Hardener

优化 Dockerfile 与 Kubernetes 清单：

1. 采用多阶段构建与固定基础镜像 Digest/Tag，最小化镜像体积并移除构建工具。
2. 配置非 root ` + "`USER`" + `、只读根文件系统与最小 capabilities。
3. 为 Deployment 补充 ` + "`livenessProbe`" + `、` + "`readinessProbe`" + `、` + "`requests/limits`" + ` 与 ` + "`preStop`" + ` 优雅下线。`,
		},
		{
			ID:         "community-skills/perf-profiler",
			Slug:       "perf-profiler",
			Name:       "perf-profiler",
			Desc:       "Go / JVM 性能瓶颈分析：解读 pprof / JFR 火焰图，定位热点分配、GC 停顿与锁竞争并量化优化收益。",
			Category:   "调试排障",
			Author:     "PerfLab",
			Version:    "1.0.8",
			MarketID:   "community-skills",
			MarketName: "社区精选市场",
			Icon:       "gauge",
			Tags:       []string{"pprof", "GC", "性能优化"},
			Downloads:  "7.4k",
			Instructions: `# Performance Profiler

定位 CPU、内存或延迟瓶颈：

1. 先建立可重复基准测试（` + "`go test -bench`" + ` / JMH）记录基线指标（QPS、P99、allocs/op）。
2. 基于 profile 数据定位前 3 个热点路径（热循环内存分配、锁争用、序列化开销）。
3. 每次仅实施一项优化并重新跑基准对比收益，拒绝无数据支撑的盲目优化。`,
		},
		{
			ID:         "community-skills/legacy-refactor",
			Slug:       "legacy-refactor",
			Name:       "legacy-refactor",
			Desc:       "遗留代码安全重构：先建立表征测试护栏，按小步可回滚策略拆分上帝类、消除重复逻辑并保持外部行为零破坏。",
			Category:   "代码质量",
			Author:     "Craftsman",
			Version:    "1.2.0",
			MarketID:   "community-skills",
			MarketName: "社区精选市场",
			Icon:       "wrench",
			Tags:       []string{"重构", "洁净代码", "技术债"},
			Downloads:  "10.2k",
			Instructions: `# Legacy Refactor

对复杂旧模块实施安全重构：

1. 在修改前为核心对外行为补充表征测试（Characterization Tests）。
2. 将重构拆分为多个小步提交：提取纯函数 → 消除隐式全局状态 → 拆分职责模块。
3. 每一步均运行测试与静态检查，确保外部 API 签名与行为完全兼容。`,
		},
		{
			ID:         "community-skills/incident-postmortem",
			Slug:       "incident-postmortem",
			Name:       "incident-postmortem",
			Desc:       "线上故障复盘报告生成：遵循无指责复盘原则，梳理时间线、影响面、5-Whys 根因分析与可追踪 Action Items。",
			Category:   "文档",
			Author:     "SRE Handbook",
			Version:    "1.0.5",
			MarketID:   "community-skills",
			MarketName: "社区精选市场",
			Icon:       "file-text",
			Tags:       []string{"复盘", "SRE", "故障总结"},
			Downloads:  "6.3k",
			Instructions: `# Incident Postmortem

根据故障日志与处理记录生成结构化复盘文档：

1. **故障概览**：影响服务、持续时长、影响用户与核心指标波动。
2. **精确时间线**：触发 → 告警 → 定位 → 止损 → 恢复（全部带时间戳）。
3. **根因与 5-Whys**：区分直接诱因与系统性缺失（监控、发布、降级）。
4. **改进行动项**：按 P0/P1/P2 列出具体可验收的修复项与负责方向。`,
		},
		{
			ID:         "community-skills/api-contract-tester",
			Slug:       "api-contract-tester",
			Name:       "api-contract-tester",
			Desc:       "HTTP 接口契约测试编写：自动生成正向、异常、鉴权、分页与幂等测试用例，验证响应 Schema 与状态码一致性。",
			Category:   "测试",
			Author:     "QA Collective",
			Version:    "1.1.0",
			MarketID:   "community-skills",
			MarketName: "社区精选市场",
			Icon:       "globe",
			Tags:       []string{"契约测试", "HTTP", "API"},
			Downloads:  "8.1k",
			Instructions: `# API Contract Tester

为 HTTP API 编写端到端契约测试：

1. 覆盖 2xx 成功路径、参数缺失/格式错误（400）、未认证/无权限（401/403）与资源不存在（404）。
2. 断言响应 JSON 字段结构、数据类型、分页元数据与错误码规范。
3. 支持在本地测试服务或独立沙箱中一键重复执行并自动清理测试数据。`,
		},
		// AI Short Drama & Self-Operated E-Commerce Built-in Skills
		{
			ID:         "omni-official/short-drama-scriptwriter",
			Slug:       "short-drama-scriptwriter",
			Name:       "short-drama-scriptwriter",
			Desc:       "竖屏爆款短剧编剧规范：设计黄金 3 秒强钩子、30 秒一次情绪反转、每集结尾强卡点与人物口癖一致性。",
			Category:   "短剧制作",
			Author:     "Omni Studio",
			Version:    "1.0.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "clapperboard",
			Tags:       []string{"短剧", "编剧", "竖屏钩子"},
			Downloads:  "12.9k",
			Instructions: `# Short Drama Scriptwriter

编写 9:16 竖屏短剧单集剧本与分镜台词时遵循以下硬指标：

1. **黄金 3 秒钩子**：Shot 1 必须直接进入冲突现场或悬念特写，禁用长段旁白铺垫。
2. **节奏密度**：每 15~25 秒出现一次冲突升级或反转，单句台词不超过 18 个汉字，口语化、有情绪张力。
3. **跨集连贯**：读取前集记忆文件（memory.json），保持角色性格、关系、伤痕/道具状态与未解悬念严格延续。
4. **集末卡点（Cliffhanger）**：最后一镜停在危机爆发或秘密揭晓前半秒，配合字幕悬念引导追更。`,
		},
		{
			ID:         "omni-official/character-consistency-art",
			Slug:       "character-consistency-art",
			Name:       "character-consistency-art",
			Desc:       "AI 短剧角色一致性美术手册：规范人物五官锚点词、服装主色、三视图定妆提示词、光影风格与跨镜头参考图绑定。",
			Category:   "短剧制作",
			Author:     "Omni Studio",
			Version:    "1.0.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "palette",
			Tags:       []string{"人物定妆", "角色一致性", "美术设定"},
			Downloads:  "11.4k",
			Instructions: `# Character Consistency Art

设计短剧角色卡与分镜绘画提示词时必须锁定以下锚点：

1. **视觉锚点三要素**：每名主角固定写出精确发型/发色、面部特征、核心服装款式与主色调（至少 15 个英文特征词），所有分镜禁止随意更换造型。
2. **三视图定妆（Character Sheet）**：优先生成正面/侧面/背面 + 表情参考图（` + "`turnaround sheet, neutral studio background`" + `），确认锁定后再进入分镜批量生图。
3. **显式绑定 ID**：每个分镜必须写明 ` + "`character_ids`" + `、` + "`scene_id`" + `、` + "`speaker_id`" + ` 与 ` + "`emotion`" + `，便于生图节点自动注入参考图与音色映射。`,
		},
		{
			ID:         "omni-official/ffmpeg-jianying-editing",
			Slug:       "ffmpeg-jianying-editing",
			Name:       "ffmpeg-jianying-editing",
			Desc:       "FFmpeg 自动化剪辑与剪映草稿规范：统一 1080×1920 竖屏规格、响度均衡、动态花字字幕与剪映草稿二次精修导出。",
			Category:   "短剧制作",
			Author:     "Omni Studio",
			Version:    "1.0.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "film",
			Tags:       []string{"FFmpeg", "剪映草稿", "花字字幕"},
			Downloads:  "9.6k",
			Instructions: `# FFmpeg & Jianying Editing

执行短剧或带货短视频合成剪辑时遵循：

1. **统一母版规格**：1080×1920 (9:16)、30fps、H.264 ` + "`yuv420p`" + ` + AAC 48kHz，确保抖音/快手/红果/小红书零二次转码黑边。
2. **字幕安全区**：竖屏底部预留 220px 以上给平台标题栏与互动区，右侧预留 140px 给点赞头像区；高潮句使用放大高亮花字（ASS 样式）。
3. **可逆精修导出**：同步输出剪映标准草稿（` + "`draft_content.json`" + ` + ` + "`draft_meta_info.json`" + `），视频轨、配音轨与字幕轨分轨独立，方便人工微调。`,
		},
		{
			ID:         "omni-official/ecom-listing-seo",
			Slug:       "ecom-listing-seo",
			Name:       "ecom-listing-seo",
			Desc:       "多平台电商商品标题 SEO、SKU 卖点提炼与详情页转化结构规范（覆盖抖店、小红书、淘宝、拼多多与独立站）。",
			Category:   "电商运营",
			Author:     "Omni Commerce",
			Version:    "1.0.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "shopping-bag",
			Tags:       []string{"电商上架", "SEO 标题", "卖点详情页"},
			Downloads:  "13.2k",
			Instructions: `# E-Commerce Listing SEO

为自运营店铺撰写商品标题、主图卖点与详情页文案时遵循：

1. **平台差异化标题**：
   - 抖店/淘宝（≤60 字节）：核心品类词 + 场景词 + 材质/功效词 + 人群词。
   - 小红书（种草风）：情绪痛点 + 实测场景 + 轻巧标签，忌硬广堆砌。
2. **首图 3 秒决策**：第 1 张主图突出单一核心卖点与视觉对比，第 2~5 张覆盖使用场景、细节实拍、尺寸参数与售后保障。
3. **合规前置**：所有标题、详情页与短视频口播发布前必须调用 ` + "`check_ad_compliance`" + ` 扫描广告法极限词与违规功效宣称。`,
		},
		{
			ID:         "omni-official/ecom-ad-compliance",
			Slug:       "ecom-ad-compliance",
			Name:       "ecom-ad-compliance",
			Desc:       "中国广告法与电商/千川/聚光平台风控合规指南：拦截极限词、医疗功效宣称、价格欺诈与异常调价/退款操作。",
			Category:   "电商运营",
			Author:     "Omni Commerce",
			Version:    "1.0.0",
			MarketID:   "omni-official",
			MarketName: "Omni 官方市场",
			Icon:       "shield-check",
			Tags:       []string{"广告法合规", "价格风控", "电商审核"},
			Downloads:  "10.8k",
			Instructions: `# E-Commerce Ad & Ops Compliance

执行电商上架、改价、投流与售后操作时必须遵守红线：

1. **文案违禁词清零**：严禁“最、第一、国家级、绝对、根治、100%有效”等极限词与未经许可的医疗疗效宣称，命中即给出合规替代表述。
2. **资金与价格审批**：单次降价幅度 > 10%、单笔自动退款 > ¥50、单日投放预算 > ¥500 必须暂停进入人工审批，禁止绕过策略网关。
3. **账号风控与人工接管**：同一平台多店必须使用独立持久化浏览器 Profile 与独立代理；遇到登录失效、滑块验证码或短信校验立即暂停等待人工接管，严禁尝试自动破解验证码。`,
		},
	}
}

func (s *AppState) recomputeMarketCounts() {
	counts := map[string]int{}
	for _, sk := range s.MarketSkills {
		counts[sk.MarketID]++
	}
	for _, m := range s.SkillMarkets {
		m.SkillCount = counts[m.ID]
	}
}

// SkillMarketByID returns a marketplace source by ID.
func (s *AppState) SkillMarketByID(id string) *SkillMarketSource {
	for _, m := range s.SkillMarkets {
		if m.ID == id {
			return m
		}
	}
	return nil
}

// IsMarketSkillInstalled returns the installed Skill matching slug (case-insensitive), or nil.
func (s *AppState) IsMarketSkillInstalled(slug string) *Skill {
	want := sanitizeSkillSlug(slug)
	for _, sk := range s.Skills {
		if sanitizeSkillSlug(sk.Name) == want {
			return sk
		}
	}
	return nil
}

// MarketCategories returns the sorted unique list of skill categories across currently enabled markets.
func (s *AppState) MarketCategories() []string {
	enabled := map[string]bool{}
	for _, m := range s.SkillMarkets {
		if m.Enabled {
			enabled[m.ID] = true
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, sk := range s.MarketSkills {
		if !enabled[sk.MarketID] {
			continue
		}
		cat := strings.TrimSpace(sk.Category)
		if cat == "" {
			cat = "其他"
		}
		if !seen[cat] {
			seen[cat] = true
			out = append(out, cat)
		}
	}
	sort.Strings(out)
	return out
}

// InstallMarketSkill performs one-click installation of a MarketSkill, writing real SKILL.md to disk
// and immediately enabling it in s.Skills (so /<slug> works right away in Agent Composer).
func (s *AppState) InstallMarketSkill(marketSkillID, scope string) (*Skill, error) {
	var target *MarketSkill
	for _, ms := range s.MarketSkills {
		if ms.ID == marketSkillID || ms.Slug == marketSkillID {
			target = ms
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("market skill not found: %s", marketSkillID)
	}
	slug := sanitizeSkillSlug(target.Name)
	if strings.TrimSpace(target.Slug) != "" {
		slug = sanitizeSkillSlug(target.Slug)
	}
	if scope == "" {
		scope = s.MarketInstallScope
	}
	if scope == "" {
		scope = "全局"
	}

	source := fmt.Sprintf("~/.omni/skills/%s/SKILL.md", slug)
	diskPath := expandHomePath(source)
	if scope == "项目" {
		if pr := s.ActiveProject(); pr != nil && pr.DiskBacked && pr.Path != "" {
			source = fmt.Sprintf(".omni/skills/%s/SKILL.md", slug)
			diskPath = filepath.Join(pr.Path, ".omni", "skills", slug, "SKILL.md")
		} else {
			// Fallback gracefully to global if no disk-backed project is open
			scope = "全局"
		}
	}

	body := strings.TrimSpace(target.Instructions)
	if body == "" {
		body = "# " + target.Name + "\n\n" + target.Desc + "\n"
	}
	md := formatSkillMarkdown(target.Name, target.Desc, target.Category, target.Author, target.Version, target.MarketID, body)
	wroteDisk := false
	if diskPath != "" {
		if err := os.MkdirAll(filepath.Dir(diskPath), 0o755); err == nil {
			if err := os.WriteFile(diskPath, []byte(md), 0o644); err == nil {
				wroteDisk = true
			}
		}
	}

	if existing := s.IsMarketSkillInstalled(slug); existing != nil {
		existing.Name = target.Name
		existing.Desc = target.Desc
		existing.Category = target.Category
		existing.Author = target.Author
		existing.Version = target.Version
		existing.MarketID = target.MarketID
		existing.Scope = scope
		existing.Source = source
		existing.Instructions = body
		existing.Enabled = true
		s.Toast("ok", fmt.Sprintf(i18n.L("已更新技能「%s」→ %s", "Updated skill %s -> %s"), target.Name, source))
		return existing, nil
	}

	sk := &Skill{
		ID:           fmt.Sprintf("sk_%d", time.Now().UnixNano()%1000000),
		Name:         target.Name,
		Desc:         target.Desc,
		Category:     target.Category,
		Author:       target.Author,
		Version:      target.Version,
		MarketID:     target.MarketID,
		Scope:        scope,
		Source:       source,
		Instructions: body,
		Enabled:      true,
	}
	s.Skills = append([]*Skill{sk}, s.Skills...)
	if wroteDisk {
		s.Toast("ok", fmt.Sprintf(i18n.L("已一键安装「%s」(%s)，在对话中输入 /%s 即可使用", "Installed %s (%s) — type /%s in chat"), target.Name, source, slug))
	} else {
		s.Toast("ok", fmt.Sprintf(i18n.L("已一键安装「%s」，在对话中输入 /%s 即可使用", "Installed %s — type /%s in chat"), target.Name, slug))
	}
	return sk, nil
}

// UninstallMarketSkill removes an installed skill by slug and cleans up its managed SKILL.md file.
func (s *AppState) UninstallMarketSkill(slug string) bool {
	sk := s.IsMarketSkillInstalled(slug)
	if sk == nil {
		return false
	}
	// Clean up managed SKILL.md file on disk safely (only inside .omni/skills/)
	if sk.Source != "" && strings.Contains(sk.Source, ".omni/skills/") {
		var diskPath string
		if strings.HasPrefix(sk.Source, "~/") {
			diskPath = expandHomePath(sk.Source)
		} else if pr := s.ActiveProject(); pr != nil && pr.DiskBacked && pr.Path != "" {
			diskPath = filepath.Join(pr.Path, filepath.FromSlash(sk.Source))
		}
		if diskPath != "" {
			_ = os.Remove(diskPath)
			_ = os.Remove(filepath.Dir(diskPath)) // remove empty skill folder if empty
		}
	}
	s.DeleteSkill(sk.ID)
	return true
}

func formatSkillMarkdown(name, desc, category, author, version, marketID, body string) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + strings.ReplaceAll(strings.TrimSpace(name), "\n", " ") + "\n")
	b.WriteString("description: " + strings.ReplaceAll(strings.TrimSpace(desc), "\n", " ") + "\n")
	if strings.TrimSpace(category) != "" {
		b.WriteString("category: " + strings.TrimSpace(category) + "\n")
	}
	if strings.TrimSpace(author) != "" {
		b.WriteString("author: " + strings.TrimSpace(author) + "\n")
	}
	if strings.TrimSpace(version) != "" {
		b.WriteString("version: " + strings.TrimSpace(version) + "\n")
	}
	if strings.TrimSpace(marketID) != "" {
		b.WriteString("market: " + strings.TrimSpace(marketID) + "\n")
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(body))
	b.WriteString("\n")
	return b.String()
}

/* ── Custom Skill Marketplaces (URL / GitHub / Local) ─────────────────────── */

// OpenAddSkillMarketModal resets draft fields and opens the custom marketplace dialog.
func (s *AppState) OpenAddSkillMarketModal() {
	s.MarketEditID = ""
	s.MarketDraftName = ""
	s.MarketDraftKind = "url"
	s.MarketDraftURL = ""
	s.MarketDraftToken = ""
	s.MarketDraftDesc = ""
	s.MarketDraftErr = ""
	s.MarketDraftStatus = ""
	s.MarketDraftOK = false
	s.MarketDraftCount = 0
	s.Modal = ModalAddSkillMarket
}

// OpenEditSkillMarketModal opens the custom marketplace dialog prefilled for an existing custom source.
func (s *AppState) OpenEditSkillMarketModal(id string) {
	m := s.SkillMarketByID(id)
	if m == nil || m.Builtin {
		return
	}
	s.MarketEditID = m.ID
	s.MarketDraftName = m.Name
	s.MarketDraftKind = m.Kind
	if s.MarketDraftKind == "" {
		s.MarketDraftKind = "url"
	}
	s.MarketDraftURL = m.URL
	s.MarketDraftToken = ""
	if s.Vault != nil {
		if tok, err := s.Vault.Get("skillmarket:" + m.ID); err == nil {
			s.MarketDraftToken = tok
		}
	}
	s.MarketDraftDesc = m.Description
	s.MarketDraftErr = ""
	s.MarketDraftStatus = ""
	s.MarketDraftOK = false
	s.MarketDraftCount = m.SkillCount
	s.Modal = ModalAddSkillMarket
}

// TestSkillMarketDraft validates and fetches skills from the current custom marketplace draft without saving.
func (s *AppState) TestSkillMarketDraft() ([]*MarketSkill, error) {
	kind := strings.TrimSpace(s.MarketDraftKind)
	if kind == "" {
		kind = "url"
	}
	rawURL := strings.TrimSpace(s.MarketDraftURL)
	if rawURL == "" {
		s.MarketDraftErr = i18n.L("请输入市场源地址（HTTP JSON URL、GitHub 仓库或本地目录路径）", "Please enter a registry URL, GitHub repo, or local path")
		s.MarketDraftOK = false
		s.MarketDraftStatus = ""
		return nil, fmt.Errorf("%s", s.MarketDraftErr)
	}
	name := strings.TrimSpace(s.MarketDraftName)
	if name == "" {
		name = inferMarketName(kind, rawURL)
	}
	tmpSource := &SkillMarketSource{
		ID:   "preview",
		Name: name,
		Kind: kind,
		URL:  rawURL,
	}
	skills, inferredName, err := fetchSkillsFromMarketSource(tmpSource, strings.TrimSpace(s.MarketDraftToken))
	if err != nil {
		s.MarketDraftErr = err.Error()
		s.MarketDraftOK = false
		s.MarketDraftStatus = ""
		return nil, err
	}
	if strings.TrimSpace(s.MarketDraftName) == "" && inferredName != "" {
		s.MarketDraftName = inferredName
	}
	s.MarketDraftErr = ""
	s.MarketDraftOK = true
	s.MarketDraftCount = len(skills)
	s.MarketDraftStatus = fmt.Sprintf(i18n.L("连接成功 · 发现 %d 个可安装技能", "Connected · found %d installable skill(s)"), len(skills))
	return skills, nil
}

// SaveSkillMarketDraft validates, syncs, saves, and persists a custom skill marketplace.
func (s *AppState) SaveSkillMarketDraft() (*SkillMarketSource, error) {
	kind := strings.TrimSpace(s.MarketDraftKind)
	if kind == "" {
		kind = "url"
	}
	rawURL := strings.TrimSpace(s.MarketDraftURL)
	if rawURL == "" {
		s.MarketDraftErr = i18n.L("请输入市场源地址或本地目录路径", "Please enter a registry URL, GitHub repo, or local path")
		return nil, fmt.Errorf("%s", s.MarketDraftErr)
	}
	name := strings.TrimSpace(s.MarketDraftName)
	if name == "" {
		name = inferMarketName(kind, rawURL)
	}
	token := strings.TrimSpace(s.MarketDraftToken)

	var src *SkillMarketSource
	editing := false
	if s.MarketEditID != "" {
		if existing := s.SkillMarketByID(s.MarketEditID); existing != nil && !existing.Builtin {
			src = existing
			editing = true
		}
	}
	if src == nil {
		slug := sanitizeSkillSlug(name)
		id := "custom-" + slug
		if slug == "" || slug == "custom-skill" || s.SkillMarketByID(id) != nil {
			id = fmt.Sprintf("custom-%d", time.Now().UnixNano()%1000000)
		}
		src = &SkillMarketSource{ID: id, Enabled: true}
	}
	src.Name = name
	src.Kind = kind
	src.URL = rawURL
	src.Description = strings.TrimSpace(s.MarketDraftDesc)

	skills, inferredName, err := fetchSkillsFromMarketSource(src, token)
	if err != nil {
		s.MarketDraftErr = err.Error()
		s.MarketDraftOK = false
		return nil, err
	}
	if strings.TrimSpace(s.MarketDraftName) == "" && inferredName != "" {
		src.Name = inferredName
		for _, sk := range skills {
			sk.MarketName = src.Name
		}
	}
	src.LastSynced = time.Now().Format("15:04")
	src.LastError = ""
	src.SkillCount = len(skills)
	src.HasToken = token != ""
	if s.Vault != nil {
		if token != "" {
			_ = s.Vault.Set("skillmarket:"+src.ID, token)
		} else if editing {
			_ = s.Vault.Delete("skillmarket:" + src.ID)
		}
	}

	if !editing {
		s.SkillMarkets = append(s.SkillMarkets, src)
	}
	s.replaceMarketSkills(src.ID, skills)
	s.recomputeMarketCounts()
	s.SaveSkillMarkets()

	s.MarketFilterSource = src.ID
	s.MarketFilterCat = ""
	s.ExtTab = "market"
	s.Modal = ModalNone
	s.MarketDraftErr = ""
	s.Toast("ok", fmt.Sprintf(i18n.L("已接入自定义市场「%s」，同步 %d 个技能", "Added custom marketplace %s (%d skills)"), src.Name, len(skills)))
	return src, nil
}

// SyncSkillMarket re-fetches skills from an existing marketplace source.
func (s *AppState) SyncSkillMarket(id string) error {
	src := s.SkillMarketByID(id)
	if src == nil {
		return fmt.Errorf("market not found: %s", id)
	}
	if src.Builtin {
		src.LastSynced = time.Now().Format("15:04")
		s.Toast("ok", i18n.L("内置市场已是最新：", "Built-in marketplace up to date: ")+src.Name)
		return nil
	}
	var token string
	if s.Vault != nil {
		token, _ = s.Vault.Get("skillmarket:" + src.ID)
	}
	skills, _, err := fetchSkillsFromMarketSource(src, token)
	if err != nil {
		src.LastError = err.Error()
		s.Toast("err", fmt.Sprintf(i18n.L("同步市场「%s」失败：%s", "Failed to sync %s: %s"), src.Name, err.Error()))
		return err
	}
	src.LastSynced = time.Now().Format("15:04")
	src.LastError = ""
	s.replaceMarketSkills(src.ID, skills)
	s.recomputeMarketCounts()
	s.SaveSkillMarkets()
	s.Toast("ok", fmt.Sprintf(i18n.L("已同步市场「%s」· %d 个技能", "Synced %s (%d skills)"), src.Name, len(skills)))
	return nil
}

// RemoveSkillMarket deletes a custom marketplace and removes its catalog entries (installed skills remain intact).
func (s *AppState) RemoveSkillMarket(id string) {
	var removed string
	kept := s.SkillMarkets[:0]
	for _, m := range s.SkillMarkets {
		if m.ID == id && !m.Builtin {
			removed = m.Name
			continue
		}
		kept = append(kept, m)
	}
	s.SkillMarkets = kept
	if removed == "" {
		return
	}
	s.replaceMarketSkills(id, nil)
	if s.Vault != nil {
		_ = s.Vault.Delete("skillmarket:" + id)
	}
	if s.MarketFilterSource == id {
		s.MarketFilterSource = ""
	}
	s.recomputeMarketCounts()
	s.SaveSkillMarkets()
	s.Toast("info", i18n.L("已移除自定义市场「", "Removed marketplace ")+removed+i18n.L("」", ""))
}

func (s *AppState) replaceMarketSkills(marketID string, incoming []*MarketSkill) {
	kept := make([]*MarketSkill, 0, len(s.MarketSkills)+len(incoming))
	for _, sk := range s.MarketSkills {
		if sk.MarketID != marketID {
			kept = append(kept, sk)
		}
	}
	kept = append(kept, incoming...)
	s.MarketSkills = kept
}

// SaveSkillMarkets persists user-added custom marketplaces to ~/.omni/skill_markets.json.
func (s *AppState) SaveSkillMarkets() {
	var custom []*SkillMarketSource
	for _, m := range s.SkillMarkets {
		if !m.Builtin {
			custom = append(custom, m)
		}
	}
	_ = store.WriteJSONAtomic(skillMarketsFilePath(), custom)
}

// LoadSkillMarkets loads custom marketplaces from ~/.omni/skill_markets.json and hydrates local registries.
func (s *AppState) LoadSkillMarkets() {
	if len(s.SkillMarkets) == 0 {
		s.InitSkillMarketplace()
	}
	var saved []*SkillMarketSource
	if err := store.ReadJSON(skillMarketsFilePath(), &saved); err != nil || len(saved) == 0 {
		return
	}
	for _, m := range saved {
		if m == nil || m.ID == "" || m.Builtin || s.SkillMarketByID(m.ID) != nil {
			continue
		}
		m.Builtin = false
		s.SkillMarkets = append(s.SkillMarkets, m)
		// Hydrate local registries immediately on startup without network calls.
		if m.Kind == "local" && m.Enabled {
			if skills, _, err := fetchSkillsFromMarketSource(m, ""); err == nil {
				s.replaceMarketSkills(m.ID, skills)
				m.LastSynced = time.Now().Format("15:04")
				m.LastError = ""
			}
		}
	}
	s.recomputeMarketCounts()
}

/* ── Market Registry Parsers (Local / HTTP JSON / GitHub) ─────────────────── */

type rawSkillRegistry struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Skills      []rawMarketSkill `json:"skills"`
	Items       []rawMarketSkill `json:"items"`
	Packages    []rawMarketSkill `json:"packages"`
}

type rawMarketSkill struct {
	ID           string   `json:"id"`
	Slug         string   `json:"slug"`
	Name         string   `json:"name"`
	Title        string   `json:"title"`
	Desc         string   `json:"description"`
	Summary      string   `json:"summary"`
	Category     string   `json:"category"`
	Author       string   `json:"author"`
	Version      string   `json:"version"`
	Icon         string   `json:"icon"`
	Tags         []string `json:"tags"`
	Downloads    string   `json:"downloads"`
	Homepage     string   `json:"homepage"`
	Instructions string   `json:"instructions"`
	Body         string   `json:"body"`
	Content      string   `json:"content"`
	Prompt       string   `json:"prompt"`
	SkillMD      string   `json:"skill_md"`
	URL          string   `json:"url"`
}

func inferMarketName(kind, rawURL string) string {
	switch kind {
	case "local":
		base := filepath.Base(expandHomePath(rawURL))
		if base == "" || base == "." || base == string(filepath.Separator) {
			return i18n.L("本地技能市场", "Local Skills Market")
		}
		return strings.TrimSuffix(base, filepath.Ext(base))
	case "github":
		repo := strings.TrimPrefix(strings.TrimPrefix(rawURL, "https://github.com/"), "http://github.com/")
		repo = strings.TrimSuffix(strings.Trim(repo, "/"), ".git")
		if repo != "" {
			return repo
		}
		return "GitHub Skills"
	default:
		u := strings.TrimPrefix(strings.TrimPrefix(rawURL, "https://"), "http://")
		if idx := strings.Index(u, "/"); idx > 0 {
			return u[:idx]
		}
		if u != "" {
			return u
		}
		return i18n.L("自定义技能市场", "Custom Skills Market")
	}
}

func fetchSkillsFromMarketSource(src *SkillMarketSource, token string) ([]*MarketSkill, string, error) {
	switch src.Kind {
	case "local":
		return loadLocalSkillMarket(src)
	case "github":
		return fetchGitHubSkillMarket(src, token)
	default:
		return fetchURLSkillMarket(src, src.URL, token)
	}
}

func loadLocalSkillMarket(src *SkillMarketSource) ([]*MarketSkill, string, error) {
	p := expandHomePath(strings.TrimSpace(src.URL))
	fi, err := os.Stat(p)
	if err != nil {
		return nil, "", fmt.Errorf(i18n.L("无法访问本地路径：%v", "Cannot access local path: %v"), err)
	}
	if !fi.IsDir() {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, "", err
		}
		if strings.HasSuffix(strings.ToLower(p), ".md") {
			sk := parseSingleSkillMD(src, filepath.Base(filepath.Dir(p)), string(raw), p)
			return []*MarketSkill{sk}, "", nil
		}
		return parseSkillRegistryPayload(src, raw, p)
	}

	var out []*MarketSkill
	seenSlug := map[string]bool{}
	var inferredName string

	// 1. Check standard index JSON files inside directory
	for _, idxName := range []string{"skills.json", "marketplace.json", "registry.json", "index.json"} {
		idxPath := filepath.Join(p, idxName)
		if raw, err := os.ReadFile(idxPath); err == nil {
			if list, nm, perr := parseSkillRegistryPayload(src, raw, idxPath); perr == nil {
				if inferredName == "" && nm != "" {
					inferredName = nm
				}
				for _, sk := range list {
					if !seenSlug[sk.Slug] {
						seenSlug[sk.Slug] = true
						out = append(out, sk)
					}
				}
			}
		}
	}

	// 2. Scan directory tree (depth <= 3) for */SKILL.md packages
	rootClean := filepath.Clean(p)
	_ = filepath.WalkDir(rootClean, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		rel, _ := filepath.Rel(rootClean, path)
		depth := 0
		if rel != "." {
			depth = strings.Count(filepath.ToSlash(rel), "/") + 1
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == "node_modules" || depth > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(d.Name(), "SKILL.md") {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() > 512*1024 {
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		folderName := filepath.Base(filepath.Dir(path))
		if folderName == "." || folderName == string(filepath.Separator) {
			folderName = "custom-skill"
		}
		sk := parseSingleSkillMD(src, folderName, string(raw), path)
		if !seenSlug[sk.Slug] {
			seenSlug[sk.Slug] = true
			out = append(out, sk)
		}
		return nil
	})

	if len(out) == 0 {
		return nil, "", fmt.Errorf("%s", i18n.L("该目录中未发现 skills.json / marketplace.json 或 */SKILL.md 文件", "No skills.json, marketplace.json, or */SKILL.md found in directory"))
	}
	return out, inferredName, nil
}

func fetchGitHubSkillMarket(src *SkillMarketSource, token string) ([]*MarketSkill, string, error) {
	raw := strings.TrimSpace(src.URL)
	raw = strings.TrimPrefix(strings.TrimPrefix(raw, "https://github.com/"), "http://github.com/")
	raw = strings.Trim(raw, "/")
	raw = strings.TrimSuffix(raw, ".git")

	branch := ""
	subpath := ""
	if at := strings.Index(raw, "@"); at > 0 {
		branch = strings.TrimSpace(raw[at+1:])
		raw = strings.TrimSpace(raw[:at])
	}
	parts := strings.Split(raw, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return nil, "", fmt.Errorf("%s", i18n.L("GitHub 仓库格式无效，请输入 owner/repo 或完整 GitHub URL", "Invalid GitHub repo format; use owner/repo or https://github.com/owner/repo"))
	}
	owner, repo := parts[0], parts[1]
	if len(parts) >= 4 && (parts[2] == "tree" || parts[2] == "blob") {
		branch = parts[3]
		if len(parts) > 4 {
			subpath = strings.Join(parts[4:], "/")
		}
	} else if len(parts) > 2 {
		subpath = strings.Join(parts[2:], "/")
	}

	branches := []string{"main", "master"}
	if branch != "" {
		branches = []string{branch}
	}
	candidates := []string{"skills.json", "marketplace.json", "index.json", "SKILL.md"}
	if strings.HasSuffix(strings.ToLower(subpath), ".json") || strings.HasSuffix(strings.ToLower(subpath), ".md") {
		candidates = []string{""}
	}

	var lastErr error
	for _, br := range branches {
		for _, file := range candidates {
			relPath := subpath
			if file != "" {
				if relPath != "" {
					relPath = relPath + "/" + file
				} else {
					relPath = file
				}
			}
			u := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", owner, repo, br, relPath)
			skills, nm, err := fetchURLSkillMarket(src, u, token)
			if err == nil && len(skills) > 0 {
				if nm == "" {
					nm = owner + "/" + repo
				}
				return skills, nm, nil
			}
			if err != nil {
				lastErr = err
			}
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%s", i18n.L("未在仓库中找到 skills.json / marketplace.json / SKILL.md", "No skills.json, marketplace.json, or SKILL.md found in repo"))
	}
	return nil, "", lastErr
}

func fetchURLSkillMarket(src *SkillMarketSource, targetURL, token string) ([]*MarketSkill, string, error) {
	u := strings.TrimSpace(targetURL)
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, "", fmt.Errorf("%s", i18n.L("URL 必须以 http:// 或 https:// 开头", "URL must start with http:// or https://"))
	}
	client := &http.Client{Timeout: 8 * time.Second}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/json, text/markdown, text/plain, */*")
	req.Header.Set("User-Agent", "Omni-IDE/1.0")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf(i18n.L("请求市场源失败：%v", "Registry fetch failed: %v"), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d (%s)", resp.StatusCode, u)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, "", err
	}
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "---") || strings.HasPrefix(trimmed, "#") || strings.HasSuffix(strings.ToLower(u), ".md") {
		sk := parseSingleSkillMD(src, strings.TrimSuffix(filepath.Base(u), ".md"), string(raw), u)
		return []*MarketSkill{sk}, "", nil
	}
	return parseSkillRegistryPayload(src, raw, u)
}

func parseSkillRegistryPayload(src *SkillMarketSource, raw []byte, origin string) ([]*MarketSkill, string, error) {
	var items []rawMarketSkill
	var regName string

	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, "", fmt.Errorf(i18n.L("解析技能数组 JSON 失败：%v", "Invalid skills JSON array: %v"), err)
		}
	} else {
		var reg rawSkillRegistry
		if err := json.Unmarshal(raw, &reg); err != nil {
			return nil, "", fmt.Errorf(i18n.L("解析市场 JSON 失败：%v", "Invalid marketplace JSON: %v"), err)
		}
		regName = strings.TrimSpace(reg.Name)
		items = reg.Skills
		if len(items) == 0 {
			items = reg.Items
		}
		if len(items) == 0 {
			items = reg.Packages
		}
	}

	var out []*MarketSkill
	seenID := map[string]bool{}
	for i, it := range items {
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = strings.TrimSpace(it.Title)
		}
		if name == "" {
			name = strings.TrimSpace(it.Slug)
		}
		if name == "" {
			continue
		}
		slug := sanitizeSkillSlug(name)
		if strings.TrimSpace(it.Slug) != "" {
			slug = sanitizeSkillSlug(it.Slug)
		}
		desc := strings.TrimSpace(it.Desc)
		if desc == "" {
			desc = strings.TrimSpace(it.Summary)
		}
		if desc == "" {
			desc = i18n.L("来自自定义市场的 Agent 技能", "Agent skill from custom marketplace")
		}
		body := firstNonEmpty(it.Instructions, it.Body, it.Content, it.Prompt, it.SkillMD)
		if body == "" {
			body = "# " + name + "\n\n" + desc + "\n"
		}
		cat := strings.TrimSpace(it.Category)
		if cat == "" {
			cat = "自定义"
		}
		author := strings.TrimSpace(it.Author)
		if author == "" {
			author = src.Name
		}
		ver := strings.TrimSpace(it.Version)
		if ver == "" {
			ver = "1.0.0"
		}
		icon := strings.TrimSpace(it.Icon)
		if icon == "" {
			icon = "sparkles"
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			id = fmt.Sprintf("%s/%s", src.ID, slug)
		} else if !strings.Contains(id, "/") {
			id = src.ID + "/" + id
		}
		if seenID[id] {
			id = fmt.Sprintf("%s-%d", id, i)
		}
		seenID[id] = true
		out = append(out, &MarketSkill{
			ID:           id,
			Slug:         slug,
			Name:         name,
			Desc:         desc,
			Category:     cat,
			Author:       author,
			Version:      ver,
			MarketID:     src.ID,
			MarketName:   src.Name,
			Icon:         icon,
			Tags:         it.Tags,
			Downloads:    it.Downloads,
			Homepage:     it.Homepage,
			Instructions: body,
			SourceURL:    firstNonEmpty(it.URL, origin),
		})
	}
	if len(out) == 0 {
		return nil, regName, fmt.Errorf("%s", i18n.L("市场 JSON 中未包含有效的 skills 条目", "No valid skill entries found in JSON"))
	}
	return out, regName, nil
}

func parseSingleSkillMD(src *SkillMarketSource, fallbackName, raw, origin string) *MarketSkill {
	fmName, fmDesc, body := parseSkillFrontmatter(raw)
	meta := parseSkillFrontmatterExtra(raw)
	name := strings.TrimSpace(fmName)
	if name == "" {
		name = strings.TrimSpace(fallbackName)
	}
	if name == "" {
		name = "custom-skill"
	}
	slug := sanitizeSkillSlug(name)
	desc := strings.TrimSpace(fmDesc)
	if desc == "" {
		desc = i18n.L("从 SKILL.md 加载的技能包", "Skill loaded from SKILL.md")
	}
	cat := meta["category"]
	if cat == "" {
		cat = "自定义"
	}
	author := meta["author"]
	if author == "" {
		author = src.Name
	}
	ver := meta["version"]
	if ver == "" {
		ver = "1.0.0"
	}
	return &MarketSkill{
		ID:           src.ID + "/" + slug,
		Slug:         slug,
		Name:         name,
		Desc:         desc,
		Category:     cat,
		Author:       author,
		Version:      ver,
		MarketID:     src.ID,
		MarketName:   src.Name,
		Icon:         "sparkles",
		Instructions: strings.TrimSpace(body),
		SourceURL:    origin,
	}
}

func parseSkillFrontmatterExtra(raw string) map[string]string {
	out := map[string]string{}
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "---") {
		return out
	}
	rest := strings.TrimPrefix(trimmed, "---")
	rest = strings.TrimPrefix(rest, "\r\n")
	rest = strings.TrimPrefix(rest, "\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return out
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

/* ── Skill Import & Quick Starter Templates ───────────────────────────────── */

// ImportSkillFileToDraft loads a local SKILL.md file into the Add Skill modal draft fields.
func (s *AppState) ImportSkillFileToDraft(path string) error {
	raw, err := os.ReadFile(expandHomePath(strings.TrimSpace(path)))
	if err != nil {
		s.SkillDraftError = i18n.L("读取文件失败：", "Failed to read file: ") + err.Error()
		return err
	}
	fmName, fmDesc, body := parseSkillFrontmatter(string(raw))
	extra := parseSkillFrontmatterExtra(string(raw))
	if fmName != "" {
		s.SkillDraftName = fmName
	} else if s.SkillDraftName == "" {
		base := filepath.Base(filepath.Dir(path))
		if base != "" && base != "." {
			s.SkillDraftName = base
		}
	}
	if fmDesc != "" {
		s.SkillDraftDesc = fmDesc
	}
	if extra["category"] != "" {
		s.SkillDraftCategory = extra["category"]
	}
	if strings.TrimSpace(body) != "" {
		s.SkillDraftBody = strings.TrimSpace(body)
	}
	s.SkillDraftError = ""
	s.Toast("ok", i18n.L("已导入 ", "Imported ")+filepath.Base(path))
	return nil
}

// ApplySkillTemplate prefills the Add Skill modal with a curated starter template.
func (s *AppState) ApplySkillTemplate(key string) {
	switch key {
	case "review":
		s.SkillDraftName = "code-review-checklist"
		s.SkillDraftCategory = "代码质量"
		s.SkillDraftDesc = "按正确性、并发安全、边界条件与可维护性系统审查代码变更"
		s.SkillDraftBody = "# Code Review Checklist\n\n审查改动时按以下顺序检查：\n1. **正确性与边界**：空值、越界、错误分支与事务回滚。\n2. **并发与资源**：锁顺序、数据竞争、句柄与 Context 释放。\n3. **安全合规**：注入风险、越权访问与敏感信息保护。\n4. 输出按 [Blocker]/[Major]/[Minor] 分级并附最小修复建议。"
	case "unittest":
		s.SkillDraftName = "unit-test-generator"
		s.SkillDraftCategory = "测试"
		s.SkillDraftDesc = "自动补充表驱动单元测试、Mock 边界与回归用例并执行验证"
		s.SkillDraftBody = "# Unit Test Generator\n\n为目标模块补充单元测试：\n1. 采用表驱动风格覆盖正常路径、空输入、异常分支与临界值。\n2. 外部依赖通过接口或本地临时目录隔离，不依赖公网。\n3. 编写完成后运行项目测试命令确认 100% 通过。"
	case "openapi":
		s.SkillDraftName = "api-doc-sync"
		s.SkillDraftCategory = "文档"
		s.SkillDraftDesc = "从后端路由与结构体同步生成 OpenAPI 3.1 接口文档与调用示例"
		s.SkillDraftBody = "# API Doc Sync\n\n同步接口文档时：\n1. 核对路径、请求方法、鉴权 Header 与字段类型约束。\n2. 补齐成功与失败响应体、业务错误码及真实 JSON 示例。\n3. 同步更新项目中的 `.http` 接口调试请求。"
	case "sqlopt":
		s.SkillDraftName = "sql-perf-tuning"
		s.SkillDraftCategory = "数据库"
		s.SkillDraftDesc = "诊断慢 SQL、消除 N+1 查询并给出联合索引与分页重写方案"
		s.SkillDraftBody = "# SQL Performance Tuning\n\n分析与优化数据库查询：\n1. 检查执行计划中的全表扫描、回表与临时排序。\n2. 遵循最左前缀与高选择性原则设计联合索引。\n3. 识别循环内查询（N+1）并重写为批量查询或游标分页。"
	case "refactor":
		s.SkillDraftName = "safe-refactor-guide"
		s.SkillDraftCategory = "架构设计"
		s.SkillDraftDesc = "以测试为护栏小步拆分复杂模块，保证对外接口与行为零破坏"
		s.SkillDraftBody = "# Safe Refactor Guide\n\n重构复杂代码时严格遵守：\n1. 修改前先确认或补充覆盖核心行为的自动化测试。\n2. 小步拆解：先抽取纯函数与独立结构体，再清理重复逻辑。\n3. 保持对外 API 兼容，每步执行编译与测试验证。"
	}
	s.SkillDraftError = ""
}

// ApplyAutomationTemplate prefills the New Scheduled Automation modal with a quick operational template.
func (s *AppState) ApplyAutomationTemplate(key string) {
	switch key {
	case "pr_audit":
		s.NewAutoName = i18n.L("工作日 PR 与未提交改动巡检", "Weekday PR & Diff Audit")
		s.NewAutoCron = "0 9 * * 1-5"
		s.NewAutoMode = "prompt"
		s.NewAutoDesc = "检查最近 24 小时提交与当前分支未提交改动，排查边界条件、安全风险与缺失测试，汇总至收件箱。"
		s.NewAutoEnv = "Worktree"
		s.NewAutoOut = "收件箱"
	case "nightly_test":
		s.NewAutoName = i18n.L("每晚全量回归测试", "Nightly Regression Tests")
		s.NewAutoCron = "0 2 * * *"
		s.NewAutoMode = "prompt"
		s.NewAutoDesc = "在独立 Worktree 运行全量单元测试与静态检查；若有失败用例，自动定位根因并生成修复建议。"
		s.NewAutoEnv = "Worktree"
		s.NewAutoOut = "收件箱"
	case "dep_security":
		s.NewAutoName = i18n.L("每周依赖漏洞与过时包扫描", "Weekly Dependency Security Scan")
		s.NewAutoCron = "0 9 * * 1"
		s.NewAutoMode = "prompt"
		s.NewAutoDesc = "扫描项目依赖树中的已知安全漏洞（CVE）与高风险版本，输出升级清单并在确认安全时起草 PR。"
		s.NewAutoEnv = "Worktree"
		s.NewAutoOut = "创建 PR"
	case "weekly_digest":
		s.NewAutoName = i18n.L("周五工程变更周报汇总", "Friday Engineering Digest")
		s.NewAutoCron = "0 18 * * 5"
		s.NewAutoMode = "prompt"
		s.NewAutoDesc = "汇总本周 Git 提交记录、已合入功能、关键修复与未解决风险，生成结构化研发周报。"
		s.NewAutoEnv = "本地"
		s.NewAutoOut = "系统通知"
	}
	s.NewAutoError = ""
}
