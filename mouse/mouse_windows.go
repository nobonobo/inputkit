//go:build windows

package mouse

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows source: a sampler goroutine polls GetCursorPos
// for the absolute position and GetAsyncKeyState for the
// buttons; relative movement is derived from position
// changes between samples. The wheel cannot be sampled
// this way (Windows offers no polling API for it), so on
// Windows the wheel accumulator is fed by the host app
// forwarding wheel events to Tracker.AddWheel.

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
)

type point struct {
	X, Y int32
}

var buttonVKs = [buttonCount]int32{
	Left:    0x01, // VK_LBUTTON
	Right:   0x02, // VK_RBUTTON
	Middle:  0x04, // VK_MBUTTON
	Back:    0x05, // VK_XBUTTON1
	Forward: 0x06, // VK_XBUTTON2
}

func vkDown(vk int32) bool {
	ret, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return ret&0x8000 != 0
}

type sampler struct {
	tracker *Tracker
	last    point
	hasLast bool
}

func (s *sampler) sample() {
	var p point
	ret, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	if ret != 0 {
		if s.hasLast {
			s.tracker.AddDelta(float64(p.X-s.last.X), float64(p.Y-s.last.Y))
		}
		s.last = p
		s.hasLast = true
		s.tracker.SetPosition(float64(p.X), float64(p.Y))
	}
	for b := Button(0); b < buttonCount; b++ {
		s.tracker.SetButton(b, vkDown(buttonVKs[b]))
	}
}

// Attach starts a goroutine sampling the mouse state at
// roughly 120 Hz and feeding the tracker. The returned
// detach function stops the sampler and clears the tracker.
func Attach(t *Tracker) (detach func(), err error) {
	s := &sampler{tracker: t}
	s.sample()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(8 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				s.sample()
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		t.Reset()
	}, nil
}
