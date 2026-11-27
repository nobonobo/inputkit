//go:build windows

package keyboard

import (
	"testing"
	"time"
)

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

func TestAttachSmoke(t *testing.T) {
	tracker := NewTracker()
	detach, err := Attach(tracker)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	detach()
	if tracker.Down(KeyA) {
		t.Fatal("KeyA down after detach (tracker should be cleared)")
	}
}
