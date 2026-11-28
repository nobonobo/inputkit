//go:build js

package main

import (
	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

// attachSources feeds the trackers from the DOM event
// sources. Device changes are not routed on the web in
// this sample; the reconcile timer covers them.
func attachSources(keys *keyboard.Tracker, mse *mouse.Tracker, onDeviceChange func(bool, string)) (func(), error) {
	detachKeys, err := keyboard.Attach(keys)
	if err != nil {
		return nil, err
	}
	detachMouse, err := mouse.Attach(mse)
	if err != nil {
		detachKeys()
		return nil, err
	}
	return func() {
		detachMouse()
		detachKeys()
	}, nil
}
