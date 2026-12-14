package workspace

import "testing"

func TestWriteLocksAcquireConflictAndQueue(t *testing.T) {
	wl := NewWriteLocks()
	ws := ID("order-service@omni-wt-refund")

	if ok, holder := wl.Acquire(ws, "t1"); !ok || holder != "" {
		t.Fatalf("expected t1 to acquire lock, got ok=%v holder=%q", ok, holder)
	}
	// Re-entrant for same thread succeeds
	if ok, _ := wl.Acquire(ws, "t1"); !ok {
		t.Fatalf("expected re-entrant acquire for t1 to succeed")
	}
	// Another thread conflicts
	if ok, holder := wl.Acquire(ws, "t2"); ok || holder != "t1" {
		t.Fatalf("expected t2 conflict with holder t1, got ok=%v holder=%q", ok, holder)
	}
	wl.Enqueue(ws, "t2")
	wl.Enqueue(ws, "t3")

	next, promoted := wl.Release(ws, "t1")
	if !promoted || next != "t2" {
		t.Fatalf("expected t2 promoted after t1 release, got next=%q promoted=%v", next, promoted)
	}
	if wl.Owner(ws) != "t2" {
		t.Fatalf("expected current holder t2, got %q", wl.Owner(ws))
	}
	next, promoted = wl.Release(ws, "t2")
	if !promoted || next != "t3" {
		t.Fatalf("expected t3 promoted, got next=%q promoted=%v", next, promoted)
	}
	if next, promoted = wl.Release(ws, "t3"); promoted || next != "" {
		t.Fatalf("expected empty holder after final release, got next=%q promoted=%v", next, promoted)
	}
}

func TestWindowStateSwitchAndPopBack(t *testing.T) {
	w := WindowState{Workspace: "order-service@omni-wt-refund"}
	w.Switch("order-service@main")
	if w.Workspace != "order-service@main" {
		t.Fatalf("expected switch to main, got %s", w.Workspace)
	}
	prev, ok := w.PopBack()
	if !ok || prev != "order-service@omni-wt-refund" || w.Workspace != "order-service@omni-wt-refund" {
		t.Fatalf("expected PopBack to restore refund wt, got prev=%s ok=%v ws=%s", prev, ok, w.Workspace)
	}
}
