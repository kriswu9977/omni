package keymap

import (
	"testing"
	"time"
)

func TestDoubleShiftDetector(t *testing.T) {
	var d DoubleShiftDetector
	t0 := time.Now()
	if d.OnShiftDown(t0) {
		t.Fatal("first shift should not trigger")
	}
	if !d.OnShiftDown(t0.Add(200 * time.Millisecond)) {
		t.Fatal("second shift within 350ms should trigger")
	}
	// Interrupted by another key should not trigger
	t1 := t0.Add(1 * time.Second)
	d.OnShiftDown(t1)
	d.OnOtherKey()
	if d.OnShiftDown(t1.Add(100 * time.Millisecond)) {
		t.Fatal("shift after intervening key should not trigger")
	}
	// Too slow (>350ms) should not trigger
	t2 := t1.Add(1 * time.Second)
	d.OnShiftDown(t2)
	if d.OnShiftDown(t2.Add(500 * time.Millisecond)) {
		t.Fatal("shift after 500ms should not trigger")
	}
}
