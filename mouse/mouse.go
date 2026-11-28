// Package mouse tracks mouse state for the inputkit
// engine's event route. Like the keyboard, the mouse is
// claimed by the OS / browser on the target platforms, so
// its input arrives as events or sampled state instead of
// HID reports.
//
// A mouse mixes two kinds of values, which is why it gets
// its own aggregation instead of the HID Axis collection:
//
//   - state: the absolute position and the button states
//   - accumulators: relative movement and wheel deltas,
//     which sum up between reads and are cleared when read
//
// Platform files feed a Tracker, either through Attach (a
// platform source) or by calling the feed methods directly
// from an engine's event adapter.
//
// The one gap in Attach coverage is the wheel on Windows:
// the sampler there (cursor position and button polling)
// has no way to observe wheel deltas, so a Windows host
// that wants wheel input forwards its own wheel events
// (e.g. WM_MOUSEWHEEL) to Tracker.AddWheel. On the web,
// Attach feeds the wheel from WheelEvent listeners
// itself.
package mouse

import (
	"errors"
	"sync"
)

// ErrUnsupported is returned by Attach on platforms that
// have no implementation yet.
var ErrUnsupported = errors.New("mouse: not supported on this platform")

// Button identifies a mouse button.
type Button int

const (
	Left Button = iota
	Right
	Middle
	Back
	Forward

	buttonCount
)

// Tracker holds the mouse's current state: absolute
// position, accumulated relative movement and wheel
// deltas, and button states. Safe for concurrent use.
type Tracker struct {
	mu      sync.Mutex
	x, y    float64
	dx, dy  float64
	wx, wy  float64
	buttons [buttonCount]bool
}

// NewTracker returns an empty tracker.
func NewTracker() *Tracker {
	return &Tracker{}
}

// Position returns the last known absolute position. The
// coordinate space is the platform's: screen pixels on
// Windows, client (page) pixels on the web.
func (t *Tracker) Position() (x, y float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.x, t.y
}

// Delta returns the relative movement accumulated since
// the last call and clears the accumulator. This is the
// consume-on-read value the aggregation design calls for.
func (t *Tracker) Delta() (dx, dy float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	dx, dy = t.dx, t.dy
	t.dx, t.dy = 0, 0
	return dx, dy
}

// Wheel returns the wheel deltas accumulated since the
// last call and clears the accumulator. Values are in the
// platform's raw units (web: WheelEvent deltas; the delta
// mode is not normalized). On Windows the accumulator
// only ever holds what the host forwarded via AddWheel.
func (t *Tracker) Wheel() (wx, wy float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	wx, wy = t.wx, t.wy
	t.wx, t.wy = 0, 0
	return wx, wy
}

// Down reports whether a button is currently pressed.
func (t *Tracker) Down(b Button) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if b < 0 || b >= buttonCount {
		return false
	}
	return t.buttons[b]
}

// SetPosition records an absolute position. It does not
// touch the delta accumulator; sources that derive deltas
// from position changes call AddDelta themselves.
func (t *Tracker) SetPosition(x, y float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.x, t.y = x, y
}

// AddDelta adds relative movement to the accumulator.
func (t *Tracker) AddDelta(dx, dy float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.dx += dx
	t.dy += dy
}

// AddWheel adds wheel deltas to the accumulator. This
// is the host's connection point for the wheel on
// Windows, where Attach cannot observe it (see the
// package comment); where Attach feeds the wheel
// itself, hosts normally never call this.
func (t *Tracker) AddWheel(wx, wy float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.wx += wx
	t.wy += wy
}

// SetButton records a button's pressed state.
func (t *Tracker) SetButton(b Button, down bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if b < 0 || b >= buttonCount {
		return
	}
	t.buttons[b] = down
}

// Reset clears the position, accumulators and buttons.
// Sources call it when their input stream is interrupted
// (window blur, detach), so nothing sticks.
func (t *Tracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.x, t.y = 0, 0
	t.dx, t.dy = 0, 0
	t.wx, t.wy = 0, 0
	t.buttons = [buttonCount]bool{}
}
