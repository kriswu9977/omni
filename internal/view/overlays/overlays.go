package overlays

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"omni/internal/agent"
	"omni/internal/gitx"
	"omni/internal/httpc"
	"omni/internal/i18n"
	"omni/internal/keymap"
	"omni/internal/nav"
	"omni/internal/policy"
	"omni/internal/runcfg"
	sshx "omni/internal/ssh"
	"omni/internal/state"
	"omni/internal/view/dock"
	"omni/internal/view/jsonview"
	runcfgview "omni/internal/view/runcfg"
	settingsview "omni/internal/view/settings"
	"omni/internal/view/theme"
	"omni/internal/view/widgets"
	"omni/internal/workspace"
)

// Render renders whichever overlay/modal is active plus transient bottom-right toasts.
func Render(c *ui.Context, p theme.Palette, s *state.AppState) {
	switch s.Modal {
	case state.ModalSearchEvery:
		searchEverywhereModal(c, p, s)
	case state.ModalSwitcher:
		switcherModal(c, p, s)
	case state.ModalCheatsheet:
		cheatsheetModal(c, p, s)
	case state.ModalSettings, state.ModalSettingsJSON:
		settingsview.Modal(c, p, s)
	case state.ModalRunCfg:
		runcfgview.Modal(c, p, s)
	case state.ModalRunMenu:
		runMenuModal(c, p, s)
	case state.ModalJSONViewer:
		jsonview.Modal(c, p, s)
	case state.ModalHTTPEnvMgr:
		httpEnvManagerModal(c, p, s)
	case state.ModalHTTPEnvPicker:
		httpEnvPickerModal(c, p, s)
	case state.ModalHTTPFilePicker:
		httpFilePickerModal(c, p, s)
	case state.ModalBranchPopup:
		branchPopupModal(c, p, s)
	case state.ModalCheckoutConf:
		checkoutConfirmModal(c, p, s)
	case state.ModalProjectMenu:
		projectWorkspaceModal(c, p, s)
	case state.ModalLayoutMenu:
		layoutPresetModal(c, p, s)
	case state.ModalAgentMenu:
		agentPickerModal(c, p, s)
	case state.ModalModelMenu:
		modelPickerModal(c, p, s)
	case state.ModalEffortMenu:
		effortPickerModal(c, p, s)
	case state.ModalPermMenu:
		permPickerModal(c, p, s)
	case state.ModalNotifications:
		notificationsModal(c, p, s)
	case state.ModalWSResources:
		wsResourcesModal(c, p, s)
	case state.ModalContextMenu:
		contextMenuModal(c, p, s)
	case state.ModalReviewComment:
		reviewCommentModal(c, p, s)
	case state.ModalConfirmProd:
		confirmProdModal(c, p, s)
	case state.ModalSFTPPreview:
		sftpPreviewModal(c, p, s)
	case state.ModalNewAutomation:
		newAutomationModal(c, p, s)
	case state.ModalNewDBSource:
		newDBSourceModal(c, p, s)
	case state.ModalWriteGuard:
		writeGuardModal(c, p, s)
	case state.ModalParallel:
		parallelAttemptsModal(c, p, s)
	case state.ModalAttachWS:
		attachWorkspaceModal(c, p, s)
	case state.ModalQuickDef:
		quickDefModal(c, p, s)
	case state.ModalShowUsages:
		showUsagesModal(c, p, s)
	case state.ModalChooseImpl:
		chooseImplModal(c, p, s)
	case state.ModalFileStructure:
		fileStructureModal(c, p, s)
	case state.ModalIntentions:
		intentionsModal(c, p, s)
	case state.ModalBlameCard:
		blameCardModal(c, p, s)
	case state.ModalSFTPChmod:
		sftpChmodModal(c, p, s)
	case state.ModalSFTPMkdir:
		sftpMkdirModal(c, p, s)
	case state.ModalSFTPRename:
		sftpRenameModal(c, p, s)
	case state.ModalNewHTTPFile:
		newHTTPFileModal(c, p, s)
	case state.ModalEvalExpr:
		evalExprModal(c, p, s)
	case state.ModalRunCfgEnv:
		runCfgEnvModal(c, p, s)
	case state.ModalOpenProject:
		openProjectModal(c, p, s)
	case state.ModalNewBranch:
		newBranchModal(c, p, s)
	case state.ModalRenameBranch:
		renameBranchModal(c, p, s)
	case state.ModalStash:
		stashModal(c, p, s)
	case state.ModalGitReset:
		gitResetModal(c, p, s)
	case state.ModalGitUpdate:
		gitUpdateModal(c, p, s)
	case state.ModalGitPush:
		gitPushModal(c, p, s)
	case state.ModalGoToLine:
		goToLineModal(c, p, s)
	case state.ModalNavChooser:
		navChooserModal(c, p, s)
	case state.ModalAddSkill:
		addSkillModal(c, p, s)
	case state.ModalAddSkillMarket:
		addSkillMarketModal(c, p, s)
	case state.ModalSkillPreview:
		skillPreviewModal(c, p, s)
	case state.ModalAddMCP:
		addMCPModal(c, p, s)
	case state.ModalFileOp:
		fileOpModal(c, p, s)
	case state.ModalNewSSHHost:
		newSSHHostModal(c, p, s)
	case state.ModalImagePreview:
		imagePreviewModal(c, p, s)
	}

	renderToasts(c, p, s)
}

func searchEverywhereModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	tabs := []struct{ id, label string }{
		{"all", "全部"}, {"classes", "类型"}, {"files", "文件"}, {"symbols", "符号"},
		{"actions", "操作"}, {"threads", "线程"}, {"text", "文本"},
	}

	type hit struct {
		icon, title, sub, kbd string
		col                   ui.Color
		run                   func()
	}

	q := strings.ToLower(strings.TrimSpace(s.SEQuery))
	match := func(str string) bool { return q == "" || strings.Contains(strings.ToLower(str), q) }
	var hits []hit

	proj := s.ActiveProject()
	if (s.SETab == "all" || s.SETab == "files") && proj != nil {
		keys := make([]string, 0, len(proj.Files))
		for k := range proj.Files {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, fp := range keys {
			path := fp
			if match(path) {
				hits = append(hits, hit{
					icon: "file-code", title: filepath.Base(path), sub: path, col: p.FileIconColor(filepath.Ext(path)),
					run: func() { s.OpenFile(path, 1); s.Modal = state.ModalNone },
				})
			}
		}
	}
	if (s.SETab == "all" || s.SETab == "classes" || s.SETab == "symbols") && proj != nil {
		classesOnly := s.SETab == "classes"
		if len(proj.Symbols) > 0 {
			for _, sym := range proj.Symbols {
				sy := sym
				if classesOnly && sy.Kind != "struct" && sy.Kind != "interface" && sy.Kind != "class" && sy.Kind != "type" {
					continue
				}
				if match(sy.Name + " " + sy.Sig) {
					hits = append(hits, hit{
						icon: "square-function", title: sy.Name, sub: sy.File, col: p.SynFn,
						run: func() { s.NavigateTo(sy.File, sy.Line, 1); s.Modal = state.ModalNone },
					})
				}
			}
		} else if proj.DiskBacked && (q != "" || s.SETab == "classes" || s.SETab == "symbols") {
			for _, sym := range nav.SearchWorkspaceSymbols(q, classesOnly, proj.Files, proj.Path, 20) {
				sy := sym
				ic, col := "square-function", p.SynFn
				if sy.Kind == "struct" || sy.Kind == "interface" || sy.Kind == "class" || sy.Kind == "type" || sy.Kind == "enum" {
					ic, col = "box", p.SynType
				}
				hits = append(hits, hit{
					icon: ic, title: sy.Name, sub: fmt.Sprintf("%s:%d", sy.File, sy.Line), col: col,
					run: func() { s.NavigateTo(sy.File, sy.Line, sy.Col); s.Modal = state.ModalNone },
				})
			}
		}
	}
	if s.SETab == "all" || s.SETab == "threads" {
		for _, th := range s.Threads {
			t := th
			if !t.Archived && match(t.Title+" "+t.Project) {
				hits = append(hits, hit{
					icon: "message-square", title: t.Title, sub: t.Project + " · " + t.Branch, col: p.Accent,
					run: func() { s.Layout.AgentCollapsed = false; s.OpenThread(t.ID); s.Modal = state.ModalNone },
				})
			}
		}
	}
	if s.SETab == "all" || s.SETab == "actions" {
		for _, kb := range keymap.DefaultGoLand {
			b := kb
			if match(b.Label + " " + b.Category) {
				sc := b.Mac
				if s.KeymapScheme == "win" {
					sc = b.Win
				}
				hits = append(hits, hit{
					icon: "zap", title: b.Label, sub: b.Category, kbd: sc, col: p.Accent,
					run: func() {
						s.Modal = state.ModalNone
						execAction(s, b.ID)
					},
				})
			}
		}
	}
	if s.SETab == "text" && q != "" && proj != nil {
		for fp, body := range proj.Files {
			path := fp
			for i, line := range strings.Split(body, "\n") {
				if strings.Contains(strings.ToLower(line), q) {
					ln := i + 1
					hits = append(hits, hit{
						icon: "file-text", title: strings.TrimSpace(line), sub: fmt.Sprintf("%s:%d", path, ln), col: p.Tx2,
						run: func() { s.OpenFile(path, ln); s.Modal = state.ModalNone },
					})
					if len(hits) >= 25 {
						break
					}
				}
			}
		}
	}
	if len(hits) > 25 {
		hits = hits[:25]
	}

	closed := widgets.ModalShell(c, p, 720, 520, "随处搜索", func() {
		// 7 Tabs header
		ui.Row(c).Height(38).FillWidth().Padding(0, 10).Gap(2).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			for _, tb := range tabs {
				t := tb
				on := s.SETab == t.id
				b := ui.ButtonBase(c).Height(28).Padding(0, 9).Radius(6).Center().Cursor(ui.CursorPointer).Label(t.label)
				fg := p.Tx2
				if on {
					b.Background(p.AccentSoft)
					fg = p.Accent
				} else if b.Hovered() {
					b.Background(p.BgHover)
					fg = p.Tx
				}
				b.Children(func() { ui.Text(c, t.label).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine() })
				if b.Clicked() {
					s.SETab = t.id
				}
			}
		})

		// Search Input
		ui.Row(c).Height(42).FillWidth().Padding(0, 14).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "search", 16, p.Tx3)
			in := ui.TextInputBase(c, &s.SEQuery).AutoFocus().Placeholder("搜索文件、类型、符号、操作与 Agent 线程…").
				FontSize(14).TextColor(p.Tx).Grow(1).Label("随处搜索输入")
			if in.Submitted() {
				if len(hits) > 0 {
					hits[0].run()
				} else if q != "" {
					s.DraftText = fmt.Sprintf("在项目中查找「%s」，说明它在哪里、做什么用", s.SEQuery)
					s.Layout.AgentCollapsed = false
					s.View = "thread"
					s.Modal = state.ModalNone
				}
			}
		})

		// Results
		ui.Scroll(c).Grow(1).FillWidth().Padding(6).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				if len(hits) == 0 {
					ui.Row(c).Padding(16).Gap(8).AlignItems(ui.Center).Children(func() {
						widgets.Icon(c, "sparkles", 16, p.Accent)
						ui.Text(c, "无直接匹配项，按回车让 Agent 在项目中语义查找「"+s.SEQuery+"」").FontSize(12.5).TextColor(p.Tx2)
					})
				}
				for _, h := range hits {
					it := h
					row := ui.ButtonBase(c).Height(32).FillWidth().Padding(0, 10).Radius(7).
						AlignItems(ui.Center).Gap(9).Cursor(ui.CursorPointer).Label(it.title)
					if row.Hovered() {
						row.Background(p.BgHover)
					}
					row.Children(func() {
						widgets.Icon(c, it.icon, 14, it.col)
						ui.Text(c, it.title).FontSize(13).TextColor(p.Tx).SingleLine().Ellipsis("…")
						ui.Text(c, it.sub).Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
						if it.kbd != "" {
							widgets.Kbd(c, p, it.kbd, false)
						}
					})
					if row.Clicked() {
						it.run()
					}
				}
			})
		})

		// Footer
		ui.Row(c).Height(30).FillWidth().Padding(0, 12).Gap(12).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, "⏎ 打开  ·  Esc 关闭").FontSize(11).TextColor(p.Tx3)
			ui.Spacer(c)
			ui.Text(c, "⇧⇧ 随处搜索  ·  ⌘⇧A 查找操作").FontSize(11).TextColor(p.Tx3)
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func switcherModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 640, 420, "最近的文件与工具窗口", func() {
		ui.Row(c).Height(40).FillWidth().Padding(0, 14).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "最近的文件与工具窗口").FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			widgets.Kbd(c, p, "⌘E", false)
		})
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			ui.Scroll(c).Width(220).FillHeight().BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Padding(8).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					ui.Text(c, "工具窗口").FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(2, 8)
					for _, tm := range dock.Tools {
						t := tm
						if !s.Layout.IsToolEnabled(t.ID) {
							continue
						}
						b := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(t.Title)
						if b.Hovered() {
							b.Background(p.BgHover)
						}
						b.Children(func() {
							widgets.Icon(c, t.Icon, 14, p.Tx2)
							ui.Text(c, t.Title).FontSize(12.5).TextColor(p.Tx).Grow(1)
							if t.Shortcut != "" {
								widgets.Kbd(c, p, t.Shortcut, false)
							}
						})
						if b.Clicked() {
							s.ActivateTool(t.ID, false)
							s.Modal = state.ModalNone
						}
					}
				})
			})
			ui.Scroll(c).Grow(1).FillHeight().Padding(8).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					ui.Text(c, "最近的文件").FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(2, 8)
					for _, fp := range s.RecentFiles {
						path := fp
						b := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(path)
						if b.Hovered() {
							b.Background(p.BgHover)
						}
						b.Children(func() {
							widgets.Icon(c, "file-code", 14, p.FileIconColor(filepath.Ext(path)))
							ui.Text(c, filepath.Base(path)).FontSize(12.5).TextColor(p.Tx)
							ui.Text(c, filepath.Dir(path)).FontSize(11).TextColor(p.Tx3).Grow(1)
						})
						if b.Clicked() {
							s.OpenFile(path, 1)
							s.Modal = state.ModalNone
						}
					}
				})
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func cheatsheetModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 920, 620, "快捷键速查", func() {
		ui.Row(c).Height(44).FillWidth().Padding(0, 16).Gap(8).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "keyboard", 16, p.Accent)
			scheme := "GoLand (macOS)"
			if s.KeymapScheme == "win" {
				scheme = "GoLand (Windows / Linux)"
			}
			ui.Text(c, "快捷键速查 · "+scheme).FontSize(14).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "settings-2", "自定义…", "").Clicked() {
				s.SettingsPage = "keymap"
				s.Modal = state.ModalSettings
			}
			if widgets.IconBtn(c, p, "x", "关闭", 26, p.Tx2, false).Clicked() {
				s.Modal = state.ModalNone
			}
		})
		cats := []string{"导航", "编辑", "运行与调试", "版本控制", "工具窗口", "Agent", "通用"}
		ui.Scroll(c).Grow(1).FillWidth().Padding(16).Children(func() {
			ui.Grid(c).Columns(3).Gap(14).FillWidth().Children(func() {
				for _, cat := range cats {
					ui.Column(c).Padding(10, 12).Radius(9).Background(p.BgCard).Border(1, p.Line).Gap(4).Children(func() {
						ui.Text(c, cat).FontSize(12).FontWeight(600).TextColor(p.Accent).Padding(0, 0, 4, 0)
						for _, kb := range keymap.DefaultGoLand {
							if kb.Category != cat {
								continue
							}
							b := kb
							sc := b.Mac
							if s.KeymapScheme == "win" {
								sc = b.Win
							}
							row := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 4).Radius(5).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(b.Label)
							if row.Hovered() {
								row.Background(p.BgHover)
							}
							row.Children(func() {
								ui.Text(c, b.Label).FontSize(12).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
								widgets.Kbd(c, p, sc, false)
							})
							if row.Clicked() {
								s.Modal = state.ModalNone
								execAction(s, b.ID)
							}
						}
					})
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func branchPopupModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	curBranch := ""
	for _, b := range s.GitLocal {
		if b.Current {
			curBranch = b.Name
			break
		}
	}
	if curBranch == "" {
		if ws := s.ActiveWorkspace(); ws != nil {
			curBranch = ws.Branch
		}
	}

	var selLocal *gitx.BranchInfo
	var selRemote *gitx.BranchInfo
	for i := range s.GitLocal {
		if !s.BranchSubIsRemote && s.GitLocal[i].Name == s.BranchSubTarget {
			selLocal = &s.GitLocal[i]
			break
		}
	}
	for i := range s.GitRemote {
		if s.BranchSubIsRemote && s.GitRemote[i].Name == s.BranchSubTarget {
			selRemote = &s.GitRemote[i]
			break
		}
	}

	hasSel := selLocal != nil || selRemote != nil
	noRepo := len(s.GitLocal) == 0 && len(s.GitRemote) == 0 && len(s.GitCommits) == 0 && curBranch == ""
	popW, popH := float32(340), float32(520)
	if noRepo {
		popW, popH = 460, 320
	} else if hasSel {
		popW, popH = 620, 520
	}

	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, popW, popH, 560, i18n.L("Git 分支操作 (IDEA)", "Git Branches"), func() {
		// If active project is not a Git repository yet, show IDEA "Enable Version Control" card
		if noRepo {
			ui.Column(c).Fill().Center().Gap(12).Padding(28).Children(func() {
				widgets.Icon(c, "git-branch", 34, p.Tx3)
				ui.Text(c, i18n.L("当前项目尚未启用 Git 版本控制", "Git Version Control Not Enabled")).FontSize(15).FontWeight(600).TextColor(p.Tx)
				ui.Text(c, i18n.L("参考 IDEA 的 VCS 集成：你可以立即在当前目录初始化 Git 仓库，或从远程仓库克隆项目", "Initialize a Git repository in the current folder or clone an existing repository from VCS")).FontSize(12.5).TextColor(p.Tx3)
				ui.Row(c).Gap(8).Margin(4, 0, 0, 0).Children(func() {
					if s.ActiveProject() != nil {
						if widgets.Btn(c, p, widgets.BtnPrimary, 30, "git-branch-plus", i18n.L("创建 Git 仓库 (git init)", "Create Git Repository"), "").Clicked() {
							s.GitInit()
						}
					} else {
						if widgets.Btn(c, p, widgets.BtnPrimary, 30, "folder-open", i18n.L("打开本地目录…", "Open Folder…"), "").Clicked() {
							s.Modal = state.ModalNone
							s.ChooseAndOpenLocalProject()
						}
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 30, "download", i18n.L("从 VCS 获取…", "Get from VCS…"), "").Clicked() {
						s.OpenProjTab = "git"
						s.CloneError = ""
						s.Modal = state.ModalOpenProject
					}
					if widgets.Btn(c, p, widgets.BtnGhost, 30, "", i18n.L("关闭", "Close"), "").Clicked() {
						s.Modal = state.ModalNone
					}
				})
			})
			return
		}

		// Top Search & IDEA Toolbar
		ui.Row(c).Height(42).FillWidth().Padding(0, 12).Gap(6).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.SearchBox(c, p, &s.BranchSearch, i18n.L("搜索分支、标签或操作", "Search branches, tags, or actions"), 28)
			if widgets.IconBtn(c, p, "folder-tree", i18n.L("按 '/' 前缀分组", "Group by '/' Prefix"), 26, p.Tx2, s.BranchGroupByPrefix).Clicked() {
				s.BranchGroupByPrefix = !s.BranchGroupByPrefix
			}
			if widgets.IconBtn(c, p, "tag", i18n.L("显示/隐藏标签", "Show/Hide Tags"), 26, p.Tx2, s.BranchShowTags).Clicked() {
				s.BranchShowTags = !s.BranchShowTags
			}
			if widgets.IconBtn(c, p, "refresh-cw", i18n.L("Fetch 全部远程分支", "Fetch All Remotes"), 26, p.Tx2, false).Clicked() {
				s.GitFetch()
			}
		})

		// Multi-Repo Switcher Strip (IDEA-style repository picker when workspace contains >1 Git repos)
		if pr := s.ActiveProject(); pr != nil && len(pr.GitRepos) > 1 {
			ui.Row(c).FillWidth().Padding(6, 12).Gap(5).Wrap().Background(p.BgSide).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				for _, rp := range pr.GitRepos {
					repo := rp
					active := s.ActiveGitRepo == repo.RelPath
					rb := ui.ButtonBase(c).Height(24).Padding(0, 8).Radius(6).AlignItems(ui.Center).Gap(5).
						Cursor(ui.CursorPointer).Label("切换仓库 " + repo.Name)
					if active {
						rb.Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.45))
					} else if rb.Hovered() {
						rb.Background(p.BgHover)
					} else {
						rb.Background(p.BgCard).Border(1, p.Line)
					}
					rb.Children(func() {
						ui.Box(c).Size(8, 8).Radius(2).Background(ui.Hex(repo.Color)).Shrink(0)
						ui.Text(c, repo.Name).FontSize(11.5).FontWeight(600).TextColor(p.Tx).SingleLine()
						if repo.Branch != "" {
							ui.Text(c, repo.Branch).Font("monospace").FontSize(10.5).TextColor(p.Tx3).SingleLine()
						}
					})
					if rb.Clicked() {
						s.SelectGitRepo(repo.RelPath)
					}
				}
			})
		}

		// Single-column IDEA Branches popup by default; expands right action pane ONLY when a branch is selected.
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			leftScroll := ui.Scroll(c).FillHeight().Padding(8)
			if hasSel {
				leftScroll.Width(340).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Shrink(0)
			} else {
				leftScroll.Grow(1)
			}
			leftScroll.Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					actRow := func(icon, label, kbd string, accent bool, fn func()) {
						b := ui.ButtonBase(c).Height(27).FillWidth().Padding(0, 8).Radius(6).AlignItems(ui.Center).Justify(ui.Start).Gap(8).Cursor(ui.CursorPointer).Label(label)
						if b.Hovered() {
							b.Background(p.BgHover)
						}
						fg := p.Tx
						if accent {
							fg = p.Accent
						}
						b.Children(func() {
							widgets.Icon(c, icon, 13.5, fg)
							ui.Text(c, label).FontSize(12.5).TextColor(fg).Grow(1)
							if kbd != "" {
								widgets.Kbd(c, p, kbd, false)
							}
						})
						if b.Clicked() {
							fn()
						}
					}
					actRow("arrow-down-to-line", i18n.L("更新项目 (Update)…", "Update Project…"), "⌘T", false, func() {
						s.GitUpdateRebase = fmt.Sprint(s.Settings.Get("git.update")) == "rebase"
						s.Modal = state.ModalGitUpdate
					})
					actRow("git-commit-horizontal", i18n.L("提交…", "Commit…"), "⌘K", false, func() { s.Modal = state.ModalNone; s.Layout.Activate(dock.ToolChanges, false) })
					actRow("arrow-up-from-line", i18n.L("推送…", "Push…"), "⌘⇧K", false, func() { s.OpenGitPushDialog() })
					actRow("git-branch-plus", i18n.L("新建分支…", "New Branch…"), "⌘⌥N", true, func() {
						s.NewBranchName = ""
						s.NewBranchBase = curBranch
						s.NewBranchCheckout = true
						s.NewBranchWorktree = false
						s.Modal = state.ModalNewBranch
					})
					actRow("archive", i18n.L("储藏改动 (Stash)…", "Stash Changes…"), "", false, func() {
						s.StashDraftMsg = ""
						s.Modal = state.ModalStash
					})
					if len(s.GitStashes) > 0 {
						actRow("archive-restore", fmt.Sprintf(i18n.L("恢复储藏 (%d)…", "Unstash (%d)…"), len(s.GitStashes)), "", false, func() {
							s.Modal = state.ModalNone
							s.GitStashPop(s.GitStashes[0].Ref)
						})
					}
					widgets.HSep(c, p)

					q := strings.ToLower(strings.TrimSpace(s.BranchSearch))
					renderPopRow := func(br gitx.BranchInfo, isRemote bool, padL float32, disp string) {
						if q != "" && !strings.Contains(strings.ToLower(br.Name), q) {
							return
						}
						sel := s.BranchSubTarget == br.Name && s.BranchSubIsRemote == isRemote
						row := ui.ButtonBase(c).Height(27).FillWidth().Padding(0, 8, 0, padL).Radius(6).
							AlignItems(ui.Center).Justify(ui.Start).Gap(6).Cursor(ui.CursorPointer).Label(br.Name)
						if sel {
							row.Background(p.AccentSoft)
						} else if row.Hovered() {
							row.Background(p.BgHover)
						}
						ic := "git-branch"
						if isRemote {
							ic = "cloud"
						}
						row.Children(func() {
							widgets.Icon(c, ic, 13, func() ui.Color {
								if br.Current {
									return p.Accent
								}
								return p.Tx2
							}())
							ui.Text(c, disp).FontSize(12.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
							if br.Current {
								widgets.Chip(c, p, "", "HEAD", p.Accent, p.AccentSoft)
							} else if br.Worktree != "" {
								widgets.Chip(c, p, "git-fork", br.Worktree, p.Tx3, p.BgHover)
							}
							if br.Ahead > 0 {
								ui.Text(c, fmt.Sprintf("↑%d", br.Ahead)).Font("monospace").FontSize(10.5).TextColor(p.Green)
							}
							if br.Behind > 0 {
								ui.Text(c, fmt.Sprintf("↓%d", br.Behind)).Font("monospace").FontSize(10.5).TextColor(p.Accent)
							}
							widgets.Icon(c, "chevron-right", 11, p.Tx3)
						})
						if row.Clicked() {
							if sel {
								s.BranchSubTarget = ""
							} else {
								s.BranchSubTarget = br.Name
								s.BranchSubIsRemote = isRemote
							}
						}
					}

					localSorted := make([]gitx.BranchInfo, len(s.GitLocal))
					copy(localSorted, s.GitLocal)
					gitx.SortLocalBranches(localSorted)

					ui.Text(c, fmt.Sprintf(i18n.L("本地分支 (%d)", "Local (%d)"), len(localSorted))).FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(4, 8, 2, 8)
					if s.BranchGroupByPrefix && q == "" {
						var flat []gitx.BranchInfo
						grps := map[string][]gitx.BranchInfo{}
						for _, b := range localSorted {
							// Current HEAD branch always pinned strictly at #1!
							if b.Current {
								renderPopRow(b, false, 8, b.Name)
								continue
							}
							if idx := strings.IndexByte(b.Name, '/'); idx > 0 {
								grps[b.Name[:idx]] = append(grps[b.Name[:idx]], b)
							} else {
								flat = append(flat, b)
							}
						}
						for _, b := range flat {
							renderPopRow(b, false, 8, b.Name)
						}
						pfxs := make([]string, 0, len(grps))
						for k := range grps {
							pfxs = append(pfxs, k)
						}
						sort.Slice(pfxs, func(i, j int) bool { return strings.ToLower(pfxs[i]) < strings.ToLower(pfxs[j]) })
						for _, pfx := range pfxs {
							pk := pfx
							ck := "pop_l_" + pk
							coll := s.BranchCollapsed[ck]
							gh := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 8).Radius(5).AlignItems(ui.Center).Justify(ui.Start).Gap(5).Cursor(ui.CursorPointer).Label(pk + "/")
							if gh.Hovered() {
								gh.Background(p.BgHover)
							}
							gh.Children(func() {
								ch := "chevron-down"
								if coll {
									ch = "chevron-right"
								}
								widgets.Icon(c, ch, 11, p.Tx3)
								widgets.Icon(c, "folder", 12.5, p.FolderIcon)
								ui.Text(c, pk).FontSize(12).TextColor(p.Tx2).Grow(1)
								ui.Text(c, fmt.Sprint(len(grps[pk]))).FontSize(10.5).TextColor(p.Tx3)
							})
							if gh.Clicked() {
								s.BranchCollapsed[ck] = !coll
							}
							if !coll {
								for _, b := range grps[pk] {
									renderPopRow(b, false, 22, strings.TrimPrefix(b.Name, pk+"/"))
								}
							}
						}
					} else {
						for _, b := range localSorted {
							renderPopRow(b, false, 8, b.Name)
						}
					}

					if len(s.GitRemote) > 0 {
						ui.Text(c, fmt.Sprintf(i18n.L("远程分支 (%d)", "Remote (%d)"), len(s.GitRemote))).FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(6, 8, 2, 8)
						for _, r := range s.GitRemote {
							renderPopRow(r, true, 8, r.Name)
						}
					}

					if s.BranchShowTags && len(s.GitTags) > 0 {
						ui.Text(c, fmt.Sprintf(i18n.L("标签 (%d)", "Tags (%d)"), len(s.GitTags))).FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(6, 8, 2, 8)
						for _, tg := range s.GitTags {
							if q != "" && !strings.Contains(strings.ToLower(tg), q) {
								continue
							}
							ui.Row(c).Height(23).Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
								widgets.Icon(c, "tag", 12, p.Yellow)
								ui.Text(c, tg).Font("monospace").FontSize(12).TextColor(p.Tx2).SingleLine()
							})
						}
					}
				})
			})

			// Right Column: IDEA Branch Action Panel (shown ONLY when a branch is selected)
			if hasSel {
				ui.Scroll(c).Grow(1).FillHeight().Background(p.BgSide).Padding(12).Children(func() {
					ui.Column(c).FillWidth().Gap(5).Children(func() {
						menuBtn := func(icon, label string, accent, danger, disabled bool, fn func()) {
							b := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 10).Radius(6).
								AlignItems(ui.Center).Justify(ui.Start).Gap(8).Label(label)
							if !disabled {
								b.Cursor(ui.CursorPointer)
								if b.Hovered() {
									b.Background(p.BgHover)
								}
							} else {
								b.Opacity(0.45)
							}
							fg := p.Tx
							if danger {
								fg = p.Red
							} else if accent {
								fg = p.Accent
							}
							b.Children(func() {
								widgets.Icon(c, icon, 14, fg)
								ui.Text(c, label).FontSize(12.5).TextColor(fg).SingleLine().Ellipsis("…").Grow(1)
							})
							if b.Clicked() && !disabled {
								fn()
							}
						}

						switch {
						case selLocal != nil:
							b := *selLocal
							ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 0, 4, 0).Children(func() {
								widgets.Icon(c, "git-branch", 15, p.Accent)
								ui.Text(c, b.Name).Font("monospace").FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
								if widgets.IconBtn(c, p, "x", i18n.L("收起操作面板", "Close Branch Actions"), 20, p.Tx3, false).Clicked() {
									s.BranchSubTarget = ""
								}
							})
							if b.Worktree != "" {
								ui.Text(c, fmt.Sprintf(i18n.L("已在 Worktree「%s」中签出", "Checked out in worktree '%s'"), b.Worktree)).FontSize(11.5).TextColor(p.Yellow)
							}
							widgets.HSep(c, p)
							if !b.Current {
								menuBtn("git-branch", fmt.Sprintf(i18n.L("签出 '%s'", "Checkout '%s'"), b.Name), true, false, b.Worktree != "", func() {
									if len(s.WorkspaceDiffs()) > 0 {
										s.CheckoutBranch = b.Name
										s.CheckoutChoice = "smart"
										s.Modal = state.ModalCheckoutConf
									} else {
										s.Modal = state.ModalNone
										s.BranchSubTarget = ""
										s.GitCheckoutBranch(b.Name, false)
									}
								})
								menuBtn("git-pull-request", fmt.Sprintf(i18n.L("签出并变基到 '%s'", "Checkout and Rebase onto '%s'"), curBranch), false, false, b.Worktree != "", func() {
									s.Modal = state.ModalNone
									s.BranchSubTarget = ""
									s.GitCheckoutAndRebase(b.Name, false, curBranch)
								})
								menuBtn("git-fork", i18n.L("在新 Worktree 中签出", "Checkout in New Worktree"), false, false, false, func() {
									s.Modal = state.ModalNone
									s.BranchSubTarget = ""
									s.GitCreateBranch(b.Name+"-wt", b.Name, false, true)
								})
							}
							menuBtn("git-branch-plus", fmt.Sprintf(i18n.L("从 '%s' 新建分支…", "New Branch from '%s'…"), b.Name), false, false, false, func() {
								s.NewBranchName = ""
								s.NewBranchBase = b.Name
								s.NewBranchCheckout = true
								s.Modal = state.ModalNewBranch
							})
							if !b.Current {
								widgets.HSep(c, p)
								menuBtn("git-compare", fmt.Sprintf(i18n.L("与 '%s' 比较差异", "Compare with '%s'"), curBranch), false, false, false, func() {
									s.Modal = state.ModalNone
									s.BranchSubTarget = ""
									s.GitCompareWithBranch(b.Name, curBranch)
								})
								menuBtn("file-diff", i18n.L("与工作区比较差异", "Show Diff with Working Tree"), false, false, false, func() {
									s.Modal = state.ModalNone
									s.BranchSubTarget = ""
									s.GitCompareWithBranch(b.Name, "")
								})
								menuBtn("git-pull-request", fmt.Sprintf(i18n.L("将 '%s' 变基到 '%s'", "Rebase '%s' onto '%s'"), curBranch, b.Name), false, false, false, func() {
									s.Modal = state.ModalNone
									s.BranchSubTarget = ""
									s.GitRebaseBranch(b.Name)
								})
								menuBtn("git-merge", fmt.Sprintf(i18n.L("将 '%s' 合并到 '%s'", "Merge '%s' into '%s'"), b.Name, curBranch), false, false, false, func() {
									s.Modal = state.ModalNone
									s.BranchSubTarget = ""
									s.GitMergeBranch(b.Name)
								})
							}
							widgets.HSep(c, p)
							menuBtn("list-filter", i18n.L("在 Git 日志中筛选此分支", "Show Only This Branch in Git Log"), false, false, false, func() {
								s.GitBranchFilter = b.Name
								s.RefreshGitAsync(true)
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.ActivateTool(dock.ToolGit, false)
							})
							menuBtn("pencil", i18n.L("重命名…", "Rename…"), false, false, false, func() {
								s.RenameBranchFrom = b.Name
								s.RenameBranchTo = b.Name
								s.Modal = state.ModalRenameBranch
							})
							menuBtn("sparkles", i18n.L("让 Agent 审查此分支改动", "Ask Agent to Review Branch"), true, false, false, func() {
								s.DraftText = i18n.L("请审查分支 "+b.Name+" 相对于 "+curBranch+" 的改动", "Review changes on branch "+b.Name+" compared to "+curBranch)
								s.Layout.AgentCollapsed = false
								s.View = "thread"
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
							})
							if !b.Current {
								menuBtn("trash-2", i18n.L("删除分支", "Delete Branch"), false, true, false, func() {
									s.Modal = state.ModalNone
									s.BranchSubTarget = ""
									s.GitDeleteBranch(b.Name, false)
								})
							}

						case selRemote != nil:
							r := *selRemote
							ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 0, 4, 0).Children(func() {
								widgets.Icon(c, "cloud", 15, p.Purple)
								ui.Text(c, r.Name).Font("monospace").FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
								if widgets.IconBtn(c, p, "x", i18n.L("收起操作面板", "Close Branch Actions"), 20, p.Tx3, false).Clicked() {
									s.BranchSubTarget = ""
								}
							})
							widgets.HSep(c, p)
							menuBtn("git-branch", i18n.L("签出为本地跟踪分支", "Checkout as Local Branch"), true, false, false, func() {
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.GitCheckoutBranch(r.Name, true)
							})
							menuBtn("git-branch-plus", fmt.Sprintf(i18n.L("从 '%s' 新建分支…", "New Branch from '%s'…"), r.Name), false, false, false, func() {
								s.NewBranchName = ""
								s.NewBranchBase = r.Name
								s.NewBranchCheckout = true
								s.Modal = state.ModalNewBranch
							})
							menuBtn("git-pull-request", fmt.Sprintf(i18n.L("签出并变基到 '%s'", "Checkout and Rebase onto '%s'"), curBranch), false, false, false, func() {
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.GitCheckoutAndRebase(r.Name, true, curBranch)
							})
							widgets.HSep(c, p)
							menuBtn("git-compare", fmt.Sprintf(i18n.L("与 '%s' 比较差异", "Compare with '%s'"), curBranch), false, false, false, func() {
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.GitCompareWithBranch(r.Name, curBranch)
							})
							menuBtn("file-diff", i18n.L("与工作区比较差异", "Show Diff with Working Tree"), false, false, false, func() {
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.GitCompareWithBranch(r.Name, "")
							})
							widgets.HSep(c, p)
							menuBtn("git-pull-request", fmt.Sprintf(i18n.L("将 '%s' 变基到 '%s'", "Rebase '%s' onto '%s'"), curBranch, r.Name), false, false, false, func() {
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.GitRebaseBranch(r.Name)
							})
							menuBtn("git-merge", fmt.Sprintf(i18n.L("合并到 '%s'", "Merge into '%s'"), curBranch), false, false, false, func() {
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.GitMergeBranch(r.Name)
							})
							menuBtn("arrow-down-to-line", fmt.Sprintf(i18n.L("拉取到 '%s' (Rebase)", "Pull into '%s' Using Rebase"), curBranch), false, false, false, func() {
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.GitPullBranchIntoCurrent(r.Name, true)
							})
							menuBtn("arrow-down", fmt.Sprintf(i18n.L("拉取到 '%s' (Merge)", "Pull into '%s' Using Merge"), curBranch), false, false, false, func() {
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.GitPullBranchIntoCurrent(r.Name, false)
							})
							widgets.HSep(c, p)
							menuBtn("list-filter", i18n.L("在 Git 日志中筛选", "Filter in Git Log"), false, false, false, func() {
								s.GitBranchFilter = r.Name
								s.RefreshGitAsync(true)
								s.Modal = state.ModalNone
								s.BranchSubTarget = ""
								s.ActivateTool(dock.ToolGit, false)
							})
						}
					})
				})
			}
		})
	})
	if closed {
		s.BranchSubTarget = ""
		s.Modal = state.ModalNone
	}
}

func checkoutConfirmModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 520, 0, "签出前确认", func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "triangle-alert", 18, p.Yellow)
				ui.Text(c, fmt.Sprintf("签出 '%s' 前有 %d 个未提交改动且线程正在使用当前工作区", s.CheckoutBranch, len(s.Diffs))).
					FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			})
			opt := func(id, title, desc string, danger bool) {
				on := s.CheckoutChoice == id
				b := ui.ButtonBase(c).FillWidth().Padding(10, 12).Radius(9).Border(1, func() ui.Color {
					if on {
						return p.Accent
					}
					return p.Line2
				}()).Cursor(ui.CursorPointer).Label(title)
				if on {
					b.Background(p.AccentWeak)
				}
				b.Children(func() {
					ui.Column(c).FillWidth().Gap(3).Children(func() {
						fg := p.Tx
						if danger {
							fg = p.Red
						}
						ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(fg)
						ui.Text(c, desc).FontSize(12).TextColor(p.Tx2)
					})
				})
				if b.Clicked() {
					s.CheckoutChoice = id
				}
			}
			opt("smart", "智能签出", "先储藏（stash）本地改动，签出后自动恢复；如有冲突打开合并视图", false)
			opt("wt", "在新 Worktree 中签出（推荐）", "不影响当前工作区与待批准的 Agent 线程，在独立目录中打开", false)
			opt("force", "强制签出（丢弃未提交改动）", "不可恢复地丢弃本地 7 个文件的改动", true)

			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "git-branch", "执行签出", "").Clicked() {
					switch s.CheckoutChoice {
					case "smart":
						s.Toast("ok", fmt.Sprintf("已储藏 %d 个改动 → 签出 '%s' → 已恢复改动，无冲突", len(s.Diffs), s.CheckoutBranch))
					case "wt":
						s.Toast("ok", "已在新 Worktree 中签出 '"+s.CheckoutBranch+"' 并切换右侧 IDE")
					case "force":
						s.Toast("warn", "已强制签出 '"+s.CheckoutBranch+"'")
					}
					s.Modal = state.ModalNone
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func httpEnvManagerModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 900, 560, "HTTP 环境与变量管理器", func() {
		ui.Row(c).Height(44).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "braces", 15, p.Green)
			ui.Text(c, "HTTP 环境与五级变量管理").FontSize(14).FontWeight(600).TextColor(p.Tx).Grow(1)
			mode := "table"
			if s.HTTPEnvMgrJSON {
				mode = "json"
			}
			next := widgets.Segmented(c, p, mode, 22, []widgets.SegItem{{ID: "table", Label: "表格"}, {ID: "json", Label: "JSON 预览"}}, false)
			s.HTTPEnvMgrJSON = next == "json"
			if widgets.IconBtn(c, p, "x", "关闭", 24, p.Tx2, false).Clicked() {
				s.Modal = state.ModalNone
			}
		})

		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left Sidebar (220px)
			ui.Scroll(c).Width(220).FillHeight().Background(p.BgSide).BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Padding(8).Shrink(0).Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					ui.Row(c).FillWidth().Padding(2, 6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "环境").FontSize(11).FontWeight(600).TextColor(p.Tx3).Grow(1)
						if widgets.IconBtn(c, p, "plus", "新建环境", 20, p.Tx2, false).Clicked() {
							name := fmt.Sprintf("qa-%d", len(s.HTTPEnvs)+1)
							s.HTTPEnvs = append(s.HTTPEnvs, httpc.Environment{
								Name: name, Color: "#a682ff", Prefix: "https://qa.internal.example.com/api",
								Vars: map[string]httpc.VarValue{"tenantId": {Value: "t_qa_01"}},
							})
							s.HTTPEnvMgrTab = name
							s.Toast("ok", "已新建 HTTP 环境 "+name)
						}
					})
					for _, env := range s.HTTPEnvs {
						e := env
						sel := s.HTTPEnvMgrTab == e.Name
						row := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 8).Radius(6).AlignItems(ui.Center).Gap(6).Cursor(ui.CursorPointer).Label(e.Name)
						if sel {
							row.Background(p.AccentSoft)
						} else if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(e.Color))
							ui.Text(c, e.Name).FontSize(12.5).FontWeight(500).TextColor(p.Tx).Grow(1)
							if e.Production {
								widgets.Chip(c, p, "", "生产", p.Red, p.Red.Alpha(0.14))
							}
						})
						if row.Clicked() {
							s.HTTPEnvMgrTab = e.Name
						}
					}
					widgets.HSep(c, p)
					for _, sp := range [][2]string{{"$shared", "公共变量 ($shared)"}, {"$runtime", "运行时变量 (client.global)"}} {
						id, lbl := sp[0], sp[1]
						b := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(lbl)
						if s.HTTPEnvMgrTab == id {
							b.Background(p.AccentSoft)
						} else if b.Hovered() {
							b.Background(p.BgHover)
						}
						b.Children(func() { ui.Text(c, lbl).FontSize(12).TextColor(p.Tx2) })
						if b.Clicked() {
							s.HTTPEnvMgrTab = id
						}
					}
				})
			})

			// Right Main Editor / JSON Preview
			ui.Scroll(c).Grow(1).FillHeight().Padding(16).Children(func() {
				if s.HTTPEnvMgrJSON {
					pub := map[string]any{"$shared": s.HTTPSharedVars}
					priv := map[string]any{}
					for _, e := range s.HTTPEnvs {
						em := map[string]any{"$prefix": e.Prefix}
						pm := map[string]any{}
						for k, v := range e.Vars {
							if v.Secret {
								pm[k] = map[string]string{"$keychain": v.KeychainRef}
							} else {
								em[k] = v.Value
							}
						}
						pub[e.Name] = em
						priv[e.Name] = pm
					}
					b1, _ := json.MarshalIndent(pub, "", "  ")
					b2, _ := json.MarshalIndent(priv, "", "  ")
					ui.Column(c).FillWidth().Gap(10).Children(func() {
						ui.Text(c, "http-client.env.json（可提交 Git）").FontSize(12).FontWeight(600).TextColor(p.Tx)
						ui.Text(c, string(b1)).Font("monospace").FontSize(11.5).TextColor(p.CodeTx).Padding(10).Radius(8).Background(p.BgCode).Border(1, p.Line)
						ui.Text(c, "http-client.private.env.json（仅存钥匙串引用，自动 .gitignore）").FontSize(12).FontWeight(600).TextColor(p.Yellow)
						ui.Text(c, string(b2)).Font("monospace").FontSize(11.5).TextColor(p.CodeTx).Padding(10).Radius(8).Background(p.BgCode).Border(1, p.Line)
					})
					return
				}

				if s.HTTPEnvMgrTab == "$runtime" {
					ui.Column(c).FillWidth().Gap(10).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "运行时变量（仅保存在内存，重启清空）").FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
							if widgets.Btn(c, p, widgets.BtnDanger, 24, "trash-2", "清空运行时变量", "").Clicked() {
								s.HTTPRuntime = map[string]string{}
								s.HTTPRuntimeSrc = map[string]string{}
							}
						})
						for k, v := range s.HTTPRuntime {
							ui.Row(c).Padding(6, 10).Radius(6).Background(p.BgCard).Border(1, p.Line).Gap(10).Children(func() {
								ui.Text(c, k).Font("monospace").FontSize(12).TextColor(p.SynField).Width(140)
								ui.Text(c, v).Font("monospace").FontSize(12).TextColor(p.Tx).Grow(1)
								ui.Text(c, "来源："+s.HTTPRuntimeSrc[k]).FontSize(11.5).TextColor(p.Tx3)
							})
						}
					})
					return
				}

				if s.HTTPEnvMgrTab == "$shared" {
					ui.Column(c).FillWidth().Gap(10).Children(func() {
						ui.Text(c, "公共变量 ($shared · 所有环境共享，被环境同名变量覆盖)").FontSize(13).FontWeight(600).TextColor(p.Tx)
						keys := make([]string, 0, len(s.HTTPSharedVars))
						for k := range s.HTTPSharedVars {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						for _, k := range keys {
							key := k
							v := s.HTTPSharedVars[key]
							ui.Row(c).Padding(6, 10).Radius(6).Background(p.BgCard).Border(1, p.Line).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, key).Font("monospace").FontSize(12).TextColor(p.SynField).Width(140)
								ui.Text(c, v.Value).Font("monospace").FontSize(12).TextColor(p.Tx).Grow(1)
								if widgets.IconBtn(c, p, "trash-2", "删除", 20, p.Red, false).Clicked() {
									delete(s.HTTPSharedVars, key)
								}
							})
						}
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.TextInput(c, &s.HTTPNewVarName).Placeholder("变量名").Width(140).Label("公共变量名")
							ui.TextInput(c, &s.HTTPNewVarVal).Placeholder("变量值").Grow(1).Label("公共变量值")
							if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", "添加", "").Clicked() {
								if k := strings.TrimSpace(s.HTTPNewVarName); k != "" {
									if s.HTTPSharedVars == nil {
										s.HTTPSharedVars = map[string]httpc.VarValue{}
									}
									s.HTTPSharedVars[k] = httpc.VarValue{Value: s.HTTPNewVarVal}
									s.HTTPNewVarName = ""
									s.HTTPNewVarVal = ""
								}
							}
						})
					})
					return
				}

				for i := range s.HTTPEnvs {
					if s.HTTPEnvs[i].Name != s.HTTPEnvMgrTab {
						continue
					}
					envIdx := i
					env := &s.HTTPEnvs[i]
					ui.Column(c).FillWidth().Gap(10).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, env.Name).FontSize(14).FontWeight(600).TextColor(p.Tx).Grow(1)
							if widgets.Btn(c, p, widgets.BtnDefault, 24, "copy", "复制环境", "").Clicked() {
								cpVars := map[string]httpc.VarValue{}
								for k, v := range env.Vars {
									cpVars[k] = v
								}
								cpName := env.Name + "-copy"
								s.HTTPEnvs = append(s.HTTPEnvs, httpc.Environment{
									Name: cpName, Color: env.Color, Prefix: env.Prefix, Vars: cpVars,
								})
								s.HTTPEnvMgrTab = cpName
							}
							if len(s.HTTPEnvs) > 1 && !env.Production {
								if widgets.Btn(c, p, widgets.BtnDanger, 24, "trash-2", "删除", "").Clicked() {
									s.HTTPEnvs = append(s.HTTPEnvs[:envIdx], s.HTTPEnvs[envIdx+1:]...)
									s.HTTPEnvMgrTab = s.HTTPEnvs[0].Name
									return
								}
							}
						})
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "请求前缀").FontSize(12.5).TextColor(p.Tx2).Width(70)
							ui.TextInput(c, &env.Prefix).Grow(1).Label("请求前缀")
						})
						ui.Text(c, "实时拼接预览：POST /orders/10293/refund → "+strings.TrimRight(env.Prefix, "/")+"/orders/10293/refund").Font("monospace").FontSize(11.5).TextColor(p.Accent)
						ui.Text(c, "环境变量（机密变量只写钥匙串引用，界面始终显示 ••••）").FontSize(12).FontWeight(600).TextColor(p.Tx2)
						keys := make([]string, 0, len(env.Vars))
						for k := range env.Vars {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						for _, k := range keys {
							key := k
							v := env.Vars[key]
							disp := v.Value
							if v.Secret {
								disp = "••••  (keychain:" + v.KeychainRef + ")"
							}
							ui.Row(c).Padding(6, 10).Radius(6).Background(p.BgCard).Border(1, p.Line).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, key).Font("monospace").FontSize(12).TextColor(p.SynField).Width(130)
								ui.Text(c, disp).Font("monospace").FontSize(12).TextColor(p.Tx).Grow(1)
								if widgets.IconBtn(c, p, "lock", "切换机密标记", 20, func() ui.Color {
									if v.Secret {
										return p.Yellow
									}
									return p.Tx3
								}(), v.Secret).Clicked() {
									v.Secret = !v.Secret
									if v.Secret && v.KeychainRef == "" {
										v.KeychainRef = fmt.Sprintf("http.%s.%s", env.Name, key)
									}
									env.Vars[key] = v
								}
								if widgets.IconBtn(c, p, "trash-2", "删除变量", 20, p.Red, false).Clicked() {
									delete(env.Vars, key)
								}
							})
						}
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.TextInput(c, &s.HTTPNewVarName).Placeholder("新变量名").Width(130).Label("新环境变量名")
							ui.TextInput(c, &s.HTTPNewVarVal).Placeholder("变量值").Grow(1).Label("新环境变量值")
							if widgets.IconBtn(c, p, "lock", "标记为机密（存系统钥匙串）", 26, func() ui.Color {
								if s.HTTPNewVarSec {
									return p.Yellow
								}
								return p.Tx3
							}(), s.HTTPNewVarSec).Clicked() {
								s.HTTPNewVarSec = !s.HTTPNewVarSec
							}
							if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", "添加", "").Clicked() {
								if k := strings.TrimSpace(s.HTTPNewVarName); k != "" {
									if env.Vars == nil {
										env.Vars = map[string]httpc.VarValue{}
									}
									vv := httpc.VarValue{Value: s.HTTPNewVarVal, Secret: s.HTTPNewVarSec}
									if vv.Secret {
										ref := fmt.Sprintf("http.%s.%s", env.Name, k)
										vv.KeychainRef = ref
										_ = s.Vault.Set(ref, s.HTTPNewVarVal)
									}
									env.Vars[k] = vv
									s.HTTPNewVarName = ""
									s.HTTPNewVarVal = ""
									s.HTTPNewVarSec = false
								}
							}
						})
					})
					break
				}
			})
		})

		ui.Row(c).Height(38).FillWidth().Padding(0, 14).Gap(8).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, "优先级：动态变量 {{$uuid}} › 运行时变量 › 文件变量 @name › 环境变量 › 公共变量").FontSize(11.5).TextColor(p.Tx3).Grow(1)
			if widgets.Btn(c, p, widgets.BtnPrimary, 26, "", "完成", "").Clicked() {
				s.Modal = state.ModalNone
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func projectWorkspaceModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 480, 480, 540, i18n.L("项目与工作区 (IDEA)", "Projects & Workspaces"), func() {
		// IDEA New UI Project Switcher Header + Quick Open / Get from VCS Actions
		ui.Row(c).Height(44).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "folder-git-2", 15, p.Accent)
			ui.Text(c, i18n.L("项目", "Projects")).FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.Btn(c, p, widgets.BtnPrimary, 26, "folder-open", i18n.L("打开…", "Open…"), "").Clicked() {
				s.Modal = state.ModalNone
				s.ChooseAndOpenLocalProject()
			}
			if widgets.Btn(c, p, widgets.BtnDefault, 26, "git-branch", i18n.L("从 VCS 获取…", "Get from VCS…"), "").Clicked() {
				s.OpenProjTab = "git"
				s.CloneError = ""
				s.Modal = state.ModalOpenProject
			}
		})

		// Filter bar + Lock Workspace toggle
		ui.Row(c).Height(40).FillWidth().Padding(0, 12).Gap(8).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.SearchBox(c, p, &s.ProjectMenuQuery, i18n.L("搜索项目或路径…", "Search projects or paths…"), 26)
			lockLbl := i18n.L("锁定工作区", "Lock")
			if s.Win.Locked {
				lockLbl = i18n.L("已锁定", "Locked")
			}
			if widgets.Btn(c, p, widgets.BtnGhost, 24, "lock", lockLbl, "").Clicked() {
				s.Win.Locked = !s.Win.Locked
			}
		})

		q := strings.ToLower(strings.TrimSpace(s.ProjectMenuQuery))
		closedRecent := s.ClosedRecentProjects()
		ui.Scroll(c).Grow(1).FillWidth().Padding(8).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				if len(s.Projects) == 0 && len(closedRecent) == 0 {
					ui.Column(c).FillWidth().Padding(32, 16).Center().Gap(10).Children(func() {
						widgets.Icon(c, "folder-open", 28, p.Tx3)
						ui.Text(c, i18n.L("尚未打开任何项目", "No Projects Opened Yet")).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
						ui.Text(c, i18n.L("点击上方「打开…」选择本地文件夹，或「从 VCS 获取…」直接克隆 Git 仓库", "Click \"Open…\" to pick a local folder, or \"Get from VCS…\" to clone from Git")).FontSize(12).TextColor(p.Tx3)
					})
					return
				}
				if len(s.Projects) > 0 {
					ui.Text(c, fmt.Sprintf(i18n.L("当前已打开 (%d)", "Open Projects (%d)"), len(s.Projects))).
						FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(2, 6)
				}
				for _, pr := range s.Projects {
					proj := pr
					if q != "" && !strings.Contains(strings.ToLower(proj.Name+" "+proj.Path+" "+proj.Branch), q) {
						continue
					}
					ui.Column(c).FillWidth().Gap(2).Padding(4).Radius(8).Background(p.BgCard).Border(1, p.Line).Children(func() {
						ui.Row(c).FillWidth().Padding(6, 8).Gap(8).AlignItems(ui.Center).Children(func() {
							widgets.ProjTile(c, proj.Abbr, proj.Color, 22)
							ui.Column(c).Grow(1).Gap(1).MinWidth(0).Children(func() {
								ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
									ui.Text(c, proj.Name).FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine()
									if proj.Branch != "" {
										widgets.Chip(c, p, "git-branch", proj.Branch, p.Tx2, p.BgHover)
									}
								})
								if proj.Path != "" {
									ui.Text(c, state.ShortProjectPath(proj.Path)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
								}
							})
							if widgets.IconBtn(c, p, "x", i18n.L("关闭项目", "Close Project"), 22, p.Tx3, false).Clicked() {
								s.CloseProject(proj.ID)
							}
						})
						for _, ws := range s.Workspaces {
							if ws.Project != proj.ID {
								continue
							}
							w := ws
							cur := s.Win.Workspace == w.ID
							row := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8, 0, 32).Radius(6).
								AlignItems(ui.Center).Justify(ui.Start).Gap(7).Cursor(ui.CursorPointer).Label(string(w.ID))
							if cur {
								row.Background(p.AccentSoft)
							} else if row.Hovered() {
								row.Background(p.BgHover)
							}
							ic := "laptop"
							if w.Kind == workspace.KindWorktree {
								ic = "git-fork"
							} else if w.Kind == workspace.KindCloud {
								ic = "cloud"
							}
							row.Children(func() {
								widgets.Icon(c, ic, 13, p.Tx2)
								ui.Text(c, w.Name).FontSize(12.5).TextColor(p.Tx)
								ui.Text(c, w.Branch).Font("monospace").FontSize(11.5).TextColor(p.Tx3).Grow(1)
								if cur {
									widgets.Icon(c, "check", 13, p.Accent)
								}
							})
							if row.Clicked() {
								s.SwitchWorkspace(w.ID)
								s.RefreshGitAsync(true)
								s.Modal = state.ModalNone
							}
						}
					})
				}

				if len(closedRecent) > 0 {
					ui.Row(c).FillWidth().Padding(6, 6, 2, 6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, fmt.Sprintf(i18n.L("近期打开的项目 (%d)", "Recent Projects (%d)"), len(closedRecent))).
							FontSize(11).FontWeight(600).TextColor(p.Tx3).Grow(1)
						if widgets.Btn(c, p, widgets.BtnGhost, 20, "trash-2", i18n.L("清空", "Clear"), "").Clicked() {
							s.ClearRecentProjects()
						}
					})
					for _, item := range closedRecent {
						rp := item
						if q != "" && !strings.Contains(strings.ToLower(rp.Name+" "+rp.Path+" "+rp.Branch+" "+rp.Lang), q) {
							continue
						}
						c.Key("recent-pm-" + rp.Path)
						ui.Row(c).FillWidth().Padding(4, 6).Radius(8).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
							openBtn := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(4, 4).Radius(6).
								Justify(ui.Start).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(rp.Name)
							if openBtn.Hovered() {
								openBtn.Background(p.BgHover)
							}
							openBtn.Children(func() {
								widgets.ProjTile(c, rp.Abbr, rp.Color, 22)
								ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
									ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
										ui.Text(c, rp.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
										if rp.Branch != "" {
											widgets.Chip(c, p, "git-branch", rp.Branch, p.Tx2, p.BgHover)
										} else if rp.Lang != "" {
											widgets.Tag(c, p, rp.Lang, p.Tx3, p.Line, p.BgSide)
										}
										ui.Spacer(c)
										if rel := state.FormatRelativeTime(rp.LastOpened); rel != "" {
											ui.Text(c, rel).FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
										}
									})
									ui.Text(c, state.ShortProjectPath(rp.Path)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
								})
							})
							if openBtn.Clicked() {
								if err := s.OpenLocalProject(rp.Path); err != nil {
									s.Toast("err", err.Error())
								} else {
									s.Modal = state.ModalNone
								}
							}
							pinCol := p.Tx3
							if rp.Pinned {
								pinCol = p.Accent
							}
							if widgets.IconBtn(c, p, "pin", i18n.L("固定/取消固定", "Pin / Unpin"), 22, pinCol, rp.Pinned).Clicked() {
								s.TogglePinRecentProject(rp.Path)
							}
							if widgets.IconBtn(c, p, "x", i18n.L("从近期列表移除", "Remove from Recent"), 22, p.Tx3, false).Clicked() {
								s.RemoveRecentProject(rp.Path)
							}
						})
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func layoutPresetModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 260, 236, 340, i18n.L("布局预设", "Layout Presets"), func() {
		ui.Column(c).FillWidth().Padding(10).Gap(4).Children(func() {
			ui.Text(c, i18n.L("布局预设", "Layout Presets")).FontSize(12).FontWeight(600).TextColor(p.Tx3).Padding(2, 8)
			if s.Layout.IDEDisabled {
				ui.Column(c).FillWidth().Padding(8).Gap(8).Radius(8).Background(p.BgSoft).Border(1, p.Line).Children(func() {
					ui.Text(c, i18n.L("IDE 与调试模块已关闭（保留目录树、文件查看与 Git）", "IDE & Debug disabled (Files & Git preserved)")).FontSize(12).TextColor(p.Tx2)
					if widgets.Btn(c, p, widgets.BtnAccent, 26, "code-xml", i18n.L("重新启用完整 IDE 模块", "Re-enable Full IDE Module"), "").Clicked() {
						s.SetIDEDisabled(false)
						s.Modal = state.ModalNone
						s.Toast("ok", i18n.L("已重新启用完整 IDE 模块", "Full IDE module re-enabled"))
					}
				})
				return
			}
			presets := []struct{ id, icon, label string }{
				{"agent", "bot-message-square", i18n.L("Agent 优先", "Agent First")},
				{"balanced", "columns-2", i18n.L("均衡", "Balanced")},
				{"ide", "panel-left-close", i18n.L("IDE 优先", "IDE First")},
				{"debug", "bug", i18n.L("调试布局", "Debug Layout")},
				{"focus", "message-square", i18n.L("专注对话", "Chat Focus")},
				{"reset", "rotate-ccw", i18n.L("恢复默认布局", "Reset Default Layout")},
			}
			for _, pr := range presets {
				item := pr
				b := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 10).Radius(7).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(item.label)
				if b.Hovered() {
					b.Background(p.BgHover)
				}
				b.Children(func() {
					widgets.Icon(c, item.icon, 14, p.Tx2)
					ui.Text(c, item.label).FontSize(13).TextColor(p.Tx)
				})
				if b.Clicked() {
					s.Layout.ApplyPreset(item.id)
					s.SaveLayout()
					s.Modal = state.ModalNone
				}
			}
			widgets.HSep(c, p)
			b := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 10).Radius(7).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(i18n.L("关闭 IDE 模块…", "Disable IDE Module…"))
			if b.Hovered() {
				b.Background(p.BgHover)
			}
			b.Children(func() {
				widgets.Icon(c, "power-off", 14, p.Tx3)
				ui.Text(c, i18n.L("关闭 IDE 与调试（保留文件与 Git）", "Disable IDE & Debug (Keep Files & Git)")).FontSize(12.5).TextColor(p.Tx2)
			})
			if b.Clicked() {
				s.SetIDEDisabled(true)
				s.Modal = state.ModalNone
				s.Toast("ok", i18n.L("已关闭 IDE 与调试功能，保留目录树、文件查看与 Git（可在「设置 › 窗口布局」重新开启）", "IDE & Debug disabled (Files & Git preserved). Re-enable anytime in Settings › Window Layout."))
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func agentPickerModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 360, 420, 460, i18n.L("选择 Agent", "Select Agent"), func() {
		ui.Row(c).Height(38).FillWidth().Padding(0, 14).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			widgets.Icon(c, "bot", 14, p.Accent)
			ui.Text(c, i18n.L("选择 Agent (CLI / 接入源)", "Select Agent (CLI / Provider)")).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(8).Children(func() {
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				for _, kind := range []struct{ k, lbl string }{
					{"cli", i18n.L("CLI Agent", "CLI Agents")},
					{"api", i18n.L("自定义 API", "Custom APIs")},
				} {
					hasKind := false
					for _, pv := range s.Providers {
						if pv.Kind == kind.k {
							hasKind = true
							break
						}
					}
					if !hasKind {
						continue
					}
					ui.Text(c, kind.lbl).FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(4, 8, 2, 8)
					for _, pv := range s.Providers {
						if pv.Kind != kind.k {
							continue
						}
						prov := pv
						if prov.Status == "missing" && prov.Kind == "cli" {
							ui.Row(c).Height(34).FillWidth().Padding(0, 8).Radius(7).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
								widgets.PvDot(c, prov.Letter, prov.Color, 17)
								ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
									ui.Text(c, prov.Name).FontSize(12.5).TextColor(p.Tx2).SingleLine().Ellipsis("…")
									ui.Text(c, prov.Cmd+" · "+i18n.L("未安装", "Not installed")).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine()
								})
								btnLbl := i18n.L("安装", "Install")
								if prov.Updating {
									btnLbl = i18n.L("安装中…", "Installing…")
								}
								if widgets.Btn(c, p, widgets.BtnAccent, 22, "download", btnLbl, "").Clicked() && !prov.Updating {
									s.SettingsPage = "models"
									s.Modal = state.ModalSettings
									s.RunCLIInstallOrUpdate(prov.ID, false)
								}
							})
							continue
						}
						sel := s.ActiveProv == prov.ID
						row := ui.Row(c).Height(36).FillWidth().Padding(0, 6).Radius(7).AlignItems(ui.Center).Gap(4)
						if sel {
							row.Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.35))
						} else if row.Hovered() {
							row.Background(p.BgHover)
						}
						row.Children(func() {
							b := ui.ButtonBase(c).Grow(1).FillHeight().Padding(0, 4).Justify(ui.Start).AlignItems(ui.Center).Gap(8).
								Cursor(ui.CursorPointer).Label(prov.Name)
							b.Children(func() {
								widgets.PvDot(c, prov.Letter, prov.Color, 18)
								ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
									ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
										ui.Text(c, prov.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
										if prov.Version != "" {
											ui.Text(c, "v"+strings.TrimPrefix(prov.Version, "v")).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine()
										}
									})
									sub := fmt.Sprintf(i18n.L("%d 个可用模型 · %s", "%d models · %s"), len(prov.Models), prov.Protocol)
									ui.Text(c, sub).FontSize(10.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
								})
								if sel {
									widgets.Icon(c, "check", 14, p.Accent)
								}
							})
							if b.Clicked() {
								s.SelectAgentProvider(prov.ID)
								s.Modal = state.ModalNone
							}
							if prov.Kind == "cli" {
								if widgets.IconBtn(c, p, "key-round", i18n.L("打开终端登录 ", "Sign in ")+prov.Name, 24, p.Tx2, false).Clicked() {
									s.OpenCLILoginInTerminal(prov.ID)
								}
							}
						})
					}
				}
			})
		})
		ui.Row(c).Height(38).FillWidth().Padding(0, 10).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "settings-2", i18n.L("管理 Agent 与 CLI…", "Manage Agents & CLIs…"), "").Clicked() {
				s.SettingsPage = "models"
				s.Modal = state.ModalSettings
			}
			ui.Spacer(c)
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "cpu", i18n.L("选择模型…", "Models…"), "").Clicked() {
				s.Modal = state.ModalModelMenu
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func modelPickerModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	prov := s.ProviderByID(s.ActiveProv)
	// Lazy first-time live model sync for installed CLIs in interactive desktop runs
	if prov != nil && prov.Kind == "cli" && prov.Status == "ok" && !prov.ModelsProbed && !prov.ModelsLoading && (s.OnChange != nil || s.RunOnUI != nil) {
		switch prov.ID {
		case "antigravity", "ollama", "opencode":
			s.RefreshProviderModelsAsync(prov.ID, false)
		}
	}

	title := i18n.L("选择模型", "Select Model")
	if prov != nil {
		title = prov.Name + " · " + i18n.L("选择模型", "Models")
	}
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 370, 380, 480, title, func() {
		ui.Row(c).Height(40).FillWidth().Padding(0, 12).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			if prov != nil {
				widgets.PvDot(c, prov.Letter, prov.Color, 16)
				ui.Text(c, prov.Name).FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
				ui.Text(c, fmt.Sprintf("· %s (%d)", i18n.L("模型", "Models"), len(prov.Models))).FontSize(11.5).TextColor(p.Tx3).SingleLine().Grow(1)
				if prov.Kind == "cli" && prov.Status == "ok" {
					refTip := i18n.L("从本机 CLI 拉取最新可用模型", "Sync live models from local CLI")
					if prov.ModelsLoading {
						refTip = i18n.L("正在拉取模型列表…", "Fetching models…")
					}
					if widgets.IconBtn(c, p, "refresh-cw", refTip, 22, func() ui.Color {
						if prov.ModelsLoading {
							return p.Accent
						}
						return p.Tx2
					}(), prov.ModelsLoading).Clicked() {
						s.RefreshProviderModelsAsync(prov.ID, true)
					}
				}
			} else {
				ui.Text(c, i18n.L("选择模型", "Select Model")).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
			}
			widgets.Kbd(c, p, "⌃⌥M", false)
		})

		// Search / custom model ID bar
		if prov != nil {
			ui.Row(c).FillWidth().Padding(7, 10, 6, 10).Gap(6).Background(p.BgPanel).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Icon(c, "search", 12.5, p.Tx3)
				ui.TextInput(c, &s.ModelFilter).Placeholder(i18n.L("搜索模型（如 neon）或输入自定义模型 ID…", "Filter models (e.g. neon) or type custom model ID…")).
					FontSize(12).TextColor(p.Tx).Grow(1).MinWidth(0).Label(i18n.L("筛选模型", "Filter Models"))
				if s.ModelFilter != "" {
					if widgets.IconBtn(c, p, "x", i18n.L("清空筛选", "Clear Filter"), 18, p.Tx3, false).Clicked() {
						s.ModelFilter = ""
					}
				}
			})
			if prov.ModelsLoading || prov.ModelsStatus != "" {
				ui.Row(c).FillWidth().Padding(4, 12).Gap(6).Background(p.BgSoft).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
					if prov.ModelsLoading {
						widgets.StatusDot(c, p, "running")
					} else {
						widgets.Icon(c, "check", 11, p.Green)
					}
					ui.Text(c, prov.ModelsStatus).FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
				})
			}
		}

		ui.Scroll(c).Grow(1).FillWidth().Padding(8).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				if prov == nil || len(prov.Models) == 0 {
					ui.Text(c, i18n.L("当前 Agent 暂无可选模型，请先切换 Agent 或在设置中添加模型", "No models for active Agent — switch Agent or configure in Settings")).
						FontSize(12).TextColor(p.Tx3).Padding(12, 8)
				} else {
					q := strings.ToLower(strings.TrimSpace(s.ModelFilter))
					exactMatch := false
					shown := 0
					for _, m := range prov.Models {
						mod := m
						if q != "" {
							if strings.EqualFold(mod.ID, q) {
								exactMatch = true
							}
							if !strings.Contains(strings.ToLower(mod.Label), q) && !strings.Contains(strings.ToLower(mod.ID), q) {
								continue
							}
						}
						shown++
						sel := s.ActiveModel == mod.ID
						b := ui.ButtonBase(c).Height(34).FillWidth().Padding(0, 10).Radius(7).AlignItems(ui.Center).Gap(8).
							Cursor(ui.CursorPointer).Label(mod.Label)
						if sel {
							b.Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.35))
						} else if b.Hovered() {
							b.Background(p.BgHover)
						}
						b.Children(func() {
							widgets.Icon(c, "cpu", 13.5, func() ui.Color {
								if sel {
									return p.Accent
								}
								return p.Tx2
							}())
							ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
								ui.Text(c, mod.Label).FontSize(12.5).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…")
								subID := mod.ResolveForEffort(agent.Effort(s.ActiveEffort))
								if subID != "" && subID != mod.Label {
									ui.Text(c, subID).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine().Ellipsis("…")
								}
							})
							if len(mod.EffortVariants) > 0 {
								tiers := formatEffortTiers(mod.EffortVariants)
								if tiers != "" {
									ui.Text(c, tiers).FontSize(10).TextColor(p.Tx3).SingleLine().Shrink(0)
								}
							}
							if sel {
								widgets.Icon(c, "check", 14, p.Accent)
							}
						})
						if b.Clicked() {
							s.SelectModelForActiveAgent(mod.ID)
							s.ModelFilter = ""
							s.Modal = state.ModalNone
						}
					}
					if q != "" && shown == 0 {
						ui.Text(c, i18n.L("未在列表中找到匹配模型，可直接点击下方使用自定义 ID", "No matching preset — click below to use as custom model ID")).
							FontSize(11.5).TextColor(p.Tx3).Padding(8, 8, 4, 8)
					}
					if rawQ := strings.TrimSpace(s.ModelFilter); rawQ != "" && !exactMatch {
						cb := ui.ButtonBase(c).Height(34).FillWidth().Padding(0, 10).Radius(7).Background(p.AccentWeak).
							Border(1, p.Accent.Alpha(0.30)).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).
							Label(i18n.L("使用自定义模型 ID：", "Use custom model ID: ") + rawQ)
						if cb.Hovered() {
							cb.Background(p.AccentSoft)
						}
						cb.Children(func() {
							widgets.Icon(c, "plus", 13.5, p.Accent)
							ui.Text(c, i18n.L("使用自定义模型：", "Use custom model: ")+rawQ).Font("monospace").FontSize(11.5).FontWeight(500).TextColor(p.Accent).SingleLine().Ellipsis("…").Grow(1)
						})
						if cb.Clicked() {
							s.SelectCustomModelForActiveAgent(rawQ)
							s.Modal = state.ModalNone
						}
					}
				}
			})
		})
		ui.Row(c).Height(38).FillWidth().Padding(0, 10).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Gap(6).Children(func() {
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "bot", i18n.L("切换 Agent…", "Switch Agent…"), "").Clicked() {
				s.ModelFilter = ""
				s.Modal = state.ModalAgentMenu
			}
			ui.Spacer(c)
			if widgets.Btn(c, p, widgets.BtnGhost, 26, "settings-2", i18n.L("管理接入…", "Manage…"), "").Clicked() {
				s.ModelFilter = ""
				s.SettingsPage = "models"
				s.Modal = state.ModalSettings
			}
		})
	})
	if closed {
		s.ModelFilter = ""
		s.Modal = state.ModalNone
	}
}

