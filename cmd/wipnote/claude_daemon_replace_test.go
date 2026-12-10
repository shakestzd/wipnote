package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/daemon"
)

// stubEnsureResult replaces the daemon ensure with one that returns res.
func stubEnsureResult(t *testing.T, res daemon.EnsureResult) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := ensureDaemonFn
	ensureDaemonFn = func(context.Context, string, string, int, func()) (daemon.EnsureResult, error) { return res, nil }
	t.Cleanup(func() { ensureDaemonFn = old })
	return root
}

// The launcher hands its own version and a verified stopper to the ensure, so
// an older daemon that nobody holds can be replaced (bug-a033f695).
func TestLauncherEnsureOptions_CarryVersionAndStopper(t *testing.T) {
	opts := launcherEnsureOptions()
	if opts.SelfVersion != version || opts.StopOlder == nil {
		t.Fatalf("options = %+v, want SelfVersion %q and a stopper", opts, version)
	}
}

// A replaced daemon gets one line that says so, and no "left running" line.
func TestDaemonEnsure_ReplacedIsOneLine(t *testing.T) {
	root := stubEnsureResult(t, daemon.EnsureResult{
		Socket: "/tmp/x.sock", Replaced: &daemon.LeaseRecord{Version: "0.97.0", PID: 42},
	})
	var out bytes.Buffer
	startDaemonEnsure(root).sessionEnv(&out, time.Second)
	got := out.String()
	if strings.Count(got, "replaced") != 1 || strings.Contains(got, "left running") {
		t.Fatalf("output = %q, want one replaced line and no left-running line", got)
	}
}

// An older daemon that other sessions hold is named with their count.
func TestDaemonEnsure_HeldOlderNamesSessions(t *testing.T) {
	oldVersion := version
	version = "0.81.0"
	t.Cleanup(func() { version = oldVersion })
	root := stubEnsureResult(t, daemon.EnsureResult{Socket: "/tmp/x.sock", OlderHeldBy: 2})
	writeOlderLeaseForTest(t, root)
	var out bytes.Buffer
	startDaemonEnsure(root).sessionEnv(&out, time.Second)
	if got := out.String(); !strings.Contains(got, "2 sessions use it") || strings.Contains(got, "idles out") {
		t.Fatalf("output = %q, want the holder count and no idle-out promise", got)
	}
}
