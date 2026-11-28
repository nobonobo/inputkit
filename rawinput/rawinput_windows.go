//go:build windows

package rawinput

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	hidDLL            = windows.NewLazySystemDLL("hid.dll")
	procRegRawInput   = user32.NewProc("RegisterRawInputDevices")
	procGetRawInput   = user32.NewProc("GetRawInputData")
	procRegDevNotify  = user32.NewProc("RegisterDeviceNotificationW")
	procUnregDevNotif = user32.NewProc("UnregisterDeviceNotification")
	procHidDGetGuid   = hidDLL.NewProc("HidD_GetHidGuid")
)

const (
	wmInput        = 0x00FF
	wmDeviceChange = 0x0219

	dbtDeviceArrival         = 0x8000
	dbtDeviceRemoveComplete  = 0x8004
	dbtDevTypDeviceInterface = 0x00000005

	rimTypeMouse    = 0
	rimTypeKeyboard = 1

	ridInput       = 0x10000003
	ridevRemove    = 0x00000001
	ridevDevNotify = 0x00002000

	riKeyBreak = 0x01
	riKeyE0    = 0x02

	mouseMoveAbsolute = 0x01

	mouseLeftDown   = 0x0001
	mouseLeftUp     = 0x0002
	mouseRightDown  = 0x0004
	mouseRightUp    = 0x0008
	mouseMiddleDown = 0x0010
	mouseMiddleUp   = 0x0020
	mouseX1Down     = 0x0040
	mouseX1Up       = 0x0080
	mouseX2Down     = 0x0100
	mouseX2Up       = 0x0200
	mouseWheel      = 0x0400
	mouseHWheel     = 0x0800

	wheelDelta = 120 // WHEEL_DELTA: one notch
)

// Port is the message-forwarding entry point created by
// Register. The host forwards its window's messages to
// HandleMessage; the port decodes the raw-input ones into
// the configured trackers and reports HID device changes.
//
// HandleMessage must be called from the window's own
// thread (the one running its message loop), which is
// where window procedures run by construction.
type Port struct {
	cfg  Config
	hwnd uintptr

	registered []rawInputDevice
	notify     uintptr

	buf   []uint64 // raw-input read buffer, message thread only
	mouse mouseFeeder
}

// rawInputDevice mirrors RAWINPUTDEVICE.
type rawInputDevice struct {
	UsagePage uint16
	Usage     uint16
	Flags     uint32
	Target    uintptr
}

// Register registers Raw Input (keyboard and mouse, with
// device notifications) and — when the config asks for
// device changes — HID device-interface notifications
// against the host's window, and returns the Port the host
// forwards messages to. Registrations are made without
// RIDEV_INPUTSINK: Windows delivers input only while the
// window is in the foreground, which is exactly the
// well-behaved scoping this package exists for.
//
// Call Close when the window goes away.
func Register(hwnd uintptr, cfg Config) (*Port, error) {
	if hwnd == 0 {
		return nil, errors.New("rawinput: window handle is 0")
	}
	if len(cfg.Keyboards) == 0 && len(cfg.Mice) == 0 && cfg.OnDeviceChange == nil {
		return nil, errors.New("rawinput: Config feeds nothing")
	}
	p := &Port{cfg: cfg, hwnd: hwnd}

	var devs []rawInputDevice
	if len(cfg.Keyboards) > 0 {
		devs = append(devs, rawInputDevice{UsagePage: 0x01, Usage: 0x06, Flags: ridevDevNotify, Target: hwnd})
	}
	if len(cfg.Mice) > 0 {
		devs = append(devs, rawInputDevice{UsagePage: 0x01, Usage: 0x02, Flags: ridevDevNotify, Target: hwnd})
	}
	if len(devs) > 0 {
		ret, _, err := procRegRawInput.Call(
			uintptr(unsafe.Pointer(&devs[0])), uintptr(len(devs)),
			unsafe.Sizeof(rawInputDevice{}))
		if ret == 0 {
			return nil, fmt.Errorf("rawinput: RegisterRawInputDevices: %w", err)
		}
		p.registered = devs
	}

	if cfg.OnDeviceChange != nil {
		var guid windows.GUID
		procHidDGetGuid.Call(uintptr(unsafe.Pointer(&guid)))
		filter := devBroadcastDeviceInterface{
			Size:       uint32(unsafe.Sizeof(devBroadcastDeviceInterface{})),
			DeviceType: dbtDevTypDeviceInterface,
			ClassGUID:  guid,
		}
		h, _, err := procRegDevNotify.Call(hwnd, uintptr(unsafe.Pointer(&filter)), 0)
		if h == 0 {
			_ = p.Close()
			return nil, fmt.Errorf("rawinput: RegisterDeviceNotification: %w", err)
		}
		p.notify = h
	}
	return p, nil
}

