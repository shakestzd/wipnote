package main

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dbpkg "github.com/shakestzd/wipnote/core/db"
	"github.com/shakestzd/wipnote/core/db/dbtest"
	"github.com/shakestzd/wipnote/core/models"
)

// openReindexTestDB creates an in-memory SQLite database with the full schema.
func openReindexTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := dbtest.Open(":memory:")
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

// writeMinimalFeatureHTML writes a minimal valid feature HTML file to dir/filename.
func writeMinimalFeatureHTML(t *testing.T, dir, filename, id, title string) string {
	t.Helper()
	content := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head><meta charset="UTF-8"><title>%s</title></head>
<body>
  <article id="%s"
           data-type="feature"
           data-status="todo"
           data-priority="medium"
           data-created="%s"
           data-updated="%s">
    <header><h1>%s</h1></header>
  </article>
</body>
</html>`, title, id, time.Now().Format(time.RFC3339), time.Now().Format(time.RFC3339), title)

	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write feature HTML %s: %v", path, err)
	}
	return path
}

// writeMinimalTrackHTML writes a minimal valid track HTML file to dir/filename.
func writeMinimalTrackHTML(t *testing.T, dir, filename, id, title string) string {
	t.Helper()
	content := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head><meta charset="UTF-8"><title>%s</title></head>
<body>
  <article id="%s"
           data-type="track"
           data-status="todo"
           data-priority="medium"
           data-created="%s"
           data-updated="%s">
    <header><h1>%s</h1></header>
  </article>
</body>
</html>`, title, id, time.Now().Format(time.RFC3339), time.Now().Format(time.RFC3339), title)

	path := filepath.Join(dir, filename)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write track HTML %s: %v", path, err)
	}
	return path
}

