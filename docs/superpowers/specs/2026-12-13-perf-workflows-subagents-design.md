# Omni 切换性能优化、预制工作流模板库与 Claude 风格子代理分发设计规格

> **日期**：2026-12-13  
> **技术栈**：Go 1.27 (`CGO_ENABLED=0`) + `github.com/egoist/mygo@v0.7.3` 原生 Metal GPU UI

---

## 1. 全链路性能优化（消除项目 / 会话切换卡顿与帧率抖动）

### 1.1 消除主线程同步 Git 子进程风暴
- **删除重复刷新**：移除 `SwitchToProject` (`run_debug.go`) 与 `OpenLocalProject` (`clean.go`) 在 `SwitchWorkspace` 之后冗余的第二次 `RefreshGit()` 调用。
- **每工作区 Git 内存快照缓存 (`WorkspaceGitSnapshot`)**：
  - 按 `workspace.ID` 缓存 `GitRepos`、`Branch`、`Local`、`Remote`、`Tags`、`Stashes`、`Commits`、`Diffs` 与 `UpdatedAt`。
  - 切换项目或跨项目切换会话 (`SwitchWorkspace` / `OpenThread`) 时，**先在 <0.1ms 内同步恢复缓存快照**（主线程零子进程阻塞），若缓存过期（>3s）或为空，再触发后台异步 `RefreshGitAsync(wsID)`。
  - 引入单调递增 `gitRefreshSeq`：后台刷新完成回写 UI 前校验 `wsID` 与序号，快速连点切换项目时自动丢弃过期结果，不覆盖当前工作区。
  - 在无 UI 循环的单元测试环境下（`s.RunOnUI == nil`），`RefreshGit()` 保持同步执行以确保单测确定性；交互切换优先调用 `RefreshGitAsync()`（测试也可直接调用同步 `RefreshGit()`）。
- **并发仓库查询 + 懒加载单文件 Diff (`EnsureDiffLoaded`)**：
  - `RefreshGit` 阶段仅执行轻量 `git status --porcelain=v1` + `git diff --numstat` 获取文件状态与增删行数，**不再对 100+ 改动文件逐一 `git show HEAD:<file>` 与计算 LCS Diff**。
  - 同一仓库内的 `CurrentBranch`、`Branches`、`Tags`、`Stashes`、`LogForRef`、`Status` 并发执行；缓存 `DiscoverGitRepos` 目录发现结果（避免重复扫描子目录）。
  - `DiffFile` 新增 `DiffLoaded bool`：仅当用户在「变更」面板选中或展开某文件时，按需调用 `EnsureDiffLoaded(df)`（读取 `FileDiffPair` 并构建 `editor.DiffState`）。
- **`ChangesView` 聚焦渲染优化**：
  - 超过 1 个改动文件时，仅自动展开当前选中文件 `s.DiffSelected`（其余文件默认折叠仅显示轻量标题行），点击任意文件即时懒加载并展开，避免 100+ `editor.DiffView` 同时每帧渲染。

### 1.2 消除每帧冗余拷贝、堆分配与磁盘同步
- **`EditorView` 缓存 `fileRunnables`**：按 `projectID:activeFile:bufferVersion` 缓存 `runcfg.DetectRunnables` 结果（与 `GutterNavKey` 同生命周期），消除 60fps 下每帧 `Buffer.String()` 整文件拷贝与扫描。
- **主题指针单例缓存 (`internal/view/theme`)**：按 `{Dark, Accent}` 缓存 `*ui.Theme` 与 `*editor.Theme`，消除每帧堆分配并保护 `mygo` 内部渲染缓存。
- **`SaveRecentProjects` 异步落盘**：在 `RunOnUI != nil`（真实桌面应用）时，序列化快照交由单一后台串行写盘通道异步写入，主 UI 线程零 `fsync` 停顿。
- **`ThreadView` 滚动隔离**：为消息滚动容器绑定 `c.Key("th-scroll-" + th.ID)`，切换会话时各自保留滚动位置并避免子树重建抖动。

---

## 2. 预制工作流模板库（含 AI 短剧全流程制作）

### 2.1 模板注册表 (`internal/workflow/templates.go`)
内置 8 套开箱即用的高完成度 DAG 模板，支持分类筛选（`aigc` / `dev` / `research`）、搜索与一键实例化：
1. **🎬 AI 短剧全流程制作 (`ai_short_drama`)**：
   - `创意题材输入 (trigger)` → `世界观与角色人设 Agent` → `分集剧本与台词 Agent` → `分镜脚本与运镜 Prompt Agent` → **并行三路生产（角色视觉定妆 / 分镜视频生成工具 / 角色配音与 BGM Agent）** → `画质与角色一致性审检 (cond + 最多 2 轮返修循环)` → `导演人工审片确认 (human)` → `FFmpeg 剪辑混音与字幕封装 (tool)` → `成片导出与宣发归档 (output)`
