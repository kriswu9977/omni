package thread

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/policy"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/icons"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workflow"
	"omni/internal/workspace"
)

type mdThemeCacheKey struct {
	bg, tx, accent ui.Color
}

type mdOptsCacheKey struct {
	theme mdThemeCacheKey
	state *state.AppState
}

var (
	mdCodeThemeCache = map[mdThemeCacheKey]*editor.Theme{}
	mdThemeObjCache  = map[mdThemeCacheKey]*markdown.Theme{}
	mdOptsCacheMu    sync.RWMutex
	mdOptsCache      = map[mdOptsCacheKey]*markdown.Options{}
	cuBitmapMu       sync.Mutex
	cuBitmapCache    = map[string]*ui.Bitmap{}
	cuBitmapOrder    []string
	claudeRevealCfg  = &markdown.Reveal{
		Unit:    markdown.ByWord,
		CatchUp: 100 * time.Millisecond,
		Fade:    -1,
	}
	threadScrollMu    sync.Mutex
	threadScrolls     = map[string]*threadScrollTrack{}
	threadScrollOrder []string
)

type threadScrollTrack struct {
	scroll             ui.ScrollState
	followBottom       bool
	initialized        bool
	glidingToBottom    bool
	glideMaxY          float32
	forceBottomPending bool
	lastMsgCount       int
	lastScrollSeq      uint64
}

func getThreadScrollTrack(threadID string) *threadScrollTrack {
	threadScrollMu.Lock()
	defer threadScrollMu.Unlock()
	if ts, ok := threadScrolls[threadID]; ok {
		return ts
	}
	if len(threadScrollOrder) >= 64 {
		evict := threadScrollOrder[0]
		threadScrollOrder = threadScrollOrder[1:]
		delete(threadScrolls, evict)
	}
	ts := &threadScrollTrack{followBottom: true}
	threadScrolls[threadID] = ts
	threadScrollOrder = append(threadScrollOrder, threadID)
	return ts
}

func claudeSparkColor(p theme.Palette) ui.Color {
	if p.Dark {
		return ui.Hex("#de7c5c")
	}
	return ui.Hex("#c96442")
}

func claudeUserCardColors(p theme.Palette) (bg, border ui.Color) {
	if p.Dark {
		return ui.Hex("#25272b"), ui.RGBA(255, 255, 255, 0.055)
	}
	return ui.Hex("#f3f2ee"), ui.RGBA(0, 0, 0, 0.055)
}

func claudeInlineCodeBg(p theme.Palette) ui.Color {
	if p.Dark {
		return ui.RGBA(255, 255, 255, 0.075)
	}
	return ui.RGBA(0, 0, 0, 0.055)
}

// claudeMarkdownOptions builds a Claude Desktop–inspired editorial Markdown theme with
// cached Options & Theme pointers (so mygo/ui/markdown preserves incremental parse & highlight
// caches across frames with zero per-frame closure allocations), smooth word-by-word streaming
// reveal, custom code block headers, and clickable workspace file links.
func claudeMarkdownOptions(p theme.Palette, s *state.AppState) *markdown.Options {
	key := mdThemeCacheKey{bg: p.Bg, tx: p.Tx, accent: p.Accent}
	optKey := mdOptsCacheKey{theme: key, state: s}
	mdOptsCacheMu.RLock()
	if cached := mdOptsCache[optKey]; cached != nil {
		mdOptsCacheMu.RUnlock()
		return cached
	}
	mdOptsCacheMu.RUnlock()

	mdOptsCacheMu.Lock()
	defer mdOptsCacheMu.Unlock()
	if cached := mdOptsCache[optKey]; cached != nil {
		return cached
	}

	mdTheme := mdThemeObjCache[key]
	if mdTheme == nil {
		codeColors := mdCodeThemeCache[key]
		if codeColors == nil {
			codeColors = p.EditorTheme()
			mdCodeThemeCache[key] = codeColors
		}
		mdTheme = &markdown.Theme{
			FontSize:            14.4,
			CodeFont:            "monospace",
			LineHeight:          1.72,
			CodeLineHeight:      1.50,
			Text:                p.Tx,
			Muted:               p.Tx3,
			Link:                p.Accent,
			Strong:              p.Tx,
			StrongWeight:        650,
			Code:                p.Tx,
			CodeBackground:      claudeInlineCodeBg(p),
			CodeSize:            0.86,
			BlockSpacing:        0.88,
			ItemSpacing:         0.32,
			ListIndent:          1.55,
			QuoteBar:            p.Line3,
			QuoteText:           p.Tx2,
			QuoteBarWidth:       2.5,
			Rule:                p.Line2,
			CodeBlockBackground: p.BgCode,
			CodeBlockBorder:     p.Line,
			CodeBlockRadius:     10,
			CodeBlockPadding:    0.9,
			CodeColors:          codeColors,
			TableBorder:         p.Line2,
			TableHeader:         p.BgElev,
			TableStripe:         p.BgSoft.Alpha(0.55),
			TableCellPadding:    [2]float32{0.65, 0.42},
			TableMaxColumn:      26,
			Mark:                p.Yellow.Alpha(0.28),
			Checkbox:            p.Accent,
		}
		mdTheme.Headings = [6]markdown.HeadingStyle{
			{Size: 1.32, Weight: 650, Color: p.Tx, Top: 1.18, Bottom: 0.45},
			{Size: 1.16, Weight: 650, Color: p.Tx, Top: 1.06, Bottom: 0.38},
			{Size: 1.05, Weight: 600, Color: p.Tx, Top: 0.90, Bottom: 0.30},
			{Size: 1.00, Weight: 600, Color: p.Tx, Top: 0.80, Bottom: 0.26},
			{Size: 0.95, Weight: 600, Color: p.Tx2, Top: 0.70, Bottom: 0.24},
			{Size: 0.90, Weight: 600, Color: p.Tx3, Top: 0.65, Bottom: 0.20},
		}
		mdThemeObjCache[key] = mdTheme
	}

	opts := &markdown.Options{
		Theme:  mdTheme,
		Reveal: claudeRevealCfg,
		OnLink: func(rawURL string) {
			openMarkdownLink(s, rawURL)
		},
		CodeBlock: func(c *ui.Context, b *markdown.CodeBlockView) {
			renderClaudeCodeBlock(c, p, s, b)
		},
	}
	// Keep cache bounded across headless test runs that create many transient AppStates.
	if len(mdOptsCache) > 32 {
		clear(mdOptsCache)
	}
	mdOptsCache[optKey] = opts
	return opts
}

func renderClaudeCodeBlock(c *ui.Context, p theme.Palette, s *state.AppState, b *markdown.CodeBlockView) {
	lang := strings.TrimSpace(b.Language)
	langLabel := lang
	if langLabel == "" {
		langLabel = "text"
	}
	codeStr := b.Code()
	lineCount := strings.Count(strings.TrimRight(codeStr, "\n"), "\n") + 1
	if strings.TrimSpace(codeStr) == "" {
		lineCount = 0
	}
	isShell := isShellCodeLang(lang)

	ui.Column(c).FillWidth().Radius(10).Background(p.BgCode).Border(1, p.Line).Clip().Children(func() {
		// Claude-style quiet top code header bar
		ui.Row(c).Height(29).FillWidth().Padding(0, 8, 0, 12).Background(p.BgSoft).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			ic := "code-xml"
			if isShell {
				ic = "square-terminal"
			}
			widgets.Icon(c, ic, 12.5, p.Tx3)
			ui.Text(c, langLabel).Font("monospace").FontSize(11).FontWeight(600).TextColor(p.Tx2).SingleLine()
			if lineCount > 0 {
				ui.Text(c, fmt.Sprintf("· %d %s", lineCount, i18n.L("行", "lines"))).FontSize(10.5).TextColor(p.Tx3).SingleLine()
			}
			ui.Spacer(c)
			if isShell && !b.Open && strings.TrimSpace(codeStr) != "" && s.Layout.IsToolEnabled(dock.ToolTerminal) {
				runBtn := ui.ButtonBase(c).Height(21).Padding(0, 7).Radius(5).AlignItems(ui.Center).Gap(4).
					Cursor(ui.CursorPointer).Label(i18n.L("在终端运行代码块", "Run in Terminal"))
				if runBtn.Hovered() {
					runBtn.Background(p.BgHover)
				}
				runBtn.Children(func() {
					widgets.Icon(c, "play", 10.5, p.Green)
					ui.Text(c, i18n.L("运行", "Run")).FontSize(11).TextColor(p.Tx2).SingleLine()
				})
				if runBtn.Clicked() {
					s.Layout.IDEHidden = false
					s.Layout.Activate(dock.ToolTerminal, false)
					sess := s.ActiveTermSession()
					s.ExecTerminalCommand(sess, strings.TrimSpace(codeStr))
				}
			}
			b.CopyButton(c)
		})
		// Highlighted syntax body
		b.Body(c)
	})
}

func isShellCodeLang(lang string) bool {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "sh", "bash", "zsh", "shell", "console":
		return true
	}
	return false
}

func openMarkdownLink(s *state.AppState, rawURL string) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		s.Toast("info", u)
		return
	}
	pathPart := strings.TrimPrefix(u, "file://")
	line := 1
	if hash := strings.IndexByte(pathPart, '#'); hash >= 0 {
		frag := strings.TrimPrefix(strings.TrimPrefix(pathPart[hash+1:], "L"), "l")
		if dash := strings.IndexByte(frag, '-'); dash >= 0 {
			frag = frag[:dash]
		}
		if n, err := strconv.Atoi(frag); err == nil && n > 0 {
			line = n
		}
		pathPart = pathPart[:hash]
	}
	s.OpenArtifactFile(pathPart, line)
}

func formatCompactTokens(n int64) string {
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(n)/1000000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

func hasAgentReplyText(msg *state.ThreadMessage) bool {
	if msg == nil {
		return false
	}
	for i := range msg.Blocks {
		if msg.Blocks[i].Kind == "text" && strings.TrimSpace(msg.Blocks[i].Text) != "" {
			return true
		}
	}
	return false
}

func agentReplyPlainText(msg *state.ThreadMessage) string {
	if msg == nil {
		return ""
	}
	var parts []string
	for _, b := range msg.Blocks {
		if b.Kind == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, strings.TrimSpace(b.Text))
		}
	}
	return strings.Join(parts, "\n\n")
}

func countExecutedSteps(msg *state.ThreadMessage) int {
	if msg == nil {
		return 0
	}
	n := 0
	for i := range msg.Blocks {
		switch msg.Blocks[i].Kind {
		case "explore", "cmd", "edit", "computer", "subagent":
			n++
		}
	}
	return n
}