func formatEffortTiers(v map[string]string) string {
	var parts []string
	for _, item := range [][2]string{
		{"low", i18n.L("低", "L")},
		{"medium", i18n.L("中", "M")},
		{"high", i18n.L("高", "H")},
		{"xhigh", i18n.L("极", "XH")},
	} {
		if v[item[0]] != "" {
			parts = append(parts, item[1])
		}
	}
	return strings.Join(parts, "·")
}

func effortPickerModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	curModel, hasModel := s.ModelInfoByID(s.ActiveProv, s.ActiveModel)
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 330, 260, 350, "推理强度", func() {
		ui.Column(c).FillWidth().Padding(10).Gap(4).Children(func() {
			ui.Text(c, i18n.L("推理强度（也可在输入框输入 /low /medium /high /max）", "Reasoning Effort (or type /low /medium /high /max)")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Padding(2, 8)
			for _, ef := range [][3]string{
				{"低", i18n.L("最快，适合简单修改", "Fastest, best for quick edits"), "/low"},
				{"中", i18n.L("速度与质量均衡", "Balanced speed and depth"), "/medium"},
				{"高", i18n.L("默认，适合复杂功能与调试", "Default, great for features & debugging"), "/high"},
				{"极高", i18n.L("深度推理，适合架构级改动", "Deepest reasoning for architecture changes"), "/max"},
			} {
				lvl, desc, cmd := ef[0], ef[1], ef[2]
				supported := !hasModel || curModel.SupportsEffort(agent.Effort(lvl))
				mappedID := ""
				if hasModel && len(curModel.EffortVariants) > 0 {
					mappedID = curModel.ResolveForEffort(agent.Effort(lvl))
				}
				b := ui.ButtonBase(c).FillWidth().Padding(7, 10).Radius(7).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(lvl)
				if s.ActiveEffort == lvl {
					b.Background(p.AccentSoft)
				} else if b.Hovered() {
					b.Background(p.BgHover)
				}
				b.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
							lblCol := p.Tx
							if !supported {
								lblCol = p.Tx3
							}
							ui.Text(c, lvl).FontSize(13).FontWeight(600).TextColor(lblCol).SingleLine()
							if mappedID != "" {
								subTxt := mappedID
								if !supported {
									subTxt = i18n.L("将回退到 ", "→ ") + mappedID
								}
								ui.Text(c, subTxt).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine().Ellipsis("…")
							}
						})
						ui.Text(c, desc).FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…")
					})
					widgets.Kbd(c, p, cmd, false)
					if s.ActiveEffort == lvl {
						widgets.Icon(c, "check", 14, p.Accent)
					}
				})
				if b.Clicked() {
					s.ActiveEffort = lvl
					s.Modal = state.ModalNone
				}
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func permPickerModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 410, 320, 380, i18n.L("Agent 模式与权限", "Agent Mode & Permissions"), func() {
		ui.Column(c).FillWidth().Padding(10).Gap(4).Children(func() {
			ui.Row(c).FillWidth().Padding(2, 8, 4, 8).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, i18n.L("交互与权限模式", "Interaction & Permission Mode")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).Grow(1)
				widgets.Kbd(c, p, "⇧Tab", false)
			})
			modes := []struct {
				key   string
				icon  string
				label string
				desc  string
				cmd   string
				col   ui.Color
				sel   bool
			}{
				{"auto", "shield-check", i18n.L("自动 (Auto · 默认)", "Auto (Default)"), i18n.L("自动批准代码改动与本地安全命令，推送与生产资源仍需批准", "Auto-approves edits & safe commands; push & prod still ask"), "/auto", p.Green, !s.PlanMode && s.ActivePerm == policy.Auto},
				{"plan", "map", i18n.L("规划模式 (Plan)", "Plan Mode"), i18n.L("先制定分步计划，确认后再修改代码", "Create a plan first before editing files"), "/plan", p.Purple, s.PlanMode},
				{"code", "shield", i18n.L("需批准 (Ask)", "Ask"), i18n.L("编辑文件自动；命令、网络与推送需批准", "Ask before commands, network, and push"), "/code", p.Tx, !s.PlanMode && s.ActivePerm == policy.AskMode},
				{"ask", "eye", i18n.L("只读问答 (Read-only)", "Read-only Ask"), i18n.L("只能读取文件、分析与回答，不修改代码", "Read & analyze only, never modify files"), "/ask", p.Cyan, !s.PlanMode && s.ActivePerm == policy.ReadOnly},
				{"full", "shield-off", i18n.L("完全访问 (Full Access)", "Full Access"), i18n.L("不再询问本地操作（生产写操作仍不可关闭）", "Skip local prompts (prod writes stay gated)"), "/full", p.Red, !s.PlanMode && s.ActivePerm == policy.FullAccess},
			}
			for _, it := range modes {
				item := it
				b := ui.ButtonBase(c).FillWidth().Padding(7, 10).Radius(7).AlignItems(ui.Center).Gap(9).Cursor(ui.CursorPointer).Label(item.label)
				if item.sel {
					b.Background(p.AccentSoft)
				} else if b.Hovered() {
					b.Background(p.BgHover)
				}
				b.Children(func() {
					widgets.Icon(c, item.icon, 15, item.col)
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, item.label).FontSize(12.5).FontWeight(600).TextColor(item.col).SingleLine()
						ui.Text(c, item.desc).FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
					})
					widgets.Kbd(c, p, item.cmd, false)
					if item.sel {
						widgets.Icon(c, "check", 14, p.Accent)
					}
				})
				if b.Clicked() {
					s.SetAgentMode(item.key)
					s.Modal = state.ModalNone
					s.ComposerFocus = true
				}
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func notificationsModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 400, 380, 440, "通知中心", func() {
		ui.Row(c).Height(40).FillWidth().Padding(0, 14).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			widgets.Icon(c, "bell", 15, p.Accent)
			ui.Text(c, "通知中心").FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.Btn(c, p, widgets.BtnGhost, 24, "", "全部已读", "").Clicked() {
				for _, it := range s.Inbox {
					it.Unread = false
				}
			}
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(8).Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for _, item := range s.Inbox {
					it := item
					row := ui.ButtonBase(c).FillWidth().Padding(8, 10).Radius(8).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(it.Title)
					if row.Hovered() {
						row.Background(p.BgHover)
					}
					row.Children(func() {
						ic, col := "circle-check", p.Green
						if !it.OK {
							ic, col = "triangle-alert", p.Yellow
						}
						widgets.Icon(c, ic, 15, col)
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, it.Title).FontSize(12.5).TextColor(p.Tx)
							ui.Text(c, it.Source+" · "+it.Time).FontSize(11).TextColor(p.Tx3)
						})
					})
					if row.Clicked() {
						it.Unread = false
						if it.ThreadID != "" {
							s.Layout.AgentCollapsed = false
							s.OpenThread(it.ThreadID)
						}
						s.Modal = state.ModalNone
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func wsResourcesModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 460, 360, 440, "工作区与语言服务分档", func() {
		ui.Row(c).Height(42).FillWidth().Padding(0, 14).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			widgets.Icon(c, "layers", 15, p.Accent)
			ui.Text(c, "工作区与语言服务资源分档（常驻 / 保持 / 休眠）").FontSize(13).FontWeight(600).TextColor(p.Tx)
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(10).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				for _, ws := range s.Workspaces {
					w := ws
					tierLbl, tierCol := "休眠 (缓存索引)", p.Tx3
					if w.Tier == workspace.TierCurrent {
						tierLbl, tierCol = "当前常驻", p.Green
					} else if w.Tier == workspace.TierWarm {
						tierLbl, tierCol = "保持运行", p.Accent
					}
					ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, w.Project+" · "+w.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
							ui.Text(c, w.Branch+" · "+w.Dir).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
						})
						widgets.Chip(c, p, "", tierLbl, tierCol, tierCol.Alpha(0.14))
						if w.MemMB > 0 {
							ui.Text(c, fmt.Sprintf("%d MB", w.MemMB)).Font("monospace").FontSize(11).TextColor(p.Tx2)
						}
					})
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func contextMenuModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	estH := float32(16)
	if s.ContextMenuTitle != "" {
		estH += 24
	}
	for _, it := range s.ContextMenuItems {
		switch {
		case it.Sep:
			estH += 9
		case it.Header != "":
			estH += 22
		default:
			estH += 30
		}
	}
	closed := widgets.AnchoredPopup(c, p, s.ContextMenuX, s.ContextMenuY, s.ContextMenuAnchored, 276, estH, 520, s.ContextMenuTitle, func() {
		ui.Scroll(c).FillWidth().MaxHeight(504).Padding(6).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				if s.ContextMenuTitle != "" {
					ui.Text(c, s.ContextMenuTitle).FontSize(11).FontWeight(600).TextColor(p.Tx3).Padding(2, 8, 5, 8).SingleLine().Ellipsis("…")
				}
				for _, item := range s.ContextMenuItems {
					it := item
					if it.Sep {
						widgets.HSep(c, p)
						continue
					}
					if it.Header != "" {
						ui.Text(c, it.Header).FontSize(10.5).FontWeight(600).TextColor(p.Tx3).Padding(4, 8, 2, 8)
						continue
					}
					b := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).
						Justify(ui.Start).AlignItems(ui.Center).Gap(8).Label(it.Label)
					if !it.Disabled {
						b.Cursor(ui.CursorPointer)
						if b.Hovered() {
							b.Background(p.BgHover)
						}
					} else {
						b.Opacity(0.45)
					}
					fg := p.Tx
					if it.Danger {
						fg = p.Red
					} else if it.Accent {
						fg = p.Accent
					}
					b.Children(func() {
						if it.Icon != "" {
							widgets.Icon(c, it.Icon, 13.5, fg)
						}
						ui.Text(c, it.Label).FontSize(12.5).TextColor(fg).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						if it.Hint != "" {
							ui.Text(c, it.Hint).FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
						}
						if it.Kbd != "" {
							widgets.Kbd(c, p, it.Kbd, false)
						}
						if it.Checked {
							widgets.Icon(c, "check", 13, p.Accent)
						}
					})
					if b.Clicked() && !it.Disabled {
						s.Modal = state.ModalNone
						if it.OnClick != nil {
							it.OnClick()
						}
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func reviewCommentModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 480, 0, "添加行内审查评论", func() {
		ui.Column(c).FillWidth().Padding(16).Gap(10).Children(func() {
			ui.Text(c, fmt.Sprintf("审查评论 · %s:%d", s.ReviewTargetFile, s.ReviewTargetLine)).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.TextArea(c, &s.ReviewDraftText).Height(90).FillWidth().AutoFocus().Placeholder("写下修改意见，稍后可汇总发送给 Agent…").Label("审查评论内容")
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "message-square-plus", "保存评论", "").Clicked() {
					if strings.TrimSpace(s.ReviewDraftText) != "" {
						s.ReviewComments = append(s.ReviewComments, state.ReviewComment{
							ID: fmt.Sprintf("rc_%d", len(s.ReviewComments)+1), File: s.ReviewTargetFile,
							Line: s.ReviewTargetLine, Author: "你", Text: strings.TrimSpace(s.ReviewDraftText),
						})
					}
					s.Modal = state.ModalNone
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func confirmProdModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 460, 0, s.ProdConfirmTitle, func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "shield-alert", 18, p.Red)
				ui.Text(c, s.ProdConfirmTitle).FontSize(14).FontWeight(600).TextColor(p.Red)
			})
			ui.Text(c, s.ProdConfirmDesc).FontSize(12.5).TextColor(p.Tx2)
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnDanger, 28, "shield-check", "确认执行并审计", "").Clicked() {
					fn := s.ProdConfirmFn
					s.Modal = state.ModalNone
					if fn != nil {
						fn()
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func sftpPreviewModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	e := s.SFTPPreview
	if e == nil {
		return
	}
	closed := widgets.ModalShell(c, p, 720, 480, "只读预览 · "+e.Name, func() {
		ui.Row(c).Height(42).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			widgets.Icon(c, "file-text", 15, p.Accent)
			ui.Text(c, s.SFTPPath+"/"+e.Name).Font("monospace").FontSize(12.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.IconBtn(c, p, "x", "关闭", 24, p.Tx2, false).Clicked() {
				s.Modal = state.ModalNone
			}
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(14).Background(p.BgCode).Children(func() {
			switch {
			case e.NoAccess:
				ui.Text(c, "权限不足（Permission denied · 仅 root 可读）").FontSize(13).TextColor(p.Red)
			case e.Binary:
				ui.Text(c, "二进制可执行文件不支持文本预览，可点击下载到本地。").FontSize(13).TextColor(p.Tx2)
			default:
				ui.Text(c, e.Content).Font("monospace").FontSize(12).TextColor(p.CodeTx)
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func newDBSourceModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	editing := s.DBEditID != ""
	title := i18n.L("新建数据源连接", "New Data Source")
	if editing {
		title = i18n.L("编辑数据源连接", "Edit Data Source")
	}
	closed := widgets.ModalShell(c, p, 560, 0, title, func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			// Header
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "database", 16, p.Accent)
				ui.Text(c, title).FontSize(14.5).FontWeight(600).TextColor(p.Tx)
				ui.Spacer(c)
				ui.Text(c, i18n.L("密码仅存系统钥匙串", "Credentials stored in Keychain")).FontSize(11).TextColor(p.Tx3)
			})

			// Engine selector (DataGrip style)
			nextEngine := widgets.Segmented(c, p, s.NewDBEngine, 26, []widgets.SegItem{
				{ID: "PostgreSQL", Label: "PostgreSQL"},
				{ID: "MySQL", Label: "MySQL"},
				{ID: "Redis", Label: "Redis"},
				{ID: "ClickHouse", Label: "ClickHouse"},
				{ID: "SQLite", Label: "SQLite"},
			}, false)
			if nextEngine != s.NewDBEngine {
				s.SwitchNewDBEngine(nextEngine)
			}

			// Name + Environment
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.End).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, i18n.L("连接名称", "Connection Name")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewDBName).Placeholder(i18n.L("例如 orders@local / cache@dev", "e.g. orders@local")).FillWidth().Label("连接名称")
				})
				ui.Column(c).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, i18n.L("环境标签", "Environment")).FontSize(11.5).TextColor(p.Tx2)
					nextEnv := widgets.Segmented(c, p, s.NewDBEnv, 28, []widgets.SegItem{
						{ID: "local", Label: "local"},
						{ID: "staging", Label: "staging"},
						{ID: "prod", Label: "prod"},
					}, false)
					if nextEnv != s.NewDBEnv {
						s.NewDBEnv = nextEnv
						if nextEnv == "prod" {
							s.NewDBReadOnly = true
						}
					}
				})
			})

			if s.NewDBEngine == "SQLite" {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, i18n.L("数据库文件路径", "SQLite File Path")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewDBDatabase).Placeholder("./data/app.db").FillWidth().Font("monospace").Label("数据库文件路径")
				})
			} else {
				// Host + Port
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, i18n.L("主机地址 (Host)", "Host")).FontSize(11.5).TextColor(p.Tx2)
						ui.TextInput(c, &s.NewDBHost).Placeholder("127.0.0.1").FillWidth().Font("monospace").Label("主机地址")
					})
					ui.Column(c).Width(104).Gap(4).Shrink(0).Children(func() {
						ui.Text(c, i18n.L("端口 (Port)", "Port")).FontSize(11.5).TextColor(p.Tx2)
						ui.TextInput(c, &s.NewDBPort).Placeholder("5432").FillWidth().Font("monospace").Label("端口")
					})
				})

				// Database + User
				ui.Row(c).FillWidth().Gap(10).Children(func() {
					dbLabel := i18n.L("数据库名 (Database)", "Database")
					if s.NewDBEngine == "Redis" {
						dbLabel = i18n.L("库索引 (DB Index)", "DB Index")
					}
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, dbLabel).FontSize(11.5).TextColor(p.Tx2)
						ui.TextInput(c, &s.NewDBDatabase).Placeholder("postgres").FillWidth().Font("monospace").Label("数据库名")
					})
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						ui.Text(c, i18n.L("用户名 (User)", "User")).FontSize(11.5).TextColor(p.Tx2)
						ui.TextInput(c, &s.NewDBUser).Placeholder(i18n.L("可选", "Optional")).FillWidth().Font("monospace").Label("用户名")
					})
				})

				// Password
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, i18n.L("密码 (Password)", "Password")).FontSize(11.5).TextColor(p.Tx2)
					ui.TextInput(c, &s.NewDBPassword).Password().Placeholder(i18n.L("留空表示无密码或沿用钥匙串凭据", "Leave empty if no password")).FillWidth().Label("密码")
				})
			}

			// Read-only protection toggle
			roRow := ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(p.BgSoft).Border(1, p.Line).
				AlignItems(ui.Center).Gap(10)
			roRow.Children(func() {
				widgets.Icon(c, "lock", 14, func() ui.Color {
					if s.NewDBReadOnly || s.NewDBEnv == "prod" {
						return p.Green
					}
					return p.Tx3
				}())
				ui.Column(c).Grow(1).Gap(1).Children(func() {
					ui.Text(c, i18n.L("只读安全模式 (READ ONLY)", "Read-Only Protection")).FontSize(12).FontWeight(500).TextColor(p.Tx)
					sub := i18n.L("强制只读事务，拦截 INSERT / UPDATE / DELETE / DROP 误操作", "Enforces read-only queries and blocks mutating DML/DDL")
					if s.NewDBEnv == "prod" {
						sub = i18n.L("生产环境 (prod) 自动开启只读保护", "Automatically enforced for production connections")
					}
					ui.Text(c, sub).FontSize(11).TextColor(p.Tx3)
				})
				locked := s.NewDBEnv == "prod"
				val := s.NewDBReadOnly || locked
				if widgets.ToggleSwitch(c, p, val, "只读安全模式") && !locked {
					s.NewDBReadOnly = !s.NewDBReadOnly
				}
			})

			// Live test connection result banner
			if s.NewDBTestMsg != "" {
				bg := p.Red.Alpha(0.12)
				bd := p.Red.Alpha(0.4)
				fg := p.Red
				ic := "circle-x"
				if s.NewDBTestOK {
					bg = p.Green.Alpha(0.12)
					bd = p.Green.Alpha(0.4)
					fg = p.Green
					ic = "circle-check"
				}
				ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(bg).Border(1, bd).AlignItems(ui.Center).Gap(8).Children(func() {
					widgets.Icon(c, ic, 14, fg)
					ui.Text(c, s.NewDBTestMsg).FontSize(11.5).TextColor(fg).Grow(1)
				})
			}

			// Footer actions
			ui.Row(c).FillWidth().Gap(8).Margin(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "plug", i18n.L("测试连接", "Test Connection"), "").Clicked() {
					ok, msg := s.TestDraftDBConnection()
					if ok {
						s.Toast("ok", msg)
					} else {
						s.Toast("err", msg)
					}
				}
				ui.Spacer(c)
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				saveLbl := i18n.L("保存连接", "Save")
				if editing {
					saveLbl = i18n.L("更新连接", "Update")
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "save", saveLbl, "").Clicked() {
					s.SaveDBSource()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func writeGuardModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	wg := s.WriteGuard
	closed := widgets.ModalShell(c, p, 520, 0, "工作区写入保护", func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "shield-alert", 18, p.Yellow)
				ui.Text(c, "该工作区正在被另一个线程修改").FontSize(14).FontWeight(600).TextColor(p.Tx)
			})
			ui.Text(c, fmt.Sprintf("线程「%s」当前持有工作区 %s 的写入锁。为避免两个 Agent 同时修改同一目录导致冲突，请选择运行方式：",
				wg.HolderTitle, wg.TargetWS)).FontSize(12.5).LineHeight(1.5).TextColor(p.Tx2)

			choiceCard := func(icon, title, desc, choice string, primary bool) {
				b := ui.ButtonBase(c).FillWidth().Padding(10, 12).Radius(9).
					Border(1, func() ui.Color {
						if primary {
							return p.Accent
						}
						return p.Line2
					}()).Cursor(ui.CursorPointer).Label(title)
				if primary {
					b.Background(p.AccentWeak)
				} else if b.Hovered() {
					b.Background(p.BgHover)
				}
				b.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
						widgets.Icon(c, icon, 16, func() ui.Color {
							if primary {
								return p.Accent
							}
							return p.Tx2
						}())
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.Tx)
							ui.Text(c, desc).FontSize(11.5).TextColor(p.Tx3)
						})
					})
				})
				if b.Clicked() {
					s.ResolveWriteGuard(choice)
				}
			}
			choiceCard("git-fork", "在新 Worktree 中运行（推荐）", "立即创建独立 Git Worktree，互不干扰、并行完成改动", "worktree", true)
			choiceCard("clock", "排队等待", "将任务加入该工作区的写入队列，前一个线程结束后自动开始", "queue", false)
			choiceCard("eye", "仅只读运行", "本轮以只读模式查询代码与日志，不修改工作区文件", "readonly", false)

			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func parallelAttemptsModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 620, 0, "并行尝试多个方案", func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				widgets.Icon(c, "git-fork", 16, p.Accent)
				ui.Text(c, "并行尝试多个方案（自动为每个方案创建独立 Worktree）").FontSize(14).FontWeight(600).TextColor(p.Tx).Grow(1)
			})
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "方案数量").FontSize(12.5).TextColor(p.Tx2)
				cnt := fmt.Sprint(s.Parallel.Count)
				next := widgets.Segmented(c, p, cnt, 24, []widgets.SegItem{
					{ID: "2", Label: "2 个"},
					{ID: "3", Label: "3 个"},
					{ID: "4", Label: "4 个"},
				}, false)
				switch next {
				case "2":
					s.Parallel.Count = 2
				case "3":
					s.Parallel.Count = 3
				case "4":
					s.Parallel.Count = 4
				}
			})
			letters := []string{"A", "B", "C", "D"}
			models := []string{"claude-opus-5-5", "gpt-5-codex", "gemini-2.5-pro", "claude-sonnet-5-5"}
			for i := 0; i < s.Parallel.Count; i++ {
				idx := i
				ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Box(c).Size(22, 22).Radius(6).Background(p.AccentSoft).Center().Shrink(0).Children(func() {
						ui.Text(c, letters[idx]).FontSize(11.5).FontWeight(700).TextColor(p.Accent)
					})
					ui.TextInput(c, &s.Parallel.Ideas[idx]).Grow(1).Placeholder("方案 " + letters[idx] + " 思路…").Label("方案 " + letters[idx])
					curM := s.Parallel.Models[idx]
					if curM == "" {
						curM = models[idx%len(models)]
						s.Parallel.Models[idx] = curM
					}
					if widgets.Btn(c, p, widgets.BtnDefault, 24, "cpu", curM, "").Clicked() {
						// Cycle model
						for mi, m := range models {
							if m == curM {
								s.Parallel.Models[idx] = models[(mi+1)%len(models)]
								break
							}
						}
					}
				})
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "play", "开始并行尝试", "").Clicked() {
					s.LaunchParallelAttempts()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func attachWorkspaceModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	th := s.ActiveThread()
	if th == nil {
		s.Modal = state.ModalNone
		return
	}
	closed := widgets.ModalShell(c, p, 520, 440, "附加工作区到当前线程", func() {
		ui.Row(c).Height(42).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "link-2", 15, p.Accent)
			ui.Text(c, "为线程「"+th.Title+"」附加工作区").FontSize(13.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
			if widgets.IconBtn(c, p, "x", "关闭", 24, p.Tx2, false).Clicked() {
				s.Modal = state.ModalNone
			}
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(10).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ids := make([]string, 0, len(s.Workspaces))
				for id := range s.Workspaces {
					ids = append(ids, string(id))
				}
				sort.Strings(ids)
				for _, rawID := range ids {
					wsID := workspace.ID(rawID)
					if wsID == th.Workspace {
						continue
					}
					w := s.Workspaces[wsID]
					curMode := ""
					for _, a := range th.Attached {
						if a.Workspace == wsID {
							curMode = a.Mode
							break
						}
					}
					ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, w.Project+" › "+w.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx)
							ui.Text(c, w.Branch+" · "+w.Dir).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
						})
						roStyle := widgets.BtnDefault
						if curMode == "ro" {
							roStyle = widgets.BtnAccent
						}
						if widgets.Btn(c, p, roStyle, 24, "eye", "只读", "").Clicked() {
							s.AttachWorkspaceToActiveThread(wsID, "ro")
						}
						rwStyle := widgets.BtnDefault
						if curMode == "rw" {
							rwStyle = widgets.BtnPrimary
						}
						if widgets.Btn(c, p, rwStyle, 24, "pencil", "可写", "").Clicked() {
							s.AttachWorkspaceToActiveThread(wsID, "rw")
						}
						if curMode != "" {
							if widgets.IconBtn(c, p, "unlink", "移除附加", 24, p.Red, false).Clicked() {
								var next []workspace.AttachedRef
								for _, a := range th.Attached {
									if a.Workspace != wsID {
										next = append(next, a)
									}
								}
								th.Attached = next
								s.Toast("info", "已移除附加工作区 "+w.Project+" › "+w.Name)
							}
						}
					})
				}
			})
		})
		ui.Row(c).Height(38).FillWidth().Padding(0, 14).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "只读工作区允许 Agent 阅读与对照，可写工作区自动纳入写锁保护").FontSize(11.5).TextColor(p.Tx3).Grow(1)
			if widgets.Btn(c, p, widgets.BtnPrimary, 26, "", "完成", "").Clicked() {
				s.Modal = state.ModalNone
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func quickDefModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	symName := s.NavPopupSymbol
	filePath := ""
	startLine := 1
	startCol := 1
	excerpt := ""
	sourceBadge := ""
	if s.NavQuickDef != nil {
		symName = s.NavQuickDef.Name
		filePath = s.NavQuickDef.File
		startLine = s.NavQuickDef.Line
		startCol = s.NavQuickDef.Col
		excerpt = s.NavQuickDef.Excerpt
		sourceBadge = s.NavQuickDef.SourceBadge
	}
	if proj := s.ActiveProject(); filePath == "" && proj != nil {
		if symName == "" && len(proj.Symbols) > 0 {
			symName = proj.Symbols[0].Name
		}
		for _, sy := range proj.Symbols {
			if sy.Name == symName {
				filePath = sy.File
				startLine = sy.Line
				if body, ok := proj.ReadFile(sy.File); ok {
					lines := strings.Split(body, "\n")
					lo := max(0, sy.Line-1)
					hi := min(len(lines), lo+15)
					excerpt = strings.Join(lines[lo:hi], "\n")
				}
				break
			}
		}
	}
	if symName == "" {
		symName = i18n.L("未知符号", "Symbol")
	}
	if excerpt == "" {
		excerpt = i18n.L("// 未能加载该符号的源码片段", "// Source excerpt unavailable")
	}

	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 620, 360, 420, i18n.L("快速定义 · ", "Quick Definition · ")+symName, func() {
		ui.Row(c).Height(38).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			widgets.Icon(c, "square-function", 14, p.SynFn)
			ui.Text(c, symName).Font("monospace").FontSize(13).FontWeight(600).TextColor(p.Tx)
			if sourceBadge != "" {
				widgets.Chip(c, p, "", sourceBadge, p.Yellow, p.Yellow.Alpha(0.14))
			}
			if filePath != "" {
				ui.Text(c, fmt.Sprintf("%s:%d", filepath.Base(filePath), startLine)).Font("monospace").FontSize(11.5).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1)
			} else {
				ui.Spacer(c)
			}
			widgets.Kbd(c, p, "⌥Space", false)
		})
		ui.Scroll(c).MaxHeight(320).FillWidth().Padding(12, 14).Background(p.BgCode).Children(func() {
			ui.Text(c, excerpt).Font("monospace").FontSize(12).LineHeight(1.55).TextColor(p.CodeTx).Selectable()
		})
		ui.Row(c).Height(38).FillWidth().Padding(0, 14).Gap(8).Background(p.BgSide).
			BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.L("Esc 关闭 · 最多显示 15 行源码片段", "Esc to close · up to 15 source lines")).FontSize(11.5).TextColor(p.Tx3).Grow(1)
			if widgets.Btn(c, p, widgets.BtnDefault, 24, "git-fork", i18n.L("查看实现", "Implementations"), "⌥⌘B").Clicked() {
				s.Modal = state.ModalNone
				s.GoToImplementation()
			}
			if filePath != "" {
				if widgets.Btn(c, p, widgets.BtnPrimary, 24, "external-link", i18n.L("跳转到源码", "Jump to Source"), "⌘B").Clicked() {
					s.Modal = state.ModalNone
					if s.NavQuickDef != nil {
						s.NavigateToTarget(*s.NavQuickDef)
					} else {
						s.NavigateTo(filePath, startLine, startCol)
					}
				}
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func showUsagesModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	sym := s.NavPopupSymbol
	var usages []nav.Usage
	if len(s.FindTabs) > 0 && s.FindActiveTab >= 0 && s.FindActiveTab < len(s.FindTabs) {
		tab := s.FindTabs[s.FindActiveTab]
		if sym == "" {
			sym = tab.Symbol
		}
		usages = tab.Usages
	}
	if sym == "" {
		sym = "CalcRefund"
	}
	if s.FindScope == "" {
		s.FindScope = nav.ScopeAll
	}
	if s.FindCollapsedGrps == nil {
		s.FindCollapsedGrps = map[string]bool{}
	}

	visible := nav.FilterUsages(usages, s.FindScope, s.FindShowComments)

	kindOrder := []struct {
		kind  nav.UsageKind
		label string
		col   ui.Color
	}{
		{nav.KindImpl, i18n.L("定义 / 实现", "Declaration / Impl"), p.Purple},
		{nav.KindProd, i18n.L("生产代码", "Production"), p.Accent},
		{nav.KindTest, i18n.L("单元测试", "Unit Tests"), p.Green},
		{nav.KindComment, i18n.L("注释", "Comments"), p.Tx3},
		{nav.KindString, i18n.L("字符串", "Strings"), p.Yellow},
	}

	ux, uy, uAnc := s.UsagePopupX, s.UsagePopupY, s.UsagePopupAnchored
	if !uAnc && s.PopupAnchored {
		ux, uy, uAnc = s.PopupAnchorX, s.PopupAnchorY, true
	}
	closed := widgets.AnchoredPopup(c, p, ux, uy, uAnc, 700, 460, 520, i18n.L("显示用法 · ", "Show Usages · ")+sym, func() {
		// Header: symbol search + total matches + Pin to Bottom button (IDEA Show Usages)
		ui.Row(c).Height(40).FillWidth().Padding(0, 12).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "search-code", 14, p.Accent)
			ui.Text(c, fmt.Sprintf(i18n.L("用法 · %s (%d)", "Usages of %s (%d)"), sym, len(visible))).
				FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			// Quick symbol input to look up another symbol in place
			in := ui.TextInput(c, &s.UsagePopupSearch).Width(145).Placeholder(i18n.L("输入符号回车搜索", "Search symbol…")).Font("monospace").Label("搜索符号用法")
			if in.Submitted() && strings.TrimSpace(s.UsagePopupSearch) != "" {
				s.FindUsagesForSymbol(s.UsagePopupSearch, false)
			}
			if widgets.Btn(c, p, widgets.BtnAccent, 24, "pin", i18n.L("固定到下方", "Pin to Bottom"), "⌥F7").Clicked() {
				s.PinUsagesToBottom()
			}
			if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 24, p.Tx3, false).Clicked() {
				s.Modal = state.ModalNone
			}
		})

		// Scope & Grouping Bar: 全部 | 生产(去单测) | 单元测试 + 按目录展开 + 按用途分组 + 注释
		ui.Row(c).Height(34).FillWidth().Padding(0, 12).Gap(6).Background(p.BgSide).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			nextScope := widgets.Segmented(c, p, s.FindScope, 22, []widgets.SegItem{
				{ID: nav.ScopeAll, Label: i18n.L("全部", "All")},
				{ID: nav.ScopeProd, Label: i18n.L("生产 (去单测)", "Prod (No Tests)")},
				{ID: nav.ScopeTest, Label: i18n.L("单元测试", "Unit Tests")},
			}, false)
			if nextScope != s.FindScope {
				s.FindScope = nextScope
				s.FindShowTests = nextScope != nav.ScopeProd
			}
			ui.Spacer(c)
			if widgets.Pill(c, p, "folder-tree", i18n.L("按目录", "By Dir"), s.FindGroupDir).Clicked() {
				s.FindGroupDir = !s.FindGroupDir
			}
			if widgets.Pill(c, p, "list-tree", i18n.L("按用途", "By Usage"), s.FindGroupKind).Clicked() {
				s.FindGroupKind = !s.FindGroupKind
			}
			if widgets.IconBtn(c, p, "message-square-text", i18n.L("显示注释与字符串", "Comments & Strings"), 22, p.Tx2, s.FindShowComments).Clicked() {
				s.FindShowComments = !s.FindShowComments
			}
		})

		renderUsageRow := func(u nav.Usage, padL float32) {
			item := u
			row := ui.ButtonBase(c).Height(26).FillWidth().Padding(0, 10, 0, padL).Radius(5).
				Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(fmt.Sprintf("%s:%d", item.File, item.Line))
			if row.Hovered() {
				row.Background(p.BgHover)
			}
			row.Children(func() {
				ui.Text(c, fmt.Sprintf("%s:%d", filepath.Base(item.File), item.Line)).Font("monospace").FontSize(11.5).TextColor(p.Tx2).Width(135).SingleLine().Ellipsis("…").Shrink(0)
				ui.Text(c, strings.TrimSpace(item.Text)).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if !s.FindGroupKind {
					lbl, col := i18n.L("生产", "Prod"), p.Accent
					switch item.Kind {
					case nav.KindImpl:
						lbl, col = i18n.L("定义", "Def"), p.Purple
					case nav.KindTest:
						lbl, col = i18n.L("单测", "Test"), p.Green
					case nav.KindComment:
						lbl, col = i18n.L("注释", "Cmt"), p.Tx3
					case nav.KindString:
						lbl, col = i18n.L("字符串", "Str"), p.Yellow
					}
					widgets.Chip(c, p, "", lbl, col, col.Alpha(0.14))
				}
			})
			if row.Clicked() {
				s.Modal = state.ModalNone
				s.NavigateTo(item.File, item.Line, item.Col)
			}
		}

		renderDirGrouped := func(prefixKey string, list []nav.Usage, basePad float32) {
			if !s.FindGroupDir {
				for _, u := range list {
					renderUsageRow(u, basePad)
				}
				return
			}
			byDir := map[string][]nav.Usage{}
			for _, u := range list {
				dir := filepath.ToSlash(filepath.Dir(u.File))
				byDir[dir] = append(byDir[dir], u)
			}
			dirs := make([]string, 0, len(byDir))
			for d := range byDir {
				dirs = append(dirs, d)
			}
			sort.Strings(dirs)
			for _, d := range dirs {
				dir := d
				key := "pop_dir:" + prefixKey + ":" + dir
				collapsed := s.FindCollapsedGrps[key]
				dRow := ui.ButtonBase(c).Height(23).FillWidth().Padding(0, 8, 0, basePad).Radius(4).
					Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label("目录 " + dir)
				if dRow.Hovered() {
					dRow.Background(p.BgHover)
				}
				dRow.Children(func() {
					ch := "chevron-down"
					if collapsed {
						ch = "chevron-right"
					}
					widgets.Icon(c, ch, 10.5, p.Tx3)
					widgets.Icon(c, "folder", 12, p.FolderIcon)
					ui.Text(c, dir).Font("monospace").FontSize(11.5).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					ui.Text(c, fmt.Sprint(len(byDir[dir]))).FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
				})
				if dRow.Clicked() {
					s.FindCollapsedGrps[key] = !collapsed
				}
				if !collapsed {
					for _, u := range byDir[dir] {
						renderUsageRow(u, basePad+16)
					}
				}
			}
		}

		ui.Scroll(c).Grow(1).FillWidth().Padding(6).Children(func() {
			if len(visible) == 0 {
				ui.Column(c).FillWidth().Padding(24).Center().Gap(6).Children(func() {
					widgets.Icon(c, "search-x", 22, p.Tx3)
					ui.Text(c, fmt.Sprintf(i18n.L("在当前范围内未找到「%s」的用法", "No usages of %q in current scope"), sym)).FontSize(12.5).TextColor(p.Tx2)
				})
				return
			}
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				if s.FindGroupKind {
					for _, g := range kindOrder {
						var group []nav.Usage
						for _, u := range visible {
							if u.Kind == g.kind {
								group = append(group, u)
							}
						}
						if len(group) == 0 {
							continue
						}
						gKey := "pop_kind:" + string(g.kind)
						collapsed := s.FindCollapsedGrps[gKey]
						gRow := ui.ButtonBase(c).Height(24).FillWidth().Padding(0, 8).Radius(5).
							Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).Label(g.label)
						if gRow.Hovered() {
							gRow.Background(p.BgHover)
						}
						gRow.Children(func() {
							ch := "chevron-down"
							if collapsed {
								ch = "chevron-right"
							}
							widgets.Icon(c, ch, 11, p.Tx3)
							ui.Text(c, g.label).FontSize(11.5).FontWeight(600).TextColor(g.col).SingleLine()
							ui.Text(c, fmt.Sprintf("(%d)", len(group))).FontSize(11).TextColor(p.Tx3).SingleLine()
						})
						if gRow.Clicked() {
							s.FindCollapsedGrps[gKey] = !collapsed
						}
						if !collapsed {
							renderDirGrouped(string(g.kind), group, 14)
						}
					}
				} else {
					renderDirGrouped("all", visible, 6)
				}
			})
		})

		// Footer
		ui.Row(c).Height(36).FillWidth().Padding(0, 12).Gap(8).Background(p.BgSide).
			BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, i18n.L("默认跟随光标弹出 · 点击条目跳转 · 支持固定到底部工具窗口", "Follows cursor · Click to navigate · Pin to keep in bottom Find window")).
				FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if widgets.Btn(c, p, widgets.BtnPrimary, 24, "panel-bottom-open", i18n.L("在下方查找窗口打开", "Open in Find Window"), "⌥F7").Clicked() {
				s.PinUsagesToBottom()
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func chooseImplModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	sym := s.NavImplSymbol
	if sym == "" {
		sym = i18n.L("符号", "Symbol")
	}
	title := fmt.Sprintf(i18n.L("选择 %s 的实现（%d）", "Choose Implementation of %s (%d)"), sym, len(s.NavImplItems))
	renderNavTargetChooserPopup(c, p, s, "git-fork", p.Green, title, "⌥⌘B", s.NavImplItems, i18n.L("未找到匹配的具体实现", "No implementations found"))
}

func navChooserModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	title := s.NavChooserTitle
	if title == "" {
		title = i18n.L("选择跳转目标", "Choose Navigation Target")
	}
	renderNavTargetChooserPopup(c, p, s, "navigation", p.Accent, title, "⌘B", s.NavChooserItems, i18n.L("未找到匹配的声明", "No declarations found"))
}

// renderNavTargetChooserPopup renders an IntelliJ IDEA / GoLand keyboard-first target chooser with:
//   - Instant inline search filtering
//   - ↑ / ↓ arrow key navigation + ⏎ jump + ⌥Space live preview toggle + Esc close
//   - Source badges (Go SDK / JDK / Maven / MyBatis XML / Test) and live code preview pane
func renderNavTargetChooserPopup(c *ui.Context, p theme.Palette, s *state.AppState, icon string, iconCol ui.Color, title, kbd string, allItems []state.NavTarget, emptyMsg string) {
	q := strings.ToLower(strings.TrimSpace(s.NavPopupQuery))
	var items []state.NavTarget
	for _, it := range allItems {
		if q != "" {
			hay := strings.ToLower(it.Name + " " + it.Receiver + " " + it.Signature + " " + it.File + " " + it.Pkg + " " + it.SourceBadge)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		s.NavPopupSelIdx = 0
	} else {
		if s.NavPopupSelIdx < 0 {
			s.NavPopupSelIdx = len(items) - 1
		}
		if s.NavPopupSelIdx >= len(items) {
			s.NavPopupSelIdx = 0
		}
	}

	popupH := float32(430)
	if s.NavPopupPreview && len(items) > 0 {
		popupH = 490
	}

	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 620, 0, popupH, title, func() {
		col := ui.Column(c).FillWidth()
		if col.Shortcut(0, ui.KeyDown) && len(items) > 0 {
			s.NavPopupSelIdx = (s.NavPopupSelIdx + 1) % len(items)
		}
		if col.Shortcut(0, ui.KeyUp) && len(items) > 0 {
			s.NavPopupSelIdx = (s.NavPopupSelIdx - 1 + len(items)) % len(items)
		}
		if col.Shortcut(ui.Alt, ui.KeySpace) {
			s.NavPopupPreview = !s.NavPopupPreview
		}

		col.Children(func() {
			// Header
			ui.Row(c).Height(38).FillWidth().Padding(0, 12).Gap(8).Background(p.BgElev).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Icon(c, icon, 14, iconCol)
				ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
				if widgets.IconBtn(c, p, "eye", i18n.L("切换源码预览 (⌥Space)", "Toggle Code Preview (⌥Space)"), 22, p.Tx2, s.NavPopupPreview).Clicked() {
					s.NavPopupPreview = !s.NavPopupPreview
				}
				widgets.Kbd(c, p, kbd, false)
			})

			// Inline filter input (auto-focused so typing filters immediately & Enter jumps!)
			ui.Row(c).Height(32).FillWidth().Padding(0, 10).Gap(6).Background(p.BgInput).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				widgets.Icon(c, "search", 13, p.Tx3)
				in := ui.TextInputBase(c, &s.NavPopupQuery).AutoFocus().
					Placeholder(i18n.L("输入类名、方法或文件名筛选…（↑/↓ 选择，⏎ 跳转）", "Filter by class, method or file… (↑/↓ select, ⏎ jump)")).
					FontSize(12).TextColor(p.Tx).Grow(1).Label("筛选跳转目标")
				if in.Changed() {
					s.NavPopupSelIdx = 0
				}
				if in.Submitted() && len(items) > 0 && s.NavPopupSelIdx >= 0 && s.NavPopupSelIdx < len(items) {
					chosen := items[s.NavPopupSelIdx]
					s.Modal = state.ModalNone
					s.NavigateToTarget(chosen)
				}
			})

			// Candidate List
			listMaxH := float32(215)
			if !s.NavPopupPreview {
				listMaxH = 330
			}
			ui.Scroll(c).MaxHeight(listMaxH).FillWidth().Padding(6).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					if len(items) == 0 {
						ui.Text(c, emptyMsg).FontSize(12.5).TextColor(p.Tx3).Padding(16)
						return
					}
					for idx, t := range items {
						i := idx
						it := t
						selected := i == s.NavPopupSelIdx
						row := ui.ButtonBase(c).Height(32).FillWidth().Padding(0, 9).Radius(6).
							AlignItems(ui.Center).Justify(ui.Start).Gap(7).Cursor(ui.CursorPointer).Label(fmt.Sprintf("%s:%d", it.File, it.Line))
						if selected {
							row.Background(p.AccentSoft).Border(1, p.Accent.Alpha(0.45))
						} else if row.Hovered() {
							row.Background(p.BgHover)
							s.NavPopupSelIdx = i
						}
						ic, col := "square-function", p.SynFn
						if it.SourceKind == "xml-mapper" {
							ic, col = "database", p.Orange
						} else if it.Kind == "struct" || it.Kind == "interface" || it.Kind == "class" || it.Kind == "type" || it.Kind == "enum" || it.Kind == "record" {
							ic, col = "box", p.SynType
						}
						row.Children(func() {
							widgets.Icon(c, ic, 13.5, col)
							sig := it.Signature
							if sig == "" {
								sig = it.Name
							}
							ui.Text(c, sig).Font("monospace").FontSize(11.5).FontWeight(500).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							if it.SourceBadge != "" {
								widgets.Chip(c, p, "", it.SourceBadge, p.Yellow, p.Yellow.Alpha(0.14))
							} else if it.IsTest {
								widgets.Chip(c, p, "", i18n.L("测试", "Test"), p.Green, p.Green.Alpha(0.14))
							}
							ui.Text(c, fmt.Sprintf("%s:%d", filepath.Base(it.File), it.Line)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
						})
						if row.Clicked() {
							s.Modal = state.ModalNone
							s.NavigateToTarget(it)
						}
					}
				})
			})

			// Live Code Preview Pane for highlighted target (IDEA / GoLand signature preview!)
			if s.NavPopupPreview && len(items) > 0 && s.NavPopupSelIdx >= 0 && s.NavPopupSelIdx < len(items) {
				sel := items[s.NavPopupSelIdx]
				ui.Column(c).FillWidth().Background(p.BgCode).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).Shrink(0).Children(func() {
					ui.Row(c).Height(26).FillWidth().Padding(0, 10).Gap(6).Background(p.BgSide).
						BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
						widgets.Icon(c, "file-code", 11.5, p.Tx3)
						ui.Text(c, fmt.Sprintf("%s:%d", sel.File, sel.Line)).Font("monospace").FontSize(11).TextColor(p.Tx2).SingleLine().Ellipsis("…").Grow(1)
						if sel.SourceBadge != "" {
							widgets.Tag(c, p, sel.SourceBadge, p.Yellow, p.Yellow.Alpha(0.35), p.Yellow.Alpha(0.10))
						}
					})
					excerpt := sel.Excerpt
					if strings.TrimSpace(excerpt) == "" {
						excerpt = sel.Signature
					}
					ui.Scroll(c).MaxHeight(138).FillWidth().Padding(8, 12).Children(func() {
						ui.Text(c, excerpt).Font("monospace").FontSize(11.5).LineHeight(1.45).TextColor(p.CodeTx)
					})
				})
			}

			// Footer shortcut hint
			ui.Row(c).Height(28).FillWidth().Padding(0, 10).Gap(8).Background(p.BgSide).
				BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, i18n.L("↑↓ 选择 · ⏎ 直接跳转 · ⌥Space 预览 · Esc 关闭", "↑↓ Select · ⏎ Jump · ⌥Space Preview · Esc Close")).FontSize(11).TextColor(p.Tx3).Grow(1)
				if len(items) > 0 && s.NavPopupSelIdx >= 0 && s.NavPopupSelIdx < len(items) {
					if widgets.Btn(c, p, widgets.BtnPrimary, 21, "external-link", i18n.L("跳转", "Jump"), "⏎").Clicked() {
						chosen := items[s.NavPopupSelIdx]
						s.Modal = state.ModalNone
						s.NavigateToTarget(chosen)
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func goToLineModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 380, 0, i18n.L("跳转到行:列 (⌘L)", "Go to Line:Column (⌘L)"), func() {
		ui.Row(c).Height(38).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			widgets.Icon(c, "hash", 14, p.Accent)
			ui.Text(c, i18n.L("跳转到行 / 列", "Go to Line:Column")).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
			widgets.Kbd(c, p, "⌘L", false)
		})
		ui.Column(c).FillWidth().Padding(14).Gap(10).Children(func() {
			in := ui.TextInputBase(c, &s.GoToLineInput).AutoFocus().FillWidth().Height(32).Padding(0, 10).Radius(6).
				Background(p.BgCard).Border(1, p.Line2).Font("monospace").FontSize(13).TextColor(p.Tx).
				Placeholder(i18n.L("输入行号或 行:列，例如 42 或 42:10", "Enter line or line:column, e.g. 42 or 42:10")).Label("跳转到行输入")
			if in.Submitted() {
				if s.JumpToLineSpec(s.GoToLineInput) {
					s.Modal = state.ModalNone
				}
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, i18n.L("回车立即跳转 · Esc 取消", "Enter to jump · Esc to cancel")).FontSize(11).TextColor(p.Tx3).Grow(1)
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "navigation", i18n.L("跳转", "Go"), "⏎").Clicked() {
					if s.JumpToLineSpec(s.GoToLineInput) {
						s.Modal = state.ModalNone
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func fileStructureModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	proj := s.ActiveProject()
	ws := s.ActiveWorkspace()
	activeFile := ""
	if ws != nil && ws.IDE != nil {
		activeFile = ws.IDE.ActiveFile
	}
	// Parse real symbols from active file buffer first, then fall back to proj.Symbols
	var syms []nav.SymbolDef
	if proj != nil && activeFile != "" {
		content := ""
		if ed := s.EnsureEditorState(proj.ID, activeFile); ed != nil && ed.Buffer != nil {
			content = ed.Buffer.String()
		} else {
			content, _ = proj.ReadFile(activeFile)
		}
		syms = nav.ExtractFileSymbols(activeFile, content)
	}
	if len(syms) == 0 && proj != nil {
		for _, sy := range proj.Symbols {
			if activeFile == "" || sy.File == activeFile {
				syms = append(syms, nav.SymbolDef{Name: sy.Name, Kind: sy.Kind, Signature: sy.Sig, File: sy.File, Line: sy.Line, Col: 1})
			}
		}
	}
	q := strings.ToLower(strings.TrimSpace(s.FileStructQuery))
	var filtered []nav.SymbolDef
	for _, sy := range syms {
		if q == "" || strings.Contains(strings.ToLower(sy.Name+" "+sy.Signature), q) {
			filtered = append(filtered, sy)
		}
	}

	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 520, 420, 460, i18n.L("文件结构大纲", "File Structure"), func() {
		ui.Row(c).Height(40).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "list-tree", 14, p.Accent)
			ui.Text(c, fmt.Sprintf(i18n.L("文件结构 · %s (%d)", "File Structure · %s (%d)"), filepath.Base(activeFile), len(filtered))).FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			widgets.Kbd(c, p, "⌘F12", false)
		})
		ui.Row(c).Height(36).FillWidth().Padding(0, 12).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "search", 13.5, p.Tx3)
			in := ui.TextInputBase(c, &s.FileStructQuery).AutoFocus().Placeholder(i18n.L("筛选当前文件中的函数、方法、类型…", "Filter functions, methods, types…")).
				FontSize(12.5).TextColor(p.Tx).Grow(1).Label("筛选文件结构")
			if in.Submitted() && len(filtered) > 0 {
				s.Modal = state.ModalNone
				s.NavigateTo(filtered[0].File, filtered[0].Line, filtered[0].Col)
			}
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(8).Children(func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				if len(filtered) == 0 {
					ui.Text(c, i18n.L("当前文件无匹配符号", "No matching symbols in current file")).FontSize(12).TextColor(p.Tx3).Padding(16)
				}
				for _, sy := range filtered {
					it := sy
					row := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 10).Radius(6).
						AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(it.Name)
					if row.Hovered() {
						row.Background(p.BgHover)
					}
					ic, col := "square-function", p.SynFn
					if it.Kind == "struct" || it.Kind == "interface" || it.Kind == "type" || it.Kind == "class" || it.Kind == "enum" {
						ic, col = "box", p.SynType
					}
					row.Children(func() {
						widgets.Icon(c, ic, 13.5, col)
						ui.Text(c, it.Name).Font("monospace").FontSize(12.5).TextColor(p.Tx).SingleLine().Shrink(0)
						ui.Text(c, it.Signature).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						ui.Text(c, fmt.Sprintf(":%d", it.Line)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Shrink(0)
					})
					if row.Clicked() {
						s.Modal = state.ModalNone
						s.NavigateTo(it.File, it.Line, it.Col)
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func intentionsModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	ws := s.ActiveWorkspace()
	curFile, curLine := "internal/refund/calc.go", 27
	if ws != nil && ws.IDE != nil {
		if ws.IDE.ActiveFile != "" {
			curFile = ws.IDE.ActiveFile
		}
		if ws.IDE.CursorLine > 0 {
			curLine = ws.IDE.CursorLine
		}
	}
	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 440, 0, 360, "上下文操作与快速修复", func() {
		ui.Row(c).Height(38).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Children(func() {
			widgets.Icon(c, "lightbulb", 14, p.Yellow)
			ui.Text(c, fmt.Sprintf("快速修复与意图 · %s:%d", filepath.Base(curFile), curLine)).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
			widgets.Kbd(c, p, "⌥⏎", false)
		})
		ui.Column(c).FillWidth().Padding(8).Gap(3).Children(func() {
			item := func(icon, title, desc string, accent bool, fn func()) {
				b := ui.ButtonBase(c).FillWidth().Padding(7, 10).Radius(7).AlignItems(ui.Center).Gap(9).Cursor(ui.CursorPointer).Label(title)
				if b.Hovered() {
					b.Background(p.BgHover)
				}
				icCol := p.Tx2
				if accent {
					icCol = p.Accent
				}
				b.Children(func() {
					widgets.Icon(c, icon, 14, icCol)
					ui.Column(c).Grow(1).Gap(1).Children(func() {
						ui.Text(c, title).FontSize(12.5).FontWeight(500).TextColor(func() ui.Color {
							if accent {
								return p.Accent
							}
							return p.Tx
						}())
						if desc != "" {
							ui.Text(c, desc).FontSize(11).TextColor(p.Tx3)
						}
					})
				})
				if b.Clicked() {
					s.Modal = state.ModalNone
					fn()
				}
			}
			item("wrench", "导入缺失的包并格式化代码", "goimports / gopls quick fix", false, func() {
				s.Toast("ok", "已应用快速修复并整理导入")
			})
			item("flask-conical", "生成表驱动单元测试", "为当前函数生成 Go table-driven tests", false, func() {
				s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s:%d", filepath.Base(curFile), curLine)})
				s.DraftText = fmt.Sprintf("请为 %s 第 %d 行所在函数补充表驱动单元测试，覆盖边界条件", curFile, curLine)
				s.Layout.AgentCollapsed = false
				s.View = "thread"
			})
			widgets.HSep(c, p)
			item("sparkles", "让 Agent 修复 / 改进这一行", "携带当前代码选区进入线程", true, func() {
				s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s:%d", filepath.Base(curFile), curLine)})
				s.DraftText = fmt.Sprintf("请检查并改进 %s:%d 的实现，说明潜在风险", curFile, curLine)
				s.Layout.AgentCollapsed = false
				s.View = "thread"
			})
			item("message-square-text", "让 Agent 解释这段代码", "只读分析逻辑与调用链", true, func() {
				s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s:%d", filepath.Base(curFile), curLine)})
				s.DraftText = fmt.Sprintf("请解释 %s:%d 的计算逻辑与上下游调用关系", curFile, curLine)
				s.Layout.AgentCollapsed = false
				s.View = "thread"
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func blameCardModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	ws := s.ActiveWorkspace()
	curFile, curLine := "internal/refund/calc.go", 27
	if ws != nil && ws.IDE != nil {
		if ws.IDE.ActiveFile != "" {
			curFile = ws.IDE.ActiveFile
		}
		if ws.IDE.CursorLine > 0 {
			curLine = ws.IDE.CursorLine
		}
	}
	agentMade := false
	for _, d := range s.WorkspaceDiffs() {
		if d.Path == curFile && d.AgentMade {
			agentMade = true
			break
		}
	}
	hash := "a7f3c1e"
	author := "Omni Agent (Claude Opus 5.5)"
	when := "未提交 · 10 分钟前"
	summary := "fix(refund): allocate rounding remainder across partial refund items"
	if !agentMade {
		hash = "91e4b2d"
		author = "liuming"
		when = "2 小时前 · 2026-12-09 08:15"
		summary = "refactor(refund): extract discount allocator helper"
	}

	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 460, 240, 360, "Git Blame 详情", func() {
		ui.Column(c).FillWidth().Padding(16).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				if agentMade {
					widgets.Chip(c, p, "sparkles", "Omni Agent 线程", p.Accent, p.AccentSoft)
				} else {
					widgets.Chip(c, p, "user", author, p.Tx2, p.BgHover)
				}
				ui.Text(c, fmt.Sprintf("%s:%d", filepath.Base(curFile), curLine)).Font("monospace").FontSize(12).TextColor(p.Tx3).Grow(1)
				ui.Text(c, hash).Font("monospace").FontSize(11.5).TextColor(p.Accent)
				if widgets.IconBtn(c, p, "copy", "复制 Hash", 22, p.Tx2, false).Clicked() {
					s.Toast("ok", "已复制提交哈希 "+hash)
				}
			})
			ui.Text(c, summary).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.Text(c, fmt.Sprintf("作者：%s · %s", author, when)).FontSize(12).TextColor(p.Tx2)
			if agentMade {
				ui.Row(c).FillWidth().Padding(8, 10).Radius(8).Background(p.AccentWeak).Border(1, p.AccentSoft).AlignItems(ui.Center).Gap(8).Children(func() {
					widgets.Icon(c, "message-square", 14, p.Accent)
					ui.Text(c, "来源线程：修复部分退款少退 0.01 元 (t1)").FontSize(12).TextColor(p.Tx).Grow(1)
					if widgets.Btn(c, p, widgets.BtnAccent, 22, "", "打开来源线程", "").Clicked() {
						s.Modal = state.ModalNone
						s.Layout.AgentCollapsed = false
						s.OpenThread("t1")
					}
				})
			}
			widgets.HSep(c, p)
			ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "git-commit-horizontal", "在 Git 日志中显示", "").Clicked() {
					s.Modal = state.ModalNone
					s.GitSelHash = hash
					s.Layout.Activate(dock.ToolGit, false)
				}
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "git-compare", "查看差异", "").Clicked() {
					s.Modal = state.ModalNone
					s.DiffSelected = curFile
					s.Layout.Activate(dock.ToolChanges, false)
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "sparkles", "问 Agent 为什么这样写", "").Clicked() {
					s.Modal = state.ModalNone
					s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s:%d (%s)", filepath.Base(curFile), curLine, hash)})
					s.DraftText = fmt.Sprintf("请结合提交 %s 解释 %s:%d 为什么这样实现", hash, curFile, curLine)
					s.Layout.AgentCollapsed = false
					s.View = "thread"
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func sftpChmodModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 460, 0, "属性与权限 (chmod)", func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "shield", 16, p.Accent)
				ui.Text(c, "修改权限 · "+s.SFTPModal.ChmodName).FontSize(14).FontWeight(600).TextColor(p.Tx).Grow(1)
				ui.Text(c, sshx.ModeToRWX(s.SFTPChmodItem != nil && s.SFTPChmodItem.IsDir, false, s.SFTPModal.ChmodMode)).
					Font("monospace").FontSize(12).TextColor(p.Accent)
			})

			// 3x3 Owner / Group / Other r/w/x matrix synced with octal
			roles := []struct {
				label string
				shift uint
			}{
				{"所有者 (Owner)", 6},
				{"用户组 (Group)", 3},
				{"其他人 (Other)", 0},
			}
			bits := []struct {
				label string
				mask  int
			}{
				{"读取 (r)", 4},
				{"写入 (w)", 2},
				{"执行 (x)", 1},
			}
			for _, role := range roles {
				r := role
				ui.Row(c).FillWidth().Padding(6, 10).Radius(7).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Text(c, r.label).FontSize(12).FontWeight(500).TextColor(p.Tx2).Width(110)
					for _, bt := range bits {
						b := bt
						bitVal := b.mask << r.shift
						checked := (s.SFTPModal.ChmodMode & bitVal) != 0
						st := 0
						if checked {
							st = 1
						}
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							if widgets.TriCheck(c, p, st, r.label+" "+b.label) {
								s.SFTPModal.ChmodMode ^= bitVal
								s.SFTPChmodOct = sshx.FormatOctal(s.SFTPModal.ChmodMode)
							}
							ui.Text(c, b.label).FontSize(12).TextColor(p.Tx)
						})
					}
				})
			}

			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "八进制权限").FontSize(12.5).TextColor(p.Tx2).Width(90)
				in := ui.TextInput(c, &s.SFTPChmodOct).Width(90).Font("monospace").Label("八进制权限")
				if in.Changed() {
					if v, err := strconv.ParseInt(strings.TrimSpace(s.SFTPChmodOct), 8, 32); err == nil && v >= 0 && v <= 0o777 {
						s.SFTPModal.ChmodMode = int(v)
					}
				}
				ui.Text(c, "实时同步 3×3 勾选框与 3 位八进制").FontSize(11.5).TextColor(p.Tx3)
			})

			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "check", "应用权限", "").Clicked() {
					mode := s.SFTPModal.ChmodMode
					name := s.SFTPModal.ChmodName
					apply := func() {
						list := s.SFTPFS[s.SFTPPath]
						for i := range list {
							if list[i].Name == name {
								list[i].Octal = mode
								break
							}
						}
						s.SFTPFS[s.SFTPPath] = list
						s.Toast("ok", fmt.Sprintf("已将 %s 权限更新为 %s", name, sshx.FormatOctal(mode)))
					}
					if isActiveSSHProd(s) {
						s.ProdConfirmTitle = "修改生产主机文件权限"
						s.ProdConfirmDesc = fmt.Sprintf("即将执行 chmod %s %s/%s 并写入审计日志。", sshx.FormatOctal(mode), s.SFTPPath, name)
						s.ProdConfirmFn = apply
						s.Modal = state.ModalConfirmProd
					} else {
						s.Modal = state.ModalNone
						apply()
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func sftpMkdirModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 420, 0, "新建远程文件夹", func() {
		ui.Column(c).FillWidth().Padding(18).Gap(10).Children(func() {
			ui.Text(c, "在 "+s.SFTPPath+" 下新建文件夹").FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.TextInput(c, &s.SFTPModal.MkdirName).AutoFocus().Placeholder("例如：backups").FillWidth().Label("文件夹名称")
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "folder-plus", "创建", "").Clicked() {
					name := strings.TrimSpace(s.SFTPModal.MkdirName)
					if name == "" {
						return
					}
					doMk := func() {
						s.SFTPFS[s.SFTPPath] = append(s.SFTPFS[s.SFTPPath], state.SFTPEntry{
							Name: name, IsDir: true, ModTime: "刚刚", Octal: 0o755, Owner: "ops",
						})
						s.SFTPFS[s.SFTPPath+"/"+name] = []state.SFTPEntry{}
						s.Toast("ok", "已创建目录 "+s.SFTPPath+"/"+name)
					}
					if isActiveSSHProd(s) {
						s.ProdConfirmTitle = "在生产主机创建目录"
						s.ProdConfirmDesc = "即将创建目录 " + s.SFTPPath + "/" + name
						s.ProdConfirmFn = doMk
						s.Modal = state.ModalConfirmProd
					} else {
						s.Modal = state.ModalNone
						doMk()
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func sftpRenameModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 420, 0, "重命名远程项", func() {
		ui.Column(c).FillWidth().Padding(18).Gap(10).Children(func() {
			ui.Text(c, "重命名 · "+s.SFTPModal.RenameFrom).FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.TextInput(c, &s.SFTPModal.RenameTo).AutoFocus().FillWidth().Label("新名称")
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "check", "确认重命名", "").Clicked() {
					to := strings.TrimSpace(s.SFTPModal.RenameTo)
					from := s.SFTPModal.RenameFrom
					if to == "" || to == from {
						s.Modal = state.ModalNone
						return
					}
					doRen := func() {
						list := s.SFTPFS[s.SFTPPath]
						for i := range list {
							if list[i].Name == from {
								list[i].Name = to
								break
							}
						}
						s.SFTPFS[s.SFTPPath] = list
						s.Toast("ok", fmt.Sprintf("已将 %s 重命名为 %s", from, to))
					}
					if isActiveSSHProd(s) {
						s.ProdConfirmTitle = "在生产主机重命名文件"
						s.ProdConfirmDesc = fmt.Sprintf("即将把 %s 重命名为 %s", from, to)
						s.ProdConfirmFn = doRen
						s.Modal = state.ModalConfirmProd
					} else {
						s.Modal = state.ModalNone
						doRen()
					}
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func isActiveSSHProd(s *state.AppState) bool {
	for _, h := range s.SSHHosts {
		if h.ID == s.SSHActiveID {
			return h.Prod
		}
	}
	return false
}

func newHTTPFileModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 440, 0, "新建 .http 请求文件", func() {
		ui.Column(c).FillWidth().Padding(18).Gap(10).Children(func() {
			ui.Text(c, "新建 .http 文件（自动兼容 JetBrains HTTP Client 语法）").FontSize(13.5).FontWeight(600).TextColor(p.Tx)
			ui.TextInput(c, &s.NewHTTPFileName).AutoFocus().Placeholder("例如：api/settlement.http").FillWidth().Label("HTTP 文件路径")
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", "取消", "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "plus", "创建", "").Clicked() {
					fp := strings.TrimSpace(s.NewHTTPFileName)
					if fp == "" {
						fp = "api/untitled.http"
					}
					if !strings.HasSuffix(fp, ".http") {
						fp += ".http"
					}
					if proj := s.ActiveProject(); proj != nil {
						proj.Files[fp] = "### 健康检查\nGET /healthz\nAuthorization: Bearer {{token}}\n"
					}
					s.HTTPFiles = append(s.HTTPFiles, fp)
					s.HTTPActiveFile = fp
					s.Modal = state.ModalNone
					s.Toast("ok", "已创建 "+fp)
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func evalExprModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	eval := func(expr string) string {
		e := strings.TrimSpace(expr)
		switch {
		case strings.Contains(e, "rem * 2"):
			return "true (bool)  // 100*2 >= 300 → false; rem=100, orderTotal=300"
		case e == "alloc":
			return "33 (int64)"
		case e == "rem":
			return "100 (int64)"
		case strings.Contains(e, "TotalCents"):
			return "300 (int64)"
		default:
			return fmt.Sprintf("eval(%s) → ok (Delve frame #0)", e)
		}
	}
	closed := widgets.ModalShell(c, p, 520, 0, "表达式求值 (⌥F8)", func() {
		ui.Column(c).FillWidth().Padding(18).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "calculator", 16, p.Accent)
				ui.Text(c, "在当前栈帧中求值 · CalcRefund (calc.go:27)").FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
				widgets.Kbd(c, p, "⌥F8", false)
			})
			in := ui.TextInput(c, &s.DebugEvalExpr).AutoFocus().Font("monospace").Placeholder("输入 Go 表达式，例如 rem * 2 >= orderTotal").FillWidth().Label("求值表达式")
			if in.Submitted() {
				s.DebugEvalResult = eval(s.DebugEvalExpr)
			}
			ui.Column(c).FillWidth().Padding(10, 12).Radius(8).Background(p.BgCode).Border(1, p.Line).Gap(4).Children(func() {
				ui.Text(c, "结果").FontSize(11).FontWeight(600).TextColor(p.Tx3)
				ui.Text(c, s.DebugEvalResult).Font("monospace").FontSize(12.5).TextColor(p.Green)
			})
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 26, "eye", "添加到监视", "").Clicked() {
					if e := strings.TrimSpace(s.DebugEvalExpr); e != "" {
						s.DebugWatches = append(s.DebugWatches, e+" = "+eval(e))
						s.DebugSubTab = "watch"
						s.Toast("ok", "已添加到监视列表")
					}
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 26, "play", "求值", "").Clicked() {
					s.DebugEvalResult = eval(s.DebugEvalExpr)
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func runCfgEnvModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	var cur *runcfg.RunConfig
	for i := range s.RunCfgDraft {
		if s.RunCfgDraft[i].ID == s.RunCfgSelID {
			cur = &s.RunCfgDraft[i]
			break
		}
	}
	if cur == nil && len(s.RunCfgDraft) > 0 {
		cur = &s.RunCfgDraft[0]
	}
	if cur == nil {
		s.Modal = state.ModalRunCfg
		return
	}
	closed := widgets.ModalShell(c, p, 580, 460, "环境变量 · "+cur.Name, func() {
		ui.Row(c).Height(42).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "sliders-horizontal", 15, p.Accent)
			ui.Text(c, "环境变量 · "+cur.Name).FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.Btn(c, p, widgets.BtnDefault, 24, "download", "从 .env 导入", "").Clicked() {
				cur.Env = append(cur.Env,
					runcfg.EnvVar{Name: "LOG_LEVEL", Value: "debug"},
					runcfg.EnvVar{Name: "STRIPE_API_KEY", Value: "sk_test_***", Secret: true},
				)
				s.RunCfgDirty = true
				s.Toast("ok", "已从 .env 导入 2 个变量（自动标记含 KEY/SECRET 的项为机密）")
			}
		})
		ui.Row(c).Padding(8, 14).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Line).Shrink(0).Children(func() {
			st := 0
			if cur.IncludeSysEnv {
				st = 1
			}
			if widgets.TriCheck(c, p, st, "包含系统环境变量") {
				cur.IncludeSysEnv = !cur.IncludeSysEnv
				s.RunCfgDirty = true
			}
			ui.Text(c, "包含父进程系统环境变量（Include system environment variables）").FontSize(12).TextColor(p.Tx2)
		})
		ui.Scroll(c).Grow(1).FillWidth().Padding(10, 14).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				for i := range cur.Env {
					idx := i
					ev := &cur.Env[idx]
					ui.Row(c).FillWidth().Padding(6, 8).Radius(7).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, ev.Name).Font("monospace").FontSize(12).TextColor(p.SynField).Width(150).SingleLine().Ellipsis("…")
						disp := ev.Value
						if ev.Secret {
							disp = "••••••  (钥匙串)"
						}
						ui.Text(c, disp).Font("monospace").FontSize(12).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
						if widgets.IconBtn(c, p, "lock", "标记/取消机密（仅存钥匙串）", 22, func() ui.Color {
							if ev.Secret {
								return p.Yellow
							}
							return p.Tx3
						}(), ev.Secret).Clicked() {
							ev.Secret = !ev.Secret
							s.RunCfgDirty = true
						}
						if widgets.IconBtn(c, p, "trash-2", "删除变量", 22, p.Red, false).Clicked() {
							cur.Env = append(cur.Env[:idx], cur.Env[idx+1:]...)
							s.RunCfgDirty = true
						}
					})
				}
				ui.Row(c).FillWidth().Gap(6).Padding(6, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c, &s.RunCfgEnvNewK).Placeholder("变量名（如 DB_DSN）").Width(160).Label("变量名")
					ui.TextInput(c, &s.RunCfgEnvNewV).Placeholder("值").Grow(1).Label("变量值")
					if widgets.IconBtn(c, p, "lock", "机密变量", 26, func() ui.Color {
						if s.RunCfgEnvNewSec {
							return p.Yellow
						}
						return p.Tx3
					}(), s.RunCfgEnvNewSec).Clicked() {
						s.RunCfgEnvNewSec = !s.RunCfgEnvNewSec
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 26, "plus", "添加", "").Clicked() {
						if k := strings.TrimSpace(s.RunCfgEnvNewK); k != "" {
							ev := runcfg.EnvVar{Name: k, Value: s.RunCfgEnvNewV, Secret: s.RunCfgEnvNewSec}
							if ev.Secret {
								_ = s.Vault.Set("runcfg."+cur.ID+"."+k, ev.Value)
							}
							cur.Env = append(cur.Env, ev)
							s.RunCfgEnvNewK = ""
							s.RunCfgEnvNewV = ""
							s.RunCfgEnvNewSec = false
							s.RunCfgDirty = true
						}
					}
				})
			})
		})
		ui.Row(c).Height(42).FillWidth().Padding(0, 14).Background(p.BgSide).BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if widgets.Btn(c, p, widgets.BtnPrimary, 26, "check", "完成并返回配置", "").Clicked() {
				s.Modal = state.ModalRunCfg
			}
		})
	})
	if closed {
		s.Modal = state.ModalRunCfg
	}
}

func openProjectModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	if s.CloneVCSHost == "" {
		s.CloneVCSHost = "url"
	}
	closed := widgets.ModalShell(c, p, 680, 400, i18n.L("从版本控制获取 (Get from VCS)", "Get from Version Control"), func() {
		// IDEA "Get from Version Control" Title Bar
		ui.Row(c).Height(44).FillWidth().Padding(0, 14).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "git-branch", 15, p.Accent)
			ui.Text(c, i18n.L("从版本控制获取", "Get from Version Control")).FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			if widgets.Btn(c, p, widgets.BtnGhost, 24, "folder-open", i18n.L("改用本地目录…", "Open Local Folder…"), "").Clicked() {
				s.Modal = state.ModalNone
				s.ChooseAndOpenLocalProject()
			}
			if widgets.IconBtn(c, p, "x", i18n.L("关闭", "Close"), 24, p.Tx2, false).Clicked() {
				s.Modal = state.ModalNone
			}
		})

		// IDEA 2-pane Get from VCS body: Left Source Rail | Right Git Clone Form
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left VCS source rail (156px)
			ui.Column(c).Width(156).FillHeight().Background(p.BgSide).
				BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Padding(10, 8).Gap(3).Shrink(0).Children(func() {
				sources := []struct {
					id, icon, label string
				}{
					{"url", "link-2", i18n.L("仓库 URL", "Repository URL")},
					{"github", "git-branch", "GitHub"},
					{"gitlab", "git-fork", "GitLab"},
					{"recent", "clock", i18n.L("近期项目", "Recent")},
				}
				for _, src := range sources {
					it := src
					active := s.CloneVCSHost == it.id
					btn := ui.ButtonBase(c).Height(30).FillWidth().Padding(0, 10).Radius(6).
						AlignItems(ui.Center).Justify(ui.Start).Gap(8).Cursor(ui.CursorPointer).Label(it.label)
					fg := p.Tx2
					if active {
						btn.Background(p.BgActive)
						fg = p.Tx
					} else if btn.Hovered() {
						btn.Background(p.BgHover)
						fg = p.Tx
					}
					btn.Children(func() {
						widgets.Icon(c, it.icon, 14, fg)
						ui.Text(c, it.label).FontSize(12.5).TextColor(fg).SingleLine()
					})
					if btn.Clicked() {
						s.CloneVCSHost = it.id
						if s.CloneURL == "" {
							switch it.id {
							case "github":
								s.CloneURL = "https://github.com/"
							case "gitlab":
								s.CloneURL = "https://gitlab.com/"
							}
						}
					}
				}
			})

			// Right Pane: Recent Projects OR Git Clone Form
			if s.CloneVCSHost == "recent" {
				ui.Column(c).Grow(1).FillHeight().Padding(14, 16).Gap(10).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, fmt.Sprintf(i18n.L("近期打开的项目 (%d)", "Recent Projects (%d)"), len(s.RecentProjects))).FontSize(13).FontWeight(600).TextColor(p.Tx).Grow(1)
						if widgets.Btn(c, p, widgets.BtnPrimary, 26, "folder-open", i18n.L("选择其他目录…", "Open Folder…"), "").Clicked() {
							s.Modal = state.ModalNone
							s.ChooseAndOpenLocalProject()
						}
					})
					if len(s.RecentProjects) == 0 {
						ui.Column(c).Grow(1).FillWidth().Center().Gap(8).Children(func() {
							widgets.Icon(c, "clock", 26, p.Tx3)
							ui.Text(c, i18n.L("暂无近期打开的项目", "No Recent Projects")).FontSize(13).TextColor(p.Tx2)
						})
					} else {
						ui.Scroll(c).Grow(1).FillWidth().Children(func() {
							ui.Column(c).FillWidth().Gap(5).Children(func() {
								for _, item := range s.RecentProjects {
									rp := item
									c.Key("open-modal-recent-" + rp.Path)
									ui.Row(c).FillWidth().Padding(5, 8).Radius(8).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
										row := ui.ButtonBase(c).Grow(1).MinWidth(0).Padding(2, 4).Radius(6).
											Justify(ui.Start).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(rp.Name)
										if row.Hovered() {
											row.Background(p.BgHover)
										}
										row.Children(func() {
											widgets.ProjTile(c, rp.Abbr, rp.Color, 22)
											ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
												ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
													ui.Text(c, rp.Name).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
													if rp.Branch != "" {
														widgets.Chip(c, p, "git-branch", rp.Branch, p.Tx2, p.BgHover)
													}
													ui.Spacer(c)
													if rel := state.FormatRelativeTime(rp.LastOpened); rel != "" {
														ui.Text(c, rel).FontSize(10.5).TextColor(p.Tx3).SingleLine().Shrink(0)
													}
												})
												ui.Text(c, state.ShortProjectPath(rp.Path)).Font("monospace").FontSize(11).TextColor(p.Tx3).SingleLine().Ellipsis("…")
											})
										})
										if row.Clicked() {
											if err := s.OpenLocalProject(rp.Path); err != nil {
												s.Toast("err", err.Error())
											} else {
												s.Modal = state.ModalNone
											}
										}
										if widgets.IconBtn(c, p, "x", i18n.L("移除", "Remove"), 20, p.Tx3, false).Clicked() {
											s.RemoveRecentProject(rp.Path)
										}
									})
								}
							})
						})
					}
				})
				return
			}

			// Right Clone Form
			ui.Column(c).Grow(1).FillHeight().Padding(18, 20).Gap(14).Children(func() {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.L("版本控制", "Version control")).FontSize(12.5).TextColor(p.Tx2).Width(84)
					widgets.Chip(c, p, "git-branch", "Git", p.Accent, p.AccentSoft)
				})

				urlPh := "https://github.com/org/repo.git  /  git@github.com:org/repo.git"
				if s.CloneVCSHost == "gitlab" {
					urlPh = "https://gitlab.com/group/project.git"
				}
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "URL").FontSize(12.5).TextColor(p.Tx2).Width(84)
					in := ui.TextInputBase(c, &s.CloneURL).AutoFocus().Height(30).Padding(0, 10).Radius(7).
						Background(p.BgInput).Border(1, p.Line2).Font("monospace").FontSize(12).TextColor(p.Tx).
						Grow(1).Placeholder(urlPh).Label("Git URL")
					if in.Submitted() && !s.CloneRunning {
						s.CloneAndOpenProject()
					}
				})

				targetDir := s.CloneTargetDir()
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.L("目录", "Directory")).FontSize(12.5).TextColor(p.Tx2).Width(84)
					ui.Row(c).Height(30).Grow(1).Padding(0, 10).Radius(7).Background(p.BgInput).Border(1, p.Line2).AlignItems(ui.Center).Gap(6).Children(func() {
						widgets.Icon(c, "folder", 13, p.FolderIcon)
						ui.Text(c, targetDir).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
					})
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "folder-open", i18n.L("浏览…", "Browse…"), "").Clicked() {
						s.ChooseCloneBaseDir()
					}
				})

				if s.CloneRunning {
					ui.Row(c).FillWidth().Padding(8, 12).Radius(8).Background(p.AccentWeak).Border(1, p.AccentSoft).Gap(8).AlignItems(ui.Center).Children(func() {
						widgets.Icon(c, "refresh-cw", 14, p.Accent)
						ui.Text(c, i18n.L("正在克隆仓库，请稍候…", "Cloning repository…")).FontSize(12).TextColor(p.Accent)
					})
				}
				if s.CloneError != "" {
					ui.Row(c).FillWidth().Padding(8, 12).Radius(8).Background(p.Red.Alpha(0.12)).Border(1, p.Red.Alpha(0.4)).Gap(8).AlignItems(ui.Center).Children(func() {
						widgets.Icon(c, "circle-x", 14, p.Red)
						ui.Text(c, s.CloneError).FontSize(12).TextColor(p.Red).Grow(1)
					})
				}

				ui.Spacer(c)

				ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
					if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
						s.Modal = state.ModalNone
					}
					lbl := i18n.L("克隆", "Clone")
					if s.CloneRunning {
						lbl = i18n.L("克隆中…", "Cloning…")
					}
					if widgets.Btn(c, p, widgets.BtnPrimary, 28, "download", lbl, "⏎").Clicked() && !s.CloneRunning {
						s.CloneAndOpenProject()
					}
				})
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func newBranchModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 460, 0, i18n.L("新建 Git 分支", "Create New Branch"), func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "git-branch-plus", 16, p.Accent)
				ui.Text(c, i18n.L("新建分支", "Create New Branch")).FontSize(14).FontWeight(600).TextColor(p.Tx).Grow(1)
				if s.NewBranchBase != "" {
					widgets.Tag(c, p, i18n.L("基于 ", "from ")+s.NewBranchBase, p.Tx2, p.Line, p.BgInput)
				}
			})
			in := ui.TextInput(c, &s.NewBranchName).AutoFocus().FillWidth().Font("monospace").Placeholder("feat/my-feature").Label(i18n.L("新分支名称", "New branch name"))
			doCreate := func() {
				if strings.TrimSpace(s.NewBranchName) == "" {
					s.Toast("warn", i18n.L("请输入分支名称", "Please enter a branch name"))
					return
				}
				s.GitCreateBranch(s.NewBranchName, s.NewBranchBase, s.NewBranchCheckout, s.NewBranchWorktree)
				s.Modal = state.ModalNone
			}
			if in.Submitted() {
				doCreate()
			}
			ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
				ck := 0
				if s.NewBranchCheckout {
					ck = 1
				}
				if widgets.TriCheck(c, p, ck, i18n.L("签出分支", "Checkout branch")) {
					s.NewBranchCheckout = !s.NewBranchCheckout
				}
				ui.Text(c, i18n.L("创建后立即签出", "Checkout branch")).FontSize(12.5).TextColor(p.Tx)

				wt := 0
				if s.NewBranchWorktree {
					wt = 1
				}
				if widgets.TriCheck(c, p, wt, i18n.L("新建 Worktree", "New worktree")) {
					s.NewBranchWorktree = !s.NewBranchWorktree
				}
				ui.Text(c, i18n.L("在独立 Worktree 中创建", "Create in new Worktree")).FontSize(12.5).TextColor(p.Tx)
			})
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "git-branch-plus", i18n.L("创建分支", "Create"), "⏎").Clicked() {
					doCreate()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func renameBranchModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 440, 0, i18n.L("重命名分支", "Rename Branch"), func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Text(c, fmt.Sprintf(i18n.L("重命名分支 '%s'", "Rename branch '%s'"), s.RenameBranchFrom)).FontSize(14).FontWeight(600).TextColor(p.Tx)
			in := ui.TextInput(c, &s.RenameBranchTo).AutoFocus().FillWidth().Font("monospace").Label(i18n.L("新分支名", "New name"))
			doRename := func() {
				s.GitRenameBranch(s.RenameBranchFrom, s.RenameBranchTo)
				s.Modal = state.ModalNone
			}
			if in.Submitted() {
				doRename()
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "check", i18n.L("重命名", "Rename"), "⏎").Clicked() {
					doRename()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func stashModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 440, 0, i18n.L("储藏改动 (Git Stash)", "Stash Changes"), func() {
		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "archive", 16, p.Accent)
				ui.Text(c, i18n.L("储藏当前工作区改动", "Stash Working Tree Changes")).FontSize(14).FontWeight(600).TextColor(p.Tx)
			})
			in := ui.TextInput(c, &s.StashDraftMsg).AutoFocus().FillWidth().Placeholder(i18n.L("储藏说明（可选）", "Stash message (optional)")).Label("Stash message")
			doStash := func() {
				s.GitStashPush(s.StashDraftMsg)
				s.Modal = state.ModalNone
			}
			if in.Submitted() {
				doStash()
			}
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "archive", i18n.L("创建储藏", "Create Stash"), "⏎").Clicked() {
					doStash()
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func gitResetModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	short := s.ResetTargetHash
	if len(short) > 7 {
		short = short[:7]
	}
	closed := widgets.ModalShell(c, p, 480, 0, i18n.L("重置当前分支 (Git Reset)", "Reset Current Branch to Here"), func() {
		ui.Column(c).FillWidth().Padding(18).Gap(10).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				widgets.Icon(c, "rotate-ccw", 16, p.Yellow)
				ui.Text(c, fmt.Sprintf(i18n.L("将当前分支重置到 %s", "Reset current branch to %s"), short)).FontSize(14).FontWeight(600).TextColor(p.Tx)
			})
			opt := func(mode, title, desc string, danger bool) {
				on := s.ResetMode == mode
				b := ui.ButtonBase(c).FillWidth().Padding(9, 12).Radius(8).Border(1, func() ui.Color {
					if on {
						return p.Accent
					}
					return p.Line2
				}()).Cursor(ui.CursorPointer).Label(title)
				if on {
					b.Background(p.AccentWeak)
				}
				b.Children(func() {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						fg := p.Tx
						if danger {
							fg = p.Red
						}
						ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(fg)
						ui.Text(c, desc).FontSize(11.5).TextColor(p.Tx3)
					})
				})
				if b.Clicked() {
					s.ResetMode = mode
				}
			}
			opt("soft", "Soft", i18n.L("保留所有改动并在暂存区 (Index)", "Keep all changes staged in index"), false)
			opt("mixed", "Mixed ("+i18n.L("默认", "Default")+")", i18n.L("保留工作区改动，取消暂存", "Keep working tree changes unstaged"), false)
			opt("hard", "Hard", i18n.L("彻底丢弃该提交之后的所有本地改动（不可恢复）", "Discard all local changes after this commit (irreversible)"), true)

			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				st := widgets.BtnPrimary
				if s.ResetMode == "hard" {
					st = widgets.BtnDanger
				}
				if widgets.Btn(c, p, st, 28, "rotate-ccw", i18n.L("执行重置", "Reset"), "").Clicked() {
					s.GitResetToCommit(s.ResetTargetHash, s.ResetMode)
					s.Modal = state.ModalNone
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

func renderToasts(c *ui.Context, p theme.Palette, s *state.AppState) {
	now := time.Now()
	var active []state.Toast
	for _, t := range s.Toasts {
		if now.Before(t.Until) {
			active = append(active, t)
		}
	}
	s.Toasts = active
	if len(active) == 0 {
		return
	}
	ui.Overlay(c, func() {
		ui.Column(c).Absolute().Right(16).Bottom(36).Gap(6).AlignItems(ui.End).Children(func() {
			for _, t := range active {
				ic, col := "info", p.Accent
				switch t.Kind {
				case "ok":
					ic, col = "circle-check", p.Green
				case "warn":
					ic, col = "triangle-alert", p.Yellow
				case "err":
					ic, col = "circle-x", p.Red
				}
				ui.Row(c).Padding(8, 12).Radius(9).Background(p.BgMenu).Border(1, p.Line2).
					Shadow(0, 8, 24, 0, p.Shadow1).AlignItems(ui.Center).Gap(8).Children(func() {
					widgets.Icon(c, ic, 14, col)
					ui.Text(c, t.Message).FontSize(12.5).TextColor(p.Tx).SingleLine()
				})
			}
		})
	})
}

func execAction(s *state.AppState, id string) {
	switch id {
	case "newThread":
		s.ToggleNavView("newthread")
	case "openSettings":
		if s.Modal == state.ModalSettings {
			s.Modal = state.ModalNone
		} else {
			s.Modal = state.ModalSettings
		}
	case "recentFiles":
		s.Modal = state.ModalSwitcher
	case "cheatsheet":
		if s.Modal == state.ModalCheatsheet {
			s.Modal = state.ModalNone
		} else {
			s.Modal = state.ModalCheatsheet
		}
	case "branches":
		s.BranchSubTarget = ""
		s.Modal = state.ModalBranchPopup
	case "switchModel":
		s.Modal = state.ModalModelMenu
	case "toggleSidebar":
		s.ToggleSidebar()
	case "toggleAgent":
		s.SetAgentCollapsed(!s.Layout.AgentCollapsed)
	case "view.workflows":
		s.ToggleNavView("workflows")
	case "view.automations":
		s.ToggleNavView("automations")
	case "tool.editor":
		s.ActivateTool(dock.ToolEditor, true)
	case "tool.changes":
		s.ActivateTool(dock.ToolChanges, true)
	case "commit":
		s.ActivateTool(dock.ToolChanges, false)
	case "tool.git":
		s.ActivateTool(dock.ToolGit, true)
	case "tool.run":
		s.ActivateTool(dock.ToolRun, true)
	case "run":
		s.StartRunConfig(nil)
	case "tool.debug":
		s.ActivateTool(dock.ToolDebug, true)
	case "debug":
		s.StartDebugConfig(nil)
	case "tool.ssh":
		s.ActivateTool(dock.ToolSSH, true)
	case "tool.database":
		s.ActivateTool(dock.ToolDatabase, true)
	case "tool.http":
		s.ActivateTool(dock.ToolHTTP, true)
	case "tool.find":
		s.ActivateTool(dock.ToolFind, true)
	case "findUsages":
		s.ActivateTool(dock.ToolFind, false)
	case "tool.terminal":
		s.ActivateTool(dock.ToolTerminal, true)
	case "gotoDecl":
		s.GoToDeclarationOrUsages(-1)
	case "gotoImpl":
		s.GoToImplementation()
	case "gotoType":
		s.GoToTypeDeclaration()
	case "gotoSuper":
		s.GoToSuperMethod()
	case "gotoLine":
		s.OpenGoToLine()
	case "quickDef":
		s.OpenQuickDefinition()
	case "showUsages":
		s.FindUsagesAtEditorCursor(false)
	case "fileStructure":
		s.OpenFileStructure()
	case "intentions":
		s.Modal = state.ModalIntentions
	case "toggleBlame":
		s.BlameOn = !s.BlameOn
	case "navBack":
		s.NavBack()
	case "navForward":
		s.NavForward()
	case "evalExpr":
		s.Modal = state.ModalEvalExpr
	}
}

// gitUpdateModal renders IntelliJ IDEA's "Update Project" (⌘T) modal.
func gitUpdateModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	closed := widgets.ModalShell(c, p, 480, 0, i18n.L("更新项目 (Update Project)", "Update Project"), func() {
		ui.Row(c).Height(42).FillWidth().Padding(0, 16).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "arrow-down-to-line", 15, p.Accent)
			ui.Text(c, i18n.L("更新项目", "Update Project")).FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			widgets.Kbd(c, p, "⌘T", false)
		})

		ui.Column(c).FillWidth().Padding(18).Gap(12).Children(func() {
			ui.Text(c, i18n.L("选择更新当前分支的方式：", "Select update type:")).FontSize(12.5).TextColor(p.Tx2)

			optCard := func(selected bool, title, desc string, onClick func()) {
				b := ui.ButtonBase(c).FillWidth().Padding(11, 14).Radius(8).Border(1, func() ui.Color {
					if selected {
						return p.Accent
					}
					return p.Line2
				}()).Cursor(ui.CursorPointer).Label(title)
				if selected {
					b.Background(p.AccentWeak)
				} else if b.Hovered() {
					b.Background(p.BgHover)
				}
				b.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
						dot := ui.Box(c).Size(15, 15).Radius(7.5).Border(1.5, func() ui.Color {
							if selected {
								return p.Accent
							}
							return p.Line3
						}()).Center().Shrink(0)
						if selected {
							dot.Children(func() {
								ui.Box(c).Size(7, 7).Radius(3.5).Background(p.Accent)
							})
						}
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.Tx)
							ui.Text(c, desc).FontSize(11.5).TextColor(p.Tx3)
						})
					})
				})
				if b.Clicked() {
					onClick()
				}
			}

			optCard(!s.GitUpdateRebase,
				i18n.L("将传入的更改合并到当前分支 (Merge)", "Merge the incoming changes into the current branch"),
				i18n.L("保留分支合并历史（git pull）", "Preserves merge history (git pull)"),
				func() { s.GitUpdateRebase = false })

			optCard(s.GitUpdateRebase,
				i18n.L("将当前分支变基到传入的更改之上 (Rebase)", "Rebase the current branch on top of the incoming changes"),
				i18n.L("保持线性提交历史（git pull --rebase）", "Keeps a clean linear history (git pull --rebase)"),
				func() { s.GitUpdateRebase = true })

			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
					s.Modal = state.ModalNone
				}
				if widgets.Btn(c, p, widgets.BtnPrimary, 28, "arrow-down-to-line", i18n.L("确定", "OK"), "⏎").Clicked() {
					rebase := s.GitUpdateRebase
					s.Modal = state.ModalNone
					s.GitPull(rebase)
				}
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

