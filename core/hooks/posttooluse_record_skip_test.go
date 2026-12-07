package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A mod polls its page with ArtifactData every few seconds through
// $.tool.call, and Claude Code runs the record hook for each poll. The record
// hook must do no store work for those page data tools, and must still record
// an ordinary call (bug-1cd6a8aa).
func TestPostToolUseRecord_SkipsPageDataTools(t *testing.T) {
	h := newSplitDBHarness(t, "record-skip-001")
	mk := func(tool, id string) *CloudEvent {
		return &CloudEvent{SessionID: h.sessionID, CWD: h.projectDir, ToolName: tool, ToolUseID: id,
			ToolInput: map[string]any{}, ToolResult: map[string]any{"output": "ok"}, Harness: HarnessClaude}
	}
	skipped := map[string]string{
		"ArtifactData":                     "toolu_skip_data",
		"Artifact":                         "toolu_skip_artifact",
		"mcp__claude-artifacts__db_query":  "toolu_skip_db_query",
		"mcp__claude-artifacts__db_upsert": "toolu_skip_db_upsert",
	}
	for tool, id := range skipped {
		res, err := PostToolUseRecord(mk(tool, id))
		if err != nil || res == nil || !res.Continue {
			t.Errorf("%s: want continue result, got %+v, %v", tool, res, err)
		}
		if got := toolLogDone(t, h, id); got != "" {
			t.Errorf("%s: tool log completion = %q, want none", tool, got)
		}
		if strings.Contains(h.sessionHTML(t), toolCallEventID(h.sessionID, id)) {
			t.Errorf("%s: session HTML holds an entry, want none", tool)
		}
	}

	read := mk("Read", "toolu_keep_read")
	read.ToolInput = map[string]any{"file_path": "/tmp/x.go"}
	h.runPre(t, read)
	PostToolUseRecord(read)
	if got := toolLogDone(t, h, "toolu_keep_read"); got != "completed" {
		t.Errorf("Read: tool log completion = %q, want completed", got)
	}
	if !strings.Contains(h.sessionHTML(t), toolCallEventID(h.sessionID, "toolu_keep_read")) {
		t.Error("Read: session HTML entry missing")
	}
}

// Only the page data tools are skipped. Names close to them, and db_ tools on
// any other MCP server, are ordinary tools and still record.
func TestRecordSkipsTool_ExactNamesOnly(t *testing.T) {
	cases := map[string]bool{
		"ArtifactData":                     true,
		"Artifact":                         true,
		"mcp__claude-artifacts__db_query":  true,
		"mcp__claude-artifacts__db_upsert": true,
		"Read":                             false,
		"ArtifactDataX":                    false,
		"MyArtifact":                       false,
		"mcp__luladoc__db_query":           false,
		"mcp__postgres__db_execute":        false,
		"mcp__my-mod__db_upsert":           false,
		"mcp__claude-artifacts__post":      false,
		"mcp__claude-artifacts__dbquery":   false,
		"mcp__x__claude-artifacts__db_row": false,
		"":                                 false,
	}
	for tool, want := range cases {
		if got := recordSkipsTool(tool); got != want {
			t.Errorf("recordSkipsTool(%q) = %v, want %v", tool, got, want)
		}
	}
}

// The Claude manifest registers the record hook and the failure hook with the
// matcher the Go guard derives, so Claude Code starts no process for a
// skipped tool and the two lists cannot drift apart.
func TestManifestRecordMatcherExcludesSkippedTools(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "packages", "plugin-core", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Hooks struct {
			Events []struct {
				Handler string `json:"handler"`
				Matcher string `json:"matcher"`
			} `json:"events"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	want := `^(?!(?:ArtifactData|Artifact|mcp__claude-artifacts__db_\w+)$)`
	if RecordHookMatcher() != want {
		t.Errorf("RecordHookMatcher() = %q, want %q", RecordHookMatcher(), want)
	}
	for _, handler := range []string{"posttooluse-record", "posttooluse-failure"} {
		found := false
		for _, e := range m.Hooks.Events {
			if e.Handler == handler {
				found = true
				if e.Matcher != want {
					t.Errorf("manifest %s matcher = %q, want %q", handler, e.Matcher, want)
				}
			}
		}
		if !found {
			t.Errorf("manifest has no %s entry", handler)
		}
	}
}
