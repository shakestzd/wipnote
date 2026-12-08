package limits

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

// The locks are held by the operating system: flock on unix, LockFileEx on
// Windows. The kernel frees one when its process dies, so none is ever taken
// over by age. The lock files stay on disk.
const (
	probeLockFile = "refresh.lock"
	writeLockFile = historyFile + ".lock"
)

// writeWait bounds how long a writer waits for another writer; tests shorten it.
var writeWait = 5 * time.Second

// TryProbeLock takes the one-probe-at-a-time lock. ok is false when another
// process holds it.
func (s *Store) TryProbeLock() (unlock func(), ok bool, err error) {
	return s.tryLock(probeLockFile)
}

// lockWrites waits for the history's write lock.
func (s *Store) lockWrites() (func(), error) {
	for deadline := time.Now().Add(writeWait); ; time.Sleep(5 * time.Millisecond) {
		unlock, ok, err := s.tryLock(writeLockFile)
		if err != nil || ok {
			return unlock, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("limit history stayed locked for %s", writeWait)
		}
	}
}

func (s *Store) tryLock(name string) (func(), bool, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, false, err
	}
	l := flock.New(filepath.Join(s.Dir, name))
	ok, err := l.TryLock()
	if err != nil || !ok {
		return nil, false, err
	}
	return func() { _ = l.Unlock() }, true, nil
}
