package session

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewResumeOverrides(t *testing.T) {
	o := SpawnOptions{Harness: HarnessCodex, ResumedFrom: "old", Flags: []string{"--profile", "wipnote-worker-abcdef"}}
	if err := checkExtra(o); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"profile=other", "profiles.other.model='x'", "plugins.x.enabled=true", "mcp_servers.chat.enabled=true"} {
		o.Flags = []string{"-c", raw}
		o.oldFlags = nil
		if err := checkExtra(o); err == nil {
			t.Errorf("inherited %s accepted", raw)
		}
		o.oldFlags, o.Flags = o.Flags, nil
		if err := checkExtra(o); err == nil || !strings.Contains(err.Error(), "delegate spawn") || !strings.Contains(err.Error(), "without --resume") {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestReviewMergedFeatures(t *testing.T) {
	home, system, parent, child := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	path := filepath.Join(home, "config.toml")
	sys := filepath.Join(system, "config.toml")
	writeJSON(t, sys, "[features]\nhooks=false\nplugins=false\n[mcp_servers.central]\ncommand='true'")
	writeJSON(t, path, "[features]\nhooks=true\nplugins=true")
	writeJSON(t, filepath.Join(parent, ".codex/config.toml"), "[features]\nhooks=false\nplugins=false")
	writeJSON(t, filepath.Join(child, ".codex/config.toml"), "[features]\nhooks=true\nplugins=true")
	for _, dirs := range [][]string{nil, {child, parent}} {
		if _, err := WriteContainerCodexLayer(path, `{"mcp":["central"]}`, sys, dirs); err != nil {
			t.Error(err)
		}
	}
}
