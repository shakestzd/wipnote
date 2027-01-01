//go:build windows

package filelock

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// CrossProcess is false on Windows: Guard takes no cross-process lock, so two
// wipnote processes on one repository can still interleave a read-modify-write
// on the same canonical file. This is the known, filed gap bug-68f3593b — it
// is surfaced as a constant so dependent code states the dependency instead of
// silently assuming exclusion it does not have. GuardStrict does exclude other
// processes on Windows.
const CrossProcess = false

func lockSidecar(_ string, fallbackRelease func()) func() {
	return fallbackRelease
}

// lockSidecarStrict takes a blocking exclusive LockFileEx lock on the first
// byte of "<path>.lock" and returns the unlock, or the error that stopped it.
func lockSidecarStrict(path string) (func(), error) {
	return lockFileSidecar(path, windows.LOCKFILE_EXCLUSIVE_LOCK)
}

// lockSidecarTry is lockSidecarStrict that does not wait: held is false when
// another holder has the lock.
func lockSidecarTry(path string) (unlock func(), held bool, err error) {
	unlock, err = lockFileSidecar(path, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return nil, false, nil
	}
	return unlock, err == nil, err
}

func lockFileSidecar(path string, flags uint32) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+LockSuffix, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	h := windows.Handle(f.Fd())
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(h, flags, 0, 1, 0, ol); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = windows.UnlockFileEx(h, 0, 1, 0, ol)
		_ = f.Close()
	}, nil
}
