package render

import (
	"strings"
	"testing"
)

func TestPaneThinking(t *testing.T) {
	rf := newRun(t)
	write(t, rf, "raw.log", `{"type":"item.completed","item":{"type":"reasoning","text":"Considering it."}}`+"\n"+messageEvent)
	finishRun(t, rf, "done", "")
	var out strings.Builder
	colour := true
	if err := View(t.Context(), rf, &out, ViewOptions{Color: &colour}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), styles.dim.Render("Considering it.")) || strings.Contains(out.String(), styles.dim.Render("Checking the files.")) {
		t.Error(out.String())
	}
}
