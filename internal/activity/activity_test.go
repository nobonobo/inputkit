package activity

import (
	"testing"
	"time"
)

func TestWindow(t *testing.T) {
	var tr Tracker
	now := time.Now()
	if tr.Active(now) {
		t.Fatal("active before any input")
	}
	tr.Mark()
	if !tr.Active(now) {
		t.Fatal("inactive right after input")
	}
	if !tr.Active(now.Add(Window - time.Second)) {
		t.Fatal("inactive inside the window")
	}
	if tr.Active(now.Add(Window + time.Second)) {
		t.Fatal("active past the window")
	}
	tr.Reset()
	if tr.Active(now) {
		t.Fatal("active after reset")
	}
}
