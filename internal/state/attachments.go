package state

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/transfer"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/store"
)

// ClipboardImageFormats lists the MIME/transfer formats inspected when pasting images from the clipboard.
var ClipboardImageFormats = []transfer.Format{
	transfer.PNG,
	transfer.Format("image/jpeg"),
	transfer.Format("image/jpg"),
	transfer.Format("image/webp"),
	transfer.Format("image/gif"),
	transfer.Format("image/bmp"),
	transfer.Format("image/tiff"),
	transfer.Format("image/heic"),
	transfer.Format("image/heif"),
}

// IsImagePath reports whether path has a supported image file extension.
func IsImagePath(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".heic", ".heif", ".tiff", ".tif":
		return true
	}
	return false
}

// convertImageBytesToPNGMac uses macOS built-in `sips` as a zero-CGO fallback for HEIC/TIFF/etc.
func convertImageBytesToPNGMac(raw []byte, hintName string) ([]byte, error) {
	if runtime.GOOS != "darwin" {
		return nil, fmt.Errorf("unsupported image format")
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(hintName)))
	if ext == "" {
		ext = ".img"
	}
	tmpIn := filepath.Join(os.TempDir(), fmt.Sprintf("omni-img-in-%d%s", time.Now().UnixNano(), ext))
	tmpOut := filepath.Join(os.TempDir(), fmt.Sprintf("omni-img-out-%d.png", time.Now().UnixNano()))
	if err := os.WriteFile(tmpIn, raw, 0o600); err != nil {
		return nil, err
	}
	defer os.Remove(tmpIn)
	defer os.Remove(tmpOut)

	cmd := exec.Command("/usr/bin/sips", "-s", "format", "png", tmpIn, "--out", tmpOut)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("sips convert failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return os.ReadFile(tmpOut)
}

// AttachImageBytes decodes raw image bytes (PNG/JPEG/GIF/WebP/BMP/HEIC/TIFF), persists a normalized PNG copy
// under ~/.omni/attachments/, and attaches it as an "img" ContextRef in the composer draft.
func (s *AppState) AttachImageBytes(raw []byte, suggestedName string) (agent.ContextRef, error) {
	if len(raw) == 0 {
		return agent.ContextRef{}, fmt.Errorf("empty image data")
	}
	const maxImgBytes = 24 * 1024 * 1024
	if len(raw) > maxImgBytes {
		return agent.ContextRef{}, fmt.Errorf("image too large (%d bytes)", len(raw))
	}

	var pngBytes []byte
	var w, h int
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil && format == "png" {
		w, h = cfg.Width, cfg.Height
		pngBytes = raw
	} else if img, _, derr := image.Decode(bytes.NewReader(raw)); derr == nil {
		b := img.Bounds()
		w, h = b.Dx(), b.Dy()
		var buf bytes.Buffer
		if eerr := png.Encode(&buf, img); eerr != nil {
			return agent.ContextRef{}, fmt.Errorf("encode png: %w", eerr)
		}
		pngBytes = buf.Bytes()
	} else if converted, cerr := convertImageBytesToPNGMac(raw, suggestedName); cerr == nil && len(converted) > 0 {
		if cfg, _, perr := image.DecodeConfig(bytes.NewReader(converted)); perr == nil {
			w, h = cfg.Width, cfg.Height
		}
		pngBytes = converted
	} else {
		return agent.ContextRef{}, fmt.Errorf("decode image: %w", derr)
	}

	dir := filepath.Join(store.HomeDir(), "attachments")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return agent.ContextRef{}, fmt.Errorf("create attachments dir: %w", err)
	}
	sum := sha256.Sum256(pngBytes)
	shortHash := hex.EncodeToString(sum[:6])
	outPath := filepath.Join(dir, "img-"+shortHash+".png")
	if _, err := os.Stat(outPath); err != nil {
		if werr := os.WriteFile(outPath, pngBytes, 0o600); werr != nil {
			return agent.ContextRef{}, fmt.Errorf("write attachment: %w", werr)
		}
	}

	label := strings.TrimSpace(suggestedName)
	if label == "" {
		label = fmt.Sprintf("image-%s.png", time.Now().Format("150405"))
	}
	ref := agent.ContextRef{
		Kind:      "img",
		Label:     label,
		Ref:       outPath,
		ImagePath: outPath,
		MimeType:  "image/png",
		Width:     w,
		Height:    h,
	}
	s.AddContext(ref)
	return ref, nil
}

