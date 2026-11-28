// Package rawinput is inputkit's Windows Raw Input port:
// the well-behaved way to feed the keyboard and mouse
// trackers, plus HID device connect/disconnect events.
//
// Raw Input delivers input as window messages (WM_INPUT)
// to one specific window — the host application's window —
// and only while that window is in the foreground. Nothing
// is sampled globally, so keys typed into other
// applications can never leak in (the failure mode of the
// polling source this package replaces).
//
// The split of responsibilities is deliberate: the host
// owns the window and its message loop; this package owns
// the Raw Input registration and the decoding. The host
// either forwards messages from its window procedure to a
// Port (Register), or — when it has no window at all, like
// a console sample — lets RunMessageWindow run a
// message-only window on its own thread.
//
// HID input itself is not decoded here (the hid package
// reads devices directly); this package only reports that
// devices arrived or left, via WM_DEVICECHANGE for the HID
// device interface, so hosts can re-run their attach pass
// event-driven instead of polling.
package rawinput

import (
	"errors"

	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

// ErrUnsupported is returned on platforms other than
// Windows, where input arrives by other means (on the web,
// DOM events feed the trackers directly).
var ErrUnsupported = errors.New("rawinput: not supported on this platform")

// Config says what a Port feeds. The trackers are usually
// the ones an Engine hands out (AttachKeyboardTracker /
// AttachMouseTracker); a host with several engines lists
// every tracker that should see the input.
type Config struct {
	// Keyboards are fed from raw-input keyboard reports.
	Keyboards []*keyboard.Tracker

	// Mice are fed from raw-input mouse reports: buttons,
	// movement and — unlike the old polling source — the
	// wheel.
	Mice []*mouse.Tracker

	// OnDeviceChange, when set, is called for every HID
	// device arrival and removal, with the device path
	// Windows reports (the same string the hid package's
	// enumeration is built from). It runs on the host's
	// message thread: keep it brief — record that something
	// changed and let the application's own loop do the
	// attach/detach work.
	OnDeviceChange func(arrived bool, devicePath string)
}
