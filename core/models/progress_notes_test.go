package models

import (
	"strings"
	"testing"
)

func TestProgressNoteMarkdown(t *testing.T) {
	notes := ProgressNotes{{Kind: "state", Text: "example <strong>unfinished"}, {Kind: "verified", Text: "later"}}
	out := notes.StateOfWork(0, nil)
	if !strings.Contains(out, "example &lt;strong&gt;unfinished") || !strings.Contains(out, "verified: later") || notes[0].Text != "example <strong>unfinished" {
		t.Fatal(out)
	}
}

func TestProgressNoteMarkdownFormatting(t *testing.T) {
	notes := ProgressNotes{{Kind: "state", Text: "*bold* [link](url)"}}
	if out := notes.StateOfWork(0, nil); !strings.Contains(out, `\*bold\* \[link\](url)`) {
		t.Fatal(out)
	}
}
