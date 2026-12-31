package render

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestPaneReportedMarks(t *testing.T) {
	raw := execution("false | true", "", 0) + execution("false; true", "", 0) + execution("true | false", "", 1)
	got := replayPane(t, 80, raw, "codex")
	for _, want := range []string{"✓ $ false | true", "✓ $ false; true", "✗ $ true | false"} {
		if !strings.Contains(got, want) {
			t.Error("missing", want)
		}
	}
}

func TestPaneOriginalCommands(t *testing.T) {
	const log = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"x","name":"Bash","input":{"command":"cat a\ntouch b"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"x","content":"ok"}]}}
`
	_, md := renderStream(NewCcxFilter(), []byte(log))
	got := runAnswer(t, false, md, "done")
	if !strings.Contains(got, "• $ cat a touch b") {
		t.Error(got)
	}
	for _, cmd := range []string{"cat 'a'", "rg x*", "cat a\ntouch b", "rg a {x,y}"} {
		got := replayPane(t, 80, execution(cmd, "", 0), "codex")
		if !strings.Contains(got, "✓ $ ") {
			t.Error(got)
		}
	}
}

func TestPaneCommandSpaces(t *testing.T) {
	got := replayPane(t, 80, execution("echo 'a  b'\necho x\x07", "", 0), "codex")
	if !strings.Contains(got, "✓ $ echo 'a  b'⏎echo x") || strings.Contains(got, "\x07") {
		t.Error(got)
	}
}

func TestPaneLaterSteps(t *testing.T) {
	for _, rows := range []int{0, 4} {
		var out strings.Builder
		v := viewer{w: &out, cols: 80, rows: rows, rf: newRun(t)}
		raw := strings.Replace(startedVet, "go vet ./...", "cat slow", 1)
		for i := 0; i < 8; i++ {
			raw += strings.Replace(execution(fmt.Sprintf("build %d", i), "", 0), "item_9", "later", 1)
		}
		draw := func() {
			write(t, v.rf, "raw.log", raw)
			if err := v.refresh(false, time.Time{}); err != nil {
				t.Fatal(err)
			}
			if err := v.appendOutput(runstore.RunInfo{}, time.Time{}, nil); err != nil {
				t.Fatal(err)
			}
		}
		draw()
		before := out.String()
		if strings.Count(before, "✓ $ build ") != 8 || strings.Count(before, "◐ $ cat slow") != 1 {
			t.Errorf("rows=%d before completion: %q", rows, before)
		}
		raw += execution("cat slow", "", 0)
		draw()
		if !strings.Contains(out.String()[len(before):], "✓ $ cat slow") || strings.Count(out.String(), "✓ $ build ") != 8 || v.steps != 9 {
			t.Errorf("rows=%d after: %q", rows, out.String())
		}
	}
}

// The start is already printed, so its missing result needs a row of its own.
func TestPaneInterruptedAfterPrint(t *testing.T) {
	for _, rows := range []int{0, 24} {
		for _, replace := range []bool{false, true} {
			var out strings.Builder
			v := viewer{w: &out, cols: 80, rows: rows, rf: newRun(t)}
			draw := func(raw string, info runstore.RunInfo) {
				write(t, v.rf, "raw.log", raw)
				if err := v.refresh(info.Finished, time.Time{}); err != nil {
					t.Fatal(err)
				}
				if err := v.appendOutput(info, time.Time{}, nil); err != nil {
					t.Fatal(err)
				}
			}
			raw := strings.Replace(startedVet, "go vet ./...", "cat slow", 1) + messageEvent
			draw(raw, runstore.RunInfo{})
			if replace {
				raw = messageEvent
				draw(raw, runstore.RunInfo{})
			}
			draw(raw, runstore.RunInfo{Finished: true})
			if strings.Count(out.String(), "• $ cat slow") != 1 || v.steps != 1 {
				t.Errorf("rows=%d replace=%v steps=%d: %q", rows, replace, v.steps, out.String())
			}
		}
	}
}

func TestPaneToolOutcome(t *testing.T) {
	const item = `{"type":"item.completed","item":{"id":"x","type":"%s","server":"docs","tool":"lookup","arguments":{"q":"private"},"error":"private","status":"%s"}}` + "\n"
	for _, kind := range []string{"tool_call", "mcp_tool_call"} {
		for status, mark := range map[string]string{"failed": "✗", "completed": "•"} {
			got := replayPane(t, 80, fmt.Sprintf(item, kind, status), "codex")
			if !strings.Contains(got, mark+" "+kind+" docs lookup") || strings.Contains(got, "private") {
				t.Errorf("%s %s: %s", kind, status, got)
			}
		}
	}
}

// A tool without a known display field shows its name, never its whole input.
func TestPaneToolInputHidden(t *testing.T) {
	const log = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"x","name":"Login","input":{"user":"private"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"x","content":"ok"}]}}
`
	if got := replayPane(t, 80, log, "claude"); !strings.Contains(got, "✓ Login") && !strings.Contains(got, "• Login") || strings.Contains(got, "private") {
		t.Error(got)
	}
}
