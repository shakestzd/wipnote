package main

// Tests for tenth-review findings 1 and 2 on feat-7e33d2ab: when an item
// moves from track A to track B, its lane entry, or its lane pending marker,
// moves from A's lane record to B's. `lane show`, `lane list` and
// `lane abandon` then name B, and A's other items stay untouched.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
)

// trackMoves runs a track change the two ways the CLI offers.
var trackMoves = map[string]func(kind, id, track string) error{
	"move": runWiMove,
	"update": func(kind, id, track string) error {
		return runWiUpdate(kind, id, &wiUpdateOpts{trackID: track})
	},
}

// moveQuiet changes the item's track and fails the test on an error.
func moveQuiet(t *testing.T, move func(kind, id, track string) error, kind, id, track string) {
	t.Helper()
	var err error
	captureStdout(t, func() { err = move(kind, id, track) })
	if err != nil {
		t.Fatalf("move %s to %s: %v", id, track, err)
	}
}

// createNewFeature creates a feature and returns the id of the file it
// added. createItem returns the last file by name, which need not be the new
// one once a track holds two features. With no track the feature is created
// standalone, so it has no track.
func createNewFeature(t *testing.T, hgDir, title, trackID string) string {
	t.Helper()
	before, _ := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	opts := &wiCreateOpts{trackID: trackID, priority: "medium", description: "test description"}
	if trackID == "" {
		opts.standaloneReason = "unit-test"
		opts.noLink = true
	}
	if err := runWiCreate("feature", title, opts); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	after, _ := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	seen := map[string]bool{}
	for _, f := range before {
		seen[f] = true
	}
	for _, f := range after {
		if !seen[f] {
			return strings.TrimSuffix(filepath.Base(f), ".html")
		}
	}
	t.Fatal("no feature file created")
	return ""
}

// laneShow returns what `wipnote lane show <ref>` prints, or "" with the error.
func laneShow(t *testing.T, hgDir, ref string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := runLaneShow(&buf, hgDir, ref); err != nil {
		return ""
	}
	return buf.String()
}

// laneListLine returns the `lane list` line for laneID, or "".
func laneListLine(t *testing.T, hgDir, laneID string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := runLaneList(&buf, hgDir); err != nil {
		t.Fatalf("lane list: %v", err)
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.HasPrefix(line, laneID+" ") {
			return line
		}
	}
	return ""
}

// The moved item's entry lives in B's lane, with its branch, worktree, base,
// pull request and stage; A keeps its other item; abandon by item marks B.
func TestTrackMove_MovesLaneEntryToNewTrack(t *testing.T) {
	for name, move := range trackMoves {
		t.Run(name, func(t *testing.T) {
			tmpDir, hgDir := prepProject(t)
			trackA := testSetupTrack(t, hgDir)
			trackB := secondTrack(t, hgDir, trackA)
			feat := createItem(t, hgDir, "feature", "Moving Item", trackA)
			stays := createNewFeature(t, hgDir, "Staying Item", trackA)
			startForLaneTest(t, "feature", feat)
			startForLaneTest(t, "feature", stays)
			want := recordPullRequest(t, hgDir, trackA, feat)

			moveQuiet(t, move, "feature", feat, trackB)

			if out := laneShow(t, hgDir, trackB); !strings.Contains(out, feat) {
				t.Errorf("lane show %s after the move does not list %s:\n%s", trackB, feat, out)
			}
			if out := laneShow(t, hgDir, trackA); strings.Contains(out, feat) || !strings.Contains(out, stays) {
				t.Errorf("lane show %s after the move: want %s only, got:\n%s", trackA, stays, out)
			}
			if line := laneListLine(t, hgDir, trackB); !strings.Contains(line, "1 item(s)") {
				t.Errorf("lane list counts %q for %s, want 1 item", line, trackB)
			}
			if line := laneListLine(t, hgDir, trackA); !strings.Contains(line, "1 item(s)") {
				t.Errorf("lane list counts %q for %s, want 1 item", line, trackA)
			}

			if err := wiSetStatusWithAgent("feature", feat, "blocked", laneTestSession, "__root__"); err != nil {
				t.Fatalf("block: %v", err)
			}
			out := startForLaneTest(t, "feature", feat)
			if !strings.Contains(out, want.Worktree) || !strings.Contains(out, want.Branch) || !strings.Contains(out, trackB) {
				t.Errorf("restart output lacks lane %s, branch %q or worktree %q:\n%s", trackB, want.Branch, want.Worktree, out)
			}
			assertEntryKept(t, tmpDir, hgDir, feat, want)
			if got := lanesHolding(t, hgDir, feat); len(got) != 1 || got[0] != trackB {
				t.Errorf("lanes holding %s after restart = %v, want [%s]", feat, got, trackB)
			}

			assertAbandonByItemMarksOnly(t, hgDir, feat, trackB, trackA, stays)
		})
	}
}

