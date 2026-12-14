package widgets

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"omni/internal/view/icons"
	"omni/internal/view/theme"
)

// Icon renders a Lucide SVG icon at the given pixel size and color.
func Icon(c *ui.Context, name string, size float32, color ui.Color) ui.Element {
	return ui.Icon(c, icons.Get(name)).Size(size, size).TextColor(color).Shrink(0)
}

// AttachTooltip attaches an IDEA-styled hover tooltip above (or below) anchor.
func AttachTooltip(c *ui.Context, p theme.Palette, anchor ui.Element, text string) {
	AttachTooltipSide(c, p, anchor, text, ui.AnchorTop, ui.AnchorBottom)
}

// AttachTooltipSide attaches an IDEA-styled hover tooltip on a specific preferred/fallback side.
func AttachTooltipSide(c *ui.Context, p theme.Palette, anchor ui.Element, text string, prefer, fallback ui.Anchor) {
	if text == "" {
		return
	}
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.Padding(4, 8).Radius(6).Background(p.BgMenu).Border(1, p.Line3).
			Shadow(0, 4, 14, 0, p.Shadow1).Shadow(0, 1, 3, 0, p.Shadow2).
			AttachTo(anchor, prefer, fallback).Margin(4)
		tip.Children(func() {
			ui.Text(c, text).FontSize(11.5).TextColor(p.Tx).SingleLine()
		})
	})
}

// IconBtn renders a square prototype `.icon-btn` (28px, 26px sm, 22px xs) with hover tooltip.
func IconBtn(c *ui.Context, p theme.Palette, iconName, label string, size float32, color ui.Color, active bool) ui.Element {
	icSize := float32(15)
	radius := float32(7)
	if size <= 22 {
		icSize = 13
		radius = 5
	} else if size <= 26 {
		icSize = 14
	}
	b := ui.ButtonBase(c).Size(size, size).Radius(radius).Center().Shrink(0).Label(label).Cursor(ui.CursorPointer)
	if active {
		b.Background(p.AccentSoft)
		color = p.Accent
	} else if b.Hovered() {
		b.Background(p.BgHover)
		if color == p.Tx2 {
			color = p.Tx
		}
	}
	b.Children(func() {
		Icon(c, iconName, icSize, color)
	})
	AttachTooltip(c, p, b, label)
	return b
}

// BtnStyle selects prototype button variants (.btn, .primary, .ghost, .accent, .danger).
type BtnStyle uint8

const (
	BtnDefault BtnStyle = iota
	BtnPrimary
	BtnGhost
	BtnAccent
	BtnDanger
)

// Btn renders a prototype `.btn` with optional icon, text, and kbd hint.
func Btn(c *ui.Context, p theme.Palette, style BtnStyle, height float32, iconName, text, kbd string) ui.Element {
	padX := float32(10)
	fs := float32(12.5)
	radius := float32(7)
	icSize := float32(14)
	if height <= 24 {
		padX = 8
		fs = 12
		radius = 6
		icSize = 13
	} else if height >= 30 {
		padX = 12
		fs = 13
		radius = 8
	}

	bg := p.BgElev
	border := p.Line2
	fg := p.Tx
	icColor := p.Tx2

	switch style {
	case BtnPrimary:
		bg = p.Accent
		border = ui.Transparent
		fg = p.White
		icColor = p.White
	case BtnGhost:
		bg = ui.Transparent
		border = ui.Transparent
		fg = p.Tx2
		icColor = p.Tx2
	case BtnAccent:
		bg = p.AccentSoft
		border = p.AccentLine
		fg = p.Accent
		icColor = p.Accent
	case BtnDanger:
		bg = p.Red.Alpha(0.14)
		border = p.Red.Alpha(0.4)
		fg = p.Red
		icColor = p.Red
	}

	b := ui.ButtonBase(c).Height(height).Padding(0, padX).Radius(radius).
		AlignItems(ui.Center).Gap(5).Shrink(0).Cursor(ui.CursorPointer).
		Label(text)
	if border != ui.Transparent {
		b.Border(1, border)
	}
	if b.Hovered() {
		switch style {
		case BtnPrimary:
			bg = p.Accent.Alpha(0.90)
		case BtnGhost:
			bg = p.BgHover
			fg = p.Tx
			icColor = p.Tx
		default:
			bg = p.BgActive
		}
	}
	b.Background(bg)
	b.Children(func() {
		if iconName != "" {
			Icon(c, iconName, icSize, icColor)
		}
		if text != "" {
			ui.Text(c, text).FontSize(fs).TextColor(fg).SingleLine()
		}
		if kbd != "" {
			Kbd(c, p, kbd, style == BtnPrimary)
		}
	})
	return b
}

