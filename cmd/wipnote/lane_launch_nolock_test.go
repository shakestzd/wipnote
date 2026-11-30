package main

// Test for fifth-review finding 3 on feat-7e33d2ab (bug-9a0f46b5): a launch
// of an item with no lane entry goes on when the item lock cannot be taken.
// The strict lock writes a sidecar in the git common directory, so a git
// directory it cannot write to used to fail the launch instead of giving the
// legacy worktree. The launch still takes the lock first, so it waits for a
// start that holds it (sixth review); only a failed lock falls back to an
// unlocked read, which finds no entry here.

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestLaneLaunch_NoEntryLaunchesWhenItemLockFails(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Launch No Lock", trackID)
	// A plain file where the item locks' folder would go makes every item
	// lock in this repo fail, as an unwritable git directory would.
	if err := os.WriteFile(filepath.Join(tmpDir, ".git", "wipnote-lanes"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	path, ok, err := laneWorktreeForLaunch(io.Discard, feat)
	if err != nil {
		t.Fatalf("a launch of an item with no lane failed on the item lock: %v", err)
	}
	if ok {
		t.Errorf("the launcher found a lane at %s for an item that has none", path)
	}
}
