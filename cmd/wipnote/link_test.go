package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/htmlparse"
)

// richCRISPIPlanFixture is a synthetic but representative rich CRISPI plan
// HTML document: it carries the marker attributes that
// core/workitem.isCRISPIPlanFile looks for (data-zone=, class="slice-card",
// data-slice=, data-approval=), plus prose, JS, and CSS that a generic
// WriteNodeHTML re-render would drop. Used to regression-test bug-38c2e0ad:
// `link add`/`link remove` on a plan ID must route through PlanCollection's
// overrides (patchPlanHTML) instead of the generic Collection path, or this
// content is destroyed.
const richCRISPIPlanFixture = `<!DOCTYPE html>
<html>
<head><title>Rich CRISPI Plan</title></head>
<body>
<article id="plan-deadbeef" data-type="plan" data-status="todo" data-priority="medium">
  <header><h1>Rich CRISPI Plan</h1></header>
  <section data-zone="design">
    <h2>Design Discussion</h2>
    <p>This is the design discussion prose that only exists in the rich CRISPI
    rendering and has no equivalent field in the generic node template.</p>
  </section>
  <section data-zone="slices">
    <div class="slice-card" data-slice="slice-1" data-approval="pending">
      <span class="slice-name">First slice</span>
    </div>
    <div class="slice-card" data-slice="slice-2" data-approval="pending">
      <span class="slice-name">Second slice</span>
    </div>
  </section>
  <nav data-graph-edges></nav>
  <script>console.log("crispi interactive plan js");</script>
  <style>.slice-card { color: red; }</style>
</article>
</body>
</html>
`

// richCRISPIPlanMarkers are the fixture's telltale content fragments that a
// destructive generic re-render would drop.
var richCRISPIPlanMarkers = []string{
	`data-zone="design"`,
	`data-zone="slices"`,
	`class="slice-card"`,
	`data-slice="slice-1"`,
	`data-slice="slice-2"`,
	`data-approval="pending"`,
	`First slice`,
	`Second slice`,
	`design discussion prose`,
	`console.log("crispi interactive plan js")`,
	`.slice-card { color: red; }`,
}