// AttachImageFile reads a local image file from disk and attaches it to the composer draft.
func (s *AppState) AttachImageFile(path string) (agent.ContextRef, error) {
	p := strings.TrimSpace(path)
	if strings.HasPrefix(strings.ToLower(p), "file://") {
		if u, err := url.Parse(p); err == nil && u.Path != "" {
			p = u.Path
		} else {
			p = strings.TrimPrefix(p, "file://")
		}
	}
	if p == "" {
		return agent.ContextRef{}, fmt.Errorf("empty image path")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return agent.ContextRef{}, err
	}
	return s.AttachImageBytes(raw, filepath.Base(p))
}

// AttachClipboardData inspects clipboard transfer.Data for copied image files first (so Finder ⌘C attaches
// the actual full-resolution image instead of a generic file icon), then falls back to raw clipboard image bytes
// across PNG/JPEG/WebP/GIF/BMP/TIFF/HEIC.
func (s *AppState) AttachClipboardData(data transfer.Data) int {
	attached := 0

	// 1. Check copied image files FIRST (e.g. Finder ⌘C on .png/.jpg/.heic)
	for _, fmtKind := range []transfer.Format{transfer.FileList, transfer.URIList} {
		raw, err := data.Read(fmtKind)
		if err != nil || len(raw) == 0 {
			continue
		}
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		for _, ln := range lines {
			ln = strings.TrimSpace(ln)
			if ln == "" || strings.HasPrefix(ln, "#") {
				continue
			}
			localPath := ln
			if strings.HasPrefix(strings.ToLower(ln), "file://") {
				if u, uerr := url.Parse(ln); uerr == nil && u.Path != "" {
					localPath = u.Path
				} else {
					localPath = strings.TrimPrefix(ln, "file://")
				}
			}
			if IsImagePath(localPath) {
				if _, aerr := s.AttachImageFile(localPath); aerr == nil {
					attached++
				}
			}
		}
		if attached > 0 {
			return attached
		}
	}

	// 2. Check raw clipboard image representations (PNG, JPEG, WebP, GIF, BMP, TIFF, HEIC, or any image/*)
	seen := map[transfer.Format]bool{}
	tryFormats := make([]transfer.Format, 0, len(ClipboardImageFormats)+4)
	for _, f := range ClipboardImageFormats {
		seen[f] = true
		tryFormats = append(tryFormats, f)
	}
	for _, f := range data.Formats() {
		if !seen[f] && strings.HasPrefix(strings.ToLower(string(f)), "image/") {
			seen[f] = true
			tryFormats = append(tryFormats, f)
		}
	}
	for _, f := range tryFormats {
		raw, err := data.Read(f)
		if err != nil || len(raw) == 0 {
			continue
		}
		if _, aerr := s.AttachImageBytes(raw, ""); aerr == nil {
			attached++
			return attached
		}
	}
	return attached
}

