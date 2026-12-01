package main

// Tests for re-review findings 3 and 4 on feat-7e33d2ab: a restart of an
// in-progress item opens a lane only when an explicit "lane pending" marker,
// written by a start that skipped the lane, says so. No guess from commit
// messages or folders.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/workitem"
)

// markInProgress sets an item in progress the way a start from before lanes
// did, with no lane entry and no marker.
func markInProgress(t *testing.T, hgDir, feat string) {
	t.Helper()
	p, err := workitem.Open(hgDir, "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := p.Features.Edit(feat).SetStatus("in-progress").Save(); err != nil {
		t.Fatal(err)
	}
}

// Finding 3: an in-progress item with uncommitted work and a commit that
// does not name it, on a branch with a nonstandard name, keeps that branch.
func TestFeatureStart_InProgressItemWithoutMarkerKeepsItsBranch(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Old Work", trackID)
	markInProgress(t, hgDir, feat)
	provGit(t, tmpDir, "checkout", "-q", "-b", "my-experiment")
	provGit(t, tmpDir, "commit", "-q", "--allow-empty", "-m", "wip: try the parser")
	if err := os.WriteFile(filepath.Join(tmpDir, "draft.txt"), []byte("unsaved\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	startForLaneTest(t, "feature", feat)
	if l, err := lane.NewStore(hgDir).Read(trackID); err == nil && l.Item(feat) != nil {
		t.Errorf("restart of a pre-lane item with no marker opened lane entry on %s", l.Item(feat).Branch)
	}
	if b := provGit(t, tmpDir, "symbolic-ref", "--short", "HEAD"); b != "my-experiment" {
		t.Errorf("restart moved the checkout to %q", b)
	}
	if got := provGit(t, tmpDir, "branch", "--list", "feature/"+feat); got != "" {
		t.Errorf("restart cut a fresh lane branch %q and left the work behind", got)
	}
}

// Findings 3 and 4: a start before the first commit writes a pending
// marker. Once a commit exists, the next start opens the lane, even with an
// unrelated old commit that names the item and a shared legacy track folder.
func TestFeatureStart_PendingMarkerOpensLaneDespiteLegacySignals(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Marked Early", trackID)
	branch := provGit(t, tmpDir, "symbolic-ref", "--short", "HEAD")
	provGit(t, tmpDir, "update-ref", "-d", "refs/heads/"+branch)

	startForLaneTest(t, "feature", feat)
	pending, err := lane.NewStore(hgDir).HasPending(trackID, feat)
	if err != nil || !pending {
		t.Fatalf("a start with no commit wrote no lane pending marker (pending %v, err %v)", pending, err)
	}

	provGit(t, tmpDir, "commit", "-q", "--allow-empty", "-m", "first commit")
	provGit(t, tmpDir, "commit", "-q", "--allow-empty", "-m", "old note that mentions "+feat)
	if err := os.MkdirAll(filepath.Join(tmpDir, ".claude", "worktrees", trackID), 0o755); err != nil {
		t.Fatal(err)
	}
	out := startForLaneTest(t, "feature", feat)
	l, err := lane.NewStore(hgDir).Read(trackID)
	if err != nil || l.Item(feat) == nil {
		t.Fatalf("restart with a pending marker opened no lane (err %v)\n%s", err, out)
	}
	if pending, _ := lane.NewStore(hgDir).HasPending(trackID, feat); pending {
		t.Error("the marker stayed after the lane opened")
	}
}
