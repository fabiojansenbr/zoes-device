package ios

import (
	"context"
	"strconv"

	"github.com/mingo023/zoes-device/device"
	pb "github.com/mingo023/zoes-device/internal/idbpb"
)

var _ device.Keyboard = (*session)(nil)

// domKeys maps a DOM KeyboardEvent.code to its HID usage on the keyboard page (0x07).
var domKeys = buildDOMKeys()

func buildDOMKeys() map[string]uint64 {
	keys := map[string]uint64{
		"Enter": 0x28, "Escape": 0x29, "Backspace": 0x2a, "Tab": 0x2b, "Space": 0x2c,
		"Minus": 0x2d, "Equal": 0x2e, "BracketLeft": 0x2f, "BracketRight": 0x30, "Backslash": 0x31,
		"Semicolon": 0x33, "Quote": 0x34, "Backquote": 0x35, "Comma": 0x36, "Period": 0x37, "Slash": 0x38,
		"CapsLock": 0x39, "PrintScreen": 0x46, "ScrollLock": 0x47, "Pause": 0x48,
		"Insert": 0x49, "Home": 0x4a, "PageUp": 0x4b, "Delete": 0x4c, "End": 0x4d, "PageDown": 0x4e,
		"ArrowRight": 0x4f, "ArrowLeft": 0x50, "ArrowDown": 0x51, "ArrowUp": 0x52,
		"NumLock": 0x53, "NumpadDivide": 0x54, "NumpadMultiply": 0x55, "NumpadSubtract": 0x56, "NumpadAdd": 0x57,
		"NumpadEnter": 0x58, "NumpadDecimal": 0x63, "IntlBackslash": 0x64, "ContextMenu": 0x65,
		"ControlLeft": 0xe0, "ShiftLeft": 0xe1, "AltLeft": 0xe2, "MetaLeft": 0xe3,
		"ControlRight": 0xe4, "ShiftRight": 0xe5, "AltRight": 0xe6, "MetaRight": 0xe7,
	}
	for i := range 26 {
		keys["Key"+string(rune('A'+i))] = 0x04 + uint64(i)
	}
	for i := range 9 {
		keys["Digit"+strconv.Itoa(i+1)] = 0x1e + uint64(i)
		keys["Numpad"+strconv.Itoa(i+1)] = 0x59 + uint64(i)
	}
	keys["Digit0"], keys["Numpad0"] = 0x27, 0x62
	for i := range 12 {
		keys["F"+strconv.Itoa(i+1)] = 0x3a + uint64(i)
		keys["F"+strconv.Itoa(i+13)] = 0x68 + uint64(i)
	}
	return keys
}

// Key ignores a code that has no key here.
func (s *session) Key(ctx context.Context, k device.Key) error {
	code, ok := domKeys[k.Code]
	if !ok {
		return nil
	}
	dir := pb.HIDEvent_UP
	if k.Down {
		dir = pb.HIDEvent_DOWN
	}
	return s.key(code, dir)
}
