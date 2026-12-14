package app

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	"omni/internal/agent"
	"omni/internal/i18n"
	"omni/internal/keymap"
	"omni/internal/state"
	"omni/internal/view/automation"
	"omni/internal/view/dock"
	"omni/internal/view/extensions"
	"omni/internal/view/overlays"
	"omni/internal/view/shell"
	"omni/internal/view/theme"
	"omni/internal/view/thread"
	"omni/internal/view/tools"
	"omni/internal/view/widgets"
	wfview "omni/internal/view/workflow"
)

// App holds the Omni native UI application root view and state.
type App struct {
	State         *state.AppState
	PersistLayout bool

	doubleShift keymap.DoubleShiftDetector
	prevMods    ui.Modifiers
	prevModal   state.ModalKind
}

// New creates a clean App with zero pre-filled demo/mock data.
func New() *App {
	return &App{State: state.NewCleanState()}
}

// NewSeeded creates an App with the prototype fixture dataset (used by full-fixture tests).
func NewSeeded() *App {
	return &App{State: state.NewSeedState()}
}

// LoadPersistedLayout loads ~/.omni/layout.json and ~/.omni/recent_projects.json into App state
// and enables automatic persistence on layout/project changes.
func (a *App) LoadPersistedLayout() {
	a.State.Layout = dock.Load()
	a.PersistLayout = true
	a.State.OnLayoutChanged = a.saveLayoutIfEnabled
	a.State.SyncLayoutSettings()
	a.State.LoadRecentProjects()
	a.State.LoadAllPersistedSDKs()
	a.State.LoadSSHHosts()
	a.State.LoadSkillMarkets()
	a.State.LoadWorkflows()
	a.State.LoadAutomations()
	a.State.LoadCustomProviders()
	a.State.LoadComputerUse()
	a.State.LoadCachedCLIModels()
	a.State.RefreshAllCLIModelsAsync()
}

func (a *App) saveLayoutIfEnabled() {
	if a.PersistLayout {
		_ = a.State.Layout.Save()
	}
}

