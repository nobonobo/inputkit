//go:build windows

package mouse

import "errors"

// Windows has no self-contained mouse source: the
// well-behaved route is Raw Input, where the host's window
// receives the mouse events and forwards the messages to
// the rawinput package's port, which feeds the tracker.
// (The previous implementation sampled GetCursorPos and
// the global button state; that also picked up clicks
// meant for other applications — and could not see the
// wheel at all — so it was removed.)

// Attach on Windows always fails: feed the tracker through
// the rawinput package instead (Register a port on the
// host window, or RunMessageWindow for a windowless host).
func Attach(t *Tracker) (detach func(), err error) {
	return nil, errors.New("mouse: on Windows, feed the tracker via the rawinput package")
}
