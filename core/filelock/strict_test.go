package filelock

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// GuardStrict must report a sidecar it cannot create, not fall back to an
// in-process mutex (feat-7e33d2ab re-review finding 6).
func TestGuardStrict_ReturnsSidecarError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "locks")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	release, err := GuardStrict(filepath.Join(blocker, "item"))
	if err == nil {
		release()
		t.Fatal("GuardStrict succeeded with no sidecar")
	}
}

func TestGuardStrict_SerialisesWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "item")
	const writers = 30
	counter := 0
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := GuardStrict(path)
			if err != nil {
				t.Error(err)
				return
			}
			defer release()
			v := counter
			for j := 0; j < 100; j++ {
				_ = j
			}
			counter = v + 1
		}()
	}
	wg.Wait()
	if counter != writers {
		t.Errorf("counter = %d, want %d", counter, writers)
	}
}

// lockHolderEnv names the path whose strict lock the child process holds.
const lockHolderEnv = "WIPNOTE_FILELOCK_TEST_HOLD"

// TestLockHolderChild is a child process that takes the strict lock, says so
// by a file beside it, and holds it until it is killed.
func TestLockHolderChild(t *testing.T) {
	path := os.Getenv(lockHolderEnv)
	if path == "" {
		t.Skip("runs only as a child of the try-lock test")
	}
	if _, err := GuardStrict(path); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(path+".held", nil, 0o600)
	time.Sleep(time.Minute)
}

// holdInAnotherProcess starts a process that holds path's strict lock and
// returns the function that kills it. Only the file lock can tell the test
// process: the in-process mutex is the child's own.
func holdInAnotherProcess(t *testing.T, path string) (kill func()) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHolderChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), lockHolderEnv+"="+path)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	kill = func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
	t.Cleanup(kill)
	for range 500 {
		if _, err := os.Stat(path + ".held"); err == nil {
			return kill
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the child never took the lock")
	return nil
}

// TryGuardStrict never waits: a lock that another process holds is reported,
// not waited for, and it is free again once that process is gone.
func TestTryGuardStrict_SkipsALockAnotherProcessHoldsAndTakesAFreeOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "item")
	kill := holdInAnotherProcess(t, path)
	if rel, held, err := TryGuardStrict(path); err != nil || held || rel != nil {
		t.Fatalf("a held lock: held=%v err=%v", held, err)
	}
	kill()
	rel, held, err := TryGuardStrict(path)
	if err != nil || !held {
		t.Fatalf("a free lock: held=%v err=%v", held, err)
	}
	rel()
}

// The in-process mutex is tried too: a goroutine that holds the lock is not
// waited for either.
func TestTryGuardStrict_SkipsALockThisProcessHolds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "item")
	release, err := GuardStrict(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, held, err := TryGuardStrict(path); err != nil || held {
		t.Fatalf("held=%v err=%v", held, err)
	}
}

func TestTryGuardStrict_ReturnsSidecarError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "locks")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, held, err := TryGuardStrict(filepath.Join(blocker, "item")); err == nil || held {
		t.Fatalf("held=%v err=%v", held, err)
	}
}
