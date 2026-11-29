package inputkit

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/nobonobo/inputkit/devices"
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

func testEngine() *Engine {
	return New(Definition{Values: []ValueDef{
		{Name: "steer", Type: Float},
		{Name: "throttle", Type: Float},
		{Name: "fire", Type: Bool},
	}})
}

func keySource(k keyboard.Key) string {
	return "keyboard:key/" + strconv.Itoa(int(k))
}

func TestKeyboardMouseFlow(t *testing.T) {
	e := testEngine()
	kb := keyboard.NewTracker()
	e.AttachKeyboardTracker(kb)
	ms := mouse.NewTracker()
	e.AttachMouseTracker(ms)
	err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "throttle", Source: keySource(keyboard.KeyW)},
		{Value: "fire", Source: keySource(keyboard.KeySpace)},
		{Value: "fire", Source: "mouse:button/0"},
		{Value: "steer", Source: "mouse:delta/x"},
	}})
	if err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	if got := e.Values().Float("throttle"); got != 0 {
		t.Fatalf("before Update: throttle %v, want 0", got)
	}

	kb.Set(keyboard.KeyW, true)
	ms.SetButton(mouse.Left, true)
	ms.AddDelta(5, -3)
	e.Update()
	v := e.Values()
	if v.Float("throttle") != 1 {
		t.Errorf("throttle: got %v, want 1", v.Float("throttle"))
	}
	if !v.Bool("fire") {
		t.Error("fire: want true (OR of space and mouse button)")
	}
	if v.Float("steer") != 5 {
		t.Errorf("steer: got %v, want 5", v.Float("steer"))
	}

	e.Update() // delta was consumed by the first Update
	if got := e.Values().Float("steer"); got != 0 {
		t.Errorf("steer after second Update: got %v, want 0", got)
	}
	if e.Values().Float("throttle") != 1 {
		t.Error("throttle should persist while W is down")
	}

	kb.Set(keyboard.KeyW, false)
	ms.SetButton(mouse.Left, false)
	e.Update()
	if e.Values().Float("throttle") != 0 || e.Values().Bool("fire") {
		t.Error("values did not clear after release")
	}
}

func TestFloatStrongestWins(t *testing.T) {
	e := testEngine()
	kb := keyboard.NewTracker()
	e.AttachKeyboardTracker(kb)
	ms := mouse.NewTracker()
	e.AttachMouseTracker(ms)
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "steer", Source: keySource(keyboard.KeyA)},
		{Value: "steer", Source: "mouse:axis/x"},
		{Value: "steer", Source: "mouse:delta/x"},
	}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}

	// A bool element counts as exactly 1.0 / 0.0 and
	// beats a weaker analog input.
	kb.Set(keyboard.KeyA, true)
	ms.SetPosition(0.3, 0)
	e.Update()
	if got := e.Values().Float("steer"); got != 1.0 {
		t.Errorf("bool vs weak analog: got %v, want 1.0", got)
	}

	// A stronger analog input beats the bool element.
	ms.SetPosition(42, 0)
	e.Update()
	if got := e.Values().Float("steer"); got != 42 {
		t.Errorf("strong analog vs bool: got %v, want 42", got)
	}

	// Strength compares absolute values: a strong
	// negative input wins over a positive bool.
	ms.SetPosition(0, 0)
	ms.AddDelta(-5, 0)
	e.Update()
	if got := e.Values().Float("steer"); got != -5 {
		t.Errorf("negative strongest: got %v, want -5", got)
	}

	// Nothing pressed: 0.
	kb.Set(keyboard.KeyA, false)
	e.Update()
	if got := e.Values().Float("steer"); got != 0 {
		t.Errorf("released: got %v, want 0", got)
	}
}

func TestSetMappingValidation(t *testing.T) {
	e := testEngine()
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "nope", Source: "keyboard:key/1"},
	}}); err == nil {
		t.Error("unknown value name accepted")
	}
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "fire", Source: "nonsense"},
	}}); err == nil {
		t.Error("malformed source accepted")
	}
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "fire", Source: "keyboard:key/abc"},
	}}); err == nil {
		t.Error("non-numeric key selector accepted")
	}
	// A source naming a device that is not attached is
	// fine: it reads as zero.
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "throttle", Source: "2e8a:000a:axis/48"},
	}}); err != nil {
		t.Errorf("unattached device source rejected: %v", err)
	}
	e.Update()
	if got := e.Values().Float("throttle"); got != 0 {
		t.Errorf("unattached device: got %v, want 0", got)
	}
}

