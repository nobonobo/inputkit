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

func TestTrackerSuspended(t *testing.T) {
	tracker := NewTracker()
	tracker.Set(KeyR, true)
	tracker.SetSuspended(true)
	if !tracker.Suspended() {
		t.Fatal("tracker not suspended after SetSuspended(true)")
	}
	if tracker.Down(KeyR) {
		t.Fatal("KeyR down while suspended")
	}
	// The source keeps feeding while suspended; the gate
	// still masks it.
	tracker.Set(KeyR, true)
	if tracker.Down(KeyR) {
		t.Fatal("KeyR down while suspended after Set")
	}
	// On resume, a key still physically held counts again.
	tracker.SetSuspended(false)
	if tracker.Suspended() {
		t.Fatal("tracker still suspended after SetSuspended(false)")
	}
	if !tracker.Down(KeyR) {
		t.Fatal("KeyR not down after resume with the key held")
	}
	// Suspending clears the latch: a key released across
	// the focus loss does not stick.
	tracker.Set(KeyR, false)
	tracker.SetSuspended(true)
	tracker.SetSuspended(false)
	if tracker.Down(KeyR) {
		t.Fatal("KeyR stuck after suspend cleared it")
	}
}

func TestTrackerActive(t *testing.T) {
	tr := NewTracker()
	if tr.Active() {
		t.Fatal("active before any input")
	}
	tr.Set(KeyA, true)
	if !tr.Active() {
		t.Fatal("inactive after a key press")
	}
	tr.Set(KeyA, false)
	if !tr.Active() {
		t.Fatal("inactive right after a key release")
	}
	tr.Reset()
	if tr.Active() {
		t.Fatal("active after reset")
	}
}

