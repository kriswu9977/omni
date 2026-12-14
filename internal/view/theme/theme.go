package theme

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type themeCacheKey struct {
	dark   bool
	accent ui.Color
}

var (
	themeCacheMu     sync.RWMutex
	uiThemeCache     = map[themeCacheKey]*ui.Theme{}
	editorThemeCache = map[themeCacheKey]*editor.Theme{}
)

// Palette holds every CSS custom property token from prototype/styles.css
// so dark and light themes match the prototype pixel-for-pixel.
type Palette struct {
	Dark bool

	Bg       ui.Color // --bg
	BgSide   ui.Color // --bg-side
	BgPanel  ui.Color // --bg-panel
	BgCode   ui.Color // --bg-code
	BgTerm   ui.Color // --bg-term
	BgElev   ui.Color // --bg-elev
	BgMenu   ui.Color // --bg-menu
	BgInput  ui.Color // --bg-input
	BgSoft   ui.Color // --bg-soft
	BgCard   ui.Color // --bg-card
	BgHover  ui.Color // --bg-hover
	BgActive ui.Color // --bg-active

	Line  ui.Color // --line
	Line2 ui.Color // --line-2
	Line3 ui.Color // --line-3

	Tx  ui.Color // --tx
	Tx2 ui.Color // --tx-2
	Tx3 ui.Color // --tx-3

	Accent     ui.Color // --accent
	AccentSoft ui.Color // --accent-soft
	AccentWeak ui.Color // --accent-weak
	AccentLine ui.Color // --accent-line

	Green  ui.Color // --green
	Red    ui.Color // --red
	Yellow ui.Color // --yellow
	Orange ui.Color // --orange
	Purple ui.Color // --purple
	Cyan   ui.Color // --cyan

	AddBg  ui.Color // --add-bg
	AddBg2 ui.Color // --add-bg2
	DelBg  ui.Color // --del-bg
	DelBg2 ui.Color // --del-bg2

	CodeCur  ui.Color // --code-cur
	CodeExec ui.Color // --code-exec
	CodeBp   ui.Color // --code-bp
	CodeTx   ui.Color // --code-tx

	Edge    ui.Color // --edge
	GridDot ui.Color // --grid-dot

	// GoLand syntax colors
	SynKw    ui.Color // --s-kw
	SynStr   ui.Color // --s-str
	SynNum   ui.Color // --s-num
	SynCom   ui.Color // --s-com
	SynFn    ui.Color // --s-fn
	SynField ui.Color // --s-field
	SynType  ui.Color // --s-type
	SynBi    ui.Color // --s-bi
	SynURL   ui.Color // --s-url

	// Semantic helpers
	VcsMod     ui.Color
	VcsAdd     ui.Color
	VcsDel     ui.Color
	FolderIcon ui.Color
	Shadow1    ui.Color
	Shadow2    ui.Color
	White      ui.Color
}

