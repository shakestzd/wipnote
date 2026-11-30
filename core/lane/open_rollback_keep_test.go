package lane_test

// Tests for third-review finding 1 on feat-7e33d2ab: a rollback that has to
// keep the item's branch or worktree also keeps the lane entry that binds
// them, so the next start re-enters that branch instead of refusing it as
// unbound and asking for adoption.

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// assertKeptAndReenterable checks that the record still binds the item to
// its branch and worktree, and that a later start re-enters them.
func assertKeptAndReenterable(t *testing.T, req lane.OpenRequest, kept *lane.OpenResult, rbErr error) {
	t.Helper()
	if rbErr == nil {
		t.Errorf("rollback kept %s and %s but returned no error", kept.Item.Branch, kept.Item.Worktree)
	} else {
		for _, want := range []string{kept.Item.Branch, kept.Item.Worktree} {
			if !strings.Contains(rbErr.Error(), want) {
				t.Errorf("rollback error does not name %q: %v", want, rbErr)
			}
		}
	}
	l, err := lane.NewStore(req.WipnoteDir).Read(req.LaneID)
	if err != nil || l.Item(req.ItemID) == nil {
		t.Fatalf("rollback kept the branch and worktree but removed the entry that binds them (err %v)", err)
	}
	if got := l.Item(req.ItemID).Branch; got != kept.Item.Branch {
		t.Errorf("entry branch = %s, want %s", got, kept.Item.Branch)
	}
	again, err := lane.Open(req, io.Discard)
	if err != nil {
		t.Fatalf("a later start of %s refused the kept branch: %v", req.ItemID, err)
	}
	if again.Created {
		t.Error("a later start made a new entry instead of re-entering the kept one")
	}
	if !samePathT(again.AbsWorktree(), kept.AbsWorktree()) {
		t.Errorf("a later start used %s, want the kept worktree %s", again.AbsWorktree(), kept.AbsWorktree())
	}
}

func samePathT(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

func TestLaneBegin_RollbackOfMovedBranchKeepsEntry(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-c1c1c1c1", "feat-c2c2c2c2"
	req := openReq(repo, store, laneID, item, "feature")
	res, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	// Another actor commits on the item's branch while the start runs.
	sha, err := tryCommit(res.AbsWorktree(), "other.txt")
	if err != nil {
		t.Fatal(err)
	}
	rbErr := res.Rollback()
	assertKeptAndReenterable(t, req, res, rbErr)
	if tip := tipOf(t, repo, res.Item.Branch); tip != sha {
		t.Errorf("branch tip = %s, want the other actor's commit %s", tip, sha)
	}
}

func TestLaneBegin_RollbackOfDirtyWorktreeKeepsEntry(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-c3c3c3c3", "feat-c4c4c4c4"
	req := openReq(repo, store, laneID, item, "feature")
	res, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	// Uncommitted work in the worktree: git refuses to remove it.
	draft := filepath.Join(res.AbsWorktree(), "draft.txt")
	if err := os.WriteFile(draft, []byte("unsaved\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rbErr := res.Rollback()
	if _, err := os.Stat(draft); err != nil {
		t.Fatalf("rollback lost the uncommitted file: %v", err)
	}
	if got := git(t, repo, "branch", "--list", res.Item.Branch); got == "" {
		t.Fatalf("rollback deleted %s, which a dirty worktree still has checked out", res.Item.Branch)
	}
	assertKeptAndReenterable(t, req, res, rbErr)
}
