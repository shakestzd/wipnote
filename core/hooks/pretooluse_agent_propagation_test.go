package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRewriteWipnoteClaimCommandsForAgent(t *testing.T) {
	const start = "wipnote feature start feat-1234"
	const mark = "WIPNOTE_AGENT_ID=impl-graph "
	// An empty want means the command must come back unchanged.
	for _, tc := range []struct{ name, cmd, agent, want string }{
		{"simple", start, "impl-graph", mark + start},
		{"chained", start + " && echo started", "impl-graph", mark + start + " && echo started"},
		{"not first in chain", "cd /tmp && wipnote bug complete bug-abcd1234", "impl-graph",
			"cd /tmp && " + mark + "wipnote bug complete bug-abcd1234"},
		{"every segment", start + " && " + start, "impl-graph", mark + start + " && " + mark + start},
		{"path to binary", "/usr/local/bin/" + start, "impl-graph", mark + "/usr/local/bin/" + start},
		{"leading env var", "FOO=bar " + start, "impl-graph", "FOO=bar " + mark + start},
		{"quoted string", `echo "` + start + `"`, "impl-graph", ""},
		{"comment line", "# " + start + "\nwipnote feature list", "impl-graph", ""},
		{"trailing comment", "echo done # wipnote bug complete bug-abcd1234", "impl-graph", ""},
		{"heredoc", "cat <<'EOF'\n" + start + "\nEOF", "impl-graph", ""},
		{"empty agent id", start, "", ""},
		{"empty command", "", "impl-graph", ""},
		{"feature list", "wipnote feature list", "impl-graph", ""},
		{"feature show", "wipnote feature show feat-1234", "impl-graph", ""},
		{"status", "wipnote status", "impl-graph", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := rewriteWipnoteClaimCommandsForAgent(tc.cmd, tc.agent)
			want, wantOK := tc.want, tc.want != ""
			if !wantOK {
				want = tc.cmd
			}
			if got != want || ok != wantOK {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, want, wantOK)
			}
		})
	}
}

// TestApplyClaimAgentPropagation_FullFieldPreservation asserts updatedInput
// carries every original tool_input field forward unchanged except command —
// updatedInput REPLACES the input rather than merging, so dropping a field
// here would silently change the tool call's behaviour (bug-190950e0 review
// note).
func TestApplyClaimAgentPropagation_FullFieldPreservation(t *testing.T) {
	event := &CloudEvent{
		ToolName: "Bash",
		AgentID:  "impl-graph",
		ToolInput: map[string]any{
			"command":           "wipnote feature start feat-1234",
			"description":       "Start the feature",
			"timeout":           float64(120000),
			"run_in_background": false,
		},
	}
	result := &HookResult{}
	applyClaimAgentPropagation(event, result)

	if result.HookSpecificOutput == nil {
		t.Fatalf("expected HookSpecificOutput to be set")
	}
	if result.HookSpecificOutput.HookEventName != "PreToolUse" {
		t.Fatalf("expected hookEventName PreToolUse, got %q", result.HookSpecificOutput.HookEventName)
	}
	updated := result.HookSpecificOutput.UpdatedInput
	if updated == nil {
		t.Fatalf("expected UpdatedInput to be set")
	}
	wantCommand := "WIPNOTE_AGENT_ID=impl-graph wipnote feature start feat-1234"
	if updated["command"] != wantCommand {
		t.Fatalf("command = %v, want %v", updated["command"], wantCommand)
	}
	if updated["description"] != "Start the feature" {
		t.Fatalf("description not preserved: %v", updated["description"])
	}
	if updated["timeout"] != float64(120000) {
		t.Fatalf("timeout not preserved: %v", updated["timeout"])
	}
	if updated["run_in_background"] != false {
		t.Fatalf("run_in_background not preserved: %v", updated["run_in_background"])
	}
	if len(updated) != len(event.ToolInput) {
		t.Fatalf("field count changed: got %d fields, want %d", len(updated), len(event.ToolInput))
	}
}

func TestApplyClaimAgentPropagation_EmptyAgentIDNoOp(t *testing.T) {
	event := &CloudEvent{
		ToolName:  "Bash",
		AgentID:   "",
		ToolInput: map[string]any{"command": "wipnote feature start feat-1234"},
	}
	result := &HookResult{}
	applyClaimAgentPropagation(event, result)
	if result.HookSpecificOutput != nil {
		t.Fatalf("expected no HookSpecificOutput when AgentID is empty (root session), got %+v", result.HookSpecificOutput)
	}
}

func TestApplyClaimAgentPropagation_NonBashToolNoOp(t *testing.T) {
	event := &CloudEvent{
		ToolName:  "Edit",
		AgentID:   "impl-graph",
		ToolInput: map[string]any{"command": "wipnote feature start feat-1234"},
	}
	result := &HookResult{}
	applyClaimAgentPropagation(event, result)
	if result.HookSpecificOutput != nil {
		t.Fatalf("expected no HookSpecificOutput for a non-Bash tool, got %+v", result.HookSpecificOutput)
	}
}

