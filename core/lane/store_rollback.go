package lane

import (
	"os"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/models"
)

// MarkRollingBack marks want's entry as rolling back in one locked write,
// only while the entry is still the one want describes. restorePending puts
// back the item's lane pending marker in that same write, for an open that
// cleared it. Rollback does this before it undoes git, so a later failure to
// remove the entry leaves a record that says the cleanup is unfinished
// (feat-7e33d2ab fourth review). ours is false, and nothing is written, when
// a newer start has replaced the entry or the record is gone.
func (s *Store) MarkRollingBack(laneID string, want models.LaneItem, restorePending bool) (ours bool, err error) {
	return s.updateEntry(laneID, want, func(cur *models.Lane, it *models.LaneItem) {
		it.RollingBack = true
		if restorePending && !cur.IsPending(want.ItemID) {
			cur.Pending = append(cur.Pending, want.ItemID)
		}
	})
}

// UnmarkRollingBack makes want's entry live again and drops the item's
// pending marker, in one locked write: a rollback that had to keep the
// branch keeps the entry that binds it, and an item with an entry is not
// pending.
func (s *Store) UnmarkRollingBack(laneID string, want models.LaneItem) error {
	_, err := s.updateEntry(laneID, want, func(cur *models.Lane, it *models.LaneItem) {
		it.RollingBack = false
		cur.ClearPending(want.ItemID)
	})
	return err
}

// SetRestorePending records on want's entry, in one locked write, whether a
// ref restore is still owed: rollback deleted the branch while a worktree
// checked it out, and putting the ref back failed. It writes nothing when a
// newer start has replaced the entry or the record is gone.
func (s *Store) SetRestorePending(laneID string, want models.LaneItem, pending bool) error {
	_, err := s.updateEntry(laneID, want, func(_ *models.Lane, it *models.LaneItem) {
		it.RestorePending = pending
	})
	return err
}

// updateEntry applies fn to want's entry under the record lock and writes the
// record, only while the record holds that entry.
func (s *Store) updateEntry(laneID string, want models.LaneItem, fn func(*models.Lane, *models.LaneItem)) (bool, error) {
	path := s.Path(laneID)
	release := filelock.Guard(path)
	defer release()

	cur, err := readFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !sameEntry(cur, want) {
		return false, nil
	}
	fn(cur, cur.Item(want.ItemID))
	cur.UpdatedAt = time.Now().UTC()
	return true, s.writeLocked(path, cur)
}

// RemoveEntry drops want's entry from the lane in one locked step, only
// while the entry is still the one want describes: same branch, base and
// start time. A newer start of the same item keeps its entry. When dropEmpty
// is set and no entry is left, it deletes the record in that same step, so it
// can never drop an entry another item added in between. It never deletes a
// record `lane open <track>` made on purpose, or one that holds a pending
// marker. removed reports whether the entry was dropped.
func (s *Store) RemoveEntry(laneID string, want models.LaneItem, dropEmpty bool) (removed bool, err error) {
	path := s.Path(laneID)
	release := filelock.Guard(path)
	defer release()

	cur, err := readFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !sameEntry(cur, want) {
		return false, nil
	}
	kept := cur.Items[:0]
	for _, it := range cur.Items {
		if it.ItemID != want.ItemID {
			kept = append(kept, it)
		}
	}
	cur.Items = kept
	if len(kept) == 0 && dropEmpty && !cur.Explicit && len(cur.Pending) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return false, err
		}
		s.notify(path, "remove")
		return true, nil
	}
	cur.UpdatedAt = time.Now().UTC()
	return true, s.writeLocked(path, cur)
}

func sameEntry(l *models.Lane, want models.LaneItem) bool {
	it := l.Item(want.ItemID)
	return it != nil && it.Branch == want.Branch && it.BaseSHA == want.BaseSHA && it.StartedAt.Equal(want.StartedAt)
}
