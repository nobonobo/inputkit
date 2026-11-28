// Package diysteering wraps the DIY Steering
// Controller — the user's TinyGo firmware device
// (USB 2e8a:000a, "DIY Steering Controller") — as a
// devices.Device.
//
// Inputs come from the generic hid decoder: the
// device reports six 16-bit axes and no buttons or
// hats. Outputs speak the firmware's HID PID force
// feedback protocol (the diy-controller firmware's
// pid package): SetRumble maintains one constant
// force effect per axis and updates its magnitude.
package diysteering

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/nobonobo/inputkit/devices"
	"github.com/nobonobo/inputkit/hid"
)

// Axis indices in the Axes result, in the device's
// report order.
const (
	// AxisY carries the steering position.
	AxisY = iota
	AxisX
	// AxisSteering is the Simulation-page Steering
	// usage; the firmware reports the same value as
	// AxisY here.
	AxisSteering
	AxisRz
	AxisRy
	AxisRx
)

// PID wire constants, mirroring the firmware
// (diy-controller/pid: pid_constants.go and
// pid_structs.go).
const (
	reportSetEffect        = 1
	reportSetConstantForce = 5
	reportEffectOperation  = 10
	reportDeviceControl    = 12

	featureCreateNewEffect = 5
	featureBlockLoad       = 6

	effectTypeConstant = 1

	opStart = 1

	controlEnableActuators = 1
	controlReset           = 4

	loadStatusSuccess = 1

	axisEnableX = 0x01
	axisEnableY = 0x02

	// magnitudeScale is the firmware's constant
	// force divisor: it scales the wire magnitude
	// by 1/32767.
	magnitudeScale = 32767
)

// DIYControllerDevice is the DIY Steering Controller
// as a devices.Device. Create it with New.
type DIYControllerDevice struct {
	dev *hid.Device
	dec *hid.Decoder

	// suppressActive, when set, vetoes Active (see
	// SetSuppressActive). Set it before the device is
	// used; it is read on every Active call.
	suppressActive func() bool

	mu      sync.Mutex
	blocks  [2]uint8 // constant force block per rumble axis; 0 = not created
	enabled bool     // actuators enabled
}

var _ devices.Device = (*DIYControllerDevice)(nil)

// New wraps a hid device (the DIY Steering
// Controller) as a devices.Device. It subscribes the
// generic decoder to the device's input reports and
// opens the device if it is not open yet. It sends
// nothing to the device: force output starts with
// the first SetRumble or Reset.
func New(device *hid.Device) *DIYControllerDevice {
	d := &DIYControllerDevice{dev: device}
	d.dec = hid.NewDecoder(device.Collections())
	device.OnInputReport(func(reportID uint8, data []byte) {
		d.dec.Decode(reportID, data)
	})
	// Hot-plug policy (see the devices package): an
	// unplugged wheel reads as zero, not as its last
	// position.
	device.OnDisconnect(func() {
		d.dec.Reset()
	})
	if !device.Opened() {
		_ = device.Open()
	}
	return d
}

// Axes returns the six decoded axes (see the Axis
// constants for the order). The steering position is
// at AxisY, mirrored at AxisSteering. While the device
// is disconnected the axes read as zero.
func (d *DIYControllerDevice) Axes() []float32 {
	st := d.dec.State()
	out := make([]float32, len(st.Axis))
	if d.dev.Connected() {
		copy(out, st.Axis)
	}
	return out
}

// Buttons returns no buttons: the device has none.
func (d *DIYControllerDevice) Buttons() []bool { return nil }

// ButtonValues returns no values, aligned with
// Buttons.
func (d *DIYControllerDevice) ButtonValues() []float32 { return nil }

// Active reports whether the wheel counts as in use:
// it has produced an input report within the last few
// seconds (see hid.Device.Active and the devices
// package for the shared contract), and the veto
// registered with SetSuppressActive is not reporting.
// The veto matters because the wheel streams reports
// constantly while connected, so on its own it reads
// active the whole time, even while the user is busy
// on another device.
func (d *DIYControllerDevice) Active() bool {
	if d.suppressActive != nil && d.suppressActive() {
		return false
	}
	return d.dev.Active()
}

// SetSuppressActive registers a function that vetoes
// Active: while it returns true, Active reports false
// however fresh the wheel's reports are. Hosts use it
// to mark the wheel as not in use while another input
// source (the keyboard, the mouse, a gamepad) carries
// significant values — what counts as significant is
// the host's call. Register it before the device is
// used; passing nil clears the veto.
func (d *DIYControllerDevice) SetSuppressActive(f func() bool) {
	d.suppressActive = f
}

