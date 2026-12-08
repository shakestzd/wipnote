package limits

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/google/uuid"
)

const (
	probeLockFile = "refresh.lock"
	writeLockFile = historyFile + ".lock"
	// lockStale is the age at which a lock belongs to a process that died.
	lockStale = 5 * time.Minute
	// writeWait bounds how long a writer waits for another writer.
	writeWait = 5 * time.Second
)

// TryProbeLock takes the one-probe-at-a-time lock. ok is false when another
// process holds it.
func (s *Store) TryProbeLock(now time.Time) (unlock func(), ok bool, err error) {
	return s.tryLock(probeLockFile, now)
}

// probeLocked reports a live probe lock without taking it.
func (s *Store) probeLocked(now time.Time) bool {
	info, err := os.Stat(filepath.Join(s.Dir, probeLockFile))
	return err == nil && now.Sub(info.ModTime()) < lockStale
}

// lockWrites waits for the history's write lock.
func (s *Store) lockWrites() (func(), error) {
	for deadline := time.Now().Add(writeWait); ; time.Sleep(5 * time.Millisecond) {
		unlock, ok, err := s.tryLock(writeLockFile, time.Now())
		if err != nil || ok {
			return unlock, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("limit history stayed locked for %s", writeWait)
		}
	}
}

// tryLock creates the lock file name, taking over a stale one. The file holds
// an owner token, so a holder that lost its lock cannot free the new one.
func (s *Store) tryLock(name string, now time.Time) (func(), bool, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, false, err
	}
	path, token := filepath.Join(s.Dir, name), uuid.NewString()
	ok := false
	err := guarded(path, func() error {
		info, err := os.Stat(path)
		if err == nil && now.Sub(info.ModTime()) < lockStale {
			return nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.WriteFile(path, []byte(token), 0o600); err != nil {
			return err
		}
		ok = true
		return os.Chtimes(path, now, now)
	})
	if err != nil || !ok {
		return nil, false, err
	}
	return func() {
		_ = guarded(path, func() error {
			if held, err := os.ReadFile(path); err == nil && string(held) == token {
				return os.Remove(path)
			}
			return nil
		})
	}, true, nil
}

// guarded runs fn while no other process checks or changes the lock file at
// path. It stops two callers from both taking over one stale lock.
func guarded(path string, fn func() error) error {
	g := flock.New(path + ".guard")
	if err := g.Lock(); err != nil {
		return err
	}
	defer func() { _ = g.Unlock() }()
	return fn()
}
