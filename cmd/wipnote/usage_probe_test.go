package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/limits"
)

func autoRefresh(t *testing.T) (string, error) {
	t.Helper()
	return runUsage("refresh", "--if-older", "15m")
}

func logLines(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(limits.DefaultStore().Dir, "refresh.log"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// Point 5: an automatic probe leaves nothing in the project.
func TestAutoProbeAddsNoLedgerRowOrRunFolder(t *testing.T) {
	dir, argvFile := usageProject(t)
	if out, err := autoRefresh(t); err != nil || out != "" {
		t.Fatalf("out %q err %v", out, err)
	}
	argv, _ := os.ReadFile(argvFile)
	if got := strings.Join(strings.Fields(string(argv)), " "); got != "--output-format stream-json --verbose -p /usage --model haiku" {
		t.Errorf("argv %q", got)
	}
	if got, err := limits.DefaultStore().History(); err != nil || len(got) != 2 {
		t.Fatalf("history %+v err %v", got, err)
	}
	if rows, err := delegationledger.NewStore(filepath.Join(dir, ".wipnote")).ReadAll(); err != nil || len(rows) != 0 {
		t.Errorf("ledger rows %v err %v", rows, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, ".wipnote")); len(entries) != 0 {
		t.Errorf("project store gained %v", entries)
	}
	if got := logLines(t); len(got) != 1 || got[0] != "2026-12-07T14:00:00Z ok: 2 meters" {
		t.Errorf("log %q", got)
	}
}

func TestAutoProbeLogCapsAt200Lines(t *testing.T) {
	usageProject(t)
	var old strings.Builder
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&old, "old %d\n", i)
	}
	dir := limits.DefaultStore().Dir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "refresh.log"), []byte(old.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := autoRefresh(t); err != nil {
		t.Fatal(err)
	}
	got := logLines(t)
	if len(got) != 200 || got[0] != "old 52" || got[198] != "old 250" || !strings.Contains(got[199], "ok:") {
		t.Fatalf("%d lines, first %q last %q", len(got), got[0], got[len(got)-1])
	}
}

// Point 3: a second child that follows a failed one does not probe again.
func TestSecondChildAfterAFailedProbeDoesNotProbe(t *testing.T) {
	_, argvFile := usageProject(t)
	t.Setenv("STUB_EXIT", "3")
	if _, err := autoRefresh(t); err == nil {
		t.Fatal("failed probe reported success")
	}
	if got := logLines(t); len(got) != 1 || !strings.Contains(got[0], "failed:") || !strings.Contains(got[0], "exit status 3") {
		t.Fatalf("log %q", got)
	}
	if err := os.Remove(argvFile); err != nil {
		t.Fatal(err)
	}
	if out, err := autoRefresh(t); err != nil || out != "" || probed(argvFile) {
		t.Fatalf("out %q err %v probed %v", out, err, probed(argvFile))
	}
}

// Point 2: a hung probe is killed with everything it started.
func TestAutoProbeDeadlineKillsTheProcessGroup(t *testing.T) {
	if usageProbeTimeout != 90*time.Second {
		t.Fatalf("deadline %v, want 90s", usageProbeTimeout)
	}
	usageProject(t)
	usageProbeTimeout = 500 * time.Millisecond
	t.Cleanup(func() { usageProbeTimeout = 90 * time.Second })
	survivor := filepath.Join(t.TempDir(), "survivor")
	t.Setenv("STUB_HANG", survivor)
	began := time.Now()
	_, err := autoRefresh(t)
	if err == nil || !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("err %v", err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("returned after %v", took)
	}
	time.Sleep(3 * time.Second)
	if probed(survivor) {
		t.Fatal("the probe's child process outlived the deadline")
	}
	if unlock, ok, _ := limits.DefaultStore().TryProbeLock(); !ok {
		t.Fatal("probe lock still held")
	} else {
		unlock()
	}
}
