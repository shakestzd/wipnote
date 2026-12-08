package limits

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestHelperHoldsALock is the other process in the lock tests: it takes a lock,
// says so and waits to be killed.
func TestHelperHoldsALock(t *testing.T) {
	dir := os.Getenv("LIMITS_HOLD_DIR")
	if dir == "" {
		t.Skip("helper process only")
	}
	s := NewStore(dir)
	var err error
	if os.Getenv("LIMITS_HOLD") == "probe" {
		_, _, err = s.TryProbeLock()
	} else {
		_, err = s.lockWrites()
	}
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("held\n")
	time.Sleep(time.Minute)
}

// holder starts a process that holds the named lock and returns its kill.
func holder(t *testing.T, dir, lock string) (kill func()) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperHoldsALock$")
	cmd.Env = append(os.Environ(), "LIMITS_HOLD_DIR="+dir, "LIMITS_HOLD="+lock)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	kill = func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
	t.Cleanup(kill)
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("helper said %q err %v", line, err)
	}
	return kill
}

func age(t *testing.T, path string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

// Point 1: a live writer keeps its lock however old the file looks.
func TestWriteLockHasNoTimedTakeover(t *testing.T) {
	prev := writeWait
	writeWait = 200 * time.Millisecond
	t.Cleanup(func() { writeWait = prev })
	s := NewStore(t.TempDir())
	kill := holder(t, s.Dir, "write")
	age(t, filepath.Join(s.Dir, "limits.jsonl.lock"))
	snap := reading(SourceStatusLine, refreshNow, refreshNow.Add(time.Hour))
	if err := s.AppendChanged(snap); err == nil {
		t.Fatal("wrote past a live writer")
	}
	kill()
	if err := s.AppendChanged(snap); err != nil {
		t.Fatalf("dead writer still holds the lock: %v", err)
	}
}

// Point 2: the same for the probe lock, and a dead probe frees it at once.
func TestProbeLockIsHeldUntilItsProcessDies(t *testing.T) {
	s := NewStore(t.TempDir())
	kill := holder(t, s.Dir, "probe")
	age(t, filepath.Join(s.Dir, "refresh.lock"))
	if _, ok, err := s.TryProbeLock(); ok || err != nil {
		t.Fatalf("took a live lock: ok %v err %v", ok, err)
	}
	kill()
	unlock, ok, err := s.TryProbeLock()
	if !ok || err != nil {
		t.Fatalf("dead probe still holds the lock: ok %v err %v", ok, err)
	}
	unlock()
	if _, ok, _ := s.TryProbeLock(); !ok {
		t.Fatal("released lock still held")
	}
}
