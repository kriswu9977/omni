package keymap

import "time"

// Binding maps an Action ID to GoLand macOS and Windows/Linux shortcuts (PRD 4.13).
type Binding struct {
	ID       string
	Label    string
	Category string // 导航 | 编辑 | 运行与调试 | 版本控制 | 工具窗口 | Agent | 通用
	Mac      string
	Win      string
}

// DefaultGoLand contains the GoLand keymap + Omni Agent shortcuts from prototype/data.js.
var DefaultGoLand = []Binding{
	// 导航
	{ID: "search", Label: "随处搜索", Category: "导航", Mac: "⇧⇧", Win: "Shift Shift"},
	{ID: "findAction", Label: "查找操作", Category: "导航", Mac: "⌘⇧A", Win: "Ctrl+Shift+A"},
	{ID: "gotoClass", Label: "转到类 / 类型", Category: "导航", Mac: "⌘O", Win: "Ctrl+N"},
	{ID: "gotoFile", Label: "转到文件", Category: "导航", Mac: "⌘⇧O", Win: "Ctrl+Shift+N"},
	{ID: "gotoSymbol", Label: "转到符号", Category: "导航", Mac: "⌘⌥O", Win: "Ctrl+Alt+Shift+N"},
	{ID: "findInFiles", Label: "在文件中查找", Category: "导航", Mac: "⌘⇧F", Win: "Ctrl+Shift+F"},
	{ID: "recentFiles", Label: "最近的文件", Category: "导航", Mac: "⌘E", Win: "Ctrl+E"},
	{ID: "gotoDecl", Label: "转到声明或用法", Category: "导航", Mac: "⌘B", Win: "Ctrl+B"},
	{ID: "gotoImpl", Label: "转到实现", Category: "导航", Mac: "⌥⌘B", Win: "Ctrl+Alt+B"},
	{ID: "gotoSuper", Label: "转到超方法", Category: "导航", Mac: "⌘U", Win: "Ctrl+U"},
	{ID: "gotoType", Label: "转到类型声明", Category: "导航", Mac: "⌘⇧B", Win: "Ctrl+Shift+B"},
	{ID: "findUsages", Label: "查找用法", Category: "导航", Mac: "⌥F7", Win: "Alt+F7"},
	{ID: "showUsages", Label: "显示用法", Category: "导航", Mac: "⌥⌘F7", Win: "Ctrl+Alt+F7"},
	{ID: "quickDef", Label: "快速定义", Category: "导航", Mac: "⌥Space", Win: "Ctrl+Shift+I"},
	{ID: "fileStructure", Label: "文件结构", Category: "导航", Mac: "⌘F12", Win: "Ctrl+F12"},
	{ID: "gotoLine", Label: "跳转到行:列", Category: "导航", Mac: "⌘L", Win: "Ctrl+G"},
	{ID: "navBack", Label: "后退", Category: "导航", Mac: "⌘[ / ⌥⌘←", Win: "Ctrl+Alt+←"},
	{ID: "navForward", Label: "前进", Category: "导航", Mac: "⌘] / ⌥⌘→", Win: "Ctrl+Alt+→"},
	// 编辑
	{ID: "intentions", Label: "意图操作 / 快速修复", Category: "编辑", Mac: "⌥⏎", Win: "Alt+Enter"},
	{ID: "rename", Label: "重命名符号", Category: "编辑", Mac: "⇧F6", Win: "Shift+F6"},
	{ID: "commentLine", Label: "行注释", Category: "编辑", Mac: "⌘/", Win: "Ctrl+/"},
	{ID: "formatCode", Label: "格式化代码", Category: "编辑", Mac: "⌥⌘L", Win: "Ctrl+Alt+L"},
	// 运行与调试
	{ID: "run", Label: "运行当前配置", Category: "运行与调试", Mac: "⌃R", Win: "Shift+F10"},
	{ID: "debug", Label: "调试当前配置", Category: "运行与调试", Mac: "⌃D", Win: "Shift+F9"},
	{ID: "stop", Label: "停止进程", Category: "运行与调试", Mac: "⌘F2", Win: "Ctrl+F2"},
	{ID: "toggleBp", Label: "切换行断点", Category: "运行与调试", Mac: "⌘F8", Win: "Ctrl+F8"},
	{ID: "resume", Label: "恢复程序", Category: "运行与调试", Mac: "⌥⌘R", Win: "F9"},
	{ID: "stepOver", Label: "步过", Category: "运行与调试", Mac: "F8", Win: "F8"},
	{ID: "stepInto", Label: "步入", Category: "运行与调试", Mac: "F7", Win: "F7"},
	{ID: "stepOut", Label: "步出", Category: "运行与调试", Mac: "⇧F8", Win: "Shift+F8"},
	{ID: "evalExpr", Label: "计算表达式", Category: "运行与调试", Mac: "⌥F8", Win: "Alt+F8"},
	// 版本控制
	{ID: "commit", Label: "提交变更", Category: "版本控制", Mac: "⌘K", Win: "Ctrl+K"},
	{ID: "push", Label: "推送", Category: "版本控制", Mac: "⌘⇧K", Win: "Ctrl+Shift+K"},
	{ID: "update", Label: "更新项目", Category: "版本控制", Mac: "⌘T", Win: "Ctrl+T"},
	{ID: "branches", Label: "Git 分支弹窗", Category: "版本控制", Mac: "⌃V", Win: "Alt+`"},
	// 工具窗口
	{ID: "tool.editor", Label: "项目 / 编辑器", Category: "工具窗口", Mac: "⌘1", Win: "Alt+1"},
	{ID: "tool.find", Label: "查找", Category: "工具窗口", Mac: "⌘3", Win: "Alt+3"},
	{ID: "tool.run", Label: "运行", Category: "工具窗口", Mac: "⌘4", Win: "Alt+4"},
	{ID: "tool.debug", Label: "调试", Category: "工具窗口", Mac: "⌘5", Win: "Alt+5"},
	{ID: "tool.ssh", Label: "SSH 远程主机", Category: "工具窗口", Mac: "⌘6", Win: "Alt+6"},
	{ID: "tool.database", Label: "数据库", Category: "工具窗口", Mac: "⌘7", Win: "Alt+7"},
	{ID: "tool.http", Label: "HTTP 客户端", Category: "工具窗口", Mac: "⌘8", Win: "Alt+8"},
	{ID: "tool.git", Label: "Git", Category: "工具窗口", Mac: "⌘9", Win: "Alt+9"},
	{ID: "tool.changes", Label: "变更 / 审查", Category: "工具窗口", Mac: "⌘0", Win: "Alt+0"},
	{ID: "tool.terminal", Label: "终端", Category: "工具窗口", Mac: "⌥F12", Win: "Alt+F12"},
	{ID: "maxTool", Label: "最大化当前工具窗口", Category: "工具窗口", Mac: "⌘⇧'", Win: "Ctrl+Shift+'"},
	// Agent
	{ID: "newThread", Label: "新建 Agent 线程", Category: "Agent", Mac: "⌘N", Win: "Ctrl+Alt+N"},
	{ID: "askAgent", Label: "将选区发给 Agent", Category: "Agent", Mac: "⌘I", Win: "Ctrl+I"},
	{ID: "switchModel", Label: "切换模型", Category: "Agent", Mac: "⌃⌥M", Win: "Ctrl+Alt+M"},
	{ID: "approve", Label: "批准当前审批请求", Category: "Agent", Mac: "⌘⇧⏎", Win: "Ctrl+Shift+Enter"},
	{ID: "interrupt", Label: "中断 Agent", Category: "Agent", Mac: "⌘.", Win: "Ctrl+."},
	{ID: "toggleSidebar", Label: "显示 / 隐藏线程侧栏", Category: "Agent", Mac: "⌃⌥S", Win: "Ctrl+Alt+Shift+B"},
	{ID: "toggleAgent", Label: "收起 / 展开 Agent 面板", Category: "Agent", Mac: "⌃⌥P", Win: "Ctrl+Alt+P"},
	{ID: "view.workflows", Label: "工作流画布", Category: "Agent", Mac: "⌃⌥W", Win: "Ctrl+Alt+W"},
	{ID: "view.automations", Label: "自动化中心", Category: "Agent", Mac: "⌃⌥A", Win: "Ctrl+Alt+A"},
	// 通用
	{ID: "openSettings", Label: "打开设置", Category: "通用", Mac: "⌘,", Win: "Ctrl+Alt+S"},
	{ID: "cheatsheet", Label: "快捷键速查", Category: "通用", Mac: "⇧/", Win: "Shift+/"},
}

// DoubleShiftDetector detects double-Shift within 350ms without intervening keys (§4.22).
type DoubleShiftDetector struct {
	lastShift      time.Time
	onlyShiftSince bool
	Threshold      time.Duration
}

func (d *DoubleShiftDetector) OnShiftDown(now time.Time) bool {
	th := d.Threshold
	if th <= 0 {
		th = 350 * time.Millisecond
	}
	if d.onlyShiftSince && !d.lastShift.IsZero() && now.Sub(d.lastShift) < th {
		d.lastShift = time.Time{}
		d.onlyShiftSince = false
		return true
	}
	d.lastShift = now
	d.onlyShiftSince = true
	return false
}

func (d *DoubleShiftDetector) OnOtherKey() {
	d.onlyShiftSince = false
}
