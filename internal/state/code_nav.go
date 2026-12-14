package state

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"omni/internal/i18n"
	"omni/internal/nav"
	"omni/internal/view/dock"
)

// ============================================================================
// IntelliJ IDEA / GoLand Code Navigation Engine
// (⌘B / ⌘+Click Declaration/Usages, ⌥⌘B / ⌥⌘+Click Implementation,
//  ⇧⌘B / ⇧⌘+Click Type Declaration, ⌘U Super Method,
//  ⌥Space/⌘Y Quick Definition, ⌘F12 File Structure, ⌘L Go to Line, ⌘[/] History)
// Supports BOTH project sources and read-only SDK/dependency sources
// (Go stdlib/modules/builtin, Java JDK src.zip & Maven sources/javap, node_modules).
// ============================================================================

// RegisterExternalSource caches a read-only SDK/dependency source file in memory so EnsureEditorState
// can open it seamlessly with syntax highlighting and ReadOnly=true.
func (s *AppState) RegisterExternalSource(path, badge, kind, content string) {
	if path == "" || !nav.IsExternalPath(path) || content == "" {
		return
	}
	if s.ExternalFiles == nil {
		s.ExternalFiles = map[string]ExternalFile{}
	}
	s.ExternalFiles[path] = ExternalFile{
		Path:    path,
		Badge:   badge,
		Kind:    kind,
		Content: content,
	}
}

// NavigateTo opens relPath at 1-based (line, col), recording BOTH the origin and
// destination in the workspace navigation history stack so ⌘[ / ⌥⌘← always returns cleanly.
func (s *AppState) NavigateTo(relPath string, line, col int) {
	ws := s.ActiveWorkspace()
	if ws != nil && ws.IDE != nil && ws.IDE.ActiveFile != "" {
		s.RecordNav(ws.IDE.ActiveFile, max(1, ws.IDE.CursorLine))
	}
	if line <= 0 {
		line = 1
	}
	s.OpenFile(relPath, line)
	if ws != nil && ws.IDE != nil && col > 0 {
		if ed := s.EnsureEditorState(ws.Project, relPath); ed != nil && line <= ed.Buffer.LineCount() {
			lineText := ed.Buffer.Line(line - 1)
			byteCol := runeColToByteOffset(lineText, col-1)
			ws.IDE.CursorCol = byteCol
			ed.GoTo(editor.Pos{Line: line - 1, Col: byteCol})
		} else {
			ws.IDE.CursorCol = col - 1
		}
	}
}

func runeColToByteOffset(lineText string, runeCol int) int {
	if runeCol <= 0 {
		return 0
	}
	n := 0
	for idx := range lineText {
		if n == runeCol {
			return idx
		}
		n++
	}
	return len(lineText)
}

// DirtyEditorContents returns a map of relPath -> current live buffer text for all open
// non-external editor tabs in projID (mirroring Winc's dirty_ropes() so unsaved methods jump immediately).
func (s *AppState) DirtyEditorContents(projID string) map[string]string {
	if projID == "" || len(s.EditorStates) == 0 {
		return nil
	}
	prefix := projID + ":"
	var out map[string]string
	for k, ed := range s.EditorStates {
		if !strings.HasPrefix(k, prefix) || ed == nil || ed.Buffer == nil {
			continue
		}
		rel := strings.TrimPrefix(k, prefix)
		if rel == "" || nav.IsExternalPath(rel) {
			continue
		}
		if out == nil {
			out = make(map[string]string)
		}
		out[rel] = ed.Buffer.String()
	}
	return out
}

// NavigateToDef registers any external SDK/library source content and navigates directly to d.
func (s *AppState) NavigateToDef(d nav.SymbolDef) {
	if d.ReadOnly || nav.IsExternalPath(d.File) {
		s.RegisterExternalSource(d.File, d.SourceBadge, d.SourceKind, d.Content)
	}
	s.NavigateTo(d.File, d.Line, d.Col)
}

// NavigateToTarget registers any external SDK/library source content and navigates directly to t.
func (s *AppState) NavigateToTarget(t NavTarget) {
	if t.ReadOnly || nav.IsExternalPath(t.File) {
		s.RegisterExternalSource(t.File, t.SourceBadge, t.SourceKind, t.Content)
	}
	s.NavigateTo(t.File, t.Line, t.Col)
}

