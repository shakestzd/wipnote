package main

// Test for fifth-review finding 3 on feat-7e33d2ab (bug-9a0f46b5): a launch
// of an item with no lane entry goes on when the item lock cannot be taken.
// The strict lock writes a sidecar in the git common directory, so a git
// directory it cannot write to used to fail the launch instead of giving the
// legacy worktree. The launch still takes the lock first, so it waits for a
// start that holds it (sixth review). Only a lock that fails because this
// process cannot write the lock's folder falls back to an unlocked read,
// which finds no entry here (seventh review). The fault is a read-only git
// directory: no start can take the lock there either. A plain file where the
// lock folder goes, the fault this test used before, now stops the launch.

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
	if os.Geteuid() == 0 {
		t.Skip("root writes to a read-only folder")
	}
	// A read-only git directory makes every item lock in this repo fail, for
	// a launch and for any start alike.
	gitDir := filepath.Join(tmpDir, ".git")
	if err := os.RemoveAll(filepath.Join(gitDir, "wipnote-lanes")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(gitDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(gitDir, 0o755) })

	path, ok, err := laneWorktreeForLaunch(io.Discard, feat)
	if err != nil {
		t.Fatalf("a launch of an item with no lane failed on the item lock: %v", err)
	}
	if ok {
		t.Errorf("the launcher found a lane at %s for an item that has none", path)
	}
}