// View is the immediate-mode mygo native UI entry point (§4.4).
func (a *App) View(c *ui.Context) {
	s := a.State
	i18n.Set(s.Locale)
	p := theme.For(s.Layout.Theme, s.Layout.Accent)
	c.SetTheme(p.UITheme())

	// Double-Shift detection for Search Everywhere (PRD F-NV-01 / §4.22)
	curMods := c.Modifiers()
	if curMods == ui.Shift && a.prevMods&ui.Shift == 0 {
		if a.doubleShift.OnShiftDown(time.Now()) {
			s.SETab = "all"
			s.SEQuery = ""
			s.Modal = state.ModalSearchEvery
		}
	} else if curMods != 0 && curMods != ui.Shift {
		a.doubleShift.OnOtherKey()
	}
	a.prevMods = curMods

	w, h := c.Size()
	cuActive := s.ComputerUse != nil && s.ComputerUse.Status().Active
	bannerH := float32(0)
	if cuActive {
		bannerH = 32
	}
	comp := dock.Resolve(dock.Size{W: w, H: h - bannerH}, s.Layout)

	// Root global keyboard shortcuts (PRD 4.13)
	root := ui.Column(c).Fill().Background(p.Bg)
	if px, py, over := root.PointerPosition(); over {
		s.PointerX = px
		s.PointerY = py
		s.PointerValid = true
	}
	a.handleShortcuts(root)

	root.Children(func() {
		// 1. Top Title Bar (42px)
		shell.TitleBar(c, p, s, comp)

		// 1b. Computer Use Global Kill Switch Banner (visible whenever Agent is actively controlling the desktop)
		if cuActive {
			st := s.ComputerUse.Status()
			actionText := st.CurrentAction
			if actionText == "" {
				actionText = i18n.L("正在操控桌面", "Controlling desktop")
			}
			ui.Row(c).Height(bannerH).FillWidth().Padding(0, 14).Gap(8).
				Background(p.Red.Alpha(0.18)).BorderWidth(0, 0, 1, 0).BorderColor(p.Red.Alpha(0.45)).
				AlignItems(ui.Center).Shrink(0).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(p.Red).Shrink(0)
				widgets.Icon(c, "monitor", 14, p.Red)
				ui.Text(c, i18n.L("Agent 正在操控桌面 · ", "Agent controlling desktop · ")+actionText).
					FontSize(12).FontWeight(600).TextColor(p.Tx).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				ui.Text(c, i18n.L("按 Esc 或 ⌘. 立即接管", "Press Esc or ⌘. to take over")).
					FontSize(11.5).TextColor(p.Tx2).SingleLine().Shrink(0)
				takeBtn := ui.ButtonBase(c).Height(22).Padding(0, 10).Radius(6).Background(p.Red).
					AlignItems(ui.Center).Gap(5).Shrink(0).Cursor(ui.CursorPointer).Label(i18n.L("立即接管桌面", "Emergency Take Over"))
				takeBtn.Children(func() {
					widgets.Icon(c, "square", 10, p.White)
					ui.Text(c, i18n.L("立即接管", "Take Over")).FontSize(11.5).FontWeight(600).TextColor(p.White).SingleLine()
				})
				if takeBtn.Clicked() {
					s.EmergencyStopComputerUse()
				}
			})
		}

		// 2. Main Body Row
		ui.Row(c).Height(comp.BodyH).FillWidth().AlignItems(ui.Stretch).Children(func() {
			// Collapsed Agent Rail (44px)
			shell.AgentRail(c, p, s)

			// Left Threads Sidebar (268px / 232px / 0)
			shell.Sidebar(c, p, s, comp)

			renderAgent := func() {
				ui.Box(c).Fill().Background(p.Bg).Clip().Children(func() {
					switch s.View {
					case "newthread":
						thread.NewThreadView(c, p, s, comp.AgentW)
					case "automations":
						automation.View(c, p, s)
					case "workflows":
						wfview.View(c, p, s)
					case "extensions":
						extensions.View(c, p, s)
					default:
						thread.ThreadView(c, p, s, comp.AgentW)
					}
				})
			}

			// Center Agent + Right IDE with interactive draggable splitter when both are visible
			switch {
			case comp.AgentW > 0 && comp.IDEW > 0:
				splitTotal := comp.AgentW + comp.IDEW
				agentSize := comp.AgentW
				sp := ui.Split(c, &agentSize, renderAgent, func() {
					a.renderIDEDock(c, p, s, comp)
				}).Grow(1).FillHeight()
				if sp.Changed() {
					newIDE := splitTotal - agentSize
					if newIDE < dock.IDEMinWidth {
						newIDE = dock.IDEMinWidth
					}
					if s.Layout.Sizes == nil {
						s.Layout.Sizes = map[string]float32{}
					}
					if s.Layout.Touched == nil {
						s.Layout.Touched = map[string]bool{}
					}
					s.Layout.Sizes["ide.width"] = newIDE
					s.Layout.Touched["ide.width"] = true
					a.saveLayoutIfEnabled()
				}
			case comp.AgentW > 0:
				ui.Box(c).Width(comp.AgentW).FillHeight().Shrink(0).Children(renderAgent)
			case comp.IDEW > 0:
				ui.Box(c).Width(comp.IDEW).FillHeight().Shrink(0).Children(func() {
					a.renderIDEDock(c, p, s, comp)
				})
			}

			// Sticky Right Tool Stripe (42px)
			shell.RightStripe(c, p, s)
		})

		// 3. Bottom Status Bar (26px)
		shell.StatusBar(c, p, s, comp)
	})

	// Floating Tool Windows (suppressed when IDE module is disabled)
	if !s.Layout.IDEDisabled {
		renderFloatingTools(c, p, s, comp)
	}

	// Automatically anchor newly-opened button popovers to the exact live pointer position
	// (while keyboard-triggered popups clear PopupFromKey and center cleanly).
	if s.Modal != a.prevModal {
		if s.Modal != state.ModalNone {
			if s.PopupFromKey {
				s.PopupAnchored = false
				s.PopupFromKey = false
			} else if !s.PopupAnchored && s.PointerValid {
				s.PopupAnchorX = s.PointerX
				s.PopupAnchorY = s.PointerY
				s.PopupAnchored = true
				if s.Modal == state.ModalContextMenu && !s.ContextMenuAnchored {
					s.ContextMenuX = s.PointerX
					s.ContextMenuY = s.PointerY
					s.ContextMenuAnchored = true
				}
			}
		} else {
			s.PopupAnchored = false
			s.ContextMenuAnchored = false
			s.UsagePopupAnchored = false
		}
		a.prevModal = s.Modal
	}

	// Overlays, Modals & Toasts
	overlays.Render(c, p, s)
}

