package lane

import (
	"errors"
	"fmt"
	"io"
)

// Reenter re-enters the lane entry that binds itemID, for a launcher. It
// takes the item lock first and finds the entry under it, so it waits for a
// start that holds the lock and then follows what that start left. It never
// cuts a branch or opens an entry, and it ignores the pending marker: with no
// live entry it returns ErrNotBound, and the launcher keeps its legacy
// worktree. Before, a launcher read the record outside the lock and could
// cut a lane for a start that then rolled back, or miss one a start was
// opening (feat-7e33d2ab fourth review).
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
		return nil, fmt.Errorf("lane re-enter %s: %w", itemID, err)
	}
	defer r.Commit()
	l, err := r.store.FindByItem(itemID)
	if errors.Is(err, ErrNoLane) {
		return nil, ErrNotBound
	}
	if err != nil {
		return nil, err
	}
	entry := *l.Item(itemID)
	if entry.RollingBack {
		cur, err := r.finishRollback(l.TrackID, entry)
		if err != nil {
			return nil, err
		}
		if laneItem(cur, itemID) == nil {
			return nil, ErrNotBound
		}
		entry = *cur.Item(itemID)
	}
	if err := r.ensureWorktree(&entry); err != nil {
		_, _ = r.undoGit(entry)
		return nil, err
	}
	if err := r.record(OpenRequest{LaneID: l.TrackID}, entry); err != nil {
		_, _ = r.undoGit(entry)
		return nil, err
	}
	r.report(w, l.TrackID)
	return r, nil
}
