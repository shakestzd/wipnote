package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/hooks"
)

// The config must be whole before its final name exists, so a hook never reads
// an empty or partial file.
func TestOrchestratorPublish_WholeFileThenName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orchestrator.json")
	published := false
	beforeConfigPublish = func(tmp string) {
		published = true
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("final name exists before publish, stat err=%v", err)
		}
		if data, err := os.ReadFile(tmp); err != nil || len(data) == 0 || filepath.Dir(tmp) != dir {
			t.Errorf("temp file %s not written in %s: %q err=%v", tmp, dir, data, err)
		}
	}
	t.Cleanup(func() { beforeConfigPublish = func(string) {} })
	cfg := hooks.OrchestratorConfig{Enabled: true, Mode: hooks.OrchestratorModeGuidance}
	if err := createOrchestratorConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	if got, ok := hooks.LoadOrchestratorConfig(dir); !published || !ok || got.Mode != "guidance" {
		t.Fatalf("published=%v config=%+v ok=%v, want a parsable guidance config", published, got, ok)
	}
	assertOnlyConfig(t, dir)
}

func TestOrchestratorPublish_ExistingBytesUnchanged(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orchestrator.json")
	const strict = `{"enabled":true,"mode":"strict"}`
	beforeConfigPublish = func(string) {
		if err := os.WriteFile(path, []byte(strict), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { beforeConfigPublish = func(string) {} })
	if err := createOrchestratorConfig(dir, hooks.OrchestratorConfig{Enabled: true}); err != nil {
		t.Fatalf("an existing config is not an error: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != strict {
		t.Fatalf("config = %q (err %v), want %q", got, err, strict)
	}
	assertOnlyConfig(t, dir)
}

func assertOnlyConfig(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "orchestrator.json" {
		t.Fatalf("dir holds %v (err %v), want only orchestrator.json", entries, err)
	}
}
