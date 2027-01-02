package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startupFrom is a new session's first SessionStart after `wipnote claude
// --handoff-from source`.
func startupFrom(t *testing.T, dir, sessionID, source string) string {
	t.Helper()
	t.Setenv(DelegateRunEnv, "")
	t.Setenv("WIPNOTE_HANDOFF_FROM", source)
	return usageSessionStart(&CloudEvent{Source: "startup"}, dir, sessionID)
}

func TestHandoffFrom_FullBriefOfARunningSessionOnce(t *testing.T) {
	dir := usageTestProject(t)
	for _, sid := range []string{"old", "bystander"} {
		if writeUsageHandoff(dir, sid, 300_000) == "" {
			t.Fatal("handoff not written")
		}
	}
	// "old" has not ended: no end note is recorded.
	got := startupFrom(t, dir, "new", "old")
	if !strings.Contains(got, "# Handoff from session old") || strings.Contains(got, "bystander") {
		t.Fatalf("want the full brief of exactly session old, got %q", got)
	}
	// Used up: neither a /clear in the new session nor a nested start repeats it.
	RecordSessionEndNote(&CloudEvent{SessionID: "old", Reason: "clear"}, dir)
	if again := usageSessionStart(&CloudEvent{Source: "clear"}, dir, "new2"); strings.Contains(again, "Handoff from session old") {
		t.Errorf("injected again after /clear: %q", again)
	}
	if again := startupFrom(t, dir, "nested", "old"); strings.Contains(again, "# Handoff from session old") {
		t.Errorf("injected again into a nested session: %q", again)
	}
}

func TestHandoffFrom_OnlyAtStartupAndNeverInAWorker(t *testing.T) {
	dir := usageTestProject(t)
	if writeUsageHandoff(dir, "old", 300_000) == "" {
		t.Fatal("handoff not written")
	}
	t.Setenv("WIPNOTE_HANDOFF_FROM", "old")
	t.Setenv(DelegateRunEnv, "")
	for _, source := range []string{"clear", "resume", "compact"} {
		if got := usageSessionStart(&CloudEvent{Source: source}, dir, "s-"+source); strings.Contains(got, "# Handoff from") {
			t.Errorf("source %s took the handoff: %q", source, got)
		}
	}
	t.Setenv(DelegateRunEnv, "dlg-0123456789ab")
	if got := usageSessionStart(&CloudEvent{Source: "startup"}, dir, "worker"); strings.Contains(got, "# Handoff from") {
		t.Errorf("a delegate worker took the handoff: %q", got)
	}
	for _, bad := range []string{"..", ".", "../old", `a\b`} {
		if got := startupFrom(t, dir, "new", bad); strings.Contains(got, "# Handoff from") {
			t.Errorf("id %q was used: %q", bad, got)
		}
	}
}

// A consumed handoff never turns into an unrelated session's pointer.
func TestHandoffFrom_ConsumedPointsOnlyAtTheNamedSession(t *testing.T) {
	dir := usageTestProject(t)
	old := writeUsageHandoff(dir, "old", 300_000)
	writeUsageHandoff(dir, "unrelated", 300_000)
	RecordSessionEndNote(&CloudEvent{SessionID: "unrelated", Reason: "prompt_input_exit"}, dir)
	startupFrom(t, dir, "first", "old")
	got := startupFrom(t, dir, "second", "old")
	if strings.Contains(got, "unrelated") {
		t.Errorf("fell through to an unrelated session: %q", got)
	}
	if !strings.Contains(got, old) || strings.Contains(got, "# Handoff from") {
		t.Errorf("want a pointer to %s, got %q", old, got)
	}
	if got := startupFrom(t, dir, "third", "never-seen"); strings.Contains(got, "andoff") {
		t.Errorf("an unknown source gave %q", got)
	}
}

func TestOfferHandoff(t *testing.T) {
	dir := usageTestProject(t)
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`} {
		if err := OfferHandoff(dir, bad, time.Now()); err == nil {
			t.Errorf("id %q accepted", bad)
		}
	}
	if err := OfferHandoff(dir, "never", time.Now()); err == nil {
		t.Error("a session with no handoff was accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, ".wipnote", "sessions", "never")); !os.IsNotExist(err) {
		t.Error("checking an unknown session made a folder for it")
	}
	writeUsageHandoff(dir, "old", 300_000)
	startupFrom(t, dir, "first", "old")
	// Asked for by name again: a person who reruns the command gets the brief.
	if err := OfferHandoff(dir, "old", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := startupFrom(t, dir, "second", "old"); !strings.Contains(got, "# Handoff from session old") {
		t.Errorf("a rerun got no handoff: %q", got)
	}
}

// The variable must not reach claude processes started from the session's shell.
func TestWriteEnvVars_ClearsHandoffFromForChildren(t *testing.T) {
	dir := usageTestProject(t)
	envFile := filepath.Join(t.TempDir(), "env")
	t.Setenv("CLAUDE_ENV_FILE", envFile)
	t.Setenv("WIPNOTE_HANDOFF_FROM", "old")
	writeEnvVars("new", dir, "claude")
	data, err := os.ReadFile(envFile)
	if err != nil || !strings.Contains(string(data), "export WIPNOTE_HANDOFF_FROM=\n") || !strings.Contains(string(data), "export WIPNOTE_HANDOFF_PROMPT=\n") ||
		!strings.Contains(string(data), "export WIPNOTE_HANDOFF_DRAFT=\n") {
		t.Fatalf("env file does not clear the variable: %v %q", err, data)
	}
}

func TestFreshStartHandoff_KeepsTheHeldPrompt(t *testing.T) {
	dir := readyProject(t, "s1")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	t.Setenv(DelegateRunEnv, "")
	ev := &CloudEvent{SessionID: "s1", Prompt: "keep going", TranscriptPath: transcriptAt(t, dir, 240_000, time.Now().Add(-10*time.Minute))}
	if usageColdBlock(ev, dir, "s1", time.Now()) == "" {
		t.Fatal("not held")
	}
	st := FreshStartHandoff(dir, "s1", ev.TranscriptPath, time.Now())
	if st.Handoff == "" || st.Prompt != "keep going" {
		t.Fatalf("status: %+v", st)
	}
	if st := ColdResumeStatus(dir, "s1", ev.TranscriptPath, time.Now()); st.Prompt != "keep going" {
		t.Errorf("the prompt was dropped before a launch took it: %q", st.Prompt)
	}
}

// A handoff missing from the log is never picked up, so a launch that relies on
// it must fail before it takes the held prompt or opens a tab.
func TestHandoff_AFailedRecordIsNoHandoff(t *testing.T) {
	dir := usageTestProject(t)
	if writeUsageHandoff(dir, "old", 300_000) == "" {
		t.Fatal("handoff not written")
	}
	startupFrom(t, dir, "first", "old") // consumed, so the next offer has to write
	if err := os.Chmod(handoffsLog(dir), 0o444); err != nil {
		t.Fatal(err)
	}
	if f, err := os.OpenFile(handoffsLog(dir), os.O_APPEND|os.O_WRONLY, 0); err == nil {
		_ = f.Close()
		t.Skip("this user can write a read-only file")
	}
	if err := OfferHandoff(dir, "old", time.Now()); err == nil {
		t.Error("OfferHandoff hid the failed write")
	}
	if got := writeUsageHandoff(dir, "other", 300_000); got != "" {
		t.Errorf("writeUsageHandoff reported %q for a handoff nobody can pick up", got)
	}
}
