package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/models"
)

func TestCreateSessionHTML(t *testing.T) {
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".wipnote", "features"), 0o755); err != nil {
		t.Fatalf("mkdir .wipnote: %v", err)
	}

	now := time.Date(2026, 4, 8, 12, 0, 0, 0, time.UTC)
	s := &models.Session{
		SessionID:     "sess-html-test-001",
		AgentAssigned: "architect-coder",
		Status:        "active",
		CreatedAt:     now,
		StartCommit:   "abc1234",
		IsSubagent:    false,
	}

	CreateSessionHTML(projectDir, s)

	htmlPath := filepath.Join(projectDir, ".wipnote", "sessions", "sess-html-test-001.html")
	data, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("session HTML file not created: %v", err)
	}
	content := string(data)

	// Verify DOCTYPE and structure.
	if !strings.Contains(content, "<!DOCTYPE html>") {
		t.Error("missing DOCTYPE")
	}
	if !strings.Contains(content, `<html lang="en">`) {
		t.Error("missing <html lang>")
	}

	// Verify article attributes.
	if !strings.Contains(content, `id="sess-html-test-001"`) {
		t.Error("missing article id")
	}
	if !strings.Contains(content, `data-type="session"`) {
		t.Error("missing data-type")
	}
	if !strings.Contains(content, `data-status="active"`) {
		t.Error("missing data-status")
	}
	if !strings.Contains(content, `data-agent="architect-coder"`) {
		t.Error("missing data-agent")
	}
	if !strings.Contains(content, `data-started-at="2026-04-08T12:00:00Z"`) {
		t.Error("missing data-started-at")
	}
	if !strings.Contains(content, `data-event-count="0"`) {
		t.Error("missing data-event-count")
	}
	if !strings.Contains(content, `data-is-subagent="false"`) {
		t.Error("missing data-is-subagent")
	}
	if !strings.Contains(content, `data-start-commit="abc1234"`) {
		t.Error("missing data-start-commit")
	}

	// Verify empty activity log structure.
	if !strings.Contains(content, `<section data-activity-log>`) {
		t.Error("missing activity log section")
	}
	if !strings.Contains(content, `<ol reversed>`) {
		t.Error("missing ordered list")
	}
	if !strings.Contains(content, `</ol>`) {
		t.Error("missing </ol> close tag")
	}

	// Verify nav section for edges.
	if !strings.Contains(content, `<nav data-graph-edges>`) {
		t.Error("missing nav data-graph-edges")
	}
}

func TestCreateSessionHTML_ActiveFeatureID(t *testing.T) {
	projectDir := t.TempDir()
	now := time.Date(2026, 4, 8, 12, 0, 0, 0, time.UTC)
	s := &models.Session{
		SessionID:       "sess-active-feature",
		AgentAssigned:   "claude-code",
		Status:          "active",
		CreatedAt:       now,
		ActiveFeatureID: "feat-durable",
	}

	CreateSessionHTML(projectDir, s)

	htmlPath := filepath.Join(projectDir, ".wipnote", "sessions", "sess-active-feature.html")
	data, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read session HTML: %v", err)
	}
	if !strings.Contains(string(data), `data-active-feature-id="feat-durable"`) {
		t.Fatalf("missing data-active-feature-id in session HTML:\n%s", data)
	}
}

func TestCreateSessionHTMLSubagent(t *testing.T) {
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".wipnote", "features"), 0o755); err != nil {
		t.Fatalf("mkdir .wipnote: %v", err)
	}

	s := &models.Session{
		SessionID:     "sess-html-sub-001",
		AgentAssigned: "feature-coder",
		Status:        "active",
		CreatedAt:     time.Now().UTC(),
		StartCommit:   "def5678",
		IsSubagent:    true,
	}

	CreateSessionHTML(projectDir, s)

	htmlPath := filepath.Join(projectDir, ".wipnote", "sessions", "sess-html-sub-001.html")
	data, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("session HTML file not created: %v", err)
	}
	content := string(data)

	if !strings.Contains(content, `data-is-subagent="true"`) {
		t.Error("subagent should have data-is-subagent=true")
	}
}

