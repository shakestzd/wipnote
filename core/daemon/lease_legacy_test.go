package daemon

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// A live pid whose command line cannot be read may be a writer. The state names
// it, and a new writer may still start: a reused pid must not block one forever.
func TestInspectLease_NamesALivePIDItCannotIdentify(t *testing.T) {
	saved := legacyWriter
	t.Cleanup(func() { legacyWriter = saved })
	for name, tc := range map[string]struct {
		writer  bool
		err     error
		status  LeaseStatus
		wantPID bool
	}{
		"writer":          {true, nil, LeaseLegacyHeld, true},
		"another program": {false, nil, LeaseFree, false},
		"unreadable":      {false, os.ErrPermission, LeaseFree, true},
	} {
		t.Run(name, func(t *testing.T) {
			legacyWriter = func(int) (bool, error) { return tc.writer, tc.err }
			root, pid := legacyChild(t)
			want := 0
			if tc.wantPID {
				want = pid
			}
			if st := InspectLease(root); st.Status != tc.status || st.LegacyPID != want {
				t.Fatalf("state = %+v, want status %d and pid %d", st, tc.status, want)
			}
		})
	}
}

// The process can exit while its command line is read.
func TestInspectLease_ForgetsAPIDThatExitsDuringTheCheck(t *testing.T) {
	saved := legacyWriter
	t.Cleanup(func() { legacyWriter = saved })
	root, pid := legacyChild(t)
	legacyWriter = func(int) (bool, error) {
		p, err := os.FindProcess(pid)
		if err != nil {
			t.Fatal(err)
		}
		_ = p.Kill()
		_, _ = p.Wait()
		return false, errors.New("no such process")
	}
	if st := InspectLease(root); st.Held() || st.LegacyPID != 0 {
		t.Fatalf("state = %+v, want free with no pid", st)
	}
}

// legacyChild starts a process that writer.pid names.
func legacyChild(t *testing.T) (root string, pid int) {
	t.Helper()
	child := exec.Command("sleep", "30")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill(); _ = child.Wait() })
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".wipnote"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LegacyLeasePath(root), []byte(strconv.Itoa(child.Process.Pid)), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, child.Process.Pid
}
