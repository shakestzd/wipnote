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

	"github.com/gofrs/flock"

	"github.com/shakestzd/wipnote/core/filelock"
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

// Store is the append-only snapshot history: one JSON object per line.
type Store struct{ Dir string }

// NewStore is the store in dir.
func NewStore(dir string) *Store { return &Store{Dir: dir} }

// DefaultStore is the account-wide history, ~/.wipnote/usage. Limits belong to
// the account, so no project store holds them.
func DefaultStore() *Store { return NewStore(filepath.Join(paths.DataDir(), "usage")) }

// Append locks the history while separating a torn line and writing the batch.
func (s *Store) Append(snaps ...Snapshot) error {
	return s.appendLocked(snaps, false)
}

// AppendChanged skips unchanged readings from the same source until repeatAfter.
func (s *Store) AppendChanged(snaps ...Snapshot) error {
	return s.appendLocked(snaps, true)
}

func (s *Store) appendLocked(snaps []Snapshot, changedOnly bool) error {
	if len(snaps) == 0 {
		return nil
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, historyFile)
	release, err := filelock.GuardStrict(path)
	if err != nil {
		return err
	}
	defer release()
	var recent []Snapshot
	if changedOnly {
		recent, err = s.read(tailBytes)
		if err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	for _, snap := range snaps {
		if repeats(recent, snap) {
			continue
		}
		line, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		buf.Write(append(line, '\n'))
	}
	if buf.Len() == 0 {
		return nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	data := buf.Bytes()
	if torn(f) {
		data = append([]byte{'\n'}, data...)
	}
	_, err = f.Write(data)
	return err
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

func repeats(history []Snapshot, s Snapshot) bool {
	for i := len(history) - 1; i >= 0; i-- {
		h := history[i]
		if h.meter() == s.meter() && h.Source == s.Source {
			return h.Percent == s.Percent && h.ResetsAt.Equal(s.ResetsAt) && s.TakenAt.Sub(h.TakenAt) < repeatAfter
		}
	}
	return false
}

// TryHistory skips a busy or inaccessible store without waiting for a writer.
func (s *Store) TryHistory() []Snapshot {
	path := filepath.Join(s.Dir, historyFile)
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	lock := flock.New(path + filelock.LockSuffix)
	if ok, err := lock.TryRLock(); err != nil || !ok {
		return nil
	}
	defer lock.Close()
	history, err := s.History()
	if err != nil {
		return nil
	}
	return history
}

// History returns every stored snapshot in the order written.
func (s *Store) History() ([]Snapshot, error) { return s.read(0) }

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
