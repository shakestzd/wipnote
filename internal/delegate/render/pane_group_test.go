package render

import (
	"strings"
	"testing"
)

func TestPaneRecordedGroups(t *testing.T) {
	cmds := []string{
		"cat -n src/mailbox.go && cat -n cmd/answer.go | head -145 && cd src && cat -n observe.go | tail -105 && cat -n stop.go | head -260 && rg -n 'AcceptsInput|\\.Prompt\\(' -g '!**/*test.go'",
		"cat -n src/answer.go && cat -n src/stop.go | sed -n '260,278p' && rg -n 'AcceptsInput|StateWorking' src cmd/* --glob '!**/*test.go' | head -105 && rg -n 'Guard|timeout' core -g '!**/*test.go' && cat -n src/results.go | head -90",
		"nl -ba plan.yaml && ls src/{session,runstore}",
		"wc -l plan.yaml && sed -n '3,10p' plan.yaml | sort | uniq | cut -c1-10 | wc -l",
		"head -n 3 src/mailbox.go | grep -Ei 'caller|dead' && tail -n 5 src/results.go",
	}
	var raw string
	for _, cmd := range cmds {
		raw += execution(cmd, "", 0)
	}
	got := replayPane(t, 90, raw, "codex")
	if strings.Count(got, "✓ $ ") != 5 || !strings.Contains(got, "✓ $ nl -ba plan.yaml && ls src/{session,runstore}") {
		t.Error(got)
	}
}

func TestPaneReadDetails(t *testing.T) {
	for _, pair := range [][2]string{
		{"rg -n 'one|two' src", "✓ $ rg -n 'one|two' src"},
		{"cat a ./a", "✓ $ cat a ./a"},
		{"ls -la", "✓ $ ls -la"},
		{"cd src && cat x > out", "✓ $ cd src && cat x > out"},
		{"sed -n '1p;3,4p' a", "✓ $ sed -n '1p;3,4p' a"},
	} {
		got := replayPane(t, 80, execution(pair[0], "", 0), "codex")
		if !strings.Contains(got, pair[1]) {
			t.Error(got)
		}
	}
}

func TestPaneStructuredGroups(t *testing.T) {
	searches := structuredTool("Grep", "pattern", "alpha") + structuredTool("Glob", "pattern", "*.go")
	reads := structuredRead("src/a.go") + structuredRead("src/a.go") + structuredRead("src/b.go") + structuredRead("src/c.go")
	got := replayPane(t, 80, searches+structuredTool("Bash", "command", "cat a")+reads+searches, "claude-print")
	for _, want := range []string{"• Search 2×", "alpha, *.go", "• $ cat a", "• Read 3 files, searched 2×", "a.go, b.go +1"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}
