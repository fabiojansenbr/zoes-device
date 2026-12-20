package ios

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Checker = (*Backend)(nil)

const toolTimeout = 5 * time.Second

func (b *Backend) Requirements(ctx context.Context) []device.Requirement {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	list := []device.Requirement{
		{Name: "Xcode", Why: "Runs the iOS simulators"},
		{Name: "iOS simulator runtime", Why: "The iOS version a simulator runs", Install: "xcodebuild -downloadPlatform iOS"},
		{Name: "idb_companion", Why: "Streams a simulator's screen and takes touches and keys", Install: "brew install facebook/fb/idb-companion"},
	}
	found := []func() string{
		func() string { return xcodeVersion(ctx) },
		func() string { return runtimes(ctx) },
		func() string { return b.companionVersion(ctx) },
	}
	var wg sync.WaitGroup
	for i := range list {
		wg.Go(func() { list[i].Found = found[i]() })
	}
	wg.Wait()
	return list
}

func xcodeVersion(ctx context.Context) string {
	out, err := output(ctx, nil, "xcodebuild", "-version")
	if err != nil {
		return ""
	}
	return parseXcodeVersion(string(out))
}

// parseXcodeVersion reads the first line of `xcodebuild -version`: "Xcode 26.1".
func parseXcodeVersion(out string) string {
	line, _, _ := strings.Cut(out, "\n")
	v, ok := strings.CutPrefix(line, "Xcode ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(v)
}

func runtimes(ctx context.Context) string {
	out, err := output(ctx, nil, "xcrun", "simctl", "list", "runtimes", "available", "-j")
	if err != nil {
		return ""
	}
	return parseRuntimes(out)
}

// parseRuntimes names the iOS runtimes `simctl list runtimes -j` lists, such as "iOS 26.1, iOS 26.5".
func parseRuntimes(out []byte) string {
	var v struct {
		Runtimes []struct {
			Name        string `json:"name"`
			Identifier  string `json:"identifier"`
			IsAvailable bool   `json:"isAvailable"`
		} `json:"runtimes"`
	}
	if json.Unmarshal(out, &v) != nil {
		return ""
	}
	var names []string
	for _, r := range v.Runtimes {
		if r.IsAvailable && strings.Contains(r.Identifier, "SimRuntime.iOS-") {
			names = append(names, r.Name)
		}
	}
	return strings.Join(names, ", ")
}

func (b *Backend) companionVersion(ctx context.Context) string {
	bin, err := b.companion()
	if err != nil {
		return ""
	}
	out, err := output(ctx, nil, bin, "--version")
	if err != nil {
		return "installed"
	}
	return parseCompanionVersion(out)
}

// parseCompanionVersion is the build date idb_companion prints as JSON, since it prints no version number.
func parseCompanionVersion(out []byte) string {
	var v struct {
		BuildDate string `json:"build_date"`
	}
	if json.Unmarshal(out, &v) != nil || v.BuildDate == "" {
		return "installed"
	}
	return fmt.Sprintf("built %s", v.BuildDate)
}
