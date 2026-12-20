package android

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mingo023/zoes-device/device"
)

var _ device.Apps = (*session)(nil)

const (
	appPollInterval = time.Second
	// appPollFailures is how many polls in a row may fail before the watch gives up on the device.
	appPollFailures = 5
)

// frontScript prints the resumed activity's line, then the pid of its package's main process. The grep stops at the
// first match, which makes dumpsys complain on stderr.
const frontScript = `l=$(dumpsys activity activities 2>/dev/null | grep -m1 -E 'topResumedActivity=|ResumedActivity: '); echo "$l"; pidof -s $(echo "$l" | sed -nE 's,.* u[0-9]+ ([^/ ]+)/.*,\1,p'); true`

const launcherScript = `cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.HOME | tail -n1`

var (
	resumedRe = regexp.MustCompile(`(?:topResumedActivity=|ResumedActivity: )ActivityRecord\{\S+ u\d+ ([^/\s]+)/`)
	packageRe = regexp.MustCompile(`^[A-Za-z0-9_.]+$`)
)

// parseFront reads frontScript's output. pkg is empty when nothing is resumed, as with the screen off.
func parseFront(out string) (pkg string, pid int) {
	line, rest, _ := strings.Cut(out, "\n")
	if m := resumedRe.FindStringSubmatch(line); m != nil && packageRe.MatchString(m[1]) {
		pkg = m[1]
	}
	pid, _ = strconv.Atoi(strings.TrimSpace(rest))
	return pkg, pid
}

// parseLauncher reads the last line of `resolve-activity --brief`, "package/.Activity". With several launchers and
// no default, the answer is the system's chooser, which is not one.
func parseLauncher(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	pkg, _, _ := strings.Cut(strings.TrimSpace(lines[len(lines)-1]), "/")
	if pkg == "android" || !packageRe.MatchString(pkg) {
		return ""
	}
	return pkg
}

// parseVersionName reads the versionName line of `dumpsys package`.
func parseVersionName(out string) string {
	_, v, _ := strings.Cut(out, "versionName=")
	v, _, _ = strings.Cut(v, "\n")
	return strings.TrimSpace(v)
}

// appName is the package's last segment capitalised: a label can't be read cheaply over adb.
func appName(pkg string) string {
	name := pkg[strings.LastIndex(pkg, ".")+1:]
	r, n := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(r)) + name[n:]
}

func (s *session) WatchApps(ctx context.Context) (<-chan device.App, error) {
	ch := make(chan device.App)
	go func() {
		defer close(ch)
		var launcher string
		if out, err := adbShell(ctx, s.info.ID, launcherScript); err == nil {
			launcher = parseLauncher(string(out))
		}
		versions := map[string]string{}
		var last device.App
		failures := 0
		for {
			out, err := adbShell(ctx, s.info.ID, frontScript)
			switch {
			case ctx.Err() != nil:
				return
			case err != nil:
				if failures++; failures >= appPollFailures {
					return
				}
			default:
				failures = 0
				pkg, pid := parseFront(string(out))
				if pkg == "" || (pkg == last.ID && pid == last.PID) {
					break
				}
				app := device.App{ID: pkg, Name: appName(pkg), PID: pid}
				if pkg == launcher {
					app.Name, app.Home = "Home", true
				} else if v, ok := versions[pkg]; ok {
					app.Version = v
				} else if out, err := adbShell(ctx, s.info.ID, "dumpsys package "+pkg+" 2>/dev/null | grep -m1 versionName"); err == nil {
					app.Version = parseVersionName(string(out))
					versions[pkg] = app.Version
				}
				select {
				case ch <- app:
					last = app
				case <-ctx.Done():
					return
				}
			}
			select {
			case <-time.After(appPollInterval):
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}

func (s *session) AppIcon(context.Context, string) ([]byte, error) {
	return nil, device.ErrNotFound
}

func (s *session) Usage(ctx context.Context, app device.App) (device.Usage, error) {
	pid := strconv.Itoa(app.PID)
	if app.PID <= 0 {
		if !packageRe.MatchString(app.ID) {
			return device.Usage{}, device.ErrNotFound
		}
		pid = "$(pidof -s " + app.ID + ")"
	}
	out, err := adbShell(ctx, s.info.ID, "p="+pid+`; [ -n "$p" ] && top -b -n 1 -p $p; true`)
	if err != nil {
		return device.Usage{}, err
	}
	return parseTop(string(out), app.PID)
}

// parseTop reads the process row of toybox `top -b`. Its header names the columns, but the status and CPU share one
// header cell, "S[%CPU]", so the row has a cell more than the header from there on. pid, when not 0, picks the row.
func parseTop(out string, pid int) (device.Usage, error) {
	var header []string
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if header == nil {
			if f[0] == "PID" {
				header = f
			}
			continue
		}
		if pid != 0 && f[0] != strconv.Itoa(pid) {
			continue
		}
		return topRow(header, f)
	}
	return device.Usage{}, fmt.Errorf("%w: no such process", device.ErrNotFound)
}

func topRow(header, row []string) (device.Usage, error) {
	res, cpu := -1, -1
	for i, h := range header {
		switch h {
		case "RES":
			res = i
		case "S[%CPU]":
			cpu = i + 1
		case "%CPU":
			cpu = i
		}
	}
	if res < 0 || cpu < 0 || cpu >= len(row) {
		return device.Usage{}, fmt.Errorf("can't read top's row %q", strings.Join(row, " "))
	}
	pct, err := strconv.ParseFloat(strings.TrimSuffix(row[cpu], "%"), 64)
	if err != nil {
		return device.Usage{}, fmt.Errorf("can't read the CPU from top's row %q", strings.Join(row, " "))
	}
	kb, err := parseSizeKB(row[res])
	if err != nil {
		return device.Usage{}, err
	}
	return device.Usage{CPU: pct, MemMB: int(math.Round(kb / 1024))}, nil
}

// parseSizeKB reads a size such as "162M" or "1.2G"; a bare number is kilobytes.
func parseSizeKB(s string) (float64, error) {
	unit := 1.0
	if n := len(s); n > 0 {
		switch s[n-1] {
		case 'K':
			s = s[:n-1]
		case 'M':
			s, unit = s[:n-1], 1<<10
		case 'G':
			s, unit = s[:n-1], 1<<20
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("can't read the size %q", s)
	}
	return v * unit, nil
}
