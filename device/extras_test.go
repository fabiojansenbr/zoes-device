package device

import "testing"

func TestAllowedTakesOnlyValuesASettingLists(t *testing.T) {
	list := []Setting{
		{Key: "appearance", Kind: Choice, Options: []Option{{Value: "light"}, {Value: "dark"}}},
		{Key: "reduce_motion", Kind: Toggle},
	}
	for _, c := range []struct {
		key, value string
		want       bool
	}{
		{"appearance", "dark", true},
		{"appearance", "dark; rm -rf /", false},
		{"reduce_motion", "on", true},
		{"reduce_motion", "1", false},
		{"voiceover", "on", false},
	} {
		if got := Allowed(list, c.key, c.value); got != c.want {
			t.Errorf("Allowed(%q, %q) = %v", c.key, c.value, got)
		}
	}
}
