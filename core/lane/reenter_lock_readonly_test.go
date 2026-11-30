package lane_test

// Tests for the seventh-review finding on feat-7e33d2ab (bug-26a6350c): a
// launch whose item lock cannot be opened may answer "no lane" only when no
// start can be in progress. That holds when this process cannot write the
// lock's folder: a start could not take the lock either. Any other lock
// failure stops the launch with the lock error, since a start may hold the
// lock and not yet have written its entry.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// readOnlyGitDir makes repo's git directory read-only until the test ends,
// so the item locks' folder cannot be made in it.
func readOnlyGitDir(t *testing.T, repo string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root writes to a read-only folder")
	}
	dir := filepath.Join(repo, ".git")
	if err := os.RemoveAll(filepath.Join(dir, "wipnote-lanes")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// The lock fails although its folder's parent is writable: a plain file sits
// where the folder goes. A start may hold a lock this launch cannot see, so
// the launch stops with the lock error and does not report "no lane".
func TestLaneReenter_LockFailureNotReadOnlyWithNoEntryStops(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const item = "feat-b6b6b6b6"
	breakItemLocks(t, repo)

	res, err := lane.Reenter(repo, store, item, io.Discard)
	if err == nil {
		t.Fatalf("the launch re-entered %s with no item lock", res.AbsWorktree())
	}
	if errors.Is(err, lane.ErrNotBound) {
		t.Fatalf("the launch reported no lane although a start may hold the lock: %v", err)
	}
	if !strings.Contains(err.Error(), "lock") {
		t.Errorf("error does not name the lock failure: %v", err)
	}
}

// The git directory is read-only, so no start can take the item lock either:
// an item with no entry has no lane, and the launch goes on.
func TestLaneReenter_ReadOnlyGitDirWithNoEntryIsNotBound(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	readOnlyGitDir(t, repo)

	_, err := lane.Reenter(repo, store, "feat-b7b7b7b7", io.Discard)
	if !errors.Is(err, lane.ErrNotBound) {
		t.Fatalf("Reenter in a read-only git directory = %v, want ErrNotBound", err)
	}
}
