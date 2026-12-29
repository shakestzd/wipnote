package sessionledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func claudeTranscript(t *testing.T, home, folder, id string, age time.Duration) string {
	t.Helper()
	path := filepath.Join(home, ".claude", "projects", folder, id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
	return path
}

func ledgerText(t *testing.T, s *Store) string {
	t.Helper()
	b, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Claude names a project folder after the full project path, so the folder name
// holds the user name. The file name is enough to find the transcript.
func TestClaudePointerHidesProjectFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := testStore(t)
	want := claudeTranscript(t, home, "-Users-alice-proj", sidA, 0)
	claudeTranscript(t, home, "-Users-alice-old", sidA, time.Hour) // a session can move folders; the newest file counts
	open := func() {
		t.Helper()
		if _, err := s.Open(Record{SessionID: sidA, Harness: "claude", HarnessSessionID: sidA, TranscriptPath: want, TranscriptFromPayload: true, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	open()
	text := ledgerText(t, s)
	if strings.Contains(text, "alice") || !strings.Contains(text, `data-transcript-path="~/.claude/projects/*/`+sidA+`.jsonl"`) {
		t.Errorf("stored pointer:\n%s", text)
	}
	if got := mustGet(t, s, sidA).Transcript(); got != want {
		t.Errorf("Transcript() = %q, want %q", got, want)
	}

	before, err := os.Stat(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	open() // a replayed hook sends the full path again
	if after, err := os.Stat(s.Path()); err != nil || !os.SameFile(before, after) {
		t.Errorf("a replayed start rewrote the ledger: %v", err)
	}
}

func TestOldPointerRowStillReads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := testStore(t)
	want := claudeTranscript(t, home, "-Users-alice-proj", sidA, 0)
	row := `<tr id="` + sidA + `" data-session-id="` + sidA + `" data-harness="claude"` +
		` data-harness-session-id="/mock/-Users-alice-/` + sidA + `"` +
		` data-transcript-path="~/.claude/projects/-Users-alice-proj/` + sidA + `.jsonl"` +
		` data-project="." data-start="2026-12-29T10:00:00.000000000Z" data-end="" data-end-source=""></tr>` + "\n"
	if err := os.MkdirAll(filepath.Dir(s.Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(), []byte(ledgerHeader+row+ledgerFooter), 0o600); err != nil {
		t.Fatal(err)
	}
	r := mustGet(t, s, sidA)
	if r.Transcript() != want || r.HarnessSessionID != sidA {
		t.Errorf("old row = %q, id %q, want %q, id %q", r.Transcript(), r.HarnessSessionID, want, sidA)
	}
	if err := s.Close(sidA, time.Now()); err != nil {
		t.Fatal(err)
	}
	if text := ledgerText(t, s); strings.Contains(text, "alice") {
		t.Errorf("a rewrite kept the user name:\n%s", text)
	}
	if got := mustGet(t, s, sidA).Transcript(); got != want {
		t.Errorf("after the rewrite Transcript() = %q, want %q", got, want)
	}
}

// The ledger does not store a path outside the home folder, so the harness's own
// folder setting is what finds such a transcript again.
func TestTranscriptInAConfiguredHarnessFolder(t *testing.T) {
	for harness, c := range map[string]struct{ env, rel string }{
		"claude": {"CLAUDE_CONFIG_DIR", filepath.Join("projects", "-work-proj", sidA+".jsonl")},
		"codex":  {"CODEX_HOME", filepath.Join("sessions", "2026", "12", "29", "rollout-x-"+sidA+".jsonl")},
	} {
		t.Run(harness, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := t.TempDir()
			t.Setenv(c.env, dir)
			want := filepath.Join(dir, c.rel)
			if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(want, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			s := testStore(t)
			if _, err := s.Open(Record{SessionID: sidA, Harness: harness, HarnessSessionID: sidA, TranscriptPath: want, TranscriptFromPayload: true, StartedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if text := ledgerText(t, s); strings.Contains(text, dir) {
				t.Errorf("the ledger stores the host path:\n%s", text)
			}
			if got := mustGet(t, s, sidA).Transcript(); got != want {
				t.Errorf("Transcript() = %q, want %q", got, want)
			}
		})
	}
}
