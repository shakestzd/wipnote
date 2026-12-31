package render

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

const cleanBuild = "*starting worker*\n<!-- fold closed: Bash: go build · exit 0 · 0 lines -->\n**Bash** `go build`\n<!-- /fold -->\n"

func TestPaneSourceBetweenReads(t *testing.T) {
	rf := newRun(t)
	var out strings.Builder
	v := viewer{rf: rf, w: &out, cols: 80}
	write(t, rf, "clean.md", cleanBuild)
	for _, final := range []bool{false, true} {
		if final {
			write(t, rf, "raw.log", execution("go build", "", 0))
		}
		if err := v.refresh(final, time.Time{}); err != nil {
			t.Fatal(err)
		}
		if err := v.appendOutput(runstore.RunInfo{Finished: final}, time.Time{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Count(out.String(), "go build") != 1 || strings.Count(out.String(), "starting worker") != 1 {
		t.Error(out.String())
	}
}

func TestPaneSourceDiagnostic(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "raw.log", "ERROR: runner disconnected\n")
	write(t, rf, "clean.md", cleanBuild)
	finishRun(t, rf, "done", "")
	var out strings.Builder
	if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"runner disconnected", "✓ $ go build", "starting worker"} {
		if strings.Count(out.String(), want) != 1 {
			t.Errorf("want %q once in %s", want, out.String())
		}
	}
}

func TestPaneSourcePrivateTool(t *testing.T) {
	rf := newRun(t)
	raw := structuredTool("Mystery", "token", "private-value")
	log := Claude([]byte(raw))
	if !strings.Contains(log.CleanLog, "private-value") {
		t.Fatal(log.CleanLog)
	}
	write(t, rf, "raw.log", raw)
	write(t, rf, "clean.md", log.CleanMD)
	write(t, rf, "clean.log", log.CleanLog)
	finishRun(t, rf, "", "")
	var out strings.Builder
	if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.Contains(got, "private-value") || !strings.Contains(got, filepath.Join(rf.Dir(), "clean.log")) || !strings.Contains(got, "Mystery") {
		t.Error(got)
	}
}

func TestPaneSourceCleanOnly(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "clean.md", cleanBuild)
	var r paneReader
	r.read(rf, false, time.Time{})
	if len(r.entries) != 1 || r.entries[0].text != "*starting worker*" {
		t.Errorf("live entries %+v", r.entries)
	}
	r.read(rf, true, time.Time{})
	if len(r.entries) != 2 || r.entries[1].text != "go build" {
		t.Errorf("finished entries %+v", r.entries)
	}
}

func TestPaneSourceShorterClean(t *testing.T) {
	rf := newRun(t)
	var r paneReader
	write(t, rf, "clean.md", cleanBuild+"old output\n")
	r.read(rf, false, time.Time{})
	write(t, rf, "clean.md", "*starting worker*\nnew output\n")
	r.read(rf, true, time.Time{})
	if len(r.entries) != 2 || r.entries[0].text != "*starting worker*" || r.entries[1].text != "new output" {
		t.Errorf("replacement entries %+v", r.entries)
	}
}

func TestPaneSourceTurnWithoutSteps(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "raw.log", `{"type":"turn.started"}`+"\nERROR: runner disconnected\n")
	write(t, rf, "clean.md", cleanBuild)
	var r paneReader
	r.read(rf, true, time.Time{})
	if r.steps != 1 {
		t.Errorf("wanted one fallback step, got %d", r.steps)
	}
}
