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
// returns the unlock, or the error that stopped it. The sidecar lives beside
// the guarded file, so its directory is made first: without it the open fails
// before the very first write to a brand-new artifact.
func lockSidecarStrict(path string) (func(), error) {
	return flockSidecar(path, syscall.LOCK_EX)
}

// lockSidecarTry is lockSidecarStrict that does not wait: held is false when
// another holder has the lock.
func lockSidecarTry(path string) (unlock func(), held bool, err error) {
	unlock, err = flockSidecar(path, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, false, nil
	}
	return unlock, err == nil, err
}

func flockSidecar(path string, how int) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+LockSuffix, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