// byteColToRuneCol converts a UTF-8 byte column within lineText to a 0-based rune index.
func byteColToRuneCol(lineText string, byteCol int) int {
	if byteCol <= 0 {
		return 0
	}
	if byteCol > len(lineText) {
		byteCol = len(lineText)
	}
	return utf8.RuneCountInString(lineText[:byteCol])
}

// activeCursorContext returns active project, file, content, and 1-based line / 0-based rune col.
// If offsetOverride >= 0 (e.g. from Cmd+Click), converts the byte offset into (line1, runeCol0).
func (s *AppState) activeCursorContext(offsetOverride int) (proj *Project, relFile, content string, line1, col0 int) {
	proj = s.ActiveProject()
	ws := s.ActiveWorkspace()
	if proj == nil || ws == nil || ws.IDE == nil || ws.IDE.ActiveFile == "" {
		return nil, "", "", 0, 0
	}
	relFile = ws.IDE.ActiveFile
	if ed := s.EnsureEditorState(proj.ID, relFile); ed != nil && ed.Buffer != nil {
		content = ed.Buffer.String()
		var pos editor.Pos
		if offsetOverride >= 0 {
			pos = ed.Buffer.Pos(offsetOverride)
		} else {
			pos = ed.CursorPos()
		}
		line1 = pos.Line + 1
		if pos.Line >= 0 && pos.Line < ed.Buffer.LineCount() {
			col0 = byteColToRuneCol(ed.Buffer.Line(pos.Line), pos.Col)
		} else {
			col0 = pos.Col
		}
	} else {
		if nav.IsExternalPath(relFile) {
			if ef, ok := s.ExternalFiles[relFile]; ok {
				content = ef.Content
			}
		} else {
			content, _ = proj.ReadFile(relFile)
		}
		line1, col0 = max(1, ws.IDE.CursorLine), max(0, ws.IDE.CursorCol)
	}
	return proj, relFile, content, line1, col0
}

func symToNavTarget(d nav.SymbolDef) NavTarget {
	return NavTarget{
		Name:        d.Name,
		Kind:        d.Kind,
		Receiver:    d.Receiver,
		Signature:   d.Signature,
		File:        d.File,
		Line:        d.Line,
		Col:         d.Col,
		Pkg:         d.Pkg,
		IsTest:      d.IsTest,
		Excerpt:     d.Excerpt,
		SourceKind:  d.SourceKind,
		SourceBadge: d.SourceBadge,
		ReadOnly:    d.ReadOnly,
		Content:     d.Content,
	}
}

// anchorNavPopup anchors IDEA/GoLand navigation popups right at the mouse pointer when the pointer
// is inside the editor (or mouse-triggered), and cleanly beneath the active editor text caret
// when keyboard-triggered while the mouse is parked outside the editor.
func (s *AppState) anchorNavPopup(fromKeyboard bool) {
	pointerInCode := s.PointerValid && (s.EditorCodeLeftX <= 0 || s.PointerX >= s.EditorCodeLeftX-40)
	if fromKeyboard && s.EditorCaretValid && !pointerInCode {
		s.PopupAnchorX = s.EditorCaretX
		s.PopupAnchorY = s.EditorCaretY
		s.PopupAnchored = true
		s.PopupFromKey = false
		return
	}
	if s.PointerValid {
		s.PopupAnchorX = s.PointerX
		s.PopupAnchorY = s.PointerY
		s.PopupAnchored = true
		s.PopupFromKey = false
		return
	}
	if s.EditorCaretValid {
		s.PopupAnchorX = s.EditorCaretX
		s.PopupAnchorY = s.EditorCaretY
		s.PopupAnchored = true
		s.PopupFromKey = false
	}
}

func (s *AppState) resetNavPopupState() {
	s.NavPopupSelIdx = 0
	s.NavPopupQuery = ""
	s.NavPopupPreview = true
}

