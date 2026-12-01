package lane_test

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
)

func TestLaneRecord_RelativePathRoundTrip(t *testing.T) {
	store := filepath.Join(t.TempDir(), ".wipnote")
	s := lane.NewStore(store)
	at := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	want := models.Lane{
		TrackID:   "trk-12345678",
		State:     models.LaneOpen,
		CreatedAt: at,
		UpdatedAt: at,
		Items: []models.LaneItem{{
			ItemID:      "feat-12345678",
			Kind:        "feature",
			Branch:      "feature/feat-12345678",
			Worktree:    ".claude/worktrees/lanes/trk-12345678/feat-12345678",
			BaseRef:     "origin/main",
			BaseSHA:     "0123456789abcdef0123456789abcdef01234567",
			PullRequest: 42,
			AuthorRuns:  []models.AuthorRun{{Harness: "claude", Model: "opus"}, {Harness: "codex"}},
			LandStage:   models.LandStagePR,
			Review:      &models.LaneReview{Reviewer: "codex", SHA: "abc", Verdict: "pass"},
			StartedAt:   at,
		}},
	}
	if err := s.Write(&want); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := s.Read("trk-12345678")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !reflect.DeepEqual(*got, want) {
		t.Errorf("round trip mismatch:\n got  %+v\n want %+v", *got, want)
	}
	if filepath.IsAbs(got.Items[0].Worktree) {
		t.Errorf("worktree %q is absolute", got.Items[0].Worktree)
	}
}

func TestLaneRecord_RejectsHostPath(t *testing.T) {
	store := filepath.Join(t.TempDir(), ".wipnote")
	s := lane.NewStore(store)
	l := models.Lane{TrackID: "trk-abcdef12", State: models.LaneOpen, Items: []models.LaneItem{{
		ItemID: "feat-abcdef12", Branch: "feature/feat-abcdef12",
		Worktree: filepath.Join(t.TempDir(), "wt"),
	}}}
	if err := s.Write(&l); err == nil {
		t.Fatal("want an error writing an absolute worktree path")
	}
	if _, err := os.Stat(s.Path("trk-abcdef12")); !os.IsNotExist(err) {
		t.Errorf("a rejected record reached disk (stat err %v)", err)
	}
}

// TestLaneRecord_OpenStoresNoHostPath opens a real lane and checks the file on
// disk names no part of the host's repo path.
func TestLaneRecord_OpenStoresNoHostPath(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	if _, err := lane.Open(openReq(repo, store, "trk-0a0a0a0a", "feat-0b0b0b0b", "feature"), io.Discard); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(lane.NewStore(store).Path("trk-0a0a0a0a"))
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(repo)
	for _, host := range []string{repo, resolved} {
		if strings.Contains(string(raw), host) {
			t.Errorf("lane record holds host path %q", host)
		}
	}
	if !strings.Contains(string(raw), ".claude/worktrees/lanes/trk-0a0a0a0a/feat-0b0b0b0b") {
		t.Errorf("lane record lacks the repo-relative worktree path:\n%s", raw)
	}
}

func TestLaneStore_FindByItemAndAbandon(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	open(t, openReq(repo, store, "trk-0c0c0c0c", "feat-0d0d0d0d", "feature"))
	s := lane.NewStore(store)

	l, err := s.FindByItem("feat-0d0d0d0d")
	if err != nil || l == nil || l.TrackID != "trk-0c0c0c0c" {
		t.Fatalf("FindByItem = %+v, %v; want lane trk-0c0c0c0c", l, err)
	}
	if err := s.SetState("trk-0c0c0c0c", models.LaneAbandoned); err != nil {
		t.Fatal(err)
	}
	l, _ = s.Read("trk-0c0c0c0c")
	if l.State != models.LaneAbandoned {
		t.Errorf("state = %q, want abandoned", l.State)
	}
}

func TestLaneStore_OpenTrackWithNoItems(t *testing.T) {
	store := filepath.Join(t.TempDir(), ".wipnote")
	s := lane.NewStore(store)
	l, created, err := s.Ensure("trk-0e0e0e0e")
	if err != nil || !created || l.State != models.LaneOpen || len(l.Items) != 0 {
		t.Fatalf("Ensure = %+v, %v, %v; want a new open lane with no items", l, created, err)
	}
	_, created, err = s.Ensure("trk-0e0e0e0e")
	if err != nil || created {
		t.Errorf("second Ensure created=%v err=%v, want reuse", created, err)
	}
}
