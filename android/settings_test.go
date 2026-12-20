package android

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

func TestSettingsListInTheOrderToShow(t *testing.T) {
	var keys []string
	for _, st := range (&session{}).Settings() {
		keys = append(keys, st.Key)
	}
	want := "appearance text_size increase_contrast reduce_motion show_borders color_filter"
	if got := strings.Join(keys, " "); got != want {
		t.Fatalf("got %s", got)
	}
}

func TestSettingsAreReadFromTheScriptsOutput(t *testing.T) {
	out := `appearance=Night mode: yes
text_size=1.15
increase_contrast=1
reduce_motion=0.0 0.0 0.0
show_borders=true
color_filter=1 12
`
	want := map[string]string{
		"appearance": "dark", "text_size": "1.15", "increase_contrast": "on",
		"reduce_motion": "on", "show_borders": "on", "color_filter": "green_red",
	}
	if got := parseSettings(out); !maps.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestUnsetSettingsReadAsTheirDefaults(t *testing.T) {
	out := `appearance=Night mode: no
text_size=null
increase_contrast=null
reduce_motion=null 1.0 null
show_borders=
color_filter=null null
`
	want := map[string]string{
		"appearance": "light", "text_size": "1.0", "increase_contrast": "off",
		"reduce_motion": "off", "show_borders": "off", "color_filter": "none",
	}
	if got := parseSettings(out); !maps.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestASettingThatCantBeReadIsLeftOut(t *testing.T) {
	out := "appearance=Night mode: auto\ntext_size=huge\nincrease_contrast=1\ncolor_filter=1 99\n"
	got := parseSettings(out)
	if !maps.Equal(got, map[string]string{"increase_contrast": "on"}) {
		t.Fatalf("got %v", got)
	}
}

func TestATextScaleBetweenStepsReadsAsTheNearest(t *testing.T) {
	for in, want := range map[float64]string{0.5: "0.85", 1.1: "1.15", 1.65: "1.5", 3: "2.0"} {
		if got := nearestScale(in); got != want {
			t.Errorf("%v: got %s, want %s", in, got, want)
		}
	}
}

func TestEverySettingOptionHasAScript(t *testing.T) {
	for _, st := range (&session{}).Settings() {
		values := []string{"on", "off"}
		if st.Kind != device.Toggle {
			values = values[:0]
			for _, o := range st.Options {
				values = append(values, o.Value)
			}
		}
		for _, v := range values {
			if _, err := setScript(st.Key, v); err != nil {
				t.Errorf("%s=%s: %v", st.Key, v, err)
			}
		}
	}
}

func TestEachSettingValueIsAppliedByItsOwnScript(t *testing.T) {
	for _, c := range []struct{ key, value, want string }{
		{"appearance", "dark", "cmd uimode night yes"},
		{"text_size", "1.3", "settings put system font_scale 1.3"},
		{"increase_contrast", "off", "settings put secure high_text_contrast_enabled 0"},
		{"show_borders", "on", "setprop debug.layout true; " + layoutBoundsPoke},
		{"color_filter", "none", "settings put secure accessibility_display_daltonizer_enabled 0"},
		{"color_filter", "blue_yellow", "settings put secure accessibility_display_daltonizer 13; settings put secure accessibility_display_daltonizer_enabled 1"},
	} {
		if got, err := setScript(c.key, c.value); err != nil || got != c.want {
			t.Errorf("%s=%s: got %q, %v; want %q", c.key, c.value, got, err, c.want)
		}
	}
	if got, _ := setScript("reduce_motion", "on"); !strings.HasSuffix(got, "settings put global $k 0; done") {
		t.Errorf("reduce_motion on: %q", got)
	}
}

func TestASettingValueThatIsntListedIsRefused(t *testing.T) {
	for _, c := range []struct{ key, value string }{
		{"appearance", "auto"}, {"text_size", "1.3; reboot"}, {"show_borders", "yes"},
		{"color_filter", "1"}, {"nope", "on"},
	} {
		if _, err := setScript(c.key, c.value); !errors.Is(err, device.ErrUnsupported) {
			t.Errorf("%s=%s: got %v", c.key, c.value, err)
		}
	}
}
