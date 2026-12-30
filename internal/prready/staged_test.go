package prready

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// staged returns what the commit adds to the findings of the branch.
func (f fixture) staged(s Staging) ([]Finding, error) {
	f.t.Helper()
	f.git("update-ref", "refs/remotes/origin/main", "main")
	if s.Dir == "" {
		s.Dir = f.dir
	}
	before, after, err := ReadStaged(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, "main", "topic", s)
	if err != nil {
		return nil, err
	}
	in := Input{Settings: Settings{MaxCommits: DefaultMaxCommits, Off: []string{RuleSections}}}
	in.Branch = before
	old := Check(in)
	in.Branch = after
	return Grown(old, Check(in)), nil
}

func TestReadStaged_TakesWhatTheCommitTakes(t *testing.T) {
	for name, tc := range map[string]struct {
		prepare func(fixture)
		s       Staging
		words   []string // of the one finding, or none
	}{
		"the stage":           {func(f fixture) { f.git("add", "b.go") }, Staging{}, []string{"b.go", "the staged one"}},
		"nothing staged":      {func(fixture) {}, Staging{}, nil},
		"all tracked files":   {func(fixture) {}, Staging{All: true}, []string{"b.go"}},
		"a path":              {func(f fixture) { f.git("add", "new.go") }, Staging{Paths: []string{"b.go"}}, []string{"b.go"}},
		"a path, not a stage": {func(f fixture) { f.git("add", "b.go") }, Staging{Paths: []string{"base.go"}}, nil},
		"a path and a stage":  {func(f fixture) { f.git("add", "b.go") }, Staging{Paths: []string{"base.go"}, Include: true}, []string{"b.go"}},
		"an add before it":    {func(fixture) {}, Staging{Adds: []Add{{Args: []string{"-A"}}}}, []string{"b.go"}},
		"an amend":            {func(f fixture) { f.git("add", "b.go") }, Staging{Amend: true}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write("b.go", "package a\n")
			f.commit("add b")
			f.write("b.go", "package a\n\nvar b = 1\n")
			f.write("new.go", "package a\n")
			f.write("base.go", "package base\n")
			tc.prepare(f)
			status, objects := f.git("status", "--porcelain"), f.git("count-objects")
			if tc.s.Message == "" && !tc.s.Amend {
				tc.s.Message = "change it"
			}
			for i := range tc.s.Adds {
				tc.s.Adds[i].Dir = f.dir
			}
			got, err := f.staged(tc.s)
			if err != nil {
				t.Fatal(err)
			}
			if len(tc.words) == 0 && len(got) != 0 {
				t.Fatalf("findings %+v, want none", got)
			}
			if len(tc.words) > 0 {
				twice := ofRule(got, RuleFile)
				only(t, twice, RuleFile, tc.words...)
				if !strings.Contains(twice[0].Fix, "git commit --fixup="+f.git("rev-parse", "HEAD")[:shortSHA]+" && ") {
					t.Errorf("the fix does not fold the staged change: %q", twice[0].Fix)
				}
			}
			if f.git("status", "--porcelain") != status || f.git("count-objects") != objects {
				t.Error("the read changed the clone")
			}
		})
	}
}

// An amend takes the stage, unless --only says that it changes the message alone.
func TestReadStaged_AnAmend(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.write("s.go", "// AKIA"+"ABCDEFGHIJKLMNOP\n")
	f.git("add", "s.go")
	got, err := f.staged(Staging{Amend: true})
	if err != nil {
		t.Fatal(err)
	}
	only(t, got, RuleSecret, "s.go", "credential")
	if got, err = f.staged(Staging{Amend: true, Only: true, Message: "add b again"}); err != nil || len(got) != 0 {
		t.Errorf("findings %+v, err %v: want none for the message alone", got, err)
	}
}

func TestReadStaged_JudgesTheMessage(t *testing.T) {
	f := withRules(t, "AGENTS.md", "Prefix every commit: feat:")
	f.write("b.go", "package a\n")
	f.git("add", "b.go")
	got, err := f.staged(Staging{Message: "add b"})
	if err != nil {
		t.Fatal(err)
	}
	only(t, got, RulePrefix, "the staged commit", "feat:", "add b")
}

// The commit is refused, so its fix cannot start with the commit.
func TestReadStaged_AStructureCommitGoesBelow(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	behavior := f.commit("feat: add b")
	f.write("c.go", "package a\n")
	f.git("add", "c.go")
	got, err := f.staged(Staging{Message: "tidy: move c"})
	if err != nil {
		t.Fatal(err)
	}
	only(t, got, RuleStructure, behavior, "the staged commit")
	if fix := got[0].Fix; strings.HasPrefix(fix, "commit it") || !strings.HasPrefix(fix, "git stash && git rebase -i 'origin/main'") {
		t.Errorf("the fix is %q", fix)
	}
}

