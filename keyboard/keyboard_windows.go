//go:build windows

package keyboard

import "errors"

// Windows has no self-contained keyboard source: the
// well-behaved route is Raw Input, where the host's window
// receives the key events and forwards the messages to the
// rawinput package's port, which feeds the tracker. (The
// previous implementation sampled the global key state with
// GetAsyncKeyState; that also picked up keys typed into
// other applications, so it was removed.) The virtual-key
// table below is kept for the rawinput decoder.

// Attach on Windows always fails: feed the tracker through
// the rawinput package instead (Register a port on the
// host window, or RunMessageWindow for a windowless host).
func Attach(t *Tracker) (detach func(), err error) {
	return nil, errors.New("keyboard: on Windows, feed the tracker via the rawinput package")
}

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

var keyByVK = func() map[int32]Key {
	m := make(map[int32]Key, len(vkBindings))
	for _, b := range vkBindings {
		m[b.vk] = b.key
	}
	return m
}()

// KeyForVirtualKey translates a Windows virtual-key code
// (as carried by a raw-input keyboard report) to a Key.
// Generic modifier codes fold onto the left-hand keys;
// callers that can distinguish hands (raw input carries
// the make code and the E0 flag) refine those cases
// themselves.
func KeyForVirtualKey(vk uint16) (Key, bool) {
	key, ok := keyByVK[int32(vk)]
	return key, ok
}