// Close removes the registrations made by Register and
// clears the fed trackers.
func (p *Port) Close() error {
	if p.notify != 0 {
		procUnregDevNotif.Call(p.notify)
		p.notify = 0
	}
	if len(p.registered) > 0 {
		remove := make([]rawInputDevice, len(p.registered))
		for i, d := range p.registered {
			remove[i] = rawInputDevice{UsagePage: d.UsagePage, Usage: d.Usage, Flags: ridevRemove}
		}
		procRegRawInput.Call(
			uintptr(unsafe.Pointer(&remove[0])), uintptr(len(remove)),
			unsafe.Sizeof(rawInputDevice{}))
		p.registered = nil
	}
	for _, t := range p.cfg.Keyboards {
		t.Reset()
	}
	for _, t := range p.cfg.Mice {
		t.Reset()
	}
	return nil
}

// HandleMessage decodes one window message. It returns
// true when the message was raw input consumed by the
// port. Device-change messages are reported to the
// config's handler but return false, so the host's own
// handling of them still runs.
func (p *Port) HandleMessage(msg uint32, wParam, lParam uintptr) bool {
	switch msg {
	case wmInput:
		if data, ok := p.readRawInput(lParam); ok {
			p.dispatchRawInput(data)
		}
		return true
	case wmDeviceChange:
		if p.cfg.OnDeviceChange != nil &&
			(wParam == dbtDeviceArrival || wParam == dbtDeviceRemoveComplete) {
			if name, ok := deviceInterfaceName(lParam); ok {
				p.cfg.OnDeviceChange(wParam == dbtDeviceArrival, name)
			}
		}
	}
	return false
}

// rawInputHeader mirrors RAWINPUTHEADER (24 bytes on
// 64-bit Windows): the two DWORDs lead, then the device
// handle and the WPARAM. (An earlier revision had the
// handle first, which made dispatch read the type out of
// the handle's low half and drop every report.)
type rawInputHeader struct {
	Type   uint32
	Size   uint32
	Device uintptr
	WParam uintptr
}

func (p *Port) readRawInput(lParam uintptr) ([]byte, bool) {
	var size uint32
	ret, _, _ := procGetRawInput.Call(lParam, ridInput, 0,
		uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(rawInputHeader{}))
	if ret == ^uintptr(0) || size == 0 {
		return nil, false
	}
	if uint32(len(p.buf))*8 < size {
		p.buf = make([]uint64, (size+7)/8)
	}
	data := unsafe.Slice((*byte)(unsafe.Pointer(&p.buf[0])), size)
	ret, _, _ = procGetRawInput.Call(lParam, ridInput,
		uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&size)),
		unsafe.Sizeof(rawInputHeader{}))
	if ret == ^uintptr(0) {
		return nil, false
	}
	return data[:size], true
}

func (p *Port) dispatchRawInput(data []byte) {
	if len(data) < int(unsafe.Sizeof(rawInputHeader{})) {
		return
	}
	header := (*rawInputHeader)(unsafe.Pointer(&data[0]))
	payload := data[unsafe.Sizeof(rawInputHeader{}):]
	switch header.Type {
	case rimTypeKeyboard:
		for _, t := range p.cfg.Keyboards {
			feedKeyboard(t, payload)
		}
	case rimTypeMouse:
		for _, t := range p.cfg.Mice {
			p.mouse.feed(t, payload)
		}
	}
	// RIM_TYPEHID is not decoded: the hid package reads
	// those devices itself.
}

// rawKeyboard mirrors RAWINPUTKEYBOARD.
type rawKeyboard struct {
	MakeCode uint16
	Flags    uint16
	Reserved uint16
	VKey     uint16
	Message  uint32
	Extra    uint32
}

func feedKeyboard(t *keyboard.Tracker, payload []byte) {
	if t == nil || len(payload) < int(unsafe.Sizeof(rawKeyboard{})) {
		return
	}
	kb := (*rawKeyboard)(unsafe.Pointer(&payload[0]))
	key, ok := refineKey(kb.VKey, kb.MakeCode, kb.Flags)
	if !ok {
		return
	}
	t.Set(key, kb.Flags&riKeyBreak == 0)
}

