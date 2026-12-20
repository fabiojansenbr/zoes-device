package ios

const leftShift = 0xe1

type keystroke struct {
	code  uint64
	shift bool
}

const (
	unshifted = "1234567890\n\x1b\b\t -=[]\\;'`,./"
	shifted   = "!@#$%^&*()\n\x1b\b\t _+{}|:\"~<>?"
)

// usKey is the HID usage of r on a US keyboard (HID Usage Tables, keyboard page 0x07).
func usKey(r rune) (keystroke, bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return keystroke{code: 0x04 + uint64(r-'a')}, true
	case r >= 'A' && r <= 'Z':
		return keystroke{code: 0x04 + uint64(r-'A'), shift: true}, true
	}
	codes := []uint64{0x1e, 0x1f, 0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f, 0x30, 0x31, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38}
	for i, c := range unshifted {
		if c == r {
			return keystroke{code: codes[i]}, true
		}
	}
	for i, c := range shifted {
		if c == r {
			return keystroke{code: codes[i], shift: true}, true
		}
	}
	return keystroke{}, false
}
