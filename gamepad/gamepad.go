// Package gamepad provides access to game controllers
// through the platform's gamepad API — XInput on
// Windows, the Gamepad API on the web — behind one
// state and rumble interface.
//
// Gamepads get their own package (rather than going
// through hid) because the dominant family, Xbox
// controllers on USB, never appears as a HID device on
// Windows: the XInput driver owns it, and the wire
// protocol is GIP, not HID. Pads that do speak HID are
// served by the hid package and its Decoder instead.
//
// State follows the standard gamepad mapping: axes are
// the two sticks (LX, LY, RX, RY) with Y down-positive
// (the Gamepad API convention) on both backends, and
// buttons use the standard order (see the Button
// constants). The triggers are buttons 6 and 7 and
// also carry analog values in ButtonValues. Values are
// raw: no deadzone or other shaping is applied.
package gamepad

import (
	"errors"
	"math"
	"sync"
	"time"

	"github.com/nobonobo/inputkit/internal/activity"
)

// Errors returned by this package.
var (
	// ErrUnsupported reports that the platform has no
	// gamepad backend.
	ErrUnsupported = errors.New("gamepad: unsupported platform")
	// ErrNotConnected reports an operation on a pad
	// that is not connected, or no pad at an index.
	ErrNotConnected = errors.New("gamepad: not connected")
	// ErrNoRumble reports that the pad or the browser
	// does not offer rumble.
	ErrNoRumble = errors.New("gamepad: rumble not supported")
)

// Standard button indices.
const (
	ButtonA = iota
	ButtonB
	ButtonX
	ButtonY
	ButtonLB
	ButtonRB
	ButtonLT
	ButtonRT
	ButtonBack
	ButtonStart
	ButtonLS
	ButtonRS
	ButtonUp
	ButtonDown
	ButtonLeft
	ButtonRight
	ButtonGuide

	buttonCount = 17
	axisCount   = 4
)

// Info describes one pad found by List.
type Info struct {
	Index int
	ID    string
}

// Pad is one opened gamepad. Its state is refreshed in
// the background by the platform backend; read it with
// Axes, Buttons and ButtonValues. Close stops the
// refreshing.
type Pad struct {
	mu        sync.Mutex
	index     int
	id        string
	connected bool
	axes      []float32
	buttons   []bool
	values    []float32
	act       activity.Tracker

	rumbleFn func(strong, weak float32) error
	closeFn  func()
	closed   bool
}

func newPad(index int, id string) *Pad {
	return &Pad{
		index:   index,
		id:      id,
		axes:    make([]float32, axisCount),
		buttons: make([]bool, buttonCount),
		values:  make([]float32, buttonCount),
	}
}

// Index returns the platform index the pad was opened
// with (the XInput slot or the Gamepad API index).
func (p *Pad) Index() int { return p.index }

// ID returns the backend's name for the pad.
func (p *Pad) ID() string { return p.id }

// Connected reports whether the pad is currently
// connected.
func (p *Pad) Connected() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.connected
}

// Axes returns a copy of the stick axes:
// [LX, LY, RX, RY], each -1..1, Y down-positive.
func (p *Pad) Axes() []float32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]float32(nil), p.axes...)
}

// Buttons returns a copy of the button states in
// standard order.
func (p *Pad) Buttons() []bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]bool(nil), p.buttons...)
}

// ButtonValues returns a copy of the analog button
// values in standard order: 0..1 for the triggers,
// 0 or 1 for digital buttons.
func (p *Pad) ButtonValues() []float32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]float32(nil), p.values...)
}

// SetRumble drives the two main motors, strong (left,
// low frequency) and weak (right, high frequency),
// each 0..1. The effect runs until the next SetRumble
// call; SetRumble(0, 0) stops it.
func (p *Pad) SetRumble(strong, weak float32) error {
	p.mu.Lock()
	closed := p.closed
	fn := p.rumbleFn
	p.mu.Unlock()
	if closed || fn == nil {
		return ErrNotConnected
	}
	return fn(clamp01(strong), clamp01(weak))
}

// Close stops the background refreshing. It is safe to
// call more than once.
func (p *Pad) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	fn := p.closeFn
	p.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// activityEpsilon is the smallest axis or value change
// between refreshes that counts as input for Active;
// it sits above the rest jitter of a healthy stick.
// heldDeflection is the deflection past which a stick
// or trigger that is simply being held counts as
// continuing operation for Active.
const (
	activityEpsilon = 0.02
	heldDeflection  = 0.25
)

// setState replaces the pad's state; backends call it
// on every refresh. Nil slices zero the state. A
// refresh that changes the state — a button transition
// or an axis / value move past activityEpsilon —
// counts as input for Active; a refresh reporting the
// pad gone clears the activity record.
func (p *Pad) setState(connected bool, axes []float32, buttons []bool, values []float32) {
	p.mu.Lock()
	changed := false
	for i := range p.axes {
		if i < len(axes) && math.Abs(float64(axes[i]-p.axes[i])) > activityEpsilon {
			changed = true
		}
	}
	for i := range p.buttons {
		if down := i < len(buttons) && buttons[i]; down != p.buttons[i] {
			changed = true
		}
	}
	for i := range p.values {
		if i < len(values) && math.Abs(float64(values[i]-p.values[i])) > activityEpsilon {
			changed = true
		}
	}
	p.connected = connected
	copyFloats(p.axes, axes)
	for i := range p.buttons {
		p.buttons[i] = i < len(buttons) && buttons[i]
	}
	copyFloats(p.values, values)
	p.mu.Unlock()
	if !connected {
		p.act.Reset()
	} else if changed {
		p.act.Mark()
	}
}

// Active reports whether the user has operated the
// pad within the last few seconds (see the activity
// window in the internal activity package): the state
// changed in the window, or a control is still
// operated — a button held down, or a stick / trigger
// deflected past heldDeflection; holding a control
// counts as continuing operation. A disconnected pad
// reads false. This is the standard Active method
// every inputkit source carries; see the devices
// package for the shared contract.
func (p *Pad) Active() bool {
	if p.act.Active(time.Now()) {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.connected {
		return false
	}
	for _, down := range p.buttons {
		if down {
			return true
		}
	}
	for _, v := range p.axes {
		if math.Abs(float64(v)) > heldDeflection {
			return true
		}
	}
	for _, v := range p.values {
		if v > heldDeflection {
			return true
		}
	}
	return false
}

func copyFloats(dst, src []float32) {
	for i := range dst {
		if i < len(src) {
			dst[i] = src[i]
		} else {
			dst[i] = 0
		}
	}
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
