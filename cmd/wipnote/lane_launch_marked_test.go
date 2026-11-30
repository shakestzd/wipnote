package main

// Tests for fifth-review finding 2 on feat-7e33d2ab (bug-415ef2e0): a
// managed launch that meets an entry marked as rolling back finishes that
// rollback under the item lock, with the same rule as a start. Before, it
// treated the entry as absent and used the legacy worktree, and no launch
// ever finished the cleanup.

import (
	"io"
	"os"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// openAndMark opens feat's lane, runs work in its worktree, then marks the
// entry as rolling back, as a rollback stopped after its mark would leave it.
func openAndMark(t *testing.T, hgDir, trackID, feat string, work func(worktree string)) *lane.OpenResult {
	t.Helper()
	start, err := openForRace(hgDir, feat)
	if err != nil || start == nil {
		t.Fatalf("start: result %v, err %v", start, err)
	}
	start.Commit()
	work(start.AbsWorktree())
	if ours, err := lane.NewStore(hgDir).MarkRollingBack(trackID, start.Item, false); err != nil || !ours {
		t.Fatalf("mark rolling back: ours %v, err %v", ours, err)
	}
	return start
}

// (a) The branch has moved off its base, so git keeps it: the launch ends
// on the item's lane worktree and the entry is live again.
func TestLaneLaunch_MarkedEntryWithMovedBranchIsReentered(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Launch Marked Kept", trackID)
	openAndMark(t, hgDir, trackID, feat, func(wt string) {
		provGit(t, wt, "commit", "-q", "--allow-empty", "-m", "work")
	})

	path, ok, err := laneWorktreeForLaunch(io.Discard, feat)
	if err != nil {
		t.Fatalf("launcher: %v", err)
	}
	if !ok {
		t.Fatal("the launcher used the legacy worktree for an item whose marked entry keeps a moved branch")
	}
	assertLaneWorktree(t, tmpDir, trackID, feat, path)
	l, err := lane.NewStore(hgDir).Read(trackID)
	if err != nil || l.Item(feat) == nil {
		t.Fatalf("the launcher dropped the entry that binds the kept branch (err %v)", err)
	}
	if l.Item(feat).RollingBack {
		t.Error("the entry is still marked as rolling back after the launcher re-entered it")
	}
}

// (b) The branch is still at its base, so the cleanup removes everything:
// the launch gets the legacy worktree and the entry is gone.
func TestLaneLaunch_MarkedEntryAtBaseIsCleanedUp(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Launch Marked Clean", trackID)
	start := openAndMark(t, hgDir, trackID, feat, func(string) {})

	path, ok, err := laneWorktreeForLaunch(io.Discard, feat)
	if err != nil {
		t.Fatalf("launcher: %v", err)
	}
	if ok {
		t.Errorf("the launcher re-entered %s, an entry whose rollback should have finished", path)
	}
	if l, err := lane.NewStore(hgDir).Read(trackID); err == nil && l.Item(feat) != nil {
		t.Errorf("the record still holds the marked entry for %s after a launch", feat)
	}
	if b := provGit(t, tmpDir, "branch", "--list", "feature/"+feat); b != "" {
		t.Errorf("branch %q is still there after the launcher finished the rollback", b)
	}
	if _, err := os.Stat(start.AbsWorktree()); !os.IsNotExist(err) {
		t.Errorf("worktree %s is still there after the launcher finished the rollback (stat err %v)", start.AbsWorktree(), err)
	}
}
