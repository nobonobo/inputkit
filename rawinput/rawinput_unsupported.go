//go:build !windows

package rawinput

// Port is the message-forwarding entry point. On
// non-Windows platforms it exists only so hosts compile
// everywhere; Register and RunMessageWindow fail with
// ErrUnsupported.
type Port struct{}

// Register is unsupported off Windows.
func Register(hwnd uintptr, cfg Config) (*Port, error) {
	return nil, ErrUnsupported
}

// HandleMessage consumes nothing off Windows.
func (p *Port) HandleMessage(msg uint32, wParam, lParam uintptr) bool {
	return false
}

// Close is a no-op off Windows.
func (p *Port) Close() error { return nil }

// RunMessageWindow is unsupported off Windows.
func RunMessageWindow(cfg Config) (stop func(), err error) {
	return nil, ErrUnsupported
}
