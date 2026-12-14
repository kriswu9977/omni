package dock

import "testing"

func TestResolveResponsiveAudit(t *testing.T) {
	sizes := []Size{{1000, 545}, {1280, 800}, {1440, 900}}
	for _, sz := range sizes {
		l := DefaultLayout()
		l.Active[SideBottom] = ToolTerminal
		l.Active[SideRight] = ToolGit
		c := Resolve(sz, l)

		totalW := c.RailW + c.SidebarW + c.AgentW + c.IDEW + c.StripeW
		if totalW > sz.W+0.5 {
			t.Errorf("%v: horizontal overflow totalW=%.1f > %.1f", sz, totalW, sz.W)
		}
		if c.MainH < MainMinHeight {
			t.Errorf("%v: MainH=%.1f < %v", sz, c.MainH, MainMinHeight)
		}
		if c.BottomH > c.BodyH*0.42+1 {
			t.Errorf("%v: untouched BottomH=%.1f exceeded 42%% of %.1f", sz, c.BottomH, c.BodyH)
		}
		if sz.W <= 1100 && c.StatusLevel != 2 {
			t.Errorf("%v: expected StatusLevel=2, got %d", sz, c.StatusLevel)
		}
		if sz.W == 1280 && c.StatusLevel != 1 {
			t.Errorf("%v: expected StatusLevel=1, got %d", sz, c.StatusLevel)
		}
		if sz.W == 1440 && c.StatusLevel != 0 {
			t.Errorf("%v: expected StatusLevel=0, got %d", sz, c.StatusLevel)
		}
		if c.IDEW < 600 && !c.RightBelowMain {
			t.Errorf("%v: expected RightBelowMain when IDEW=%.1f < 600", sz, c.IDEW)
		}
	}
}

func TestIDEDisabledAndPerToolToggles(t *testing.T) {
	t.Setenv("OMNI_HOME", t.TempDir())

	l := DefaultLayout()
	l.Active[SideBottom] = ToolTerminal
	l.FloatOpen[ToolDatabase] = true

	// 1. Disabling IDE module closes Debug/Run/Terminal/Database/HTTP/SSH/Find,
	// while preserving ToolEditor (File Tree & Viewer), ToolChanges (Git Diff/Commit), and ToolGit (Git Log)!
	l.SetIDEDisabled(true)
	if !l.IDEDisabled || l.IDEHidden || l.AgentCollapsed || l.FloatOpen[ToolDatabase] || l.Active[SideBottom] != "" || l.Active[SideMain] != ToolEditor {
		t.Fatalf("unexpected layout state after SetIDEDisabled(true): %+v", l)
	}
	for _, keptID := range []ToolID{ToolEditor, ToolChanges, ToolGit} {
		if !l.IsToolEnabled(keptID) {
			t.Fatalf("expected %s to remain enabled when IDE is disabled", keptID)
		}
	}
	for _, disabledID := range []ToolID{ToolDebug, ToolRun, ToolTerminal, ToolDatabase, ToolHTTP, ToolSSH, ToolFind} {
		if l.IsToolEnabled(disabledID) {
			t.Fatalf("expected %s to be disabled when IDEDisabled=true", disabledID)
		}
	}
	// Attempting to activate Debug/Terminal while IDE is disabled must be a no-op
	l.Activate(ToolDebug, false)
	l.Activate(ToolTerminal, false)
	if l.Active[SideBottom] != "" {
		t.Fatalf("expected Activate(ToolDebug/ToolTerminal) to be ignored while IDEDisabled=true, got bottom=%q", l.Active[SideBottom])
	}
	// Activating Git and Changes MUST work while IDE is disabled!
	l.Activate(ToolChanges, false)
	l.Activate(ToolGit, false)
	if l.Active[SideMain] != ToolChanges || l.Active[SideBottom] != ToolGit {
		t.Fatalf("expected ToolChanges and ToolGit activatable when IDEDisabled=true, got main=%q bottom=%q", l.Active[SideMain], l.Active[SideBottom])
	}
	l.Activate(ToolGit, true) // toggle bottom closed again
	l.Activate(ToolEditor, false)
	c := Resolve(Size{1440, 900}, l)
	if c.IDEW <= 0 || c.StripeW != ToolStripeWidth || c.RailW != 0 || c.BottomH != 0 || c.RightW != 0 {
		t.Fatalf("expected File Viewer + 3-icon right stripe (Files/Changes/Git) when IDEDisabled=true, got %+v", c)
	}
	// Collapsing the right pane manually via IDEHidden=true expands Agent to full remaining width
	l.IDEHidden = true
	cCollapsed := Resolve(Size{1440, 900}, l)
	if cCollapsed.IDEW != 0 || cCollapsed.AgentW != 1440-cCollapsed.SidebarW-cCollapsed.StripeW {
		t.Fatalf("expected AgentW to fill full remaining width when right pane hidden, got %+v", cCollapsed)
	}

	// 2. Re-enabling IDE restores full dock, and per-tool toggle disables individual tools cleanly
	l.SetIDEDisabled(false)
	if l.IDEDisabled || l.IDEHidden {
		t.Fatalf("expected IDE restored after SetIDEDisabled(false)")
	}
	l.Activate(ToolDatabase, false)
	if l.Active[SideMain] != ToolDatabase {
		t.Fatalf("expected ToolDatabase active")
	}
	l.SetToolEnabled(ToolDatabase, false)
	if l.IsToolEnabled(ToolDatabase) {
		t.Fatalf("expected ToolDatabase disabled")
	}
	if l.Active[SideMain] == ToolDatabase || l.Active[SideMain] == "" {
		t.Fatalf("expected SideMain to fall back to another enabled tool, got %q", l.Active[SideMain])
	}
	l.Activate(ToolDatabase, false)
	if l.Active[SideMain] == ToolDatabase {
		t.Fatalf("disabled ToolDatabase must not re-activate")
	}

	// 3. Persistence round-trip to layout.json preserves IDEDisabled and DisabledTools
	l.SetIDEDisabled(true)
	if err := l.Save(); err != nil {
		t.Fatalf("Save layout failed: %v", err)
	}
	loaded := Load()
	if !loaded.IDEDisabled || !loaded.DisabledTools[ToolDatabase] {
		t.Fatalf("expected persisted IDEDisabled & DisabledTools[ToolDatabase], got %+v", loaded)
	}
}

