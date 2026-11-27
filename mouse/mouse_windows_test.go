//go:build windows

package mouse

import (
	"testing"
	"time"
)

func TestAttachSmoke(t *testing.T) {
	tracker := NewTracker()
	detach, err := Attach(tracker)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	detach()
	if tracker.Down(Left) {
		t.Fatal("Left down after detach (tracker should be cleared)")
	}
}
