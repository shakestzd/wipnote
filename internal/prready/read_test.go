package prready

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// The patch for a reviewer leaves out the store, and the commits do not.
func TestRead_TheChangeLeavesOutTheStore(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	before := f.read()
	f.write(".wipnote/x.html", "record")
	f.commit("store")
	b := f.read()
	if len(b.Commits) != 2 || strings.Contains(b.Patch, "record") {
		t.Errorf("commits %d patch:\n%s", len(b.Commits), b.Patch)
	}
	if b.Tree != before.Tree || b.Head != f.git("rev-parse", "HEAD") {
		t.Errorf("head %s tree %s", b.Head, b.Tree)
	}
}

// The ready command may run below the root where the review ran.
func TestReviewTree_FromSubdirectory(t *testing.T) {
	f := newFixture(t)
	f.write("src/b.go", "package a\n")
	f.write(".wipnote/x.html", "record")
	f.commit("add b")
	b := f.read()
	r := gitwatch.ExecRunner{Dir: filepath.Join(f.dir, "src")}
	got, err := ReviewTree(t.Context(), r, b.Head)
	if err != nil || got != b.Tree {
		t.Fatalf("from src got %q, err %v, want %q", got, err, b.Tree)
	}
}

// A base that only this clone has can hold work that the checks did not read.
func TestRead_NeedsTheBaseOfOrigin(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	if _, err := Read(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, "main"); err == nil || !strings.Contains(err.Error(), "git fetch origin 'main'") {
		t.Fatalf("err %v, want a refusal", err)
	}
}

// A check that could not run is an error that says where, and never a pass.
func TestRead_AFailedBlameIsAnError(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	f.write("b.go", "package b\n")
	second := f.commit("change b")
	f.read()
	_, err := Read(context.Background(), failing{gitwatch.ExecRunner{Dir: f.dir}, "blame"}, "main")
	if err == nil || !strings.Contains(err.Error(), "b.go") || !strings.Contains(err.Error(), second) {
		t.Fatalf("err %v, want the file and commit %s", err, second)
	}
}

type failing struct {
	gitwatch.Runner
	word string
}

func (r failing) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	if slices.Contains(args, r.word) {
		return nil, []byte("fatal: broken"), 128, nil
	}
	return r.Runner.Run(ctx, name, args...)
}

// ReadAt judges the commit it is given against the base commit it is given,
// while another branch is checked out and this clone has no copy of the base.
func TestReadAt(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	at := f.git("rev-parse", "HEAD")
	f.write("c.go", "package a\n")
	f.commit("add c")
	whole := f.read()
	f.git("checkout", "-q", "main")
	f.git("update-ref", "-d", "refs/remotes/origin/main")
	from := Branch{Name: "topic", BaseName: "main", Base: "origin/main", BaseSHA: f.git("rev-parse", "main")}
	r := gitwatch.ExecRunner{Dir: f.dir}
	b, err := ReadAt(context.Background(), r, from, at)
	if err != nil || b.Name != "topic" || b.Head != at || len(b.Commits) != 1 || b.Commits[0].SHA != at || strings.Contains(b.Patch, "c.go") {
		t.Errorf("at the first commit: %+v, %v", b, err)
	}
	if b, err = ReadAt(context.Background(), r, from, "refs/heads/topic"); err != nil || !reflect.DeepEqual(b, whole) {
		t.Errorf("at the branch: %+v, %v\nwant %+v", b, err, whole)
	}
	if _, err = ReadAt(context.Background(), r, from, "main"); !errors.Is(err, ErrNoChange) {
		t.Errorf("at the base: %v, want no change", err)
	}
}

