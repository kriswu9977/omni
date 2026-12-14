# Omni IDE 模块开关与 macOS Computer Use 设计规格

> **日期**：2026-12-13  
> **技术栈**：Go 1.27 (`CGO_ENABLED=0`) + `github.com/egoist/mygo@v0.7.3` 原生 Metal GPU UI + 隔离轻量 Swift Helper (`omni-cu-helper`)

---

## 1. IDE 模块开关（总开关 + 单工具开关）

### 1.1 数据模型与持久化 (`internal/view/dock`)
- 扩展 `dock.Layout`（持久化至 `~/.omni/layout.json`）：
  - `IDEDisabled bool` (`json:"ideDisabled,omitempty"`)：总开关；`true` 表示关闭整个 IDE 模块进入纯 Agent 模式。
  - `DisabledTools map[ToolID]bool` (`json:"disabledTools,omitempty"`)：单工具禁用表。
- 新增辅助方法：
  - `IsToolEnabled(id ToolID) bool`：当 `!l.IDEDisabled && !l.DisabledTools[id]` 返回 `true`。
  - `SetIDEDisabled(disabled bool)`：关闭时同步保证 `AgentCollapsed = false`、`IDEHidden = true` 并关闭浮动窗口；重新启用时恢复 `IDEHidden = false` 并确保主区激活一个已启用的工具。
  - `SetToolEnabled(id ToolID, enabled bool)`：禁用某工具时，若该工具在主区/底部/右侧/浮动区当前处于激活态，自动切换到同区下一个已启用工具或清空该区激活状态。
- `dock.Resolve`：
  - 当 `l.IDEDisabled == true` 时：强制 `StripeW = 0`、`RailW = 0`、`IDEW = 0`、`AgentCollapsed` 忽略（避免空白窗口），Agent 面板占满 `win.W - SidebarW`。
- `Layout.Activate(id, toggleIfActive)`：
  - 若 `!l.IsToolEnabled(id)` 则直接返回（无副作用），防止快捷键或链接激活已关闭的 IDE/工具。

### 1.2 全界面联动
- **标题栏 (`shell.TitleBar`)**：`IDEDisabled` 时隐藏运行配置选择、Run/Debug/Stop 按钮、底部工具栏按钮、IDE 面板开关按钮及冗余分隔线；当 `DisabledTools[ToolRun] && DisabledTools[ToolDebug]` 时也隐藏 Run/Debug 组。
- **右侧工具条 (`shell.RightStripe`)**：`IDEDisabled` 时完全不渲染；启用 IDE 时仅展示 `IsToolEnabled(id)` 的工具按钮。
- **状态栏 (`shell.StatusBar`)**：`IDEDisabled` 时隐藏文件路径面包屑、运行/调试状态、光标行列与编码/缩进、语言服务状态。
- **主窗口 (`app.App`)**：
  - `IDEDisabled` 时跳过 `renderFloatingTools` 且快捷键（`⌘0`/`⌘1`/`⌘3`/`⌘4`/`⌘5`/`⌘6`/`⌘7`/`⌘8`/`⌘9`/`⌥F12`/`⌃R`/`⌃D` 等）仅对已启用工具生效。
  - `ModalLayoutMenu` 在 `IDEDisabled` 时展示「IDE 模块已关闭」状态并提供快捷跳转到 `设置 › 窗口布局` 重新开启。
- **线程文件链接兜底**：`IDEDisabled` 时点击文件链接调用系统默认/外部编辑器打开而非展开内置 IDE。

### 1.3 设置页集成 (`设置 › 窗口布局`)
- 注册即时生效设置项 `ide.enabled`（默认 `true`，联动 `s.Layout.SetIDEDisabled(!v)` 并持久化 `layout.json`）。
- 在「设置 › 窗口布局 › 面板」卡片首行展示 **「启用 IDE 模块」** 开关，关闭时给出纯 Agent 模式提示。
- 在「工具窗口位置」卡片中为每个工具增加独立开关，关闭后从右侧工具条隐藏、布局选择器置灰。

---

## 2. macOS Computer Use（桌面感知与操控）

### 2.1 分层架构
```
Agent (API/Ollama 多模态循环 或 CLI 经由 `omni mcp`)
   │
   ▼
internal/computeruse.Controller (策略门控 + 敏感 App 黑名单 + 急停上下文 + 审计日志)
   │ stdin/stdout JSON-RPC 2.0 (隔离进程，保持主二进制 CGO_ENABLED=0)
   ▼
omni-cu-helper (macOS 原生 Swift 工具，自动编译并缓存到 ~/.omni/bin/omni-cu-helper)
   ├── ScreenCaptureKit / CGWindowListCreateImage (Retina 缩放感知截屏 -> PNG base64)
   ├── AXUIElement (前台 App BundleID / 窗口标题 / 交互控件树与逻辑坐标)
   ├── CGEvent + NSPasteboard (左/右/双击、移动、拖拽、滚轮、快捷键、中文安全输入)
   └── NSWorkspace + CGPreflightScreenCaptureAccess + AXIsProcessTrusted (权限与应用管理)
```