func TestMappingJSONRoundTrip(t *testing.T) {
	m := Mapping{Bindings: []Binding{
		{Value: "throttle", Source: "2e8a:000a:axis/#0"},
		{Value: "fire", Source: "gamepad:button/0"},
	}}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Mapping
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	e := testEngine()
	if err := e.SetMapping(back); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	got := e.Mapping()
	if len(got.Bindings) != 2 || got.Bindings[0] != m.Bindings[0] || got.Bindings[1] != m.Bindings[1] {
		t.Errorf("round trip: got %+v", got)
	}
}

func TestParseSource(t *testing.T) {
	cases := []struct {
		src     string
		device  string
		kind    string
		num     int
		byIndex bool
		xy      int
	}{
		{"2e8a:000a:axis/48", "2e8a:000a", "axis", 48, false, -1},
		{"2e8a:000a:axis/#0", "2e8a:000a", "axis", 0, true, -1},
		{"2e8a:000a#2:hat/57", "2e8a:000a#2", "hat", 57, false, -1},
		{"gamepad#2:button/6", "gamepad#2", "button", 6, false, -1},
		{"gamepad:value/7", "gamepad", "value", 7, false, -1},
		{"mouse:wheel/y", "mouse", "wheel", -1, false, 1},
		{"mouse:delta/x", "mouse", "delta", -1, false, 0},
		{"keyboard:key/26", "keyboard", "key", 26, false, -1},
	}
	for _, c := range cases {
		ref, err := parseSource(c.src)
		if err != nil {
			t.Errorf("%s: %v", c.src, err)
			continue
		}
		if ref.device != c.device || ref.kind != c.kind || ref.num != c.num || ref.byIndex != c.byIndex || ref.xy != c.xy {
			t.Errorf("%s: got %+v", c.src, ref)
		}
	}
	for _, bad := range []string{
		"", "keyboard", "keyboard:key/", "keyboard:key/-1",
		"mouse:delta/q", "gamepad:delta/x", "mouse:spin/1",
		"keyboard:key/1:2",
	} {
		if _, err := parseSource(bad); err == nil {
			t.Errorf("%q: parsed without error", bad)
		}
	}
}

// fakeDevice is a devices.Device with settable state
// for engine tests.
type fakeDevice struct {
	axes    []float32
	buttons []bool
	values  []float32
	rumble  [2]float32
	active  bool
}

var _ devices.Device = (*fakeDevice)(nil)

func (d *fakeDevice) Reset() error            { return nil }
func (d *fakeDevice) Axes() []float32         { return d.axes }
func (d *fakeDevice) Buttons() []bool         { return d.buttons }
func (d *fakeDevice) ButtonValues() []float32 { return d.values }
func (d *fakeDevice) SetRumble(a0, a1 float32) error {
	d.rumble = [2]float32{a0, a1}
	return nil
}
func (d *fakeDevice) Active() bool { return d.active }

func TestAttachDeviceNamingAndLookup(t *testing.T) {
	e := testEngine()
	d1 := &fakeDevice{}
	d2 := &fakeDevice{}
	n1, err := e.AttachDevice(d1)
	if err != nil {
		t.Fatalf("AttachDevice: %v", err)
	}
	if n1 != "inputkit.fakeDevice" {
		t.Errorf("first device name: got %q, want inputkit.fakeDevice", n1)
	}
	n2, err := e.AttachDevice(d2)
	if err != nil {
		t.Fatalf("AttachDevice: %v", err)
	}
	if n2 != "inputkit.fakeDevice#2" {
		t.Errorf("second device name: got %q, want inputkit.fakeDevice#2", n2)
	}
	if got := e.Device(n1); got != d1 {
		t.Errorf("Device(%q): got %v, want the first device", n1, got)
	}
	if got := e.Device("nope"); got != nil {
		t.Errorf("Device(nope): got %v, want nil", got)
	}
	if _, err := e.AttachDevice(nil); err == nil {
		t.Error("AttachDevice(nil): want an error")
	}
}

