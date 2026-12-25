package htmlparse_test

import (
	"testing"

	"github.com/shakestzd/wipnote/core/htmlparse"
)

const sampleHTML = `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <title>W2: Go Module Scaffold + Core Models</title>
</head>
<body>
    <article id="feat-5cf17fca"
             data-type="feature"
             data-status="in-progress"
             data-priority="medium"
             data-created="2026-03-26T08:51:02.613892"
             data-updated="2026-03-26T12:53:54.695067+00:00"
             data-agent-assigned="claude-code"
             data-track-id="trk-696ae199">

        <header>
            <h1>W2: Go Module Scaffold + Core Models</h1>
        </header>

        <nav data-graph-edges>
            <section data-edge-type="implemented-in">
                <h3>Implemented-In:</h3>
                <ul>
                    <li><a href="sess-001.html" data-relationship="implemented-in" data-since="2026-03-26T08:51:02.622637">sess-001</a></li>
                    <li><a href="sess-002.html" data-relationship="implemented-in" data-since="2026-03-26T08:53:17.432640">sess-002</a></li>
                </ul>
            </section>
        </nav>
        <section data-steps>
            <h3>Implementation Steps</h3>
            <ol>
                <li data-completed="true" data-step-id="step-feat-5cf17fca-0">&#x2705; Scaffold Go module</li>
                <li data-completed="false" data-step-id="step-feat-5cf17fca-1">&#x23F3; Port core data models</li>
                <li data-completed="false" data-step-id="step-feat-5cf17fca-2" data-depends-on="step-feat-5cf17fca-1">&#x23F3; Port SQLite schema</li>
            </ol>
        </section>
        <section data-content>
            <h3>Description</h3>
            <p>Go module scaffold for wipnote</p>
        </section>
    </article>
</body>
</html>`

func TestParseString(t *testing.T) {
	node, err := htmlparse.ParseString(sampleHTML)
	if err != nil {
		t.Fatalf("ParseString: %v", err)
	}

	assertString(t, "ID", node.ID, "feat-5cf17fca")
	assertString(t, "Type", node.Type, "feature")
	assertString(t, "Status", string(node.Status), "in-progress")
	assertString(t, "Priority", string(node.Priority), "medium")
	assertString(t, "Title", node.Title, "W2: Go Module Scaffold + Core Models")
	assertString(t, "AgentAssigned", node.AgentAssigned, "claude-code")
	assertString(t, "TrackID", node.TrackID, "trk-696ae199")

	// Timestamps
	if node.CreatedAt.IsZero() {
		t.Error("CreatedAt should not be zero")
	}
	if node.UpdatedAt.IsZero() {
		t.Error("UpdatedAt should not be zero")
	}

	// Edges
	edges, ok := node.Edges["implemented-in"]
	if !ok {
		t.Fatal("missing implemented-in edges")
	}
	if len(edges) != 2 {
		t.Fatalf("edge count: got %d, want 2", len(edges))
	}
	assertString(t, "edge[0].TargetID", edges[0].TargetID, "sess-001")
	assertString(t, "edge[1].TargetID", edges[1].TargetID, "sess-002")
	if edges[0].Since.IsZero() {
		t.Error("edge[0].Since should not be zero")
	}

	// Steps
	if len(node.Steps) != 3 {
		t.Fatalf("steps count: got %d, want 3", len(node.Steps))
	}
	if !node.Steps[0].Completed {
		t.Error("step 0 should be completed")
	}
	if node.Steps[1].Completed {
		t.Error("step 1 should not be completed")
	}
	assertString(t, "step[0].StepID", node.Steps[0].StepID, "step-feat-5cf17fca-0")
	if len(node.Steps[2].DependsOn) != 1 || node.Steps[2].DependsOn[0] != "step-feat-5cf17fca-1" {
		t.Errorf("step 2 depends_on: got %v", node.Steps[2].DependsOn)
	}

	// Content
	if node.Content == "" {
		t.Error("Content should not be empty")
	}
}

func TestParseNoArticle(t *testing.T) {
	html := `<html><body><p>no article here</p></body></html>`
	_, err := htmlparse.ParseString(html)
	if err == nil {
		t.Error("expected error for missing article")
	}
}

func assertString(t *testing.T, field, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %q, want %q", field, got, want)
	}
}
