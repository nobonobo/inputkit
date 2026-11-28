// Package activity is the shared activity tracker
// behind every inputkit source's Active method. A
// source marks the tracker whenever the user operates
// it; the source reads as active while the last mark
// is younger than Window.
//
// The method surface is the standard the sources
// share: sources expose Active() bool with the
// contract written in the devices package (and
// mirrored on the trackers, the gamepad Pad and
// hid.Device). This package only holds the timing
// logic; what counts as input is each source's own
// decision.
package activity

import (
	"sync"
	"time"
)

// Window is how long a source stays active after its
// last input.
const Window = 5 * time.Second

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