func TestFinalizeSessionHTML(t *testing.T) {
	projectDir := t.TempDir()
	sessDir := filepath.Join(projectDir, ".wipnote", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}

	s := &models.Session{
		SessionID:     "sess-finalize-001",
		AgentAssigned: "claude-code",
		Status:        "active",
		CreatedAt:     time.Now().UTC(),
		IsSubagent:    false,
	}
	CreateSessionHTML(projectDir, s)

	// Append 3 events so event count is meaningful.
	for i := 0; i < 3; i++ {
		AppendEventToSessionHTML(projectDir, "sess-finalize-001", SessionEvent{
			Timestamp: time.Now().UTC(),
			ToolName:  "Bash",
			Success:   true,
			EventID:   "evt-fin-" + string(rune('a'+i)),
			Summary:   "event",
		})
	}

	endedAt := "2026-04-08T15:00:00Z"
	FinalizeSessionHTML(projectDir, "sess-finalize-001", endedAt, "completed", 3)

	htmlPath := filepath.Join(sessDir, "sess-finalize-001.html")
	data, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read session HTML: %v", err)
	}
	content := string(data)

	// Verify status changed.
	if !strings.Contains(content, `data-status="completed"`) {
		t.Error("data-status should be completed")
	}
	if strings.Contains(content, `data-status="active"`) {
		t.Error("data-status should NOT still be active")
	}

	// Verify ended-at was added.
	if !strings.Contains(content, `data-ended-at="2026-04-08T15:00:00Z"`) {
		t.Error("missing data-ended-at attribute")
	}

	// Verify event count updated.
	if !strings.Contains(content, `data-event-count="3"`) {
		t.Error("data-event-count should be 3")
	}

	// Verify badge text updated.
	if !strings.Contains(content, `status-completed`) {
		t.Error("badge class should show completed")
	}
	if !strings.Contains(content, `3 events`) {
		t.Error("badge text should show 3 events")
	}
}

func TestRenderIngestedSessionHTML_Shape(t *testing.T) {
	projectDir := t.TempDir()
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	if err := os.MkdirAll(wipnoteDir, 0o755); err != nil {
		t.Fatalf("mkdir .wipnote: %v", err)
	}

	msgTs := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC)
	result := &ingest.ParseResult{
		SessionID: "sess-render-001",
		Messages: []models.Message{
			{Ordinal: 0, Role: "user", Timestamp: msgTs},
			{Ordinal: 1, Role: "assistant", Timestamp: msgTs.Add(5 * time.Second)},
		},
		ToolCalls: []models.ToolCall{
			{MessageOrdinal: 1, ToolName: "Read", ToolUseID: "tu-1", InputJSON: `{"file_path":"/mock/a.go"}`},
			{MessageOrdinal: 1, ToolName: "Edit", ToolUseID: "tu-2", InputJSON: `{"file_path":"/mock/a.go"}`},
			{MessageOrdinal: 1, ToolName: "Bash", ToolUseID: "tu-3", InputJSON: `{"command":"echo hi"}`},
		},
		Model: "claude-sonnet-4-5",
	}

	if err := RenderIngestedSessionHTML(wipnoteDir, "sess-render-001", "/src/project", result, false); err != nil {
		t.Fatalf("RenderIngestedSessionHTML: %v", err)
	}

	htmlPath := filepath.Join(wipnoteDir, "sessions", "sess-render-001.html")
	data, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read rendered HTML: %v", err)
	}
	content := string(data)

	if !strings.Contains(content, `id="sess-render-001"`) {
		t.Error("missing article id")
	}
	if !strings.Contains(content, `data-event-count="3"`) {
		t.Errorf("data-event-count should be 3 after finalize, got:\n%s", content)
	}
	if !strings.Contains(content, `data-status="completed"`) {
		t.Error("status should be completed after finalize")
	}
	for _, tool := range []string{"Read", "Edit", "Bash"} {
		if !strings.Contains(content, `data-tool="`+tool+`"`) {
			t.Errorf("missing data-tool=%q", tool)
		}
	}
	// Event IDs must match ingest.EventID so reindex dedup works.
	for i, tc := range result.ToolCalls {
		want := ingest.EventID("sess-render-001", tc.ToolUseID, tc.ToolName, i)
		if !strings.Contains(content, `data-event-id="`+want+`"`) {
			t.Errorf("missing data-event-id=%q for tool %q", want, tc.ToolName)
		}
	}
}