// assertAbandonByItemMarksOnly abandons by item id and checks that only the
// item's lane, want, is abandoned, while other stays open and keeps its item.
func assertAbandonByItemMarksOnly(t *testing.T, hgDir, feat, want, other, otherItem string) {
	t.Helper()
	var buf bytes.Buffer
	if err := runLaneAbandon(&buf, hgDir, feat); err != nil {
		t.Fatalf("abandon by item: %v", err)
	}
	a, err := lane.NewStore(hgDir).Read(other)
	if err != nil {
		t.Fatalf("read %s: %v", other, err)
	}
	if a.State != models.LaneOpen || a.Item(otherItem) == nil {
		t.Errorf("abandon of moved %s touched %s: state %s, holds %s: %v", feat, other, a.State, otherItem, a.Item(otherItem) != nil)
	}
	if b, _ := lane.NewStore(hgDir).Read(want); b == nil || b.State != models.LaneAbandoned {
		t.Errorf("abandon by item %s did not mark %s abandoned", feat, want)
	}
}

// Finding 2: a start before the first commit leaves a pending marker in A.
// After the move to B and a first commit, the restart opens the lane in B.
func TestTrackMove_MovesPendingMarkerToNewTrack(t *testing.T) {
	for name, move := range trackMoves {
		t.Run(name, func(t *testing.T) {
			tmpDir, hgDir := prepProject(t)
			trackA := testSetupTrack(t, hgDir)
			trackB := secondTrack(t, hgDir, trackA)
			feat := createItem(t, hgDir, "feature", "Marked Then Moved", trackA)
			branch := provGit(t, tmpDir, "symbolic-ref", "--short", "HEAD")
			provGit(t, tmpDir, "update-ref", "-d", "refs/heads/"+branch)
			startForLaneTest(t, "feature", feat)
			if pending, _ := lane.NewStore(hgDir).HasPending(trackA, feat); !pending {
				t.Fatal("a start with no commit wrote no pending marker in track A")
			}

			moveQuiet(t, move, "feature", feat, trackB)
			provGit(t, tmpDir, "commit", "-q", "--allow-empty", "-m", "first commit")
			out := startForLaneTest(t, "feature", feat)

			b, err := lane.NewStore(hgDir).Read(trackB)
			if err != nil || b.Item(feat) == nil {
				t.Fatalf("restart after the move opened no lane in %s (err %v)\n%s", trackB, err, out)
			}
			if a, err := lane.NewStore(hgDir).Read(trackA); err == nil && (a.IsPending(feat) || a.Item(feat) != nil) {
				t.Errorf("track A still holds %s: pending %v, entry %v", feat, a.IsPending(feat), a.Item(feat) != nil)
			}
		})
	}
}

// A trackless item's lane is named for the item. Moving it into a track
// moves its entry into that track's lane.
func TestTrackMove_TracklessItemEntryMovesIntoTrack(t *testing.T) {
	_, hgDir := prepProject(t)
	trackB := testSetupTrack(t, hgDir)
	feat := createNewFeature(t, hgDir, "No Track Yet", "")
	startForLaneTest(t, "feature", feat)
	if got := lanesHolding(t, hgDir, feat); len(got) != 1 || got[0] != feat {
		t.Fatalf("trackless start put the entry in %v, want [%s]", got, feat)
	}
	moveQuiet(t, runWiMove, "feature", feat, trackB)
	if got := lanesHolding(t, hgDir, feat); len(got) != 1 || got[0] != trackB {
		t.Errorf("lanes holding %s after the move = %v, want [%s]", feat, got, trackB)
	}
}

// An item with no lane entry and no marker moves as before: no error and no
// lane record is written.
func TestTrackMove_ItemWithNoLaneMovesAsBefore(t *testing.T) {
	for name, move := range trackMoves {
		t.Run(name, func(t *testing.T) {
			_, hgDir := prepProject(t)
			trackA := testSetupTrack(t, hgDir)
			trackB := secondTrack(t, hgDir, trackA)
			feat := createItem(t, hgDir, "feature", "Never Started", trackA)
			moveQuiet(t, move, "feature", feat, trackB)
			assertTrack(t, hgDir, feat, trackB)
			if all, _ := lane.NewStore(hgDir).List(); len(all) != 0 {
				t.Errorf("a move of an item with no lane wrote %d lane record(s)", len(all))
			}
		})
	}
}

// When the item lock cannot be taken, a move of an item with a lane entry
// fails with an error that names the lock and changes nothing: the item
// stays in A and its entry stays in A's lane.
func TestTrackMove_FailsWithoutItemLockAndChangesNothing(t *testing.T) {
	for name, move := range trackMoves {
		t.Run(name, func(t *testing.T) {
			tmpDir, hgDir := prepProject(t)
			trackA := testSetupTrack(t, hgDir)
			trackB := secondTrack(t, hgDir, trackA)
			feat := createItem(t, hgDir, "feature", "Locked Out", trackA)
			startForLaneTest(t, "feature", feat)
			lockDir := filepath.Join(tmpDir, ".git", "wipnote-lanes")
			if err := os.RemoveAll(lockDir); err != nil {
				t.Fatal(err)
			}
			// A plain file where the lock folder must go makes the lock fail.
			if err := os.WriteFile(lockDir, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(lockDir) })

			var err error
			captureStdout(t, func() { err = move("feature", feat, trackB) })
			if err == nil || !strings.Contains(err.Error(), "lock") {
				t.Fatalf("move without the item lock: err %v, want an error that names the lock", err)
			}
			assertTrack(t, hgDir, feat, trackA)
			if got := lanesHolding(t, hgDir, feat); len(got) != 1 || got[0] != trackA {
				t.Errorf("lanes holding %s after the failed move = %v, want [%s]", feat, got, trackA)
			}
		})
	}
}