// Kbd renders a prototype `<kbd>` shortcut cap.
func Kbd(c *ui.Context, p theme.Palette, text string, onPrimary bool) {
	bg := p.BgHover
	border := p.Line2
	fg := p.Tx2
	if onPrimary {
		bg = ui.RGBA(255, 255, 255, 0.18)
		border = ui.Transparent
		fg = p.White
	}
	box := ui.Box(c).Height(18).MinWidth(18).Padding(0, 5).Radius(4).
		Background(bg).Center().Shrink(0)
	if border != ui.Transparent {
		box.Border(1, border)
	}
	box.Children(func() {
		ui.Text(c, text).FontSize(10.5).TextColor(fg).SingleLine()
	})
}

// Chip renders a prototype `.chip` (height 20-22px, rounded 6px).
func Chip(c *ui.Context, p theme.Palette, iconName, text string, fg, bg ui.Color) ui.Element {
	if fg == ui.Transparent {
		fg = p.Tx2
	}
	if bg == ui.Transparent {
		bg = p.BgHover
	}
	return ui.Row(c).Height(20).Padding(0, 6).Radius(6).Background(bg).
		AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
		if iconName != "" {
			Icon(c, iconName, 12, fg)
		}
		ui.Text(c, text).FontSize(11.5).TextColor(fg).SingleLine()
	})
}

// Tag renders a prototype `.tag` (bordered 20px badge).
func Tag(c *ui.Context, p theme.Palette, text string, fg, border, bg ui.Color) ui.Element {
	if fg == ui.Transparent {
		fg = p.Tx2
	}
	if border == ui.Transparent {
		border = p.Line
	}
	if bg == ui.Transparent {
		bg = p.BgHover
	}
	return ui.Box(c).Height(20).Padding(0, 6).Radius(5).Background(bg).Border(1, border).
		Center().Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(11).TextColor(fg).SingleLine()
	})
}

// Pill renders a prototype `.pill` (999px rounded border pill button).
func Pill(c *ui.Context, p theme.Palette, iconName, text string, accent bool) ui.Element {
	fg := p.Tx2
	border := p.Line2
	bg := ui.Transparent
	if accent {
		fg = p.Accent
		border = p.AccentLine
		bg = p.AccentWeak
	}
	b := ui.ButtonBase(c).Height(24).Padding(0, 9).Radius(999).Border(1, border).
		AlignItems(ui.Center).Gap(5).Shrink(0).Cursor(ui.CursorPointer).Label(text)
	if b.Hovered() {
		if !accent {
			bg = p.BgHover
			fg = p.Tx
		} else {
			bg = p.AccentSoft
		}
	}
	b.Background(bg)
	b.Children(func() {
		if iconName != "" {
			Icon(c, iconName, 13, fg)
		}
		if text != "" {
			ui.Text(c, text).FontSize(12).TextColor(fg).SingleLine()
		}
	})
	return b
}

// DiffStat renders `+added −removed` in green/red monospace.
func DiffStat(c *ui.Context, p theme.Palette, added, removed int) {
	if added == 0 && removed == 0 {
		return
	}
	ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
		if added > 0 {
			ui.Text(c, fmt.Sprintf("+%d", added)).Font("monospace").FontSize(11).FontWeight(500).TextColor(p.Green).SingleLine()
		}
		if removed > 0 {
			ui.Text(c, fmt.Sprintf("−%d", removed)).Font("monospace").FontSize(11).FontWeight(500).TextColor(p.Red).SingleLine()
		}
	})
}

