package lane_test

// Tests for re-review finding 2 on feat-7e33d2ab: the item lock covers the
// open, the caller's status change and the rollback, so a second start or a
// launcher of the SAME item cannot re-enter the lane in between, and a
// rollback never deletes a branch that has moved or an entry it did not write.

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/lane"
)

// tryCommit commits a new file in dir without t, so a goroutine can call it.
func tryCommit(dir, name string) (string, error) {
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
		return "", err
	}
	env := append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	for _, args := range [][]string{{"add", "--", name}, {"commit", "-q", "-m", "work " + name}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", &commitErr{string(out), err}
		}
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	return strings.TrimSpace(string(out)), err
}

type commitErr struct {
	out string
	err error
}

func (e *commitErr) Error() string { return e.err.Error() + ": " + e.out }

type result struct {
	sha string
	err error
}

// reenterAndCommit opens req's lane in a goroutine, as a second process
// would, commits in its worktree and sends the commit.
func reenterAndCommit(req lane.OpenRequest) <-chan result {
	done := make(chan result, 1)
	go func() {
		res, err := lane.Open(req, io.Discard)
		if err != nil {
			done <- result{err: err}
			return
		}
		sha, err := tryCommit(res.AbsWorktree(), "second.txt")
		done <- result{sha, err}
	}()
	return done
}

func TestLaneBegin_SameItemReentryWaitsForRollback(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-b5b5b5b5", "feat-b6b6b6b6"
	req := openReq(repo, store, laneID, item, "feature")

	first, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	// A second start or a launcher of the same item re-enters the lane and
	// commits in its worktree while the first start's status change runs.
	done := reenterAndCommit(req)
	var got *result
	select {
	case r := <-done:
		got = &r
	case <-time.After(500 * time.Millisecond):
	}
	// The first start's status change fails, so it rolls back.
	if err := first.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got == nil {
		r := <-done
		got = &r
	}
	if got.err != nil {
		t.Fatalf("second open or commit: %v", got.err)
	}
	branch := "feature/" + item
	if out, err := exec.Command("git", "-C", repo, "merge-base", "--is-ancestor", got.sha, "refs/heads/"+branch).CombinedOutput(); err != nil {
		t.Fatalf("the rollback lost the second start's commit %s on %s: %s %v", got.sha, branch, out, err)
	}
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("the rollback removed the entry the second start uses: %v", err)
	}
}

func TestLaneBegin_RollbackKeepsBranchThatMoved(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-b7b7b7b7", "feat-b8b8b8b8"
	res, err := lane.Begin(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	sha, err := tryCommit(res.AbsWorktree(), "work.txt")
	if err != nil {
		t.Fatal(err)
	}
	// A rollback that keeps a moved branch says so (feat-7e33d2ab third
	// review): the caller must learn the lane was not undone.
	if err := res.Rollback(); err == nil {
		t.Error("rollback kept a moved branch and returned no error")
	}
	if tip := git(t, repo, "branch", "--list", "feature/"+item); tip == "" {
		t.Fatalf("rollback deleted feature/%s, which holds commit %s", item, sha)
	}
	if tip := tipOf(t, repo, "feature/"+item); tip != sha {
		t.Errorf("branch tip = %s, want %s", tip, sha)
	}
	if _, err := os.Stat(res.AbsWorktree()); err != nil {
		t.Errorf("rollback removed the worktree of a branch with new work: %v", err)
	}
}

func TestLaneOpen_StaleRollbackKeepsNewerEntry(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-b9b9b9b9", "feat-b9c9d9e9"
	req := openReq(repo, store, laneID, item, "feature")
	stale := open(t, req)
	if err := stale.Rollback(); err != nil {
		t.Fatalf("first rollback: %v", err)
	}
	fresh := open(t, req)
	// A second rollback of the old result must not undo the newer start.
	if err := stale.Rollback(); err != nil {
		t.Fatalf("stale rollback: %v", err)
	}
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("stale rollback removed the newer entry: %v", err)
	}
	if _, err := os.Stat(fresh.AbsWorktree()); err != nil {
		t.Errorf("stale rollback removed the newer worktree: %v", err)
	}
	if got := git(t, repo, "branch", "--list", fresh.Item.Branch); got == "" {
		t.Error("stale rollback deleted the newer branch")
	}
}