var DarkPalette = Palette{
	Dark: true,

	Bg:       ui.Hex("#161719"),
	BgSide:   ui.Hex("#1b1c1f"),
	BgPanel:  ui.Hex("#1e1f22"),
	BgCode:   ui.Hex("#1e1f22"),
	BgTerm:   ui.Hex("#18191b"),
	BgElev:   ui.Hex("#24262a"),
	BgMenu:   ui.Hex("#26282c"),
	BgInput:  ui.Hex("#1a1b1e"),
	BgSoft:   ui.RGBA(255, 255, 255, 0.025),
	BgCard:   ui.RGBA(255, 255, 255, 0.02),
	BgHover:  ui.RGBA(255, 255, 255, 0.055),
	BgActive: ui.RGBA(255, 255, 255, 0.09),

	Line:  ui.RGBA(255, 255, 255, 0.075),
	Line2: ui.RGBA(255, 255, 255, 0.12),
	Line3: ui.RGBA(255, 255, 255, 0.22),

	Tx:  ui.Hex("#e3e4e6"),
	Tx2: ui.Hex("#a8abb1"),
	Tx3: ui.Hex("#71747b"),

	Accent:     ui.Hex("#6f8cff"),
	AccentSoft: ui.RGBA(111, 140, 255, 0.15),
	AccentWeak: ui.RGBA(111, 140, 255, 0.07),
	AccentLine: ui.RGBA(111, 140, 255, 0.45),

	Green:  ui.Hex("#4cc38a"),
	Red:    ui.Hex("#f2646a"),
	Yellow: ui.Hex("#e6b450"),
	Orange: ui.Hex("#f08c4a"),
	Purple: ui.Hex("#a98bff"),
	Cyan:   ui.Hex("#3fb6c8"),

	AddBg:  ui.RGBA(76, 195, 138, 0.11),
	AddBg2: ui.RGBA(76, 195, 138, 0.20),
	DelBg:  ui.RGBA(242, 100, 106, 0.11),
	DelBg2: ui.RGBA(242, 100, 106, 0.20),

	CodeCur:  ui.Hex("#25272c"),
	CodeExec: ui.Hex("#263556"),
	CodeBp:   ui.Hex("#3a2628"),
	CodeTx:   ui.Hex("#bcbec4"),

	Edge:    ui.RGBA(255, 255, 255, 0.26),
	GridDot: ui.RGBA(255, 255, 255, 0.07),

	SynKw:    ui.Hex("#cf8e6d"),
	SynStr:   ui.Hex("#6aab73"),
	SynNum:   ui.Hex("#2aacb8"),
	SynCom:   ui.Hex("#7a7e85"),
	SynFn:    ui.Hex("#56a8f5"),
	SynField: ui.Hex("#c77dbb"),
	SynType:  ui.Hex("#b5b6e3"),
	SynBi:    ui.Hex("#cf8e6d"),
	SynURL:   ui.Hex("#a9b7c6"),

	VcsMod:     ui.Hex("#6f9cff"),
	VcsAdd:     ui.Hex("#4f9a68"),
	VcsDel:     ui.Hex("#f2646a"),
	FolderIcon: ui.Hex("#8f9bb3"),
	Shadow1:    ui.RGBA(0, 0, 0, 0.50),
	Shadow2:    ui.RGBA(0, 0, 0, 0.30),
	White:      ui.Hex("#ffffff"),
}

var LightPalette = Palette{
	Dark: false,

	Bg:       ui.Hex("#ffffff"),
	BgSide:   ui.Hex("#f6f6f8"),
	BgPanel:  ui.Hex("#fbfbfc"),
	BgCode:   ui.Hex("#ffffff"),
	BgTerm:   ui.Hex("#f7f7f9"),
	BgElev:   ui.Hex("#ffffff"),
	BgMenu:   ui.Hex("#ffffff"),
	BgInput:  ui.Hex("#ffffff"),
	BgSoft:   ui.RGBA(0, 0, 0, 0.018),
	BgCard:   ui.Hex("#ffffff"),
	BgHover:  ui.RGBA(0, 0, 0, 0.045),
	BgActive: ui.RGBA(0, 0, 0, 0.075),

	Line:  ui.RGBA(0, 0, 0, 0.08),
	Line2: ui.RGBA(0, 0, 0, 0.13),
	Line3: ui.RGBA(0, 0, 0, 0.25),

	Tx:  ui.Hex("#1f2023"),
	Tx2: ui.Hex("#5b5e66"),
	Tx3: ui.Hex("#8d9098"),

	Accent:     ui.Hex("#3d63f2"),
	AccentSoft: ui.RGBA(61, 99, 242, 0.10),
	AccentWeak: ui.RGBA(61, 99, 242, 0.05),
	AccentLine: ui.RGBA(61, 99, 242, 0.40),

	Green:  ui.Hex("#1f9d63"),
	Red:    ui.Hex("#d93f45"),
	Yellow: ui.Hex("#b7860b"),
	Orange: ui.Hex("#d66a1f"),
	Purple: ui.Hex("#7b5cf0"),
	Cyan:   ui.Hex("#0f8fa3"),

	AddBg:  ui.RGBA(31, 157, 99, 0.10),
	AddBg2: ui.RGBA(31, 157, 99, 0.18),
	DelBg:  ui.RGBA(217, 63, 69, 0.09),
	DelBg2: ui.RGBA(217, 63, 69, 0.16),

	CodeCur:  ui.Hex("#f5f7ff"),
	CodeExec: ui.Hex("#dfe8ff"),
	CodeBp:   ui.Hex("#fbe7e7"),
	CodeTx:   ui.Hex("#1f2023"),

	Edge:    ui.RGBA(0, 0, 0, 0.28),
	GridDot: ui.RGBA(0, 0, 0, 0.09),

	SynKw:    ui.Hex("#0033b3"),
	SynStr:   ui.Hex("#067d17"),
	SynNum:   ui.Hex("#1750eb"),
	SynCom:   ui.Hex("#8c8c8c"),
	SynFn:    ui.Hex("#00627a"),
	SynField: ui.Hex("#871094"),
	SynType:  ui.Hex("#2f5a8a"),
	SynBi:    ui.Hex("#0033b3"),
	SynURL:   ui.Hex("#2f5a8a"),

	VcsMod:     ui.Hex("#3d63f2"),
	VcsAdd:     ui.Hex("#1f9d63"),
	VcsDel:     ui.Hex("#d93f45"),
	FolderIcon: ui.Hex("#6d7a94"),
	Shadow1:    ui.RGBA(0, 0, 0, 0.14),
	Shadow2:    ui.RGBA(0, 0, 0, 0.06),
	White:      ui.Hex("#ffffff"),
}

