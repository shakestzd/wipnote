package main

// Test for fifth-review finding 3 on feat-7e33d2ab (bug-9a0f46b5): a launch
// of an item with no lane entry reads the store first and takes no item
// lock. Before, it took the strict lock first, which writes a sidecar in the
// git common directory, so a git directory it cannot write to failed the
// launch instead of giving the legacy worktree.

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestLaneLaunch_NoEntryNeedsNoItemLock(t *testing.T) {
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