// ProjTile renders the colored project monogram square (.proj-tile: 20px / 18px / 15px).
func ProjTile(c *ui.Context, abbr, colorHex string, size float32) {
	col := ui.Hex(colorHex)
	fs := float32(9)
	rad := float32(5)
	if size <= 16 {
		fs = 7.5
		rad = 4
	} else if size >= 24 {
		fs = 10
		rad = 6
	}
	ui.Box(c).Size(size, size).Radius(rad).Background(col.Alpha(0.20)).Center().Shrink(0).Children(func() {
		ui.Text(c, abbr).FontSize(fs).Bold().TextColor(col).SingleLine()
	})
}

// PvDot renders the colored provider badge (.pv-dot: 15px xs / 18px / 20px sm / 34px lg).
func PvDot(c *ui.Context, letter, colorHex string, size float32) {
	col := ui.Hex(colorHex)
	fs := float32(10)
	rad := float32(5)
	if size <= 16 {
		fs = 8.5
		rad = 4
	} else if size >= 30 {
		fs = 15
		rad = 9
	}
	ui.Box(c).Size(size, size).Radius(rad).Background(col).Center().Shrink(0).Children(func() {
		ui.Text(c, letter).FontSize(fs).Bold().TextColor(ui.Hex("#ffffff")).SingleLine()
	})
}

// StatusDot renders the 7x7 thread status dot (running / approval / done / idle / queued).
func StatusDot(c *ui.Context, p theme.Palette, status string) {
	switch status {
	case "running":
		ui.Box(c).Size(8, 8).Radius(4).Background(p.Accent).Border(1.5, p.AccentSoft).Shrink(0)
	case "approval":
		ui.Box(c).Size(8, 8).Radius(4).Background(p.Yellow).Border(1.5, p.Yellow.Alpha(0.25)).Shrink(0)
	case "done":
		ui.Box(c).Size(7, 7).Radius(3.5).Background(p.Green.Alpha(0.80)).Shrink(0)
	case "queued":
		ui.Box(c).Size(7, 7).Radius(3.5).Border(1.5, p.Tx3).Shrink(0)
	case "failed":
		ui.Box(c).Size(7, 7).Radius(3.5).Background(p.Red).Shrink(0)
	default:
		ui.Box(c).Size(7, 7).Radius(3.5).Background(p.Tx3.Alpha(0.50)).Shrink(0)
	}
}

// SegItem defines a button inside a prototype `.seg` segmented control.
type SegItem struct {
	ID    string
	Icon  string
	Label string
}

// Segmented renders a prototype `.seg` control and returns the newly selected ID if clicked.
func Segmented(c *ui.Context, p theme.Palette, active string, height float32, items []SegItem, iconOnly bool) string {
	next := active
	ui.Row(c).Background(p.BgHover).Radius(7).Padding(2).Gap(1).AlignItems(ui.Center).Shrink(0).Children(func() {
		for _, it := range items {
			on := it.ID == active
			btn := ui.ButtonBase(c).Height(height).Padding(0, 8).Radius(5).
				AlignItems(ui.Center).Gap(4).Cursor(ui.CursorPointer).Label(it.Label)
			fg := p.Tx2
			if on {
				btn.Background(p.BgElev)
				fg = p.Tx
			} else if btn.Hovered() {
				fg = p.Tx
			}
			btn.Children(func() {
				if it.Icon != "" {
					Icon(c, it.Icon, 13, fg)
				}
				if !iconOnly && it.Label != "" {
					ui.Text(c, it.Label).FontSize(12).TextColor(fg).SingleLine()
				}
			})
			if btn.Clicked() {
				next = it.ID
			}
			if iconOnly && it.Label != "" {
				AttachTooltip(c, p, btn, it.Label)
			}
		}
	})
	return next
}

// ToggleSwitch renders the exact 32×18 prototype `.switch` toggle.
func ToggleSwitch(c *ui.Context, p theme.Palette, on bool, label string) bool {
	next := on
	bg := p.Line3
	if on {
		bg = p.Accent
	}
	sw := ui.ButtonBase(c).Size(32, 18).Radius(9).Background(bg).Shrink(0).
		Cursor(ui.CursorPointer).Label(label)
	sw.Children(func() {
		knob := ui.Box(c).Size(14, 14).Radius(7).Background(p.White).Absolute().Top(2)
		if on {
			knob.Left(16)
		} else {
			knob.Left(2)
		}
	})
	if sw.Clicked() {
		next = !on
	}
	return next
}

