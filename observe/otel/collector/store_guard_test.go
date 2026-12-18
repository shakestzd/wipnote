package collector

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// repoWithNoStore is a git repo with no .wipnote/, as a project an app-owned
// store serves looks from its code root. HOME is scratch space.
func repoWithNoStore(t *testing.T) string {
	t.Helper()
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
	return repo
}

func assertNoStoreFolder(t *testing.T, repo string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(repo, ".wipnote")); err == nil {
		t.Fatal(".wipnote/ appeared in a repo with no store")
	}
}

// A collector bound to a code root recreated .wipnote/ with its lock and lease
// after the owner removed it (bug-3b6dcfb8).
func TestEnsureShared_RepoWithNoStoreMakesNothing(t *testing.T) {
	repo := repoWithNoStore(t)
	spawned := false
	spawn := func(string, string, int) (int, *os.Process, error) {
		spawned = true
		return 0, nil, os.ErrInvalid
	}
	if _, err := EnsureShared("collector", repo, spawn); err == nil {
		t.Fatal("EnsureShared succeeded in a repo with no store")
	}
	if spawned {
		t.Fatal("a collector was spawned for a repo with no store")
	}
	assertNoStoreFolder(t, repo)
}

func TestCheckCollectorLog_RepoWithNoStoreMakesNothing(t *testing.T) {
	repo := repoWithNoStore(t)
	if err := CheckCollectorLog(repo); err == nil {
		t.Fatal("CheckCollectorLog opened a log in a repo with no store")
	}
	assertNoStoreFolder(t, repo)
}

func TestWriteSharedSessionPID_RepoWithNoStoreMakesNothing(t *testing.T) {
	repo := repoWithNoStore(t)
	WriteSharedSessionPID(repo, "sess-1", os.Getpid(), 4318, SessionExport{})
	assertNoStoreFolder(t, repo)
}
