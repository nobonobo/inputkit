//go:build windows

package main

import (
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
	"github.com/nobonobo/inputkit/rawinput"
)

// attachSources feeds the trackers from a message-only
// window running Raw Input on its own thread — the
// windowless-host helper from the rawinput package.
func attachSources(keys *keyboard.Tracker, mse *mouse.Tracker) (func(), error) {
	return rawinput.RunMessageWindow(rawinput.Config{
		Keyboards: []*keyboard.Tracker{keys},
		Mice:      []*mouse.Tracker{mse},
	})
}