func (a *App) handleShortcuts(root ui.Element) {
	s := a.State
	// Navigation & Search
	if root.Shortcut(ui.Cmd|ui.Shift, ui.KeyA) {
		s.SETab = "actions"
		s.SEQuery = ""
		s.Modal = state.ModalSearchEvery
	}
	if root.Shortcut(ui.Cmd, ui.KeyO) {
		s.SETab = "classes"
		s.SEQuery = ""
		s.Modal = state.ModalSearchEvery
	}
	if root.Shortcut(ui.Cmd|ui.Shift, ui.KeyO) {
		s.SETab = "files"
		s.SEQuery = ""
		s.Modal = state.ModalSearchEvery
	}
	if root.Shortcut(ui.Cmd|ui.Alt, ui.KeyO) {
		s.SETab = "symbols"
		s.SEQuery = ""
		s.Modal = state.ModalSearchEvery
	}
	if root.Shortcut(ui.Cmd|ui.Shift, ui.KeyF) {
		s.SETab = "text"
		s.SEQuery = ""
		s.Modal = state.ModalSearchEvery
	}
	if root.Shortcut(ui.Cmd, ui.KeyE) {
		s.Modal = state.ModalSwitcher
	}
	if root.Shortcut(ui.Cmd, ui.KeyB) || root.Shortcut(0, ui.KeyF12) {
		s.GoToDeclarationOrUsages(-1)
	}
	if root.Shortcut(ui.Cmd|ui.Alt, ui.KeyB) {
		s.GoToImplementation()
	}
	if root.Shortcut(ui.Cmd|ui.Shift, ui.KeyB) {
		s.GoToTypeDeclaration()
	}
	if root.Shortcut(ui.Cmd, ui.KeyU) {
		s.GoToSuperMethod()
	}
	if root.Shortcut(ui.Alt, ui.KeyF7) {
		s.FindUsagesAtEditorCursor(true)
	}
	if root.Shortcut(ui.Cmd|ui.Alt, ui.KeyF7) {
		s.FindUsagesAtEditorCursor(false)
	}
	if root.Shortcut(ui.Alt, ui.KeySpace) || root.Shortcut(ui.Cmd, ui.KeyY) {
		s.OpenQuickDefinition()
	}
	if root.Shortcut(ui.Cmd, ui.KeyF12) {
		s.OpenFileStructure()
	}
	if root.Shortcut(ui.Cmd, ui.KeyL) {
		s.OpenGoToLine()
	}
	if root.Shortcut(ui.Alt, ui.KeyEnter) {
		s.Modal = state.ModalIntentions
	}
	if root.Shortcut(ui.Cmd, ui.KeyBracketLeft) || root.Shortcut(ui.Cmd|ui.Alt, ui.KeyLeft) {
		s.NavBack()
	}
	if root.Shortcut(ui.Cmd, ui.KeyBracketRight) || root.Shortcut(ui.Cmd|ui.Alt, ui.KeyRight) {
		s.NavForward()
	}

	// Run / Debug / VCS
	if root.Shortcut(ui.Alt, ui.KeyF8) && s.Layout.IsToolEnabled(dock.ToolDebug) {
		s.Modal = state.ModalEvalExpr
	}
	if root.Shortcut(ui.Ctrl, ui.KeyR) && s.Layout.IsToolEnabled(dock.ToolRun) {
		s.StartRunConfig(nil)
	}
	if root.Shortcut(ui.Ctrl, ui.KeyD) && s.Layout.IsToolEnabled(dock.ToolDebug) {
		s.StartDebugConfig(nil)
	}
	if root.Shortcut(ui.Ctrl, ui.KeyV) {
		s.BranchSubTarget = ""
		s.PopupFromKey = true
		s.Modal = state.ModalBranchPopup
	}
	if root.Shortcut(ui.Cmd, ui.KeyK) {
		s.Layout.Activate(dock.ToolChanges, false)
	}
	if root.Shortcut(ui.Cmd, ui.KeyT) {
		s.GitUpdateRebase = fmt.Sprint(s.Settings.Get("git.update")) == "rebase"
		s.Modal = state.ModalGitUpdate
	}
	if root.Shortcut(ui.Cmd|ui.Shift, ui.KeyK) {
		s.OpenGitPushDialog()
	}

	// Tool Windows
	if root.Shortcut(ui.Cmd, ui.Key1) {
		s.Layout.Activate(dock.ToolEditor, false)
	}
	if root.Shortcut(ui.Cmd, ui.Key3) {
		s.Layout.Activate(dock.ToolFind, false)
	}
	if root.Shortcut(ui.Cmd, ui.Key4) {
		s.Layout.Activate(dock.ToolRun, false)
	}
	if root.Shortcut(ui.Cmd, ui.Key5) {
		s.Layout.Activate(dock.ToolDebug, false)
	}
	if root.Shortcut(ui.Cmd, ui.Key9) {
		s.Layout.Activate(dock.ToolGit, false)
	}
	if root.Shortcut(ui.Cmd, ui.Key0) {
		s.Layout.Activate(dock.ToolChanges, false)
	}
	if root.Shortcut(ui.Alt, ui.KeyF12) {
		s.Layout.Activate(dock.ToolTerminal, false)
	}

	// Agent & App
	if root.Shortcut(ui.Cmd, ui.KeyN) {
		s.Layout.AgentCollapsed = false
		s.View = "newthread"
	}
	if root.Shortcut(ui.Cmd, ui.KeyI) {
		if ws := s.ActiveWorkspace(); ws != nil && ws.IDE != nil && ws.IDE.ActiveFile != "" {
			s.AddContext(agent.ContextRef{Kind: "sel", Label: fmt.Sprintf("%s:%d", filepath.Base(ws.IDE.ActiveFile), ws.IDE.CursorLine)})
			s.Layout.AgentCollapsed = false
			s.Toast("ok", "已将当前代码选区附加给 Agent")
		}
	}
	if root.Shortcut(ui.Cmd|ui.Shift, ui.KeyEnter) {
		// Approve first pending approval in active thread
		if th := s.ActiveThread(); th != nil {
			for i := range th.Messages {
				for j := range th.Messages[i].Blocks {
					b := &th.Messages[i].Blocks[j]
					if b.Kind == "approval" && b.ApprovalState == "pending" {
						s.ResolveApproval(th.ID, b.ApprovalID, true, false)
						return
					}
				}
			}
		}
	}
	if root.Shortcut(ui.Cmd, ui.KeyPeriod) {
		if s.ComputerUse != nil && s.ComputerUse.Status().Active {
			s.EmergencyStopComputerUse()
		} else if th := s.ActiveThread(); th != nil && (th.Status == "running" || th.Status == "approval") {
			s.StopThread(th.ID)
		}
	}
	if root.Shortcut(0, ui.KeyEscape) && s.Modal == state.ModalNone && s.ComputerUse != nil && s.ComputerUse.Status().Active {
		s.EmergencyStopComputerUse()
	}
	if root.Shortcut(ui.Ctrl|ui.Alt, ui.KeyP) && !s.Layout.IDEDisabled {
		s.Layout.AgentCollapsed = !s.Layout.AgentCollapsed
		a.saveLayoutIfEnabled()
	}
	if root.Shortcut(ui.Ctrl|ui.Alt, ui.KeyS) {
		s.Layout.SidebarHidden = !s.Layout.SidebarHidden
		a.saveLayoutIfEnabled()
	}
	if root.Shortcut(ui.Ctrl|ui.Alt, ui.KeyM) {
		s.PopupFromKey = true
		s.Modal = state.ModalModelMenu
	}
	if root.Shortcut(ui.Ctrl|ui.Alt, ui.KeyW) {
		s.Layout.AgentCollapsed = false
		s.View = "workflows"
	}
	if root.Shortcut(ui.Ctrl|ui.Alt, ui.KeyA) {
		s.Layout.AgentCollapsed = false
		s.View = "automations"
	}
	if root.Shortcut(ui.Cmd, ui.KeyComma) {
		s.Modal = state.ModalSettings
	}
	if root.Shortcut(ui.Shift, ui.KeySlash) {
		s.Modal = state.ModalCheatsheet
	}
}

