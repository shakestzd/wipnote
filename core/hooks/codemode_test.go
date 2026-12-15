package hooks

import (
	"strings"
	"testing"
	"time"
)

func TestIsCodeModeInnerCall(t *testing.T) {
	tests := map[string]bool{
		"repl_a8aa7169-205a-4d1a-aaae-e00021faba74": true,
		"toolu_cc_01abc":                 true,
		"toolu_019sf6idKCNNim8FosD7UE8e": false,
		"toolu_plugin_9fcd8182":          false,
		"":                               false,
	}
	for id, want := range tests {
		if got := isCodeModeInnerCall(id); got != want {
			t.Errorf("isCodeModeInnerCall(%q) = %v, want %v", id, got, want)
		}
	}
}

// The order below is the order a captured Code Mode session sent its hooks:
// REPL start, inner starts and completions, REPL completion.
func TestOpenCodeModeScript(t *testing.T) {
	dir, sid := t.TempDir(), "sess-1"
	if got := openCodeModeScript(dir, sid, ""); got != "" {
		t.Fatalf("no log: got %q, want no parent", got)
	}
	appendCanonicalToolEvent(dir, sid, canonicalToolEvent{Tool: "Bash", ID: "ev-bash", TS: 1})
	if got := openCodeModeScript(dir, sid, ""); got != "" {
		t.Fatalf("no REPL call: got %q, want no parent", got)
	}
	appendCanonicalToolEvent(dir, sid, canonicalToolEvent{Tool: "REPL", ID: "ev-repl-1", TS: 2})
	if got := openCodeModeScript(dir, sid, ""); got != "ev-repl-1" {
		t.Fatalf("open script: got %q, want ev-repl-1", got)
	}
	if got := openCodeModeScript(dir, sid, "agent-7"); got != "" {
		t.Fatalf("another agent's script: got %q, want no parent", got)
	}
	appendToolCompletion(dir, sid, "ev-repl-1", "completed")
	if got := openCodeModeScript(dir, sid, ""); got != "" {
		t.Fatalf("finished script: got %q, want no parent", got)
	}
	appendCanonicalToolEvent(dir, sid, canonicalToolEvent{Tool: "REPL", ID: "ev-repl-2", TS: 3})
	if got := openCodeModeScript(dir, sid, ""); got != "ev-repl-2" {
		t.Fatalf("second script: got %q, want ev-repl-2", got)
	}
}

func TestRecordEventLinksInnerCallToScript(t *testing.T) {
	dir, sid := t.TempDir(), "sess-2"
	ctx := &toolUseContext{ProjectDir: dir, SessionID: sid}
	script := &CloudEvent{ToolName: "REPL", ToolUseID: "toolu_script", ToolInput: map[string]any{"code": "1"}}
	inner := &CloudEvent{ToolName: "Bash", ToolUseID: "repl_inner", ToolInput: map[string]any{"command": "ls"}}
	direct := &CloudEvent{ToolName: "Bash", ToolUseID: "toolu_direct", ToolInput: map[string]any{"command": "ls"}}
	for _, ev := range []*CloudEvent{script, inner, direct} {
		if _, err := recordEventAndAllow(ev, ctx); err != nil {
			t.Fatalf("recordEventAndAllow(%s): %v", ev.ToolUseID, err)
		}
	}
	scriptID := toolCallEventID(sid, "toolu_script")
	if got := recordedToolParent(dir, sid, toolCallEventID(sid, "repl_inner")); got != scriptID {
		t.Errorf("inner call parent = %q, want the script %q", got, scriptID)
	}
	if got := recordedToolParent(dir, sid, toolCallEventID(sid, "toolu_direct")); got != "" {
		t.Errorf("direct call parent = %q, want none", got)
	}
	if got := recordedToolParent(dir, sid, scriptID); got != "" {
		t.Errorf("script parent = %q, want none", got)
	}
}

func TestSessionEventLIParent(t *testing.T) {
	ev := SessionEvent{Timestamp: time.Unix(0, 0), ToolName: "Bash", Success: true, EventID: "e1"}
	if li := sessionEventLI(ev); strings.Contains(li, "data-parent") {
		t.Errorf("entry with no parent has data-parent: %s", li)
	}
	ev.ParentEventID = "e0"
	if li := sessionEventLI(ev); !strings.Contains(li, ` data-parent="e0"`) {
		t.Errorf("entry lacks data-parent=\"e0\": %s", li)
	}
}

// Claude Code's docs say a script's command in a folder reaches the hook as
// `cd 'app' && git push`. The bare-cd guard cannot tell that prefix from one
// the model wrote, so it leaves calls from code alone.
func TestCheckBashCwdGuardCodeMode(t *testing.T) {
	cmd := map[string]any{"command": "cd 'app' && git push"}
	if got := checkBashCwdGuard(&CloudEvent{ToolName: "Bash", ToolUseID: "repl_x", ToolInput: cmd}); got != "" {
		t.Errorf("call from code blocked: %s", got)
	}
	if got := checkBashCwdGuard(&CloudEvent{ToolName: "Bash", ToolUseID: "toolu_x", ToolInput: cmd}); got == "" {
		t.Error("direct bare cd allowed, want block")
	}
}
