// Command keymousesample monitors the keyboard and
// mouse: it attaches the platform sources to the
// trackers and shows the live state until Ctrl+C.
//
// On Windows the source is a message-only window fed by
// Raw Input (the rawinput package's helper for windowless
// hosts): input arrives as window messages, scoped to
// this application, wheel included. On the web the DOM
// event sources feed the trackers instead.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/nobonobo/inputkit/keyboard"
	"github.com/nobonobo/inputkit/mouse"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "keymousesample:", err)
		os.Exit(1)
	}
}

func run() error {
	keys := keyboard.NewTracker()
	mse := mouse.NewTracker()
	stop, err := attachSources(keys, mse)
	if err != nil {
		return err
	}
	defer stop()
	fmt.Println("Monitoring keyboard and mouse. Ctrl+C to quit.")

	ctx, stop := signal.NotifyContext(context.Background(),
		os.Interrupt)
	defer stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Println()
			return nil
		case <-ticker.C:
			fmt.Printf("\r%s", statusLine(keys, mse))
		}
	}
}

// statusLine renders one frame of tracker state. The
// mouse Delta and Wheel reads consume the accumulators,
// so the values shown are per-frame (50 ms) amounts.
func statusLine(keys *keyboard.Tracker, mse *mouse.Tracker) string {
	var down []string
	for code := keyboard.Key(0); code <= 0xff; code++ {
		if keys.Down(code) {
			down = append(down, keyName(code))
		}
	}
	x, y := mse.Position()
	dx, dy := mse.Delta()
	wx, wy := mse.Wheel()
	var btns []string
	for _, b := range mouseButtons {
		if mse.Down(b.btn) {
			btns = append(btns, b.name)
		}
	}
	return fmt.Sprintf(
		"Keys: [%s]  Mouse: (%.0f, %.0f) d(%+.0f, %+.0f) wheel(%+.0f, %+.0f) [%s]   ",
		strings.Join(down, " "), x, y, dx, dy, wx, wy,
		strings.Join(btns, " "))
}

var mouseButtons = []struct {
	btn  mouse.Button
	name string
}{
	{mouse.Left, "Left"},
	{mouse.Right, "Right"},
	{mouse.Middle, "Middle"},
	{mouse.Back, "Back"},
	{mouse.Forward, "Forward"},
}

// keyName renders a key usage ID: letters, digits and
// F-keys come from their sequential usage ranges, the
// named specials from the table, anything else as hex.
func keyName(k keyboard.Key) string {
	switch {
	case k >= keyboard.KeyA && k <= keyboard.KeyZ:
		return string(rune('A' + byte(k-keyboard.KeyA)))
	case k >= keyboard.Key1 && k <= keyboard.Key0:
		if k == keyboard.Key0 {
			return "0"
		}
		return string(rune('1' + byte(k-keyboard.Key1)))
	case k >= keyboard.KeyF1 && k <= keyboard.KeyF12:
		return fmt.Sprintf("F%d", int(k-keyboard.KeyF1)+1)
	}
	if name, ok := keyNames[k]; ok {
		return name
	}
	return fmt.Sprintf("0x%02X", uint16(k))
}

var keyNames = map[keyboard.Key]string{
	keyboard.KeyEnter:        "Enter",
	keyboard.KeyEscape:       "Esc",
	keyboard.KeyBackspace:    "Backspace",
	keyboard.KeyTab:          "Tab",
	keyboard.KeySpace:        "Space",
	keyboard.KeyMinus:        "-",
	keyboard.KeyEqual:        "=",
	keyboard.KeyLeftBracket:  "[",
	keyboard.KeyRightBracket: "]",
	keyboard.KeyBackslash:    "\\",
	keyboard.KeySemicolon:    ";",
	keyboard.KeyQuote:        "'",
	keyboard.KeyGrave:        "`",
	keyboard.KeyComma:        ",",
	keyboard.KeyPeriod:       ".",
	keyboard.KeySlash:        "/",
	keyboard.KeyCapsLock:     "CapsLock",
	keyboard.KeyPrintScreen:  "PrintScreen",
	keyboard.KeyScrollLock:   "ScrollLock",
	keyboard.KeyPause:        "Pause",
	keyboard.KeyInsert:       "Insert",
	keyboard.KeyHome:         "Home",
	keyboard.KeyPageUp:       "PageUp",
	keyboard.KeyDelete:       "Delete",
	keyboard.KeyEnd:          "End",
	keyboard.KeyPageDown:     "PageDown",
	keyboard.KeyRight:        "Right",
	keyboard.KeyLeft:         "Left",
	keyboard.KeyDown:         "Down",
	keyboard.KeyUp:           "Up",
	keyboard.KeyNumLock:      "NumLock",
	keyboard.KeyLeftControl:  "LCtrl",
	keyboard.KeyLeftShift:    "LShift",
	keyboard.KeyLeftAlt:      "LAlt",
	keyboard.KeyLeftMeta:     "LMeta",
	keyboard.KeyRightControl: "RCtrl",
	keyboard.KeyRightShift:   "RShift",
	keyboard.KeyRightAlt:     "RAlt",
	keyboard.KeyRightMeta:    "RMeta",
}
