# Omni 技术方案：Go 1.27 + mygo 原生 UI（不使用 WebView）

| 项 | 内容 |
|---|---|
| Jira | 待补充 |
| PRD | Omni：Agent 优先的 IDE · 产品需求文档 v0.7.3（2026-12-08，待评审）：[prototype/PRD.md](../prototype/PRD.md) |
| 原型 | [prototype/](../prototype/)（静态 HTML/JS，单文件版 `omni-prototype.html`），只作交互参考，不复用其代码 |
| 状态 | 草稿 · 待技术评审。已确定（2026-12-08）：坚持原生 UI，不使用 WebView，也不为扩展 Webview 或 Markdown 预览开例外（见 2.3）。PRD v0.7.3 已同步改为不支持 Webview。影响开发的待确认事项：① 首批保证可用的 VS Code 扩展清单；② VS Code 扩展宿主的实现范围（见 4.20）；③ Bot / Webhook 的公网接收端（PRD 待确认问题 3）；④ mygo 仍是 0.x，有 3 处能力待验证（见 8.3） |
| 技术栈基线 | Go 1.27.x（mygo 要求 ≥ 1.27.3）；`github.com/egoist/mygo` v0.10.0（本机 module cache 中的版本，下文 API 以该版本为准） |
| 仓库文档 | [docs/technical-design.md](technical-design.md)（本文） |

---

## 一. Background

### 1.1 现状

- Omni 目前只有交互原型和 PRD：原型是浏览器里运行的静态页面，所有数据（项目、线程、Git、数据库、SSH、HTTP、调试）都是演示数据，交互由前端模拟。
- PRD（v0.7.2 起）已覆盖 18 个功能模块（全局框架、Agent 线程、模型接入、多项目、9 个 IDE 工具窗口、运行 / 调试配置、Blame、布局、自动化、工作流、扩展、设置、快捷键、多语言、代码导航、分支弹窗、右键菜单、工作区）以及权限、持久化和非功能需求。
- 要做成正式产品，需要确定：进程模型、UI 技术、各工具窗口背后的协议与库、Agent 接入方式、数据落盘位置，以及 MVP → v1.0 → v1.x 的实现顺序。

### 1.2 技术约束（用户指定）

| 约束 | 含义 |
|---|---|
| 主要语言 Go 1.27 | 主进程、核心服务、协议客户端都用 Go 实现 |
| UI 框架 mygo | 使用 mygo 的**原生 UI**（`ui` 包，GPU 绘制：macOS Metal、Windows D3D11、Linux OpenGL），单个二进制，无 cgo |
| 不使用 WebView | 不使用 mygo 的 Web 前端模式，不使用 `ui` 包中的 webview 组件，也不内嵌任何浏览器内核。所有界面（包括 Markdown、Diff、图表、工作流画布）都用原生组件绘制 |

### 1.3 产品简述（本方案要支撑的东西）

Omni 是以 Agent 为核心的桌面 IDE：

- **左侧**是 Agent 工作区：项目 → 线程侧栏，线程里有消息、计划、工具调用、审批和改动摘要；输入框支持 `@` 文件 / 符号、`#` IDE 资源、`/` 命令，可选模型、推理强度、权限模式和运行环境（本地 / Worktree / 云端）。
- **右侧**是 GoLand 级的 IDE：项目 / 编辑器、变更 / 审查、Git、调试、数据库、SSH、HTTP、查找、终端 9 个工具窗口，可停靠到主区、底部、右侧或浮动。
- IDE 中的上下文（选区、终端输出、调试快照、提交、HTTP 响应、SSH 主机、Diff 评论）都能一键交给 Agent；Agent 也能把 IDE 能力（语言服务、运行配置、数据库、HTTP、SSH）当作工具使用，并受权限策略约束。
- 后台能力：定时自动化、事件触发（@omni Bot、Webhook、Git Hook、文件监听）、工作流画布、运行收件箱。

产品目标（PRD G1–G5）：一个窗口完成「任务 → Agent → 审查 / 调试 / 验证 → 提交 / PR」闭环；不绑定模型；无人值守；JetBrains 用户零学习成本；安全可控（分级权限、沙箱、受保护路径、生产只读、写操作人工审批）。

---

## 二. Goals

### 2.1 技术目标

1. 用 Go 1.27 + mygo 原生 UI 实现 PRD 中 MVP（P0）、v1.0（P1）、v1.x（P2）的全部功能，或在本文中明确说明不支持 / 延期的项及原因。
2. 单进程 UI + 多个隔离的子进程（CLI Agent、语言服务、调试适配器、扩展宿主、用户程序）：子进程崩溃不影响主进程（PRD 7 稳定性）。
3. 本地优先：配置、布局、线程记录存本机；密钥存系统凭据库（macOS 钥匙串 / Windows 凭据管理器 / Linux Secret Service），不明文落盘。
4. 达到 PRD 第 7 节的建议指标：冷启动 ≤ 3 s；打开 10 万行文件 ≤ 500 ms；Search Everywhere 首批结果 ≤ 100 ms；Agent 首 token 额外延迟 ≤ 50 ms；跳转 P95 ≤ 300 ms；查找用法 1 s 内出首批结果。
5. macOS（Apple Silicon / Intel）、Windows、Linux 三平台，中英文界面，WCAG AA 对比度，全键盘可用。

### 2.2 需求说明

本节完整列出各模块需要满足的规则，开发不需要回查 PRD 即可理解；表中「设计」列指向第四章的对应小节。优先级沿用 PRD（P0 = MVP，P1 = v1.0，P2 = v1.x）。

#### 2.2.1 角色与核心场景

| 角色 | 典型诉求 |
|---|---|
| 后端工程师（Go 为主） | 让 Agent 写代码、补单测；自己审查 diff、断点调试、查库验证 |
| 前端 / 全栈 | 多项目切换；npm、HTTP 调试 |
| SRE / 值班 | 告警诊断、SSH 排查、日志巡检自动化 |
| 技术负责人 | 多模型审查 PR、工作流编排 |
| 平台 / IT 管理员 | 统一模型网关、权限策略、MCP 与技能分发 |

核心场景：① 需求到 PR：`/plan` 出计划 → 确认后在 Worktree 执行 → 变更窗口审查 diff 并写行内评论 → Agent 按评论修改 → 运行测试 → 提交并创建 PR；② 调试协作：测试失败后断点调试，「让 Agent 分析当前状态」自动附带调用栈和变量；③ 线上告警：Sentry Webhook 触发诊断工作流，结论回帖到 IM；④ 在 GitHub PR 评论 @omni 下发任务并回帖；⑤ 夜间自动化在 Worktree 中修复失败测试，结果进收件箱。

#### 2.2.2 需求 → 设计 → 验收

**全局框架、线程、输入框、模型接入、多项目（PRD 4.1–4.4）**

| 需求（ID · 优先级） | 规则要点 | 设计 | 验收预期 |
|---|---|---|---|
| 标题栏 F-GL-01 · P0 | 项目 / 工作区切换、分支弹窗、Search Everywhere 入口、运行组件（配置选择、运行、调试、停止）、布局、设置；窄窗口下右侧按钮始终可见 | 4.4、4.5 | 1000×545 窗口下运行 / 布局 / 设置按钮不被裁掉 |
| Search Everywhere F-GL-02 · P0 | ⇧⇧ 打开；7 个页签：全部、类型、文件、符号、操作、线程、文本；模糊匹配；「操作」可执行任意快捷键动作 | 4.22 | 输入后 100 ms 内出结果；回车执行 / 打开 |
| 切换器 F-GL-03 · P1 | 最近文件、工具窗口之间切换 | 4.22 | 列出最近文件和工具窗口，键盘选择后切换 |
| 状态栏 F-GL-04 · P0 | 文件路径、运行中 Agent 数（点击跳转）、待批准数（点击定位第一条）、下次自动化、当前模型（点击切换）、行号与编码、分支、键位、通知 | 4.4 | 计数与线程状态一致；点击待批准定位到第一条请求 |
| 通知中心 F-GL-05 · P1 | 汇总自动化结果和 Agent 完成；点击跳到线程；可配置系统通知 | 4.18 | 后台线程完成时收到系统通知，点击「查看」打开线程 |
| 主题 F-GL-06 · P0；快捷栏 F-GL-07 · P1；速查 F-GL-08 · P1 | 深 / 浅主题即时切换；Agent 面板收起后左侧保留快捷栏；⇧/ 按当前键位列出全部快捷键 | 4.4、4.22 | 切换主题无需重启 |
| 线程侧栏 F-TH-01 · P0 | 按项目分组可折叠；状态点（运行中 / 待批准 / 完成 / 失败 / 空闲）、+N/−N；待批准徽标；置顶在前带图钉；未读加粗；归档不显示；右侧正在显示其工作区的线程有强调色竖条；悬停显示工作区和分支；并行方案子线程缩进 | 4.6、4.8 | 状态变化实时反映 |
| 新建线程页 F-TH-02、运行环境 F-TH-03（云端 P2）、更多操作 F-TH-04、侧栏开关 F-TH-05 · P0；归档 F-TH-06 · P1 | 建议任务一键填入；本地 / Worktree / 云端三选一；运行中线程需先停止才能归档，归档保留对话和 Worktree | 4.6、4.8 | 归档后在「设置 › 已归档线程」可恢复到原项目下 |
| 线程视图 F-TH-10~16 | 消息流（Markdown、代码、引用标签）、计划块（确认 / 修改后执行）、可折叠工具调用（文件行号可点）、审批（批准 / 拒绝，⌘⇧↩）、改动摘要、中断（⌘.）、创建 PR（P1） | 4.6 | 「需批准」模式下非白名单命令必须暂停等待审批 |
| 输入框 F-CP-01~09 | `@` 文件 / 符号；`#` IDE 资源（P1）；`/plan` `/review` `/test` `/commit` `/workflow` `/schedule`；上下文标签可逐个移除；模型（⌃⌥M）；推理强度（低 / 中 / 高默认 / 极高，P1）；权限模式；附件（P1）；编辑器 ⌘I 把选区发给 Agent | 4.6 | 候选列表模糊匹配、键盘选择；`/schedule <描述>` 打开新建自动化并预填 |
| 官方 CLI F-PV-01 · P0 | 检测本机 Claude Code（stream-json / ACP）、Codex CLI（app-server JSON-RPC）、Gemini CLI（ACP）；未安装的显示安装命令；可重新扫描 | 4.6.2 | 未安装的 CLI 在选择器中置灰并提示安装方式 |
| 自定义 API F-PV-02、连接测试 F-PV-03、默认路由 F-PV-04、状态 F-PV-05、密钥 F-PV-06 · P0 | 自定义名称、协议（Anthropic Messages / OpenAI 兼容）、Base URL、Key、模型列表；保存前测连通性（延迟或错误）；新线程默认路由，工作流节点 / 自动化可覆盖；状态：已连接 / 需登录 / 未安装 / 错误；Key 存钥匙串 | 4.6.3、4.7 | 新增后立即出现在输入框、工作流节点、自动化、运行配置 Agent 页签的选择器中，显示用户填写的名称 |
| 多项目 F-PJ-01~05 | 最近项目；切项目同时切文件树、分支、运行配置、线程、数据源，并记住每个项目的标签、光标、展开；自动加载根目录和子目录的 AGENTS.md / CLAUDE.md；折叠项目有后台线程时显示状态点（P1）；在项目组中直接新建线程（P1） | 4.8 | 切回项目后标签和光标恢复 |

**IDE 工具窗口（PRD 4.5）**

| 需求 | 规则要点 | 设计 | 验收预期 |
|---|---|---|---|
| 文件树、标签、高亮与 LSP、Agent 修改提示、装订区运行、断点、编辑操作、代码导航 F-ED-01~06/11/14 · P0 | Git 状态着色；标签右键（关闭其他 / 右侧 / 全部 / 未修改、固定、在文件树中定位）；内置 Go、Java/Kotlin、Python、TS/JS、Shell、SQL、YAML、TOML、JSON、`.http` 高亮；Agent 修改文件时顶部横幅 + 装订区区分 Agent / 用户改动；入口和测试旁 ▶ / ⏩；单击装订区或 ⌘F8 切换断点；行注释、复制行、删除行、格式化 | 4.9、4.10、4.11 | Agent 改动后横幅出现，装订区颜色区分 |
| 行内调试值 F-ED-07、意图操作 F-ED-08、重命名 F-ED-09、文件结构 F-ED-10、Agent 行内补全 F-ED-12、Blame F-ED-13 · P1 | ⌥↩ 含「让 Agent 修复 / 解释 / 生成表驱动测试」；Tab 接受补全、⌥] 下一条，补全模型可单独配置 | 4.9、4.14 | 补全以灰色幽灵文本显示，Tab 接受 |
| 变更 F-CH-01~12 | 左侧改动文件树（根「Agent 工作区」汇总文件数和 ±）、右侧 Diff 列表；统一 / 并排 Diff，字符级高亮；行内评论汇总发给 Agent；提交 / 提交并推送（提交信息可由 Agent 生成）；按目录分组 / 平铺；树与 Diff 联动；文件 / 目录复选框暂存（半选「—」），「已暂存 N/M」；键盘 ↑↓ 空格回车；只显示当前工作区改动、可按线程筛选；右键菜单；窄面板并排视图换行（P1）；标记 Agent 来源（P2） | 4.14 | 勾选目录暂存其下全部文件；切换工作区后列表随之变化 |
| Git F-GT-01~05 · P0 | 提交日志图（Agent 提交有标记）、分支 / 标签 / Worktree 列表、cherry-pick、还原提交、让 Agent 解释提交、推送 ⌘⇧K、更新 ⌘T、VCS 操作弹窗 | 4.14 | 日志图在 1 万提交仓库中流畅滚动 |
| 调试 F-DB-01~07 · P0；远程调试 F-DB-08 · P2 | F9 / F8 / F7 / ⇧F8 / ⌘F2；调用栈、变量树、监视、计算表达式 ⌥F8、调试控制台；帧 / 变量左右或上下排列（窄于 560 px 自动上下）；「让 Agent 分析当前状态」附调用栈、变量快照、当前行；Go 远程连接 Delve | 4.12 | 五种 P0 语言使用同一套调试界面 |
| 数据库 F-DS-01~10（v1.0 范围） | 多数据源，每个有访问级别（只读 / 写需审批 / 无限制 / 只开放 Schema）；Schema 浏览，点表名查最新 100 行；SQL 控制台 + EXPLAIN；自然语言 → Agent 生成 SQL → 用户确认执行；新建连接；列类型与 NULL；JSON 单元格徽标（`{7}` / `[2]`）与预览；JSON 查看器（树 / 表格 / 文本）；JSONPath 和方言取值表达式；切列 / 切行、按值筛选、解析字符串中的 JSON | 4.15 | 选中 `operator.name`：PG `ext->'operator'->>'name'`、MySQL `ext->>'$.operator.name'`、ClickHouse `JSONExtractString(ext, 'operator', 'name')` |
| SSH F-SH-01~13（v1.0） | 主机按环境分组，组策略：生产只允许白名单只读命令、预发需审批、跳板机只做端口转发；每台主机有终端、SFTP、端口转发；交给 Agent 排查；SFTP：目录列表（名称、大小、修改时间、权限）、`..` 双击返回、双击进入 / 跟随链接、多选与键盘、右键菜单（预览、下载（目录打包 `.tar.gz`）、上传、`tail -f`、让 Agent 分析日志、重命名、权限、删除…）、上传（本机 / 项目产物 / 拖入）、下载（默认 `~/Downloads`）、传输队列（进度、取消、清除）、只读预览（日志只看末尾）、生产写操作每次确认并审计，Agent 在生产主机只能读 | 4.16 | 在生产主机上传文件弹确认并写审计日志 |
| HTTP F-HT-01~19（v1.0） | 兼容 JetBrains `.http`（`###` 分隔、请求行、头、体、`@var = value`、`> {% %}` 脚本）；环境（名称、颜色、请求前缀、变量）；以 `/` 开头的 URL 拼接前缀，完整地址不拼；五级变量：动态 › 运行时 › 文件 › 环境（含机密）› 共享；变量着色与悬停来源；机密只写钥匙串引用、到处显示 `••••`；响应脚本 `client.global.set`；未定义变量不发送并提示「先运行 X」；环境管理器；生产环境非 GET 二次确认；顺序发送全部；运行配置集成；响应交给 Agent；请求文件树（按目录 / 按文件、筛选、状态码）；JSON 响应用 JSON 查看器 | 4.17 | 环境 dev 覆盖共享变量 `tenant`；含未定义变量的请求不发出 |
| 终端 F-TM-01~02 · P0 | 多标签（⌥F12）；最近 50 行输出交给 Agent | 4.13 | 全屏程序（vim、htop）正常显示 |
| 查找 | ⌥F7 结果窗口，默认停靠底部（⌘3） | 4.11 | 见代码导航 |

**运行配置、Blame、布局、自动化、工作流、扩展、设置（PRD 4.6–4.12）**

