//go:build windows

package rawinput

import (
	"encoding/binary"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

func keyboardPayload(vk, makeCode, flags uint16) []byte {
	buf := make([]byte, unsafe.Sizeof(rawKeyboard{}))
	kb := (*rawKeyboard)(unsafe.Pointer(&buf[0]))
	kb.VKey = vk
	kb.MakeCode = makeCode
	kb.Flags = flags
	return buf
}

func TestFeedKeyboard(t *testing.T) {
	tracker := keyboard.NewTracker()

	feedKeyboard(tracker, keyboardPayload('R', 0x13, 0))
	if !tracker.Down(keyboard.KeyR) {
		t.Fatal("KeyR not down after a make report")
	}
	feedKeyboard(tracker, keyboardPayload('R', 0x13, riKeyBreak))
	if tracker.Down(keyboard.KeyR) {
		t.Fatal("KeyR still down after a break report")
	}

	// Both shifts report VK_SHIFT; the make code tells
	// them apart (0x2a left, 0x36 right).
	feedKeyboard(tracker, keyboardPayload(0x10, 0x36, 0))
	if !tracker.Down(keyboard.KeyRightShift) || tracker.Down(keyboard.KeyLeftShift) {
		t.Fatal("right shift not distinguished by make code")
	}
	// The right control arrives as VK_CONTROL with E0.
	feedKeyboard(tracker, keyboardPayload(0x11, 0x1d, riKeyE0))
	if !tracker.Down(keyboard.KeyRightControl) || tracker.Down(keyboard.KeyLeftControl) {
		t.Fatal("right control not distinguished by E0")
	}
	// An unmapped VK is ignored, not a panic.
	feedKeyboard(tracker, keyboardPayload(0x3a, 0, 0))
	// A short payload is ignored.
	feedKeyboard(tracker, []byte{1, 2})
}

// TestDispatchRawInput runs complete RAWINPUT buffers
// (header + payload, exactly as GetRawInputData returns
// them) through the port's dispatch, guarding the header
// layout the feed-level tests cannot see.
func TestDispatchRawInput(t *testing.T) {
	keys := keyboard.NewTracker()
	mse := mouse.NewTracker()
	port := &Port{cfg: Config{
		Keyboards: []*keyboard.Tracker{keys},
		Mice:      []*mouse.Tracker{mse},
	}}

	build := func(typ uint32, payload []byte) []byte {
		buf := make([]byte, int(unsafe.Sizeof(rawInputHeader{}))+len(payload))
		hdr := (*rawInputHeader)(unsafe.Pointer(&buf[0]))
		hdr.Type = typ
		hdr.Size = uint32(len(buf))
		copy(buf[unsafe.Sizeof(rawInputHeader{}):], payload)
		return buf
	}

	port.dispatchRawInput(build(rimTypeKeyboard, keyboardPayload('R', 0x13, 0)))
	if !keys.Down(keyboard.KeyR) {
		t.Fatal("KeyR not down after dispatching a keyboard report")
	}
	port.dispatchRawInput(build(rimTypeKeyboard, keyboardPayload('R', 0x13, riKeyBreak)))
	if keys.Down(keyboard.KeyR) {
		t.Fatal("KeyR still down after dispatching a break report")
	}

	port.dispatchRawInput(build(rimTypeMouse, mousePayload(rawMouse{ButtonFlags: mouseLeftDown, LastX: 3, LastY: 4})))
	if !mse.Down(mouse.Left) {
		t.Fatal("left button not down after dispatching a mouse report")
	}
	if dx, dy := mse.Delta(); dx != 3 || dy != 4 {
		t.Fatalf("mouse delta = %v, %v; want 3, 4", dx, dy)
	}

	// An HID-type report is ignored, not a panic.
	port.dispatchRawInput(build(2, []byte{1, 2, 3}))
	// A truncated buffer is ignored.
	port.dispatchRawInput([]byte{1, 2})
}

func mousePayload(m rawMouse) []byte {
	buf := make([]byte, unsafe.Sizeof(rawMouse{}))
	*(*rawMouse)(unsafe.Pointer(&buf[0])) = m
	return buf
}

func TestFeedMouse(t *testing.T) {
	tracker := mouse.NewTracker()
	feeder := &mouseFeeder{}

	feeder.feed(tracker, mousePayload(rawMouse{LastX: 5, LastY: -3}))
	if dx, dy := tracker.Delta(); dx != 5 || dy != -3 {
		t.Fatalf("delta = %v, %v; want 5, -3", dx, dy)
	}
	if x, y := tracker.Position(); x != 5 || y != -3 {
		t.Fatalf("position = %v, %v; want 5, -3", x, y)
	}

	feeder.feed(tracker, mousePayload(rawMouse{ButtonFlags: mouseLeftDown}))
	if !tracker.Down(mouse.Left) {
		t.Fatal("left button not down")
	}
	feeder.feed(tracker, mousePayload(rawMouse{ButtonFlags: mouseLeftUp}))
	if tracker.Down(mouse.Left) {
		t.Fatal("left button still down")
	}

	// One wheel notch up is +1; the raw delta is signed
	// and carried in ButtonData.
	notch := int16(120)
	feeder.feed(tracker, mousePayload(rawMouse{ButtonFlags: mouseWheel, ButtonData: uint16(notch)}))
	if _, wy := tracker.Wheel(); wy != 1 {
		t.Fatalf("wheel y = %v; want 1", wy)
	}
	twoNotchesDown := int16(-240)
	feeder.feed(tracker, mousePayload(rawMouse{ButtonFlags: mouseWheel, ButtonData: uint16(twoNotchesDown)}))
	if _, wy := tracker.Wheel(); wy != -2 {
		t.Fatalf("wheel y = %v; want -2", wy)
	}

	// Absolute reports set the position directly and the
	// delta is the move from the previous one.
	feeder.feed(tracker, mousePayload(rawMouse{Flags: mouseMoveAbsolute, LastX: 1000, LastY: 2000}))
	if x, y := tracker.Position(); x != 1000 || y != 2000 {
		t.Fatalf("absolute position = %v, %v; want 1000, 2000", x, y)
	}
	if dx, dy := tracker.Delta(); dx != 995 || dy != 2003 {
		t.Fatalf("absolute delta = %v, %v; want 995, 2003", dx, dy)
	}
}

func TestParseDeviceInterfaceName(t *testing.T) {
	const path = `\\?\HID#VID_2E8A&PID_000A&MI_02#8&1234#{884b96c3-56ef-11d1-bc8c-00a0c91405dd}`
	name, err := windows.UTF16FromString(path)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 28+2*len(name))
	binary.LittleEndian.PutUint32(buf[0:], uint32(len(buf)))
	binary.LittleEndian.PutUint32(buf[4:], dbtDevTypDeviceInterface)
	for i, c := range name {
		binary.LittleEndian.PutUint16(buf[28+i*2:], c)
	}
	got, ok := parseDeviceInterfaceName(buf)
	if !ok || got != path {
		t.Fatalf("got %q, %v; want %q, true", got, ok, path)
	}

	// A non-interface broadcast (e.g. a volume) is rejected.
	binary.LittleEndian.PutUint32(buf[4:], 0x00000002) // DBT_DEVTYP_VOLUME
	if _, ok := parseDeviceInterfaceName(buf); ok {
		t.Fatal("volume broadcast accepted as a device interface")
	}
	// Truncated data is rejected.
	if _, ok := parseDeviceInterfaceName(buf[:16]); ok {
		t.Fatal("truncated broadcast accepted")
	}
}
