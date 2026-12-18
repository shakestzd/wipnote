package filelock

import (
	"fmt"
	"sync"
)

// TryGuardStrict is GuardStrict that never waits: ok is false when another
// goroutine or process holds the lock.
func TryGuardStrict(path string) (release func(), ok bool, err error) {
	muVal, _ := guards.LoadOrStore(path, &sync.Mutex{})
	mu := muVal.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, false, nil
	}
	unlock, ok, err := tryLockSidecar(path)
	if err != nil || !ok {
		mu.Unlock()
		if err != nil {
			err = fmt.Errorf("lock %s: %w", path+LockSuffix, err)
		}
		return nil, false, err
	}
	return func() {
		unlock()
		mu.Unlock()
	}, true, nil
}
