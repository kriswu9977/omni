package workflow

import "omni/internal/i18n"

// TemplateSpec describes a curated, ready-to-use Workflow DAG template in the Omni Template Gallery.
type TemplateSpec struct {
	ID          string
	Category    string // "aigc" | "ecommerce" | "dev" | "research"
	Icon        string
	Color       string
	NameZH      string
	NameEN      string
	DescZH      string
	DescEN      string
	StepsZH     []string
	StepsEN     []string
	NodeCount   int
	HasParallel bool
	HasLoop     bool
	HasHuman    bool
	Featured    bool
	Build       func(id, prov, model, effort string) *Workflow
}

func (t TemplateSpec) Name() string   { return i18n.L(t.NameZH, t.NameEN) }
func (t TemplateSpec) Desc() string   { return i18n.L(t.DescZH, t.DescEN) }
func (t TemplateSpec) Steps() []string {
	if i18n.IsEN() && len(t.StepsEN) > 0 {
		return t.StepsEN
	}
	return t.StepsZH
}

// PresetTemplates returns all 13 built-in Omni workflow templates (AIGC Short Drama, E-Commerce, DevOps & Research).
func PresetTemplates() []TemplateSpec {
	return []TemplateSpec{
		{
			ID:       "ai_short_drama",
			Category: "aigc",
			Icon:     "clapperboard",
			Color:    "#f08c4a",
			NameZH:   "AI 短剧全流程制作（定长多段连贯拼接 · 定妆 · 剪映）",
			NameEN:   "AI Short Drama Studio (Fixed Duration, Tail-Chained Continuity & Cast Lock)",
			DescZH:   "支持固定总时长（如 2m / 3m）与 1–15s 分段视频无缝拼接的工业级短剧流水线：总时长与分幕预算 → 角色五官/服饰/道具锚点锁定 → 定妆三视图与人工锁定 → 长剧本与连贯分镜拆解 → 同场次连续关键帧 + 多角色配音/ASS → 尾帧链式接续分段视频 (FLF2V/I2V) → 连贯性/角色一致性/时长偏差 QA 级联返修 → FFmpeg 精确时长校准与无缝拼接 + 剪映草稿。",
			DescEN:   "Fixed-duration (2m-3m) multi-clip short-drama DAG: episode duration budgeting -> locked character/scene visual anchors -> turnaround sheets & human cast lock -> paced script & 1-15s continuous shot plan -> scene-chained keyframes + multi-voice TTS/ASS -> tail-frame chained FLF2V/I2V clips -> continuity/character/duration QA cascade reroll -> drift-free FFmpeg assembly & Jianying draft.",
			StepsZH:  []string{"题材与总时长", "人设与锚点锁定", "定妆照人工确认", "长剧本与分段预算", "连续关键帧+配音", "尾帧链式视频渲染", "连贯/角色/时长QA", "无漂移拼接+剪映"},
			StepsEN:  []string{"Brief & Duration", "Cast Anchors", "Human Cast Lock", "Script & Shot Budget", "Keyframes+TTS", "Tail-Chained Video", "Continuity QA", "Drift-Free Cut+Jianying"},
			NodeCount:   16,
			HasParallel: true,
			HasLoop:     true,
			HasHuman:    true,
			Featured:    true,
			Build:       buildAIShortDramaWorkflow,
		},
		{
			ID:       "ecom_product_research",
			Category: "ecommerce",
			Icon:     "search",
			Color:    "#e69f3a",
			NameZH:   "自运营电商 · 爆品选品与竞品拆解",
			NameEN:   "E-Commerce · Product Research & Margin Analysis",
			DescZH:   "并行通过浏览器采集抖音/小红书热销榜单与 1688 货源报价，由选品专家拆解竞品差评痛点、测算毛利与履约成本，经广告法与侵权资质合规预审后输出 Top 选品报告。",
			DescEN:   "Parallel browser extraction of marketplace bestsellers and 1688 supplier quotes -> competitor review pain-point & margin modeling -> IP/ad-law pre-check -> ranked product candidates.",
			StepsZH:  []string{"选品条件", "并行(热销榜/1688货源)", "差评拆解与毛利测算", "合规资质预审", "选品池报告"},
			StepsEN:  []string{"Criteria", "Parallel(Trends/1688)", "Margin & Pain-Points", "Compliance Check", "Research Report"},
			NodeCount:   6,
			HasParallel: true,
			HasLoop:     false,
			HasHuman:    false,
			Featured:    true,
			Build:       buildEcomProductResearchWorkflow,
		},
		{
			ID:       "ecom_listing_publish",
			Category: "ecommerce",
			Icon:     "shopping-bag",
			Color:    "#38b2ac",
			NameZH:   "自运营电商 · 商品视觉/视频制作与多平台上架",
			NameEN:   "E-Commerce · Listing Assets & Multi-Platform Publish",
			DescZH:   "从商品卖点出发，自动生成多平台 SEO 标题与口播稿，并行产出 AI 商拍主图与 FFmpeg 带货短视频/剪映草稿，经广告法违禁词质检循环与人工定价确认后，同步推送抖店与小红书商品草稿箱。",
			DescEN:   "Generate SEO titles & video hooks -> parallel AI product photography & FFmpeg promo video -> ad-law compliance loop -> human price/copy sign-off -> sync drafts to Douyin Shop & Xiaohongshu.",
			StepsZH:  []string{"商品SKU输入", "SEO与口播策划", "并行(AI商拍/带货视频)", "广告法质检循环", "人工定价确认", "并行(抖店/小红书草稿)"},
			StepsEN:  []string{"SKU Brief", "SEO & Script", "Parallel(Photo/Video)", "Ad-Law Loop", "Price Confirm", "Multi-Store Drafts"},
			NodeCount:   10,
			HasParallel: true,
			HasLoop:     true,
			HasHuman:    true,
			Featured:    true,
			Build:       buildEcomListingPublishWorkflow,
		},
		{
			ID:       "ecom_price_inventory_guard",
			Category: "ecommerce",
			Icon:     "shield-check",
			Color:    "#4cc38a",
			NameZH:   "自运营电商 · 多店价格库存与竞品定时巡检",
			NameEN:   "E-Commerce · Price, Inventory & Competitor Guard",
			DescZH:   "按定时计划并行巡检自营店实时库存与核心竞品到手价，测算补货与跟价建议；降价超 10% 红线强制进入人工审批，审批通过后通过隔离账号浏览器执行调价或锁库。",
			DescEN:   "Scheduled parallel monitoring of own inventory & competitor live prices -> restock/pricing proposal -> mandatory human price gate (>10% drop guardrail) -> isolated browser update.",
			StepsZH:  []string{"定时巡检", "并行(自营库存/竞品价)", "调价与补货测算", "价格风控审批", "隔离浏览器执行", "异常日报通知"},
			StepsEN:  []string{"Cron", "Parallel(Stock/Rival)", "Pricing Calc", "Price Guardrail", "Browser Execute", "Alert Digest"},
			NodeCount:   7,
			HasParallel: true,
			HasLoop:     false,
			HasHuman:    true,
			Featured:    true,
			Build:       buildEcomPriceInventoryGuardWorkflow,
		},
		{
			ID:       "ecom_ads_roi_optimizer",
			Category: "ecommerce",
			Icon:     "trending-up",
			Color:    "#f2646a",
			NameZH:   "自运营电商 · 投流 ROI 复盘与素材自动裂变",
			NameEN:   "E-Commerce · Ad ROI Audit & Creative Remix",
			DescZH:   "每日采集千川/聚光投放报表，识别低 ROI 衰退计划与高转化前 3 秒钩子，自动重写 3 组新口播脚本并用 FFmpeg 混剪裂变素材，经合规检查与预算风控人工审批后交付投放。",
			DescEN:   "Pull daily ad performance -> diagnose decaying creatives & winning 3s hooks -> script variants + FFmpeg A/B remix -> compliance loop -> budget guardrail approval (>¥500/day).",
			StepsZH:  []string{"每日复盘触发", "拉取投流报表", "ROI归因分析", "裂变脚本", "FFmpeg A/B混剪", "合规检查循环", "预算风控审批", "复盘交付"},
			StepsEN:  []string{"Daily Cron", "Ad Metrics", "ROI Attribution", "Hook Variants", "FFmpeg Remix", "Compliance Loop", "Budget Gate", "Deliver"},
			NodeCount:   8,
			HasParallel: false,
			HasLoop:     true,
			HasHuman:    true,
			Build:       buildEcomAdsROIOptimizerWorkflow,
		},
		{
			ID:       "ecom_cs_aftersales",
			Category: "ecommerce",
			Icon:     "headphones",
			Color:    "#6f8cff",
			NameZH:   "自运营电商 · 智能客服与差评售后处置",
			NameEN:   "E-Commerce · Smart Support & After-Sales Triage",
			DescZH:   "拉取店铺待处理售后工单与中差评，按情绪与诉求自动拟定合规安抚话术及赔偿方案；单笔退款 > ¥50 或高风险投诉强制暂停人工复核，放行后自动回填回复。",
			DescEN:   "Collect pending after-sales tickets & negative reviews -> classify intent & draft compliant replies -> mandatory human gate for refunds > ¥50 -> submit approved responses.",
			StepsZH:  []string{"工单触发", "采集售后/差评", "分级与话术拟定", "大额退款人工审", "回填回复", "售后日报"},
			StepsEN:  []string{"Trigger", "Fetch Tickets", "Triage & Draft", "Refund Approval", "Submit Reply", "CS Digest"},
			NodeCount:   6,
			HasParallel: false,
			HasLoop:     false,
			HasHuman:    true,
			Build:       buildEcomCSAftersalesWorkflow,
		},
		{
			ID:       "content_repurpose",
			Category: "aigc",
			Icon:     "sparkles",
			Color:    "#a98bff",
			NameZH:   "爆款内容多平台改编分发",
			NameEN:   "Multi-Platform Content Repurposing",
			DescZH:   "输入一个核心选题或素材，自动拆解大纲并并行产出公众号长文、小红书图文与短视频口播脚本，经事实与合规核查返修循环后人工定稿归档。",
			DescEN:   "Turn one topic into parallel long-form article, carousel post, and short-video voiceover scripts with automated fact/compliance review loop.",
			StepsZH:  []string{"主题输入", "选题拆解", "并行(长文/图文/口播)", "合规核查循环", "人工定稿", "导出归档"},
			StepsEN:  []string{"Topic", "Outline", "Parallel(Blog/Social/Video)", "Fact-Check Loop", "Final Review", "Archive"},
			NodeCount:   8,
			HasParallel: true,
			HasLoop:     true,
			HasHuman:    true,
			Featured:    true,
			Build:       buildContentRepurposeWorkflow,
		},
		{
			ID:       "feature_delivery",
			Category: "dev",
			Icon:     "rocket",
			Color:    "#6f8cff",
			NameZH:   "需求到代码全自动交付",
			NameEN:   "Spec-to-PR Autonomous Delivery",
			DescZH:   "需求描述触发规划子代理生成实施方案，经人工确认后派发编码子代理实现，并行运行测试与安全代码审查，失败自动回流修复后创建 PR。",
			DescEN:   "Plan implementation -> human approval -> code execution -> parallel unit tests & security review -> auto-fix retry loop -> open PR.",
			StepsZH:  []string{"需求输入", "规划子代理", "人工确认", "编码子代理", "并行(单测/安全审查)", "失败修复循环", "创建 PR"},
			StepsEN:  []string{"Spec", "Plan Subagent", "Approval", "Code Subagent", "Parallel(Test/Review)", "Auto-Fix Loop", "Create PR"},
			NodeCount:   8,
			HasParallel: true,
			HasLoop:     true,
			HasHuman:    true,
			Featured:    true,
			Build:       buildFeatureDeliveryWorkflow,
		},
		{
			ID:       "pr_review",
			Category: "dev",
			Icon:     "git-pull-request",
			Color:    "#4cc38a",
			NameZH:   "PR 自动审查与测试修复",
			NameEN:   "PR Review & Test Pipeline",
			DescZH:   "监听 PR 打开事件，派发审查子代理定位边界条件与潜在缺陷，自动执行测试套件，失败时回流修复（最多 2 轮），通过后推送结果通知。",
			DescEN:   "Review PR diffs via Review subagent, execute tests, auto-retry fixes up to 2 rounds on failure, and send completion notification.",
			StepsZH:  []string{"PR 事件", "审查子代理", "运行测试", "通过判定循环", "发送通知"},
			StepsEN:  []string{"PR Trigger", "Review Subagent", "Run Tests", "Pass/Retry Loop", "Notify"},
			NodeCount:   5,
			HasParallel: false,
			HasLoop:     true,
			HasHuman:    false,
			Build:       buildPRReviewWorkflow,
		},
		{
			ID:       "incident_triage",
			Category: "dev",
			Icon:     "activity",
			Color:    "#f2646a",
			NameZH:   "线上故障自动排查与定位",
			NameEN:   "Incident Triage & Root Cause",
			DescZH:   "收到告警 Webhook 后并行采集 SSH 日志、数据库只读诊断与近期 Git 提交变更，由根因分析子代理综合定位，生成修复建议并经人工审批后通知值班。",
			DescEN:   "On alert webhook, collect SSH logs, read-only SQL diagnostics, and recent Git diffs in parallel -> root cause synthesis -> human-approved mitigation.",
			StepsZH:  []string{"告警触发", "并行(SSH日志/SQL诊断/Git变更)", "根因分析子代理", "人工审批", "值班通知"},
			StepsEN:  []string{"Alert", "Parallel(SSH/SQL/Git)", "RCA Subagent", "Approval", "Pager Notify"},
			NodeCount:   7,
			HasParallel: true,
			HasLoop:     false,
			HasHuman:    true,
			Build:       buildIncidentTriageWorkflow,
		},
		{
			ID:       "scheduled_audit",
			Category: "dev",
			Icon:     "calendar-clock",
			Color:    "#e6b450",
			NameZH:   "定时代码与依赖巡检报告",
			NameEN:   "Scheduled Code & Security Audit",
			DescZH:   "按工作日 Cron 定时启动，自动扫描最近提交质量、过期依赖与 CVE 风险及测试覆盖率，生成摘要发送至自动化收件箱。",
			DescEN:   "Weekday Cron trigger scanning recent commits, dependency vulnerabilities, and test health into an executive inbox digest.",
			StepsZH:  []string{"Cron 定时", "巡检子代理", "写入收件箱"},
			StepsEN:  []string{"Cron Trigger", "Audit Subagent", "Inbox Digest"},
			NodeCount:   3,
			HasParallel: false,
			HasLoop:     false,
			HasHuman:    false,
			Build:       buildScheduledAuditWorkflow,
		},
		{
			ID:       "deep_research",
			Category: "research",
			Icon:     "book-open",
			Color:    "#3fb6c8",
			NameZH:   "深度技术 / 竞品调研报告",
			NameEN:   "Deep Technical & Competitor Research",
			DescZH:   "输入调研课题后，并行派发探索子代理梳理本地代码/文档与通用子代理调研竞品方案，最后汇总多维对比矩阵并输出结构化 Markdown 报告。",
			DescEN:   "Parallel codebase/doc exploration + external architecture comparison synthesized into a structured Markdown comparison report.",
			StepsZH:  []string{"课题输入", "并行(内部梳理/竞品调研)", "对比评估 Agent", "输出报告"},
			StepsEN:  []string{"Topic", "Parallel(Internal/External)", "Synthesis Agent", "Report Output"},
			NodeCount:   5,
			HasParallel: true,
			HasLoop:     false,
			HasHuman:    false,
			Build:       buildDeepResearchWorkflow,
		},
		{
			ID:       "desktop_automation",
			Category: "research",
			Icon:     "monitor",
			Color:    "#4cc38a",
			NameZH:   "Computer Use 桌面跨应用巡检",
			NameEN:   "Computer Use Desktop Automation",
			DescZH:   "结合 Omni Computer Use 能力，自动截取目标应用画面并读取 AX 控件树，规划操作步骤，经人工高敏确认后执行跨应用操作并截图验收。",
			DescEN:   "Capture desktop screen & AX UI tree -> plan cross-app actions -> human confirmation -> execute via Computer Use -> visual verification.",
			StepsZH:  []string{"定时/手动触发", "桌面感知子代理", "操作规划 Agent", "人工确认", "桌面执行验收", "结果通知"},
			StepsEN:  []string{"Trigger", "Desktop Observe", "Action Planner", "Human Confirm", "Execute & Verify", "Notify"},
			NodeCount:   6,
			HasParallel: false,
			HasLoop:     false,
			HasHuman:    true,
			Featured:    true,
			Build:       buildDesktopAutomationWorkflow,
		},
	}
}