// ThreadView renders the active Agent thread: header + scrollable messages + Codex composer.
func ThreadView(c *ui.Context, p theme.Palette, s *state.AppState, agentW float32) {
	th := s.ActiveThread()
	if th == nil {
		NewThreadView(c, p, s, agentW)
		return
	}
	proj := s.ProjectByID(th.Project)
	ws := s.Workspaces[th.Workspace]
	wsMatch := th.Workspace == s.Win.Workspace

	padX := float32(22)
	if agentW > 0 && agentW < 520 {
		padX = 14
	}
	if agentW > 0 && agentW < 400 {
		padX = 10
	}

	ui.Column(c).Fill().Background(p.Bg).Children(func() {
		// Slim Claude-style single-line thread header (42px) + optional notices
		ui.Column(c).FillWidth().BorderWidth(0, 0, 1, 0).BorderColor(p.Line.Alpha(0.55)).
			Padding(6, padX, 6, padX).Gap(6).Shrink(0).Children(func() {
			ui.Row(c).FillWidth().Height(30).AlignItems(ui.Center).Gap(7).Children(func() {
				if th.ParentID != "" {
					backBtn := ui.ButtonBase(c).Height(22).Padding(0, 7).Radius(6).Background(p.AccentSoft).Border(1, p.AccentLine).
						AlignItems(ui.Center).Gap(4).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("返回父线程", "Back to Parent Thread"))
					backBtn.Children(func() {
						widgets.Icon(c, "arrow-left", 11, p.Accent)
						ui.Text(c, i18n.L("返回父线程", "Parent")).FontSize(11).FontWeight(500).TextColor(p.Accent).SingleLine()
					})
					if backBtn.Clicked() {
						s.OpenThread(th.ParentID)
					}
				}
				ui.Text(c, th.Title).FontSize(13.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Shrink(1).MinWidth(48)
				if proj != nil {
					pb := ui.ButtonBase(c).Height(21).Padding(0, 6).Radius(6).
						AlignItems(ui.Center).Gap(4).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("切换项目与工作区", "Switch Project & Workspace"))
					if pb.Hovered() {
						pb.Background(p.BgHover)
					}
					pb.Children(func() {
						widgets.ProjTile(c, proj.Abbr, proj.Color, 13)
						ui.Text(c, proj.Name).FontSize(11.5).TextColor(p.Tx3).SingleLine()
						widgets.Icon(c, "chevron-down", 10.5, p.Tx3)
					})
					if pb.Clicked() {
						s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored = s.PointerX, s.PointerY, s.PointerValid
						s.ProjectMenuQuery = ""
						s.Modal = state.ModalProjectMenu
					}
				}
				if th.Branch != "" && (agentW <= 0 || agentW >= 540) {
					widgets.Chip(c, p, "git-branch", th.Branch, p.Tx3, p.BgSoft)
				}
				if ws != nil && ws.Kind != workspace.KindLocal {
					wsIc := "git-fork"
					if ws.Kind == workspace.KindCloud {
						wsIc = "cloud"
					}
					fg, bg := p.Tx2, p.BgHover
					if wsMatch {
						fg, bg = p.Accent, p.AccentSoft
					}
					widgets.Chip(c, p, wsIc, ws.Name, fg, bg)
				}
				for _, att := range th.Attached {
					aRef := att
					ic := "eye"
					if aRef.Mode == "rw" {
						ic = "pencil"
					}
					ab := ui.ButtonBase(c).Height(20).Padding(0, 6).Radius(6).Background(p.BgHover).
						AlignItems(ui.Center).Gap(4).Shrink(0).Cursor(ui.CursorPointer).Label("附加工作区 " + string(aRef.Workspace))
					ab.Children(func() {
						widgets.Icon(c, ic, 11.5, p.Tx2)
						ui.Text(c, string(aRef.Workspace)).FontSize(11).TextColor(p.Tx2).SingleLine()
					})
					if ab.Clicked() {
						s.Modal = state.ModalAttachWS
					}
				}
				if th.ReadOnly {
					widgets.Chip(c, p, "eye", "只读运行", p.Tx2, p.BgHover)
				}
				if th.Status == "queued" {
					widgets.Chip(c, p, "hourglass", "排队中", p.Yellow, p.Yellow.Alpha(0.14))
				}
				if th.From != "" {
					widgets.Chip(c, p, "calendar-clock", th.From, p.Tx2, p.BgHover)
				}

				ui.Spacer(c)

				if widgets.IconBtn(c, p, "ellipsis", "更多线程操作", 26, p.Tx3, false).Clicked() {
					s.OpenThreadContextMenu(th)
				}
				if !s.Layout.IDEDisabled {
					if widgets.IconBtn(c, p, "panel-left-close", i18n.L("收起 Agent 面板", "Collapse Agent Panel"), 26, p.Tx3, false).Clicked() {
						s.SetAgentCollapsed(true)
					}
				}
			})

			// Workspace follow notice with "返回" button (F-WS-03)
			if s.WSBack.Visible {
				ui.Row(c).FillWidth().Padding(5, 10).Radius(8).Background(p.BgElev).Border(1, p.Line2).
					AlignItems(ui.Center).Gap(8).Children(func() {
					widgets.Icon(c, "arrow-left-right", 13, p.Accent)
					ui.Text(c, s.WSBack.Message).FontSize(12).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
					if widgets.Btn(c, p, widgets.BtnAccent, 22, "undo-2", "返回", "").Clicked() {
						prevWS := s.WSBack.PrevWS
						prevTh := s.WSBack.PrevThread
						s.WSBack.Visible = false
						if prevWS != "" {
							s.SwitchWorkspace(prevWS)
						}
						if prevTh != "" {
							s.ThreadID = prevTh
						}
					}
					if widgets.IconBtn(c, p, "x", "关闭提示", 20, p.Tx3, false).Clicked() {
						s.WSBack.Visible = false
					}
				})
			}

			// Workspace mismatch banner (.th-note)
			if !wsMatch && ws != nil {
				ui.Row(c).FillWidth().Padding(6, 10).Radius(8).Background(p.AccentWeak).
					Border(1, p.AccentSoft).AlignItems(ui.Center).Gap(8).Children(func() {
					ic := "arrow-left-right"
					msg := "右侧 IDE 当前显示其他工作区，可一键切换至 " + ws.Name
					if s.Win.Locked {
						ic = "lock"
						msg = "右侧 IDE 已锁定在当前工作区"
					}
					widgets.Icon(c, ic, 13.5, p.Accent)
					ui.Text(c, msg).FontSize(12).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
					if widgets.Btn(c, p, widgets.BtnAccent, 24, "", "切换右侧", "").Clicked() {
						s.Win.Locked = false
						s.SwitchWorkspace(th.Workspace)
					}
					if s.Win.Locked {
						if widgets.Btn(c, p, widgets.BtnGhost, 24, "", "解除锁定", "").Clicked() {
							s.Win.Locked = false
						}
					}
				})
			}
		})

		// Scrollable Claude-style Editorial Message Stream (max-width 740px) with reliable sticky-bottom auto-scroll
		ts := getThreadScrollTrack(th.ID)
		msgCount := len(th.Messages)
		forcedScroll := !ts.initialized || msgCount > ts.lastMsgCount || th.ScrollToBottomSeq != ts.lastScrollSeq || ts.forceBottomPending
		ts.lastMsgCount = msgCount
		if forcedScroll {
			ts.initialized = true
			ts.followBottom = true
			ts.glidingToBottom = false
			ts.lastScrollSeq = th.ScrollToBottomSeq
			if ts.scroll.Scrolling() {
				// Cancel any active ScrollTo glide immediately; because glide clamps to the
				// previous frame's MaxY while clearing itself, keep forceBottomPending=true
				// so the next frame pins Y=MaxFloat32 against the newly laid-out MaxY.
				ts.forceBottomPending = true
				ts.scroll.ScrollTo(0, math.MaxFloat32, ui.Animation{})
			} else {
				ts.forceBottomPending = false
				ts.scroll.Y = math.MaxFloat32
			}
		} else if ts.glidingToBottom {
			if ts.scroll.Scrolling() {
				// Retarget smooth glide if streaming/reveal grows MaxY mid-flight.
				if ts.scroll.MaxY > ts.glideMaxY+0.5 {
					ts.glideMaxY = ts.scroll.MaxY
					ts.scroll.ScrollTo(0, math.MaxFloat32, ui.Smooth)
				}
			} else {
				ts.glidingToBottom = false
				// Re-pin sticky-bottom when glide reaches the bottom; if the user scrolled away
				// mid-glide (mygo cancels glide on wheel/drag), honor their scroll position.
				if ts.scroll.MaxY <= 0 || ts.scroll.Y >= ts.glideMaxY-2 {
					ts.followBottom = true
					ts.scroll.Y = math.MaxFloat32
				} else {
					ts.followBottom = false
				}
			}
		} else if !ts.scroll.Scrolling() {
			if ts.followBottom {
				// Because mygo writes t.Y = float32(my) and t.MaxY = float32(my) when Y=MaxFloat32,
				// t.Y == t.MaxY whenever pinned. Any t.Y < t.MaxY (even a sub-pixel first tick of
				// a mouse-wheel glide or gentle trackpad gesture) means the user actively scrolled up.
				if ts.scroll.MaxY > 0 && ts.scroll.Y < ts.scroll.MaxY {
					ts.followBottom = false
				} else {
					ts.scroll.Y = math.MaxFloat32
				}
			} else if ts.scroll.MaxY <= 0 || ts.scroll.MaxY-ts.scroll.Y <= 16 {
				ts.followBottom = true
				ts.scroll.Y = math.MaxFloat32
			}
		}

		ui.Box(c).Grow(1).MinHeight(0).FillWidth().Clip().Children(func() {
			c.Key("th-scroll-" + th.ID)
			ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().TrackScroll(&ts.scroll).Padding(22, padX, 28, padX).Children(func() {
				ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Column(c).FillWidth().MaxWidth(740).Gap(22).Children(func() {
						mdOptions := claudeMarkdownOptions(p, s)
						userBg, userBorder := claudeUserCardColors(p)
						for mi := range th.Messages {
							msg := &th.Messages[mi]
							c.Key("msg-" + msg.ID)
							switch msg.Role {
							case "origin":
								ui.Row(c).Padding(4, 12).Radius(999).Border(1, p.Line).AlignSelf(ui.Center).
									AlignItems(ui.Center).Gap(6).Children(func() {
									widgets.Icon(c, "calendar-clock", 12.5, p.Tx3)
									ui.Text(c, msg.Text).FontSize(11.5).TextColor(p.Tx3).SingleLine()
								})

							case "user":
								// Right-aligned user prompt bubble (images, context chips, and message card aligned right)
								userCardWrap := ui.Column(c).FillWidth().AlignItems(ui.End).Gap(6)
								userCardWrap.Children(func() {
									if len(msg.Contexts) > 0 {
										renderImageAttachmentStrip(c, p, s, msg.Contexts, 86, true, nil)
										hasNonImg := false
										for _, ctx := range msg.Contexts {
											if ctx.Kind != "img" || ctx.ImagePath == "" {
												hasNonImg = true
												break
											}
										}
										if hasNonImg {
											ui.Row(c).FillWidth().Gap(4).Wrap().Justify(ui.End).Children(func() {
												for _, ctx := range msg.Contexts {
													if ctx.Kind == "img" && ctx.ImagePath != "" {
														continue
													}
													renderContextChip(c, p, ctx, nil)
												}
											})
										}
									}
									card := ui.Box(c).MaxWidthPercent(84).Padding(10, 15).Radius(16).
										Background(userBg).Border(1, userBorder)
									card.Children(func() {
										ui.Text(c, msg.Text).FontSize(14.2).TextColor(p.Tx).LineHeight(1.62)
									})
								})

							case "agent":
								isLatest := mi == len(th.Messages)-1
								isRunningMsg := isLatest && th.Status == "running"
								ui.Column(c).FillWidth().Gap(10).Padding(0, 2, 4, 2).Children(func() {
									// Group consecutive activity/tool steps into a collapsible summary (collapsed by default).
									for bi := 0; bi < len(msg.Blocks); {
										if isTimelineStepBlock(&msg.Blocks[bi]) {
											start := bi
											for bi < len(msg.Blocks) && isTimelineStepBlock(&msg.Blocks[bi]) {
												bi++
											}
											c.Key(fmt.Sprintf("blk-rail-%s-%d", msg.ID, start))
											renderTimelineStepGroup(c, p, s, th, msg, start, bi, mdOptions, isRunningMsg)
											continue
										}
										blk := &msg.Blocks[bi]
										c.Key(fmt.Sprintf("blk-%s-%d", msg.ID, bi))
										isStreamingBlk := isRunningMsg && bi == len(msg.Blocks)-1
										renderBlock(c, p, s, th, blk, mdOptions, isRunningMsg, isStreamingBlk)
										bi++
									}

									// Claude warm breathing spark + live focus/stage + elapsed timer while running
									// (suppressed while an interactive workflow input card is actively waiting below)
									if isRunningMsg && s.PendingWorkflowGateForThread(th.ID) == nil {
										c.After(360 * time.Millisecond)
										stage := strings.TrimSpace(th.RunningFocus)
										hasExplicitFocus := stage != ""
										if stage == "" {
											stage = th.RunningStage
										}
										if stage == "" {
											stage = i18n.L("正在思考与生成…", "Thinking & generating…")
										}
										if !hasExplicitFocus {
											if stepN := countExecutedSteps(msg); stepN > 0 && !strings.HasPrefix(stage, "步骤") && !strings.HasPrefix(stage, "Step") {
												stage = fmt.Sprintf(i18n.L("已执行 %d 步 · %s", "%d steps · %s"), stepN, stage)
											}
										}
										elapsedTxt := ""
										if !msg.StartedAt.IsZero() {
											sec := time.Since(msg.StartedAt).Seconds()
											if sec >= 1 {
												elapsedTxt = fmt.Sprintf("  %.0fs", sec)
											}
										}
										ui.Row(c).FillWidth().Padding(4, 2).AlignItems(ui.Center).Gap(8).Children(func() {
											renderClaudeSpark(c, p, true, 14)
											ui.Text(c, stage+elapsedTxt).FontSize(12.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
										})
									}

									// Claude-style quiet editorial footer on completed replies (Copy, Retry + muted Model & Telemetry)
									if !isRunningMsg && len(msg.Blocks) > 0 {
										hasCopyText := hasAgentReplyText(msg)
										modelLbl := s.ModelLabel(msg.Provider, msg.Model)
										hasFooterInfo := hasCopyText || msg.DurationSec > 0 || msg.TokensIn > 0 || msg.TokensOut > 0
										if hasFooterInfo {
											ui.Row(c).FillWidth().Padding(4, 0, 0, 0).Gap(4).AlignItems(ui.Center).Children(func() {
												if hasCopyText {
													copiedRecently := !msg.CopiedAt.IsZero() && c.Now().Sub(msg.CopiedAt) < 2*time.Second
													cpIc, cpLbl, cpCol := "copy", i18n.L("复制", "Copy"), p.Tx3
													if copiedRecently {
														cpIc, cpLbl, cpCol = "check", i18n.L("已复制", "Copied"), p.Green
													}
													cpBtn := ui.ButtonBase(c).Height(22).Padding(0, 7).Radius(6).AlignItems(ui.Center).Gap(4).
														Cursor(ui.CursorPointer).Label(i18n.L("复制回复内容", "Copy response"))
													if cpBtn.Hovered() {
														cpBtn.Background(p.BgHover)
													}
													cpBtn.Children(func() {
														widgets.Icon(c, cpIc, 12, cpCol)
														ui.Text(c, cpLbl).FontSize(11).TextColor(cpCol).SingleLine()
													})
													if cpBtn.Clicked() {
														c.WriteClipboard(agentReplyPlainText(msg))
														msg.CopiedAt = c.Now()
														c.After(2 * time.Second)
													}
												}
												if isLatest && th.LastPrompt != "" {
													rtBtn := ui.ButtonBase(c).Height(22).Padding(0, 7).Radius(6).AlignItems(ui.Center).Gap(4).
														Cursor(ui.CursorPointer).Label(i18n.L("重新生成回复", "Regenerate response"))
													if rtBtn.Hovered() {
														rtBtn.Background(p.BgHover)
													}
													rtBtn.Children(func() {
														widgets.Icon(c, "refresh-cw", 11.5, p.Tx3)
														ui.Text(c, i18n.L("重试", "Retry")).FontSize(11).TextColor(p.Tx3).SingleLine()
													})
													if rtBtn.Clicked() {
														s.RetryLastTurn(th.ID)
														c.Invalidate()
													}
												}
												ui.Spacer(c)
												var stats []string
												if msg.DurationSec >= 0.1 {
													stats = append(stats, fmt.Sprintf("%.1fs", msg.DurationSec))
												}
												if msg.TokensIn > 0 || msg.TokensOut > 0 {
													stats = append(stats, fmt.Sprintf("↑%s ↓%s tok", formatCompactTokens(msg.TokensIn), formatCompactTokens(msg.TokensOut)))
												}
												metaParts := []string{}
												if modelLbl != "" && (agentW <= 0 || agentW >= 480) {
													metaParts = append(metaParts, modelLbl)
												}
												if len(stats) > 0 {
													metaParts = append(metaParts, strings.Join(stats, " · "))
												}
												if len(metaParts) > 0 {
													ui.Text(c, strings.Join(metaParts, " · ")).Font("monospace").FontSize(10.5).TextColor(p.Tx3.Alpha(0.85)).SingleLine().Ellipsis("…")
												}
											})
										}
									}
								})
							}
						}
						// Claude-style in-thread interactive workflow input / confirmation card
						if wfGate := s.PendingWorkflowGateForThread(th.ID); wfGate != nil {
							renderWorkflowPendingGateCard(c, p, s, th, wfGate)
						}
					})
				})
			})

			// Floating Claude-style "Jump to Bottom" circular button whenever user scrolls up from latest message
			if !ts.followBottom && ts.scroll.MaxY-ts.scroll.Y > 72 {
				jumpLeft := float32(20)
				if agentW > 0 {
					jumpLeft = max(12, agentW/2-15)
				}
				jumpBtn := ui.ButtonBase(c).Size(30, 30).Radius(15).Background(p.BgElev).Border(1, p.Line2).
					Shadow(0, 4, 14, 0, p.Shadow2).Absolute().Bottom(12).Left(jumpLeft).Center().
					Cursor(ui.CursorPointer).Label(i18n.L("回到底部", "Scroll to Bottom"))
				if jumpBtn.Hovered() {
					jumpBtn.Background(p.BgHover).Border(1, p.Line3)
				}
				jumpBtn.Children(func() {
					widgets.Icon(c, "arrow-down", 14, p.Tx2)
				})
				if jumpBtn.Clicked() {
					ts.followBottom = true
					ts.glidingToBottom = true
					ts.glideMaxY = ts.scroll.MaxY
					ts.scroll.ScrollTo(0, math.MaxFloat32, ui.Smooth)
					c.Invalidate()
				}
			}
		})

		// Seamless Floating Composer
		c.Key("thread-composer")
		Composer(c, p, s, false, agentW)
	})
}

