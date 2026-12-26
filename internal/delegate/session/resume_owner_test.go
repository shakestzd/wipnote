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

// reusedName stops w1, resumes it as w2 and stops that too, so the name w1 and
// its path and branch are free. Then it spawns a new worker called w1.
func reusedName(t *testing.T) (*env, Spawned) {
	t.Helper()
	e, _ := gitEnv(t)
	stoppedWithSession(t, e, func(Spawned) {})
	s, _ := resume(t, e, e.resumeOpts("w2"), "w1")
	e.event(s.Run, "sid-a", "session_start")
	e.herdr.setRunning(PaneOf(s))
	e.herdr.pane(PaneOf(s)).styled = "> \n"
	if res := stop(t, e, "w2"); !res.WorktreeRemoved || res.BranchKept {
		t.Fatalf("stop w2 %+v", res)
	}
	return e, stoppableWorktreeWorker(t, e, "w1", false)
}

func refuseNotItsOwn(t *testing.T, e *env, owner Spawned) {
	t.Helper()
	_, err := Resume(context.Background(), e.deps, e.resumeOpts("w3"), "w2")
	if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), owner.Run) {
		t.Fatalf("err %v, want a refusal that names run %s", err, owner.Run)
	}
	if !dirExists(owner.Worktree) || !branchExists(e.dir, owner.Branch) {
		t.Fatal("the refusal removed the new worker's checkout")
	}
}

func TestResume_RefusesACheckoutANewWorkerRunsIn(t *testing.T) {
	e, owner := reusedName(t)
	refuseNotItsOwn(t, e, owner)
}

func TestResume_RefusesACheckoutANewWorkerLeft(t *testing.T) {
	e, owner := reusedName(t)
	if err := os.WriteFile(filepath.Join(owner.Worktree, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := stop(t, e, "w1"); !res.Kept {
		t.Fatalf("stop %+v", res)
	}
	refuseNotItsOwn(t, e, owner)
}

// A spawn holds the lock until its run is recorded. Before that a resume could
// not see who the new checkout belongs to.
func TestSpawnWorktree_HoldsTheLockUntilTheRunIsRecorded(t *testing.T) {
	e, _ := gitEnv(t)
	o := e.wtOpts("w1")
	if err := createWorktree(e.deps, &o); err != nil {
		t.Fatal(err)
	}
	took := make(chan struct{})
	go func() {
		filelock.Guard(filepath.Join(e.deps.Store.Root(), worktreeLock))()
		close(took)
	}()
	select {
	case <-took:
		t.Error("the lock was free while no run held the checkout")
	case <-time.After(300 * time.Millisecond):
	}
	dropWorktree(e.deps, o)
	<-took
	if dirExists(o.wt.Path) {
		t.Error("a failed spawn left its checkout")
	}
}

// Stop closes the row first and records the tip later, under the lock.
func TestResume_ReadsTheTipThatAStopRecordsWhileItWaits(t *testing.T) {
	e, _ := gitEnv(t)
	old := stoppedWithSession(t, e, func(Spawned) {})
	rf := e.runFolder(old.Run)
	var tip string
	if _, err := UpdateInfo(rf, func(i *Info) { tip, i.BranchTip = i.BranchTip, "" }); err != nil || tip == "" {
		t.Fatalf("tip %q, %v", tip, err)
	}
	release := filelock.Guard(filepath.Join(e.deps.Store.Root(), worktreeLock))
	done := make(chan error, 1)
	go func() {
		_, err := Resume(context.Background(), e.deps, e.resumeOpts("w2"), "w1")
		done <- err
	}()
	time.Sleep(300 * time.Millisecond) // the resume has read the run and waits
	_, err := UpdateInfo(rf, func(i *Info) { i.BranchTip = tip })
	release()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || !dirExists(old.Worktree) {
		t.Fatalf("err %v", err)
	}
}

func TestResume_NewConversationInAKeptWorktree(t *testing.T) {
	e, _ := gitEnv(t)
	keptWorktree(t, e)
	e.deps.HasConversation = func(string, string) bool { return false }
	s, info := resume(t, e, e.resumeOpts("w2"), "w1")
	if info.ResumeSession != "" || info.ReplacedSession != "sid-a" {
		t.Fatalf("info %+v", info)
	}
	if !strings.HasPrefix(s.Note, "the old conversation") {
		t.Fatalf("note %q", s.Note)
	}
}
