// Package utils collects small shared helpers for
// the inputkit packages and for the device
// implementations built on them.
package utils

// Offsets of the hat-derived buttons relative to
// the start of the hat group in a device's Buttons
// result, in the order implementations place them.
const (
	HatUp = iota
	HatDown
	HatLeft
	HatRight
)

// HatDirections splits a hat direction — the hid
// decoder's 0..7 around the dial, with
// hid.HatNeutral when centred — into the four
// direction buttons a hat is distributed to.
// Diagonals press two buttons at once; the neutral
// position and out-of-range values press none.
func HatDirections(dir uint8) (up, down, left, right bool) {
	switch dir {
	case 0:
		up = true
	case 1:
		up, right = true, true
	case 2:
		right = true
	case 3:
		down, right = true, true
	case 4:
		down = true
	case 5:
		down, left = true, true
	case 6:
		left = true
	case 7:
		up, left = true, true
	}
	return
}
