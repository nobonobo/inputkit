package gamepad

import (
	"errors"
	"testing"
)

func TestPadStateAndCopies(t *testing.T) {
	p := newPad(2, "test pad")
	if p.Index() != 2 || p.ID() != "test pad" {
		t.Fatalf("identity: got %d %q", p.Index(), p.ID())
	}
	if p.Connected() {
		t.Fatal("connected before any refresh")
	}
	p.setState(true,
		[]float32{0.5, -0.5, 0, 1},
		[]bool{true},
		[]float32{1})
	if !p.Connected() {
		t.Fatal("not connected after setState(true)")
	}
	axes := p.Axes()
	if len(axes) != axisCount || axes[0] != 0.5 || axes[1] != -0.5 || axes[3] != 1 {
		t.Fatalf("axes: got %v", axes)
	}
	axes[0] = 99 // mutating the copy must not leak back
	if p.Axes()[0] != 0.5 {
		t.Fatal("Axes does not return a copy")
	}
	buttons := p.Buttons()
	if len(buttons) != buttonCount || !buttons[ButtonA] || buttons[ButtonB] {
		t.Fatalf("buttons: got %v", buttons)
	}
	if got := p.ButtonValues()[ButtonA]; got != 1 {
		t.Fatalf("button value: got %v, want 1", got)
	}
	p.setState(false, nil, nil, nil)
	if p.Connected() || p.Axes()[0] != 0 || p.Buttons()[ButtonA] {
		t.Fatal("disconnect did not zero the state")
	}
}

func TestPadRumbleAndClose(t *testing.T) {
	p := newPad(0, "x")
	if err := p.SetRumble(0.5, 0.5); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("rumble without backend: got %v", err)
	}
	var gotStrong, gotWeak float32
	p.rumbleFn = func(strong, weak float32) error {
		gotStrong, gotWeak = strong, weak
		return nil
	}
	if err := p.SetRumble(2, -1); err != nil {
		t.Fatalf("rumble: %v", err)
	}
	if gotStrong != 1 || gotWeak != 0 {
		t.Fatalf("clamping: got %v %v, want 1 0", gotStrong, gotWeak)
	}
	closed := false
	p.closeFn = func() { closed = true }
	p.Close()
	p.Close() // idempotent
	if !closed {
		t.Fatal("closeFn not called")
	}
	if err := p.SetRumble(0.5, 0.5); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("rumble after close: got %v", err)
	}
}

func TestPadActive(t *testing.T) {
	p := newPad(0, "test pad")
	if p.Active() {
		t.Fatal("active before any refresh")
	}
	p.setState(true, nil, nil, nil)
	if p.Active() {
		t.Fatal("active after an unchanged refresh")
	}
	p.setState(true, []float32{0.5, 0, 0, 0}, nil, nil)
	if !p.Active() {
		t.Fatal("inactive after the stick moved")
	}
	p.setState(false, nil, nil, nil)
	if p.Active() {
		t.Fatal("active after disconnect")
	}
}

func TestPadActiveThreshold(t *testing.T) {
	p := newPad(0, "test pad")
	// A move inside the analog threshold (3%) is not
	// operation.
	p.setState(true, []float32{0.02, 0, 0, 0}, nil, nil)
	if p.Active() {
		t.Fatal("active after a sub-threshold move")
	}
	// A move past it is.
	p.setState(true, []float32{0.06, 0, 0, 0}, nil, nil)
	if !p.Active() {
		t.Fatal("inactive after a move past the threshold")
	}
}

func TestPadActiveSlowRamp(t *testing.T) {
	p := newPad(0, "test pad")
	// A slow move in small per-refresh steps: no single
	// step crosses the threshold, but the cumulative
	// move from the last detected state does.
	for i := 1; i <= 3; i++ {
		p.setState(true, []float32{float32(i) * 0.01, 0, 0, 0}, nil, nil)
	}
	if p.Active() {
		t.Fatal("active before the ramp crosses the threshold")
	}
	p.setState(true, []float32{0.04, 0, 0, 0}, nil, nil)
	if !p.Active() {
		t.Fatal("inactive after the ramp crosses the threshold")
	}
}