// OpenGutterNavMarker handles clicking an IDEA/GoLand gutter navigation icon (↓ Impl or ↑ Super).
func (s *AppState) OpenGutterNavMarker(mk nav.GutterNavMarker) {
	if len(mk.Targets) == 0 {
		return
	}
	if len(mk.Targets) == 1 {
		s.NavigateToDef(mk.Targets[0])
		return
	}
	items := make([]NavTarget, 0, len(mk.Targets))
	for _, t := range mk.Targets {
		items = append(items, symToNavTarget(t))
	}
	s.anchorNavPopup(false)
	s.resetNavPopupState()
	if mk.Kind == "impl" {
		s.NavImplSymbol = mk.Symbol
		s.NavImplItems = items
		s.Modal = ModalChooseImpl
	} else {
		s.NavChooserTitle = fmt.Sprintf(i18n.L("选择「%s」的父级声明 (%d)", "Super Declarations of %s (%d)"), mk.Symbol, len(items))
		s.NavChooserItems = items
		s.Modal = ModalNavChooser
	}
}

// GoToDeclarationOrUsages implements Winc + IntelliJ IDEA / GoLand's ⌘B & ⌘+Click behavior:
//   - Local-first with reassignment detection (`x = 2` jumps up to original declaration; local def shows function-scoped usages).
//   - Foreign receiver disambiguation + Winc `NamedAfter` + `IsRelatedLanguage` + live dirty-buffer overlay.
//   - Seamless fallback to Go SDK / modules, Java JDK src.zip & Maven sources/javap, and node_modules.
//   - Opens a cursor-anchored keyboard-navigable chooser with live preview only when genuinely ambiguous.
func (s *AppState) GoToDeclarationOrUsages(offsetOverride int) {
	fromKeyboard := offsetOverride < 0
	proj, relFile, content, line1, col0 := s.activeCursorContext(offsetOverride)
	if proj == nil || relFile == "" {
		return
	}
	dirty := s.DirtyEditorContents(proj.ID)
	res := nav.ResolveDefinitionWinc(relFile, content, line1, col0, dirty, proj.Files, proj.Path)
	if res.Symbol == "" {
		s.Toast("info", i18n.L("请将光标移至代码标识符上再按 ⌘B 跳转", "Place cursor on a symbol to navigate (⌘B)"))
		return
	}

	switch res.Action {
	case nav.ActionJump:
		if len(res.Targets) > 0 {
			s.NavigateToDef(res.Targets[0])
			return
		}
	case nav.ActionLocalUsages:
		if len(res.LocalUsages) == 0 {
			s.Toast("info", fmt.Sprintf(i18n.L("未在当前函数内找到局部变量「%s」的其他用法", "No other usages of local %q in enclosing function"), res.Symbol))
			return
		}
		s.ShowScopedUsagesPopup(res.Symbol, i18n.L("当前函数局部用法", "Local usages"), res.LocalUsages, fromKeyboard)
		return
	case nav.ActionProjectUsages:
		s.FindUsagesForSymbol(res.Symbol, false)
		return
	case nav.ActionChoose:
		items := make([]NavTarget, 0, len(res.Targets))
		for _, d := range res.Targets {
			items = append(items, symToNavTarget(d))
		}
		s.anchorNavPopup(fromKeyboard)
		s.resetNavPopupState()
		s.NavChooserTitle = fmt.Sprintf(i18n.L("选择「%s」的声明 (%d)", "Choose Declaration of %s (%d)"), res.Symbol, len(items))
		s.NavChooserItems = items
		s.Modal = ModalNavChooser
		return
	}

	// Fallback to seeded proj.Symbols if workspace scan yielded none
	var seeded []nav.SymbolDef
	for _, sy := range proj.Symbols {
		if sy.Name == res.Symbol {
			seeded = append(seeded, nav.SymbolDef{
				Name: sy.Name, Kind: sy.Kind, Signature: sy.Sig,
				File: sy.File, Line: sy.Line, Col: 1,
			})
		}
	}
	if len(seeded) == 1 {
		s.NavigateToDef(seeded[0])
		return
	} else if len(seeded) > 1 {
		items := make([]NavTarget, 0, len(seeded))
		for _, d := range seeded {
			items = append(items, symToNavTarget(d))
		}
		s.anchorNavPopup(fromKeyboard)
		s.resetNavPopupState()
		s.NavChooserTitle = fmt.Sprintf(i18n.L("选择「%s」的声明 (%d)", "Choose Declaration of %s (%d)"), res.Symbol, len(items))
		s.NavChooserItems = items
		s.Modal = ModalNavChooser
		return
	}

	usages := nav.SearchInFiles(res.Symbol, proj.Files, proj.Path)
	if len(usages) > 0 {
		s.FindUsagesForSymbol(res.Symbol, false)
		return
	}
	s.Toast("info", fmt.Sprintf(i18n.L("未找到「%s」的源码定义", "Declaration of %q not found"), res.Symbol))
}

