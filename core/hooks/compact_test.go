package hooks

import (
	"fmt"
	"reflect"
	"time"

	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sessionFile(projectDir, name string) string {
	return filepath.Join(projectDir, ".wipnote", "sessions", canonGuardSession, name)
}

func TestPreCompact_WithActiveItem(t *testing.T) {
	projectDir := briefProject(t, []string{"+Read the docs", "Write the builder"}, briefContent, briefQuestions)
	ev := &CloudEvent{SessionID: canonGuardSession, CWD: projectDir, Trigger: "auto", Harness: HarnessClaude}

	out := PreCompact(ev, projectDir)
	for _, want := range []string{briefItemID, "Keep the thread", "Write the builder", "decisions", "files changed", "next step"} {
		if !strings.Contains(out, want) {
			t.Errorf("instructions missing %q:\n%s", want, out)
		}
	}
	if len(out) >= 10000 {
		t.Errorf("instructions are %d chars; Claude Code cuts PreCompact stdout at 10,000", len(out))
	}
	if _, err := os.Stat(sessionFile(projectDir, "compact-brief.md")); !os.IsNotExist(err) {
		t.Fatalf("unexpected snapshot, stat error %v", err)
	}
}

func TestPreCompact_NoActiveItem(t *testing.T) {
	projectDir := canonGuardProject(t)
	ev := &CloudEvent{SessionID: canonGuardSession, CWD: projectDir, Trigger: "manual", Harness: HarnessClaude}
	if out := PreCompact(ev, projectDir); out != "" {
		t.Fatalf("no active item: want no instructions, got %q", out)
	}
	if _, err := os.Stat(sessionFile(projectDir, "compact-brief.md")); !os.IsNotExist(err) {
		t.Fatalf("no active item: want no snapshot, stat err = %v", err)
	}
}

func TestSessionStart_CompactReturnsBrief(t *testing.T) {
	projectDir := briefProject(t, []string{"Write the builder"}, briefContent, briefQuestions)
	t.Setenv("WIPNOTE_CONTINUE_HANDOFF_B64", "")

	compact := sessionStartResultForSource("compact", projectDir, canonGuardSession)
	brief := BuildResumeBrief(projectDir, canonGuardSession)
	if !strings.Contains(compact.AdditionalContext, brief) {
		t.Errorf("compact context must carry the brief:\n%s", compact.AdditionalContext)
	}
	if strings.Contains(compact.AdditionalContext, "wipnote plugin is active") {
		t.Errorf("compact context must replace the startup guidance:\n%s", compact.AdditionalContext)
	}
	if len(compact.AdditionalContext) >= 8000 {
		t.Errorf("compact context is %d chars, want under 8000", len(compact.AdditionalContext))
	}
}

// startup, resume, clear and a compact with no active item stay byte-identical
// to today's text, so a resumed session's prompt cache still matches.
func TestSessionStart_OtherSourcesUnchanged(t *testing.T) {
	projectDir := briefProject(t, []string{"Write the builder"}, briefContent, "")
	t.Setenv("WIPNOTE_CONTINUE_HANDOFF_B64", "")
	baseline := sessionStartResult(projectDir).AdditionalContext
	if !strings.Contains(baseline, "wipnote plugin is active") {
		t.Fatalf("baseline lost the startup guidance: %q", baseline)
	}
	for _, source := range []string{"startup", "resume", "clear", "fork", ""} {
		got := sessionStartResultForSource(source, projectDir, canonGuardSession).AdditionalContext
		if got != baseline {
			t.Errorf("source %q changed the injected text:\n%s", source, got)
		}
	}

	empty := canonGuardProject(t)
	want := sessionStartResult(empty).AdditionalContext
	if got := sessionStartResultForSource("compact", empty, canonGuardSession).AdditionalContext; got != want {
		t.Errorf("compact with no active item must behave as today:\n%s", got)
	}
}

func TestPostCompact_ReturnsEmptyResultWithoutLog(t *testing.T) {
	projectDir := canonGuardProject(t)
	for _, trigger := range []string{"manual", "auto"} {
		ev := &CloudEvent{SessionID: canonGuardSession, CWD: projectDir, Trigger: trigger,
			CompactSummary: "summary after " + trigger, Harness: HarnessClaude}
		res, err := PostCompact(ev, projectDir)
		if err != nil || !reflect.DeepEqual(res, &HookResult{}) {
			t.Fatalf("PostCompact must never fail: %v %v", res, err)
		}
	}
	if _, err := os.Stat(sessionFile(projectDir, "compactions.ndjson")); !os.IsNotExist(err) {
		t.Fatalf("unexpected compaction log, stat error %v", err)
	}
}

func TestPostCompact_NeverFails(t *testing.T) {
	projectDir := canonGuardProject(t)
	if res, err := PostCompact(&CloudEvent{CWD: projectDir, Trigger: "auto"}, projectDir); err != nil || res == nil {
		t.Fatalf("no session id: want a result and no error, got %v %v", res, err)
	}
}

// Fixtures copied from https://code.claude.com/docs/en/hooks (PreCompact input,
// PostCompact input) and https://learn.chatgpt.com/docs/hooks (field names).
func TestCompactPayloadDecoding(t *testing.T) {
	const claudePre = `{
  "session_id": "abc123",
  "transcript_path": "/Users/.../.claude/projects/.../00893aaf-19fa-41d2-8238-13269b9b3ca0.jsonl",
  "cwd": "/Users/...",
  "hook_event_name": "PreCompact",
  "trigger": "manual",
  "custom_instructions": null
}`
	const claudePost = `{
  "session_id": "abc123",
  "transcript_path": "/Users/.../.claude/projects/.../00893aaf-19fa-41d2-8238-13269b9b3ca0.jsonl",
  "cwd": "/Users/...",
  "hook_event_name": "PostCompact",
  "trigger": "manual",
  "compact_summary": "Summary of the compacted conversation..."
}`
	const codexPre = `{"session_id":"abc123","cwd":"/work","hook_event_name":"PreCompact","turn_id":"turn-1","trigger":"auto"}`

	ev, err := ParseEventForHarness(HarnessClaude, []byte(claudePre))
	if err != nil || ev.Trigger != "manual" || ev.CustomInstructions != "" {
		t.Errorf("claude PreCompact: %+v %v", ev, err)
	}
	ev, err = ParseEventForHarness(HarnessClaude, []byte(`{"hook_event_name":"PreCompact","trigger":"manual","custom_instructions":"focus on the parser"}`))
	if err != nil || ev.CustomInstructions != "focus on the parser" {
		t.Errorf("claude PreCompact custom_instructions: %+v %v", ev, err)
	}
	ev, err = ParseEventForHarness(HarnessClaude, []byte(claudePost))
	if err != nil || ev.Trigger != "manual" || ev.CompactSummary != "Summary of the compacted conversation..." {
		t.Errorf("claude PostCompact: %+v %v", ev, err)
	}
	ev, err = ParseEventForHarness(HarnessCodex, []byte(codexPre))
	if err != nil || ev.Trigger != "auto" || ev.TurnID != "turn-1" {
		t.Errorf("codex PreCompact: %+v %v", ev, err)
	}
}

func TestPreCompactLimitsLongOpenActions(t *testing.T) {
	dir := claimProject(t)
	for i := range 9 {
		id := fmt.Sprintf("feat-%08x", i+1)
		notes := strings.Replace(exitNotes, "Run examples", strings.Repeat("x", 561), 1)
		item := briefItemHTML(id, "Parser", nil, "", notes)
		if err := os.WriteFile(filepath.Join(dir, ".wipnote", "features", id+".html"), []byte(item), 0644); err != nil {
			t.Fatal(err)
		}
		holdRoot(t, dir, ledgerTestSessionID, id, time.Minute)
	}
	if brief := BuildResumeBrief(dir, ledgerTestSessionID); len(brief) <= 4000 {
		t.Fatalf("fixture too short: %d bytes", len(brief))
	}
	got := PreCompact(resumeEvent(dir), dir)
	if len(got) > 4000 || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "Keep this work item state") {
		t.Fatalf("PreCompact returned %d bytes, want clipped summary", len(got))
	}
}
