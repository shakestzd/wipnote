package render

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestPaneMixedChain(t *testing.T) {
	for _, cmd := range []string{"cat x && deploy", "cat " + strings.Repeat("a", 100) + " && deploy && cat " + strings.Repeat("b", 90), "cat " + strings.Repeat("c", 80) + "; deploy"} {
		got := replayPane(t, 60, execution(cmd, "", 0), "codex")
		if !strings.Contains(got, "deploy") || strings.Contains(got, " +1") {
			t.Error(got)
		}
		for _, line := range strings.Split(got, "\n") {
			if ansi.StringWidth(line) > 60 {
				t.Error(line)
			}
		}
	}
	got := replayPane(t, 60, execution("cat a && deploy && cat b", "oops", 1), "codex")
	if !strings.Contains(got, "✗ $ cat a && deploy && cat b\n    oops") {
		t.Error(got)
	}
}

func TestPaneToolPair(t *testing.T) {
	start := strings.Replace(toolEvent, "item.completed", "item.started", 1) + "\n"
	raw := start + startedVet + execution("go vet ./...", "", 0) + toolEvent + "\n"
	got := replayPane(t, 80, raw, "codex")
	if strings.Contains(got, "tool_call") || !strings.Contains(got, "✓ $ go vet ./...") {
		t.Error(got)
	}
	for _, unpaired := range []string{start + messageEvent + toolEvent, execution("ls", "", 0) + toolEvent, raw + strings.Replace(toolEvent, "item_8", "item_12", 1)} {
		if s := replayPane(t, 80, unpaired+"\n", "codex"); strings.Count(s, "tool_call") != 1 {
			t.Error(s)
		}
	}
}

func TestPaneChangeSource(t *testing.T) {
	rf := newRun(t)
	write(t, rf, runstore.FileCleanMD, "*starting the project's devcontainer*\n")
	var out lockedBuffer
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- View(ctx, rf, &out, ViewOptions{Poll: 10 * time.Millisecond}) }()
	waitFor(t, "container note", func() bool { return strings.Contains(out.String(), "devcontainer") })
	write(t, rf, runstore.FileRawLog, execution("deploy", "", 0))
	finishRun(t, rf, "done", "")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "devcontainer") != 1 || strings.Count(out.String(), "✓ $ deploy") != 1 {
		t.Error(out.String())
	}
}

func TestPaneCleanDiagnostic(t *testing.T) {
	rf := newRun(t)
	for _, file := range []struct{ name, ext string }{{"raw.log", "raw"}, {"clean.md", "clean.md"}} {
		data, err := os.ReadFile("testdata/codex/run2." + file.ext)
		if err != nil {
			t.Fatal(err)
		}
		write(t, rf, file.name, string(data))
	}
	finishRun(t, rf, "done", "")
	var out strings.Builder
	if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "MCP server unreachable, see raw.log") != 1 || strings.Count(out.String(), "The file count") != 1 {
		t.Error(out.String())
	}
}

func TestPaneCancelGroup(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "raw.log", structuredRead("a")+startedVet)
	var term paneTerminal
	term.cols.Store(80)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- View(ctx, rf, &term, ViewOptions{Poll: 10 * time.Millisecond}) }()
	waitFor(t, "open group", func() bool { return strings.Contains(term.String(), "Read 1 file") })
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatal(err)
	}
	final := term.String()[strings.LastIndex(term.String(), "\x1b[J")+3:]
	if !strings.Contains(final, "• Read 1 file") || strings.Contains(final, "◐") {
		t.Error(term.String())
	}
}

func TestPaneExitEvidence(t *testing.T) {
	for _, tc := range []struct{ fields, want string }{
		{`"status":"failed","exit_code":null`, "✗ $ cat a"},
		{`"status":"failed"`, "✗ $ cat a"},
		{`"status":"completed","exit_code":null`, "• $ cat a"},
		{`"status":"completed"`, "• $ cat a"},
		{`"status":"failed","exit_code":0`, "✗ $ cat a"},
	} {
		raw := `{"type":"item.completed","item":{"id":"x","type":"command_execution","command":"cat a",` + tc.fields + "}}\n"
		if got := replayPane(t, 80, raw, "codex"); !strings.Contains(got, tc.want) {
			t.Error(got)
		}
	}
}

func TestPaneRetainedTail(t *testing.T) {
	var p transcript
	p.raw(execution("deploy", strings.Repeat("discard\n", 10000)+"1\n2\n3\n4\n5\n6\n7\n8\n", 1), time.Time{})
	if len(p.entries) != 1 || p.entries[0].failure != "1\n2\n3\n4\n5\n6\n7\n8" {
		t.Error("pane retained more than the eight printed lines")
	}
}

func TestPaneFullFailedChain(t *testing.T) {
	cmd := "cat " + strings.Repeat("x", 80) + " && deploy"
	got := replayPane(t, 60, execution(cmd, "oops", 1), "codex")
	if !strings.Contains(strings.Join(strings.Fields(got), ""), strings.ReplaceAll(cmd, " ", "")) {
		t.Error(got)
	}
}

func TestPaneUnknownOutcome(t *testing.T) {
	for _, raw := range []string{startedVet, `{"type":"item.completed","item":{"type":"other_tool"}}` + "\n"} {
		got := replayPane(t, 80, raw, "codex")
		if !strings.Contains(got, "• ") || strings.ContainsAny(got, "✗✓") {
			t.Error(got)
		}
	}
}

func TestPaneCancelConcurrent(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "raw.log", startedVet+structuredRead("later"))
	var term paneTerminal
	term.cols.Store(80)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- View(ctx, rf, &term, ViewOptions{Poll: 10 * time.Millisecond}) }()
	waitFor(t, "completed after open step", func() bool { return strings.Contains(term.String(), "Read 1 file") })
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatal(err)
	}
	if !strings.Contains(term.String()[strings.LastIndex(term.String(), "\x1b[J")+3:], "Read 1 file") {
		t.Error(term.String())
	}
}

func TestPaneRunnerDiagnostics(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "raw.log", execution("go vet", "", 0))
	write(t, rf, "clean.md", "*waiting for another ccx run to start its log*\n<!-- fold closed: Bash: go vet · exit 0 · 1 line -->\n*starting the project's devcontainer from a quoted example*\n<!-- /fold -->\n")
	finishRun(t, rf, "done", "")
	var out strings.Builder
	if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "waiting for another ccx run") || strings.Contains(out.String(), "quoted example") {
		t.Error(out.String())
	}
}

func TestPaneUnknownCleanExit(t *testing.T) {
	got := runAnswer(t, false, "<!-- fold closed: Bash: cat a · exit ? · 0 lines -->\n<!-- /fold -->\n", "done")
	if !strings.Contains(got, "• $ cat a") {
		t.Error(got)
	}
}
