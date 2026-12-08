//go:build !windows

package main

import (
	"os/exec"
	"syscall"

	"github.com/shakestzd/wipnote/core/hooks"
)

// killGroupOnCancel starts cmd in its own process group and makes the end of
// its context kill that group, children included. It returns the same kill, for
// the caller to run once cmd has returned.
func killGroupOnCancel(cmd *exec.Cmd) (kill func()) {
	cmd.SysProcAttr = hooks.DetachAttr()
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return func() {
		if cmd.Process != nil {
			_ = cmd.Cancel() // an empty group answers "no such process"
		}
	}
}
