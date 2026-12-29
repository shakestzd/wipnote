package prready

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/secretscan"
	"github.com/shakestzd/wipnote/internal/gitwatch"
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

// Limits names every rule, the repository's own ones with what they say here.
func TestLimits(t *testing.T) {
	f := withRules(t, "AGENTS.md", "Prefix every commit: feat:")
	f.write("b.go", "package a\n")
	f.commit("feat: add b")
	in := f.input()
	in.MaxCommits, in.Off = 3, []string{RuleFile}
	got := secretscan.Redact(regexp.MustCompile(` +`).ReplaceAllString(strings.Join(Limits(in), "\n"), " "))
	for _, want := range []string{"commit-count a push publishes at most 3 commits", "file-twice off", "credential no text",
		"commit-prefix each commit starts with one of feat:", "changelog-entry not a rule here", "Risk tier"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if len(Limits(in)) != len(rules) {
		t.Errorf("%d lines for %d rules", len(Limits(in)), len(rules))
	}
}

// What counts as new is more of the same content, wherever it is.
func TestGrown(t *testing.T) {
	home := func(who string) string { return "// /home/" + who + "/x\n" }
	login := func(c string) string { return "// ghp_" + strings.Repeat(c, 36) + "\n" }
	for name, c := range map[string]struct {
		change func(fixture)
		rules  []string // of the findings that are new
	}{
		"nothing":                 {func(f fixture) {}, nil},
		"another file name":       {func(f fixture) { f.git("mv", "b.go", "z.go") }, nil},
		"a copy":                  {func(f fixture) { f.write("z.go", home("somebody")+login("a")) }, []string{RuleHome, RuleSecret}},
		"a copy on the same line": {func(f fixture) { f.write("b.go", strings.TrimSpace(home("somebody"))+" "+home("somebody")+login("a")) }, []string{RuleHome}},
		"a comment on the line": {func(f fixture) {
			f.write("b.go", home("somebody")+"var x = 1 "+strings.TrimSpace(login("a"))+" // why\n")
		}, nil},
		"another line around it":        {func(f fixture) { f.write("b.go", "// see"+home("somebody")+login("a")) }, nil},
		"another credential in place":   {func(f fixture) { f.write("b.go", home("somebody")+login("b")) }, []string{RuleSecret}},
		"another home path in place":    {func(f fixture) { f.write("b.go", home("other")+login("a")) }, []string{RuleHome}},
		"another one on the same line":  {func(f fixture) { f.write("b.go", home("somebody:/home/other")+login("a")) }, []string{RuleHome}},
		"another id beside the old one": {func(f fixture) { f.git("commit", "-q", "--amend", "-m", "feat-11111111 and feat-22222222") }, []string{RuleItemID}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write("b.go", home("somebody")+login("a"))
			f.commit("feat-11111111")
			in := f.input()
			before := Check(in)
			if len(before) != 3 {
				t.Fatalf("the branch has %+v", before)
			}
			c.change(f)
			f.git("add", "-A")
			f.git("commit", "-q", "--amend", "--no-edit")
			in.Branch = f.read()
			var got []string
			for _, finding := range Grown(before, Check(in)) {
				got = append(got, finding.Rule)
			}
			if !slices.Equal(got, c.rules) {
				t.Errorf("new findings of %q, want %q", got, c.rules)
			}
		})
	}
}

// A line can come back to the files while the history holds no more of it, and
// the other way round.
func TestGrown_TheFilesAndTheHistoryCountApart(t *testing.T) {
	login := "// ghp_" + strings.Repeat("a", 36) + "\n"
	for name, c := range map[string]struct {
		change func(fixture)
		grown  bool
	}{
		"restored in the commit that removed it": {func(f fixture) {
			f.write("b.go", login)
			f.git("commit", "-q", "-a", "--amend", "--allow-empty", "--no-edit")
		}, true},
		"restored on top":             {func(f fixture) { f.write("b.go", login); f.commit("again") }, true},
		"added and removed once more": {func(f fixture) { f.write("b.go", login); f.commit("again"); f.write("b.go", "x\n"); f.commit("out") }, true},
		"another change":              {func(f fixture) { f.write("c.go", "x\n"); f.commit("add c") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write("b.go", login)
			f.write("a.go", "x\n")
			f.commit("add b")
			f.write("b.go", "x\n")
			f.commit("take it out")
			in := f.input()
			before := ofRule(Check(in), RuleSecret)
			c.change(f)
			in.Branch = f.read()
			if got := Grown(before, ofRule(Check(in), RuleSecret)); (len(got) > 0) != c.grown {
				t.Errorf("new findings %+v, want some: %v", got, c.grown)
			}
		})
	}
}

