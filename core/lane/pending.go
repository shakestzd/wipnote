package lane

import (
	"errors"
	"os"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/models"
)

// MarkPendingIfUnbound sets itemID's lane pending marker in one locked read
// and write, and only while the lane holds no entry for the item. With
// requireMarked it sets nothing new: it only confirms a marker already there,
// for a restart of an item that was marked before. marked reports whether the
// item carries the marker after the call. A no-commit start used to read the
// marker and write it in separate steps, so it could write the marker back
// after another start had opened the lane and cleared it (feat-7e33d2ab
// fourth review).
func (s *Store) MarkPendingIfUnbound(laneID, itemID string, requireMarked bool) (marked bool, err error) {
	path := s.Path(laneID)
	release := filelock.Guard(path)
	defer release()

	cur, err := readFile(path)
	switch {
	case os.IsNotExist(err):
		cur = &models.Lane{TrackID: laneID, State: models.LaneOpen}
	case err != nil:
		return false, err
	}
	if cur.Item(itemID) != nil || (requireMarked && !cur.IsPending(itemID)) {
		return false, nil
	}
	if cur.IsPending(itemID) {
		return true, nil
	}
	cur.Pending = append(cur.Pending, itemID)
	cur.UpdatedAt = time.Now().UTC()
	return true, s.writeLocked(path, cur)
}

// MarkPending records that itemID's start skipped the lane because the repo
// had no commit to cut from, so its next start opens the lane.
func (s *Store) MarkPending(laneID, itemID string) error {
	return s.Update(laneID, func(l *models.Lane) error {
		if !l.IsPending(itemID) {
			l.Pending = append(l.Pending, itemID)
			l.UpdatedAt = time.Now().UTC()
		}
		return nil
	})
}

// HasPending reports whether itemID carries a lane pending marker in laneID.
// A missing record holds no marker.
func (s *Store) HasPending(laneID, itemID string) (bool, error) {
	l, err := s.Read(laneID)
	if errors.Is(err, ErrNoLane) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return l.IsPending(itemID), nil
}
