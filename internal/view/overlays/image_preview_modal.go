package overlays

import (
	"fmt"
	"os"
	"sync"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

var (
	previewBmpMu    sync.Mutex
	previewBmpCache = map[string]*ui.Bitmap{}
	previewBmpOrder []string
)

func loadPreviewBitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	cacheKey := path
	if fi, err := os.Stat(path); err == nil {
		cacheKey = fmt.Sprintf("%s#%d", path, fi.ModTime().UnixNano())
	}
	previewBmpMu.Lock()
	if bmp, ok := previewBmpCache[cacheKey]; ok {
		previewBmpMu.Unlock()
		return bmp
	}
	previewBmpMu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	bmp, err := ui.DecodeBitmap(raw)
	if err != nil {
		return nil
	}
	previewBmpMu.Lock()
	if _, exists := previewBmpCache[cacheKey]; !exists {
		if len(previewBmpOrder) >= 24 {
			evict := previewBmpOrder[0]
			previewBmpOrder = previewBmpOrder[1:]
			delete(previewBmpCache, evict)
		}
		previewBmpCache[cacheKey] = bmp
		previewBmpOrder = append(previewBmpOrder, cacheKey)
	}
	previewBmpMu.Unlock()
	return bmp
}

func imagePreviewModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	if len(s.ImagePreviewList) == 0 {
		s.CloseImagePreview()
		return
	}
	if s.ImagePreviewIdx < 0 || s.ImagePreviewIdx >= len(s.ImagePreviewList) {
		s.ImagePreviewIdx = 0
	}
	cur := s.ImagePreviewList[s.ImagePreviewIdx]
	total := len(s.ImagePreviewList)

	w, h := c.Size()
	mw := min(float32(960), w-64)
	mh := min(float32(720), h-64)

	closed := widgets.ModalShell(c, p, mw, mh, i18n.L("图片预览", "Image Preview"), func() {
		// Top Lightbox Header Bar
		ui.Row(c).Height(44).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "image", 15, p.Accent)
			ui.Text(c, cur.Label).FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if cur.Width > 0 && cur.Height > 0 {
				ui.Text(c, fmt.Sprintf("%d × %d", cur.Width, cur.Height)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
			}
			if total > 1 {
				ui.Text(c, fmt.Sprintf("%d / %d", s.ImagePreviewIdx+1, total)).Font("monospace").FontSize(11).
					TextColor(p.Tx2).Padding(2, 6).Radius(5).Background(p.BgHover).SingleLine().Shrink(0)
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "copy", i18n.L("复制图片", "Copy Image"), "").Clicked() {
				if raw, err := state.ReadImageAttachmentPNG(cur); err == nil && len(raw) > 0 {
					c.Services().WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, raw))))
					s.Toast("ok", i18n.L("已复制图片到剪贴板", "Copied image to clipboard"))
				} else {
					s.Toast("warn", i18n.L("无法复制图片", "Failed to copy image"))
				}
			}
			if cur.ImagePath != "" {
				if widgets.IconBtn(c, p, "folder-open", i18n.L("在 Finder 中显示", "Reveal in Finder"), 26, p.Tx2, false).Clicked() {
					s.RevealInFinder(cur.ImagePath)
				}
			}
			if widgets.IconBtn(c, p, "x", i18n.L("关闭预览", "Close Preview"), 26, p.Tx2, false).Clicked() {
				s.CloseImagePreview()
			}
		})

		// Main Image Viewport + Optional Prev/Next Navigation
		body := ui.Box(c).Grow(1).FillWidth().Background(p.BgTerm).Padding(16).Center().Clip()
		if total > 1 {
			if body.OverlayShortcut(0, ui.KeyLeft) {
				s.ImagePreviewIdx = (s.ImagePreviewIdx - 1 + total) % total
			}
			if body.OverlayShortcut(0, ui.KeyRight) {
				s.ImagePreviewIdx = (s.ImagePreviewIdx + 1) % total
			}
		}
		body.Children(func() {
			if bmp := loadPreviewBitmap(cur.ImagePath); bmp != nil {
				maxW := mw - 48
				maxH := mh - 76
				srcW := float32(cur.Width)
				srcH := float32(cur.Height)
				if srcW <= 0 || srcH <= 0 {
					srcW, srcH = maxW, maxH
				}
				scale := maxW / srcW
				if sh := maxH / srcH; sh < scale {
					scale = sh
				}
				if scale > 2.5 {
					scale = 2.5
				}
				dispW := srcW * scale
				dispH := srcH * scale
				if dispW < 48 {
					dispW = 48
				}
				if dispH < 48 {
					dispH = 48
				}
				ui.Image(c, bmp).Size(dispW, dispH).Fit(ui.Contain)
			} else {
				ui.Column(c).Center().Gap(8).Children(func() {
					widgets.Icon(c, "image", 32, p.Tx3)
					ui.Text(c, i18n.L("无法加载图片预览", "Unable to load image preview")).FontSize(13).TextColor(p.Tx3)
				})
			}
			if total > 1 {
				prevBtn := ui.ButtonBase(c).Absolute().Left(14).Top((mh-44)/2-18).Size(36, 36).Radius(18).
					Background(ui.RGBA(0, 0, 0, 0.52)).Center().Cursor(ui.CursorPointer).Label(i18n.L("上一张图片", "Previous Image"))
				if prevBtn.Hovered() {
					prevBtn.Background(ui.RGBA(0, 0, 0, 0.78))
				}
				prevBtn.Children(func() { widgets.Icon(c, "chevron-left", 18, p.White) })
				if prevBtn.Clicked() {
					s.ImagePreviewIdx = (s.ImagePreviewIdx - 1 + total) % total
				}

				nextBtn := ui.ButtonBase(c).Absolute().Right(14).Top((mh-44)/2-18).Size(36, 36).Radius(18).
					Background(ui.RGBA(0, 0, 0, 0.52)).Center().Cursor(ui.CursorPointer).Label(i18n.L("下一张图片", "Next Image"))
				if nextBtn.Hovered() {
					nextBtn.Background(ui.RGBA(0, 0, 0, 0.78))
				}
				nextBtn.Children(func() { widgets.Icon(c, "chevron-right", 18, p.White) })
				if nextBtn.Clicked() {
					s.ImagePreviewIdx = (s.ImagePreviewIdx + 1) % total
				}
			}
		})
	})
	if closed {
		s.CloseImagePreview()
	}
}
