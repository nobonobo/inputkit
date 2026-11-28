// Package keyboard tracks keyboard state for the inputkit
// engine's event route. Keyboards cannot be opened as HID
// devices on the target platforms (the OS / browser claims
// them), so their input arrives as events or sampled state
// instead of HID reports; this package is the aggregation
// point for that route.
//
// Keys are identified by their USB HID usage ID (Keyboard /
// Keypad usage page 0x07), the same numbering the HID side
// of inputkit uses, so a key means the same thing on every
// platform. Platform files translate their native codes
// (Windows virtual keys, web KeyboardEvent.code) into Key
// values and feed a Tracker, either through Attach (a
// platform source) or by calling Tracker.Set directly from
// an engine's event adapter.
package keyboard

import (
	"errors"
	"sync"
	"time"

	"github.com/nobonobo/inputkit/internal/activity"
)

// ErrUnsupported is returned by Attach on platforms that
// have no implementation yet.
var ErrUnsupported = errors.New("keyboard: not supported on this platform")

// Key identifies a key by its USB HID usage ID (page 0x07).
type Key uint16

// Key usage IDs, following the HID Usage Tables.
const (
	KeyNone Key = 0x00

	KeyA Key = 0x04
	KeyB Key = 0x05
	KeyC Key = 0x06
	KeyD Key = 0x07
	KeyE Key = 0x08
	KeyF Key = 0x09
	KeyG Key = 0x0a
	KeyH Key = 0x0b
	KeyI Key = 0x0c
	KeyJ Key = 0x0d
	KeyK Key = 0x0e
	KeyL Key = 0x0f
	KeyM Key = 0x10
	KeyN Key = 0x11
	KeyO Key = 0x12
	KeyP Key = 0x13
	KeyQ Key = 0x14
	KeyR Key = 0x15
	KeyS Key = 0x16
	KeyT Key = 0x17
	KeyU Key = 0x18
	KeyV Key = 0x19
	KeyW Key = 0x1a
	KeyX Key = 0x1b
	KeyY Key = 0x1c
	KeyZ Key = 0x1d

	Key1 Key = 0x1e
	Key2 Key = 0x1f
	Key3 Key = 0x20
	Key4 Key = 0x21
	Key5 Key = 0x22
	Key6 Key = 0x23
	Key7 Key = 0x24
	Key8 Key = 0x25
	Key9 Key = 0x26
	Key0 Key = 0x27

	KeyEnter        Key = 0x28
	KeyEscape       Key = 0x29
	KeyBackspace    Key = 0x2a
	KeyTab          Key = 0x2b
	KeySpace        Key = 0x2c
	KeyMinus        Key = 0x2d
	KeyEqual        Key = 0x2e
	KeyLeftBracket  Key = 0x2f
	KeyRightBracket Key = 0x30
	KeyBackslash    Key = 0x31
	KeySemicolon    Key = 0x33
	KeyQuote        Key = 0x34
	KeyGrave        Key = 0x35
	KeyComma        Key = 0x36
	KeyPeriod       Key = 0x37
	KeySlash        Key = 0x38
	KeyCapsLock     Key = 0x39

	KeyF1  Key = 0x3a
	KeyF2  Key = 0x3b
	KeyF3  Key = 0x3c
	KeyF4  Key = 0x3d
	KeyF5  Key = 0x3e
	KeyF6  Key = 0x3f
	KeyF7  Key = 0x40
	KeyF8  Key = 0x41
	KeyF9  Key = 0x42
	KeyF10 Key = 0x43
	KeyF11 Key = 0x44
	KeyF12 Key = 0x45

	KeyPrintScreen Key = 0x46
	KeyScrollLock  Key = 0x47
	KeyPause       Key = 0x48
	KeyInsert      Key = 0x49
	KeyHome        Key = 0x4a
	KeyPageUp      Key = 0x4b
	KeyDelete      Key = 0x4c
	KeyEnd         Key = 0x4d
	KeyPageDown    Key = 0x4e
	KeyRight       Key = 0x4f
	KeyLeft        Key = 0x50
	KeyDown        Key = 0x51
	KeyUp          Key = 0x52
	KeyNumLock     Key = 0x53

	KeyLeftControl  Key = 0xe0
	KeyLeftShift    Key = 0xe1
	KeyLeftAlt      Key = 0xe2
	KeyLeftMeta     Key = 0xe3
	KeyRightControl Key = 0xe4
	KeyRightShift   Key = 0xe5
	KeyRightAlt     Key = 0xe6
	KeyRightMeta    Key = 0xe7
)

// Tracker holds the current pressed state of every key. It
// is fed by a platform source (see Attach) or by an engine
// adapter calling Set, and read by the aggregation layer.
// Safe for concurrent use.
type Tracker struct {
	mu        sync.Mutex
	down      [256]bool
	suspended bool
	act       activity.Tracker
}

// NewTracker returns an empty tracker (all keys up).
func NewTracker() *Tracker {
	return &Tracker{}
}

// Down reports whether the key is currently pressed.
// While the tracker is suspended (see SetSuspended) every
// key reports released.
func (t *Tracker) Down(key Key) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.suspended || key > 0xff {
		return false
	}
	return t.down[key]
}

// Set records a key's pressed state. Platform sources and
// engine adapters feed the tracker through here. A state
// change — and a press, including an auto-repeat press of
// an already-down key — counts as input for Active.
func (t *Tracker) Set(key Key, down bool) {
	t.mu.Lock()
	if key > 0xff {
		t.mu.Unlock()
		return
	}
	changed := t.down[key] != down
	t.down[key] = down
	t.mu.Unlock()
	if changed || down {
		t.act.Mark()
	}
}

// Active reports whether the user has operated the
// keyboard within the last few seconds (see the activity
// window in the internal activity package): a key event
// arrived in the window, or a key is still held down —
// holding a key counts as continuing operation. Before
// any input it reads false. This is the standard Active
// method every inputkit source carries; see the devices
// package for the shared contract.
func (t *Tracker) Active() bool {
	if t.act.Active(time.Now()) {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.suspended {
		return false
	}
	for _, down := range t.down {
		if down {
			return true
		}
	}
	return false
}

// Reset clears every key. Sources call it when their input
// stream is interrupted (window blur, detach), so keys do
// not stick down. The activity record is cleared too: the
// stream ending is not user input.
func (t *Tracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.down = [256]bool{}
	t.act.Reset()
}

// SetSuspended gates the tracker on the application's
// window focus. While suspended, Down reports every key as
// released, no matter what a source feeds in: the Windows
// source samples the global key state, so without the gate,
// typing into another window (a chat, an editor) drives the
// application. Suspending also clears the latched state, so
// a key held across the focus loss does not stick. Sources
// keep feeding the tracker either way, so on resume the
// state again reflects the physical keys.
func (t *Tracker) SetSuspended(suspended bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.suspended = suspended
	if suspended {
		t.down = [256]bool{}
		t.act.Reset()
	}
}

// Suspended reports whether the tracker is gated by
// SetSuspended.
func (t *Tracker) Suspended() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.suspended
}
