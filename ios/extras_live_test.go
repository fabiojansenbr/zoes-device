package ios

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// liveSession opens the simulator ZOES_DEVICE_IOS names, which must be booted: ZOES_DEVICE_IOS=<udid> go test ./ios -run Simulator -v
func liveSession(t *testing.T) *session {
	t.Helper()
	id := os.Getenv("ZOES_DEVICE_IOS")
	if id == "" {
		t.Skip("set ZOES_DEVICE_IOS to a simulator's UDID")
	}
	s, err := (&Backend{Dir: t.TempDir()}).Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s.(*session)
}

func simctl(t *testing.T, s *session, args ...string) {
	t.Helper()
	if out, err := exec.Command("xcrun", append([]string{"simctl"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("simctl %v: %v: %s", args, err, out)
	}
}

func nextApp(t *testing.T, ch <-chan device.App, match func(device.App) bool) device.App {
	t.Helper()
	timeout := time.After(15 * time.Second)
	for {
		select {
		case a, ok := <-ch:
			if !ok {
				t.Fatal("the watch ended")
			}
			t.Logf("app %+v", a)
			if match(a) {
				return a
			}
		case <-timeout:
			t.Fatal("no matching app in 15s")
		}
	}
}

func TestASimulatorsSettingsChangeAndReadBack(t *testing.T) {
	s := liveSession(t)
	ctx := t.Context()
	before, err := s.ReadSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("before: %v", before)
	for _, st := range s.Settings() {
		old, ok := before[st.Key]
		if !ok {
			t.Errorf("%s couldn't be read", st.Key)
			continue
		}
		t.Cleanup(func() { s.SetSetting(context.Background(), st.Key, old) })
		var next string
		switch {
		case st.Kind == device.Toggle && old == "off":
			next = "on"
		case st.Kind == device.Toggle:
			next = "off"
		default:
			for _, o := range st.Options {
				if o.Value != old {
					next = o.Value
				}
			}
		}
		if err := s.SetSetting(ctx, st.Key, next); err != nil {
			t.Errorf("set %s=%s: %v", st.Key, next, err)
			continue
		}
		after, _ := s.ReadSettings(ctx)
		if after[st.Key] != next {
			t.Errorf("%s: set %s, read %q", st.Key, next, after[st.Key])
		}
	}
}

func TestASimulatorFollowsTheAppInFront(t *testing.T) {
	s := liveSession(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ch, err := s.WatchApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := nextApp(t, ch, func(device.App) bool { return true })
	if first.ID == "" || first.Name == "" {
		t.Fatalf("first app: %+v", first)
	}
	simctl(t, s, "launch", s.info.ID, "com.apple.Preferences")
	prefs := nextApp(t, ch, func(a device.App) bool { return a.ID == "com.apple.Preferences" })
	if prefs.Name != "Settings" || prefs.PID == 0 || prefs.Version == "" {
		t.Errorf("settings: %+v", prefs)
	}
	simctl(t, s, "launch", s.info.ID, "com.apple.mobilesafari")
	nextApp(t, ch, func(a device.App) bool { return a.ID == "com.apple.mobilesafari" })
	if err := s.Press(ctx, device.Home); err != nil {
		t.Fatal(err)
	}
	home := nextApp(t, ch, func(a device.App) bool { return a.Home })
	if home.Name != "Home" || home.PID == 0 {
		t.Errorf("home: %+v", home)
	}
	simctl(t, s, "launch", s.info.ID, "com.apple.Preferences")
	nextApp(t, ch, func(a device.App) bool { return a.ID == "com.apple.Preferences" })

	u, err := s.Usage(ctx, prefs)
	if err != nil || u.MemMB == 0 {
		t.Errorf("usage: %+v, %v", u, err)
	}
	icon, err := s.AppIcon(ctx, "com.apple.mobilesafari")
	if err != nil || len(icon) < 100 {
		t.Errorf("icon: %d bytes, %v", len(icon), err)
	}
	if _, err := s.AppIcon(ctx, "com.example.nothing"); err != device.ErrNotFound {
		t.Errorf("unknown app icon: %v", err)
	}

	cancel()
	select {
	case _, ok := <-ch:
		for ok {
			_, ok = <-ch
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the channel stayed open after the context ended")
	}
	time.Sleep(time.Second)
	if out, _ := exec.Command("pgrep", "-fl", "^(log stream|xcrun simctl spawn|/.*/simctl spawn).*Setting process visibility").Output(); strings.TrimSpace(string(out)) != "" {
		t.Errorf("log stream left running:\n%s", out)
	}
}

func TestASimulatorTakesKeysAndListsItsRequirements(t *testing.T) {
	s := liveSession(t)
	ctx := t.Context()
	for _, k := range []device.Key{{Code: "KeyA", Down: true}, {Code: "KeyA"}, {Code: "ArrowLeft", Down: true}, {Code: "ArrowLeft"},
		{Code: "ShiftLeft", Down: true}, {Code: "ShiftLeft"}, {Code: "NoSuchKey", Down: true}} {
		if err := s.Key(ctx, k); err != nil {
			t.Errorf("%+v: %v", k, err)
		}
	}
	for _, r := range (&Backend{}).Requirements(ctx) {
		t.Logf("%+v", r)
		if r.Found == "" {
			t.Errorf("%s not found", r.Name)
		}
	}
}
