package gate

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/flock"
)

func TestHeavyGateWait(t *testing.T) {
	heldCheck(t)
	var out strings.Builder
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	_, err := RunManagedGate(ctx, "plain check", "", nil, io.Discard, &out, "sh", "-c", "echo unexpected")
	if !errors.Is(err, context.DeadlineExceeded) || strings.Count(out.String(), "check --gate PID "+strconv.Itoa(os.Getpid())) != 1 {
		t.Fatalf("expected one wait then cancellation, got %v %q", err, out.String())
	}
}

type releaseOnWait struct {
	lock  *flock.Flock
	waits int
}

func (w *releaseOnWait) Write(b []byte) (int, error) {
	if strings.Contains(string(b), "Waiting for heavy check:") {
		w.waits++
		if err := w.lock.Unlock(); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

func TestHeavyCompletionRecheck(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WIPNOTE_CHECK_HOLDER", "")
	writeNestedFile(t, root, ".wipnote/features/.keep", "")
	writeNestedFile(t, root, "package.json", `{"scripts":{"test":"true"}}`)
	writeNestedFile(t, root, "bin/npm", "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(root, "bin", "npm"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(root, "bin")+":"+os.Getenv("PATH"))
	opts := RunOptions{ProjectRoot: root, SessionID: "session-check", Source: "check", Phase: "quality", Harness: "codex", Stdout: io.Discard, Stderr: io.Discard}
	if _, err := RunSession(opts); err != nil {
		t.Fatal(err)
	}
	w := &releaseOnWait{lock: heldCheck(t)}
	if err := ValidateCompletionRecord(root, opts.SessionID, "", opts.Harness, io.Discard, w); err != nil {
		t.Fatal(err)
	}
	if w.waits != 1 {
		t.Fatalf("completion waited %d times, want 1", w.waits)
	}
}

func TestHeavyGateRunsScript(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WIPNOTE_CHECK_HOLDER", "")
	stubStreamingGo(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	out, err := RunManagedGate(ctx, "test script", "", os.Environ(), io.Discard, io.Discard, "bash", "../../scripts/go-test-streaming.sh", "-p", "2", "./example")
	if err != nil || !strings.Contains(out, "holder="+strconv.Itoa(os.Getpid())) || strings.Contains(out, "Waiting for heavy check") {
		t.Fatalf("script did not share gate lock: %v %s", err, out)
	}
}

func TestHeavyCancelledBeforeWait(t *testing.T) {
	heldCheck(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out strings.Builder
	_, _, err := acquireCheck(ctx, &out)
	if !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatalf("cancelled check: %v output %q", err, out.String())
	}
}
