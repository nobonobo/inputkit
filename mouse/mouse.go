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
// from an engine's event adapter. On Windows there is no
// Attach source: the rawinput package's port decodes the
// host window's Raw Input messages into the tracker —
// buttons, movement and wheel alike. On the web, Attach
// feeds everything (wheel included) from DOM listeners.
package mouse

import (
	"errors"
	"sync"
	"time"

	"github.com/nobonobo/inputkit/internal/activity"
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
	act     activity.Tracker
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
// from position changes call AddDelta themselves. An
// actual move counts as input for Active; re-recording
// the same position does not.
func (t *Tracker) SetPosition(x, y float64) {
	t.mu.Lock()
	moved := t.x != x || t.y != y
	t.x, t.y = x, y
	t.mu.Unlock()
	if moved {
		t.act.Mark()
	}
}

// AddDelta adds relative movement to the accumulator.
// Nonzero movement counts as input for Active.
func (t *Tracker) AddDelta(dx, dy float64) {
	t.mu.Lock()
	t.dx += dx
	t.dy += dy
	t.mu.Unlock()
	if dx != 0 || dy != 0 {
		t.act.Mark()
	}
}

// AddWheel adds wheel deltas to the accumulator. The
// platform sources feed it themselves (the rawinput port
// on Windows, DOM listeners on the web); it is also the
// connection point for a host that forwards its own
// wheel events into the tracker. Nonzero wheel input
// counts as input for Active.
func (t *Tracker) AddWheel(wx, wy float64) {
	t.mu.Lock()
	t.wx += wx
	t.wy += wy
	t.mu.Unlock()
	if wx != 0 || wy != 0 {
		t.act.Mark()
	}
}

// SetButton records a button's pressed state. A state
// change — and a press — counts as input for Active.
func (t *Tracker) SetButton(b Button, down bool) {
	t.mu.Lock()
	if b < 0 || b >= buttonCount {
		t.mu.Unlock()
		return
	}
	changed := t.buttons[b] != down
	t.buttons[b] = down
	t.mu.Unlock()
	if changed || down {
		t.act.Mark()
	}
}

// Active reports whether the user has operated the
// mouse within the last few seconds (see the activity
// window in the internal activity package): movement,
// wheel or a button event arrived in the window, or a
// button is still held down — holding a button counts
// as continuing operation. Before any input it reads
// false. This is the standard Active method every
// inputkit source carries; see the devices package
// for the shared contract.
func (t *Tracker) Active() bool {
	if t.act.Active(time.Now()) {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, down := range t.buttons {
		if down {
			return true
		}
	}
	return false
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
	t.act.Reset()
}
