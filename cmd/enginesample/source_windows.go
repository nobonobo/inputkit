//go:build windows

package main

import (
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
	"github.com/nobonobo/inputkit/rawinput"
)

// attachSources feeds the trackers from a message-only
// window running Raw Input on its own thread, and routes
// HID device changes to onDeviceChange.
func attachSources(keys *keyboard.Tracker, mse *mouse.Tracker, onDeviceChange func(bool, string)) (func(), error) {
	return rawinput.RunMessageWindow(rawinput.Config{
		Keyboards:      []*keyboard.Tracker{keys},
		Mice:           []*mouse.Tracker{mse},
		OnDeviceChange: onDeviceChange,
	})
}