| 需求 | 规则要点 | 设计 | 验收预期 |
|---|---|---|---|
| 配置类型 | Go 构建、Go 测试、Go 远程（仅调试）、Docker Compose、npm、Shell 脚本、Java 应用、JUnit、Gradle、Python、pytest、Node.js、Vitest/Jest、HTTP 请求、复合；Java / Python / Node 类型由语言包提供 | 4.12 | 语言包未安装时对应配置保留但不可运行 |
| F-RC-01~16 | 按类型分组的配置树；通用字段：名称、允许多实例、存储为项目文件、运行于（本地、Agent 工作区、SSH 主机、Docker 容器；选生产主机警告）；「配置 / 日志 / Agent」页签；命令行实时预览；环境变量（机密存钥匙串、从 .env 导入）；多行实参；执行前任务（构建、Go 工具、Make 目标、Docker 容器、另一个配置、Agent 检查）；日志存文件；Agent 页签（允许 Agent 通过 `run_config` 运行 / 调试，不能改配置；运行前批准策略；失败自动交给 Agent；调试暂停时允许读调用栈；机密不进任何 Agent 上下文）；装订区生成临时配置；Agent 生成配置（P2）；校验错误条；⌃R / ⌃D / ⌃⌥R / 停止 | 4.12 | 命令行预览与实际执行一致；机密变量在 Agent 上下文中为掩码 |
| Blame F-BL-01~06（v1.0，预览 P2） | 默认关闭；只当前行或每个代码块第一行；作者、日期（相对 / 绝对）、摘要、哈希可分别勾选；未提交的 Agent 改动显示「Agent · 未提交」，Agent 提交显示来源线程；点击弹详情卡片 | 4.14 | 开启后当前行行尾显示 Blame |
| 布局 F-LY-01~08 | Agent 面板收起 / 展开（⌃⌥P）；工具窗口可停靠主区 / 底部 / 右侧 / 浮动，拖标签换位置并显示落点；分隔条；底部默认 min(320 px, IDE 高度 42%)；主区域至少 120 px 高、220 px 宽；空间不足时停靠区按比例收缩但保存值不变；最大化 / 隐藏全部 / 隐藏当前；布局预设；持久化；恢复默认；窄窗口 8 条让位规则（见 4.5） | 4.5 | 1000×545、1280×800、1440×900 下无裁剪、无重叠、无逐字换行、无横向滚动 |
| 定时自动化 F-AU-01~05（v1.0） | 名称、项目（多选）、执行内容（提示词或工作流）、计划（每小时 / 每天 / 工作日 / 每周 / Cron）、Agent / 模型、运行环境、结果处理（写收件箱、有改动自动开 PR、发 Slack、仅发现问题时通知）；试运行 / 立即运行；每次运行在独立 Worktree；`/schedule` 从对话创建 | 4.18 | 到点在新 Worktree 中运行，结果进收件箱 |
| 事件触发 F-TR-01~05（v1.0） | Bot 连接：Slack、飞书、钉钉、企业微信、GitHub App；规则「当 X → 执行 Y」可选模型、有开关；触发源：PR 评论 @omni、IM @Omni、Webhook（专属 URL）、Git Hook、文件监听；结果回帖到来源；发送测试事件 | 4.18 | 测试事件能触发规则并在线程中看到结果 |
| 收件箱 F-IB-01~02（v1.0） | 成功 / 警告、标题、摘要、时间、已读未读；点击打开线程接手 | 4.18 | 未读计数与侧栏一致 |
| 工作流 F-WF-01~09（P2） | 列表（草稿 / 已发布 vX、最近运行）；节点：触发、Agent、工具、条件、人工审批、输出；拖动、连线、平移、⌘ 滚轮缩放、适应窗口、删除；连线标签（是 / 否），条件可连回上游形成重试循环；Agent 节点单独选模型、推理强度、指令（引用 `{{n2.plan}}`）、可用工具、权限、运行环境、超时、重试、输出格式，显示预估 token / 费用 / 耗时；审批节点审批人、超时及处理、通知渠道；工作流级默认模型、并发上限、单次成本上限、触发方式；按拓扑顺序执行、并行分支、节点实时状态、日志；导出 `.omni/workflows/*.yaml` | 4.19 | 条件「否」分支回到上游时按重试次数上限终止 |
| 扩展 / 技能 / MCP F-EX-01~05（v1.0，扩展命令 P2） | Open VSX 搜索安装（可配私有市场），显示兼容性；扩展在独立 Node 进程运行，崩溃自动重启；支持语言服务器、DAP、任务、树视图；扩展命令开放给 Agent（默认需批准）；技能作用域：全局 / 团队 / 项目；MCP 服务器管理与连接状态 | 4.20 | 扩展宿主崩溃后 Agent 与编辑器不受影响 |
| 设置 F-ST-01~10 | 分组导航（Omni / Agent / 版本控制 / 编辑器 / 工具 / 数据与高级）、搜索（只保留有匹配的页面并显示数量、高亮）、面包屑、项目级标识（`.omni/settings.json`）；IDEA 应用模型：输入框 / 下拉 / 开关需「应用」或「确定」，未应用的页面有标记，「N 个页面有未应用的修改」，切页不丢，取消 / Esc 放弃；可预览的设置（主题、强调色、审批策略、工具窗口位置、Blame 等）即时生效；⌘⏎ 等于确定；settings.json 编辑（保存前校验）；逐项「已修改」标记与单项撤销；设置 ID；「有改动 / 项目级」筛选；导出（不含密钥）/ 导入 / 恢复默认；页面清单见 4.21 | 4.21 | 搜索 `sftp.doubleClick` 切到「SSH 与 SFTP」并高亮 |

**快捷键、多语言、代码导航、分支弹窗、右键菜单、工作区（PRD 4.13–4.18）**

| 需求 | 规则要点 | 设计 | 验收预期 |
|---|---|---|---|
| 快捷键 4.13 | 默认 GoLand 键位，macOS 与 Windows/Linux 两套；Agent 专属：⌘N 新线程、⌘I 提问、⌃⌥M 模型、⌘⇧↩ 批准、⌘. 中断、⌃⌥W 工作流、⌃⌥A 自动化、⌃⌥S / Ctrl+Alt+Shift+B 线程侧栏、⌃⌥P 收起 Agent | 4.22 | 自定义与已有冲突时提示并允许覆盖或取消；所有动作可在 SE「操作」中执行 |
| 多语言 4.14（F-LG-01~13） | Go、TS/JS 内置；Java/Kotlin、Python 通过语言包（Open VSX 扩展组合）；Shell、SQL、YAML、JSON、TOML、Proto、Dockerfile P1；Rust、C/C++、PHP、Ruby、C# P2；按标志文件识别；状态栏语言服务状态（绿 = 就绪，黄 = 未安装语言包）；横幅一键安装，**无需重启**；未装时只有高亮；SDK / 解释器 / Node 版本按项目选择；Gradle / Maven / pyproject / package.json 导入（P1）；装订区运行 + 覆盖率；统一调试界面，默认端口 Java 5005 / Python 5678 / Node 9229；缺语言包保护；Agent 调用 LSP 工具（P1）；每项目一个语言服务实例、空闲 15 分钟休眠；不使用仅限微软产品的扩展（Pylance、C# Dev Kit），用 basedpyright、OmniSharp + netcoredbg 代替 | 4.10 | 无 Java 语言包时打开 Gradle 项目显示安装横幅；安装后不重启即可补全、运行、调试测试；卸载后配置保留但不能运行 |
| 代码导航 4.15（F-NV-01~18） | ⌘B 声明（在声明处改为显示用法）；⌥⌘B 实现（单个直接跳，多个弹列表，测试中的实现标「测试」排后）；⌘U 超方法；⌘⇧B 类型声明；⌥Space 快速定义（≤ 15 行）；⌘ 悬停下划线；装订区 ↓「有实现」/ ↑「实现了 X」；⌥⌘F7 弹出用法（实现 / 生产 / 测试 / 注释 / 字符串五组）；⌥F7 查找窗口（按类别 → 目录 → 文件分组，最多 8 个标签，预览 ±6 行）；测试识别规则（见 4.11）；生产用法区分读写；在实现方法上默认按基方法查找；文件内高亮；⌘[ / ⌘] 导航历史（按项目，精确到列）；右键「转到」菜单；让 Agent 评估修改影响；依赖源码只读打开，不猜测跳到同名符号 | 4.11 | Go 示例：`h.svc.Refund` 上 ⌥⌘B 列出 `(*service).Refund` 与「测试」`(*fakeService).Refund`；跳转 P95 ≤ 300 ms |
| 分支弹窗 4.16（F-BR-01~08） | 单击分支只打开操作菜单，不签出；搜索分支和操作；最近 / 本地 / 远程 / 标签分组，前缀分组、收藏；↓N / ↑N、跟踪分支、Worktree 标记；按分支类型给出不同操作菜单；签出前确认：有未提交改动或有线程在当前工作区运行 / 待批准时，提供智能签出（储藏后恢复）、在新 Worktree 中签出（有线程受影响时默认）、强制签出；已在其他 Worktree 签出的分支不能签出 / 删除；删除前提示未合并提交 | 4.14 | 智能签出后提示「已储藏 7 个改动 → 签出 'main' → 已恢复改动，无冲突」 |
| 右键菜单 4.17（F-CM-01~05） | 菜单在鼠标位置，被右键对象加框高亮；二级菜单（→ / ← / Esc，靠右边缘向左展开）；↑↓⏎，菜单项快捷键在菜单打开时直接生效；「让 Agent…」只把上下文放进输入框不直接发送；危险操作红色 + 确认并说明能否恢复；线程、项目、文件、目录、编辑器标签、变更树、代码区、HTTP 文件树、SFTP、设置行各有菜单 | 4.22 | 右键 `calc_test.go` 的「让 Agent…」子菜单没有「编写单元测试」 |
| 工作区 4.18（F-WS-01~26） | 工作区 = 项目 + 工作目录（主工作树 / Worktree / 云端）；右侧一次只显示一个工作区；打开线程时右侧跟随并恢复该工作区的标签 / 光标 / 文件树，提示「返回」；主动切工作区时左侧打开其上次线程；后台线程不抢焦点；锁定（P1）；一个窗口一个工作区，新窗口默认锁定（P1）；云端工作区只读（P2）；IDE 状态按工作区保存在内存，切换不读盘；切走后运行 / 调试在后台继续，状态栏显示；按内容哈希缓存索引，同一项目的 Worktree 共用基础索引；语言服务分档（当前常驻、最近 N=2 保持、其余休眠，超内存预算停最久未用）；写入保护：同一工作区同一时间只允许一个线程写（新 Worktree / 排队 / 只读运行）；附加工作区（只读 / 可写）；并行尝试 2–4 个方案（子线程各自 Worktree，采用后合并其余归档、Worktree 回收） | 4.8 | 切到「保持运行」的工作区 ≤ 100 ms；切到休眠的工作区，文件树和缓存索引 ≤ 300 ms 可用 |

**权限、持久化、非功能（PRD 5–7）**

| 需求 | 规则要点 | 设计 | 验收预期 |
|---|---|---|---|
| 权限模式 5.1 | 只读：只读文件和只读命令；需批准（默认）：编辑文件自动，命令 / 网络 / 推送需批准；自动：Worktree 内全部自动，推送和生产资源仍需批准；完全访问：不再询问（需二次确认）。可按线程、工作流节点、运行配置分别设置 | 4.7 | 各模式行为与左列一致 |
| 策略 5.2 | 受保护路径（`.env*`、`**/secrets/**`、`deploy/prod/**`、`go.sum`）Agent 不可写；命令白名单（`go test`、`make test`、`make lint`、`git status`、`git diff`、`go vet`）；始终拒绝（`rm -rf /`、`git push --force`、`kubectl delete`、`DROP TABLE`）；生产资源：Agent 只读，写操作必须人工审批，**不可关闭**；沙箱：macOS Seatbelt、Docker、无；密钥存钥匙串 | 4.7 | 完全访问模式下对生产数据源的写操作仍弹审批 |
| 审计 5.3（建议） | 记录 Agent 执行的命令、审批（谁、何时、批准 / 拒绝）、访问的生产资源，本地可查 | 4.7、5.4 | 审计日志可按线程筛选 |
| 持久化 6 | 见第五章 | 五 | 重启后布局、工作区、线程恢复 |
| 非功能 7 | 见 2.1；扩展宿主、CLI 子进程崩溃自动重启；Agent 运行中重启后恢复线程状态；统计默认匿名可关；单个语言服务建议 ≤ 1.5 GB | 4.24 | 杀掉扩展宿主进程后编辑器和 Agent 继续可用 |

### 2.3 因「不使用 WebView」带来的范围变化

**决策（2026-12-08 已确定）**：坚持原生 UI。不采用「主界面原生、只给 VS Code 扩展 Webview 和 Markdown / Mermaid 预览开 WebView」的折中方案。理由：IDE 最吃重的编辑器、终端、Diff 和流式对话在原生 UI 下性能更稳，三个平台渲染一致（不受 Linux WebKitGTK 的限制）；只用 Go 一种语言、一个进程，没有前后端通信层，可以直接复用 agent-desk；不渲染 HTML，Agent 输出和响应内容不会被当作脚本执行。代价：原型只作交互参考，界面需用 Go 重写；依赖 Webview 的扩展能力不可用；画布、图表等富展示需自行绘制；对 mygo（0.x）的依赖更深。

| PRD 内容 | 处理 | 状态 |
|---|---|---|
| 1.4 / F-EX-02「VS Code 扩展 Webview」 | **不支持** Webview、Custom Editor、Notebook 渲染器。扩展兼容性标签增加「需要 Webview（不可用）」；依赖 Webview 的扩展（如 GitLens 的图形面板）只保留其非 Webview 部分（命令、树视图、装饰） | 已确定，PRD v0.7.3 已同步 |
| 线程中的 Markdown、代码块、图片 | 用 mygo `ui` 的 markdown / richtext 组件原生渲染；代码块用编辑器的高亮器；不支持 Markdown 中的原始 HTML、Mermaid 渲染（显示源码） | 建议 |
| MCP / 模型网关的 OAuth 登录 | 打开系统浏览器 + `omni://` 深链回调（mygo 支持 deep link），不在应用内嵌登录页 | 建议 |
| HTML 预览、浏览器类工具 | 不提供应用内网页预览；Agent 的「浏览器」工具通过 MCP（如 Playwright）在外部浏览器中运行 | 建议 |
| 工作流画布、图表（用量） | 用 `ui` 的 canvas / chart 组件原生绘制 | 建议 |

### 2.4 非目标（本期）

- 不自研模型、不做云端中转（PRD 1.4）。
- 不追求 VS Code 扩展 API 100% 兼容；不实现 Webview（见 2.3）。
- 不做多人实时协同编辑。
- 云端运行环境（F-TH-03 云端、F-WS-08）依赖 PRD 待确认问题 1，本方案只预留 `Target` 抽象，不做实现设计。

---

## 三. References

| 资料 | 位置 / 说明 |
|---|---|
| 交互原型 | [prototype/](../prototype/)；文件对照见 PRD 10.1（`layout.js` 布局、`http.js` HTTP、`jsonview.js` JSON 查看器、`sftp.js` SFTP、`nav.js` 代码导航、`workspace.js` 工作区等）|
| mygo v0.10.0 | 本机 `~/go/pkg/mod/github.com/egoist/mygo@v0.10.0`：`docs/`（getting-started、architecture、native.md、native-modules.md、menus、windows、i18n、distribution、updates）、`ui/`（原生组件）、`ui/editor/`（代码编辑器、DiffView、LSP 钩子）、`plugins/terminal/`（终端，libghostty-vt）、`plugins/sqlite/`、`secrets.go`（系统凭据库）、`watch.go`（文件监听）|
| agent-desk | 本机 `/Users/liuming/workspace/agent-desk`：已有的 mygo 原生 UI 应用，`internal/agent`（Driver 接口、事件、审批、权限、用量）、`internal/claude`、`internal/codex`、`internal/antigravity`（ACP）、`internal/gitx`、`internal/mcpserver`、`internal/jsonrpc`、`internal/proc`、`internal/store`；发布流程 `scripts/release.sh`。本方案的 Agent、Git、MCP、发布部分以它为基础复用 |
| 协议 | LSP 3.17（metaModel.json 生成类型）；DAP（`github.com/google/go-dap`）；ACP（Agent Client Protocol）；MCP（`github.com/modelcontextprotocol/go-sdk`）；Codex app-server JSON-RPC；Claude Code `--output-format stream-json` |
| 文件格式 | JetBrains HTTP Client（`.http`、`http-client.env.json`、`http-client.private.env.json`）；Open VSX（`.vsix`）|

---

## 四. Design Overview

### 4.1 总体架构

**进程模型**：一个 Omni 主进程（Go，mygo 原生 UI + 全部核心服务），其余能力都放到子进程或远端，通过标准协议通信。

