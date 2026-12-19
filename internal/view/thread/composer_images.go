package thread

import (
	"fmt"
	"os"
	"slices"
	"strings"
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
// Cache keys include file modification time so newly regenerated/rerolled images refresh immediately.
func cachedAttachmentBitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	cacheKey := path
	if fi, err := os.Stat(path); err == nil {
		cacheKey = fmt.Sprintf("%s#%d", path, fi.ModTime().UnixNano())
	}
	attachBmpMu.Lock()
	if bmp, ok := attachBmpCache[cacheKey]; ok {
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
	if _, exists := attachBmpCache[cacheKey]; !exists {
		if len(attachBmpOrder) >= 48 {
			evict := attachBmpOrder[0]
			attachBmpOrder = attachBmpOrder[1:]
			delete(attachBmpCache, evict)
		}
		attachBmpCache[cacheKey] = bmp
		attachBmpOrder = append(attachBmpOrder, cacheKey)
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

// tryPasteClipboardImage inspects svc's clipboard for copied image files or raw image bytes
// (PNG, JPEG, WebP, GIF, BMP, TIFF, HEIC), with macOS native NSImage fallback.
// Returns true if at least one image was attached (consuming the paste event).
func tryPasteClipboardImage(svc ui.Services, s *state.AppState, pastedText string) bool {
	formats := svc.ClipboardFormats()
	hasFiles := slices.Contains(formats, transfer.FileList) || slices.Contains(formats, transfer.URIList)

	var imgFormats []transfer.Format
	for _, f := range formats {
		if f == transfer.PNG || strings.HasPrefix(strings.ToLower(string(f)), "image/") {
			imgFormats = append(imgFormats, f)
		}
	}

	// 1. Check copied image files first (Finder ⌘C puts file-url + file icon TIFF)
	if hasFiles {
		data := svc.ReadClipboardData(transfer.FileList, transfer.URIList)
		if n := s.AttachClipboardData(data); n > 0 {
			s.Toast("ok", fmt.Sprintf(i18n.L("已粘贴 %d 张图片（点击缩略图可放大预览）", "Pasted %d image(s) — click thumbnail to preview"), n))
			return true
		}
	}

	// 2. Check raw clipboard image formats (PNG/JPEG/WebP/GIF/BMP/TIFF/HEIC)
	if len(imgFormats) > 0 {
		// If plain text is present AND clipboard only has a non-image Finder icon from a non-image file,
		// avoid hijacking normal text paste when a non-image file was copied.
		if !(hasFiles && pastedText != "" && !state.IsImagePath(pastedText)) {
			data := svc.ReadClipboardData(imgFormats...)
			if n := s.AttachClipboardData(data); n > 0 {
				s.Toast("ok", fmt.Sprintf(i18n.L("已粘贴 %d 张图片（点击缩略图可放大预览）", "Pasted %d image(s) — click thumbnail to preview"), n))
				return true
			}
		}
	}

	// 3. Real macOS desktop fallback via NSImage(pasteboard:) when clipboard has no plain text
	// (handles WeChat, Lark, Snipaste, CleanShot, Preview, etc.)
	if strings.TrimSpace(pastedText) == "" {
		if n := s.AttachMacNativeClipboardImage(); n > 0 {
			s.Toast("ok", fmt.Sprintf(i18n.L("已粘贴 %d 张图片（点击缩略图可放大预览）", "Pasted %d image(s) — click thumbnail to preview"), n))
			return true
		}
	}
	return false
}

// renderImageAttachmentStrip renders clickable rounded image thumbnails (explicit GPU pixel sizing,
// hover dimension/zoom badge, quick clipboard copy, and optional remove).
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

	row := ui.Row(c).FillWidth().Gap(8).Wrap().Padding(2, 2, 6, 2)
	if justifyEnd {
		row.Justify(ui.End)
	}
	row.Children(func() {
		for ii, entry := range imgs {
			e := entry
			previewIdx := ii
			c.Key(fmt.Sprintf("img-thumb-%s-%d", e.ref.ImagePath, e.origIdx))
			card := ui.Box(c).Size(size, size).Radius(10).Background(p.BgCard).Border(1, p.Line2).Clip().Shrink(0)
			if card.Hovered() {
				card.Border(1, p.Accent.Alpha(0.75))
			}
			card.Children(func() {
				// Clickable full-size thumbnail preview area (explicit Size guarantees crisp GPU rendering)
				btn := ui.ButtonBase(c).Size(size, size).Center().Cursor(ui.CursorPointer).
					Label(fmt.Sprintf(i18n.L("预览图片 %s", "Preview image %s"), e.ref.Label))
				btn.Children(func() {
					if bmp := cachedAttachmentBitmap(e.ref.ImagePath); bmp != nil {
						ui.Image(c, bmp).Size(size, size).Fit(ui.Cover)
					} else {
						ui.Column(c).Center().Gap(3).Children(func() {
							widgets.Icon(c, "image", 20, p.Tx3)
							ui.Text(c, e.ref.Label).FontSize(9).TextColor(p.Tx3).SingleLine().Ellipsis("…").MaxWidth(size - 8)
						})
					}
				})
				tip := e.ref.Label
				if e.ref.Width > 0 && e.ref.Height > 0 {
					tip = fmt.Sprintf("%s (%d×%d)", e.ref.Label, e.ref.Width, e.ref.Height)
				}
				widgets.AttachTooltip(c, p, btn, tip+i18n.L(" · 点击放大预览", " · Click to preview"))
				if btn.Clicked() {
					s.OpenImagePreview(previewList, previewIdx)
				}

				// Bottom dimension / label scrim on hover
				if card.Hovered() && e.ref.Width > 0 && e.ref.Height > 0 {
					ui.Row(c).Absolute().Bottom(0).Left(0).Right(0).Height(18).
						Background(ui.RGBA(0, 0, 0, 0.56)).Padding(0, 4).Justify(ui.End).AlignItems(ui.Center).
						Children(func() {
							ui.Text(c, fmt.Sprintf("%d×%d", e.ref.Width, e.ref.Height)).
								Font("monospace").FontSize(8.5).TextColor(p.White).SingleLine()
						})
				}

				// Bottom-left quick copy button
				cpBtn := ui.ButtonBase(c).Absolute().Bottom(3).Left(3).Size(19, 19).Radius(5).
					Background(ui.RGBA(0, 0, 0, 0.62)).Center().Cursor(ui.CursorPointer).
					Label(fmt.Sprintf(i18n.L("复制图片 %s", "Copy image %s"), e.ref.Label))
				if cpBtn.Hovered() {
					cpBtn.Background(ui.RGBA(0, 0, 0, 0.85))
				}
				cpBtn.Children(func() {
					widgets.Icon(c, "copy", 10.5, p.White)
				})
				widgets.AttachTooltip(c, p, cpBtn, i18n.L("复制图片到剪贴板", "Copy image to clipboard"))
				if cpBtn.Clicked() {
					copyImageAttachmentToClipboard(c, s, e.ref)
				}

				// Top-right remove button (in composer draft)
				if onRemove != nil {
					rmBtn := ui.ButtonBase(c).Absolute().Top(3).Right(3).Size(19, 19).Radius(9.5).
						Background(ui.RGBA(0, 0, 0, 0.65)).Center().Cursor(ui.CursorPointer).
						Label(fmt.Sprintf(i18n.L("移除图片 %s", "Remove image %s"), e.ref.Label))
					if rmBtn.Hovered() {
						rmBtn.Background(p.Red)
					}
					rmBtn.Children(func() {
						widgets.Icon(c, "x", 10.5, p.White)
					})
					if rmBtn.Clicked() {
						onRemove(e.origIdx)
					}
				}
			})
		}
	})
}