func renderBlock(c *ui.Context, p theme.Palette, s *state.AppState, th *state.Thread, blk *state.MessageBlock, mdOptions *markdown.Options, isRunningMsg, streaming bool) {
	switch blk.Kind {
	case "text":
		if streaming {
			markdown.Stream(c, blk.Text, mdOptions)
		} else {
			markdown.View(c, blk.Text, mdOptions)
		}

	case "thinking":
		// Claude-style quiet collapsible "Thought for Xs" block with thin vertical left rail.
		// Auto-expands while actively thinking unless the user manually toggled it, and auto-collapses once done.
		isThinkingNow := isRunningMsg && !blk.Completed
		isExpanded := blk.Expanded
		if isThinkingNow && !blk.UserToggled {
			isExpanded = true
		}
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			hdrLabel := i18n.L("思考过程", "Thinking")
			if isThinkingNow {
				hdrLabel = i18n.L("正在思考…", "Thinking…")
				if !blk.StartedAt.IsZero() {
					if sec := time.Since(blk.StartedAt).Seconds(); sec >= 1 {
						hdrLabel = fmt.Sprintf(i18n.L("正在思考… %.0fs", "Thinking… %.0fs"), sec)
					}
				}
			} else if blk.DurationSec >= 0.1 {
				hdrLabel = fmt.Sprintf(i18n.L("思考了 %.1fs", "Thought for %.1fs"), blk.DurationSec)
			}
			hdr := ui.ButtonBase(c).Padding(3, 8, 3, 4).Radius(7).AlignItems(ui.Center).Gap(6).
				Cursor(ui.CursorPointer).AlignSelf(ui.Start).Label(i18n.L("思考过程", "Thinking"))
			if hdr.Hovered() {
				hdr.Background(p.BgHover)
			}
			hdr.Children(func() {
				if isThinkingNow {
					renderClaudeSpark(c, p, true, 13)
				} else {
					widgets.Icon(c, "brain", 13, p.Tx3)
				}
				ui.Text(c, hdrLabel).FontSize(12.2).FontWeight(500).TextColor(p.Tx3).SingleLine()
				chev := "chevron-right"
				if isExpanded {
					chev = "chevron-down"
				}
				widgets.Icon(c, chev, 12.5, p.Tx3)
			})
			if hdr.Clicked() {
				blk.UserToggled = true
				blk.Expanded = !isExpanded
			}
			// Show thinking prose with Claude's signature thin left vertical rail when expanded
			if isExpanded && strings.TrimSpace(blk.Text) != "" {
				ui.Box(c).FillWidth().Margin(1, 0, 2, 9).Padding(3, 10, 4, 12).
					BorderWidth(0, 0, 0, 2).BorderColor(p.Line2).Children(func() {
					ui.Text(c, strings.TrimSpace(blk.Text)).FontSize(12.6).TextColor(p.Tx3).LineHeight(1.62)
				})
			}
		})

	case "explore":
		// Claude-style quiet borderless timeline step (inside continuous parent rail)
		isStepRunning := isRunningMsg && !blk.Completed
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			hdr := ui.ButtonBase(c).FillWidth().Padding(3, 7).Radius(7).
				AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(blk.Title)
			if hdr.Hovered() {
				hdr.Background(p.BgHover)
			}
			hdr.Children(func() {
				if isStepRunning {
					renderClaudeSpark(c, p, true, 12)
				} else {
					widgets.Icon(c, "search", 12.5, p.Tx3)
				}
				ui.Text(c, blk.Title).FontSize(12.3).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if len(blk.Items) > 1 {
					ui.Text(c, fmt.Sprintf("%d 项", len(blk.Items))).FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
				}
				if !isStepRunning && blk.DurationSec >= 0.1 {
					ui.Text(c, fmt.Sprintf("%.1fs", blk.DurationSec)).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
				}
				chev := "chevron-right"
				if blk.Expanded {
					chev = "chevron-down"
				}
				widgets.Icon(c, chev, 12.5, p.Tx3)
			})
			if hdr.Clicked() {
				blk.Expanded = !blk.Expanded
			}
			if blk.Expanded && len(blk.Items) > 0 {
				ui.Column(c).FillWidth().Padding(2, 8, 4, 24).Gap(3).Children(func() {
					for _, it := range blk.Items {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							widgets.Icon(c, "file-text", 11.5, p.Tx3)
							ui.Text(c, it).Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						})
					}
				})
			}
		})

	case "cmd":
		// Claude-style borderless timeline command row (inside continuous parent rail); expands output on click
		isCmdRunning := isRunningMsg && !blk.Completed && blk.Result == ""
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			hdr := ui.ButtonBase(c).FillWidth().Padding(3, 7).Radius(7).
				AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(blk.Title)
			if hdr.Hovered() {
				hdr.Background(p.BgHover)
			}
			hdr.Children(func() {
				if isCmdRunning {
					renderClaudeSpark(c, p, true, 12)
				} else {
					widgets.Icon(c, "square-terminal", 13, p.Tx3)
				}
				ui.Text(c, blk.Title).Font("monospace").FontSize(11.8).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if isCmdRunning {
					ui.Text(c, i18n.L("执行中…", "Running…")).FontSize(11).TextColor(claudeSparkColor(p)).SingleLine().Shrink(0)
				} else if blk.Result != "" {
					col := p.Green
					ic := "check"
					if !blk.ResultOK {
						col = p.Red
						ic = "x"
					}
					widgets.Icon(c, ic, 12, col)
					ui.Text(c, blk.Result).FontSize(11).TextColor(col).SingleLine().Shrink(0)
				}
				if !isCmdRunning && blk.DurationSec >= 0.1 {
					ui.Text(c, fmt.Sprintf("%.1fs", blk.DurationSec)).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
				}
				chev := "chevron-right"
				if blk.Expanded {
					chev = "chevron-down"
				}
				widgets.Icon(c, chev, 12.5, p.Tx3)
			})
			if hdr.Clicked() {
				blk.Expanded = !blk.Expanded
			}
			if blk.Expanded && blk.Output != "" {
				ui.Column(c).Margin(0, 4, 4, 6).Radius(8).Background(p.BgTerm).Border(1, p.Line).Clip().Children(func() {
					ui.Row(c).Height(24).FillWidth().Padding(0, 8).Background(p.BgPanel).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
						ui.Text(c, i18n.L("输出", "Output")).FontSize(10.5).TextColor(p.Tx3).Grow(1)
						if widgets.IconBtn(c, p, "copy", i18n.L("复制命令输出", "Copy Output"), 18, p.Tx3, false).Clicked() {
							c.WriteClipboard(blk.Output)
							s.Toast("ok", i18n.L("已复制命令输出", "Copied command output"))
						}
					})
					ui.Box(c).Padding(8, 10).Children(func() {
						ui.Text(c, blk.Output).Font("monospace").FontSize(11.5).TextColor(p.Tx2).LineHeight(1.48)
					})
				})
			}
		})

	case "subagent":
		subCol := p.Accent
		subIcon := "users"
		roleName := blk.SubagentType
		if roleName == "" {
			roleName = "general"
		}
		switch roleName {
		case "explore":
			subCol = p.Cyan
			subIcon = "search"
		case "plan":
			subCol = p.Purple
			subIcon = "map"
		case "review":
			subCol = p.Green
			subIcon = "scan-search"
		case "general", "agent":
			subCol = p.Accent
			subIcon = "bot"
		case "trigger":
			subCol = p.Yellow
			subIcon = "zap"
		case "tool":
			subCol = p.Cyan
			subIcon = "square-terminal"
		case "cond":
			subCol = p.Orange
			subIcon = "split"
		case "human":
			subCol = p.Purple
			subIcon = "user-check"
		case "output":
			subCol = p.Green
			subIcon = "bell"
		}
		isSubRunning := blk.SubagentStatus == "running"
		ui.Column(c).FillWidth().Radius(10).Background(p.BgSoft).Border(1, p.Line).Clip().Children(func() {
			hdr := ui.ButtonBase(c).FillWidth().Padding(7, 10).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(i18n.L("子代理：", "Subagent: ") + blk.Title)
			if hdr.Hovered() {
				hdr.Background(p.BgHover)
			}
			hdr.Children(func() {
				if isSubRunning {
					widgets.StatusDot(c, p, "running")
				} else {
					widgets.Icon(c, subIcon, 13.5, subCol)
				}
				widgets.Tag(c, p, roleName, subCol, subCol.Alpha(0.35), subCol.Alpha(0.12))
				ui.Text(c, blk.Title).FontSize(12.2).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)

				// Live status / duration / tool count
				if isSubRunning {
					liveTxt := i18n.L("运行中", "Running")
					if blk.SubagentTools > 0 {
						liveTxt = fmt.Sprintf(i18n.L("运行中 · %d 工具", "Running · %d tools"), blk.SubagentTools)
					}
					ui.Text(c, liveTxt).Font("monospace").FontSize(10.8).TextColor(p.Accent).SingleLine().Shrink(0)
				} else if blk.Result != "" {
					stCol := p.Green
					stIc := "check"
					if blk.SubagentStatus == "warn" {
						stCol = p.Yellow
						stIc = "triangle-alert"
					} else if !blk.ResultOK || blk.SubagentStatus == "failed" || blk.SubagentStatus == "canceled" {
						stCol = p.Red
						stIc = "x"
					}
					widgets.Icon(c, stIc, 12, stCol)
					ui.Text(c, blk.Result).Font("monospace").FontSize(10.8).TextColor(stCol).SingleLine().Shrink(0)
				}
				if blk.Path != "" {
					if widgets.IconBtn(c, p, "file-text", i18n.L("打开节点产物文件", "Open Step Artifact"), 20, p.Accent, false).Clicked() {
						s.OpenArtifactFile(blk.Path, 1)
					}
				}
				if blk.ChildThreadID != "" {
					if widgets.IconBtn(c, p, "arrow-up-right", i18n.L("打开子代理完整会话", "Open Subagent Thread"), 20, p.Tx2, false).Clicked() {
						s.OpenThread(blk.ChildThreadID)
					}
				}
				chev := "chevron-right"
				if blk.Expanded {
					chev = "chevron-down"
				}
				widgets.Icon(c, chev, 13, p.Tx3)
			})
			if hdr.Clicked() {
				blk.Expanded = !blk.Expanded
			}

			// Inline visual gallery for image-producing steps (cast turnaround sheets, scene concepts, keyframes):
			// shown directly in the chat stream even when text logs are collapsed!
			if len(blk.MediaImages) > 0 {
				ui.Box(c).FillWidth().Padding(8, 12, 8, 12).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Background(p.BgCard).Children(func() {
					folder := blk.FolderPath
					if folder == "" {
						folder = filepath.Dir(blk.MediaImages[0].ImagePath)
					}
					renderInlineMediaGallery(c, p, s, blk.ItemID, blk.MediaImages, folder, 8)
				})
			}

			if blk.Expanded {
				ui.Column(c).FillWidth().Padding(8, 12, 10, 12).Gap(8).
					BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Background(p.BgCard).Children(func() {
					if strings.TrimSpace(blk.Output) != "" {
						outTxt := strings.TrimSpace(blk.Output)
						if len(outTxt) > 2400 {
							outTxt = outTxt[:2400] + "\n…"
						}
						ui.Text(c, outTxt).FontSize(12).TextColor(p.Tx2).LineHeight(1.52)
					} else if isSubRunning {
						ui.Text(c, i18n.L("子代理正在独立上下文窗口中执行任务…", "Subagent executing in an isolated context window…")).FontSize(12).TextColor(p.Tx3)
					}
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						var metaParts []string
						if blk.SubagentID != "" {
							metaParts = append(metaParts, "id:"+blk.SubagentID)
						}
						if blk.SubagentSteps > 0 {
							metaParts = append(metaParts, fmt.Sprintf(i18n.L("%d 步", "%d steps"), blk.SubagentSteps))
						}
						if blk.SubagentTokensIn > 0 || blk.SubagentTokensOut > 0 {
							metaParts = append(metaParts, fmt.Sprintf("↑%s ↓%s tok", formatCompactTokens(blk.SubagentTokensIn), formatCompactTokens(blk.SubagentTokensOut)))
						}
						if len(metaParts) > 0 {
							ui.Text(c, strings.Join(metaParts, " · ")).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine().Grow(1)
						} else {
							ui.Spacer(c)
						}
						if blk.Path != "" {
							if widgets.Btn(c, p, widgets.BtnDefault, 24, "file-text", i18n.L("打开产物文件", "Open Artifact"), "").Clicked() {
								s.OpenArtifactFile(blk.Path, 1)
							}
						}
						if blk.ChildThreadID != "" {
							if widgets.Btn(c, p, widgets.BtnDefault, 24, "arrow-up-right", i18n.L("查看子线程完整过程", "Inspect Subagent Thread"), "").Clicked() {
								s.OpenThread(blk.ChildThreadID)
							}
						}
					})
				})
			}
		})

	case "computer":
		ui.Column(c).FillWidth().Radius(9).Background(p.BgSoft).Border(1, p.Line).Clip().Children(func() {
			hdr := ui.ButtonBase(c).FillWidth().Padding(6, 10).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(blk.Title)
			if hdr.Hovered() {
				hdr.Background(p.BgHover)
			}
			hdr.Children(func() {
				icName := "monitor"
				if blk.HasClick {
					icName = "mouse-pointer-click"
				}
				widgets.Icon(c, icName, 13.5, p.Accent)
				ui.Text(c, blk.Title).FontSize(12).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if blk.AppName != "" {
					widgets.Tag(c, p, blk.AppName, p.Tx2, p.Line2, p.BgInput)
				}
				if blk.Result != "" {
					col := p.Green
					ic := "check"
					if !blk.ResultOK {
						col = p.Red
						ic = "x"
					}
					widgets.Icon(c, ic, 12, col)
					ui.Text(c, blk.Result).Font("monospace").FontSize(11).TextColor(col).SingleLine().Shrink(0)
				}
				chev := "chevron-right"
				if blk.Expanded {
					chev = "chevron-down"
				}
				widgets.Icon(c, chev, 13, p.Tx3)
			})
			if hdr.Clicked() {
				blk.Expanded = !blk.Expanded
			}

			// GPU-rendered desktop screenshot thumbnail with optional red click crosshair overlay
			if len(blk.ImagePNG) > 0 {
				if bmp := getCachedComputerBitmap(blk.ItemID, blk.ImagePNG); bmp != nil {
					imgW, imgH := ui.ImageSize(bmp)
					maxW := float32(340)
					maxH := float32(195)
					if blk.Expanded {
						maxW = 560
						maxH = 360
					}
					dispW, dispH := fitAspect(imgW, imgH, maxW, maxH)
					ui.Box(c).FillWidth().Padding(0, 10, 8, 10).Children(func() {
						thumbBtn := ui.ButtonBase(c).Size(dispW, dispH).Radius(7).Border(1, p.Line2).Background(p.Bg).Clip().
							Cursor(ui.CursorPointer).Label(i18n.L("展开/收起桌面截图", "Toggle Screenshot Size"))
						thumbBtn.Children(func() {
							ui.Image(c, bmp).Size(dispW, dispH)
							if blk.HasClick && blk.LogicalW > 0 && blk.LogicalH > 0 {
								rx := float32(blk.ClickX / blk.LogicalW)
								ry := float32(blk.ClickY / blk.LogicalH)
								if rx >= 0 && rx <= 1 && ry >= 0 && ry <= 1 {
									px := rx*dispW - 8
									py := ry*dispH - 8
									ui.Box(c).Size(16, 16).Radius(8).Background(p.Red.Alpha(0.32)).Border(2, p.Red).
										Absolute().Left(px).Top(py).Center().Children(func() {
										ui.Box(c).Size(4, 4).Radius(2).Background(p.White)
									})
								}
							}
						})
						if thumbBtn.Clicked() {
							blk.Expanded = !blk.Expanded
						}
					})
				}
			}

			// Expanded details or error output
			if (blk.Expanded || (!blk.ResultOK && len(blk.ImagePNG) == 0)) && strings.TrimSpace(blk.Output) != "" {
				ui.Column(c).Margin(0, 8, 8, 8).Radius(7).Background(p.BgTerm).Border(1, p.Line).Clip().Children(func() {
					ui.Box(c).Padding(7, 10).Children(func() {
						outText := blk.Output
						if len(outText) > 2000 {
							outText = outText[:2000] + "\n…"
						}
						ui.Text(c, outText).Font("monospace").FontSize(11).TextColor(p.Tx2).LineHeight(1.45)
					})
				})
			}
		})

	case "edit":
		// Claude-style quiet borderless timeline edit step (inside continuous parent rail)
		isEditRunning := isRunningMsg && !blk.Completed
		row := ui.ButtonBase(c).FillWidth().Padding(3, 7).Radius(7).
			AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label("已编辑 " + blk.Path)
		if row.Hovered() {
			row.Background(p.BgHover)
		}
		row.Children(func() {
			if isEditRunning {
				renderClaudeSpark(c, p, true, 12)
			} else {
				widgets.Icon(c, "file-pen", 13, p.Tx3)
			}
			lbl := i18n.L("已编辑", "Edited")
			if isEditRunning {
				lbl = i18n.L("正在编辑", "Editing")
			}
			ui.Text(c, lbl).FontSize(12).TextColor(p.Tx3).SingleLine().Shrink(0)
			ui.Text(c, blk.Path).Font("monospace").FontSize(11.8).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			widgets.DiffStat(c, p, blk.Added, blk.Removed)
			widgets.Icon(c, "arrow-up-right", 12.5, p.Tx3)
		})
		if row.Clicked() {
			s.DiffSelected = blk.Path
			s.ActivateTool(dock.ToolChanges, false)
		}

	case "video":
		// Rich Short Drama Deliverable Card with 9:16 cover preview and 1-click native playback
		ui.Row(c).FillWidth().Padding(12).Radius(11).Background(p.BgCard).Border(1, p.Accent.Alpha(0.35)).
			Gap(14).AlignItems(ui.Center).Children(func() {
			// Left 9:16 Cover Poster Thumbnail (click to play MP4)
			const thumbW, thumbH = float32(84), float32(148)
			coverBtn := ui.ButtonBase(c).Size(thumbW, thumbH).Radius(8).Border(1, p.Line2).Background(p.BgTerm).
				Clip().Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("播放短剧成片", "Play Short Drama MP4"))
			coverBtn.Children(func() {
				if len(blk.ImagePNG) > 0 {
					if bmp := getCachedComputerBitmap(blk.ItemID+"_cover", blk.ImagePNG); bmp != nil {
						ui.Image(c, bmp).Size(thumbW, thumbH)
					}
				}
				// Translucent play badge centered over poster
				playBg := ui.RGBA(14, 16, 22, 0.72)
				if coverBtn.Hovered() {
					playBg = p.Accent.Alpha(0.92)
				}
				ui.Box(c).Size(34, 34).Radius(17).Background(playBg).Border(1.5, p.White.Alpha(0.85)).
					Absolute().Left((thumbW-34)/2).Top((thumbH-34)/2).Center().Children(func() {
					widgets.Icon(c, "play", 15, p.White)
				})
			})
			if coverBtn.Clicked() && blk.VideoPath != "" {
				s.PlayMediaFile(blk.VideoPath)
			}

			// Right metadata & actions column
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Wrap().Children(func() {
					widgets.Chip(c, p, "clapperboard", i18n.L("AI 短剧成片", "AI Short Drama"), p.Green, p.Green.Alpha(0.14))
					widgets.Tag(c, p, "MP4 · 9:16", p.Accent, p.Accent.Alpha(0.32), p.AccentSoft)
				})
				titleTxt := blk.Title
				if titleTxt == "" {
					titleTxt = i18n.L("AI 短剧成片", "Rendered Short Drama")
				}
				ui.Text(c, titleTxt).FontSize(14.5).FontWeight(650).TextColor(p.Tx).SingleLine().Ellipsis("…")
				if blk.VideoMeta != "" {
					ui.Text(c, blk.VideoMeta).Font("monospace").FontSize(11.3).TextColor(p.Tx2).SingleLine().Ellipsis("…")
				}
				if blk.Text != "" {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
						widgets.Icon(c, "film", 12, p.Tx3)
						ui.Text(c, blk.Text).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					})
				}
				ui.Row(c).FillWidth().Padding(4, 0, 0, 0).Gap(7).Wrap().AlignItems(ui.Center).Children(func() {
					if blk.VideoPath != "" {
						if widgets.Btn(c, p, widgets.BtnPrimary, 28, "play", i18n.L("播放短剧成片", "Play MP4"), "").Clicked() {
							s.PlayMediaFile(blk.VideoPath)
						}
					}
					if blk.FolderPath != "" {
						if widgets.Btn(c, p, widgets.BtnDefault, 28, "folder-open", i18n.L("打开成片目录", "Reveal Folder"), "").Clicked() {
							s.RevealInFinder(blk.FolderPath)
						}
					}
					if blk.Path != "" {
						if widgets.Btn(c, p, widgets.BtnGhost, 28, "file-text", i18n.L("总报告", "Report"), "").Clicked() {
							s.OpenArtifactFile(blk.Path, 1)
						}
					}
				})
			})
		})

	case "link":
		ui.Row(c).FillWidth().Radius(9).Background(p.BgSoft).Border(1, p.Line).AlignItems(ui.Center).Clip().Children(func() {
			row := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(7, 10).
				AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(blk.Title)
			if row.Hovered() {
				row.Background(p.BgHover)
			}
			row.Children(func() {
				ic := blk.Icon
				if ic == "" {
					ic = "file-text"
				}
				icCol := p.Purple
				if blk.Path != "" {
					icCol = p.Accent
				}
				widgets.Icon(c, ic, 15, icCol)
				ui.Text(c, blk.Title).FontSize(12.5).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if blk.Result != "" {
					resCol := p.Green
					if blk.Path != "" {
						resCol = p.Accent
					}
					ui.Text(c, blk.Result).FontSize(11.5).FontWeight(500).TextColor(resCol).SingleLine().Shrink(0)
				}
				widgets.Icon(c, "arrow-up-right", 14, p.Tx3)
			})
			if row.Clicked() {
				if blk.Path != "" {
					s.OpenArtifactFile(blk.Path, 1)
				} else if blk.ToolTarget != "" {
					s.ActivateTool(blk.ToolTarget, false)
				}
			}
			if blk.FolderPath != "" {
				ui.Row(c).Padding(0, 6, 0, 2).BorderWidth(0, 0, 0, 1).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					if widgets.Btn(c, p, widgets.BtnGhost, 26, "folder-open", i18n.L("打开目录", "Open Folder"), "").Clicked() {
						s.RevealInFinder(blk.FolderPath)
					}
				})
			}
		})

	case "plan":
		done := 0
		activeStep := ""
		for _, st := range blk.PlanSteps {
			if st.Status == "done" || st.Status == "skipped" {
				done++
			} else if activeStep == "" && st.Status == "active" {
				activeStep = st.Text
			}
		}
		total := len(blk.PlanSteps)
		allDone := total > 0 && done == total
		isExpanded := blk.Expanded
		if !blk.UserToggled {
			// Auto-expanded while steps are in progress (or in static fixtures), collapsible anytime.
			isExpanded = true
		}
		if isRunningMsg && !allDone && activeStep != "" {
			c.After(450 * time.Millisecond)
		}
		ui.Column(c).FillWidth().Radius(10).Border(1, p.Line).Background(p.BgCard).Clip().Children(func() {
			hdr := ui.ButtonBase(c).FillWidth().Padding(8, 10, 8, 12).Background(p.BgSoft).
				AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(i18n.L("步骤进度", "Step Progress"))
			if hdr.Hovered() {
				hdr.Background(p.BgHover)
			}
			hdr.Children(func() {
				if isRunningMsg && !allDone && activeStep != "" {
					renderActiveStepDots(c, p, true)
				} else if allDone {
					widgets.Icon(c, "circle-check", 14, p.Green)
				} else {
					widgets.Icon(c, "list-checks", 14.5, p.Tx2)
				}
				ui.Text(c, i18n.L("步骤进度", "Progress")).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Shrink(0)
				countCol := p.Tx3
				if allDone {
					countCol = p.Green
				}
				ui.Text(c, fmt.Sprintf("%d/%d", done, total)).Font("monospace").FontSize(11.5).TextColor(countCol).SingleLine().Shrink(0)
				if !isExpanded && activeStep != "" {
					ui.Text(c, "· "+activeStep).FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				chev := "chevron-right"
				if isExpanded {
					chev = "chevron-down"
				}
				widgets.Icon(c, chev, 13, p.Tx3)
			})
			if hdr.Clicked() {
				blk.UserToggled = true
				blk.Expanded = !isExpanded
			}
			// Compact progress bar
			if total > 0 {
				pct := float32(done) / float32(total) * 100
				barCol := p.Accent
				if allDone {
					barCol = p.Green
				}
				ui.Box(c).Height(2).FillWidth().Background(p.Line).Children(func() {
					if pct > 0 {
						ui.Box(c).Height(2).WidthPercent(pct).Background(barCol)
					}
				})
			}
			if isExpanded {
				ui.Column(c).FillWidth().Padding(8, 12, 10, 12).Gap(7).Children(func() {
					for _, st := range blk.PlanSteps {
						ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
							switch st.Status {
							case "done":
								widgets.Icon(c, "circle-check", 14, p.Green)
								ui.Text(c, st.Text).FontSize(12.5).TextColor(p.Tx3)
							case "active":
								renderActiveStepDots(c, p, isRunningMsg)
								ui.Text(c, st.Text).FontSize(12.5).FontWeight(500).TextColor(p.Tx)
							case "failed":
								widgets.Icon(c, "circle-x", 14, p.Red)
								ui.Text(c, st.Text).FontSize(12.5).TextColor(p.Red)
							case "skipped":
								widgets.Icon(c, "minus", 14, p.Tx3)
								ui.Text(c, st.Text).FontSize(12.5).TextColor(p.Tx3)
							default:
								widgets.Icon(c, "circle", 14, p.Tx3)
								ui.Text(c, st.Text).FontSize(12.5).TextColor(p.Tx2)
							}
						})
					}
				})
			}
		})

	case "approval":
		switch blk.ApprovalState {
		case "approved":
			ui.Row(c).FillWidth().Padding(3, 7).AlignItems(ui.Center).Gap(7).Children(func() {
				widgets.Icon(c, "shield-check", 13, p.Green)
				ui.Text(c, "已批准执行").FontSize(12).TextColor(p.Tx3).SingleLine()
				ui.Text(c, blk.ApprovalCmd).Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
			})
		case "denied":
			ui.Row(c).FillWidth().Padding(3, 7).AlignItems(ui.Center).Gap(7).Children(func() {
				widgets.Icon(c, "shield-x", 13, p.Red)
				ui.Text(c, "已拒绝执行").FontSize(12).TextColor(p.Tx3).SingleLine()
				ui.Text(c, blk.ApprovalCmd).Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
			})
		default:
			// Pending approval card (.blk-approval)
			ui.Column(c).FillWidth().Padding(12).Radius(11).
				Background(p.Yellow.Alpha(0.06)).Border(1, p.Yellow.Alpha(0.45)).Gap(10).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					widgets.Icon(c, "shield-alert", 16, p.Yellow)
					ui.Text(c, "Agent 请求执行命令").FontSize(13).FontWeight(600).TextColor(p.Tx)
				})
				if blk.ApprovalReason != "" {
					ui.Text(c, blk.ApprovalReason).FontSize(12.5).TextColor(p.Tx2).Padding(0, 0, 0, 24)
				}
				ui.Box(c).FillWidth().Padding(9, 12).Radius(8).Background(p.BgTerm).Border(1, p.Line).Children(func() {
					ui.Text(c, "$ "+blk.ApprovalCmd).Font("monospace").FontSize(12).TextColor(p.Tx)
				})
				ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "", "允许一次", "⌘⇧⏎").Clicked() {
						s.ResolveApproval(th.ID, blk.ApprovalID, true, false)
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "本线程始终允许", "").Clicked() {
						s.ResolveApproval(th.ID, blk.ApprovalID, true, true)
					}
					if widgets.Btn(c, p, widgets.BtnGhost, 28, "", "拒绝", "").Clicked() {
						s.ResolveApproval(th.ID, blk.ApprovalID, false, false)
					}
				})
			})
		}

	case "attempts":
		ui.Column(c).FillWidth().Radius(11).Border(1, p.Line).Clip().Children(func() {
			ui.Row(c).FillWidth().Padding(8, 12).Background(p.BgSoft).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "split", 15, p.Accent)
				ui.Text(c, fmt.Sprintf("并行方案 · %d 个独立 Worktree", len(blk.Attempts))).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
			})
			for _, att := range blk.Attempts {
				at := att
				ui.Row(c).FillWidth().Padding(8, 12).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Box(c).Size(22, 22).Radius(6).Background(p.AccentSoft).Center().Shrink(0).Children(func() {
						ui.Text(c, at.Letter).FontSize(11.5).FontWeight(700).TextColor(p.Accent)
					})
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, at.Idea).FontSize(12.5).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…")
						ui.Text(c, at.Model+" · "+at.Worktree).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine()
					})
					stLbl, stCol := "测试通过", p.Green
					if at.Status == "fail" {
						stLbl, stCol = "测试失败", p.Red
					}
					widgets.Chip(c, p, "", stLbl, stCol, stCol.Alpha(0.14))
					widgets.DiffStat(c, p, at.Added, at.Removed)
					if widgets.Btn(c, p, widgets.BtnDefault, 22, "", "查看", "").Clicked() {
						s.OpenThread(at.ThreadID)
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 22, "check", "采用", "").Clicked() {
						if at.Status == "fail" {
							s.ProdConfirmTitle = "采用测试未通过的方案 " + at.Letter + "？"
							s.ProdConfirmDesc = "该方案存在未通过的测试用例，确认仍要合并到父工作区并归档其他方案吗？"
							s.ProdConfirmFn = func() { s.AdoptAttempt(th.ID, at.ThreadID) }
							s.Modal = state.ModalConfirmProd
						} else {
							s.AdoptAttempt(th.ID, at.ThreadID)
						}
					}
				})
			}
		})

	case "changes":
		// Claude-style collapsible changed-files summary card (compact by default; click header to expand/collapse).
		totAdd, totDel := 0, 0
		for _, f := range blk.ChangeFiles {
			totAdd += f.Added
			totDel += f.Removed
		}
		ui.Column(c).FillWidth().Radius(11).Border(1, p.Line).Background(p.BgCard).Clip().Children(func() {
			hdrBorderB := float32(0)
			if blk.Expanded && len(blk.ChangeFiles) > 0 {
				hdrBorderB = 1
			}
			ui.Row(c).FillWidth().Padding(5, 8, 5, 6).Background(p.BgSoft).
				BorderWidth(0, 0, hdrBorderB, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
				titleTxt := fmt.Sprintf(i18n.L("%d 个文件已更改", "%d files changed"), len(blk.ChangeFiles))
				toggleBtn := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(4, 6).Radius(7).
					Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(titleTxt)
				if toggleBtn.Hovered() {
					toggleBtn.Background(p.BgHover)
				}
				toggleBtn.Children(func() {
					chev := "chevron-right"
					if blk.Expanded {
						chev = "chevron-down"
					}
					widgets.Icon(c, chev, 13, p.Tx3)
					widgets.Icon(c, "git-compare", 14.5, p.Tx2)
					ui.Text(c, titleTxt).FontSize(12.8).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…")
					widgets.DiffStat(c, p, totAdd, totDel)
				})
				if toggleBtn.Clicked() {
					blk.Expanded = !blk.Expanded
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 24, "", i18n.L("审查", "Review"), "").Clicked() {
					s.ActivateTool(dock.ToolChanges, false)
				}
				if hasGit, _, _, _ := s.ActiveGitState(); hasGit {
					if widgets.Btn(c, p, widgets.BtnPrimary, 24, "git-pull-request", i18n.L("创建 PR", "Create PR"), "").Clicked() {
						s.Toast("ok", "已准备 PR #419: "+th.Title)
					}
				}
			})
			if blk.Expanded {
				for _, f := range blk.ChangeFiles {
					cf := f
					ui.Row(c).FillWidth().Padding(0, 8, 0, 4).AlignItems(ui.Center).Gap(4).Children(func() {
						row := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(6, 8).Radius(6).
							Justify(ui.Start).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(cf.Path)
						if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							widgets.Icon(c, "file-code", 13.5, p.FileIconColor(filepath.Ext(cf.Path)))
							ui.Text(c, cf.Path).Font("monospace").FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							widgets.DiffStat(c, p, cf.Added, cf.Removed)
						})
						if row.Clicked() {
							s.DiffSelected = cf.Path
							s.ActivateTool(dock.ToolChanges, false)
						}
						if widgets.IconBtn(c, p, "external-link", i18n.L("打开文件内容", "Open File"), 22, p.Tx3, false).Clicked() {
							s.OpenArtifactFile(cf.Path, 1)
						}
					})
				}
			}
		})

	case "error":
		ui.Column(c).FillWidth().Padding(12).Radius(11).
			Background(p.Red.Alpha(0.08)).Border(1, p.Red.Alpha(0.42)).Gap(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "circle-x", 15, p.Red)
				title := blk.Title
				if title == "" {
					title = i18n.L("Agent 执行出错", "Agent Execution Error")
				}
				ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
			})
			if blk.Text != "" {
				ui.Text(c, blk.Text).FontSize(12).TextColor(p.Tx2).LineHeight(1.5)
			}
			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				switch blk.ErrorAction {
				case "install":
					if blk.ProviderID != "" {
						if widgets.Btn(c, p, widgets.BtnPrimary, 26, "download", i18n.L("一键安装 CLI", "Install CLI"), "").Clicked() {
							s.SettingsPage = "models"
							s.Modal = state.ModalSettings
							s.RunCLIInstallOrUpdate(blk.ProviderID, false)
						}
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "bot", i18n.L("切换 Agent", "Switch Agent"), "").Clicked() {
						s.Modal = state.ModalAgentMenu
					}
					if widgets.Btn(c, p, widgets.BtnGhost, 26, "settings", i18n.L("模型设置", "Model Settings"), "").Clicked() {
						s.SettingsPage = "models"
						s.Modal = state.ModalSettings
					}
				case "login":
					if blk.ProviderID != "" {
						if widgets.Btn(c, p, widgets.BtnPrimary, 26, "key-round", i18n.L("终端登录", "Login in Terminal"), "").Clicked() {
							s.OpenCLILoginInTerminal(blk.ProviderID)
						}
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "refresh-cw", i18n.L("重试", "Retry"), "").Clicked() {
						s.RetryLastTurn(th.ID)
						c.Invalidate()
					}
				case "settings":
					if widgets.Btn(c, p, widgets.BtnPrimary, 26, "settings", i18n.L("打开模型设置", "Open Model Settings"), "").Clicked() {
						s.SettingsPage = "models"
						s.Modal = state.ModalSettings
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "refresh-cw", i18n.L("重试", "Retry"), "").Clicked() {
						s.RetryLastTurn(th.ID)
						c.Invalidate()
					}
				default:
					if widgets.Btn(c, p, widgets.BtnPrimary, 26, "refresh-cw", i18n.L("重试", "Retry"), "").Clicked() {
						s.RetryLastTurn(th.ID)
						c.Invalidate()
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 26, "settings", i18n.L("模型设置", "Model Settings"), "").Clicked() {
						s.SettingsPage = "models"
						s.Modal = state.ModalSettings
					}
				}
			})
		})
	}
}

