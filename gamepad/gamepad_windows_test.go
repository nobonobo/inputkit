package gamepad

import "testing"

func TestMapXInput(t *testing.T) {
	st := &xinputState{
		buttons:     0x1000 | 0x0010, // A + Start
		leftTrigger: 255,
		thumbLX:     32767,
		thumbLY:     -32768,
	}
	axes, buttons, values := mapXInput(st)
	if axes[0] != 1 || axes[1] != 1 { // Y inverted, clamped
		t.Errorf("axes: got %v", axes)
	}
	if !buttons[ButtonA] || !buttons[ButtonStart] || buttons[ButtonB] {
		t.Errorf("buttons: got %v", buttons)
	}
	if values[ButtonA] != 1 || values[ButtonLT] != 1 || !buttons[ButtonLT] {
		t.Errorf("values: LT=%v A=%v", values[ButtonLT], values[ButtonA])
	}
	if buttons[ButtonGuide] {
		t.Error("Guide must stay off (not exposed by XInputGetState)")
	}
}

func TestNormalizeAndScale(t *testing.T) {
	if got := normalizeAxis(-32768); got != -1 {
		t.Errorf("normalizeAxis(-32768): got %v, want -1", got)
	}
	if got := normalizeAxis(0); got != 0 {
		t.Errorf("normalizeAxis(0): got %v", got)
	}
	if got := scaleRumble(0); got != 0 {
		t.Errorf("scaleRumble(0): got %v", got)
	}
	if got := scaleRumble(1); got != 65535 {
		t.Errorf("scaleRumble(1): got %v", got)
	}
	if got := scaleRumble(0.5); got != 32768 {
		t.Errorf("scaleRumble(0.5): got %v, want 32768", got)
	}
}
