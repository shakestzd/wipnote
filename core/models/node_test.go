package models_test

import (
	"testing"

	"github.com/shakestzd/wipnote/core/models"
)

func TestNodeValidation(t *testing.T) {
	tests := []struct {
		name    string
		node    models.Node
		wantErr bool
	}{
		{"valid", models.Node{ID: "f-1", Title: "ok"}, false},
		{"empty ID", models.Node{ID: "", Title: "ok"}, true},
		{"empty title", models.Node{ID: "f-1", Title: ""}, true},
		{"spike subtype on non-spike", models.Node{ID: "f-1", Title: "ok", Type: "feature", SpikeSubtype: "technical"}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.node.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestCompletionPercentage(t *testing.T) {
	n := &models.Node{ID: "f-1", Title: "t"}
	if got := n.CompletionPercentage(); got != 0 {
		t.Errorf("no steps, todo: got %d, want 0", got)
	}

	n.Status = models.StatusDone
	if got := n.CompletionPercentage(); got != 100 {
		t.Errorf("no steps, done: got %d, want 100", got)
	}

	n.Status = models.StatusInProgress
	n.Steps = []models.Step{
		{Description: "a", Completed: true},
		{Description: "b", Completed: false},
		{Description: "c", Completed: true},
		{Description: "d", Completed: false},
	}
	if got := n.CompletionPercentage(); got != 50 {
		t.Errorf("2/4 steps: got %d, want 50", got)
	}
}

func TestNextStep(t *testing.T) {
	n := &models.Node{
		ID:    "f-1",
		Title: "t",
		Steps: []models.Step{
			{StepID: "s1", Description: "first", Completed: true},
			{StepID: "s2", Description: "second", Completed: false, DependsOn: []string{"s1"}},
			{StepID: "s3", Description: "third", Completed: false, DependsOn: []string{"s2"}},
		},
	}

	next := n.NextStep()
	if next == nil || next.StepID != "s2" {
		t.Errorf("NextStep: got %v, want s2", next)
	}
}

func TestRemoveEdge(t *testing.T) {
	n := &models.Node{ID: "f-1", Title: "t"}
	n.AddEdge(models.Edge{TargetID: "feat-2", Relationship: models.RelBlocks})
	n.AddEdge(models.Edge{TargetID: "feat-3", Relationship: models.RelBlocks})
	n.AddEdge(models.Edge{TargetID: "feat-4", Relationship: models.RelRelatesTo})

	// Remove one edge from a group of two.
	removed := n.RemoveEdge("feat-2", models.RelBlocks)
	if !removed {
		t.Fatal("RemoveEdge should return true for existing edge")
	}
	if edges := n.Edges[string(models.RelBlocks)]; len(edges) != 1 {
		t.Fatalf("expected 1 blocks edge after removal, got %d", len(edges))
	}
	if n.Edges[string(models.RelBlocks)][0].TargetID != "feat-3" {
		t.Error("wrong edge remained after removal")
	}

	// relates_to should be untouched.
	if edges := n.Edges[string(models.RelRelatesTo)]; len(edges) != 1 {
		t.Fatalf("relates_to edges should be untouched, got %d", len(edges))
	}

	// Remove last edge in a relationship group — key should be cleaned up.
	removed = n.RemoveEdge("feat-3", models.RelBlocks)
	if !removed {
		t.Fatal("RemoveEdge should return true for existing edge")
	}
	if _, exists := n.Edges[string(models.RelBlocks)]; exists {
		t.Error("empty edge group should be removed from map")
	}

	// Remove non-existent edge.
	removed = n.RemoveEdge("feat-999", models.RelBlocks)
	if removed {
		t.Error("RemoveEdge should return false for non-existent edge")
	}

	// Remove from nil edges map.
	n2 := &models.Node{ID: "f-2", Title: "t2"}
	removed = n2.RemoveEdge("feat-1", models.RelBlocks)
	if removed {
		t.Error("RemoveEdge on nil edges should return false")
	}
}
