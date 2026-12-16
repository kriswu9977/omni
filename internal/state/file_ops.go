package state

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"omni/internal/i18n"
	"omni/internal/nav"
	"omni/internal/view/dock"
)

// OpenNewFileModal opens the New File dialog scoped to baseDir ("" = project root).
func (s *AppState) OpenNewFileModal(baseDir string) {
	s.FileOpKind = "newfile"
	s.FileOpBaseDir = strings.Trim(filepath.ToSlash(baseDir), "/")
	s.FileOpTargetPath = ""
	s.FileOpInput = ""
	s.FileOpError = ""
	s.Modal = ModalFileOp
}

// OpenNewFolderModal opens the New Directory dialog scoped to baseDir.
func (s *AppState) OpenNewFolderModal(baseDir string) {
	s.FileOpKind = "newfolder"
	s.FileOpBaseDir = strings.Trim(filepath.ToSlash(baseDir), "/")
	s.FileOpTargetPath = ""
	s.FileOpInput = ""
	s.FileOpError = ""
	s.Modal = ModalFileOp
}

// OpenRenameModal opens the Rename File/Directory dialog for relPath.
func (s *AppState) OpenRenameModal(relPath string) {
	rel := strings.Trim(filepath.ToSlash(relPath), "/")
	s.FileOpKind = "rename"
	s.FileOpTargetPath = rel
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." {
		dir = ""
	}
	s.FileOpBaseDir = dir
	s.FileOpInput = filepath.Base(rel)
	s.FileOpError = ""
	s.Modal = ModalFileOp
}

// ExecuteFileOp validates and performs New File / New Folder / Rename on disk (or in-memory project).
func (s *AppState) ExecuteFileOp() error {
	proj := s.ActiveProject()
	ws := s.ActiveWorkspace()
	if proj == nil {
		s.FileOpError = i18n.L("请先打开一个项目", "Open a project first")
		return fmt.Errorf("%s", s.FileOpError)
	}
	name := strings.TrimSpace(s.FileOpInput)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "..") {
		s.FileOpError = i18n.L("请输入合法的名称", "Please enter a valid name")
		return fmt.Errorf("%s", s.FileOpError)
	}

	joinRel := func(base, n string) string {
		n = strings.Trim(filepath.ToSlash(n), "/")
		if base == "" {
			return n
		}
		return base + "/" + n
	}

	switch s.FileOpKind {
	case "newfile":
		rel := joinRel(s.FileOpBaseDir, name)
		initial := starterContentForFile(rel)
		if proj.DiskBacked && proj.Path != "" {
			full := filepath.Join(proj.Path, filepath.FromSlash(rel))
			if _, err := os.Stat(full); err == nil {
				s.FileOpError = i18n.L("文件已存在：", "File already exists: ") + rel
				return fmt.Errorf("%s", s.FileOpError)
			}
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				s.FileOpError = err.Error()
				return err
			}
			if err := os.WriteFile(full, []byte(initial), 0o644); err != nil {
				s.FileOpError = err.Error()
				return err
			}
			proj.InvalidateDirCache()
			nav.InvalidateIndex(proj.Path)
		}
		if proj.Files == nil {
			proj.Files = map[string]string{}
		}
		proj.Files[rel] = initial
		if ws != nil && ws.IDE != nil && s.FileOpBaseDir != "" {
			if ws.IDE.OpenDirs == nil {
				ws.IDE.OpenDirs = map[string]bool{}
			}
			ws.IDE.OpenDirs[s.FileOpBaseDir] = true
		}
		s.Modal = ModalNone
		s.OpenFile(rel, 1)
		s.RefreshGit()
		s.Toast("ok", i18n.L("已创建文件：", "Created file: ")+rel)
		return nil

	case "newfolder":
		rel := joinRel(s.FileOpBaseDir, name)
		if proj.DiskBacked && proj.Path != "" {
			full := filepath.Join(proj.Path, filepath.FromSlash(rel))
			if err := os.MkdirAll(full, 0o755); err != nil {
				s.FileOpError = err.Error()
				return err
			}
			proj.InvalidateDirCache()
		}
		if ws != nil && ws.IDE != nil {
			if ws.IDE.OpenDirs == nil {
				ws.IDE.OpenDirs = map[string]bool{}
			}
			if s.FileOpBaseDir != "" {
				ws.IDE.OpenDirs[s.FileOpBaseDir] = true
			}
			ws.IDE.OpenDirs[rel] = true
		}
		s.Modal = ModalNone
		s.Toast("ok", i18n.L("已创建目录：", "Created folder: ")+rel)
		return nil

	case "rename":
		oldRel := s.FileOpTargetPath
		newRel := joinRel(s.FileOpBaseDir, name)
		if oldRel == newRel {
			s.Modal = ModalNone
			return nil
		}
		if proj.DiskBacked && proj.Path != "" {
			oldFull := filepath.Join(proj.Path, filepath.FromSlash(oldRel))
			newFull := filepath.Join(proj.Path, filepath.FromSlash(newRel))
			if err := os.Rename(oldFull, newFull); err != nil {
				s.FileOpError = err.Error()
				return err
			}
			proj.InvalidateDirCache()
			nav.InvalidateIndex(proj.Path)
		}
		if content, ok := proj.Files[oldRel]; ok {
			delete(proj.Files, oldRel)
			proj.Files[newRel] = content
		}
		if ws != nil && ws.IDE != nil {
			for i, of := range ws.IDE.OpenFiles {
				if of == oldRel {
					ws.IDE.OpenFiles[i] = newRel
				}
			}
			if ws.IDE.ActiveFile == oldRel {
				ws.IDE.ActiveFile = newRel
			}
		}
		s.Modal = ModalNone
		s.RefreshGit()
		s.Toast("ok", fmt.Sprintf(i18n.L("已重命名为 %s", "Renamed to %s"), newRel))
		return nil
	}
	return nil
}

