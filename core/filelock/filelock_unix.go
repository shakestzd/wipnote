//go:build !windows

package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// CrossProcess reports whether Guard actually excludes other PROCESSES, not
// just other goroutines. It is true here (flock) and false on Windows, where
// the equivalent lock has never been implemented (bug-68f3593b). Code that is
// only correct under cross-process exclusion must branch on this constant or
// document the gap explicitly — it must not silently assume the lock works.
const CrossProcess = true

// lockSidecar takes a blocking LOCK_EX flock on "<path>.lock" and returns a
// release that unlocks, closes, and then runs fallbackRelease (the in-process
// unlock). If the sidecar cannot be opened or locked, the in-process mutex is
// still held, so the caller degrades to single-process serialisation rather
// than to no serialisation at all.
func lockSidecar(path string, fallbackRelease func()) func() {
	unlock, err := lockSidecarStrict(path)
	if err != nil {
		return fallbackRelease
	}
	return func() {
		unlock()
		fallbackRelease()
	}
}

// lockSidecarStrict takes a blocking LOCK_EX flock on "<path>.lock" and
// returns the unlock, or the error that stopped it.
func lockSidecarStrict(path string) (func(), error) {
	f, err := openSidecar(path)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, err
	}
	return unlockSidecar(f), nil
}

// tryLockSidecar is lockSidecarStrict without the wait; ok is false when the
// lock is held elsewhere.
func tryLockSidecar(path string) (func(), bool, error) {
	f, err := openSidecar(path)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return unlockSidecar(f), true, nil
}

// openSidecar opens "<path>.lock". The sidecar lives beside the guarded file,
// so its directory is made first: without it the open fails before the very
// first write to a brand-new artifact.
func openSidecar(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(path+LockSuffix, os.O_CREATE|os.O_RDWR, 0o644)
}

func unlockSidecar(f *os.File) func() {
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
}