// git commit takes the files that it knows, and no new one in the same folder.
func TestReadStaged_APathTakesOnlyKnownFiles(t *testing.T) {
	found := "// AKIA" + "ABCDEFGHIJKLMNOP\n"
	add := func(f fixture, args ...string) []Add { return []Add{{Dir: f.dir, Args: args}} }
	for name, tc := range map[string]struct {
		change func(fixture, *Staging)
		want   string // the file that the one finding names, or none
	}{
		"a new file":            {func(f fixture, _ *Staging) { f.write("lib/new.go", found) }, ""},
		"a new file, include":   {func(f fixture, s *Staging) { f.write("lib/new.go", found); s.Include = true }, ""},
		"a tracked file":        {func(f fixture, _ *Staging) { f.write("lib/a.go", found) }, "lib/a.go"},
		"a tracked, include":    {func(f fixture, s *Staging) { f.write("lib/a.go", found); s.Include = true }, "lib/a.go"},
		"a staged new file":     {func(f fixture, _ *Staging) { f.write("lib/new.go", found); f.git("add", "lib/new.go") }, "lib/new.go"},
		"a new file of an add":  {func(f fixture, s *Staging) { f.write("lib/new.go", found); s.Adds = add(f, "--", "lib/new.go") }, "lib/new.go"},
		"an add of other files": {func(f fixture, s *Staging) { f.write("new.go", found); s.Adds = add(f, "--", "new.go") }, ""},
		"a file taken out of the stage": {func(f fixture, _ *Staging) {
			f.write("lib/a.go", found)
			f.git("rm", "-q", "--cached", "lib/a.go")
		}, "lib/a.go"},
		"a deleted file": {func(f fixture, _ *Staging) { f.git("rm", "-q", "lib/a.go") }, ""},
		"from a folder": {func(f fixture, s *Staging) {
			f.write("lib/a.go", found)
			s.Dir, s.Paths = f.dir+"/other", []string{"../lib"}
		}, "lib/a.go"},
		"a pattern":           {func(f fixture, s *Staging) { f.write("lib/a.go", found); s.Paths = []string{"*.go"} }, "lib/a.go"},
		"a pattern of an add": {func(f fixture, s *Staging) { f.write("lib/a.go", found); s.Paths, s.Adds = nil, add(f, "--", "*.go") }, "lib/a.go"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.write("lib/a.go", "package a\n")
			f.write("other/a.go", "package a\n")
			f.commit("add lib")
			s := Staging{Message: "change lib", Paths: []string{"lib/"}}
			tc.change(f, &s)
			got, err := f.staged(s)
			if err != nil {
				t.Fatal(err)
			}
			if got = ofRule(got, RuleSecret); tc.want == "" && len(got) > 0 {
				t.Errorf("findings %+v, want none", got)
			} else if tc.want != "" {
				only(t, got, RuleSecret, tc.want)
			}
		})
	}
}

// A branch can end where it began. Its commits are public all the same.
func TestReadStaged_ARevertToTheBase(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.git("rm", "-q", "b.go")
	got, err := f.staged(Staging{Message: "Revert /Us" + "ers/someone/x"})
	if err != nil {
		t.Fatal(err)
	}
	only(t, ofRule(got, RuleHome), RuleHome, "the message of the staged commit")
	f.git("commit", "-q", "-m", "Revert /Us"+"ers/someone/x")
	f.write("c.go", "package a\n")
	f.git("add", "c.go")
	if got, err = f.staged(Staging{Message: "add c"}); err != nil || len(got) != 0 {
		t.Errorf("findings %+v, err %v: want none for what the branch had before", got, err)
	}
}

// No rule for a commit uses the template, another branch or the fingerprint of
// a review.
func TestReadStaged_ReadsOnlyWhatACommitNeeds(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.git("branch", "other")
	f.write("c.go", "package a\n")
	f.git("add", "c.go")
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	if _, err := f.staged(Staging{Message: "add c"}); err != nil {
		t.Fatal(err)
	}
	ran, err := os.ReadFile(trace)
	if err != nil || !strings.Contains(string(ran), "commit-tree") {
		t.Fatalf("no trace: %v", err)
	}
	for _, unwanted := range []string{"for-each-ref", ".github/", "hash-object"} {
		if strings.Contains(string(ran), unwanted) {
			t.Errorf("it ran git with %s", unwanted)
		}
	}
}

func TestReadStaged_TheEndOfTheTime(t *testing.T) {
	f := newFixture(t)
	f.git("update-ref", "refs/remotes/origin/main", "main")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := ReadStaged(ctx, gitwatch.ExecRunner{Dir: f.dir}, "main", "topic", Staging{Dir: f.dir})
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "git fetch") {
		t.Errorf("err %v, want the end of the time", err)
	}
}
