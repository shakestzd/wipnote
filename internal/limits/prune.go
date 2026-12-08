package limits

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// keepAfterReset is how long a window's snapshots stay after it reset.
const keepAfterReset = 14 * 24 * time.Hour

// prune drops snapshots of windows that reset more than keepAfterReset before
// now. It replaces the file through a rename; the caller holds the write lock.
// A line that does not parse is kept.
func (s *Store) prune(now time.Time) error {
	path := filepath.Join(s.Dir, historyFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	cutoff := now.Add(-keepAfterReset)
	var kept []byte
	for _, line := range bytes.SplitAfter(data, []byte{'\n'}) {
		var snap Snapshot
		if json.Unmarshal(line, &snap) == nil && !snap.ResetsAt.IsZero() && snap.ResetsAt.Before(cutoff) {
			continue
		}
		kept = append(kept, line...)
	}
	if len(kept) == len(data) {
		return nil
	}
	return replaceFile(path, kept)
}

// replaceFile writes data to a temporary file and renames it over path.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// newest is the latest TakenAt among snaps.
func newest(snaps []Snapshot) time.Time {
	var at time.Time
	for _, s := range snaps {
		if s.TakenAt.After(at) {
			at = s.TakenAt
		}
	}
	return at
}
