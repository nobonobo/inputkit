package hid

import (
	"sort"
	"sync"
)

// HatNeutral is the sentinel stored in State.Hats when a
// hat switch is in its neutral (centered) position. Real
// directions are 0-7, so 8 reads as "past the last
// direction".
const HatNeutral uint8 = 8

// Usage pages and usages the decoder classifies.
const (
	usagePageGenericDesktop = 0x01
	usagePageSimulation     = 0x02
	usagePageButton         = 0x09

	usageHatSwitch = 0x39
)

// State is one device's decoded input state: the three
// collections the aggregation layer works with (see
// DESIGN.md). Axis values are normalized by logical
// range: bipolar axes (logical minimum below zero) map
// to -1..1, unipolar ones (triggers and pedals) to 0..1.
type State struct {
	Axis    []float32
	Buttons []bool
	Hats    []uint8
}

// FieldRef identifies one decoded element by its HID
// usage, in the order the elements appear in State: the
// i-th axis corresponds to the i-th ref of AxisRefs, and
// so on. The mapping layer addresses fields through
// these.
type FieldRef struct {
	UsagePage uint16
	Usage     uint16
}

type elementKind int

const (
	elementAxis elementKind = iota
	elementButton
	elementHat
)

// planElement is one classified element of one input
// field: a single axis, button or hat within a report.
type planElement struct {
	kind       elementKind
	index      int // index into the State slice for kind
	reportID   uint8
	bitOffset  int
	bitSize    int
	logicalMin int32
	logicalMax int32
	hasNull    bool
}

// Decoder decodes a device's input reports into a State,
// using the field layout of the device's Collections. It
// keeps the latest state: a report updates only the
// elements it carries, the rest keep their values.
//
// A Decoder is safe for concurrent use: Decode runs on
// the backend's delivery goroutine while the app reads
// snapshots from its own.
type Decoder struct {
	byReport   map[uint8][]planElement
	axisRefs   []FieldRef
	buttonRefs []FieldRef
	hatRefs    []FieldRef

	mu    sync.Mutex
	state State
}

// NewDecoder builds a Decoder from a device's collections
// (Device.Collections). Only input fields are decoded,
// classified as:
//
//   - Button page (0x09): buttons
//   - Generic Desktop hat switch (0x01/0x39): hats
//   - Generic Desktop (0x01) and Simulation (0x02) value
//     fields: axes
//
// Fields on any other page (for example the PID page's
// status bits) are device-specific and left undecoded.
// Element order follows the physical layout: reports by
// ascending ID, fields by bit offset within the report.
func NewDecoder(collections []Collection) *Decoder {
	var fields []Field
	var walk func(cs []Collection)
	walk = func(cs []Collection) {
		for _, c := range cs {
			fields = append(fields, c.Inputs...)
			walk(c.Children)
		}
	}
	walk(collections)

	type rawElement struct {
		kind       elementKind
		ref        FieldRef
		reportID   uint8
		bitOffset  int
		bitSize    int
		logicalMin int32
		logicalMax int32
		hasNull    bool
	}
	var raw []rawElement
	for _, f := range fields {
		var kind elementKind
		switch {
		case f.UsagePage == usagePageButton:
			kind = elementButton
		case f.UsagePage == usagePageGenericDesktop && f.Usage == usageHatSwitch && !f.IsRange:
			kind = elementHat
		case f.UsagePage == usagePageGenericDesktop || f.UsagePage == usagePageSimulation:
			kind = elementAxis
		default:
			continue
		}
		count := f.Count
		if count < 1 {
			count = 1
		}
		for i := 0; i < count; i++ {
			usage := f.Usage
			if f.IsRange {
				usage = f.UsageMin + uint16(i)
			}
			raw = append(raw, rawElement{
				kind:       kind,
				ref:        FieldRef{UsagePage: f.UsagePage, Usage: usage},
				reportID:   f.ReportID,
				bitOffset:  f.BitOffset + i*f.BitSize,
				bitSize:    f.BitSize,
				logicalMin: f.LogicalMin,
				logicalMax: f.LogicalMax,
				hasNull:    f.HasNull,
			})
		}
	}
	sort.SliceStable(raw, func(i, j int) bool {
		if raw[i].reportID != raw[j].reportID {
			return raw[i].reportID < raw[j].reportID
		}
		return raw[i].bitOffset < raw[j].bitOffset
	})

	d := &Decoder{byReport: map[uint8][]planElement{}}
	for _, r := range raw {
		el := planElement{
			kind:       r.kind,
			reportID:   r.reportID,
			bitOffset:  r.bitOffset,
			bitSize:    r.bitSize,
			logicalMin: r.logicalMin,
			logicalMax: r.logicalMax,
			hasNull:    r.hasNull,
		}
		switch r.kind {
		case elementAxis:
			el.index = len(d.axisRefs)
			d.axisRefs = append(d.axisRefs, r.ref)
		case elementButton:
			el.index = len(d.buttonRefs)
			d.buttonRefs = append(d.buttonRefs, r.ref)
		case elementHat:
			el.index = len(d.hatRefs)
			d.hatRefs = append(d.hatRefs, r.ref)
		}
		d.byReport[r.reportID] = append(d.byReport[r.reportID], el)
	}
	d.state = State{
		Axis:    make([]float32, len(d.axisRefs)),
		Buttons: make([]bool, len(d.buttonRefs)),
		Hats:    make([]uint8, len(d.hatRefs)),
	}
	for i := range d.state.Hats {
		d.state.Hats[i] = HatNeutral
	}
	return d
}

