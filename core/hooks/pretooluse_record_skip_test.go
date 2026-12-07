package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// skipPairHarness is a split-DB harness that also runs as a delegate worker,
// with the tool-log clock backdated so the orphan sweep treats any unmatched
// start as aborted.
func skipPairHarness(t *testing.T, sessionID string) (*splitDBHarness, string, time.Time) {
	t.Helper()
	h := newSplitDBHarness(t, sessionID)
	run := "dlg-0123456789ab"
	runDir := delegateRunDir(t, h.projectDir, run)
	if err := os.WriteFile(filepath.Join(runDir, "session.json"), []byte(`{"run":"`+run+`","name":"w1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(DelegateRunEnv, run)
	now := time.Now().UTC()
	prev := toolLogNow
	toolLogNow = func() time.Time { return now.Add(-10 * time.Minute) }
	t.Cleanup(func() { toolLogNow = prev })
	return h, runDir, now
}

// delegateToolEvents lists the delegate tool_start and tool_end kinds the run
// recorded for one tool_use_id, in order.
func delegateToolEvents(t *testing.T, runDir, sessionID, toolUseID string) []string {
	t.Helper()
	path := filepath.Join(runDir, "events-"+sessionID+".ndjson")
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	var kinds []string
	for _, l := range readDelegateLines(t, path) {
		if l["tool_use_id"] == toolUseID {
			kinds = append(kinds, l["kind"].(string))
		}
	}
	return kinds
}

// toolLogHasStart reports whether the canonical tool log holds a start line
// for the call.
func toolLogHasStart(t *testing.T, h *splitDBHarness, toolUseID string) bool {
	t.Helper()
	data, err := os.ReadFile(canonicalToolLogPath(h.projectDir, h.sessionID))
	if err != nil {
		return false
	}
	starts, _ := parseToolLogPairs(data)
	id := toolCallEventID(h.sessionID, toolUseID)
	for _, s := range starts {
		if s.id == id {
			return true
		}
	}
	return false
}

// assertNothingRecorded fails when any recorder wrote the call: a tool log
// start or completion, a session HTML entry or a delegate event.
func assertNothingRecorded(t *testing.T, h *splitDBHarness, runDir, id string) {
	t.Helper()
	if toolLogHasStart(t, h, id) {
		t.Errorf("%s: tool log holds a start, want none", id)
	}
	if got := toolLogDone(t, h, id); got != "" {
		t.Errorf("%s: tool log completion = %q, want none", id, got)
	}
	if strings.Contains(h.sessionHTML(t), toolCallEventID(h.sessionID, id)) {
		t.Errorf("%s: session HTML holds an entry, want none", id)
	}
	if got := delegateToolEvents(t, runDir, h.sessionID, id); len(got) != 0 {
		t.Errorf("%s: delegate events = %v, want none", id, got)
	}
}

// Claude Code fires PreToolUse for a model's own ArtifactData call, but the
// record hook skips it. PreToolUse must then record no start either, or the
// start never gets a completion: the next session's sweep marks a successful
// call aborted and a delegate tool_start has no tool_end (bug-1cd6a8aa). A
// Read call still records both halves.
func TestPreToolUse_SkipsStartForRecordSkippedTools(t *testing.T) {
	h, runDir, now := skipPairHarness(t, "pre-skip-001")
	mk := func(tool, id string) *CloudEvent {
		return &CloudEvent{SessionID: h.sessionID, CWD: h.projectDir, ToolName: tool, ToolUseID: id,
			ToolInput: map[string]any{"file_path": "/tmp/x.go"}, ToolResult: map[string]any{"output": "ok"},
			Harness: HarnessClaude}
	}

	data := mk("ArtifactData", "toolu_pre_skip_data")
	res := h.runPre(t, data)
	if res == nil || res.Decision != "" {
		t.Fatalf("ArtifactData: PreToolUse must allow, got %+v", res)
	}
	PostToolUseRecord(data)

	failing := mk("mcp__luladoc__db_query", "toolu_pre_skip_fail")
	h.runPre(t, failing)
	PostToolUseFailure(failing)

	read := mk("Read", "toolu_pre_keep_read")
	h.runPre(t, read)
	PostToolUseRecord(read)

	for _, id := range []string{"toolu_pre_skip_data", "toolu_pre_skip_fail"} {
		assertNothingRecorded(t, h, runDir, id)
	}

	if !toolLogHasStart(t, h, "toolu_pre_keep_read") {
		t.Error("Read: tool log start missing")
	}
	if got := strings.Join(delegateToolEvents(t, runDir, h.sessionID, "toolu_pre_keep_read"), ","); got != "tool_start,tool_end" {
		t.Errorf("Read: delegate events = %q, want tool_start,tool_end", got)
	}

	markOwnerDead(t, h)
	sweepAndCheck(t, h, now, map[string][]string{
		"toolu_pre_skip_data": nil, "toolu_pre_skip_fail": nil, "toolu_pre_keep_read": {"completed"},
	})
	for _, id := range []string{"toolu_pre_skip_data", "toolu_pre_skip_fail", "toolu_pre_keep_read"} {
		if abortedInHTML(t, h.projectDir, h.sessionID, id) {
			t.Errorf("%s: sweep recorded it aborted", id)
		}
	}
}

// Codex and Antigravity run the combined PostToolUse. Since PreToolUse records
// no start for a skipped tool on any harness, the combined handler records no
// completion or session HTML entry for it either, and still records a Read
// (bug-1cd6a8aa).
func TestPostToolUse_CombinedSkipsRecordForSkippedTools(t *testing.T) {
	h := newSplitDBHarness(t, "post-skip-codex-001")
	mk := func(tool, id string) *CloudEvent {
		return &CloudEvent{SessionID: h.sessionID, CWD: h.projectDir, ToolName: tool, ToolUseID: id,
			ToolInput: map[string]any{"file_path": "/tmp/x.go"}, ToolResult: map[string]any{"output": "ok"},
			Harness: HarnessCodex}
	}
	skipped := mk("mcp__luladoc__db_query", "toolu_codex_skip")
	h.runPre(t, skipped)
	if res := h.runPost(t, skipped); res == nil || !res.Continue {
		t.Errorf("skipped tool: want continue result, got %+v", res)
	}
	if got := toolLogDone(t, h, "toolu_codex_skip"); got != "" {
		t.Errorf("skipped tool: tool log completion = %q, want none", got)
	}
	if strings.Contains(h.sessionHTML(t), toolCallEventID(h.sessionID, "toolu_codex_skip")) {
		t.Error("skipped tool: session HTML holds an entry, want none")
	}

	read := mk("Read", "toolu_codex_read")
	h.runPre(t, read)
	h.runPost(t, read)
	if got := toolLogDone(t, h, "toolu_codex_read"); got != "completed" {
		t.Errorf("Read: tool log completion = %q, want completed", got)
	}
}
