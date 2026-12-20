package ios

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The helper runs inside the simulator, where the private libAccessibility setters live; see the file's header.
//
//go:embed axsettings/sim-ax-settings.m
var axSource []byte

const axBuildTimeout = 2 * time.Minute

var axBuilt struct {
	sync.Mutex
	path string
}

// axHelper is the path of the compiled helper, built on first use into the user cache and named by its source's
// hash, so a changed source builds a new one.
func axHelper(ctx context.Context) (string, error) {
	axBuilt.Lock()
	defer axBuilt.Unlock()
	if axBuilt.path != "" {
		return axBuilt.path, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "zoes-device")
	sum := sha256.Sum256(axSource)
	bin := filepath.Join(dir, "sim-ax-settings-"+hex.EncodeToString(sum[:8]))
	if _, err := os.Stat(bin); err != nil {
		if err := buildAXHelper(ctx, dir, bin); err != nil {
			return "", err
		}
	}
	axBuilt.path = bin
	return bin, nil
}

func buildAXHelper(ctx context.Context, dir, bin string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, "build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	src := filepath.Join(work, "sim-ax-settings.m")
	if err := os.WriteFile(src, axSource, 0o600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, axBuildTimeout)
	defer cancel()
	out := filepath.Join(work, "helper")
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "xcrun", "--sdk", "iphonesimulator", "clang", "-arch", "arm64", "-arch", "x86_64", "-mios-simulator-version-min=15.0",
		"-framework", "CoreFoundation", "-o", out, src)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("couldn't build the simulator settings helper: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return os.Rename(out, bin)
}
