package render

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestPaneSimpleCommands(t *testing.T) {
	for _, cmd := range []string{"cat a && cat b", "cat a | sort", "cat a; cat b", "cat a 2>/dev/null",
		"rg foo $(pwd)", "go vet ./...", "sh -c 'false; true'", `/bin/zsh -lc "cd $HOME; false; true"`, "cat a && bash -c 'false; true'"} {
		if got := (&viewer{cols: 80}).drawStep(paneEntry{action: "$", text: cmd}, time.Time{}); got != "✓ $ "+cmd {
			t.Errorf("%s became %s", cmd, got)
		}
	}
	got := replayPane(t, 80, execution("/bin/zsh -lc 'false\ntrue'", "", 0), "codex")
	if !strings.Contains(got, "✓ $ false⏎true") {
		t.Error(got)
	}
}

func TestPaneSimpleClipped(t *testing.T) {
	cmd := "cat internal/delegate/render/pane_events.go internal/delegate/render/pane_reader.go internal/delegate/render/view.go && deploy"
	got := runAnswer(t, false, "<!-- fold closed: Bash: "+cmd[:100]+"... · exit 0 · 0 lines -->\n<!-- /fold -->\n", "done")
	if !strings.Contains(got, "✓ $ cat internal/") {
		t.Error(got)
	}
}

func TestPaneSimpleWrap(t *testing.T) {
	for _, width := range []int{60, 80, 120} {
		for _, cmd := range []string{
			"cat " + strings.Repeat("a", 40) + " | jq . | sh",
			"cat " + strings.Repeat("a", 40) + " | tee report && rm -rf build",
			"cat " + strings.Repeat("a", 200) + " && touch report | sort",
			"cat " + strings.Repeat("a", 400) + " && touch report | sort",
		} {
			got := (&viewer{cols: width}).drawStep(paneEntry{action: "$", text: cmd}, time.Time{})
			want := "✓ $ " + cmd
			missing := len([]rune(want)) - 2*width
			if missing > width {
				want = string([]rune(want)[:2*width]) + fmt.Sprintf("… %d more characters", missing)
			}
			if strings.ReplaceAll(got, "\n", "") != want || strings.Count(got, "\n") > 2 {
				t.Errorf("%d: %q", width, got)
			}
		}
	}
}

func TestPaneSimpleReplace(t *testing.T) {
	rf := newRun(t)
	var r paneReader
	const warning = "WARNING: partial warning\n  detail"
	write(t, rf, "raw.log", messageEvent+strings.Replace(startedVet, "go vet ./...", "go vet "+strings.Repeat("x", 200), 1)+warning+"\n")
	r.read(rf, false, time.Time{})
	if r.warningBlock != warning {
		t.Fatalf("pending warning = %q", r.warningBlock)
	}
	write(t, rf, "raw.log", execution("deploy", "", 0))
	r.read(rf, true, time.Time{})
	if len(r.warnings) != 1 || r.warnings[warning] != warning {
		t.Errorf("warnings after replacement = %v", r.warnings)
	}
	if len(r.entries) != 3 || !r.entries[1].unknown || r.entries[1].running || r.entries[2].text != "deploy" || r.entries[2].unknown || len(r.pending) != 0 {
		t.Errorf("%+v", r.entries)
	}
}

func TestPaneSimpleReadErrors(t *testing.T) {
	for _, name := range []string{"raw.log", "clean.md", "clean.log", "last.md", runstore.FileJob, runstore.FileLabel, runstore.FileExit} {
		rf := newRun(t)
		if name != runstore.FileExit {
			if err := rf.Finish(0, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Mkdir(filepath.Join(rf.Dir(), name), 0700); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if err := View(t.Context(), rf, &out, ViewOptions{}); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPaneSimpleTerminal(t *testing.T) {
	v := viewer{cols: 80, rows: 1, tail: "old\nstatus"}
	if got := v.eraseTail(); got != "\r\x1b[J" {
		t.Errorf("%q", got)
	}
	rf := newRun(t)
	write(t, rf, "raw.log", execution("go vet", "", 0))
	write(t, rf, "clean.md", "*starting the project's devcontainer...*\n")
	finishRun(t, rf, "done", "")
	var out paneTerminal
	out.cols.Store(120)
	if err := View(t.Context(), rf, &out, ViewOptions{Width: func() int { return 60 }}); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if strings.Contains(s, strings.Repeat("─", 61)) || !strings.Contains(s, "devcontainer") || strings.Index(s, "devcontainer") > strings.Index(s, "go vet") {
		t.Error(s)
	}
}

func TestPaneSimpleCleanReplacement(t *testing.T) {
	rf := newRun(t)
	var r paneReader
	r.harness = "ccx"
	write(t, rf, "clean.md", "before\n<!-- fold closed: Bash: cat x · exit 0 · 0 lines -->\n")
	r.read(rf, false, time.Time{})
	write(t, rf, "clean.md", "after\n")
	r.read(rf, true, time.Time{})
	if len(r.entries) != 2 || r.entries[0].text != "before" || r.entries[1].text != "after" {
		t.Errorf("%+v", r.entries)
	}
}

func TestPaneSimpleTimedPipe(t *testing.T) {
	e := paneEntry{action: "$", text: "cat " + strings.Repeat("a", 40) + " | jq . | sh"}
	e.elapsed = time.Second
	got := (&viewer{cols: 60}).drawStep(e, time.Time{})
	if !strings.Contains(got, "| sh") {
		t.Error(got)
	}
}

func TestPaneSimplePartialReplacement(t *testing.T) {
	rf := newRun(t)
	var r paneReader
	write(t, rf, "raw.log", startedVet+strings.Repeat("x", 500))
	r.read(rf, false, time.Time{})
	write(t, rf, "raw.log", execution("deploy", strings.Repeat("a", 200), 0))
	r.read(rf, true, time.Time{})
	if len(r.entries) != 2 || !r.entries[0].unknown || r.entries[1].text != "deploy" {
		t.Errorf("%+v", r.entries)
	}
}

func TestPaneSimpleDisableWrap(t *testing.T) {
	v := viewer{tail: "status"}
	if got := v.eraseTail(); got != "\r\x1b[J" {
		t.Errorf("%q", got)
	}
}
