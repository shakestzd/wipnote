package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/daemon"
)

// stubEnsureFn installs fn as the ensure and returns a project root.
func stubEnsureFn(t *testing.T, fn func(onReplace func()) (daemon.EnsureResult, error)) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := ensureDaemonFn
	ensureDaemonFn = func(_ context.Context, _, _ string, _ int, onReplace func()) (daemon.EnsureResult, error) {
		return fn(onReplace)
	}
	t.Cleanup(func() { ensureDaemonFn = old })
	return root
}

// stubKeepAttached counts keep-attached starts.
func stubKeepAttached(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	old := keepAttachedFn
	keepAttachedFn = func(context.Context, string, int, time.Duration) { n.Add(1) }
	t.Cleanup(func() { keepAttachedFn = old })
	return &n
}

// A launcher that is replacing an older daemon waits for the replacement and
// launches with the guarantee, though it outlasts the normal join budget
// (bug-a033f695).
func TestDaemonEnsure_WaitsForReplacement(t *testing.T) {
	stubKeepAttached(t)
	root := stubEnsureFn(t, func(onReplace func()) (daemon.EnsureResult, error) {
		onReplace()
		time.Sleep(300 * time.Millisecond) // the stop and the new writer's bind
		return daemon.EnsureResult{Socket: "/tmp/w.sock", Replaced: &daemon.LeaseRecord{Version: "0.97.0", PID: 7}}, nil
	})
	var out bytes.Buffer
	env := startDaemonEnsure(root).sessionEnv(&out, 50*time.Millisecond)
	if len(env) != 1 || !strings.HasSuffix(env[0], "=/tmp/w.sock") {
		t.Fatalf("env = %v, want the new daemon's socket published", env)
	}
	if !strings.Contains(out.String(), "replaced") || !strings.Contains(out.String(), "guaranteed") {
		t.Fatalf("out = %q, want the replaced notice and the guarantee line", out.String())
	}
}

// Without a replacement the join budget is unchanged.
func TestDaemonEnsure_NoReplacementKeepsBudget(t *testing.T) {
	stubKeepAttached(t)
	release := make(chan struct{})
	defer close(release)
	root := stubEnsureFn(t, func(func()) (daemon.EnsureResult, error) {
		<-release
		return daemon.EnsureResult{}, daemon.ErrDaemonStarting
	})
	start := time.Now()
	if env := startDaemonEnsure(root).sessionEnv(&bytes.Buffer{}, 50*time.Millisecond); env != nil {
		t.Fatalf("env = %v, want none", env)
	}
	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Fatalf("waited %v, want at most the join budget", elapsed)
	}
}

// A guaranteed launcher keeps itself attached for its session; a failed
// ensure starts no keeper.
func TestDaemonEnsure_KeepsAttachedOnlyWhenGuaranteed(t *testing.T) {
	n := stubKeepAttached(t)
	root := stubEnsureFn(t, func(func()) (daemon.EnsureResult, error) {
		return daemon.EnsureResult{Socket: "/tmp/w.sock"}, nil
	})
	startDaemonEnsure(root).sessionEnv(&bytes.Buffer{}, time.Second)
	waitFor(t, func() bool { return n.Load() == 1 })

	root = stubEnsureFn(t, func(func()) (daemon.EnsureResult, error) {
		return daemon.EnsureResult{}, daemon.ErrDaemonStarting
	})
	startDaemonEnsure(root).sessionEnv(&bytes.Buffer{}, time.Second)
	time.Sleep(50 * time.Millisecond)
	if got := n.Load(); got != 1 {
		t.Fatalf("keeper starts = %d, want none for a failed ensure", got)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition never held")
}