```mermaid
flowchart LR
  subgraph Main["Omni 主进程（Go 1.27 + mygo）"]
    UI["UI 层<br/>ui / ui/editor / plugins/terminal"]
    Store["状态与持久化<br/>state.Store · SQLite · JSON 文件"]
    Core["核心服务<br/>workspace · agent runtime · policy · git · runcfg<br/>lsp/dap client · db · ssh · http · automation · workflow"]
    MCPS["Omni IDE MCP 服务器<br/>（IDE 能力开放给 Agent）"]
    UI <--> Store
    UI <--> Core
    Core <--> Store
    Core --- MCPS
  end
  Core -- "stream-json / app-server JSON-RPC / ACP" --> CLI["CLI Agent 子进程<br/>Claude Code · Codex · Gemini"]
  Core -- "HTTPS (SSE)" --> API["模型 API<br/>Anthropic / OpenAI 兼容 / 公司网关"]
  CLI -- "MCP stdio" --> MCPS
  Core -- "LSP (stdio)" --> LS["语言服务<br/>gopls · tsserver · jdtls · basedpyright"]
  Core -- "DAP" --> DA["调试适配器<br/>dlv dap · java-debug · debugpy · js-debug"]
  Core -- "JSON-RPC" --> EH["扩展宿主（Node.js）<br/>v1.0"]
  Core -- "PTY" --> Proc["用户程序 / Shell / 运行配置"]
  Core -- "git CLI" --> Git["git"]
  Core -- "SSH / SFTP" --> Hosts["远程主机"]
  Core -- "pgx / mysql / clickhouse" --> DB["数据库"]
  Core -- "长连接 / 轮询 / Relay" --> Bots["Slack · 飞书 · 钉钉 · GitHub · Webhook Relay"]
```

要点：

1. **UI 与服务同进程**，服务在后台 goroutine 工作，结果通过 `Window.Update(func())` 回到 UI 线程，再 `Invalidate` 重绘（mygo 的线程模型：视图函数可能被多次调用，不能在视图里做副作用）。
2. **所有可能崩溃或占内存的东西都是子进程**：CLI Agent、语言服务、调试适配器、扩展宿主、用户程序。统一由 `proc.Supervisor` 管理（重启退避、内存采样、随工作区休眠）。
3. **Omni 自带一个 MCP 服务器**（同一个二进制的 `omni mcp` 子命令，stdio），把 IDE 能力（LSP 查询、运行配置、调试状态、数据库、HTTP、SSH、终端）以工具的形式提供给 CLI Agent；API 模型直接在进程内调用同一组工具。两条路径都经过同一个策略网关（4.7）。

### 4.2 技术选型

| 领域 | 选型 | 说明 | 状态 |
|---|---|---|---|
| UI | mygo `ui`：Split / SplitVertical、Tabs、Toolbar、Tree、Table、GridView、List、Menu、Popover、Tooltip、Toast、Combobox、Canvas、Chart、Markdown、Richtext、DragDrop | 原生 GPU 绘制，无 cgo；immediate-mode 视图函数 | 已确认（用户指定） |
| 代码编辑器 / Diff | mygo `ui/editor`：`Buffer`、`State`、`View`、`DiffView` / `DiffState` | 只渲染可见行；多光标、折叠、查找替换、片段、撤销事务、`EditRemote`（外部编辑）、`SetSuggestion`（幽灵文本）、`SetInlays`、`SetDiagnostics`、`GutterMarks`；LSP 只提供回调钩子，客户端由 Omni 实现 | 已确认（API 见本机源码） |
| 终端 | mygo `plugins/terminal`（libghostty-vt，运行时加载，无 cgo；自带 PTY，含 Windows ConPTY） | 支持 Kitty 键盘协议、OSC 7/8/52、滚动缓冲、搜索；`Options.Conn` 可以接入任意字节流（用于 SSH 与运行配置控制台） | 已确认 |
| 凭据 | `mygo.Secrets`（macOS 钥匙串 / Windows 凭据管理器 / Linux Secret Service） | Linux 无 Secret Service 时返回 `ErrUnsupported`，需降级方案（8.3） | 已确认 |
| 本地数据库 | mygo `plugins/sqlite`（Zig 原生模块，预编译，无 cgo） | 线程索引、收件箱、用量、审计索引、符号缓存；具体 Go API 以插件为准，备选 `modernc.org/sqlite` | 建议 |
| 文件监听 | `mygo.WatchFiles` | 文件树刷新、外部修改检测、文件监听触发器 | 已确认 |
| Agent 接入 | 复用 agent-desk `internal/agent`、`claude`、`codex`、`antigravity`（ACP） | Claude Code：`--input-format/--output-format stream-json`、`--permission-prompt-tool`、`--mcp-config`、`--resume`；Codex：app-server `thread/start`、`turn/start`、`turn/interrupt`、`item/*`、`item/commandExecution/requestApproval`、`item/fileChange/requestApproval`；ACP：`session/new`、`session/prompt`、`session/update` | 已有实现，建议复用 |
| MCP | `github.com/modelcontextprotocol/go-sdk` | 客户端（连接用户配置的服务器）+ 服务端（Omni IDE 工具） | 建议（agent-desk 已用 v1.8.0） |
| LSP / DAP | 自研 LSP 客户端（类型由 LSP 3.17 metaModel 生成）；`github.com/google/go-dap` | 复用 agent-desk `internal/jsonrpc` 的 Content-Length 帧 | 建议 |
| Git | 调用 `git` CLI（agent-desk `internal/gitx`） | worktree、stash、blame、log graph、暂存都用 porcelain 输出解析 | 建议 |
| SSH / SFTP | `golang.org/x/crypto/ssh`（含 `agent`、`knownhosts`）、`github.com/pkg/sftp`、`github.com/kevinburke/ssh_config` | 纯 Go | 建议 |
| 数据库驱动 | `github.com/jackc/pgx/v5`、`github.com/go-sql-driver/mysql`、`github.com/ClickHouse/clickhouse-go/v2` | 纯 Go | 建议 |
| HTTP 脚本 | `github.com/dop251/goja`（纯 Go JS 引擎） | 执行 `> {% %}` 响应处理脚本 | 建议 |
| Shell 命令解析 | `mvdan.cc/sh/v3/syntax` | 拆分管道 / `&&`，逐条匹配命令白名单和拒绝列表 | 建议 |
| 定时 | `github.com/robfig/cron/v3` | 5 段 Cron + 时区 | 建议 |
| YAML | `gopkg.in/yaml.v3` | 工作流、语言包清单 | 建议 |
| Linux 沙箱 | `github.com/landlock-lsm/go-landlock` | PRD 只列 macOS Seatbelt / Docker / 无，Linux 方案待确认 | 建议 |
| 打包 / 更新 | `go tool mygo build`（dmg、deb/rpm、Windows 安装包）、mygo updater（签名自动更新） | 与 agent-desk 的 `scripts/release.sh`、GitHub Actions 一致 | 建议 |

运行时外部依赖：`git`（必需）；各语言工具链（Go、JDK、Python、Node）使用用户机器上的；扩展宿主和 TS / Python 语言服务需要 Node.js（是否随 Omni 分发待确认，8.3）。

### 4.3 代码组织

参照 agent-desk 的布局，单模块单二进制：

```text
omni/
├── main.go                    // embed mygo.json；子命令：(默认) 启动 UI、mcp、hook
├── mygo.json                  // 应用标识、图标、打包配置
├── locales/{zh-CN,en}.json    // i18n，go tool mygo generate → catalog_gen.go
├── internal/
│   ├── app/                   // 启动、单实例、深链、窗口注册表、全局 Action 注册
│   ├── state/                 // Store、事件总线、选择器（UI 只读快照）
│   ├── view/                  // 全部原生 UI
│   │   ├── shell/             // 标题栏、状态栏、侧栏、Agent 快捷栏、Search Everywhere、切换器、通知
│   │   ├── dock/              // 停靠布局引擎（4.5）
│   │   ├── thread/            // 线程视图、输入框、上下文标签、审批卡片、计划块
│   │   ├── tools/{project,changes,git,debug,db,ssh,http,find,terminal}/
│   │   ├── jsonview/          // JSON 查看器（数据库与 HTTP 共用）
│   │   ├── settings/  workflow/  automation/  extensions/  menus/  branchpopup/
│   │   └── widgets/           // 通用：菜单（二级、键盘）、文件树、确认框、拖放落点
│   ├── workspace/             // 工作区模型、跟随 / 锁定、写入锁、按工作区的 IDE 状态
│   ├── agent/                 // Driver 接口、事件、线程引擎、上下文标签、用量与成本
│   │   ├── claude/ codex/ gemini/ apimodel/   // 各 Driver
│   │   └── tools/             // Omni 工具定义（API 模型与 MCP 服务器共用）
│   ├── policy/                // 权限模式、策略、沙箱、审计
│   ├── mcp/                   // MCP 客户端管理 + Omni IDE MCP 服务器
│   ├── editorx/               // 文档模型、.http 语言、装订区标记、Agent 改动跟踪
│   ├── lsp/  dap/             // 协议客户端
│   ├── langpack/              // 语言识别、语言包清单与安装、SDK 选择、语言服务分档
│   ├── nav/                   // 代码导航、用法分类、导航历史
│   ├── index/                 // 文件索引、符号缓存（内容哈希）、全文搜索
│   ├── runcfg/                // 运行配置类型、命令行生成、执行前任务、进程控制台
│   ├── gitx/                  // git CLI 封装（复用 agent-desk）、worktree 池、blame
│   ├── db/{pg,mysql,ch}/      // 数据源、访问级别、SQL 分类、方言表达式
│   ├── ssh/                   // 连接池、终端、SFTP、端口转发、传输队列
│   ├── httpc/                 // .http 解析、环境、变量、脚本、发送
│   ├── automation/            // 定时器、触发器、Bot 连接器、收件箱
│   ├── workflow/              // YAML 模型、DAG 执行器
│   ├── exthost/               // Open VSX、扩展安装、Node 扩展宿主桥（v1.0）
│   ├── skills/                // 技能发现与注入
│   ├── settings/              // 设置注册表、应用模型、settings.json
│   ├── keymap/                // 键位方案、冲突检测、双击 Shift
│   ├── secrets/               // mygo.Secrets 封装、钥匙串引用解析
│   ├── proc/                  // 子进程监督（复用 agent-desk）
│   └── store/                 // 原子 JSON 文件、SQLite、迁移
└── scripts/release.sh
```

依赖方向：`view → state → 各服务`；服务之间只通过接口依赖（如 `agent/tools` 依赖 `nav.Navigator`、`runcfg.Runner` 接口），便于测试。

### 4.4 UI 层与状态管理

mygo 是 immediate-mode：视图函数每帧根据状态构建元素树，不保存元素引用；身份用 `c.Key` / `ItemKey` 维持，交互状态（滚动、展开）绑定到稳定的句柄上。Omni 采用「单一 Store + 不可变快照 + Action」：

**建议实现**（`internal/state`）：

```go
// Store 是唯一可写的应用状态；UI 只读快照，修改一律走 Dispatch。
type Store struct {
    mu   sync.RWMutex
    s    *Snapshot          // 不可变快照，写时复制
    subs []func(*Snapshot)
    win  func(fn func())    // = mygo.Window.Update，切回 UI 线程
}

func (st *Store) Dispatch(a Action) {
    st.mu.Lock()
    next := reduce(st.s, a) // 纯函数：旧快照 + Action → 新快照
    st.s = next
    st.mu.Unlock()
    st.win(func() {})       // 让窗口在 UI 线程上重绘（Update 之后 mygo 会 Invalidate）
}

// 后台服务（Agent 事件、LSP 结果、传输进度）都通过 Dispatch 进入 Store。
func (st *Store) Get() *Snapshot { st.mu.RLock(); defer st.mu.RUnlock(); return st.s }
```

- **高频流式数据**（Agent 增量文本、终端输出、传输进度）不进 reduce，而是写入各自的环形缓冲，Store 只记版本号，按帧合并刷新（最多 60 次/秒），满足「首 token 额外延迟 ≤ 50 ms」。
- **主窗口结构**（伪代码，组件名以 mygo v0.10.0 为准）：

```go
func (a *App) root(c *ui.Context) {
    s := a.store.Get()
    ui.Column(c, func() {
        shell.TitleBar(c, s, a.act)                 // 项目 ▾ · 分支 ▾ · SE · 运行组件 · 布局 · 设置
        ui.Row(c, func() {                          // 主体
            if !s.Layout.AgentCollapsed {
                ui.Split(c, &a.lay.AgentWidth, func() {
                    shell.Sidebar(c, s, a.act)      // 项目 → 线程
                    thread.Main(c, s, a.act)        // 新线程页 / 线程 / 自动化 / 工作流 / 扩展
                }, func() { dock.IDE(c, s, a.lay, a.act) })
            } else {
                shell.AgentRail(c, s, a.act)        // F-GL-07
                dock.IDE(c, s, a.lay, a.act)
            }
        })
        shell.StatusBar(c, s, a.lay.Computed(), a.act)
    })
}
```

- **浮层**（对话框、Search Everywhere、切换器、快捷键速查、设置、运行配置对话框）用 mygo 的 popover / dialog 组件；设置和运行配置这类大对话框作为模态浮层，而不是独立系统窗口（与原型一致）。
- **主题**：深 / 浅两套 token（与原型 `styles.css` 的变量一一对应），切换只改 Store 中的主题字段，即时生效（F-GL-06）。
- **可访问性**：mygo `ui` 自带无障碍树（`access*`），所有自定义组件设置 role / label；全部操作可由键盘完成（PRD 7）。

### 4.5 布局与停靠系统（F-LY-01~08）

**数据模型**（`internal/view/dock`，持久化到 `~/.omni/layout.json`）：

```go
type Side uint8 // Main, Bottom, Right, Floating
type ToolID string // project changes git debug db ssh http find terminal

type Layout struct {
    Version        int                  `json:"version"`
    AgentCollapsed bool                 `json:"agentCollapsed"`
    SidebarHidden  bool                 `json:"sidebarHidden"`
    Docks          map[Side][]ToolID    `json:"docks"`    // 每个停靠区的标签顺序
    Active         map[Side]ToolID      `json:"active"`
    Hidden         map[Side]bool        `json:"hidden"`
    Floating       map[ToolID]Rect      `json:"floating"`
    Maximized      ToolID               `json:"maximized,omitempty"`
    Sizes          map[string]float32   `json:"sizes"`    // "agent.width" "dock.bottom" "dock.right" "debug.split" ...
    Touched        map[string]bool      `json:"touched"`  // 用户拖动过的分隔条
    Theme, DiffMode, DebugArrange string
}
```

**尺寸求解**：保存值（`Sizes`）与实际值分离。每帧根据窗口尺寸由纯函数求出实际尺寸和窄窗口标志，**不回写保存值**（窗口变大后恢复，F-LY-03）。

**建议实现**：

```go
type Computed struct {
    AgentW, IDEW, BottomH, RightW float32
    RightBelowMain  bool // ⑥ IDE 区 < 600px：右侧停靠区改到主区域下方
    IconOnlyHeaders bool // ③ 工具窗口 ≤ 520px：标题栏按钮只显示图标
    StatusLevel     int  // ⑤ 0 全部；1 (≤1280) 隐藏编码/缩进/键位文字；2 (≤1100) 运行时只显示模型名
}

const (agentMin, ideMin, mainMinH, mainMinW = 340, 340, 120, 220)

func Resolve(win Size, l Layout) Computed {
    var c Computed
    avail := win.W - sidebarW(l)
    // ① IDE 区和对话区都可以收窄到 340
    c.IDEW = clamp(l.Sizes["ide.width"], ideMin, avail-agentMin)
    c.AgentW = avail - c.IDEW
    if l.AgentCollapsed { c.IDEW, c.AgentW = avail-railW, 0 }

    ideH := win.H - titleH - statusH
    b := l.Sizes["dock.bottom"]
    if !l.Touched["dock.bottom"] { b = min(320, ideH*0.42) }   // 默认 min(320px, 42%)
    c.BottomH = clamp(b, 0, ideH-mainMinH)                      // 主区域至少 120px 高

    c.RightBelowMain = c.IDEW < 600
    if !c.RightBelowMain {
        c.RightW = clamp(l.Sizes["dock.right"], 0, min(c.IDEW-300, c.IDEW-mainMinW))
    }
    switch {
    case win.W <= 1100: c.StatusLevel = 2
    case win.W <= 1280: c.StatusLevel = 1
    }
    return c
}
```

- 规则 ②（标题栏文字截断）、③（≤ 520 px 只显示图标）、④（自动化卡片换行）、⑦（工具窗口内左侧列表宽 `clamp(140, 36%, 216)`，窗口 < 380 px 时改到上方并限高）、⑧（高度 < 380 px 提交区紧凑）由各组件根据自身获得的尺寸决定，不依赖全局状态；mygo 的 flex 布局支持 min / max 约束，组件内部用「宽度断点 → 变体」的方式实现。
- **拖动换位**：标签用 `ui` 的 draggable / drop；拖动时在四个停靠区和浮动区域显示落点提示（F-LY-02）。
- **浮动**：P0 为主窗口内的浮动面板（可拖动、可调整大小、不超出窗口）；拖出主窗口成为独立系统窗口放到 P1（mygo 支持多窗口）。
- **预设**（F-LY-05）就是一组预置 `Layout`；「恢复默认」= 载入默认 `Layout` 并清空 `Touched`。
- **验收自动化**：用 `ui.NewTester` 在 1000×545、1280×800、1440×900 下，对 9 个工具窗口 × 主区 / 底部 / 右侧 / 浮动 / 最大化逐一渲染，断言：任意两个兄弟区域不相交、按钮完整可见、文本行内不出现单字符换行、无横向滚动条（把原型的布局审计脚本移植为 Go 测试）。

