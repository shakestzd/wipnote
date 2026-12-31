package gate

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/flock"
)

func heldCheck(t *testing.T) *flock.Flock {
	t.Helper()
	return heldCheckBy(t, strconv.Itoa(os.Getpid()))
}

func heldCheckBy(t *testing.T, pid string) *flock.Flock {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WIPNOTE_CHECK_HOLDER", "")
	t.Setenv("WIPNOTE_CHECK_WAIT_SECONDS", "")
	path := filepath.Join(home, ".wipnote", "locks", "check.lock")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("check --gate PID "+pid+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	lock := flock.New(path)
	if err := lock.Lock(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Unlock() })
	return lock
}

func stubStreamingGo(t *testing.T) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	bin := t.TempDir()
	const script = `#!/bin/sh
printf '{"Output":"started holder=%s wait=%s"}\n' "$WIPNOTE_CHECK_HOLDER" "$WIPNOTE_CHECK_WAIT_SECONDS"
`
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

func TestHeavyStreaming(t *testing.T) {
	stubStreamingGo(t)
	self := strconv.Itoa(os.Getpid())
	checkStreaming(t, self, self, 0)
	checkStreaming(t, self, strconv.Itoa(os.Getppid()), 1)
	checkStreaming(t, "2147483647", "2147483647", 1)
	checkStreaming(t, self, "", 1)
}

func checkStreaming(t *testing.T, holder, marker string, want int) {
	t.Helper()
	lock := heldCheckBy(t, holder)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "../../scripts/go-test-streaming.sh", "-p", "2", "./example")
	cmd.Env = append(os.Environ(), "WIPNOTE_CHECK_HOLDER="+marker)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	scan := bufio.NewScanner(stderr)
	waits := 0
	for scan.Scan() {
		if strings.Contains(scan.Text(), "Waiting for heavy check:") {
			waits++
			if err := lock.Unlock(); err != nil {
				t.Fatal(err)
			}
		}
	}
	err = cmd.Wait()
	if err != nil || waits != want || !strings.Contains(stdout.String(), "started") {
		t.Errorf("holder=%s marker=%s waits=%d: %v %s", holder, marker, waits, err, stdout.String())
	}
}

func TestHeavyCrash(t *testing.T) {
	if os.Getenv("TEST_CRASH_CHECK") == "1" {
		t.Setenv("HOME", os.Getenv("TEST_CHECK_HOME"))
		if _, _, err := acquireCheck(t.Context(), os.Stderr); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		return
	}
	lock := heldCheck(t)
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHeavyCrash$")
	child.Env = append(os.Environ(), "TEST_CRASH_CHECK=1", "TEST_CHECK_HOME="+os.Getenv("HOME"))
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer child.Process.Kill()
	for {
		b, _ := os.ReadFile(lock.Path())
		if strings.Contains(string(b), "PID "+strconv.Itoa(child.Process.Pid)) {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("child never acquired check lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	if ok, err := lock.TryLock(); !ok || err != nil {
		t.Fatalf("dead holder blocked lock: %v", err)
	}
}

func TestHeavyNestedGate(t *testing.T) {
	parent := heldCheck(t)
	t.Setenv("WIPNOTE_CHECK_HOLDER", strconv.Itoa(os.Getpid()))
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	_, release, err := acquireCheck(ctx, &out)
	if err != nil {
		t.Fatalf("nested gate waited: %v, %s", err, out.String())
	}
	release()
	if out.Len() != 0 || os.Getenv("WIPNOTE_CHECK_HOLDER") != strconv.Itoa(os.Getpid()) {
		t.Fatal("nested gate changed holder or reported waiting")
	}
	probe := flock.New(parent.Path())
	if ok, err := probe.TryLock(); err != nil || ok {
		if ok {
			probe.Unlock()
		}
		t.Fatalf("parent lock lost: acquired=%v error=%v", ok, err)
	}
}

func TestHeavyStaleMarker(t *testing.T) {
	for _, tc := range [][2]string{{strconv.Itoa(os.Getpid()), strconv.Itoa(os.Getppid())}, {"2147483647", "2147483647"}} {
		heldCheckBy(t, tc[0])
		t.Setenv("WIPNOTE_CHECK_HOLDER", tc[1])
		expectCheckWait(t)
	}
}

func TestHeavyHandover(t *testing.T) {
	if home := os.Getenv("TEST_HANDOVER_HOME"); home != "" {
		t.Setenv("HOME", home)
		if os.Getenv("WIPNOTE_CHECK_HOLDER") != strconv.Itoa(os.Getppid()) {
			t.Fatal("missing live former holder")
		}
		if got := expectCheckWait(t); !strings.Contains(got, "another check is starting") {
			t.Errorf("missing handover notice: %q", got)
		}
		return
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WIPNOTE_CHECK_HOLDER", "")
	marker, release, err := acquireCheck(t.Context(), os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	// The child inherits the first owner's marker, even after release.
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHeavyHandover$")
	child.Env = append(os.Environ(), "TEST_HANDOVER_HOME="+home, "WIPNOTE_CHECK_HOLDER="+marker)
	release()
	next := flock.New(filepath.Join(home, ".wipnote", "locks", "check.lock"))
	if ok, err := next.TryLock(); err != nil || !ok {
		t.Fatalf("new owner could not acquire lock: %v", err)
	}
	defer next.Unlock()
	// The new owner has the lock but hasn't written its PID yet.
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("handover: %v\n%s", err, out)
	}
}

func expectCheckWait(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	var out bytes.Buffer
	_, release, err := acquireCheck(ctx, &out)
	cancel()
	if err == nil {
		release()
	}
	if !errors.Is(err, context.DeadlineExceeded) || strings.Count(out.String(), "Waiting for heavy check") != 1 {
		t.Errorf("marker %s bypassed live lock: %v %q", os.Getenv("WIPNOTE_CHECK_HOLDER"), err, out.String())
	}
	return out.String()
}

func TestHeavyStubTempDir(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("TMPDIR", parent)
	stubStreamingGo(t)
	if os.TempDir() == parent {
		t.Fatal("streaming stub shares the caller's log directory")
	}
}