// NewThreadView renders the Codex-style welcome view with adaptive layout, project selector, composer, suggestions, and workflow pills.
func NewThreadView(c *ui.Context, p theme.Palette, s *state.AppState, agentW float32) {
	proj := s.ActiveProject()
	compact := agentW > 0 && agentW < 540
	ultraCompact := agentW > 0 && agentW < 420
	padX := float32(24)
	padY := float32(28)
	innerPadY := float32(20)
	logoSz := float32(38)
	headSz := float32(22)
	projSz := float32(18)
	if compact {
		padX = 14
		padY = 18
		innerPadY = 10
		logoSz = 34
		headSz = 18
		projSz = 15.5
	}
	if ultraCompact {
		padX = 10
		padY = 14
		innerPadY = 6
		logoSz = 30
		headSz = 16
		projSz = 14
	}
	maxProjW := float32(360)
	if agentW > 0 {
		maxProjW = max(agentW-padX*2-100, 140)
	}

	ui.Scroll(c).Fill().Background(p.Bg).Padding(padY, padX).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(innerPadY, 0).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(740).Gap(14).AlignItems(ui.Center).Children(func() {
				// Omni SVG logo
				ui.Icon(c, icons.OmniLogo).Size(logoSz, logoSz).TextColor(p.Accent)

				// Heading with adaptive inline project picker button
				ui.Row(c).FillWidth().Gap(7).Wrap().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					if proj != nil {
						ui.Text(c, i18n.L("要在", "Work on")).FontSize(headSz).FontWeight(600).TextColor(p.Tx).SingleLine()
						btnH := float32(36)
						tileSz := float32(22)
						if compact {
							btnH = 32
							tileSz = 18
						}
						pb := ui.ButtonBase(c).Height(btnH).Padding(0, 10).Radius(9).Border(1, p.Line2).
							MaxWidth(maxProjW).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(i18n.L("选择项目", "Select Project"))
						if pb.Hovered() {
							pb.Background(p.BgHover)
						}
						pb.Children(func() {
							widgets.ProjTile(c, proj.Abbr, proj.Color, tileSz)
							ui.Text(c, proj.Name).FontSize(projSz).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
							widgets.Icon(c, "chevron-down", 14, p.Tx3)
						})
						if pb.Clicked() {
							s.Modal = state.ModalProjectMenu
						}
						if suffix := i18n.L("中做什么？", ""); suffix != "" {
							ui.Text(c, suffix).FontSize(headSz).FontWeight(600).TextColor(p.Tx).SingleLine()
						}
					} else {
						ui.Text(c, i18n.L("开始一个新任务", "Start a new task")).FontSize(headSz).FontWeight(600).TextColor(p.Tx)
						if widgets.Btn(c, p, widgets.BtnDefault, 32, "folder-plus", i18n.L("打开本地项目…", "Open Local Project…"), "").Clicked() {
							s.Modal = state.ModalOpenProject
						}
					}
				})

				// Embedded Composer (keyed so conditional siblings never perturb TextArea focus)
				c.Key("newthread-composer")
				ui.Box(c).FillWidth().Children(func() {
					Composer(c, p, s, true, agentW)
				})

				// Workflow quick-launch pills: only shown when user has published workflow(s) for this project (or global published)
				var activeWorkflows []*workflow.Workflow
				for _, wf := range s.Workflows {
					if wf == nil || !wf.Published {
						continue
					}
					if wf.ProjectID != "" && wf.ProjectID != s.ProjectID {
						continue
					}
					activeWorkflows = append(activeWorkflows, wf)
				}
				if len(activeWorkflows) > 0 {
					ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Justify(ui.Center).Margin(4, 0, 0, 0).Children(func() {
						ui.Text(c, i18n.L("或交给工作流：", "Or launch a workflow:")).FontSize(12).TextColor(p.Tx3)
						for _, wf := range activeWorkflows {
							w := wf
							if widgets.Pill(c, p, "workflow", w.Name, false).Clicked() {
								s.AddContext(agent.ContextRef{Kind: "wf", Label: w.Name})
								s.DraftText = "/workflow " + w.Name + " "
								s.ComposerFocus = true
							}
						}
					})
				}
			})
		})
	})
}

