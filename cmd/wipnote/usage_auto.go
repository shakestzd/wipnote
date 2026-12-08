package main

// The automatic limit refresh (feat-ea6b78ec): Claude Code hooks start a
// detached `wipnote usage refresh --if-older`, so snapshots stay recent with no
// action from the person.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/limits"
)

const (
	// usageProbeEnv marks the probe's claude process, whose own hooks must
	// not start a second probe.
	usageProbeEnv = "WIPNOTE_USAGE_PROBE"
	usageLogFile  = "refresh.log"
)

// usageStart and usageExe are the process starter; tests replace them.
var (
	usageStart = startUsageRefresh
	usageExe   = os.Executable
)

// usageRefreshSuppressed reports a probe's own process or a delegate worker.
func usageRefreshSuppressed() bool {
	return os.Getenv(usageProbeEnv) != "" || os.Getenv(hooks.DelegateRunEnv) != ""
}

// markProbeEnv sets the variables the probe's claude child inherits and returns
// the undo. Headless makes its wipnote hooks record nothing.
func markProbeEnv() (restore func()) {
	var undo []func()
	for _, name := range []string{usageProbeEnv, headlessHookEnv} {
		prev, had := os.LookupEnv(name)
		_ = os.Setenv(name, "1")
		undo = append(undo, func() {
			if had {
				_ = os.Setenv(name, prev)
			} else {
				_ = os.Unsetenv(name)
			}
		})
	}
	return func() {
		for _, u := range undo {
			u()
		}
	}
}

// refreshUsageFromHook starts a refresh when one is due. It never fails,
// blocks or prints: a problem only reaches the hook error log.
func refreshUsageFromHook(subcommand string, harness hooks.Harness, event *hooks.CloudEvent) {
	if harness != hooks.HarnessClaude || (subcommand != "session-start" && subcommand != "user-prompt") ||
		usageRefreshSuppressed() {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			hooks.LogError("usageRefresh", event.SessionID, fmt.Sprintf("panic: %v", r))
		}
	}()
	projectDir := hooks.ResolveProjectDir(event.CWD, event.SessionID)
	if !hooks.IswipnoteProject(projectDir) {
		return
	}
	every := limits.RefreshInterval(projectDir)
	trigger := limits.Trigger{Store: limits.DefaultStore(), Interval: every, Now: usageNow,
		Start: func() error { return usageStart(projectDir, every) }}
	if _, err := trigger.Run(); err != nil {
		hooks.LogError("usageRefresh", event.SessionID, err.Error())
	}
}

// startUsageRefresh starts the refresh detached and does not wait. Its output
// goes to a log file, since an inherited pipe would hold the hook open. A test
// binary is never started: it would rerun the test suite.
func startUsageRefresh(projectDir string, every time.Duration) error {
	exe, err := usageExe()
	if err != nil || strings.HasSuffix(filepath.Base(exe), ".test") {
		return err
	}
	dir := limits.DefaultStore().Dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(dir, usageLogFile),
		os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(exe, "--project-dir", projectDir, "usage", "refresh", "--if-older", every.String())
	cmd.Dir = projectDir
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = hooks.DetachAttr()
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
