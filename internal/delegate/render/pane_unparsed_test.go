package render

import (
	"strings"
	"testing"
	"time"
)

func TestPaneShellExit(t *testing.T) {
	for _, cmd := range []string{"(false) | cat", "false\ntrue", "false # note", "cat <<EOF\nx\nEOF", "false & true", "cat $(work)", "echo 'open", "cat x &&"} {
		got := replayPane(t, 60, execution(cmd, "", 0), "codex")
		if !strings.Contains(got, "✓ $ ") {
			t.Errorf("missing reported success for %q", cmd)
		}
	}
	if got := replayPane(t, 60, execution("(false) | cat", "oops", 1), "codex"); !strings.Contains(got, "✗ $ (false) | cat") {
		t.Error(got)
	}
}

func TestPaneCcxAnswerBody(t *testing.T) {
	const answer = "`tsconfig.json` extends `./.claude-plugin/types/tsconfig.json`."
	log := golden(t, "../oneshot/testdata/ccx_own.jsonl")
	md := Ccx([]byte(log), nil).CleanMD
	for _, live := range []bool{false, true} {
		rf := newRun(t)
		write(t, rf, "job.json", `{"kind":"ccx"}`)
		write(t, rf, "clean.md", md)
		var term paneTerminal
		term.cols.Store(100)
		done := make(chan error, 1)
		finish := func() { finishRun(t, rf, "> ccx: task done in 1s\n\n"+answer+"\n", "") }
		if !live {
			finish()
		}
		go func() { done <- View(t.Context(), rf, &term, ViewOptions{Poll: 10 * time.Millisecond}) }()
		if live {
			waitFor(t, "ccx answer", func() bool { return strings.Contains(term.String(), "extends") })
			finish()
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := term.String(); strings.Count(got, "extends") != 1 || !strings.Contains(got, "111 out tokens") {
			t.Errorf("live=%v:\n%s", live, got)
		}
	}
}

func TestPaneWarningBodies(t *testing.T) {
	const first = "WARNING: same heading\n- first detail\n"
	const second = "WARNING: same heading\n- second detail\n"
	got := replayPane(t, 60, first+second+messageEvent+first, "codex")
	if !strings.Contains(got, "2 warnings in raw.log") || strings.Contains(got, "detail") {
		t.Error(got)
	}
}

func TestPaneOpenWarningBody(t *testing.T) {
	const raw = "WARNING: same heading\n- first detail\nWARNING: same heading\n- second detail\n"
	got := followPane(t, raw, "Done", false)
	if strings.Count(got, "2 warnings in raw.log") != 2 {
		t.Error(got)
	}
}
