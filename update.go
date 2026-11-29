package inputkit

import (
	"math"

	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

// Values is the app's value set as of the last Update.
// It is a snapshot: later Updates do not change it.
type Values struct {
	bools  map[string]bool
	floats map[string]float32
	axes   map[string]bool
}

func newValues(bools map[string]bool, floats map[string]float32, axes map[string]bool) *Values {
	if bools == nil {
		bools = make(map[string]bool)
	}
	if floats == nil {
		floats = make(map[string]float32)
	}
	return &Values{bools: bools, floats: floats, axes: axes}
}

// Bool returns the named value as a bool. Names that
// are unknown or float-typed read as false.
func (v *Values) Bool(name string) bool { return v.bools[name] }

// Float returns the named value as a float. Names
// that are unknown or bool-typed read as 0. For an
// Axis value it returns the combined deflection:
// the "+" channel minus the "-" channel, clamped to
// -1..1 (the channels themselves stay readable as
// "name+" / "name-").
func (v *Values) Float(name string) float32 {
	if v.axes[name] {
		return clamp11(v.floats[name+"+"] - v.floats[name+"-"])
	}
	return v.floats[name]
}

// Axis returns the combined deflection of an Axis
// value; it is Float for axis names, spelled out for
// readability at call sites.
func (v *Values) Axis(name string) float32 { return v.Float(name) }

// Values returns the value set computed by the last
// Update (all zeros before the first one).
func (e *Engine) Values() *Values {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.values
}

// Update snapshots every attached source and
// re-resolves the mapping into a new value set. Only
// active sources take part (see the Active contract
// in the devices package): a source whose operation
// values have not changed within the activity window
// contributes nothing, as if it were detached — its
// bindings read zero for this Update. The mouse's
// accumulated delta and wheel are consumed by the
// snapshot, once per Update, however many bindings
// read them. Bool-to-float ramps advance by the time
// elapsed since the previous Update.
func (e *Engine) Update() {
	e.mu.Lock()
	defer e.mu.Unlock()

	now := e.now()
	var dt float32
	if !e.last.IsZero() {
		dt = float32(now.Sub(e.last).Seconds())
	}
	e.last = now

	var ms *mouseSnap
	if e.ms != nil {
		// The snapshot consumes the accumulators even
		// when the mouse turns out inactive, so stale
		// deltas cannot burst in later.
		ms = snapshotMouse(e.ms)
		if !e.ms.Active() {
			ms = nil
		}
	}
	kb := e.kb
	if kb != nil && !kb.Active() {
		kb = nil
	}
	devStates := make(map[string]deviceSnap, len(e.devs))
	for _, s := range e.devs {
		if !s.dev.Active() {
			continue
		}
		devStates[s.name] = deviceSnap{
			axes:    s.dev.Axes(),
			buttons: s.dev.Buttons(),
			values:  s.dev.ButtonValues(),
		}
	}

	bools := make(map[string]bool)
	floats := make(map[string]float32)
	strongest := make(map[string]float32)
	for i := range e.mapping {
		rb := &e.mapping[i]
		sv := readSource(rb.ref, kb, ms, devStates)
		if rb.typ == Bool {
			on := sv.b
			if sv.analog {
				on = shapeAnalog(rb.b.Deadzone, rb.b.Saturation, sv.f) != 0
			}
			if on {
				bools[rb.value] = true
			}
			continue
		}
		var f float32
		switch {
		case sv.analog:
			f = shapeAnalog(rb.b.Deadzone, rb.b.Saturation, sv.f)
		case sv.rampable:
			f = rb.advance(dt, sv.b)
		default: // hats and other discrete sources
			f = sv.f
		}
		if rb.b.Scale != 0 {
			f *= rb.b.Scale
		}
		if cur, ok := strongest[rb.value]; !ok || abs32(f) >= cur {
			// Several elements may feed one value: the
			// strongest input wins (ties go to the
			// later binding).
			strongest[rb.value] = abs32(f)
			floats[rb.value] = f
		}
	}
	e.values = newValues(bools, floats, e.axes)
}

// shapeAnalog applies a binding's deadzone and
// saturation to an analog input: magnitudes up to the
// deadzone read as zero, the travel between deadzone
// and saturation is rescaled to 0..1, and anything at
// or past saturation is full. A zero saturation means
// 1 (full travel). With neither set the value passes
// through untouched, so unbounded sources (mouse
// position, deltas, wheel) keep their raw scale.
func shapeAnalog(deadzone, saturation, v float32) float32 {
	if deadzone == 0 && saturation == 0 {
		return v
	}
	sat := saturation
	if sat == 0 {
		sat = 1
	}
	a := abs32(v)
	if a <= deadzone {
		return 0
	}
	t := float32(1)
	if sat > deadzone {
		t = (a - deadzone) / (sat - deadzone)
	}
	if t > 1 {
		t = 1
	}
	if v < 0 {
		return -t
	}
	return t
}

// advance moves the binding's bool-to-float ramp by
// dt seconds toward the source's state and returns
// the shaped output. The phase advances linearly —
// reaching full swing takes exactly Attack seconds,
// returning takes exactly Release — and the output is
// the phase raised to Gamma (1 when Gamma is unset),
// so Gamma shapes the curve of the swing without
// changing its endpoints or its timing.
func (rb *resolvedBinding) advance(dt float32, on bool) float32 {
	if on {
		if rb.b.Attack <= 0 {
			rb.phase = 1
		} else {
			rb.phase += dt / rb.b.Attack
		}
	} else {
		if rb.b.Release <= 0 {
			rb.phase = 0
		} else {
			rb.phase -= dt / rb.b.Release
		}
	}
	if rb.phase > 1 {
		rb.phase = 1
	}
	if rb.phase < 0 {
		rb.phase = 0
	}
	gamma := rb.b.Gamma
	if gamma <= 0 {
		gamma = 1
	}
	return float32(math.Pow(float64(rb.phase), float64(gamma)))
}

// mouseSnap is the mouse state for one Update.
type mouseSnap struct {
	x, y    float32
	dx, dy  float32
	wx, wy  float32
	buttons []bool
}

var mouseButtons = []mouse.Button{
	mouse.Left, mouse.Right, mouse.Middle, mouse.Back, mouse.Forward,
}

func snapshotMouse(t *mouse.Tracker) *mouseSnap {
	x, y := t.Position()
	dx, dy := t.Delta()
	wx, wy := t.Wheel()
	s := &mouseSnap{
		x: float32(x), y: float32(y),
		dx: float32(dx), dy: float32(dy),
		wx: float32(wx), wy: float32(wy),
		buttons: make([]bool, len(mouseButtons)),
	}
	for i, b := range mouseButtons {
		s.buttons[i] = t.Down(b)
	}
	return s
}

// deviceSnap is one attached device's state for one
// Update.
type deviceSnap struct {
	axes    []float32
	buttons []bool
	values  []float32
}

// sourceValue is one source field read for one
// Update: analog sources carry a continuous value,
// discrete sources a bool (and, for hats, the raw
// direction number as f). rampable marks the bool
// sources (keys, buttons) eligible for the
// bool-to-float ramp.
type sourceValue struct {
	analog   bool
	rampable bool
	f        float32
	b        bool
}

// readSource evaluates one source reference against
// the snapshots. Missing devices and out-of-range
// selectors read as zero.
func readSource(ref sourceRef, kb *keyboard.Tracker, ms *mouseSnap, devs map[string]deviceSnap) sourceValue {
	switch ref.device {
	case "keyboard":
		if kb != nil && ref.kind == "key" {
			on := kb.Down(keyboard.Key(ref.num))
			return sourceValue{rampable: true, f: boolFloat(on), b: on}
		}
	case "mouse":
		if ms == nil {
			break
		}
		switch ref.kind {
		case "axis":
			return sourceValue{analog: true, f: pickXY(ms.x, ms.y, ref.xy)}
		case "delta":
			return sourceValue{analog: true, f: pickXY(ms.dx, ms.dy, ref.xy)}
		case "wheel":
			return sourceValue{analog: true, f: pickXY(ms.wx, ms.wy, ref.xy)}
		case "button":
			if ref.num >= 0 && ref.num < len(ms.buttons) {
				on := ms.buttons[ref.num]
				return sourceValue{rampable: true, f: boolFloat(on), b: on}
			}
		}
	default:
		if snap, ok := devs[ref.device]; ok {
			return readDevice(ref, snap)
		}
	}
	return sourceValue{}
}

func readDevice(ref sourceRef, snap deviceSnap) sourceValue {
	switch ref.kind {
	case "axis":
		if ref.num >= 0 && ref.num < len(snap.axes) {
			return sourceValue{analog: true, f: snap.axes[ref.num]}
		}
	case "button":
		if ref.num >= 0 && ref.num < len(snap.buttons) {
			on := snap.buttons[ref.num]
			return sourceValue{rampable: true, f: boolFloat(on), b: on}
		}
	case "value":
		if ref.num >= 0 && ref.num < len(snap.values) {
			return sourceValue{analog: true, f: snap.values[ref.num]}
		}
	}
	return sourceValue{}
}

func boolFloat(on bool) float32 {
	if on {
		return 1
	}
	return 0
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func clamp11(v float32) float32 {
	if v < -1 {
		return -1
	}
	if v > 1 {
		return 1
	}
	return v
}

func pickXY(x, y float32, xy int) float32 {
	if xy == 1 {
		return y
	}
	return x
}
