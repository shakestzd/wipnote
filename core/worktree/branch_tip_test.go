package worktree_test

import (
	"testing"

	"github.com/shakestzd/wipnote/core/worktree"
)

// BranchTip tells three states apart: a branch at a commit, a branch that is
// absent, and a query git could not answer. Lane rollback must not mistake a
// failed query for an absent ref, or a re-created ref for a missing one
// (feat-7e33d2ab eighth review).
func TestBranchTip_TellsPresentAbsentAndUnknownApart(t *testing.T) {
	dir := setupGitRepo(t)
	head := gitOut(t, dir, "rev-parse", "HEAD")
	gitOut(t, dir, "branch", "side")
	gitOut(t, dir, "branch", "grp/inner")

	if got, err := worktree.BranchTip(dir, "side"); err != nil || got != head {
		t.Errorf("BranchTip(side) = %q, %v; want %q, nil", got, err, head)
	}
	if got, err := worktree.BranchTip(dir, "nobody"); err != nil || got != "" {
		t.Errorf("BranchTip(nobody) = %q, %v; want \"\", nil", got, err)
	}
	// A ref below the name is not the branch: grp/inner exists, grp does
	// not, though a for-each-ref pattern grp lists grp/inner.
	if got, err := worktree.BranchTip(dir, "grp"); err != nil || got != "" {
		t.Errorf("BranchTip(grp) = %q, %v; want \"\", nil", got, err)
	}
	if got, err := worktree.BranchTip(t.TempDir(), "main"); err == nil {
		t.Errorf("BranchTip in a folder that is no repo = %q, nil; want an error", got)
	}
}
