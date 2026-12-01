package lane

import (
	"errors"
	"fmt"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/worktree"
)

// errRefMissing marks an unfinished undo whose branch ref is gone: rollback
// deleted it, a worktree had checked it out, and putting it back failed. The
// entry then records a pending restore, so a later start does not mistake the
// missing ref for nothing left to undo (feat-7e33d2ab seventh review).
var errRefMissing = errors.New("the branch ref is missing")

// errRefUnknown marks an unfinished undo whose create-only restore failed
// and whose ref git could not then look up. The ref may be gone or may be
// back, so the entry records a pending restore, which is create-only and
// never overwrites a ref, and no error offers a command that could
// (feat-7e33d2ab eighth review).
var errRefUnknown = errors.New("git could not say whether the branch ref exists")

// branchState returns a branch's tip, "" when the branch is absent, or an
// error when git cannot say. A test replaces it to make the lookup fail.
// Production code never sets it.
var branchState = worktree.BranchTip

// refAfterFailedRestore looks at branch after its create-only restore
// failed. A ref that exists now was re-created by another process, perhaps
// at another commit, and it returns that tip with no error: create-only kept
// that ref, and nothing may move it. Otherwise the undo is unfinished, and
// the error wraps errRefMissing for an absent ref or errRefUnknown when the
// lookup failed (feat-7e33d2ab eighth review).
func refAfterFailedRestore(repoRoot, branch string, failure error) (string, error) {
	tip, serr := branchState(repoRoot, branch)
	switch {
	case serr != nil:
		return "", fmt.Errorf("%w: %w: %w; looking up the ref then failed too: %w",
			errRollbackUnfinished, errRefUnknown, failure, serr)
	case tip == "":
		return "", fmt.Errorf("%w: %w: %w", errRollbackUnfinished, errRefMissing, failure)
	}
	return tip, nil
}

// unfinished reports an undo that could not finish. The entry stays marked as
// rolling back. When the ref could not be put back and is missing, or its
// state is unknown, it also records the pending restore on the entry, so
// every retry puts the ref back first.
func (r *OpenResult) unfinished(laneID string, entry models.LaneItem, cause error) error {
	err := r.unfinishedErr(entry, cause)
	refGone := errors.Is(cause, errRefMissing) || errors.Is(cause, errRefUnknown)
	if refGone && !entry.RestorePending {
		if serr := r.store.SetRestorePending(laneID, entry, true); serr != nil {
			return errors.Join(err, serr)
		}
	}
	return err
}

// restorePending puts back the ref an earlier rollback could not, at the
// entry's base and create-only, before the usual cleanup runs. A ref that
// already exists counts as back: create-only never overwrites it. Only a ref
// that is back clears the flag. A failed restore, or a lookup git cannot
// answer, keeps the entry marked and the flag set, and returns the error.
func (r *OpenResult) restorePending(laneID string, entry *models.LaneItem) error {
	tip, err := branchState(r.repoRoot, entry.Branch)
	if err != nil {
		err = fmt.Errorf("%w: %w: looking up branch %s failed: %w", errRollbackUnfinished, errRefUnknown, entry.Branch, err)
	} else if tip == "" {
		if rerr := restoreBranch(r.repoRoot, entry.Branch, entry.BaseSHA); rerr != nil {
			_, err = refAfterFailedRestore(r.repoRoot, entry.Branch,
				fmt.Errorf("putting it back at %s failed again: %w", shortSHA(entry.BaseSHA), rerr))
		}
	}
	if err != nil {
		return r.unfinishedErr(*entry, err)
	}
	if err := r.store.SetRestorePending(laneID, *entry, false); err != nil {
		return fmt.Errorf("lane open %s: branch %s is back, but clearing the pending restore failed: %w",
			entry.ItemID, entry.Branch, err)
	}
	entry.RestorePending = false
	return nil
}

// unfinishedErr reports a rollback that could not finish. The entry stays
// marked as rolling back. When the branch ref is missing, it names the full
// base SHA and a create-only command that puts the ref back by hand, and says
// what a retry does: it tries the restore again first and stops while that
// fails (feat-7e33d2ab seventh review). The command has an empty old value,
// so git refuses it when the ref exists: a plain update-ref would overwrite
// a branch someone re-created (eighth review). When git could not say whether
// the ref exists, it offers no command. Any other unfinished undo, such as a
// failed worktree query, runs again on the next start or launch.
func (r *OpenResult) unfinishedErr(entry models.LaneItem, cause error) error {
	switch {
	case errors.Is(cause, errRefMissing):
		return fmt.Errorf("lane rollback %s: could not put branch %s back at %s; the lane entry stays marked as rolling back. "+
			"Each start or launch of %s first tries again to put the ref back and stops while that fails. "+
			"To repair it now, run `git update-ref refs/heads/%s %s \"\"` in the repository %s. "+
			"That command creates the ref only while it is absent, and refuses to overwrite an existing branch: %w",
			entry.ItemID, entry.Branch, entry.BaseSHA, entry.ItemID, entry.Branch, entry.BaseSHA, r.repoRoot, cause)
	case errors.Is(cause, errRefUnknown):
		return fmt.Errorf("lane rollback %s: could not put branch %s back at %s, and git could not say whether the ref exists now; "+
			"the lane entry stays marked as rolling back, with the restore pending. Each start or launch of %s first looks again: "+
			"it puts the ref back at the base only while it is absent, never over an existing branch, and stops while it cannot: %w",
			entry.ItemID, entry.Branch, entry.BaseSHA, entry.ItemID, cause)
	}
	return fmt.Errorf("lane rollback %s: could not finish with branch %s; the lane entry stays marked as rolling back, "+
		"and each start or launch of %s runs the cleanup again and stops while it cannot finish: %w",
		entry.ItemID, entry.Branch, entry.ItemID, cause)
}
