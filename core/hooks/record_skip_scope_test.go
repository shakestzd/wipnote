package hooks

import (
	"strings"
	"testing"
)

// The skip covers the page data tools only. A db_ tool on any other MCP
// server, such as a Postgres server's db_execute, is an ordinary call and
// Claude still records its start and completion (bug-1cd6a8aa review).
func TestPostToolUseRecord_RecordsOtherServerDbTools(t *testing.T) {
	h := newSplitDBHarness(t, "record-scope-claude-001")
	ev := &CloudEvent{SessionID: h.sessionID, CWD: h.projectDir, ToolName: "mcp__postgres__db_execute",
		ToolUseID: "toolu_pg_exec", ToolInput: map[string]any{"sql": "select 1"},
		ToolResult: map[string]any{"output": "ok"}, Harness: HarnessClaude}
	h.runPre(t, ev)
	PostToolUseRecord(ev)
	if !toolLogHasStart(t, h, "toolu_pg_exec") {
		t.Error("mcp__postgres__db_execute: tool log start missing")
	}
	if got := toolLogDone(t, h, "toolu_pg_exec"); got != "completed" {
		t.Errorf("mcp__postgres__db_execute: tool log completion = %q, want completed", got)
	}
	if !strings.Contains(h.sessionHTML(t), toolCallEventID(h.sessionID, "toolu_pg_exec")) {
		t.Error("mcp__postgres__db_execute: session HTML entry missing")
	}
}

// Only Claude's record hook is narrowed, so only Claude skips. Codex runs the
// combined PostToolUse for every call and records an ArtifactData call in
// full: start, completion and session HTML entry.
func TestPostToolUse_CodexRecordsArtifactData(t *testing.T) {
	h := newSplitDBHarness(t, "record-scope-codex-001")
	ev := &CloudEvent{SessionID: h.sessionID, CWD: h.projectDir, ToolName: "ArtifactData",
		ToolUseID: "toolu_codex_data", ToolInput: map[string]any{}, ToolResult: map[string]any{"output": "ok"},
		Harness: HarnessCodex}
	h.runPre(t, ev)
	h.runPost(t, ev)
	if !toolLogHasStart(t, h, "toolu_codex_data") {
		t.Error("Codex ArtifactData: tool log start missing")
	}
	if got := toolLogDone(t, h, "toolu_codex_data"); got != "completed" {
		t.Errorf("Codex ArtifactData: tool log completion = %q, want completed", got)
	}
	if !strings.Contains(h.sessionHTML(t), toolCallEventID(h.sessionID, "toolu_codex_data")) {
		t.Error("Codex ArtifactData: session HTML entry missing")
	}
}

// A permission prompt for a skipped tool writes no permission_request: no
// tool_end ever follows to clear it, so the delegate run would show it
// pending forever. A prompt for an ordinary tool is still recorded.
func TestPermissionRequest_SkippedToolRecordsNoPrompt(t *testing.T) {
	h, runDir, _ := skipPairHarness(t, "perm-scope-001")
	mk := func(tool, id string) *CloudEvent {
		return &CloudEvent{SessionID: h.sessionID, CWD: h.projectDir, ToolName: tool, ToolUseID: id,
			ToolInput: map[string]any{}, Harness: HarnessClaude}
	}
	for _, ev := range []*CloudEvent{mk("ArtifactData", "toolu_perm_skip"), mk("mcp__postgres__db_execute", "toolu_perm_keep")} {
		if _, err := PermissionRequest(ev); err != nil {
			t.Fatal(err)
		}
	}
	if got := delegateToolEvents(t, runDir, h.sessionID, "toolu_perm_skip"); len(got) != 0 {
		t.Errorf("ArtifactData: delegate events = %v, want none", got)
	}
	if got := strings.Join(delegateToolEvents(t, runDir, h.sessionID, "toolu_perm_keep"), ","); got != "permission_request" {
		t.Errorf("mcp__postgres__db_execute: delegate events = %q, want permission_request", got)
	}
}

// A denied call to a skipped tool has no start, so PermissionDenied writes
// neither a failed completion nor a session HTML entry for it.
func TestPermissionDenied_SkippedToolRecordsNothing(t *testing.T) {
	h := newSplitDBHarness(t, "perm-denied-scope-001")
	// A live session already has a tool log from its earlier calls.
	h.runPre(t, &CloudEvent{SessionID: h.sessionID, CWD: h.projectDir, ToolName: "Read",
		ToolUseID: "toolu_denied_prior", ToolInput: map[string]any{"file_path": "/tmp/x.go"}, Harness: HarnessClaude})
	ev := &CloudEvent{SessionID: h.sessionID, CWD: h.projectDir, HookEventName: "PermissionDenied",
		ToolName: "Artifact", ToolUseID: "toolu_denied_skip", Harness: HarnessClaude}
	if _, err := PermissionDenied(ev); err != nil {
		t.Fatal(err)
	}
	if got := toolLogDone(t, h, "toolu_denied_skip"); got != "" {
		t.Errorf("Artifact: tool log completion = %q, want none", got)
	}
	if strings.Contains(h.sessionHTML(t), toolCallEventID(h.sessionID, "toolu_denied_skip")) {
		t.Error("Artifact: session HTML holds an entry, want none")
	}
}
