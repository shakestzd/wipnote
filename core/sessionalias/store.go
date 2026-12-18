package sessionalias

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/worktree"
)

// Store reads and writes the alias records of one .wipnote/ folder.
type Store struct {
	dir string
	// wait bounds each lock; zero waits as long as it takes.
	wait time.Duration
	// deadline, once an assignment starts, is shared by all of its locks.
	deadline time.Time
}

// NewStore is the store inside wipnoteDir. It creates nothing until a write.
func NewStore(wipnoteDir string) *Store {
	return &Store{dir: filepath.Join(wipnoteDir, DirName)}
}

func (s *Store) path(sessionID string) (string, error) {
	if err := validateSessionID(sessionID); err != nil {
		return "", err
	}
	// A symlinked folder would send reads and writes outside the store.
	info, err := os.Lstat(s.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("alias folder: %w", err)
	}
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("alias folder %s is a symlink", s.dir)
	}
	return filepath.Join(s.dir, sessionID+".json"), nil
}

// Get returns the record of sessionID, and false when it has none.
func (s *Store) Get(sessionID string) (Record, bool, error) {
	path, err := s.path(sessionID)
	if err != nil {
		return Record{}, false, err
	}
	return read(path, sessionID)
}

// read takes only a regular file, because a symlink leads out of the store and
// a pipe never ends. The record must name sessionID exactly: a disk that
// ignores case opens the record of ABC for abc.
func read(path, sessionID string) (Record, bool, error) {
	var r Record
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return r, false, nil
	}
	if err != nil {
		return r, false, fmt.Errorf("read alias: %w", err)
	}
	if !info.Mode().IsRegular() {
		return r, false, fmt.Errorf("alias record %s is not a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return r, false, fmt.Errorf("read alias: %w", err)
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return Record{}, false, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := r.validate(); err != nil {
		return Record{}, false, fmt.Errorf("invalid record %s: %w", path, err)
	}
	if r.SessionID != sessionID {
		return Record{}, false, fmt.Errorf("record %s belongs to session %q, not %q", path, r.SessionID, sessionID)
	}
	return r, true, nil
}

// applyLockRule is the manual-lock rule: an automatic write leaves a locked
// record as it is and never locks one; a manual write locks. It returns the
// record to keep and whether it is a change to store.
func applyLockRule(cur, next Record) (Record, bool) {
	if cur.Locked && next.Source == SourceAuto {
		return cur, false
	}
	next.Locked = next.Source == SourceManual
	return next, true
}

// Write replaces the record of sessionID with next and returns what is stored,
// subject to applyLockRule. The caller answers for the name being free, as
// Organize does under the names lock. SessionID, Revision and UpdatedAt are set here.
func (s *Store) Write(sessionID string, next Record) (Record, error) {
	if next.Source != SourceAuto && next.Source != SourceManual {
		return Record{}, fmt.Errorf("unknown alias source %q", next.Source)
	}
	if err := ValidateAlias(next.Alias); err != nil {
		return Record{}, err
	}
	return s.update(sessionID, func(cur Record, _ bool) (Record, bool, error) {
		kept, changed := applyLockRule(cur, next)
		return kept, changed, nil
	})
}

// Set names sessionID by hand and locks the record. It keeps the work item,
// track, family and worker already recorded. It holds the names lock, so
// automatic naming never picks a name that a person is giving out.
func (s *Store) Set(sessionID, alias string) (Record, error) {
	if err := ValidateAlias(alias); err != nil {
		return Record{}, err
	}
	s = s.begin()
	release, err := s.lockNames()
	if err != nil {
		return Record{}, err
	}
	defer release()
	return s.update(sessionID, func(cur Record, _ bool) (Record, bool, error) {
		next := cur
		next.Alias, next.Source = alias, SourceManual
		kept, changed := applyLockRule(cur, next)
		return kept, changed, nil
	})
}

// Unlock lets automatic writes change the record again. The alias stays.
func (s *Store) Unlock(sessionID string) (Record, error) {
	return s.update(sessionID, func(cur Record, found bool) (Record, bool, error) {
		if !found {
			return cur, false, fmt.Errorf("session %q has no alias", sessionID)
		}
		changed := cur.Locked
		cur.Locked = false
		return cur, changed, nil
	})
}

// update is the one read-change-write path. The lock covers the whole of it, so
// a writer never drops another's revision or overrides a lock set meanwhile.
func (s *Store) update(sessionID string, change func(Record, bool) (Record, bool, error)) (Record, error) {
	path, err := s.path(sessionID)
	if err != nil {
		return Record{}, err
	}
	release, err := s.lock(path)
	if err != nil {
		return Record{}, err
	}
	defer release()
	if err := tighten(path, filePerm); err != nil {
		return Record{}, fmt.Errorf("close alias to others: %w", err)
	}
	cur, found, err := read(path, sessionID)
	if err != nil {
		return Record{}, err
	}
	next, write, err := change(cur, found)
	if err != nil || !write {
		return next, err
	}
	// A store made by an older version does not ignore the records yet.
	if err := worktree.RequireIgnoreRules(filepath.Dir(filepath.Dir(s.dir))); err != nil {
		return Record{}, err
	}
	next.SessionID = sessionID
	next.Revision = cur.Revision + 1
	next.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return Record{}, fmt.Errorf("encode alias: %w", err)
	}
	if err := filelock.WriteFileAtomic(path, append(data, '\n'), filePerm); err != nil {
		return Record{}, fmt.Errorf("write alias: %w", err)
	}
	return next, nil
}
