package gate

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var originalHome = os.Getenv("HOME")

func TestMain(m *testing.M) {
	os.Unsetenv("WIPNOTE_CHECK_WAIT_SECONDS")
	// The crash helper inherits its parent's temporary home and dies before cleanup.
	if os.Getenv("TEST_CRASH_CHECK") == "1" {
		m.Run()
		return
	}
	home, err := os.MkdirTemp("", "gate-home-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(home)
	if err := os.Setenv("HOME", home); err != nil {
		panic(err)
	}
	m.Run()
}

func TestGateTemporaryHome(t *testing.T) {
	if home := os.Getenv("HOME"); home == "" || home == originalHome {
		t.Fatal("gate tests still use the inherited home")
	}
}

func TestCheckWaitDefaults(t *testing.T) {
	script, err := os.ReadFile("../../scripts/go-test-streaming.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "$wait_limit = 1800 unless") {
		t.Error("expected a 30 minute streaming default")
	}
	for _, value := range []string{"", "-1", "bad", "1.5", "9223372037"} {
		t.Setenv("WIPNOTE_CHECK_WAIT_SECONDS", value)
		if got := checkWaitLimit(); got != 30*time.Minute {
			t.Errorf("limit %q gave %v, want 30 minutes", value, got)
		}
	}
}

func TestStreamingInvalidWait(t *testing.T) {
	heldCheck(t)
	stubStreamingGo(t)
	t.Setenv("WIPNOTE_CHECK_WAIT_SECONDS", "-1")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "bash", "../../scripts/go-test-streaming.sh", "-p", "2", "./example").CombinedOutput()
	if err == nil || ctx.Err() != context.DeadlineExceeded || !strings.Contains(string(out), "Waiting for heavy check") {
		t.Fatalf("invalid wait should keep waiting: %v %s", err, out)
	}
}

func TestCheckWaitLimit(t *testing.T) {
	heldCheckBy(t, "12345")
	t.Setenv(holderEnv, "12346")
	t.Setenv("WIPNOTE_CHECK_WAIT_SECONDS", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var out strings.Builder
	start := time.Now()
	holder, release, err := acquireCheck(ctx, &out)
	if err != nil || holder != "" || time.Since(start) < time.Second {
		t.Fatalf("expected unlocked fallback after waiting, got %q %v %s", holder, err, out.String())
	}
	release()
	assertWaitWarning(t, out.String(), "12345")
}

func assertWaitWarning(t *testing.T, out, pid string) {
	t.Helper()
	_, warning, ok := strings.Cut(out, "warning: running without the check lock")
	if !ok || !strings.Contains(warning, "PID "+pid) || strings.Count(out, "Waiting for heavy check:") != 1 {
		t.Fatalf("expected one wait and a warning naming the holder: %q", out)
	}
}

func TestNestedStreamingCleanEnvironment(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	stubStreamingGo(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	out, err := RunManagedGate(ctx, "nested", "", nil, io.Discard, io.Discard,
		"env", "-i", "HOME="+os.Getenv("HOME"), "PATH="+os.Getenv("PATH"), "TMPDIR="+os.Getenv("TMPDIR"),
		"WIPNOTE_CHECK_WAIT_SECONDS=1", "bash", "../../scripts/go-test-streaming.sh", "-p", "2", "./example")
	if err != nil || time.Since(start) < time.Second || !strings.Contains(out, "started holder= wait=0") {
		t.Fatalf("nested script failed to wait and run: %v %s", err, out)
	}
	assertWaitWarning(t, out, strconv.Itoa(os.Getpid()))
}

func TestCheckWaitOnce(t *testing.T) {
	heldCheck(t)
	stubStreamingGo(t)
	t.Setenv("WIPNOTE_CHECK_WAIT_SECONDS", "2")
	env := os.Environ()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	run := func(args ...string) string {
		t.Helper()
		out, err := RunManagedGate(ctx, "probe", "", env, io.Discard, io.Discard, args...)
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return out
	}
	start := time.Now()
	first := run("go")
	waited := time.Since(start)
	start = time.Now()
	second := run("bash", "../../scripts/go-test-streaming.sh", "-p", "2", "./example")
	// The two commands are timed apart, so a busy machine cannot fail the test.
	if again := time.Since(start); waited < 2*time.Second || again >= 2*time.Second ||
		!strings.Contains(first, "started holder= wait=0") || !strings.Contains(second, "started holder= wait=0") {
		t.Fatalf("expected one wait, got %v and %v: %q %q", waited, again, first, second)
	}
}

func TestCheckZeroTriesFreeLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WIPNOTE_CHECK_WAIT_SECONDS", "0")
	for _, script := range []bool{false, true} {
		out, err := checkProbe(t, script)
		if err != nil || !strings.Contains(out, "started holder=") || strings.Contains(out, "holder= wait=") || !strings.Contains(out, "wait=0") {
			t.Fatalf("script=%t expected a holder with zero wait: %v %s", script, err, out)
		}
	}
}

// Several short waits share one limit, so a check never waits longer in total.
func TestCheckWaitBudget(t *testing.T) {
	lock := heldCheck(t)
	t.Setenv("WIPNOTE_CHECK_WAIT_SECONDS", "3")
	go func() {
		time.Sleep(1200 * time.Millisecond)
		lock.Unlock()
	}()
	holder, release, err := acquireCheck(t.Context(), io.Discard)
	if err != nil || holder == "" {
		t.Fatalf("expected the lock, got %q %v", holder, err)
	}
	release()
	if got := checkWaitLimit(); got >= 3*time.Second {
		t.Fatalf("%v left after a wait of over a second, want less than 3s", got)
	}
}

func TestCheckCancelledWithoutLock(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	readOnlyCheckPath(t, home)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	started := filepath.Join(t.TempDir(), "started")
	_, err := RunManagedGate(ctx, "probe", "", nil, io.Discard, io.Discard, "touch", started)
	if _, statErr := os.Stat(started); !errors.Is(err, context.Canceled) || !os.IsNotExist(statErr) {
		t.Fatalf("a cancelled check started its command: %v %v", err, statErr)
	}
}

func TestCheckWithoutHome(t *testing.T) {
	script, err := filepath.Abs("../../scripts/go-test-streaming.sh")
	if err != nil {
		t.Fatal(err)
	}
	stubStreamingGo(t)
	t.Setenv(holderEnv, "")
	t.Setenv("HOME", "")
	t.Chdir(t.TempDir())
	var out strings.Builder
	if _, err := RunManagedGate(t.Context(), "probe", "", nil, &out, &out, "go"); err != nil || !strings.Contains(out.String(), "warning: running without the check lock") {
		t.Errorf("gate without a home: %v %s", err, out.String())
	}
	text, err := exec.Command("bash", script, "-p", "2", "./example").CombinedOutput()
	if err != nil || !strings.Contains(string(text), "warning: running without the check lock") {
		t.Errorf("script without a home: %v %s", err, text)
	}
	if _, err := os.Stat(".wipnote"); err == nil {
		t.Error("the lock folder was made in the working directory")
	}
}
