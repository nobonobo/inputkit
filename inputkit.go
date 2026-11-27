// Package inputkit is the root of the input engine: it
// aggregates the keyboard, mouse, HID devices and
// gamepads attached to an Engine, resolves the app's
// mapping, and produces the app's value set.
//
// The app defines the values it wants (Definition),
// attaches input sources, and sets a Mapping that
// binds each value to a field of a source, written
// "device:kind/selector":
//
//	keyboard:key/26        a key, by HID usage ID
//	mouse:axis/x           absolute position (x or y)
//	mouse:delta/x          accumulated movement
//	mouse:wheel/y          wheel delta (x or y)
//	mouse:button/0         a mouse button (0..4)
//	2e8a:000a:axis/48      a HID axis, by usage
//	2e8a:000a:axis/#0      a HID axis, by layout index
//	2e8a:000a:button/1     a HID button, by usage
//	2e8a:000a:hat/57       a HID hat, by usage
//	gamepad:axis/1         a gamepad axis (0..3)
//	gamepad:button/6       a gamepad button (0..16)
//	gamepad:value/6        a gamepad button's analog
//	                       value
//
// Device names: "keyboard" and "mouse" are single;
// HID devices are named by VID:PID ("2e8a:000a") and
// gamepads by "gamepad". When several attached
// devices share a name, later ones gain a suffix in
// attach order ("2e8a:000a#2", "gamepad#2"); the
// first keeps the bare name, so saved mappings stay
// valid when a second unit is added.
//
// Each frame the app calls Update, which snapshots
// every source and re-resolves the mapping, then
// reads the result with Values. Several bindings may
// feed one value: bool values combine with OR, and
// float values are won by the strongest input (the
// largest absolute value; ties go to the later
// binding). A bool element read as a float counts as
// 1.0 when on and 0.0 when off.
//
// A value defined with the Axis type is split into a
// positive and a negative channel from the start:
// bindings target "name+" and "name-" separately
// (each side takes its own sources and shaping), and
// Values.Axis(name) — or Float(name) — returns the
// positive channel minus the negative one.
//
// Bindings also carry per-source shaping. Analog
// sources take a Deadzone and a Saturation; a bool
// target fed by an analog source turns on when the
// shaped value leaves the deadzone. Bool sources
// feeding a float target can ramp instead of
// stepping, with a Gamma curve and separate Attack
// and Release times (the seconds a full swing takes).
//
// Persistence is the app's job: Mapping is plain JSON
// data, and the engine only converts.
package inputkit

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/nobonobo/inputkit/gamepad"
	"github.com/nobonobo/inputkit/hid"
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

// ErrUnknownDevice reports a SendOutput (or lookup)
// naming a device that is not attached.
var ErrUnknownDevice = errors.New("inputkit: unknown device")

// ValueType is the type of one app value.
type ValueType int

const (
	// Bool is an on/off value.
	Bool ValueType = iota
	// Float is a continuous value.
	Float
	// Axis is a bidirectional value, bound through
	// its "name+" and "name-" channels and read
	// combined (positive minus negative).
	Axis
)

// ValueDef defines one assignable app value.
type ValueDef struct {
	Name string
	Type ValueType
}

// Definition lists every value the app wants to read.
// It is fixed at Engine creation.
type Definition struct {
	Values []ValueDef
}

// Engine aggregates the attached sources and resolves
// the mapping into the app's value set. Create it
// with New. The zero value is not usable.
type Engine struct {
	mu     sync.Mutex
	defs   map[string]ValueType
	axes   map[string]bool
	values *Values
	last   time.Time
	now    func() time.Time

	mapping []resolvedBinding
	raw     Mapping

	kb       *keyboard.Tracker
	kbDetach func()
	ms       *mouse.Tracker
	msDetach func()
	hids     []*hidSource
	pads     []*gamepad.Pad
	padNames []string
}

// New creates an Engine for the given definition. The
// value set starts at all zeros.
func New(def Definition) *Engine {
	e := &Engine{
		defs: make(map[string]ValueType),
		axes: make(map[string]bool),
		now:  time.Now,
	}
	for _, v := range def.Values {
		e.defs[v.Name] = v.Type
		if v.Type == Axis {
			e.axes[v.Name] = true
		}
	}
	e.values = newValues(nil, nil, e.axes)
	return e
}

