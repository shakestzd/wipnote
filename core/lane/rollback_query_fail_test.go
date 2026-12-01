package lane_test

// Tests for sixth-review finding 4 on feat-7e33d2ab: rollback asks git which
// worktree has the item branch checked out, before and after it deletes the
// branch. A failed `git worktree list` is not "no checkout". After the
// delete, rollback treats the branch as checked out: it puts the ref back,
// keeps the entry marked as rolling back and returns an error. Before the
// delete, it keeps the branch and the entry and returns an error.

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func assertKeptMarked(t *testing.T, store, laneID, item string) {
	t.Helper()
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("rollback removed the entry after a failed worktree query (err %v)", err)
	}
	if !l.Item(item).RollingBack {
		t.Error("rollback made the entry live after a failed worktree query")
	}
}

// The query after the delete fails while a worktree really has the branch
// checked out: the ref goes back at base and the entry stays.
func TestLaneBegin_RollbackKeepsBranchWhenQueryAfterDeleteFails(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-b1b1b1b1", "feat-b2b2b2b2"
	res, err := lane.Begin(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	_, restoreCheckout := checkoutBeforeDelete(t, repo, res.Item.Branch)
	defer restoreCheckout()
	defer lane.SetWorktreeQueryFaultForTest(2, errors.New("worktree list failed"))()

	rbErr := res.Rollback()

	if rbErr == nil || !strings.Contains(rbErr.Error(), "worktree list failed") {
		t.Errorf("rollback did not report the failed query: %v", rbErr)
	}
	if got := git(t, repo, "branch", "--list", res.Item.Branch); got == "" {
		t.Fatalf("rollback left %s deleted after a failed query", res.Item.Branch)
	}
	if tip := tipOf(t, repo, res.Item.Branch); tip != res.Item.BaseSHA {
		t.Errorf("branch tip = %s, want the base %s", tip, res.Item.BaseSHA)
	}
	assertKeptMarked(t, store, laneID, item)
}

// The query before the delete fails: the branch is not deleted and the
// entry stays.
func TestLaneBegin_RollbackKeepsBranchWhenQueryBeforeDeleteFails(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-b3b3b3b3", "feat-b4b4b4b4"
	res, err := lane.Begin(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer lane.SetWorktreeQueryFaultForTest(1, errors.New("worktree list failed"))()

	rbErr := res.Rollback()

	if rbErr == nil || !strings.Contains(rbErr.Error(), "worktree list failed") {
		t.Errorf("rollback did not report the failed query: %v", rbErr)
	}
	if got := git(t, repo, "branch", "--list", res.Item.Branch); got == "" {
		t.Fatalf("rollback deleted %s although it could not tell whether a worktree had it", res.Item.Branch)
	}
	assertKeptMarked(t, store, laneID, item)
}