func TestPanelToggleIndependentDocksAndMutualProtection(t *testing.T) {
	l := DefaultLayout()

	// 1. Clicking an already-visible SideMain tool toggles it closed and collapses the right pane when no other dock is open.
	if !l.IsToolVisible(ToolEditor) {
		t.Fatalf("expected ToolEditor visible by default")
	}
	l.Activate(ToolEditor, true)
	if !l.IDEHidden || l.ActiveTool(SideMain) != "" || l.LastMain != ToolEditor {
		t.Fatalf("expected second Activate(ToolEditor, true) to close SideMain and hide IDE, got %+v", l)
	}
	c := Resolve(Size{1440, 900}, l)
	if c.IDEW != 0 || c.AgentW != 1440-c.SidebarW-c.StripeW {
		t.Fatalf("expected Agent to fill full width when IDE collapsed, got %+v", c)
	}
	// Re-opening IDE via SetIDEHidden(false) restores LastMain (ToolEditor).
	l.SetIDEHidden(false)
	if l.IDEHidden || l.ActiveTool(SideMain) != ToolEditor {
		t.Fatalf("expected SetIDEHidden(false) to restore LastMain=ToolEditor, got %+v", l)
	}

	// 2. Closing SideMain while SideBottom is open keeps SideBottom visible at 100% height!
	l.Activate(ToolTerminal, false)
	if l.ActiveTool(SideMain) != ToolEditor || l.ActiveTool(SideBottom) != ToolTerminal {
		t.Fatalf("expected Editor + Terminal both open, got main=%q bottom=%q", l.ActiveTool(SideMain), l.ActiveTool(SideBottom))
	}
	l.Activate(ToolEditor, true)
	if l.IDEHidden || l.ActiveTool(SideMain) != "" || l.ActiveTool(SideBottom) != ToolTerminal {
		t.Fatalf("expected only SideMain closed while SideBottom stays open, got hidden=%v main=%q bottom=%q", l.IDEHidden, l.ActiveTool(SideMain), l.ActiveTool(SideBottom))
	}
	cBottomOnly := Resolve(Size{1440, 900}, l)
	if cBottomOnly.IDEW <= 0 || cBottomOnly.MainH != 0 || cBottomOnly.BottomH != cBottomOnly.BodyH {
		t.Fatalf("expected Bottom dock to fill full BodyH when SideMain closed, got %+v", cBottomOnly)
	}
	// Closing the remaining SideBottom tool collapses the entire right pane.
	l.Activate(ToolTerminal, true)
	if !l.IDEHidden || l.HasAnyDockedOpen() {
		t.Fatalf("expected IDE hidden once last docked tool closes, got %+v", l)
	}

	// 3. Clicking a previously-active Bottom tool while IDE is hidden OPENS it instead of clearing it!
	l.Activate(ToolEditor, false)
	l.Activate(ToolGit, false)
	l.SetIDEHidden(true)
	if l.IsToolVisible(ToolGit) {
		t.Fatalf("expected ToolGit not visible while IDEHidden=true")
	}
	l.Activate(ToolGit, true)
	if l.IDEHidden || !l.IsToolVisible(ToolGit) {
		t.Fatalf("expected Activate(ToolGit, true) from hidden IDE to open ToolGit, got hidden=%v bottom=%q", l.IDEHidden, l.ActiveTool(SideBottom))
	}
	l.Activate(ToolGit, true)
	if l.IsToolVisible(ToolGit) {
		t.Fatalf("expected second Activate(ToolGit, true) while visible to close ToolGit")
	}

	// 4. SideRight alone and SideBottom + SideRight without SideMain resolve cleanly at wide & narrow widths.
	l = DefaultLayout()
	l.MoveTo(ToolGit, SideRight)
	l.Activate(ToolEditor, true) // close SideMain, leaving only SideRight (ToolGit)
	if l.IDEHidden || l.ActiveTool(SideRight) != ToolGit || l.ActiveTool(SideMain) != "" {
		t.Fatalf("expected SideRight only open, got %+v", l)
	}
	cRightOnly := Resolve(Size{1440, 900}, l)
	if cRightOnly.RightW != cRightOnly.IDEW || cRightOnly.RightH != cRightOnly.BodyH || cRightOnly.RightBelowMain {
		t.Fatalf("expected SideRight to fill full IDE pane when alone, got %+v", cRightOnly)
	}
	l.Activate(ToolTerminal, false) // Bottom + Right without Main
	for _, sz := range []Size{{1440, 900}, {1000, 545}} {
		cb := Resolve(sz, l)
		if cb.IDEW <= 0 || cb.BottomH <= 0 || (cb.RightW <= 0 && cb.RightH <= 0) {
			t.Fatalf("%v: expected Bottom+Right without Main to resolve non-zero bounds, got %+v", sz, cb)
		}
		if cb.RightBelowMain && cb.RightH+cb.BottomH > cb.BodyH+0.5 {
			t.Fatalf("%v: vertical overflow RightH+BottomH=%.1f > BodyH=%.1f", sz, cb.RightH+cb.BottomH, cb.BodyH)
		}
	}

	// 5. Mutual collapse protection between Agent and IDE panes & DockedOpenCount.
	l = DefaultLayout()
	if l.DockedOpenCount() != 1 {
		t.Fatalf("expected default DockedOpenCount=1, got %d", l.DockedOpenCount())
	}
	l.Activate(ToolTerminal, false)
	if l.DockedOpenCount() != 2 {
		t.Fatalf("expected DockedOpenCount=2 with Editor+Terminal, got %d", l.DockedOpenCount())
	}
	l.SetIDEHidden(true)
	l.SetAgentCollapsed(true)
	if l.IDEHidden || !l.HasAnyDockedOpen() || !l.AgentCollapsed {
		t.Fatalf("expected SetAgentCollapsed(true) to auto-open IDE pane, got %+v", l)
	}
	l.SetIDEHidden(true)
	if l.AgentCollapsed || !l.IDEHidden {
		t.Fatalf("expected SetIDEHidden(true) to auto-expand Agent pane, got %+v", l)
	}
	// Defensive Resolve invariant even if both flags are forced true manually.
	l.AgentCollapsed = true
	l.IDEHidden = true
	cSafe := Resolve(Size{1440, 900}, l)
	if cSafe.RailW != 0 || cSafe.AgentW <= 0 || cSafe.IDEW != 0 {
		t.Fatalf("expected Resolve to prevent blank/duplicate Agent+Rail when both collapsed, got %+v", cSafe)
	}
}
