package thread

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"omni/internal/i18n"
	"omni/internal/state"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
)

type chatSuggestion struct {
	icon   string
	label  string
	prompt string
}

// buildStarterSuggestions generates project- and workspace-aware starter prompts for NewThreadView.
func buildStarterSuggestions(s *state.AppState) []chatSuggestion {
	projName := i18n.L("当前项目", "this project")
	if proj := s.ActiveProject(); proj != nil && strings.TrimSpace(proj.Name) != "" {
		projName = proj.Name
	}

	openFile := ""
	if ws := s.ActiveWorkspace(); ws != nil && ws.IDE != nil && ws.IDE.ActiveFile != "" {
		openFile = filepath.Base(ws.IDE.ActiveFile)
	}
	diffCnt := len(s.DiffsByWS[s.Win.Workspace])

	card1 := chatSuggestion{
		icon:   "book-open",
		label:  fmt.Sprintf(i18n.L("梳理 %s 的目录结构与核心模块", "Explain %s structure & core modules"), projName),
		prompt: fmt.Sprintf(i18n.L("梳理 %s 的目录结构、核心模块划分与入口调用链", "Explain the directory structure, core modules, and entry flow of %s"), projName),
	}

	card2 := chatSuggestion{
		icon:   "flask-conical",
		label:  i18n.L("为当前核心逻辑补充单元测试", "Write unit tests for core logic"),
		prompt: i18n.L("为当前项目的核心逻辑补充单元测试并运行验证", "Write unit tests for the core logic and run them to verify"),
	}
	if openFile != "" {
		card2 = chatSuggestion{
			icon:   "file-code",
			label:  fmt.Sprintf(i18n.L("解读 %s 并检查可优化点", "Explain %s & suggest improvements"), openFile),
			prompt: fmt.Sprintf(i18n.L("帮我梳理 %s 的核心实现逻辑，并指出潜在边界问题或优化建议", "Explain the core logic of %s and point out edge cases or improvements"), openFile),
		}
	}

	card3 := chatSuggestion{
		icon:   "git-pull-request",
		label:  i18n.L("审查当前分支未提交的改动", "Review uncommitted branch changes"),
		prompt: i18n.L("审查当前分支所有未提交的改动，列出潜在风险点与改进建议", "Review all uncommitted changes on the current branch and list risks and suggestions"),
	}
	if diffCnt > 0 {
		card3 = chatSuggestion{
			icon:   "git-pull-request",
			label:  fmt.Sprintf(i18n.L("审查当前 %d 个变更文件", "Review %d changed files"), diffCnt),
			prompt: fmt.Sprintf(i18n.L("请审查当前工作区 %d 个变更文件，指出潜在 Bug 与优化建议", "Review the %d changed files in the current workspace and flag risks or improvements"), diffCnt),
		}
	}

	card4 := chatSuggestion{
		icon:   "bug",
		label:  i18n.L("运行测试并排查潜在问题", "Run tests & investigate failures"),
		prompt: i18n.L("运行当前项目测试套件，如有失败帮我定位根因并给出修复方案", "Run the project test suite, diagnose any failures, and propose fixes"),
	}

	return []chatSuggestion{card1, card2, card3, card4}
}