### 4.6 Agent 运行时

#### 4.6.1 Driver 接口与事件

沿用 agent-desk `internal/agent/driver.go` 的设计（事件类型已在其中实现），Omni 增加推理强度、运行环境和 MCP 注入。**建议实现**：

```go
package agent

type Driver interface {
    ID() string                                  // "claude-code" | "codex" | "gemini" | "api:<providerID>"
    Detect(ctx context.Context) Availability     // 已连接 / 需登录 / 未安装(+安装命令) / 错误
    Models(ctx context.Context) ([]Model, error)
    Start(ctx context.Context, o StartOptions) (Session, error)
}

type Session interface {
    Send(ctx context.Context, t UserTurn) error  // 文本 + 上下文标签 + 附件
    Steer(ctx context.Context, text string) error // 运行中追加指令（Codex turn/steer；其他 Driver 排队）
    Interrupt() error                            // ⌘.
    Resolve(approvalID string, d Decision) error // 批准 / 拒绝
    Close() error
}

type StartOptions struct {
    ThreadID   string
    Resume     string          // 上次的 CLI 会话 ID，用于重启后恢复
    Workdir    string          // 工作区目录（主工作树或 Worktree）
    ExtraDirs  []AttachedDir   // 附加工作区（只读 / 可写），F-WS-22
    Model      string
    Effort     Effort          // low | medium | high | xhigh
    Permission PermissionMode
    MCP        []MCPServer     // 用户配置的 + Omni IDE MCP 服务器
    Skills     []SkillRef
    Env        []string        // 已剔除机密变量
    OnEvent    func(Event)     // SessionStarted, TurnStarted/Ended, ItemStarted/Delta/Completed,
                               // ApprovalRequested/Resolved, UsageReported, PermissionChanged, Notice
}
```

`Item` 的种类：用户消息、Agent 消息、推理摘要、计划（含步骤状态）、命令执行（输出增量）、文件改动（统一 diff）、工具调用（MCP / Omni 工具）、网络访问、审批。线程视图（F-TH-10~14）完全由 Item 序列渲染。

#### 4.6.2 各 Driver 的协议映射

| Omni | Claude Code（stream-json） | Codex（app-server） | Gemini CLI（ACP） | API 模型（`apimodel`） |
|---|---|---|---|---|
| 启动 | `claude -p --input-format stream-json --output-format stream-json --verbose --include-partial-messages --model --permission-mode --mcp-config --permission-prompt-tool mcp__omni__approve`（`--resume` 恢复） | `codex app-server`，`thread/start`（或 `thread/resume`） | `gemini --experimental-acp`，`session/new` | Omni 进程内 Agent 循环 |
| 发送 | 写入一行 user 消息 JSON | `turn/start` | `session/prompt` | Messages / Chat Completions 流式请求 |
| 增量 | `stream_event` / `assistant` 消息 | `item/agentMessage/delta`、`item/started`、`item/completed`、`turn/plan/updated` | `session/update` | SSE 事件 |
| 审批 | `--permission-prompt-tool` 调到 Omni MCP 的 `approve` 工具，阻塞直到用户决定 | `item/commandExecution/requestApproval`、`item/fileChange/requestApproval`（JSON-RPC 请求，回复决定） | `session/request_permission` | 工具执行前直接走策略网关 |
| 中断 | 发送 interrupt 控制消息 / 结束进程 | `turn/interrupt` | `session/cancel` | 取消 context |
| 用量 | result 消息中的 usage | `thread/tokenUsage/updated` | — | 响应 usage |

表中的命令行参数和方法名以 agent-desk 现有实现（`internal/claude`、`internal/codex`、`internal/antigravity`）和各 CLI 当前版本为准，CLI 升级时由回放测试发现变化。

检测（F-PV-01）：在 `PATH` 与常见安装位置查找 `claude`、`codex`、`gemini`、`qwen`，执行 `--version`；登录状态由各 CLI 的账号接口或首个会话的错误判断。

#### 4.6.3 API 模型 Driver（自定义 API）

用户配置的 Anthropic Messages / OpenAI 兼容接入没有自带的 Agent 循环，由 Omni 实现：系统提示（项目指令 AGENTS.md / CLAUDE.md、`~/.omni/AGENTS.md`、技能索引）+ Omni 工具集（`read_file`、`edit_file`、`search`、`exec`、`lsp_*`、`run_config`、`db_query`、`http_send`、`ssh_exec`…，定义在 `agent/tools`，与 MCP 服务器共用）+ MCP 服务器工具。每次工具调用先经过 4.7 的策略网关。

**建议实现**（循环骨架）：

```go
func (s *apiSession) runTurn(ctx context.Context, msgs []Message) error {
    for step := 0; step < s.maxSteps; step++ {
        resp, err := s.client.Stream(ctx, Request{Model: s.model, System: s.system, Tools: s.tools.Schemas(), Messages: msgs},
            func(d Delta) { s.emit(ItemDelta{ItemID: d.ItemID, Text: d.Text}) })
        if err != nil { return err }
        msgs = append(msgs, resp.Message)
        s.emit(UsageReported{Usage: resp.Usage})
        if len(resp.ToolCalls) == 0 { return nil } // 本轮结束
        for _, call := range resp.ToolCalls {
            v := s.policy.Decide(s.mode, call.Action(s.ws))      // 4.7
            if v.Ask { if d := s.awaitApproval(ctx, call, v); !d.Approved { msgs = append(msgs, denied(call, d)); continue } }
            if v.Deny { msgs = append(msgs, denied(call, v)); continue }
            out := s.tools.Run(ctx, call)                          // 结果中的机密已掩码
            msgs = append(msgs, toolResult(call, out))
        }
    }
    return ErrMaxSteps
}
```

连接测试（F-PV-03）：发一个 `max_tokens=1` 的请求，记录耗时或错误（401 → 「Key 无效」、404 → 「模型不存在」、超时 → 「网络不可达」）。

#### 4.6.4 线程引擎、上下文与恢复

- **线程记录**：每个线程一个只追加的事件日志 `threads/<id>/events.jsonl`（Item 与状态变化），加 SQLite 索引（标题、项目、工作区、状态、置顶、未读、归档、改动统计）。线程视图从事件日志重建。
- **上下文标签**（F-CP-04）：统一为 `ContextRef{Kind, Ref, Snapshot}`。发送时由 `agent/context` 渲染成文本附件：文件 / 选区（路径 + 行号 + 内容）、数据库（数据源 + Schema 摘要，按访问级别）、SSH（主机 + 策略）、HTTP（请求 + 响应，机密掩码）、断点 / 调试快照（调用栈、变量 JSON，深度与长度截断）、终端（最近 50 行）、Git（提交 / diff）、工作流、图片。
- **`/` 命令**：`/plan`（要求先出计划，计划块确认后再执行）、`/review`（把当前分支 diff 作为上下文）、`/test`（运行测试配置并把失败交给 Agent）、`/commit`、`/workflow`、`/schedule`（打开新建自动化对话框并预填）。
- **重启恢复**（PRD 7）：CLI 子进程随 Omni 退出；重启后，处于运行中的线程标为「已中断」，保留 CLI 的会话 ID，用户继续发送时以 `--resume` / `thread/resume` / ACP 会话恢复上下文；待批准的请求在恢复后重新显示。
- **用量与预算**：`UsageReported` 按「日 × 接入 × 模型」累加到 SQLite `usage` 表，费用按接入配置中的单价换算（订阅类 CLI 只记 token 和额度）；超过月预算的提醒阈值时通知，超出后按设置提醒或暂停新线程和自动化（工作流的单次成本上限见 4.19）。
- **创建 PR**（F-TH-16）：`gh pr create` 或 GitHub API（复用 agent-desk `gitx/pr.go`、`github.go`）。

#### 4.6.5 审批时序

```mermaid
sequenceDiagram
  participant CLI as CLI Agent（如 Codex）
  participant Drv as codex Driver
  participant Pol as policy.Gate
  participant Th as 线程引擎 / Store
  participant UI as 线程视图
  CLI->>Drv: item/commandExecution/requestApproval（cmd, cwd）
  Drv->>Pol: Decide(mode, Action{Exec, cmd, workspace})
  alt 始终拒绝 / 受保护路径
    Pol-->>Drv: Deny(原因)
    Drv-->>CLI: decision=decline
    Drv->>Th: Notice + 审计
  else 白名单 / 模式允许
    Pol-->>Drv: Allow
    Drv-->>CLI: decision=accept
  else 需要人工
    Pol-->>Drv: Ask
    Drv->>Th: ApprovalRequested（线程状态 → 待批准，状态栏计数 +1）
    Th->>UI: 审批卡片（⌘⇧↩ 批准）
    UI->>Th: 用户批准 / 拒绝
    Th->>Drv: Resolve(id, decision)
    Drv-->>CLI: decision
    Drv->>Th: ApprovalResolved + 审计（谁、何时、结果）
  end
```

### 4.7 权限、策略、沙箱与审计（PRD 5）

**策略判定**（`internal/policy`）。顺序决定正确性：始终拒绝 → 受保护路径 → 生产资源写操作（不可关闭）→ 权限模式。**建议实现**：

```go
type ActionKind uint8 // ReadFile, WriteFile, Exec, Network, Push, DBQuery, DBWrite, SSHExec, SFTPWrite, HTTPRequest, ExtCommand, RunConfig

type Action struct {
    Kind     ActionKind
    Argv     []string  // Exec：已用 mvdan.cc/sh 拆成多条简单命令后逐条判定
    Path     string    // WriteFile：相对工作区根
    Resource Resource  // 数据源 / 主机 / HTTP 环境 / 运行目标；Production 标记来自其分组或环境
    InWorktree bool
}

func (p *Policy) Decide(mode Mode, a Action) Verdict {
    if p.alwaysDeny(a) {                               // rm -rf /、git push --force、kubectl delete、DROP TABLE…
        return Deny("始终拒绝的操作")
    }
    if a.Kind == WriteFile && p.protected.Match(a.Path) { // .env*、**/secrets/**、deploy/prod/**、go.sum
        return Deny("受保护路径")
    }
    if a.Resource.Production && a.Kind.Writes() {       // 生产资源写操作：任何模式都要人工审批
        return Ask(Reason("生产资源写操作"))
    }
    switch mode {
    case ReadOnly:
        if a.Kind.Writes() || (a.Kind == Exec && !p.readOnlyCmd(a.Argv)) { return Deny("只读模式") }
        return Allow()
    case AskMode: // 默认
        switch {
        case a.Kind == ReadFile, a.Kind == WriteFile, a.Kind == DBQuery:
            return Allow()
        case a.Kind == Exec && p.allowlist.Match(a.Argv): // go test、make test、git status…
            return Allow()
        }
        return Ask(Reason(a.Kind.String()))
    case Auto:
        if a.Kind == Push { return Ask(Reason("推送")) }
        if a.InWorktree { return Allow() }
        return Ask(Reason("不在 Worktree 内"))
    case FullAccess:
        return Allow()
    }
    return Ask(Reason("未知"))
}
```

- 规则来源合并：内置默认 → 全局设置 → 项目 `.omni/settings.json` → 线程 / 工作流节点 / 运行配置覆盖。受保护路径和「始终拒绝」只能追加不能删除默认项以外的组织级规则（团队下发方式待确认，PRD 问题 2）。
- **CLI Agent 的兜底**：CLI 自己可能直接写文件（例如 Claude Code 的编辑工具在 `acceptEdits` 下不走审批回调），因此受保护路径同时写进沙箱配置（只读挂载 / Seatbelt deny），并由文件监听检测到违规写入时回滚该文件并在线程中提示。
- **沙箱**：

| 平台 | 方式 | 说明 |
|---|---|---|
| macOS | Seatbelt：`sandbox-exec -p <profile>` 启动 CLI 与命令 | profile 由模板生成：工作区（及可写附加工作区）可写、受保护路径只读、`~/.ssh` 等敏感目录不可读、网络按设置开关 |
| Linux | Landlock（内核 ≥ 5.13）限制文件写入；网络限制用 Landlock ABI v4 或不支持时提示 | PRD 未列，**待确认** |
| Windows / 任意 | Docker：把工作区挂载进容器执行命令 | 需要用户安装 Docker |
| 任意 | 无 | 设置中显式选择，界面提示风险 |

- **审计**（5.3）：`~/.omni/logs/audit.jsonl` 追加写，SQLite 建索引供「设置 › 数据与隐私」查询；SSH 写操作另写 `~/.omni/logs/ssh-audit.log`（PRD 6）。

### 4.8 工作区与 Worktree（PRD 4.18）

**模型**：

```go
type WorkspaceID string // = projectID + ":" + 工作目录的规范路径哈希

type Workspace struct {
    ID       WorkspaceID
    Project  ProjectID
    Kind     WSKind  // MainTree | Worktree | Cloud(P2)
    Dir      string
    Branch   string
    Tier     Tier    // Current | Warm | Dormant（语言服务分档）
    IDE      *IDEState // 内存中：标签、光标、拆分、文件树展开、导航历史、终端、运行 / 调试会话、HTTP 环境、暂存与提交信息
}

type WindowState struct {
    Workspace WorkspaceID
    Locked    bool        // F-WS-06
    Back      []WorkspaceID // 「返回」栈
}
```

- **跟随**（F-WS-03/04）：打开线程 → 若未锁定且线程的工作区 ≠ 当前，切换右侧到该工作区，并压入「返回」栈；同一工作区内切线程不提示。主动切工作区 → 左侧打开该工作区最近的线程。后台线程事件只更新侧栏状态点和通知（F-WS-05）。
- **切换性能**（≤ 100 ms）：`IDEState` 常驻内存，切换只替换 Store 中的「当前工作区」指针；文件树从缓存的目录快照渲染，`WatchFiles` 增量修正；打开的编辑器 `Buffer` 保留在内存（按 LRU 限制总量）。
- **后台进程**（F-WS-11）：运行 / 调试会话挂在工作区而不是视图上，切走后继续；状态栏聚合「后台：项目 › 工作区 · 调试中」。
- **写入锁**（F-WS-20）。**建议实现**：

```go
type WriteLocks struct {
    mu    sync.Mutex
    owner map[WorkspaceID]ThreadID
    queue map[WorkspaceID][]ThreadID
}

// Acquire 在线程开始一轮可写运行前调用。
func (l *WriteLocks) Acquire(ws WorkspaceID, th ThreadID) (ok bool, holder ThreadID) {
    l.mu.Lock(); defer l.mu.Unlock()
    if h, busy := l.owner[ws]; busy && h != th { return false, h }
    l.owner[ws] = th
    return true, ""
}

func (l *WriteLocks) Enqueue(ws WorkspaceID, th ThreadID) { l.mu.Lock(); l.queue[ws] = append(l.queue[ws], th); l.mu.Unlock() }

// Release 在线程本轮结束（完成、失败、被中断）时调用；返回下一个排队线程，由线程引擎自动开始。
func (l *WriteLocks) Release(ws WorkspaceID, th ThreadID) (next ThreadID, ok bool) {
    l.mu.Lock(); defer l.mu.Unlock()
    if l.owner[ws] != th { return "", false }
    delete(l.owner, ws)
    if q := l.queue[ws]; len(q) > 0 {
        next, l.queue[ws] = q[0], q[1:]
        l.owner[ws] = next
        return next, true
    }
    return "", false
}
```

`Acquire` 失败时，按设置「同一工作区有线程在写入时」：询问 / 自动新 Worktree / 排队；「只读运行」= 本轮以 ReadOnly 模式启动 Driver，不需要锁。「等待批准」也算持有锁。

- **Worktree 池**（F-WS-16、F-WS-26、F-AU-04）：`gitx.WorktreePool` 管理 `<设置位置>/omni-wt-<slug>`；上限默认 8；已合并的 Worktree 重置到新分支后复用（`git worktree` + `git checkout -B`）；未跟踪文件的处理待确认（PRD 问题 19）。创建后执行项目环境的初始化脚本（`.omni/environment.json`）。
- **共用基础索引**（F-WS-12）：符号缓存以「文件内容哈希」为键（4.11），同一项目的 Worktree 与主工作树内容相同的文件命中同一份缓存，只索引差异文件。
- **语言服务分档**（F-WS-13/14）：见 4.10.3。
- **附加工作区**（F-WS-22/24）：线程记录中保存 `Attached []{WorkspaceID, Writable}`；传给 Driver 的 `ExtraDirs`（Claude `--add-dir`、Codex 可写根、沙箱 profile 同步）；文件树底部显示额外根，标签带只读图标。
- **并行方案**（F-WS-26）：父线程创建 2–4 个子线程，各自 `WorktreePool.Acquire`，后台运行；结束后在各 Worktree 运行测试配置，收集通过与否和 `git diff --stat`；「采用」= 把子 Worktree 的提交 cherry-pick（或补丁应用）到父线程工作区，其余子线程归档、Worktree 归还池。
- **侧栏键盘浏览**（F-WS-09）：键盘在侧栏移动选中线程时，右侧切换用 300 ms 防抖（回车立即切换）。
- **后台工作区的诊断**（F-WS-15）：非当前工作区不向语言服务推送 didChange、不显示实时诊断；Agent 调用 `lsp_diagnostics` 时再对涉及的文件同步并计算；Agent 写文件后只增量更新改动文件的符号缓存。
- **同一项目的多个工作区**（F-WS-23）：文件树和变更面板顶部的切换条列出该项目已附加的工作区及各自的改动数，一次只显示一个；每个工作区分别提交、分别开 PR，PR 描述中互相链接。
- **对话中标出工作区**（F-WS-25）：命令执行和文件改动 Item 记录 `workspace` 字段；线程有多个工作区时，线程视图在每条记录上显示工作区标签。
- **新窗口**（F-WS-07）：`mygo.NewWindow` 打开第二个窗口，每个窗口一个 `WindowState`，所有窗口共享同一个 Store（同进程），所以侧栏、通知、审批天然同步（PRD 问题 18 的技术答案：可以同步，是否需要同步由产品决定）。已打开的工作区再次打开时聚焦对应窗口。

