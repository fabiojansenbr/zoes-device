package android

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// avdPrefix marks the id of an emulator that isn't running, which has no adb serial yet.
const avdPrefix = "avd:"

// avdName is how an AVD's name reads: underscores as spaces. AVD names can't hold spaces, so avdOf undoes it.
func avdName(avd string) string { return strings.ReplaceAll(avd, "_", " ") }

func avdOf(name string) string { return strings.ReplaceAll(name, " ", "_") }

func offlineAVDs(ctx context.Context, running map[string]bool) []device.Info {
	out, err := exec.CommandContext(ctx, tool("emulator"), "-list-avds").Output()
	if err != nil {
		return nil
	}
	var infos []device.Info
	for _, avd := range parseAVDs(string(out)) {
		if running[avd] {
			continue
		}
		infos = append(infos, device.Info{ID: avdPrefix + avd, Name: avdName(avd), Platform: device.Android, Kind: device.Emulator, OS: avdVersion(avd)})
	}
	return infos
}

// parseAVDs reads `emulator -list-avds`: one name a line, skipping the emulator's own log lines.
func parseAVDs(out string) []string {
	var avds []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.ContainsAny(line, " |:") {
			avds = append(avds, line)
		}
	}
	return avds
}

func avdHome() string {
	if dir := os.Getenv("ANDROID_AVD_HOME"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".android", "avd")
}

func avdVersion(avd string) string {
	config, err := os.ReadFile(filepath.Join(avdHome(), avd+".avd", "config.ini"))
	if err != nil {
		return ""
	}
	return androidVersion(string(config))
}

var apiLevel = regexp.MustCompile(`image\.sysdir\.1\s*=\s*system-images/android-(\d+)`)

func androidVersion(config string) string {
	m := apiLevel.FindStringSubmatch(config)
	if m == nil {
		return ""
	}
	api, _ := strconv.Atoi(m[1])
	// Android 13 is API 33, and each version since is one API level on; earlier ones don't map evenly.
	if api >= 33 {
		return strconv.Itoa(api - 20)
	}
	return "API " + m[1]
}

// booting holds the AVDs whose emulator this process started and which haven't exited, so each starts once.
var booting sync.Map

const bootTimeout = 3 * time.Minute

func (b Backend) boot(ctx context.Context, avd string) (device.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, bootTimeout)
	defer cancel()
	if _, started := booting.LoadOrStore(avd, true); !started {
		cmd := exec.Command(tool("emulator"), "-avd", avd, "-no-window", "-no-boot-anim")
		detach(cmd)
		if err := cmd.Start(); err != nil {
			booting.Delete(avd)
			return device.Info{}, fmt.Errorf("couldn't start %s: %w", avd, err)
		}
		go func() { _ = cmd.Wait(); booting.Delete(avd) }()
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		infos, _ := b.listRunning(ctx)
		for _, info := range infos {
			if info.Booted && info.Name == avdName(avd) && booted(ctx, info.ID) {
				return info, nil
			}
		}
		select {
		case <-ctx.Done():
			return device.Info{}, ctx.Err()
		case <-tick.C:
		}
	}
}

func booted(ctx context.Context, serial string) bool {
	out, err := adbShell(ctx, serial, "getprop sys.boot_completed")
	return err == nil && strings.TrimSpace(string(out)) == "1"
}