// buildThreadFollowUpSuggestions generates context-aware follow-up suggestions inside an active Thread dialog.
func buildThreadFollowUpSuggestions(s *state.AppState, th *state.Thread) []chatSuggestion {
	if th == nil || len(th.Messages) == 0 {
		return buildStarterSuggestions(s)
	}

	hasErr := th.Status == "failed"
	hasEdits := false
	hasPlan := false
	lastRole := ""

	for i := len(th.Messages) - 1; i >= 0; i-- {
		m := &th.Messages[i]
		if m.Role == "origin" {
			continue
		}
		lastRole = m.Role
		if m.Role == "agent" {
			for _, b := range m.Blocks {
				switch b.Kind {
				case "error":
					hasErr = true
				case "edit", "changes":
					hasEdits = true
				case "plan":
					hasPlan = true
				}
			}
		}
		break
	}

	var out []chatSuggestion
	switch {
	case hasErr:
		out = []chatSuggestion{
			{
				icon:   "bug",
				label:  i18n.L("定位报错根因", "Diagnose root cause"),
				prompt: i18n.L("请分析上面报错的根本原因并给出最小修复方案", "Analyze the root cause of the error above and suggest a minimal fix"),
			},
			{
				icon:   "wrench",
				label:  i18n.L("自动修复并验证", "Fix & re-verify"),
				prompt: i18n.L("请直接修复上述错误并重新运行相关测试验证", "Fix the error above directly and re-run relevant tests to verify"),
			},
			{
				icon:   "file-code",
				label:  i18n.L("查看关联调用链", "Inspect call stack"),
				prompt: i18n.L("请结合源码解释触发这个错误的完整调用链", "Explain the full call chain leading to this error using the source files"),
			},
		}
	case hasEdits:
		out = []chatSuggestion{
			{
				icon:   "shield-check",
				label:  i18n.L("审查本次改动", "Review these edits"),
				prompt: i18n.L("请审查刚才修改的所有文件，检查边界条件、并发安全与回归风险", "Review all files just modified for edge cases, concurrency issues, and regressions"),
			},
			{
				icon:   "flask-conical",
				label:  i18n.L("补充单元测试", "Add unit tests"),
				prompt: i18n.L("请为本次改动补充覆盖关键路径的单元测试并运行验证", "Add unit tests covering the key paths of these changes and run them"),
			},
			{
				icon:   "git-commit-horizontal",
				label:  i18n.L("生成提交信息", "Draft commit message"),
				prompt: i18n.L("请总结本次所有改动并生成一条简洁规范的提交信息", "Summarize all changes made and draft a clean commit message"),
			},
			{
				icon:   "sparkles",
				label:  i18n.L("检查可优化点", "Check optimizations"),
				prompt: i18n.L("请评估本次实现是否还能进一步优化性能或简化结构", "Evaluate whether this implementation can be simplified or optimized further"),
			},
		}
	case hasPlan || lastRole == "agent":
		out = []chatSuggestion{
			{
				icon:   "play",
				label:  i18n.L("按方案开始实现", "Implement this plan"),
				prompt: i18n.L("可以，请按上述方案逐步实现并在完成后运行测试验证", "Sounds good, please implement the plan step by step and run verification tests"),
			},
			{
				icon:   "shield-alert",
				label:  i18n.L("排查边界风险", "Check edge cases"),
				prompt: i18n.L("这个方案还有哪些边界场景、兼容性或性能风险需要提前考虑？", "What edge cases, compatibility issues, or performance risks should we consider first?"),
			},
			{
				icon:   "list-checks",
				label:  i18n.L("列出改动清单", "List affected files"),
				prompt: i18n.L("请列出实现该改动涉及的具体文件路径与验收步骤", "List the exact file paths and verification steps involved"),
			},
		}
	default:
		out = buildStarterSuggestions(s)
	}

	// If fewer than 4 suggestions and an IDE file is open, offer a contextual open-file chip.
	if len(out) < 4 {
		if ws := s.ActiveWorkspace(); ws != nil && ws.IDE != nil && ws.IDE.ActiveFile != "" {
			base := filepath.Base(ws.IDE.ActiveFile)
			out = append(out, chatSuggestion{
				icon:   "file-code",
				label:  fmt.Sprintf(i18n.L("结合 %s 继续", "Use %s"), base),
				prompt: fmt.Sprintf(i18n.L("请结合当前打开的 %s 继续分析并给出下一步建议", "Continue analyzing with the currently open file %s and suggest next steps"), ws.IDE.ActiveFile),
			})
		}
	}
	return out
}

