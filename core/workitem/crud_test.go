package workitem_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/workitem"
)

// ---------------------------------------------------------------------------
// Feature CRUD
// ---------------------------------------------------------------------------

func TestFeatureCreateEmptyTitle(t *testing.T) {
	p := newTestProject(t)
	_, err := p.Features.Create("")
	if err == nil {
		t.Error("expected error for empty title")
	}
}

func TestFeatureList(t *testing.T) {
	p := newTestProject(t)

	_, _ = p.Features.Create("Feat A", workitem.FeatWithPriority("high"))
	_, _ = p.Features.Create("Feat B", workitem.FeatWithPriority("low"))
	_, _ = p.Features.Create("Feat C", workitem.FeatWithPriority("high"))

	// List all
	all, err := p.Features.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("List all: got %d, want 3", len(all))
	}

}

func TestFeatureDelete(t *testing.T) {
	p := newTestProject(t)

	feat, _ := p.Features.Create("Delete Me")
	if err := p.Features.Delete(feat.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err := p.Features.Get(feat.ID)
	if err == nil {
		t.Error("expected error after delete")
	}
}

// ---------------------------------------------------------------------------
// Feature Lifecycle
// ---------------------------------------------------------------------------

func TestFeatureStartComplete(t *testing.T) {
	p := newTestProject(t)

	feat, _ := p.Features.Create("Lifecycle Test",
		workitem.FeatWithSteps("Step 1", "Step 2"),
	)

	// Start
	started, err := p.Features.Start(feat.ID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if string(started.Status) != "in-progress" {
		t.Errorf("after Start: status = %q", started.Status)
	}

	// Complete
	done, err := p.Features.Complete(feat.ID)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if string(done.Status) != "done" {
		t.Errorf("after Complete: status = %q", done.Status)
	}
	for i, step := range done.Steps {
		if !step.Completed {
			t.Errorf("step %d not completed after Complete", i)
		}
	}
}

// ---------------------------------------------------------------------------
// Round-trip: create -> write HTML -> parse -> verify
// ---------------------------------------------------------------------------

func TestFeatureRoundTrip(t *testing.T) {
	p := newTestProject(t)

	feat, err := p.Features.Create("Round Trip Feature",
		workitem.FeatWithPriority("critical"),
		workitem.FeatWithTrack("trk-roundtrip"),
		workitem.FeatWithSteps("Alpha", "Beta"),
		workitem.FeatWithContent("<p>Round trip test</p>"),
	)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Re-parse the HTML file with the internal parser
	path := filepath.Join(p.FeaturesDir(), feat.ID+".html")
	parsed, err := htmlparse.ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	assertEqual(t, "ID", parsed.ID, feat.ID)
	assertEqual(t, "Title", parsed.Title, "Round Trip Feature")
	assertEqual(t, "Type", parsed.Type, "feature")
	assertEqual(t, "Status", string(parsed.Status), "todo")
	assertEqual(t, "Priority", string(parsed.Priority), "critical")
	assertEqual(t, "TrackID", parsed.TrackID, "trk-roundtrip")
	assertEqual(t, "AgentAssigned", parsed.AgentAssigned, "test-agent")

	if len(parsed.Steps) != 2 {
		t.Fatalf("Steps count: got %d, want 2", len(parsed.Steps))
	}
	assertEqual(t, "Step[0]", parsed.Steps[0].Description, "Alpha")
	assertEqual(t, "Step[1]", parsed.Steps[1].Description, "Beta")

	if !strings.Contains(parsed.Content, "Round trip test") {
		t.Errorf("Content missing expected text: %q", parsed.Content)
	}
}

// ---------------------------------------------------------------------------
// Bug CRUD
// ---------------------------------------------------------------------------

func TestBugRoundTrip(t *testing.T) {
	p := newTestProject(t)
	bug, _ := p.Bugs.Create("Bug RT", workitem.BugWithPriority("high"))

	parsed, err := htmlparse.ParseFile(filepath.Join(p.BugsDir(), bug.ID+".html"))
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	assertEqual(t, "Type", parsed.Type, "bug")
	assertEqual(t, "Priority", string(parsed.Priority), "high")
}

// ---------------------------------------------------------------------------
// Spike CRUD
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Track CRUD
// ---------------------------------------------------------------------------

func TestTrackCreate(t *testing.T) {
	p := newTestProject(t)

	track, err := p.Tracks.Create("Go SDK Port",
		workitem.TrackWithPriority("high"),
		workitem.TrackWithPlanPhases("Phase 1: Models", "Phase 2: Collections"),
	)
	if err != nil {
		t.Fatalf("Create track: %v", err)
	}
	if !strings.HasPrefix(track.ID, "trk-") {
		t.Errorf("ID prefix: got %q, want trk-*", track.ID)
	}
	if len(track.Steps) != 2 {
		t.Errorf("Steps: got %d, want 2", len(track.Steps))
	}
}

func TestTrackRoundTrip(t *testing.T) {
	p := newTestProject(t)
	track, _ := p.Tracks.Create("Track RT", workitem.TrackWithPriority("medium"))

	parsed, err := htmlparse.ParseFile(filepath.Join(p.ProjectDir, "tracks", track.ID+".html"))
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	assertEqual(t, "Type", parsed.Type, "track")
	assertEqual(t, "Title", parsed.Title, "Track RT")
}
