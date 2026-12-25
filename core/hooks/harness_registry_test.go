package hooks

import (
	"testing"

	"github.com/shakestzd/wipnote/core/harness"
)

// TestDetectHarness_FromRegistry_GeminiAllEvents verifies all Gemini-native
// hook_event_name values are classified as HarnessGemini via registry lookup.
func TestDetectHarness_FromRegistry_GeminiAllEvents(t *testing.T) {
	cfg := harness.Get("gemini_cli")
	if cfg == nil {
		t.Fatal("harness.Get(\"gemini_cli\") returned nil; registry not initialized")
	}
	if len(cfg.HookEventNames) == 0 {
		t.Fatal("Gemini registry entry has no HookEventNames; registry_gemini.go may be incomplete")
	}

	for _, eventName := range cfg.HookEventNames {
		eventName := eventName
		t.Run(eventName, func(t *testing.T) {
			payload := []byte(`{"session_id":"s","cwd":"/","hook_event_name":"` + eventName + `"}`)
			got := detectHarnessWithEnv(payload, noClaudeEnv)
			if got != HarnessGemini {
				t.Errorf("detectHarnessWithEnv(hook_event_name=%q) = %v, want HarnessGemini", eventName, got)
			}
		})
	}
}
