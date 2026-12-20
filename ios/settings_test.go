package ios

import (
	"reflect"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

func TestSettingsListInTheOrderAPageShowsThem(t *testing.T) {
	var keys []string
	for _, st := range (&session{}).Settings() {
		keys = append(keys, st.Key)
	}
	want := []string{"appearance", "text_size", "increase_contrast", "reduce_motion", "show_borders", "reduce_transparency", "voiceover", "color_filter"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("got %v", keys)
	}
}

func TestTextSizeHasTwelveSteps(t *testing.T) {
	sizes := (&session{}).Settings()[1]
	if sizes.Kind != device.Steps || len(sizes.Options) != 12 || sizes.Options[0].Label != "XS" || sizes.Options[11].Label != "AX5" {
		t.Fatalf("got %+v", sizes)
	}
}

func TestSimctlValuesAreNormalised(t *testing.T) {
	for _, c := range []struct{ key, out, want string }{
		{"appearance", "dark", "dark"},
		{"text_size", "extra-Small", "extra-small"},
		{"text_size", "accessibility-extra-extra-extra-large", "accessibility-extra-extra-extra-large"},
		{"increase_contrast", "enabled", "on"},
		{"increase_contrast", "disabled", "off"},
	} {
		if got, ok := simctlValue(c.key, c.out); !ok || got != c.want {
			t.Errorf("%s %q: got %q, %v", c.key, c.out, got, ok)
		}
	}
	for _, c := range [][2]string{{"appearance", "unsupported"}, {"text_size", "unspecified"}, {"increase_contrast", ""}} {
		if got, ok := simctlValue(c[0], c[1]); ok {
			t.Errorf("%s %q: read as %q", c[0], c[1], got)
		}
	}
}

func TestHelperStatusMapsToSettingKeysAndDropsWhatItDoesntKnow(t *testing.T) {
	got := parseAXStatus([]byte(`{"reduce-motion":"on","show-borders":"off","reduce-transparency":"off","voiceover":"off","color-filter":"red-green","liquid-glass":"clear"}`))
	want := map[string]string{"reduce_motion": "on", "show_borders": "off", "reduce_transparency": "off", "voiceover": "off", "color_filter": "red_green"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if got := parseAXStatus([]byte(`{"reduce-motion":"maybe","color-filter":"sepia"}`)); len(got) != 0 {
		t.Errorf("odd values kept: %v", got)
	}
	if got := parseAXStatus([]byte(`not json`)); got != nil {
		t.Errorf("got %v", got)
	}
}

func TestASettingTakesOnlyTheValuesItLists(t *testing.T) {
	s := &session{}
	if err := s.SetSetting(t.Context(), "appearance", "sepia"); err == nil {
		t.Error("appearance took sepia")
	}
	if err := s.SetSetting(t.Context(), "voiceover", "maybe"); err == nil {
		t.Error("voiceover took maybe")
	}
	if err := s.SetSetting(t.Context(), "brightness", "on"); err != device.ErrUnsupported {
		t.Errorf("unknown key: %v", err)
	}
}
