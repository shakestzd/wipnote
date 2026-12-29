package sessionalias

import (
	"errors"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

var errBusy = errors.New("alias lock is held elsewhere")

// Bounded is the store a hook uses: it gives up on a lock after wait, so a
// stuck holder never stalls a prompt.
func (s *Store) Bounded(wait time.Duration) *Store {
	return &Store{dir: s.dir, wait: wait}
}

// begin starts the one deadline of a bounded assignment.
func (s *Store) begin() *Store {
	if s.wait == 0 {
		return s
	}
	started := *s
	started.deadline = time.Now().Add(s.wait)
	return &started
}

// lockPoll is how often a bounded store retries a held lock.
const lockPoll = 5 * time.Millisecond

// lock waits for path. A bounded store polls, so giving up leaves nothing
// waiting. A free lock is taken even when the deadline has passed. It closes
// the folder to other users first, because every write starts here.
func (s *Store) lock(path string) (func(), error) {
	if err := s.secureDir(); err != nil {
		return nil, err
	}
	if s.wait == 0 {
		return filelock.GuardStrict(path)
	}
	deadline := s.deadline
	if deadline.IsZero() {
		deadline = time.Now().Add(s.wait)
	}
	for {
		release, ok, err := filelock.TryGuardStrict(path)
		if err != nil || ok {
			return release, err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, errBusy
		}
		time.Sleep(min(lockPoll, left))
	}
}
