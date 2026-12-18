package collector

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A launcher's watchdog follows a moved store: the lease and the session's
// pid file go to the new folder, and the old pid file is removed.
func TestSharedWatch_FollowsAMovedStore(t *testing.T) {
	old, moved := t.TempDir(), t.TempDir()
	for _, d := range []string{old, moved} {
		if err := os.MkdirAll(filepath.Join(d, ".wipnote"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rec := SharedRecord{PID: os.Getpid(), Port: 4318, StartedAt: time.Now()}
	if err := writeSharedRecord(old, rec); err != nil {
		t.Fatal(err)
	}
	w := &sharedWatch{c: NewSharedCollector(SharedCollectorOpts{}), sessionID: "sess-1", projectDir: old, rec: rec, exportPort: rec.Port}
	w.writePID(rec)
	oldPID := filepath.Join(old, ".wipnote", "sessions", "sess-1", ".collector-pid")

	w.followMove() // the store has not moved
	if _, err := os.Stat(oldPID); err != nil || w.dir() != old {
		t.Fatalf("the watchdog left a store that had not moved: %v", err)
	}

	prev := MovedProjectDir
	MovedProjectDir = func(dir string) string {
		if dir == old {
			return moved
		}
		return dir
	}
	t.Cleanup(func() { MovedProjectDir = prev })
	w.followMove()
	if got, err := ReadSharedRecord(moved); err != nil || got.PID != rec.PID || got.Port != rec.Port {
		t.Errorf("the lease is not in the new folder: %+v %v", got, err)
	}
	if _, err := ReadSharedRecord(old); err == nil {
		t.Error("the lease is still in the old folder")
	}
	if alive, pid := IsCollectorAlive(filepath.Join(moved, ".wipnote", "sessions", "sess-1")); !alive || pid != rec.PID {
		t.Errorf("the session's pid file is not in the new folder: alive=%v pid=%d", alive, pid)
	}
	if _, err := os.Stat(oldPID); err == nil {
		t.Error("the session's pid file is still in the old folder")
	}
}

// A lease the new folder already holds is kept.
func TestAdoptSharedRecord_KeepsTheNewFoldersLease(t *testing.T) {
	old, moved := t.TempDir(), t.TempDir()
	here := SharedRecord{PID: os.Getpid(), Port: 4318, StartedAt: time.Now()}
	if err := os.MkdirAll(filepath.Join(old, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(moved, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeSharedRecord(moved, here); err != nil {
		t.Fatal(err)
	}
	other := SharedRecord{PID: os.Getpid(), Port: 4999, StartedAt: time.Now()}
	if err := writeSharedRecord(old, other); err != nil {
		t.Fatal(err)
	}
	if !AdoptSharedRecord(old, moved) {
		t.Fatal("adopt reports no collector in the new folder")
	}
	if got, _ := ReadSharedRecord(moved); got.Port != here.Port {
		t.Errorf("adopt replaced the new folder's lease: port %d", got.Port)
	}
}
