package main

// Tests for re-review finding 8 on feat-7e33d2ab: YOLO with both --track and
// --feature works on the feature: it uses the feature's lane, selects the
// feature as the work item, and refuses a feature outside the named track.

import (
	"path/filepath"
	"strings"
	"testing"
)

// newTrackAfter creates one more track and returns its id: the file that
// was not there before, whatever its sort order.
func newTrackAfter(t *testing.T, hgDir string) string {
	t.Helper()
	before, _ := filepath.Glob(filepath.Join(hgDir, "tracks", "trk-*.html"))
	seen := map[string]bool{}
	for _, f := range before {
		seen[f] = true
	}
	if err := testCreate("track", "Other Track", "", "medium", false, false); err != nil {
		t.Fatal(err)
	}
	after, _ := filepath.Glob(filepath.Join(hgDir, "tracks", "trk-*.html"))
	for _, f := range after {
		if !seen[f] {
			return strings.TrimSuffix(filepath.Base(f), ".html")
		}
	}
	t.Fatal("no new track file")
	return ""
}

func TestYoloWorktree_TrackAndFeatureUsesFeatureLane(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Yolo Both", trackID)
	startForLaneTest(t, "feature", feat)

	got, _, ok, err := ensureYoloWorktree(trackID, feat, "", tmpDir)
	if err != nil || !ok {
		t.Fatalf("yolo worktree: ok=%v err=%v", ok, err)
	}
	assertLaneWorktree(t, tmpDir, trackID, feat, got)
}

func TestYoloWorktree_RefusesFeatureOutsideNamedTrack(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	other := newTrackAfter(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Yolo Elsewhere", trackID)

	if got, _, _, err := ensureYoloWorktree(other, feat, "", tmpDir); err == nil {
		t.Fatalf("yolo took feature %s under track %s it is not in, worktree %q", feat, other, got)
	}
	if _, _, err := validateWorkItem(other, feat, tmpDir); err == nil || !strings.Contains(err.Error(), other) {
		t.Errorf("validateWorkItem should refuse %s outside %s, got %v", feat, other, err)
	}
}

func TestValidateWorkItem_TrackAndFeatureSelectsFeature(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Yolo Select", trackID)

	id, kind, err := validateWorkItem(trackID, feat, tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	if id != feat || kind != "feature" {
		t.Errorf("validateWorkItem(track, feature) = %s %s, want %s feature", id, kind, feat)
	}
}