func TestDeviceResolution(t *testing.T) {
	e := testEngine()
	d := &fakeDevice{
		axes:    []float32{0.25, -0.5},
		buttons: []bool{false, true},
		active:  true,
		values:  []float32{0, 0.75},
	}
	name, err := e.AttachDevice(d)
	if err != nil {
		t.Fatalf("AttachDevice: %v", err)
	}
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "steer", Source: name + ":axis/1"},
		{Value: "fire", Source: name + ":button/1"},
		{Value: "throttle", Source: name + ":value/1"},
	}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	e.Update()
	v := e.Values()
	if got := v.Float("steer"); got != -0.5 {
		t.Errorf("steer: got %v, want -0.5", got)
	}
	if !v.Bool("fire") {
		t.Error("fire: got false, want true")
	}
	if got := v.Float("throttle"); got != 0.75 {
		t.Errorf("throttle: got %v, want 0.75", got)
	}
	// Output flows through the device itself.
	if err := e.Device(name).SetRumble(0.4, 0.6); err != nil {
		t.Fatalf("SetRumble: %v", err)
	}
	if d.rumble != [2]float32{0.4, 0.6} {
		t.Errorf("rumble: got %v, want [0.4 0.6]", d.rumble)
	}
}

func TestDetachDevice(t *testing.T) {
	e := testEngine()
	d := &fakeDevice{axes: []float32{0.5}, active: true}
	name, err := e.AttachDevice(d)
	if err != nil {
		t.Fatalf("AttachDevice: %v", err)
	}
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "steer", Source: name + ":axis/0"},
	}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	e.Update()
	if got := e.Values().Float("steer"); got != 0.5 {
		t.Fatalf("steer before detach: got %v, want 0.5", got)
	}

	if !e.DetachDevice(name) {
		t.Fatalf("DetachDevice(%q): got false, want true", name)
	}
	if got := e.Device(name); got != nil {
		t.Errorf("Device after detach: got %v, want nil", got)
	}
	e.Update()
	if got := e.Values().Float("steer"); got != 0 {
		t.Errorf("steer after detach: got %v, want 0 (detached reads as zero)", got)
	}
	if e.DetachDevice(name) {
		t.Error("second DetachDevice: got true, want false")
	}

	// The freed name is reused bare, so the mapping
	// resolves against the re-attached device.
	d2 := &fakeDevice{axes: []float32{-0.25}, active: true}
	name2, err := e.AttachDevice(d2)
	if err != nil {
		t.Fatalf("re-attach: %v", err)
	}
	if name2 != name {
		t.Errorf("re-attach name: got %q, want %q", name2, name)
	}
	e.Update()
	if got := e.Values().Float("steer"); got != -0.25 {
		t.Errorf("steer after re-attach: got %v, want -0.25", got)
	}
}

func approx(got, want float32) bool {
	d := got - want
	return d < 1e-5 && d > -1e-5
}

func TestDeadzoneSaturation(t *testing.T) {
	e := testEngine()
	ms := mouse.NewTracker()
	e.AttachMouseTracker(ms)
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "steer", Source: "mouse:axis/x", Deadzone: 0.2, Saturation: 0.8},
	}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	for _, c := range []struct{ in, want float32 }{
		{0.1, 0}, {0.2, 0}, {0.5, 0.5}, {0.8, 1}, {0.9, 1}, {-0.5, -0.5},
	} {
		ms.SetPosition(float64(c.in), 0)
		e.Update()
		if got := e.Values().Float("steer"); !approx(got, c.want) {
			t.Errorf("input %v: got %v, want %v", c.in, got, c.want)
		}
	}
}

func TestFloatToBoolUsesDeadzone(t *testing.T) {
	e := testEngine()
	ms := mouse.NewTracker()
	e.AttachMouseTracker(ms)
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "fire", Source: "mouse:axis/x", Deadzone: 0.25},
	}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	ms.SetPosition(0.2, 0)
	e.Update()
	if e.Values().Bool("fire") {
		t.Error("0.2 is inside the 0.25 deadzone: want false")
	}
	ms.SetPosition(0.3, 0)
	e.Update()
	if !e.Values().Bool("fire") {
		t.Error("0.3 is outside the 0.25 deadzone: want true")
	}
}