// AttachMacNativeClipboardImage uses macOS AppKit NSImage(pasteboard:) as a fallback for desktop apps
// (WeChat, Lark, Preview, CleanShot, etc.) that write non-standard NSPasteboard image types.
// Only runs in real desktop sessions (s.RunOnUI != nil) so headless tests stay 100% isolated.
func (s *AppState) AttachMacNativeClipboardImage() int {
	if runtime.GOOS != "darwin" || s.RunOnUI == nil {
		return 0
	}
	tmpOut := filepath.Join(os.TempDir(), fmt.Sprintf("omni-cb-%d.png", time.Now().UnixNano()))
	defer os.Remove(tmpOut)

	jxa := fmt.Sprintf(`ObjC.import('AppKit');
var pb = $.NSPasteboard.generalPasteboard;
var img = $.NSImage.alloc.initWithPasteboard(pb);
if (!img || img.isNil()) { "NOIMG"; } else {
  var tiff = img.TIFFRepresentation;
  var rep = $.NSBitmapImageRep.imageRepWithData(tiff);
  var png = rep.representationUsingTypeProperties($.NSBitmapImageFileTypePNG, $({}));
  png.writeToFileAtomically(%q, true);
  "OK";
}`, tmpOut)

	out, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", jxa).Output()
	if err != nil || !strings.Contains(string(out), "OK") {
		return 0
	}
	raw, rerr := os.ReadFile(tmpOut)
	if rerr != nil || len(raw) == 0 {
		return 0
	}
	if _, aerr := s.AttachImageBytes(raw, ""); aerr == nil {
		return 1
	}
	return 0
}

// ReadImageAttachmentPNG returns the PNG bytes for an "img" ContextRef (for clipboard copy or display).
func ReadImageAttachmentPNG(ref agent.ContextRef) ([]byte, error) {
	p := strings.TrimSpace(ref.ImagePath)
	if p == "" {
		p = strings.TrimSpace(ref.Ref)
	}
	if p == "" {
		return nil, fmt.Errorf("image attachment has no path")
	}
	return os.ReadFile(p)
}

// OpenImagePreview opens the full-screen image Lightbox modal for list starting at index.
func (s *AppState) OpenImagePreview(list []agent.ContextRef, index int) {
	if len(list) == 0 {
		return
	}
	if index < 0 || index >= len(list) {
		index = 0
	}
	s.ImagePreviewList = append([]agent.ContextRef(nil), list...)
	s.ImagePreviewIdx = index
	s.Modal = ModalImagePreview
}

// CloseImagePreview dismisses the image Lightbox modal.
func (s *AppState) CloseImagePreview() {
	if s.Modal == ModalImagePreview {
		s.Modal = ModalNone
	}
	s.ImagePreviewList = nil
	s.ImagePreviewIdx = 0
}

// ChooseAndAttachImageFile opens the native multi-select image file picker to attach one or more local images.
func (s *AppState) ChooseAndAttachImageFile() {
	if s.PickImages != nil {
		s.PickImages(i18n.L("选择要附加的图片（支持多选）", "Select Image(s) to Attach"), "", func(paths []string) {
			added := 0
			var lastErr error
			for _, path := range paths {
				if !IsImagePath(path) {
					continue
				}
				if _, err := s.AttachImageFile(path); err != nil {
					lastErr = err
				} else {
					added++
				}
			}
			if added > 0 {
				s.Toast("ok", fmt.Sprintf(i18n.L("已添加 %d 张图片（点击缩略图可放大预览）", "Attached %d image(s) — click thumbnail to preview"), added))
				s.ComposerFocus = true
			} else if lastErr != nil {
				s.Toast("err", i18n.L("读取图片失败：", "Failed to attach image: ")+lastErr.Error())
			} else if len(paths) > 0 {
				s.Toast("warn", i18n.L("请选择 PNG/JPG/WebP/GIF/HEIC 图片文件", "Please select a PNG/JPG/WebP/GIF/HEIC image"))
			}
			s.Notify()
		})
		return
	}
	if s.PickFile != nil {
		s.PickFile(i18n.L("选择要附加的图片", "Select Image to Attach"), "", func(path string) {
			if !IsImagePath(path) {
				s.Toast("warn", i18n.L("请选择 PNG/JPG/WebP/GIF/HEIC 图片文件", "Please choose a PNG/JPG/WebP/GIF/HEIC image"))
				return
			}
			if ref, err := s.AttachImageFile(path); err != nil {
				s.Toast("err", i18n.L("读取图片失败：", "Failed to attach image: ")+err.Error())
			} else {
				s.Toast("ok", i18n.L("已附加图片：", "Attached image: ")+ref.Label)
				s.ComposerFocus = true
			}
			s.Notify()
		})
		return
	}
	s.PendingClipboardImagePaste = true
}
