//go:build js

package mouse

import "syscall/js"

// Web source: mousemove / mousedown / mouseup / wheel
// listeners on the window. The absolute position is the
// event's client position. Relative movement comes from
// movementX/Y while pointer-locked, and from position
// differences otherwise. Buttons are cleared on blur so
// they do not stick when the page loses focus mid-press.

// Attach registers the mouse listeners and feeds the
// tracker. The returned detach function removes them and
// clears the tracker.
func Attach(t *Tracker) (detach func(), err error) {
	win := js.Global()
	doc := win.Get("document")
	var funcs []js.Func
	var events []string

	listen := func(event string, handler func(e js.Value)) {
		fn := js.FuncOf(func(this js.Value, args []js.Value) any {
			if len(args) > 0 {
				handler(args[0])
			}
			return nil
		})
		funcs = append(funcs, fn)
		events = append(events, event)
		win.Call("addEventListener", event, fn)
	}

	var lastX, lastY float64
	haveLast := false
	listen("mousemove", func(e js.Value) {
		x := e.Get("clientX").Float()
		y := e.Get("clientY").Float()
		t.SetPosition(x, y)
		locked := !doc.Get("pointerLockElement").IsNull() &&
			!doc.Get("pointerLockElement").IsUndefined()
		if locked {
			t.AddDelta(e.Get("movementX").Float(), e.Get("movementY").Float())
		} else if haveLast {
			t.AddDelta(x-lastX, y-lastY)
		}
		lastX, lastY = x, y
		haveLast = true
	})

	onButton := func(down bool) func(e js.Value) {
		return func(e js.Value) {
			if b, ok := webButton(e.Get("button").Int()); ok {
				t.SetButton(b, down)
			}
		}
	}
	listen("mousedown", onButton(true))
	listen("mouseup", onButton(false))
	listen("wheel", func(e js.Value) {
		t.AddWheel(e.Get("deltaX").Float(), e.Get("deltaY").Float())
	})
	listen("blur", func(e js.Value) {
		for b := Button(0); b < buttonCount; b++ {
			t.SetButton(b, false)
		}
	})

	return func() {
		for i, fn := range funcs {
			win.Call("removeEventListener", events[i], fn)
			fn.Release()
		}
		t.Reset()
	}, nil
}

// webButton maps a MouseEvent.button index to a Button.
func webButton(index int) (Button, bool) {
	switch index {
	case 0:
		return Left, true
	case 1:
		return Middle, true
	case 2:
		return Right, true
	case 3:
		return Back, true
	case 4:
		return Forward, true
	}
	return 0, false
}
