package workitem_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/workitem"
)

// ---------------------------------------------------------------------------
// EditBuilder
// ---------------------------------------------------------------------------

func TestEditSetFindings(t *testing.T) {
	p := newTestProject(t)
	spike, _ := p.Spikes.Create("Edit Findings Test")

	err := p.Spikes.Edit(spike.ID).
		SetFindings("Investigation complete: use Redis").
		Save()
	if err != nil {
		t.Fatalf("Edit.SetFindings.Save: %v", err)
	}

	got, _ := p.Spikes.Get(spike.ID)
	if !strings.Contains(got.Content, "Investigation complete: use Redis") {
		t.Errorf("Content: got %q", got.Content)
	}
}

func TestEditAddNote(t *testing.T) {
	p := newTestProject(t)
	feat, _ := p.Features.Create("Edit Note Test",
		workitem.FeatWithContent("<p>Original content</p>"),
	)

	err := p.Features.Edit(feat.ID).
		AddNote("First note").
		AddNote("Second note").
		Save()
	if err != nil {
		t.Fatalf("Edit.AddNote.Save: %v", err)
	}

	got, _ := p.Features.Get(feat.ID)
	if !strings.Contains(got.Content, "First note") {
		t.Errorf("Content missing first note: %q", got.Content)
	}
	if !strings.Contains(got.Content, "Second note") {
		t.Errorf("Content missing second note: %q", got.Content)
	}
	if !strings.Contains(got.Content, "Original content") {
		t.Errorf("Content missing original: %q", got.Content)
	}
}

func TestEditAddNoteAfterContentSettersRegardlessOfChainOrder(t *testing.T) {
	p := newTestProject(t)
	feat, _ := p.Features.Create("Edit Note Order Test")

	err := p.Features.Edit(feat.ID).
		AddNote("Keep this note").
		SetDescription("<p>Replacement body</p>").
		Save()
	if err != nil {
		t.Fatalf("Edit.Save: %v", err)
	}

	got, _ := p.Features.Get(feat.ID)
	if !strings.Contains(got.Content, "Replacement body") {
		t.Errorf("Content missing replacement body: %q", got.Content)
	}
	if !strings.Contains(got.Content, "Keep this note") {
		t.Errorf("Content missing note: %q", got.Content)
	}
}

func TestEditChainMultipleFields(t *testing.T) {
	p := newTestProject(t)
	feat, _ := p.Features.Create("Multi Edit Test")

	err := p.Features.Edit(feat.ID).
		SetStatus("in-progress").
		SetPriority("critical").
		SetAgent("new-agent").
		SetTrack("trk-new").
		AddNote("Started work").
		Save()
	if err != nil {
		t.Fatalf("Edit chain Save: %v", err)
	}

	got, _ := p.Features.Get(feat.ID)
	assertEqual(t, "Status", string(got.Status), "in-progress")
	assertEqual(t, "Priority", string(got.Priority), "critical")
	assertEqual(t, "AgentAssigned", got.AgentAssigned, "new-agent")
	assertEqual(t, "TrackID", got.TrackID, "trk-new")
	if !strings.Contains(got.Content, "Started work") {
		t.Errorf("Content missing note: %q", got.Content)
	}
}

func TestEditDeferredError(t *testing.T) {
	p := newTestProject(t)

	// All chained methods should be no-ops when initial load fails
	err := p.Features.Edit("feat-nonexistent").
		SetStatus("done").
		SetPriority("high").
		AddNote("note").
		SetDescription("desc").
		SetFindings("findings").
		SetAgent("agent").
		SetTrack("trk-x").
		Save()
	if err == nil {
		t.Error("expected error from deferred load failure")
	}
}

// ---------------------------------------------------------------------------
// AddNote (standalone Collection method)
// ---------------------------------------------------------------------------

func TestAddNote(t *testing.T) {
	p := newTestProject(t)
	feat, _ := p.Features.Create("Note Test",
		workitem.FeatWithContent("<p>Initial</p>"),
	)

	if err := p.Features.AddNote(feat.ID, "First observation"); err != nil {
		t.Fatalf("AddNote: %v", err)
	}

	got, _ := p.Features.Get(feat.ID)
	if !strings.Contains(got.Content, "First observation") {
		t.Errorf("Content missing note: %q", got.Content)
	}
	if !strings.Contains(got.Content, "Initial") {
		t.Errorf("Content lost original: %q", got.Content)
	}
	// Note should include agent name
	if !strings.Contains(got.Content, "test-agent") {
		t.Errorf("Note missing agent: %q", got.Content)
	}
}

// ---------------------------------------------------------------------------
// SetFindings (standalone Collection method)
// ---------------------------------------------------------------------------

func TestSetFindingsReplacesContent(t *testing.T) {
	p := newTestProject(t)
	spike, _ := p.Spikes.Create("Findings Test",
		workitem.SpikeWithContent("Old findings"),
	)

	if err := p.Spikes.SetFindings(spike.ID, "New findings replace old"); err != nil {
		t.Fatalf("SetFindings: %v", err)
	}

	got, _ := p.Spikes.Get(spike.ID)
	if !strings.Contains(got.Content, "New findings replace old") {
		t.Errorf("Content missing new findings: %q", got.Content)
	}
	// Old findings should be gone (replaced, not appended)
	if strings.Contains(got.Content, "Old findings") {
		t.Errorf("Content still has old findings: %q", got.Content)
	}
}

