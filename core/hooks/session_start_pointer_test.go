package hooks

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/sessionledger"
)

func TestSessionStartTranscriptPointer(t *testing.T) {
	const id = ledgerTestSessionID
	for _, tc := range []struct {
		name      string
		harness   Harness
		tag, file string
		payload   bool
	}{
		{"payload", HarnessClaude, "claude", "custom/a&b.jsonl", true},
		{"claude", HarnessClaude, "claude", ".claude/projects/-work-my-repo/" + id + ".jsonl", false},
		{"codex", HarnessCodex, "codex", ".codex/sessions/2025/02/03/rollout-2025-02-03T04-05-06-" + id + ".jsonl", false},
		{"antigravity", HarnessAntigravity, "antigravity", ".gemini/antigravity-cli/brain/" + id + "/.system_generated/logs/transcript.jsonl", false},
		{"missing", HarnessCodex, "codex", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, home := newLedgerHookProject(t), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("WIPNOTE_HARNESS", "")
			e := &CloudEvent{SessionID: id, Harness: tc.harness, CWD: "/work/my_repo"}
			want := ""
			if tc.file != "" {
				want = filepath.Join(home, tc.file)
				if err := os.MkdirAll(filepath.Dir(want), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(want, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if tc.payload {
					e.TranscriptPath = want
				}
			}
			if _, err := SessionStart(e, dir); err != nil {
				t.Fatal(err)
			}
			rows := ledgerRows(t, dir)
			if len(rows) != 1 || rows[0].Harness != tc.tag || rows[0].HarnessSessionID != id || rows[0].Transcript() != want {
				t.Fatalf("rows = %+v, want %s %s %q", rows, tc.tag, id, want)
			}
		})
	}
}

func TestSessionStartLegacyPointer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := newLedgerHookProject(t)
	store := sessionledger.NewStore(filepath.Join(dir, ".wipnote"))
	if _, err := store.Ensure(sessionledger.Record{SessionID: ledgerTestSessionID, StartedAt: time.Now(), Harness: "claude", ProjectDir: "/"}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".claude/projects/-", ledgerTestSessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rows := ledgerRows(t, dir)
	if len(rows) != 1 || rows[0].Transcript() != want || rows[0].HarnessSessionID != "" {
		t.Fatalf("legacy rows: %+v", rows)
	}
	e := &CloudEvent{SessionID: ledgerTestSessionID, TranscriptPath: filepath.Join(home, "custom/file.jsonl")}
	if _, err := SessionStart(e, dir); err != nil {
		t.Fatal(err)
	}
	rows = ledgerRows(t, dir)
	if len(rows) != 1 || rows[0].TranscriptPath != filepath.Join(home, "custom/file.jsonl") || rows[0].HarnessSessionID != ledgerTestSessionID {
		t.Fatalf("updated rows: %+v", rows)
	}
}

func TestSessionEndKeepsPointerOnly(t *testing.T) {
	for _, mode := range []string{"live", "cancelled", "resumed"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			path := filepath.Join(home, "data.jsonl")
			dir := newLedgerHookProject(t)
			store := sessionledger.NewStore(filepath.Join(dir, ".wipnote"))
			event := &CloudEvent{SessionID: ledgerTestSessionID}
			if _, err := store.Open(sessionledger.Record{
				SessionID: event.SessionID, Harness: "claude", HarnessSessionID: "native",
				TranscriptPath: path, StartedAt: time.Now().Add(-time.Hour),
			}); err != nil {
				t.Fatal(err)
			}
			if mode == "resumed" {
				if err := store.Close(event.SessionID, time.Now().Add(-time.Minute)); err != nil {
					t.Fatal(err)
				}
				if _, err := store.Open(sessionledger.Record{SessionID: event.SessionID, StartedAt: time.Now()}); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte(`{"type":"assistant","timestamp":"2026-01-01T00:00:00Z","message":{"id":"1","model":"a","usage":{"input_tokens":4}}}`), 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "cancelled" {
				if !RecordSessionEndNote(event, dir) {
					t.Fatal("missing end note")
				}
				CatchUpEndedSessions(dir, "next", false)
			} else if _, err := SessionEnd(event, dir); err != nil {
				t.Fatal(err)
			}
			row := ledgerRows(t, dir)[0]

			if row.IsOpen() || row.HarnessSessionID != "native" || row.TranscriptPath != path {
				t.Fatalf("unexpected row: %+v", row)
			}
			data, err := os.ReadFile(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte("data-totals")) {
				t.Error("close stored transcript totals")
			}
		})
	}
}

func TestResumePointerPriority(t *testing.T) {
	home, dir := t.TempDir(), newLedgerHookProject(t)
	t.Setenv("HOME", home)
	t.Setenv("WIPNOTE_HARNESS", "")
	a, b := filepath.Join(home, "a"), filepath.Join(home, "b")
	for _, tc := range []struct{ payload, want string }{{a, a}, {"", a}, {b, b}} {
		e := &CloudEvent{Harness: HarnessClaude, SessionID: ledgerTestSessionID, TranscriptPath: tc.payload}
		if _, err := SessionStart(e, dir); err != nil {
			t.Fatal(err)
		}
		if got := ledgerRows(t, dir)[0].TranscriptPath; got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}

// Claude Code can send a path as the session id, with the home folder in it.
func TestSessionStartPathStyleID(t *testing.T) {
	dir, home := newLedgerHookProject(t), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WIPNOTE_HARNESS", "")
	e := &CloudEvent{SessionID: "/mock/claude-501/-Users-alice-/" + ledgerTestSessionID, Harness: HarnessClaude,
		TranscriptPath: filepath.Join(home, ".claude/projects/-Users-alice-proj", ledgerTestSessionID+".jsonl")}
	if _, err := SessionStart(e, dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(sessionledger.NewStore(filepath.Join(dir, ".wipnote")).Path())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("alice")) || !bytes.Contains(data, []byte(`data-harness-session-id="`+ledgerTestSessionID+`"`)) {
		t.Errorf("the ledger must hold the bare id and no user name:\n%s", data)
	}
}

// Nobody reads the debug log in normal use, so the user must see this.
func TestSessionStartWarnsWhenLedgerIsNotUpdated(t *testing.T) {
	projectDir := newLedgerHookProject(t)
	t.Setenv("WIPNOTE_DEBUG", "")
	event := &CloudEvent{SessionID: ledgerTestSessionID, CWD: projectDir}
	res, err := SessionStart(event, projectDir)
	if err != nil || strings.Contains(res.SystemMessage, "ledger") {
		t.Fatalf("a normal start: message %q, err %v", res.SystemMessage, err)
	}
	ledger := filepath.Join(projectDir, ".wipnote", sessionledger.FileName)
	if err := os.Remove(ledger); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(ledger, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err = SessionStart(event, projectDir)
	if err != nil || !strings.Contains(res.SystemMessage, "session ledger") {
		t.Errorf("message = %q, err %v, want a warning about the session ledger", res.SystemMessage, err)
	}
}
