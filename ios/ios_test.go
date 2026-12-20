package ios

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

func TestListKeepsIOSSimulatorsWithBootedOnesFirst(t *testing.T) {
	got, err := parseList([]byte(`{"devices":{
		"com.apple.CoreSimulator.SimRuntime.iOS-26-5":[{"udid":"A","name":"iPhone 17","state":"Shutdown"},{"udid":"B","name":"iPad","state":"Booted"}],
		"com.apple.CoreSimulator.SimRuntime.watchOS-12-0":[{"udid":"C","name":"Watch","state":"Booted"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "B" || !got[0].Booted || got[1].OS != "iOS 26.5" || got[1].Kind != device.Simulator {
		t.Fatalf("got %+v", got)
	}
}

func TestLettersDigitsAndSymbolsMapToUSKeys(t *testing.T) {
	for r, want := range map[rune]keystroke{'a': {0x04, false}, 'Z': {0x1d, true}, '0': {0x27, false}, '!': {0x1e, true},
		' ': {0x2c, false}, '\n': {0x28, false}, '?': {0x38, true}, '"': {0x34, true}} {
		if got, ok := usKey(r); !ok || got != want {
			t.Errorf("%q: got %+v, want %+v", r, got, want)
		}
	}
	if _, ok := usKey('é'); ok {
		t.Error("é has no key on a US keyboard")
	}
}

func TestAccessibilityFramesBecomeScreenFractions(t *testing.T) {
	got, err := flatten([]byte(`[{"type":"Button","AXLabel":"General","AXUniqueId":"com.apple.settings.general","enabled":true,"frame":{"x":20,"y":437,"width":362,"height":52}}]`), 402, 874)
	if err != nil {
		t.Fatal(err)
	}
	e := got[0]
	if e.Label != "General" || e.ID != "com.apple.settings.general" || !e.Enabled || e.Frame.X != 20.0/402 || e.Frame.H != 52.0/874 {
		t.Fatalf("got %+v", e)
	}
}

// TestASimulatorStreamsAndTakesInput runs against a real simulator: ZOES_DEVICE_IOS=<udid> go test ./ios -run Simulator -v
func TestASimulatorStreamsAndTakesInput(t *testing.T) {
	id := os.Getenv("ZOES_DEVICE_IOS")
	if id == "" {
		t.Skip("set ZOES_DEVICE_IOS to a simulator's UDID")
	}
	ctx := context.Background()
	b := &Backend{Dir: t.TempDir()}
	s, err := b.Open(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	st, err := s.OpenStream(ctx, device.StreamOptions{Bitrate: 4_000_000, Scale: 1, FPS: 60, KeyInterval: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	first := <-st.Frames()
	if !first.Key {
		t.Fatal("the first frame isn't a key frame")
	}
	n := 0
	deadline := time.After(2 * time.Second)
loop:
	for {
		select {
		case <-st.Frames():
			n++
		case <-deadline:
			break loop
		}
	}
	t.Logf("screen %+v, %d frames in 2s", s.Screen(), n)
	if n < 90 {
		t.Errorf("only %d frames in 2s", n)
	}
	png, err := s.Screenshot(ctx)
	if err != nil || len(png) < 8 || string(png[1:4]) != "PNG" {
		t.Fatalf("screenshot: %v (%d bytes)", err, len(png))
	}
	els, err := s.UI(ctx)
	if err != nil || len(els) == 0 {
		t.Fatalf("ui: %v (%d elements)", err, len(els))
	}
	t.Logf("%d elements, first %+v", len(els), els[0])
	for _, p := range []device.Phase{device.Down, device.Up} {
		if err := s.Touch(ctx, device.Touch{Phase: p, X: 0.5, Y: 0.95}); err != nil {
			t.Fatal(err)
		}
	}
}
