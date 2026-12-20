// Package android drives Android devices and emulators through adb and scrcpy's server: video is the server's H.264
// stream, input is its control socket.
package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

var serverJarPaths = []string{
	"/opt/homebrew/share/scrcpy/scrcpy-server",
	"/usr/local/share/scrcpy/scrcpy-server",
	"/usr/share/scrcpy/scrcpy-server",
}

// Backend is the Android device.Backend. The zero value is ready to use.
type Backend struct{}

func (Backend) Platform() device.Platform { return device.Android }

// toolDirs are where adb and scrcpy are installed, for hosts launchd starts with a bare PATH.
var toolDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// tool is name's path: on PATH, else in an Android SDK or toolDirs, else name itself so running it says it's missing.
func tool(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	dirs := toolDirs
	if sub := map[string]string{"adb": "platform-tools", "emulator": "emulator"}[name]; sub != "" {
		home, _ := os.UserHomeDir()
		dirs = append([]string{filepath.Join(home, "Library/Android/sdk", sub)}, dirs...)
		if sdk := os.Getenv("ANDROID_HOME"); sdk != "" {
			dirs = append([]string{filepath.Join(sdk, sub)}, dirs...)
		}
	}
	for _, d := range dirs {
		if p := filepath.Join(d, name); isExec(p) {
			return p
		}
	}
	return name
}

func isExec(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

func (Backend) Available(context.Context) error {
	if _, err := exec.LookPath(tool("adb")); err != nil {
		return errors.New("adb isn't installed or isn't on PATH (install Android platform-tools)")
	}
	if _, err := serverJar(); err != nil {
		return err
	}
	return nil
}

func serverJar() (string, error) {
	for _, p := range serverJarPaths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("scrcpy %s server isn't installed (brew install scrcpy); looked in %s", serverVersion, strings.Join(serverJarPaths, ", "))
}

// List is the devices adb sees, then the emulators that could be started.
func (b Backend) List(ctx context.Context) ([]device.Info, error) {
	infos, err := b.listRunning(ctx)
	if err != nil {
		return nil, err
	}
	running := map[string]bool{}
	for _, info := range infos {
		if info.Kind == device.Emulator {
			running[avdOf(info.Name)] = true
		}
	}
	return append(infos, offlineAVDs(ctx, running)...), nil
}

func (b Backend) listRunning(ctx context.Context) ([]device.Info, error) {
	out, err := adb(ctx, "devices", "-l")
	if err != nil {
		return nil, err
	}
	var infos []device.Info
	for _, d := range parseDevices(string(out)) {
		info := device.Info{ID: d.serial, Name: d.name(), Platform: device.Android, Kind: device.Physical, Booted: d.state == "device"}
		if strings.HasPrefix(d.serial, "emulator-") {
			info.Kind = device.Emulator
		}
		if info.Booted {
			info.OS, info.Name = deviceDetails(ctx, d)
		}
		infos = append(infos, info)
	}
	return infos, nil
}

func (b Backend) Open(ctx context.Context, id string) (device.Session, error) {
	if avd, ok := strings.CutPrefix(id, avdPrefix); ok {
		info, err := b.boot(ctx, avd)
		if err != nil {
			return nil, err
		}
		return openSession(ctx, info)
	}
	infos, err := b.listRunning(ctx)
	if err != nil {
		return nil, err
	}
	for _, info := range infos {
		if info.ID != id {
			continue
		}
		if !info.Booted {
			return nil, device.ErrNotBooted
		}
		return openSession(ctx, info)
	}
	return nil, device.ErrNotFound
}

type listedDevice struct {
	serial, state string
	attrs         map[string]string
}

func (d listedDevice) name() string {
	if m := d.attrs["model"]; m != "" {
		return strings.ReplaceAll(m, "_", " ")
	}
	return d.serial
}

// parseDevices reads `adb devices -l`: one "serial state key:value…" line per device after the header.
func parseDevices(out string) []listedDevice {
	var devs []listedDevice
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] == "List" || strings.HasPrefix(f[0], "*") {
			continue
		}
		d := listedDevice{serial: f[0], state: f[1], attrs: map[string]string{}}
		for _, kv := range f[2:] {
			if k, v, ok := strings.Cut(kv, ":"); ok {
				d.attrs[k] = v
			}
		}
		devs = append(devs, d)
	}
	return devs
}

// deviceDetails returns the Android version and a display name, falling back to the listing's name when the device
// doesn't answer.
func deviceDetails(ctx context.Context, d listedDevice) (osVersion, name string) {
	name = d.name()
	out, err := adbShell(ctx, d.serial, "getprop ro.build.version.release; getprop ro.product.model; getprop ro.boot.qemu.avd_name")
	if err != nil {
		return "", name
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for len(lines) < 3 {
		lines = append(lines, "")
	}
	osVersion = strings.TrimSpace(lines[0])
	if avd := strings.TrimSpace(lines[2]); avd != "" {
		return osVersion, avdName(avd)
	}
	if model := strings.TrimSpace(lines[1]); model != "" {
		name = model
	}
	return osVersion, name
}

func adb(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, tool("adb"), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("adb %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func adbShell(ctx context.Context, serial, script string) ([]byte, error) {
	return adb(ctx, "-s", serial, "shell", script)
}
