package android

import (
	"encoding/binary"
	"testing"
)

func TestAKeyDownEncodesAsInjectKeycode(t *testing.T) {
	got := encodeKey(29, true, 0x1000|0x2000)
	if len(got) != 14 || got[0] != typeInjectKeycode || got[1] != actionDown {
		t.Fatalf("got % x", got)
	}
	if code := binary.BigEndian.Uint32(got[2:]); code != 29 {
		t.Errorf("keycode %d", code)
	}
	if meta := binary.BigEndian.Uint32(got[10:]); meta != 0x3000 {
		t.Errorf("meta %#x", meta)
	}
	if up := encodeKey(29, false, 0); up[1] != actionUp {
		t.Errorf("up action %d", up[1])
	}
}

func TestDOMCodesMapToAndroidKeycodes(t *testing.T) {
	for code, want := range map[string]uint32{
		"KeyA": 29, "KeyZ": 54, "Digit0": 7, "Digit9": 16, "Numpad0": 144, "F1": 131, "F12": 142,
		"Enter": 66, "Escape": 111, "Backspace": 67, "ArrowLeft": 21, "ArrowDown": 20, "ShiftLeft": 59,
	} {
		if got, ok := domKeys[code]; !ok || got.code != want {
			t.Errorf("%s: got %+v, want %d", code, got, want)
		}
	}
	if _, ok := domKeys["IntlRo"]; ok {
		t.Error("an unknown code has a key")
	}
}

func TestHeldModifiersRideAlongUntilReleased(t *testing.T) {
	var m modifiers
	shift, ctrl := domKeys["ShiftLeft"], domKeys["ControlRight"]
	letter := domKeys["KeyA"]
	if got := m.apply(letter, true); got != 0 {
		t.Fatalf("no modifier: %#x", got)
	}
	m.apply(shift, true)
	if got := m.apply(ctrl, true); got != 0x1|0x40|0x1000|0x4000 {
		t.Fatalf("shift and ctrl: %#x", got)
	}
	if got := m.apply(letter, true); got != 0x1|0x40|0x1000|0x4000 {
		t.Fatalf("a letter under both: %#x", got)
	}
	if got := m.apply(shift, false); got != 0x1000|0x4000 {
		t.Fatalf("shift released: %#x", got)
	}
	if got := m.apply(ctrl, false); got != 0 {
		t.Fatalf("all released: %#x", got)
	}
}

func TestTwoSidesOfAModifierKeepTheGenericBitUntilBothAreUp(t *testing.T) {
	var m modifiers
	m.apply(domKeys["ShiftLeft"], true)
	m.apply(domKeys["ShiftRight"], true)
	if got := m.apply(domKeys["ShiftLeft"], false); got != 0x1|0x80 {
		t.Fatalf("one side up: %#x", got)
	}
}