// Composer renders the adaptive Codex / Claude Desktop prompt box with:
// - stable widget keys (typing /, @, # or adding chips NEVER drops textarea focus),
// - live inline slash commands & mode switching (/plan, /code, /auto, /ask, /full, /local, /worktree, /model, /effort),
// - Shift+Tab mode cycling,
// - responsive toolbar & footer that never overflow at narrow panel widths.
func Composer(c *ui.Context, p theme.Palette, s *state.AppState, isNew bool, agentW float32) {
	padX := float32(22)
	if isNew {
		padX = 0
	} else if agentW > 0 && agentW < 520 {
		padX = 14
	}
	if !isNew && agentW > 0 && agentW < 400 {
		padX = 10
	}

	effW := agentW
	if effW <= 0 {
		effW = 680
	}
	cardInnerW := effW - padX*2
	if isNew {
		cardInnerW = effW - 28
	}
	compact := cardInnerW < 520
	ultraCompact := cardInnerW < 400

	// Sync suggestion state with current DraftText (unless user dismissed for this exact text with Esc)
	if s.DraftText != s.SuggestDismissedText {
		s.SuggestDismissedText = ""
		updateSuggestTrigger(s, s.DraftText)
	}

	compWrap := ui.Column(c).FillWidth().Padding(0, padX, 12, padX).AlignItems(ui.Center).Shrink(0)
	if !isNew {
		// Seamless Claude-style transition: no hard full-width horizontal divider cutting the message stream
		compWrap.Padding(4, padX, 12, padX).Background(p.Bg)
	}
	compWrap.Children(func() {
		c.Key("cmp-root")
		ui.Column(c).FillWidth().MaxWidth(740).Children(func() {
			activeTh := s.ActiveThread()
			isBusy := !isNew && activeTh != nil && s.IsThreadBusy(activeTh)
			var wfGate *state.WfPendingHumanGate
			if !isNew && activeTh != nil {
				wfGate = s.PendingWorkflowGateForThread(activeTh.ID)
			}

			// On active thread (bottom-pinned), render slash/@/# popup, queued follow-up stack, or suggestions ABOVE composer.
			if !isNew {
				renderSuggestBar(c, p, s, cardInnerW, false)
				renderQueuedPromptsTray(c, p, s, activeTh, compact)
				if wfGate == nil {
					renderThreadSuggestionsBar(c, p, s, activeTh)
				}
			}

			// Accent-tinted border when waiting for workflow input or when a non-default mode is active
			cardBorder := p.Line2
			if wfGate != nil {
				cardBorder = p.Orange.Alpha(0.65)
			} else if s.PlanMode {
				cardBorder = p.Purple.Alpha(0.6)
			} else if s.ActivePerm == policy.AskMode {
				cardBorder = p.Yellow.Alpha(0.5)
			} else if s.ActivePerm == policy.ReadOnly {
				cardBorder = p.Cyan.Alpha(0.5)
			} else if s.ActivePerm == policy.FullAccess {
				cardBorder = p.Red.Alpha(0.55)
			}

			// One-shot clipboard image paste triggered from '+' menu or unfocused Cmd+V
			svc := c.Services()
			if s.PendingClipboardImagePaste {
				s.PendingClipboardImagePaste = false
				if !tryPasteClipboardImage(svc, s, "") {
					s.Toast("info", i18n.L("剪贴板中未检测到图片", "No image found in clipboard"))
				}
			} else if s.PendingSilentClipboardImagePaste {
				s.PendingSilentClipboardImagePaste = false
				_ = tryPasteClipboardImage(svc, s, "")
			}

			// Main rounded composer card (explicit stable key prevents focus loss when suggest bar mounts/unmounts!)
			c.Key("cmp-card")
			cmpCard := ui.Column(c).FillWidth().Radius(15).Background(p.BgElev).Border(1, cardBorder).
				Padding(8, 8, 7, 10).Gap(4).Shadow(0, 4, 18, 0, p.Shadow2).Clip()
			if dropped := cmpCard.DroppedFiles(); len(dropped) > 0 {
				imgAdded := 0
				for _, fp := range dropped {
					if state.IsImagePath(fp) {
						if _, err := s.AttachImageFile(fp); err == nil {
							imgAdded++
						}
					}
				}
				if imgAdded > 0 {
					s.Toast("ok", fmt.Sprintf(i18n.L("已拖入 %d 张图片（点击缩略图可预览）", "Attached %d image(s) — click thumbnail to preview"), imgAdded))
				}
			}
			cmpCard.Children(func() {
				// Interactive Workflow Waiting Banner Strip (Claude-style direct reply prompt)
				if wfGate != nil {
					c.Key("cmp-wf-wait-strip")
					gIcon, gTitle, _ := wfGateMeta(wfGate.HumanKind)
					ui.Row(c).FillWidth().Padding(4, 8).Radius(8).Background(p.Orange.Alpha(0.14)).
						Border(1, p.Orange.Alpha(0.35)).AlignItems(ui.Center).Gap(6).Children(func() {
						widgets.Icon(c, gIcon, 13, p.Orange)
						ui.Text(c, fmt.Sprintf("%s · %s", gTitle, wfGate.Label)).FontSize(11.5).FontWeight(600).TextColor(p.Orange).SingleLine().Ellipsis("…").Shrink(0)
						if !ultraCompact {
							ui.Text(c, i18n.L("· 输入内容按 Enter 发送并继续执行", "· Type and press Enter to continue workflow")).FontSize(11).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						} else {
							ui.Spacer(c)
						}
					})
				}

				// Active Mode Banner Strip (Claude Code / Codex style) when Plan or non-default permission mode is active
				if s.PlanMode || s.ActivePerm != policy.Auto {
					c.Key("cmp-mode-strip")
					mIcon, mLabel, mDesc, mCol := activeModeBanner(p, s)
					ui.Row(c).FillWidth().Padding(4, 8).Radius(8).Background(mCol.Alpha(0.12)).
						Border(1, mCol.Alpha(0.28)).AlignItems(ui.Center).Gap(6).Children(func() {
						widgets.Icon(c, mIcon, 13, mCol)
						ui.Text(c, mLabel).FontSize(11.5).FontWeight(600).TextColor(mCol).SingleLine().Shrink(0)
						if !ultraCompact && mDesc != "" {
							ui.Text(c, "· "+mDesc).FontSize(11).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						} else {
							ui.Spacer(c)
						}
						if !compact {
							ui.Text(c, "⇧Tab").Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine().Shrink(0)
						}
						xBtn := ui.ButtonBase(c).Size(18, 18).Radius(5).Center().Cursor(ui.CursorPointer).Label(i18n.L("切回默认模式 (Auto)", "Return to Default Mode (Auto)"))
						if xBtn.Hovered() {
							xBtn.Background(p.BgHover)
						}
						xBtn.Children(func() { widgets.Icon(c, "x", 11, p.Tx3) })
						if xBtn.Clicked() {
							s.SetAgentMode("auto")
							s.ComposerFocus = true
						}
					})
				}

				// Attached Image Thumbnails & Context Chips Row (.cmp-ctx)
				if len(s.DraftCtx) > 0 {
					renderImageAttachmentStrip(c, p, s, s.DraftCtx, 68, false, func(idx int) {
						if idx >= 0 && idx < len(s.DraftCtx) {
							s.DraftCtx = append(s.DraftCtx[:idx], s.DraftCtx[idx+1:]...)
							s.ComposerFocus = true
						}
					})
					hasNonImg := false
					for _, ctx := range s.DraftCtx {
						if ctx.Kind != "img" || ctx.ImagePath == "" {
							hasNonImg = true
							break
						}
					}
					if hasNonImg {
						c.Key("cmp-ctx-row")
						ui.Row(c).FillWidth().Gap(4).Wrap().Padding(2, 2, 4, 2).Children(func() {
							for i, ctx := range s.DraftCtx {
								if ctx.Kind == "img" && ctx.ImagePath != "" {
									continue
								}
								idx := i
								renderContextChip(c, p, ctx, func() {
									s.DraftCtx = append(s.DraftCtx[:idx], s.DraftCtx[idx+1:]...)
									s.ComposerFocus = true
								})
							}
						})
					}
				}

				// Active Voice Dictation / Voice Conversation live banner
				renderVoiceBanner(c, p, s)

				// Multi-line auto-growing TextArea with stable key so focus is NEVER dropped while typing / @ #
				ph := i18n.L("继续追问… @ 文件 · # 资源 · ⌘V 粘贴图片 · / 命令", "Follow up… @ files · # IDE · ⌘V paste image · / commands")
				minLines := 1
				if wfGate != nil {
					minLines = 2
					ph = wfGateComposerPlaceholder(wfGate)
				} else if isNew {
					minLines = 2
					ph = i18n.L("描述任务… @ 引用文件 · ⌘V 粘贴图片 · / 命令与切换模式", "Describe a task… @ files · ⌘V paste image · / commands & modes")
				} else if isBusy {
					ph = i18n.L("继续补充指令… Enter 排队等待 · ⌘⏎ 立即打断发送", "Add follow-up… Enter to queue · ⌘⏎ interrupt & send")
				} else if ultraCompact {
					minLines = 2
				}
				c.Key("cmp-textarea")
				ta := ui.TextAreaBase(c, &s.DraftText).Lines(minLines, 7).Placeholder(ph).
					FontSize(13.8).TextColor(p.Tx).FillWidth().Padding(5, 5, 6, 5).Label("Agent 输入框").
					OnPaste(func(pastedText string) bool {
						return tryPasteClipboardImage(svc, s, pastedText)
					}).
					OnTextKey(func(k ui.TextKey) bool {
						curText := k.Text()
						// Shift+Tab cycles Agent Mode (Ask -> Plan -> Auto -> Read-only), just like Claude Code & Codex!
						if k.Key == ui.KeyTab && k.Mods == ui.Shift {
							s.CycleAgentMode()
							return true
						}
						// Evaluate live trigger against k.Text() so fast typing (/plan<Enter>) never uses stale text
						liveOpen := detectSuggestTrigger(curText)
						if curText == s.SuggestDismissedText {
							liveOpen = ""
						}
						if liveOpen != "" {
							s.SuggestOpen = liveOpen
							items := buildSuggestionsForText(s, liveOpen, curText)
							switch k.Key {
							case ui.KeyEscape:
								s.SuggestOpen = ""
								s.SuggestDismissedText = curText
								return true
							case ui.KeyDown:
								if len(items) > 0 {
									s.SuggestIdx = (s.SuggestIdx + 1) % len(items)
								}
								return true
							case ui.KeyUp:
								if len(items) > 0 {
									s.SuggestIdx = (s.SuggestIdx - 1 + len(items)) % len(items)
								}
								return true
							case ui.KeyTab:
								if k.Mods == 0 && len(items) > 0 {
									idx := s.SuggestIdx
									if idx < 0 || idx >= len(items) {
										idx = 0
									}
									s.DraftText = curText
									applySuggestion(s, items[idx], true)
									k.SetText(s.DraftText)
									return true
								}
							case ui.KeyEnter:
								if k.Mods == 0 && len(items) > 0 {
									idx := s.SuggestIdx
									if idx < 0 || idx >= len(items) {
										idx = 0
									}
									s.DraftText = curText
									applySuggestion(s, items[idx], false)
									k.SetText(s.DraftText)
									return true
								}
							}
						}
						if k.Key == ui.KeyEnter && (k.Mods == ui.Cmd || k.Mods == ui.Ctrl) {
							s.DraftText = curText
							s.SubmitComposerImmediate(curText)
							k.SetText(s.DraftText)
							s.SuggestOpen = ""
							s.SuggestDismissedText = ""
							c.Invalidate()
							return true
						}
						if k.Key == ui.KeyEnter && k.Mods == 0 {
							s.DraftText = curText
							s.SubmitComposer(curText)
							k.SetText(s.DraftText)
							s.SuggestOpen = ""
							s.SuggestDismissedText = ""
							c.Invalidate()
							return true
						}
						return false
					})

				// Highlight leading /command token inline inside the textarea (Codex / Claude Desktop style)
				if strings.HasPrefix(s.DraftText, "/") {
					endByte := len(s.DraftText)
					if sp := strings.IndexAny(s.DraftText, " \t\n"); sp >= 0 {
						endByte = sp
					}
					if endRunes := utf8.RuneCountInString(s.DraftText[:endByte]); endRunes > 0 {
						hlCol := p.Accent
						if strings.HasPrefix(strings.ToLower(s.DraftText), "/plan") {
							hlCol = p.Purple
						}
						ta.TextRanges(ui.TextRange{Start: 0, End: endRunes, Color: hlCol, Weight: 600})
					}
				}

				if ta.Changed() {
					prevOpen := s.SuggestOpen
					s.SuggestDismissedText = ""
					updateSuggestTrigger(s, s.DraftText)
					if !isNew && (s.SuggestOpen != prevOpen || s.SuggestOpen != "") {
						c.Invalidate()
					}
				}
				if s.ComposerFocus {
					ta.Focus()
					n := utf8.RuneCountInString(s.DraftText)
					ta.SetTextSelection(n, n)
					s.ComposerFocus = false
				}

				// Bottom Action Bar (.cmp-bar) — fully responsive, zero horizontal overflow even at 320px!
				c.Key("cmp-toolbar")
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(3).Children(func() {
					// Attach (+) — unified menu for local images, clipboard image paste, files & IDE context
					plusBtn := widgets.IconBtn(c, p, "plus", i18n.L("添加图片与上下文附件 (@ 文件 / # 资源)", "Attach images & context (@ files / # IDE)"), 26, p.Tx2, false)
					widgets.AttachTooltip(c, p, plusBtn, i18n.L("添加本地图片、文件或上下文（也支持 ⌘V 粘贴或拖拽）", "Attach images, files, or context (⌘V paste / drag-drop)"))
					if plusBtn.Clicked() {
						s.OpenAttachMenu()
					}

					// Separated Agent (CLI / Provider) selector pill + Model selector pill
					prov := s.ProviderByID(s.ActiveProv)
					modelLbl := s.ModelLabel(s.ActiveProv, s.ActiveModel)
					mPadX := float32(7)
					if compact {
						mPadX = 5
					}

					// 1) Agent / CLI Selector Pill -> opens ModalAgentMenu
					agentName := i18n.L("选择 Agent", "Agent")
					if prov != nil {
						agentName = prov.Name
					}
					aBtn := ui.ButtonBase(c).Height(26).Padding(0, mPadX).Radius(7).
						Shrink(1).MinWidth(44).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(i18n.L("选择 Agent", "Select Agent"))
					if aBtn.Hovered() {
						aBtn.Background(p.BgHover)
					}
					aBtn.Children(func() {
						if prov != nil {
							widgets.PvDot(c, prov.Letter, prov.Color, 15)
						} else {
							widgets.Icon(c, "bot", 13, p.Tx2)
						}
						if !ultraCompact {
							ui.Text(c, agentName).FontSize(12).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").MaxWidth(110).Shrink(1).MinWidth(0)
						}
						widgets.Icon(c, "chevron-down", 11.5, p.Tx3)
					})
					widgets.AttachTooltip(c, p, aBtn, i18n.L("切换 Agent CLI / 接入源：", "Switch Agent CLI / Provider: ")+agentName+i18n.L("（或输入 /agent）", " (or /agent)"))
					if aBtn.Clicked() {
						s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored = s.PointerX, s.PointerY, s.PointerValid
						s.Modal = state.ModalAgentMenu
					}

					// 2) Model Selector Pill (models belonging to active Agent) -> opens ModalModelMenu
					mBtn := ui.ButtonBase(c).Height(26).Padding(0, mPadX).Radius(7).
						Shrink(1).MinWidth(48).AlignItems(ui.Center).Gap(4).Cursor(ui.CursorPointer).Label(i18n.L("选择模型", "Select Model"))
					if mBtn.Hovered() {
						mBtn.Background(p.BgHover)
					}
					mBtn.Children(func() {
						widgets.Icon(c, "cpu", 12.5, p.Tx2)
						ui.Text(c, modelLbl).FontSize(12).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
						widgets.Icon(c, "chevron-down", 11.5, p.Tx3)
					})
					widgets.AttachTooltip(c, p, mBtn, i18n.L("切换当前 Agent 的模型：", "Switch model for active Agent: ")+modelLbl+i18n.L("（或输入 /model）", " (or /model)"))
					if mBtn.Clicked() {
						s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored = s.PointerX, s.PointerY, s.PointerValid
						s.Modal = state.ModalModelMenu
					}

					// Effort pill
					ePadX := float32(7)
					if compact {
						ePadX = 5
					}
					eBtn := ui.ButtonBase(c).Height(26).Padding(0, ePadX).Radius(7).Shrink(0).
						AlignItems(ui.Center).Gap(4).Cursor(ui.CursorPointer).Label(i18n.L("推理强度", "Reasoning Effort"))
					if eBtn.Hovered() {
						eBtn.Background(p.BgHover)
					}
					eBtn.Children(func() {
						widgets.Icon(c, "brain", 13.5, p.Tx2)
						ui.Text(c, effortLabel(s.ActiveEffort)).FontSize(12).TextColor(p.Tx2).SingleLine()
					})
					widgets.AttachTooltip(c, p, eBtn, i18n.L("推理强度（或输入 /low /medium /high /max）", "Effort (or /low /medium /high /max)"))
					if eBtn.Clicked() {
						s.Modal = state.ModalEffortMenu
					}

					ui.Spacer(c)

					// Computer Use quick session toggle (monitor icon)
					cuGlobalOn := s.ComputerUse != nil && s.ComputerUse.Config().Enabled
					cuSessionOn := cuGlobalOn && s.ComputerUseSessionOn
					cuCol := p.Tx3
					if cuSessionOn {
						cuCol = p.Green
					}
					cuBtn := ui.ButtonBase(c).Size(26, 26).Radius(7).Center().Shrink(0).Cursor(ui.CursorPointer).
						Label(i18n.L("桌面操控 (Computer Use)", "Computer Use"))
					if cuSessionOn {
						cuBtn.Background(p.Green.Alpha(0.14))
					} else if cuBtn.Hovered() {
						cuBtn.Background(p.BgHover)
					}
					cuBtn.Children(func() {
						widgets.Icon(c, "monitor", 14, cuCol)
					})
					cuTip := i18n.L("桌面操控 (Computer Use)：未在设置中启用（点击前往配置）", "Computer Use: disabled in Settings (click to configure)")
					if cuSessionOn {
						cuTip = i18n.L("桌面操控 (Computer Use)：本会话已开启（点击暂停，操控期间按 Esc 急停）", "Computer Use: ON for this session (click to pause; press Esc to take over)")
					} else if cuGlobalOn {
						cuTip = i18n.L("桌面操控 (Computer Use)：本会话已暂停（点击开启）", "Computer Use: paused for this session (click to enable)")
					}
					widgets.AttachTooltip(c, p, cuBtn, cuTip)
					if cuBtn.Clicked() {
						if !cuGlobalOn {
							s.SettingsPage = "computeruse"
							s.Modal = state.ModalSettings
							s.ProbeComputerUsePermissionsAsync(false)
						} else {
							s.ComputerUseSessionOn = !s.ComputerUseSessionOn
							if s.ComputerUseSessionOn {
								s.Toast("ok", i18n.L("已为当前会话开启 Computer Use", "Computer Use enabled for this session"))
							} else {
								s.Toast("info", i18n.L("已为当前会话暂停 Computer Use", "Computer Use paused for this session"))
							}
						}
					}

					// Mode / Permission pill (reflects Plan Mode + Permission Mode; Shift+Tab or /plan /code /auto /ask)
					permIcon, permLabel, permCol := activeModePill(p, s, ultraCompact)
					pPadX := float32(7)
					if compact {
						pPadX = 5
					}
					pBtn := ui.ButtonBase(c).Height(26).Padding(0, pPadX).Radius(7).Shrink(0).
						AlignItems(ui.Center).Gap(4).Cursor(ui.CursorPointer).Label(i18n.L("权限模式", "Permission Mode"))
					if s.PlanMode || s.ActivePerm != policy.AskMode {
						pBtn.Background(permCol.Alpha(0.14))
					} else if pBtn.Hovered() {
						pBtn.Background(p.BgHover)
					}
					pBtn.Children(func() {
						widgets.Icon(c, permIcon, 13.5, permCol)
						ui.Text(c, permLabel).FontSize(12).FontWeight(500).TextColor(permCol).SingleLine()
						if !ultraCompact {
							widgets.Icon(c, "chevron-down", 12, p.Tx3)
						}
					})
					widgets.AttachTooltip(c, p, pBtn, i18n.L("切换模式（输入 /plan /code /auto /ask 或按 ⇧Tab）", "Switch mode (/plan /code /auto /ask or ⇧Tab)"))
					if pBtn.Clicked() {
						s.Modal = state.ModalPermMenu
					}

					// Voice Input (Dictation) + Hands-Free Voice Conversation buttons
					renderVoiceButtons(c, p, s)

					// Claude-style action buttons:
					// - While waiting for workflow user input: shows Stop + prominent Reply/Continue Send button!
					// - While busy: shows refined Stop button, AND when user types follow-up text also shows Queue Send button!
					// - While idle: shows clean circular Send button.
					hasDraft := strings.TrimSpace(s.DraftText) != "" || hasDraftImage(s.DraftCtx)
					if wfGate != nil {
						stopBg := p.Red.Alpha(0.16)
						stopBtn := ui.ButtonBase(c).Size(28, 28).Radius(14).Background(stopBg).Border(1, p.Red.Alpha(0.45)).
							Center().Margin(0, 0, 0, 2).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("取消工作流", "Cancel Workflow"))
						if stopBtn.Hovered() {
							stopBtn.Background(p.Red.Alpha(0.28))
						}
						stopBtn.Children(func() {
							widgets.Icon(c, "square", 11, p.Red)
						})
						widgets.AttachTooltip(c, p, stopBtn, i18n.L("取消当前工作流执行", "Cancel current workflow run"))
						if stopBtn.Clicked() {
							s.SubmitWorkflowGateReply(wfGate.RunID, wfGate.NodeID, "", false, false, true)
							c.Invalidate()
						}
						sendBg := p.Orange
						if !hasDraft {
							sendBg = p.Orange.Alpha(0.55)
						}
						replyBtn := ui.ButtonBase(c).Size(28, 28).Radius(14).Background(sendBg).
							Center().Margin(0, 0, 0, 2).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("发送并继续工作流", "Reply & Continue Workflow"))
						replyBtn.Children(func() {
							widgets.Icon(c, "arrow-up", 15, p.Bg)
						})
						widgets.AttachTooltip(c, p, replyBtn, i18n.L("发送输入并继续执行工作流 (Enter)", "Send reply and continue workflow (Enter)"))
						if replyBtn.Clicked() {
							s.SubmitComposer(s.DraftText)
							c.Invalidate()
						}
					} else if isBusy {
						stopBg := p.Red.Alpha(0.16)
						stopBtn := ui.ButtonBase(c).Size(28, 28).Radius(14).Background(stopBg).Border(1, p.Red.Alpha(0.45)).
							Center().Margin(0, 0, 0, 2).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("停止生成", "Stop Generation"))
						if stopBtn.Hovered() {
							stopBtn.Background(p.Red.Alpha(0.28))
						}
						stopBtn.Children(func() {
							widgets.Icon(c, "square", 11, p.Red)
						})
						widgets.AttachTooltip(c, p, stopBtn, i18n.L("停止当前 Agent 执行 (⌘.)", "Stop Agent generation (⌘.)"))
						if stopBtn.Clicked() {
							s.StopThread(activeTh.ID)
						}
						if hasDraft {
							qBtn := ui.ButtonBase(c).Size(28, 28).Radius(14).Background(p.Tx).
								Center().Margin(0, 0, 0, 2).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("排队发送", "Queue Message"))
							qBtn.Children(func() {
								widgets.Icon(c, "arrow-up", 15, p.Bg)
							})
							widgets.AttachTooltip(c, p, qBtn, i18n.L("加入待发送队列 (Enter) · 按 ⌘⏎ 立即打断并发送", "Queue message (Enter) · ⌘⏎ interrupt & send now"))
							if qBtn.Clicked() {
								s.SubmitComposer(s.DraftText)
								c.Invalidate()
							}
						}
					} else {
						sendBtn := ui.ButtonBase(c).Size(28, 28).Radius(14).Background(p.Tx).
							Center().Margin(0, 0, 0, 2).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("发送给 Agent", "Send to Agent"))
						sendBtn.Children(func() {
							widgets.Icon(c, "arrow-up", 15, p.Bg)
						})
						if sendBtn.Clicked() {
							s.SubmitComposer(s.DraftText)
							c.Invalidate()
						}
					}
				})
			})

			// On welcome screen (NewThreadView), render suggestion popup directly BELOW the composer card
			// so the input box never jumps vertically when typing `/`!
			if isNew {
				renderSuggestBar(c, p, s, cardInnerW, true)
			}

			// Composer Footer (.cmp-foot): Adaptive Env segmented + Git Branch & Quick Actions (Git repos only) + Context Meter
			hasGit, branch, curAhead, curBehind := s.ActiveGitState()
			if !hasGit {
				if s.ActiveEnv != "local" {
					s.ActiveEnv = "local"
				}
			} else if s.ActiveEnv != "local" && s.ActiveEnv != "worktree" {
				s.ActiveEnv = "local"
			}
			showContextMeter := !isNew && s.ActiveThread() != nil
			if hasGit || showContextMeter {
				c.Key("cmp-footer")
				footRow := ui.Row(c).FillWidth().Margin(7, 0, 0, 0).Padding(0, 2).Gap(6).AlignItems(ui.Center)
				if ultraCompact {
					footRow.Wrap()
				}
				footRow.Children(func() {
					if hasGit {
						s.ActiveEnv = widgets.Segmented(c, p, s.ActiveEnv, 22, []widgets.SegItem{
							{ID: "local", Icon: "laptop", Label: i18n.L("本地", "Local")},
							{ID: "worktree", Icon: "git-fork", Label: "Worktree"},
						}, false)

						proj := s.ActiveProject()
						multiRepo := proj != nil && len(proj.GitRepos) > 1
						var activeRepo *state.GitRepoInfo
						if multiRepo {
							for i := range proj.GitRepos {
								if proj.GitRepos[i].RelPath == s.ActiveGitRepo {
									activeRepo = &proj.GitRepos[i]
									break
								}
							}
							if activeRepo == nil {
								activeRepo = &proj.GitRepos[0]
							}
						}

						bw := ui.ButtonBase(c).Height(22).MaxWidth(240).Padding(0, 6).Radius(6).
							AlignItems(ui.Center).Gap(4).Shrink(1).MinWidth(0).Cursor(ui.CursorPointer).Label(i18n.L("Git 分支", "Git Branches"))
						if bw.Hovered() {
							bw.Background(p.BgHover)
						}
						bw.Children(func() {
							if multiRepo && activeRepo != nil {
								ui.Box(c).Size(7, 7).Radius(2).Background(ui.Hex(activeRepo.Color)).Shrink(0)
								ui.Text(c, activeRepo.Name+":"+activeRepo.Branch).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
								widgets.Tag(c, p, fmt.Sprintf("+%d", len(proj.GitRepos)-1), p.Accent, p.AccentLine, p.AccentSoft)
							} else {
								brLabel := branch
								if isNew && !compact && s.ActiveEnv == "worktree" {
									brLabel = i18n.L("新 Worktree ← ", "New Worktree ← ") + branch
								}
								widgets.Icon(c, "git-branch", 12.5, p.Tx3)
								ui.Text(c, brLabel).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
								if curBehind > 0 {
									ui.Text(c, fmt.Sprintf("↓%d", curBehind)).Font("monospace").FontSize(10.5).TextColor(p.Accent).SingleLine().Shrink(0)
								}
								if curAhead > 0 {
									ui.Text(c, fmt.Sprintf("↑%d", curAhead)).Font("monospace").FontSize(10.5).TextColor(p.Green).SingleLine().Shrink(0)
								}
							}
							widgets.Icon(c, "chevron-down", 11.5, p.Tx3)
						})
						if multiRepo {
							var tipParts []string
							for _, rp := range proj.GitRepos {
								tipParts = append(tipParts, rp.Name+" ("+rp.Branch+")")
							}
							widgets.AttachTooltip(c, p, bw, i18n.L("多仓库 Git：", "Multi-Repo Git: ")+strings.Join(tipParts, " · "))
						} else {
							widgets.AttachTooltip(c, p, bw, i18n.L("切换或管理 Git 分支 (⌃V)", "Switch or manage Git branches (⌃V)"))
						}
						if bw.Clicked() {
							s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored = s.PointerX, s.PointerY, s.PointerValid
							s.BranchSubTarget = ""
							s.Modal = state.ModalBranchPopup
						}

						// Quick Git Actions: Update (⌘T), Commit (⌘K), Push (⌘⇧K)
						if !compact {
							if widgets.IconBtn(c, p, "arrow-down-to-line", i18n.L("更新项目 (⌘T)", "Update Project (⌘T)"), 22, p.Tx3, s.Modal == state.ModalGitUpdate).Clicked() {
								s.GitUpdateRebase = fmt.Sprint(s.Settings.Get("git.update")) == "rebase"
								s.Modal = state.ModalGitUpdate
							}
							if s.Layout.IsToolEnabled(dock.ToolChanges) {
								if widgets.IconBtn(c, p, "git-commit-horizontal", i18n.L("提交 (⌘K)", "Commit (⌘K)"), 22, p.Tx3, false).Clicked() {
									s.ActivateTool(dock.ToolChanges, false)
								}
							}
							if widgets.IconBtn(c, p, "arrow-up-from-line", i18n.L("推送 (⌘⇧K)", "Push (⌘⇧K)"), 22, p.Tx3, s.Modal == state.ModalGitPush).Clicked() {
								s.OpenGitPushDialog()
							}
						}
					}

					if !ultraCompact || !hasGit {
						ui.Spacer(c)
					}

					if showContextMeter {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
							ui.Box(c).Size(36, 4).Radius(2).Background(p.Line2).Clip().Children(func() {
								ui.Box(c).Size(13.6, 4).Background(p.Tx3)
							})
							ui.Text(c, "38%").FontSize(11).TextColor(p.Tx3).SingleLine()
						})
					}
				})
			}
		})
	})
}

