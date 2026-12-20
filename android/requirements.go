package android

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Checker = Backend{}

const toolTimeout = 3 * time.Second

func (Backend) Requirements(ctx context.Context) []device.Requirement {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	return []device.Requirement{
		{
			Name:    "adb",
			Why:     "Lists Android devices and emulators and talks to them",
			Found:   adbVersion(ctx),
			Install: "brew install --cask android-platform-tools",
		},
		{
			Name:    "scrcpy server",
			Why:     "Streams the screen and takes touches and keys",
			Found:   scrcpyFound(ctx),
			Install: "brew install scrcpy",
		},
	}
}

func adbVersion(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, tool("adb"), "version").Output()
	if err != nil {
		return ""
	}
	return parseAdbVersion(string(out))
}

// parseAdbVersion prefers the platform-tools release ("Version 37.0.0-…") to the protocol's ("version 1.0.41").
func parseAdbVersion(out string) string {
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		if v, ok := strings.CutPrefix(line, "Version "); ok {
			return strings.TrimSpace(v)
		}
	}
	if len(lines) > 0 {
		if _, v, ok := strings.Cut(lines[0], "version "); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// scrcpyFound is the version of scrcpy, which ships the server jar, when the jar is installed. This package speaks
// one server version only, so a different one is said.
func scrcpyFound(ctx context.Context) string {
	jar, err := serverJar()
	if err != nil {
		return ""
	}
	out, err := exec.CommandContext(ctx, tool("scrcpy"), "--version").Output()
	if err != nil {
		return jar
	}
	v := parseScrcpyVersion(string(out))
	switch {
	case v == "":
		return jar
	case v != serverVersion:
		return v + " (needs " + serverVersion + ")"
	}
	return v
}

func parseScrcpyVersion(out string) string {
	f := strings.Fields(strings.SplitN(out, "\n", 2)[0])
	if len(f) < 2 || f[0] != "scrcpy" {
		return ""
	}
	return f[1]
}
