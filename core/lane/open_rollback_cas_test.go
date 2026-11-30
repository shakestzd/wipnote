package lane_test

// Test for fourth-review finding 1 on feat-7e33d2ab: rollback deletes the
// item branch only while its tip is still the recorded base. A commit made
// after the tip check and before the delete survives, and so does the lane
// entry that binds it, so the next start re-enters the branch.

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// wipnote:size-ok: one forced interleaving, its kept state and the re-entry read as one scenario
func TestLaneBegin_RollbackKeepsCommitMadeAfterTipCheck(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-d1d1d1d1", "feat-d2d2d2d2"
	req := openReq(repo, store, laneID, item, "feature")
	res, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	// Another actor commits on the item's branch after rollback looked at the
	// tip and before it deletes the branch.
	var late string
	var lateErr error
	restore := lane.SetAfterTipCheckForTest(func() {
		late, lateErr = tryCommit(res.AbsWorktree(), "late.txt")
	})
	defer restore()

	rbErr := res.Rollback()
	restore()
	if lateErr != nil {
		t.Fatalf("late commit: %v", lateErr)
	}
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+res.Item.Branch).Output()
	if err != nil {
		t.Fatalf("rollback deleted %s and lost the commit %s made after its tip check", res.Item.Branch, late)
	}
	if tip := strings.TrimSpace(string(out)); tip != late {
		t.Fatalf("branch tip = %s, want the late commit %s", tip, late)
	}
	if rbErr == nil {
		t.Fatal("rollback kept the branch but returned no error")
	}
	if !strings.Contains(rbErr.Error(), res.Item.Branch) {
		t.Errorf("rollback error does not name the branch %s: %v", res.Item.Branch, rbErr)
	}
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("rollback kept the branch but removed the entry that binds it (err %v)", err)
	}
	if _, err := os.Stat(res.AbsWorktree()); os.IsNotExist(err) {
		if !strings.Contains(rbErr.Error(), "removed") {
			t.Errorf("the worktree is gone but the rollback error does not say so: %v", rbErr)
		}
	}

	again, err := lane.Open(req, io.Discard)
	if err != nil {
		t.Fatalf("a later start refused the kept branch: %v", err)
	}
	if again.Created {
		t.Error("a later start made a new entry instead of re-entering the kept one")
	}
	if head := git(t, again.AbsWorktree(), "rev-parse", "HEAD"); head != late {
		t.Errorf("the re-entered worktree is at %s, want the late commit %s", head, late)
	}
}