type suggestEntry struct {
	icon      string
	iconCol   func(p theme.Palette) ui.Color
	title     string
	aliases   string // extra searchable keywords (zh/en)
	desc      string
	badge     string
	active    bool // highlights currently active mode/env/effort/model
	isCmd     bool
	openMod   state.ModalKind
	openAuto  bool
	onApply   func(s *state.AppState) // instant action on Enter / click (e.g. switch mode/env/effort/model)
	tabInsert string                  // optional text to insert on Tab (defaults to title + " ")
	ref       *agent.ContextRef
}

// detectSuggestTrigger returns the active suggestion mode for raw draft text:
// - "/" for top-level slash commands & mode switching
// - "/mode", "/model", "/effort", "/env" for inline sub-menus as soon as user types `/mode `, `/model `, etc.
// - "@" for file mentions
// - "#" for IDE resources
func detectSuggestTrigger(t string) string {
	if strings.HasPrefix(t, "/") {
		low := strings.ToLower(t)
		switch {
		case strings.HasPrefix(low, "/mode "):
			return "/mode"
		case strings.HasPrefix(low, "/model "):
			return "/model"
		case strings.HasPrefix(low, "/effort "):
			return "/effort"
		case strings.HasPrefix(low, "/env "):
			return "/env"
		case !strings.ContainsAny(t, " \t\n"):
			return "/"
		default:
			return ""
		}
	}
	if idx := strings.LastIndexAny(t, "@#"); idx >= 0 && (idx == 0 || t[idx-1] == ' ' || t[idx-1] == '\n') && !strings.ContainsAny(t[idx:], " \t\n") {
		return string(t[idx])
	}
	return ""
}

func updateSuggestTrigger(s *state.AppState, text string) {
	prev := s.SuggestOpen
	next := detectSuggestTrigger(text)
	s.SuggestOpen = next
	if next != prev {
		s.SuggestIdx = 0
	}
}

func suggestQueryFor(open, t string) string {
	switch open {
	case "/":
		return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "/"))
	case "/mode", "/model", "/effort", "/env":
		if sp := strings.IndexByte(t, ' '); sp >= 0 {
			return strings.ToLower(strings.TrimSpace(t[sp+1:]))
		}
		return ""
	case "@", "#":
		if idx := strings.LastIndex(t, open); idx >= 0 {
			return strings.ToLower(strings.TrimSpace(t[idx+1:]))
		}
	}
	return ""
}

func buildSuggestions(s *state.AppState) []suggestEntry {
	return buildSuggestionsForText(s, s.SuggestOpen, s.DraftText)
}

