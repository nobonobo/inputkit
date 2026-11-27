//go:build js

package hid

import (
	"errors"
	"syscall/js"
	"testing"
)

// Without WebHID (for example under Node), Devices must
// report ErrUnavailable rather than panic. With WebHID it
// must at least answer.
func TestDevicesAvailability(t *testing.T) {
	nav := js.Global().Get("navigator")
	hasHID := !nav.IsUndefined() && !nav.Get("hid").IsUndefined() && !nav.Get("hid").IsNull()
	devices, err := Devices()
	if !hasHID {
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Devices without WebHID: got err %v, want ErrUnavailable", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("Devices with WebHID: %v", err)
	}
	t.Logf("granted devices: %d", len(devices))
}

func TestCandidatesAvailability(t *testing.T) {
	nav := js.Global().Get("navigator")
	hasHID := !nav.IsUndefined() && !nav.Get("hid").IsUndefined() && !nav.Get("hid").IsNull()
	devices, err := Candidates(nil)
	if !hasHID {
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Candidates without WebHID: got err %v, want ErrUnavailable", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("Candidates with WebHID: %v", err)
	}
	t.Logf("candidates: %d", len(devices))
}
