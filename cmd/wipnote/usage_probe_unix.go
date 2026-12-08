//go:build !windows

package main

import (
	"os/exec"
	"syscall"

	"github.com/shakestzd/wipnote/core/hooks"
)

// killGroupOnCancel starts cmd in its own process group and makes the end of
// its context kill that group, children included.
func killGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = hooks.DetachAttr()
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
