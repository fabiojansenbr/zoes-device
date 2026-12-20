package ios

import "testing"

func TestEveryTypedCharacterHasADOMKeyWithTheSameUsage(t *testing.T) {
	punctuation := map[rune]string{'-': "Minus", '=': "Equal", '[': "BracketLeft", ']': "BracketRight", '\\': "Backslash",
		';': "Semicolon", '\'': "Quote", '`': "Backquote", ',': "Comma", '.': "Period", '/': "Slash", ' ': "Space",
		'\n': "Enter", '\x1b': "Escape", '\b': "Backspace", '\t': "Tab"}
	for _, r := range unshifted {
		code, ok := punctuation[r]
		switch {
		case r >= '1' && r <= '9' || r == '0':
			code, ok = "Digit"+string(r), true
		case !ok:
			t.Errorf("%q has no DOM code in this test", r)
			continue
		}
		want, _ := usKey(r)
		if got, found := domKeys[code]; !found || got != want.code {
			t.Errorf("%s: got %#x (found %v), want %#x", code, got, found, want.code)
		}
	}
	for r := 'a'; r <= 'z'; r++ {
		want, _ := usKey(r)
		if got := domKeys["Key"+string(r-'a'+'A')]; got != want.code {
			t.Errorf("Key%c: got %#x, want %#x", r-'a'+'A', got, want.code)
		}
	}
}

func TestArrowsModifiersAndFunctionKeysHaveTheirUsages(t *testing.T) {
	for code, want := range map[string]uint64{"ArrowLeft": 0x50, "ArrowUp": 0x52, "ShiftLeft": 0xe1, "MetaRight": 0xe7,
		"F1": 0x3a, "F12": 0x45, "F13": 0x68, "F24": 0x73, "Numpad0": 0x62, "Numpad9": 0x61, "Delete": 0x4c} {
		if got := domKeys[code]; got != want {
			t.Errorf("%s: got %#x, want %#x", code, got, want)
		}
	}
}

func TestEachDOMKeyHasItsOwnUsage(t *testing.T) {
	seen := map[uint64]string{}
	for code, usage := range domKeys {
		if other, dup := seen[usage]; dup {
			t.Errorf("%s and %s both map to %#x", code, other, usage)
		}
		seen[usage] = code
	}
	if len(domKeys) < 100 {
		t.Errorf("only %d keys mapped", len(domKeys))
	}
}