// TriCheck renders a 15×15 checkbox supporting unchecked (0), checked (1), and indeterminate/mixed (2, "—").
func TriCheck(c *ui.Context, p theme.Palette, state int, label string) bool {
	b := ui.ButtonBase(c).Size(15, 15).Radius(4).Center().Shrink(0).Cursor(ui.CursorPointer).Label(label)
	if state == 1 || state == 2 {
		b.Background(p.Accent)
	} else {
		b.Background(p.BgInput).Border(1, p.Line3)
	}
	b.Children(func() {
		if state == 1 {
			Icon(c, "check", 11, p.White)
		} else if state == 2 {
			Icon(c, "minus", 11, p.White)
		}
	})
	return b.Clicked()
}

// VSep draws a vertical 1×18 separator (`.tb-sep`).
func VSep(c *ui.Context, p theme.Palette, height float32) {
	ui.Box(c).Size(1, height).Background(p.Line2).Margin(0, 4).Shrink(0)
}

// HSep draws a horizontal 1px divider line.
func HSep(c *ui.Context, p theme.Palette) {
	ui.Box(c).Height(1).FillWidth().Background(p.Line).Shrink(0)
}

// SearchBox renders a prototype `.input-ic` search input with leading magnifying glass icon and clear button.
func SearchBox(c *ui.Context, p theme.Palette, val *string, placeholder string, height float32) bool {
	changed := false
	ui.Row(c).Height(height).Padding(0, 6, 0, 8).Radius(7).Background(p.BgInput).Border(1, p.Line2).
		AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(80).Children(func() {
		Icon(c, "search", 13.5, p.Tx3)
		in := ui.TextInputBase(c, val).Placeholder(placeholder).FontSize(12.5).TextColor(p.Tx).
			Grow(1).FillHeight().Label(placeholder)
		changed = in.Changed()
		if val != nil && *val != "" {
			clr := ui.ButtonBase(c).Size(18, 18).Radius(4).Center().Shrink(0).Cursor(ui.CursorPointer).Label("清除搜索")
			if clr.Hovered() {
				clr.Background(p.BgHover)
			}
			clr.Children(func() { Icon(c, "x", 11.5, p.Tx3) })
			if clr.Clicked() {
				*val = ""
				changed = true
			}
			AttachTooltip(c, p, clr, "清除搜索")
		}
	})
	return changed
}

// SelectOption is one value/label pair for Select.
type SelectOption struct {
	Value string
	Label string
}

// Select renders a prototype `.inp` dropdown select using ui.SelectBase.
// Returns the (possibly updated) value.
func Select(c *ui.Context, p theme.Palette, cur string, width float32, opts []SelectOption, label string) string {
	val := cur
	display := cur
	for _, o := range opts {
		if o.Value == cur {
			display = o.Label
			break
		}
	}
	if display == "" && len(opts) > 0 {
		display = opts[0].Label
	}
	sel := ui.SelectBase(c, &val)
	trig := sel.Trigger.Height(28).Padding(0, 10).Radius(7).Background(p.BgInput).Border(1, p.Line2).
		AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Shrink(0).Label(label)
	if width > 0 {
		trig.Width(width)
	} else {
		trig.MinWidth(130)
	}
	if trig.Hovered() {
		trig.Border(1, p.Line3)
	}
	trig.Children(func() {
		ui.Text(c, display).FontSize(12.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
		Icon(c, "chevron-down", 13, p.Tx3)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(9).Background(p.BgMenu).Border(1, p.Line2).
			Shadow(0, 10, 28, 0, p.Shadow1).MinWidth(max(width, 160))
		for _, o := range opts {
			opt := o
			it := sel.Item(opt.Value).Height(28).Padding(0, 10).Radius(6).
				AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer)
			fg := p.Tx
			if it.Highlighted() || it.Hovered() {
				it.Background(p.BgHover)
			}
			if opt.Value == val {
				fg = p.Accent
			}
			it.Children(func() {
				ui.Text(c, opt.Label).FontSize(12.5).TextColor(fg).SingleLine().Grow(1)
				if opt.Value == val {
					Icon(c, "check", 13, p.Accent)
				}
			})
		}
	})
	return val
}