// Without a change of a file the commits are read and judged all the same: a
// push publishes them.
func TestReadAt_CommitsWithNoChange(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "// ghp_"+strings.Repeat("a", 36)+"\n")
	f.commit("add b")
	f.git("rm", "-q", "b.go")
	f.commit("remove b")
	from := Branch{Name: "topic", Base: "origin/main", BaseSHA: f.git("rev-parse", "main")}
	b, err := ReadAt(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, from, "HEAD")
	if !errors.Is(err, ErrNoChange) || len(b.Commits) != 2 {
		t.Errorf("%d commits, err %v: want both and no change", len(b.Commits), err)
	}
	if got := ofRule(Check(Input{Branch: b, Settings: Settings{MaxCommits: 9}}), RuleSecret); len(got) != 1 {
		t.Errorf("findings %+v, want the credential in the history", got)
	}
}

// A pull request is empty when its files are those of the base commit itself,
// wipnote's store aside.
func TestReadAt_ABaseThatHasTheSameFiles(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.write(".wipnote/x.html", "record")
	f.commit("add b")
	f.git("checkout", "-q", "main")
	f.write("b.go", "package a\n")
	f.commit("the same, squashed")
	from := Branch{Name: "topic", Base: "origin/main", BaseSHA: f.git("rev-parse", "main")}
	b, err := ReadAt(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, from, "topic")
	if !errors.Is(err, ErrNoChange) || len(b.Commits) != 1 {
		t.Errorf("%d commits, %v; want the commit and no change", len(b.Commits), err)
	}
}

// The base moved on, and the branch has no change of its own.
func TestRead_NoChangeBehindABaseThatMoved(t *testing.T) {
	for name, change := range map[string]func(fixture){
		"no commit":          func(fixture) {},
		"a change undone":    func(f fixture) { f.write("b.go", "x\n"); f.commit("add b"); f.git("rm", "-q", "b.go"); f.commit("out") },
		"only store records": func(f fixture) { f.write(".wipnote/x.html", "record"); f.commit("store") },
	} {
		f := newFixture(t)
		change(f)
		f.git("checkout", "-q", "main")
		f.write("other.go", "package a\n")
		f.commit("other work")
		f.git("update-ref", "refs/remotes/origin/main", "main")
		f.git("checkout", "-q", "topic")
		if _, err := Read(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, "main"); !errors.Is(err, ErrNoChange) {
			t.Errorf("%s: %v, want no change", name, err)
		}
	}
}

// countedRunner keeps each command that runs.
type countedRunner struct {
	gitwatch.Runner
	seen map[string]int
}

func (r countedRunner) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	r.seen[strings.Join(args, " ")]++
	return r.Runner.Run(ctx, name, args...)
}

func TestReadAt_ReadsNothingTwice(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "x\n")
	f.commit("add b")
	f.write("c.go", "x\n")
	f.commit("add c")
	r := countedRunner{gitwatch.ExecRunner{Dir: f.dir}, map[string]int{}}
	if _, err := ReadAt(context.Background(), r, Branch{Name: "topic", Base: "origin/main", BaseSHA: f.git("rev-parse", "main")}, "topic"); err != nil {
		t.Fatal(err)
	}
	for command, n := range r.seen {
		if n > 1 && !strings.Contains(command, "hash-object") { // the id of no files
			t.Errorf("%d times: git %s", n, command)
		}
	}
}

func TestSquashTarget(t *testing.T) {
	for subject, want := range map[string]string{"add b": "add b", "fixup! add b": "add b", "amend! fixup! fixup! squash! amend! add b": "add b"} {
		if got, ok := SquashTarget(subject); got != want || ok != (subject != want) {
			t.Errorf("%q: %q, %v", subject, got, ok)
		}
	}
}

func TestUnchanged(t *testing.T) {
	f := newFixture(t)
	f.write("b.go", "package a\n")
	f.commit("add b")
	head := f.git("rev-parse", "HEAD")
	check := func() error { return Unchanged(context.Background(), gitwatch.ExecRunner{Dir: f.dir}, head) }
	f.write(".wipnote/x.html", "the store may move on")
	f.commit("store")
	if err := check(); err != nil {
		t.Fatalf("err %v for a store commit", err)
	}
	f.write("b.go", "package b\n")
	if err := check(); err == nil || !strings.Contains(err.Error(), "b.go") {
		t.Fatalf("err %v, want b.go named", err)
	}
}