// GoToImplementation implements IDEA / GoLand's ⌥⌘B (Go to Implementation(s)).
func (s *AppState) GoToImplementation() {
	s.GoToImplementationAt(-1)
}

// GoToImplementationAt resolves implementations at offsetOverride (-1 uses active caret), supporting ⌥⌘+Click.
func (s *AppState) GoToImplementationAt(offsetOverride int) {
	fromKeyboard := offsetOverride < 0
	proj, relFile, content, line1, col0 := s.activeCursorContext(offsetOverride)
	if proj == nil || relFile == "" {
		return
	}
	sc := nav.ExtractSymbolContext(relFile, content, line1, col0, false)
	if sc.Name == "" {
		s.Toast("info", i18n.L("请将光标移至接口、类或方法上再按 ⌥⌘B", "Place cursor on an interface, class, or method (⌥⌘B)"))
		return
	}
	impls := nav.FindImplementationsWithContext(sc.Name, sc.Qualifier, relFile, content, proj.Files, proj.Path)
	if len(impls) == 0 {
		s.Toast("info", fmt.Sprintf(i18n.L("未找到「%s」的具体实现", "No implementations found for %q"), sc.Name))
		return
	}
	if len(impls) == 1 {
		s.NavigateToDef(impls[0])
		return
	}
	items := make([]NavTarget, 0, len(impls))
	for _, im := range impls {
		items = append(items, symToNavTarget(im))
	}
	s.anchorNavPopup(fromKeyboard)
	s.resetNavPopupState()
	s.NavImplSymbol = sc.Name
	s.NavImplItems = items
	s.Modal = ModalChooseImpl
}

// GoToTypeDeclaration implements IDEA / GoLand's ⇧⌘B (Go to Type Declaration).
func (s *AppState) GoToTypeDeclaration() {
	s.GoToTypeDeclarationAt(-1)
}

// GoToTypeDeclarationAt resolves the type declaration at offsetOverride (-1 uses active caret), supporting ⇧⌘+Click.
func (s *AppState) GoToTypeDeclarationAt(offsetOverride int) {
	fromKeyboard := offsetOverride < 0
	proj, relFile, content, line1, col0 := s.activeCursorContext(offsetOverride)
	if proj == nil || relFile == "" {
		return
	}
	sc := nav.ExtractSymbolContext(relFile, content, line1, col0, false)
	if sc.Name == "" {
		s.Toast("info", i18n.L("请将光标移至变量或字段上再按 ⇧⌘B", "Place cursor on a variable or field (⇧⌘B)"))
		return
	}
	defs := nav.FindTypeDeclaration(sc.Name, relFile, content, proj.Files, proj.Path)
	if len(defs) == 0 {
		s.Toast("info", fmt.Sprintf(i18n.L("未找到「%s」的类型声明", "Type declaration for %q not found"), sc.Name))
		return
	}
	if len(defs) == 1 || (len(defs) > 1 && defs[0].Score >= defs[1].Score+35) {
		s.NavigateToDef(defs[0])
		return
	}
	items := make([]NavTarget, 0, len(defs))
	for _, d := range defs {
		items = append(items, symToNavTarget(d))
	}
	s.anchorNavPopup(fromKeyboard)
	s.resetNavPopupState()
	s.NavChooserTitle = fmt.Sprintf(i18n.L("选择「%s」的类型声明 (%d)", "Type Declaration of %s (%d)"), sc.Name, len(items))
	s.NavChooserItems = items
	s.Modal = ModalNavChooser
}

