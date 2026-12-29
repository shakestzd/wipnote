package prready

import (
	"context"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

func TestCheck_ACleanBranchPasses(t *testing.T) {
	f := newFixture(t)
	f.write("new.go", "package a\n")
	f.write("CHANGELOG.md", "# Changelog\n\n## [Unreleased]\n\n### Added\n- next\n- mine\n\n## [1.0.0]\n\n### Added\n- first\n")
	f.commit("feat: add new")
	f.write("other.go", "package a\n")
	f.commit("feat: add other")
	if got := Check(f.input()); len(got) != 0 {
		t.Fatalf("findings %+v, want none", got)
	}
}

// A push sends the commits of merges and of the store like any other, so the
// limit and the subject rules count them. The file rules do not.
func TestCheck_EveryPublishedCommitCounts(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.write(".wipnote/x.html", "a")
	first := f.commit("store")
	f.write(".wipnote/x.html", "b")
	second := f.commit("store")
	f.merge("fixup! add b")
	in := f.input()
	in.MaxCommits = 3
	got := Check(in)
	only(t, ofRule(got, RuleCommits), RuleCommits, "4 commits")
	if fix := ofRule(got, RuleFix); len(fix) != 2 || !strings.Contains(fix[0].Reason, first+" and "+second) || !strings.Contains(fix[1].Reason, "fixup! add b") {
		t.Errorf("findings %+v, want the repeated subject and the merge", fix)
	}
	if got := ofRule(got, RuleFile); len(got) != 0 {
		t.Errorf("a file rule counts the store: %+v", got)
	}
	in.MaxCommits = 4
	if got := ofRule(Check(in), RuleCommits); len(got) != 0 {
		t.Errorf("findings %+v with a limit of 4", got)
	}
}

func TestCheck_ACommitThatFixesTheBranchsOwnCode(t *testing.T) {
	for name, text := range map[string]string{
		"a changed line":      "package a\n\nfunc b() {\n\tthree(1)\n}\n",
		"a line put between":  "package a\n\nfunc b() {\n\tif ok {\n\t\treturn\n\t}\n\tthree()\n}\n",
		"a deleted line":      "package a\n\nfunc b() {\n}\n",
		"a line at the start": "// Package a.\npackage a\n\nfunc b() {\n\tthree()\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write("b.go", "package a\n\nfunc b() {\n\tthree()\n}\n")
			first := f.commit("feat: add b")
			f.write("b.go", text)
			second := f.commit("feat: handle more")
			only(t, ofRule(Check(f.input()), RuleFix), RuleFix, first, second, "b.go")
		})
	}
}

// A second commit in a file is not a fix when it changes only older code.
func TestCheck_ACommitThatChangesOldCodeIsNoFix(t *testing.T) {
	f := newFixture(t)
	f.write("base.go", "// Package a.\npackage a\n\nfunc a() {\n\tone()\n\ttwo()\n}\n")
	f.commit("docs: describe a")
	f.write("base.go", "// Package a.\npackage a\n\nfunc a() {\n\tone()\n\ttwo(2)\n}\n")
	f.commit("fix: pass two")
	got := Check(f.input())
	only(t, got, RuleFile, "base.go", "2 commits")
}

func TestCheck_AutosquashCommits(t *testing.T) {
	for _, prefix := range []string{"fixup! ", "squash! ", "amend! "} {
		f := newFixture(t)
		f.write("b.go", "package a\n")
		f.commit("add b")
		f.write("c.go", "package a\n")
		sha := f.commit(prefix + "add b")
		only(t, Check(f.input()), RuleFix, sha, prefix+"add b")
	}
}

func TestCheck_AFileInTwoCommits(t *testing.T) {
	f := newFixture(t)
	name := "a b\"é.bin" // git quotes this name in a patch
	f.write(name, "\x00\x01")
	first := f.commit("add it")
	f.write(name, "\x00\x02")
	second := f.commit("change it")
	only(t, ofRule(Check(f.input()), RuleFile), RuleFile, name, first, second)
}

// It is a finding also after the other branch moved on.
func TestCheck_ABranchFromAnotherBranch(t *testing.T) {
	f := newFixture(t)
	f.git("checkout", "-q", "-b", "parent")
	f.write("p.go", "package a\n")
	shared := f.commit("parent work")
	f.git("checkout", "-q", "-B", "topic")
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.git("checkout", "-q", "parent")
	f.write("q.go", "package a\n")
	f.commit("more parent work")
	f.git("checkout", "-q", "topic")
	only(t, Check(f.input()), RuleStacked, "shares 1 commits with parent that origin/main does not have: "+shared+" parent work")
}

// A backup made from this branch looks like a parent. No printed command may
// drop the commit that the two share.
func TestCheck_ABackupBranchLosesNoWork(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package a\n")
	mine := f.commit("my first commit")
	f.git("branch", "backup")
	f.write("b.go", "package a\n")
	f.commit("my second commit")
	got := Check(f.input())
	only(t, got, RuleStacked, "backup", mine+" my first commit")
	if strings.Contains(got[0].Fix, "rebase") || strings.Contains(got[0].Fix, "--onto") {
		t.Errorf("the fix can drop work: %q", got[0].Fix)
	}
}

// A branch name can hold characters that a shell acts on.
func TestCheck_CommandsQuoteNames(t *testing.T) {
	f := newFixture(t)
	f.git("branch", "-m", "main", "main;id")
	f.write("b.go", "package a\n")
	f.commit("fixup! add b")
	f.git("update-ref", "refs/remotes/origin/main;id", "main;id")
	b, err := Read(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, "main;id")
	if err != nil {
		t.Fatal(err)
	}
	b.Stacked = &Stacked{Name: "other", Last: "0123456789"}
	in := Input{Branch: b, Title: "t", Body: goodBody} // MaxCommits 0 brings the count finding too
	got := Check(in)
	if len(got) != 3 {
		t.Fatalf("findings %+v, want 3", got)
	}
	for _, finding := range got {
		if !strings.Contains(finding.Fix, "'origin/main;id'") {
			t.Errorf("[%s] prints an unquoted name: %q", finding.Rule, finding.Fix)
		}
	}
}

// A file that comes back after a commit removed it has no earlier lines.
func TestRead_AFileThatComesBack(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.git("rm", "-q", "b.go")
	f.git("commit", "-q", "-m", "remove b")
	f.write("b.go", "package a\n")
	f.commit("add b again")
	only(t, ofRule(Check(f.input()), RuleFile), RuleFile, "3 commits")
}

// The branch's own remote copy, and a second name for its tip, are not
// another branch.
func TestCheck_OwnCopiesAreNotAnotherBranch(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.git("update-ref", "refs/remotes/origin/topic", "HEAD")
	f.write("c.go", "package a\n")
	f.commit("add c")
	f.git("branch", "same-tip")
	if got := Check(f.input()); len(got) != 0 {
		t.Fatalf("findings %+v, want none", got)
	}
}