// For returns the Palette for the given mode ("dark" or "light") and optional accent override hex.
func For(mode, accentHex string) Palette {
	p := DarkPalette
	if mode == "light" {
		p = LightPalette
	}
	if accentHex != "" && accentHex != "#6f8cff" && accentHex != "#3d63f2" {
		ac := ui.Hex(accentHex)
		p.Accent = ac
		if p.Dark {
			p.AccentSoft = ac.Alpha(0.15)
			p.AccentWeak = ac.Alpha(0.07)
			p.AccentLine = ac.Alpha(0.45)
		} else {
			p.AccentSoft = ac.Alpha(0.10)
			p.AccentWeak = ac.Alpha(0.05)
			p.AccentLine = ac.Alpha(0.40)
		}
	}
	return p
}

// UITheme builds (and caches by {Dark, Accent}) the mygo ui.Theme aligned with this Palette.
func (p Palette) UITheme() *ui.Theme {
	key := themeCacheKey{dark: p.Dark, accent: p.Accent}
	themeCacheMu.RLock()
	if cached, ok := uiThemeCache[key]; ok {
		themeCacheMu.RUnlock()
		return cached
	}
	themeCacheMu.RUnlock()

	ut := &ui.Theme{
		Dark:           p.Dark,
		Background:     p.Bg,
		Surface:        p.BgElev,
		SurfaceHover:   p.BgHover,
		SurfacePressed: p.BgActive,
		Border:         p.Line2,
		Text:           p.Tx,
		TextMuted:      p.Tx2,
		Accent:         p.Accent,
		AccentHover:    p.Accent.Alpha(0.92),
		AccentPressed:  p.Accent.Alpha(0.84),
		AccentText:     p.White,
		Danger:         p.Red,
		Warning:        p.Yellow,
		Success:        p.Green,
		Selection:      p.Accent.Alpha(0.35),
		Focus:          p.Accent,
		Inverse:        p.BgMenu,
		InverseText:    p.Tx,
		Scrollbar:      ui.RGBA(128, 128, 128, 0.28),
		ScrollbarWidth: 6,
		Radius:         7,
		Spacing:        3.5,
		FontSize:       13,
	}
	themeCacheMu.Lock()
	uiThemeCache[key] = ut
	themeCacheMu.Unlock()
	return ut
}

