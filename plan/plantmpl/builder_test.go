package plantmpl_test

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/plan/plantmpl"
)

// ---------------------------------------------------------------------------
// BuildFromTopic
// ---------------------------------------------------------------------------

func TestBuildFromTopicRenderValid(t *testing.T) {
	page := plantmpl.BuildFromTopic("plan-test0001", "Test Plan", "A description", "2026-04-04")

	var buf bytes.Buffer
	if err := page.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()
	for _, want := range []string{
		"<!DOCTYPE html>",
		"plan-test0001",
		"Test Plan",
		"A description",
		`data-status="draft"`,
		"btn-finalize",
		"/*PLAN_SECTIONS_JSON*/", // `wipnote plan validate` parses between the markers
	} {
		if !strings.Contains(html, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

// ---------------------------------------------------------------------------
// BuildFromWorkItem
// ---------------------------------------------------------------------------

func TestBuildFromWorkItemWithDesignAndOutline(t *testing.T) {
	page := plantmpl.BuildFromWorkItem("plan-design01", "trk-abc", "Design Test", "desc", "2026-04-04")
	page.Design = &plantmpl.DesignSection{
		Content: template.HTML("<p>Design rationale here</p>"),
	}
	page.Outline = &plantmpl.OutlineSection{
		Content: template.HTML("<p>Outline content here</p>"),
	}

	var buf bytes.Buffer
	if err := page.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()
	if !strings.Contains(html, "Design rationale here") {
		t.Error("output missing design content")
	}
	if !strings.Contains(html, "Outline content here") {
		t.Error("output missing outline content")
	}
}

// ---------------------------------------------------------------------------
// SectionsJSON / SliceCount
// ---------------------------------------------------------------------------

func TestSectionsJSONWithSlices(t *testing.T) {
	page := plantmpl.BuildFromTopic("plan-sliced", "Sliced", "", "2026-04-04")
	page.Slices = []plantmpl.SliceCard{
		{Num: 1}, {Num: 2}, {Num: 3},
	}
	got := page.SectionsJSON()
	want := `["design","slice-1","slice-2","slice-3"]`
	if got != want {
		t.Errorf("SectionsJSON: got %q, want %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// PlanPage.Render — full CRISPI structure
// ---------------------------------------------------------------------------

func TestPlanPageRenderWithAllZones(t *testing.T) {
	page := &plantmpl.PlanPage{
		PlanID:      "plan-full0001",
		FeatureID:   "trk-full",
		Title:       "Full Plan",
		Description: "All zones populated",
		Date:        "2026-04-04",
		Status:      "draft",
		Graph: &plantmpl.DependencyGraph{
			Nodes: []plantmpl.GraphNode{
				{Num: 1, Name: "First", Status: "pending", Files: 3},
			},
		},
		Design:  &plantmpl.DesignSection{Content: "<p>Design</p>"},
		Outline: &plantmpl.OutlineSection{Content: "<p>Outline</p>"},
		Slices: []plantmpl.SliceCard{
			{Num: 1, ID: "feat-s1", Title: "First Slice", Status: "pending"},
		},
		Questions: &plantmpl.QuestionsSection{
			Cards: []plantmpl.DecisionCard{
				{ID: "q1", Text: "Which approach?", Options: []string{"A", "B"}},
			},
		},
		Critique: &plantmpl.CritiqueZone{},
		Progress: &plantmpl.ProgressBar{Approved: 0, Total: 3, Pending: 3},
	}

	var buf bytes.Buffer
	if err := page.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}

	html := buf.String()

	for _, want := range []string{
		`data-node="1"`,
		`data-slice="1"`,
		"Design",
		"Outline",
		"Which approach?",
		"progress-zone",
		"btn-finalize",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

// ---------------------------------------------------------------------------
// Static dependency graph on the assembled page
// ---------------------------------------------------------------------------

// planPageWithGraph renders a plan whose dependency graph has a rank-skipping
// edge (slice 3 depends on slice 1 as well as slice 2).
func planPageWithGraph(t *testing.T) string {
	t.Helper()
	page := &plantmpl.PlanPage{
		PlanID:    "plan-graph001",
		FeatureID: "trk-graph",
		Title:     "Graph Plan",
		Date:      "2026-04-04",
		Status:    "draft",
		Graph: &plantmpl.DependencyGraph{
			Nodes: []plantmpl.GraphNode{
				{Num: 1, Name: "Shared SVG primitives", Status: "approved", Files: 2},
				{Num: 2, Name: "Static dependency graph", Status: "pending", Deps: "1", Files: 6},
				{Num: 3, Name: "Dual-format validator", Status: "pending", Deps: "1,2", Files: 2},
			},
		},
		Slices: []plantmpl.SliceCard{
			{Num: 1, ID: "feat-s1", Title: "Shared SVG primitives", Status: "done"},
			{Num: 2, ID: "feat-s2", Title: "Static dependency graph", Status: "pending"},
			{Num: 3, ID: "feat-s3", Title: "Dual-format validator", Status: "pending"},
		},
	}
	var buf bytes.Buffer
	if err := page.Render(&buf); err != nil {
		t.Fatalf("Render: %v", err)
	}
	return buf.String()
}

// TestPlanPageGraphAnchorsAndData verifies the two contracts other tools
// resolve against survive the rewrite: the #graph-data bridge divs the
// dashboard reads, and the #slice-N anchors plan review and the sidebar nav
// share with the graph nodes.
func TestPlanPageGraphAnchorsAndData(t *testing.T) {
	html := planPageWithGraph(t)

	for _, want := range []string{
		`id="graph-data"`,
		`data-node="1"`, `data-name="Shared SVG primitives"`,
		`data-status="approved"`, `data-deps="1,2"`, `data-files="6"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("output missing graph-data attribute %q", want)
		}
	}

	for n := 1; n <= 3; n++ {
		anchor := fmt.Sprintf(`<a href="#slice-%d">`, n)
		if !strings.Contains(html, anchor) {
			t.Errorf("graph node %d is not linked to its slice card (%s)", n, anchor)
		}
		target := fmt.Sprintf(`id="slice-%d"`, n)
		if !strings.Contains(html, target) {
			t.Errorf("anchor target %s has no matching slice card", target)
		}
	}
}
