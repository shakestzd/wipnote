package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

// sampleBugHTML is a minimal wipnote bug HTML fixture.
const sampleBugHTML = `<!DOCTYPE html>
<html lang="en">
<head><meta charset="UTF-8"><title>Test Bug</title></head>
<body>
<article id="bug-aabbccdd"
         data-type="bug"
         data-status="in-progress"
         data-priority="high"
         data-created="2026-01-01T00:00:00Z"
         data-track-id="trk-testtrack">
  <header><h1>Sample Bug Title</h1></header>
  <section data-content>
    <p>This is a bug description.</p>
  </section>
</article>
</body>
</html>`

// sampleTrackHTML is a minimal wipnote track HTML fixture.
const sampleTrackHTML = `<!DOCTYPE html>
<html lang="en">
<head><meta charset="UTF-8"><title>Test Track</title></head>
<body>
<article id="trk-aabbccdd"
         data-type="track"
         data-status="in-progress"
         data-priority="high"
         data-created="2026-01-01T00:00:00Z">
  <header><h1>Sample Track Title</h1></header>
  <section data-content>
    <p>This is a track description.</p>
  </section>
</article>
</body>
</html>`

// samplePlanHTML is a minimal wipnote plan HTML fixture.
const samplePlanHTML = `<!DOCTYPE html>
<html lang="en">
<head><meta charset="UTF-8"><title>Plan: Test Plan</title></head>
<body>
<article id="plan-aabbccdd"
         data-type="plan"
         data-status="draft"
         data-priority="medium"
         data-created="2026-01-01T00:00:00Z">
  <header><h1>Sample Plan Title</h1></header>
  <section data-content>
    <p>This is a plan description.</p>
  </section>
</article>
</body>
</html>`

// makeShowFixture creates a temp .wipnote directory with a single HTML file
// in the given subdir with the given filename and content. Returns the tmpDir.
func makeShowFixture(t *testing.T, subdir, filename, content string) string {
	t.Helper()
	tmpDir := t.TempDir()
	hgDir := filepath.Join(tmpDir, ".wipnote")
	for _, sub := range []string{"features", "bugs", "spikes", "tracks", "plans", "specs"} {
		if err := os.MkdirAll(filepath.Join(hgDir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	path := filepath.Join(hgDir, subdir, filename)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return tmpDir
}

// --- Bug show tests ---

func TestBugShow_FormatJSON(t *testing.T) {
	tmpDir := makeShowFixture(t, "bugs", "bug-aabbccdd.html", sampleBugHTML)
	projectDirFlag = tmpDir
	defer func() { projectDirFlag = "" }()

	out := captureStdout(t, func() {
		if err := runWiShowWithFormat("bug-aabbccdd", "json"); err != nil {
			t.Fatalf("runWiShowWithFormat: %v", err)
		}
	})

	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("output is not valid JSON: %v\noutput: %s", err, out)
	}
	for _, key := range []string{"id", "title", "status"} {
		if _, ok := m[key]; !ok {
			t.Errorf("JSON missing field %q; got: %s", key, out)
		}
	}
	if m["id"] != "bug-aabbccdd" {
		t.Errorf("id = %q, want bug-aabbccdd", m["id"])
	}
}

func TestBugShow_DefaultIsText(t *testing.T) {
	tmpDir := makeShowFixture(t, "bugs", "bug-aabbccdd.html", sampleBugHTML)
	projectDirFlag = tmpDir
	defer func() { projectDirFlag = "" }()

	// Default (no format flag) should produce text, not JSON.
	out := captureStdout(t, func() {
		if err := runShowCmdNoFlags(wiShowCmd("bug"), "bug-aabbccdd"); err != nil {
			t.Fatalf("bug show: %v", err)
		}
	})

	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err == nil {
		t.Error("default output unexpectedly parsed as JSON; default should be text")
	}
}

// --- Track show tests ---

func TestTrackShow_FormatJSON(t *testing.T) {
	tmpDir := makeShowFixture(t, "tracks", "trk-aabbccdd.html", sampleTrackHTML)
	projectDirFlag = tmpDir
	defer func() { projectDirFlag = "" }()

	out := captureStdout(t, func() {
		if err := runTrackShowWithFormat("trk-aabbccdd", false, "json"); err != nil {
			t.Fatalf("runTrackShowWithFormat: %v", err)
		}
	})

	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("output is not valid JSON: %v\noutput: %s", err, out)
	}
	for _, key := range []string{"id", "title", "status"} {
		if _, ok := m[key]; !ok {
			t.Errorf("JSON missing field %q; got: %s", key, out)
		}
	}
	if m["id"] != "trk-aabbccdd" {
		t.Errorf("id = %q, want trk-aabbccdd", m["id"])
	}
}

func TestTrackShow_DefaultIsText(t *testing.T) {
	tmpDir := makeShowFixture(t, "tracks", "trk-aabbccdd.html", sampleTrackHTML)
	projectDirFlag = tmpDir
	defer func() { projectDirFlag = "" }()

	out := captureStdout(t, func() {
		if err := runShowCmdNoFlags(trackShowCmd(), "trk-aabbccdd"); err != nil {
			t.Fatalf("track show: %v", err)
		}
	})

	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err == nil {
		t.Error("default output unexpectedly parsed as JSON; default should be text")
	}
}

// --- Plan show tests ---

func TestPlanShow_FormatJSON(t *testing.T) {
	tmpDir := makeShowFixture(t, "plans", "plan-aabbccdd.html", samplePlanHTML)
	projectDirFlag = tmpDir
	defer func() { projectDirFlag = "" }()

	out := captureStdout(t, func() {
		if err := runPlanShowWithFormat("plan-aabbccdd", "json"); err != nil {
			t.Fatalf("runPlanShowWithFormat: %v", err)
		}
	})

	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("output is not valid JSON: %v\noutput: %s", err, out)
	}
	for _, key := range []string{"id", "title", "status"} {
		if _, ok := m[key]; !ok {
			t.Errorf("JSON missing field %q; got: %s", key, out)
		}
	}
	if m["id"] != "plan-aabbccdd" {
		t.Errorf("id = %q, want plan-aabbccdd", m["id"])
	}
}

func TestPlanShow_DefaultIsText(t *testing.T) {
	tmpDir := makeShowFixture(t, "plans", "plan-aabbccdd.html", samplePlanHTML)
	projectDirFlag = tmpDir
	defer func() { projectDirFlag = "" }()

	out := captureStdout(t, func() {
		if err := runShowCmdNoFlags(planShowCmd(), "plan-aabbccdd"); err != nil {
			t.Fatalf("plan show: %v", err)
		}
	})

	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err == nil {
		t.Error("default output unexpectedly parsed as JSON; default should be text")
	}
}

// runShowCmdNoFlags runs a show command with only the id argument, so the
// command's own --format default is what is under test.
func runShowCmdNoFlags(cmd *cobra.Command, id string) error {
	cmd.SetArgs([]string{id})
	cmd.SilenceUsage = true
	return cmd.Execute()
}