func TestRenderIngestedSessionHTML_SkipExisting(t *testing.T) {
	projectDir := t.TempDir()
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	if err := os.MkdirAll(filepath.Join(wipnoteDir, "sessions"), 0o755); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}

	// Pre-seed the target file with sentinel content representing a live-hook write.
	htmlPath := filepath.Join(wipnoteDir, "sessions", "sess-exists-001.html")
	sentinel := []byte("<!DOCTYPE html><html><body>LIVE-HOOK-CONTENT</body></html>\n")
	if err := os.WriteFile(htmlPath, sentinel, 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &ingest.ParseResult{
		Messages:  []models.Message{{Ordinal: 0, Timestamp: time.Now().UTC()}},
		ToolCalls: []models.ToolCall{{MessageOrdinal: 0, ToolName: "Read", ToolUseID: "tu-x"}},
	}
	if err := RenderIngestedSessionHTML(wipnoteDir, "sess-exists-001", "/src/project", result, false); err != nil {
		t.Fatalf("RenderIngestedSessionHTML: %v", err)
	}

	got, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read after render: %v", err)
	}
	if string(got) != string(sentinel) {
		t.Errorf("skip-if-exists failed: file was overwritten.\nwant: %q\n got: %q", sentinel, got)
	}
}

func TestRenderIngestedSessionHTML_ForceOverwrite(t *testing.T) {
	projectDir := t.TempDir()
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	if err := os.MkdirAll(filepath.Join(wipnoteDir, "sessions"), 0o755); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}

	htmlPath := filepath.Join(wipnoteDir, "sessions", "sess-force-001.html")
	if err := os.WriteFile(htmlPath, []byte("STALE"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &ingest.ParseResult{
		Messages:  []models.Message{{Ordinal: 0, Timestamp: time.Now().UTC()}},
		ToolCalls: []models.ToolCall{{MessageOrdinal: 0, ToolName: "Read", ToolUseID: "tu-force"}},
	}
	if err := RenderIngestedSessionHTML(wipnoteDir, "sess-force-001", "/src/project", result, true); err != nil {
		t.Fatalf("RenderIngestedSessionHTML: %v", err)
	}

	got, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read after render: %v", err)
	}
	if string(got) == "STALE" {
		t.Error("force=true should have overwritten the stale file")
	}
	if !strings.Contains(string(got), `id="sess-force-001"`) {
		t.Error("force-overwritten file should contain the rendered article")
	}
}

// TestCreateSessionHTML_GuardSameSessionWithEvents is the regression test for
// roborev job 272: CreateSessionHTML must NOT reset a same-session file that
// already has recorded events (data-event-count > 0). A SessionStart
// REPLAY / resume / re-init must preserve the existing activity log.
func TestCreateSessionHTML_GuardSameSessionWithEvents(t *testing.T) {
	projectDir := t.TempDir()
	sessDir := filepath.Join(projectDir, ".wipnote", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	const sessionID = "sess-guard-same-events-001"

	s := &models.Session{
		SessionID:     sessionID,
		AgentAssigned: "claude-code",
		Status:        "active",
		CreatedAt:     time.Now().UTC(),
	}

	// Create initial shell.
	CreateSessionHTML(projectDir, s)

	// Append an event so the file is now populated.
	AppendEventToSessionHTML(projectDir, sessionID, SessionEvent{
		Timestamp: time.Now().UTC(),
		ToolName:  "Read",
		Success:   true,
		EventID:   "evt-guard-events-001",
		Summary:   "activity that must be preserved",
	})

	htmlPath := filepath.Join(sessDir, sessionID+".html")
	before, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read before replay: %v", err)
	}
	// Sanity: the event IS in the file.
	if !strings.Contains(string(before), "evt-guard-events-001") {
		t.Fatal("setup error: event not found in file before replay")
	}

	// Simulate SessionStart replay with the same session id.
	CreateSessionHTML(projectDir, s)

	after, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read after replay: %v", err)
	}

	// The activity log must NOT have been reset.
	if !strings.Contains(string(after), "evt-guard-events-001") {
		t.Error("regression: CreateSessionHTML erased recorded events on same-session replay")
	}
	// The <li> entry that AppendEventToSessionHTML wrote must still be present.
	// NOTE: data-event-count on the <article> tag is only updated by
	// FinalizeSessionHTML, not by AppendEventToSessionHTML, so the attribute
	// legitimately remains "0" in a live (non-finalized) session. The correct
	// liveness signal is the presence of <li> activity entries in the section.
	if !strings.Contains(string(after), `<li `) {
		t.Error("regression: activity <li> entries missing after same-session replay — file was overwritten")
	}
}

