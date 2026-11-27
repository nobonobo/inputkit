//go:build !windows && !js

package hid

// Only the Windows and WASM backends exist so far
// (hid_windows.go, hid_js.go).

// Devices has no implementation on this platform.
func Devices() ([]*Device, error) { return nil, ErrUnsupported }

func Candidates(filters []Filter) ([]*Device, error) { return nil, ErrUnsupported }

// RequestDevice has no implementation on this platform.
func RequestDevice(filters []Filter) ([]*Device, error) {
	return nil, ErrUnsupported
}

type deviceOS struct{}

func (d *deviceOS) open() error   { return ErrUnsupported }
func (d *deviceOS) close() error  { return ErrUnsupported }
func (d *deviceOS) forget() error { return ErrUnsupported }

func (d *deviceOS) sendReport(reportID uint8, data []byte) error {
	return ErrUnsupported
}

func (d *deviceOS) sendFeatureReport(reportID uint8, data []byte) error {
	return ErrUnsupported
}

func (d *deviceOS) receiveFeatureReport(reportID uint8) ([]byte, error) {
	return nil, ErrUnsupported
}

func (d *deviceOS) collections() []Collection { return nil }
