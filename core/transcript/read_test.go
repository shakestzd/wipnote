package transcript_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/transcript"
)

func fixture(t *testing.T, harness, records string) transcript.Totals {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(records), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := transcript.Read(harness, path)
	if err != nil || !got.Available {
		t.Fatalf("Read = %+v, %v", got, err)
	}
	return got
}

func check(t *testing.T, got transcript.Totals, models map[string]transcript.Tokens, calls, failed int) {
	t.Helper()
	if !reflect.DeepEqual(got.ByModel, models) || got.ToolCalls != calls || got.FailedToolCalls != failed ||
		got.First.Format(time.RFC3339) != "2026-01-01T00:00:00Z" || got.Last.Format(time.RFC3339) != "2026-01-01T00:01:00Z" {
		t.Fatalf("unexpected totals: %+v", got)
	}
}

func TestClaude(t *testing.T) {
	got := fixture(t, "claude", `{"type":"user","timestamp":"2026-01-01T00:00:00Z"}
{"type":"assistant","message":{"id":"1","model":"a","usage":{"input_tokens":4,"output_tokens":2,"cache_read_input_tokens":5,"cache_creation_input_tokens":3},"content":[{"type":"tool_use","id":"x"}]}}
{"type":"assistant","message":{"id":"1","model":"a","usage":{"input_tokens":4,"output_tokens":2},"content":[{"type":"tool_use","id":"y"}]}}
{"type":"assistant","message":{"id":"2","model":"a","usage":{"output_tokens":1}}}
{"type":"assistant","message":{"model":"b","usage":{"input_tokens":7}}}
{"type":"user","timestamp":"2026-01-01T00:01:00Z","message":{"content":[{"type":"tool_result","is_error":true},{"type":"tool_result","is_error":false}]}}`)
	check(t, got, map[string]transcript.Tokens{"a": {Input: 4, Output: 3, CacheRead: 5, CacheCreation: 3}, "b": {Input: 7}}, 2, 1)
}

func TestCodex(t *testing.T) {
	got := fixture(t, "codex", `{"type":"session_meta","timestamp":"2026-01-01T00:00:00Z"}
{"type":"token_usage_record","payload":{"model":"a","usage":{"input_tokens":11,"cached_input_tokens":4,"cache_write_input_tokens":2,"output_tokens":7,"reasoning_output_tokens":3}}}
{"type":"response_item","payload":{"type":"custom_tool_call"}}
{"type":"response_item","payload":{"type":"function_call"}}
{"type":"response_item","payload":{"type":"function_call_output"}}
{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","status":"failed","exit_code":1}}}
{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","status":"completed","exit_code":0}}}
{"type":"event_msg","timestamp":"2026-01-01T00:01:00Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":11}}}}`)
	check(t, got, map[string]transcript.Tokens{"a": {Input: 7, CacheRead: 4, CacheCreation: 2, Output: 7}}, 2, 1)
}

func TestCodexSnapshots(t *testing.T) {
	got := fixture(t, "codex", `{"type":"turn_context","payload":{"model":"a"}}
{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":6}}}}
{"type":"turn_context","payload":{"model":"b"}}
{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":9}}}}`)
	if !reflect.DeepEqual(got.ByModel, map[string]transcript.Tokens{"a": {Input: 6}, "b": {Input: 3}}) {
		t.Fatal(got)
	}
}

func TestAntigravity(t *testing.T) {
	got := fixture(t, "antigravity", `{"type":"USER_INPUT","created_at":"2026-01-01T00:00:00Z"}
{"type":"PLANNER_RESPONSE","model":"a","input_tokens":3,"cache_read_tokens":9,"output_tokens":4,"tool_calls":[{},{},{}]}
{"type":"GENERIC","status":"ERROR","exit_code":1}
{"type":"GENERIC","status":"DONE","exit_code":2}
{"type":"GENERIC","status":"DONE","created_at":"2026-01-01T00:01:00Z"}`)
	check(t, got, map[string]transcript.Tokens{"a": {Input: 3, CacheRead: 9, Output: 4}}, 3, 2)
}

func TestMissing(t *testing.T) {
	for _, name := range []string{"claude", "codex", "antigravity"} {
		got, err := transcript.Read(name, filepath.Join(t.TempDir(), "gone"))
		if got.Available || err != nil {
			t.Fatal(got, err)
		}
	}
}

func TestReadErrors(t *testing.T) {
	for _, name := range []string{"unknown", "claude"} {
		if _, err := transcript.Read(name, t.TempDir()); err == nil {
			t.Fatal(name)
		}
	}
}

func TestTruncatedDuplicate(t *testing.T) {
	for h, line := range map[string]string{
		"claude":      `{"type":"assistant","message":{"model":"a","usage":{"input_tokens":7}}}`,
		"codex":       `{"type":"token_usage_record","payload":{"model":"a","usage":{"input_tokens":7}}}`,
		"antigravity": `{"type":"PLANNER_RESPONSE","model":"a","input_tokens":7}`,
	} {
		if got := fixture(t, h, line+"\n"+line[:len(line)-1]); got.ByModel["a"].Input != 7 {
			t.Error(h, got)
		}
	}
}

func TestSkipOversizedLine(t *testing.T) {
	line := `{"type":"PLANNER_RESPONSE","model":"a","input_tokens":7}`
	got := fixture(t, "antigravity", line+strings.Repeat(" ", 64<<20)+"\n"+line)
	if got.ByModel["a"].Input != 7 {
		t.Fatal(got)
	}
}
