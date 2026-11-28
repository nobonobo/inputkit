//go:build windows

package keyboard

import "testing"

func TestVKBindings(t *testing.T) {
	byVK := map[int32]Key{}
	for _, b := range vkBindings {
		byVK[b.vk] = b.key
	}
	cases := map[int32]Key{
		'A':  KeyA,
		'Z':  KeyZ,
		'1':  Key1,
		'9':  Key9,
		'0':  Key0,
		0x20: KeySpace,
		0x0d: KeyEnter,
		0x26: KeyUp,
		0x70: KeyF1,
		0x7b: KeyF12,
	}
	for vk, want := range cases {
		if got := byVK[vk]; got != want {
			t.Errorf("VK %#x: got key %#x, want %#x", vk, got, want)
		}
	}
}

func TestKeyForVirtualKey(t *testing.T) {
	if key, ok := KeyForVirtualKey('R'); !ok || key != KeyR {
		t.Errorf("VK R: got %v, %v; want KeyR, true", key, ok)
	}
	if _, ok := KeyForVirtualKey(0x3a); ok { // VK_F1 is 0x70; 0x3a is unassigned
		t.Error("unassigned VK reported a key")
	}
	// Generic modifiers fold onto the left-hand keys.
	if key, ok := KeyForVirtualKey(0x10); !ok || key != KeyLeftShift {
		t.Errorf("VK_SHIFT: got %v, %v; want KeyLeftShift, true", key, ok)
	}
}

func TestAttachFailsOnWindows(t *testing.T) {
	// Windows has no self-contained source anymore; the
	// tracker is fed by the rawinput port.
	if _, err := Attach(NewTracker()); err == nil {
		t.Fatal("Attach succeeded on Windows; want an error pointing at rawinput")
	}
}
