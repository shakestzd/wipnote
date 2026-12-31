package render

import (
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestPanePlainOnce(t *testing.T) {
	for _, tc := range []struct{ kind, answer string }{
		{"codex-review", "Review complete."},
		{"codex-review", ""},
		{"antigravity-print", ""},
	} {
		t.Run(tc.kind+"/"+tc.answer, func(t *testing.T) {
			rf := newRun(t)
			write(t, rf, runstore.FileJob, `{"kind":"`+tc.kind+`"}`)
			const note = "*starting container*\n"
			raw, md, log := "Inspecting files\n", "Inspecting files\n", "Inspecting files\n"
			if tc.kind == "codex-review" {
				const base = "testdata/codex/review."
				raw, md, log = golden(t, base+"raw"), golden(t, base+"clean.md"), golden(t, base+"clean.log")
			}
			write(t, rf, "raw.log", raw)
			write(t, rf, "clean.md", note)
			write(t, rf, "clean.log", log)
			var live lockedBuffer
			done := make(chan error, 1)
			go func() { done <- View(t.Context(), rf, &live, ViewOptions{Poll: 5 * time.Millisecond}) }()
			waitFor(t, "startup note", func() bool { return strings.Contains(live.String(), "starting container") })
			write(t, rf, "clean.md", note+md)
			finishRun(t, rf, tc.answer, "")
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			var replay strings.Builder
			if err := View(t.Context(), rf, &replay, ViewOptions{}); err != nil {
				t.Fatal(err)
			}
			for _, got := range []string{live.String(), replay.String()} {
				checkPlainOutput(t, got, note+log, tc.answer)
			}
		})
	}
}

func checkPlainOutput(t *testing.T, got, log, answer string) {
	t.Helper()
	for _, line := range strings.Split(log+"\n"+answer, "\n") {
		if line != "" && strings.Count(got, "\n"+line+"\n") != 1 {
			t.Errorf("wanted %q once in %s", line, got)
			break
		}
	}
	if strings.Contains(got, "research preview") || strings.Contains(got, "list_mcp_resource_templates") || strings.Contains(got, "end of clean.log") {
		t.Errorf("unexpected noise or tail in %s", got)
	}
}

// A tool that did not start leaves its error in raw.log and clean.log only.
// A failed Codex run leaves it in all three files.
func TestPaneErrorOnce(t *testing.T) {
	const start = "delegate run: exec: \"codex\": executable file not found in $PATH"
	const failed = "ERROR: runner disconnected"
	for name, files := range map[string]struct{ want, raw, md, log string }{
		"start": {start, start + "\n", "", start + "\n"},
		"run":   {"runner disconnected", failed + "\n", Codex([]byte(failed + "\n")).CleanMD, Codex([]byte(failed + "\n")).CleanLog},
	} {
		t.Run(name, func(t *testing.T) {
			rf := newRun(t)
			write(t, rf, runstore.FileJob, `{"kind":"codex"}`)
			write(t, rf, "raw.log", files.raw)
			write(t, rf, "clean.md", files.md)
			write(t, rf, "clean.log", files.log)
			finishRun(t, rf, "", "")
			var out strings.Builder
			if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
				t.Fatal(err)
			}
			t.Log(out.String())
			if n := strings.Count(out.String(), files.want); n != 1 {
				t.Errorf("error shown %d times in %s", n, out.String())
			}
			if strings.Contains(out.String(), "```") {
				t.Errorf("empty code block left in %s", out.String())
			}
		})
	}
}
