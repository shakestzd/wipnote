package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// A worker that reset its branch below its base resumes where it left it.
func TestResume_RecreatesBranchAtTheRecordedTip(t *testing.T) {
	e, _ := gitEnv(t)
	parent := gitIn(t, e.dir, "rev-parse", "HEAD")
	commitIn(t, e.dir) // the base is now one past parent
	old := stoppedWithSession(t, e, func(s Spawned) { gitIn(t, s.Worktree, "reset", "-q", "--hard", parent) })
	resume(t, e, e.resumeOpts("w2"), "w1")
	if got := gitIn(t, old.Worktree, "rev-parse", "delegate/w1"); got != parent {
		t.Fatalf("branch at %s, want %s", got, parent)
	}
}

func TestResume_RefusesWithoutARecordedTip(t *testing.T) {
	e, _ := gitEnv(t)
	old := stoppedWithSession(t, e, func(Spawned) {})
	if _, err := UpdateInfo(e.runFolder(old.Run), func(i *Info) { i.BranchTip = "" }); err != nil {
		t.Fatal(err)
	}
	_, err := Resume(context.Background(), e.deps, e.resumeOpts("w2"), "w1")
	if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "no tip") || dirExists(old.Worktree) {
		t.Fatalf("err %v", err)
	}
}

// cleanKept stops w1 with its checkout kept, then makes it clean, so only the
// guards under test can keep it.
func cleanKept(t *testing.T, e *env) (Spawned, Info) {
	t.Helper()
	s := keptWorktree(t, e)
	if err := os.Remove(filepath.Join(s.Worktree, "new.txt")); err != nil {
		t.Fatal(err)
	}
	info, err := ReadInfo(e.runFolder(s.Run))
	if err != nil {
		t.Fatal(err)
	}
	return s, info
}

func TestStopWorktree_WaitsForTheWorktreeLock(t *testing.T) {
	e, _ := gitEnv(t)
	s, info := cleanKept(t, e)
	release := filelock.Guard(filepath.Join(e.deps.Store.Root(), worktreeLock))
	done := make(chan StopResult)
	go func() {
		var res StopResult
		settleWorktree(e.deps, &res, info)
		done <- res
	}()
	select {
	case res := <-done:
		t.Fatalf("stop did not wait: %+v", res)
	case <-time.After(500 * time.Millisecond):
	}
	if !dirExists(s.Worktree) {
		t.Fatal("removed under another holder's lock")
	}
	release()
	if res := <-done; !res.WorktreeRemoved {
		t.Fatalf("%+v", res)
	}
}

// A second stop of w1 that overlaps a resume of it must leave the checkout to
// the resumed worker, from the moment the resume has it.
func TestStopWorktree_KeepsAWorktreeAResumeHolds(t *testing.T) {
	e, _ := gitEnv(t)
	s, info := cleanKept(t, e)
	done := make(chan StopResult, 1)
	e.deps.ResolveWorkItem = func(id string) (string, error) {
		go func() {
			var res StopResult
			settleWorktree(e.deps, &res, info)
			done <- res
		}()
		time.Sleep(500 * time.Millisecond) // the stop must still be waiting
		return id, nil
	}
	resume(t, e, e.resumeOpts("w2"), "w1")
	res := <-done
	if !res.Kept || !res.BranchKept || !strings.Contains(res.KeptWhy, "w2") || !dirExists(s.Worktree) {
		t.Fatalf("%+v", res)
	}
}

func TestStopWorktree_RecordErrorIsJoinedToTheReason(t *testing.T) {
	e, _ := gitEnv(t)
	s := stoppableWorktreeWorker(t, e, "w1", false)
	e.herdr.pane(PaneOf(s)).terminal = "term-someone-else" // stop sets its own reason
	dir := e.runFolder(s.Run).Dir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	res := stop(t, e, "w1")
	const noted = "could not be noted"
	if !strings.Contains(res.Why, "nothing was typed") || !strings.Contains(res.Why, noted) || !strings.Contains(res.KeptWhy, noted) {
		t.Fatalf("why %q kept_why %q", res.Why, res.KeptWhy)
	}
	if !res.BranchKept || !branchExists(e.dir, "delegate/w1") {
		t.Fatalf("%+v", res)
	}
}

// unwritableLock makes the worktrees lock file impossible to open.
func unwritableLock(t *testing.T, e *env) {
	t.Helper()
	root := e.deps.Store.Root()
	_ = os.Remove(filepath.Join(root, worktreeLock+filelock.LockSuffix))
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
}

func TestStopWorktree_UnopenableLockKeepsBoth(t *testing.T) {
	e, _ := gitEnv(t)
	s, info := cleanKept(t, e)
	unwritableLock(t, e)
	var res StopResult
	settleWorktree(e.deps, &res, info)
	if !res.Kept || !res.BranchKept || res.WorktreeRemoved || !strings.Contains(res.KeptWhy, "lock") {
		t.Fatalf("%+v", res)
	}
	if !dirExists(s.Worktree) || !branchExists(e.dir, "delegate/w1") {
		t.Fatal("worktree or branch removed without the lock")
	}
}

func TestResume_RefusesWhenTheWorktreeLockCannotBeOpened(t *testing.T) {
	e, _ := gitEnv(t)
	old := stoppedWithSession(t, e, func(s Spawned) { commitIn(t, s.Worktree) })
	unwritableLock(t, e)
	_, err := Resume(context.Background(), e.deps, e.resumeOpts("w2"), "w1")
	if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "lock") || dirExists(old.Worktree) {
		t.Fatalf("err %v", err)
	}
}

func TestDropWorktree_UnopenableLockKeepsTheCheckout(t *testing.T) {
	e, _ := gitEnv(t)
	s, info := cleanKept(t, e)
	unwritableLock(t, e)
	dropWorktree(e.deps, SpawnOptions{Worktree: true, ProjectDir: info.ProjectDir,
		wt: wtInfo{Path: info.Worktree, Branch: info.Branch, BaseSHA: info.BaseSHA}})
	if !dirExists(s.Worktree) || !branchExists(e.dir, "delegate/w1") {
		t.Fatal("worktree or branch removed without the lock")
	}
}

// A worker spawned from inside w1's checkout has no worktree of its own.
func TestStopWorktree_KeepsAFolderAnotherOpenRunWorksIn(t *testing.T) {
	e, _ := gitEnv(t)
	s, info := cleanKept(t, e)
	other := stoppableWorktreeWorker(t, e, "w2", false)
	if _, err := UpdateInfo(e.runFolder(other.Run), func(i *Info) { i.Worktree, i.Cwd = "", s.Worktree }); err != nil {
		t.Fatal(err)
	}
	var res StopResult
	settleWorktree(e.deps, &res, info)
	if !res.Kept || !strings.Contains(res.KeptWhy, "w2") || !dirExists(s.Worktree) {
		t.Fatalf("%+v", res)
	}
}