// DeleteProjectPath removes a file or directory on disk (with confirmation via ModalConfirmProd) and refreshes tree/git.
func (s *AppState) DeleteProjectPath(relPath string) {
	proj := s.ActiveProject()
	ws := s.ActiveWorkspace()
	if proj == nil || relPath == "" {
		return
	}
	rel := strings.Trim(filepath.ToSlash(relPath), "/")
	if proj.DiskBacked && proj.Path != "" {
		full := filepath.Join(proj.Path, filepath.FromSlash(rel))
		if err := os.RemoveAll(full); err != nil {
			s.Toast("err", i18n.L("删除失败：", "Delete failed: ")+err.Error())
			return
		}
		proj.InvalidateDirCache()
		nav.InvalidateIndex(proj.Path)
	}
	delete(proj.Files, rel)
	if ws != nil && ws.IDE != nil {
		kept := ws.IDE.OpenFiles[:0]
		for _, of := range ws.IDE.OpenFiles {
			if of != rel && !strings.HasPrefix(of, rel+"/") {
				kept = append(kept, of)
			}
		}
		ws.IDE.OpenFiles = kept
		if ws.IDE.ActiveFile == rel || strings.HasPrefix(ws.IDE.ActiveFile, rel+"/") {
			if len(kept) > 0 {
				ws.IDE.ActiveFile = kept[len(kept)-1]
			} else {
				ws.IDE.ActiveFile = ""
			}
		}
	}
	s.RefreshGit()
	s.Toast("ok", i18n.L("已删除：", "Deleted: ")+rel)
}

// RevealInFinder opens the native macOS Finder (or file manager) pointing to relOrAbsPath.
func (s *AppState) RevealInFinder(relOrAbsPath string) {
	p := strings.TrimSpace(strings.TrimPrefix(relOrAbsPath, "file://"))
	full := ""
	if filepath.IsAbs(p) {
		full = p
	} else {
		proj := s.ActiveProject()
		if proj == nil || proj.Path == "" {
			if p != "" {
				s.Toast("info", p)
			}
			return
		}
		full = proj.Path
		if p != "" {
			full = filepath.Join(proj.Path, filepath.FromSlash(p))
		}
	}
	if s.RunOnUI != nil {
		switch runtime.GOOS {
		case "darwin":
			if fi, err := os.Stat(full); err == nil && fi.IsDir() {
				_ = exec.Command("open", full).Start()
			} else {
				_ = exec.Command("open", "-R", full).Start()
			}
		case "windows":
			if fi, err := os.Stat(full); err == nil && fi.IsDir() {
				_ = exec.Command("explorer", full).Start()
			} else {
				_ = exec.Command("explorer", "/select,"+full).Start()
			}
		default:
			_ = exec.Command("xdg-open", filepath.Dir(full)).Start()
		}
	}
	s.Toast("info", i18n.L("已在 Finder 中显示：", "Revealed in Finder: ")+filepath.Base(full))
}

// PlayMediaFile opens a rendered video/audio artifact (e.g. .mp4 / .wav) with the system player (QuickTime on macOS).
func (s *AppState) PlayMediaFile(relOrAbsPath string) {
	p := strings.TrimSpace(strings.TrimPrefix(relOrAbsPath, "file://"))
	if p == "" {
		return
	}
	full := p
	if !filepath.IsAbs(full) {
		if proj := s.ActiveProject(); proj != nil && proj.Path != "" {
			full = filepath.Join(proj.Path, filepath.FromSlash(p))
		}
	}
	if _, err := os.Stat(full); err != nil {
		s.Toast("warn", i18n.L("未找到视频文件：", "Media file not found: ")+full)
		return
	}
	if s.RunOnUI != nil {
		switch runtime.GOOS {
		case "darwin":
			_ = exec.Command("open", full).Start()
		case "windows":
			_ = exec.Command("cmd.exe", "/C", "start", "", full).Start()
		default:
			_ = exec.Command("xdg-open", full).Start()
		}
	}
	s.Toast("ok", i18n.L("正在播放成片：", "Playing media: ")+filepath.Base(full))
}

// ShowFileGitHistory activates the Git Log tool window filtered to relPath.
func (s *AppState) ShowFileGitHistory(relPath string) {
	s.GitFilterPath = filepath.ToSlash(relPath)
	s.Layout.Activate(dock.ToolGit, false)
	s.Toast("info", i18n.L("已筛选文件历史：", "Filtered Git history: ")+filepath.Base(relPath))
}

func starterContentForFile(rel string) string {
	ext := strings.ToLower(filepath.Ext(rel))
	base := strings.TrimSuffix(filepath.Base(rel), ext)
	dir := filepath.Base(filepath.Dir(rel))
	if dir == "." || dir == "/" || dir == "" {
		dir = "main"
	}
	switch ext {
	case ".go":
		return fmt.Sprintf("package %s\n\n", dir)
	case ".java":
		pkg := ""
		if idx := strings.Index(rel, "src/main/java/"); idx >= 0 {
			p := filepath.Dir(rel[idx+len("src/main/java/"):])
			if p != "." && p != "" {
				pkg = "package " + strings.ReplaceAll(p, "/", ".") + ";\n\n"
			}
		} else if idx := strings.Index(rel, "src/test/java/"); idx >= 0 {
			p := filepath.Dir(rel[idx+len("src/test/java/"):])
			if p != "." && p != "" {
				pkg = "package " + strings.ReplaceAll(p, "/", ".") + ";\n\n"
			}
		}
		return fmt.Sprintf("%spublic class %s {\n}\n", pkg, base)
	default:
		return ""
	}
}
