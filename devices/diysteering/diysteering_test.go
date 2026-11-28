package diysteering

import "testing"

func TestForceMagnitude(t *testing.T) {
	for _, c := range []struct {
		in   float32
		want int16
	}{
		{0, 0},
		{1, -32767},   // inverted: the firmware negates
		{-1, 32767},   //
		{0.5, -16384}, /* rounds to nearest */
		{2, -32767},   // clamped
		{-2, 32767},   // clamped
	} {
		if got := forceMagnitude(c.in); got != c.want {
			t.Errorf("forceMagnitude(%v): got %d, want %d", c.in, got, c.want)
		}
	}
}

func TestSetEffectPayload(t *testing.T) {
	b := setEffectPayload(7, 1)
	if len(b) != 17 {
		t.Fatalf("len: got %d, want 17", len(b))
	}
	if b[0] != 7 || b[1] != effectTypeConstant {
		t.Errorf("header: got %v", b[:2])
	}
	if b[2] != 0 || b[3] != 0 {
		t.Error("duration must be 0 (infinite)")
	}
	if b[8] != 0xff {
		t.Errorf("gain: got %d, want 255", b[8])
	}
	if b[10] != axisEnableY {
		t.Errorf("axis 1 enable: got %#x, want Y", b[10])
	}
	if got := setEffectPayload(3, 0); got[10] != axisEnableX {
		t.Errorf("axis 0 enable: got %#x, want X", got[10])
	}
}

func TestConstantForcePayload(t *testing.T) {
	b := constantForcePayload(2, -1000)
	if len(b) != 3 || b[0] != 2 || b[1] != 0x18 || b[2] != 0xfc {
		t.Errorf("got %v", b)
	}
}

func TestParseBlockLoad(t *testing.T) {
	block, status, ok := parseBlockLoad([]byte{9, 1, 0x00, 0x05})
	if !ok || block != 9 || status != 1 {
		t.Errorf("got (%d, %d, %v)", block, status, ok)
	}
	if _, _, ok := parseBlockLoad([]byte{9}); ok {
		t.Error("short data must not parse")
	}
}

func TestActiveSuppressed(t *testing.T) {
	d := &DIYControllerDevice{}
	d.SetSuppressActive(func() bool { return true })
	if d.Active() {
		t.Fatal("active while the veto reports")
	}
	d.SetSuppressActive(func() bool { return false })
	d.SetSuppressActive(nil)
	// With no veto reporting, Active falls through to the
	// transport device; there is none here, so this case
	// is only about the veto path above.
}
