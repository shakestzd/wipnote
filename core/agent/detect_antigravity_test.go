package agent

import "testing"

// bug-46edc37b: agy 1.5.19 sets ANTIGRAVITY_CONVERSATION_ID, and wipnote read
// only ANTIGRAVITY_SESSION_ID, so a claim made in an agy shell went to another
// session.
func TestHarnessNativeEnvSessionID_AntigravityConversationID(t *testing.T) {
	for _, k := range []string{"CLAUDE_CODE_ENTRYPOINT", "CLAUDECODE", "CLAUDE_CODE", "CODEX_THREAD_ID", "CODEX_SESSION_ID", "GEMINI_SESSION_ID", "ANTIGRAVITY_SESSION_ID"} {
		t.Setenv(k, "")
	}
	t.Setenv("WIPNOTE_HARNESS", "antigravity")
	t.Setenv("WIPNOTE_SESSION_ID", "inherited-parent-session")
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "conv-123")
	if got := HarnessNativeEnvSessionID(); got != "conv-123" {
		t.Errorf("HarnessNativeEnvSessionID = %q, want the conversation id", got)
	}

	// With no launcher stamp, the conversation id alone names the harness.
	t.Setenv("WIPNOTE_HARNESS", "")
	if got := DetectEnvHarness(); got != HarnessAntigravity {
		t.Errorf("DetectEnvHarness = %q, want antigravity", got)
	}

	// The older variable still works, and the current one wins.
	t.Setenv("ANTIGRAVITY_SESSION_ID", "old-456")
	if got := HarnessNativeEnvSessionID(); got != "conv-123" {
		t.Errorf("with both set = %q, want the conversation id", got)
	}
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "")
	if got := HarnessNativeEnvSessionID(); got != "old-456" {
		t.Errorf("with the older name only = %q, want old-456", got)
	}
}
