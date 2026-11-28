// Command enginesample shows the inputkit Engine end
// to end: it defines a small driving-style value set,
// attaches the keyboard, the mouse and any gamepad /
// DIY steering wheel it finds, binds them with a
// Mapping, then resolves and prints the values live
// until Ctrl+C.
//
// The gamepad and the wheel are hot-plugged: a
// reconcile pass attaches whatever has appeared and
// detaches whatever has gone away, so devices plugged
// in after startup come live, and unplugged ones drop
// their values to zero. On Windows the pass is nudged
// by the raw-input device-change event (and backed by
// a once-a-second timer); the gamepad has no event
// mechanism and stays on the timer. Try it: start the
// sample first, plug the gamepad in second.
//
// Keyboard and mouse arrive through the rawinput port:
// on Windows a message-only window feeds the trackers
// (see the rawinput package); on the web, DOM events do.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	"github.com/nobonobo/inputkit"
	"github.com/nobonobo/inputkit/devices/diysteering"
	"github.com/nobonobo/inputkit/gamepad"
	"github.com/nobonobo/inputkit/hid"
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

// Attach names the bindings use. Both are the
// type-derived names AttachDevice returns; the pad's
// is verified (and the mapping rebuilt) on first
// attach, in case the adapter type is ever renamed.
const wheelName = "diysteering.DIYControllerDevice"

var padName = "main.padDevice"

// padDevice adapts a gamepad.Pad to the devices.Device
// interface so the engine can attach it. The library
// ships no adapter: the Pad's lifecycle (Open / Close)
// stays with the app, and Reset here just stops the
// rumble.
type padDevice struct{ pad *gamepad.Pad }

func (d *padDevice) Reset() error { return d.pad.SetRumble(0, 0) }

func (d *padDevice) Axes() []float32 { return d.pad.Axes() }

func (d *padDevice) Buttons() []bool { return d.pad.Buttons() }

func (d *padDevice) ButtonValues() []float32 {
	return d.pad.ButtonValues()
}

func (d *padDevice) SetRumble(axis0, axis1 float32) error {
	return d.pad.SetRumble(axis0, axis1)
}

func (d *padDevice) Active() bool { return d.pad.Active() }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "enginesample:", err)
		os.Exit(1)
	}
}

