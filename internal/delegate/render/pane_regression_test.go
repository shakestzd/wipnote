package render

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestPaneCleanStepsNoAnswer(t *testing.T) {
	for _, kind := range []string{"ccx", "codex"} {
		rf := newRun(t)
		write(t, rf, "job.json", `{"kind":"`+kind+`"}`)
		write(t, rf, "clean.md", cleanBuild)
		write(t, rf, "clean.log", "hidden tail\n")
		finishRun(t, rf, "", "")
		var out strings.Builder
		if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if !strings.Contains(got, "$ go build") || !strings.Contains(got, "No answer was written. See "+filepath.Join(rf.Dir(), "clean.log")) || strings.Contains(got, "hidden tail") {
			t.Errorf("%s: %s", kind, got)
		}
	}
}

func TestPaneJSONErrorOnce(t *testing.T) {
	for _, raw := range []string{`{"type":"error","message":"invalid_api_key"}`, `{"type":"turn.failed","error":{"message":"invalid_api_key"}}`} {
		rf := newRun(t)
		raw += "\n"
		clean := Codex([]byte(raw))
		write(t, rf, "raw.log", raw)
		var live lockedBuffer
		done := make(chan error, 1)
		go func() { done <- View(t.Context(), rf, &live, ViewOptions{Poll: 5 * time.Millisecond}) }()
		waitFor(t, "error", func() bool { return strings.Contains(live.String(), "invalid") })
		write(t, rf, "clean.md", clean.CleanMD)
		write(t, rf, "clean.log", clean.CleanLog)
		finishRun(t, rf, "", "")
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		var replay strings.Builder
		if err := View(t.Context(), rf, &replay, ViewOptions{}); err != nil {
			t.Fatal(err)
		}
		for mode, got := range map[string]string{"follow": live.String(), "replay": replay.String()} {
			if strings.Count(got, "invalid") != 1 || !strings.Contains(got, "✗ ") {
				t.Errorf("%s: %s", mode, got)
			}
		}
	}
}

func TestPaneParallelReadTail(t *testing.T) {
	v := viewer{rows: 24, cols: 80}
	now := time.Time{}
	for _, name := range []string{"a.go", "b.go"} {
		v.start(name, paneEntry{action: "Read", text: name}, now)
	}
	v.complete("b.go", paneEntry{}, false, "", now)
	v.sent = v.settled(false)
	v.complete("a.go", paneEntry{}, false, "", now)
	got := v.body(v.entries[v.sent:], now, "")
	if v.sent != 0 || strings.Count(got, "\n") != 1 || !strings.Contains(got, "Read 2 files") {
		t.Errorf("sent %d, tail %q", v.sent, got)
	}
}

func TestPaneThirdLineTime(t *testing.T) {
	for _, width := range []int{60, 16} {
		for _, size := range []int{130, 230} {
			v := viewer{cols: width}
			got := v.drawStep(paneEntry{action: "$", text: strings.Repeat("a", size), elapsed: 2 * time.Second}, time.Time{})
			lines := strings.Split(got, "\n")
			if len(lines) != 3 || ansi.StringWidth(lines[2]) > width || width == 60 && !strings.HasSuffix(lines[2], "2s") {
				t.Errorf("width %d: %q", width, lines[len(lines)-1])
			}
		}
	}
}

func TestPaneColourFinishWidth(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "clean.log", "one two three four five six seven eight\n")
	var out strings.Builder
	v := viewer{rf: rf, w: &out, colour: true, cols: 24}
	if err := v.finish(runstore.RunInfo{Finished: true, Usage: "input 50, output 10"}, ""); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if ansi.StringWidth(line) > 24 {
			t.Errorf("overflow %q", line)
		}
	}
}

func TestPaneCommandTabRows(t *testing.T) {
	v := viewer{cols: 16, rows: 24}
	e := paneEntry{action: "$", text: "echo\t1234567", running: true}
	v.tail = v.drawStep(e, time.Time{}) + "\nstatus"
	if !strings.Contains(v.tail, "echo    1234\n567") || e.text != "echo\t1234567" {
		t.Errorf("tail %q", v.tail)
	}
	if got := v.eraseTail(); got != "\r\x1b[2A\x1b[J" {
		t.Errorf("erase %q", got)
	}
}

func TestPaneErrorHarness(t *testing.T) {
	for _, want := range []string{"claude", "codex"} {
		rf := newRun(t)
		if want == "claude" {
			write(t, rf, "job.json", `{"kind":"claude-print"}`)
		}
		write(t, rf, "raw.log", `{"type":"error","error":{"message":"Overloaded"}}`+"\n")
		v := viewer{rf: rf}
		if err := v.refresh(true, time.Time{}); err != nil {
			t.Fatal(err)
		}
		if v.harness != want {
			t.Errorf("got %q, want %q", v.harness, want)
		}
	}
}

// A run that stops while it writes an event leaves half a line.
func TestPaneDamagedEventHidden(t *testing.T) {
	for _, end := range []string{"", "\n"} {
		rf := newRun(t)
		raw := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Login","input":{"token":"private-value` + end
		clean := Codex([]byte(raw))
		write(t, rf, "raw.log", raw)
		write(t, rf, "clean.md", clean.CleanMD)
		write(t, rf, "clean.log", clean.CleanLog)
		finishRun(t, rf, "", "")
		var out strings.Builder
		if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
			t.Fatal(err)
		}
		if got := out.String(); strings.Contains(got, "private-value") || strings.Count(got, "raw.log holds an incomplete event") != 1 {
			t.Error(got)
		}
	}
}

func TestPaneCcxWithoutAnswer(t *testing.T) {
	for _, stdout := range []string{"", "failed: no route\n"} {
		rf := newRun(t)
		write(t, rf, "job.json", `{"kind":"ccx"}`)
		write(t, rf, "clean.md", cleanBuild)
		finishRun(t, rf, Ccx(nil, []byte(stdout)).Last, "")
		var out strings.Builder
		if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if strings.Contains(got, "--- answer ---") || !strings.Contains(got, "No answer was written. See ") || strings.Count(got, strings.TrimSpace(stdout)) != 1 && stdout != "" {
			t.Errorf("%q: %s", stdout, got)
		}
	}
}