// Reset returns the device to its initial state: it
// issues the PID device reset (which frees every
// effect block, including ones created by other
// hosts), forgets the wrapper's effect blocks, and
// re-enables the actuators. New effects are created
// lazily by the next SetRumble.
func (d *DIYControllerDevice) Reset() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.sendControl(controlReset); err != nil {
		return err
	}
	d.blocks = [2]uint8{}
	d.enabled = false
	return d.ensureEnabled()
}

// SetRumble drives the two force axes. On this
// device each axis is a PID constant force effect
// (axis 0 enabled on X, axis 1 on Y); the firmware
// sums all playing effects into its single steering
// motor, so the two axes are not physically
// independent here. Values are strengths in -1..1
// (clamped); positive pushes in the positive
// direction — the firmware negates constant force,
// and the wrapper absorbs that inversion.
func (d *DIYControllerDevice) SetRumble(axis0, axis1 float32) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.ensureEnabled(); err != nil {
		return err
	}
	for axis, v := range [2]float32{axis0, axis1} {
		if err := d.setAxisForce(axis, v); err != nil {
			return err
		}
	}
	return nil
}

func (d *DIYControllerDevice) setAxisForce(axis int, v float32) error {
	mag := forceMagnitude(v)
	block := d.blocks[axis]
	if block != 0 {
		return d.sendConstantForce(block, mag)
	}
	if v == 0 {
		// No effect on this axis yet and nothing to
		// play: don't burn one of the firmware's few
		// effect blocks on silence.
		return nil
	}
	var err error
	block, err = d.createConstantEffect(axis)
	if err != nil {
		return err
	}
	d.blocks[axis] = block
	// Set the magnitude before starting, so the
	// effect never plays at the pool's default
	// magnitude.
	if err := d.sendConstantForce(block, mag); err != nil {
		return err
	}
	return d.dev.SendReport(reportEffectOperation,
		[]byte{block, opStart, 0xff}) // 0xff: loop forever
}

// createConstantEffect allocates an effect block via
// the Create New Effect feature report, reads the
// allocation back from the Block Load feature, and
// programs the block as an infinite constant force
// effect enabled on the given axis.
func (d *DIYControllerDevice) createConstantEffect(axis int) (uint8, error) {
	if err := d.dev.SendFeatureReport(featureCreateNewEffect,
		[]byte{effectTypeConstant, 0, 0}); err != nil {
		return 0, err
	}
	data, err := d.dev.ReceiveFeatureReport(featureBlockLoad)
	if err != nil {
		return 0, err
	}
	block, status, ok := parseBlockLoad(data)
	if !ok {
		return 0, errors.New("diysteering: short block load report")
	}
	if status != loadStatusSuccess || block == 0 {
		return 0, fmt.Errorf("diysteering: effect allocation failed (status %d)", status)
	}
	if err := d.dev.SendReport(reportSetEffect, setEffectPayload(block, axis)); err != nil {
		return 0, err
	}
	return block, nil
}

func (d *DIYControllerDevice) sendConstantForce(block uint8, mag int16) error {
	return d.dev.SendReport(reportSetConstantForce, constantForcePayload(block, mag))
}

func (d *DIYControllerDevice) sendControl(control byte) error {
	return d.dev.SendReport(reportDeviceControl, []byte{control})
}

func (d *DIYControllerDevice) ensureEnabled() error {
	if d.enabled {
		return nil
	}
	if err := d.sendControl(controlEnableActuators); err != nil {
		return err
	}
	d.enabled = true
	return nil
}

// forceMagnitude converts a -1..1 strength to the
// wire magnitude. The firmware negates constant
// force (its Calc applies a leading minus), so the
// wire value is inverted to keep positive meaning
// positive.
func forceMagnitude(v float32) int16 {
	if v > 1 {
		v = 1
	} else if v < -1 {
		v = -1
	}
	return int16(math.Round(float64(-v) * magnitudeScale))
}

// setEffectPayload builds the Set Effect report data
// (after the report ID) in the firmware's parse
// order: block, type, duration (0 = infinite),
// trigger repeat, sample period, gain, trigger
// button, axes enable, directions, and the two type
// specific block offsets.
func setEffectPayload(block uint8, axis int) []byte {
	b := make([]byte, 17)
	b[0] = block
	b[1] = effectTypeConstant
	b[8] = 0xff // gain
	if axis == 0 {
		b[10] = axisEnableX
	} else {
		b[10] = axisEnableY
	}
	return b
}

// constantForcePayload builds the Set Constant Force
// report data: block index and the signed magnitude.
func constantForcePayload(block uint8, mag int16) []byte {
	b := make([]byte, 3)
	b[0] = block
	binary.LittleEndian.PutUint16(b[1:], uint16(mag))
	return b
}

// parseBlockLoad reads the Block Load feature data
// (after the report ID): block index and load
// status.
func parseBlockLoad(data []byte) (block, status uint8, ok bool) {
	if len(data) < 2 {
		return 0, 0, false
	}
	return data[0], data[1], true
}