func (a *App) renderIDEDock(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	ui.Box(c).Fill().Background(p.BgPanel).Clip().Children(func() {
		// Maximized tool window takes entire IDE area
		if s.Layout.Maximized != "" && s.Layout.IsToolEnabled(s.Layout.Maximized) {
			renderTool(c, p, s, comp, s.Layout.Maximized)
			return
		}

		mainTool := s.Layout.Active[dock.SideMain]
		if mainTool == "" || !s.Layout.IsToolEnabled(mainTool) {
			mainTool = ""
			for _, tid := range s.Layout.Docks[dock.SideMain] {
				if s.Layout.IsToolEnabled(tid) {
					mainTool = tid
					break
				}
			}
		}
		bottomTool := s.Layout.Active[dock.SideBottom]
		if !s.Layout.IsToolEnabled(bottomTool) {
			bottomTool = ""
		}
		rightTool := s.Layout.Active[dock.SideRight]
		if !s.Layout.IsToolEnabled(rightTool) {
			rightTool = ""
		}
		if mainTool == "" && bottomTool == "" && rightTool == "" {
			ui.Column(c).Fill().Center().Gap(10).Padding(24).Children(func() {
				ui.Text(c, i18n.L("所有 IDE 工具窗口均已关闭", "All IDE tool windows are disabled")).FontSize(13).FontWeight(600).TextColor(p.Tx2)
				ui.Text(c, i18n.L("可在「设置 › 窗口布局」中重新启用需要的工具，或关闭整个 IDE 模块。", "Re-enable tools or turn off the IDE module in Settings › Window Layout.")).FontSize(12).TextColor(p.Tx3)
				if btn := ui.ButtonBase(c).Height(28).Padding(0, 12).Radius(7).Background(p.AccentSoft).Border(1, p.AccentLine).Center().Cursor(ui.CursorPointer); btn.Clicked() {
					s.SettingsPage = "layout"
					s.Modal = state.ModalSettings
				} else {
					btn.Children(func() {
						ui.Text(c, i18n.L("打开窗口布局设置", "Open Window Layout Settings")).FontSize(12).TextColor(p.Accent)
					})
				}
			})
			return
		}
		showBottom := comp.BottomH > 0 && bottomTool != "" && !s.Layout.Hidden[dock.SideBottom]
		showRightBeside := !comp.RightBelowMain && comp.RightW > 0 && rightTool != "" && !s.Layout.Hidden[dock.SideRight]

		renderMainCol := func() {
			if comp.RightBelowMain && comp.RightH > 0 && rightTool != "" {
				ui.Column(c).Fill().Children(func() {
					ui.Box(c).Height(comp.MainH).FillWidth().Clip().Shrink(0).Children(func() {
						renderTool(c, p, s, comp, mainTool)
					})
					ui.Box(c).Height(1).FillWidth().Background(p.Line).Shrink(0)
					ui.Box(c).Height(comp.RightH - 1).FillWidth().Clip().Shrink(0).Children(func() {
						renderTool(c, p, s, comp, rightTool)
					})
					if showBottom {
						ui.Box(c).Height(1).FillWidth().Background(p.Line).Shrink(0)
						ui.Box(c).Height(comp.BottomH - 1).FillWidth().Clip().Shrink(0).Children(func() {
							renderTool(c, p, s, comp, bottomTool)
						})
					}
				})
				return
			}
			if showBottom {
				mainH := comp.MainH
				sp := ui.SplitVertical(c, &mainH, func() {
					ui.Box(c).Fill().Clip().Children(func() {
						renderTool(c, p, s, comp, mainTool)
					})
				}, func() {
					ui.Box(c).Fill().Clip().Children(func() {
						renderTool(c, p, s, comp, bottomTool)
					})
				}).Fill()
				if sp.Changed() {
					newBottom := comp.BodyH - mainH
					if newBottom < dock.BottomMinHeight {
						newBottom = dock.BottomMinHeight
					}
					if s.Layout.Sizes == nil {
						s.Layout.Sizes = map[string]float32{}
					}
					if s.Layout.Touched == nil {
						s.Layout.Touched = map[string]bool{}
					}
					s.Layout.Sizes["dock.bottom"] = newBottom
					s.Layout.Touched["dock.bottom"] = true
					a.saveLayoutIfEnabled()
				}
				return
			}
			ui.Box(c).Fill().Clip().Children(func() {
				renderTool(c, p, s, comp, mainTool)
			})
		}

		if showRightBeside {
			leftColW := comp.IDEW - comp.RightW
			sp := ui.Split(c, &leftColW, renderMainCol, func() {
				ui.Box(c).Fill().Clip().Children(func() {
					renderTool(c, p, s, comp, rightTool)
				})
			}).Fill()
			if sp.Changed() {
				newRight := comp.IDEW - leftColW
				if newRight < 180 {
					newRight = 180
				}
				if s.Layout.Sizes == nil {
					s.Layout.Sizes = map[string]float32{}
				}
				if s.Layout.Touched == nil {
					s.Layout.Touched = map[string]bool{}
				}
				s.Layout.Sizes["dock.right"] = newRight
				s.Layout.Touched["dock.right"] = true
				a.saveLayoutIfEnabled()
			}
		} else {
			renderMainCol()
		}
	})
}

