package android

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Settings = (*session)(nil)

// textScales are the font scales Android's settings offer, the larger ones as the accessibility sizes.
var textScales = []device.Option{
	{Value: "0.85", Label: "S"},
	{Value: "1.0", Label: "M"},
	{Value: "1.15", Label: "L"},
	{Value: "1.3", Label: "XL"},
	{Value: "1.5", Label: "XXL"},
	{Value: "1.8", Label: "AX1"},
	{Value: "2.0", Label: "AX2"},
}

// colorFilters maps each option to the display daltonizer it turns on. Android's modes are protanomaly 11,
// deuteranomaly 12 and tritanomaly 13, and 0 turns the screen to grays.
var colorFilters = []struct {
	option device.Option
	mode   string
}{
	{device.Option{Value: "grayscale", Label: "Grayscale"}, "0"},
	{device.Option{Value: "red_green", Label: "Red/Green"}, "11"},
	{device.Option{Value: "green_red", Label: "Green/Red"}, "12"},
	{device.Option{Value: "blue_yellow", Label: "Blue/Yellow"}, "13"},
}

func colorFilterOptions() []device.Option {
	opts := []device.Option{{Value: "none", Label: "None"}}
	for _, f := range colorFilters {
		opts = append(opts, f.option)
	}
	return opts
}

func (s *session) Settings() []device.Setting {
	return []device.Setting{
		{Key: "appearance", Label: "Appearance", Kind: device.Choice, Options: []device.Option{{Value: "light", Label: "Light"}, {Value: "dark", Label: "Dark"}}},
		{Key: "text_size", Label: "Text size", Kind: device.Steps, Options: textScales},
		{Key: "increase_contrast", Label: "High contrast text", Kind: device.Toggle},
		{Key: "reduce_motion", Label: "Remove animations", Kind: device.Toggle},
		{Key: "show_borders", Label: "Show layout bounds", Kind: device.Toggle},
		{Key: "color_filter", Label: "Color correction", Kind: device.Choice, Options: colorFilterOptions()},
	}
}

// readSettingsScript prints one "key=raw values" line per setting; parseSettings turns them into values.
const readSettingsScript = `echo appearance=$(cmd uimode night)
echo text_size=$(settings get system font_scale)
echo increase_contrast=$(settings get secure high_text_contrast_enabled)
echo reduce_motion=$(settings get global window_animation_scale) $(settings get global transition_animation_scale) $(settings get global animator_duration_scale)
echo show_borders=$(getprop debug.layout)
echo color_filter=$(settings get secure accessibility_display_daltonizer_enabled) $(settings get secure accessibility_display_daltonizer)`

func (s *session) ReadSettings(ctx context.Context) (map[string]string, error) {
	out, err := adbShell(ctx, s.info.ID, readSettingsScript)
	if err != nil {
		return nil, err
	}
	return parseSettings(string(out)), nil
}

// parseSettings leaves out a setting whose raw value it can't make sense of.
func parseSettings(out string) map[string]string {
	values := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if v, ok := settingValue(key, strings.Fields(raw)); ok {
			values[key] = v
		}
	}
	return values
}

func settingValue(key string, raw []string) (string, bool) {
	first := ""
	if len(raw) > 0 {
		first = raw[0]
	}
	switch key {
	case "appearance":
		// "Night mode: yes"; "auto" depends on the hour, so it names no choice.
		switch strings.Join(raw, " ") {
		case "Night mode: yes":
			return "dark", true
		case "Night mode: no":
			return "light", true
		}
	case "text_size":
		if first == "null" {
			return "1.0", true
		}
		if scale, err := strconv.ParseFloat(first, 64); err == nil {
			return nearestScale(scale), true
		}
	case "increase_contrast", "show_borders":
		return onOff(first == "1" || first == "true"), true
	case "reduce_motion":
		return onOff(len(raw) == 3 && !slices.ContainsFunc(raw, func(v string) bool { return !isZero(v) })), true
	case "color_filter":
		if len(raw) != 2 {
			return "", false
		}
		if raw[0] != "1" {
			return "none", true
		}
		for _, f := range colorFilters {
			if f.mode == raw[1] {
				return f.option.Value, true
			}
		}
	}
	return "", false
}

func isZero(v string) bool {
	f, err := strconv.ParseFloat(v, 64)
	return err == nil && f == 0
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func nearestScale(scale float64) string {
	best, gap := textScales[0].Value, math.Inf(1)
	for _, o := range textScales {
		v, _ := strconv.ParseFloat(o.Value, 64)
		if d := math.Abs(v - scale); d < gap {
			best, gap = o.Value, d
		}
	}
	return best
}

// layoutBoundsPoke makes the window manager read debug.layout again; it is the "system property changed" call that
// the developer options screen sends after toggling the property.
const layoutBoundsPoke = "service call activity 1599295570"

func (s *session) SetSetting(ctx context.Context, key, value string) error {
	script, err := setScript(key, value)
	if err != nil {
		return err
	}
	_, err = adbShell(ctx, s.info.ID, script)
	return err
}

// setScript is the shell script that applies a value to a setting.
func setScript(key, value string) (string, error) {
	bad := fmt.Errorf("%w: no setting %q with value %q", device.ErrUnsupported, key, value)
	on := value == "on"
	toggle := on || value == "off"
	switch key {
	case "appearance":
		switch value {
		case "light":
			return "cmd uimode night no", nil
		case "dark":
			return "cmd uimode night yes", nil
		}
	case "text_size":
		if slices.ContainsFunc(textScales, func(o device.Option) bool { return o.Value == value }) {
			return "settings put system font_scale " + value, nil
		}
	case "increase_contrast":
		if toggle {
			return "settings put secure high_text_contrast_enabled " + bit(on), nil
		}
	case "reduce_motion":
		if toggle {
			scale := "1.0"
			if on {
				scale = "0"
			}
			return "for k in window_animation_scale transition_animation_scale animator_duration_scale; do settings put global $k " + scale + "; done", nil
		}
	case "show_borders":
		if toggle {
			return "setprop debug.layout " + strconv.FormatBool(on) + "; " + layoutBoundsPoke, nil
		}
	case "color_filter":
		if value == "none" {
			return "settings put secure accessibility_display_daltonizer_enabled 0", nil
		}
		for _, f := range colorFilters {
			if f.option.Value == value {
				return "settings put secure accessibility_display_daltonizer " + f.mode + "; settings put secure accessibility_display_daltonizer_enabled 1", nil
			}
		}
	}
	return "", bad
}

func bit(on bool) string {
	if on {
		return "1"
	}
	return "0"
}
