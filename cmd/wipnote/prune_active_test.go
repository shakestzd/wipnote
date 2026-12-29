package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

// Every command and daemon pass must tell retention which session is live.
func TestRetentionPassesKeepActiveSession(t *testing.T) {
	for name, pass := range map[string]func(dir string) error{
		"prune":  func(string) error { return runPrune(&cobra.Command{}, false) },
		"daemon": func(dir string) error { runRetentionPass(context.Background(), dir); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(setupGateTestProject(t), ".wipnote")
			old := time.Now().Add(-40 * 24 * time.Hour)
			for _, sid := range []string{"live", "ended"} {
				sess := filepath.Join(dir, "sessions", sid)
				if err := os.MkdirAll(sess, 0o755); err != nil {
					t.Fatal(err)
				}
				for file, body := range map[string]string{"events.ndjson": "{}\n", ".index-offset": "3"} {
					if err := os.WriteFile(filepath.Join(sess, file), []byte(body), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Chtimes(filepath.Join(sess, "events.ndjson"), old, old); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, ".active-session"), []byte(`{"session_id":"live"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := pass(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, "sessions", "live", "events.ndjson")); err != nil {
				t.Errorf("the active session lost its events: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "sessions", "ended", "events.ndjson")); !os.IsNotExist(err) {
				t.Errorf("the ended session still has its events: %v", err)
			}
		})
	}
}

func TestPruneHelpKeepsSessionFolder(t *testing.T) {
	for _, cmd := range []*cobra.Command{pruneCmd(), sessionPruneCmd(), sessionArchiveCmd()} {
		text := strings.Join(strings.Fields(cmd.Long), " ")
		for _, stale := range []string{"removing session directories", "remove the live session directory", "live session dir removed"} {
			if strings.Contains(text, stale) {
				t.Errorf("%s help still says %q", cmd.Name(), stale)
			}
		}
		if !strings.Contains(text, "page and handoff stay") {
			t.Errorf("%s help does not say that the page and handoff stay", cmd.Name())
		}
	}
}

func TestSessionArchiveWithoutTelemetry(t *testing.T) {
	dir := filepath.Join(setupGateTestProject(t), ".wipnote", "sessions", "quiet")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "handoff.md"), []byte("go on"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		out := captureStdout(t, func() {
			if err := runSessionArchive("quiet", dryRun); err != nil {
				t.Error(err)
			}
		})
		if strings.Contains(out, "Archived") || strings.Contains(out, "Would archive") || !strings.Contains(out, "no telemetry") {
			t.Errorf("dry run %v printed %q", dryRun, out)
		}
	}
}

// Retention skips a session whose events are not all indexed. The commands
// check that first, but a session can write one more event in between.
func TestArchiveCommandsReportSkippedSession(t *testing.T) {
	dir := filepath.Join(setupGateTestProject(t), ".wipnote")
	var targets []pruneCandidate
	for sid, offset := range map[string]string{"behind": "1", "ready": "3"} {
		sess := filepath.Join(dir, "sessions", sid)
		if err := os.MkdirAll(sess, 0o755); err != nil {
			t.Fatal(err)
		}
		for file, body := range map[string]string{"events.ndjson": "{}\n", ".index-offset": offset} {
			if err := os.WriteFile(filepath.Join(sess, file), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		targets = append(targets, pruneCandidate{sessionID: sid, size: 3})
	}
	var err error
	out := captureStdout(t, func() { err = archiveAndReport(dir, "behind") })
	if err == nil || strings.Contains(out, "Archived") {
		t.Errorf("skipped session: printed %q, err %v", out, err)
	}
	pruned, reclaimed, errs := applyPrune(dir, targets)
	if pruned != 1 || reclaimed != 3 || len(errs) != 1 || !strings.Contains(errs[0].Error(), "behind") {
		t.Errorf("pruned %d, reclaimed %d, errors %v, want only the ready session", pruned, reclaimed, errs)
	}
}