// A commit that only renames a file adds none of its content, and also not the
// part of its name that stays. Check lists both as before.
func TestGrown_ARenameOnTopIsNotNew(t *testing.T) {
	f := newFixture(t)
	login := "ghp_" + strings.Repeat("a", 36)
	f.write("old/"+login+".go", "// "+login+"\n// /ho"+"me/somebody/x\n")
	f.commit("add it")
	head := f.git("rev-parse", "HEAD")
	f.git("mv", "old", "new")
	f.commit("rename it")
	b, err := ReadAt(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, Branch{Base: head, BaseSHA: head}, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	now := Check(Input{Branch: b, Settings: Settings{MaxCommits: 9, Off: []string{RuleSections}}})
	if len(now) != 3 {
		t.Errorf("the rename has %+v, want the name, the home path and the credential", now)
	}
	if got := Grown(nil, now); len(got) != 0 {
		t.Errorf("new findings %+v, want none", got)
	}
}

// The reason names what is new, and not the old line before it. No finding
// carries the content that it was compared by.
func TestGrown_NamesTheNewLine(t *testing.T) {
	f := newFixture(t)
	old := "// ghp_" + strings.Repeat("a", 36) + "\n"
	f.write("b.go", old)
	f.commit("add b")
	in := f.input()
	before := Check(in)
	f.write("b.go", old+"// ghp_"+strings.Repeat("b", 36)+"\n")
	f.git("commit", "-q", "-a", "--amend", "--no-edit")
	in.Branch = f.read()
	got := Grown(before, Check(in))
	only(t, got, RuleSecret, "b.go:2")
	if text := fmt.Sprintf("%+v", got); strings.Contains(text, "more lines") || strings.Contains(text, "bbbb") {
		t.Errorf("finding %s", text)
	}
}

// More of the same is new for a rule that counts, and less of it is not.
func TestGrown_OfARuleThatCounts(t *testing.T) {
	f := newFixture(t)
	var states [][]Finding
	for _, text := range []string{"a", "b", "c"} {
		f.write("b.go", "package "+text+"\n")
		f.commit("change b")
		in := f.input()
		in.MaxCommits = 1
		states = append(states, Check(in))
	}
	rules := map[string]bool{}
	for _, one := range Grown(states[1], states[2]) {
		rules[one.Rule] = true
	}
	if !rules[RuleCommits] || !rules[RuleFile] || !rules[RuleFix] {
		t.Errorf("a third commit is new to %v", rules)
	}
	if got := Grown(states[2], states[1]); len(got) != 0 {
		t.Errorf("one commit less is new: %+v", got)
	}
}

// A rebase renames every commit. What the branch had before stays the same
// finding.
func TestGrown_AcrossARebase(t *testing.T) {
	f := newFixture(t)
	home := "// /home/" + "somebody/x\n"
	f.write("CHANGELOG.md", strings.Replace(releasedLog, "- first\n", "- first\n- late\n", 1))
	f.write("b.go", "package a\n"+home)
	f.commit("add b")
	f.write("b.go", "package b\n"+home)
	f.commit("add b")
	f.write("c.go", "package c\n")
	f.commit("fixup! add b")
	f.git("branch", "other", "topic~1")
	in := f.input()
	in.Title, in.Body, in.MaxCommits = "feat-11111111", "", 1
	before := Check(in)
	seen := map[string]bool{}
	for _, one := range before {
		seen[one.Rule] = true
	}
	for _, rule := range []string{RuleCommits, RuleFix, RuleFile, RuleStacked, RuleChangelog, RuleItemID, RuleHome, RuleSections} {
		if !seen[rule] {
			t.Errorf("the branch does not break %s, so this shows nothing about it", rule)
		}
	}
	f.git("commit", "-q", "--amend", "--no-edit", "--date=2020-01-01T00:00:00Z")
	in.Branch = f.read()
	if got := Grown(before, Check(in)); len(got) != 0 {
		t.Errorf("grown %+v, want none", got)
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
