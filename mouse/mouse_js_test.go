//go:build js

package mouse

import "testing"

func TestWebButtonMapping(t *testing.T) {
	cases := map[int]Button{0: Left, 1: Middle, 2: Right, 3: Back, 4: Forward}
	for index, want := range cases {
		got, ok := webButton(index)
		if !ok || got != want {
			t.Errorf("button %d: got %v, %v; want %v", index, got, ok, want)
		}
	}
	if _, ok := webButton(7); ok {
		t.Error("unknown button index reported mapped")
	}
}