func rampEngine(t *testing.T, b Binding) (*Engine, *keyboard.Tracker, *time.Time) {
	t.Helper()
	e := testEngine()
	kb := keyboard.NewTracker()
	e.AttachKeyboardTracker(kb)
	if err := e.SetMapping(Mapping{Bindings: []Binding{b}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	now := time.Unix(1000, 0)
	e.now = func() time.Time { return now }
	e.Update() // establishes the clock baseline
	return e, kb, &now
}

func TestBoolRampAttackRelease(t *testing.T) {
	e, kb, now := rampEngine(t, Binding{
		Value: "throttle", Source: keySource(keyboard.KeyW),
		Attack: 1.0, Release: 2.0,
	})
	kb.Set(keyboard.KeyW, true)
	*now = now.Add(500 * time.Millisecond)
	e.Update()
	if got := e.Values().Float("throttle"); !approx(got, 0.5) {
		t.Fatalf("half-way through the 1s attack: got %v, want 0.5", got)
	}
	*now = now.Add(500 * time.Millisecond)
	e.Update()
	if got := e.Values().Float("throttle"); got != 1 {
		t.Fatalf("full swing at 1s: got %v, want 1", got)
	}
	*now = now.Add(500 * time.Millisecond)
	e.Update()
	if got := e.Values().Float("throttle"); got != 1 {
		t.Fatalf("held: got %v, want 1", got)
	}
	kb.Set(keyboard.KeyW, false)
	*now = now.Add(1 * time.Second)
	e.Update()
	if got := e.Values().Float("throttle"); !approx(got, 0.5) {
		t.Fatalf("half-way through the 2s release: got %v, want 0.5", got)
	}
	*now = now.Add(1 * time.Second)
	e.Update()
	if got := e.Values().Float("throttle"); got != 0 {
		t.Fatalf("release complete: got %v, want 0", got)
	}
}

func TestBoolRampGamma(t *testing.T) {
	e, kb, now := rampEngine(t, Binding{
		Value: "throttle", Source: keySource(keyboard.KeyW),
		Attack: 1.0, Gamma: 2,
	})
	kb.Set(keyboard.KeyW, true)
	*now = now.Add(500 * time.Millisecond)
	e.Update()
	// Phase is 0.5; the output is phase^gamma = 0.25.
	if got := e.Values().Float("throttle"); !approx(got, 0.25) {
		t.Fatalf("gamma curve: got %v, want 0.25", got)
	}
	*now = now.Add(500 * time.Millisecond)
	e.Update()
	if got := e.Values().Float("throttle"); got != 1 {
		t.Fatalf("gamma endpoint: got %v, want 1", got)
	}
}

func TestAxisValueChannels(t *testing.T) {
	e := New(Definition{Values: []ValueDef{
		{Name: "steer", Type: Axis},
	}})
	kb := keyboard.NewTracker()
	e.AttachKeyboardTracker(kb)
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "steer+", Source: keySource(keyboard.KeyD)},
		{Value: "steer-", Source: keySource(keyboard.KeyA)},
	}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	kb.Set(keyboard.KeyD, true)
	e.Update()
	if got := e.Values().Axis("steer"); got != 1 {
		t.Fatalf("D only: got %v, want 1", got)
	}
	if got := e.Values().Float("steer+"); got != 1 {
		t.Fatalf("positive channel: got %v, want 1", got)
	}
	kb.Set(keyboard.KeyA, true)
	e.Update()
	if got := e.Values().Axis("steer"); got != 0 {
		t.Fatalf("both sides: got %v, want 0", got)
	}
	kb.Set(keyboard.KeyD, false)
	e.Update()
	if got := e.Values().Axis("steer"); got != -1 {
		t.Fatalf("A only: got %v, want -1", got)
	}
}

