package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stoppedWithSession runs w1 to a bound session, lets work change its
// checkout, and stops it.
func stoppedWithSession(t *testing.T, e *env, work func(Spawned)) Spawned {
	t.Helper()
	s := stoppableWorktreeWorker(t, e, "w1", false)
	e.event(s.Run, "sid-a", "session_start")
	work(s)
	if res := stop(t, e, "w1"); !res.WorktreeRemoved {
		t.Fatalf("stop %+v", res)
	}
	return s
}

func TestResume_RecreatesRemovedWorktreeFromKeptBranch(t *testing.T) {
	e, _ := gitEnv(t)
	var tip string
	old := stoppedWithSession(t, e, func(s Spawned) { tip = commitIn(t, s.Worktree) })

	s, info := resume(t, e, e.resumeOpts("w2"), "w1")
	if info.WorkDir != old.Worktree || info.ResumeSession != "sid-a" || info.Branch != "delegate/w1" {
		t.Fatalf("info %+v", info)
	}
	if got := gitIn(t, old.Worktree, "rev-parse", "HEAD"); got != tip {
		t.Fatalf("recreated at %s, want %s", got, tip)
	}
	if !strings.Contains(s.Note, "recreated") || !strings.Contains(s.Note, "delegate/w1") || strings.Contains(s.Note, "\n") {
		t.Fatalf("note %q", s.Note)
	}
}

// A worker with no commits loses its branch too; nothing is lost, so its
// checkout is made again at the base.
func TestResume_RecreatesWorktreeOfWorkerWithoutCommits(t *testing.T) {
	e, _ := gitEnv(t)
	old := stoppedWithSession(t, e, func(Spawned) {})
	s, _ := resume(t, e, e.resumeOpts("w2"), "w1")
	if !dirExists(old.Worktree) || !branchExists(e.dir, "delegate/w1") || !strings.Contains(s.Note, "recreated") {
		t.Fatalf("note %q", s.Note)
	}
}

func TestResume_RefusesAfterMergedBranchWasDeleted(t *testing.T) {
	e, _ := gitEnv(t)
	old := stoppedWithSession(t, e, func(s Spawned) {
		commitIn(t, s.Worktree)
		gitIn(t, e.dir, "merge", "-q", "delegate/w1")
	})
	_, err := Resume(context.Background(), e.deps, e.resumeOpts("w2"), "w1")
	if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "merged into main") || !strings.Contains(err.Error(), "spawn a new worker") {
		t.Fatalf("err %v", err)
	}
	if dirExists(old.Worktree) {
		t.Fatal("a refused resume made the folder")
	}
}

func TestResume_NewConversationWhenTheOldOneCannotContinue(t *testing.T) {
	e, _ := gitEnv(t)
	old := stoppedWithSession(t, e, func(s Spawned) { commitIn(t, s.Worktree) })
	e.deps.HasConversation = func(harness, sid string) bool { return false }

	s, info := resume(t, e, e.resumeOpts("w2"), "w1")
	if info.ResumeSession != "" || info.ResumedFrom != old.Run || info.WorkDir != old.Worktree {
		t.Fatalf("info %+v", info)
	}
	if !strings.Contains(s.Note, "new conversation") {
		t.Fatalf("note %q", s.Note)
	}
	if args := strings.Join(BootArgv("wipnote", info, ""), " "); strings.Contains(args, "--resume") {
		t.Fatalf("argv %s", args)
	}
}

func TestResume_RefusalAfterRecreateLeavesNoFolder(t *testing.T) {
	e, _ := gitEnv(t)
	old := stoppedWithSession(t, e, func(s Spawned) { commitIn(t, s.Worktree) })
	e.spawn("taken")
	if _, err := Resume(context.Background(), e.deps, e.resumeOpts("taken"), "w1"); err == nil {
		t.Fatal("a live name was accepted")
	}
	if dirExists(old.Worktree) || !branchExists(e.dir, "delegate/w1") {
		w := e.wtPath("w1")
		t.Fatalf("want the folder gone again and the branch kept: dir %v branch %v status %q ignored %q", dirExists(w), branchExists(e.dir, "delegate/w1"), gitIn(t, w, "status", "--porcelain"), gitIn(t, w, "ls-files", "--others", "--ignored", "--exclude-standard"))
	}
}

