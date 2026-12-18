package sessionalias

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// A session name can repeat what its owner typed, so only the owner may read
// the records.
const (
	dirPerm  fs.FileMode = 0o700
	filePerm fs.FileMode = 0o600
)

// secureDir makes the alias folder and closes it to other users. A folder found
// open had open files too, so they are closed first.
func (s *Store) secureDir() error {
	if err := os.MkdirAll(filepath.Dir(s.dir), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(s.dir, dirPerm); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(s.dir)
	if err != nil || info.Mode().Perm()&^dirPerm == 0 {
		return err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := tighten(filepath.Join(s.dir, e.Name()), filePerm); err != nil {
			return err
		}
	}
	return os.Chmod(s.dir, dirPerm)
}

// tighten takes away every permission of a file beyond perm. A missing file is
// fine, and a symlink is left alone because chmod would follow it.
func tighten(path string, perm fs.FileMode) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&^perm == 0 {
		return err
	}
	// A temporary file can be renamed away between the two calls.
	if err := os.Chmod(path, perm); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// tightenRecord closes a record that is read but not rewritten.
func (s *Store) tightenRecord(sessionID string, found bool) error {
	if !found {
		return nil
	}
	path, err := s.path(sessionID)
	if err != nil {
		return err
	}
	if err := s.secureDir(); err != nil {
		return err
	}
	return tighten(path, filePerm)
}
