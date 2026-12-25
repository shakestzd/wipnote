package harness_test

import (
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/harness"
	"github.com/shakestzd/wipnote/core/hooks"
)

// Note: the harness-ID ↔ otel.Harness constant cross-check lives on the otel
// side (internal/otel/harness_bridge_test.go) so this package — destined for
// core/ — never imports otel. otel may import core/harness; core may not import
// otel.

// TestRegistry_HooksHarnessMatchesHooksConst verifies iota ordering alignment
// between internal/harness and internal/hooks.
func TestRegistry_HooksHarnessMatchesHooksConst(t *testing.T) {
	tests := []struct {
		harnessVal harness.HooksHarness
		hooksVal   hooks.Harness
		name       string
	}{
		{harness.HooksClaude, hooks.HarnessClaude, "Claude"},
		{harness.HooksCodex, hooks.HarnessCodex, "Codex"},
		{harness.HooksGemini, hooks.HarnessGemini, "Gemini"},
		{harness.HooksAntigravity, hooks.HarnessAntigravity, "Antigravity"},
	}

	for _, tt := range tests {
		if int(tt.harnessVal) != int(tt.hooksVal) {
			t.Errorf("%s: harness.Hooks%s=%d != hooks.Harness%s=%d",
				tt.name, tt.name, int(tt.harnessVal), tt.name, int(tt.hooksVal))
		}
	}
}

// TestCodexOtelEnv verifies that the Codex OtelEnv function injects only the
// wipnote session ID. Codex reads its exporter config solely from `-c otel.*`
// overrides, so the OTEL_* SDK env vars would be dead (and would leak into
// Codex's tool subprocesses).
func TestCodexOtelEnv(t *testing.T) {
	cfg := harness.Get("codex")
	if cfg == nil {
		t.Fatal("Get(\"codex\") returned nil")
	}
	if cfg.OtelEnv == nil {
		t.Fatal("Get(\"codex\").OtelEnv is nil — must be non-nil for Codex")
	}

	got := cfg.OtelEnv(9999, "sess-abc")
	want := []string{"WIPNOTE_OTEL_SESSION=sess-abc"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("OtelEnv(9999, \"sess-abc\") = %v, want %v", got, want)
	}
	for _, e := range got {
		if strings.HasPrefix(e, "OTEL_") {
			t.Errorf("Codex must not receive OTel SDK env vars (it ignores them): %q", e)
		}
	}
}

// TestRegistry_ClaudeOtelEnv_HasAllKeys verifies that claudeOtelEnv returns
// all 10 expected KEY=VALUE pairs with the endpoint pointing at the given port.
func TestRegistry_ClaudeOtelEnv_HasAllKeys(t *testing.T) {
	cfg := harness.Get("claude_code")
	if cfg == nil {
		t.Fatal("Get(\"claude_code\") returned nil")
	}
	if cfg.OtelEnv == nil {
		t.Fatal("Get(\"claude_code\").OtelEnv is nil")
	}

	got := cfg.OtelEnv(9999, "")
	if len(got) != 10 {
		t.Fatalf("OtelEnv(9999, \"\") returned %d entries, want 10; got %v", len(got), got)
	}

	wantPairs := []string{
		"CLAUDE_CODE_ENABLE_TELEMETRY=1",
		"CLAUDE_CODE_ENHANCED_TELEMETRY_BETA=1",
		"OTEL_METRICS_EXPORTER=otlp",
		"OTEL_LOGS_EXPORTER=otlp",
		"OTEL_TRACES_EXPORTER=otlp",
		"OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf",
		"OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:9999",
		"OTEL_LOG_TOOL_DETAILS=1",
		"OTEL_LOG_USER_PROMPTS=0",
		"OTEL_LOG_TOOL_CONTENT=0",
	}

	gotSet := make(map[string]bool, len(got))
	for _, kv := range got {
		gotSet[kv] = true
	}
	for _, want := range wantPairs {
		if !gotSet[want] {
			t.Errorf("OtelEnv(9999, \"\") missing %q; got %v", want, got)
		}
	}
}

// TestTokenEconomizerProtectedTools_CoversWorkflowTools pins the tools wipnote's
// workflow needs: TokenEconomizer's auto tool pruning must never deny them, or the
// question tool, task-step mirroring, delegation and skills stop working silently.
func TestTokenEconomizerProtectedTools_CoversWorkflowTools(t *testing.T) {
	got := map[string]bool{}
	for _, p := range strings.Split(harness.TokenEconomizerProtectedTools, ",") {
		if p != strings.TrimSpace(p) || p == "" {
			t.Fatalf("protect list entry %q has spaces or is empty", p)
		}
		got[p] = true
	}
	for _, want := range []string{"AskUserQuestion", "Agent", "Task*", "Skill", "ToolSearch", "SendMessage", "mcp__plugin_wipnote_*", "mcp__claude-in-chrome__*"} {
		if !got[want] {
			t.Errorf("TokenEconomizerProtectedTools missing %q: %s", want, harness.TokenEconomizerProtectedTools)
		}
	}
}

func TestAntigravityOtelEnvAt_AppendsRoutePath(t *testing.T) {
	got := strings.Join(harness.AntigravityOtelEnvAt(7777, "sid", "/s/sid"), "\n") + "\n"
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "GEMINI_TELEMETRY_OTLP_ENDPOINT"} {
		if want := k + "=http://127.0.0.1:7777/s/sid\n"; !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if def := strings.Join(harness.Get("antigravity_cli").OtelEnv(7777, "sid"), "\n") + "\n"; !strings.Contains(def, "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:7777\n") {
		t.Errorf("default env must stay path-free: %s", def)
	}
}
