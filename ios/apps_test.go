package ios

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

func TestListAppsGivesEachAppItsNameVersionAndBundle(t *testing.T) {
	got, err := parseListApps([]byte(`{
		"com.apple.mobilesafari":{"CFBundleName":"MobileSafari","CFBundleDisplayName":"Safari","CFBundleShortVersionString":"26.5","CFBundleVersion":"8624","Path":"/R/MobileSafari.app"},
		"dev.example.app":{"CFBundleName":"Example","CFBundleVersion":"7","Path":"/D/Example.app"},
		"dev.example.bare":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if a := got["com.apple.mobilesafari"]; a.Name != "Safari" || a.Version != "26.5" || a.Path != "/R/MobileSafari.app" {
		t.Errorf("safari: %+v", a)
	}
	if a := got["dev.example.app"]; a.Name != "Example" || a.Version != "7" {
		t.Errorf("example: %+v", a)
	}
	if a := got["dev.example.bare"]; a.Name != "dev.example.bare" || a.Version != "" {
		t.Errorf("bare: %+v", a)
	}
}

func TestLaunchctlListNamesAppsByPidAndFindsSpringBoard(t *testing.T) {
	p := parseLaunchctl("PID\tStatus\tLabel\n" +
		"13958\t0\tUIKitApplication:com.apple.mobilesafari[3f49][rb-legacy]\n" +
		"-\t0\tUIKitApplication:com.apple.Preferences[18e2][rb-legacy]\n" +
		"71981\t-9\tcom.apple.SpringBoard\n" +
		"412\t0\tcom.apple.backboardd\n")
	if p.apps[13958] != "com.apple.mobilesafari" || len(p.apps) != 1 || p.springBoard != 71981 {
		t.Fatalf("got %+v", p)
	}
}

func TestSpringBoardsLogTellsWhichAppCameInFront(t *testing.T) {
	for _, c := range []struct {
		line string
		want frontEvent
		ok   bool
	}{
		{`{"eventMessage":"[app<com.apple.mobilesafari>:13958] Setting process visibility to: Foreground"}`, frontEvent{bundle: "com.apple.mobilesafari", pid: 13958}, true},
		{`{"eventMessage":"Visible UI change seen by Main Workspace Transaction: transition to HomeScreen (SB interface orientation: portrait (1))"}`, frontEvent{home: true}, true},
		{`{"eventMessage":"Visible UI change seen by Main Workspace Transaction: transition to com.apple.Preferences (SB interface orientation: portrait (1))"}`, frontEvent{bundle: "com.apple.Preferences"}, true},
		{`{"eventMessage":"Visible UI change seen by Main Workspace Transaction: transition to Switcher (SB interface orientation: portrait (1))"}`, frontEvent{}, false},
		{`{"eventMessage":"[app<com.apple.chrono.WidgetRenderer-Default>:72111] Setting process visibility to: Foreground"}`, frontEvent{}, false},
		{`{"eventMessage":"[app<com.apple.iMessageAppsViewService>:14002] Setting process visibility to: Foreground"}`, frontEvent{}, false},
		{`{"eventMessage":"[app<com.apple.Preferences>:32489] Setting process visibility to: Background"}`, frontEvent{}, false},
		{`Filtering the log data using "process == "SpringBoard""`, frontEvent{}, false},
		{"", frontEvent{}, false},
	} {
		got, ok := parseLogLine([]byte(c.line))
		if ok != c.ok || got != c.want {
			t.Errorf("%q: got %+v, %v", c.line, got, ok)
		}
	}
}

func TestLaunchdSuppliesTheProcessOfAnEventThatNamesNone(t *testing.T) {
	p := processes{apps: map[int]string{13958: "com.apple.mobilesafari"}, springBoard: 71981}
	if got := p.pidOf(frontEvent{bundle: "com.apple.mobilesafari"}); got != 13958 {
		t.Errorf("app: %d", got)
	}
	if got := p.pidOf(frontEvent{home: true}); got != 71981 {
		t.Errorf("home: %d", got)
	}
	if got := p.pidOf(frontEvent{bundle: "com.apple.Maps"}); got != 0 {
		t.Errorf("not running: %d", got)
	}
}

func TestPsGivesCPUPercentAndMegabytes(t *testing.T) {
	got, err := parsePS("  3.4 245760\n")
	if err != nil || got != (device.Usage{CPU: 3.4, MemMB: 240}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := parsePS(""); !errors.Is(err, device.ErrNotFound) {
		t.Errorf("empty output: %v", err)
	}
}

func TestUsageOfAnAppWithoutAProcessIsNotFound(t *testing.T) {
	if _, err := (&session{}).Usage(t.Context(), device.App{ID: "com.apple.Maps"}); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}

func testPNG(t *testing.T, size int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, size, size))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// crushed is what Apple's pngcrush leaves: a CgBI chunk ahead of IHDR.
func crushed(plain []byte) []byte {
	cgbi := []byte{0, 0, 0, 4, 'C', 'g', 'B', 'I', 0x50, 0, 32, 2, 0, 0, 0, 0}
	return append(append(append([]byte{}, plain[:8]...), cgbi...), plain[8:]...)
}

func TestPNGWidthReadsHeaderAndSpotsCrushedFiles(t *testing.T) {
	if w, c, ok := pngWidth(testPNG(t, 152)); w != 152 || c || !ok {
		t.Errorf("plain: %d %v %v", w, c, ok)
	}
	if _, c, ok := pngWidth(crushed(testPNG(t, 152))); !c || !ok {
		t.Errorf("crushed: %v %v", c, ok)
	}
	if _, _, ok := pngWidth([]byte("GIF89a and then some more bytes")); ok {
		t.Error("a GIF isn't a PNG")
	}
}

func TestTheLargestIconBrowsersCanShowIsChosen(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("AppIcon60x60@2x.png", testPNG(t, 120))
	write("AppIcon76x76@2x~ipad.png", testPNG(t, 152))
	write("AppIcon83.5x83.5@2x~ipad.png", crushed(testPNG(t, 167)))
	write("Other.png", testPNG(t, 400))
	got, err := largestIcon(dir)
	if err != nil {
		t.Fatal(err)
	}
	if w, _, _ := pngWidth(got); w != 152 {
		t.Errorf("chose width %d, want 152", w)
	}
}

func TestAnAppWithOnlyCrushedIconsHasNoIcon(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "AppIcon60x60@2x.png"), crushed(testPNG(t, 120)), 0o644)
	if _, err := largestIcon(dir); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := largestIcon(t.TempDir()); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("empty bundle: %v", err)
	}
}
