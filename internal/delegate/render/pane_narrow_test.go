package render

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The recorded approval warning followed by the review's shortened command.
const approvalWarning = "WARNING: This thread is configured to ask a human for approval. `codex exec` runs non-interactively and immediately rejects approval requests it receives.\n" +
	"- To review requests yourself, run this turn from the TUI.\n" +
	"- To change the thread's saved reviewer, pass `--approvals-reviewer auto-review` to `codex exec resume`.\n" +
	"- To disable approval prompts for this and future turns, pass `--config 'approval_policy=\"never\"'` to `codex exec resume`.\n"

const readChain = `cat -n f | sed -n '188,250p'; cat -n g | head -105; rg -n 'x' --glob '*.go' | grep -E 'y'; rg -n 'a|b' dir/{*.go} 2>/dev/null | head -40`

func TestPaneNarrowFixture(t *testing.T) {
	got := replayPane(t, 60, approvalWarning+execution(readChain, "", 0), "codex")
	if !strings.Contains(got, "✓ $ cat -n f | sed") || strings.Contains(got, "Read 2 files") {
		t.Errorf("missing command:\n%s", got)
	}
	if !strings.Contains(got, "1 warning in raw.log") || strings.Contains(got, "WARNING:") || strings.Contains(got, "- To ") {
		t.Errorf("warning clutter:\n%s", got)
	}
}

func TestPaneReadListBoundaries(t *testing.T) {
	for _, cmd := range []string{"cat f; cat g", "cat f && cat g; head f", "cat f 2>/dev/null; cat g", "cat dir/{*.go} 2>/dev/null; cat g"} {
		if got := replayPane(t, 60, execution(cmd, "", 0), "codex"); !strings.Contains(got, "✓ $ "+cmd) {
			t.Errorf("%s\n%s", cmd, got)
		}
	}
	for _, part := range []string{"cat a 2>report", "cat a 2>/dev/null.log", "cat a >out", "cat a | tee report", "sed -i 's/a/b/' f", "(cat a)", "cat $(cmd)", "cat a || cat b", "rg --pre cmd x", "cat a 2>/dev/null > out"} {
		cmd := "cat f; " + part
		if got := replayPane(t, 60, execution(cmd, "", 0), "codex"); !strings.Contains(got, "✓ $ "+cmd) {
			t.Errorf("%s\n%s", cmd, got)
		}
	}
}

func TestPaneCommandBudget(t *testing.T) {
	cmd := "cat f | tee" + strings.Repeat(" "+strings.Repeat("x", 55), 5)
	for _, failed := range []bool{false, true} {
		v := viewer{cols: 60, colour: true}
		step := paneEntry{action: "$", text: cmd}
		if failed {
			step.failure = "oops"
		}
		got := v.drawStep(step, time.Time{})
		lines := strings.Split(got, "\n")
		want := 3
		if failed {
			want++
		}
		if len(lines) != want || !strings.HasSuffix(lines[2], styles.dim.Render("… 175 more characters")) || !strings.Contains(got, "tee") || failed && !strings.Contains(lines[3], "oops") {
			t.Errorf("failed=%v:\n%s", failed, got)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > 60 {
				t.Error(line)
			}
		}
	}
}

func TestPaneWarningBoundaries(t *testing.T) {
	raw := approvalWarning + "  continued details\nERROR: keep this\n- ordinary line\nWARNING: another issue\n  extra\n" + messageEvent + "- after event\n" + warningEvent
	got := replayPane(t, 60, raw, "codex")
	for _, s := range []string{"ERROR: keep this", "- ordinary line", "- after event", "Checking the files.", "3 warnings in raw.log"} {
		if !strings.Contains(got, s) {
			t.Error(got)
			break
		}
	}
	for _, s := range []string{"WARNING:", "- To ", "continued details", "extra"} {
		if strings.Contains(got, s) {
			t.Error(got)
			break
		}
	}
}

func TestPanePlainWarningFallback(t *testing.T) {
	rf := newRun(t)
	raw := approvalWarning + "ERROR: keep this\n"
	write(t, rf, "raw.log", raw)
	write(t, rf, "clean.log", raw)
	finishRun(t, rf, "", "")
	var out strings.Builder
	if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1 warning in raw.log") || strings.Contains(out.String(), "approval") || strings.Count(out.String(), "ERROR: keep this") != 1 {
		t.Error(out.String())
	}
}
