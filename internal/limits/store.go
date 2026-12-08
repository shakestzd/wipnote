package limits

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/paths"
)

const (
	historyFile = "limits.jsonl"
	// repeatAfter is how often an unchanged reading is stored again. A flat
	// stretch must still show in the burn rate.
	repeatAfter = 10 * time.Minute
	// tailBytes bounds the look back for a repeat.
	tailBytes = 64 << 10
)

// Store is the snapshot history: one JSON object per line. Writers append and
// drop long-reset windows under a lock shared by every process.
type Store struct{ Dir string }

// NewStore is the store in dir.
func NewStore(dir string) *Store { return &Store{Dir: dir} }

// DefaultStore is the account-wide history, ~/.wipnote/usage. Limits belong to
// the account, so no project store holds them.
func DefaultStore() *Store { return NewStore(filepath.Join(paths.DataDir(), "usage")) }

// Append adds the snapshots in one write, so concurrent writers do not mix lines.
// It then prunes windows that reset long before the newest of them.
func (s *Store) Append(snaps ...Snapshot) error {
	if len(snaps) == 0 {
		return nil
	}
	unlock, err := s.lockWrites()
	if err != nil {
		return err
	}
	defer unlock()
	return s.write(snaps)
}

// write appends and prunes; the caller holds the write lock.
func (s *Store) write(snaps []Snapshot) error {
	if len(snaps) == 0 {
		return nil
	}
	var buf bytes.Buffer
	for _, snap := range snaps {
		line, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		buf.Write(append(line, '\n'))
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, historyFile), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	data := buf.Bytes()
	if torn(f) {
		data = append([]byte{'\n'}, data...)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return s.prune(newest(snaps))
}

// torn reports a last line cut short, which the next line must not join.
func torn(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return false
	}
	last := make([]byte, 1)
	_, err = f.ReadAt(last, info.Size()-1)
	return err == nil && last[0] != '\n'
}

// AppendChanged appends the snapshots that differ from the last stored reading
// of their meter and source, or come repeatAfter later.
func (s *Store) AppendChanged(snaps ...Snapshot) error {
	if len(snaps) == 0 {
		return nil
	}
	unlock, err := s.lockWrites()
	if err != nil {
		return err
	}
	defer unlock()
	recent, err := s.read(tailBytes)
	if err != nil {
		return err
	}
	var fresh []Snapshot
	for _, snap := range snaps {
		if !repeats(recent, snap) {
			fresh = append(fresh, snap)
		}
	}
	return s.write(fresh)
}

func repeats(history []Snapshot, s Snapshot) bool {
	for i := len(history) - 1; i >= 0; i-- {
		h := history[i]
		if h.meter() == s.meter() && h.Source == s.Source {
			return h.Percent == s.Percent && h.ResetsAt.Equal(s.ResetsAt) && s.TakenAt.Sub(h.TakenAt) < repeatAfter
		}
	}
	return false
}

// History returns every stored snapshot in the order written.
func (s *Store) History() ([]Snapshot, error) { return s.read(0) }

// HistoryWithin is History, or nothing when the file holds more than max
// bytes. A hook uses it to bound what it reads.
func (s *Store) HistoryWithin(max int64) ([]Snapshot, error) {
	info, err := os.Stat(filepath.Join(s.Dir, historyFile))
	if err == nil && info.Size() > max {
		return nil, nil
	}
	return s.History()
}

// read returns the snapshots in the last tail bytes, or all when tail is 0.
// A line that does not parse is skipped.
func (s *Store) read(tail int64) ([]Snapshot, error) {
	f, err := os.Open(filepath.Join(s.Dir, historyFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && tail > 0 && info.Size() > tail {
		if _, err := f.Seek(info.Size()-tail, io.SeekStart); err != nil {
			return nil, err
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var out []Snapshot
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		var snap Snapshot
		if json.Unmarshal(line, &snap) == nil && snap.Kind != "" {
			out = append(out, snap)
		}
	}
	return out, nil
}
