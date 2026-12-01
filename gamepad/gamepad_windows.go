package gamepad

import (
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	xinputDLL    = windows.NewLazySystemDLL("xinput1_4.dll")
	procGetState = xinputDLL.NewProc("XInputGetState")
	procSetState = xinputDLL.NewProc("XInputSetState")
)

// maxPads is the number of XInput slots.
const maxPads = 4

// xinputState mirrors XINPUT_STATE (packet number plus
// an inlined XINPUT_GAMEPAD).
type xinputState struct {
	packetNumber uint32
	buttons      uint16
	leftTrigger  uint8
	rightTrigger uint8
	thumbLX      int16
	thumbLY      int16
	thumbRX      int16
	thumbRY      int16
}

// xinputVibration mirrors XINPUT_VIBRATION.
type xinputVibration struct {
	leftMotor  uint16
	rightMotor uint16
}

func getXInputState(index int, st *xinputState) bool {
	r, _, _ := procGetState.Call(uintptr(index), uintptr(unsafe.Pointer(st)))
	return r == 0 // ERROR_SUCCESS
}

// List probes the four XInput slots and returns the
// connected ones. XInput offers no product name, so ID
// is a generic label.
func List() ([]Info, error) {
	if err := xinputDLL.Load(); err != nil {
		return nil, err
	}
	var infos []Info
	var st xinputState
	for i := 0; i < maxPads; i++ {
		if getXInputState(i, &st) {
			infos = append(infos, Info{Index: i, ID: fmt.Sprintf("XInput controller %d", i+1), Mapping: MappingStandard})
		}
	}
	return infos, nil
}

// Open starts polling the XInput slot at index (0..3).
// The pad may be opened while disconnected; its state
// picks the controller up when it appears.
func Open(index int) (*Pad, error) {
	if index < 0 || index >= maxPads {
		return nil, ErrNotConnected
	}
	if err := xinputDLL.Load(); err != nil {
		return nil, err
	}
	p := newPad(index, fmt.Sprintf("XInput controller %d", index+1))
	p.rumbleFn = func(strong, weak float32) error {
		if !p.Connected() {
			return ErrNotConnected
		}
		vib := xinputVibration{
			leftMotor:  scaleRumble(strong),
			rightMotor: scaleRumble(weak),
		}
		r, _, _ := procSetState.Call(uintptr(index), uintptr(unsafe.Pointer(&vib)))
		if r != 0 {
			return ErrNotConnected
		}
		return nil
	}
	done := make(chan struct{})
	p.closeFn = func() { close(done) }
	go pollXInput(p, done)
	return p, nil
}

func pollXInput(p *Pad, done chan struct{}) {
	ticker := time.NewTicker(8 * time.Millisecond)
	defer ticker.Stop()
	var st xinputState
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			if getXInputState(p.index, &st) {
				axes, buttons, values := mapXInput(&st)
				p.setState(true, axes, buttons, values)
			} else {
				p.setState(false, nil, nil, nil)
			}
		}
	}
}

// xinputButtonMap pairs standard button indices with
// XInput button bits. The Guide bit (0x0400) is not
// exposed by XInputGetState, so ButtonGuide stays off.
var xinputButtonMap = []struct {
	std  int
	mask uint16
}{
	{ButtonUp, 0x0001},
	{ButtonDown, 0x0002},
	{ButtonLeft, 0x0004},
	{ButtonRight, 0x0008},
	{ButtonStart, 0x0010},
	{ButtonBack, 0x0020},
	{ButtonLS, 0x0040},
	{ButtonRS, 0x0080},
	{ButtonLB, 0x0100},
	{ButtonRB, 0x0200},
	{ButtonA, 0x1000},
	{ButtonB, 0x2000},
	{ButtonX, 0x4000},
	{ButtonY, 0x8000},
}

// triggerThreshold is XINPUT_GAMEPAD_TRIGGER_THRESHOLD:
// a trigger counts as pressed above this raw value.
const triggerThreshold = 30

// mapXInput converts a raw XInput state to the
// standard layout. Stick Y is inverted so both
// backends agree on down-positive.
func mapXInput(st *xinputState) (axes []float32, buttons []bool, values []float32) {
	axes = []float32{
		normalizeAxis(st.thumbLX), -normalizeAxis(st.thumbLY),
		normalizeAxis(st.thumbRX), -normalizeAxis(st.thumbRY),
	}
	buttons = make([]bool, buttonCount)
	values = make([]float32, buttonCount)
	for _, b := range xinputButtonMap {
		if st.buttons&b.mask != 0 {
			buttons[b.std] = true
			values[b.std] = 1
		}
	}
	lt := float32(st.leftTrigger) / 255
	rt := float32(st.rightTrigger) / 255
	buttons[ButtonLT] = st.leftTrigger > triggerThreshold
	buttons[ButtonRT] = st.rightTrigger > triggerThreshold
	values[ButtonLT] = lt
	values[ButtonRT] = rt
	return axes, buttons, values
}

// normalizeAxis scales a thumbstick value to -1..1.
func normalizeAxis(v int16) float32 {
	f := float32(v) / 32767
	if f < -1 {
		return -1
	}
	if f > 1 {
		return 1
	}
	return f
}

// scaleRumble scales a 0..1 strength to the XInput
// motor range 0..65535.
func scaleRumble(v float32) uint16 {
	return uint16(clamp01(v)*65535 + 0.5)
}
