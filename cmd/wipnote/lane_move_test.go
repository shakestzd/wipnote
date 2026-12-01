package main

// Tests for the pull request review claim on feat-7e33d2ab: an item with a
// lane entry that moves to another track must restart on its existing
// branch and worktree, with one lane entry in one lane.

import (
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/workitem"
)

// secondTrack creates another track and returns its id.
func secondTrack(t *testing.T, hgDir, first string) string {
	t.Helper()
	if err := testCreate("track", "Other Track", "", "medium", false, false); err != nil {
		t.Fatalf("create track: %v", err)
	}
	files, _ := filepath.Glob(filepath.Join(hgDir, "tracks", "trk-*.html"))
	for _, f := range files {
		if id := strings.TrimSuffix(filepath.Base(f), ".html"); id != first {
			return id
		}
	}
	t.Fatal("second track not created")
	return ""
}

// lanesHolding returns the ids of every lane with an entry for itemID.
func lanesHolding(t *testing.T, hgDir, itemID string) []string {
	t.Helper()
	all, err := lane.NewStore(hgDir).List()
	if err != nil {
		t.Fatalf("list lanes: %v", err)
	}
	var ids []string
	for _, l := range all {
		if l.Item(itemID) != nil {
			ids = append(ids, l.TrackID)
		}
	}
	return ids
}

// A blocked item that moves to another track restarts on its branch and
// worktree. The move goes through `move` or through `update --track`.
func TestFeatureStart_RestartAfterTrackMoveKeepsLaneEntry(t *testing.T) {
	moves := map[string]func(kind, id, track string) error{
		"move": runWiMove,
		"update": func(kind, id, track string) error {
			return runWiUpdate(kind, id, &wiUpdateOpts{trackID: track})
		},
	}
	for name, move := range moves {
		t.Run(name, func(t *testing.T) {
			tmpDir, hgDir := prepProject(t)
			trackA := testSetupTrack(t, hgDir)
			trackB := secondTrack(t, hgDir, trackA)
			feat := createItem(t, hgDir, "feature", "Moving Item", trackA)
			startForLaneTest(t, "feature", feat)
			want := recordPullRequest(t, hgDir, trackA, feat)

			if err := wiSetStatusWithAgent("feature", feat, "blocked", laneTestSession, "__root__"); err != nil {
				t.Fatalf("block: %v", err)
			}
			captureStdout(t, func() {
				if err := move("feature", feat, trackB); err != nil {
					t.Errorf("move to track B: %v", err)
				}
			})
			assertTrack(t, hgDir, feat, trackB)

			var startErr error
			out := captureStdout(t, func() {
				startErr = wiSetStatusWithAgent("feature", feat, "in-progress", laneTestSession, "__root__")
			})
			if startErr != nil {
				t.Fatalf("restart after move failed: %v", startErr)
			}
			if !strings.Contains(out, want.Worktree) || !strings.Contains(out, want.Branch) {
				t.Errorf("restart output lacks the item's branch %q and worktree %q:\n%s", want.Branch, want.Worktree, out)
			}
			assertEntryKept(t, tmpDir, hgDir, feat, want)
		})
	}
}

// recordPullRequest gives feat's entry in laneID a pull request and a land
// stage, as a later slice would, and returns the entry.
func recordPullRequest(t *testing.T, hgDir, laneID, feat string) models.LaneItem {
	t.Helper()
	before, err := lane.NewStore(hgDir).Read(laneID)
	if err != nil || before.Item(feat) == nil {
		t.Fatalf("no lane entry in %s after start: %v", laneID, err)
	}
	want := *before.Item(feat)
	want.PullRequest = 406
	want.LandStage = models.LandStagePR
	if err := lane.NewStore(hgDir).Update(laneID, func(l *models.Lane) error {
		*l.Item(feat) = want
		return nil
	}); err != nil {
		t.Fatalf("record pull request: %v", err)
	}
	return want
}

// assertEntryKept checks that exactly one lane holds feat's entry and that
// the entry keeps its branch, worktree, base, pull request and land stage.
func assertEntryKept(t *testing.T, tmpDir, hgDir, feat string, want models.LaneItem) {
	t.Helper()
	if got := lanesHolding(t, hgDir, feat); len(got) != 1 {
		t.Fatalf("lanes holding %s = %v, want exactly one", feat, got)
	}
	l, err := lane.NewStore(hgDir).FindByItem(feat)
	if err != nil {
		t.Fatal(err)
	}
	got := *l.Item(feat)
	if got.Branch != want.Branch || got.Worktree != want.Worktree || got.BaseSHA != want.BaseSHA {
		t.Errorf("entry after restart = %s %s %s, want %s %s %s",
			got.Branch, got.Worktree, got.BaseSHA, want.Branch, want.Worktree, want.BaseSHA)
	}
	if got.PullRequest != want.PullRequest || got.LandStage != want.LandStage {
		t.Errorf("restart lost pull request %d / stage %q: got %d / %q",
			want.PullRequest, want.LandStage, got.PullRequest, got.LandStage)
	}
	// The worktree stays in the folder of the lane where it was opened, even
	// after the entry moves to another track's lane.
	openedIn := path.Base(path.Dir(want.Worktree))
	assertLaneWorktree(t, tmpDir, openedIn, feat, filepath.Join(tmpDir, filepath.FromSlash(got.Worktree)))
}

// assertTrack checks that the item now belongs to trackID.
func assertTrack(t *testing.T, hgDir, itemID, trackID string) {
	t.Helper()
	p, err := workitem.Open(hgDir, "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	node, err := p.Features.Get(itemID)
	if err != nil {
		t.Fatal(err)
	}
	if node.TrackID != trackID {
		t.Fatalf("%s is in track %q after the move, want %q", itemID, node.TrackID, trackID)
	}
}