// GoToSuperMethod implements IDEA / GoLand's ⌘U (Go to Super Method / Super Class).
func (s *AppState) GoToSuperMethod() {
	proj, relFile, content, line1, col0 := s.activeCursorContext(-1)
	if proj == nil || relFile == "" {
		return
	}
	sc := nav.ExtractSymbolContext(relFile, content, line1, col0, false)
	if sc.Name == "" {
		s.Toast("info", i18n.L("请将光标移至方法或类上再按 ⌘U", "Place cursor on a method or class (⌘U)"))
		return
	}
	supers := nav.FindSuperSymbolsAt(sc.Name, line1, relFile, content, proj.Files, proj.Path)
	if len(supers) == 0 {
		s.Toast("info", fmt.Sprintf(i18n.L("未找到「%s」对应的父接口或父类", "No super method or superclass found for %q"), sc.Name))
		return
	}
	if len(supers) == 1 {
		s.NavigateToDef(supers[0])
		return
	}
	items := make([]NavTarget, 0, len(supers))
	for _, sp := range supers {
		items = append(items, symToNavTarget(sp))
	}
	s.anchorNavPopup(true)
	s.resetNavPopupState()
	s.NavChooserTitle = fmt.Sprintf(i18n.L("选择「%s」的父级定义 (%d)", "Super Declaration of %s (%d)"), sc.Name, len(items))
	s.NavChooserItems = items
	s.Modal = ModalNavChooser
}

// OpenQuickDefinition resolves the symbol at cursor and opens the Quick Definition popup (⌥Space / ⌘Y).
func (s *AppState) OpenQuickDefinition() {
	proj, relFile, content, line1, col0 := s.activeCursorContext(-1)
	if proj == nil || relFile == "" {
		return
	}
	sc := nav.ExtractSymbolContext(relFile, content, line1, col0, false)
	if sc.Name == "" {
		s.Toast("info", i18n.L("请将光标移至符号上再按 ⌥Space 查看快速定义", "Place cursor on a symbol for Quick Definition (⌥Space)"))
		return
	}
	defs := nav.FindDefinitionsWithHint(sc.Name, sc.Qualifier, sc.IsCall, relFile, content, proj.Files, proj.Path)
	if len(defs) == 0 {
		for _, sy := range proj.Symbols {
			if sy.Name == sc.Name {
				body, _ := proj.ReadFile(sy.File)
				lines := strings.Split(body, "\n")
				lo := max(0, sy.Line-1)
				hi := min(len(lines), lo+15)
				defs = append(defs, nav.SymbolDef{
					Name: sy.Name, Kind: sy.Kind, Signature: sy.Sig,
					File: sy.File, Line: sy.Line, Col: 1,
					Excerpt: strings.Join(lines[lo:hi], "\n"),
				})
				break
			}
		}
	}
	if len(defs) == 0 {
		s.Toast("info", fmt.Sprintf(i18n.L("未找到「%s」的源码定义", "Definition of %q not found"), sc.Name))
		return
	}
	t := symToNavTarget(defs[0])
	s.anchorNavPopup(true)
	s.NavPopupSymbol = sc.Name
	s.NavQuickDef = &t
	s.Modal = ModalQuickDef
}

// OpenFileStructure parses symbols of the active editor file and opens the File Structure popup (⌘F12).
func (s *AppState) OpenFileStructure() {
	s.anchorNavPopup(true)
	s.FileStructQuery = ""
	s.Modal = ModalFileStructure
}

// OpenGoToLine opens the IDEA Go to Line:Column popup (⌘L).
func (s *AppState) OpenGoToLine() {
	ws := s.ActiveWorkspace()
	if ws != nil && ws.IDE != nil && ws.IDE.CursorLine > 0 {
		s.GoToLineInput = fmt.Sprintf("%d", ws.IDE.CursorLine)
	} else {
		s.GoToLineInput = ""
	}
	s.PopupFromKey = true
	s.Modal = ModalGoToLine
}