func run() error {
	engine := inputkit.New(inputkit.Definition{Values: []inputkit.ValueDef{
		{Name: "steer", Type: inputkit.Axis},
		{Name: "throttle", Type: inputkit.Float},
		{Name: "brake", Type: inputkit.Float},
		{Name: "boost", Type: inputkit.Bool},
		{Name: "look", Type: inputkit.Float},
		{Name: "wheel", Type: inputkit.Float},
	}})
	defer engine.Close()
	keys := keyboard.NewTracker()
	engine.AttachKeyboardTracker(keys)
	mse := mouse.NewTracker()
	engine.AttachMouseTracker(mse)
	// HID arrivals and removals nudge the wheel pass
	// through this channel; the handler only records
	// that something changed.
	deviceChanged := make(chan struct{}, 1)
	stopSource, err := attachSources(keys, mse, func(bool, string) {
		select {
		case deviceChanged <- struct{}{}:
		default:
		}
	})
	if err != nil {
		return err
	}
	defer stopSource()

	// The mapping names the pad and the wheel by their
	// attach names from the start; naming a device that
	// is not attached is fine, it reads as zero until
	// the reconcile pass attaches it.
	makeMapping := func() inputkit.Mapping {
		return inputkit.Mapping{Bindings: []inputkit.Binding{
			// A / D steer through the Axis channels;
			// keys ramp instead of stepping.
			{Value: "steer-", Source: "keyboard:key/4",
				Attack: 0.25, Release: 0.15},
			{Value: "steer+", Source: "keyboard:key/7",
				Attack: 0.25, Release: 0.15},
			// W / S are the pedals, also ramped.
			{Value: "throttle", Source: "keyboard:key/26",
				Gamma: 1.5, Attack: 0.5, Release: 0.3},
			{Value: "brake", Source: "keyboard:key/22",
				Attack: 0.2, Release: 0.25},
			// Space or a mouse click boosts.
			{Value: "boost", Source: "keyboard:key/44"},
			{Value: "boost", Source: "mouse:button/0"},
			// Mouse movement steers the look value, raw.
			{Value: "look", Source: "mouse:delta/x"},
			// Gamepad: triggers are the pedals (analog
			// values), A boosts.
			{Value: "throttle", Source: padName + ":value/7"},
			{Value: "brake", Source: padName + ":value/6"},
			{Value: "boost", Source: padName + ":button/0"},
			// The wheel's axis 0, through a small
			// deadzone.
			{Value: "wheel", Source: wheelName + ":axis/0",
				Deadzone: 0.03},
		}}
	}
	if err := engine.SetMapping(makeMapping()); err != nil {
		return err
	}
	// The mapping is plain JSON data; the app persists
	// it. Show what was set.
	data, err := json.MarshalIndent(engine.Mapping(), "", "  ")
	if err != nil {
		return err
	}
	fmt.Printf("mapping:\n%s\n", data)
	fmt.Println("Driving the values. Ctrl+C to quit.")

	// --- Hot-plug reconcile --------------------------------
	// Once a second the pass compares what is plugged
	// in with what is attached and closes the gap.
	var mu sync.Mutex
	var wheelDev *hid.Device
	var pad *gamepad.Pad

	isWheel := func(d *hid.Device) bool {
		return d.VendorID() == 0x2e8a && d.ProductID() == 0x000a
	}
	syncWheel := func() {
		mu.Lock()
		defer mu.Unlock()
		if wheelDev != nil && !wheelDev.Connected() {
			engine.DetachDevice(wheelName)
			wheelDev.Close()
			wheelDev = nil
			fmt.Println("\nsteering wheel detached; its values read zero")
		}
		if wheelDev != nil {
			return
		}
		devs, err := hid.Devices()
		if err != nil {
			return
		}
		for _, d := range devs {
			if !isWheel(d) {
				continue
			}
			name, err := engine.AttachDevice(diysteering.New(d))
			if err != nil {
				fmt.Println("\nenginesample: attach wheel:", err)
				return
			}
			wheelDev = d
			fmt.Printf("\nsteering wheel attached as %q\n", name)
			return
		}
	}
	syncPad := func() {
		mu.Lock()
		defer mu.Unlock()
		if pad != nil && !pad.Connected() {
			engine.DetachDevice(padName)
			pad.Close()
			pad = nil
			fmt.Println("\ngamepad detached; its values read zero")
		}
		if pad != nil {
			return
		}
		infos, err := gamepad.List()
		if err != nil || len(infos) == 0 {
			return
		}
		p, err := gamepad.Open(infos[0].Index)
		if err != nil {
			return
		}
		name, err := engine.AttachDevice(&padDevice{p})
		if err != nil {
			p.Close()
			return
		}
		pad = p
		fmt.Printf("\ngamepad attached as %q\n", name)
		if name != padName {
			// The adapter type was renamed: rebuild
			// the mapping against the real name.
			padName = name
			if err := engine.SetMapping(makeMapping()); err != nil {
				fmt.Println("\nenginesample: remap:", err)
			}
		}
	}

	// Register the wheel once so hid.Devices lists it;
	// the reconcile pass does the attaching.
	_, _ = hid.RequestDevice([]hid.Filter{
		{VendorID: 0x2e8a, ProductID: 0x000a},
	})
	syncWheel()
	syncPad()

	ctx, stop := signal.NotifyContext(context.Background(),
		os.Interrupt)
	defer stop()
	frame := time.NewTicker(50 * time.Millisecond)
	defer frame.Stop()
	reconcile := time.NewTicker(time.Second)
	defer reconcile.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Println()
			mu.Lock()
			if pad != nil {
				pad.Close()
			}
			mu.Unlock()
			return nil
		case <-reconcile.C:
			syncWheel()
			syncPad()
		case <-deviceChanged:
			syncWheel()
		case <-frame.C:
			engine.Update()
			fmt.Printf("\r%s", statusLine(engine.Values()))
		}
	}
}

// statusLine renders one frame of resolved values.
func statusLine(v *inputkit.Values) string {
	steer := v.Axis("steer")
	boost := "off"
	if v.Bool("boost") {
		boost = "ON "
	}
	return fmt.Sprintf(
		"steer [%s] %+0.2f  throttle %.2f  brake %.2f  boost %s  wheel %+0.2f  look %+0.0f   ",
		bar(steer), steer, v.Float("throttle"),
		v.Float("brake"), boost, v.Float("wheel"),
		v.Float("look"))
}

// bar renders a -1..1 value as a 21-cell gauge.
func bar(v float32) string {
	const w = 21
	cells := make([]byte, w)
	for i := range cells {
		cells[i] = '-'
	}
	cells[w/2] = '|'
	pos := int((v + 1) / 2 * (w - 1))
	if pos < 0 {
		pos = 0
	}
	if pos > w-1 {
		pos = w - 1
	}
	cells[pos] = '*'
	return strings.Clone(string(cells))
}
