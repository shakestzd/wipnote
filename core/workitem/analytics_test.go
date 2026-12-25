package workitem_test

import (
	"testing"

	"github.com/shakestzd/wipnote/core/workitem"
)

// ---------------------------------------------------------------------------
// FindBottlenecks
// ---------------------------------------------------------------------------

func TestFindBottlenecks_StaleItem(t *testing.T) {
	p := newTestProject(t)

	// Create and start a feature so it becomes in-progress.
	feat, err := p.Features.Create("Stale Feature")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := p.Features.Start(feat.ID); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Manually backdating is not exposed via the public API, so we test
	// that recently-updated items are NOT bottlenecks (the stale threshold
	// is 72 h; a freshly started item has UpdatedAt = now).
	bottlenecks, err := workitem.FindBottlenecks(p.ProjectDir)
	if err != nil {
		t.Fatalf("FindBottlenecks: %v", err)
	}

	// Fresh item should not be stale.
	for _, b := range bottlenecks {
		if b.ItemID == feat.ID {
			t.Errorf("fresh in-progress item %s incorrectly flagged as bottleneck: %s", feat.ID, b.Reason)
		}
	}
}

func TestFindBottlenecks_OverloadedTrack(t *testing.T) {
	p := newTestProject(t)
	trackID := "trk-overload"

	// Create 3 features on the same track and start them all.
	for i := range [3]int{} {
		_ = i
		f, err := p.Features.Create("Track Feature", workitem.FeatWithTrack(trackID))
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if _, err := p.Features.Start(f.ID); err != nil {
			t.Fatalf("Start: %v", err)
		}
	}

	bottlenecks, err := workitem.FindBottlenecks(p.ProjectDir)
	if err != nil {
		t.Fatalf("FindBottlenecks: %v", err)
	}

	found := false
	for _, b := range bottlenecks {
		if b.ItemID == trackID && b.Type == "track" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected overloaded track bottleneck for %s, got: %+v", trackID, bottlenecks)
	}
}

// ---------------------------------------------------------------------------
// RecommendNextWork
// ---------------------------------------------------------------------------

func TestRecommendNextWork_UpToFive(t *testing.T) {
	p := newTestProject(t)

	// Create 7 todo features.
	for i := range [7]int{} {
		_ = i
		_, err := p.Features.Create("Rec Feature")
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	recs, err := workitem.RecommendNextWork(p.ProjectDir)
	if err != nil {
		t.Fatalf("RecommendNextWork: %v", err)
	}
	if len(recs) > 5 {
		t.Errorf("expected at most 5 recommendations, got %d", len(recs))
	}
}

func TestRecommendNextWork_SkipsDoneAndInProgress(t *testing.T) {
	p := newTestProject(t)

	f1, _ := p.Features.Create("Done Feature")
	_, _ = p.Features.Start(f1.ID)
	_, _ = p.Features.Complete(f1.ID)

	f2, _ := p.Features.Create("Active Feature")
	_, _ = p.Features.Start(f2.ID)

	_, _ = p.Features.Create("Todo Feature")

	recs, err := workitem.RecommendNextWork(p.ProjectDir)
	if err != nil {
		t.Fatalf("RecommendNextWork: %v", err)
	}

	for _, r := range recs {
		if r.ItemID == f1.ID || r.ItemID == f2.ID {
			t.Errorf("recommendation included non-todo item %s", r.ItemID)
		}
	}
	if len(recs) != 1 {
		t.Errorf("expected 1 recommendation, got %d", len(recs))
	}
}

func TestRecommendNextWork_HighPriorityFirst(t *testing.T) {
	p := newTestProject(t)

	_, _ = p.Features.Create("Low Prio", workitem.FeatWithPriority("low"))
	_, _ = p.Features.Create("High Prio", workitem.FeatWithPriority("high"))

	recs, err := workitem.RecommendNextWork(p.ProjectDir)
	if err != nil {
		t.Fatalf("RecommendNextWork: %v", err)
	}
	if len(recs) < 2 {
		t.Fatalf("expected at least 2 recommendations, got %d", len(recs))
	}
	if recs[0].Priority != "high" {
		t.Errorf("first recommendation should be high priority, got %q", recs[0].Priority)
	}
}

// ---------------------------------------------------------------------------
// GetParallelWork
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// velocityBuckets (package-internal helper tested via exported behaviour)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Bottleneck — duration ordering
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Recommendation fields
// ---------------------------------------------------------------------------
