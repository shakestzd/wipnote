//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/limits"
)

// lifeline is a FIFO that a stub's child holds open for as long as it lives. A
// dead process has closed it, reaped or not, so no pid is probed or signalled.
type lifeline struct {
	path string
	fd   int
	up   bool
}

func newLifeline(t *testing.T) *lifeline {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lifeline")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	return &lifeline{path: path, fd: fd}
}

// wait polls until done accepts the state: whether a holder wrote, and whether
// every holder has since gone.
func (l *lifeline) wait(within time.Duration, done func(up, closed bool) bool) bool {
	buf := make([]byte, 16)
	for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		n, err := syscall.Read(l.fd, buf)
		l.up = l.up || n > 0
		if done(l.up, n == 0 && err == nil) {
			return true
		}
	}
	return false
}

func (l *lifeline) started() bool {
	return l.wait(20*time.Second, func(up, _ bool) bool { return up })
}

// gone reports that a child held the lifeline and no longer does.
func (l *lifeline) gone() bool {
	return l.wait(3*time.Second, func(up, closed bool) bool { return up && closed })
}

func TestLifelineSeesAZombieAsGone(t *testing.T) {
	l := newLifeline(t)
	cmd := exec.Command("sh", "-c", `exec 9>"$1"; echo up >&9; exec sleep 20`, "sh", l.path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }()
	if !l.started() || l.wait(100*time.Millisecond, func(_, closed bool) bool { return closed }) {
		t.Fatal("a live child read as gone")
	}
	if err := cmd.Process.Kill(); err != nil { // not reaped until Wait: a zombie
		t.Fatal(err)
	}
	if !l.gone() {
		t.Fatal("a zombie read as alive")
	}
}

func leaveOrphan(t *testing.T) *lifeline {
	t.Helper()
	usageProject(t)
	l := newLifeline(t)
	t.Setenv("STUB_ORPHAN", l.path)
	return l
}

// Point 1: a reaped leader's id may already name another group.
func TestProbeKillsTheGroupBeforeReapingClaude(t *testing.T) {
	leaveOrphan(t)
	var reaped []bool
	prev := killProbeGroup
	killProbeGroup = func(cmd *exec.Cmd) {
		reaped = append(reaped, cmd.ProcessState != nil)
		prev(cmd)
	}
	t.Cleanup(func() { killProbeGroup = prev })
	if _, err := probeUsageDirect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(reaped) != 1 || reaped[0] {
		t.Fatalf("kills after reaping: %v, want one kill before", reaped)
	}
}

func TestProbeKillsAChildThatOutlivesClaude(t *testing.T) {
	for name, quiet := range map[string]string{"holds stdout": "", "closed stdout": "1"} {
		t.Run(name, func(t *testing.T) {
			l := leaveOrphan(t)
			t.Setenv("STUB_ORPHAN_QUIET", quiet)
			began := time.Now()
			snaps, err := probeUsageDirect(context.Background())
			// claude itself succeeded and finished its report.
			if err != nil || len(snaps) != 2 {
				t.Errorf("snaps %d err %v", len(snaps), err)
			}
			if took := time.Since(began); took > 10*time.Second {
				t.Errorf("took %v", took)
			}
			if !l.gone() {
				t.Fatal("the child outlived the probe")
			}
		})
	}
}

// cutReport is one whole report, then a newer one cut in the middle.
const cutReport = `{"type":"assistant","usage_report":{"rate_limits":{"limits":[{"kind":"weekly_all","percent":23,"resets_at":"2026-12-12T06:00:00Z"}]}}}
{"type":"assistant","usage_report":{"rate_limits":{"limits":[{"kind":"weekly_all","perc`

// Point 2: output that stops early stores nothing, not the older figure.
func TestProbeRejectsCutOffOutput(t *testing.T) {
	for name, orphan := range map[string]bool{"claude exited": false, "a child holds stdout": true} {
		t.Run(name, func(t *testing.T) {
			usageProject(t)
			cut := filepath.Join(t.TempDir(), "cut.jsonl")
			if err := os.WriteFile(cut, []byte(cutReport), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("STUB_STDOUT", cut)
			if orphan {
				t.Setenv("STUB_ORPHAN", newLifeline(t).path)
				usageProbeTimeout = time.Second
				t.Cleanup(func() { usageProbeTimeout = 90 * time.Second })
			}
			if _, err := autoRefresh(t); err == nil {
				t.Fatal("cut output accepted")
			}
			if got, err := limits.DefaultStore().History(); err != nil || len(got) != 0 {
				t.Fatalf("stored %+v err %v", got, err)
			}
			if got := logLines(t); len(got) != 1 || !strings.Contains(got[0], "failed:") {
				t.Fatalf("log %q", got)
			}
		})
	}
}

// A finished report counts even when the probe has to kill claude itself.
func TestProbeAcceptsAWholeReportWhenClaudeLingers(t *testing.T) {
	usageProject(t)
	t.Setenv("STUB_LINGER", "1")
	began := time.Now()
	snaps, err := probeUsageDirect(context.Background())
	if err != nil || len(snaps) != 2 || time.Since(began) > 10*time.Second {
		t.Fatalf("snaps %d err %v after %v", len(snaps), err, time.Since(began))
	}
}

// TestHelperProbes is the refresh process that the SIGTERM test signals.
func TestHelperProbes(t *testing.T) {
	if os.Getenv("USAGE_HELPER_PROBE") == "" {
		t.Skip("helper process only")
	}
	_, err := probeUsageDirect(context.Background())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want canceled", err)
	}
}

func TestSIGTERMToTheRefreshKillsTheProbeGroup(t *testing.T) {
	l := leaveOrphan(t)
	t.Setenv("STUB_ORPHAN_WAIT", "1")
	t.Setenv("STUB_STDOUT", "") // no result yet when the signal arrives
	helper := exec.Command(os.Args[0], "-test.run=^TestHelperProbes$")
	helper.Env = append(os.Environ(), "USAGE_HELPER_PROBE=1")
	var out strings.Builder
	helper.Stdout, helper.Stderr = &out, &out
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	// Kill is a no-op once Wait has reaped the helper.
	t.Cleanup(func() { _ = helper.Process.Kill() })
	if !l.started() {
		t.Fatal("the stub left no child")
	}
	if err := helper.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := helper.Wait(); err != nil {
		t.Fatalf("helper: %v\n%s", err, out.String())
	}
	if !l.gone() {
		t.Fatal("the child outlived the refresh")
	}
}
