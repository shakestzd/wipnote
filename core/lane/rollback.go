package lane

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
)

// afterTipCheck runs after rollback has checked the item branch's tip and
// before it removes the worktree and deletes the branch, so a test can
// commit on the branch in that window. Production code never sets it.
var afterTipCheck = func() {}

// removeEntryFault runs where rollback removes the lane entry, after the git
// undo, so a test can make that removal fail. Production code never sets it.
var removeEntryFault = func() error { return nil }

// beforeBranchDelete runs after rollback has found no worktree on the item
// branch and before it deletes the branch, so a test can check the branch
// out in that window. Production code never sets it.
var beforeBranchDelete = func() {}

// restoreBranch puts a deleted item branch back at its base, create-only. A
// test replaces it to make the ref write fail. Production code never sets it.
var restoreBranch = worktree.RestoreBranchAt

// queryWorktree asks git which worktree has a branch checked out. A test
// replaces it to make one query fail. Production code never sets it.
var queryWorktree = worktree.WorktreeOnBranchErr

// errRollbackUnfinished marks an undo that left git in a state rollback
// cannot vouch for: a worktree has the item branch checked out and the ref
// could not be put back, or git could not say whether a worktree has it. The entry then stays marked as rolling back, not
// live, and the error goes to the caller (feat-7e33d2ab sixth review).
var errRollbackUnfinished = errors.New("rollback unfinished")

// Rollback undoes what Begin did and releases the item lock: the entry it
// added, the record it created, and the worktree and branch it made. A
// re-entry has nothing to undo, and neither has a call whose entry a newer
// start has replaced.
//
// First, one locked write marks the entry as rolling back and puts back the
// pending marker this call cleared. Then git is undone. Then the entry goes.
// If removing it fails, the mark tells the next start to finish the cleanup
// instead of re-creating the deleted branch (feat-7e33d2ab fourth review). A
// branch that has moved off base or a worktree git refuses to remove stays,
// and the entry that binds them goes live again, so the next start re-enters
// that branch (third review). The error then names what was kept. After
// Commit, Rollback takes the item lock again.
func (r *OpenResult) Rollback() error {
	defer r.Commit()
	if !r.Created {
		return nil
	}
	if r.release == nil {
		release, err := r.lockItem(r.Item.ItemID)
		if err != nil {
			return err
		}
		r.release = release
	}
	ours, err := r.store.MarkRollingBack(r.Lane.TrackID, r.Item, r.clearedPending)
	if err != nil || !ours {
		return err
	}
	kept, err := r.undoGit(r.Item)
	if errors.Is(err, errRollbackUnfinished) {
		return r.unfinished(r.Lane.TrackID, r.Item, err)
	}
	if kept {
		if uerr := r.store.UnmarkRollingBack(r.Lane.TrackID, r.Item); uerr != nil {
			return errors.Join(err, uerr)
		}
		return err
	}
	err = removeEntryFault()
	if err == nil {
		_, err = r.store.RemoveEntry(r.Lane.TrackID, r.Item, r.newLaneRecord)
	}
	if err != nil {
		return fmt.Errorf("lane rollback %s: removed branch %s and worktree %s but not the lane entry; "+
			"it stays marked as rolling back and the next start of %s finishes the cleanup: %w",
			r.Item.ItemID, r.Item.Branch, r.Item.Worktree, r.Item.ItemID, err)
	}
	return nil
}

// finishRollback completes the cleanup of an entry a failed start left
// marked as rolling back, under the item lock, with the same rule as
// Rollback: the worktree goes only if git removes it cleanly, and the branch
// only by compare-and-swap against its base. When both are gone, the entry
// goes and this start goes on as a first start. When either stays, the entry
// goes live again and this start re-enters it. When the undo is unfinished,
// as after a failed ref restore, the entry stays marked and it returns that
// error, so Begin, Open and Reenter stop. An entry with a pending restore gets
// its ref back first, since with no ref the undo below would find nothing to
// do and drop the entry (seventh review). It returns the record as it now
// stands, or nil when there is none.
func (r *OpenResult) finishRollback(laneID string, entry models.LaneItem) (*models.Lane, error) {
	if entry.RestorePending {
		if err := r.restorePending(laneID, &entry); err != nil {
			return nil, err
		}
	}
	r.absWorktree = filepath.Join(r.repoRoot, filepath.FromSlash(entry.Worktree))
	if branchExists(r.repoRoot, entry.Branch) {
		// Only a first start leaves a mark, and it cuts the branch at the base.
		r.createdBranch, r.createdAt = entry.Branch, entry.BaseSHA
	}
	on := worktree.WorktreeOnBranch(r.repoRoot, entry.Branch)
	r.newWorktree = on != "" && samePath(on, r.absWorktree)
	kept, undoErr := r.undoGit(entry)
	r.createdBranch, r.createdAt, r.newWorktree = "", "", false
	var err error
	switch {
	case errors.Is(undoErr, errRollbackUnfinished):
		// The entry stays marked and the caller stops: a start or launch
		// that went on would build on a checkout with no branch ref
		// (feat-7e33d2ab sixth review).
		return nil, r.unfinished(laneID, entry, undoErr)
	case kept:
		err = r.store.UnmarkRollingBack(laneID, entry)
	case undoErr == nil:
		_, err = r.store.RemoveEntry(laneID, entry, false)
	default:
		err = undoErr
	}
	if err != nil {
		return nil, fmt.Errorf("lane open %s: finish an earlier rollback: %w", entry.ItemID, err)
	}
	cur, err := r.store.Read(laneID)
	if errors.Is(err, ErrNoLane) {
		return nil, nil
	}
	return cur, err
}

