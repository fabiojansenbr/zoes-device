package tools

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

var screen = []device.Element{
	{Type: "Application", Label: "Settings", Enabled: true, Frame: device.Rect{W: 1, H: 1}},
	{Type: "Button", Label: "General", ID: "com.apple.settings.general", Enabled: true, Frame: device.Rect{X: 0.05, Y: 0.5, W: 0.9, H: 0.06}},
	{Type: "Group", Enabled: true},
}

func TestFindPrefersAnIdThenAnExactLabelThenAPartOfOne(t *testing.T) {
	if e, _ := find(screen, "", "com.apple.settings.general"); e.Label != "General" {
		t.Fatalf("by id: %+v", e)
	}
	if e, _ := find(screen, "settings", ""); e.Type != "Application" {
		t.Fatalf("exact label: %+v", e)
	}
	if e, _ := find(screen, "gener", ""); e.Label != "General" {
		t.Fatalf("partial label: %+v", e)
	}
	if _, err := find(screen, "Wi-Fi", ""); err == nil {
		t.Fatal("found something that isn't there")
	}
}

func TestDescribeListsOnlyElementsWithSomethingToGoBy(t *testing.T) {
	got := describe(screen)
	if strings.Count(got, "\n") != 2 || !strings.Contains(got, `Button "General" id=com.apple.settings.general at x=0.050 y=0.500`) {
		t.Fatalf("got:\n%s", got)
	}
}

func TestScreenshotsShrinkToAJPEGAModelCanRead(t *testing.T) {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1206, 2622)))
	img, err := shrink(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(img.Data))
	if err != nil || format != "jpeg" || cfg.Height != screenshotEdge || cfg.Width != 551 {
		t.Fatalf("%s %dx%d %v", format, cfg.Width, cfg.Height, err)
	}
}

func TestEverySchemaIsValidJSON(t *testing.T) {
	for _, tool := range Tools(nil) {
		var v map[string]any
		if err := json.Unmarshal([]byte(tool.Schema), &v); err != nil || v["type"] != "object" {
			t.Errorf("%s: %v", tool.Name, err)
		}
	}
}