// refineKey translates a raw-input virtual key to a Key,
// using the make code and the E0 flag to tell the hands of
// the generic modifier codes apart (raw input reports
// VK_SHIFT for both shifts, and E0 marks the right-hand
// control and alt).
func refineKey(vk, makeCode, flags uint16) (keyboard.Key, bool) {
	e0 := flags&riKeyE0 != 0
	switch vk {
	case 0x10: // VK_SHIFT
		if makeCode == 0x36 {
			return keyboard.KeyRightShift, true
		}
		return keyboard.KeyLeftShift, true
	case 0x11: // VK_CONTROL
		if e0 {
			return keyboard.KeyRightControl, true
		}
		return keyboard.KeyLeftControl, true
	case 0x12: // VK_MENU
		if e0 {
			return keyboard.KeyRightAlt, true
		}
		return keyboard.KeyLeftAlt, true
	}
	return keyboard.KeyForVirtualKey(vk)
}

// rawMouse mirrors RAWINPUTMOUSE.
type rawMouse struct {
	Flags       uint16
	_           uint16
	ButtonFlags uint16
	ButtonData  uint16
	RawButtons  uint32
	LastX       int32
	LastY       int32
	Extra       uint32
}

// mouseFeeder carries the accumulated position across
// reports: raw input reports relative movement, while the
// tracker also exposes an absolute position.
type mouseFeeder struct {
	x, y float64
	has  bool
}

func (f *mouseFeeder) feed(t *mouse.Tracker, payload []byte) {
	if t == nil || len(payload) < int(unsafe.Sizeof(rawMouse{})) {
		return
	}
	m := (*rawMouse)(unsafe.Pointer(&payload[0]))

	if m.Flags&mouseMoveAbsolute != 0 {
		// Absolute coordinates arrive normalized to
		// 0..65535 over the (virtual) desktop; report
		// them as-is and derive the delta from the
		// previous position.
		nx, ny := float64(m.LastX), float64(m.LastY)
		if f.has {
			t.AddDelta(nx-f.x, ny-f.y)
		}
		f.x, f.y, f.has = nx, ny, true
		t.SetPosition(nx, ny)
	} else {
		dx, dy := float64(m.LastX), float64(m.LastY)
		if dx != 0 || dy != 0 {
			t.AddDelta(dx, dy)
			f.x += dx
			f.y += dy
			f.has = true
			t.SetPosition(f.x, f.y)
		}
	}

	buttons := m.ButtonFlags
	setButton := func(flag uint16, b mouse.Button, down bool) {
		if buttons&flag != 0 {
			t.SetButton(b, down)
		}
	}
	setButton(mouseLeftDown, mouse.Left, true)
	setButton(mouseLeftUp, mouse.Left, false)
	setButton(mouseRightDown, mouse.Right, true)
	setButton(mouseRightUp, mouse.Right, false)
	setButton(mouseMiddleDown, mouse.Middle, true)
	setButton(mouseMiddleUp, mouse.Middle, false)
	setButton(mouseX1Down, mouse.Back, true)
	setButton(mouseX1Up, mouse.Back, false)
	setButton(mouseX2Down, mouse.Forward, true)
	setButton(mouseX2Up, mouse.Forward, false)
	if buttons&mouseWheel != 0 {
		t.AddWheel(0, float64(int16(m.ButtonData))/wheelDelta)
	}
	if buttons&mouseHWheel != 0 {
		t.AddWheel(float64(int16(m.ButtonData))/wheelDelta, 0)
	}
}

// devBroadcastDeviceInterface mirrors
// DEV_BROADCAST_DEVICEINTERFACE_W up to the first WCHAR of
// the name.
type devBroadcastDeviceInterface struct {
	Size       uint32
	DeviceType uint32
	Reserved   uint32
	ClassGUID  windows.GUID
	Name       uint16
}

var procCopyMemory = kernel32.NewProc("RtlMoveMemory")

// deviceInterfaceName copies the DEV_BROADCAST_HDR at
// lParam (whose size field leads) and extracts the device
// path from it. The copy goes through RtlMoveMemory so no
// uintptr-to-pointer conversion of the message's memory is
// needed.
func deviceInterfaceName(lParam uintptr) (string, bool) {
	if lParam == 0 {
		return "", false
	}
	var sizeBuf [4]byte
	procCopyMemory.Call(uintptr(unsafe.Pointer(&sizeBuf[0])), lParam, 4)
	size := binary.LittleEndian.Uint32(sizeBuf[:])
	if size < 28 || size > 8192 {
		return "", false
	}
	data := make([]byte, size)
	procCopyMemory.Call(uintptr(unsafe.Pointer(&data[0])), lParam, uintptr(size))
	return parseDeviceInterfaceName(data)
}

