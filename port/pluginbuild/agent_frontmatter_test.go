package pluginbuild

import (
	"testing"
)

func TestAgentFrontmatterHarnessSupportAndTranslations(t *testing.T) {
	tests := []struct {
		field   string
		harness string
		want    bool
	}{
		{"color", "claude", true},
		{"color", "codex", false},
		{"effort", "claude", true},
		{"effort", "codex", false},
		{"effort", "antigravity", false},
		{"isolation", "claude", true},
		{"isolation", "codex", false},
		{"background", "claude", true},
		{"background", "antigravity", false},
		{"skills", "claude", true},
		{"skills", "codex", false},
		{"disallowedTools", "claude", true},
		{"disallowedTools", "antigravity", false},
		{"timeout_mins", "antigravity", true},
		{"timeout_mins", "claude", false},
		{"initialPrompt", "codex", true},
		{"initialPrompt", "antigravity", false},
	}
	for _, tt := range tests {
		_, got := harnessAgentFrontmatterAllowlist[tt.harness][tt.field]
		if got != tt.want {
			t.Fatalf("%s support for %s = %t, want %t", tt.harness, tt.field, got, tt.want)
		}
	}

	if got := agentFrontmatterOutputName("maxTurns", "antigravity"); got != "max_turns" {
		t.Fatalf("Antigravity maxTurns output name = %q, want max_turns", got)
	}
	if got := agentFrontmatterOutputName("maxTurns", "claude"); got != "maxTurns" {
		t.Fatalf("Claude maxTurns output name = %q, want maxTurns", got)
	}
}
