package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The writer daemon's log made .wipnote/logs/ in a code root with no store
// (bug-3b6dcfb8). It must leave such a repo alone and start nothing.
func TestSpawnHeadlessWriter_RepoWithNoStoreMakesNothing(t *testing.T) {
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
	if err := spawnHeadlessWriter("/usr/bin/true", repo); err == nil {
		t.Fatal("spawnHeadlessWriter started a writer for a repo with no store")
	}
	if _, err := os.Lstat(filepath.Join(repo, ".wipnote")); err == nil {
		t.Fatal(".wipnote/ appeared in a repo with no store")
	}
}
