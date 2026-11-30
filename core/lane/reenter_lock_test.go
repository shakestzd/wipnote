package lane_test

// Tests for sixth-review finding 1 on feat-7e33d2ab (bug-9a0f46b5): a launch
// decides on the item's lane under the item lock. A start that holds the
// lock and has not yet written its entry must not be missed: the launch
// waits for it and ends on the lane worktree it opens. Only when the lock
// itself cannot be taken does the launch read the store with no lock.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/lane"
)

type reenterOut struct {
	res *lane.OpenResult
	err error
}

// (a) A start holds the item lock and has not yet written its entry. A
// launch begins, the start commits, and the launch ends on the lane worktree.
func TestLaneReenter_WaitsForStartThatHoldsLockBeforeItsEntry(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-a6a6a6a6", "feat-a7a7a7a7"
	reached, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	restore := lane.SetAfterItemLockForTest(func() {
		once.Do(func() {
			close(reached)
			<-release
		})
	})
	defer restore()

	started := make(chan reenterOut, 1)
	go func() {
		res, err := lane.Begin(openReq(repo, store, laneID, item, "feature"), io.Discard)
		started <- reenterOut{res, err}
	}()
	<-reached
	launched := make(chan reenterOut, 1)
	go func() {
		res, err := lane.Reenter(repo, store, item, io.Discard)
		launched <- reenterOut{res, err}
	}()
	time.Sleep(150 * time.Millisecond) // let the launch reach the item lock
	close(release)
	start := <-started
	if start.err != nil {
		t.Fatalf("start: %v", start.err)
	}
	start.res.Commit()

	got := <-launched
	if got.err != nil {
		t.Fatalf("the launch missed the lane a start was opening under the item lock: %v", got.err)
	}
	if !samePathT(got.res.AbsWorktree(), start.res.AbsWorktree()) {
		t.Errorf("launch worktree = %s, want the lane worktree %s", got.res.AbsWorktree(), start.res.AbsWorktree())
	}
	if b := git(t, got.res.AbsWorktree(), "rev-parse", "--abbrev-ref", "HEAD"); b != start.res.Item.Branch {
		t.Errorf("launch worktree is on %q, want %s", b, start.res.Item.Branch)
	}
}

// breakItemLocks puts a plain file where the item locks' folder goes, so
// every item lock in repo fails, as an unwritable git directory would.
func breakItemLocks(t *testing.T, repo string) {
	t.Helper()
	dir := filepath.Join(repo, ".git", "wipnote-lanes")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// (c) The item lock cannot be taken and the item has an entry: the launch
// stops with the lock error instead of guessing.
func TestLaneReenter_LockFailureWithEntryStops(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-a8a8a8a8", "feat-a9a9a9a9"
	open(t, openReq(repo, store, laneID, item, "feature"))
	breakItemLocks(t, repo)

	res, err := lane.Reenter(repo, store, item, io.Discard)
	if err == nil {
		t.Fatalf("the launch re-entered %s with no item lock", res.AbsWorktree())
	}
	if errors.Is(err, lane.ErrNotBound) {
		t.Fatalf("the launch reported no lane for an item that has one: %v", err)
	}
	if !strings.Contains(err.Error(), "lock") {
		t.Errorf("error does not name the lock failure: %v", err)
	}
}