### 4.9 编辑器（F-ED-*）

基于 `ui/editor`：每个打开的文件一个 `Document{Buffer *editor.Buffer, URI, Version, Lang, SavedHash}`，每个编辑器视图一个 `editor.State`（同一文件拆分显示时共享 Buffer）。

| 需求 | 实现 |
|---|---|
| 打开 10 万行文件 ≤ 500 ms | 后台 goroutine 读文件并 `editor.NewBuffer`，完成后 `Window.Update` 挂到视图；编辑器只排版可见行 |
| 语法高亮 | 内置语言用 `editor.LanguageFor(filename)`；`.http` 不在内置列表，新增 `editorx/httplang`：一个 `editor.Language`（Tokenizer 按行着色请求行、头、`{{var}}`、`###`、`> {% %}`）；变量状态色（已解析 / 机密 / 动态 / 未定义）用 `TextBackgrounds` / `LineStyles` 叠加 |
| Agent 修改提示 F-ED-04 | Agent 写入的文件通过 `Buffer.EditRemote` 应用（不进入用户撤销栈，保留光标）；`editorx.ChangeTracker` 记录每行的改动来源（Agent / 用户），以 `GutterMarks` 不同颜色显示；顶部横幅「已被 Agent 修改 · 查看改动」 |
| 装订区运行图标、实现图标、断点 | `GutterMark` 只有颜色，没有图标。P0 用 `OnGutterClick(line)` 弹出菜单 + 颜色标记区分（断点红、运行绿、实现蓝绿）；图标形态需要 mygo 支持自定义装订区内容（8.3 待验证项，必要时向上游提交） |
| 行内调试值、Blame | `State.SetInlays([]editor.Inlay{{Offset, Text, Trailing: true, Ellipsis: "…"}})` |
| Agent 行内补全 F-ED-12 | 输入停顿 300 ms 后请求补全模型；结果用 `State.SetSuggestion` 显示幽灵文本，Tab 接受、⌥] 下一条；补全模型单独配置（低延迟 / 本地模型） |
| 编辑操作 F-ED-11 | 行注释、复制行、删除行用编辑器内置命令（`Language.LineComment`）；格式化走 LSP `textDocument/formatting`，Go 未就绪时退回 `gofmt` |
| 保存 | `Buffer.WriteTo` 写临时文件后原子重命名；保持原换行符（`LineEnding`）；保存时格式化 / 整理导入按「代码风格与保存」设置 |
| 外部修改 | `WatchFiles` 发现磁盘变化：未修改的 Buffer 直接 `EditRemote` 同步；已修改的提示冲突 |

### 4.10 语言服务、语言包与扩展宿主（PRD 4.14、F-EX-02）

#### 4.10.1 LSP 客户端与编辑器桥接

`internal/lsp` 实现 LSP 3.17 客户端：initialize 能力协商、文档同步（增量 didChange）、请求取消（`$/cancelRequest`）、进度、诊断推送、`workspace/configuration`。编辑器只暴露钩子，桥接代码如下。

**建议实现**（伪代码，mygo 方法签名以 v0.10.0 为准）：

```go
func (b *Bridge) Bind(st *editor.State, doc *Document) {
    st.OnCompletion = func(r editor.CompletionRequest) {
        b.async(doc, func(ctx context.Context, ls *lsp.Client) {
            items, err := ls.Completion(ctx, doc.URI, doc.Pos(r.Offset))
            if err != nil { return }
            b.ui(func() { st.ShowCompletions(toEditorCompletions(items, r)) })
        })
    }
    st.OnHover = func(r editor.HoverRequest) {
        b.async(doc, func(ctx context.Context, ls *lsp.Client) {
            h, _ := ls.Hover(ctx, doc.URI, doc.Pos(r.Offset))
            if h != nil { b.ui(func() { st.ShowHover(renderHover(h, b.implCount(doc, r.Offset))) }) }
        })
    }
    st.OnDefinition = func(off int) { b.nav.DeclarationOrUsages(doc, off) } // ⌘B / ⌘ 点击，4.11
    st.OnGutterClick = func(line int) { b.gutterMenu(doc, line) }          // 运行 / 调试 / 实现 / 断点
    b.onDiagnostics(doc.URI, func(ds []lsp.Diagnostic) {
        b.ui(func() { st.SetDiagnostics(toEditorDiagnostics(doc, ds)) })
    })
}
```

- **文档同步**：编辑器没有确认到「编辑回调」API 时，以 `Buffer.Version()` 变化为触发（每帧比较，防抖 50 ms），用 Buffer 的快照差异生成增量 didChange；这是 8.3 的待验证项之一。
- **未安装语言包时**（F-LG-03）：`Bind` 不设置回调，只保留高亮；状态栏黄色「未安装语言包」；跳转类操作提示安装（F-NV-18）。

#### 4.10.2 语言包

语言包 = 一组 Open VSX 扩展 + 一份 Omni 维护的**启动清单**，说明如何从扩展文件中启动语言服务、调试适配器和测试发现。P0 不依赖扩展宿主即可工作：

```yaml
# langpacks/java.yaml（建议格式，随 Omni 发布）
id: java
detect: ["build.gradle", "build.gradle.kts", "pom.xml"]
extensions: [redhat.java, vscjava.vscode-java-debug, vscjava.vscode-java-test, vscjava.vscode-gradle]
sdk: { kind: jdk, min: 17 }
lsp:
  command: ["${sdk.java}", "-Declipse.application=org.eclipse.jdt.ls.core.id1", "-jar",
            "${ext:redhat.java}/server/plugins/org.eclipse.equinox.launcher_*.jar",
            "-configuration", "${ext:redhat.java}/server/config_${os}", "-data", "${cache}/jdtls/${workspaceHash}"]
  initOptions: { bundles: ["${ext:vscjava.vscode-java-debug}/server/com.microsoft.java.debug.plugin-*.jar"] }
dap:
  # java-debug 以 jdtls 插件形式运行：通过 LSP executeCommand 启动调试会话并返回端口
  viaLspCommand: vscode.java.startDebugSession
  defaultPort: 5005
tests: { framework: [junit5, testng], runner: "./gradlew test --tests ${filter}" }
```

| 语言 | 语言服务 | 调试 | 说明 |
|---|---|---|---|
| Go（内置） | `gopls`（缺失时一键 `go install`） | `dlv dap` | 远程调试连接 `dlv --headless`（P2） |
| TS / JS（内置） | `typescript-language-server`（包装 tsserver） | js-debug（`dapDebugServer.js`） | 需要 Node |
| Java（语言包） | jdtls | java-debug（jdtls 插件） | 需要 JDK |
| Python（语言包） | `basedpyright-langserver`；Ruff `ruff server` 做格式化 / 检查 | `python -m debugpy.adapter` | 解释器按项目选择（`.venv` / uv / 系统） |

安装（F-LG-02）：从 Open VSX 下载 `.vsix`（zip）解压到 `~/.omni/extensions/<publisher.name-version>`，校验签名 / 哈希，生成清单中的路径；安装完成后 `langpack.Manager` 立即启动语言服务并重新 `Bind` 已打开的编辑器——**无需重启**。卸载后运行配置保留，运行时提示安装（F-LG-10）。

#### 4.10.3 资源控制与分档（F-LG-13、F-WS-13/14）

```go
type Tier uint8 // Current（常驻）、Warm（保持运行，降低优先级）、Dormant（休眠）

func (m *LSManager) Rebalance(now time.Time) {
    ws := m.workspacesByLastUse()               // 当前工作区在最前
    for i, w := range ws {
        switch {
        case i == 0:                     m.ensure(w, Current)
        case i <= m.cfg.WarmCount:        m.ensure(w, Warm)    // 默认 2
        default:                         m.ensure(w, Dormant) // 停进程，只保留符号缓存
        }
        if w.Tier != Current && now.Sub(w.LastUse) > 15*time.Minute { m.ensure(w, Dormant) }
    }
    for m.totalRSS() > m.cfg.MemoryBudget {      // 超预算：停最久未用的 Warm
        m.ensure(m.oldestWarm(), Dormant)
    }
}
```

Warm 进程在 macOS / Linux 用 `setpriority` 降低优先级；RSS 由 `proc.Supervisor` 定期采样，在「工作区与语言服务」面板显示。切到 Dormant 工作区：先用符号缓存支持搜索和跳转，状态栏显示「gopls 启动中 · 跳转先用缓存的索引」。

#### 4.10.4 VS Code 扩展宿主（v1.0）

PRD 要求扩展在独立 Node 进程运行，支持语言服务器、DAP、任务、树视图。完整实现 VS Code 扩展 API 的成本极高，建议分两层：

| 层 | 范围 | 阶段 |
|---|---|---|
| A. 启动清单（4.10.2） | P0 语言包，不运行扩展的 JS，只使用其中打包的服务器和适配器 | MVP |
| B. 扩展宿主 | Node 进程加载 `vscode` 模块的兼容实现（shim），通过 JSON-RPC 与 Omni 通信。实现子集：`commands`、`workspace`（配置、文件系统、文件监听）、`window`（输出通道、状态栏项、QuickPick / InputBox / 消息 → Omni 原生组件、TreeDataProvider → 原生 Tree）、`languages`（各 Provider 桥接到编辑器）、`debug`（DebugAdapterDescriptorFactory）、`tasks`、`env`、`Uri`、`EventEmitter`；**不实现** Webview、Custom Editor、Notebook、Authentication 以外的高级 API | v1.0 |

兼容性标签（F-EX-01）由静态分析给出：`package.json` 的 `contributes`、`activationEvents`，以及代码中是否调用 `createWebviewPanel` / `registerCustomEditorProvider` → 「完全兼容 / 部分兼容 / 需要 Webview（不可用）」。宿主崩溃由 Supervisor 重启（指数退避），期间编辑器和 Agent 不受影响。B 层的工作量和首批保证可用的扩展清单**待评审确认**（PRD 问题 5）。

### 4.11 代码导航（PRD 4.15）

数据来自 LSP：`definition`、`implementation`、`typeDefinition`、`references`、`documentHighlight`、`typeHierarchy`（supertypes / subtypes）、`documentSymbol`、`workspace/symbol`。Omni 负责交互统一和用法分类。

| 操作 | 实现 |
|---|---|
| ⌘B（F-NV-01） | `definition`；若结果位置 == 光标所在声明，改为「显示用法」 |
| ⌥⌘B（F-NV-02） | `implementation`；结果按「是否测试文件」排序（测试排后、标「测试」）；1 个直接跳，多个弹列表 |
| ⌘U（F-NV-03） | 优先 `typeHierarchy/supertypes` + 同名方法匹配；gopls 在具体方法上调用 `implementation` 即返回接口方法；jdtls 用其扩展命令 |
| 装订区实现图标（F-NV-07） | 文件打开后对 `documentSymbol` 中的接口 / 方法批量查询（后台、限流、缓存在符号缓存中） |
| 依赖中的符号 | LSP 返回的 `jar:` / GOROOT / `site-packages` 路径以只读文档打开；不做同名猜测 |

**用法分类**（F-NV-08/09/11）。LSP `references` 只返回真实引用，不含注释和字符串；注释 / 字符串组用「标识符全文搜索 + 词法判断」补充。**建议实现**：

```go
type UsageKind uint8 // Impl, Prod, Test, Comment, String
type Access uint8    // Read, Write

var defaultTestGlobs = map[Lang][]string{
    Go:     {"**/*_test.go"},
    Java:   {"**/src/test/**"}, Kotlin: {"**/src/test/**"},
    Python: {"**/tests/**", "**/test_*.py"},
    TS:     {"**/*.test.*", "**/*.spec.*", "**/__tests__/**"}, JS: {"**/*.test.*", "**/*.spec.*", "**/__tests__/**"},
}

func (c *Classifier) Classify(ctx context.Context, sym Symbol) (Groups, error) {
    var g Groups
    impls, _ := c.ls.Implementation(ctx, sym.Loc)             // 实现单独成组
    refs, _ := c.ls.References(ctx, sym.Loc, false)
    implSet := toSet(impls)
    for _, r := range refs {
        if implSet.Has(r) { continue }
        k := Prod
        if c.isTest(r.Path) { k = Test }                       // 默认规则 + 项目设置中追加的目录
        g.Add(k, r, c.access(ctx, r), c.enclosingFunc(ctx, r)) // 读写来自 documentHighlight 的 Kind；所在函数来自 documentSymbol
    }
    for _, hit := range c.text.SearchWord(ctx, sym.Name) {     // 全文搜索同名标识符
        switch c.lexer.ClassAt(hit) {                          // 用编辑器的 Tokenizer 判定 token 类型
        case TokComment: g.Add(Comment, hit, Read, "")
        case TokString:  g.Add(String, hit, Read, "")
        }
    }
    g.AddImpls(impls)
    return g, nil
}
```

- **按基方法查找**（F-NV-12）：在实现方法上查找时，先求超方法（⌘U 的逻辑），对超方法查找，并在结果头部注明「由 X 转到接口方法」。
- **流式结果**：引用结果按文件分批推送到「查找」窗口，1 s 内出首批（PRD 7）；全文搜索使用并行遍历（遵守 `.gitignore` 和「索引排除的目录」），检测到 `rg` 时优先调用。
- **符号缓存**（`internal/index`，F-WS-12、F-LG-11）：键 = 文件内容 SHA-256，值 = `documentSymbol` 结果，存 SQLite。Search Everywhere 的类型 / 符号页签、`@` 引用、文件结构在语言服务休眠时也能用。
- **导航历史**（F-NV-14）：每个项目一个栈 `[]Pos{File, Line, Col}`，⌘[ / ⌘]；保存在工作区状态中。

### 4.12 运行 / 调试配置与调试器（PRD 4.6、4.5.4）

**模型**：

```go
type RunConfig struct {
    ID, Name, Type string             // Type: go.build | go.test | go.remote | compose | npm | shell | java.app | junit | gradle | python | pytest | node | vitest | jest | http | compound
    AllowParallel  bool
    StoreAs        string             // 空 = 本机；否则项目内路径（默认 .omni/runConfigurations/<name>.json）
    Target         Target             // Local | AgentWorktree | SSH(host) | Docker(container)
    Env            []EnvVar           // EnvVar{Name, Value, Secret bool}；Secret 只存钥匙串引用
    BeforeLaunch   []Task             // build | goTool | make | docker | runConfig | agentCheck
    Log            LogOptions
    Agent          AgentAccess        // AllowRun, AllowDebugRead, Approve(never|remoteOnly|always), AutoAnalyzeOnFail
    Temporary      bool               // 装订区生成的临时配置
    Params         json.RawMessage    // 类型相关字段，由 Type 对应的 Kind 解析
}

type Kind interface {
    Validate(p json.RawMessage) []FieldError                       // F-RC-12
    CommandLine(p json.RawMessage, env Resolved) ([]string, error) // F-RC-04 预览与实际执行共用
    Debug(p json.RawMessage) (dap.LaunchSpec, error)               // F-RC-16
}
```

**命令行生成示例**（Go 测试，建议实现）：

```go
func (goTest) CommandLine(raw json.RawMessage, r Resolved) ([]string, error) {
    var p struct{ Kind, Package, Dir, File, Pattern string; ToolArgs []string }
    if err := json.Unmarshal(raw, &p); err != nil { return nil, err }
    args := []string{r.SDK.Go, "test"}
    args = append(args, p.ToolArgs...)                     // -race -count=1 …
    switch p.Kind {
    case "package":   args = append(args, p.Package)
    case "directory": args = append(args, "./"+filepath.ToSlash(p.Dir)+"/...")
    case "file":      args = append(args, "./"+filepath.ToSlash(filepath.Dir(p.File)))
    }
    if p.Pattern != "" { args = append(args, "-run", p.Pattern) } // 如 ^TestCalcRefund$
    return args, nil
}
```

- **执行**：`runcfg.Runner` 先执行 `BeforeLaunch`（任一失败则停止并在控制台显示），再在目标上启动进程。本地进程由 Omni 自己创建 PTY 并把字节流交给终端组件的 `Options.Conn`，这样 Omni 能同时：渲染带颜色的控制台、按日志设置写文件、给 Agent 保留环形缓冲（`run_config` 工具读取输出和退出码）。SSH 目标用 SSH 会话的 stdin/stdout 作为 Conn；Docker 目标用 `docker exec -it`。
- **复合配置**：并行启动子配置，停止时一起停。
- **再次运行**：按设置「先停止 / 同时运行 / 询问」；`AllowParallel=false` 时同名实例先停止。
- **失败交给 Agent**（F-RC-14）：退出码 ≠ 0 且开启时，把命令行、退出码、最后 N 行输出（机密已掩码）作为上下文发到当前线程。
- **存储为项目文件**：Omni 自有 JSON 格式（`.omni/runConfigurations/*.json`）；是否兼容 JetBrains `.run/*.run.xml` 待确认（PRD 问题 8）。

