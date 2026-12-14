package state

import (
	"fmt"
	"path/filepath"

	"omni/internal/agent"
	"omni/internal/runcfg"
	"omni/internal/view/dock"
)

// OpenRunConfigDialog clones current run configs into draft and opens the modal.
func (s *AppState) OpenRunConfigDialog() {
	s.RunCfgDraft = make([]runcfg.RunConfig, len(s.RunConfigs))
	for i, c := range s.RunConfigs {
		s.RunCfgDraft[i] = runcfg.Clone(c)
	}
	s.RunCfgSelID = s.ActiveRunID
	if s.RunCfgSelID == "" && len(s.RunCfgDraft) > 0 {
		s.RunCfgSelID = s.RunCfgDraft[0].ID
	}
	s.RunCfgTab = "cfg"
	s.RunCfgDirty = false
	s.Modal = ModalRunCfg
}

// OpenThreadContextMenu builds the full prototype thread context menu (PRD 4.17.2).
func (s *AppState) OpenThreadContextMenu(th *Thread) {
	if th == nil {
		return
	}
	pinLbl := "置顶线程"
	pinIc := "pin"
	if th.Pinned {
		pinLbl = "取消置顶"
		pinIc = "pin-off"
	}
	unreadLbl := "标记为未读"
	if th.Unread {
		unreadLbl = "标记为已读"
	}
	live := th.Status == "running" || th.Status == "approval"

	items := []ContextMenuItem{
		{Icon: "message-square", Label: "打开线程", OnClick: func() { s.OpenThread(th.ID) }},
		{Icon: "git-compare", Label: "审查改动", OnClick: func() { s.OpenThread(th.ID); s.Layout.Activate(dock.ToolChanges, false) }},
		{Sep: true},
		{Icon: pinIc, Label: pinLbl, OnClick: func() { th.Pinned = !th.Pinned }},
		{Icon: "mail", Label: unreadLbl, OnClick: func() { th.Unread = !th.Unread }},
		{Icon: "copy", Label: "复制线程链接", Hint: "omni://thread/" + th.ID, OnClick: func() { s.Toast("ok", "已复制 omni://thread/"+th.ID) }},
		{Icon: "copy", Label: "复制分支名", Hint: th.Branch, OnClick: func() { s.Toast("ok", "已复制分支名 "+th.Branch) }},
		{Sep: true},
		{Icon: "git-fork", Label: "分叉为新线程", OnClick: func() {
			cp := *th
			cp.ID = fmt.Sprintf("%s_fork", th.ID)
			cp.Title = th.Title + "（分叉）"
			cp.Pinned = false
			s.Threads = append([]*Thread{&cp}, s.Threads...)
			s.OpenThread(cp.ID)
			s.Toast("ok", "已分叉为新线程")
		}},
		{Icon: "split", Label: "并行尝试多个方案…", OnClick: func() {
			s.Parallel.ParentID = th.ID
			s.Modal = ModalParallel
		}},
		{Icon: "link", Label: "附加工作区…", OnClick: func() {
			s.Modal = ModalAttachWS
		}},
		{Icon: "git-pull-request", Label: "创建 PR…", OnClick: func() {
			s.Toast("ok", "已为分支 "+th.Branch+" 准备 PR")
		}},
		{Sep: true},
		{Icon: "archive", Label: "归档线程", Disabled: live, Hint: func() string {
			if live {
				return "请先停止"
			}
			return ""
		}(), OnClick: func() {
			th.Archived = true
			s.Toast("info", "已归档，可在「设置 › 已归档线程」恢复")
		}},
		{Icon: "trash-2", Label: "删除线程", Danger: true, OnClick: func() {
			out := s.Threads[:0]
			for _, t := range s.Threads {
				if t.ID != th.ID {
					out = append(out, t)
				}
			}
			s.Threads = out
			s.Toast("warn", "已删除线程「"+th.Title+"」")
		}},
	}
	s.ContextMenuTitle = th.Title
	s.ContextMenuItems = items
	s.Modal = ModalContextMenu
}

// OpenAttachMenu opens the composer '+' attachment context menu.
func (s *AppState) OpenAttachMenu() {
	ws := s.ActiveWorkspace()
	curFile := "internal/refund/calc.go"
	if ws != nil && ws.IDE != nil && ws.IDE.ActiveFile != "" {
		curFile = ws.IDE.ActiveFile
	}
	s.ContextMenuX, s.ContextMenuY, s.ContextMenuAnchored = s.PointerX, s.PointerY, s.PointerValid
	s.ContextMenuTitle = "附加图片与上下文"
	s.ContextMenuItems = []ContextMenuItem{
		{Icon: "image", Label: "选择本地图片…", Hint: "多选", Accent: true, OnClick: func() {
			s.ChooseAndAttachImageFile()
		}},
		{Icon: "clipboard", Label: "粘贴剪贴板图片", Kbd: "⌘V", OnClick: func() {
			s.PendingClipboardImagePaste = true
		}},
		{Sep: true},
		{Icon: "file-code", Label: "当前文件", Hint: filepath.Base(curFile), OnClick: func() {
			s.AddContext(agent.ContextRef{Kind: "file", Label: curFile})
		}},
		{Icon: "text-cursor", Label: "当前光标所在函数", Hint: "CalcRefund()", OnClick: func() {
			s.AddContext(agent.ContextRef{Kind: "sel", Label: "CalcRefund() · calc.go:15-36"})
		}},
		{Icon: "square-terminal", Label: "终端输出（最近 50 行）", OnClick: func() {
			s.AddContext(agent.ContextRef{Kind: "term", Label: "终端输出（最近 50 行）"})
		}},
		{Icon: "bug", Label: "调试快照（调用栈与变量）", Disabled: !s.DebugActive, OnClick: func() {
			s.AddContext(agent.ContextRef{Kind: "dbg", Label: fmt.Sprintf("调试快照 · calc.go:%d", s.DebugLine)})
		}},
		{Icon: "git-compare", Label: "当前分支 Diff", OnClick: func() {
			s.AddContext(agent.ContextRef{Kind: "git", Label: "Diff · 7 个文件"})
		}},
		{Icon: "database", Label: "数据库 Schema", Hint: "orders@prod-ro", OnClick: func() {
			s.AddContext(agent.ContextRef{Kind: "db", Label: "orders@prod-ro"})
		}},
		{Icon: "server", Label: "SSH 远程主机", Hint: "prod-api-01", OnClick: func() {
			s.AddContext(agent.ContextRef{Kind: "ssh", Label: "prod-api-01"})
		}},
	}
	s.Modal = ModalContextMenu
}
