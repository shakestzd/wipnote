package lane_test

// Test for re-review finding 1 on feat-7e33d2ab: a first start must not
// take over a worktree that already sits at the item's path on the item's
// branch, since no lane entry proves what that branch holds.

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func TestLaneOpen_FirstStartRefusesExistingWorktreeOnItemBranch(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-a1a1a1a1", "feat-a2a2a2a2"
	branch := "feature/" + item
	abs := filepath.Join(repo, filepath.FromSlash(lane.WorktreeRel(laneID, item)))
	side := moveHeadAway(t, repo, "side")
	git(t, repo, "checkout", "-q", "main")
	git(t, repo, "worktree", "add", "-q", "-b", branch, abs, side)

	_, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err == nil {
		t.Fatal("first start accepted an existing worktree no lane entry binds")
	}
	if !strings.Contains(err.Error(), item) || !strings.Contains(err.Error(), "adopt") {
		t.Errorf("error should name %s and say the branch must be adopted: %v", item, err)
	}
	if tip := tipOf(t, repo, branch); tip != side {
		t.Errorf("refused start moved %s: tip %s, want %s", branch, tip, side)
	}
	if got := git(t, abs, "rev-parse", "--abbrev-ref", "HEAD"); got != branch {
		t.Errorf("refused start changed the worktree: on %q", got)
	}
	noRecord(t, store, laneID)
}