// setupWipnoteDir creates a minimal .wipnote directory structure in a temp dir.
func setupWipnoteDir(t *testing.T) string {
	t.Helper()
	tmpDir := t.TempDir()
	hgDir := filepath.Join(tmpDir, ".wipnote")
	for _, sub := range []string{"features", "bugs", "spikes", "tracks"} {
		if err := os.MkdirAll(filepath.Join(hgDir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	return hgDir
}

// TestReindex_DeletedHTMLAbsentAfterRebuild pins what replaced the old stale
// purge: reindex builds a fresh projection from the files that exist, so a work
// item whose HTML was deleted has no row after the next rebuild.
func TestReindex_DeletedHTMLAbsentAfterRebuild(t *testing.T) {
	hgDir := setupWipnoteDir(t)
	writeMinimalTrackHTML(t, filepath.Join(hgDir, "tracks"), "trk-del-001.html", "trk-del-001", "Track To Delete")
	writeMinimalFeatureHTML(t, filepath.Join(hgDir, "features"), "feat-del-001.html", "feat-del-001", "Feature To Delete")
	writeMinimalFeatureHTML(t, filepath.Join(hgDir, "features"), "feat-keep-001.html", "feat-keep-001", "Feature To Keep")

	count := func(db *sql.DB, table, id string) int {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE id = ?`, id).Scan(&n)
		return n
	}
	first := openReindexTestDB(t)
	if _, err := rebuildFullProjection(first, hgDir, false, io.Discard, io.Discard); err != nil {
		t.Fatalf("first rebuild: %v", err)
	}
	if count(first, "tracks", "trk-del-001") != 1 || count(first, "features", "feat-del-001") != 1 {
		t.Fatal("initial rebuild did not index the track and feature")
	}

	os.Remove(filepath.Join(hgDir, "tracks", "trk-del-001.html"))
	os.Remove(filepath.Join(hgDir, "features", "feat-del-001.html"))

	second := openReindexTestDB(t)
	if _, err := rebuildFullProjection(second, hgDir, false, io.Discard, io.Discard); err != nil {
		t.Fatalf("second rebuild: %v", err)
	}
	if count(second, "tracks", "trk-del-001") != 0 || count(second, "features", "feat-del-001") != 0 {
		t.Error("deleted work items still present after rebuild")
	}
	if count(second, "features", "feat-keep-001") != 1 {
		t.Error("surviving feature missing after rebuild")
	}
}

// The report must list a session's tool calls, with a call that names a
// parent nested under it (bug-7687a957). The entries below are in the order a
// Code Mode session writes them: the script's calls first, the script last.
func TestReportListsSessionActivityNestedByParent(t *testing.T) {
	wipnoteDir := filepath.Join(t.TempDir(), ".wipnote")
	sessionDir := filepath.Join(wipnoteDir, "sessions")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const sid = "sess-report-activity"
	writeSessionHTML(t, sessionDir, sid, "claude-code", "2026-12-14T13:39:05Z", []sessionEventSpec{
		{eventID: "evt-bash", ts: "2026-12-14T13:39:32Z", tool: "Bash", success: "true", parentEventID: "evt-repl", text: "ls"},
		{eventID: "evt-read", ts: "2026-12-14T13:39:33Z", tool: "Read", success: "true", parentEventID: "evt-repl", text: "a.md"},
		{eventID: "evt-repl", ts: "2026-12-14T13:39:35Z", tool: "REPL", success: "true", text: "List files"},
		{eventID: "evt-grep", ts: "2026-12-14T13:39:40Z", tool: "Grep", success: "true", text: "TODO"},
	})

	database, err := dbpkg.OpenEphemeralProjection()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	if err := loadSessionActivity(database, wipnoteDir, sid); err != nil {
		t.Fatalf("loadSessionActivity: %v", err)
	}
	events, err := dbpkg.ListEventsBySessionAsc(database, sid, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 {
		t.Fatalf("got %d events, want 4", len(events))
	}

	out := captureStdout(t, func() { printTimeline(events) })
	depth := map[string]int{}
	var order []string
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		depth[fields[1]] = len(line) - len(strings.TrimLeft(line, " "))
		order = append(order, fields[1])
	}
	if got, want := strings.Join(order, " "), "REPL Bash Read Grep"; got != want {
		t.Errorf("row order = %q, want %q\n%s", got, want, out)
	}
	if depth["REPL"] != 0 || depth["Grep"] != 0 {
		t.Errorf("top-level rows are indented:\n%s", out)
	}
	if depth["Bash"] == 0 || depth["Read"] == 0 {
		t.Errorf("the script's calls are not nested under REPL:\n%s", out)
	}
	for _, want := range []string{"REPL              List files", "Read              a.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("no row shows %q:\n%s", want, out)
		}
	}
}

// A session with no activity file is not an error: the report then shows the
// session with no calls.
func TestLoadSessionActivityMissingFile(t *testing.T) {
	database, err := dbpkg.OpenEphemeralProjection()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := loadSessionActivity(database, filepath.Join(t.TempDir(), ".wipnote"), "sess-none"); err != nil {
		t.Errorf("missing file: got %v, want nil", err)
	}
}

// A report row shows what the call did, so two calls of one tool can be told
// apart. The summary is one line and short enough for a terminal row.
func TestEventExtraShowsCallSummary(t *testing.T) {
	long := strings.Repeat("x", 300)
	cases := []struct {
		name string
		e    models.AgentEvent
		want string
	}{
		{"summary", models.AgentEvent{ToolName: "Read", InputSummary: "docs/a.md"}, "docs/a.md"},
		{"several lines", models.AgentEvent{ToolName: "Bash", InputSummary: "ls -l\n  docs\tsrc"}, "ls -l docs src"},
		{"only the tool name", models.AgentEvent{ToolName: "REPL", InputSummary: "REPL"}, ""},
		{"with a work item", models.AgentEvent{ToolName: "Edit", InputSummary: "a.go", FeatureID: "feat-1"}, "a.go  [feat-1]"},
		{"with a subagent", models.AgentEvent{ToolName: "Task", InputSummary: "find it", SubagentType: "Explore"}, "find it  → Explore"},
		{"no summary", models.AgentEvent{ToolName: "Edit", FeatureID: "feat-1"}, "[feat-1]"},
	}
	for _, c := range cases {
		if got := eventExtra(c.e); got != c.want {
			t.Errorf("%s: eventExtra = %q, want %q", c.name, got, c.want)
		}
	}
	got := eventExtra(models.AgentEvent{ToolName: "Bash", InputSummary: long})
	if n := len([]rune(got)); n != reportSummaryWidth {
		t.Errorf("a long summary is %d runes, want %d", n, reportSummaryWidth)
	}
}
