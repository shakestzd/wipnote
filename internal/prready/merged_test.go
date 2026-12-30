package prready

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// stacked is a branch topic on top of the branch lower, whose two commits break
// rules and were squash merged into main. It returns lower's head.
func stacked(t *testing.T) (f fixture, lower string) {
	t.Helper()
	f = newFixture(t)
	f.git("checkout", "-q", "-b", "lower")
	f.write("low.go", "package a\n\nvar low = 1\n// "+leaked+"\n")
	f.commit("add low")
	f.write("low.go", "package a\n\nvar low = 2\n// "+leaked+"\n")
	f.write("CHANGELOG.md", strings.Replace(releasedLog, "- first\n", "- first\n- low\n", 1))
	f.commit("add low")
	lower = f.git("rev-parse", "HEAD")
	f.git("checkout", "-q", "main")
	f.git("merge", "-q", "--squash", "lower")
	f.commit("add low (#3)")
	f.git("checkout", "-q", "-B", "topic", "lower")
	f.write("low.go", "package a\n\nvar low = 3\n// "+leaked+"\n") // no fix: low is in main
	f.commit("raise low")
	return f, lower
}

func (f fixture) withoutMerged(b Branch, heads ...string) Branch {
	f.t.Helper()
	var pulls []gitwatch.MergedPull
	for i, head := range heads {
		pulls = append(pulls, gitwatch.MergedPull{Number: 3 + i, Head: head})
	}
	out, err := WithoutMerged(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, b, pulls)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func TestWithoutMerged(t *testing.T) {
	f, lower := stacked(t)
	in := f.input()
	if got := Check(in); len(got) < 5 {
		t.Fatalf("the merged commits give %+v, so this shows nothing", got)
	}
	in.Branch = f.withoutMerged(in.Branch, f.git("rev-parse", "lower~1"), lower)
	got := Check(in)
	only(t, got, RuleStacked, "first 2 commits", "#4", lower[:shortSHA])
	command, ok := strings.CutPrefix(got[0].Fix, "git fetch origin 'main' && ")
	if want := "git rebase --onto 'origin/main' " + lower; !ok || command != want {
		t.Errorf("fix %q, want the fetch and %q", got[0].Fix, want)
	}
	f.git("rebase", "-q", "--onto", "origin/main", lower)
	if got := Check(f.input()); len(got) != 0 {
		t.Errorf("after the command: %+v, want none", got)
	}
}

// What is wrong in the commits of the branch itself stays a finding.
func TestWithoutMerged_KeepsTheBranchsOwnFindings(t *testing.T) {
	f, lower := stacked(t)
	f.write("CHANGELOG.md", strings.Replace(releasedLog, "- first\n", "- first\n- low\n- mine\n", 1))
	f.write("b.go", "// "+leaked+"\n")
	mine := f.commit("add b")
	f.git("branch", "worker", mine)
	f.write("c.go", "package a\n")
	f.commit("fixup! add b")
	in := f.input()
	in.Branch = f.withoutMerged(in.Branch, lower)
	var rules []string
	for _, got := range slices.Concat(Check(in), Notices(in)) {
		rules = append(rules, got.Rule)
		if strings.Contains(got.Reason, "add low") {
			t.Errorf("a merged commit is judged: %+v", got)
		}
	}
	if want := []string{RuleFix, RuleStacked, RuleChangelog, RuleSecret, RuleStacked}; !slices.Equal(rules, want) {
		t.Errorf("findings %q, want %q", rules, want)
	}
}

func TestWithoutMerged_NoMatchChangesNothing(t *testing.T) {
	f, _ := stacked(t)
	b := f.read()
	for _, heads := range [][]string{nil, {f.git("rev-parse", "main")}, {"0123456789012345678901234567890123456789"}} {
		if got := f.withoutMerged(b, heads...); got.Merged != nil || len(got.Commits) != len(b.Commits) {
			t.Errorf("heads %q: merged %+v, %d commits", heads, got.Merged, len(got.Commits))
		}
	}
}
