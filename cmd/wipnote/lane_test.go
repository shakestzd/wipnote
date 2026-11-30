package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
)

const laneTestSession = "019ee378-abcd-7000-8000-000000000302"

// startForLaneTest starts an item the way `wipnote <kind> start` does and
// returns what it printed.
func startForLaneTest(t *testing.T, kind, id string) string {
	t.Helper()
	var err error
	out := captureStdout(t, func() {
		err = wiSetStatusWithAgent(kind, id, "in-progress", laneTestSession, "__root__")
	})
	if err != nil {
		t.Fatalf("start %s %s: %v", kind, id, err)
	}
	return out
}

func TestFeatureStart_CreatesLaneBranchAndWorktree(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Lane Feature", trackID)
	bug := createItem(t, hgDir, "bug", "Lane Bug", trackID)
	defaultSHA := provGit(t, tmpDir, "rev-parse", "HEAD")

	out := startForLaneTest(t, "feature", feat)
	startForLaneTest(t, "bug", bug)

	wantWT := ".claude/worktrees/lanes/" + trackID + "/" + feat
	for _, want := range []string{"feature/" + feat, wantWT} {
		if !strings.Contains(out, want) {
			t.Errorf("start output lacks %q:\n%s", want, out)
		}
	}
	if tip := provGit(t, tmpDir, "rev-parse", "refs/heads/feature/"+feat); tip != defaultSHA {
		t.Errorf("feature branch tip = %s, want default %s", tip, defaultSHA)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, filepath.FromSlash(wantWT))); err != nil {
		t.Errorf("worktree missing: %v", err)
	}
	l, err := lane.NewStore(hgDir).Read(trackID)
	if err != nil {
		t.Fatalf("read lane: %v", err)
	}
	if l.State != models.LaneOpen || len(l.Items) != 2 {
		t.Fatalf("lane = %s with %d items, want open with 2", l.State, len(l.Items))
	}
	if l.Items[1].Branch != "bug/"+bug {
		t.Errorf("bug entry branch = %q, want bug/%s", l.Items[1].Branch, bug)
	}

	// Starting again re-enters the lane: same entry, still printed.
	again := startForLaneTest(t, "feature", feat)
	if !strings.Contains(again, wantWT) {
		t.Errorf("re-start output lacks the worktree:\n%s", again)
	}
	l, _ = lane.NewStore(hgDir).Read(trackID)
	if len(l.Items) != 2 {
		t.Errorf("re-start added an entry: %d items", len(l.Items))
	}
}

func TestFeatureStart_WorktreeFailureFailsStart(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Blocked Lane", trackID)
	// A plain file where the lanes folder must go makes worktree creation fail.
	if err := os.MkdirAll(filepath.Join(tmpDir, ".claude", "worktrees"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, ".claude", "worktrees", "lanes"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := wiSetStatusWithAgent("feature", feat, "in-progress", laneTestSession, "__root__")
	if err == nil {
		t.Fatal("want start to fail when the worktree cannot be created")
	}
	if _, statErr := os.Stat(lane.NewStore(hgDir).Path(trackID)); !os.IsNotExist(statErr) {
		t.Errorf("failed start wrote a lane record (stat err %v)", statErr)
	}
	node, err := htmlparse.ParseFile(filepath.Join(hgDir, "features", feat+".html"))
	if err != nil {
		t.Fatal(err)
	}
	if node.Status == models.StatusInProgress {
		t.Errorf("failed start still moved %s to in-progress", feat)
	}
}

func TestSpikeStart_NoLaneUnlessAsked(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	plain := createNewItem(t, hgDir, "spike", "Plain Spike", trackID)
	laned := createNewItem(t, hgDir, "spike", "Laned Spike", trackID)
	if plain == laned {
		t.Fatalf("both spikes resolved to %s", plain)
	}

	startForLaneTest(t, "spike", plain)
	if _, err := os.Stat(lane.NewStore(hgDir).Path(trackID)); !os.IsNotExist(err) {
		t.Fatalf("a spike start opened a lane (stat err %v)", err)
	}

	wiStartLane = true
	t.Cleanup(func() { wiStartLane = false })
	startForLaneTest(t, "spike", laned)
	l, err := lane.NewStore(hgDir).Read(trackID)
	if err != nil {
		t.Fatalf("--lane spike start wrote no lane: %v", err)
	}
	if len(l.Items) != 1 || l.Items[0].Branch != "spike/"+laned {
		t.Errorf("lane items = %+v, want one spike/%s entry", l.Items, laned)
	}
	_ = tmpDir
}

// createNewItem creates an item and returns the id of the file it added.
// createItem returns the alphabetically last file, which is a random pick
// once a folder holds two items of one type.
func createNewItem(t *testing.T, hgDir, typeName, title, trackID string) string {
	t.Helper()
	pattern := filepath.Join(hgDir, typeName+"s", "*.html")
	before, _ := filepath.Glob(pattern)
	seen := map[string]bool{}
	for _, f := range before {
		seen[f] = true
	}
	if err := testCreate(typeName, title, trackID, "medium", false, false); err != nil {
		t.Fatalf("create %s: %v", typeName, err)
	}
	after, _ := filepath.Glob(pattern)
	for _, f := range after {
		if !seen[f] {
			return strings.TrimSuffix(filepath.Base(f), ".html")
		}
	}
	t.Fatalf("no new %s file", typeName)
	return ""
}

func TestLaneShow_ByTrackAndItem(t *testing.T) {
	tmpDir, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)
	feat := createItem(t, hgDir, "feature", "Show Feature", trackID)
	bug := createItem(t, hgDir, "bug", "Show Bug", trackID)
	startForLaneTest(t, "feature", feat)
	startForLaneTest(t, "bug", bug)
	base := provGit(t, tmpDir, "rev-parse", "HEAD")

	for _, ref := range []string{trackID, feat} {
		var buf bytes.Buffer
		if err := runLaneShow(&buf, hgDir, ref); err != nil {
			t.Fatalf("lane show %s: %v", ref, err)
		}
		got := buf.String()
		for _, want := range []string{
			trackID, "state: open",
			feat, "feature/" + feat, ".claude/worktrees/lanes/" + trackID + "/" + feat,
			bug, "bug/" + bug, ".claude/worktrees/lanes/" + trackID + "/" + bug,
			base, "pr: none", "stage: none",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("lane show %s lacks %q:\n%s", ref, want, got)
			}
		}
	}
}

func TestLaneOpenListAbandon_Commands(t *testing.T) {
	_, hgDir := prepProject(t)
	trackID := testSetupTrack(t, hgDir)

	var buf bytes.Buffer
	if err := runLaneOpen(&buf, hgDir, trackID); err != nil {
		t.Fatalf("lane open: %v", err)
	}
	buf.Reset()
	if err := runLaneList(&buf, hgDir); err != nil {
		t.Fatalf("lane list: %v", err)
	}
	if !strings.Contains(buf.String(), trackID) || !strings.Contains(buf.String(), "open") {
		t.Errorf("lane list lacks the open lane:\n%s", buf.String())
	}
	buf.Reset()
	if err := runLaneAbandon(&buf, hgDir, trackID); err != nil {
		t.Fatalf("lane abandon: %v", err)
	}
	l, _ := lane.NewStore(hgDir).Read(trackID)
	if l.State != models.LaneAbandoned {
		t.Errorf("state after abandon = %q, want abandoned", l.State)
	}
}
