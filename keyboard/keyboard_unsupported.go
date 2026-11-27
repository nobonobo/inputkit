//go:build !windows && !js

package keyboard

// Only the Windows and WASM sources exist so far
// (keyboard_windows.go, keyboard_js.go).

// Attach has no implementation on this platform.
func Attach(t *Tracker) (detach func(), err error) {
	return nil, ErrUnsupported
}
