package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// The fixtures are hook payloads recorded from agy 1.5.19, with paths and the
// conversation id replaced. bug-358991f1: the parser read the Gemini shape, so
// it saw no tool name and no session id, and no guard fired.

func readAgyFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParseAntigravityEvent_RecordedPreToolUse(t *testing.T) {
	ev, err := ParseEventForHarness(HarnessAntigravity, readAgyFixture(t, "agy-1.5.19-pretooluse.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"SessionID":      "11111111-2222-3333-4444-555555555555",
		"HookEventName":  "PreToolUse",
		"CWD":            "/work/project",
		"Model":          "gemini-4-neon-high",
		"ToolName":       "run_command",
		"ToolUseID":      "call_15556953467760600678",
		"Prompt":         "Run the shell command: touch third-probe.txt",
		"TranscriptPath": "/home/user/.gemini/antigravity-cli/brain/11111111-2222-3333-4444-555555555555/.system_generated/logs/transcript_full.jsonl",
	}
	got := map[string]string{
		"SessionID":      ev.SessionID,
		"HookEventName":  ev.HookEventName,
		"CWD":            ev.CWD,
		"Model":          ev.Model,
		"ToolName":       ev.ToolName,
		"ToolUseID":      ev.ToolUseID,
		"Prompt":         ev.Prompt,
		"TranscriptPath": ev.TranscriptPath,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %q, want %q", k, got[k], w)
		}
	}
	if !isShellTool(ev.ToolName) {
		t.Errorf("tool %q is not seen as a shell tool", ev.ToolName)
	}
	// The shell guards read the command through shellCommand. agy names it
	// CommandLine, so the parser must make it readable there.
	if cmd := shellCommand(ev.ToolInput); cmd != "touch third-probe.txt" {
		t.Errorf("shellCommand = %q, want the recorded CommandLine", cmd)
	}
	if ev.ToolInput["CommandLine"] != "touch third-probe.txt" {
		t.Errorf("the parser dropped agy's own CommandLine argument: %v", ev.ToolInput)
	}
}

func TestParseAntigravityEvent_RecordedStop(t *testing.T) {
	ev, err := ParseEventForHarness(HarnessAntigravity, readAgyFixture(t, "agy-1.5.19-stop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if ev.SessionID != "11111111-2222-3333-4444-555555555555" {
		t.Errorf("SessionID = %q, want the conversation id", ev.SessionID)
	}
	if ev.HookEventName != "Stop" {
		t.Errorf("HookEventName = %q, want Stop", ev.HookEventName)
	}
	if ev.ToolName != "" {
		t.Errorf("a Stop payload has no tool, got %q", ev.ToolName)
	}
}

// The Gemini-shaped payload still parses, so a session of an older agy keeps
// its tool name and session id.
func TestParseAntigravityEvent_OlderShapeStillParses(t *testing.T) {
	raw := []byte(`{"session_id":"s1","hook_event_name":"PreToolUse","cwd":"/w","model":"m",
		"tool":{"name":"run_command","input":{"command":"ls"}}}`)
	ev, err := ParseEventForHarness(HarnessAntigravity, raw)
	if err != nil {
		t.Fatal(err)
	}
	if ev.SessionID != "s1" || ev.HookEventName != "PreToolUse" || ev.ToolName != "run_command" || ev.Model != "m" {
		t.Errorf("older shape lost fields: %+v", ev)
	}
	if cmd := shellCommand(ev.ToolInput); cmd != "ls" {
		t.Errorf("shellCommand = %q, want ls", cmd)
	}
}
