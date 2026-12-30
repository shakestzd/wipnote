package prready

import (
	"context"
	"errors"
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

// open is an open pull request of branch, at the commit it has here.
func (f fixture) open(number int, branch, base string) gitwatch.OpenPR {
	f.t.Helper()
	return gitwatch.OpenPR{Number: number, Branch: branch, Base: base, HeadSHA: f.git("rev-parse", branch)}
}

// It is a finding when the other branch brings the commits to the base in a pull
// request of its own, also after it moved on. Only then is the check sure.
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
	in := f.input()
	in.OpenPulls.List = []gitwatch.OpenPR{f.open(4, "main", "x"), f.open(5, "parent", "main")}
	got := Check(in)
	only(t, got, RuleStacked, "shares 1 commits with parent that origin/main does not have", "#5", shared+" parent work")
	if !strings.Contains(got[0].Fix, "--base 'parent'") || len(Notices(in)) != 0 {
		t.Errorf("fix %q, notices %+v", got[0].Fix, Notices(in))
	}

	fork, moved := f.open(5, "parent", "main"), f.open(5, "parent", "main")
	fork.Fork, moved.HeadSHA = true, f.git("rev-parse", "main")
	for name, pulls := range map[string]OpenPulls{
		"no pull request":         {},
		"a fork's":                {List: []gitwatch.OpenPR{fork}},
		"at an unknown commit":    {List: []gitwatch.OpenPR{moved}},
		"its base is this branch": {List: []gitwatch.OpenPR{f.open(5, "parent", "topic")}},
	} {
		in.OpenPulls = pulls
		if got := Check(in); len(got) != 0 {
			t.Errorf("%s: findings %+v, want none", name, got)
		}
		notice(t, in, "[stacked-branch]", "with parent", shared+" parent work")
	}
	in.OpenPulls = OpenPulls{List: []gitwatch.OpenPR{f.open(5, "parent", "main")}}
	in.Branch.BaseName = "parent" // on top of it, with an old copy of it here
	notice(t, in, "with parent")
}

// An upper branch sits on an older version of this one, so the two share its
// first commit. That is no reason to refuse, also when the upper one and one on
// top of it have pull requests.
func TestCheck_AnUpperBranchOnAnOlderVersion(t *testing.T) {
	f := newFixture(t)
	f.write("a.go", "package a\n")
	shared := f.commit("first")
	f.write("b.go", "package a\n")
	f.commit("second")
	f.git("checkout", "-q", "-b", "upper")
	f.write("c.go", "package a\n")
	f.commit("upper work")
	f.git("checkout", "-q", "-b", "upper-two")
	f.write("d.go", "package a\n")
	f.commit("more upper work")
	f.git("checkout", "-q", "topic")
	f.write("b.go", "package a // new\n")
	f.git("commit", "-q", "-a", "--amend", "-m", "second")
	in := f.input()
	in.OpenPulls.List = []gitwatch.OpenPR{f.open(6, "upper", "topic"), f.open(7, "upper-two", "upper")}
	if got := Check(in); len(got) != 0 {
		t.Errorf("findings %+v, want none", got)
	}
	got := NoticeLines(Notices(in))
	if len(got) != 2 || !strings.Contains(got[0], "with upper that") || !strings.Contains(got[1], "with upper-two that") || !strings.Contains(got[0], shared+" first") {
		t.Errorf("notices %q, want one for each branch", got)
	}
	in.OpenPulls = OpenPulls{Err: errors.New("HTTP 502")}
	if got := NoticeLines(Notices(in)); len(Check(in)) != 0 || !strings.Contains(got[0], "Not checked whether they are in an open pull request: HTTP 502") {
		t.Errorf("after a failed read: %q", got)
	}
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
	in := f.input()
	if got := Check(in); len(got) != 0 {
		t.Errorf("findings %+v, want none", got)
	}
	notice(t, in, "backup", mine+" my first commit")
	in.OpenPulls.List = []gitwatch.OpenPR{f.open(5, "backup", "main")}
	got := Check(in)
	only(t, got, RuleStacked, "backup")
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
	b.Stacked = []Stacked{{Name: "other", Last: "0123456789"}}
	in := Input{Branch: b, Title: "t", Body: goodBody, OpenPulls: OpenPulls{List: []gitwatch.OpenPR{{Branch: "other"}}}} // MaxCommits 0 brings the count finding too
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
