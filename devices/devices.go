// Package devices defines the interface that the
// per-device support implementations under this
// package provide. Each supported HID device (or
// device family) gets its own subpackage that opens
// the device — usually through the hid package —
// decodes its reports with its own knowledge of the
// hardware, and serves this uniform surface to the
// app, including output effects such as force
// feedback that the generic layers cannot express.
package devices

// Device is one supported HID device, decoded by its
// own implementation.
//
// Hot-plug contract: while the hardware is
// disconnected, Axes, Buttons and ButtonValues report
// zero values (never the last live reading), and
// output methods return an error. A device that comes
// back is a new implementation instance built on the
// fresh transport device; the engine's DetachDevice /
// AttachDevice pair swaps it in under the same name.
type Device interface {
	// Reset returns the device to its initial state.
	// What "initial" means — re-initialization,
	// effect cleanup, recentring — is the device's
	// own definition.
	Reset() error

	// Axes returns the device's current axis values,
	// normalized like the hid decoder's output.
	Axes() []float32

	// Buttons returns the device's current button
	// states. If the device has a hat switch, its
	// directions are distributed into four extra
	// buttons; the utils package's HatDirections
	// does the split.
	Buttons() []bool

	// ButtonValues returns the analog values of the
	// device's buttons, aligned with Buttons: one
	// 0..1 value per button. Purely digital buttons
	// read as 0 or 1, matching their Buttons state.
	ButtonValues() []float32

	// SetRumble drives the device's two rumble axes
	// at the given strengths, conventionally 0..1
	// each, with the implementation clamping them
	// to the device's own range. What each axis
	// means — two motors of different character, or
	// another pair of output channels — is the
	// device's own definition. Devices without
	// rumble return an error.
	SetRumble(axis0, axis1 float32) error

	// Active reports whether one of the device's
	// operation values changed within the shared
	// activity window (10 seconds): a button press or
	// release, an axis move — for analog values only
	// moves past 3% count, so rest jitter and a steady
	// hold do not. A value that merely stays where it
	// was does not extend the window: a device left
	// untouched reads false after the window, however
	// its controls are positioned and however many
	// reports it streams. Before any input, and while
	// the hardware is disconnected, it reads false.
	//
	// Active is the standard activity query across
	// inputkit: the keyboard and mouse trackers, the
	// gamepad Pad and hid.Device carry the same
	// method with the same contract, and the engine
	// re-exposes it by source name (Engine.Active).
	// The engine also gates aggregation on it: only
	// active sources take part in an Update's value
	// resolution.
	Active() bool
}
