package tools

import (
	"github.com/egoist/mygo/ui"

	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

// ToolHeader renders the universal 38px IDE tool window header (.tw-head) with
// tool-specific actions plus the sticky-right .tw-ctl cluster (Options / Maximize / Hide).
func ToolHeader(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed, id dock.ToolID, icon, title, sub string, extra func()) {
	ui.Row(c).Height(38).FillWidth().Padding(0, 8, 0, 12).Gap(7).
		Background(p.BgPanel).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).
		AlignItems(ui.Center).Shrink(0).Children(func() {
		widgets.Icon(c, icon, 15, p.Tx2)
		ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Shrink(0)
		if sub != "" && !comp.HideHeaderSub {
			ui.Text(c, sub).FontSize(12).TextColor(p.Tx3).SingleLine().Ellipsis("…").Shrink(1)
		}
		ui.Spacer(c)
		if extra != nil {
			extra()
		}
		// Sticky-right .tw-ctl: Options (full IDE only) / Maximize / Hide
		if !s.Layout.IDEDisabled {
			if widgets.IconBtn(c, p, "ellipsis-vertical", "窗口停靠选项", 24, p.Tx3, false).Clicked() {
				openDockMenu(s, id)
			}
		}
		isMax := s.Layout.Maximized == id
		maxIc := "maximize-2"
		if isMax {
			maxIc = "minimize-2"
		}
		if widgets.IconBtn(c, p, maxIc, "最大化 / 还原", 24, p.Tx3, isMax).Clicked() {
			if isMax {
				s.Layout.Maximized = ""
			} else {
				s.Layout.Maximized = id
			}
		}
		if widgets.IconBtn(c, p, "minus", "隐藏工具窗口", 24, p.Tx3, false).Clicked() {
			side := s.Layout.SideOf(id)
			if s.Layout.Maximized == id {
				s.Layout.Maximized = ""
			}
			if side == dock.SideMain {
				s.Layout.IDEHidden = true
			} else if side == dock.SideFloat {
				s.Layout.FloatOpen[id] = false
			} else {
				s.Layout.Active[side] = ""
			}
		}
	})
}

func openDockMenu(s *state.AppState, id dock.ToolID) {
	meta := dock.Meta(id)
	cur := s.Layout.SideOf(id)
	items := []state.ContextMenuItem{}
	if !meta.Fixed {
		items = append(items,
			state.ContextMenuItem{Header: "移动到停靠区"},
			state.ContextMenuItem{Icon: "panel-top", Label: "主区域", Checked: cur == dock.SideMain, OnClick: func() { s.Layout.MoveTo(id, dock.SideMain) }},
			state.ContextMenuItem{Icon: "panel-bottom", Label: "底部停靠区", Checked: cur == dock.SideBottom, OnClick: func() { s.Layout.MoveTo(id, dock.SideBottom) }},
			state.ContextMenuItem{Icon: "panel-right", Label: "右侧停靠区", Checked: cur == dock.SideRight, OnClick: func() { s.Layout.MoveTo(id, dock.SideRight) }},
			state.ContextMenuItem{Icon: "app-window", Label: "浮动窗口", Checked: cur == dock.SideFloat, OnClick: func() { s.Layout.MoveTo(id, dock.SideFloat) }},
			state.ContextMenuItem{Sep: true},
		)
	}
	items = append(items,
		state.ContextMenuItem{Icon: "maximize-2", Label: "最大化 / 还原", OnClick: func() {
			if s.Layout.Maximized == id {
				s.Layout.Maximized = ""
			} else {
				s.Layout.Maximized = id
			}
		}},
		state.ContextMenuItem{Icon: "rotate-ccw", Label: "恢复默认布局", OnClick: func() {
			s.Layout.ApplyPreset("reset")
		}},
	)
	s.OpenContextMenu(meta.Title+" · 窗口选项", items)
}