func buildSuggestionsForText(s *state.AppState, open, text string) []suggestEntry {
	q := suggestQueryFor(open, text)
	var out []suggestEntry

	modeEntries := func() []suggestEntry {
		return []suggestEntry{
			{
				icon: "map", iconCol: func(p theme.Palette) ui.Color { return p.Purple },
				title: "/plan", aliases: "plan 规划 方案 模式 mode",
				desc: i18n.L("切换到规划模式：先制定计划确认后再改代码", "Switch to Plan mode: design plan before editing"),
				badge: i18n.L("模式", "Mode"), active: s.PlanMode, isCmd: true,
				onApply: func(st *state.AppState) { st.SetAgentMode("plan") },
			},
			{
				icon: "shield", iconCol: func(p theme.Palette) ui.Color { return p.Accent },
				title: "/code", aliases: "code default build 需批准 默认 代码 模式 mode",
				desc: i18n.L("切换到默认代码模式：编辑自动，命令/推送需批准", "Switch to Default Code mode (Ask before commands)"),
				badge: i18n.L("模式", "Mode"), active: !s.PlanMode && s.ActivePerm == policy.AskMode, isCmd: true,
				onApply: func(st *state.AppState) { st.SetAgentMode("code") },
			},
			{
				icon: "shield-check", iconCol: func(p theme.Palette) ui.Color { return p.Green },
				title: "/auto", aliases: "auto accept-edits 自动 自动编辑 模式 mode",
				desc: i18n.L("切换到自动编辑模式：Worktree 内自动批准执行", "Switch to Auto-edit mode"),
				badge: i18n.L("模式", "Mode"), active: !s.PlanMode && s.ActivePerm == policy.Auto, isCmd: true,
				onApply: func(st *state.AppState) { st.SetAgentMode("auto") },
			},
			{
				icon: "eye", iconCol: func(p theme.Palette) ui.Color { return p.Cyan },
				title: "/ask", aliases: "ask ro readonly 只读 问答 模式 mode",
				desc: i18n.L("切换到只读问答模式：仅阅读分析，不修改任何文件", "Switch to Read-only Ask mode (no file writes)"),
				badge: i18n.L("模式", "Mode"), active: !s.PlanMode && s.ActivePerm == policy.ReadOnly, isCmd: true,
				onApply: func(st *state.AppState) { st.SetAgentMode("ask") },
			},
			{
				icon: "shield-off", iconCol: func(p theme.Palette) ui.Color { return p.Red },
				title: "/full", aliases: "full full-auto yolo 完全访问 模式 mode",
				desc: i18n.L("切换到完全访问模式：本地操作免确认（生产写操作仍拦截）", "Switch to Full Access mode"),
				badge: i18n.L("模式", "Mode"), active: !s.PlanMode && s.ActivePerm == policy.FullAccess, isCmd: true,
				onApply: func(st *state.AppState) { st.SetAgentMode("full") },
			},
		}
	}

	envEntries := func() []suggestEntry {
		entries := []suggestEntry{
			{
				icon: "laptop", iconCol: func(p theme.Palette) ui.Color { return p.Tx2 },
				title: "/local", aliases: "local 本地 环境 env",
				desc: i18n.L("在当前本地工作区直接运行与修改", "Run directly in local workspace"),
				badge: i18n.L("环境", "Env"), active: s.ActiveEnv == "local", isCmd: true,
				onApply: func(st *state.AppState) { st.SetEnvByAlias("local") },
			},
		}
		if hasGit, _, _, _ := s.ActiveGitState(); hasGit {
			entries = append(entries, suggestEntry{
				icon: "git-fork", iconCol: func(p theme.Palette) ui.Color { return p.Accent },
				title: "/worktree", aliases: "worktree wt 分支 隔离 环境 env",
				desc: i18n.L("切换到独立 Git Worktree 隔离分支执行", "Run in an isolated Git Worktree"),
				badge: i18n.L("环境", "Env"), active: s.ActiveEnv == "worktree", isCmd: true,
				onApply: func(st *state.AppState) { st.SetEnvByAlias("worktree") },
			})
		}
		return entries
	}

	effortEntries := func() []suggestEntry {
		return []suggestEntry{
			{icon: "brain", iconCol: func(p theme.Palette) ui.Color { return p.Tx2 }, title: "/low", aliases: "low 低 推理 effort", desc: i18n.L("推理强度：低（最快，适合简单修改）", "Reasoning effort: Low (fastest)"), badge: i18n.L("推理", "Effort"), active: s.ActiveEffort == "低", isCmd: true, onApply: func(st *state.AppState) { st.SetEffortByAlias("low") }},
			{icon: "brain", iconCol: func(p theme.Palette) ui.Color { return p.Tx2 }, title: "/medium", aliases: "medium med 中 推理 effort", desc: i18n.L("推理强度：中（速度与质量均衡）", "Reasoning effort: Medium (balanced)"), badge: i18n.L("推理", "Effort"), active: s.ActiveEffort == "中", isCmd: true, onApply: func(st *state.AppState) { st.SetEffortByAlias("medium") }},
			{icon: "brain", iconCol: func(p theme.Palette) ui.Color { return p.Accent }, title: "/high", aliases: "high 高 推理 effort", desc: i18n.L("推理强度：高（默认，适合复杂功能与调试）", "Reasoning effort: High (default)"), badge: i18n.L("推理", "Effort"), active: s.ActiveEffort == "高", isCmd: true, onApply: func(st *state.AppState) { st.SetEffortByAlias("high") }},
			{icon: "brain", iconCol: func(p theme.Palette) ui.Color { return p.Purple }, title: "/max", aliases: "max xhigh 极高 推理 effort", desc: i18n.L("推理强度：极高（深度推理，适合架构级改动）", "Reasoning effort: Max (deepest)"), badge: i18n.L("推理", "Effort"), active: s.ActiveEffort == "极高", isCmd: true, onApply: func(st *state.AppState) { st.SetEffortByAlias("max") }},
		}
	}

	filterAppend := func(list []suggestEntry) {
		if q == "" {
			out = append(out, list...)
			return
		}
		var tExact, tPrefix, tAlias, tDesc []suggestEntry
		for _, item := range list {
			titleLow := strings.ToLower(strings.TrimPrefix(item.title, "/"))
			aliasLow := strings.ToLower(item.aliases)
			descLow := strings.ToLower(item.desc + " " + item.badge)
			switch {
			case titleLow == q:
				tExact = append(tExact, item)
			case strings.HasPrefix(titleLow, q):
				tPrefix = append(tPrefix, item)
			case strings.Contains(aliasLow, q):
				tAlias = append(tAlias, item)
			case strings.Contains(titleLow, q) || strings.Contains(descLow, q):
				tDesc = append(tDesc, item)
			}
		}
		out = append(out, tExact...)
		out = append(out, tPrefix...)
		out = append(out, tAlias...)
		out = append(out, tDesc...)
	}

	switch open {
	case "/mode":
		filterAppend(modeEntries())

	case "/env":
		filterAppend(envEntries())

	case "/effort":
		filterAppend(effortEntries())

	case "/model":
		for _, pv := range s.Providers {
			prov := pv
			for _, m := range prov.Models {
				mod := m
				hay := strings.ToLower(prov.ID + " " + prov.Name + " " + mod.ID + " " + mod.Label)
				if q != "" && !strings.Contains(hay, q) {
					continue
				}
				isCur := s.ActiveProv == prov.ID && s.ActiveModel == mod.ID
				out = append(out, suggestEntry{
					icon:    "cpu",
					iconCol: func(p theme.Palette) ui.Color { return ui.Hex(prov.Color) },
					title:   mod.Label,
					desc:    prov.Name + " · " + mod.ID,
					badge:   prov.Name,
					active:  isCur,
					isCmd:   true,
					onApply: func(st *state.AppState) {
						st.SelectAgentProvider(prov.ID)
						st.SelectModelForActiveAgent(mod.ID)
						st.Toast("ok", fmt.Sprintf(i18n.L("已切换模型：%s · %s", "Switched model: %s · %s"), prov.Name, mod.Label))
					},
				})
				if len(out) >= 12 {
					return out
				}
			}
		}

	case "/":
		var cmds []suggestEntry
		// 1. Codex / Claude Desktop Mode Switching Commands (top priority!)
		cmds = append(cmds, modeEntries()...)
		cmds = append(cmds,
			suggestEntry{
				icon: "sliders-horizontal", iconCol: func(p theme.Palette) ui.Color { return p.Accent },
				title: "/mode", aliases: "mode 切换模式 权限",
				desc: i18n.L("输入 /mode <plan|code|auto|ask|full> 切换模式", "Type /mode <plan|code|auto|ask|full>"),
				badge: i18n.L("模式", "Mode"), isCmd: true, tabInsert: "/mode ",
			},
			suggestEntry{
				icon: "bot", iconCol: func(p theme.Palette) ui.Color { return p.Accent },
				title: "/agent", aliases: "agent cli antigravity agy claude codex qwen",
				desc: i18n.L("输入 /agent <名称> 切换 Agent CLI 接入源", "Type /agent <name> to switch Agent CLI"),
				badge: "Agent", isCmd: true, tabInsert: "/agent ",
			},
			suggestEntry{
				icon: "cpu", iconCol: func(p theme.Palette) ui.Color { return p.Tx2 },
				title: "/model", aliases: "model 模型 claude codex antigravity agy",
				desc: i18n.L("输入 /model <名称> 快捷切换当前 Agent 的模型", "Type /model <name> to switch model"),
				badge: i18n.L("模型", "Model"), isCmd: true, tabInsert: "/model ",
			},
			suggestEntry{
				icon: "brain", iconCol: func(p theme.Palette) ui.Color { return p.Tx2 },
				title: "/effort", aliases: "effort 推理强度 low medium high max",
				desc: i18n.L("输入 /effort <low|medium|high|max> 切换推理强度", "Type /effort <low|medium|high|max>"),
				badge: i18n.L("推理", "Effort"), isCmd: true, tabInsert: "/effort ",
			},
		)
		// 2. Environment switches
		cmds = append(cmds, envEntries()...)
		// 3. Direct effort aliases when user searches them
		if q != "" {
			cmds = append(cmds, effortEntries()...)
		}
		// 4. Core Task & Tool Slash Commands
		cmds = append(cmds,
			suggestEntry{icon: "git-compare", iconCol: func(p theme.Palette) ui.Color { return p.Cyan }, title: "/review", aliases: "review 审查 diff", desc: i18n.L("审查当前分支未提交的改动并列出风险", "Review uncommitted branch changes"), badge: i18n.L("命令", "Cmd"), isCmd: true},
			suggestEntry{icon: "flask-conical", iconCol: func(p theme.Palette) ui.Color { return p.Green }, title: "/test", aliases: "test 测试 单测", desc: i18n.L("运行单元测试并自动修复失败用例", "Run tests and fix failures"), badge: i18n.L("命令", "Cmd"), isCmd: true},
			suggestEntry{icon: "git-commit-horizontal", iconCol: func(p theme.Palette) ui.Color { return p.Orange }, title: "/commit", aliases: "commit 提交 git", desc: i18n.L("根据暂存改动生成提交信息并提交", "Generate commit message and commit"), badge: "Git", isCmd: true},
			suggestEntry{icon: "workflow", iconCol: func(p theme.Palette) ui.Color { return p.Accent }, title: "/workflow", aliases: "workflow 工作流", desc: i18n.L("调用或运行可视化工作流流水线", "Launch a visual workflow pipeline"), badge: i18n.L("工作流", "Flow"), isCmd: true},
			suggestEntry{icon: "calendar-clock", iconCol: func(p theme.Palette) ui.Color { return p.Yellow }, title: "/schedule", aliases: "schedule 定时 cron", desc: i18n.L("设为定时自动化任务（支持联动工作流）", "Schedule as a recurring Cron automation"), badge: i18n.L("定时", "Cron"), isCmd: true, openAuto: true},
			suggestEntry{
				icon: "users", iconCol: func(p theme.Palette) ui.Color { return p.Purple },
				title: "/subagent", aliases: "subagent child agent explore plan review 子代理 分发",
				desc:      i18n.L("分发独立子代理：/subagent <explore|plan|general|review> <任务>", "Dispatch isolated subagent: /subagent <explore|plan|general|review> <task>"),
				badge:     i18n.L("子代理", "Subagent"), isCmd: true, tabInsert: "/subagent explore ",
			},
			suggestEntry{
				icon: "monitor", iconCol: func(p theme.Palette) ui.Color { return p.Green },
				title: "/computer", aliases: "computer use cu 桌面操控 截屏 screen",
				desc:   i18n.L("开启/暂停桌面操控 (Computer Use) 或打开权限设置", "Toggle Computer Use desktop control or open settings"),
				badge:  "macOS", active: s.IsComputerUseActiveForTurn(), isCmd: true,
				onApply: func(st *state.AppState) {
					if st.ComputerUse == nil || !st.ComputerUse.Config().Enabled {
						st.SettingsPage = "computeruse"
						st.Modal = state.ModalSettings
						st.ProbeComputerUsePermissionsAsync(false)
						return
					}
					st.ComputerUseSessionOn = !st.ComputerUseSessionOn
					if st.ComputerUseSessionOn {
						st.Toast("ok", i18n.L("已开启本会话 Computer Use", "Computer Use enabled"))
					} else {
						st.Toast("info", i18n.L("已暂停本会话 Computer Use", "Computer Use paused"))
					}
				},
			},
			suggestEntry{
				icon: "square-pen", iconCol: func(p theme.Palette) ui.Color { return p.Tx2 },
				title: "/new", aliases: "new clear 清空 新建线程",
				desc: i18n.L("新建空白对话线程 (⌘N)", "Start a fresh new thread (⌘N)"),
				badge: i18n.L("会话", "Chat"), isCmd: true,
				onApply: func(st *state.AppState) {
					st.View = "newthread"
					st.ThreadID = ""
					st.DraftCtx = nil
					st.Toast("ok", i18n.L("已开启新对话线程", "Started a new thread"))
				},
			},
			suggestEntry{
				icon: "minimize-2", iconCol: func(p theme.Palette) ui.Color { return p.Tx2 },
				title: "/compact", aliases: "compact 压缩 上下文",
				desc: i18n.L("压缩当前线程上下文以释放 Token 窗口", "Compact thread context window"),
				badge: i18n.L("会话", "Chat"), isCmd: true,
				onApply: func(st *state.AppState) {
					st.Toast("ok", i18n.L("已压缩当前线程上下文缓存", "Compacted thread context"))
				},
			},
		)
		// 5. Enabled Agent Skills
		for _, sk := range s.Skills {
			if !sk.Enabled {
				continue
			}
			skill := sk
			cmds = append(cmds, suggestEntry{
				icon:    "sparkles",
				iconCol: func(p theme.Palette) ui.Color { return p.Accent },
				title:   "/" + skill.Name,
				aliases: skill.Name + " skill 技能",
				desc:    skill.Desc,
				badge:   i18n.L("技能", "Skill"),
				isCmd:   true,
			})
		}
		filterAppend(cmds)

	case "@":
		if proj := s.ActiveProject(); proj != nil {
			seen := map[string]bool{}
			var paths []string
			if ws := s.ActiveWorkspace(); ws != nil && ws.IDE != nil {
				for _, f := range ws.IDE.OpenFiles {
					if !seen[f] {
						seen[f] = true
						paths = append(paths, f)
					}
				}
			}
			var rest []string
			for fp := range proj.Files {
				if !seen[fp] {
					seen[fp] = true
					rest = append(rest, fp)
				}
			}
			sort.Strings(rest)
			paths = append(paths, rest...)
			for _, fp := range paths {
				if q != "" && !strings.Contains(strings.ToLower(fp), q) {
					continue
				}
				pCopy := fp
				ext := filepath.Ext(pCopy)
				dir := filepath.Dir(pCopy)
				if dir == "." {
					dir = ""
				}
				ref := agent.ContextRef{Kind: "file", Label: pCopy}
				out = append(out, suggestEntry{
					icon:    "file-code",
					iconCol: func(p theme.Palette) ui.Color { return p.FileIconColor(ext) },
					title:   filepath.Base(pCopy),
					desc:    dir,
					badge:   i18n.L("文件", "File"),
					ref:     &ref,
				})
				if len(out) >= 8 {
					break
				}
			}
		}

	case "#":
		var refs []struct {
			ref   agent.ContextRef
			desc  string
			badge string
		}
		if s.Layout.IsToolEnabled(dock.ToolDatabase) {
			for _, ds := range s.DBSources {
				refs = append(refs, struct {
					ref   agent.ContextRef
					desc  string
					badge string
				}{agent.ContextRef{Kind: "db", Label: ds.Name}, ds.Host + " / " + ds.Database, i18n.L("数据库", "DB")})
			}
		}
		if s.Layout.IsToolEnabled(dock.ToolSSH) {
			for _, h := range s.SSHHosts {
				refs = append(refs, struct {
					ref   agent.ContextRef
					desc  string
					badge string
				}{agent.ContextRef{Kind: "ssh", Label: h.Name}, h.User + "@" + h.Addr, "SSH"})
			}
		}
		for _, wf := range s.Workflows {
			refs = append(refs, struct {
				ref   agent.ContextRef
				desc  string
				badge string
			}{agent.ContextRef{Kind: "wf", Label: wf.Name}, fmt.Sprintf("%d 个节点", len(wf.Nodes)), i18n.L("工作流", "Flow")})
		}
		if s.Layout.IsToolEnabled(dock.ToolHTTP) {
			for _, hp := range s.HTTPFiles {
				refs = append(refs, struct {
					ref   agent.ContextRef
					desc  string
					badge string
				}{agent.ContextRef{Kind: "http", Label: hp}, i18n.L("HTTP 请求集合", "HTTP File"), "HTTP"})
			}
		}
		if s.Layout.IsToolEnabled(dock.ToolDebug) {
			for _, bp := range s.BreakpointsForProject(s.ProjectID) {
				refs = append(refs, struct {
					ref   agent.ContextRef
					desc  string
					badge string
				}{agent.ContextRef{Kind: "bp", Label: fmt.Sprintf("%s:%d", filepath.Base(bp.File), bp.Line)}, bp.File, i18n.L("断点", "BP")})
			}
		}
		if s.Layout.IsToolEnabled(dock.ToolChanges) {
			if diffs := s.WorkspaceDiffs(); len(diffs) > 0 {
				refs = append(refs, struct {
					ref   agent.ContextRef
					desc  string
					badge string
				}{agent.ContextRef{Kind: "git", Label: fmt.Sprintf(i18n.L("当前分支变更 (%d 个文件)", "Current Changes (%d files)"), len(diffs))}, i18n.L("附加未提交差异上下文", "Attach uncommitted diff context"), "Git"})
			}
		}
		if s.Layout.IsToolEnabled(dock.ToolTerminal) {
			refs = append(refs, struct {
				ref   agent.ContextRef
				desc  string
				badge string
			}{agent.ContextRef{Kind: "term", Label: i18n.L("终端输出（最近 50 行）", "Terminal Output (last 50 lines)")}, i18n.L("附加当前终端日志", "Attach active terminal output"), i18n.L("终端", "Term")})
		}

		for _, it := range refs {
			if q != "" && !strings.Contains(strings.ToLower(it.ref.Label+" "+it.desc+" "+it.badge), q) {
				continue
			}
			rCopy := it.ref
			kind := rCopy.Kind
			out = append(out, suggestEntry{
				icon:    ctxIcon(kind),
				iconCol: func(p theme.Palette) ui.Color { return p.CtxChipColor(kind) },
				title:   rCopy.Label,
				desc:    it.desc,
				badge:   it.badge,
				ref:     &rCopy,
			})
			if len(out) >= 8 {
				break
			}
		}
	}
	return out
}

// applySuggestion executes or completes a suggestion item.
// When fromTab is true, mode/command entries autocomplete into DraftText (`"/plan "`) so the user can keep typing arguments;
// when fromTab is false (Enter or Click), instant mode/model/env switches execute immediately and refocus the composer!
func applySuggestion(s *state.AppState, item suggestEntry, fromTab bool) {
	s.SuggestDismissedText = ""
	if item.tabInsert != "" {
		s.DraftText = item.tabInsert
		updateSuggestTrigger(s, s.DraftText)
		s.SuggestIdx = 0
		s.ComposerFocus = true
		return
	}
	if !fromTab && item.onApply != nil {
		item.onApply(s)
		s.DraftText = ""
		s.SuggestOpen = ""
		s.SuggestIdx = 0
		s.ComposerFocus = true
		return
	}
	if !fromTab && item.openAuto {
		s.DraftText = ""
		s.SuggestOpen = ""
		s.SuggestIdx = 0
		s.OpenNewAutomationModal("")
		return
	}
	if !fromTab && item.openMod != state.ModalNone {
		s.DraftText = ""
		s.SuggestOpen = ""
		s.SuggestIdx = 0
		s.Modal = item.openMod
		return
	}
	if item.isCmd {
		s.DraftText = item.title + " "
		updateSuggestTrigger(s, s.DraftText)
		s.SuggestIdx = 0
		s.ComposerFocus = true
		return
	}
	if item.ref != nil {
		s.AddContext(*item.ref)
		if idx := strings.LastIndex(s.DraftText, s.SuggestOpen); idx >= 0 {
			s.DraftText = s.DraftText[:idx]
		}
		s.SuggestOpen = ""
		s.SuggestIdx = 0
		s.ComposerFocus = true
	}
}

func renderSuggestBar(c *ui.Context, p theme.Palette, s *state.AppState, cardInnerW float32, below bool) {
	if s.SuggestOpen == "" {
		return
	}
	items := buildSuggestions(s)
	if s.SuggestIdx >= len(items) {
		s.SuggestIdx = 0
	}
	if s.SuggestIdx < 0 {
		s.SuggestIdx = 0
	}

	hdrTitle := i18n.L("命令与模式切换", "Commands & Mode Switch")
	hdrIcon := "slash"
	switch s.SuggestOpen {
	case "/mode":
		hdrTitle = i18n.L("切换交互模式 (/mode)", "Switch Interaction Mode (/mode)")
		hdrIcon = "sliders-horizontal"
	case "/model":
		hdrTitle = i18n.L("切换模型 (/model)", "Switch Model (/model)")
		hdrIcon = "cpu"
	case "/effort":
		hdrTitle = i18n.L("切换推理强度 (/effort)", "Switch Effort (/effort)")
		hdrIcon = "brain"
	case "/env":
		hdrTitle = i18n.L("切换执行环境 (/env)", "Switch Environment (/env)")
		hdrIcon = "laptop"
	case "@":
		hdrTitle = i18n.L("引用文件与符号", "Mention Files & Symbols")
		hdrIcon = "at-sign"
	case "#":
		hdrTitle = i18n.L("引用 IDE 资源", "Reference IDE Resources")
		hdrIcon = "hash"
	}

	compact := cardInnerW > 0 && cardInnerW < 460
	mt, mb := float32(0), float32(8)
	if below {
		mt, mb = 6, 0
	}

	if below {
		c.Key("cmp-suggest-bottom")
	} else {
		c.Key("cmp-suggest-top")
	}
	ui.Column(c).FillWidth().Margin(mt, 0, mb, 0).Radius(12).
		Background(p.BgMenu).Border(1, p.Line2).Shadow(0, 10, 28, 0, p.Shadow2).Clip().Children(func() {
		// Crisp Header Bar with responsive keyboard hints
		ui.Row(c).FillWidth().Height(28).Padding(0, 8, 0, 10).Background(p.BgSoft).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			widgets.Icon(c, hdrIcon, 12.5, p.Accent)
			ui.Text(c, hdrTitle).FontSize(11.5).FontWeight(600).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if compact {
				ui.Text(c, "↑↓ · ⏎ · Esc").FontSize(10).TextColor(p.Tx3).SingleLine().Shrink(0)
			} else {
				ui.Text(c, i18n.L("↑↓ 选择 · Tab 补全 · ⏎ 执行 · Esc 关闭", "↑↓ Select · Tab Complete · ⏎ Run · Esc")).FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
			}
			if widgets.IconBtn(c, p, "x", i18n.L("关闭提示", "Close"), 20, p.Tx3, false).Clicked() {
				s.SuggestDismissedText = s.DraftText
				s.SuggestOpen = ""
				s.ComposerFocus = true
			}
		})

		// Left-aligned Scrollable List
		ui.Scroll(c).FillWidth().MaxHeight(260).Padding(5).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				if len(items) == 0 {
					ui.Row(c).FillWidth().Padding(10, 12).Justify(ui.Start).AlignItems(ui.Center).Gap(8).Children(func() {
						widgets.Icon(c, "search-x", 14, p.Tx3)
						ui.Text(c, i18n.L("没有匹配的命令或候选项（按 Enter 直接发送）", "No matching commands (press Enter to send)")).FontSize(12).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					})
					return
				}
				for idx, it := range items {
					i := idx
					item := it
					sel := i == s.SuggestIdx
					c.Key(fmt.Sprintf("sug-%s-%d-%s", s.SuggestOpen, i, item.title))
					b := ui.ButtonBase(c).Height(31).FillWidth().Padding(0, 8).Radius(7).
						Justify(ui.Start).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(item.title)
					if sel {
						b.Background(p.BgActive).Border(1, p.Accent.Alpha(0.35))
					} else if b.Hovered() {
						b.Background(p.BgHover)
					}
					icCol := p.Accent
					if item.iconCol != nil {
						icCol = item.iconCol(p)
					}
					b.Children(func() {
						// Clean 20x20 icon badge
						ui.Box(c).Size(20, 20).Radius(5).Background(icCol.Alpha(0.14)).Center().Shrink(0).Children(func() {
							widgets.Icon(c, item.icon, 12.5, icCol)
						})
						if item.isCmd && s.SuggestOpen != "/model" {
							titleW := float32(90)
							if compact {
								titleW = 78
							}
							ui.Text(c, item.title).Font("monospace").FontSize(12).FontWeight(600).TextColor(p.Tx).Width(titleW).SingleLine().Ellipsis("…").Shrink(0)
						} else {
							ui.Text(c, item.title).Font("monospace").FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Shrink(0).MaxWidth(150)
						}
						if item.desc != "" {
							ui.Text(c, item.desc).FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						} else {
							ui.Spacer(c)
						}
						if item.active {
							widgets.Chip(c, p, "check", i18n.L("当前", "Active"), p.Green, p.Green.Alpha(0.16))
						} else if item.badge != "" && !compact {
							bg := p.BgHover
							fg := p.Tx3
							if sel {
								bg = p.AccentSoft
								fg = p.Accent
							}
							widgets.Chip(c, p, "", item.badge, fg, bg)
						}
					})
					if b.Clicked() {
						applySuggestion(s, item, false)
					}
				}
			})
		})
	})
}