func TestLinkErrorMessageNoEdge(t *testing.T) {
	tmpDir := t.TempDir()
	hgDir := filepath.Join(tmpDir, ".wipnote")
	for _, sub := range []string{"features", "bugs", "spikes", "tracks", "plans", "specs"} {
		if err := os.MkdirAll(filepath.Join(hgDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	projectDirFlag = tmpDir
	defer func() { projectDirFlag = "" }()

	trackID := testSetupTrack(t, hgDir)

	// Create two features
	if err := testCreate("feature", "Feature 1", trackID, "medium", false, false); err != nil {
		t.Fatalf("create feature 1: %v", err)
	}
	if err := testCreate("feature", "Feature 2", trackID, "medium", false, false); err != nil {
		t.Fatalf("create feature 2: %v", err)
	}

	// Find the feature IDs
	featFiles, _ := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	feat1Node, _ := htmlparse.ParseFile(featFiles[0])
	feat2Node, _ := htmlparse.ParseFile(featFiles[1])
	fromID := feat1Node.ID
	toID := feat2Node.ID

	// Try to remove a link that doesn't exist
	err := runLinkRemove(fromID, toID, "blocks")
	if err == nil {
		t.Fatal("expected error for non-existent edge, got nil")
	}

	errMsg := err.Error()

	// Check that error message suggests 'link list'
	if !stringContains(errMsg, "link list") {
		t.Errorf("error message should suggest 'link list': %q", errMsg)
	}
	// Also check that it mentions the fromID in the suggestion
	if !stringContains(errMsg, fromID) {
		t.Errorf("error message should mention the fromID (%s): %q", fromID, errMsg)
	}
}

// setupRichPlanProject creates an isolated .wipnote project containing the
// richCRISPIPlanFixture and a target feature to link against. Returns the
// wipnote dir, the plan's path, the plan ID, and the target feature ID.
func setupRichPlanProject(t *testing.T) (hgDir, planPath, planID, toID string) {
	t.Helper()
	tmpDir := t.TempDir()
	hgDir = filepath.Join(tmpDir, ".wipnote")
	for _, sub := range []string{"features", "bugs", "spikes", "tracks", "plans", "specs"} {
		if err := os.MkdirAll(filepath.Join(hgDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	planID = "plan-deadbeef"
	planPath = filepath.Join(hgDir, "plans", planID+".html")
	if err := os.WriteFile(planPath, []byte(richCRISPIPlanFixture), 0o644); err != nil {
		t.Fatal(err)
	}

	projectDirFlag = tmpDir
	t.Cleanup(func() { projectDirFlag = "" })

	trackID := testSetupTrack(t, hgDir)
	if err := testCreate("feature", "Target Feature", trackID, "medium", false, false); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	featFiles, err := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	if err != nil || len(featFiles) == 0 {
		t.Fatalf("find target feature: %v", err)
	}
	featNode, err := htmlparse.ParseFile(featFiles[0])
	if err != nil {
		t.Fatalf("parse target feature: %v", err)
	}
	return hgDir, planPath, planID, featNode.ID
}

func assertRichPlanContentIntact(t *testing.T, planPath string) string {
	t.Helper()
	updated, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatalf("read plan after link op: %v", err)
	}
	content := string(updated)
	for _, marker := range richCRISPIPlanMarkers {
		if !strings.Contains(content, marker) {
			t.Errorf("plan content clobbered: marker %q missing after link op (before=%d bytes, after=%d bytes)",
				marker, len(richCRISPIPlanFixture), len(content))
		}
	}
	return content
}

// TestLinkAddPreservesRichPlanContent is a regression test for bug-38c2e0ad:
// resolveCollection used to return the embedded base *workitem.Collection for
// plan-prefixed IDs, so `link add` on a plan bypassed PlanCollection's
// CRISPI-preserving AddEdge override and silently destroyed the plan's
// rendered content (slice cards, design discussion, embedded JS/CSS) via the
// generic WriteNodeHTML re-render path. Confirmed against a real 207KB rich
// plan file, which collapsed to under 3KB before the fix.
func TestLinkAddPreservesRichPlanContent(t *testing.T) {
	_, planPath, planID, toID := setupRichPlanProject(t)

	if err := runLinkAdd(planID, toID, "relates_to"); err != nil {
		t.Fatalf("runLinkAdd: %v", err)
	}

	assertRichPlanContentIntact(t, planPath)

	node, err := htmlparse.ParseFile(planPath)
	if err != nil {
		t.Fatalf("parse patched plan: %v", err)
	}
	found := false
	for _, e := range node.Edges["relates_to"] {
		if e.TargetID == toID {
			found = true
		}
	}
	if !found {
		t.Errorf("expected relates_to edge to %s not found after link add; edges=%v", toID, node.Edges)
	}
}

// TestLinkRemovePreservesRichPlanContent mirrors
// TestLinkAddPreservesRichPlanContent for `link remove`: PlanCollection had
// no RemoveEdge override at all (only AddEdge/Start/Complete/Get were
// overridden), so even after fixing resolveCollection, `link remove` on a
// plan would still fall through to the generic, destructive Collection.RemoveEdge.
func TestLinkRemovePreservesRichPlanContent(t *testing.T) {
	_, planPath, planID, toID := setupRichPlanProject(t)

	if err := runLinkAdd(planID, toID, "relates_to"); err != nil {
		t.Fatalf("runLinkAdd: %v", err)
	}
	if err := runLinkRemove(planID, toID, "relates_to"); err != nil {
		t.Fatalf("runLinkRemove: %v", err)
	}

	content := assertRichPlanContentIntact(t, planPath)
	if strings.Contains(content, `data-relationship="relates_to"`) {
		t.Errorf("expected relates_to edge to be removed from plan HTML, but it is still present")
	}

	node, err := htmlparse.ParseFile(planPath)
	if err != nil {
		t.Fatalf("parse patched plan: %v", err)
	}
	for _, e := range node.Edges["relates_to"] {
		if e.TargetID == toID {
			t.Errorf("expected relates_to edge to %s to be removed, but it is still present", toID)
		}
	}
}

// setupLinkedFeatures creates a source feature with relates_to links to two
// other features. It returns the wipnote dir and the three IDs.
func setupLinkedFeatures(t *testing.T) (hgDir, fromID, goneID, keptID string) {
	t.Helper()
	tmpDir := t.TempDir()
	hgDir = filepath.Join(tmpDir, ".wipnote")
	for _, sub := range []string{"features", "bugs", "spikes", "tracks", "plans", "specs"} {
		if err := os.MkdirAll(filepath.Join(hgDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	projectDirFlag = tmpDir
	t.Cleanup(func() { projectDirFlag = "" })

	trackID := testSetupTrack(t, hgDir)
	for _, title := range []string{"Source", "Deleted Target", "Kept Target"} {
		if err := testCreate("feature", title, trackID, "medium", false, false); err != nil {
			t.Fatalf("create feature %q: %v", title, err)
		}
	}
	featFiles, err := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	if err != nil || len(featFiles) != 3 {
		t.Fatalf("find features: got %d, err %v", len(featFiles), err)
	}
	var ids []string
	for _, f := range featFiles {
		ids = append(ids, strings.TrimSuffix(filepath.Base(f), ".html"))
	}
	fromID, goneID, keptID = ids[0], ids[1], ids[2]

	for _, to := range []string{goneID, keptID} {
		if err := runLinkAdd(fromID, to, "relates_to"); err != nil {
			t.Fatalf("runLinkAdd %s: %v", to, err)
		}
	}
	return hgDir, fromID, goneID, keptID
}

func fileHasEdge(t *testing.T, path, rel, targetID string) bool {
	t.Helper()
	node, err := htmlparse.ParseFile(path)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	for r, edges := range node.Edges {
		for _, e := range edges {
			if string(r) == rel && e.TargetID == targetID {
				return true
			}
		}
	}
	return false
}

func TestLinkRemoveDeletedTarget(t *testing.T) {
	hgDir, fromID, goneID, keptID := setupLinkedFeatures(t)
	fromPath := filepath.Join(hgDir, "features", fromID+".html")
	if err := os.Remove(filepath.Join(hgDir, "features", goneID+".html")); err != nil {
		t.Fatal(err)
	}

	if err := runLinkRemove(fromID, goneID, "relates_to"); err != nil {
		t.Fatalf("runLinkRemove: %v", err)
	}

	if fileHasEdge(t, fromPath, "relates_to", goneID) {
		t.Errorf("link to deleted %s is still present", goneID)
	}
	if !fileHasEdge(t, fromPath, "relates_to", keptID) {
		t.Errorf("link to %s was lost", keptID)
	}
}

func TestLinkRemoveDeletedTargetFromPlan(t *testing.T) {
	hgDir, planPath, planID, toID := setupRichPlanProject(t)
	if err := runLinkAdd(planID, toID, "relates_to"); err != nil {
		t.Fatalf("runLinkAdd: %v", err)
	}
	if err := os.Remove(filepath.Join(hgDir, "features", toID+".html")); err != nil {
		t.Fatal(err)
	}

	if err := runLinkRemove(planID, toID, "relates_to"); err != nil {
		t.Fatalf("runLinkRemove: %v", err)
	}

	assertRichPlanContentIntact(t, planPath)
	if fileHasEdge(t, planPath, "relates_to", toID) {
		t.Errorf("link to deleted %s is still present", toID)
	}
}

func TestLinkRemoveDeletedTargetWrongRel(t *testing.T) {
	hgDir, fromID, goneID, _ := setupLinkedFeatures(t)
	fromPath := filepath.Join(hgDir, "features", fromID+".html")
	if err := os.Remove(filepath.Join(hgDir, "features", goneID+".html")); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(fromPath)
	if err != nil {
		t.Fatal(err)
	}

	err = runLinkRemove(fromID, goneID, "blocks")
	if err == nil || !strings.Contains(err.Error(), "no blocks edge") {
		t.Fatalf("expected 'no blocks edge' error, got %v", err)
	}

	after, err := os.ReadFile(fromPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("source changed after a failed remove")
	}
}

func TestLinkRemovePartialIDOfLiveTarget(t *testing.T) {
	hgDir, fromID, _, keptID := setupLinkedFeatures(t)
	fromPath := filepath.Join(hgDir, "features", fromID+".html")

	if err := runLinkRemove(fromID, keptID[:len(keptID)-1], "relates_to"); err != nil {
		t.Fatalf("runLinkRemove: %v", err)
	}
	if fileHasEdge(t, fromPath, "relates_to", keptID) {
		t.Errorf("link to %s is still present", keptID)
	}
}
