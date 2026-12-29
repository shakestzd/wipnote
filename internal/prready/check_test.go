package prready

import (
	"strings"
	"testing"
)

// goodBody has every default section, each with text.
var goodBody = func() string {
	var b strings.Builder
	for _, s := range defaultSections {
		b.WriteString("## " + s + "\ntext\n\n")
	}
	return b.String()
}()

// input is a passing title and description for the fixture's branch.
func (f fixture) input() Input {
	return Input{Branch: f.read(), Title: "Add a thing", Body: goodBody, Settings: Settings{MaxCommits: DefaultMaxCommits}}
}

// only fails unless got is one finding of rule whose reason holds each word.
func only(t *testing.T, got []Finding, rule string, words ...string) {
	t.Helper()
	if len(got) != 1 || got[0].Rule != rule || got[0].Fix == "" {
		t.Fatalf("findings %+v, want one of %s with a fix", got, rule)
	}
	for _, w := range words {
		if !strings.Contains(got[0].Reason, w) {
			t.Errorf("reason %q does not name %q", got[0].Reason, w)
		}
	}
}

// ofRule are the findings of one rule.
func ofRule(all []Finding, rule string) []Finding {
	var out []Finding
	for _, f := range all {
		if f.Rule == rule {
			out = append(out, f)
		}
	}
	return out
}
