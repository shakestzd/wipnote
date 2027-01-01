package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/plan/planyaml"
)

// seedDependentSlices returns a store whose plan has slice 1 promoted to a
// feature and slice 2 approved and depending on slice 1.
func seedDependentSlices(t *testing.T) (dir, planID, depFeatureID string) {
	t.Helper()
	dir, planID = seedPromoteFixture(t, "**Decisions:** none.")
	planPath := filepath.Join(dir, "plans", planID+".yaml")
	plan, err := planyaml.Load(planPath)
	if err != nil {
		t.Fatalf("load plan: %v", err)
	}
	plan.Slices = append(plan.Slices, planyaml.PlanSlice{
		ID: workitem.GenerateID("slice", "s2"), Num: 2, Title: "Slice Two",
		What: "do", Why: "because", Deps: []int{1}, ApprovalStatus: "approved",
		DecisionsNotes: "**Decisions:** none.",
	})
	if err := planyaml.Save(planPath, plan); err != nil {
		t.Fatalf("save plan: %v", err)
	}
	depFeatureID, err = promoteSliceFromYAML(dir, planID, 1, false, false)
	if err != nil {
		t.Fatalf("promote slice 1: %v", err)
	}
	return dir, planID, depFeatureID
}

func completeFeature(t *testing.T, dir, id string) {
	t.Helper()
	p, err := workitem.Open(dir, "test-agent")
	if err != nil {
		t.Fatalf("workitem.Open: %v", err)
	}
	defer p.Close()
	if _, err := p.Features.Complete(id); err != nil {
		t.Fatalf("complete %s: %v", id, err)
	}
}

// Completing a slice's feature leaves the stored slice status at "promoted";
// the dependency check must still see the slice as done.
func TestPromoteSlice_DepFeatureCompleted_Promotes(t *testing.T) {
	dir, planID, dep := seedDependentSlices(t)
	completeFeature(t, dir, dep)

	featID, err := promoteSliceFromYAML(dir, planID, 2, false, false)
	if err != nil {
		t.Fatalf("promote slice 2 after slice 1's feature completed: %v", err)
	}
	if !strings.HasPrefix(featID, "feat-") || featID == dep {
		t.Errorf("featID = %q, want a new feature", featID)
	}
}

func TestPromoteSlice_DepFeatureOpen_Refuses(t *testing.T) {
	dir, planID, _ := seedDependentSlices(t)

	_, err := promoteSliceFromYAML(dir, planID, 2, false, false)
	if err == nil {
		t.Fatal("expected refusal while slice 1's feature is open")
	}
	if want := `slice-1 (status="promoted")`; !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want it to name %s", err, want)
	}
}

// plan next must offer exactly what promote-slice accepts.
func TestDepsFinished_FollowsFeatureStatus(t *testing.T) {
	dir, planID, dep := seedDependentSlices(t)
	ready := func() bool {
		plan, err := planyaml.Load(filepath.Join(dir, "plans", planID+".yaml"))
		if err != nil {
			t.Fatalf("load plan: %v", err)
		}
		return depsFinished(plan, plan.Slices[1], sliceDoneIn(dir))
	}
	if ready() {
		t.Error("slice 2 is ready while slice 1's feature is open")
	}
	completeFeature(t, dir, dep)
	if !ready() {
		t.Error("slice 2 is not ready after slice 1's feature completed")
	}
}