// gitPushModal renders IntelliJ IDEA's 2-pane "Push Commits" (⌘⇧K) dialog.
func gitPushModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	curBranch := "HEAD"
	if ws := s.ActiveWorkspace(); ws != nil && ws.Branch != "" {
		curBranch = ws.Branch
	}
	projName := i18n.L("当前仓库", "Repository")
	if pr := s.ActiveProject(); pr != nil {
		projName = pr.Name
	}
	upstream := s.GitPushUpstream
	if upstream == "" {
		upstream = "origin/" + curBranch
	}

	closed := widgets.ModalShell(c, p, 680, 440, i18n.L("推送提交 (Push Commits)", "Push Commits"), func() {
		ui.Row(c).Height(42).FillWidth().Padding(0, 16).Gap(8).Background(p.BgElev).
			BorderWidth(0, 0, 1, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			widgets.Icon(c, "arrow-up-from-line", 15, p.Accent)
			ui.Text(c, i18n.L("推送提交到 ", "Push Commits to ")+upstream).FontSize(13.5).FontWeight(600).TextColor(p.Tx).Grow(1)
			widgets.Kbd(c, p, "⌘⇧K", false)
		})

		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Left Pane: Repository & Branch Mapping
			ui.Column(c).Width(240).FillHeight().Background(p.BgSide).
				BorderWidth(0, 1, 0, 0).BorderColor(p.Line).Padding(12).Gap(8).Shrink(0).Children(func() {
				ui.Text(c, i18n.L("仓库与目标分支", "Repository & Target")).FontSize(11.5).FontWeight(600).TextColor(p.Tx3)
				ui.Column(c).FillWidth().Padding(10).Radius(8).Background(p.BgCard).Border(1, p.AccentLine).Gap(6).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						widgets.Icon(c, "folder-git-2", 14, p.Accent)
						ui.Text(c, projName).FontSize(12.5).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…")
					})
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						ui.Text(c, curBranch).Font("monospace").FontSize(11.5).TextColor(p.Tx).SingleLine()
						ui.Text(c, "→").FontSize(11.5).TextColor(p.Tx3)
						ui.Text(c, upstream).Font("monospace").FontSize(11.5).TextColor(p.Green).SingleLine().Ellipsis("…").Grow(1)
					})
				})
			})

			// Right Pane: Outgoing Commits List
			ui.Column(c).Grow(1).FillHeight().Padding(12).Gap(8).Children(func() {
				ui.Text(c, fmt.Sprintf(i18n.L("待推送提交 (%d)", "Outgoing Commits (%d)"), len(s.GitPushCommits))).FontSize(11.5).FontWeight(600).TextColor(p.Tx3)
				ui.Scroll(c).Grow(1).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(4).Children(func() {
						if len(s.GitPushCommits) == 0 {
							ui.Column(c).FillWidth().Padding(24).Center().Gap(6).Children(func() {
								widgets.Icon(c, "circle-check", 22, p.Green)
								ui.Text(c, i18n.L("当前分支已与远程同步，没有待推送的提交", "Branch is up to date — no outgoing commits")).FontSize(12.5).TextColor(p.Tx3)
							})
						}
						for _, cm := range s.GitPushCommits {
							ui.Row(c).FillWidth().Padding(7, 10).Radius(6).Background(p.BgCard).Border(1, p.Line).AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Text(c, cm.ShortHash).Font("monospace").FontSize(11).TextColor(p.Accent).Shrink(0)
								ui.Text(c, cm.Message).FontSize(12.5).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1)
								ui.Text(c, cm.Date).FontSize(11).TextColor(p.Tx3).SingleLine()
							})
						}
					})
				})
			})
		})

		// Footer with Force Push checkbox + Cancel / Push
		ui.Row(c).Height(48).FillWidth().Padding(0, 16).Gap(10).Background(p.BgSide).
			BorderWidth(1, 0, 0, 0).BorderColor(p.Line).AlignItems(ui.Center).Shrink(0).Children(func() {
			st := 0
			if s.GitPushForce {
				st = 1
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if widgets.TriCheck(c, p, st, "Force push") {
					s.GitPushForce = !s.GitPushForce
				}
				ui.Text(c, i18n.L("强制推送 (--force-with-lease)", "Force push (--force-with-lease)")).FontSize(12).TextColor(p.Tx2)
			})
			ui.Spacer(c)
			if widgets.Btn(c, p, widgets.BtnDefault, 28, "", i18n.L("取消", "Cancel"), "").Clicked() {
				s.Modal = state.ModalNone
			}
			btnStyle := widgets.BtnPrimary
			btnLbl := i18n.L("推送", "Push")
			if s.GitPushForce {
				btnStyle = widgets.BtnDanger
				btnLbl = i18n.L("强制推送", "Force Push")
			}
			if widgets.Btn(c, p, btnStyle, 28, "arrow-up-from-line", btnLbl, "⏎").Clicked() {
				force := s.GitPushForce
				s.Modal = state.ModalNone
				s.GitPushWithOptions(force)
			}
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}

