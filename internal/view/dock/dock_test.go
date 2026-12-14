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
