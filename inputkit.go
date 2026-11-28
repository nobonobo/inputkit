// Package inputkit is the root of the input engine: it
// aggregates the keyboard, mouse, and devices (the
// devices package's Device implementations) attached
// to an Engine, resolves the app's mapping, and
// produces the app's value set.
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
//	diy.Controller:axis/0  a device axis, by index
//	diy.Controller:button/1
//	                       a device button, by index
//	diy.Controller:value/1 a device button's analog
//	                       value, by index
//
// Device names: "keyboard" and "mouse" are single.
// Attached devices are named after their concrete
// type ("package.Type", as AttachDevice returns).
// When several attached devices share a name, later
// ones gain a suffix in attach order
// ("diy.Controller#2"); the first keeps the bare
// name, so saved mappings stay valid when a second
// unit is added.
//
// Output goes through the devices themselves, not
// the engine: Device(name) hands an attached device
// back, and the app calls its own methods (SetRumble
// and device-specific ones) on it.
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
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/nobonobo/inputkit/devices"
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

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
	devs     []*deviceSource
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
//
// On Windows there is no self-contained source anymore
// (input arrives as Raw Input window messages), so
// AttachKeyboard fails there: create the tracker with
// keyboard.NewTracker, register it with
// AttachKeyboardTracker, and feed it through the
// rawinput package.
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

// AttachMouse is AttachKeyboard for the mouse,
// including the Windows note: there, register the
// tracker with AttachMouseTracker and feed it through
// the rawinput package.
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

// deviceSource is one attached device.
type deviceSource struct {
	name string
	dev  devices.Device
}

// AttachDevice registers a device implementation
// (see the devices package) and returns the name the
// device is addressed by in mappings and Device
// lookups. The name is derived from the device's
// concrete type ("package.Type"); when several
// attached devices share a type, later ones gain a
// suffix in attach order ("diy.Controller#2"). The
// device's lifecycle stays with the app: the engine
// only reads its state during Update. Several
// devices may be attached.
func (e *Engine) AttachDevice(dev devices.Device) (string, error) {
	if dev == nil {
		return "", errors.New("inputkit: nil device")
	}
	base := deviceBaseName(dev)
	e.mu.Lock()
	name := base
	for i := 2; ; i++ {
		taken := false
		for _, s := range e.devs {
			if s.name == name {
				taken = true
				break
			}
		}
		if !taken {
			break
		}
		name = fmt.Sprintf("%s#%d", base, i)
	}
	e.devs = append(e.devs, &deviceSource{name: name, dev: dev})
	e.mu.Unlock()
	return name, nil
}

// Active reports whether the named source —
// "keyboard", "mouse", or an attached device's name —
// has been operated within the last few seconds, as
// the source itself defines it (see the devices
// package for the shared contract). Unknown or
// detached names read false.
func (e *Engine) Active(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch name {
	case "keyboard":
		return e.kb != nil && e.kb.Active()
	case "mouse":
		return e.ms != nil && e.ms.Active()
	}
	for _, s := range e.devs {
		if s.name == name {
			return s.dev.Active()
		}
	}
	return false
}

// Device returns the attached device with the given
// attach name, or nil if no device has that name.
// The app uses it to drive outputs (SetRumble and
// device-specific methods) on the device it
// attached.
func (e *Engine) Device(name string) devices.Device {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.devs {
		if s.name == name {
			return s.dev
		}
	}
	return nil
}

// DetachDevice removes the named device and reports
// whether it was attached. From the next Update on,
// bindings that name it read as zero, and the name is
// free again: re-attaching the same device type (a
// wheel that came back, rebuilt on its fresh transport
// device) takes the bare name, so saved mappings keep
// working across unplug / replug cycles. The device's
// lifecycle stays with the app: detaching does not
// close it.
func (e *Engine) DetachDevice(name string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, s := range e.devs {
		if s.name == name {
			e.devs = append(e.devs[:i], e.devs[i+1:]...)
			return true
		}
	}
	return false
}

// deviceBaseName names a device after its concrete
// type: "package.Type".
func deviceBaseName(dev devices.Device) string {
	t := reflect.TypeOf(dev)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	pkg := t.PkgPath()
	if i := strings.LastIndex(pkg, "/"); i >= 0 {
		pkg = pkg[i+1:]
	}
	return pkg + "." + t.Name()
}

// Close detaches the platform sources the engine
// started. Attached devices and app-managed trackers
// are left alone: their lifecycles belong to the app.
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
}
