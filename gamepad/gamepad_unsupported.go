//go:build !windows && !js

package gamepad

// List is unsupported on this platform.
func List() ([]Info, error) { return nil, ErrUnsupported }

// Open is unsupported on this platform.
func Open(index int) (*Pad, error) { return nil, ErrUnsupported }