func renderFloatingTools(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed) {
	for _, id := range s.Layout.Docks[dock.SideFloat] {
		if !s.Layout.FloatOpen[id] || !s.Layout.IsToolEnabled(id) {
			continue
		}
		tid := id
		rect := s.Layout.Floating[tid]
		if rect.W <= 0 {
			rect = dock.Rect{X: 160, Y: 90, W: 640, H: 420}
		}
		ui.Overlay(c, func() {
			ui.Box(c).Absolute().Left(rect.X).Top(rect.Y).Width(rect.W).Height(rect.H).
				Radius(10).Background(p.BgPanel).Border(1, p.Line2).
				Shadow(0, 14, 44, 0, p.Shadow1).Clip().Children(func() {
				renderTool(c, p, s, comp, tid)
			})
		})
	}
}

func renderTool(c *ui.Context, p theme.Palette, s *state.AppState, comp dock.Computed, id dock.ToolID) {
	switch id {
	case dock.ToolEditor:
		tools.EditorView(c, p, s, comp)
	case dock.ToolChanges:
		tools.ChangesView(c, p, s, comp)
	case dock.ToolGit:
		tools.GitView(c, p, s, comp)
	case dock.ToolRun:
		tools.RunView(c, p, s, comp)
	case dock.ToolDebug:
		tools.DebugView(c, p, s, comp)
	case dock.ToolDatabase:
		tools.DatabaseView(c, p, s, comp)
	case dock.ToolSSH:
		tools.SSHView(c, p, s, comp)
	case dock.ToolHTTP:
		tools.HTTPView(c, p, s, comp)
	case dock.ToolFind:
		tools.FindView(c, p, s, comp)
	case dock.ToolTerminal:
		tools.TerminalView(c, p, s, comp)
	}
}
