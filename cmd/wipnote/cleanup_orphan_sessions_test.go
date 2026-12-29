package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanupOrphanPreservesHandoff(t *testing.T) {
	root := setupGateTestProject(t)
	dir := filepath.Join(root, ".wipnote", "sessions", "orphan")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-15 * 24 * time.Hour)
	for _, name := range []string{"events.ndjson", "handoff.md", ".index-offset", ""} {
		p := filepath.Join(dir, name)
		if name != "" {
			if err := os.WriteFile(p, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := runCleanupOrphanSessions(true, true); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"events.ndjson", ".index-offset"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s still present", name)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "handoff.md")); err != nil || string(b) != "keep" {
		t.Fatal(string(b), err)
	}
}
