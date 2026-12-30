package prready

import (
	"context"
	"path/filepath"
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
