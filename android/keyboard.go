package android

import (
	"context"
	"encoding/binary"
	"strconv"
	"sync"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Keyboard = (*session)(nil)

type androidKey struct {
	code uint32
	// meta is a modifier's Android meta state flags (the generic bit and its side's), 0 for any other key.
	meta uint32
}

// domKeys maps KeyboardEvent.code to the Android keycode; the letters, digits, numpad digits and function keys are
// added in init.
var domKeys = map[string]androidKey{
	"Enter": {code: 66}, "NumpadEnter": {code: 160}, "Escape": {code: 111}, "Backspace": {code: 67}, "Tab": {code: 61},
	"Space": {code: 62}, "Delete": {code: 112}, "Insert": {code: 124}, "ContextMenu": {code: 82},
	"Home": {code: 122}, "End": {code: 123}, "PageUp": {code: 92}, "PageDown": {code: 93},
	"ArrowUp": {code: 19}, "ArrowDown": {code: 20}, "ArrowLeft": {code: 21}, "ArrowRight": {code: 22},
	"Minus": {code: 69}, "Equal": {code: 70}, "BracketLeft": {code: 71}, "BracketRight": {code: 72},
	"Backslash": {code: 73}, "Semicolon": {code: 74}, "Quote": {code: 75}, "Slash": {code: 76},
	"Backquote": {code: 68}, "Comma": {code: 55}, "Period": {code: 56},
	"NumpadAdd": {code: 157}, "NumpadSubtract": {code: 156}, "NumpadMultiply": {code: 155},
	"NumpadDivide": {code: 154}, "NumpadDecimal": {code: 158},
	"CapsLock": {code: 115}, "NumLock": {code: 143}, "ScrollLock": {code: 116},
	"ShiftLeft": {59, 0x1 | 0x40}, "ShiftRight": {60, 0x1 | 0x80},
	"AltLeft": {57, 0x2 | 0x10}, "AltRight": {58, 0x2 | 0x20},
	"ControlLeft": {113, 0x1000 | 0x2000}, "ControlRight": {114, 0x1000 | 0x4000},
	"MetaLeft": {117, 0x10000 | 0x20000}, "MetaRight": {118, 0x10000 | 0x40000},
}

func init() {
	for i := range 26 {
		domKeys["Key"+string(rune('A'+i))] = androidKey{code: uint32(29 + i)}
	}
	for i := range 10 {
		d := string(rune('0' + i))
		domKeys["Digit"+d] = androidKey{code: uint32(7 + i)}
		domKeys["Numpad"+d] = androidKey{code: uint32(144 + i)}
	}
	for i := range 12 {
		domKeys["F"+strconv.Itoa(i+1)] = androidKey{code: uint32(131 + i)}
	}
}

// encodeKey builds INJECT_KEYCODE for one key going down or up.
func encodeKey(code uint32, down bool, meta uint32) []byte {
	action := byte(actionUp)
	if down {
		action = actionDown
	}
	b := []byte{typeInjectKeycode, action}
	b = binary.BigEndian.AppendUint32(b, code)
	b = binary.BigEndian.AppendUint32(b, 0) // repeat
	return binary.BigEndian.AppendUint32(b, meta)
}

// modifiers tracks the modifier keys held, since scrcpy wants them in the meta state of the keys that follow.
type modifiers struct {
	mu   sync.Mutex
	down map[uint32]uint32 // keycode to meta flags
}

// apply records a key going down or up and returns the meta state to send with it.
func (m *modifiers) apply(k androidKey, down bool) uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if k.meta != 0 {
		if m.down == nil {
			m.down = map[uint32]uint32{}
		}
		if down {
			m.down[k.code] = k.meta
		} else {
			delete(m.down, k.code)
		}
	}
	var meta uint32
	for _, flags := range m.down {
		meta |= flags
	}
	return meta
}

func (s *session) Key(ctx context.Context, k device.Key) error {
	key, ok := domKeys[k.Code]
	if !ok {
		return nil
	}
	return s.send(ctx, encodeKey(key.code, k.Down, s.mods.apply(key, k.Down)))
}
