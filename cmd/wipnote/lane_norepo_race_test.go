package main

// Test for fourth-review finding 4 on feat-7e33d2ab: a start with no commit
// to cut from reads and writes the lane pending marker in one locked record
// update, and sets it only while the item has no lane entry. A restart that
// raced a start which opened the lane must not write the marker back.

import (
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func TestFeatureStart_NoCommitRestartDoesNotRemarkOpenedLane(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "No Commit Race", trackID)
	markInProgress(t, hgDir, feat)
	if err := lane.NewStore(hgDir).MarkPending(trackID, feat); err != nil {
		t.Fatal(err)
	}
	branch := provGit(t, tmpDir, "symbolic-ref", "--short", "HEAD")
	provGit(t, tmpDir, "update-ref", "-d", "refs/heads/"+branch)

	// In the restart's window, the first commit lands and another start
	// opens the lane, which clears the marker.
	old := laneNoRepoWindow
	laneNoRepoWindow = func() {
		laneNoRepoWindow = func() {}
		provGit(t, tmpDir, "commit", "-q", "--allow-empty", "-m", "first commit")
		other, err := openForRace(hgDir, feat)
		if err != nil || other == nil {
			t.Fatalf("the other start opened no lane: result %v, err %v", other, err)
		}
		other.Commit()
	}
	t.Cleanup(func() { laneNoRepoWindow = old })

	if _, err := openForRace(hgDir, feat); err != nil {
		t.Fatalf("restart: %v", err)
	}
	l, err := lane.NewStore(hgDir).Read(trackID)
	if err != nil || l.Item(feat) == nil {
		t.Fatalf("the other start's lane entry is gone (err %v)", err)
	}
	if l.IsPending(feat) {
		t.Error("the no-commit restart wrote the pending marker back after another start opened the lane")
	}
}