// AxisRefs returns the usages of the decoded axes, in
// State.Axis order.
func (d *Decoder) AxisRefs() []FieldRef {
	return append([]FieldRef(nil), d.axisRefs...)
}

// ButtonRefs returns the usages of the decoded buttons,
// in State.Buttons order.
func (d *Decoder) ButtonRefs() []FieldRef {
	return append([]FieldRef(nil), d.buttonRefs...)
}

// HatRefs returns the usages of the decoded hats, in
// State.Hats order.
func (d *Decoder) HatRefs() []FieldRef {
	return append([]FieldRef(nil), d.hatRefs...)
}

// Decode applies one input report to the state and
// returns a snapshot of the result. The report ID travels
// separately from the data, as in Device.OnInputReport.
// Reports with no classified fields leave the state
// unchanged.
func (d *Decoder) Decode(reportID uint8, data []byte) State {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, el := range d.byReport[reportID] {
		raw, ok := extractBits(data, el.bitOffset, el.bitSize)
		if !ok {
			continue
		}
		switch el.kind {
		case elementAxis:
			d.state.Axis[el.index] = normalize(signExtend(raw, el), el)
		case elementButton:
			d.state.Buttons[el.index] = raw != 0
		case elementHat:
			if el.hasNull && int32(raw) > el.logicalMax {
				d.state.Hats[el.index] = HatNeutral
			} else {
				d.state.Hats[el.index] = uint8(raw)
			}
		}
	}
	return d.snapshotLocked()
}

// Reset drops the decoded state back to zero: axes at
// 0, buttons released, hats neutral. The hot-plug
// policy is that a disconnected device reads as zero
// rather than freezing at its last report; owners wire
// this to Device.OnDisconnect.
func (d *Decoder) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.state.Axis {
		d.state.Axis[i] = 0
	}
	for i := range d.state.Buttons {
		d.state.Buttons[i] = false
	}
	for i := range d.state.Hats {
		d.state.Hats[i] = HatNeutral
	}
}

// State returns a snapshot of the current decoded state.
func (d *Decoder) State() State {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snapshotLocked()
}

func (d *Decoder) snapshotLocked() State {
	return State{
		Axis:    append([]float32(nil), d.state.Axis...),
		Buttons: append([]bool(nil), d.state.Buttons...),
		Hats:    append([]uint8(nil), d.state.Hats...),
	}
}

// extractBits reads size bits starting at bitOffset,
// HID-style: the first bit is the least significant bit
// of the first byte. It fails if the data is too short.
func extractBits(data []byte, bitOffset, bitSize int) (uint32, bool) {
	if bitSize <= 0 || bitSize > 32 || bitOffset < 0 {
		return 0, false
	}
	var v uint32
	for i := 0; i < bitSize; i++ {
		pos := bitOffset + i
		byteIdx := pos / 8
		if byteIdx >= len(data) {
			return 0, false
		}
		if data[byteIdx]>>(pos%8)&1 == 1 {
			v |= 1 << i
		}
	}
	return v, true
}

// signExtend interprets raw as a signed value when the
// field's logical range reaches below zero.
func signExtend(raw uint32, el planElement) int32 {
	if el.logicalMin >= 0 {
		return int32(raw)
	}
	if el.bitSize == 32 {
		return int32(raw)
	}
	if raw&(1<<(el.bitSize-1)) != 0 {
		return int32(raw) - (1 << el.bitSize)
	}
	return int32(raw)
}

// normalize maps a logical value to -1..1 for bipolar
// ranges or 0..1 for unipolar ones, clamped.
func normalize(v int32, el planElement) float32 {
	span := float64(el.logicalMax - el.logicalMin)
	if span <= 0 {
		return 0
	}
	f := float64(v-el.logicalMin) / span
	if el.logicalMin < 0 {
		f = f*2 - 1
	}
	if f < -1 {
		f = -1
	}
	if el.logicalMin >= 0 && f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	return float32(f)
}
