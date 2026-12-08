//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// orphanPid waits for the stub to name the child it left behind.
func orphanPid(t *testing.T, file string) int {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(file); err == nil {
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatal("the stub left no child")
		}
	}
}

// gone allows a moment for the killed orphan to be reaped.
func gone(pid int) bool {
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
	}
	return false
}

func TestProbeKillsAChildThatOutlivesClaude(t *testing.T) {
	for name, quiet := range map[string]string{"holds stdout": "", "closed stdout": "1"} {
		t.Run(name, func(t *testing.T) {
			usageProject(t)
			pidFile := filepath.Join(t.TempDir(), "pid")
			t.Setenv("STUB_ORPHAN", pidFile)
			t.Setenv("STUB_ORPHAN_QUIET", quiet)
			snaps, err := probeUsageDirect(context.Background())
			// claude itself succeeded, so its report counts.
			if err != nil || len(snaps) != 2 {
				t.Errorf("snaps %d err %v", len(snaps), err)
			}
			if pid := orphanPid(t, pidFile); !gone(pid) {
				t.Fatalf("child %d outlived the probe", pid)
			}
		})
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
	usageProject(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("STUB_ORPHAN", pidFile)
	t.Setenv("STUB_ORPHAN_WAIT", "1")
	helper := exec.Command(os.Args[0], "-test.run=^TestHelperProbes$")
	helper.Env = append(os.Environ(), "USAGE_HELPER_PROBE=1")
	var out strings.Builder
	helper.Stdout, helper.Stderr = &out, &out
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = helper.Process.Kill() })
	pid := orphanPid(t, pidFile)
	if err := helper.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := helper.Wait(); err != nil {
		t.Fatalf("helper: %v\n%s", err, out.String())
	}
	if !gone(pid) {
		t.Fatalf("child %d outlived the refresh", pid)
	}
}
