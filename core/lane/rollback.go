package lane

import (
	"errors"
	"fmt"
	"os"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/worktree"
)

// afterTipCheck runs after rollback has checked the item branch's tip and
// before it removes the worktree and deletes the branch, so a test can
// commit on the branch in that window. Production code never sets it.
var afterTipCheck = func() {}

// Rollback undoes what Begin did and releases the item lock: the entry it
// added, the record it created, and the worktree and branch it made. A
// re-entry has nothing to undo, and neither has a call whose entry a newer
// start has replaced. Git is undone first. The entry goes, in one locked
// update, only once the branch and the worktree are both gone: a branch that
// has moved off base or a worktree git refuses to remove stays, and so does
// the entry that binds them, so the next start re-enters that branch instead
// of refusing it as unbound (feat-7e33d2ab third review). The error then names
// what was kept. After Commit, Rollback takes the item lock again.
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
	ours, err := r.store.HoldsEntry(r.Lane.TrackID, r.Item)
	if err != nil || !ours {
		return err
	}
	if kept, err := r.undoGit(r.Item); kept {
		return err
	}
	_, err = r.store.RemoveEntry(r.Lane.TrackID, r.Item, r.newLaneRecord, r.clearedPending)
	return err
}

// undoGit removes the worktree and branch this call created, and nothing
// that existed before it. It keeps both when the branch has moved off the
// entry's base. The branch goes by compare-and-swap against the base, never
// by a forced delete: the item lock does not stop a plain git commit, so a
// commit made after the tip check must make the delete fail rather than be
// lost (feat-7e33d2ab fourth review). kept reports that the branch or the
// worktree is still there; err then names them.
func (r *OpenResult) undoGit(entry models.LaneItem) (kept bool, err error) {
	if r.createdBranch != "" && branchExists(r.repoRoot, r.createdBranch) {
		tip, err := worktree.ResolveCommit(r.repoRoot, "refs/heads/"+r.createdBranch)
		if err != nil {
			return true, r.keptErr(entry, false, err)
		}
		if tip != entry.BaseSHA {
			return true, r.keptErr(entry, false, fmt.Errorf("branch %s moved from %s to %s",
				r.createdBranch, shortSHA(entry.BaseSHA), shortSHA(tip)))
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
	if branchLeft() && worktree.WorktreeOnBranch(r.repoRoot, r.createdBranch) == "" {
		errs = append(errs, worktree.DeleteBranchAt(r.repoRoot, r.createdBranch, entry.BaseSHA))
	}
	_, statErr := os.Lstat(r.absWorktree)
	worktreeLeft := r.newWorktree && statErr == nil
	if worktreeLeft || branchLeft() {
		return true, r.keptErr(entry, r.newWorktree && !worktreeLeft, errors.Join(errs...))
	}
	return false, errors.Join(errs...)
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