// EditorTheme returns a cached GoLand Dark/Light syntax highlighting theme pointer for ui/editor.
func (p Palette) EditorTheme() *editor.Theme {
	key := themeCacheKey{dark: p.Dark, accent: p.Accent}
	themeCacheMu.RLock()
	if cached, ok := editorThemeCache[key]; ok {
		themeCacheMu.RUnlock()
		return cached
	}
	themeCacheMu.RUnlock()

	et := &editor.Theme{
		Background:        p.BgCode,
		Text:              p.CodeTx,
		LineNumber:        p.Tx3,
		ActiveLineNumber:  p.Tx2,
		ActiveLine:        p.CodeCur,
		Selection:         p.Accent.Alpha(0.35),
		InactiveSelection: p.Accent.Alpha(0.18),
		Cursor:            p.Accent,
		MatchingBracket:   p.Line3,
		Match:             p.Yellow.Alpha(0.24),
		CurrentMatch:      p.Orange.Alpha(0.45),
		Occurrence:        p.Accent.Alpha(0.14),
		IndentGuide:       p.Line,
		ActiveIndentGuide: p.Line2,
		WrapGuide:         p.Line,
		Whitespace:        p.Tx3.Alpha(0.45),
		Error:             p.Red,
		Warning:           p.Yellow,
		Info:              p.Accent,
		Hint:              p.Tx3,
		Added:             p.Green,
		Deleted:           p.Red,
		Modified:          p.VcsMod,
	}
	et.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: p.SynKw}
	et.Tokens[editor.TokenOperator] = editor.TokenStyle{Color: p.SynKw}
	et.Tokens[editor.TokenType] = editor.TokenStyle{Color: p.SynType}
	et.Tokens[editor.TokenFunction] = editor.TokenStyle{Color: p.SynFn}
	et.Tokens[editor.TokenVariable] = editor.TokenStyle{Color: p.CodeTx}
	et.Tokens[editor.TokenProperty] = editor.TokenStyle{Color: p.SynField}
	et.Tokens[editor.TokenConstant] = editor.TokenStyle{Color: p.SynField}
	et.Tokens[editor.TokenNumber] = editor.TokenStyle{Color: p.SynNum}
	et.Tokens[editor.TokenString] = editor.TokenStyle{Color: p.SynStr}
	et.Tokens[editor.TokenEscape] = editor.TokenStyle{Color: p.SynKw}
	et.Tokens[editor.TokenRegexp] = editor.TokenStyle{Color: p.SynStr}
	et.Tokens[editor.TokenComment] = editor.TokenStyle{Color: p.SynCom, Italic: true}
	et.Tokens[editor.TokenMeta] = editor.TokenStyle{Color: p.Yellow}
	et.Tokens[editor.TokenTag] = editor.TokenStyle{Color: p.SynKw}
	et.Tokens[editor.TokenAttribute] = editor.TokenStyle{Color: p.SynField}
	et.Tokens[editor.TokenHeading] = editor.TokenStyle{Color: p.SynFn, Bold: true}
	et.Tokens[editor.TokenLink] = editor.TokenStyle{Color: p.SynURL}
	et.Tokens[editor.TokenCode] = editor.TokenStyle{Color: p.SynStr}
	et.Tokens[editor.TokenInserted] = editor.TokenStyle{Color: p.Green}
	et.Tokens[editor.TokenDeleted] = editor.TokenStyle{Color: p.Red}
	et.Tokens[editor.TokenInvalid] = editor.TokenStyle{Color: p.Red}
	themeCacheMu.Lock()
	editorThemeCache[key] = et
	themeCacheMu.Unlock()
	return et
}

// FileIconColor returns a rich IDEA-style icon tint per file extension or special filename.
func (p Palette) FileIconColor(ext string) ui.Color {
	switch ext {
	case ".go":
		return ui.Hex("#3fb6c8")
	case ".http", ".rest":
		return p.Green
	case ".md", ".txt", ".rst":
		return ui.Hex("#8fa0b8")
	case ".mod", ".sum", ".json", ".yaml", ".yml", ".toml", ".ini", ".cfg":
		return p.Yellow
	case ".mk", "Makefile", ".sh", ".zsh", ".bash":
		return p.Orange
	case ".ts", ".tsx", ".mts":
		return ui.Hex("#4f8cf7")
	case ".js", ".jsx", ".mjs", ".cjs":
		return ui.Hex("#e6b450")
	case ".vue":
		return ui.Hex("#42b883")
	case ".py", ".pyi":
		return ui.Hex("#4b8bbe")
	case ".java", ".kt", ".kts", ".gradle":
		return p.Orange
	case ".rs":
		return ui.Hex("#dea584")
	case ".dart":
		return ui.Hex("#2cb7f6")
	case ".swift":
		return ui.Hex("#f05138")
	case ".c", ".cc", ".cpp", ".h", ".hpp":
		return ui.Hex("#659ad2")
	case ".cs":
		return ui.Hex("#a98bff")
	case ".rb":
		return ui.Hex("#e05252")
	case ".php":
		return ui.Hex("#8892bf")
	case ".sql":
		return p.Purple
	case ".proto", ".graphql":
		return p.Cyan
	case ".html", ".htm", ".xml":
		return ui.Hex("#e37933")
	case ".css", ".scss", ".less":
		return ui.Hex("#73a7ff")
	case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".ico":
		return p.Purple
	case ".env", ".pem", ".key", ".lock":
		return p.Red.Alpha(0.85)
	case ".zip", ".tar", ".gz", ".jar", ".tgz":
		return p.Tx2
	case ".csv", ".tsv":
		return p.Green
	default:
		return p.Tx3
	}
}

// CtxChipColor returns the exact context chip icon color for each of the 11 kinds.
func (p Palette) CtxChipColor(kind string) ui.Color {
	switch kind {
	case "file", "sel":
		return p.SynFn
	case "db":
		return p.Purple
	case "ssh":
		return p.Orange
	case "http", "dbg":
		return p.Green
	case "bp":
		return p.Red
	case "git":
		return p.Yellow
	case "term":
		return p.Tx2
	case "wf":
		return p.Accent
	case "img":
		return p.Cyan
	default:
		return p.Tx2
	}
}
