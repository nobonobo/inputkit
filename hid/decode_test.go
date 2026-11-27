package hid

import (
	"math"
	"testing"
)

func putBits(data []byte, off, size int, v uint32) {
	for i := 0; i < size; i++ {
		if v>>i&1 == 1 {
			data[(off+i)/8] |= 1 << ((off + i) % 8)
		}
	}
}

// A wheel-plus-gamepad style layout, report 1:
// X/Y 16-bit signed, a 10-bit unipolar throttle, a
// 4-bit hat with null, 8 buttons, and one PID-page
// status field that must be ignored. Report 2 carries
// a single extra button.
func testCollections() []Collection {
	return []Collection{{
		UsagePage: 0x01, Usage: 0x04,
		Inputs: []Field{
			{ReportID: 1, UsagePage: 0x01, Usage: 0x30, BitOffset: 0, BitSize: 16, Count: 1, LogicalMin: -32767, LogicalMax: 32767},
			{ReportID: 1, UsagePage: 0x01, Usage: 0x31, BitOffset: 16, BitSize: 16, Count: 1, LogicalMin: -32767, LogicalMax: 32767},
			{ReportID: 1, UsagePage: 0x02, Usage: 0xbb, BitOffset: 32, BitSize: 10, Count: 1, LogicalMin: 0, LogicalMax: 1023},
			{ReportID: 1, UsagePage: 0x01, Usage: 0x39, BitOffset: 42, BitSize: 4, Count: 1, LogicalMin: 0, LogicalMax: 7, HasNull: true},
			{ReportID: 1, UsagePage: 0x09, IsRange: true, UsageMin: 1, UsageMax: 8, BitOffset: 48, BitSize: 1, Count: 8, LogicalMin: 0, LogicalMax: 1},
			{ReportID: 1, UsagePage: 0x0f, Usage: 0x22, BitOffset: 56, BitSize: 8, Count: 1, LogicalMin: 0, LogicalMax: 255},
			{ReportID: 2, UsagePage: 0x09, Usage: 9, BitOffset: 0, BitSize: 1, Count: 1, LogicalMin: 0, LogicalMax: 1},
		},
	}}
}

func TestDecoderLayout(t *testing.T) {
	d := NewDecoder(testCollections())
	if got := d.AxisRefs(); len(got) != 3 ||
		got[0] != (FieldRef{0x01, 0x30}) ||
		got[1] != (FieldRef{0x01, 0x31}) ||
		got[2] != (FieldRef{0x02, 0xbb}) {
		t.Errorf("AxisRefs: got %v", got)
	}
	if got := d.ButtonRefs(); len(got) != 9 || got[0] != (FieldRef{0x09, 1}) || got[8] != (FieldRef{0x09, 9}) {
		t.Errorf("ButtonRefs: got %v", got)
	}
	if got := d.HatRefs(); len(got) != 1 || got[0] != (FieldRef{0x01, 0x39}) {
		t.Errorf("HatRefs: got %v", got)
	}
	st := d.State()
	if len(st.Axis) != 3 || len(st.Buttons) != 9 || len(st.Hats) != 1 {
		t.Fatalf("initial state sizes: %+v", st)
	}
	if st.Hats[0] != HatNeutral {
		t.Errorf("initial hat: got %d, want neutral %d", st.Hats[0], HatNeutral)
	}
}

func TestDecoderValues(t *testing.T) {
	d := NewDecoder(testCollections())
	data := make([]byte, 8)
	putBits(data, 0, 16, 0x7fff)  // X = 32767 -> 1.0
	putBits(data, 16, 16, 0x8001) // Y = -32767 -> -1.0
	putBits(data, 32, 10, 1023)   // throttle -> 1.0
	putBits(data, 42, 4, 3)       // hat = 3
	putBits(data, 48, 8, 0x05)    // buttons 1 and 3
	st := d.Decode(1, data)
	if math.Abs(float64(st.Axis[0]-1)) > 1e-6 ||
		math.Abs(float64(st.Axis[1]+1)) > 1e-6 ||
		math.Abs(float64(st.Axis[2]-1)) > 1e-6 {
		t.Errorf("axes: got %v", st.Axis)
	}
	if st.Hats[0] != 3 {
		t.Errorf("hat: got %d, want 3", st.Hats[0])
	}
	want := []bool{true, false, true, false, false, false, false, false, false}
	for i, w := range want {
		if st.Buttons[i] != w {
			t.Errorf("button %d: got %v, want %v", i, st.Buttons[i], w)
		}
	}
}

func TestDecoderSignedAndCenter(t *testing.T) {
	d := NewDecoder(testCollections())
	data := make([]byte, 8)
	putBits(data, 0, 16, 0xfe9e) // X = -354
	st := d.Decode(1, data)
	if math.Abs(float64(st.Axis[0]+0.0108)) > 0.001 {
		t.Errorf("signed axis: got %v, want about -0.0108", st.Axis[0])
	}
	st = d.Decode(1, make([]byte, 8))
	if st.Axis[0] != 0 {
		t.Errorf("centered axis: got %v, want 0", st.Axis[0])
	}
	if st.Hats[0] != 0 {
		t.Errorf("hat raw 0: got %d, want direction 0 (not neutral)", st.Hats[0])
	}
}

func TestDecoderHatNeutral(t *testing.T) {
	d := NewDecoder(testCollections())
	data := make([]byte, 8)
	putBits(data, 42, 4, 15) // beyond logical max, HasNull
	st := d.Decode(1, data)
	if st.Hats[0] != HatNeutral {
		t.Errorf("hat neutral: got %d, want %d", st.Hats[0], HatNeutral)
	}
}

func TestDecoderPartialAndUnknownReports(t *testing.T) {
	d := NewDecoder(testCollections())
	data := make([]byte, 8)
	putBits(data, 48, 8, 0xff)
	st := d.Decode(1, data)
	if !st.Buttons[0] {
		t.Fatal("report 1 buttons not decoded")
	}
	// Report 2 touches only its own button (index 8).
	st = d.Decode(2, []byte{0x01})
	if !st.Buttons[8] {
		t.Error("report 2 button not decoded")
	}
	if !st.Buttons[0] {
		t.Error("report 1 state lost after report 2")
	}
	// Unknown report changes nothing.
	st = d.Decode(9, []byte{0xff, 0xff})
	if !st.Buttons[0] || !st.Buttons[8] {
		t.Error("unknown report changed the state")
	}
	// Short data: only X fits; Y keeps its previous value.
	before := d.State()
	st = d.Decode(1, []byte{0x00, 0x00})
	if st.Axis[1] != before.Axis[1] {
		t.Error("short report overwrote fields it cannot carry")
	}
}
