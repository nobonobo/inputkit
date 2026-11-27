//go:build windows

package hid

import (
	"testing"
	"unsafe"
)

// The caps mirrors must match the C structs exactly, or
// every field read past the header lands at a wrong offset.
func TestCapsStructSizes(t *testing.T) {
	if got := unsafe.Sizeof(hidpButtonCaps{}); got != 72 {
		t.Errorf("hidpButtonCaps size: got %d, want 72", got)
	}
	if got := unsafe.Sizeof(hidpValueCaps{}); got != 72 {
		t.Errorf("hidpValueCaps size: got %d, want 72", got)
	}
}

func TestDevicesSmoke(t *testing.T) {
	devices, err := Devices()
	if err != nil {
		t.Fatalf("Devices: %v", err)
	}
	t.Logf("registered devices present: %d", len(devices))
	for _, d := range devices {
		if d.Identity() == "" {
			t.Error("device with empty identity")
		}
	}
}

func TestRequestDeviceNoMatch(t *testing.T) {
	devices, err := RequestDevice([]Filter{{VendorID: 0xffff, ProductID: 0xffff}})
	if err != nil {
		t.Fatalf("RequestDevice: %v", err)
	}
	if len(devices) != 0 {
		t.Fatalf("RequestDevice matched %d devices for ffff:ffff", len(devices))
	}
	if isRegistered("ffff:ffff") {
		t.Error("no-match request registered an identity")
	}
}

func TestCandidatesNoMatch(t *testing.T) {
	devices, err := Candidates([]Filter{{VendorID: 0xffff, ProductID: 0xffff}})
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	if len(devices) != 0 {
		t.Fatalf("Candidates matched %d devices for ffff:ffff", len(devices))
	}
}

func TestCandidatesDoNotRegister(t *testing.T) {
	before := len(RegisteredIdentities())
	devices, err := Candidates(nil)
	if err != nil {
		t.Fatalf("Candidates: %v", err)
	}
	t.Logf("candidates present: %d", len(devices))
	if after := len(RegisteredIdentities()); after != before {
		t.Fatalf("Candidates changed the registry: %d -> %d", before, after)
	}
	for _, d := range devices {
		if d.Identity() == "" {
			t.Error("candidate with empty identity")
		}
	}
}
