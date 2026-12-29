package hooks

import (
	"os"
	"strings"
	"testing"
)

func TestResumeAndHandoffNotes(t *testing.T) {
	dir := briefProject(t, nil, "", "")
	if !strings.Contains(BuildResumeBrief(dir, canonGuardSession), "no notes yet") {
		t.Fatal("missing empty section")
	}
}
func TestResumeNotesCap(t *testing.T) {
	rows := `{"kind":"next","text":"go","time":"2026-01-01T12:00:00Z"}`
	rows += strings.Repeat(",\n"+`{"kind":"verified","text":"check next: ok","time":"2026-01-02T12:00:00Z"}`, 16)
	dir := briefProject(t, nil, "", `{"progress_notes":[`+rows+`]}`)
	data, e := os.ReadFile(writeUsageHandoff(dir, canonGuardSession, 100))
	if e != nil {
		t.Fatal(e)
	}
	for _, out := range []string{BuildResumeBrief(dir, canonGuardSession), string(data)} {
		if !strings.Contains(out, "## State of work") || !strings.Contains(out, "2026-01-01T12:00:00Z") || !strings.Contains(out, "go") || strings.Count(out, "verified") != 10 {
			t.Fatal(out)
		}
	}
}
