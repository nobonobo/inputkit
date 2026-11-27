package gamepad

import (
	"errors"
	"testing"
)

// Node has no Gamepad API: List is empty and Open
// reports not connected.
func TestListWithoutGamepads(t *testing.T) {
	infos, err := List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(infos) != 0 {
		t.Fatalf("List: got %v, want empty", infos)
	}
	if _, err := Open(0); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Open: got %v, want ErrNotConnected", err)
	}
}
