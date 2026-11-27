package keyboard

import "testing"

func TestTrackerSetDownReset(t *testing.T) {
	tracker := NewTracker()
	if tracker.Down(KeyD) {
		t.Fatal("KeyD down on a fresh tracker")
	}
	tracker.Set(KeyD, true)
	if !tracker.Down(KeyD) {
		t.Fatal("KeyD not down after Set(true)")
	}
	tracker.Set(KeyD, false)
	if tracker.Down(KeyD) {
		t.Fatal("KeyD still down after Set(false)")
	}
	tracker.Set(KeySpace, true)
	tracker.Reset()
	if tracker.Down(KeySpace) {
		t.Fatal("KeySpace still down after Reset")
	}
	// Out-of-range keys are ignored, not panics.
	tracker.Set(Key(0x1234), true)
	if tracker.Down(Key(0x1234)) {
		t.Fatal("out-of-range key reported down")
	}
}