// JumpToLineSpec parses "line" or "line:col" and jumps inside the active editor (⌘L).
func (s *AppState) JumpToLineSpec(spec string) bool {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return false
	}
	ws := s.ActiveWorkspace()
	if ws == nil || ws.IDE == nil || ws.IDE.ActiveFile == "" {
		return false
	}
	parts := strings.SplitN(spec, ":", 2)
	line, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || line < 1 {
		s.Toast("warn", i18n.L("请输入有效的行号（如 42 或 42:10）", "Enter a valid line number (e.g. 42 or 42:10)"))
		return false
	}
	col := 1
	if len(parts) == 2 {
		if cVal, cerr := strconv.Atoi(strings.TrimSpace(parts[1])); cerr == nil && cVal > 0 {
			col = cVal
		}
	}
	s.NavigateTo(ws.IDE.ActiveFile, line, col)
	s.Layout.Activate(dock.ToolEditor, false)
	return true
}

// ResolveEditorHover returns exact word byte range [start, end] and concise signature + location text
// for resting pointer hover over any method, class, interface, struct, or SDK/library symbol.
func (s *AppState) ResolveEditorHover(offset int) (int, int, string, bool) {
	proj, relFile, content, line1, col0 := s.activeCursorContext(offset)
	if proj == nil || relFile == "" {
		return 0, 0, "", false
	}
	sc := nav.ExtractSymbolContext(relFile, content, line1, col0, true)
	if sc.Name == "" || sc.ByteEnd <= sc.ByteStart {
		return 0, 0, "", false
	}
	defs := nav.FindDefinitionsWithHint(sc.Name, sc.Qualifier, sc.IsCall, relFile, content, proj.Files, proj.Path)
	if len(defs) == 0 {
		return 0, 0, "", false
	}
	d := defs[0]
	loc := fmt.Sprintf("%s:%d", d.File, d.Line)
	if d.SourceBadge != "" {
		loc = fmt.Sprintf("[%s] %s:%d", d.SourceBadge, filepath.Base(d.File), d.Line)
	}
	hint := i18n.L("⌘+Click / ⌘B 跳转声明 · ⌥⌘+Click 实现", "⌘+Click / ⌘B Declaration · ⌥⌘+Click Implementation")
	if sc.IsDecl {
		hint = i18n.L("⌘+Click / ⌘B 查看用法 · ⌥⌘B 实现 · ⌘U 父级", "⌘+Click Usages · ⌥⌘B Impl · ⌘U Super")
	}
	return sc.ByteStart, sc.ByteEnd, fmt.Sprintf("%s  (%s)\n%s", d.Signature, loc, hint), true
}