// AttachKeyboard creates a keyboard tracker, starts
// the platform source on it, and registers it as the
// "keyboard" source, replacing any previous one. The
// tracker is returned for direct reads.
func (e *Engine) AttachKeyboard() (*keyboard.Tracker, error) {
	t := keyboard.NewTracker()
	detach, err := keyboard.Attach(t)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if e.kbDetach != nil {
		e.kbDetach()
	}
	e.kb, e.kbDetach = t, detach
	e.mu.Unlock()
	return t, nil
}

// AttachKeyboardTracker registers a keyboard tracker
// whose source the app manages itself (a platform
// Attach done by the app, or manual feeding).
func (e *Engine) AttachKeyboardTracker(t *keyboard.Tracker) {
	e.mu.Lock()
	if e.kbDetach != nil {
		e.kbDetach()
		e.kbDetach = nil
	}
	e.kb = t
	e.mu.Unlock()
}

// AttachMouse is AttachKeyboard for the mouse.
func (e *Engine) AttachMouse() (*mouse.Tracker, error) {
	t := mouse.NewTracker()
	detach, err := mouse.Attach(t)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if e.msDetach != nil {
		e.msDetach()
	}
	e.ms, e.msDetach = t, detach
	e.mu.Unlock()
	return t, nil
}

// AttachMouseTracker registers a mouse tracker whose
// source the app manages itself.
func (e *Engine) AttachMouseTracker(t *mouse.Tracker) {
	e.mu.Lock()
	if e.msDetach != nil {
		e.msDetach()
		e.msDetach = nil
	}
	e.ms = t
	e.mu.Unlock()
}

// hidSource is one attached HID device with its
// decoder.
type hidSource struct {
	name string
	dev  *hid.Device
	dec  *hid.Decoder
}

// AttachHIDDevice registers a HID device: it builds
// the generic decoder from the device's collections,
// subscribes it to the device's input reports, and
// opens the device if it is not open yet. It returns
// the name the device is addressed by in mappings
// and SendOutput. Several devices may be attached.
func (e *Engine) AttachHIDDevice(dev *hid.Device) (string, error) {
	if dev == nil {
		return "", errors.New("inputkit: nil HID device")
	}
	dec := hid.NewDecoder(dev.Collections())
	dev.OnInputReport(func(reportID uint8, data []byte) {
		dec.Decode(reportID, data)
	})
	if !dev.Opened() {
		if err := dev.Open(); err != nil {
			return "", err
		}
	}
	base := fmt.Sprintf("%04x:%04x", dev.VendorID(), dev.ProductID())
	e.mu.Lock()
	name := base
	n := 1
	for _, s := range e.hids {
		if s.name == name {
			n++
			name = fmt.Sprintf("%s#%d", base, n)
		}
	}
	e.hids = append(e.hids, &hidSource{name: name, dev: dev, dec: dec})
	e.mu.Unlock()
	return name, nil
}

// AttachGamepad registers an opened gamepad pad and
// returns its mapping name ("gamepad", then
// "gamepad#2", ...). The pad's lifecycle stays with
// the app. Several pads may be attached.
func (e *Engine) AttachGamepad(pad *gamepad.Pad) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	name := "gamepad"
	if len(e.pads) > 0 {
		name = fmt.Sprintf("gamepad#%d", len(e.pads)+1)
	}
	e.pads = append(e.pads, pad)
	e.padNames = append(e.padNames, name)
	return name
}

// SendOutput sends a raw output report to an attached
// HID device, addressed by its attach name. Encoding
// the report is the app's or a device profile's job
// (see devices/xbox). Gamepad rumble is not sent
// through here; use the pad's SetRumble.
func (e *Engine) SendOutput(name string, reportID uint8, data []byte) error {
	e.mu.Lock()
	var dev *hid.Device
	for _, s := range e.hids {
		if s.name == name {
			dev = s.dev
			break
		}
	}
	e.mu.Unlock()
	if dev == nil {
		return ErrUnknownDevice
	}
	return dev.SendReport(reportID, data)
}

// Close detaches the platform sources the engine
// started and closes the HID devices it opened.
// Gamepads and app-managed trackers are left alone.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.kbDetach != nil {
		e.kbDetach()
		e.kbDetach = nil
	}
	if e.msDetach != nil {
		e.msDetach()
		e.msDetach = nil
	}
	for _, s := range e.hids {
		_ = s.dev.Close()
	}
	e.hids = nil
}
