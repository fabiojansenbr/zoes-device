// Package ios drives iOS simulators through idb_companion: one companion per open simulator, spoken to over gRPC on
// a Unix socket only this user can reach.
package ios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

type Backend struct {
	// Dir holds the companions' sockets and logs.
	Dir string
	// Companion is idb_companion's path; empty finds it on PATH or in Homebrew's prefix.
	Companion string
}

func (b *Backend) Platform() device.Platform { return device.IOS }

func (b *Backend) companion() (string, error) {
	if b.Companion != "" {
		return b.Companion, nil
	}
	if p, err := exec.LookPath("idb_companion"); err == nil {
		return p, nil
	}
	for _, p := range []string{"/opt/homebrew/bin/idb_companion", "/usr/local/bin/idb_companion"} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("idb_companion isn't installed: brew install facebook/fb/idb-companion")
}

func (b *Backend) Available(ctx context.Context) error {
	if _, err := exec.LookPath("xcrun"); err != nil {
		return errors.New("xcrun isn't installed: install Xcode")
	}
	_, err := b.companion()
	return err
}

var runtimeName = regexp.MustCompile(`SimRuntime\.iOS-(\d+)-(\d+)`)

func (b *Backend) List(ctx context.Context) ([]device.Info, error) {
	out, err := exec.CommandContext(ctx, "xcrun", "simctl", "list", "devices", "available", "-j").Output()
	if err != nil {
		return nil, fmt.Errorf("simctl list: %w", err)
	}
	return parseList(out)
}

func parseList(out []byte) ([]device.Info, error) {
	var v struct {
		Devices map[string][]struct {
			UDID  string `json:"udid"`
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, err
	}
	list := []device.Info{}
	for runtime, devices := range v.Devices {
		m := runtimeName.FindStringSubmatch(runtime)
		if m == nil {
			continue
		}
		for _, d := range devices {
			list = append(list, device.Info{ID: d.UDID, Name: d.Name, Platform: device.IOS, Kind: device.Simulator,
				OS: "iOS " + m[1] + "." + m[2], Booted: d.State == "Booted"})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Booted != list[j].Booted {
			return list[i].Booted
		}
		return list[i].Name < list[j].Name
	})
	return list, nil
}

// Open boots the simulator if it isn't running and starts its companion.
func (b *Backend) Open(ctx context.Context, id string) (device.Session, error) {
	list, err := b.List(ctx)
	if err != nil {
		return nil, err
	}
	var info *device.Info
	for i := range list {
		if strings.EqualFold(list[i].ID, id) {
			info = &list[i]
		}
	}
	if info == nil {
		return nil, device.ErrNotFound
	}
	if !info.Booted {
		boot, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		if out, err := exec.CommandContext(boot, "xcrun", "simctl", "bootstatus", info.ID, "-b").CombinedOutput(); err != nil {
			return nil, fmt.Errorf("couldn't boot %s: %s", info.Name, strings.TrimSpace(string(out)))
		}
		info.Booted = true
	}
	bin, err := b.companion()
	if err != nil {
		return nil, err
	}
	dir := b.Dir
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return open(ctx, bin, filepath.Join(dir, "idb-"+info.ID[:8]+".sock"), *info)
}
