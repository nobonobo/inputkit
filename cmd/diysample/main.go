// Command diysample opens the DIY Steering
// Controller and keeps printing its steering value
// until Ctrl+C is pressed.
//
// Usage:
//
//	diysample
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/nobonobo/inputkit/devices/diysteering"
	"github.com/nobonobo/inputkit/hid"
)

func main() {
	found, err := hid.RequestDevice([]hid.Filter{
		{VendorID: 0x2e8a, ProductID: 0x000a},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "diysample:", err)
		os.Exit(1)
	}
	if len(found) == 0 {
		fmt.Fprintln(os.Stderr, "diysample: DIY Steering Controller not found")
		os.Exit(1)
	}
	dev := found[0]
	defer dev.Close()
	controller := diysteering.New(dev)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	fmt.Println("steering (Ctrl+C to quit):")
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Println()
			return
		case <-tick.C:
			axes := controller.Axes()
			if len(axes) > diysteering.AxisY {
				fmt.Printf("\rsteering: %+.4f   ", axes[diysteering.AxisY])
			}
		}
	}
}
