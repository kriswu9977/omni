package thread

import (
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

var (
	attachBmpMu    sync.Mutex
	attachBmpCache = map[string]*ui.Bitmap{}
	attachBmpOrder []string
)

// cachedAttachmentBitmap decodes and caches a persistent ui.Bitmap for an image file path (LRU bounded to 48).
func cachedAttachmentBitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	attachBmpMu.Lock()
	if bmp, ok := attachBmpCache[path]; ok {
		attachBmpMu.Unlock()
		return bmp
	}
	attachBmpMu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	bmp, err := ui.DecodeBitmap(raw)
	if err != nil {
		return nil
	}
	attachBmpMu.Lock()
	if _, exists := attachBmpCache[path]; !exists {
		if len(attachBmpOrder) >= 48 {
			evict := attachBmpOrder[0]
			attachBmpOrder = attachBmpOrder[1:]
			delete(attachBmpCache, evict)
		}
		attachBmpCache[path] = bmp
		attachBmpOrder = append(attachBmpOrder, path)
	}
	attachBmpMu.Unlock()
	return bmp
}

func copyImageAttachmentToClipboard(c *ui.Context, s *state.AppState, ref agent.ContextRef) {
	raw, err := state.ReadImageAttachmentPNG(ref)
	if err != nil || len(raw) == 0 {
		s.Toast("warn", i18n.L("无法复制图片：文件不存在", "Cannot copy image: file not found"))
		return
	}
	c.Services().WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, raw))))
	s.Toast("ok", i18n.L("已复制图片到剪贴板", "Copied image to clipboard"))
}

// tryPasteClipboardImage inspects svc's clipboard for PNG bytes or copied image files.
// Returns true if at least one image was attached (consuming the paste event).
func tryPasteClipboardImage(svc ui.Services, s *state.AppState, pastedText string) bool {
	formats := svc.ClipboardFormats()
	hasPNG := slices.Contains(formats, transfer.PNG)
	hasFiles := slices.Contains(formats, transfer.FileList) || slices.Contains(formats, transfer.URIList)
	if !hasPNG && !hasFiles {
		return false
	}
	// If the clipboard only holds plain text + URI list of non-image files, let text paste proceed.
	if !hasPNG && pastedText != "" && !state.IsImagePath(pastedText) {
		data := svc.ReadClipboardData(transfer.FileList, transfer.URIList)
		n := s.AttachClipboardData(data)
		if n > 0 {
			s.Toast("ok", fmt.Sprintf(i18n.L("已粘贴 %d 张图片（点击缩略图可预览）", "Pasted %d image(s) — click thumbnail to preview"), n))
			return true
		}
		return false
	}
	data := svc.ReadClipboardData(transfer.PNG, transfer.FileList, transfer.URIList)
	n := s.AttachClipboardData(data)
	if n > 0 {
		s.Toast("ok", fmt.Sprintf(i18n.L("已粘贴 %d 张图片（点击缩略图可预览）", "Pasted %d image(s) — click thumbnail to preview"), n))
		return true
	}
	return false
}

// renderImageAttachmentStrip renders clickable rounded image thumbnails (with preview, copy, and optional remove).
func renderImageAttachmentStrip(c *ui.Context, p theme.Palette, s *state.AppState, refs []agent.ContextRef, size float32, justifyEnd bool, onRemove func(origIdx int)) {
	type imgEntry struct {
		origIdx int
		ref     agent.ContextRef
	}
	var imgs []imgEntry
	var previewList []agent.ContextRef
	for i, r := range refs {
		if r.Kind == "img" && r.ImagePath != "" {
			imgs = append(imgs, imgEntry{origIdx: i, ref: r})
			previewList = append(previewList, r)
		}
	}
	if len(imgs) == 0 {
		return
	}

	row := ui.Row(c).FillWidth().Gap(6).Wrap().Padding(2, 2, 4, 2)
	if justifyEnd {
		row.Justify(ui.End)
	}
	row.Children(func() {
		for ii, entry := range imgs {
			e := entry
			previewIdx := ii
			c.Key(fmt.Sprintf("img-thumb-%s-%d", e.ref.ImagePath, e.origIdx))
			card := ui.Box(c).Size(size, size).Radius(9).Background(p.BgCard).Border(1, p.Line2).Clip().Shrink(0)
			card.Children(func() {
				// Clickable preview area
				btn := ui.ButtonBase(c).Fill().Center().Cursor(ui.CursorPointer).
					Label(fmt.Sprintf(i18n.L("预览图片 %s", "Preview image %s"), e.ref.Label))
				btn.Children(func() {
					if bmp := cachedAttachmentBitmap(e.ref.ImagePath); bmp != nil {
						ui.Image(c, bmp).Fill().Fit(ui.Cover)
					} else {
						widgets.Icon(c, "image", 20, p.Tx3)
					}
				})
				widgets.AttachTooltip(c, p, btn, e.ref.Label+i18n.L(" · 点击全屏预览", " · Click to preview"))
				if btn.Clicked() {
					s.OpenImagePreview(previewList, previewIdx)
				}

				// Bottom-left quick copy button
				cpBtn := ui.ButtonBase(c).Absolute().Bottom(3).Left(3).Size(18, 18).Radius(5).
					Background(ui.RGBA(0, 0, 0, 0.58)).Center().Cursor(ui.CursorPointer).
					Label(fmt.Sprintf(i18n.L("复制图片 %s", "Copy image %s"), e.ref.Label))
				if cpBtn.Hovered() {
					cpBtn.Background(ui.RGBA(0, 0, 0, 0.80))
				}
				cpBtn.Children(func() {
					widgets.Icon(c, "copy", 10, p.White)
				})
				if cpBtn.Clicked() {
					copyImageAttachmentToClipboard(c, s, e.ref)
				}

				// Top-right remove button (in composer draft)
				if onRemove != nil {
					rmBtn := ui.ButtonBase(c).Absolute().Top(3).Right(3).Size(18, 18).Radius(9).
						Background(ui.RGBA(0, 0, 0, 0.62)).Center().Cursor(ui.CursorPointer).
						Label(fmt.Sprintf(i18n.L("移除图片 %s", "Remove image %s"), e.ref.Label))
					if rmBtn.Hovered() {
						rmBtn.Background(p.Red)
					}
					rmBtn.Children(func() {
						widgets.Icon(c, "x", 10, p.White)
					})
					if rmBtn.Clicked() {
						onRemove(e.origIdx)
					}
				}
			})
		}
	})
}
