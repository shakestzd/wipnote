package sessionalias

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// wantPrivate fails when the group or others have any access to path.
func wantPrivate(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if open := info.Mode().Perm() & 0o077; open != 0 {
		t.Errorf("%s is open to others: %v", path, info.Mode().Perm())
	}
}

// chmod sets a mode whatever the umask is.
func chmod(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func skipWithoutModes(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no owner, group and other modes")
	}
}

func TestNewRecordIsPrivate(t *testing.T) {
	skipWithoutModes(t)
	s, dir := newStore(t)
	if _, err := s.Set(sid, "mine"); err != nil {
		t.Fatal(err)
	}
	wantPrivate(t, filepath.Join(dir, DirName))
	wantPrivate(t, filepath.Join(dir, DirName, sid+".json"))
}

// A store an earlier build wrote is closed by the next step that may write,
// even when that step changes nothing.
func TestOpenRecordsAreTightened(t *testing.T) {
	skipWithoutModes(t)
	const other = "1f0e0d0c-1111-2222-3333-444455556666"
	for name, step := range map[string]func(*Store) error{
		"set":    func(s *Store) error { _, err := s.Set(sid, "new"); return err },
		"unlock": func(s *Store) error { _, err := s.Unlock(sid); return err },
		"automatic write on a locked record": func(s *Store) error {
			_, err := s.Write(sid, Record{Alias: "auto", Source: SourceAuto})
			return err
		},
	} {
		for _, dirMode := range []fs.FileMode{0o755, 0o700} {
			s, dir := newStore(t)
			for _, id := range []string{sid, other} {
				if _, err := s.Set(id, "mine"); err != nil {
					t.Fatal(err)
				}
				chmod(t, filepath.Join(dir, DirName, id+".json"), 0o644)
			}
			chmod(t, filepath.Join(dir, DirName), dirMode)
			if err := step(s); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			wantPrivate(t, filepath.Join(dir, DirName))
			wantPrivate(t, filepath.Join(dir, DirName, sid+".json"))
			if dirMode == 0o755 { // the folder kept nobody out of the other files
				wantPrivate(t, filepath.Join(dir, DirName, other+".json"))
			}
		}
	}
}
