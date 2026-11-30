package lane

import (
	"errors"
	"fmt"

	"github.com/shakestzd/wipnote/core/models"
)

// errRefMissing marks an unfinished undo whose branch ref is gone: rollback
// deleted it, a worktree had checked it out, and putting it back failed. The
// entry then records a pending restore, so a later start does not mistake the
// missing ref for nothing left to undo (feat-7e33d2ab seventh review).
var errRefMissing = errors.New("the branch ref is missing")

// unfinished reports an undo that could not finish. The entry stays marked as
// rolling back. When the cause is a ref that could not be put back, it also
// records the pending restore on the entry, so every retry puts the ref back
// first.
func (r *OpenResult) unfinished(laneID string, entry models.LaneItem, cause error) error {
	err := unfinishedErr(entry, cause)
	if errors.Is(cause, errRefMissing) && !entry.RestorePending {
		if serr := r.store.SetRestorePending(laneID, entry, true); serr != nil {
			return errors.Join(err, serr)
		}
	}
	return err
}

// restorePending puts back the ref an earlier rollback could not, at the
// entry's base and create-only, before the usual cleanup runs. A ref that
// already exists counts as back: create-only never overwrites it. Only a ref
// that is back clears the flag; a failed restore keeps the entry marked and
// the flag set, and returns the error.
func (r *OpenResult) restorePending(laneID string, entry *models.LaneItem) error {
	if !branchExists(r.repoRoot, entry.Branch) {
		rerr := restoreBranch(r.repoRoot, entry.Branch, entry.BaseSHA)
		if rerr != nil && !branchExists(r.repoRoot, entry.Branch) {
			return unfinishedErr(*entry, fmt.Errorf("%w: %w: putting it back at %s failed again: %w",
				errRollbackUnfinished, errRefMissing, shortSHA(entry.BaseSHA), rerr))
		}
	}
	if err := r.store.SetRestorePending(laneID, *entry, false); err != nil {
		return fmt.Errorf("lane open %s: branch %s is back, but clearing the pending restore failed: %w",
			entry.ItemID, entry.Branch, err)
	}
	entry.RestorePending = false
	return nil
}
