package main

// Tests for review finding 1 on feat-7e33d2ab: a managed launch for an item
// with a lane entry uses that item's lane worktree and branch.

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/launcher/plan"
)

// assertLaneWorktree checks that got is the item's lane worktree and that it
// is checked out on the item's branch.
func assertLaneWorktree(t *testing.T, root, trackID, feat, got string) {
	t.Helper()
	want := filepath.Join(root, ".claude", "worktrees", "lanes", trackID, feat)
	gotReal, err1 := filepath.EvalSymlinks(got)
	wantReal, err2 := filepath.EvalSymlinks(want)
	if err1 != nil || err2 != nil || gotReal != wantReal {
		t.Fatalf("launch worktree = %q, want the lane worktree %q (%v, %v)", got, want, err1, err2)
	}
	if b := provGit(t, got, "rev-parse", "--abbrev-ref", "HEAD"); b != "feature/"+feat {
		t.Errorf("launch worktree is on %q, want feature/%s", b, feat)
	}
}

func managedPlan() plan.LaunchPlan {
	return plan.LaunchPlan{IsolationMode: plan.IsolationManagedWorktree}
}

// Finding 1: a managed launch for a started item uses its lane worktree, not
// the legacy track worktree, whether the launcher passes the track or not.
func TestManagedLaunch_UsesItemLaneWorktree(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Launch Lane", trackID)
	startForLaneTest(t, "feature", feat)

	for _, track := range []string{trackID, ""} {
		got, _, err := resolveManagedWorktreeStatus(managedPlan(), tmpDir, track, "", feat, tmpDir, false, io.Discard)
		if err != nil {
			t.Fatalf("resolve (track %q): %v", track, err)
		}
		assertLaneWorktree(t, tmpDir, trackID, feat, got)
	}
}

// Finding 1: an item with no lane entry keeps the legacy worktree: for an
// item in a track, that is the track worktree.
func TestManagedLaunch_ItemWithoutLaneKeepsLegacyWorktree(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "No Lane", trackID)

	got, _, err := resolveManagedWorktreeStatus(managedPlan(), tmpDir, "", "", feat, tmpDir, false, io.Discard)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if strings.Contains(filepath.ToSlash(got), "/worktrees/lanes/") {
		t.Errorf("item with no lane entry got a lane worktree %q", got)
	}
	if filepath.Base(got) != trackID {
		t.Errorf("legacy worktree = %q, want .claude/worktrees/%s", got, trackID)
	}
}

// Finding 1: the Codex launcher's track and feature targets use the item's
// lane when the launch names a started item.
func TestCodexTargetWorktree_UsesItemLane(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Codex Lane", trackID)
	startForLaneTest(t, "feature", feat)

	for _, l := range []*codexDefaultLaunch{
		{projectRoot: tmpDir, canonicalRoot: tmpDir, trackID: trackID, workItem: feat},
		{projectRoot: tmpDir, canonicalRoot: tmpDir, featureID: feat},
	} {
		got, _, _, resolved, err := l.resolveTargetWorktree()
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !resolved {
			t.Fatal("codex target not resolved")
		}
		assertLaneWorktree(t, tmpDir, trackID, feat, got)
	}
}

// Finding 1: the Antigravity launcher's track and feature targets use the
// item's lane when the launch names a started item.
func TestAntigravityTargetWorktree_UsesItemLane(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Antigravity Lane", trackID)
	startForLaneTest(t, "feature", feat)

	for _, tc := range []struct{ track, feature, item string }{
		{trackID, "", feat},
		{"", feat, ""},
	} {
		got, _, resolved, err := resolveAntigravityTarget("", tc.track, tc.feature, tc.item, tmpDir, false)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !resolved {
			t.Fatal("antigravity target not resolved")
		}
		assertLaneWorktree(t, tmpDir, trackID, feat, got)
	}
}

// Finding 1: yolo with --feature for a started item uses its lane, not the
// parent track's titled worktree.
func TestYoloWorktree_UsesItemLane(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Yolo Lane", trackID)
	startForLaneTest(t, "feature", feat)

	got, _, ok, err := ensureYoloWorktree("", feat, "", tmpDir)
	if err != nil || !ok {
		t.Fatalf("yolo worktree: ok=%v err=%v", ok, err)
	}
	assertLaneWorktree(t, tmpDir, trackID, feat, got)
}