func parseDeviceInterfaceName(data []byte) (string, bool) {
	const nameOffset = 28 // after size/type/reserved/GUID
	if len(data) < nameOffset+2 {
		return "", false
	}
	if binary.LittleEndian.Uint32(data[4:8]) != dbtDevTypDeviceInterface {
		return "", false
	}
	var chars []uint16
	for i := nameOffset; i+1 < len(data); i += 2 {
		c := binary.LittleEndian.Uint16(data[i:])
		if c == 0 {
			break
		}
		chars = append(chars, c)
	}
	if len(chars) == 0 {
		return "", false
	}
	return windows.UTF16ToString(chars), true
}

// --- Message-only window helper ---

var (
	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostMessage      = user32.NewProc("PostMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmClose   = 0x0010
	wmDestroy = 0x0002

	errorClassAlreadyExists = 1410
)

var messageWindowClassName = "InputkitMessageWindow"

// messagePorts associates a message-only window with the
// Port it feeds, keyed by window handle. (A registry, not
// the window's user-data slot, so no pointer ever
// round-trips through a uintptr.)
var messagePorts sync.Map // uintptr -> *Port

func setPortPtr(hwnd uintptr, p *Port) {
	messagePorts.Store(hwnd, p)
}

func getPortPtr(hwnd uintptr) *Port {
	if v, ok := messagePorts.Load(hwnd); ok {
		return v.(*Port)
	}
	return nil
}

func clearPortPtr(hwnd uintptr) {
	messagePorts.Delete(hwnd)
}

var messageWindowProc = sync.OnceValue(func() uintptr {
	return windows.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
		if p := getPortPtr(hwnd); p != nil {
			p.HandleMessage(uint32(msg), wParam, lParam)
		}
		switch msg {
		case wmClose:
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
		ret, _, _ := procDefWindowProc.Call(hwnd, msg, wParam, lParam)
		return ret
	})
})

// wndClassEx mirrors WNDCLASSEXW (80 bytes on 64-bit).
type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

// winMsg mirrors MSG.
type winMsg struct {
	Hwnd    uintptr
	Message uint32
	_       uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	PtX     int32
	PtY     int32
}

// RunMessageWindow serves a windowless host: it creates a
// message-only window on a dedicated thread, registers a
// Port on it, and runs the message loop there. The window
// belongs to this process, so Raw Input's foreground rule
// applies to the host's own UI wherever it lives — for a
// console host, its terminal — while other applications'
// input still never arrives.
//
// The returned stop function tears the window, port and
// loop down and waits for the thread to finish.
func RunMessageWindow(cfg Config) (stop func(), err error) {
	type outcome struct {
		stop func()
		err  error
	}
	ch := make(chan outcome, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hwnd, port, err := createMessageWindow(cfg)
		if err != nil {
			ch <- outcome{nil, err}
			return
		}
		done := make(chan struct{})
		ch <- outcome{func() {
			procPostMessage.Call(hwnd, wmClose, 0, 0)
			<-done
		}, nil}

		var msg winMsg
		for {
			ret, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if ret == 0 || ret == ^uintptr(0) { // WM_QUIT or an error
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
		_ = port.Close()
		clearPortPtr(hwnd)
		close(done)
	}()
	out := <-ch
	return out.stop, out.err
}

func createMessageWindow(cfg Config) (hwnd uintptr, port *Port, err error) {
	instance, _, _ := procGetModuleHandle.Call(0)
	className, err := windows.UTF16PtrFromString(messageWindowClassName)
	if err != nil {
		return 0, nil, err
	}
	class := wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   messageWindowProc(),
		Instance:  instance,
		ClassName: className,
	}
	if atom, _, callErr := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		if errno, ok := callErr.(syscall.Errno); !ok || uintptr(errno) != errorClassAlreadyExists {
			return 0, nil, fmt.Errorf("rawinput: RegisterClassEx: %w", callErr)
		}
	}
	hwnd, _, callErr := procCreateWindowEx.Call(
		0, uintptr(unsafe.Pointer(className)), 0, 0,
		0, 0, 0, 0,
		^uintptr(2), // HWND_MESSAGE (-3)
		0, instance, 0)
	if hwnd == 0 {
		return 0, nil, fmt.Errorf("rawinput: CreateWindowEx: %w", callErr)
	}
	port, err = Register(hwnd, cfg)
	if err != nil {
		procDestroyWindow.Call(hwnd)
		return 0, nil, err
	}
	setPortPtr(hwnd, port)
	return hwnd, port, nil
}
