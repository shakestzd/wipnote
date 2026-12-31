package render

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestPanePipelineWrap(t *testing.T) {
	cmd := "cat " + strings.Repeat("界", 20) + " | tee " + strings.Repeat("y", 55) + " report"
	got := replayPane(t, 60, execution(cmd, "", 0), "codex")
	if !strings.Contains(strings.Join(strings.Fields(got), ""), strings.ReplaceAll(cmd, " ", "")) {
		t.Error(got)
	}
	for _, line := range strings.Split(got, "\n") {
		if ansi.StringWidth(line) > 60 {
			t.Error(line)
		}
	}
}

func TestPaneNoiseOrder(t *testing.T) {
	noise := golden(t, "testdata/codex/noise.raw")
	raw := messageEvent + noise + execution("go test", "", 0)
	got := replayPane(t, 90, raw, "codex")
	last := -1
	for _, want := range []string{"Checking the files.", "MCP server unreachable, see raw.log", "stray stderr line", "2026-10-18T06:18:13.1Z ERROR other: kept", "✓ $ go test"} {
		i := strings.Index(got, want)
		if i <= last || strings.Count(got, want) != 1 {
			t.Errorf("missing, repeated or misplaced %q:\n%s", want, got)
		}
		last = i
	}
	for _, drop := range []string{"Reading additional input", "hook:", "clamping", "INFO codex_core", "OpenAI Codex v0.1", "rmcp::transport"} {
		if strings.Contains(got, drop) {
			t.Errorf("noise %q leaked", drop)
		}
	}
}

func TestPaneDiagnosticAndAnswer(t *testing.T) {
	raw := golden(t, "testdata/codex/run2.raw")
	clean := golden(t, "testdata/codex/run2.clean.md")
	answer := strings.TrimSpace(golden(t, "testdata/codex/run2.last.md"))
	const note = "MCP server unreachable, see raw.log"
	var diagnostics, events string
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "{") {
			events += line + "\n"
		} else if line != "" {
			diagnostics += line + "\n"
		}
	}
	for _, before := range []bool{true, false} {
		prefix, body, _ := strings.Cut(clean, "### Turn")
		first, second, marker := events, diagnostics, answer
		initial, final := body, body+prefix
		if before {
			first, second, marker = diagnostics, events, note
			initial, final = prefix, clean
		}
		rf := newRun(t)
		write(t, rf, "raw.log", first)
		write(t, rf, "clean.md", initial)
		var term paneTerminal
		term.cols.Store(90)
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		done := make(chan error, 1)
		go func() { done <- View(ctx, rf, &term, ViewOptions{Poll: 10 * time.Millisecond}) }()
		waitFor(t, "first frame", func() bool { return strings.Contains(term.String(), "running") })
		if !strings.Contains(term.String(), marker) {
			t.Errorf("first frame missing %s", marker)
		}
		write(t, rf, "raw.log", first+second)
		write(t, rf, "clean.md", final)
		waitFor(t, "message and diagnostic", func() bool { return strings.Contains(term.String(), note) && strings.Contains(term.String(), answer) })
		finishRun(t, rf, answer, "")
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		got := term.String()
		if strings.Count(got, answer) != 1 || strings.Count(got, note) != 1 || strings.Contains(got, "--- answer ---") || (strings.Index(got, note) < strings.Index(got, answer)) != before {
			t.Errorf("diagnostic first=%v:\n%s", before, got)
		}
	}
}

func TestPaneErrorAfterAnswer(t *testing.T) {
	raw := golden(t, "testdata/codex/run2.raw") + `{"type":"item.completed","item":{"type":"error","message":"turn error"}}` + "\n"
	answer := strings.TrimSpace(golden(t, "testdata/codex/run2.last.md"))
	got := followPane(t, raw, answer, false)
	if !strings.Contains(got, "turn error") || strings.Count(got, answer) != 1 {
		t.Error(got)
	}
}

func TestPaneStderrSingleSource(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "raw.log", "*diagnostic*\n"+messageEvent)
	write(t, rf, "clean.log", "*diagnostic*\nChecking the files.\n")
	finishRun(t, rf, "done", "")
	var out strings.Builder
	if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "diagnostic") != 1 {
		t.Error(out.String())
	}
}
