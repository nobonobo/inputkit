// Command padsample monitors one gamepad: it lists
// the connected pads, lets you pick one, then shows
// its axes and buttons live until Ctrl+C. While it
// runs, LB drives the strong (left) rumble motor and
// RB drives the weak (right) one.
package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/nobonobo/inputkit/gamepad"
)

// buttonNames labels the standard button indices.
var buttonNames = []string{
	"A", "B", "X", "Y", "LB", "RB", "LT", "RT",
	"Back", "Start", "LS", "RS", "Up", "Down",
	"Left", "Right", "Guide",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "padsample:", err)
		os.Exit(1)
	}
}

func run() error {
	infos, err := gamepad.List()
	if err != nil {
		return err
	}
	if len(infos) == 0 {
		return fmt.Errorf("no gamepads connected")
	}
	fmt.Println("Connected gamepads:")
	for i, info := range infos {
		fmt.Printf("  %d: [index %d] %s\n", i+1, info.Index, info.ID)
	}
	fmt.Printf("Select [1-%d]: ", len(infos))
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	sel, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || sel < 1 || sel > len(infos) {
		return fmt.Errorf("invalid selection %q", strings.TrimSpace(line))
	}
	pad, err := gamepad.Open(infos[sel-1].Index)
	if err != nil {
		return err
	}
	defer pad.Close()
	fmt.Printf("Monitoring %s (index %d). Ctrl+C to quit.\n",
		pad.ID(), pad.Index())

	ctx, stop := signal.NotifyContext(context.Background(),
		os.Interrupt)
	defer stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	var lastStrong, lastWeak float32
	for {
		select {
		case <-ctx.Done():
			_ = pad.SetRumble(0, 0)
			fmt.Println()
			return nil
		case <-ticker.C:
			buttons := pad.Buttons()
			var strong, weak float32
			if buttons[gamepad.ButtonLB] {
				strong = 1
			}
			if buttons[gamepad.ButtonRB] {
				weak = 1
			}
			if strong != lastStrong || weak != lastWeak {
				_ = pad.SetRumble(strong, weak)
				lastStrong, lastWeak = strong, weak
			}
			fmt.Printf("\r%s", statusLine(pad))
		}
	}
}

// statusLine renders one frame of pad state.
func statusLine(pad *gamepad.Pad) string {
	if !pad.Connected() {
		return "disconnected                              "
	}
	axes := pad.Axes()
	buttons := pad.Buttons()
	values := pad.ButtonValues()
	var pressed []string
	for i, down := range buttons {
		if down && i < len(buttonNames) {
			pressed = append(pressed, buttonNames[i])
		}
	}
	return fmt.Sprintf(
		"LX %+.2f LY %+.2f RX %+.2f RY %+.2f  LT %.0f%% RT %.0f%%  [%s]   ",
		axes[0], axes[1], axes[2], axes[3],
		values[gamepad.ButtonLT]*100,
		values[gamepad.ButtonRT]*100,
		strings.Join(pressed, " "))
}
