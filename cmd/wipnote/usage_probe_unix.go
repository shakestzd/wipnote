//go:build !windows

package main

import (
	"errors"
	"os/exec"
	"syscall"

	"github.com/shakestzd/wipnote/core/hooks"
)

// ownGroup starts cmd in its own process group.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = hooks.DetachAttr() }

// killGroup kills cmd's group, children included. Call it before cmd.Wait.
func killGroup(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

// endedByKill reports a Wait error from a process that SIGKILL ended.
func endedByKill(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGKILL
}
