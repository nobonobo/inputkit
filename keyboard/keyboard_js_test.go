//go:build js

package keyboard

import "testing"

func TestCodeBindings(t *testing.T) {
	cases := map[string]Key{
		"KeyA": KeyA, "KeyZ": KeyZ,
		"Digit1": Key1, "Digit9": Key9, "Digit0": Key0,
		"Space": KeySpace, "Enter": KeyEnter,
		"ArrowUp": KeyUp, "ShiftLeft": KeyLeftShift,
		"F1": KeyF1, "F12": KeyF12,
	}
	for code, want := range cases {
		got, ok := CodeToKey(code)
		if !ok || got != want {
			t.Errorf("code %q: got %#x, %v; want %#x", code, got, ok, want)
		}
	}
	if _, ok := CodeToKey("NoSuchCode"); ok {
		t.Error("unknown code reported mapped")
	}
}
