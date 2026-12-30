//go:build unix

package config

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// Nobody writes to the pipe, so a plain read of it never ends.
func TestWhyRefusesAPipe(t *testing.T) {
	c := newConfig(t)
	path := filepath.Join(filepath.Dir(fixture(t, c.project.given, ".claude/x", "")), "settings.json")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := c.Why("Read"); done <- err }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), claudesettings.File) || !strings.Contains(err.Error(), "not a regular file") {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("why hangs on a pipe")
	}
}