// keptWorktree stops w1 with a bound session and an untracked file, so its
// checkout stays.
func keptWorktree(t *testing.T, e *env) Spawned {
	t.Helper()
	s := stoppableWorktreeWorker(t, e, "w1", false)
	e.event(s.Run, "sid-a", "session_start")
	_ = os.WriteFile(filepath.Join(s.Worktree, "new.txt"), []byte("x"), 0o644)
	if res := stop(t, e, "w1"); !res.Kept {
		t.Fatalf("stop %+v", res)
	}
	return s
}

func TestResume_RefusesAPathThatIsNotTheWorkersCheckout(t *testing.T) {
	for name, damage := range map[string]func(*env, Spawned){
		"another branch": func(e *env, s Spawned) { gitIn(t, s.Worktree, "checkout", "-q", "-b", "other") },
		"plain folder": func(e *env, s Spawned) {
			gitIn(t, e.dir, "worktree", "remove", "--force", s.Worktree)
			_ = os.MkdirAll(s.Worktree, 0o755)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := gitEnv(t)
			damage(e, keptWorktree(t, e))
			_, err := Resume(context.Background(), e.deps, e.resumeOpts("w2"), "w1")
			if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "delegate/w1") {
				t.Fatalf("err %v", err)
			}
		})
	}
}

func TestResume_PrintsBothCommitsWhenTheTipMoved(t *testing.T) {
	e, _ := gitEnv(t)
	var stopped string
	old := stoppedWithSession(t, e, func(s Spawned) { stopped = commitIn(t, s.Worktree) })
	moved := gitIn(t, e.dir, "commit-tree", "-p", stopped, "-m", "later", stopped+"^{tree}")
	gitIn(t, e.dir, "update-ref", "refs/heads/delegate/w1", moved)

	s, _ := resume(t, e, e.resumeOpts("w2"), "w1")
	if got := gitIn(t, old.Worktree, "rev-parse", "HEAD"); got != moved {
		t.Fatalf("recreated at %s, want %s", got, moved)
	}
	if !strings.Contains(s.Note, stopped) || !strings.Contains(s.Note, moved) {
		t.Fatalf("note %q", s.Note)
	}
}

// A new conversation still takes over the old session, so a second resume of
// the same run is refused.
func TestResume_NewConversationStillHoldsTheOldSession(t *testing.T) {
	e, _ := gitEnv(t)
	stoppedWithSession(t, e, func(s Spawned) { commitIn(t, s.Worktree) })
	e.deps.HasConversation = func(string, string) bool { return false }
	resume(t, e, e.resumeOpts("w2"), "w1")
	_, err := Resume(context.Background(), e.deps, e.resumeOpts("w3"), "w1")
	if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "already continued") {
		t.Fatalf("err %v", err)
	}
}

// A pushed branch is deleted but not merged, so the worker resumes at its tip.
func TestResume_RecreatesWorktreeOfPushedBranch(t *testing.T) {
	e, _ := gitEnv(t)
	var tip string
	old := stoppedWithSession(t, e, func(s Spawned) {
		tip = commitIn(t, s.Worktree)
		gitIn(t, e.dir, "update-ref", "refs/remotes/origin/delegate/w1", tip)
	})
	s, _ := resume(t, e, e.resumeOpts("w2"), "w1")
	if got := gitIn(t, old.Worktree, "rev-parse", "HEAD"); got != tip || !strings.Contains(s.Note, "pushed") {
		t.Fatalf("at %s want %s, note %q", got, tip, s.Note)
	}
}

// The branch was there before the resume. That a remote has its commits is no
// reason to delete it when the resume fails.
func TestResume_RefusalKeepsAPushedBranch(t *testing.T) {
	e, _ := gitEnv(t)
	var tip string
	old := stoppedWithSession(t, e, func(s Spawned) { tip = commitIn(t, s.Worktree) })
	gitIn(t, e.dir, "update-ref", "refs/remotes/origin/delegate/w1", tip)
	e.spawn("taken")
	if _, err := Resume(context.Background(), e.deps, e.resumeOpts("taken"), "w1"); err == nil {
		t.Fatal("a live name was accepted")
	}
	if dirExists(old.Worktree) || !branchExists(e.dir, "delegate/w1") {
		t.Fatalf("folder %v, branch %v", dirExists(old.Worktree), branchExists(e.dir, "delegate/w1"))
	}
}

