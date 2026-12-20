package ios

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Settings = (*session)(nil)

// contentSizes are `simctl ui content_size` categories, smallest first, with the labels a page shows.
var contentSizes = []device.Option{
	{Value: "extra-small", Label: "XS"},
	{Value: "small", Label: "S"},
	{Value: "medium", Label: "M"},
	{Value: "large", Label: "L"},
	{Value: "extra-large", Label: "XL"},
	{Value: "extra-extra-large", Label: "XXL"},
	{Value: "extra-extra-extra-large", Label: "XXXL"},
	{Value: "accessibility-medium", Label: "AX1"},
	{Value: "accessibility-large", Label: "AX2"},
	{Value: "accessibility-extra-large", Label: "AX3"},
	{Value: "accessibility-extra-extra-large", Label: "AX4"},
	{Value: "accessibility-extra-extra-extra-large", Label: "AX5"},
}

var colorFilters = []device.Option{
	{Value: "none", Label: "None"},
	{Value: "grayscale", Label: "Grayscale"},
	{Value: "red_green", Label: "Red/Green"},
	{Value: "green_red", Label: "Green/Red"},
	{Value: "blue_yellow", Label: "Blue/Yellow"},
}

var settingList = []device.Setting{
	{Key: "appearance", Label: "Appearance", Kind: device.Choice, Options: []device.Option{{Value: "light", Label: "Light"}, {Value: "dark", Label: "Dark"}}},
	{Key: "text_size", Label: "Text size", Kind: device.Steps, Options: contentSizes},
	{Key: "increase_contrast", Label: "Increase contrast", Kind: device.Toggle},
	{Key: "reduce_motion", Label: "Reduce motion", Kind: device.Toggle},
	{Key: "show_borders", Label: "Button shapes", Kind: device.Toggle},
	{Key: "reduce_transparency", Label: "Reduce transparency", Kind: device.Toggle},
	{Key: "voiceover", Label: "VoiceOver", Kind: device.Toggle},
	{Key: "color_filter", Label: "Color filter", Kind: device.Choice, Options: colorFilters},
}

// axKeys maps the settings only the in-simulator helper can reach to its keys; a color filter's values differ the
// same way, with hyphens where ours have underscores.
var axKeys = map[string]string{
	"reduce_motion":       "reduce-motion",
	"show_borders":        "show-borders",
	"reduce_transparency": "reduce-transparency",
	"voiceover":           "voiceover",
	"color_filter":        "color-filter",
}

func (s *session) Settings() []device.Setting { return settingList }

func (s *session) simctlUI(ctx context.Context, args ...string) (string, error) {
	out, err := output(ctx, nil, "xcrun", append([]string{"simctl", "ui", s.info.ID}, args...)...)
	return strings.TrimSpace(string(out)), err
}

// simctlVerb is the `simctl ui` subcommand of a setting.
func simctlVerb(key string) string {
	if key == "text_size" {
		return "content_size"
	}
	return key
}

func (s *session) axHelperRun(ctx context.Context, args ...string) ([]byte, error) {
	bin, err := axHelper(ctx)
	if err != nil {
		return nil, err
	}
	return output(ctx, nil, "xcrun", append([]string{"simctl", "spawn", s.info.ID, bin}, args...)...)
}

// ReadSettings leaves out a setting it can't read.
func (s *session) ReadSettings(ctx context.Context) (map[string]string, error) {
	values := map[string]string{}
	var mu sync.Mutex
	put := func(key, value string, ok bool) {
		if ok {
			mu.Lock()
			values[key] = value
			mu.Unlock()
		}
	}
	var wg sync.WaitGroup
	for _, key := range []string{"appearance", "text_size", "increase_contrast"} {
		wg.Go(func() {
			out, err := s.simctlUI(ctx, simctlVerb(key))
			if err != nil {
				return
			}
			v, ok := simctlValue(key, out)
			put(key, v, ok)
		})
	}
	wg.Go(func() {
		out, err := s.axHelperRun(ctx, "status")
		if err != nil {
			return
		}
		for k, v := range parseAXStatus(out) {
			put(k, v, true)
		}
	})
	wg.Wait()
	return values, nil
}

// simctlValue turns what `simctl ui <key>` prints into a setting's value. It capitalizes parts of a content size
// ("extra-Small").
func simctlValue(key, out string) (string, bool) {
	out = strings.ToLower(out)
	switch key {
	case "appearance":
		return out, out == "light" || out == "dark"
	case "text_size":
		return out, slices.ContainsFunc(contentSizes, func(o device.Option) bool { return o.Value == out })
	case "increase_contrast":
		return map[string]string{"enabled": "on", "disabled": "off"}[out], out == "enabled" || out == "disabled"
	}
	return "", false
}

func parseAXStatus(out []byte) map[string]string {
	var raw map[string]string
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil
	}
	values := map[string]string{}
	for key, helper := range axKeys {
		v, ok := raw[helper]
		if !ok {
			continue
		}
		if key == "color_filter" {
			v = strings.ReplaceAll(v, "-", "_")
			if !slices.ContainsFunc(colorFilters, func(o device.Option) bool { return o.Value == v }) {
				continue
			}
		} else if v != "on" && v != "off" {
			continue
		}
		values[key] = v
	}
	return values
}

func (s *session) SetSetting(ctx context.Context, key, value string) error {
	var def *device.Setting
	for i := range settingList {
		if settingList[i].Key == key {
			def = &settingList[i]
		}
	}
	if def == nil {
		return device.ErrUnsupported
	}
	if !validSetting(*def, value) {
		return fmt.Errorf("%s has no value %q", key, value)
	}
	if helper, ok := axKeys[key]; ok {
		if _, err := s.axHelperRun(ctx, "set", helper, strings.ReplaceAll(value, "_", "-")); err != nil {
			return fmt.Errorf("couldn't set %s: %w", key, err)
		}
		return nil
	}
	if key == "increase_contrast" {
		value = map[string]string{"on": "enabled", "off": "disabled"}[value]
	}
	if _, err := s.simctlUI(ctx, simctlVerb(key), value); err != nil {
		return fmt.Errorf("couldn't set %s: %w", key, err)
	}
	return nil
}

func validSetting(def device.Setting, value string) bool {
	if def.Kind == device.Toggle {
		return value == "on" || value == "off"
	}
	return slices.ContainsFunc(def.Options, func(o device.Option) bool { return o.Value == value })
}