// UpdateCmdHover highlights ANY identifier under the mouse when holding ⌘, ⌥⌘, or ⇧⌘
// and resolves its declaration / implementation / type preview card (including Go SDK / JDK / Maven!).
func (s *AppState) UpdateCmdHover(relFile, content string, line1, col0 int, mods ...ui.Modifiers) {
	proj := s.ActiveProject()
	if proj == nil || relFile == "" || content == "" || line1 < 1 {
		s.ClearCmdHover()
		return
	}
	mode := "decl"
	if len(mods) > 0 {
		m := mods[0]
		if m&ui.Alt != 0 {
			mode = "impl"
		} else if m&ui.Shift != 0 {
			mode = "type"
		}
	}

	sc := nav.ExtractSymbolContext(relFile, content, line1, col0, true)
	if sc.Name == "" || sc.ByteEnd <= sc.ByteStart {
		s.ClearCmdHover()
		return
	}
	// Short-circuit if still hovering the exact same word span & modifier mode in the same file
	if s.CmdHoverActive && s.CmdHoverFile == relFile && s.CmdHoverStart == sc.ByteStart && s.CmdHoverEnd == sc.ByteEnd && s.CmdHoverMode == mode {
		return
	}

	s.CmdHoverActive = true
	s.CmdHoverFile = relFile
	s.CmdHoverStart = sc.ByteStart
	s.CmdHoverEnd = sc.ByteEnd
	s.CmdHoverSymbol = sc.Name
	s.CmdHoverIsDecl = sc.IsDecl
	s.CmdHoverMode = mode
	s.CmdHoverSig = ""
	s.CmdHoverTarget = ""
	s.CmdHoverBadge = ""
	s.CmdHoverImplCnt = 0

	if mode == "impl" {
		impls := nav.FindImplementationsWithContext(sc.Name, sc.Qualifier, relFile, content, proj.Files, proj.Path)
		s.CmdHoverImplCnt = len(impls)
		if len(impls) > 0 {
			d := impls[0]
			s.CmdHoverSig = trimSig(d.Signature, 72)
			s.CmdHoverBadge = d.SourceBadge
			if len(impls) == 1 {
				s.CmdHoverTarget = fmt.Sprintf("%s:%d", filepath.Base(d.File), d.Line)
			} else {
				s.CmdHoverTarget = fmt.Sprintf(i18n.L("%s:%d 等 %d 处实现", "%s:%d (+%d impls)"), filepath.Base(d.File), d.Line, len(impls))
			}
		} else {
			s.CmdHoverSig = sc.Name
			s.CmdHoverTarget = i18n.L("未找到具体实现", "No implementations found")
		}
		return
	}

	if mode == "type" {
		defs := nav.FindTypeDeclaration(sc.Name, relFile, content, proj.Files, proj.Path)
		if len(defs) > 0 {
			d := defs[0]
			s.CmdHoverSig = trimSig(d.Signature, 72)
			s.CmdHoverBadge = d.SourceBadge
			s.CmdHoverTarget = fmt.Sprintf("%s:%d", filepath.Base(d.File), d.Line)
		} else {
			s.CmdHoverSig = sc.Name
			s.CmdHoverTarget = i18n.L("⇧⌘+Click 查找类型声明", "⇧⌘+Click Go to Type Declaration")
		}
		return
	}

	dirty := s.DirtyEditorContents(proj.ID)
	res := nav.ResolveDefinitionWinc(relFile, content, line1, col0, dirty, proj.Files, proj.Path)
	switch res.Action {
	case nav.ActionLocalUsages:
		s.CmdHoverSig = sc.Name
		s.CmdHoverTarget = fmt.Sprintf(i18n.L("局部变量 · ⌘+Click 查看当前函数内 %d 处用法", "Local var · ⌘+Click for %d local usages"), len(res.LocalUsages))
		return
	case nav.ActionProjectUsages:
		cnt := nav.FastCountUsages(sc.Name, proj.Files, proj.Path)
		label := sc.Name
		if sc.DeclKind == "method" || sc.DeclKind == "func" || sc.IsCall {
			label = sc.Name + "()"
		}
		s.CmdHoverSig = label
		s.CmdHoverTarget = fmt.Sprintf(i18n.L("声明处 · ⌘+Click 查看 %d 处用法", "Declaration · ⌘+Click for %d usages"), cnt)
		return
	case nav.ActionJump, nav.ActionChoose:
		if len(res.Targets) > 0 {
			d := res.Targets[0]
			sig := d.Signature
			if d.Receiver != "" && (d.Kind == "method" || sc.IsCall) && !strings.Contains(sig, d.Receiver) {
				sig = d.Receiver + "." + sig
			}
			s.CmdHoverSig = trimSig(sig, 72)
			s.CmdHoverBadge = d.SourceBadge
			s.CmdHoverTarget = fmt.Sprintf("%s:%d", filepath.Base(d.File), d.Line)
			if res.Action == nav.ActionChoose && len(res.Targets) > 1 {
				s.CmdHoverTarget += fmt.Sprintf(i18n.L(" (+%d 处声明)", " (+%d more)"), len(res.Targets)-1)
			}
			return
		}
	}

	label := sc.Name
	if sc.IsCall {
		if sc.Qualifier != "" {
			label = sc.Qualifier + "." + sc.Name + "()"
		} else {
			label = sc.Name + "()"
		}
	}
	s.CmdHoverSig = label
	s.CmdHoverTarget = i18n.L("⌘+Click 查找声明 / 用法", "⌘+Click Find Declaration / Usages")
}

func trimSig(sig string, maxRunes int) string {
	r := []rune(strings.TrimSpace(sig))
	if len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return string(r)
}

// ClearCmdHover resets any active Cmd+Hover symbol highlight and preview card.
func (s *AppState) ClearCmdHover() {
	s.CmdHoverActive = false
	s.CmdHoverFile = ""
	s.CmdHoverStart = 0
	s.CmdHoverEnd = 0
	s.CmdHoverSymbol = ""
	s.CmdHoverSig = ""
	s.CmdHoverTarget = ""
	s.CmdHoverBadge = ""
	s.CmdHoverMode = ""
	s.CmdHoverImplCnt = 0
	s.CmdHoverIsDecl = false
}

