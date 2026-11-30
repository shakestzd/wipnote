package filelock

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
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