func activeModePill(p theme.Palette, s *state.AppState, ultraCompact bool) (icon, label string, col ui.Color) {
	if s.PlanMode {
		if ultraCompact {
			return "map", i18n.L("规划", "Plan"), p.Purple
		}
		return "map", i18n.L("规划模式", "Plan"), p.Purple
	}
	switch s.ActivePerm {
	case policy.ReadOnly:
		return "eye", i18n.L("只读", "Read-only"), p.Cyan
	case policy.Auto:
		return "shield-check", i18n.L("自动", "Auto"), p.Green
	case policy.FullAccess:
		if ultraCompact {
			return "shield-off", i18n.L("全权", "Full"), p.Red
		}
		return "shield-off", i18n.L("完全访问", "Full"), p.Red
	default:
		return "shield", i18n.L("需批准", "Ask"), p.Tx2
	}
}

func activeModeBanner(p theme.Palette, s *state.AppState) (icon, label, desc string, col ui.Color) {
	if s.PlanMode {
		return "map", i18n.L("规划模式 (Plan)", "Plan Mode"), i18n.L("先制定执行计划，确认后再修改代码", "Plans before modifying files"), p.Purple
	}
	switch s.ActivePerm {
	case policy.Auto:
		return "shield-check", i18n.L("自动编辑 (Auto)", "Auto Edit"), i18n.L("自动批准代码改动与本地安全命令", "Auto-approves edits & safe commands"), p.Green
	case policy.ReadOnly:
		return "eye", i18n.L("只读问答 (Read-only)", "Read-only Ask"), i18n.L("仅读取分析，不会修改任何文件", "Read & analyze only, no file edits"), p.Cyan
	case policy.FullAccess:
		return "shield-off", i18n.L("完全访问 (Full Access)", "Full Access"), i18n.L("本地操作免确认（生产写操作仍需审批）", "Skips local prompts (prod writes gated)"), p.Red
	default:
		return "shield", i18n.L("需批准 (Ask)", "Ask Approval"), i18n.L("执行命令、网络与推送前先询问确认", "Asks before commands, network & push"), p.Yellow
	}
}

func renderContextChip(c *ui.Context, p theme.Palette, ref agent.ContextRef, onRemove func()) {
	ui.Row(c).Height(22).Padding(0, 4, 0, 6).Radius(6).Background(p.BgHover).Border(1, p.Line).
		AlignItems(ui.Center).Gap(4).MaxWidth(260).Shrink(0).Children(func() {
		widgets.Icon(c, ctxIcon(ref.Kind), 13, p.CtxChipColor(ref.Kind))
		ui.Text(c, ref.Label).FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		if onRemove != nil {
			x := ui.ButtonBase(c).Size(16, 16).Radius(4).Center().Cursor(ui.CursorPointer).Label("移除 " + ref.Label)
			if x.Hovered() {
				x.Background(p.BgActive)
			}
			x.Children(func() { widgets.Icon(c, "x", 11, p.Tx3) })
			if x.Clicked() {
				onRemove()
			}
		}
	})
}

func ctxIcon(kind string) string {
	switch kind {
	case "file":
		return "file-code"
	case "sel":
		return "text-cursor"
	case "db":
		return "database"
	case "ssh":
		return "server"
	case "http":
		return "globe"
	case "bp":
		return "circle-dot"
	case "dbg":
		return "bug"
	case "git":
		return "git-branch"
	case "term":
		return "square-terminal"
	case "wf":
		return "workflow"
	case "img":
		return "image"
	default:
		return "file-code"
	}
}

func effortLabel(e string) string {
	switch e {
	case "低":
		return i18n.L("低", "Low")
	case "中":
		return i18n.L("中", "Medium")
	case "极高":
		return i18n.L("极高", "Max")
	default:
		return i18n.L("高", "High")
	}
}

func permMeta(p theme.Palette, m policy.Mode) (icon, label string, col ui.Color) {
	switch m {
	case policy.ReadOnly:
		return "eye", i18n.L("只读", "Read-only"), p.Cyan
	case policy.Auto:
		return "shield-check", i18n.L("自动", "Auto"), p.Green
	case policy.FullAccess:
		return "shield-off", i18n.L("完全访问", "Full Access"), p.Red
	default:
		return "shield", i18n.L("需批准", "Ask"), p.Tx2
	}
}

func getCachedComputerBitmap(itemID string, pngBytes []byte) *ui.Bitmap {
	if len(pngBytes) == 0 {
		return nil
	}
	key := fmt.Sprintf("%s:%d:%x", itemID, len(pngBytes), pngBytes[0])
	cuBitmapMu.Lock()
	if bmp, ok := cuBitmapCache[key]; ok {
		cuBitmapMu.Unlock()
		return bmp
	}
	cuBitmapMu.Unlock()

	bmp, err := ui.DecodeBitmap(pngBytes)
	if err != nil {
		return nil
	}

	cuBitmapMu.Lock()
	defer cuBitmapMu.Unlock()
	if len(cuBitmapOrder) >= 32 {
		evict := cuBitmapOrder[0]
		cuBitmapOrder = cuBitmapOrder[1:]
		delete(cuBitmapCache, evict)
	}
	cuBitmapCache[key] = bmp
	cuBitmapOrder = append(cuBitmapOrder, key)
	return bmp
}

func fitAspect(srcW, srcH, maxW, maxH float32) (float32, float32) {
	if srcW <= 0 || srcH <= 0 {
		return maxW, maxH
	}
	scale := maxW / srcW
	if sH := maxH / srcH; sH < scale {
		scale = sH
	}
	if scale > 1 {
		scale = 1
	}
	w := srcW * scale
	h := srcH * scale
	if w < 120 {
		w = 120
	}
	if h < 72 {
		h = 72
	}
	return w, h
}

// renderActiveStepDots renders a crisp 2×2 pulsing dot matrix matching the active step indicator
// in Antigravity/Claude step-progress checklists.
func renderActiveStepDots(c *ui.Context, p theme.Palette, animated bool) {
	phase := 0
	if animated {
		phase = int(time.Now().UnixMilli()/420) % 4
	}
	alphas := [4]float32{0.95, 0.45, 0.45, 0.95}
	if animated {
		for i := 0; i < 4; i++ {
			if i == phase {
				alphas[i] = 1.0
			} else if (i+1)%4 == phase {
				alphas[i] = 0.65
			} else {
				alphas[i] = 0.28
			}
		}
	}
	ui.Column(c).Size(14, 14).Center().Gap(2.5).Shrink(0).Children(func() {
		ui.Row(c).Gap(2.5).Children(func() {
			ui.Box(c).Size(3.2, 3.2).Radius(1.6).Background(p.Accent.Alpha(alphas[0]))
			ui.Box(c).Size(3.2, 3.2).Radius(1.6).Background(p.Accent.Alpha(alphas[1]))
		})
		ui.Row(c).Gap(2.5).Children(func() {
			ui.Box(c).Size(3.2, 3.2).Radius(1.6).Background(p.Accent.Alpha(alphas[3]))
			ui.Box(c).Size(3.2, 3.2).Radius(1.6).Background(p.Accent.Alpha(alphas[2]))
		})
	})
}

func hasDraftImage(refs []agent.ContextRef) bool {
	for _, ref := range refs {
		if ref.Kind == "img" {
			return true
		}
	}
	return false
}

func isTimelineStepBlock(blk *state.MessageBlock) bool {
	if blk == nil {
		return false
	}
	switch blk.Kind {
	case "explore", "cmd", "edit":
		return true
	case "approval":
		return blk.ApprovalState == "approved" || blk.ApprovalState == "denied"
	}
	return false
}

// renderTimelineStepGroup renders a contiguous slice of operation/tool steps (explore, cmd, edit,
// resolved approval) as a quiet collapsible disclosure row (collapsed by default) that expands into
// a vertical timeline rail on click.
func renderTimelineStepGroup(c *ui.Context, p theme.Palette, s *state.AppState, th *state.Thread, msg *state.ThreadMessage, start, end int, mdOptions *markdown.Options, isRunningMsg bool) {
	total := end - start
	if total <= 0 {
		return
	}
	var exploreCnt, cmdCnt, editCnt, approvalCnt int
	var totalDur float64
	var hasActiveStep bool
	var runningLabel, singleLabel string
	var editNames []string
	seenEdit := map[string]bool{}

	for j := start; j < end; j++ {
		blk := &msg.Blocks[j]
		if isRunningMsg && !blk.Completed {
			hasActiveStep = true
		}
		if blk.DurationSec > 0 {
			totalDur += blk.DurationSec
		}
		lbl := strings.TrimSpace(blk.Title)
		switch blk.Kind {
		case "explore":
			exploreCnt++
			if lbl == "" {
				lbl = i18n.L("查看文件", "Read files")
			}
		case "cmd":
			cmdCnt++
			if lbl == "" {
				lbl = i18n.L("运行命令", "Run command")
			}
		case "edit":
			editCnt++
			name := filepath.Base(strings.TrimSpace(blk.Path))
			if name == "" || name == "." {
				name = strings.TrimSpace(blk.Path)
			}
			if name != "" && !seenEdit[name] {
				seenEdit[name] = true
				editNames = append(editNames, name)
			}
			if name != "" {
				lbl = i18n.L("修改 ", "Edit ") + name
			} else {
				lbl = i18n.L("修改文件", "Edit file")
			}
		case "approval":
			approvalCnt++
			if lbl == "" {
				lbl = i18n.L("工具审批", "Tool approval")
			}
		}
		if total == 1 {
			singleLabel = lbl
		}
		if isRunningMsg && !blk.Completed && lbl != "" {
			runningLabel = lbl
		}
	}

	var summary string
	if hasActiveStep {
		if runningLabel != "" {
			if total == 1 {
				summary = fmt.Sprintf(i18n.L("正在执行：%s", "Running: %s"), runningLabel)
			} else {
				summary = fmt.Sprintf(i18n.L("正在执行操作（第 %d 步）：%s", "Running step %d: %s"), total, runningLabel)
			}
		} else {
			summary = fmt.Sprintf(i18n.L("正在执行 %d 项操作…", "Running %d steps…"), total)
		}
	} else {
		var parts []string
		if exploreCnt > 0 {
			parts = append(parts, fmt.Sprintf(i18n.L("查看 %d 项", "read %d"), exploreCnt))
		}
		if cmdCnt > 0 {
			parts = append(parts, fmt.Sprintf(i18n.L("运行 %d 条命令", "ran %d cmds"), cmdCnt))
		}
		if editCnt > 0 {
			if len(editNames) == 1 {
				parts = append(parts, fmt.Sprintf(i18n.L("修改 %s", "edited %s"), editNames[0]))
			} else {
				parts = append(parts, fmt.Sprintf(i18n.L("修改 %d 个文件", "edited %d files"), editCnt))
			}
		}
		if approvalCnt > 0 {
			parts = append(parts, fmt.Sprintf(i18n.L("审批 %d 项", "%d approvals"), approvalCnt))
		}
		if total == 1 && singleLabel != "" {
			summary = fmt.Sprintf(i18n.L("已执行 1 项操作 · %s", "1 step · %s"), singleLabel)
		} else if len(parts) > 0 {
			summary = fmt.Sprintf(i18n.L("已执行 %d 项操作 · %s", "%d steps · %s"), total, strings.Join(parts, i18n.L("、", ", ")))
		} else {
			summary = fmt.Sprintf(i18n.L("已执行 %d 项操作", "%d steps"), total)
		}
	}

	ic := "layers"
	switch {
	case cmdCnt > 0 && exploreCnt == 0 && editCnt == 0 && approvalCnt == 0:
		ic = "square-terminal"
	case exploreCnt > 0 && cmdCnt == 0 && editCnt == 0 && approvalCnt == 0:
		ic = "search"
	case editCnt > 0 && cmdCnt == 0 && exploreCnt == 0 && approvalCnt == 0:
		ic = "pencil"
	}

	isExpanded := msg.GroupExpanded != nil && msg.GroupExpanded[start]
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		hdr := ui.ButtonBase(c).Padding(3, 8, 3, 4).Radius(7).AlignItems(ui.Center).Gap(6).
			Cursor(ui.CursorPointer).AlignSelf(ui.Start).MaxWidthPercent(100).Label(summary)
		if hdr.Hovered() {
			hdr.Background(p.BgHover)
		}
		hdr.Children(func() {
			if hasActiveStep {
				renderClaudeSpark(c, p, true, 12.5)
			} else {
				widgets.Icon(c, ic, 12.5, p.Tx3)
			}
			ui.Text(c, summary).FontSize(12.2).FontWeight(500).TextColor(p.Tx3).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			if !hasActiveStep && totalDur >= 0.1 {
				ui.Text(c, fmt.Sprintf("%.1fs", totalDur)).Font("monospace").FontSize(10.5).TextColor(p.Tx3.Alpha(0.8)).SingleLine().Shrink(0)
			}
			chev := "chevron-right"
			if isExpanded {
				chev = "chevron-down"
			}
			widgets.Icon(c, chev, 12.5, p.Tx3)
		})
		if hdr.Clicked() {
			if msg.GroupExpanded == nil {
				msg.GroupExpanded = make(map[int]bool)
			}
			msg.GroupExpanded[start] = !isExpanded
			c.Invalidate()
		}

		if isExpanded {
			railCol := p.Line2
			if hasActiveStep {
				railCol = claudeSparkColor(p).Alpha(0.65)
			}
			ui.Column(c).FillWidth().Margin(1, 0, 2, 9).Padding(2, 0, 2, 10).
				BorderWidth(0, 0, 0, 2).BorderColor(railCol).Gap(2).Children(func() {
				for j := start; j < end; j++ {
					blk := &msg.Blocks[j]
					c.Key(fmt.Sprintf("blk-%s-%d", msg.ID, j))
					renderBlock(c, p, s, th, blk, mdOptions, isRunningMsg, false)
				}
			})
		}
	})
}

// renderClaudeSpark renders Claude's signature warm terracotta breathing spark indicator while streaming.
func renderClaudeSpark(c *ui.Context, p theme.Palette, animated bool, size float32) {
	col := claudeSparkColor(p)
	alpha := float32(0.92)
	if animated {
		phases := [6]float32{0.42, 0.65, 0.92, 1.0, 0.78, 0.55}
		alpha = phases[int(time.Now().UnixMilli()/320)%len(phases)]
	}
	ui.Box(c).Size(size, size).Center().Shrink(0).Children(func() {
		widgets.Icon(c, "sparkles", size, col.Alpha(alpha))
	})
}

// renderQueuedPromptsTray renders the Claude-style pending follow-up queue stacked seamlessly above the Composer.
func renderQueuedPromptsTray(c *ui.Context, p theme.Palette, s *state.AppState, th *state.Thread, compact bool) {
	if th == nil || len(th.QueuedPrompts) == 0 {
		return
	}
	isBusy := s.IsThreadBusy(th)
	c.Key("cmp-queue-tray")
	ui.Column(c).FillWidth().Margin(0, 0, 8, 0).Radius(12).
		Background(p.BgSoft).Border(1, p.Line2).Clip().Children(func() {
		// Queue header bar
		ui.Row(c).Height(26).FillWidth().Padding(0, 10).Background(p.BgElev.Alpha(0.55)).
			AlignItems(ui.Center).Gap(6).Children(func() {
			if isBusy {
				renderClaudeSpark(c, p, true, 12)
			} else {
				widgets.Icon(c, "clock", 12, p.Tx3)
			}
			ui.Text(c, fmt.Sprintf(i18n.L("待发送队列 (%d)", "Queued (%d)"), len(th.QueuedPrompts))).
				FontSize(11.2).FontWeight(600).TextColor(p.Tx2).SingleLine().Shrink(0)
			ui.Spacer(c)
			if !compact {
				hint := i18n.L("当前回复完成后自动发送", "Auto-sends when current reply completes")
				if !isBusy {
					hint = i18n.L("已暂停 · 点击立即发送或编辑", "Paused · click Send or Edit")
				}
				ui.Text(c, hint).FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
			}
		})

		// Queued items list
		for idx, item := range th.QueuedPrompts {
			qp := item
			c.Key("qp-" + qp.ID)
			ui.Row(c).FillWidth().Padding(6, 8, 6, 10).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).
				AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, fmt.Sprintf("%d.", idx+1)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
				preview := strings.ReplaceAll(strings.TrimSpace(qp.Text), "\n", " ")
				if preview == "" {
					preview = i18n.L("（附件消息）", "(Attachment message)")
				}
				ui.Text(c, preview).FontSize(12.2).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if len(qp.Contexts) > 0 {
					widgets.Tag(c, p, fmt.Sprintf(i18n.L("%d 附件", "%d ctx"), len(qp.Contexts)), p.Tx2, p.Line2, p.BgHover)
				}

				sendNowBtn := ui.ButtonBase(c).Height(21).Padding(0, 7).Radius(6).
					Background(p.AccentSoft).Border(1, p.AccentLine.Alpha(0.7)).
					AlignItems(ui.Center).Gap(4).Shrink(0).Cursor(ui.CursorPointer).
					Label(i18n.L("立即发送排队消息", "Send queued message now"))
				if sendNowBtn.Hovered() {
					sendNowBtn.Background(p.Accent.Alpha(0.24))
				}
				sendNowBtn.Children(func() {
					widgets.Icon(c, "corner-left-up", 11, p.Accent)
					ui.Text(c, i18n.L("立即发送", "Send now")).FontSize(11).FontWeight(500).TextColor(p.Accent).SingleLine()
				})
				sendTip := i18n.L("打断当前回复并立即发送此条指令", "Interrupt current turn and send immediately")
				if !isBusy {
					sendTip = i18n.L("立即发送此条排队消息", "Send this queued message now")
				}
				widgets.AttachTooltip(c, p, sendNowBtn, sendTip)
				if sendNowBtn.Clicked() {
					s.SendQueuedNow(th.ID, qp.ID)
					c.Invalidate()
				}

				if widgets.IconBtn(c, p, "pencil", i18n.L("编辑排队消息", "Edit queued message"), 21, p.Tx3, false).Clicked() {
					s.EditQueuedPrompt(th.ID, qp.ID)
				}
				if widgets.IconBtn(c, p, "x", i18n.L("移除排队消息", "Remove queued message"), 21, p.Tx3, false).Clicked() {
					s.RemoveQueuedPrompt(th.ID, qp.ID)
				}
			})
		}
	})
}
