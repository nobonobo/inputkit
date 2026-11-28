package inputkit

import (
	"fmt"
	"strings"
)

// Binding assigns one app value to one source field.
// Source uses the grammar described in the package
// documentation ("device:kind/selector").
//
// The remaining fields shape the value on its way in;
// all are optional and zero means "no shaping". Which
// of them apply depends on the source kind:
//
//   - Analog sources (axes, analog button values,
//     deltas, wheels) are shaped by Deadzone and
//     Saturation, for float and bool targets alike.
//   - Bool sources (keys, buttons) assigned to a float
//     target are shaped by Gamma, Attack and Release:
//     the value ramps instead of stepping.
//   - Bool targets fed by analog sources turn on when
//     the shaped value leaves the deadzone.
type Binding struct {
	Value  string `json:"value"`
	Source string `json:"source"`

	// Deadzone is the input magnitude (0..1) below
	// which an analog source reads as zero. The rest
	// of the travel is rescaled to the full range.
	Deadzone float32 `json:"deadzone,omitempty"`
	// Saturation is the input magnitude (0..1) at
	// which an analog source reaches full output.
	// Zero means 1 (full travel). It must be greater
	// than Deadzone.
	Saturation float32 `json:"saturation,omitempty"`

	// Gamma shapes the ramp curve of a bool source
	// feeding a float target: output is the ramp
	// phase raised to Gamma. Zero means 1 (linear).
	Gamma float32 `json:"gamma,omitempty"`
	// Attack is the time, in seconds, for a bool
	// source's ramp to swing from released to full
	// after the press. Zero means instant.
	Attack float32 `json:"attack,omitempty"`
	// Release is the time, in seconds, for the ramp
	// to swing back to zero after the release. Zero
	// means instant.
	Release float32 `json:"release,omitempty"`

	// Scale multiplies the binding's contribution
	// before values are aggregated. Zero means 1. A
	// negative scale inverts the source: it flips an
	// inverted analog axis, and it lets a bool source
	// feed the negative side of a float value (a left
	// key ramping 0..-1 into a shared steering value,
	// where the right key ramps 0..1).
	Scale float32 `json:"scale,omitempty"`
}

// Mapping is the full set of bindings. It is plain
// JSON data: the app marshals it to persist it and
// hands it back with SetMapping to restore it.
type Mapping struct {
	Bindings []Binding `json:"bindings"`
}

// Mapping returns the current mapping.
func (e *Engine) Mapping() Mapping {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := Mapping{Bindings: append([]Binding(nil), e.raw.Bindings...)}
	return out
}

// SetMapping replaces the mapping. Every binding's
// value must exist in the definition (an Axis value
// is bound through its "+" / "-" channels, never by
// its bare name), every source must parse, and the
// shaping fields must be in range; naming a device
// that is not attached is fine (it reads as zero
// until the device appears).
func (e *Engine) SetMapping(m Mapping) error {
	resolved := make([]resolvedBinding, 0, len(m.Bindings))
	for _, b := range m.Bindings {
		typ, ok := e.bindingType(b.Value)
		if !ok {
			return fmt.Errorf("inputkit: mapping names unknown value %q", b.Value)
		}
		if err := validateShaping(b); err != nil {
			return err
		}
		ref, err := parseSource(b.Source)
		if err != nil {
			return err
		}
		resolved = append(resolved, resolvedBinding{
			value: b.Value, typ: typ, ref: ref, b: b,
		})
	}
	e.mu.Lock()
	e.raw = Mapping{Bindings: append([]Binding(nil), m.Bindings...)}
	e.mapping = resolved
	e.mu.Unlock()
	return nil
}

// bindingType resolves the type a binding may target:
// a defined Float or Bool by name, or one side
// channel ("name+" / "name-") of a defined Axis,
// which binds as a Float.
func (e *Engine) bindingType(name string) (ValueType, bool) {
	if t, ok := e.defs[name]; ok {
		if t == Axis {
			return 0, false // bind steer+ / steer-, not steer
		}
		return t, true
	}
	if len(name) > 1 {
		if t, ok := e.defs[name[:len(name)-1]]; ok && t == Axis {
			if c := name[len(name)-1]; c == '+' || c == '-' {
				return Float, true
			}
		}
	}
	return 0, false
}

