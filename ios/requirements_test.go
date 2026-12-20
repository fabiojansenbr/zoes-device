package ios

import "testing"

func TestXcodeVersionIsTheFirstLine(t *testing.T) {
	if got := parseXcodeVersion("Xcode 26.1\nBuild version 17B55\n"); got != "26.1" {
		t.Errorf("got %q", got)
	}
	if got := parseXcodeVersion("xcode-select: error: tool 'xcodebuild' requires Xcode"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestRuntimesNameOnlyAvailableIOSOnes(t *testing.T) {
	got := parseRuntimes([]byte(`{"runtimes":[
		{"name":"iOS 26.1","identifier":"com.apple.CoreSimulator.SimRuntime.iOS-26-1","isAvailable":true},
		{"name":"iOS 25.0","identifier":"com.apple.CoreSimulator.SimRuntime.iOS-25-0","isAvailable":false},
		{"name":"watchOS 12.0","identifier":"com.apple.CoreSimulator.SimRuntime.watchOS-12-0","isAvailable":true},
		{"name":"iOS 26.5","identifier":"com.apple.CoreSimulator.SimRuntime.iOS-26-5","isAvailable":true}]}`))
	if got != "iOS 26.1, iOS 26.5" {
		t.Errorf("got %q", got)
	}
	if got := parseRuntimes([]byte(`{"runtimes":[]}`)); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestCompanionVersionIsItsBuildDate(t *testing.T) {
	if got := parseCompanionVersion([]byte(`{"build_date":"Nov 1 2026","build_time":"15:33:23"}`)); got != "built Nov 1 2026" {
		t.Errorf("got %q", got)
	}
	if got := parseCompanionVersion([]byte(`1.1.8`)); got != "installed" {
		t.Errorf("got %q", got)
	}
}