**调试**（`internal/dap`）：

```mermaid
sequenceDiagram
  participant UI as 调试工具窗口
  participant S as dap.Session
  participant A as 调试适配器（如 dlv dap）
  UI->>S: Start(LaunchSpec)
  S->>A: initialize → launch/attach
  A-->>S: initialized
  S->>A: setBreakpoints（每个文件） · setExceptionBreakpoints
  S->>A: configurationDone
  A-->>S: stopped(reason, threadId)
  S->>A: stackTrace → scopes → variables（懒加载，展开时再取）
  S-->>UI: 帧、变量树、行内值（SetInlays）
  UI->>S: next / stepIn / stepOut / continue / evaluate(⌥F8) / 监视
  UI->>S: 让 Agent 分析当前状态
  S-->>UI: Snapshot{当前行, 调用栈, 局部变量（深度 3、每值 ≤ 1 KB）} → 上下文标签
```

- 适配器启动：Go `dlv dap --listen=127.0.0.1:0`；Python `python -m debugpy.adapter`；JS `node dapDebugServer.js <port>`；Java 由 jdtls 的 `vscode.java.startDebugSession` 返回端口。默认端口（Java 5005、Python 5678、Node 9229）用于 attach 场景，可在配置中修改（F-LG-09）。
- 断点保存在工作区状态中，按文件路径 + 行号，编辑时随行移动（用 Buffer 的编辑偏移修正）。
- 调试面板布局（F-DB-06）：帧 / 变量用 `ui.Split`，宽度 < 560 px 时切换为 `SplitVertical`。

### 4.13 终端（F-TM-01/02）

- 使用 mygo `plugins/terminal`：`terminal.New(terminal.Options{Command: shell, Dir: ws.Dir, Env: env, ShellIntegration: true, Scrollback: n})`，`terminal.View(c, term)` 绘制。每个工作区保存自己的终端标签（F-WS-10），切走不关闭。
- 「交给 Agent」：取终端文本（插件的 `Text()` / `History()`，以插件文档为准）的最后 50 个非空行，作为终端上下文标签。
- 「Agent 是否可以读取终端输出」设置关闭时，`terminal_read` 工具返回拒绝。
- libghostty-vt 是运行时加载的原生库：`mygo build` 会把它打进应用；`go run` / 测试时下载到用户缓存。离线安装包需包含该库（发布检查项）。

### 4.14 变更、Git、分支弹窗与 Blame（PRD 4.5.2、4.5.3、4.7、4.16）

**Git 访问**：复用 agent-desk `internal/gitx`（调用 git CLI，解析 porcelain 输出），补充 log graph、blame、标签、cherry-pick、revert。所有 Git 操作在工作区目录执行，长操作（fetch、push、rebase）在后台并显示进度。

**变更面板**：

- 数据：`git status --porcelain=v2 -z` + `git diff --numstat`（已暂存 / 未暂存）得到文件列表和 ±；按线程筛选（F-CH-12）用线程事件日志中记录的「该线程写过的文件」求交集。
- 文件树（按目录分组 / 平铺）、复选框半选：目录状态 = 子文件暂存状态的聚合（全选 / 全不选 / 半选「—」）。勾选目录 = `git add -- <dir>`，取消 = `git restore --staged -- <dir>`。
- Diff：`editor.DiffView`，`DiffState{Layout: DiffSplit | DiffUnified}`，字符级行内高亮由其提供；大 diff 在后台比较。窄于阈值时并排视图换行并提示最大化（F-CH-05）。部分行暂存用 `DiffState.SelectedLines` 生成补丁后 `git apply --cached`。
- 审查评论（F-CH-03）：评论锚定到 `(path, side, line, hunk 内容哈希)`；「发给 Agent」把所有评论按文件整理成一条消息。
- 提交（F-CH-04）：提交信息可由 Agent 生成（以暂存的 diff 为上下文调用默认模型）；「提交并推送」= commit 后 push，推送受权限策略约束（Agent 发起时）。

**日志图**（F-GT-01）：`git log --format=%H%x00%P%x00%an%x00%at%x00%s --topo-order` 分页读取，列分配算法计算分支线，`ui` canvas 绘制；Agent 提交用提交信息中的 trailer（`Omni-Thread: <id>`）识别。

**分支弹窗与签出前确认**（F-BR-04/05）：

```mermaid
flowchart TD
  A[在分支菜单中点「签出」] --> B{分支已在其他 Worktree 签出?}
  B -- 是 --> B1[不可签出：显示「打开使用该 Worktree 的线程」]
  B -- 否 --> C{有未提交改动 或 当前工作区有线程运行/待批准?}
  C -- 否 --> D[git switch 分支]
  C -- 是 --> E["确认框：智能签出 / 在新 Worktree 中签出 / 强制签出<br/>有线程受影响时默认「新 Worktree」；可记住选择"]
  E -- 智能签出 --> F["git stash push -u -m omni-smart-checkout<br/>git switch 分支<br/>git stash pop"]
  F --> G{pop 冲突?}
  G -- 否 --> H[提示：已储藏 N 个改动 → 签出 → 已恢复，无冲突]
  G -- 是 --> I[保留 stash，打开冲突解决视图]
  E -- 新 Worktree --> J[git worktree add 路径 分支 → 新工作区，右侧切换过去]
  E -- 强制签出 --> K["二次确认（不可恢复）→ git switch --discard-changes"]
```

- 分组、收藏、折叠状态存本机（`~/.omni/branch-popup.json`）；↓N / ↑N 来自 `git for-each-ref --format='%(upstream:track)'`。
- 删除前用 `git log <branch> --not <upstream 或 当前>` 计算未合并提交数（F-BR-08）。

**Blame**（4.7）：打开文件且开启时运行 `git blame --incremental` 后台解析，未提交行按 ChangeTracker 区分「Agent · 未提交」；结果按行缓存，用 `SetInlays`（Trailing）显示当前行或每个代码块首行；点击打开详情卡片（`git show --stat`）。

### 4.15 数据库与 JSON 查看器（PRD 4.5.5）

- **连接**：pgx（PostgreSQL）、go-sql-driver/mysql、clickhouse-go；连接参数存项目或全局设置，密码存钥匙串；经 SSH 跳板时复用 4.16 的端口转发。
- **访问级别**（F-DS-01）：`ReadOnly | WriteNeedsApproval | Unrestricted | SchemaOnly`。只读的硬保证不靠解析 SQL，而是**在只读事务中执行**：PostgreSQL `BEGIN READ ONLY`、MySQL `START TRANSACTION READ ONLY`；ClickHouse 设置 `readonly=1`。另外用词法分析识别首个关键字做提示和审批分类（DML / DDL → 写操作）。生产数据源对 Agent 永远只读（4.7）。
- **结果**：流式读取，默认每次获取行数按设置；`ui.Table` 虚拟化渲染；列头显示类型；NULL 单独样式。
- **自然语言查询**（F-DS-04）：把 Schema 摘要（表、列、类型、注释，按访问级别过滤）作为上下文请 Agent 生成 SQL，显示在控制台由用户确认执行。

**JSON 查看器**（`view/jsonview`，数据库和 HTTP 共用）：树 / 表格 / 文本三种视图；大文档（几 MB）先在后台解析为节点数组，树视图按需展开（虚拟列表）。JSONPath 与方言表达式。**建议实现**：

```go
type Seg struct { Key string; Index int; IsIndex bool }

func JSONPath(p []Seg) string { // $.operator.name / $.items[1].sku
    var b strings.Builder; b.WriteString("$")
    for _, s := range p {
        if s.IsIndex { fmt.Fprintf(&b, "[%d]", s.Index) } else if isIdent(s.Key) { b.WriteString("." + s.Key) } else { fmt.Fprintf(&b, "[%q]", s.Key) }
    }
    return b.String()
}

// Expr 生成取值表达式；leaf 为叶子节点的 JSON 类型（string/number/bool/object/array）。
func Expr(d Dialect, col string, p []Seg, leaf JSONType) string {
    switch d {
    case Postgres: // ext->'operator'->>'name'；items->1->>'sku'（quoteIdent 只在列名需要时加双引号）
        var b strings.Builder; b.WriteString(quoteIdent(col))
        for i, s := range p {
            op := "->"
            if i == len(p)-1 && leaf.Scalar() { op = "->>" }   // 叶子取文本
            if s.IsIndex { fmt.Fprintf(&b, "%s%d", op, s.Index) } else { fmt.Fprintf(&b, "%s'%s'", op, sqlEscape(s.Key)) }
        }
        return b.String()
    case MySQL: // ext->>'$.operator.name'
        op := "->"; if leaf.Scalar() { op = "->>" }
        return fmt.Sprintf("%s%s'%s'", quoteIdent(col), op, sqlEscape(JSONPath(p)))
    case ClickHouse: // JSONExtractString(ext, 'operator', 'name')；数组下标从 1 开始
        fn := map[JSONType]string{String: "JSONExtractString", Number: "JSONExtractFloat", Bool: "JSONExtractBool"}[leaf]
        if fn == "" { fn = "JSONExtractRaw" }
        args := []string{quoteIdent(col)}
        for _, s := range p {
            if s.IsIndex { args = append(args, strconv.Itoa(s.Index+1)) } else { args = append(args, "'"+sqlEscape(s.Key)+"'") }
        }
        return fn + "(" + strings.Join(args, ", ") + ")"
    }
    return ""
}
```

「按此值筛选」（F-DS-10）= 在当前 SQL 的 WHERE 末尾追加 `AND <Expr> = <字面量>`（没有 WHERE 时插入），并重新执行，例如 `AND items->1->>'sku' = 'C-007'`。「解析 JSON」只改变查看器中的节点，不改数据。大 JSON 分页与脱敏策略待确认（PRD 问题 21）。

### 4.16 SSH 与 SFTP（PRD 4.5.6）

- **连接**：读取 `~/.ssh/config`（Host、HostName、User、Port、IdentityFile、ProxyJump）；认证顺序：ssh-agent → IdentityFile（口令存钥匙串）→ 密码（钥匙串）；`knownhosts` 校验，未知主机弹指纹确认；keepalive 与自动重连按设置。同一主机的终端、SFTP、端口转发复用一个 `ssh.Client`。
- **主机策略**（F-SH-01）：生产组——Agent 只能执行白名单内的只读命令；预发组——需审批；跳板机——只做端口转发。`ssh_exec` 工具执行前走 4.7 的策略网关（Resource = 主机，Production 来自分组）。
- **端口转发**（F-SH-02）：本地转发 = 本机 `net.Listen("tcp", "127.0.0.1:<port>")`，每个连接用 `client.Dial` 打到远端目标并双向拷贝；规则存主机设置，状态（监听中 / 错误 / 连接数）显示在主机会话的「端口转发」页签；数据库经跳板机连接也复用这里。
- **终端**：SSH 会话请求 PTY，把会话的 stdin/stdout 包成 `io.ReadWriteCloser` 交给 `terminal.Options.Conn`，`ResizeByConn` 把窗口尺寸变化转成 `WindowChange`。
- **SFTP 浏览器**：`pkg/sftp` 列目录（`ReadDir` 分页渲染），历史栈支持前进 / 后退；链接用 `Stat` 跟随；只读预览读取前 1 MB（日志读取末尾 N 行：`Seek` 到文件末尾倒读）；新建 / 重命名 / 删除 / chmod。
- **生产保护**（F-SH-13）：生产主机的上传、新建、重命名、删除、修改权限每次弹确认框，列出将执行的操作（如「上传 3 个文件到 /opt/app/conf」）；确认后执行并写 `ssh-audit.log`。Agent 在生产主机上只能读文件。
- **传输队列**（F-SH-08~10）。**建议实现**：

```go
type Transfer struct {
    ID          string
    Host        HostID
    Up          bool
    Local, Remote string
    Size, Done  atomic.Int64
    State       atomic.Int32 // Queued, Running, Done, Failed, Canceled
    Err         error
    cancel      context.CancelFunc
}

type Queue struct {
    mu     sync.Mutex
    items  []*Transfer
    slots  chan struct{} // 并发上限（默认 3）
    notify func()        // 限频（≤ 10 次/秒）通知 UI 刷新进度
}

func (q *Queue) run(ctx context.Context, t *Transfer, c *sftp.Client) {
    q.slots <- struct{}{}; defer func() { <-q.slots }()
    t.State.Store(Running)
    dst, src, err := q.open(c, t) // 下载：本地写 <name>.part，完成后重命名；上传：远端写 .<name>.omni-part 后 PosixRename
    if err == nil {
        _, err = io.Copy(dst, &progressReader{r: src, n: &t.Done, ctx: ctx, tick: q.notify})
        err = errors.Join(err, dst.Close(), src.Close())
    }
    if err == nil { err = q.commit(c, t) } // 原子重命名；同名文件按设置（覆盖 / 重命名 / 询问）
    q.finish(t, err)
}
```

目录下载打包为 `.tar.gz`：远端有 `tar` 时执行 `tar czf - -C <parent> <dir>` 并流式写到本地；否则用 SFTP 遍历并在本地用 `archive/tar` + `compress/gzip` 打包。传输记录存 `~/.omni/transfers/`。远程文件「编辑后自动上传」待确认（PRD 问题 23）。

### 4.17 HTTP 客户端（PRD 4.5.7）

- **解析**（`internal/httpc/parse`）：按 JetBrains 格式解析 `.http`：`###` 分隔（其后文字为请求名）、`# @name`、请求行、头、空行后的体、`< ./file` 引用、`@name = value` 文件变量、`> {% ... %}` / `> script.js` 响应处理脚本。解析结果带每段的偏移，供编辑器着色、请求文件树（F-HT-14~18）和「点击请求滚动到对应行」使用。
- **请求文件树**：`index` 扫描项目中的 `.http`（扫描范围是项目级设置），`WatchFiles` 增量更新；每个文件保留最近一次响应、每个请求最近的状态码（存本机）。

**变量解析与前缀**（F-HT-03/04/08）。**建议实现**：

```go
type Source uint8 // Dynamic, Runtime, File, Env, Shared

type Resolver struct {
    runtime map[string]string            // client.global.set，只在内存
    file    map[string]string            // @name = value
    env     map[string]map[string]Value  // http-client.env.json 与 private（钥匙串引用）合并，private 覆盖同名
    shared  map[string]Value             // $shared
    cur     string                       // 当前环境
}

func (r *Resolver) Lookup(name string) (string, Source, bool) {
    if strings.HasPrefix(name, "$") {                 // $uuid $timestamp $isoTimestamp $randomInt …
        if v, ok := dynamicVar(name); ok { return v, Dynamic, true }
    }
    if v, ok := r.runtime[name]; ok { return v, Runtime, true }
    if v, ok := r.file[name]; ok { return v, File, true }
    if v, ok := r.env[r.cur][name]; ok { return v.Reveal(), Env, true }  // 机密从钥匙串取，只用于发送
    if v, ok := r.shared[name]; ok { return v.Reveal(), Shared, true }
    return "", 0, false
}

// Build 在发送前调用：先判断原始 URL 是否以 / 开头（决定是否拼前缀），再替换变量。
func (r *Resolver) Build(req ParsedRequest, prefix string) (*http.Request, []string /*缺失变量*/, error) {
    rawURL := req.URL
    if strings.HasPrefix(rawURL, "/") && prefix != "" { rawURL = strings.TrimRight(prefix, "/") + rawURL }
    url, missing := r.expand(rawURL)
    hdrs, m2 := r.expandHeaders(req.Headers)
    body, m3 := r.expand(req.Body)
    if missing = append(append(missing, m2...), m3...); len(missing) > 0 {
        return nil, dedupe(missing), nil // 不发送；UI 查找哪个请求的脚本设置了这些变量，给出「先运行 X」
    }
    return newRequest(req.Method, url, hdrs, body)
}
```

- **响应脚本**（F-HT-07）：goja 运行时，只注入 `client`（`global.set/get/clear`、`test`、`assert`、`log`）和 `response`（`status`、`headers`、`body`——JSON 自动解析）；无文件和网络访问；每个脚本 1 s 超时（`runtime.Interrupt`）。
- **机密**（F-HT-06）：`http-client.private.env.json` 中只写 `{"$keychain": "http/<项目哈希>/<环境>/<变量>"}`；请求记录、运行输出、Agent 上下文统一经过 `secrets.Mask`（按已解析的机密值做字符串替换为 `••••`）。新建私有环境文件时自动加入 `.gitignore`。
- **生产保护**（F-HT-10）：生产环境发送非 GET 请求前二次确认；Agent 发起的请求走 4.7 策略网关。
- **响应**：状态、耗时、大小、头、体；JSON 体用 JSON 查看器；4xx / 5xx 红色（F-HT-19）。

### 4.18 自动化、事件触发与收件箱（PRD 4.9）