func TestShapingValidation(t *testing.T) {
	e := testEngine()
	for _, b := range []Binding{
		{Value: "throttle", Source: "mouse:axis/x", Deadzone: 0.5, Saturation: 0.5},
		{Value: "throttle", Source: "mouse:axis/x", Deadzone: 1},
		{Value: "throttle", Source: "mouse:axis/x", Saturation: 1.5},
		{Value: "throttle", Source: keySource(keyboard.KeyW), Gamma: -1},
		{Value: "throttle", Source: keySource(keyboard.KeyW), Attack: -0.5},
	} {
		if err := e.SetMapping(Mapping{Bindings: []Binding{b}}); err == nil {
			t.Errorf("binding %+v accepted", b)
		}
	}
	// An Axis value cannot be bound by its bare name.
	ax := New(Definition{Values: []ValueDef{{Name: "steer", Type: Axis}}})
	if err := ax.SetMapping(Mapping{Bindings: []Binding{
		{Value: "steer", Source: keySource(keyboard.KeyD)},
	}}); err == nil {
		t.Error("bare axis name accepted as a binding target")
	}
}

func TestBindingScale(t *testing.T) {
	e := testEngine()
	d1 := &fakeDevice{axes: []float32{0.25}, buttons: []bool{true}, active: true}
	n1, err := e.AttachDevice(d1)
	if err != nil {
		t.Fatalf("AttachDevice: %v", err)
	}
	d2 := &fakeDevice{axes: []float32{0.4}, active: true}
	n2, err := e.AttachDevice(d2)
	if err != nil {
		t.Fatalf("AttachDevice: %v", err)
	}
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "steer", Source: n1 + ":axis/0", Scale: 2},
		{Value: "steer", Source: n2 + ":axis/0"},
		{Value: "throttle", Source: n1 + ":button/0", Scale: -1},
	}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	e.Update()
	// The scaled contribution (0.25 * 2 = 0.5) beats the
	// larger raw one (0.4): aggregation compares the
	// scaled magnitudes.
	if got := e.Values().Float("steer"); got != 0.5 {
		t.Errorf("steer: got %v, want 0.5", got)
	}
	// A bool source scaled by -1 feeds the negative side
	// of a float value (its ramp swings 0..-1).
	if got := e.Values().Float("throttle"); got != -1 {
		t.Errorf("throttle: got %v, want -1", got)
	}
}

func TestAggregationSkipsInactiveDevices(t *testing.T) {
	e := testEngine()
	d := &fakeDevice{axes: []float32{0.5}, buttons: []bool{true}}
	name, err := e.AttachDevice(d)
	if err != nil {
		t.Fatalf("AttachDevice: %v", err)
	}
	if err := e.SetMapping(Mapping{Bindings: []Binding{
		{Value: "steer", Source: name + ":axis/0"},
		{Value: "fire", Source: name + ":button/0"},
	}}); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	// Inactive: the device contributes nothing, however
	// its controls are positioned.
	e.Update()
	if got := e.Values().Float("steer"); got != 0 {
		t.Errorf("steer while inactive: got %v, want 0", got)
	}
	if e.Values().Bool("fire") {
		t.Error("fire while inactive: got true, want false")
	}
	// Active: the same state resolves normally.
	d.active = true
	e.Update()
	if got := e.Values().Float("steer"); got != 0.5 {
		t.Errorf("steer while active: got %v, want 0.5", got)
	}
	if !e.Values().Bool("fire") {
		t.Error("fire while active: got false, want true")
	}
	// Inactive again: participation ends at once.
	d.active = false
	e.Update()
	if got := e.Values().Float("steer"); got != 0 {
		t.Errorf("steer after going inactive: got %v, want 0", got)
	}
}

func TestEngineActive(t *testing.T) {
	e := testEngine()
	if e.Active("keyboard") {
		t.Fatal("keyboard active with no tracker attached")
	}
	kb := keyboard.NewTracker()
	e.AttachKeyboardTracker(kb)
	if e.Active("keyboard") {
		t.Fatal("keyboard active before any input")
	}
	kb.Set(keyboard.KeyA, true)
	if !e.Active("keyboard") {
		t.Fatal("keyboard inactive after a key press")
	}
	dev := &fakeDevice{active: true}
	name, err := e.AttachDevice(dev)
	if err != nil {
		t.Fatalf("AttachDevice: %v", err)
	}
	if !e.Active(name) {
		t.Fatal("device inactive while its Active reports true")
	}
	dev.active = false
	if e.Active(name) {
		t.Fatal("device active while its Active reports false")
	}
	if e.Active("no.such") {
		t.Fatal("unknown source active")
	}
	e.DetachDevice(name)
	if e.Active(name) {
		t.Fatal("detached device active")
	}
}