// renderStarterSuggestionGrid renders the 2x2 (or 1-col compact) project-aware starter cards on NewThreadView.
func renderStarterSuggestionGrid(c *ui.Context, p theme.Palette, s *state.AppState, compact, ultraCompact bool) {
	suggestions := buildStarterSuggestions(s)
	if len(suggestions) == 0 {
		return
	}
	cardPadX := float32(12)
	if ultraCompact {
		cardPadX = 9
	}

	renderCard := func(item chatSuggestion) {
		card := ui.ButtonBase(c).FillWidth().Padding(10, cardPadX).Radius(10).
			Background(p.BgSoft.Alpha(0.55)).Border(1, p.Line).
			Justify(ui.Start).AlignItems(ui.Center).Gap(9).Clip().
			Cursor(ui.CursorPointer).Label(item.label)
		fg := p.Tx2
		if card.Hovered() {
			card.Background(p.BgHover).Border(1, p.Line2)
			fg = p.Tx
		}
		card.Children(func() {
			widgets.Icon(c, item.icon, 14.5, p.Accent.Alpha(0.85))
			ui.Text(c, item.label).FontSize(12.5).TextColor(fg).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		})
		if card.Clicked() {
			s.DraftText = item.prompt
			s.ComposerFocus = true
		}
	}

	c.Key("newthread-suggestions")
	ui.Column(c).FillWidth().Gap(7).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(5).Padding(0, 2).Children(func() {
			widgets.Icon(c, "sparkles", 12, p.Accent)
			ui.Text(c, i18n.L("对话建议", "Suggestions")).FontSize(11.5).FontWeight(500).TextColor(p.Tx3).SingleLine()
		})
		if compact {
			for _, sg := range suggestions {
				renderCard(sg)
			}
			return
		}
		for i := 0; i < len(suggestions); i += 2 {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Box(c).Grow(1).MinWidth(0).Children(func() {
					renderCard(suggestions[i])
				})
				if i+1 < len(suggestions) {
					ui.Box(c).Grow(1).MinWidth(0).Children(func() {
						renderCard(suggestions[i+1])
					})
				}
			})
		}
	})
}

// renderThreadSuggestionsBar renders sleek clickable follow-up suggestion chips above the Composer
// ONLY after at least one full conversation turn (user prompt + Agent reply) has completed.
func renderThreadSuggestionsBar(c *ui.Context, p theme.Palette, s *state.AppState, th *state.Thread) {
	if th == nil || th.Status == "running" || th.Status == "approval" || len(th.QueuedPrompts) > 0 || strings.TrimSpace(s.DraftText) != "" || s.SuggestOpen != "" {
		return
	}
	hasUser := false
	hasAgent := false
	for i := range th.Messages {
		switch th.Messages[i].Role {
		case "user":
			hasUser = true
		case "agent":
			hasAgent = true
		}
	}
	if !hasUser || !hasAgent {
		return
	}
	turnKey := fmt.Sprintf("%s:%d:%s", th.ID, len(th.Messages), th.Status)
	if s.ChatSuggestDismissedKey == turnKey {
		return
	}
	items := buildThreadFollowUpSuggestions(s, th)
	if len(items) == 0 {
		return
	}

	c.Key("thread-suggestions-bar")
	ui.Row(c).FillWidth().Gap(5).Wrap().AlignItems(ui.Center).Padding(0, 2, 6, 2).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(4).Padding(0, 4, 0, 2).Shrink(0).Children(func() {
			widgets.Icon(c, "sparkles", 11.5, p.Accent)
			ui.Text(c, i18n.L("对话建议", "Suggested")).FontSize(11).FontWeight(500).TextColor(p.Tx3).SingleLine()
		})
		for i, sg := range items {
			item := sg
			c.Key(fmt.Sprintf("th-sug-%d", i))
			pill := ui.ButtonBase(c).Height(25).Padding(0, 9).Radius(999).
				Background(p.BgSoft).Border(1, p.Line).AlignItems(ui.Center).Gap(5).
				Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("建议 ", "Suggest ") + item.label)
			fg := p.Tx2
			if pill.Hovered() {
				pill.Background(p.BgHover).Border(1, p.Accent.Alpha(0.45))
				fg = p.Tx
			}
			pill.Children(func() {
				widgets.Icon(c, item.icon, 11.5, p.Accent.Alpha(0.85))
				ui.Text(c, item.label).FontSize(11.5).TextColor(fg).SingleLine()
			})
			widgets.AttachTooltip(c, p, pill, item.prompt+i18n.L("（点击填入输入框）", " (click to insert)"))
			if pill.Clicked() {
				s.DraftText = item.prompt
				s.ComposerFocus = true
			}
		}
		if widgets.IconBtn(c, p, "x", i18n.L("隐藏对话建议", "Hide Suggestions"), 20, p.Tx3, false).Clicked() {
			s.ChatSuggestDismissedKey = turnKey
		}
	})
}