// FindTemplate returns a PresetTemplate by ID, or nil if not found.
func FindTemplate(id string) *TemplateSpec {
	for _, t := range PresetTemplates() {
		if t.ID == id {
			cp := t
			return &cp
		}
	}
	return nil
}

// InstantiateTemplate creates a ready-to-edit Workflow instance for templateID ("blank" or any preset ID).
func InstantiateTemplate(templateID, id, prov, model, effort string) *Workflow {
	if effort == "" {
		effort = "高"
	}
	if spec := FindTemplate(templateID); spec != nil && spec.Build != nil {
		wf := spec.Build(id, prov, model, effort)
		wf.Category = spec.Category
		wf.Template = spec.ID
		if wf.Defaults.Provider == "" && prov != "" {
			wf.Defaults.Provider = prov
		}
		NormalizeWorkflow(wf)
		return wf
	}
	return &Workflow{
		ID:       id,
		Name:     i18n.L("新建工作流", "New Workflow"),
		Desc:     i18n.L("通过可视化画布编排触发器、Agent、子代理与工具流水线", "Visual DAG workflow combining triggers, Agents, subagents, and tools"),
		Category: "dev",
		Template: "blank",
		Version:  1,
		Defaults: Defaults{Provider: prov, Model: model, Concurrency: 2, CostCapUSD: 2.0},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: i18n.L("手动触发", "Manual Trigger"), Icon: "hand", X: 60, Y: 140, Detail: i18n.L("手动点击或由定时任务触发", "Manual run or Cron trigger")},
			{ID: "n2", Type: "agent", Label: i18n.L("Agent 任务", "Agent Step"), Icon: "bot", X: 340, Y: 140, Provider: prov, Model: model, Effort: effort, SubagentType: "general", Prompt: i18n.L("分析当前项目上下文并执行任务", "Analyze workspace context and execute the task"), Tools: []string{"读文件", "搜索"}},
		},
		Edges: []Edge{{From: "n1", To: "n2"}},
	}
}

func buildAIShortDramaWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:      id,
		Name:    i18n.L("AI 短剧全流程制作", "AI Short Drama Production"),
		Desc:    i18n.L("题材与总时长(2m/3m) → 分幕时长策划 → 角色锚点与定妆锁定 → 长剧本与 1–15s 分段连贯分镜 → 同场次连续关键帧 + 多角色配音/ASS → 尾帧链式分段视频(FLF2V/I2V) → 连贯性/角色/时长 QA 级联返修 → FFmpeg 无漂移拼接+剪映草稿 → 导演审片 → 多平台分发", "Fixed-duration (2m-3m) AI short drama pipeline with episode duration budgeting, locked cast turnaround sheets, scene-group tail-frame chained FLF2V/I2V multi-clip generation, continuity & character QA cascade reroll, drift-free FFmpeg stitching, and Jianying draft export"),
		Version: 2,
		Defaults: Defaults{
			Provider:    prov,
			Model:       model,
			Concurrency: 3,
			CostCapUSD:  20.0,
		},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("创意与总时长规格输入", "Brief, Duration & Continuity Spec"), Icon: "clapperboard",
				X: 40, Y: 220, WaitForInput: true, Detail: i18n.L("输入故事题材、目标总时长（如 2m / 3m / 150s）、单段视频时长范围（1–15s）与连贯性策略", "Topic, target episode duration (e.g. 2m / 3m / 150s), single clip range (1-15s), continuity mode & style"),
				InputSchema: []VarField{
					{Name: "topic", Type: "string", Required: true, Default: "悬疑反转：外卖员意外撞见总裁秘密", Description: "短剧核心题材、故事大纲或剧情设定"},
					{Name: "target_duration", Type: "string", Default: "150s", Description: "目标总时长（如 2m / 2.5m / 3m / 120s / 180s，系统自动按总时长拆段拼接）"},
					{Name: "clip_duration_range", Type: "string", Default: "5-10s", Description: "单段视频时长范围（严格约束在 1-15s 内，如 5-10s 或 6-12s）"},
					{Name: "continuity_mode", Type: "string", Default: "tail_chain", Description: "片段连贯模式：tail_chain（同场次尾帧链式接续，推荐）| flf2v | fast_parallel"},
					{Name: "series_id", Type: "string", Default: "series_01", Description: "连续剧系列标识（用于跨集角色与记忆复用）"},
					{Name: "episode_no", Type: "number", Default: "1", Description: "当前制作集数"},
					{Name: "style", Type: "string", Default: "9:16 电影感强冲突", Description: "画面风格与节奏规格"},
					{Name: "target_platforms", Type: "string", Default: "douyin,kuaishou,hongguo", Description: "目标发布平台（逗号分隔）"},
				},
			},
			{
				ID: "n2", Type: "agent", Label: i18n.L("总策划与分幕时长规划", "Showrunner & Act Duration Plan"), Icon: "book-open",
				X: 300, Y: 220, Provider: prov, Model: model, Effort: effort, SubagentType: "drama-producer",
				Prompt: i18n.L("根据输入题材 `{{n1.topic}}`、目标总时长 `{{n1.target_duration}}`、单段时长窗口 `{{n1.clip_duration_range}}`（系列 `{{n1.series_id}}` 第 {{n1.episode_no}} 集，风格 `{{n1.style}}`）设计完整短剧世界观、4–6 幕精确时长预算表（每幕标注秒数、起止时间、反转节点与集末强悬念卡点，总秒数严格贴合 `{{n1.target_duration}}`），以及主要角色清单（姓名、年龄、外貌特征、固定服装、道具锚点、声线定位）与核心场景清单（尽量控制在 2–4 个可复用主场景以最大化画面连贯性），写入 `drama/bible.md`。",
					"Design the short-drama worldbuilding, 4-6 act duration budget strictly matching target_duration={{n1.target_duration}} (with single-clip window {{n1.clip_duration_range}}), twist beats, cliffhanger hook, main character roster with fixed appearance/wardrobe anchors, and 2-4 reusable core scenes for {{n1.topic}} in drama/bible.md."),
				OutputSchema: []VarField{
					{Name: "title", Type: "string", Description: "短剧剧名"},
					{Name: "genre", Type: "string", Description: "题材类型"},
					{Name: "mood", Type: "string", Description: "基调(suspense/romance/ancient/cyber/action)"},
					{Name: "target_duration_sec", Type: "number", Description: "规划总时长（秒）"},
					{Name: "act_budget", Type: "array", Description: "分幕时长预算数组"},
					{Name: "characters", Type: "array", Description: "主要角色清单"},
					{Name: "scenes", Type: "array", Description: "核心场景清单"},
				},
				Tools: []string{"写文件", "读文件"},
			},
			{
				ID: "n3", Type: "agent", Label: i18n.L("角色锚点与场景光影设计", "Character Anchors & Scene Lighting"), Icon: "palette",
				X: 560, Y: 220, Provider: prov, Model: model, Effort: effort, SubagentType: "character-designer",
				Prompt: i18n.L("基于 `drama/bible.md` 为每名主角与核心场景设计**强一致性视觉资产卡**并输出标准 JSON（同步写入 `drama/cast_design.json`）：\n- `characters` 每项必须包含：`id`, `name`, `role`, `gender_age`, `hair_and_face`（发色/发型/脸型/瞳色等不可漂移的五官锚点）, `costume`（固定主服装与配色）, `distinctive_features`（显著辨识特征，如左眉浅疤/银框眼镜/红绳手链）, `appearance_prompt`（英文高精度外貌提示词）, `negative_prompt`（防止变脸/换装/畸形的反向提示词）, `wardrobe_variants`（不同场次服装字典）, `seed`（固定整数随机种子）, `voice_gender`, `voice_id`, `voice_style`, `color_hex`。\n- `scenes` 每项必须包含：`id`, `name`, `location`, `time_of_day`, `lighting`（固定主光方向、色温与阴影比例）, `env_prompt`（英文无人物空镜场景提示词）。\n若收到人工修改意见 `{{loop.carry.feedback}}`，必须严格按反馈调整人物造型或服装。",
					"Design strict-consistency character & scene visual asset cards from drama/bible.md and output JSON saved to drama/cast_design.json with characters[](id,name,role,gender_age,hair_and_face,costume,distinctive_features,appearance_prompt,negative_prompt,wardrobe_variants,seed,voice_gender,voice_id,voice_style,color_hex) and scenes[](id,name,location,time_of_day,lighting,env_prompt). Apply any human cast feedback from {{loop.carry.feedback}}."),
				OutputSchema: []VarField{
					{Name: "characters", Type: "array", Description: "锁定角色美术设定数组"},
					{Name: "scenes", Type: "array", Description: "锁定场景美术设定数组"},
				},
				Tools: []string{"读文件", "写文件"},
			},
			{
				ID: "n4", Type: "tool", Label: i18n.L("角色定妆三视图与场景图生成", "Generate Cast & Scene Ref Sheets"), Icon: "camera",
				X: 830, Y: 220,
				Detail: i18n.L("生成角色定妆三视图与核心场景概念图（锁定全剧人物脸部/服饰与场景光影一致性基准）", "Generate character turnaround reference sheets & scene concept art"),
				ToolCfg: &ToolConfig{
					Kind:          "image_gen",
					MediaProvider: "auto",
					MediaMode:     "character_sheet",
					Aspect:        "9:16",
					Variants:      2,
					Prompt:        "{{n3.output}}",
				},
			},
			{
				ID: "n5", Type: "human", HumanKind: "cast_select", Label: i18n.L("人工定妆与人设锁定", "Human Cast & Look Lock"), Icon: "user-check",
				X: 1100, Y: 220,
				Detail: i18n.L("审核角色定妆照、五官/服装锚点与场景光影；点击「批准」锁定人设进入长剧本编剧，或填写修改意见打回重绘", "Approve character turnaround sheets & scene refs to lock identity, or reject with feedback to revise character design"),
			},
			{
				ID: "n6", Type: "agent", Label: i18n.L("长时长分集剧本编剧", "Duration-Paced Episode Scriptwriter"), Icon: "file-text",
				X: 1370, Y: 220, Provider: prov, Model: model, Effort: effort, SubagentType: "drama-producer",
				Prompt: i18n.L("读取 `drama/bible.md`、已锁定的 `drama/cast_design.json` 以及前集连续性记忆（若存在 `drama/memory.json`），按目标总时长 `{{n1.target_duration}}` 撰写第 {{n1.episode_no}} 集完整竖屏短剧剧本并写入 `drama/ep01_script.md`：\n1. **严格按总时长控节奏与字数**：中文配音语速约 3.8–4.5 字/秒（2 分钟约 450–550 字、3 分钟约 680–820 字），合理预留动作/情绪留白，确保全剧铺满 `{{n1.target_duration}}`；\n2. **连续性优先**：同一场景的戏份尽量集中在连续场次中拍完（减少频繁无意义跳景），每场开头显式标注 `场景ID`、`时间光影`、`出镜角色ID` 与 `服装/道具延续状态`（如「风衣左肩淋湿、右手紧握金属U盘」）；\n3. **强节奏结构**：黄金 3 秒强钩子、每 20–30 秒一次小反转、后半段高潮爆发与集末强卡点；单句台词 ≤22 字并标注说话角色 ID 与情绪。",
					"Read drama/bible.md, locked drama/cast_design.json, and prior drama/memory.json to write a full vertical episode script strictly paced for target_duration={{n1.target_duration}} (approx 4 chars/sec spoken + visual beats) in drama/ep01_script.md. Group continuous action within the same scene_id and explicitly track wardrobe/prop continuity state per scene."),
				Tools: []string{"读文件", "写文件"},
			},
			{
				ID: "n7", Type: "agent", Label: i18n.L("分镜导演与多段时长预算表", "Continuity Storyboard & Clip Budget"), Icon: "film",
				X: 1640, Y: 220, Provider: prov, Model: model, Effort: effort, SubagentType: "plan",
				Prompt: i18n.L("将 `drama/ep01_script.md` 拆解为可直接分段生成并无缝拼接的长视频分镜表，输出标准 JSON 代码块并同步写入 `drama/ep01_storyboard.json`：\n1. **严格总时长与单段时长约束**：\n   - 全部镜头的 `duration_sec` 之和必须贴合目标总时长 `{{n1.target_duration}}`（偏差不超过 ±8%，如 2m=120s 约 16–22 镜，3m=180s 约 24–32 镜）；\n   - **每一镜的 `duration_sec` 必须严格落在 `{{n1.clip_duration_range}}`（绝不超过 15 秒）**；长动作或长对白拆成多个连续子镜头衔接。\n2. **片段连贯性设计（核心）**：\n   - 同一连续场次共用同一个 `scene_group`（如 `sg_01`, `sg_02`）；\n   - 同场次连续动作/对话接续镜头设为 `continuity_mode: \"chain_tail\"`（将自动抽取上一镜真实尾帧作为本镜首帧衔接）与 `transition: \"cut\"`，并填写 `end_frame_prompt` 描述本镜结束时的角色姿态与镜头落点以便下一镜无缝接续；\n   - 同场次正反打切镜设为 `continuity_mode: \"cut_same_scene\"`；跨场景切场设为 `continuity_mode: \"scene_switch\"` 与 `transition: \"fade\"`。\n3. **角色一致性绑定**：每镜必须精确填写 `scene_id`、`character_ids`（引用 `cast_design.json`）、`wardrobe_state`（延续上一镜服装与手持道具状态）、`lighting_anchor`（主光方向/色温），以及 `visual_prompt`（中英结合，强调动作衔接与角色外貌特征）。\nJSON 字段：`title, episode, genre, mood, target_duration_sec, outro_line, shots:[{id, title, scene_id, scene_group, continuity_mode, character_ids, wardrobe_state, lighting_anchor, speaker_id, speaker, emotion, framing, camera_move, duration_sec, visual_prompt, end_frame_prompt, dialogue, sfx_cues, transition}]`。",
					"Break drama/ep01_script.md into a multi-segment continuity storyboard JSON saved to drama/ep01_storyboard.json. Total duration MUST match target_duration={{n1.target_duration}} (+/-8%), and EVERY shot duration_sec MUST fit inside {{n1.clip_duration_range}} (never >15s). Group continuous same-scene shots under the same scene_group with continuity_mode=chain_tail (tail-frame chaining), cut_same_scene, or scene_switch, and include character_ids, wardrobe_state, lighting_anchor, and end_frame_prompt."),
				OutputSchema: []VarField{
					{Name: "title", Type: "string", Description: "短剧剧名"},
					{Name: "episode", Type: "number", Description: "集数"},
					{Name: "target_duration_sec", Type: "number", Description: "目标总时长（秒）"},
					{Name: "shots", Type: "array", Description: "含 scene_group/continuity_mode/duration_sec 的连贯分镜数组"},
				},
				Tools: []string{"读文件", "写文件"},
			},
			// Parallel visual (n8 -> n10) and audio (n9) production tier
			{
				ID: "n8", Type: "tool", Label: i18n.L("连续场景与角色一致性关键帧", "Scene-Chained & Cast-Locked Keyframes"), Icon: "image",
				X: 1930, Y: 110,
				Detail: i18n.L("按场次组生成 9:16 关键帧：绑定锁定定妆三视图 + 场景概念图 + 同场次上一镜关键帧，保证脸部/服装/光影连贯", "Generate 9:16 keyframes grouped by scene_group, binding locked character sheets + scene concept + prior same-scene keyframe for continuity"),
				ToolCfg: &ToolConfig{
					Kind:          "image_gen",
					MediaProvider: "auto",
					MediaMode:     "keyframe",
					Aspect:        "9:16",
					Variants:      1,
					RefImages:     []string{"{{n4.character_refs}}"},
				},
				ForEach: &ForEachConfig{
					Enabled:     true,
					ItemsExpr:   "{{n7.shots}}",
					ItemVar:     "shot",
					Concurrency: 3,
				},
			},
			{
				ID: "n9", Type: "tool", Label: i18n.L("多角色情感配音 + SFX + 字幕", "Multi-Voice TTS, BGM & ASS"), Icon: "headphones",
				X: 1930, Y: 330,
				Detail: i18n.L("按角色锁定声线合成多角色配音、对齐总时长节奏、避开尾帧接续点突兀音效，生成 SRT 与 ASS 花字字幕", "Synthesize per-character TTS voices aligned to episode duration budget, ducked BGM mix, SRT & ASS subtitles"),
				ToolCfg: &ToolConfig{
					Kind:          "tts_audio",
					BGMMood:       "auto",
					SubtitleStyle: "drama_pop",
					ExportSRT:     true,
					ExportASS:     true,
				},
			},
			{
				ID: "n10", Type: "tool", Label: i18n.L("尾帧链式分段视频渲染 (FLF2V/I2V)", "Tail-Chained Multi-Clip Video (FLF2V/I2V)"), Icon: "video",
				X: 2220, Y: 110,
				Detail: i18n.L("按场景分组并行、组内串行：自动抽取上一镜真实尾帧作为下一镜首帧（FLF2V 首尾帧接续），全量透传定妆参考图与服装锚点，生成多段 1–15s 视频", "Parallel across scene groups, sequential within each scene: extracts previous clip tail frame as next clip first frame (FLF2V) with locked character refs for 1-15s clips"),
				ToolCfg: &ToolConfig{
					Kind:          "video_gen",
					MediaProvider: "auto",
					VideoMode:     "flf2v",
					AsyncPollSec:  5,
					FirstFrame:    "{{n8.keyframes}}",
				},
				ForEach: &ForEachConfig{
					Enabled:     true,
					ItemsExpr:   "{{n7.shots}}",
					ItemVar:     "shot",
					Concurrency: 2,
				},
			},
			{
				ID: "n11", Type: "agent", Label: i18n.L("连贯性/角色一致性/时长 QA", "Continuity, Cast & Duration QA"), Icon: "scan-search",
				X: 2500, Y: 220, Provider: prov, Model: model, Effort: "中", SubagentType: "media-qa",
				Prompt: i18n.L("重点审查 4 项核心指标：\n1. **视频连贯性 (`continuity_score`)**：检查同场次相邻片段的尾帧→首帧衔接、镜头运动方向、人物站位与光影色温是否连贯无跳变；\n2. **角色一致性 (`character_consistency_score`)**：核对所有镜头人物五官、发型、固定服装与道具状态是否严格忠于 `drama/cast_design.json`；\n3. **总时长达标度 (`duration_deviation_pct`)**：比对当前所有片段累计时长与目标总时长 `{{n1.target_duration}}` 是否在 ±10% 以内，且无单段超 15s；\n4. **音画字幕同步与合规**：检查对白时长匹配与违禁词。\n输出标准 JSON：`ok`(bool)、`score`(0-100)、`continuity_score`(0-100)、`character_consistency_score`(0-100)、`duration_deviation_pct`(number)、`failed_shot_ids`(需局部返修的镜头 ID 数组，系统将自动级联重绘同场次后续链式镜头)、`failed_shot_count`(int) 与修改建议。",
					"Audit 4 key quality gates: clip-to-clip visual continuity (continuity_score), character face/costume consistency against drama/cast_design.json (character_consistency_score), total duration match vs target_duration={{n1.target_duration}} within +/-10% (duration_deviation_pct), and audio-subtitle sync. Output JSON with ok, score, continuity_score, character_consistency_score, duration_deviation_pct, failed_shot_ids[], failed_shot_count, and notes."),
				OutputSchema: []VarField{
					{Name: "ok", Type: "boolean", Description: "质检是否通过"},
					{Name: "score", Type: "number", Description: "综合评分(0-100)"},
					{Name: "continuity_score", Type: "number", Description: "片段连贯性评分(0-100)"},
					{Name: "character_consistency_score", Type: "number", Description: "角色一致性评分(0-100)"},
					{Name: "duration_deviation_pct", Type: "number", Description: "总时长偏差百分比"},
					{Name: "failed_shot_ids", Type: "array", Description: "需级联局部重绘的镜头 ID 列表"},
					{Name: "failed_shot_count", Type: "number", Description: "不合格镜头数量"},
				},
				Tools: []string{"读文件", "剪辑", "合规"},
			},
			{
				ID: "n12", Type: "cond", Label: i18n.L("一致性质检分流", "QA Consistency Gate"), Icon: "split",
				X: 2770, Y: 220, Expr: "{{n11.ok}} && {{n10.ok}} && {{n9.ok}}",
				Branches: []ConditionBranch{
					{
						ID: "yes", Label: i18n.L("质检通过", "QA Pass"), Logic: "and",
						Conditions: []ConditionRule{
							{LeftVar: "n11.ok", Op: "eq", RightMode: "literal", RightVal: "true"},
							{LeftVar: "n10.ok", Op: "eq", RightMode: "literal", RightVal: "true"},
							{LeftVar: "n9.ok", Op: "eq", RightMode: "literal", RightVal: "true"},
						},
						RawExpr: "{{n11.ok}} && {{n10.ok}} && {{n9.ok}}",
					},
					{ID: "no", Label: i18n.L("局部级联返修", "Cascade Partial Reroll"), IsElse: true},
				},
			},
			{
				ID: "n13", Type: "tool", Label: i18n.L("FFmpeg 时长校准长视频拼接 + 剪映", "FFmpeg Drift-Free Stitch & Jianying"), Icon: "scissors",
				X: 3040, Y: 220,
				Detail: i18n.L("逐段探测并精准对齐目标/配音时长（消除多段累计音画漂移），同场次帧精确无缝拼接、跨场次平滑淡化转场，烧录 ASS 花字并导出剪映草稿", "Probe and align every clip's duration drift-free, stitch chain_tail seamlessly with xfade on scene switches, burn ASS subtitles & export Jianying draft"),
				ToolCfg: &ToolConfig{
					Kind:           "video_edit",
					EditEngine:     "auto",
					EditOp:         "assemble_drama",
					FPS:            24,
					SubtitleStyle:  "drama_pop",
					ExportJianying: true,
				},
			},
			{
				ID: "n14", Type: "human", HumanKind: "video_review", Label: i18n.L("导演人工审片确认", "Director Final Cut Review"), Icon: "user-check",
				X: 3320, Y: 220,
				Detail: i18n.L("预览拼接完成的 2–3 分钟 9:16 长视频成片与剪映草稿，确认总时长、片段连贯性与角色一致性后进入分发", "Preview assembled long-form 9:16 MP4 and Jianying draft to verify duration, continuity, and cast consistency"),
			},
			{
				ID: "n15", Type: "tool", Label: i18n.L("多平台草稿箱分发", "Multi-Platform Draft Publish"), Icon: "send",
				X: 3590, Y: 220,
				Detail: i18n.L("执行广告法与平台合规扫描，打包抖音/快手/红果发布草稿与封面元数据（默认草稿箱防误发）", "Run compliance check and prepare Douyin/Kuaishou/Hongguo draft upload manifest (draft mode by default)"),
				ToolCfg: &ToolConfig{
					Kind:        "platform_publish",
					Platform:    "douyin",
					PublishMode: "draft",
					Title:       "{{n7.title}} 第{{n1.episode_no}}集",
					Tags:        "#AI短剧 #悬疑反转",
				},
			},
			{
				ID: "n16", Type: "output", Label: i18n.L("长视频成片归档与宣发交付", "Final Delivery & Distribution Kit"), Icon: "bell",
				X: 3860, Y: 220,
				Detail: i18n.L("交付定长拼接后的 9:16 完整成片 MP4、角色定妆集、各分段视频/尾帧资产、剪映草稿目录、ASS/SRT 字幕与跨集记忆文件", "Deliver assembled fixed-duration 9:16 MP4, cast turnaround sheets, segment clips & tail frames, Jianying draft directory, ASS/SRT subtitles & episode memory"),
			},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"},
			{From: "n3", To: "n4"},
			{From: "n4", To: "n5"},
			{
				From: "n5", To: "n3", Label: i18n.L("调整人设重绘", "Revise Cast"), Loop: true, MaxIterations: 2,
				LoopCfg: &LoopConfig{
					Enabled:       true,
					Mode:          "while",
					Logic:         "and",
					MaxIterations: 2,
					OnMaxReached:  "continue",
					Conditions: []ConditionRule{
						{LeftVar: "n5.approved", Op: "eq", RightMode: "literal", RightVal: "false"},
					},
					CarryFields: []InputBinding{
						{Name: "feedback", Mode: "ref", Ref: "n5.feedback"},
					},
				},
			},
			{From: "n5", To: "n6", Label: i18n.L("锁定人设", "Cast Locked")},
			{From: "n6", To: "n7"},
			{From: "n7", To: "n8", Label: i18n.L("视觉关键帧", "Keyframes")},
			{From: "n7", To: "n9", Label: i18n.L("多角色配音", "TTS+BGM")},
			{From: "n8", To: "n10", Label: i18n.L("图生视频", "I2V")},
			{From: "n10", To: "n11"},
			{From: "n9", To: "n11"},
			{From: "n11", To: "n12"},
			{From: "n12", To: "n13", Branch: "yes", Label: i18n.L("质检通过", "QA Pass")},
			{
				From: "n12", To: "n8", Branch: "no", Label: i18n.L("局部返修", "Partial Reroll"), Loop: true, MaxIterations: 2,
				LoopCfg: &LoopConfig{
					Enabled:       true,
					Mode:          "while",
					Logic:         "or",
					MaxIterations: 2,
					OnMaxReached:  "continue",
					Conditions: []ConditionRule{
						{LeftVar: "n11.ok", Op: "eq", RightMode: "literal", RightVal: "false"},
						{LeftVar: "n10.ok", Op: "eq", RightMode: "literal", RightVal: "false"},
						{LeftVar: "n9.ok", Op: "eq", RightMode: "literal", RightVal: "false"},
					},
					CarryFields: []InputBinding{
						{Name: "failed_shot_ids", Mode: "ref", Ref: "n11.failed_shot_ids"},
					},
				},
			},
			{From: "n13", To: "n14"},
			{
				From: "n14", To: "n13", Label: i18n.L("重剪精修", "Re-Edit"), Loop: true, MaxIterations: 2,
				LoopCfg: &LoopConfig{
					Enabled:       true,
					Mode:          "while",
					Logic:         "and",
					MaxIterations: 2,
					OnMaxReached:  "continue",
					Conditions: []ConditionRule{
						{LeftVar: "n14.approved", Op: "eq", RightMode: "literal", RightVal: "false"},
					},
					CarryFields: []InputBinding{
						{Name: "feedback", Mode: "ref", Ref: "n14.feedback"},
					},
				},
			},
			{From: "n14", To: "n15", Label: i18n.L("成片通过", "Approved")},
			{From: "n15", To: "n16"},
		},
	}
}

func buildEcomProductResearchWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("自运营电商 · 爆品选品与竞品拆解", "E-Commerce · Product Research & Margin Analysis"),
		Desc:     i18n.L("选品条件输入 → 并行（热销榜采集 + 1688 货源采集）→ 竞品差评拆解与毛利测算 → 合规资质排查 → 输出 Top 选品池报告", "Parallel marketplace trend & 1688 supplier data extraction -> competitor pain-point & unit-economics modeling -> IP/compliance audit -> ranked candidates report"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 3, CostCapUSD: 4.0},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("选品方向与毛利门槛", "Selection Criteria"), Icon: "search",
				X: 40, Y: 180, WaitForInput: true, Detail: i18n.L("设置类目、目标客单价区间、目标平台与最低毛利率要求", "Category, price band, platforms & minimum gross margin"),
				InputSchema: []VarField{
					{Name: "category", Type: "string", Required: true, Default: "居家收纳/桌面好物", Description: "目标细分品类"},
					{Name: "price_band", Type: "string", Default: "39-129元", Description: "目标客单价区间"},
					{Name: "margin_floor_pct", Type: "number", Default: "45", Description: "最低毛利率门槛(%)"},
					{Name: "target_platforms", Type: "string", Default: "douyin_shop,xiaohongshu", Description: "目标销售平台"},
				},
			},
			{
				ID: "n2", Type: "tool", Label: i18n.L("热销榜与评论数据采集", "Scrape Marketplace Trends"), Icon: "globe",
				X: 320, Y: 80, Detail: i18n.L("通过持久化隔离浏览器采集抖音/小红书热销商品、价格带与高赞中差评", "Extract bestseller rankings, pricing tiers & buyer reviews via persistent browser"),
				ToolCfg: &ToolConfig{
					Kind:          "browser",
					Platform:      "douyin_shop",
					BrowserAction: "extract",
					URL:           "https://compass.jinritemai.com",
					Value:         "extract_category_trends",
				},
			},
			{
				ID: "n3", Type: "tool", Label: i18n.L("1688 货源报价与起批量采集", "Scrape 1688 Supplier Quotes"), Icon: "package",
				X: 320, Y: 280, Detail: i18n.L("检索 1688 同款/升级款工厂拿货价、起批量、物流与定制周期", "Extract 1688 factory wholesale pricing, MOQ & lead times"),
				ToolCfg: &ToolConfig{
					Kind:          "browser",
					Platform:      "1688",
					BrowserAction: "extract",
					URL:           "https://s.1688.com",
					Value:         "extract_supplier_quotes",
				},
			},
			{
				ID: "n4", Type: "agent", Label: i18n.L("选品拆解与毛利测算 Agent", "Product & Margin Analyst"), Icon: "bar-chart",
				X: 640, Y: 180, Provider: prov, Model: model, Effort: effort, SubagentType: "ecom-selector",
				Prompt: i18n.L("结合热销榜数据与 1688 货源报价，针对品类 `{{n1.category}}`（客单价 `{{n1.price_band}}`，毛利门槛 ≥{{n1.margin_floor_pct}}%）拆解竞品差评痛点、测算完整单品利润模型（拿货价、佣金、运费、退货率、投流空间），筛选 Top 5 候选爆品并写入 `ecom/product_research.md`。",
					"Analyze trend data and 1688 supplier quotes for {{n1.category}} ({{n1.price_band}}, margin >= {{n1.margin_floor_pct}}%), model unit economics, and write Top 5 candidates to ecom/product_research.md."),
				OutputSchema: []VarField{
					{Name: "top_candidates", Type: "array", Description: "Top 选品候选列表"},
					{Name: "avg_margin_pct", Type: "number", Description: "候选池平均毛利率(%)"},
					{Name: "risk_notes", Type: "string", Description: "核心竞争与履约风险"},
				},
				Tools: []string{"读文件", "写文件", "HTTP"},
			},
			{
				ID: "n5", Type: "agent", Label: i18n.L("侵权资质与广告法预审", "IP & Compliance Pre-Audit"), Icon: "shield-check",
				X: 940, Y: 180, Provider: prov, Model: model, Effort: "中", SubagentType: "compliance-auditor",
				Prompt: i18n.L("审查候选爆品的外观专利/商标侵权风险、类目必备质检/3C资质以及核心卖点文案的广告法合规性，给出可上架结论与避坑清单。",
					"Audit candidate products for IP/patent risks, mandatory category certifications, and ad-law claim safety."),
				Tools: []string{"读文件", "合规"},
			},
			{
				ID: "n6", Type: "output", Label: i18n.L("交付选品决策报告", "Deliver Selection Report"), Icon: "bell",
				X: 1220, Y: 180, Detail: i18n.L("汇总 Top 候选爆品利润表、差异化卖点与合规建议至收件箱", "Deliver Top product matrix, margins & compliance report"),
			},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n1", To: "n3"},
			{From: "n2", To: "n4"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"}, {From: "n5", To: "n6"},
		},
	}
}

func buildEcomListingPublishWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("自运营电商 · 商品视觉/视频制作与多平台上架", "E-Commerce · Listing Assets & Multi-Platform Publish"),
		Desc:     i18n.L("SKU 信息输入 → SEO 标题与口播策划 → 并行（AI 商拍主图 + FFmpeg 带货短视频/剪映草稿）→ 广告法合规审查循环 → 人工价格/文案确认 → 并行同步抖店与小红书草稿箱", "SKU brief -> SEO copy & script -> parallel AI product photography + FFmpeg promo video -> ad-law compliance loop -> human price confirmation -> parallel Douyin Shop & Xiaohongshu draft publishing"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 3, CostCapUSD: 6.0},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("商品 SKU 与定价输入", "Product SKU & Pricing Brief"), Icon: "shopping-bag",
				X: 40, Y: 200, WaitForInput: true, Detail: i18n.L("输入商品名称、规格、拿货成本、目标售价与上架平台", "Product name, specs, unit cost, target price & target stores"),
				InputSchema: []VarField{
					{Name: "product_name", Type: "string", Required: true, Default: "磁吸桌面理线收纳盒（升级防尘版）", Description: "商品名称"},
					{Name: "sku_specs", Type: "string", Default: "奶油白/极夜黑 · 大号双层", Description: "SKU 颜色与规格"},
					{Name: "cost_cny", Type: "number", Default: "18", Description: "单件采购成本(元)"},
					{Name: "target_price_cny", Type: "number", Default: "59", Description: "目标零售价(元)"},
					{Name: "platforms", Type: "string", Default: "douyin_shop,xiaohongshu", Description: "目标上架平台"},
				},
			},
			{
				ID: "n2", Type: "agent", Label: i18n.L("SEO 标题与带货脚本策划", "SEO Copy & Promo Script"), Icon: "file-text",
				X: 300, Y: 200, Provider: prov, Model: model, Effort: effort, SubagentType: "ecom-operator",
				Prompt: i18n.L("为商品 `{{n1.product_name}}`（规格 `{{n1.sku_specs}}`，售价 ¥{{n1.target_price_cny}}）撰写抖店/小红书差异化 SEO 标题、5 大视觉卖点卡与 30 秒带货短视频口播脚本，严格避免广告法极限词（若有合规修改意见 `{{loop.carry.feedback}}` 请立即修订），写入 `ecom/listing_plan.md`。",
					"Draft platform-specific SEO titles, 5 selling-point cards, and a 30s promo video script for {{n1.product_name}} (¥{{n1.target_price_cny}}). Apply any revision feedback {{loop.carry.feedback}}."),
				OutputSchema: []VarField{
					{Name: "seo_title_douyin", Type: "string", Description: "抖店 SEO 商品标题"},
					{Name: "seo_title_xhs", Type: "string", Description: "小红书种草标题"},
					{Name: "selling_points", Type: "array", Description: "核心卖点数组"},
					{Name: "video_script", Type: "string", Description: "30 秒带货口播脚本"},
				},
				Tools: []string{"读文件", "写文件", "合规"},
			},
			{
				ID: "n3", Type: "tool", Label: i18n.L("AI 商拍主图与详情图生成", "AI Product Photography"), Icon: "camera",
				X: 590, Y: 90, Detail: i18n.L("生成 1:1 电商白底/场景主图与卖点对比图", "Generate 1:1 studio & lifestyle product hero images"),
				ToolCfg: &ToolConfig{
					Kind:          "image_gen",
					MediaProvider: "auto",
					MediaMode:     "product_photo",
					Aspect:        "1:1",
					Variants:      3,
					Prompt:        "{{n1.product_name}} {{n1.sku_specs}} studio commercial product photography, clean lighting",
				},
			},
			{
				ID: "n4", Type: "tool", Label: i18n.L("带货短视频剪辑 + 剪映草稿", "Promo Video Edit & Jianying"), Icon: "scissors",
				X: 590, Y: 310, Detail: i18n.L("使用 FFmpeg 自动剪辑 9:16 带货短视频、添加促销花字字幕并导出剪映草稿", "Assemble 9:16 promo video with FFmpeg, add promo subtitles & export Jianying draft"),
				ToolCfg: &ToolConfig{
					Kind:           "video_edit",
					EditEngine:     "auto",
					EditOp:         "ecommerce_promo",
					FPS:            30,
					SubtitleStyle:  "ecommerce_bold",
					ExportJianying: true,
				},
			},
			{
				ID: "n5", Type: "agent", Label: i18n.L("广告法违禁词与规范审查", "Ad-Law Compliance Audit"), Icon: "shield-check",
				X: 890, Y: 200, Provider: prov, Model: model, Effort: "中", SubagentType: "compliance-auditor",
				Prompt: i18n.L("调用 `check_ad_compliance` 对所有商品标题、卖点文案与带货口播执行广告法极限词和医疗功效词扫描，输出 JSON：`ok`(bool)、`hits`(命中词数组)、`feedback`(整改建议)。",
					"Run check_ad_compliance on all titles, selling points, and voiceover scripts. Output JSON with ok, hits, and feedback."),
				OutputSchema: []VarField{
					{Name: "ok", Type: "boolean", Description: "合规审查是否通过"},
					{Name: "hits", Type: "array", Description: "命中违禁词列表"},
					{Name: "feedback", Type: "string", Description: "修改建议"},
				},
				Tools: []string{"读文件", "合规"},
			},
			{
				ID: "n6", Type: "cond", Label: i18n.L("合规审查是否通过", "Compliance Passed?"), Icon: "split",
				X: 1170, Y: 200, Expr: "{{n5.ok}} == true",
				Branches: []ConditionBranch{
					{
						ID: "yes", Label: i18n.L("合规放行", "Compliant"), Logic: "and",
						Conditions: []ConditionRule{{LeftVar: "n5.ok", Op: "eq", RightMode: "literal", RightVal: "true"}},
						RawExpr:    "{{n5.ok}} == true",
					},
					{ID: "no", Label: i18n.L("打回重写", "Rewrite Copy"), IsElse: true},
				},
			},
			{
				ID: "n7", Type: "human", HumanKind: "price_confirm", Label: i18n.L("人工确认价格、主图与上架文案", "Confirm Price & Listing Assets"), Icon: "user-check",
				X: 1450, Y: 200, Detail: i18n.L("核对零售价 ¥{{n1.target_price_cny}}、毛利安全边际、主图与带货视频，批准后推送各平台草稿箱", "Confirm retail price, margin, hero photos & promo video before syncing to store drafts"),
			},
			{
				ID: "n8", Type: "tool", Label: i18n.L("同步抖店商品与视频草稿", "Sync Douyin Shop Draft"), Icon: "send",
				X: 1750, Y: 100, Detail: i18n.L("将商品主图、SEO 标题、SKU 价格与带货短视频同步至抖店草稿箱", "Sync SKU listing & promo clip to Douyin Shop draft box"),
				ToolCfg: &ToolConfig{
					Kind:        "platform_publish",
					Platform:    "doudian",
					PublishMode: "draft",
					Title:       "{{n2.seo_title_douyin}}",
					Tags:        "#好物推荐 #桌面收纳",
				},
			},
			{
				ID: "n9", Type: "tool", Label: i18n.L("同步小红书店铺与笔记草稿", "Sync Xiaohongshu Draft"), Icon: "send",
				X: 1750, Y: 300, Detail: i18n.L("同步商品草稿与种草图文/视频草稿至小红书专业号", "Sync SKU & seeding post draft to Xiaohongshu"),
				ToolCfg: &ToolConfig{
					Kind:        "platform_publish",
					Platform:    "xiaohongshu",
					PublishMode: "draft",
					Title:       "{{n2.seo_title_xhs}}",
					Tags:        "#小红书种草 #好物分享",
				},
			},
			{
				ID: "n10", Type: "output", Label: i18n.L("多平台商品上架归档", "Listing Delivery Summary"), Icon: "bell",
				X: 2050, Y: 200, Detail: i18n.L("汇总商拍图、带货视频、剪映草稿与多平台草稿回执", "Summarize product assets, promo video & multi-platform draft receipts"),
			},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3", Label: i18n.L("商拍主图", "Photos")},
			{From: "n2", To: "n4", Label: i18n.L("带货视频", "Video")},
			{From: "n3", To: "n5"}, {From: "n4", To: "n5"},
			{From: "n5", To: "n6"},
			{From: "n6", To: "n7", Branch: "yes", Label: i18n.L("合规通过", "Pass")},
			{
				From: "n6", To: "n2", Branch: "no", Label: i18n.L("整改文案", "Fix Copy"), Loop: true, MaxIterations: 2,
				LoopCfg: &LoopConfig{
					Enabled: true, Mode: "while", Logic: "and", MaxIterations: 2, OnMaxReached: "continue",
					Conditions: []ConditionRule{{LeftVar: "n5.ok", Op: "eq", RightMode: "literal", RightVal: "false"}},
					CarryFields: []InputBinding{{Name: "feedback", Mode: "ref", Ref: "n5.feedback"}},
				},
			},
			{
				From: "n7", To: "n2", Label: i18n.L("人工打回调整", "Revise Listing"), Loop: true, MaxIterations: 2,
				LoopCfg: &LoopConfig{
					Enabled: true, Mode: "while", Logic: "and", MaxIterations: 2, OnMaxReached: "continue",
					Conditions: []ConditionRule{{LeftVar: "n7.approved", Op: "eq", RightMode: "literal", RightVal: "false"}},
					CarryFields: []InputBinding{{Name: "feedback", Mode: "ref", Ref: "n7.feedback"}},
				},
			},
			{From: "n7", To: "n8", Label: i18n.L("抖店", "Douyin")},
			{From: "n7", To: "n9", Label: i18n.L("小红书", "XHS")},
			{From: "n8", To: "n10"}, {From: "n9", To: "n10"},
		},
	}
}

func buildEcomPriceInventoryGuardWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("自运营电商 · 多店价格库存与竞品定时巡检", "E-Commerce · Price, Inventory & Competitor Guard"),
		Desc:     i18n.L("每 2 小时巡检 → 并行采集自营库存与竞品实时到手价 → 测算补货与调价方案 → 价格风控人工审批 → 隔离浏览器执行调价/预警 → 异常收件箱告警", "Every-2h parallel inventory & competitor price crawl -> restock & pricing calc -> mandatory price-drop guardrail approval -> isolated browser execution -> alert digest"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 2, CostCapUSD: 3.0},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("每 2 小时定时巡检", "Scheduled 2h Guard"), Icon: "calendar-clock",
				X: 40, Y: 180, Detail: "0 */2 * * *",
				InputSchema: []VarField{
					{Name: "min_stock_threshold", Type: "number", Default: "30", Description: "触发补货/限购预警的最低库存阈值"},
					{Name: "max_price_drop_pct", Type: "number", Default: "10", Description: "自动调价降幅红线(%)，超限必须人工审批"},
				},
			},
			{
				ID: "n2", Type: "tool", Label: i18n.L("自营店铺库存与售价巡检", "Check Own Store Stock & Prices"), Icon: "globe",
				X: 320, Y: 80, Detail: i18n.L("在独立持久化账号浏览器中读取自营店各 SKU 库存、活动价与满减状态", "Read own store SKU inventory & promo prices in isolated browser profile"),
				ToolCfg: &ToolConfig{
					Kind:          "browser",
					Platform:      "doudian",
					BrowserAction: "extract",
					URL:           "https://fxg.jinritemai.com",
					Value:         "extract_own_inventory_and_prices",
				},
			},
			{
				ID: "n3", Type: "tool", Label: i18n.L("核心竞品实时到手价巡检", "Check Competitor Live Prices"), Icon: "globe",
				X: 320, Y: 280, Detail: i18n.L("采集竞品券后价、直播间福利价与断码缺货情况", "Crawl competitor net promo prices and stock availability"),
				ToolCfg: &ToolConfig{
					Kind:          "browser",
					Platform:      "taobao",
					BrowserAction: "extract",
					URL:           "https://s.taobao.com",
					Value:         "extract_competitor_prices",
				},
			},
			{
				ID: "n4", Type: "agent", Label: i18n.L("补货与调价策略测算 Agent", "Pricing & Restock Strategist"), Icon: "bar-chart",
				X: 640, Y: 180, Provider: prov, Model: model, Effort: effort, SubagentType: "ecom-operator",
				Prompt: i18n.L("比对自营库存与竞品到手价，识别库存低于 {{n1.min_stock_threshold}} 件的断货风险 SKU 及显著价差 SKU，给出安全补货与调价方案（严守单次降价 ≤ {{n1.max_price_drop_pct}}% 红线与毛利底线）。",
					"Compare own inventory & competitor prices, flag SKUs below {{n1.min_stock_threshold}} units, and propose margin-safe price adjustments respecting the {{n1.max_price_drop_pct}}% drop cap."),
				OutputSchema: []VarField{
					{Name: "restock_alerts", Type: "array", Description: "低库存预警列表"},
					{Name: "price_actions", Type: "array", Description: "建议调价清单"},
					{Name: "max_drop_pct", Type: "number", Description: "本次最大降价幅度(%)"},
				},
				Tools: []string{"读文件", "写文件"},
			},
			{
				ID: "n5", Type: "human", HumanKind: "price_confirm", Label: i18n.L("价格与锁库风控人工审批", "Price & Stock Guardrail Approval"), Icon: "user-check",
				X: 940, Y: 180, Detail: i18n.L("确认调价幅度、毛利影响与低库存限购操作后放行（如遇登录/验证码将切换人工接管）", "Review price changes and stock locks before browser execution"),
			},
			{
				ID: "n6", Type: "tool", Label: i18n.L("隔离浏览器执行调价/限购", "Apply Approved Store Changes"), Icon: "mouse-pointer-click",
				X: 1230, Y: 180, Detail: i18n.L("在对应店铺隔离 Profile 中提交已审批的改价与低库存预警标记", "Submit approved price/inventory updates inside isolated store profile"),
				ToolCfg: &ToolConfig{
					Kind:          "browser",
					Platform:      "doudian",
					BrowserAction: "click",
					URL:           "https://fxg.jinritemai.com",
					Value:         "apply_price_and_stock_updates",
				},
			},
			{
				ID: "n7", Type: "output", Label: i18n.L("巡检日报与异常收件箱告警", "Inventory & Price Digest"), Icon: "bell",
				X: 1520, Y: 180, Detail: i18n.L("归档本轮库存、竞品价差与调价回执至自动化收件箱", "Deliver price/inventory audit digest to Inbox"),
			},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n1", To: "n3"},
			{From: "n2", To: "n4"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"}, {From: "n5", To: "n6"}, {From: "n6", To: "n7"},
		},
	}
}

func buildEcomAdsROIOptimizerWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("自运营电商 · 投流 ROI 复盘与素材自动裂变", "E-Commerce · Ad ROI Audit & Creative Remix"),
		Desc:     i18n.L("每日复盘 → 拉取千川/聚光投流报表 → ROI 归因识别衰退计划 → 重写高转化前 3 秒钩子脚本 → FFmpeg 裂变混剪 → 合规检查循环 → 预算风控审批 → 交付投放", "Daily ad metrics pull -> ROI attribution -> winning-hook script remix -> FFmpeg A/B cuts -> compliance check loop -> budget guardrail approval -> delivery"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 2, CostCapUSD: 5.0},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("每日投流复盘定时触发", "Daily Ad ROI Trigger"), Icon: "calendar-clock",
				X: 40, Y: 180, Detail: "0 10 * * *",
				InputSchema: []VarField{
					{Name: "ad_platform", Type: "string", Default: "qianchuan", Description: "投流平台(qianchuan/juguang/alimama)"},
					{Name: "target_roi", Type: "number", Default: "2.8", Description: "保本/目标 ROI 阈值"},
					{Name: "daily_budget_cap_cny", Type: "number", Default: "500", Description: "单日预算风控审批阈值(元)"},
				},
			},
			{
				ID: "n2", Type: "tool", Label: i18n.L("拉取千川/聚光昨日投放数据", "Fetch Ad Platform Metrics"), Icon: "globe",
				X: 300, Y: 180, Detail: i18n.L("采集昨日各计划消耗、曝光、点击率(CTR)、完播率与直接成交 ROI", "Extract yesterday spend, CTR, hold-rate & direct ROAS/ROI"),
				ToolCfg: &ToolConfig{
					Kind:          "browser",
					Platform:      "qianchuan",
					BrowserAction: "extract",
					URL:           "https://qianchuan.jinritemai.com",
					Value:         "extract_daily_ad_roi_report",
				},
			},
			{
				ID: "n3", Type: "agent", Label: i18n.L("ROI 归因与衰退素材诊断", "ROI Attribution Analyst"), Icon: "trending-up",
				X: 570, Y: 180, Provider: prov, Model: model, Effort: effort, SubagentType: "ecom-operator",
				Prompt: i18n.L("对照目标 ROI {{n1.target_roi}} 复盘昨日投流数据，列出需止损的衰退计划、高转化爆款前 3 秒钩子特征，以及预算再分配建议（单日调整超过 ¥{{n1.daily_budget_cap_cny}} 必须标记需人工审批）。",
					"Audit ad ROI against target {{n1.target_roi}}, list decaying plans to pause, extract winning 3s hooks, and propose budget reallocations."),
				OutputSchema: []VarField{
					{Name: "low_roi_plans", Type: "array", Description: "低于目标 ROI 的衰退计划"},
					{Name: "winning_hooks", Type: "array", Description: "高转化前 3 秒钩子模式"},
					{Name: "budget_adjustment_cny", Type: "number", Description: "建议调整日预算金额(元)"},
				},
				Tools: []string{"读文件", "写文件"},
			},
			{
				ID: "n4", Type: "agent", Label: i18n.L("高转化钩子裂变脚本", "Remix Hook Scriptwriter"), Icon: "sparkles",
				X: 840, Y: 180, Provider: prov, Model: model, Effort: "中", SubagentType: "video-editor",
				Prompt: i18n.L("基于高转化特征 `{{n3.winning_hooks}}` 撰写 3 组不同前 3 秒开头的带货裂变短视频脚本与促销花字文案，避开广告法极限词。",
					"Write 3 A/B promo video hook variants from {{n3.winning_hooks}} with compliant promo captions."),
				Tools: []string{"读文件", "写文件", "合规"},
			},
			{
				ID: "n5", Type: "tool", Label: i18n.L("FFmpeg 裂变混剪与去重", "FFmpeg A/B Creative Remix"), Icon: "scissors",
				X: 1110, Y: 180, Detail: i18n.L("基于爆款中后段自动替换前 3 秒开场、叠加花字与轻量防重滤镜生成 A/B 测试素材", "Splice new 3s hooks with FFmpeg, apply promo subtitles & light anti-dup grading"),
				ToolCfg: &ToolConfig{
					Kind:          "video_edit",
					EditEngine:    "auto",
					EditOp:        "ecommerce_promo",
					FPS:           30,
					SubtitleStyle: "ecommerce_bold",
					AntiDup:       true,
				},
			},
			{
				ID: "n6", Type: "cond", Label: i18n.L("素材剪辑与合规就绪?", "Remix Ready & Compliant?"), Icon: "split",
				X: 1380, Y: 180, Expr: "{{n5.ok}} == true",
				Branches: []ConditionBranch{
					{
						ID: "yes", Label: i18n.L("就绪审批", "Ready"), Logic: "and",
						Conditions: []ConditionRule{{LeftVar: "n5.ok", Op: "eq", RightMode: "literal", RightVal: "true"}},
						RawExpr:    "{{n5.ok}} == true",
					},
					{ID: "no", Label: i18n.L("重试脚本与剪辑", "Retry Remix"), IsElse: true},
				},
			},
			{
				ID: "n7", Type: "human", HumanKind: "price_confirm", Label: i18n.L("投放预算与素材替换审批", "Ad Budget & Creative Approval"), Icon: "user-check",
				X: 1650, Y: 180, Detail: i18n.L("确认暂停计划清单、日预算调整幅度及 3 组新裂变素材后放行上线", "Approve plan pauses, budget changes (>¥500/day guardrail), and A/B remix creatives"),
			},
			{
				ID: "n8", Type: "output", Label: i18n.L("投流复盘与素材替换交付", "Ad Optimization Digest"), Icon: "bell",
				X: 1920, Y: 180, Detail: i18n.L("输出昨日 ROI 复盘报告、止损清单与新 A/B 素材包路径", "Deliver ROI audit report and new A/B creative bundle"),
			},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"}, {From: "n5", To: "n6"},
			{From: "n6", To: "n7", Branch: "yes", Label: i18n.L("通过", "Pass")},
			{
				From: "n6", To: "n4", Branch: "no", Label: i18n.L("重试素材", "Retry"), Loop: true, MaxIterations: 2,
				LoopCfg: &LoopConfig{
					Enabled: true, Mode: "while", Logic: "and", MaxIterations: 2, OnMaxReached: "continue",
					Conditions: []ConditionRule{{LeftVar: "n5.ok", Op: "eq", RightMode: "literal", RightVal: "false"}},
				},
			},
			{From: "n7", To: "n8"},
		},
	}
}

func buildEcomCSAftersalesWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("自运营电商 · 智能客服与差评售后处置", "E-Commerce · Smart Support & After-Sales Triage"),
		Desc:     i18n.L("工单触发 → 采集待处理售后与中差评 → 情绪分级、合规安抚话术与退款风控评估 → 大额退款(>¥50)/高风险人工复核 → 回填审批回复 → 售后日报", "Fetch pending tickets & negative reviews -> triage, compliant reply drafting & refund risk scoring -> mandatory human gate (>¥50 refund) -> submit approved responses -> CS digest"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 2, CostCapUSD: 2.5},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("售后与差评定时巡检", "Support & Review Trigger"), Icon: "headphones",
				X: 40, Y: 160, Detail: "*/30 * * * *",
				InputSchema: []VarField{
					{Name: "platform", Type: "string", Default: "douyin_shop", Description: "目标电商平台"},
					{Name: "auto_refund_limit_cny", Type: "number", Default: "50", Description: "小额快速售后上限(元)，超限必须人工审批"},
				},
			},
			{
				ID: "n2", Type: "tool", Label: i18n.L("采集待处理售后与中差评", "Fetch Pending Tickets & Reviews"), Icon: "globe",
				X: 310, Y: 160, Detail: i18n.L("在隔离店铺浏览器中读取最新退款申请、物流催单与中差评内容", "Extract open refund requests, shipping queries & negative reviews via isolated browser"),
				ToolCfg: &ToolConfig{
					Kind:          "browser",
					Platform:      "doudian",
					BrowserAction: "extract",
					URL:           "https://fxg.jinritemai.com",
					Value:         "extract_aftersales_tickets",
				},
			},
			{
				ID: "n3", Type: "agent", Label: i18n.L("工单分级与合规话术拟定", "Ticket Triage & Reply Drafter"), Icon: "bot",
				X: 590, Y: 160, Provider: prov, Model: model, Effort: effort, SubagentType: "ecom-operator",
				Prompt: i18n.L("对售后工单与中差评按紧急程度和退款金额分类，生成真诚、符合平台规范且不承诺违规私下返现的安抚回复；明确标出退款超过 ¥{{n1.auto_refund_limit_cny}} 或涉及质量/投诉升级的工单交由人工审批。",
					"Classify tickets & reviews, draft empathetic platform-compliant replies without off-platform rebate promises, and flag refunds > ¥{{n1.auto_refund_limit_cny}} for human sign-off."),
				OutputSchema: []VarField{
					{Name: "ticket_count", Type: "number", Description: "待处理工单数"},
					{Name: "high_risk_count", Type: "number", Description: "需人工介入的高风险工单数"},
					{Name: "max_refund_cny", Type: "number", Description: "最高单笔退款申请金额(元)"},
					{Name: "suggested_replies", Type: "array", Description: "建议回复清单"},
				},
				Tools: []string{"读文件", "写文件", "合规"},
			},
			{
				ID: "n4", Type: "human", HumanKind: "approve", Label: i18n.L("大额退款与高风险差评复核", "Refund & Escalation Approval"), Icon: "user-check",
				X: 880, Y: 160, Detail: i18n.L("复核超过 ¥{{n1.auto_refund_limit_cny}} 的退款请求及中差评公关回复，批准后执行回填", "Approve refunds > ¥{{n1.auto_refund_limit_cny}} and sensitive review replies before sending"),
			},
			{
				ID: "n5", Type: "tool", Label: i18n.L("回填已审批客服与售后回复", "Submit Approved Replies"), Icon: "send",
				X: 1170, Y: 160, Detail: i18n.L("仅提交已通过合规与人工复核的客服/差评回复", "Submit only approved customer replies via isolated store browser"),
				ToolCfg: &ToolConfig{
					Kind:          "browser",
					Platform:      "doudian",
					BrowserAction: "fill",
					URL:           "https://fxg.jinritemai.com",
					Value:         "submit_approved_cs_replies",
				},
			},
			{
				ID: "n6", Type: "output", Label: i18n.L("客服与售后处置日报", "After-Sales Digest"), Icon: "bell",
				X: 1450, Y: 160, Detail: i18n.L("汇总本轮售后解决率、高频差评原因与产品改进建议至收件箱", "Deliver after-sales digest & top defect insights to Inbox"),
			},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"}, {From: "n5", To: "n6"},
		},
	}
}

func buildContentRepurposeWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("爆款内容多平台改编分发", "Multi-Platform Content Repurposing"),
		Desc:     i18n.L("输入核心主题 → 拆解选题提纲 → 并行生成公众号长文、小红书图文、短视频口播 → 合规与事实核查循环 → 人工定稿归档", "Split one topic into parallel long-form, social carousel, and short video scripts with automated compliance checking"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 3, CostCapUSD: 3.0},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("选题与素材输入", "Topic & Source"), Icon: "hand", X: 40, Y: 180, WaitForInput: true,
				Detail: i18n.L("输入文章链接、产品发布要点或热点关键词", "Paste URL, release notes, or topic brief"),
				InputSchema: []VarField{
					{Name: "topic", Type: "string", Required: true, Description: "文章链接、产品发布要点或核心选题"},
				},
			},
			{ID: "n2", Type: "agent", Label: i18n.L("选题拆解与提纲", "Angle & Outline Agent"), Icon: "map", X: 300, Y: 180, Provider: prov, Model: model, Effort: effort, SubagentType: "plan", Prompt: i18n.L("围绕选题 `{{n1.topic}}` 提炼核心洞察、受众痛点、金句与 3 个爆款切入角度，输出结构化内容提纲。", "Extract key insights, audience pain points, hooks, and structured content outline for {{n1.topic}}."), Tools: []string{"读文件", "写文件"}},
			{ID: "n3", Type: "agent", Label: i18n.L("公众号深度长文", "Long-Form Article"), Icon: "file-text", X: 580, Y: 50, Provider: prov, Model: model, Effort: effort, SubagentType: "general", Prompt: i18n.L("根据提纲撰写 1800–2500 字深度长文，包含案例、对比表与行动建议。", "Write an 1800-2500 word deep-dive article with examples and takeaways."), Tools: []string{"写文件"}},
			{ID: "n4", Type: "agent", Label: i18n.L("小红书图文脚本", "Social Carousel Script"), Icon: "sparkles", X: 580, Y: 180, Provider: prov, Model: model, Effort: "中", SubagentType: "general", Prompt: i18n.L("改编为 6–8 页图文卡片文案（封面大字标题 + 每页要点 + 互动结尾与标签）。", "Adapt into a 6-8 slide social carousel with punchy cover title and hashtags."), Tools: []string{"写文件"}},
			{ID: "n5", Type: "agent", Label: i18n.L("60s 短视频口播稿", "60s Video Voiceover"), Icon: "film", X: 580, Y: 310, Provider: prov, Model: model, Effort: "中", SubagentType: "general", Prompt: i18n.L("改编为 60 秒节奏紧凑的口播脚本，标注停顿、重音与画面 B-roll 提示。", "Adapt into a 60s tight voiceover script with pacing and B-roll cues."), Tools: []string{"写文件"}},
			{ID: "n6", Type: "cond", Label: i18n.L("事实与违禁词核查", "Fact & Compliance Gate"), Icon: "split", X: 870, Y: 180, Expr: "{{n3.ok}} && {{n4.ok}} && {{n5.ok}}"},
			{ID: "n7", Type: "human", Label: i18n.L("人工定稿确认", "Editor Sign-Off"), Icon: "user-check", X: 1140, Y: 180, Detail: i18n.L("复核多平台口吻一致性与配图要求", "Confirm tone across platforms before export")},
			{ID: "n8", Type: "output", Label: i18n.L("多平台物料归档", "Export Content Pack"), Icon: "bell", X: 1410, Y: 180, Detail: i18n.L("打包全部文稿并推送完成通知", "Bundle all drafts and notify inbox")},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"}, {From: "n2", To: "n4"}, {From: "n2", To: "n5"},
			{From: "n3", To: "n6"}, {From: "n4", To: "n6"}, {From: "n5", To: "n6"},
			{From: "n6", To: "n7", Branch: "yes", Label: i18n.L("合规通过", "Pass")},
			{From: "n6", To: "n2", Branch: "no", Label: i18n.L("调整返修", "Revise"), Loop: true, MaxIterations: 2},
			{From: "n7", To: "n8"},
		},
	}
}

func buildFeatureDeliveryWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("需求到代码全自动交付", "Spec-to-PR Autonomous Delivery"),
		Desc:     i18n.L("需求触发 → 架构规划子代理 → 人工确认 → 编码子代理实现 → 并行单测与代码审查 → 失败回流修复 → 创建 PR", "Autonomous feature pipeline with planning subagent, human sign-off, coding, parallel test/review, and auto-fix loop"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 2, CostCapUSD: 5.0},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("需求 / Issue 输入", "Feature Spec Input"), Icon: "hand", X: 40, Y: 170, WaitForInput: true,
				Detail: i18n.L("输入功能需求或 Issue 链接", "Paste feature spec or issue URL"),
				InputSchema: []VarField{
					{Name: "requirement", Type: "string", Required: true, Description: "功能需求描述或 Issue 链接"},
				},
			},
			{ID: "n2", Type: "agent", Label: i18n.L("架构规划子代理", "Plan Subagent"), Icon: "map", X: 300, Y: 170, Provider: prov, Model: model, Effort: effort, SubagentType: "plan", Prompt: i18n.L("围绕需求 `{{n1.requirement}}` 梳理相关模块与接口依赖，输出最小化分步修改方案、改动文件清单与测试计划。", "Inspect modules for {{n1.requirement}} and produce a minimal step-by-step plan with files and test plan."), Tools: []string{"读文件", "搜索"}},
			{ID: "n3", Type: "human", Label: i18n.L("人工方案确认", "Approve Plan"), Icon: "user-check", X: 560, Y: 170, Detail: i18n.L("确认架构设计后开始修改代码", "Review plan before code edits")},
			{ID: "n4", Type: "agent", Label: i18n.L("编码实现子代理", "Coding Subagent"), Icon: "bot", X: 820, Y: 170, Provider: prov, Model: model, Effort: effort, SubagentType: "general", Prompt: i18n.L("严格按已确认方案实现功能并补充单元测试，遵循项目编码规范。", "Implement the approved plan cleanly and add unit tests following repo conventions."), Tools: []string{"读文件", "写文件", "Shell"}},
			{ID: "n5", Type: "tool", Label: i18n.L("运行测试套件", "Run Test Suite"), Icon: "square-terminal", X: 1090, Y: 90, Detail: "go test ./..."},
			{ID: "n6", Type: "agent", Label: i18n.L("代码安全审查子代理", "Review Subagent"), Icon: "scan-search", X: 1090, Y: 250, Provider: prov, Model: model, Effort: effort, SubagentType: "review", Prompt: i18n.L("审查本次改动 Diff，排查边界条件、并发竞争、安全漏洞与测试覆盖缺口。", "Review all diffs for edge cases, race conditions, security flaws, and missing tests."), Tools: []string{"读文件", "Git"}},
			{ID: "n7", Type: "cond", Label: i18n.L("测试与审查均通过?", "Tests & Review OK?"), Icon: "split", X: 1370, Y: 170, Expr: "{{n5.exitCode}} == 0 && {{n6.ok}}"},
			{ID: "n8", Type: "output", Label: i18n.L("创建 Pull Request", "Open Pull Request"), Icon: "git-pull-request-arrow", X: 1640, Y: 170, Detail: i18n.L("汇总变更说明与测试结果自动创建 PR", "Create PR with diff summary and test output")},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"}, {From: "n4", To: "n6"},
			{From: "n5", To: "n7"}, {From: "n6", To: "n7"},
			{From: "n7", To: "n8", Branch: "yes", Label: i18n.L("通过", "Pass")},
			{From: "n7", To: "n4", Branch: "no", Label: i18n.L("自动修复", "Auto-Fix"), Loop: true, MaxIterations: 2},
		},
	}
}

func buildPRReviewWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("PR 自动审查与测试", "PR Review & Test Pipeline"),
		Desc:     i18n.L("拉取 PR 改动 → 审查子代理分析 → 运行测试 → 条件判定与自动重试 → 通知结果", "Review PR changes, run unit tests, evaluate pass/fail with bounded retry loop, and notify"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 2, CostCapUSD: 2.0},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: i18n.L("Git / PR 事件", "Git / PR Trigger"), Icon: "git-pull-request", X: 40, Y: 140, Detail: "pull_request.opened"},
			{ID: "n2", Type: "agent", Label: i18n.L("审查子代理", "Review Subagent"), Icon: "scan-search", X: 310, Y: 140, Provider: prov, Model: model, Effort: effort, SubagentType: "review", Prompt: i18n.L("审查当前 PR 改动，检查边界条件、性能回归与潜在缺陷", "Review current PR changes for edge cases, perf regressions, and bugs"), Tools: []string{"读文件", "Git", "搜索"}},
			{ID: "n3", Type: "tool", Label: i18n.L("运行测试", "Run Tests"), Icon: "square-terminal", X: 580, Y: 140, Detail: "go test ./..."},
			{ID: "n4", Type: "cond", Label: i18n.L("测试是否通过", "Tests Passed?"), Icon: "split", X: 850, Y: 140, Expr: "{{n3.exitCode}} == 0"},
			{ID: "n5", Type: "output", Label: i18n.L("发送通知", "Notify Result"), Icon: "bell", X: 1120, Y: 80, Detail: i18n.L("审查与测试全部通过，可以合并", "Review and tests passed; ready to merge")},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5", Branch: "yes", Label: i18n.L("通过", "Pass")},
			{From: "n4", To: "n2", Branch: "no", Label: i18n.L("重试修复", "Retry Fix"), Loop: true, MaxIterations: 2},
		},
	}
}

func buildIncidentTriageWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("线上故障自动排查与定位", "Incident Triage & Root Cause"),
		Desc:     i18n.L("告警触发 → 并行采集（SSH 日志 / SQL 诊断 / Git 变更）→ 根因分析子代理 → 人工审批处置 → 值班通知", "Parallel log, DB, and recent Git collection into root-cause synthesis with human-approved remediation"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 3, CostCapUSD: 3.0},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: i18n.L("告警 Webhook 触发", "Alert Webhook"), Icon: "webhook", X: 40, Y: 180, Detail: "POST /hooks/alertmanager"},
			{ID: "n2", Type: "tool", Label: i18n.L("SSH 采集错误日志", "SSH Error Logs"), Icon: "server", X: 320, Y: 50, Detail: "tail -n 200 /var/log/app/error.log"},
			{ID: "n3", Type: "tool", Label: i18n.L("数据库慢查诊断", "Read-Only DB Check"), Icon: "database", X: 320, Y: 180, Detail: "SELECT pid, state, wait_event, query FROM pg_stat_activity WHERE state != 'idle' LIMIT 20;", ToolCfg: &ToolConfig{Kind: "sql", DBSourceID: "orders-prod-ro", SQL: "SELECT pid, state, wait_event, query FROM pg_stat_activity WHERE state != 'idle' LIMIT 20;"}},
			{ID: "n4", Type: "agent", Label: i18n.L("近期变更探索子代理", "Recent Diff Explore"), Icon: "search", X: 320, Y: 310, Provider: prov, Model: model, Effort: "中", SubagentType: "explore", Prompt: i18n.L("排查最近 24 小时 Git 提交与配置变更，识别可能引入故障的改动。", "Inspect commits and config changes from the past 24h for likely regressions."), Tools: []string{"Git", "读文件"}},
			{ID: "n5", Type: "agent", Label: i18n.L("根因分析与方案 Agent", "RCA & Mitigation Agent"), Icon: "activity", X: 620, Y: 180, Provider: prov, Model: model, Effort: effort, SubagentType: "plan", Prompt: i18n.L("综合三路采集结果定位根因、评估影响面，给出回滚或热修具体命令步骤。", "Synthesize logs, DB state, and recent diffs into root cause, blast radius, and rollback/hotfix plan."), Tools: []string{"读文件"}},
			{ID: "n6", Type: "human", Label: i18n.L("值班人工审批处置", "On-Call Approval"), Icon: "user-check", X: 900, Y: 180, Detail: i18n.L("确认止损与回滚方案后放行通知", "Approve remediation before notifying team")},
			{ID: "n7", Type: "output", Label: i18n.L("值班收件箱通知", "On-Call Inbox Alert"), Icon: "bell", X: 1180, Y: 180, Detail: i18n.L("推送根因报告与止损步骤至收件箱", "Deliver RCA report and mitigation runbook")},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n1", To: "n3"}, {From: "n1", To: "n4"},
			{From: "n2", To: "n5"}, {From: "n3", To: "n5"}, {From: "n4", To: "n5"},
			{From: "n5", To: "n6"}, {From: "n6", To: "n7"},
		},
	}
}

func buildScheduledAuditWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("定时巡检报告", "Scheduled Audit Report"),
		Desc:     i18n.L("按 Cron 定时触发 → 巡检子代理扫描代码/依赖风险 → 生成汇总报告发送至收件箱", "Scheduled trigger -> scan code & dependency risks -> send summary to Inbox"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 2, CostCapUSD: 1.5},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: i18n.L("定时触发", "Cron Trigger"), Icon: "calendar-clock", X: 40, Y: 140, Detail: "0 9 * * 1-5"},
			{ID: "n2", Type: "agent", Label: i18n.L("巡检子代理", "Audit Subagent"), Icon: "bot", X: 320, Y: 140, Provider: prov, Model: model, Effort: effort, SubagentType: "review", Prompt: i18n.L("检查仓库最近提交、依赖安全漏洞与测试状态，输出精炼巡检摘要", "Inspect recent commits, dependency CVEs, and test health into a concise audit digest"), Tools: []string{"读文件", "Git", "Shell"}},
			{ID: "n3", Type: "output", Label: i18n.L("写入收件箱", "Send to Inbox"), Icon: "bell", X: 600, Y: 140, Detail: i18n.L("输出巡检摘要至自动化收件箱", "Deliver digest to Automation Inbox")},
		},
		Edges: []Edge{{From: "n1", To: "n2"}, {From: "n2", To: "n3"}},
	}
}

func buildDeepResearchWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("深度技术 / 竞品调研报告", "Deep Technical & Competitor Research"),
		Desc:     i18n.L("课题输入 → 并行（内部代码梳理 + 竞品方案调研）→ 多维对比评估 → 生成结构化调研报告", "Parallel internal and competitor exploration synthesized into a structured comparison report"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 2, CostCapUSD: 4.0},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("调研课题输入", "Research Topic"), Icon: "book-open", X: 40, Y: 160, WaitForInput: true,
				Detail: i18n.L("输入待评估的技术选型、竞品或架构议题", "Enter technology, architecture, or competitor topic"),
				InputSchema: []VarField{
					{Name: "topic", Type: "string", Required: true, Description: "待调研的技术选型、竞品或架构议题"},
				},
			},
			{ID: "n2", Type: "agent", Label: i18n.L("内部现状梳理子代理", "Internal Explore Subagent"), Icon: "search", X: 320, Y: 80, Provider: prov, Model: model, Effort: "中", SubagentType: "explore", Prompt: i18n.L("扫描当前项目架构、约束条件、技术债与已有接口，整理内部基线文档。", "Map existing project architecture, constraints, and current interfaces."), Tools: []string{"读文件", "搜索"}},
			{ID: "n3", Type: "agent", Label: i18n.L("外部方案与竞品调研", "External Research Subagent"), Icon: "globe", X: 320, Y: 240, Provider: prov, Model: model, Effort: effort, SubagentType: "general", Prompt: i18n.L("调研主流开源/商业方案的核心设计、性能边界、生态成熟度与迁移成本。", "Compare leading approaches on architecture, performance, ecosystem, and cost."), Tools: []string{"HTTP", "读文件"}},
			{ID: "n4", Type: "agent", Label: i18n.L("多维评估与报告生成", "Synthesis & Report Agent"), Icon: "map", X: 620, Y: 160, Provider: prov, Model: model, Effort: effort, SubagentType: "plan", Prompt: i18n.L("整合两路调研产出决策矩阵（优缺点、风险、分阶段落地路线图），输出 docs/research_report.md。", "Synthesize findings into a trade-off matrix, risks, and phased roadmap in docs/research_report.md."), Tools: []string{"写文件"}},
			{ID: "n5", Type: "output", Label: i18n.L("报告归档与通知", "Publish Report"), Icon: "bell", X: 900, Y: 160, Detail: i18n.L("归档调研报告并推送摘要", "Archive report and notify inbox")},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n1", To: "n3"},
			{From: "n2", To: "n4"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"},
		},
	}
}

func buildDesktopAutomationWorkflow(id, prov, model, effort string) *Workflow {
	return &Workflow{
		ID:       id,
		Name:     i18n.L("Computer Use 桌面跨应用巡检", "Computer Use Desktop Automation"),
		Desc:     i18n.L("触发 → 桌面截屏与 UI 树感知 → 跨应用操作规划 → 人工高敏确认 → Computer Use 执行验收 → 通知汇总", "Observe macOS desktop -> plan cross-app actions -> human confirmation -> execute & verify via Computer Use"),
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 1, CostCapUSD: 3.0},
		Nodes: []Node{
			{ID: "n1", Type: "trigger", Label: i18n.L("定时 / 手动触发", "Manual / Cron Trigger"), Icon: "monitor", X: 40, Y: 160, Detail: i18n.L("手动触发或按计划巡检桌面业务系统", "Run manually or on schedule")},
			{ID: "n2", Type: "agent", Label: i18n.L("桌面状态感知子代理", "Desktop Observer"), Icon: "camera", X: 300, Y: 160, Provider: prov, Model: model, Effort: "中", SubagentType: "explore", Prompt: i18n.L("调用 computer_screenshot 与 computer_ui_tree 识别目标桌面应用当前状态与关键控件坐标。", "Use computer_screenshot and computer_ui_tree to inspect current app state and element bounds."), Tools: []string{"读文件"}},
			{ID: "n3", Type: "agent", Label: i18n.L("操作步骤规划 Agent", "Action Planner"), Icon: "map", X: 560, Y: 160, Provider: prov, Model: model, Effort: effort, SubagentType: "plan", Prompt: i18n.L("根据感知到的 UI 树规划精确点击、输入与快捷键步骤清单，避开敏感应用。", "Plan exact click, type, and hotkey sequence while avoiding sensitive apps."), Tools: []string{"读文件"}},
			{ID: "n4", Type: "human", Label: i18n.L("人工确认桌面操控", "Confirm Desktop Actions"), Icon: "user-check", X: 820, Y: 160, Detail: i18n.L("确认待执行桌面操作无误后放行（执行中可随时按 Esc 急停）", "Approve planned desktop steps (press Esc anytime to take over)")},
			{ID: "n5", Type: "agent", Label: i18n.L("执行操控与截图验收", "Execute & Verify"), Icon: "mouse-pointer-click", X: 1080, Y: 160, Provider: prov, Model: model, Effort: effort, SubagentType: "general", Prompt: i18n.L("依次执行桌面操作并在最后截屏验收目标状态是否达成。", "Execute planned desktop actions and take a final verification screenshot."), Tools: []string{"读文件"}},
			{ID: "n6", Type: "output", Label: i18n.L("输出验收截图与摘要", "Deliver Summary"), Icon: "bell", X: 1340, Y: 160, Detail: i18n.L("汇总桌面操作日志与验收结果至收件箱", "Send audit summary and verification status to Inbox")},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"}, {From: "n5", To: "n6"},
		},
	}
}