// validateShaping range-checks a binding's shaping
// fields.
func validateShaping(b Binding) error {
	if b.Deadzone < 0 || b.Deadzone >= 1 {
		return fmt.Errorf("inputkit: binding %s <- %s: deadzone %v out of range [0,1)", b.Value, b.Source, b.Deadzone)
	}
	if b.Saturation != 0 && (b.Saturation <= b.Deadzone || b.Saturation > 1) {
		return fmt.Errorf("inputkit: binding %s <- %s: saturation %v must be 0 (unset) or in (deadzone,1]", b.Value, b.Source, b.Saturation)
	}
	if b.Gamma < 0 {
		return fmt.Errorf("inputkit: binding %s <- %s: gamma %v must be >= 0", b.Value, b.Source, b.Gamma)
	}
	if b.Attack < 0 || b.Release < 0 {
		return fmt.Errorf("inputkit: binding %s <- %s: attack/release must be >= 0", b.Value, b.Source)
	}
	return nil
}

// resolvedBinding is a binding with its source parsed
// and its ramp state.
type resolvedBinding struct {
	value string
	typ   ValueType
	ref   sourceRef
	b     Binding

	// phase is the bool->float ramp position, 0..1.
	phase float32
}

// sourceRef is one parsed "device:kind/selector"
// reference.
type sourceRef struct {
	device  string
	kind    string // key, axis, button, hat, value, delta, wheel
	sel     string // raw selector: a number, "#n", or x/y
	num     int    // parsed number (usage ID or index), -1 if none
	byIndex bool   // the "#n" form was used
	xy      int    // 0 for x, 1 for y (mouse kinds), -1 otherwise
}

func parseSource(s string) (sourceRef, error) {
	var ref sourceRef
	ref.num, ref.xy = -1, -1
	i := strings.LastIndex(s, ":")
	if i <= 0 || i == len(s)-1 {
		return ref, fmt.Errorf("inputkit: malformed source %q", s)
	}
	var field string
	ref.device, field = s[:i], s[i+1:]
	kind, sel := field, ""
	if j := strings.Index(field, "/"); j >= 0 {
		kind, sel = field[:j], field[j+1:]
	}
	ref.kind, ref.sel = kind, sel

	parseNum := func() error {
		v := sel
		if strings.HasPrefix(v, "#") {
			ref.byIndex = true
			v = v[1:]
		}
		n, err := parseNonNegative(v)
		if err != nil {
			return fmt.Errorf("inputkit: malformed source %q: selector must be a number", s)
		}
		ref.num = n
		return nil
	}
	parseXY := func() error {
		switch sel {
		case "x":
			ref.xy = 0
		case "y":
			ref.xy = 1
		default:
			return fmt.Errorf("inputkit: malformed source %q: selector must be x or y", s)
		}
		return nil
	}

	switch kind {
	case "key", "button", "hat", "value":
		if err := parseNum(); err != nil {
			return ref, err
		}
	case "axis":
		if ref.device == "mouse" {
			if err := parseXY(); err != nil {
				return ref, err
			}
		} else if err := parseNum(); err != nil {
			return ref, err
		}
	case "delta", "wheel":
		if ref.device != "mouse" {
			return ref, fmt.Errorf("inputkit: malformed source %q: %s exists only on the mouse", s, kind)
		}
		if err := parseXY(); err != nil {
			return ref, err
		}
	default:
		return ref, fmt.Errorf("inputkit: malformed source %q: unknown kind %q", s, kind)
	}
	return ref, nil
}

func parseNonNegative(v string) (int, error) {
	if v == "" {
		return 0, fmt.Errorf("empty")
	}
	n := 0
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("not a number")
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}
