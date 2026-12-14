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
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/transfer"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/store"
)

// IsImagePath reports whether path has a supported image file extension.
func IsImagePath(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(path)))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp":
		return true
	}
	return false
}

// AttachImageBytes decodes raw image bytes (PNG/JPEG/GIF/WebP/BMP), persists a normalized PNG copy
// under ~/.omni/attachments/, and attaches it as an "img" ContextRef in the composer draft.
func (s *AppState) AttachImageBytes(raw []byte, suggestedName string) (agent.ContextRef, error) {
	if len(raw) == 0 {
		return agent.ContextRef{}, fmt.Errorf("empty image data")
	}
	const maxImgBytes = 16 * 1024 * 1024
	if len(raw) > maxImgBytes {
		return agent.ContextRef{}, fmt.Errorf("image too large (%d bytes)", len(raw))
	}

	var pngBytes []byte
	var w, h int
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil && format == "png" {
		w, h = cfg.Width, cfg.Height
		pngBytes = raw
	} else {
		img, _, derr := image.Decode(bytes.NewReader(raw))
		if derr != nil {
			return agent.ContextRef{}, fmt.Errorf("decode image: %w", derr)
		}
		b := img.Bounds()
		w, h = b.Dx(), b.Dy()
		var buf bytes.Buffer
		if eerr := png.Encode(&buf, img); eerr != nil {
			return agent.ContextRef{}, fmt.Errorf("encode png: %w", eerr)
		}
		pngBytes = buf.Bytes()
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
	p := strings.TrimSpace(strings.TrimPrefix(path, "file://"))
	if p == "" {
		return agent.ContextRef{}, fmt.Errorf("empty image path")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return agent.ContextRef{}, err
	}
	return s.AttachImageBytes(raw, filepath.Base(p))
}

// AttachClipboardData inspects clipboard transfer.Data for PNG image bytes or local image file paths,
// attaching every discovered image to DraftCtx. Returns the number of images attached.
func (s *AppState) AttachClipboardData(data transfer.Data) int {
	attached := 0
	if rawPNG, err := data.Read(transfer.PNG); err == nil && len(rawPNG) > 0 {
		if _, aerr := s.AttachImageBytes(rawPNG, ""); aerr == nil {
			attached++
			return attached
		}
	}
	// Check copied image files (e.g. Finder ⌘C on a .png / .jpg)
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
			break
		}
	}
	return attached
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

// ChooseAndAttachImageFile opens the native file chooser (when available) to attach a local image.
func (s *AppState) ChooseAndAttachImageFile() {
	if s.PickFile != nil {
		defaultDir := ""
		if p := s.ActiveProject(); p != nil && p.Path != "" {
			defaultDir = p.Path
		}
		s.PickFile(i18n.L("选择要附加的图片", "Select Image to Attach"), defaultDir, func(path string) {
			if !IsImagePath(path) {
				s.Toast("warn", i18n.L("请选择 PNG/JPG/WebP/GIF 图片文件", "Please choose a PNG/JPG/WebP/GIF image"))
				return
			}
			if ref, err := s.AttachImageFile(path); err != nil {
				s.Toast("err", i18n.L("读取图片失败：", "Failed to attach image: ")+err.Error())
			} else {
				s.Toast("ok", i18n.L("已附加图片：", "Attached image: ")+ref.Label)
			}
			s.Notify()
		})
		return
	}
	s.PendingClipboardImagePaste = true
}
