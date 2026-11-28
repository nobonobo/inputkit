package hid

import "testing"

func fakeDevice(vendorID, productID uint16, serial, disc string) *Device {
	return &Device{
		vendorID:  vendorID,
		productID: productID,
		serial:    serial,
		disc:      disc,
		connected: true,
	}
}

func TestAssignIdentities(t *testing.T) {
	devs := []*Device{
		fakeDevice(0x2e8a, 0x000a, "", "vid_2e8a&pid_000a&mi_02"),
		fakeDevice(0x2e8a, 0x000a, "", "vid_2e8a&pid_000a&mi_02"),
		fakeDevice(0x2e8a, 0x000a, "", "vid_2e8a&pid_000a&mi_02"),
		fakeDevice(0x1234, 0x5678, "SN-1", "ignored"),
		fakeDevice(0x1234, 0x5678, "SN-2", "ignored"),
		fakeDevice(0xaaaa, 0xbbbb, "", ""),
		fakeDevice(0xaaaa, 0xbbbb, "", ""),
	}
	assignIdentities(devs)
	want := []string{
		"2e8a:000a/vid_2e8a&pid_000a&mi_02",
		"2e8a:000a/vid_2e8a&pid_000a&mi_02#2",
		"2e8a:000a/vid_2e8a&pid_000a&mi_02#3",
		"1234:5678/SN-1",
		"1234:5678/SN-2",
		"aaaa:bbbb",
		"aaaa:bbbb#2",
	}
	for i, d := range devs {
		if d.identity != want[i] {
			t.Errorf("device %d: got identity %q, want %q",
				i, d.identity, want[i])
		}
	}
}

func TestDiffDevices(t *testing.T) {
	a := fakeDevice(0x2e8a, 0x000a, "", "x")
	a.identity = "2e8a:000a/x"
	b := fakeDevice(0x1234, 0x5678, "SN", "")
	b.identity = "1234:5678/SN"
	c := fakeDevice(0xaaaa, 0xbbbb, "", "")
	c.identity = "aaaa:bbbb"

	appeared, gone := diffDevices(
		[]*Device{a, b},
		[]*Device{b, c},
	)
	if len(appeared) != 1 || appeared[0] != c {
		t.Errorf("appeared: got %v, want [c]", appeared)
	}
	if len(gone) != 1 || gone[0] != a {
		t.Errorf("gone: got %v, want [a]", gone)
	}

	appeared, gone = diffDevices([]*Device{a}, []*Device{a})
	if len(appeared) != 0 || len(gone) != 0 {
		t.Errorf("unchanged set: got appeared %v, gone %v, want none",
			appeared, gone)
	}
}

func TestDisconnectHandlersFireOnce(t *testing.T) {
	d := fakeDevice(0x2e8a, 0x000a, "", "")
	fires := 0
	d.OnDisconnect(func() { fires++ })
	d.setConnected(true)
	if fires != 0 {
		t.Fatalf("fires after no-op transition: got %d, want 0", fires)
	}
	d.setConnected(false)
	d.setConnected(false)
	if fires != 1 {
		t.Errorf("fires after disconnect: got %d, want 1", fires)
	}
	if d.Connected() {
		t.Error("Connected: got true after disconnect, want false")
	}
}

func TestDecoderReset(t *testing.T) {
	collections := []Collection{{
		UsagePage: 0x01, Usage: 0x04,
		Inputs: []Field{
			{ReportID: 1, UsagePage: 0x01, Usage: 0x30,
				BitOffset: 0, BitSize: 16, Count: 1,
				LogicalMin: -32767, LogicalMax: 32767},
			{ReportID: 1, UsagePage: 0x09, Usage: 1,
				BitOffset: 16, BitSize: 1, Count: 1},
			{ReportID: 1, UsagePage: 0x01, Usage: 0x39,
				BitOffset: 17, BitSize: 4, Count: 1,
				LogicalMin: 0, LogicalMax: 7, HasNull: true},
		},
	}}
	dec := NewDecoder(collections)
	// Axis full positive, button on, hat at direction 3.
	st := dec.Decode(1, []byte{0xff, 0x7f, 0x07})
	if st.Axis[0] != 1 || !st.Buttons[0] || st.Hats[0] != 3 {
		t.Fatalf("decoded state: got %+v", st)
	}
	dec.Reset()
	st = dec.State()
	if st.Axis[0] != 0 {
		t.Errorf("axis after Reset: got %v, want 0", st.Axis[0])
	}
	if st.Buttons[0] {
		t.Error("button after Reset: got true, want false")
	}
	if st.Hats[0] != HatNeutral {
		t.Errorf("hat after Reset: got %d, want HatNeutral", st.Hats[0])
	}
}