// ---------------------------------------------------------------------------
// Claim round-trip with HTML parsing
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Edit round-trip with HTML parsing
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Collection AddEdge / RemoveEdge
// ---------------------------------------------------------------------------

func TestCollectionRemoveEdge(t *testing.T) {
	p := newTestProject(t)
	feat, _ := p.Features.Create("Edge Source")

	// Add two edges, remove one.
	_, _ = p.Features.AddEdge(feat.ID, models.Edge{
		TargetID: "feat-a", Relationship: models.RelBlocks,
	})
	_, _ = p.Features.AddEdge(feat.ID, models.Edge{
		TargetID: "feat-b", Relationship: models.RelBlocks,
	})

	updated, removed, err := p.Features.RemoveEdge(feat.ID, "feat-a", models.RelBlocks)
	if err != nil {
		t.Fatalf("RemoveEdge: %v", err)
	}
	if !removed {
		t.Error("expected removed=true")
	}
	if len(updated.Edges[string(models.RelBlocks)]) != 1 {
		t.Error("expected 1 remaining edge")
	}

	// Verify disk.
	reread, _ := p.Features.Get(feat.ID)
	if len(reread.Edges[string(models.RelBlocks)]) != 1 {
		t.Error("removal not persisted")
	}

	// Remove non-existent.
	_, removed, err = p.Features.RemoveEdge(feat.ID, "feat-zzz", models.RelBlocks)
	if err != nil {
		t.Fatalf("RemoveEdge nonexistent: %v", err)
	}
	if removed {
		t.Error("expected removed=false for non-existent edge")
	}
}

// addCustomHTML writes markup of the user's own into an item file and returns
// the file's new bytes.
func addCustomHTML(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read item file: %v", err)
	}
	custom := strings.Replace(string(raw), "</article>", "<aside>Keep this note</aside>\n</article>", 1)
	if custom == string(raw) {
		t.Fatal("setup: no </article> in item file")
	}
	if err := os.WriteFile(path, []byte(custom), 0o644); err != nil {
		t.Fatalf("write item file: %v", err)
	}
	return custom
}

func TestCollectionRemoveEdge_NoMatchLeavesFileUntouched(t *testing.T) {
	p := newTestProject(t)
	feat, _ := p.Features.Create("Edge Source")
	if _, err := p.Features.AddEdge(feat.ID, models.Edge{
		TargetID: "feat-a", Relationship: models.RelBlocks,
	}); err != nil {
		t.Fatalf("AddEdge: %v", err)
	}
	path := filepath.Join(p.ProjectDir, "features", feat.ID+".html")
	before := addCustomHTML(t, path)

	for name, link := range map[string]struct {
		target string
		rel    models.RelationshipType
	}{
		"missing target":     {"feat-zzz", models.RelBlocks},
		"other relationship": {"feat-a", models.RelRelatesTo},
	} {
		node, removed, err := p.Features.RemoveEdge(feat.ID, link.target, link.rel)
		if err != nil {
			t.Fatalf("%s: RemoveEdge: %v", name, err)
		}
		if removed {
			t.Errorf("%s: expected removed=false", name)
		}
		if node == nil || node.ID != feat.ID {
			t.Errorf("%s: expected the item back, got %+v", name, node)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: read item file: %v", name, err)
		}
		if string(after) != before {
			t.Errorf("%s: item file was rewritten", name)
		}
	}
}

// Update runs its function on the node as stored, under the item's write
// lock, and writes nothing when the function fails.
func TestCollectionUpdate(t *testing.T) {
	p := newTestProject(t)
	feat, _ := p.Features.Create("Update Test")
	if err := p.Features.Edit(feat.ID).SetProperty("k", "stored").Save(); err != nil {
		t.Fatal(err)
	}
	node, err := p.Features.Update(feat.ID, func(n *models.Node) error {
		n.Properties["k"] = n.Properties["k"].(string) + "+updated"
		return nil
	})
	if err != nil || node.Properties["k"] != "stored+updated" {
		t.Fatalf("update: %v %+v", err, node)
	}
	if _, err := p.Features.Update(feat.ID, func(n *models.Node) error {
		n.Properties["k"] = "lost"
		return errUpdate
	}); err != errUpdate {
		t.Fatalf("want the function's error, got %v", err)
	}
	got, _ := p.Features.Get(feat.ID)
	assertEqual(t, "k", got.Properties["k"].(string), "stored+updated")
}

var errUpdate = errors.New("refused")

func TestAddNoteNonexistent(t *testing.T) {
	p := newTestProject(t)
	err := p.Features.AddNote("feat-nonexistent", "note")
	if err == nil {
		t.Error("expected error for nonexistent feature")
	}
}

func TestSetFindingsNonexistent(t *testing.T) {
	p := newTestProject(t)
	err := p.Spikes.SetFindings("spk-nonexistent", "findings")
	if err == nil {
		t.Error("expected error for nonexistent spike")
	}
}
