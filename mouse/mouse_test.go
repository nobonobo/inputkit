package mouse

import "testing"

func TestTrackerStateAndAccumulators(t *testing.T) {
	tracker := NewTracker()

	tracker.SetPosition(100, 50)
	if x, y := tracker.Position(); x != 100 || y != 50 {
		t.Fatalf("Position: got (%v, %v), want (100, 50)", x, y)
	}

	// Deltas accumulate until read, then clear.
	tracker.AddDelta(3, -2)
	tracker.AddDelta(1, 1)
	if dx, dy := tracker.Delta(); dx != 4 || dy != -1 {
		t.Fatalf("Delta: got (%v, %v), want (4, -1)", dx, dy)
	}
	if dx, dy := tracker.Delta(); dx != 0 || dy != 0 {
		t.Fatalf("Delta after read: got (%v, %v), want (0, 0)", dx, dy)
	}

	tracker.AddWheel(0, 120)
	if _, wy := tracker.Wheel(); wy != 120 {
		t.Fatalf("Wheel: got %v, want 120", wy)
	}
	if _, wy := tracker.Wheel(); wy != 0 {
		t.Fatalf("Wheel after read: got %v, want 0", wy)
	}

	tracker.SetButton(Left, true)
	if !tracker.Down(Left) {
		t.Fatal("Left not down after SetButton(true)")
	}
	if tracker.Down(Right) {
		t.Fatal("Right down without being set")
	}

	tracker.Reset()
	if x, y := tracker.Position(); x != 0 || y != 0 {
		t.Fatalf("Position after Reset: got (%v, %v)", x, y)
	}
	if tracker.Down(Left) {
		t.Fatal("Left still down after Reset")
	}
}

func TestTrackerActive(t *testing.T) {
	tr := NewTracker()
	if tr.Active() {
		t.Fatal("active before any input")
	}
	tr.AddDelta(3, 0)
	if !tr.Active() {
		t.Fatal("inactive after movement")
	}
	tr.Reset()
	if tr.Active() {
		t.Fatal("active after reset")
	}
	tr.SetButton(Left, true)
	if !tr.Active() {
		t.Fatal("inactive with a button held")
	}
}

