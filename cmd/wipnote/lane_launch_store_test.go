package main

// Test for re-review finding 7 on feat-7e33d2ab: when the store cannot be
// resolved, a managed launch for an item stops with the error instead of
// treating it as "no lane" and using the legacy worktree.

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedLaunch_StoreErrorStopsLaunch(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Store Error", trackID)
	// Point store resolution at a folder that holds no store.
	projectDirFlag = t.TempDir()

	got, _, err := resolveManagedWorktreeStatus(managedPlan(), tmpDir, "", "", feat, tmpDir, false, io.Discard)
	if err == nil {
		t.Fatalf("managed launch went ahead with no store, in %q", got)
	}
	for _, legacy := range []string{feat, trackID} {
		if _, statErr := os.Stat(filepath.Join(tmpDir, ".claude", "worktrees", legacy)); statErr == nil {
			t.Errorf("launch with a store error made the legacy worktree %s", legacy)
		}
	}
}

// With no item named, a managed launch needs no store and keeps going.
func TestLaneWorktreeForLaunch_NoItemNeedsNoStore(t *testing.T) {
	prepProject(t)
	projectDirFlag = t.TempDir()
	if _, ok, err := laneWorktreeForLaunch(io.Discard, "", ""); err != nil || ok {
		t.Errorf("laneWorktreeForLaunch with no ids = ok %v, err %v; want no lane and no error", ok, err)
	}
}
