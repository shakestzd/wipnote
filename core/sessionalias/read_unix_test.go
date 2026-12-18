//go:build !windows

package sessionalias

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Opening a pipe with no writer waits for ever.
func TestPipeRecordIsRefused(t *testing.T) {
	s, dir := newStore(t)
	if err := os.Mkdir(filepath.Join(dir, DirName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, DirName, sid+".json"), 0o600); err != nil {
		t.Skipf("no pipes here: %v", err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := s.Get(sid); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a pipe was read as a record")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still reading the pipe")
	}
}
