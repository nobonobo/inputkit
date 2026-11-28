//go:build !windows && !js

package main

import (
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

// attachSources has no source on this platform yet;
// keyboard.Attach reports ErrUnsupported.
func attachSources(keys *keyboard.Tracker, mse *mouse.Tracker, onDeviceChange func(bool, string)) (func(), error) {
	detach, err := keyboard.Attach(keys)
	if err != nil {
		return nil, err
	}
	return detach, nil
}
