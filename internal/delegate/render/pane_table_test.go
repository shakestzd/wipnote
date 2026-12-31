package render

import (
	"encoding/json"
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestPaneAlignedTable(t *testing.T) {
	table := "| Name | Value |\n| --- | --- |\n| 界 | `a|b` |\n| abcde | x\\|y |"
	raw, _ := json.Marshal(table)
	got := replayPane(t, 90, `{"type":"item.completed","item":{"type":"agent_message","text":`+string(raw)+"}}\n", "codex")
	if !strings.Contains(got, "Name   Value\n界     `a|b`\nabcde  x|y") || strings.Contains(got, "| ---") {
		t.Error(got)
	}
}

func TestPaneTableBlocks(t *testing.T) {
	table := "Key | Notes\n--- | ---\nOne | " + strings.Repeat("word ", 24) + "\nTwo | other"
	for _, colour := range []bool{true, false} {
		rf := newRun(t)
		finishRun(t, rf, table, "")
		var out strings.Builder
		if err := View(t.Context(), rf, &out, ViewOptions{Width: func() int { return 32 }, Color: &colour}); err != nil {
			t.Fatal(err)
		}
		got := ansi.Strip(out.String())
		if !strings.Contains(got, "One\n  Notes: word") || !strings.Contains(got, "\n         word") || !strings.Contains(got, "\n\nTwo\n  Notes: other") || strings.Contains(got, "--- |") {
			t.Error(got)
		}
		if colour != strings.Contains(out.String(), styles.bold.Render("One")) {
			t.Error(out.String())
		}
	}
}

func TestPaneLegacyTables(t *testing.T) {
	table := "| Name | Value |\n|---|---|\n| First | two |"
	got := runAnswer(t, false, "### Assistant\n\n"+table+"\n", "\x60\x60\x60\n"+table+"\n\x60\x60\x60")
	if !strings.Contains(got, "Name   Value\nFirst  two") || strings.Count(got, table) != 1 {
		t.Error(got)
	}
}
