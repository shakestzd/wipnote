package lane_test

// Tests for fifth-review finding 1 on feat-7e33d2ab (bug-49536410): rollback
// checks that no worktree has the item branch checked out, then deletes the
// ref by compare-and-swap. update-ref does not refuse a checked-out branch,
// so another git process that checks the branch out between those two steps
// must not lose the branch or the lane entry that binds it.

import (
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// checkoutBeforeDelete adds a worktree on branch once, in rollback's window
// after its checkout check and before its branch delete.
func checkoutBeforeDelete(t *testing.T, repo, branch string) (other string, restore func()) {
	t.Helper()
	other = filepath.Join(t.TempDir(), "other")
	var once sync.Once
	restore = lane.SetBeforeBranchDeleteForTest(func() {
		once.Do(func() { git(t, repo, "worktree", "add", "-q", other, branch) })
	})
	return other, restore
}

func TestLaneBegin_RollbackKeepsBranchCheckedOutBeforeDelete(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-c1c1c1c1", "feat-c2c2c2c2"
	res, err := lane.Begin(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	other, restore := checkoutBeforeDelete(t, repo, res.Item.Branch)
	rbErr := res.Rollback()
	restore()

	if got := git(t, repo, "branch", "--list", res.Item.Branch); got == "" {
		t.Fatalf("rollback deleted %s while worktree %s had it checked out", res.Item.Branch, other)
	}
	if tip := tipOf(t, repo, res.Item.Branch); tip != res.Item.BaseSHA {
		t.Errorf("branch tip = %s, want the base %s", tip, res.Item.BaseSHA)
	}
	if rbErr == nil || !strings.Contains(rbErr.Error(), "kept branch") {
		t.Errorf("rollback kept the branch but did not say so: %v", rbErr)
	}
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("rollback removed the entry that binds the checked-out branch (err %v)", err)
	}
	if l.Item(item).RollingBack {
		t.Error("the kept entry is still marked as rolling back")
	}
}

// The same rule holds when a later start finishes an earlier rollback.
func TestLaneBegin_FinishRollbackKeepsBranchCheckedOutBeforeDelete(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-c3c3c3c3", "feat-c4c4c4c4"
	req := openReq(repo, store, laneID, item, "feature")
	res := open(t, req)
	if ours, err := lane.NewStore(store).MarkRollingBack(laneID, res.Item, false); err != nil || !ours {
		t.Fatalf("mark rolling back: ours %v, err %v", ours, err)
	}
	other, restore := checkoutBeforeDelete(t, repo, res.Item.Branch)
	_, _ = lane.Open(req, io.Discard) // the worktree add fails: other has the branch
	restore()

	if got := git(t, repo, "branch", "--list", res.Item.Branch); got == "" {
		t.Fatalf("finishing the rollback deleted %s while worktree %s had it checked out", res.Item.Branch, other)
	}
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("finishing the rollback removed the entry that binds the checked-out branch (err %v)", err)
	}
	if l.Item(item).RollingBack {
		t.Error("the kept entry is still marked as rolling back")
	}
	if l.Item(item).BaseSHA != res.Item.BaseSHA {
		t.Errorf("entry base = %s, want the kept entry's base %s", l.Item(item).BaseSHA, res.Item.BaseSHA)
	}
}
