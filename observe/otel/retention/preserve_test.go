package retention

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRetentionPreservesSessionFiles(t *testing.T) {
	for _, mode := range []string{"prune", "missing-events"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "sessions", "old")
			now := time.Now()
			mkSession(t, root, "old", "{}\n", 3, now.Add(-40*24*time.Hour))
			keep := map[string]string{
				"handoff.md": "continue", "cold-prompt.md": "resume",
				"session-end.ndjson": "{}\n", "tool-events.ndjson": "[]\n",
			}
			if mode == "missing-events" {
				if err := os.Remove(filepath.Join(dir, "events.ndjson")); err != nil {
					t.Fatal(err)
				}
				keep[".index-offset"] = "3"
			}
			for name, body := range keep {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "prune" {
				if _, err := sweepNDJSON(root, Config{NDJSONRetainDays: 30}, false, sweepEnv{now: now}); err != nil {
					t.Fatal(err)
				}
				for _, name := range []string{"events.ndjson", ".index-offset"} {
					if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
						t.Errorf("expected %s removed, got %v", name, err)
					}
				}
			} else if _, err := ArchiveSession(root, "old", false); err != nil {
				t.Fatal(err)
			}
			for name, body := range keep {
				if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != body {
					t.Errorf("%s: got %q, %v, want %q", name, got, err, body)
				}
			}
		})
	}
}
