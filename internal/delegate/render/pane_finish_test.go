package render

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func followPane(t *testing.T, raw, answer string, colour bool) string {
	t.Helper()
	rf := newRun(t)
	write(t, rf, runstore.FileRawLog, raw)
	var term paneTerminal
	term.cols.Store(90)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- View(ctx, rf, &term, ViewOptions{Color: &colour, Poll: 10 * time.Millisecond}) }()
	waitFor(t, "first live frame", func() bool { return strings.Contains(term.String(), "running") })
	finishRun(t, rf, answer, "input 2")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	return term.String()
}

func TestPaneLiveAnswerOnce(t *testing.T) {
	raw := strings.Replace(messageEvent, "Checking the files.", "All done.", 1)
	got := followPane(t, raw, "All done.\n", false)
	if strings.Count(got, "All done.") != 1 || strings.Contains(got, "--- answer ---") || !strings.HasSuffix(got, "finished · input 2 · 0 steps\n") {
		t.Error(got)
	}
	replay := replayPane(t, 90, raw, "codex")
	if strings.Count(replay, "All done.") != 1 || !strings.HasSuffix(replay, "--- answer ---\nAll done.\n") {
		t.Error(replay)
	}
	different := followPane(t, raw+messageEvent, "All done.", false)
	if !strings.HasSuffix(different, "--- answer ---\nAll done.\n") {
		t.Error(different)
	}
}

const warningEvent = `{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Ignored settings","severity":"warning"}}` + "\n"

func TestPaneWarningStatus(t *testing.T) {
	raw := warningEvent + messageEvent + strings.Replace(warningEvent, "item_0", "item_1", 1) + strings.Replace(warningEvent, "Ignored settings", "Missing plugin", 1)
	got := followPane(t, raw, "done", true)
	plain := ansi.Strip(got)
	if !strings.Contains(plain, "● running · 0 steps · 2 warnings in raw.log") || !strings.Contains(plain, "finished · input 2 · 0 steps · 2 warnings in raw.log") || strings.Count(got, styles.dim.Render("2 warnings in raw.log")) != 2 || strings.Contains(plain, "Ignored settings") || strings.Contains(plain, "Missing plugin") {
		t.Error(got)
	}
}

func TestPaneWarningOnly(t *testing.T) {
	rf := newRun(t)
	write(t, rf, runstore.FileRawLog, warningEvent+warningEvent)
	write(t, rf, runstore.FileCleanMD, Codex([]byte(warningEvent)).CleanMD)
	finishRun(t, rf, "done", "")
	var out strings.Builder
	if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 warning in raw.log") || strings.Contains(out.String(), "Ignored settings") {
		t.Error(out.String())
	}
}

func TestPaneWarningFallback(t *testing.T) {
	rf := newRun(t)
	write(t, rf, runstore.FileRawLog, warningEvent)
	write(t, rf, runstore.FileCleanLog, Codex([]byte(warningEvent)).CleanLog+"remaining output\n")
	finishRun(t, rf, "", "")
	var out strings.Builder
	if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Ignored settings") || strings.Count(out.String(), "remaining output") != 1 {
		t.Error(out.String())
	}
}
