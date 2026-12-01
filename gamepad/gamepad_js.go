package gamepad

import (
	"sync"
	"syscall/js"
	"time"
)

// findGamepad returns the Gamepad object with the
// given API index, or an invalid Value.
func findGamepad(index int) js.Value {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		return js.Null()
	}
	if !nav.Get("getGamepads").Truthy() {
		return js.Null()
	}
	list := nav.Call("getGamepads")
	for i := 0; i < list.Length(); i++ {
		gp := list.Index(i)
		if gp.Truthy() && gp.Get("index").Int() == index {
			return gp
		}
	}
	return js.Null()
}

// List returns the pads the browser currently exposes.
// Pads appear only after the user has interacted with
// them (a button press) at least once.
func List() ([]Info, error) {
	nav := js.Global().Get("navigator")
	if !nav.Truthy() || !nav.Get("getGamepads").Truthy() {
		return nil, nil
	}
	list := nav.Call("getGamepads")
	var infos []Info
	for i := 0; i < list.Length(); i++ {
		gp := list.Index(i)
		if gp.Truthy() {
			infos = append(infos, Info{
				Index:   gp.Get("index").Int(),
				ID:      gp.Get("id").String(),
				Mapping: gp.Get("mapping").String(),
			})
		}
	}
	return infos, nil
}

// Open starts polling the pad with the given Gamepad
// API index.
func Open(index int) (*Pad, error) {
	gp := findGamepad(index)
	if !gp.Truthy() {
		return nil, ErrNotConnected
	}
	p := newPad(index, gp.Get("id").String())
	b := &jsBackend{index: index}
	p.rumbleFn = b.setRumble
	done := make(chan struct{})
	p.closeFn = func() { close(done) }
	go b.poll(p, done)
	return p, nil
}

// jsBackend holds the web-only rumble bookkeeping: a
// playEffect lasts a bounded time, so a running effect
// is re-issued periodically while it is nonzero.
type jsBackend struct {
	index int

	mu           sync.Mutex
	strong, weak float32
	refreshIn    int
}

func (b *jsBackend) poll(p *Pad, done chan struct{}) {
	ticker := time.NewTicker(8 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			b.refresh(p)
		}
	}
}

func (b *jsBackend) refresh(p *Pad) {
	gp := findGamepad(b.index)
	if !gp.Truthy() || !gp.Get("connected").Bool() {
		p.setState(false, nil, nil, nil)
		return
	}
	axes := make([]float32, axisCount)
	jsAxes := gp.Get("axes")
	for i := 0; i < axisCount && i < jsAxes.Length(); i++ {
		axes[i] = float32(jsAxes.Index(i).Float())
	}
	buttons := make([]bool, buttonCount)
	values := make([]float32, buttonCount)
	jsButtons := gp.Get("buttons")
	for i := 0; i < buttonCount && i < jsButtons.Length(); i++ {
		btn := jsButtons.Index(i)
		buttons[i] = btn.Get("pressed").Bool()
		values[i] = float32(btn.Get("value").Float())
	}
	p.setState(true, axes, buttons, values)

	b.mu.Lock()
	due := false
	if b.strong > 0 || b.weak > 0 {
		b.refreshIn--
		if b.refreshIn <= 0 {
			b.refreshIn = 60 // about every 500ms
			due = true
		}
	}
	strong, weak := b.strong, b.weak
	b.mu.Unlock()
	if due {
		_ = playRumble(b.index, strong, weak)
	}
}

func (b *jsBackend) setRumble(strong, weak float32) error {
	b.mu.Lock()
	b.strong, b.weak = strong, weak
	b.refreshIn = 0
	b.mu.Unlock()
	return playRumble(b.index, strong, weak)
}

// playRumble issues one dual-rumble effect of 1s; the
// poll loop re-issues it while the effect is nonzero,
// and a zero effect replaces (stops) the running one.
func playRumble(index int, strong, weak float32) error {
	gp := findGamepad(index)
	if !gp.Truthy() {
		return ErrNotConnected
	}
	actuator := gp.Get("vibrationActuator")
	if !actuator.Truthy() {
		return ErrNoRumble
	}
	params := map[string]interface{}{
		"duration":        1000,
		"strongMagnitude": float64(strong),
		"weakMagnitude":   float64(weak),
	}
	actuator.Call("playEffect", "dual-rumble", params)
	return nil
}
