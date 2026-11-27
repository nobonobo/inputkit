//go:build !windows && !js

package mouse

// Only the Windows and WASM sources exist so far
// (mouse_windows.go, mouse_js.go).

// Attach has no implementation on this platform.
func Attach(t *Tracker) (detach func(), err error) {
	return nil, ErrUnsupported
}
