package main

// Tests for the review findings on feat-7e33d2ab at the command layer: a
// start after the first commit opens the lane it skipped, and lane open
// refuses an unknown track.

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/workitem"
)

// Finding 7: a start before the first commit opens no lane; the next start,
// once a commit exists, opens it.
func TestFeatureStart_OpensLaneOnceFirstCommitExists(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Early Start", trackID)
	// Unborn branch: the repo has no commit yet.
	branch := provGit(t, tmpDir, "symbolic-ref", "--short", "HEAD")
	provGit(t, tmpDir, "update-ref", "-d", "refs/heads/"+branch)

	startForLaneTest(t, "feature", feat)
	// The start writes only a lane pending marker, no entry (re-review
	// finding 3).
	if l, err := lane.NewStore(hgDir).Read(trackID); err == nil && l.Item(feat) != nil {
		t.Fatalf("a start with no commit wrote a lane entry on %s", l.Item(feat).Branch)
	}

	provGit(t, tmpDir, "commit", "-q", "--allow-empty", "-m", "first commit")
	out := startForLaneTest(t, "feature", feat)
	l, err := lane.NewStore(hgDir).Read(trackID)
	if err != nil || l.Item(feat) == nil {
		t.Fatalf("the start after the first commit opened no lane entry (err %v)\n%s", err, out)
	}
	if !strings.Contains(out, "feature/"+feat) {
		t.Errorf("start output lacks the new branch:\n%s", out)
	}
}

// Finding 7: an item already in progress with commits on another branch,
// from before lanes, keeps its branch: no lane opens on restart.
func TestFeatureStart_PreLaneItemWithWorkKeepsItsBranch(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Pre Lane", trackID)
	p, err := workitem.Open(hgDir, "claude-code")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Features.Edit(feat).SetStatus("in-progress").Save(); err != nil {
		t.Fatal(err)
	}
	p.Close()
	main := provGit(t, tmpDir, "symbolic-ref", "--short", "HEAD")
	provGit(t, tmpDir, "checkout", "-q", "-b", trackID)
	provGit(t, tmpDir, "commit", "-q", "--allow-empty", "-m", feat+": work from before lanes")
	provGit(t, tmpDir, "checkout", "-q", main)

	startForLaneTest(t, "feature", feat)
	if _, err := os.Stat(lane.NewStore(hgDir).Path(trackID)); !os.IsNotExist(err) {
		t.Errorf("restart of a pre-lane item with work opened a lane (stat err %v)", err)
	}
}

// Finding 9: lane open refuses a track id the store does not hold.
func TestLaneOpen_RefusesUnknownTrack(t *testing.T) {
	_, hgDir := prepProject(t)
	var buf bytes.Buffer
	if err := runLaneOpen(&buf, hgDir, "trk-deadbeef"); err == nil {
		t.Fatalf("lane open of an unknown track succeeded:\n%s", buf.String())
	}
	if _, err := os.Stat(lane.NewStore(hgDir).Path("trk-deadbeef")); !os.IsNotExist(err) {
		t.Errorf("lane open of an unknown track wrote a record (stat err %v)", err)
	}
}

// Finding 9: lane open refuses an item id the store does not hold.
func TestLaneOpen_RefusesUnknownItem(t *testing.T) {
	_, hgDir := prepProject(t)
	var buf bytes.Buffer
	if err := runLaneOpen(&buf, hgDir, "feat-deadbeef"); err == nil {
		t.Fatalf("lane open of an unknown item succeeded:\n%s", buf.String())
	}
}
