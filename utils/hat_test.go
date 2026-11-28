package utils

import (
	"testing"

	"github.com/nobonobo/inputkit/hid"
)

func TestHatDirections(t *testing.T) {
	// up, down, left, right
	for _, c := range []struct {
		dir                   uint8
		up, down, left, right bool
	}{
		{0, true, false, false, false},
		{1, true, false, false, true},
		{2, false, false, false, true},
		{3, false, true, false, true},
		{4, false, true, false, false},
		{5, false, true, true, false},
		{6, false, false, true, false},
		{7, true, false, true, false},
		{hid.HatNeutral, false, false, false, false},
		{200, false, false, false, false},
	} {
		up, down, left, right := HatDirections(c.dir)
		if up != c.up || down != c.down || left != c.left || right != c.right {
			t.Errorf("dir %d: got (%v,%v,%v,%v), want (%v,%v,%v,%v)",
				c.dir, up, down, left, right, c.up, c.down, c.left, c.right)
		}
	}
}
