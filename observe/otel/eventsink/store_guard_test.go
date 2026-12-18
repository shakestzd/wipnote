package eventsink

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The event sink made .wipnote/sessions/<id>/ in whatever folder it was given,
// a code root with no store included (bug-3b6dcfb8).
func TestNewSink_RepoWithNoStoreMakesNothing(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(base, "home"))
	repo := filepath.Join(base, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if s, err := newSink(repo, "sess-1"); err == nil {
		_ = s.Close()
		t.Fatal("newSink opened a sink in a repo with no store")
	}
	if _, err := os.Lstat(filepath.Join(repo, ".wipnote")); err == nil {
		t.Fatal(".wipnote/ appeared in a repo with no store")
	}
}