// runMenuModal renders the IntelliJ IDEA TitleBar Run Widget anchored dropdown:
// strictly scoped to the active project, grouped by module/folder, with inline Run/Debug/Edit actions.
func runMenuModal(c *ui.Context, p theme.Palette, s *state.AppState) {
	// Filter to active project's configs (+ shared global configs with Project == "")
	var projConfigs []runcfg.RunConfig
	for i := range s.RunConfigs {
		rc := s.RunConfigs[i]
		if s.ProjectID != "" && rc.Project != "" && rc.Project != s.ProjectID {
			continue
		}
		projConfigs = append(projConfigs, runcfg.Clone(rc))
	}

	q := strings.ToLower(strings.TrimSpace(s.RunMenuQuery))
	var visible []runcfg.RunConfig
	for _, rc := range projConfigs {
		if q != "" && !strings.Contains(strings.ToLower(rc.Name+" "+rc.Folder+" "+runcfg.Preview(rc)), q) {
			continue
		}
		visible = append(visible, rc)
	}

	estH := float32(148 + len(visible)*38)
	if len(projConfigs) > 4 {
		estH += 34
	}
	if estH > 460 {
		estH = 460
	}

	projTitle := i18n.L("运行 / 调试配置", "Run / Debug Configurations")
	if pr := s.ActiveProject(); pr != nil {
		projTitle = pr.Name + " · " + i18n.L("运行配置", "Run Configurations")
	}

	closed := widgets.AnchoredPopup(c, p, s.PopupAnchorX, s.PopupAnchorY, s.PopupAnchored, 410, estH, 480, projTitle, func() {
		ui.Column(c).FillWidth().Padding(8).Gap(4).Children(func() {
			// IDEA Header: Active Project + Detect button
			ui.Row(c).FillWidth().Padding(2, 6, 4, 8).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, projTitle).FontSize(11.5).FontWeight(600).TextColor(p.Tx3).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				if widgets.Btn(c, p, widgets.BtnGhost, 22, "wand-sparkles", i18n.L("自动检测", "Detect"), "").Clicked() {
					s.DetectActiveProjectRunConfigs()
				}
			})

			// Quick search bar when multiple configurations exist
			if len(projConfigs) > 4 {
				ui.Box(c).FillWidth().Padding(0, 4, 4, 4).Children(func() {
					widgets.SearchBox(c, p, &s.RunMenuQuery, i18n.L("筛选运行配置…", "Filter configurations…"), 26)
				})
			}

			if len(projConfigs) == 0 {
				ui.Column(c).FillWidth().Padding(16, 10).Center().Gap(6).Children(func() {
					ui.Text(c, i18n.L("当前项目暂无运行配置", "No Run Configurations for Active Project")).FontSize(12.5).TextColor(p.Tx2)
					ui.Text(c, i18n.L("点击下方「新增配置」选择模板，或点击右上角「自动检测」", "Add a template below or click Detect")).FontSize(11.5).TextColor(p.Tx3)
				})
			} else if len(visible) == 0 {
				ui.Text(c, i18n.L("无匹配的运行配置", "No matching configurations")).FontSize(12).TextColor(p.Tx3).Padding(12, 10)
			} else {
				// Group visible configs by module/folder (preserving discovery order)
				type cfgGroup struct {
					folder string
					items  []runcfg.RunConfig
				}
				var groups []cfgGroup
				gIdx := map[string]int{}
				for _, rc := range visible {
					f := rc.Folder
					if idx, ok := gIdx[f]; ok {
						groups[idx].items = append(groups[idx].items, rc)
					} else {
						gIdx[f] = len(groups)
						groups = append(groups, cfgGroup{folder: f, items: []runcfg.RunConfig{rc}})
					}
				}
				showGroupHeaders := len(groups) > 1 || (len(groups) == 1 && groups[0].folder != "")

				ui.Scroll(c).MaxHeight(310).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(2).Children(func() {
						for _, grp := range groups {
							if showGroupHeaders {
								hdr := grp.folder
								if hdr == "" {
									hdr = i18n.L("项目根目录", "Project Root")
								}
								ui.Row(c).FillWidth().Padding(5, 8, 2, 8).AlignItems(ui.Center).Gap(5).Children(func() {
									widgets.Icon(c, "folder", 11, p.FolderIcon)
									ui.Text(c, hdr).FontSize(10.5).FontWeight(600).TextColor(p.Tx3).SingleLine()
								})
							}
							for _, item := range grp.items {
								rc := item
								tm := runcfg.TypeByID(rc.Type)
								active := rc.ID == s.ActiveRunID
								row := ui.Row(c).Height(36).FillWidth().Padding(0, 6).Radius(7).AlignItems(ui.Center).Gap(4)
								if active {
									row.Background(p.AccentSoft)
								}
								row.Children(func() {
									selBtn := ui.ButtonBase(c).Grow(1).MinWidth(0).FillHeight().Padding(0, 4).Radius(6).
										Justify(ui.Start).AlignItems(ui.Center).Gap(7).Cursor(ui.CursorPointer).Label(rc.Name)
									if !active && selBtn.Hovered() {
										selBtn.Background(p.BgHover)
									}
									selBtn.Children(func() {
										widgets.Icon(c, tm.Icon, 13.5, p.Green)
										ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
											ui.Text(c, rc.Name).FontSize(12.5).FontWeight(func() int {
												if active {
													return 600
												}
												return 400
											}()).TextColor(p.Tx).SingleLine().Ellipsis("…")
											ui.Text(c, runcfg.Preview(rc)).Font("monospace").FontSize(10).TextColor(p.Tx3).SingleLine().Ellipsis("…")
										})
										if active {
											widgets.Icon(c, "check", 12, p.Accent)
										}
									})
									if selBtn.Clicked() {
										s.ActiveRunID = rc.ID
										s.Modal = state.ModalNone
									}
									if widgets.IconBtn(c, p, "play", i18n.L("运行 ", "Run ")+rc.Name, 24, p.Green, false).Clicked() {
										s.Modal = state.ModalNone
										s.StartRunConfig(&rc)
									}
									if tm.Debug {
										if widgets.IconBtn(c, p, "bug", i18n.L("调试 ", "Debug ")+rc.Name, 24, p.Accent, false).Clicked() {
											s.Modal = state.ModalNone
											s.StartDebugConfig(&rc)
										}
									}
									if widgets.IconBtn(c, p, "pencil", i18n.L("编辑 ", "Edit ")+rc.Name, 22, p.Tx3, false).Clicked() {
										s.OpenRunConfigDialog()
										s.RunCfgSelID = rc.ID
										s.RunCfgAddOpen = false
									}
								})
							}
						}
					})
				})
			}

			widgets.HSep(c, p)

			actionRow := func(icon, label, hint string, accent bool, onClick func()) {
				b := ui.ButtonBase(c).Height(28).FillWidth().Padding(0, 8).Radius(6).
					Justify(ui.Start).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(label)
				if b.Hovered() {
					b.Background(p.BgHover)
				}
				fg := p.Tx
				icCol := p.Tx2
				if accent {
					fg = p.Accent
					icCol = p.Accent
				}
				b.Children(func() {
					widgets.Icon(c, icon, 13.5, icCol)
					ui.Text(c, label).FontSize(12.5).TextColor(fg).Grow(1)
					if hint != "" {
						ui.Text(c, hint).FontSize(11).TextColor(p.Tx3)
					}
				})
				if b.Clicked() {
					onClick()
				}
			}

			actionRow("plus", i18n.L("新增配置（选择模板）…", "Add New Configuration…"), i18n.L("15 种类型", "15 types"), true, func() {
				s.OpenRunConfigDialog()
				s.RunCfgAddOpen = true
				s.RunCfgAddQuery = ""
			})
			actionRow("sliders-horizontal", i18n.L("编辑配置…", "Edit Configurations…"), "", false, func() {
				s.OpenRunConfigDialog()
				s.RunCfgAddOpen = false
			})
		})
	})
	if closed {
		s.Modal = state.ModalNone
	}
}
