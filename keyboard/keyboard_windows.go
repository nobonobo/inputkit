//go:build windows

package keyboard

import (
	"time"

	"golang.org/x/sys/windows"
)

// Windows source: a sampler goroutine polls GetAsyncKeyState
// for every mapped virtual key. Polling needs no window or
// message loop, which keeps the package usable from any
// host; the state is global (not per-window), like the raw
// HID route.

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
)

// vkBinding maps a Windows virtual-key code to a Key.
type vkBinding struct {
	vk  int32
	key Key
}

var vkBindings = buildVKBindings()

func buildVKBindings() []vkBinding {
	var out []vkBinding
	// Letters and digits line up with their usage ranges.
	for i := 0; i < 26; i++ {
		out = append(out, vkBinding{int32('A' + i), KeyA + Key(i)})
	}
	for i := 0; i < 10; i++ {
		// VK '0'..'9' map to usages Key1..Key9, Key0.
		out = append(out, vkBinding{int32('0' + i), Key1 + Key((i+9)%10)})
	}
	out = append(out, []vkBinding{
		{0x0d, KeyEnter},     // VK_RETURN
		{0x1b, KeyEscape},    // VK_ESCAPE
		{0x08, KeyBackspace}, // VK_BACK
		{0x09, KeyTab},       // VK_TAB
		{0x20, KeySpace},     // VK_SPACE
		{0xbd, KeyMinus},     // VK_OEM_MINUS
		{0xbb, KeyEqual},     // VK_OEM_PLUS
		{0xdb, KeyLeftBracket},
		{0xdd, KeyRightBracket},
		{0xdc, KeyBackslash},
		{0xba, KeySemicolon},
		{0xde, KeyQuote},
		{0xc0, KeyGrave},
		{0xbc, KeyComma},
		{0xbe, KeyPeriod},
		{0xbf, KeySlash},
		{0x14, KeyCapsLock},
		{0x2c, KeyPrintScreen},
		{0x91, KeyScrollLock},
		{0x13, KeyPause},
		{0x2d, KeyInsert},
		{0x24, KeyHome},
		{0x21, KeyPageUp},
		{0x2e, KeyDelete},
		{0x23, KeyEnd},
		{0x22, KeyPageDown},
		{0x27, KeyRight},
		{0x25, KeyLeft},
		{0x28, KeyDown},
		{0x26, KeyUp},
		{0x90, KeyNumLock},
		{0xa2, KeyLeftControl},
		{0xa0, KeyLeftShift},
		{0xa4, KeyLeftAlt},
		{0x5b, KeyLeftMeta},
		{0xa3, KeyRightControl},
		{0xa1, KeyRightShift},
		{0xa5, KeyRightAlt},
		{0x5c, KeyRightMeta},
		// Generic modifiers fold onto the left ones; the
		// specific left/right codes above win when both are
		// reported, since they are sampled after these.
		{0x10, KeyLeftShift},   // VK_SHIFT
		{0x11, KeyLeftControl}, // VK_CONTROL
		{0x12, KeyLeftAlt},     // VK_MENU
	}...)
	for i := 0; i < 12; i++ {
		out = append(out, vkBinding{int32(0x70 + i), KeyF1 + Key(i)}) // VK_F1..VK_F12
	}
	return out
}

func keyDownVK(vk int32) bool {
	ret, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return ret&0x8000 != 0
}

func sampleKeyboard(t *Tracker) {
	for _, b := range vkBindings {
		t.Set(b.key, keyDownVK(b.vk))
	}
}

// Attach starts a goroutine sampling the keyboard state at
// roughly 120 Hz and feeding the tracker. The returned
// detach function stops the sampler and clears the tracker.
func Attach(t *Tracker) (detach func(), err error) {
	sampleKeyboard(t)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(8 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				sampleKeyboard(t)
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		t.Reset()
	}, nil
}
