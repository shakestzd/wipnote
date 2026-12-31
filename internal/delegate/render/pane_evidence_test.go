package render

import (
	"strings"
	"testing"
	"time"
)

func TestPaneCcxSources(t *testing.T) {
	md := Ccx([]byte(golden(t, "../oneshot/testdata/ccx_own.jsonl")), nil).CleanMD
	for _, first := range []string{"raw.log", "clean.md"} {
		t.Run(first, func(t *testing.T) {
			rf := newRun(t)
			write(t, rf, "job.json", `{"kind":"ccx"}`)
			var r paneReader
			r.job(rf)
			files := map[string]string{"clean.md": md, "raw.log": "ERROR: ccx warning\n"}
			write(t, rf, first, files[first])
			r.read(rf, false, time.Time{})
			delete(files, first)
			for name, data := range files {
				write(t, rf, name, data)
			}
			r.read(rf, true, time.Time{})
			var text string
			for _, e := range r.entries {
				text += e.text
			}
			if r.source() != "clean.md" || !strings.Contains(text, "extends") || strings.Count(text, "ERROR: ccx warning") != 1 {
				t.Errorf("source %s, entries %q", r.source(), text)
			}
		})
	}
}

func TestPaneListExitEvidence(t *testing.T) {
	raw := execution("cat a", "", 0) + execution("cat b | head", "", 0)
	if got := replayPane(t, 60, raw, "codex"); !strings.Contains(got, "✓ $ cat a") || !strings.Contains(got, "✓ $ cat b | head") {
		t.Error(got)
	}
}
