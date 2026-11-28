//go:build windows

package mouse

import "testing"

func TestAttachFailsOnWindows(t *testing.T) {
	// Windows has no self-contained source anymore; the
	// tracker is fed by the rawinput port.
	if _, err := Attach(NewTracker()); err == nil {
		t.Fatal("Attach succeeded on Windows; want an error pointing at rawinput")
	}
}