// undoGit removes the worktree and branch this call created, and nothing
// that existed before it. It keeps both when the branch has moved off the
// commit it was created at. The branch goes by compare-and-swap against that
// commit, never by a forced delete: the item lock does not stop a plain git commit, so a
// commit made after the tip check must make the delete fail rather than be
// lost (feat-7e33d2ab fourth review). kept reports that the branch or the
// worktree is still there; err then names them.
func (r *OpenResult) undoGit(entry models.LaneItem) (kept bool, err error) {
	if r.createdBranch != "" && branchExists(r.repoRoot, r.createdBranch) {
		tip, err := worktree.ResolveCommit(r.repoRoot, "refs/heads/"+r.createdBranch)
		if err != nil {
			return true, r.keptErr(entry, false, err)
		}
		if tip != r.createdAt {
			return true, r.keptErr(entry, false, fmt.Errorf("branch %s moved from %s to %s",
				r.createdBranch, shortSHA(r.createdAt), shortSHA(tip)))
		}
	}
	afterTipCheck()
	var errs []error
	if r.newWorktree {
		errs = append(errs, worktree.RemoveManagedWorktree(r.repoRoot, r.absWorktree))
	}
	// update-ref deletes a branch that a worktree has checked out, so the
	// branch goes only once no worktree is on it.
	branchLeft := func() bool { return r.createdBranch != "" && branchExists(r.repoRoot, r.createdBranch) }
	checkedOut := false
	if branchLeft() {
		var err error
		checkedOut, err = r.deleteIfFree()
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); errors.Is(err, errRollbackUnfinished) {
		return true, err
	}
	_, statErr := os.Lstat(r.absWorktree)
	worktreeLeft := r.newWorktree && statErr == nil
	if worktreeLeft || branchLeft() || checkedOut {
		return true, r.keptErr(entry, r.newWorktree && !worktreeLeft, errors.Join(errs...))
	}
	if err := errors.Join(errs...); err != nil || r.createdBranch == "" {
		return false, err
	}
	return false, gitlink.Forget(paths.StoreOwnerFor(r.repoRoot), r.createdBranch)
}

// deleteIfFree deletes the created branch when no worktree has it checked
// out. A failed query is not "no checkout": the branch stays and the undo is
// unfinished (feat-7e33d2ab sixth review).
func (r *OpenResult) deleteIfFree() (checkedOut bool, err error) {
	on, qerr := queryWorktree(r.repoRoot, r.createdBranch)
	if qerr != nil {
		return false, fmt.Errorf("%w: could not tell whether a worktree has branch %s checked out, so it was not deleted: %w",
			errRollbackUnfinished, r.createdBranch, qerr)
	}
	if on != "" {
		return false, nil
	}
	beforeBranchDelete()
	return r.deleteBranch()
}

// deleteBranch deletes the created branch by compare-and-swap against the
// commit it was created at. Another git process can check the branch out
// after undoGit found no worktree on it, and update-ref deletes a checked-out branch. So
// it looks again after the delete. When a worktree is now on the branch, it
// puts the ref back at that commit, create-only so it never overwrites a ref
// someone re-created, and reports checkedOut: the entry that binds the
// branch must stay (feat-7e33d2ab fifth review). When that restore fails,
// or the second look fails and so cannot rule a checkout out, the undo is
// unfinished and the error names every cause (sixth review). A restore that
// failed because another process re-created the ref leaves that ref alone;
// the usual rule then keeps the checked-out branch (eighth review).
func (r *OpenResult) deleteBranch() (checkedOut bool, err error) {
	if err := worktree.DeleteBranchAt(r.repoRoot, r.createdBranch, r.createdAt); err != nil {
		return false, err
	}
	on, qerr := queryWorktree(r.repoRoot, r.createdBranch)
	if qerr == nil && on == "" {
		return false, nil
	}
	cause := fmt.Errorf("worktree %s checked out branch %s during rollback", on, r.createdBranch)
	if qerr != nil {
		cause = fmt.Errorf("could not tell whether a worktree checked out branch %s during rollback: %w", r.createdBranch, qerr)
	}
	at := shortSHA(r.createdAt)
	if rerr := restoreBranch(r.repoRoot, r.createdBranch, r.createdAt); rerr != nil {
		tip, err := refAfterFailedRestore(r.repoRoot, r.createdBranch,
			fmt.Errorf("%w, and putting it back at %s failed: %w", cause, at, rerr))
		if err != nil {
			return true, err
		}
		// Another process re-created the ref first. It is not missing, and
		// it stays where that process put it (feat-7e33d2ab eighth review).
		cause = fmt.Errorf("%w; another process re-created the branch at %s first, so rollback left it there "+
			"and did not put it back at %s", cause, shortSHA(tip), at)
		if qerr != nil {
			return true, fmt.Errorf("%w: %w", errRollbackUnfinished, cause)
		}
		return true, cause
	}
	if qerr != nil {
		return true, fmt.Errorf("%w: %w; the ref is back at %s", errRollbackUnfinished, cause, at)
	}
	return true, cause
}

// keptErr names what rollback kept. When it removed the worktree but had to
// keep the branch, it says so: the entry still binds the branch, and the next
// start re-creates the worktree on it.
func (r *OpenResult) keptErr(entry models.LaneItem, worktreeRemoved bool, cause error) error {
	if worktreeRemoved {
		return fmt.Errorf("lane rollback %s: kept branch %s and the lane entry that binds it; worktree %s was removed, "+
			"and the next start of %s re-creates it on that branch: %w",
			entry.ItemID, entry.Branch, entry.Worktree, entry.ItemID, cause)
	}
	return fmt.Errorf("lane rollback %s: kept branch %s and worktree %s, and the lane entry that binds them: %w",
		entry.ItemID, entry.Branch, entry.Worktree, cause)
}
