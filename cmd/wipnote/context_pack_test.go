//go:build sqlitelegacy

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/db/dbtest"
	"github.com/shakestzd/wipnote/core/htmlparse"
	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/workitem"
	"github.com/shakestzd/wipnote/internal/blame"
	"github.com/shakestzd/wipnote/plan/planyaml"
)

// setupContextPackEnv creates a minimal .wipnote directory tree and opens a
// Project. Returns the temp root dir, hgDir, and the open project.
func setupContextPackEnv(t *testing.T) (tmpDir, hgDir string, proj *workitem.Project) {
	t.Helper()
	tmpDir = t.TempDir()
	hgDir = filepath.Join(tmpDir, ".wipnote")
	for _, sub := range []string{"features", "bugs", "spikes", "tracks", "plans", "specs"} {
		if err := os.MkdirAll(filepath.Join(hgDir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	projectDirFlag = tmpDir
	t.Cleanup(func() { projectDirFlag = "" })

	p, err := workitem.Open(hgDir, "wipnote-cli")
	if err != nil {
		t.Fatalf("workitem.Open: %v", err)
	}
	t.Cleanup(func() { p.DB.Close() })
	return tmpDir, hgDir, p
}

// seedCommit inserts a fake git commit row into the SQLite DB for a feature.
func seedCommit(t *testing.T, proj *workitem.Project, hash, featID, msg string, ts time.Time) {
	t.Helper()
	c := &models.GitCommit{
		CommitHash: hash,
		SessionID:  "sess-test",
		FeatureID:  featID,
		Message:    msg,
		Timestamp:  ts,
	}
	if err := dbtest.InsertGitCommit(proj.DB, c); err != nil {
		t.Fatalf("InsertGitCommit %s: %v", hash, err)
	}
}

// seedPlanWithQuestion creates a plan YAML with one unanswered question.
func seedPlanWithQuestion(t *testing.T, hgDir, trackID, planID, question string) {
	t.Helper()
	py := planyaml.NewPlan(planID, "Test Plan", "desc")
	py.Meta.TrackID = trackID
	py.Questions = []planyaml.PlanQuestion{
		{ID: "q1", Text: question, Answer: nil},
	}
	yamlPath := filepath.Join(hgDir, "plans", planID+".yaml")
	if err := planyaml.Save(yamlPath, py); err != nil {
		t.Fatalf("save plan yaml: %v", err)
	}

	// Also create a minimal HTML node so Collection.List sees it.
	// We write a bare-minimum HTML file using the htmlparse format.
	htmlPath := filepath.Join(hgDir, "plans", planID+".html")
	content := `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<meta name="id" content="` + planID + `">
<meta name="type" content="plan">
<meta name="status" content="draft">
<meta name="priority" content="medium">
<meta name="track_id" content="` + trackID + `">
<title>Test Plan</title>
</head>
<body></body>
</html>`
	if err := os.WriteFile(htmlPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write plan html: %v", err)
	}
}

// assertSections asserts that the output contains all section headers in the
// expected order and each with at least one expected substring.
func assertSections(t *testing.T, out string, checks []struct{ header, contains string }) {
	t.Helper()
	lastIdx := -1
	for _, c := range checks {
		idx := strings.Index(out, c.header)
		if idx == -1 {
			t.Errorf("section header %q not found in output", c.header)
			continue
		}
		if idx <= lastIdx {
			t.Errorf("section %q appears before previous section (order violation)", c.header)
		}
		lastIdx = idx
		if c.contains != "" && !strings.Contains(out, c.contains) {
			t.Errorf("expected %q in output near section %q, not found.\nFull output:\n%s", c.contains, c.header, out)
		}
	}
}

// TestContextPack_HappyPath verifies all 7 sections appear with expected content.
func TestContextPack_HappyPath(t *testing.T) {
	_, hgDir, proj := setupContextPackEnv(t)

	// Create track.
	if err := testCreate("track", "Happy Track", "", "medium", false, false); err != nil {
		t.Fatalf("create track: %v", err)
	}
	trackFiles, _ := filepath.Glob(filepath.Join(hgDir, "tracks", "trk-*.html"))
	trackNode, _ := htmlparse.ParseFile(trackFiles[0])
	trackID := trackNode.ID

	// Create feature.
	if err := testCreate("feature", "Happy Feature", trackID, "high", false, false); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	featFiles, _ := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	featNode, _ := htmlparse.ParseFile(featFiles[0])
	featID := featNode.ID

	// Seed a commit.
	seedCommit(t, proj, "abc12345def67890", featID, "feat: implement context-pack", time.Now().UTC())

	// Seed a plan with an unanswered question.
	seedPlanWithQuestion(t, hgDir, trackID, "pln-aabbccdd", "What's the rollout strategy?")

	out := renderContextPack(
		featNode,
		"feat/my-branch",
		2, 0,
		nil, // trackArea is nil because we skip WalkAreas in unit tests
		[]models.GitCommit{{
			CommitHash: "abc12345def67890",
			FeatureID:  featID,
			Message:    "feat: implement context-pack",
			Timestamp:  time.Now().UTC(),
		}},
		[]unansweredQuestion{
			{Source: "plan pln-aabbccdd", Text: "What's the rollout strategy?"},
		},
	)

	checks := []struct{ header, contains string }{
		{"## 1. Claim Command", "wipnote feature start " + featID},
		{"## 2. Branch-Sync State", "feat/my-branch"},
		{"## 3. Work Item Description", "Happy Feature"},
		{"## 4. Code-Surface Helpers", ""},
		{"## 5. File Paths with Package Qualifiers", ""},
		{"## 6. Recent Same-Track Commits", "abc12345"},
		{"## 7. Open Plan-Slice Questions", "rollout strategy"},
	}
	assertSections(t, out, checks)
}

// TestContextPack_NoTrack verifies that sections 4/5/6/7 emit "(no track attribution)".
func TestContextPack_NoTrack(t *testing.T) {
	_, hgDir, _ := setupContextPackEnv(t)

	if err := runWiCreate("feature", "Untracked Feature", &wiCreateOpts{
		priority:         "medium",
		standaloneReason: "test",
	}); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	featFiles, _ := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	featNode, _ := htmlparse.ParseFile(featFiles[0])

	out := renderContextPack(featNode, "main", 0, 0, nil, nil, nil)

	for _, section := range []string{
		"## 4. Code-Surface Helpers",
		"## 5. File Paths with Package Qualifiers",
		"## 6. Recent Same-Track Commits",
		"## 7. Open Plan-Slice Questions",
	} {
		idx := strings.Index(out, section)
		if idx == -1 {
			t.Errorf("section %q missing from output", section)
			continue
		}
		// Find the snippet after the section header up to the next section.
		end := idx + 200
		if end > len(out) {
			end = len(out)
		}
		snippet := out[idx:end]
		if !strings.Contains(snippet, "(no track attribution)") {
			t.Errorf("section %q: expected '(no track attribution)', got:\n%s", section, snippet)
		}
	}
}

// TestContextPack_GoPackageQualifier validates the package inference logic.
// Non-Go files return "" so callers can render "—" in table columns.
func TestContextPack_GoPackageQualifier(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"internal/foo/bar.go", "package foo"},
		{"cmd/wipnote/main.go", "package wipnote"},
		{"internal/db/schema.go", "package db"},
		{"README.md", ""},
		{"Makefile", ""},
		{".devcontainer/Dockerfile", ""},
		{"plugin/hooks/hooks.json", ""},
		{"scripts/deploy.sh", ""},
		{"top.go", "package main"},
	}
	for _, tc := range cases {
		got := goPackageQualifier(tc.path)
		if got != tc.want {
			t.Errorf("goPackageQualifier(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// TestContextPack_EdgeAttributedFeature verifies that a feature attached to a
// track only by a part_of edge still counts as the track's (bug-680d0ee4).
func TestContextPack_EdgeAttributedFeature(t *testing.T) {
	n := &models.Node{ID: "feat-edgetest", Edges: map[string][]models.Edge{
		"part_of": {{TargetID: "trk-edgetest"}},
	}}
	if !hasEdgeTo(n, "part_of", "trk-edgetest") || hasEdgeTo(n, "part_of", "trk-other") {
		t.Error("hasEdgeTo should match only the linked track")
	}
}

// TestContextPack_FileCap verifies §5 is capped at contextPackFileLimit rows and
// emits a footer when truncated (bug-792a8319 symptom A).
func TestContextPack_FileCap(t *testing.T) {
	_, hgDir, _ := setupContextPackEnv(t)

	if err := testCreate("track", "Big Track", "", "medium", false, false); err != nil {
		t.Fatalf("create track: %v", err)
	}
	trackFiles, _ := filepath.Glob(filepath.Join(hgDir, "tracks", "trk-*.html"))
	trackNode, _ := htmlparse.ParseFile(trackFiles[0])

	if err := testCreate("feature", "Big Feature", trackNode.ID, "medium", false, false); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	featFiles, _ := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	featNode, _ := htmlparse.ParseFile(featFiles[0])
	featNode.TrackID = trackNode.ID

	// Build a fake TrackArea with 30 files.
	files := make([]blame.FileEntry, 30)
	for i := range files {
		files[i] = blame.FileEntry{
			Path:     fmt.Sprintf("internal/pkg%d/file.go", i),
			Features: 1,
			Touches:  i + 1,
		}
	}
	trackArea := &blame.TrackArea{
		TrackID:    trackNode.ID,
		TrackTitle: "Big Track",
		Files:      files,
	}

	out := renderContextPack(featNode, "main", 0, 0, trackArea, nil, nil)

	// Count table rows in §5.
	lines := strings.Split(out, "\n")
	tableRows := 0
	inSection5 := false
	for _, line := range lines {
		if strings.HasPrefix(line, "## 5.") {
			inSection5 = true
			continue
		}
		if strings.HasPrefix(line, "## ") && inSection5 {
			break
		}
		if inSection5 && strings.HasPrefix(line, "| internal/") {
			tableRows++
		}
	}
	if tableRows > contextPackFileLimit {
		t.Errorf("§5 has %d table rows, want at most %d", tableRows, contextPackFileLimit)
	}
	if !strings.Contains(out, "… and 10 more files") {
		t.Errorf("expected truncation footer '… and 10 more files' in output, got:\n%s", out)
	}
}

// TestContextPack_NonGoPackageColumn verifies non-Go files render "—" in the Package column
// (bug-792a8319 symptom B).
func TestContextPack_NonGoPackageColumn(t *testing.T) {
	_, hgDir, _ := setupContextPackEnv(t)

	if err := testCreate("track", "Mixed Track", "", "medium", false, false); err != nil {
		t.Fatalf("create track: %v", err)
	}
	trackFiles, _ := filepath.Glob(filepath.Join(hgDir, "tracks", "trk-*.html"))
	trackNode, _ := htmlparse.ParseFile(trackFiles[0])

	if err := testCreate("feature", "Mixed Feature", trackNode.ID, "medium", false, false); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	featFiles, _ := filepath.Glob(filepath.Join(hgDir, "features", "feat-*.html"))
	featNode, _ := htmlparse.ParseFile(featFiles[0])
	featNode.TrackID = trackNode.ID

	trackArea := &blame.TrackArea{
		TrackID:    trackNode.ID,
		TrackTitle: "Mixed Track",
		Files: []blame.FileEntry{
			{Path: "internal/foo/bar.go", Features: 1, Touches: 3},
			{Path: "README.md", Features: 1, Touches: 1},
			{Path: "scripts/deploy.sh", Features: 1, Touches: 2},
		},
	}

	out := renderContextPack(featNode, "main", 0, 0, trackArea, nil, nil)

	// "README.md" must NOT appear as a package column value — it should be "—".
	if strings.Contains(out, "| README.md | README.md |") {
		t.Error("non-Go file path should not appear as package column value")
	}
	if !strings.Contains(out, "| README.md | — |") {
		t.Errorf("expected '| README.md | — |' in output, got:\n%s", out)
	}
	// Go file should still show package.
	if !strings.Contains(out, "package foo") {
		t.Errorf("expected 'package foo' for Go file in output, got:\n%s", out)
	}
}

// TestContextPack_ActFirstPreamble verifies the GH-#179 act-first block: it
// precedes the claim section, opens with literal commands (claim, then the
// progress-note write), and asks for incremental writes and one-thing-first.
func TestContextPack_ActFirstPreamble(t *testing.T) {
	node := &models.Node{ID: "bug-12345678", Type: "bug", Title: "Act first bug"}
	out := renderContextPack(node, "main", 0, 0, nil, nil, nil)

	preambleIdx := strings.Index(out, "## 0. Act First")
	claimIdx := strings.Index(out, "## 1. Claim Command")
	if preambleIdx < 0 || claimIdx < 0 || preambleIdx > claimIdx {
		t.Fatalf("act-first preamble must precede the claim section:\n%s", out)
	}
	for _, want := range []string{
		"FIRST tool calls",
		"wipnote bug start bug-12345678",
		"mkdir -p .wipnote/logs/progress",
		">> .wipnote/logs/progress/bug-12345678.md",
		"after every unit of work",
		"incrementally",
		"Prove the first thing end-to-end before scaling",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("preamble missing %q:\n%s", want, out)
		}
	}
	if !strings.HasSuffix(contextPackProgressPath("feat-1"), "/feat-1.md") {
		t.Errorf("progress path: %q", contextPackProgressPath("feat-1"))
	}
}