// InputBox renders a single-line styled `.inp` text field matching Omni's palette.
func InputBox(c *ui.Context, p theme.Palette, val *string, placeholder string, width float32, mono bool, label string) bool {
	in := ui.TextInputBase(c, val).Height(28).Padding(0, 9).Radius(7).
		Background(p.BgInput).Border(1, p.Line2).FontSize(12.5).TextColor(p.Tx).
		Placeholder(placeholder).Label(label)
	if width > 0 {
		in.Width(width).Shrink(0)
	} else {
		in.Grow(1)
	}
	if mono {
		in.Font("monospace").FontSize(12)
	}
	return in.Changed()
}

// ModalShell draws a dimmed backdrop + centered elevated dialog card matching prototype `.overlay` + `.modal`.
// Returns true if the user dismissed via backdrop click or Escape.
func ModalShell(c *ui.Context, p theme.Palette, width, height float32, label string, content func()) bool {
	closed := false
	ui.Overlay(c, func() {
		back := ui.Box(c).Absolute().Top(0).Right(0).Bottom(0).Left(0).
			Background(ui.RGBA(0, 0, 0, 0.52)).Center().Modal()
		back.Children(func() {
			w, h := c.Size()
			mw := min(width, w-32)
			mh := h - 32
			if height > 0 {
				mh = min(height, h-32)
			}
			card := ui.Column(c).Width(mw).MaxHeight(mh).Radius(12).
				Background(p.BgMenu).Border(1, p.Line2).
				Shadow(0, 14, 44, 0, p.Shadow1).Shadow(0, 2, 8, 0, p.Shadow2).
				Clip().Role(ui.RoleDialog).Label(label)
			if height > 0 {
				card.Height(mh)
			}
			card.Children(content)
			if card.PressedOutside() || back.OverlayShortcut(0, ui.KeyEscape) {
				closed = true
			}
		})
	})
	return closed
}

// AnchoredPopup draws an IntelliJ IDEA-style floating popup anchored directly at (x, y),
// with smart edge clamping and automatic left/up flipping when near window borders.
// When anchored is false (e.g. opened via keyboard shortcut without pointer), it centers cleanly.
func AnchoredPopup(c *ui.Context, p theme.Palette, x, y float32, anchored bool, width, estHeight, maxHeight float32, label string, content func()) bool {
	closed := false
	ui.Overlay(c, func() {
		w, h := c.Size()
		mw := min(width, w-20)
		mh := h - 20
		if maxHeight > 0 {
			mh = min(maxHeight, h-20)
		}
		if estHeight <= 0 {
			estHeight = min(float32(300), mh)
		}
		var left, top float32
		if !anchored {
			left = (w - mw) / 2
			top = (h - estHeight) / 2
		} else {
			left = x + 2
			top = y + 6
			// When triggered from the 42px top TitleBar, drop cleanly below the bar.
			if y <= 46 {
				top = max(44, y+8)
			}
			if left+mw > w-10 {
				if mw <= 320 && x-mw-2 >= 8 {
					left = x - mw - 2
				} else {
					left = w - mw - 12
				}
			}
			if top+estHeight > h-10 {
				if y-estHeight-6 >= 10 {
					top = y - estHeight - 6
				} else {
					top = h - estHeight - 10
				}
			}
		}
		if left < 8 {
			left = 8
		}
		if left+mw > w-8 {
			left = max(8, w-mw-8)
		}
		if top < 8 {
			top = 8
		}
		if top+estHeight > h-8 {
			top = max(8, h-estHeight-8)
		}

		back := ui.Box(c).Absolute().Top(0).Right(0).Bottom(0).Left(0).Modal()
		back.Children(func() {
			card := ui.Column(c).Absolute().Left(left).Top(top).Width(mw).MaxHeight(mh).Radius(10).
				Background(p.BgMenu).Border(1, p.Line2).
				Shadow(0, 12, 36, 0, p.Shadow1).Shadow(0, 2, 8, 0, p.Shadow2).
				Clip().Role(ui.RoleDialog).Label(label)
			if maxHeight > 0 && estHeight >= mh {
				card.Height(mh)
			}
			card.Children(content)
			if card.PressedOutside() || back.OverlayShortcut(0, ui.KeyEscape) {
				closed = true
			}
		})
	})
	return closed
}