- **调度**：`robfig/cron/v3`（带时区），自然语言计划（每小时 / 每天 / 工作日 / 每周）编译为 Cron 表达式并在卡片上同时显示。应用运行时调度；应用关闭期间错过的运行，在下次启动时按设置补跑一次或跳过（待确认）。是否在关闭最后一个窗口后常驻托盘继续运行与 PRD 问题 18 一起确认。
- **一次运行**：`WorktreePool.Acquire` → 执行初始化脚本 → 以指定 Driver / 模型启动线程（权限模式默认「自动」，生产资源仍需审批）→ 结束后按结果处理（写收件箱、有改动自动开 PR、发 Slack、仅发现问题时通知）。试运行 = 立即运行一次但结果标记为试运行。
- **触发源**（F-TR-03）：

| 触发源 | 方案 | 是否需要公网入口 |
|---|---|---|
| IM：Slack | Socket Mode（WebSocket 长连接） | 否 |
| IM：飞书 / 钉钉 | 飞书长连接事件订阅；钉钉 Stream 模式 | 否 |
| IM：企业微信 | 回调 URL | 是 |
| GitHub PR 评论 @omni | GitHub App + Webhook；或在没有公网入口时轮询通知 / 评论接口（延迟 1–2 分钟） | 视方案 |
| Webhook（Sentry 等） | 专属 URL | 是 |
| Git Hook | Omni 在仓库安装 hook 脚本，脚本调用 `omni hook <event>`（同一二进制）经本地 IPC 通知主进程 | 否 |
| 文件监听 | `WatchFiles` + glob（如 `migrations/*.sql`） | 否 |

需要公网入口的触发源建议由团队自建一个轻量 **omni-relay**（Go 服务）：接收 Webhook、校验签名、排队；桌面端通过出站 WebSocket 连接拉取事件，离线期间事件在 relay 排队。这与「Omni 不做云端中转」的关系、由谁部署，属于 PRD 问题 3，**待确认**。

- **结果回写**（F-TR-04）：通过对应连接器回帖（PR 评论、IM 线程回复），消息中带 `omni://thread/<id>` 深链。
- **收件箱**（F-IB-01/02）：SQLite 表 `inbox`，侧栏「自动化」显示未读数；点击打开线程。
- **通知中心**（F-GL-05）：线程完成 / 失败 / 需要批准、自动化结果、新审查评论都写入通知列表；按「通知」设置（仅不在前台时 / 总是 / 从不、勿扰时段、提示音）调用 mygo 的系统通知 API，通知带「查看」，点击后通过 `omni://thread/<id>` 打开线程。

### 4.19 工作流画布与执行器（PRD 4.10）

**定义**（`.omni/workflows/<name>.yaml`，建议格式）：

```yaml
name: 线上告警诊断
version: 3            # 已发布版本；草稿另存 .draft.yaml
defaults: { model: "api:company-gateway/claude", concurrency: 2, costCapUSD: 5 }
trigger: { kind: webhook, source: sentry }
nodes:
  - { id: n1, type: trigger }
  - { id: n2, type: agent, model: "codex", effort: high, prompt: "根据 {{n1.payload}} 定位原因并给出计划",
      tools: [read, search, git, http], permission: readonly, timeout: 15m, retries: 1, output: markdown }
  - { id: n3, type: condition, expr: "n2.output.confidence >= 0.7" }
  - { id: n4, type: approval, approvers: ["@oncall"], timeout: 30m, onTimeout: abort, notify: [inbox, slack-dm] }
  - { id: n5, type: output, to: im-thread }
edges:
  - [n1, n2]
  - [n2, n3]
  - { from: n3, to: n4, label: "是" }
  - { from: n3, to: n2, label: "否", loop: true, maxIterations: 2 }   # 重试循环
  - [n4, n5]
```

**执行器**。环边（`loop: true`）不参与拓扑排序，由条件节点在运行时重新调度上游节点。**伪代码**（调度细节省略）：

```go
func (e *Executor) Run(ctx context.Context, wf *Workflow, input map[string]any) error {
    g := wf.DAG()                              // 去掉 loop 边后的有向无环图；保存时校验无环
    indeg := g.InDegrees()
    ready := g.Roots()
    sem := make(chan struct{}, wf.Defaults.Concurrency)
    var wg sync.WaitGroup
    for len(ready) > 0 || e.running() > 0 {
        for _, n := range drain(&ready) {
            if e.cost.Load() >= wf.Defaults.CostCap { return ErrCostCap }  // 单次成本上限
            wg.Add(1); sem <- struct{}{}
            go func(n *Node) {
                defer func() { <-sem; wg.Done() }()
                out, err := e.runNode(ctx, n)            // Agent 节点：独立线程 + 指定 Driver/模型；审批节点：等待收件箱 / IM 决定
                e.emit(NodeFinished{n.ID, out, err})     // 画布实时状态 + 运行日志
                next := g.Next(n, out)                   // 条件节点按分支选择出边
                if loop, ok := wf.LoopEdge(n, out); ok {   // 条件节点走了回到上游的边
                    if e.bumpIter(loop) <= loop.MaxIterations {
                        e.reschedule(loop.To)            // 回到上游，重置其下游的完成状态
                        return
                    }
                    e.fail(n, ErrMaxIterations)          // 超过重试次数：终止运行
                    return
                }
                e.markDone(n, next, indeg, &ready)       // 入度归零的下游进入 ready
            }(n)
        }
        e.waitAny()
    }
    wg.Wait()
    return e.firstErr()
}
```

- 画布 UI：`ui` canvas 绘制节点和贝塞尔连线；平移、⌘ / Ctrl + 滚轮缩放、适应窗口；从端口拖出连线；Delete 删除。节点配置在右侧面板编辑，保存时写 YAML。
- 预估（F-WF-05）：按节点指令长度 + 历史运行的平均 token 估算，并用各模型单价换算费用（单价表随接入配置）。

### 4.20 技能与 MCP（F-EX-04/05）

- **技能**：目录包（`SKILL.md` + 脚本），作用域：全局 `~/.omni/skills/`、项目 `.omni/skills/`、团队（分发方式待确认，PRD 问题 2）。注入方式按 Driver 能力：CLI 支持技能目录的，启动时以参数 / 环境变量指向合并后的技能目录；API Driver 在系统提示中放技能索引（名称 + 描述），模型调用 `load_skill` 工具时再加载正文。
- **MCP 客户端**：服务器配置（stdio / HTTP）存全局或项目设置；CLI Agent 通过 `--mcp-config`（Claude）或各自的配置格式传入；API Driver 由 Omni 用 go-sdk 直接连接。连接状态、工具数、需要授权时一键授权（OAuth 走系统浏览器 + 深链）。调用前是否需要批准按设置。
- **Omni IDE MCP 服务器**（`omni mcp`，stdio）：向 CLI Agent 暴露 IDE 工具（见 6.3），并提供 Claude Code 的 `approve` 权限工具。进程通过本地 IPC（Unix socket / Windows named pipe，带一次性令牌）回连主进程，所有调用走主进程的策略网关。

### 4.21 设置（PRD 4.12）

**注册表 + 应用模型**。**建议实现**：

```go
type Def struct {
    ID      string        // settings.json 中的键，如 "sftp.doubleClick"（F-ST-08）
    Page    string        // "tools/ssh"
    Scope   Scope         // Global | Project（项目级保存在 .omni/settings.json）
    Default any
    Instant bool          // 主题、强调色、审批策略、工具窗口位置、Blame 等即时生效
    Secret  bool          // 导出时排除
    Validate func(any) error
}

type Session struct {         // 一次打开的设置对话框
    base    map[string]any    // 打开时的已生效值
    pending map[string]any    // 未应用的修改（切页不丢）
}

func (s *Session) Set(id string, v any) {
    d := registry[id]
    if reflect.DeepEqual(v, s.base[id]) { delete(s.pending, id) } else { s.pending[id] = v } // 改回原值标记消失（F-ST-07）
    if d.Instant { settings.ApplyOne(id, v); s.base[id] = v; delete(s.pending, id) }
}

func (s *Session) Apply() error {                                   // 「应用」/「确定」/ ⌘⏎
    for id, v := range s.pending { if err := registry[id].Validate(v); err != nil { return fieldErr(id, err) } }
    if err := settings.Write(s.pending); err != nil { return err } // 全局 / 项目分别原子写文件
    for id, v := range s.pending { s.base[id] = v }
    clear(s.pending)
    return nil
}
```

- 页面清单（与 PRD 4.12.2 一致）：Omni（通用、外观、窗口布局、通知、快捷键）；Agent（模型与接入、审批与沙箱、个性化、MCP 服务器、用量与预算）；版本控制（Git、Worktree、环境（项目级））；编辑器（常规、字体与配色、语言与框架、代码导航、代码风格与保存）；工具（VS Code 扩展、终端、运行与调试、数据库、HTTP 客户端、SSH 与 SFTP）；数据与高级（已归档线程、数据与隐私、高级设置）。每个页面是一个 Go 函数，用统一的「卡片 + 行（名称 + 说明 + 控件 + ⋯）」组件渲染，行自动带 ID、修改标记、单项撤销。
- 搜索：对注册表的标题、说明、ID、关键词建倒排索引；左侧只保留有匹配项的页面并显示数量。
- settings.json 编辑（F-ST-06）：用 `ui/editor` 打开 JSON，保存前 `json.Unmarshal` + 逐项 `Validate`，失败不保存并标出位置。
- 导出 / 导入（F-ST-10）：导出时排除 `Secret` 项和钥匙串引用。
- 「是否统一为即时生效」待确认（PRD 问题 16），本设计两种都支持（只需把 `Instant` 全设为 true）。

### 4.22 命令、快捷键、Search Everywhere、右键菜单（4.13、F-GL-02、4.17）

- **Action 注册表**：所有可执行操作（菜单项、快捷键、SE「操作」页签、右键菜单、命令面板）都是 `Action{ID, Title, Category, Enabled(ctx), Run(ctx)}`。快捷键只绑定 Action ID。
- **键位方案**：`keymap/goland-mac.json`、`goland-win.json`；用户自定义存 `~/.omni/keymap.json`（只存差异）；冲突检测（同一上下文中同一和弦绑定到多个 Action）在录制时提示「覆盖 / 取消」。
- **⇧⇧**：

```go
func (k *Keys) OnKey(ev ui.KeyEvent) bool {
    if ev.Key == ui.KeyShift && ev.Down && !ev.Repeat {
        if k.onlyShiftSince && time.Since(k.lastShift) < 300*time.Millisecond {
            k.lastShift = time.Time{}; k.openSearchEverywhere(); return true
        }
        k.lastShift, k.onlyShiftSince = time.Now(), true
        return false
    }
    if ev.Down && ev.Key != ui.KeyShift { k.onlyShiftSince = false }
    return k.dispatchChord(ev)
}
```

- **Search Everywhere**（≤ 100 ms）：每个页签一个 Provider（文件：内存中的路径索引 + 模糊匹配；类型 / 符号：符号缓存；操作：Action 注册表；线程：SQLite 索引；文本：全文搜索流式返回）。输入变化时取消上一轮 context，各 Provider 并发查询，先到先显示；「全部」页签按得分合并。
- **右键菜单**：通用菜单组件支持二级菜单、键盘（↑↓⏎→←Esc）、菜单项快捷键在菜单打开时直接生效、靠右边缘向左展开、危险项红色并在执行前确认；菜单内容由 `menus.For(target)` 根据对象类型和状态生成（如测试文件不出现「编写单元测试」）；被右键的对象加框高亮直到菜单关闭。「让 Agent…」只把上下文放进输入框（F-CM-04）。

### 4.23 国际化、主题、可访问性

- 文案放 `locales/zh-CN.json`、`locales/en.json`，`go tool mygo generate` 生成 `catalog_gen.go`；界面语言在「通用」中切换，即时生效。
- 深 / 浅主题，对比度在 CI 中用脚本检查 token 组合达到 WCAG AA。
- 全部组件声明无障碍 role / label；所有功能都有键盘路径（PRD 7）。

### 4.24 稳定性、性能与进程监督

| 指标 | 做法 |
|---|---|
| 冷启动 ≤ 3 s | 首帧只加载布局、侧栏和上次的线程（SQLite 索引 + 最近事件）；语言服务、索引、MCP 连接、CLI 检测在首帧之后后台启动 |
| 打开 10 万行文件 ≤ 500 ms | 后台读文件建 Buffer；编辑器只排版可见行 |
| SE ≤ 100 ms | 内存路径索引 + 符号缓存；查询可取消 |
| Agent 首 token +≤ 50 ms | 增量写环形缓冲，按帧合并刷新；不经过 reduce |
| 跳转 P95 ≤ 300 ms；查找用法 1 s 首批 | LSP 请求超时与取消；结果流式推送；缓存命中优先 |
| 子进程崩溃隔离 | `proc.Supervisor`：退出码与崩溃检测、指数退避重启（1 s → 30 s，5 分钟内 5 次后停止并提示）、RSS 采样、随工作区休眠 |

性能基线用 `go test -bench` + mygo 的帧统计（`framestats`）在 CI 中记录，回退超过 20% 报警。

### 4.25 打包、发布与更新

- `go tool mygo vet .`、`CGO_ENABLED=0 go test ./...`、`go tool mygo build`（macOS dmg（签名 + 公证）、Linux deb / rpm、Windows 安装包），GitHub Actions 在打 tag 时运行，流程沿用 agent-desk 的 `scripts/release.sh`。
- 自动更新：mygo updater（签名的增量更新）。
- 随包内容：libghostty-vt（mygo build 自动打入）、语言包启动清单；Node.js 运行时是否随包待确认。
- 单实例：第二次启动把参数（打开的目录、`omni://` 深链）转发给已运行的实例。
- 匿名统计默认开启、可关闭，不含代码和提示词（PRD 7）。

### 4.26 测试策略与总体验收

| 层 | 方法 |
|---|---|
| 纯逻辑包（policy、dock.Resolve、httpc、jsonview 表达式、runcfg 命令行、workflow 执行器、WriteLocks、usage 分类） | 表驱动单元测试；关键示例即 PRD 验收中的数值 |
| 协议客户端（Driver、LSP、DAP、MCP） | 录制的真实会话作为 fixture 回放（agent-desk 已采用此方式）；CI 中对 gopls、dlv 做集成测试 |
| UI | `ui.NewTester` 驱动视图：PRD 各节验收场景逐条写成测试；布局审计（4.5）三种窗口尺寸 |
| 端到端 | 示例仓库（Go / Java / Python / TS 各一个，对应 PRD 4.15 验收中的 order-service、loyalty-service、risk-engine、admin-web）上跑「打开 → 跳转 → 装订区运行测试 → 调试 → Agent 修改 → 审查 → 提交」脚本 |

发布 / 回滚：每个版本保留上一个安装包；自动更新失败自动回退到旧版本（mygo updater 行为待验证）；数据文件带 `version` 字段，迁移只向前，迁移前备份到 `~/.omni/backup/<version>/`。

---

## 五. Data Model

### 5.1 落盘位置

| 数据 | 位置 | 格式 |
|---|---|---|
| 应用设置 | `~/.omni/settings.json` | JSON（键 = 设置 ID） |
| 全局 Agent 指令 | `~/.omni/AGENTS.md` | Markdown |
| 模型接入 | `~/.omni/providers.json`（Key 只存钥匙串引用） | JSON |
| 布局 | `~/.omni/layout.json` | JSON（4.5 `Layout`） |
| 键位自定义 | `~/.omni/keymap.json` | JSON（只存差异） |
| 工作区状态 | `~/.omni/workspaces/<workspaceID>.json`（标签、光标、拆分、文件树展开、导航历史、断点、终端标签、HTTP 当前环境、暂存与提交信息；上次的工作区和线程；锁定） | JSON |
| 线程 | `~/.omni/threads/<threadID>/events.jsonl` + `meta.json` | JSONL |
| 索引与记录 | `~/.omni/omni.db`：线程索引、收件箱、用量、自动化运行、传输记录、审计索引、符号缓存 | SQLite |
| 审计 | `~/.omni/logs/audit.jsonl`、`~/.omni/logs/ssh-audit.log` | JSONL / 文本 |
| 分支弹窗、HTTP 文件树、SFTP 浏览状态、语言包与 SDK 选择 | `~/.omni/ui-state.json`（按项目分键） | JSON |
| 扩展与语言包 | `~/.omni/extensions/`、`~/.omni/langpacks/` | 解压的 vsix |
| 技能 | `~/.omni/skills/`、`<项目>/.omni/skills/` | 目录 |
| 项目设置、环境 | `<项目>/.omni/settings.json`、`<项目>/.omni/environment.json`（机密只存钥匙串引用） | JSON |
| 运行配置（存为项目文件时） | `<项目>/.omni/runConfigurations/*.json` | JSON |
| 工作流 | `<项目>/.omni/workflows/*.yaml` | YAML |
| HTTP 环境 | `<项目>/http-client.env.json`、`<项目>/http-client.private.env.json`（只存钥匙串引用，默认加入 `.gitignore`） | JSON（JetBrains 兼容） |
| 项目指令 | `AGENTS.md` / `CLAUDE.md` | Markdown |
| 密钥 | 系统凭据库（`mygo.Secrets`），服务名为应用标识 | — |

所有 JSON 文件用「写临时文件 + fsync + 原子重命名」写入（agent-desk `internal/store` 已实现），并带 `"version"` 字段。

