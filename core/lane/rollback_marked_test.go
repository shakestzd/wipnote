package lane_test

// Test for fourth-review finding 3 on feat-7e33d2ab: when rollback has
// undone git but cannot remove the lane entry, the record must not keep
// binding the deleted branch as a live entry. Rollback marks the entry as
// rolling back, and restores the pending marker, in one write before the git
// undo. A later start finishes that cleanup and starts fresh, instead of
// re-creating the old branch from its recorded base.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func TestLaneBegin_FailedEntryRemovalDoesNotResurrectBranch(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-f1f1f1f1", "feat-f2f2f2f2"
	if err := lane.NewStore(store).MarkPending(laneID, item); err != nil {
		t.Fatal(err)
	}
	req := openReq(repo, store, laneID, item, "feature")
	res, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	oldBase := res.Item.BaseSHA
	restore := lane.SetRemoveEntryFaultForTest(errors.New("disk full"))
	rbErr := res.Rollback()
	restore()
	if rbErr == nil {
		t.Fatal("rollback whose entry removal failed returned no error")
	}
	if got := git(t, repo, "branch", "--list", res.Item.Branch); got != "" {
		t.Fatalf("rollback left branch %s; this test needs git undone first", got)
	}
	if _, err := os.Stat(res.AbsWorktree()); !os.IsNotExist(err) {
		t.Fatalf("rollback left the worktree (stat err %v)", err)
	}
	if pending, err := lane.NewStore(store).HasPending(laneID, item); err != nil || !pending {
		t.Errorf("rollback cleared the item's pending marker and did not put it back (pending %v, err %v)", pending, err)
	}

	// The default branch moves on; a fresh start must cut from the new tip.
	newBase := commitFile(t, repo, "next.txt", "next")
	again, err := lane.Open(req, io.Discard)
	if err != nil {
		t.Fatalf("a later start: %v", err)
	}
	if !again.Created || again.Item.BaseSHA != newBase {
		t.Fatalf("a later start re-created the deleted branch from its recorded base %s (created %v, base %s); "+
			"want a fresh entry cut from %s", shortSHA(oldBase), again.Created, shortSHA(again.Item.BaseSHA), shortSHA(newBase))
	}
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("the later start wrote no entry (err %v)", err)
	}
	if l.IsPending(item) {
		t.Error("the record still says pending after the later start opened the lane")
	}
	if tip := tipOf(t, repo, res.Item.Branch); tip != newBase {
		t.Errorf("branch tip = %s, want the new base %s", tip, newBase)
	}
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// Guard for the other branch of the cleanup: an entry left marked as
// rolling back whose branch has moved since stays bound, goes live again,
// and the next start re-enters it with the commit intact.
func TestLaneBegin_MarkedEntryWithMovedBranchIsReentered(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-f3f3f3f3", "feat-f4f4f4f4"
	req := openReq(repo, store, laneID, item, "feature")
	res := open(t, req)
	work := commitFile(t, res.AbsWorktree(), "work.txt", "work")
	if ours, err := lane.NewStore(store).MarkRollingBack(laneID, res.Item, false); err != nil || !ours {
		t.Fatalf("mark rolling back: ours %v, err %v", ours, err)
	}
	again, err := lane.Open(req, io.Discard)
	if err != nil {
		t.Fatalf("a later start: %v", err)
	}
	if again.Created || again.Item.RollingBack {
		t.Errorf("a later start did not re-enter the kept entry as live (created %v, rolling back %v)",
			again.Created, again.Item.RollingBack)
	}
	if tip := tipOf(t, repo, res.Item.Branch); tip != work {
		t.Errorf("branch tip = %s, want the kept commit %s", tip, work)
	}
}
