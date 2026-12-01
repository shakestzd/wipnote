package lane_test

// Test for sixth-review finding 2 on feat-7e33d2ab (bug-49536410): another
// git process checks the item branch out after rollback's check and before
// its delete, and putting the ref back then fails. The checkout has no
// branch ref, so rollback must not call the branch kept and make the entry
// live. The entry stays marked as rolling back, and the error names the
// branch, the worktree that has it checked out and both causes.
//
// The seam fails the ref write itself, so the ref stays missing. That is the
// case that leaves a checkout with no ref. A ref someone re-created at
// another commit also fails the create-only restore, but leaves a ref.

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// mentionsPath reports whether msg names p, in either spelling of a
// symlinked temp folder.
func mentionsPath(msg, p string) bool {
	if strings.Contains(msg, p) {
		return true
	}
	real, err := filepath.EvalSymlinks(p)
	return err == nil && strings.Contains(msg, real)
}

func TestLaneBegin_RollbackKeepsEntryMarkedWhenRestoreFails(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-d1d1d1d1", "feat-d2d2d2d2"
	res, err := lane.Begin(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	other, restoreCheckout := checkoutBeforeDelete(t, repo, res.Item.Branch)
	defer restoreCheckout()
	restoreFault := lane.SetRestoreBranchFaultForTest(errors.New("ref write refused"))
	defer restoreFault()

	rbErr := res.Rollback()

	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("rollback removed the entry while worktree %s has the branch checked out (err %v)", other, err)
	}
	if !l.Item(item).RollingBack {
		t.Error("rollback made the entry live although the checked-out branch has no ref")
	}
	if rbErr == nil {
		t.Fatal("rollback whose ref restore failed returned no error")
	}
	t.Logf("rollback error: %v", rbErr)
	msg := rbErr.Error()
	for _, want := range []string{"ref write refused", res.Item.Branch, "checked out"} {
		if !strings.Contains(msg, want) {
			t.Errorf("rollback error does not name %q: %v", want, rbErr)
		}
	}
	if !mentionsPath(msg, other) {
		t.Errorf("rollback error does not name the worktree %s: %v", other, rbErr)
	}
}
