//go:build js

package keyboard

import "syscall/js"

// Web source: keydown / keyup listeners on the window.
// KeyboardEvent.code (the physical key position, layout
// independent) is translated to a Key usage ID. The tracker
// is cleared on blur so keys do not stick when the page
// loses focus mid-press. preventDefault is left to the app.

var codeBindings = buildCodeBindings()

func buildCodeBindings() map[string]Key {
	out := map[string]Key{}
	for i := 0; i < 26; i++ {
		out["Key"+string(rune('A'+i))] = KeyA + Key(i)
	}
	digits := []Key{Key1, Key2, Key3, Key4, Key5, Key6, Key7, Key8, Key9, Key0}
	for i, key := range digits {
		out["Digit"+string(rune('0'+(i+1)%10))] = key
	}
	for name, key := range map[string]Key{
		"Enter": KeyEnter, "Escape": KeyEscape,
		"Backspace": KeyBackspace, "Tab": KeyTab, "Space": KeySpace,
		"Minus": KeyMinus, "Equal": KeyEqual,
		"BracketLeft": KeyLeftBracket, "BracketRight": KeyRightBracket,
		"Backslash": KeyBackslash, "Semicolon": KeySemicolon,
		"Quote": KeyQuote, "Backquote": KeyGrave,
		"Comma": KeyComma, "Period": KeyPeriod, "Slash": KeySlash,
		"CapsLock":    KeyCapsLock,
		"PrintScreen": KeyPrintScreen, "ScrollLock": KeyScrollLock,
		"Pause": KeyPause, "Insert": KeyInsert, "Home": KeyHome,
		"PageUp": KeyPageUp, "Delete": KeyDelete, "End": KeyEnd,
		"PageDown":   KeyPageDown,
		"ArrowRight": KeyRight, "ArrowLeft": KeyLeft,
		"ArrowDown": KeyDown, "ArrowUp": KeyUp,
		"NumLock":     KeyNumLock,
		"ControlLeft": KeyLeftControl, "ShiftLeft": KeyLeftShift,
		"AltLeft": KeyLeftAlt, "MetaLeft": KeyLeftMeta,
		"ControlRight": KeyRightControl, "ShiftRight": KeyRightShift,
		"AltRight": KeyRightAlt, "MetaRight": KeyRightMeta,
	} {
		out[name] = key
	}
	// F1..F12.
	for i := 1; i <= 12; i++ {
		out[fKeyName(i)] = KeyF1 + Key(i-1)
	}
	return out
}

func fKeyName(i int) string {
	if i < 10 {
		return "F" + string(rune('0'+i))
	}
	return "F1" + string(rune('0'+i-10))
}

// CodeToKey translates a KeyboardEvent.code value into a
// Key usage ID. The second return value is false for codes
// the package does not map.
func CodeToKey(code string) (Key, bool) {
	key, ok := codeBindings[code]
	return key, ok
}

// Attach registers the keyboard listeners and feeds the
// tracker. The returned detach function removes them and
// clears the tracker.
func Attach(t *Tracker) (detach func(), err error) {
	win := js.Global()
	var funcs []js.Func

	listen := func(event string, handler func(e js.Value)) {
		fn := js.FuncOf(func(this js.Value, args []js.Value) any {
			if len(args) > 0 {
				handler(args[0])
			}
			return nil
		})
		funcs = append(funcs, fn)
		win.Call("addEventListener", event, fn)
	}

	onKey := func(down bool) func(e js.Value) {
		return func(e js.Value) {
			if key, ok := CodeToKey(e.Get("code").String()); ok {
				t.Set(key, down)
			}
		}
	}
	listen("keydown", onKey(true))
	listen("keyup", onKey(false))
	listen("blur", func(e js.Value) { t.Reset() })

	return func() {
		events := []string{"keydown", "keyup", "blur"}
		for i, fn := range funcs {
			win.Call("removeEventListener", events[i], fn)
			fn.Release()
		}
		t.Reset()
	}, nil
}
