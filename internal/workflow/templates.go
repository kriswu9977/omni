package workflow

import "omni/internal/i18n"

// TemplateSpec describes a curated, ready-to-use Workflow DAG template in the Omni Template Gallery.
type TemplateSpec struct {
	ID          string
	Category    string // "aigc" | "dev" | "research"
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

// PresetTemplates returns all 8 built-in Omni workflow templates (AIGC, DevOps, Research & Automation).
func PresetTemplates() []TemplateSpec {
	return []TemplateSpec{
		{
			ID:       "ai_short_drama",
			Category: "aigc",
			Icon:     "clapperboard",
			Color:    "#f08c4a",
			NameZH:   "AI 短剧全流程制作",
			NameEN:   "AI Short Drama Production",
			DescZH:   "从创意题材出发，自动完成世界观与角色人设、分集剧本、分镜运镜 Prompt、并行三路（角色定妆图 + 分镜视频 + 配音配乐）生成、一致性质量返修循环、导演审片到 FFmpeg 合成封装。",
			DescEN:   "End-to-end AI short drama DAG: concept -> worldbuilding & character sheets -> episode script -> storyboard prompts -> parallel visual/video/audio generation -> consistency QA loop -> director approval -> FFmpeg assembly.",
			StepsZH:  []string{"题材输入", "大纲人设", "分集剧本", "分镜脚本", "并行(视觉/视频/配音)", "一致性审检循环", "导演审片", "FFmpeg 封装"},
			StepsEN:  []string{"Concept", "Bible & Cast", "Script", "Storyboard", "Parallel(Img/Vid/TTS)", "QA Retry Loop", "Director Review", "FFmpeg Pack"},
			NodeCount:   11,
			HasParallel: true,
			HasLoop:     true,
			HasHuman:    true,
			Featured:    true,
			Build:       buildAIShortDramaWorkflow,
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
		return wf
	}
	return &Workflow{
		ID:       id,
		Name:     i18n.L("新建工作流", "New Workflow"),
		Desc:     i18n.L("通过可视化画布编排触发器、Agent、子代理与工具流水线", "Visual DAG workflow combining triggers, Agents, subagents, and tools"),
		Category: "dev",
		Template: "blank",
		Version:  1,
		Defaults: Defaults{Model: model, Concurrency: 2, CostCapUSD: 2.0},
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
		Desc:    i18n.L("创意题材 → 世界观与角色人设 → 分集剧本 → 分镜运镜 Prompt → 并行（9:16 关键帧 / 运镜轨道 / 多角色配音+BGM+字幕）→ 音画一致性返修循环 → 导演审片 → 9:16 MP4 成片封装", "End-to-end AI short drama production pipeline with parallel 9:16 keyframe art, multi-voice TTS + BGM + SRT audio mastering, QA loop, director review, and native 9:16 H.264+AAC MP4 export"),
		Version: 1,
		Defaults: Defaults{
			Model:       model,
			Concurrency: 3,
			CostCapUSD:  8.0,
		},
		Nodes: []Node{
			{
				ID: "n1", Type: "trigger", Label: i18n.L("创意与题材输入", "Concept & Brief"), Icon: "clapperboard",
				X: 40, Y: 200, Detail: i18n.L("输入题材（悬疑反转/都市甜宠/古风）、目标集数与 9:16 竖屏规格", "Genre, episode count, target audience & 9:16 vertical spec"),
			},
			{
				ID: "n2", Type: "agent", Label: i18n.L("故事大纲与角色人设", "Story Bible & Characters"), Icon: "book-open",
				X: 300, Y: 200, Provider: prov, Model: model, Effort: effort, SubagentType: "plan",
				Prompt: i18n.L("根据输入题材设计完整短剧世界观、核心强冲突、每集片尾卡点钩子，并输出严格的角色一致性人设卡（外貌特征、服装、年龄、声线标签、固定 visual seed 描述），保存至 drama/bible.md。",
					"Design the short drama worldbuilding, core conflict, cliffhanger hooks per episode, and strict character consistency sheets (appearance, wardrobe, voice tone, fixed visual anchor prompts) in drama/bible.md."),
				Tools: []string{"写文件", "读文件"},
			},
			{
				ID: "n3", Type: "agent", Label: i18n.L("分集剧本与台词 Agent", "Episode Scriptwriter"), Icon: "file-text",
				X: 560, Y: 200, Provider: prov, Model: model, Effort: effort, SubagentType: "general",
				Prompt: i18n.L("基于 drama/bible.md 撰写单集 60–90 秒竖屏短剧剧本：前 3 秒必须出现强悬念钩子，每 15 秒一次情绪反转，输出标准场次、人物对白、情绪标注与旁白，写入 drama/ep01_script.md。",
					"Write a 60-90s vertical episode script from drama/bible.md with a 3-second opening hook, beats every 15s, dialogue, emotion cues, and voiceover in drama/ep01_script.md."),
				Tools: []string{"读文件", "写文件"},
			},
			{
				ID: "n4", Type: "agent", Label: i18n.L("分镜脚本与运镜 Prompt", "Storyboard & Shot Prompts"), Icon: "film",
				X: 820, Y: 200, Provider: prov, Model: model, Effort: effort, SubagentType: "plan",
				Prompt: i18n.L("将 drama/ep01_script.md 拆解为 6–10 个紧凑高能镜头，输出标准 JSON 代码块（同步写入 drama/ep01_storyboard.json），包含字段：title(剧名)、episode(集数)、genre(题材)、mood(suspense/romance/ancient/cyber/action)、outro_line(片尾卡点悬念)、shots 数组（每项含 id, title, framing, camera_move[zoom_in/zoom_out/pan_left/pan_right/tilt_up], duration_sec, visual_prompt, speaker, dialogue, transition[fade/cut/flash]）。",
					"Break drama/ep01_script.md into 6-10 punchy shots as a JSON block (saved to drama/ep01_storyboard.json) containing title, episode, genre, mood, outro_line, and shots:[{id,title,framing,camera_move,duration_sec,visual_prompt,speaker,dialogue,transition}]."),
				Tools: []string{"读文件", "写文件"},
			},
			// Parallel Production Tier (Concurrency = 3)
			{
				ID: "n5", Type: "agent", Label: i18n.L("角色定妆与关键帧图", "Character & Keyframe Art"), Icon: "camera",
				X: 1100, Y: 60, Provider: prov, Model: model, Effort: "中", SubagentType: "general",
				Prompt: i18n.L("读取 drama/ep01_storyboard.json，细化每个镜头的角色一致性视觉锚点与光影构图提示词；Omni 将自动调用 AI 生图 API（已配置时）或内置 9:16 电影分镜渲染器生成真实 PNG 关键帧与封面至 drama/assets/keyframes/。",
					"Refine per-shot character consistency & lighting prompts from drama/ep01_storyboard.json; Omni automatically renders real 9:16 PNG keyframes & poster cover into drama/assets/keyframes/."),
				Tools: []string{"读文件", "写文件", "HTTP"},
			},
			{
				ID: "n6", Type: "tool", Label: i18n.L("分镜视觉与运镜轨道渲染", "Shot Visual & Motion Track Render"), Icon: "film",
				X: 1100, Y: 200,
				Detail: "@omni:drama-render-clips",
			},
			{
				ID: "n7", Type: "agent", Label: i18n.L("配音对白与 BGM 音效", "Voiceover, Dialogue & SFX"), Icon: "headphones",
				X: 1100, Y: 340, Provider: prov, Model: model, Effort: "中", SubagentType: "general",
				Prompt: i18n.L("校对 drama/ep01_script.md 与各镜头角色台词节奏、情绪停顿与配乐基调；Omni 将自动通过原生多角色中文 TTS 合成对白配音、立体声 BGM 混音（自动闪避）及毫秒级 drama/assets/ep01.srt 字幕。",
					"Review per-shot dialogue pacing, emotion cues, and BGM mood; Omni automatically synthesizes multi-voice TTS dialogue, stereo ducked BGM mix (audio_mix.wav), and millisecond-accurate ep01.srt subtitles."),
				Tools: []string{"读文件", "写文件", "Shell"},
			},
			// QA Consistency Gate + Bounded Retry Loop
			{
				ID: "n8", Type: "cond", Label: i18n.L("人设与音画一致性审检", "Consistency & QA Check"), Icon: "split",
				X: 1390, Y: 200, Expr: "{{n5.ok}} && {{n6.exitCode}} == 0 && {{n7.ok}}",
			},
			// Director Human Approval Checkpoint
			{
				ID: "n9", Type: "human", Label: i18n.L("导演人工审片确认", "Director Review & Approve"), Icon: "user-check",
				X: 1660, Y: 200, Detail: i18n.L("人工核验关键帧人设一致性、口型节奏与台词情绪，确认后进入最终成片封装", "Preview keyframes, lip-sync timing, and dialogue emotion before final FFmpeg mastering"),
			},
			// Hardware H.264 + AAC MP4 Mastering Tool
			{
				ID: "n10", Type: "tool", Label: i18n.L("短剧成片封装 (9:16 MP4)", "Master 9:16 H.264 MP4"), Icon: "clapperboard",
				X: 1930, Y: 200,
				Detail: "@omni:drama-master-mp4",
			},
			// Delivery & Marketing Output
			{
				ID: "n11", Type: "output", Label: i18n.L("成片归档与宣发物料", "Export & Distribution Kit"), Icon: "bell",
				X: 2200, Y: 200, Detail: i18n.L("交付可播放 9:16 成片 drama/output/ep01_final_9x16.mp4、海报封面、SRT 字幕与宣发物料并支持一键播放", "Deliver playable 9:16 MP4 (drama/output/ep01_final_9x16.mp4), poster cover, SRT subtitles, and distribution kit"),
			},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"},
			{From: "n2", To: "n3"},
			{From: "n3", To: "n4"},
			{From: "n4", To: "n5", Label: i18n.L("视觉", "Art")},
			{From: "n4", To: "n6", Label: i18n.L("视频", "Video")},
			{From: "n4", To: "n7", Label: i18n.L("音频", "Audio")},
			{From: "n5", To: "n8"},
			{From: "n6", To: "n8"},
			{From: "n7", To: "n8"},
			{From: "n8", To: "n9", Branch: "yes", Label: i18n.L("质检通过", "QA Pass")},
			{From: "n8", To: "n4", Branch: "no", Label: i18n.L("返修分镜", "Revise Shots"), Loop: true, MaxIterations: 2},
			{From: "n9", To: "n10"},
			{From: "n10", To: "n11"},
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
			{ID: "n1", Type: "trigger", Label: i18n.L("选题与素材输入", "Topic & Source"), Icon: "hand", X: 40, Y: 180, Detail: i18n.L("输入文章链接、产品发布要点或热点关键词", "Paste URL, release notes, or topic brief")},
			{ID: "n2", Type: "agent", Label: i18n.L("选题拆解与提纲", "Angle & Outline Agent"), Icon: "map", X: 300, Y: 180, Provider: prov, Model: model, Effort: effort, SubagentType: "plan", Prompt: i18n.L("提炼核心洞察、受众痛点、金句与 3 个爆款切入角度，输出结构化内容提纲。", "Extract key insights, audience pain points, hooks, and structured content outline."), Tools: []string{"读文件", "写文件"}},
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
			{ID: "n1", Type: "trigger", Label: i18n.L("需求 / Issue 输入", "Feature Spec Input"), Icon: "hand", X: 40, Y: 170, Detail: i18n.L("输入功能需求或 Issue 链接", "Paste feature spec or issue URL")},
			{ID: "n2", Type: "agent", Label: i18n.L("架构规划子代理", "Plan Subagent"), Icon: "map", X: 300, Y: 170, Provider: prov, Model: model, Effort: effort, SubagentType: "plan", Prompt: i18n.L("梳理相关模块与接口依赖，输出最小化分步修改方案、改动文件清单与测试计划。", "Inspect modules and produce a minimal step-by-step plan with files and test plan."), Tools: []string{"读文件", "搜索"}},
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
			{ID: "n3", Type: "tool", Label: i18n.L("数据库慢查诊断", "Read-Only DB Check"), Icon: "database", X: 320, Y: 180, Detail: "SELECT pid, state, wait_event, query FROM pg_stat_activity WHERE state != 'idle' LIMIT 20;"},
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
			{ID: "n1", Type: "trigger", Label: i18n.L("调研课题输入", "Research Topic"), Icon: "book-open", X: 40, Y: 160, Detail: i18n.L("输入待评估的技术选型、竞品或架构议题", "Enter technology, architecture, or competitor topic")},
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
			{ID: "n2", Type: "agent", Label: i18n.L("桌面状态感知子代理", "Desktop Observer"), Icon: "camera", X: 300, Y: 160, Provider: prov, Model: model, Effort: "中", SubagentType: "explore", Prompt: i18n.L("调用 computer_screenshot 与 computer_ui_tree 识别目标桌面应用当前状态与关键控件坐标。", "Use computer_screenshot and computer_ui_tree to inspect current app state and element bounds."), Tools: []string{"Computer Use"}},
			{ID: "n3", Type: "agent", Label: i18n.L("操作步骤规划 Agent", "Action Planner"), Icon: "map", X: 560, Y: 160, Provider: prov, Model: model, Effort: effort, SubagentType: "plan", Prompt: i18n.L("根据感知到的 UI 树规划精确点击、输入与快捷键步骤清单，避开敏感应用。", "Plan exact click, type, and hotkey sequence while avoiding sensitive apps."), Tools: []string{"读文件"}},
			{ID: "n4", Type: "human", Label: i18n.L("人工确认桌面操控", "Confirm Desktop Actions"), Icon: "user-check", X: 820, Y: 160, Detail: i18n.L("确认待执行桌面操作无误后放行（执行中可随时按 Esc 急停）", "Approve planned desktop steps (press Esc anytime to take over)")},
			{ID: "n5", Type: "agent", Label: i18n.L("执行操控与截图验收", "Execute & Verify"), Icon: "mouse-pointer-click", X: 1080, Y: 160, Provider: prov, Model: model, Effort: effort, SubagentType: "general", Prompt: i18n.L("依次执行桌面操作并在最后截屏验收目标状态是否达成。", "Execute planned desktop actions and take a final verification screenshot."), Tools: []string{"Computer Use"}},
			{ID: "n6", Type: "output", Label: i18n.L("输出验收截图与摘要", "Deliver Summary"), Icon: "bell", X: 1340, Y: 160, Detail: i18n.L("汇总桌面操作日志与验收结果至收件箱", "Send audit summary and verification status to Inbox")},
		},
		Edges: []Edge{
			{From: "n1", To: "n2"}, {From: "n2", To: "n3"}, {From: "n3", To: "n4"},
			{From: "n4", To: "n5"}, {From: "n5", To: "n6"},
		},
	}
}