// A branch of the same name made after a merge is somebody else's.
func TestResume_RefusesANewBranchAfterTheMergedOneWasDeleted(t *testing.T) {
	e, _ := gitEnv(t)
	stoppedWithSession(t, e, func(s Spawned) {
		commitIn(t, s.Worktree)
		gitIn(t, e.dir, "merge", "-q", "delegate/w1")
	})
	gitIn(t, e.dir, "branch", "delegate/w1")
	_, err := Resume(context.Background(), e.deps, e.resumeOpts("w2"), "w1")
	if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("err %v", err)
	}
}

func TestDirIn_OneFolderWithTwoSpellings(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Lane")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(root), "lane")
	if _, err := os.Stat(other); err != nil {
		t.Skip("this disk tells case apart")
	}
	if !dirIn(filepath.Join(other, "sub"), root) || dirIn(filepath.Dir(root), root) {
		t.Error("a folder is not matched by what it is")
	}
}

// The checkout can be made again together with the branch.
func TestResume_RefusesANewCheckoutAfterTheMergedOneWasDeleted(t *testing.T) {
	e, _ := gitEnv(t)
	old := stoppedWithSession(t, e, func(s Spawned) {
		commitIn(t, s.Worktree)
		gitIn(t, e.dir, "merge", "-q", "delegate/w1")
	})
	gitIn(t, e.dir, "worktree", "add", "-q", "-b", "delegate/w1", old.Worktree)
	_, err := Resume(context.Background(), e.deps, e.resumeOpts("w2"), "w1")
	if !errors.Is(err, ErrCannotResume) || !strings.Contains(err.Error(), "newer") || !dirExists(old.Worktree) {
		t.Fatalf("err %v, folder %v", err, dirExists(old.Worktree))
	}
}

// Stop looks for other runs in the folder under the lock, so a worker that
// starts there holds it until its run is recorded.
func TestHoldSharedWorktree_LocksOnlyInsideAWorkersCheckout(t *testing.T) {
	e, _ := gitEnv(t)
	s := stoppableWorktreeWorker(t, e, "w1", false)
	outside := SpawnOptions{Root: e.dir, Cwd: e.dir}
	if err := holdSharedWorktree(e.deps, &outside); err != nil || outside.unlock != nil {
		t.Fatalf("outside: %v, locked %v", err, outside.unlock != nil)
	}
	inside := SpawnOptions{Root: e.dir, Cwd: s.Worktree}
	if err := holdSharedWorktree(e.deps, &inside); err != nil || inside.unlock == nil {
		t.Fatalf("inside: %v, locked %v", err, inside.unlock != nil)
	}
	inside.unlock()
	gone := SpawnOptions{Root: e.dir, Cwd: filepath.Join(filepath.Dir(s.Worktree), "gone")}
	if err := holdSharedWorktree(e.deps, &gone); err == nil || gone.unlock != nil {
		t.Fatalf("a removed folder was accepted: %v", err)
	}
}

// Another worker can start in the new checkout before the failed spawn cleans up.
func TestDropWorktree_KeepsAFolderThatAnotherRunHolds(t *testing.T) {
	e, _ := gitEnv(t)
	s := stoppableWorktreeWorker(t, e, "w1", false)
	info, err := ReadInfo(e.runFolder(s.Run))
	if err != nil {
		t.Fatal(err)
	}
	failed := SpawnOptions{Worktree: true, ProjectDir: info.ProjectDir}
	failed.wt = wtInfo{Path: info.Worktree, Branch: info.Branch, BaseSHA: info.BaseSHA}
	dropWorktree(e.deps, failed)
	if !dirExists(s.Worktree) {
		t.Fatal("the folder of a live worker was removed")
	}
}