2. **📱 爆款内容多平台改编分发 (`content_repurpose`)**：选题拆解 → 并行三平台改编（公众号/小红书/短视频口播）→ 事实与合规核查循环 → 人工定稿 → 归档
3. **🚀 需求到代码全自动交付 (`feature_delivery`)**：需求输入 → 架构规划 Agent → 人工确认 → 编码实现 Agent → 并行（单测 + 安全审查）→ 失败自动修复循环 → 创建 PR
4. **🔍 PR 自动审查与测试 (`pr_review`)**
5. **🐛 线上故障自动排查与定位 (`incident_triage`)**：并行（SSH 日志 + 只读 SQL + Git 近期变更）→ 根因分析 Agent → 人工审批 → 通知
6. **🛡️ 定时代码与依赖巡检 (`scheduled_audit`)**
7. **📚 深度技术 / 竞品调研 (`deep_research`)**
8. **🖥️ Computer Use 桌面跨应用巡检 (`desktop_automation`)**

### 2.2 持久化与模板库 UI (`internal/view/workflow` + `internal/state`)
- 新增 `~/.omni/workflows.json` 持久化（加载/自动保存用户创建与编辑的工作流）。
- 工作流空状态页展示精选卡片（首推「AI 短剧全流程制作」），顶部栏新增「模板库」按钮弹出分类可视化模板广场（展示分类徽标、节点数、并行/循环标识、链路步骤预览与一键「使用此模板」）。

---

## 3. Claude Code 风格子代理（Subagent）分发系统

### 3.1 子代理定义与自动发现 (`internal/agent/subagent.go`)
- `SubagentDef`：`Name`, `DisplayName`, `Description`, `Icon`, `Color`, `SystemPrompt`, `Model`, `Tools []string`, `Permission policy.Mode`, `ReadOnly bool`, `MaxSteps int`, `Source string` (`"builtin" | "project" | "user"`), `FilePath string`。
- **4 个内置角色**：`explore`（只读代码探索）、`plan`（只读架构规划）、`general`（通用全工具执行）、`review`（代码审查与测试）。
- **Markdown 自定义子代理发现**：自动解析 `<workspace>/.omni/agents/*.md`、`<workspace>/.claude/agents/*.md`、`~/.omni/agents/*.md`（YAML frontmatter + Markdown system prompt），支持通过 UI 创建并写入 `.omni/agents/<name>.md` 或 `~/.omni/agents/<name>.md`。

### 3.2 主 Agent `dispatch_subagent` 工具、并发扇出与续跑
- 当 `StartOptions.SubagentDepth == 0` 且配置了 `SubagentRunner` 时，向主 Agent 自动注入 `dispatch_subagent` 工具（参数：`subagent_type`, `description`, `prompt`, `model`, `resume_agent_id`）。
- **防无限递归**：子代理启动时 `SubagentDepth = parentDepth + 1`（`>= 1` 不再注入 `dispatch_subagent`）。
- **并行扇出**：`api_driver.go`（Anthropic 与 OpenAI 两条循环）检测同一步返回多个 `dispatch_subagent` tool calls 时，通过 `sync.WaitGroup` 并发执行所有子代理并按原序汇总回传结果。
- **续跑 (`resume_agent_id`)**：每个完成的子代理保留历史会话，主 Agent 可按 `agent_id` 继续追问。
- **级联取消**：父线程停止（`⌘.`）立刻取消子代理 `context.Context`。

### 3.3 Omni 子线程、进度卡片与管理界面
- 每次子代理分发自动在当前项目下创建子线程（`ParentID = parentThreadID`，左侧栏自动缩进嵌套显示），并向父线程发射 `ItemKind = "subagent"` 实时进度事件（角色、任务描述、步数、工具调用数、耗时、Token、子线程 ID、结果摘要）。
- 父线程渲染 Claude Code 风格的紧凑折叠子代理卡片（含「查看子线程 →」跳转按钮）。
- 输入框支持 `/subagent <role> <task>` 快捷指令；工作流 `Agent` 节点支持选择绑定 `SubagentType`；「技能与 MCP」页面新增 **子代理 (Subagents)** 标签页用于查看与新建自定义子代理。