### 5.2 钥匙串引用

文件中出现机密的位置一律写引用对象，读取时由 `secrets.Resolve` 换成值，只在发送 / 执行的最后一步使用：

```json
{ "$keychain": "http/9f3a1c/dev/token" }
```

| 用途 | 键 |
|---|---|
| 模型 API Key | `provider/<providerID>/apiKey` |
| HTTP 机密变量 | `http/<项目路径哈希>/<环境>/<变量>` |
| 运行配置 / 项目环境的机密变量 | `env/<项目路径哈希>/<配置ID或environment>/<变量>` |
| 数据库密码 | `db/<数据源ID>/password` |
| SSH 口令 / 密码 | `ssh/<host>/passphrase`、`ssh/<host>/password` |
| Bot / Webhook 令牌 | `bot/<连接器ID>/token` |

Linux 上没有 Secret Service 时（`errors.Is(err, errors.ErrUnsupported)`），降级方案待确认（8.3）：建议提示用户安装 / 启用 Secret Service，或每次启动输入主口令后用其派生密钥加密的本地文件。

### 5.3 关键结构示例

线程元数据（`meta.json`）：

```json
{
  "version": 1,
  "id": "th_01JF…",
  "title": "修复部分退款少退 0.01 元",
  "project": "order-service",
  "workspace": "order-service:wt-refund",
  "attached": [{ "workspace": "admin-web:main", "writable": false }],
  "driver": "codex", "model": "default", "effort": "high", "permission": "ask",
  "env": "worktree",
  "cliSession": "019a…",
  "parent": null,
  "pinned": false, "unread": true, "archived": false,
  "stats": { "files": 3, "added": 42, "removed": 7 },
  "createdAt": "2026-12-08T09:12:03Z", "updatedAt": "2026-12-08T09:30:44Z"
}
```

线程事件（`events.jsonl` 每行一个）：

```json
{"seq":57,"at":"2026-12-08T09:20:11Z","type":"approval.requested","id":"ap_9","action":{"kind":"exec","argv":["go","test","./internal/refund/..."]},"reason":"不在命令白名单"}
{"seq":58,"at":"2026-12-08T09:20:30Z","type":"approval.resolved","id":"ap_9","decision":"approve","by":"local-user"}
```

运行配置（项目文件）：

```json
{
  "version": 1,
  "id": "rc_calc_partial",
  "name": "TestCalcRefund_Partial",
  "type": "go.test",
  "allowParallel": false,
  "target": { "kind": "local" },
  "env": [{ "name": "DB_DSN", "secret": true, "value": { "$keychain": "env/9f3a1c/rc_calc_partial/DB_DSN" } }],
  "beforeLaunch": [{ "kind": "goTool", "args": ["generate", "./..."] }],
  "agent": { "allowRun": true, "allowDebugRead": true, "approve": "remoteOnly", "autoAnalyzeOnFail": true },
  "params": { "kind": "package", "package": "./internal/refund", "pattern": "^TestCalcRefund_Partial$", "toolArgs": ["-race", "-count=1"] }
}
```

审计记录：

```json
{"at":"2026-12-08T09:20:30Z","thread":"th_01JF…","actor":"agent:codex","action":"exec","detail":"go test ./internal/refund/...","resource":null,"verdict":"approved","approvedBy":"local-user"}
```

### 5.4 SQLite 表（建议）

```sql
CREATE TABLE threads (
  id TEXT PRIMARY KEY, project TEXT NOT NULL, workspace TEXT NOT NULL, title TEXT NOT NULL,
  status TEXT NOT NULL,            -- running | awaiting_approval | done | failed | idle | queued | interrupted
  pinned INTEGER NOT NULL DEFAULT 0, unread INTEGER NOT NULL DEFAULT 0, archived INTEGER NOT NULL DEFAULT 0,
  parent TEXT, added INTEGER NOT NULL DEFAULT 0, removed INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
);
CREATE INDEX threads_by_project ON threads(project, archived, pinned DESC, updated_at DESC);

CREATE TABLE inbox (
  id TEXT PRIMARY KEY, source TEXT NOT NULL,   -- automation:<id> | trigger:<id> | workflow:<id>
  thread TEXT, level TEXT NOT NULL,            -- ok | warn
  title TEXT NOT NULL, summary TEXT, read INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL
);

CREATE TABLE usage (
  day TEXT NOT NULL, provider TEXT NOT NULL, model TEXT NOT NULL,
  input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL, cost_micros INTEGER NOT NULL,
  PRIMARY KEY (day, provider, model)
);

CREATE TABLE symbol_cache (                    -- 共用基础索引：按内容哈希，与路径和 Worktree 无关
  content_hash BLOB NOT NULL, lang TEXT NOT NULL, ls_version TEXT NOT NULL, symbols BLOB NOT NULL,
  PRIMARY KEY (content_hash, lang, ls_version)
);

CREATE TABLE audit_index (
  at INTEGER NOT NULL, thread TEXT, actor TEXT NOT NULL, action TEXT NOT NULL,
  production INTEGER NOT NULL, verdict TEXT NOT NULL, file_offset INTEGER NOT NULL
);
```

线程数据保留时长按「数据与隐私」设置，过期后删除事件日志并从索引移除。

---

## 六. API Design

Omni 没有对外的服务端 API；本章是**进程间和模块间的契约**。

### 6.1 Agent Driver 契约

见 4.6.1 的 `Driver` / `Session` / `StartOptions`。事件契约（新增字段只追加，旧字段不改语义）：

| 事件 | 关键字段 | 消费方 |
|---|---|---|
| `SessionStarted` | ProviderID、Model、CLI 会话 ID | 线程元数据（恢复用） |
| `TurnStarted` / `TurnEnded` | TurnID、Status（completed / interrupted / failed）、Message | 线程状态点、写入锁释放、通知 |
| `ItemStarted` / `ItemDelta` / `ItemCompleted` | Item{ID, Kind, …} / 增量文本 | 线程视图、改动摘要、ChangeTracker |
| `ApprovalRequested` / `ApprovalResolved` | ID、Action、Reason / Decision、By | 审批卡片、状态栏计数、审计 |
| `UsageReported` | input / output tokens、费用 | 用量与预算 |
| `Notice` | Level、Text | 线程内提示 |

错误：`ErrClosed`、`ErrNoApproval`（审批已失效）、`ErrUnknownSession`、`ErrEmptyMessage`（沿用 agent-desk），以及 `ErrNotInstalled`、`ErrNeedsLogin`。

### 6.2 策略网关

```go
type Gate interface {
    // Check 在任何副作用发生前调用；Ask 时阻塞直到用户决定或 ctx 取消（取消视为拒绝）。
    Check(ctx context.Context, thread ThreadID, mode Mode, a Action) (Decision, error)
}
```

所有执行路径（CLI 审批回调、API Driver 工具调用、Omni MCP 服务器、运行配置的 `run_config`、自动化、工作流节点）都必须调用 `Gate.Check`；单元测试对每条路径断言「未经 Check 不执行」。

### 6.3 Omni IDE 工具（API Driver 与 MCP 服务器共用）

| 工具 | 入参 | 返回 | 策略 |
|---|---|---|---|
| `lsp_definition` / `lsp_implementations` / `lsp_references` / `lsp_hover` / `lsp_diagnostics` / `lsp_rename_preview` | `path`、`line`、`column`（`rename_preview` 加 `newName`） | 位置列表（含所在函数、用法类别） / 文本 / 诊断 / 预览补丁 | 只读；设置可关闭（F-LG-12） |
| `find_usages` | `path`、`line`、`column`、`includeTests`、`includeCommentsStrings` | 按类别分组的用法 | 只读 |
| `run_config` | `name`、`mode`（run / debug）、`timeoutSec` | `exitCode`、`output`（尾部，机密掩码） | 按配置的 Agent 页签；远程目标按主机策略 |
| `debug_state` | — | 当前行、调用栈、局部变量快照 | 需「调试暂停时允许读取」 |
| `terminal_read` | `tab`、`lines`（≤ 200） | 文本 | 需「Agent 可以读取终端输出」 |
| `db_query` | `datasource`、`sql`、`limit` | 列、行（截断） | 只读事务；写语句按数据源访问级别 + 生产规则 |
| `db_schema` | `datasource`、`table?` | 表 / 列 / 类型 | SchemaOnly 也允许 |
| `http_send` | `file`、`request`（名称）、`env` | 状态、头、体（机密掩码） | 生产环境非 GET 需审批 |
| `ssh_exec` | `host`、`command` | stdout / stderr / 退出码 | 主机分组策略 |
| `sftp_read` | `host`、`path`、`tail?` | 文本 | 只读 |
| `ext_command` | `command`、`args` | 结果 | 默认需批准（F-EX-03，P2） |
| `approve`（仅 Claude Code 权限回调） | `tool_name`、`input` | `{behavior: allow \| deny, message?}` | 调用 `Gate.Check` |

JSON Schema 示例：

```json
{
  "name": "run_config",
  "description": "运行或调试一个已有的运行配置，返回退出码和输出尾部。不能修改配置。",
  "input_schema": {
    "type": "object",
    "properties": {
      "name": { "type": "string" },
      "mode": { "type": "string", "enum": ["run", "debug"], "default": "run" },
      "timeoutSec": { "type": "integer", "minimum": 1, "maximum": 3600, "default": 600 }
    },
    "required": ["name"]
  }
}
```

### 6.4 主进程本地 IPC

`omni mcp` 与 `omni hook` 子进程通过本地 IPC 回连主进程：

- 地址：macOS / Linux `~/.omni/run/omni.sock`（权限 0600）；Windows `\\.\pipe\omni-<用户SID>`。
- 认证：主进程启动 CLI 时通过环境变量 `OMNI_IPC_TOKEN` 传入一次性令牌（每个线程一个），请求必须携带；令牌绑定线程，主进程据此知道调用来自哪个线程、用哪个权限模式。
- 帧：JSON-RPC 2.0（复用 `internal/jsonrpc`）。方法：`tool.call{thread, name, input}`、`hook.event{repo, event, ref}`。

### 6.5 深链

| 链接 | 行为 |
|---|---|
| `omni://thread/<id>` | 打开线程（IM 回帖、通知中使用） |
| `omni://open?path=<dir>` | 打开项目 |
| `omni://oauth/callback?...` | MCP / 网关 OAuth 回调 |

### 6.6 omni-relay（可选，待确认是否建设）

```text
POST /hooks/<team>/<rule-token>          # Sentry 等调用；校验来源签名后入队，返回 202
GET  /stream  (WebSocket, Bearer 设备令牌) # 桌面端出站连接；服务端推送 {id, source, headers, body}；桌面端回 ack{id}
```

事件至少投递一次，桌面端按 `id` 去重；未 ack 的事件保留 7 天（建议值）。

### 6.7 扩展宿主桥（v1.0）

Node 进程 ↔ Omni：JSON-RPC 2.0 over stdio。Omni → 宿主：`ext.activate{id}`、`provider.invoke{handle, method, args}`、`command.execute{id, args}`、`config.changed`；宿主 → Omni：`provider.register{kind, selector, handle}`、`window.showQuickPick`、`statusBar.update`、`tree.changed{viewId}`、`output.append`、`debug.adapterDescriptor`。未实现的 API 在宿主侧抛 `NotSupported` 并记入兼容性报告。

---

## 七. Member

| 角色 | 人员 | 职责 |
|---|---|---|
| Owner / 技术负责人 | 待确认 | 方案评审、关键决策（扩展宿主范围、relay、Node 分发） |
| 客户端（UI / 布局 / 编辑器） | 待确认 | 4.4、4.5、4.9、4.21、4.22 |
| Agent 与安全 | 待确认 | 4.6、4.7、4.20、6.2–6.4 |
| 语言与调试 | 待确认 | 4.10–4.12 |
| 工具窗口（Git、DB、SSH、HTTP、终端） | 待确认 | 4.13–4.17 |
| 自动化与工作流 | 待确认 | 4.18、4.19 |
| QA | 待确认 | 4.26 的验收用例与示例仓库 |

---

## 八. Timeline

### 8.1 阶段与执行顺序（不含日期，日期待定）

| 阶段 | 内容 | 依赖 |
|---|---|---|
| M0 技术验证 | ① mygo 编辑器：装订区自定义图标、文档变更回调、10 万行性能；② 终端插件 + Conn 模式（本地 PTY 与 SSH）；③ Linux Secret Service 缺失时的降级；④ 停靠布局在三种窗口尺寸下的审计测试；⑤ Codex / Claude Code / Gemini 三个 Driver 在 Omni 中跑通审批 | 无 |
| MVP（P0） | 框架、Store、布局与持久化；线程与输入框；CLI 与 API Driver、默认路由；策略网关、沙箱（macOS Seatbelt）、审计；多项目与工作区（跟随、按工作区状态、后台进程、写入锁、Worktree 池、共用符号缓存）；编辑器；变更与 Diff、Git 基础、分支弹窗与签出前确认；终端；运行配置（Go 构建、Go 测试，及五种语言的装订区临时配置）；LSP / DAP 客户端与 Go、TS/JS、Java、Python 语言包（启动清单）；代码导航与「查找」窗口；GoLand 键位、SE、右键菜单；设置（分组、搜索、应用模型） | M0 |
| v1.0（P1） | 数据库与 JSON 查看器；SSH / SFTP；HTTP 客户端；全部运行配置类型与执行前任务；Blame；定时自动化、事件触发与 Bot、收件箱；VS Code 扩展宿主（B 层）；技能、MCP 管理；布局预设；Agent 行内补全；快速定义、文件内高亮、按基方法查找、Agent 评估修改影响；settings.json 编辑；归档与分叉；工作区锁定与新窗口；语言服务分档；附加工作区；并行方案 | MVP |
| v1.x（P2） | 工作流画布与执行器；云端运行环境（待产品确认）；Go 远程调试；Agent 生成运行配置；扩展命令开放给 Agent；Blame 设置预览；Rust / C / C++ / C# / PHP / Ruby 语言包 | v1.0 |

模块并行关系：MVP 中「Agent 与安全」「编辑器与语言」「Git 与变更」「布局与外壳」四条线可以并行，在「工作区」处汇合（工作区依赖 Worktree 池、写入锁、编辑器状态和语言服务分档）。

### 8.2 风险

| 风险 | 影响 | 应对 |
|---|---|---|
| mygo 仍是 0.x，API 可能变化 | 升级时 UI 代码需要改 | 锁定版本；UI 组件封装在 `view/widgets`；升级前跑 UI 测试和布局审计 |
| 编辑器装订区只支持颜色标记 | 运行 ▶ / 实现 ↑↓ 图标无法按原型呈现 | M0 验证；不行则向 mygo 上游提 PR（自定义装订区渲染），过渡期用颜色 + 点击菜单 |
| VS Code 扩展宿主工作量大 | v1.0 扩展兼容范围受限 | MVP 只用启动清单；B 层按首批扩展清单实现 API 子集 |
| 不使用 WebView（已确定） | 依赖 Webview 的扩展不可用；界面需全部用 Go 重写，前期工作量大 | 在兼容性标签中明示（PRD v0.7.3 已改为不支持）；UI 组件集中在 `view/widgets`，降低 mygo 升级成本 |
| CLI Agent 协议变化（stream-json、app-server、ACP） | Driver 失效 | 版本检测 + 回放测试；与 agent-desk 共享 Driver 维护 |
| jdtls 内存占用高 | 超出 1.5 GB 建议值 | 分档休眠、内存预算；「轻量模式」待确认（PRD 问题 10） |
| Linux 沙箱与凭据库 | 安全能力不一致 | Landlock + 降级提示；待确认 |
| Node.js 依赖 | TS / Python 语言服务和扩展宿主需要 Node | 优先使用系统 Node，缺失时引导安装；是否随包分发待确认 |

### 8.3 待确认事项

| # | 事项 | 影响 |
|---|---|---|
| 1 | 首批保证可用的 VS Code 扩展清单（Webview 已确定不支持，PRD v0.7.3 已同步） | 扩展兼容性范围 |
| 2 | 扩展宿主 B 层的首批保证可用扩展清单 | v1.0 工作量 |
| 3 | 需要公网入口的触发源（Webhook、企业微信、GitHub Webhook）是否建设 omni-relay，由谁部署（PRD 问题 3） | 事件触发范围 |
| 4 | Linux 沙箱（Landlock）与 Secret Service 不可用时的降级方式 | Linux 安全能力 |
| 5 | Node.js 是否随 Omni 分发 | 安装包大小与首次体验 |
| 6 | 关闭最后一个窗口后是否常驻托盘继续运行自动化和后台线程；错过的定时运行补跑还是跳过（PRD 问题 18） | 自动化可靠性 |
| 7 | 运行配置项目文件格式：Omni JSON 还是兼容 `.run/*.run.xml`（PRD 问题 8） | 导入导出 |
| 8 | mygo 编辑器：装订区自定义图标、文档变更回调（M0 验证结果） | 编辑器呈现与 LSP 同步实现方式 |
| 9 | 团队级技能、MCP、权限策略的分发方式（PRD 问题 2） | 策略合并规则 |
| 10 | 设置是否统一为即时生效（PRD 问题 16） | 设置交互（实现已兼容两种） |
