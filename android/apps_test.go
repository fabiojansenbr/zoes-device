package android

import (
	"errors"
	"testing"

	"github.com/mingo023/zoes-device/device"
)

func TestTheFrontAppIsTheResumedActivityAndItsPid(t *testing.T) {
	out := "      topResumedActivity=ActivityRecord{208473583 u0 com.android.settings/.Settings t12}\n4321\n"
	if pkg, pid := parseFront(out); pkg != "com.android.settings" || pid != 4321 {
		t.Fatalf("got %q, %d", pkg, pid)
	}
}

func TestOlderAndroidReportsTheResumedActivityUnderAnotherName(t *testing.T) {
	out := "  mResumedActivity: ActivityRecord{a1b2c3 u0 com.example.app/.Main t5}\n\n"
	if pkg, pid := parseFront(out); pkg != "com.example.app" || pid != 0 {
		t.Fatalf("got %q, %d", pkg, pid)
	}
}

func TestNothingResumedIsNoApp(t *testing.T) {
	if pkg, _ := parseFront("\n\n"); pkg != "" {
		t.Fatalf("got %q", pkg)
	}
}

func TestTheLauncherIsTheHomeActivitysPackage(t *testing.T) {
	out := "priority=0 preferredOrder=0 match=0x108000 specificIndex=-1 isDefault=true\ncom.google.android.apps.nexuslauncher/.NexusLauncherActivity\n"
	if got := parseLauncher(out); got != "com.google.android.apps.nexuslauncher" {
		t.Fatalf("got %q", got)
	}
}

func TestTheChooserIsNotALauncher(t *testing.T) {
	if got := parseLauncher("android/com.android.internal.app.ResolverActivity\n"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestTheVersionNameIsReadFromDumpsysPackage(t *testing.T) {
	if got := parseVersionName("    versionCode=3 minSdk=21\n    versionName=16.1.2\n"); got != "16.1.2" {
		t.Fatalf("got %q", got)
	}
	if got := parseVersionName(""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestAnAppIsNamedByItsLastPackageSegment(t *testing.T) {
	if got := appName("com.android.settings"); got != "Settings" {
		t.Fatalf("got %q", got)
	}
}

const topOut = `Tasks: 1 total,   0 running,   1 sleeping,   0 stopped,   0 zombie
  Mem:  2531868K total,  2350072K used,   181796K free,     8104K buffers
400%cpu   4%user   0%nice   4%sys 384%idle   0%iow   4%irq   4%sirq   0%host
  PID USER         PR  NI VIRT  RES  SHR S[%CPU] %MEM     TIME+ ARGS
  932 u0_a187      20   0  17G 162M 101M S 12.5   6.5   0:04.54 com.android.systemui
`

func TestUsageIsTheProcessRowsCPUAndResidentMemory(t *testing.T) {
	got, err := parseTop(topOut, 932)
	if err != nil || got != (device.Usage{CPU: 12.5, MemMB: 162}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got, err := parseTop(topOut, 0); err != nil || got.MemMB != 162 {
		t.Fatalf("any pid: %+v, %v", got, err)
	}
}

func TestResidentMemoryComesInKilobytesMegabytesOrGigabytes(t *testing.T) {
	for in, want := range map[string]float64{"512": 512, "512K": 512, "162M": 162 << 10, "1.5G": 1.5 * (1 << 20)} {
		if got, err := parseSizeKB(in); err != nil || got != want {
			t.Errorf("%s: got %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := parseSizeKB("lots"); err == nil {
		t.Error("no error for lots")
	}
}

func TestAHeaderWithASeparateCPUColumnIsRead(t *testing.T) {
	out := "  PID USER  RES  %CPU ARGS\n  7 u0_a1 2048K 3.0 x\n"
	if got, err := parseTop(out, 7); err != nil || got.CPU != 3 || got.MemMB != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestUsageOfAProcessThatIsGoneIsNotFound(t *testing.T) {
	if _, err := parseTop(topOut, 111); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := parseTop("", 0); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("empty: %v", err)
	}
}