func TestApplyClaimAgentPropagation_NonMatchingCommandNoOp(t *testing.T) {
	event := &CloudEvent{
		ToolName:  "Bash",
		AgentID:   "impl-graph",
		ToolInput: map[string]any{"command": "go test ./..."},
	}
	result := &HookResult{}
	applyClaimAgentPropagation(event, result)
	if result.HookSpecificOutput != nil {
		t.Fatalf("expected no HookSpecificOutput for an unrelated command, got %+v", result.HookSpecificOutput)
	}
}

// TestApplyClaimAgentPropagation_ResolvesRealAgentIDNotRoot is the assertion
// this bug was missing: it doesn't just check the rewritten string looks
// right, it actually executes it through a shell (as Claude Code would) with
// a stub `wipnote` on PATH that reports what
// dbpkg.NormaliseAgentID(os.Getenv("WIPNOTE_AGENT_ID")) would resolve to, and
// asserts the result is the real agent id — not empty, and not the
// __root__ sentinel it collapses to today.
func TestApplyClaimAgentPropagation_ResolvesRealAgentIDNotRoot(t *testing.T) {
	binDir := t.TempDir()
	stub := "#!/bin/sh\nif [ -z \"$WIPNOTE_AGENT_ID\" ]; then echo __root__; else echo \"$WIPNOTE_AGENT_ID\"; fi\n"
	stubPath := filepath.Join(binDir, "wipnote")
	if err := os.WriteFile(stubPath, []byte(stub), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}

	event := &CloudEvent{
		ToolName: "Bash",
		AgentID:  "impl-graph",
		ToolInput: map[string]any{
			"command": "wipnote feature start feat-1234 && echo done",
		},
	}
	result := &HookResult{}
	applyClaimAgentPropagation(event, result)
	if result.HookSpecificOutput == nil || result.HookSpecificOutput.UpdatedInput == nil {
		t.Fatalf("expected a rewrite for this command")
	}
	rewrittenCmd, _ := result.HookSpecificOutput.UpdatedInput["command"].(string)

	cmd := exec.Command("sh", "-c", rewrittenCmd)
	cmd.Env = []string{"PATH=" + binDir}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running rewritten command failed: %v (output: %s)", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) == 0 {
		t.Fatalf("no output from rewritten command")
	}
	resolved := lines[0]
	if resolved == "__root__" || resolved == "" {
		t.Fatalf("resolved agent id collapsed to %q, want the real agent id %q", resolved, event.AgentID)
	}
	if resolved != event.AgentID {
		t.Fatalf("resolved agent id = %q, want %q", resolved, event.AgentID)
	}
	if strings.TrimSpace(strings.Join(lines[1:], "\n")) != "done" {
		t.Fatalf("chained && command did not run: output = %q", out)
	}
}

func TestRewriteAgentTaskCommands(t *testing.T) {
	for _, args := range []string{"bug create title -- --start", "track create title # --start", "feature create 'new work' --start", "bug create --start title", "spike create title --start=true", "track create title --start", "track start T", "track complete T", "task list", "who", "who --json"} {
		cmd := "wipnote " + args
		if got, ok := rewriteWipnoteClaimCommandsForAgent(cmd, "child"); !ok || got != "WIPNOTE_AGENT_ID=child "+cmd {
			t.Errorf("missed %s", cmd)
		}
	}
	for _, args := range []string{"track show T", "track reopen T", "feature create 'title --start here'", "feature create title --start=false", "tasks list", "plan start P"} {
		cmd := "wipnote " + args
		if got, ok := rewriteWipnoteClaimCommandsForAgent(cmd, "child"); ok || got != cmd {
			t.Errorf("changed %s", cmd)
		}
	}
}

func TestRewriteClaimArguments(t *testing.T) {
	for _, cmd := range []string{
		"wipnote feature create '#123 Fix pagination' --standalone hotfix --start",
		"wipnote --project-dir \"$PWD\" task list",
		"wipnote --project-dir='/two words' who",
		"wipnote feature --project-dir \"$PWD\" start feat-example",
		"wipnote task --project-dir=. list",
		"wipnote feature --project-dir=. create Title --start",
	} {
		if got, ok := rewriteWipnoteClaimCommandsForAgent(cmd, "child"); !ok || got != "WIPNOTE_AGENT_ID=child "+cmd {
			t.Errorf("missed %s", cmd)
		}
	}
}

func TestRewriteEscapedShellText(t *testing.T) {
	for _, literal := range []string{
		"printf '%s\\n' \"Try \\\"one; wipnote who --json; two\\\"\"",
		"echo one\\; wipnote who",
		"echo '\\'",
	} {
		got, _ := rewriteWipnoteClaimCommandsForAgent(literal+"; wipnote who", "child")
		if got != literal+"; WIPNOTE_AGENT_ID=child wipnote who" {
			t.Errorf("got %s", got)
		}
	}
}
