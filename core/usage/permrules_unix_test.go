//go:build unix

package usage

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// Nobody writes to the pipe, so a plain read of it never ends. A link to it is
// no way around the check.
func TestLoadBashGuardRules_Pipe(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	project := t.TempDir()
	pipe := filepath.Join(project, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(project, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(pipe, filepath.Join(project, claudesettings.File)); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- LoadBashGuardRules(project).All }()
	select {
	case all := <-done:
		if !all {
			t.Error("a pipe must stop all wrapping, as a file that cannot be read")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the guard hangs on a pipe")
	}
}
