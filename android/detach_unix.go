//go:build !windows

package android

import (
	"os/exec"
	"syscall"
)

// detach starts cmd in its own session, so stopping this process's group doesn't stop it.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