### 2.2 统一 7 工具集（API Agent & `omni mcp` 共用）
1. `computer_screenshot`：截取当前桌面或指定窗口，返回 PNG 图像（最大边缩放到 1280px）及逻辑分辨率、缩放比与前台应用信息。
2. `computer_ui_tree`：读取前台应用的可访问性交互控件树（role、title、value、bounds 逻辑坐标）。
3. `computer_click`：在逻辑坐标 `(x, y)` 执行 `left` / `right` / `double` / `move` / `drag` 操作。
4. `computer_type`：输入文本（ASCII 短串直接键入，含中文或长文本安全经由临时剪贴板 + `⌘V` 并恢复原剪贴板）。
5. `computer_key`：发送按键或组合键（如 `return`, `escape`, `tab`, `cmd+l`, `cmd+shift+s`）。
6. `computer_scroll`：在 `(x, y)` 处按 `dx`/`dy` 滚动。
7. `computer_apps`：列出当前可见运行应用，或按名称/Bundle ID 启动/激活指定应用。

### 2.3 安全护栏 (`internal/policy` + `internal/computeruse`)
- 新增 `policy.ActionKind`：`ComputerRead`、`ComputerAct`。
  - `ReadOnly` 模式：允许 `ComputerRead`（受黑名单约束），拒绝 `ComputerAct`。
  - `AskMode`：`ComputerRead` 允许，`ComputerAct` 弹窗人工审批。
  - `Auto` / `FullAccess`：跟随策略（可选设置「写操作始终要求审批」强制覆盖）。
- **不可绕过的敏感应用黑名单**：
  - 核心内置不可移除项：`1Password`, `Keychain Access`, `com.agilebits.onepassword7`, `com.1password.1password`, `com.apple.keychainaccess`, `SecurityAgent`, `CoreServicesUIAgent`；
  - 默认可编辑项：`System Settings`, `com.apple.systempreferences`, `Passwords`, `com.apple.Passwords`；
  - 支持用户在设置页自定义增删应用名或 Bundle ID。
  - 截屏与所有写操作前均校验前台应用，命中黑名单立即返回 `Policy denied` 并记录审计日志。
- **全局急停（Kill Switch）**：
  - Computer Use 正在执行期间，Omni 窗口顶部渲染醒目橙红色横幅「Agent 正在操控桌面 · 按 `Esc` / `⌘.` 或点击立即接管」。
  - 按 `Esc` / `⌘.` 或点击急停按钮立刻触发 `Controller.EmergencyStop()`，取消上下文、中止 helper 当前动作并停止线程。
- **审计日志**：所有读写操作写入 `~/.omni/logs/audit.jsonl`。

### 2.4 多模态 API 循环 & `omni mcp` 暴露
- **API Agent (`internal/agent/api_driver.go`)**：
  - `ToolExecResult` 增加可选图像附件（`ImagePNG []byte`, `ImageWidth`, `ImageHeight`, `ClickX`, `ClickY`, `AppName`, `ActionLabel`）。
  - Anthropic Messages API：在 `tool_result` 的 `content` 数组中同时返回 `text` + `image` (`source: {type: "base64", media_type: "image/png"}`)。
  - OpenAI-compatible API：在 `role: "tool"` 之后附带包含 `image_url` (`data:image/png;base64,...`) 的用户观测消息。
- **`omni mcp` (`internal/mcp/mcp.go`)**：
  - 将 7 个 `computer_*` 工具注册到 `OmniTools()`，并在 `tools/call` 中真实调用 `computeruse.Controller`（加载 `~/.omni/computer_use.json` 配置），返回 MCP 标准 `text` + `image` 内容块。
  - 提供一键注册/卸载到本机 `agy`（`agy mcp add omni-computer-use <omni> mcp`）与 `claude` CLI 的管理函数与状态检测。

### 2.5 原生 UI 集成
- **设置页 (`设置 › Agent › Computer Use`)**：
  - 总开关（`computerUse.enabled`）、写操作强制审批开关、截屏前自动避让提示、TCC 屏幕录制与辅助功能实时检测卡片（一键跳转系统设置 + 重新检测 + 测试截屏预览）、敏感应用黑名单编辑器、CLI MCP 一键注册状态区。
- **线程卡片 (`internal/view/thread`)**：
  - 新增 `"computer"` 类型 `MessageBlock`：紧凑显示动作类型、目标 App、坐标与耗时，利用 `mygo` 原生 `ui.Image` + `ui.DecodeBitmap` 渲染高清截图缩略图，并在点击坐标处绘制红色准星标点；支持点击展开放大视图。
- **Composer 工具栏**：
  - 在输入框底部新增紧凑显示器图标按钮，一键切换当前会话是否允许 Computer Use（开启时高亮，未全局开启或缺少权限时引导至设置）。