// ResolveEditorCompletions computes language-aware code completion items (dot-members, SDK/stdlib,
// Java annotations, locals, dirty buffers, workspace symbols, keywords & snippets) for mygo's native editor popup.
func (s *AppState) ResolveEditorCompletions(relFile, content string, req editor.CompletionRequest) (int, []editor.Completion) {
	proj := s.ActiveProject()
	var mem map[string]string
	var dirty map[string]string
	var root string
	if proj != nil {
		mem = proj.Files
		dirty = s.DirtyEditorContents(proj.ID)
		root = proj.Path
	}
	start, items := nav.CompleteAtWithDirty(relFile, content, req.Offset, req.Explicit, dirty, mem, root)
	if len(items) == 0 {
		return start, nil
	}
	out := make([]editor.Completion, 0, len(items))
	for _, it := range items {
		out = append(out, editor.Completion{
			Label:         it.Label,
			Detail:        it.Detail,
			Kind:          editor.CompletionKind(it.Kind),
			Insert:        it.Insert,
			Documentation: it.Documentation,
		})
	}
	return start, out
}

// SyncSignatureHint computes live parameter-info syntax hints when the caret sits inside `callee(...)`,
// cached by (project, file, buffer version, caret offset) so it runs in <0.2ms only when caret moves.
func (s *AppState) SyncSignatureHint(proj *Project, relFile string, ed *editor.State) {
	if proj == nil || ed == nil || ed.Buffer == nil || relFile == "" || nav.IsExternalPath(relFile) {
		s.SigHintActive = false
		return
	}
	pos := ed.CursorPos()
	off := ed.Buffer.Offset(pos)
	key := proj.ID + ":" + relFile + ":" + strconv.FormatUint(ed.Buffer.Version(), 10) + ":" + strconv.Itoa(off)
	if s.SigHintCacheKey == key {
		return
	}
	s.SigHintCacheKey = key
	hint, ok := nav.ComputeSignatureHint(relFile, ed.Buffer.String(), off, s.DirtyEditorContents(proj.ID), proj.Files, proj.Path)
	s.SigHintActive = ok
	if ok {
		s.SigHint = hint
	}
}

// SyncEditorDiagnostics runs fast (<1ms) syntax checks whenever the active buffer version changes
// and pushes real-time squiggle diagnostics into ed.SetDiagnostics.
func (s *AppState) SyncEditorDiagnostics(projID, relFile string, ed *editor.State) {
	if ed == nil || ed.Buffer == nil || relFile == "" {
		return
	}
	if nav.IsExternalPath(relFile) {
		if s.DiagCacheKey != "ext:"+relFile {
			s.DiagCacheKey = "ext:" + relFile
			s.DiagErrCount = 0
			s.DiagWarnCount = 0
			s.DiagFirstOffset = -1
			ed.SetDiagnostics(ed.Buffer.Version(), nil)
		}
		return
	}
	ver := ed.Buffer.Version()
	key := projID + ":" + relFile + ":" + strconv.FormatUint(ver, 10)
	if s.DiagCacheKey == key {
		return
	}
	s.DiagCacheKey = key
	raw := nav.CheckSyntax(relFile, ed.Buffer.String())
	diags := make([]editor.Diagnostic, 0, len(raw))
	errs, warns := 0, 0
	firstOff := -1
	for _, d := range raw {
		sev := editor.SeverityError
		if d.Severity == "warning" {
			sev = editor.SeverityWarning
			warns++
		} else {
			errs++
		}
		if firstOff < 0 {
			firstOff = d.Start
		}
		diags = append(diags, editor.Diagnostic{
			Start:    d.Start,
			End:      d.End,
			Severity: sev,
			Message:  d.Message,
			Source:   d.Source,
		})
	}
	s.DiagErrCount = errs
	s.DiagWarnCount = warns
	s.DiagFirstOffset = firstOff
	ed.SetDiagnostics(ver, diags)
}
