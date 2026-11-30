package lane

import (
	"errors"
	"fmt"
	"io"

	"github.com/shakestzd/wipnote/core/models"
)

// Reenter re-enters the lane entry that binds itemID, for a launcher. It
// never cuts a branch or opens an entry, and it ignores the pending marker:
// with no live entry it returns ErrNotBound, and the launcher keeps its
// legacy worktree.
//
// It takes the item lock first and decides from the read under it, so it
// waits for a start that holds the lock and follows what that start left: it
// never re-enters an entry that a rollback then removes (feat-7e33d2ab fourth
// review), and it never misses an entry a start is writing under the lock,
// which an unlocked first read did (sixth review). Only when the lock itself
// cannot be taken, as in a git directory it cannot write to, does it read
// the store with no lock: with no entry the item has no lane and the launch
// goes on (fifth review); with an entry it returns the lock error.
//
// An entry marked as rolling back is finished here with the same rule a
// start uses: when git keeps the branch, the entry goes live again and this
// call re-enters it; when the cleanup removes everything, it returns
// ErrNotBound. Before, a launcher only skipped such an entry, so it stayed on
// the legacy worktree and no launch ever finished the cleanup (fifth review).
func Reenter(repoRoot, wipnoteDir, itemID string, w io.Writer) (*OpenResult, error) {
	root, common, err := mainCheckout(repoRoot)
	if err != nil {
		return nil, err
	}
	r := &OpenResult{store: NewStore(wipnoteDir), repoRoot: root, gitCommon: common}
	if r.release, err = r.lockItem(itemID); err != nil {
		return nil, r.unlockedDecision(itemID, err)
	}
	defer r.Commit()
	entry, laneID, err := r.liveEntry(itemID)
	if err != nil {
		return nil, err
	}
	if err := r.ensureWorktree(&entry); err != nil {
		_, _ = r.undoGit(entry)
		return nil, err
	}
	if err := r.record(OpenRequest{LaneID: laneID}, entry); err != nil {
		_, _ = r.undoGit(entry)
		return nil, err
	}
	r.report(w, laneID)
	return r, nil
}

// liveEntry reads itemID's entry under the item lock. It finishes the
// rollback of an entry marked as rolling back, and returns ErrNotBound when
// no live entry is left.
func (r *OpenResult) liveEntry(itemID string) (_ models.LaneItem, laneID string, _ error) {
	l, err := r.store.FindByItem(itemID)
	if errors.Is(err, ErrNoLane) {
		return models.LaneItem{}, "", ErrNotBound
	}
	if err != nil {
		return models.LaneItem{}, "", err
	}
	entry := *l.Item(itemID)
	if entry.RollingBack {
		cur, err := r.finishRollback(l.TrackID, entry)
		if err != nil {
			return models.LaneItem{}, "", err
		}
		if laneItem(cur, itemID) == nil {
			return models.LaneItem{}, "", ErrNotBound
		}
		entry = *cur.Item(itemID)
	}
	return entry, l.TrackID, nil
}

// unlockedDecision decides a launch whose item lock failed with lockErr, from
// a read with no lock: ErrNotBound when the item has no entry, else the lock
// error.
func (r *OpenResult) unlockedDecision(itemID string, lockErr error) error {
	lockErr = fmt.Errorf("lane re-enter %s: %w", itemID, lockErr)
	_, err := r.store.FindByItem(itemID)
	switch {
	case errors.Is(err, ErrNoLane):
		return ErrNotBound
	case err != nil:
		return errors.Join(lockErr, err)
	}
	return lockErr
}
