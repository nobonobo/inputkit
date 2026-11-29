// Package activity is the shared activity tracker
// behind every inputkit source's Active method. A
// source marks the tracker whenever one of its
// operation values changes; the source reads as
// active while the last mark is younger than Window.
// A value that merely stays where it was — a held
// key, a stick held at one angle, a device streaming
// identical reports — does not extend the window:
// activity means change.
//
// The method surface is the standard the sources
// share: sources expose Active() bool with the
// contract written in the devices package (and
// mirrored on the trackers, the gamepad Pad and
// hid.Device). This package only holds the timing
// logic; what counts as a change is each source's
// own decision, against AnalogEpsilon for analog
// values.
package activity

import (
	"sync"
	"time"
)

// Window is how long a source stays active after its
// last operation-value change.
const Window = 10 * time.Second

// AnalogEpsilon is the smallest analog change that
// counts as operation: an axis or value that moves
// by at most this much between observations is
// treated as unchanged, so rest jitter and a steady
// hold do not read as activity.
const AnalogEpsilon = 0.03

// Tracker records the time of the last input. The
// zero value is ready to use. Safe for concurrent
// use.
type Tracker struct {
	mu   sync.Mutex
	last time.Time
}

// Mark records input now.
func (t *Tracker) Mark() {
	t.mu.Lock()
	t.last = time.Now()
	t.mu.Unlock()
}

// Active reports whether input was marked within
// Window before now. Taking the time as a parameter
// keeps the window logic testable without sleeping;
// sources pass time.Now().
func (t *Tracker) Active(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.last.IsZero() && now.Sub(t.last) < Window
}

// Reset forgets the recorded input. Sources call it
// when their input stream ends (disconnect, detach,
// focus loss), so a source that went away does not
// linger as active.
func (t *Tracker) Reset() {
	t.mu.Lock()
	t.last = time.Time{}
	t.mu.Unlock()
}