// TestCreateSessionHTML_GuardSameSessionCompleted verifies that
// CreateSessionHTML does NOT overwrite a same-session file that has been
// finalized (status != "active"), even if it somehow has 0 events.
func TestCreateSessionHTML_GuardSameSessionCompleted(t *testing.T) {
	projectDir := t.TempDir()
	sessDir := filepath.Join(projectDir, ".wipnote", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	const sessionID = "sess-guard-same-completed-001"
	htmlPath := filepath.Join(sessDir, sessionID+".html")

	// Seed a completed session file directly (data-event-count=5, status=completed).
	completed := []byte(`<!DOCTYPE html><html><body><article id="` + sessionID + `" data-type="session" data-status="completed" data-event-count="5"><section data-activity-log><ol reversed><li data-event-id="evt-abc">done</li></ol></section></article></body></html>`)
	if err := os.WriteFile(htmlPath, completed, 0o644); err != nil {
		t.Fatalf("seed completed: %v", err)
	}

	// Attempt to reinitialise with the same session id.
	s := &models.Session{
		SessionID:     sessionID,
		AgentAssigned: "claude-code",
		Status:        "active",
		CreatedAt:     time.Now().UTC(),
	}
	CreateSessionHTML(projectDir, s)

	got, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read after guard: %v", err)
	}

	// The completed file must be preserved.
	if !strings.Contains(string(got), `data-status="completed"`) {
		t.Error("guard failed: completed session was overwritten with active shell")
	}
	if strings.Contains(string(got), `data-event-count="0"`) {
		t.Error("guard failed: event count was reset to 0 on completed session")
	}
	if !strings.Contains(string(got), "evt-abc") {
		t.Error("guard failed: activity log was erased on completed session")
	}
}

// TestCreateSessionHTML_GuardDifferentSession verifies that CreateSessionHTML
// does NOT overwrite an existing file that belongs to a different session ID.
// This is the UUID-collision / data-loss guard.
func TestCreateSessionHTML_GuardDifferentSession(t *testing.T) {
	projectDir := t.TempDir()
	sessDir := filepath.Join(projectDir, ".wipnote", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Write an existing "completed" session file for session A.
	existingSessionID := "sess-existing-aaa"
	existing := []byte(`<!DOCTYPE html><html><body><article id="` + existingSessionID + `" data-type="session" data-status="completed" data-event-count="732"></article></body></html>`)
	htmlPath := filepath.Join(sessDir, existingSessionID+".html")
	if err := os.WriteFile(htmlPath, existing, 0o644); err != nil {
		t.Fatalf("seed existing: %v", err)
	}

	// Now attempt to write a NEW session that has the same path but a different
	// session ID (simulating a UUID collision or accidental reuse).
	collider := &models.Session{
		SessionID:     existingSessionID, // same path, same filename
		AgentAssigned: "claude-code",
		Status:        "active",
		CreatedAt:     time.Now().UTC(),
	}
	// Manually seed the file with a DIFFERENT article id to simulate collision:
	// overwrite with a file whose article id is different.
	differentContent := []byte(`<!DOCTYPE html><html><body><article id="sess-different-bbb" data-type="session" data-status="completed" data-event-count="732"></article></body></html>`)
	if err := os.WriteFile(htmlPath, differentContent, 0o644); err != nil {
		t.Fatalf("seed different: %v", err)
	}

	// This call should NOT overwrite because the on-disk article id
	// ("sess-different-bbb") differs from collider.SessionID (existingSessionID).
	CreateSessionHTML(projectDir, collider)

	got, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read after guard: %v", err)
	}
	// The file must still contain the original different session's content.
	if !strings.Contains(string(got), `id="sess-different-bbb"`) {
		t.Error("guard failed: existing different-session file was overwritten")
	}
	// The new session's article id must NOT appear.
	if strings.Contains(string(got), `data-status="active"`) && strings.Contains(string(got), `data-event-count="0"`) {
		t.Error("guard failed: file was reset to new-session shell (event-count=0)")
	}
}
