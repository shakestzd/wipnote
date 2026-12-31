package render

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestPaneFoldMetadata(t *testing.T) {
	for _, kind := range []string{"claude", "ccx"} {
		t.Run(kind, func(t *testing.T) {
			rf := newRun(t)
			write(t, rf, "job.json", `{"kind":"`+kind+`"}`)
			write(t, rf, "clean.md", `<!-- fold closed: Read: tsconfig.json · 4 lines -->
<!-- /fold -->
<!-- fold closed: Read: tsconfig.json · 1 line -->
<!-- /fold -->
<!-- fold closed: Bash: cat tsconfig.json · no output -->
<!-- /fold -->
<!-- fold closed: Read: a · b.txt · 1 line -->
<!-- /fold -->
<!-- fold open: Bash: echo 'a · exit 2 · b' · 1 line · error -->
oops
<!-- /fold -->
`)
			finishRun(t, rf, "Done", "")
			var out strings.Builder
			if err := View(t.Context(), rf, &out, ViewOptions{}); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			for _, want := range []string{"• Read 1 file", "tsconfig.json", "• $ cat tsconfig.json", "a · b.txt", "✗ $ echo 'a · exit 2 · b'\n    oops"} {
				if !strings.Contains(got, want) {
					t.Errorf("missing %q:\n%s", want, got)
					break
				}
			}
			if strings.Contains(got, " · 4 lines") {
				t.Error("fold metadata leaked into target")
			}
		})
	}
	got := runAnswer(t, false, "<!-- fold closed: Bash: echo 'x · exit 2 · y' · exit 0 · 1 line -->\n<!-- /fold -->\n", "Done")
	if !strings.Contains(got, "✓ $ echo 'x · exit 2 · y'") {
		t.Error(got)
	}
}

func TestPaneShellSyntax(t *testing.T) {
	for _, cmd := range []string{
		"cat missing; wc -l x", "cat missing | wc -l", "cat a || cat b", "cat a | sh", "cat a && cat b",
		"rg 'a|b' x && sed -n '1p;3p' y", "cat a; cat b || cat c",
		`echo "$(false)"`, "echo \"\x60false\x60\"", `echo "$VAR"`, `echo "\$(x)"`,
		`echo "\\$(x)"`, `echo '$(x)'`, "go test ./... 2>&1", "go test ./... &", "go test ./... 2>&1 | cat",
	} {
		if got := replayPane(t, 60, execution(cmd, "", 0), "codex"); !strings.Contains(got, "✓ $ "+cmd) {
			t.Error(got)
		}
	}
}

func TestPaneNoDetailRoom(t *testing.T) {
	for _, width := range []int{30, 35} {
		v := viewer{cols: width}
		e := paneEntry{targets: []string{"alpha.go", "beta.go"}, queries: []string{"x", "y"}}
		if width == 35 {
			e.elapsed = 12500 * time.Millisecond
		}
		got := v.drawStep(e, time.Time{})
		if !strings.HasPrefix(got, "✓ Read 2 files, searched 2×") || strings.Contains(got, "alpha") || ansi.StringWidth(got) > width || width == 35 && !strings.HasSuffix(got, "12.5s") {
			t.Errorf("%d columns: %q", width, got)
		}
	}
}

func TestPaneLiteralFoldSuffix(t *testing.T) {
	for _, title := range []string{"Read: file · exit 2 · 4 lines", "Bash: echo file · exit 2 · no output"} {
		var r paneReader
		r.harness = "ccx"
		r.fold(Part{Title: title})
		if got := r.entries[0].text; !strings.HasSuffix(got, "file · exit 2") {
			t.Errorf("lost literal exit text in %q: %q", title, got)
		}
	}
}
