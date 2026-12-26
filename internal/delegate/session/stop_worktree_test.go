package session

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// stoppableWorktreeWorker spawns a --worktree worker whose agent exits when
// asked; alive keeps its process running after the pane closes.
func stoppableWorktreeWorker(t *testing.T, e *env, name string, alive bool) Spawned {
	t.Helper()
	e.herdr.exitOnEnter = true
	s, err := Spawn(context.Background(), e.deps, e.wtOpts(name))
	if err != nil {
		t.Fatal(err)
	}
	e.herdr.setRunning(PaneOf(s), herdr.Proc{PID: 4242, Name: "claude"})
	e.herdr.pane(PaneOf(s)).styled = "> \n"
	start := ""
	if alive {
		start = "Mon Oct 26 10:00:00 2026"
	}
	e.setAlive(4242, start)
	return s
}

func commitIn(t *testing.T, dir string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "work.txt"), []byte("w"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "work.txt")
	gitIn(t, dir, "commit", "-q", "-m", "work")
	return gitIn(t, dir, "rev-parse", "HEAD")
}

func branchExists(dir, branch string) bool {
	return exec.Command("git", "-C", dir, "rev-parse", "--verify", "-q", "refs/heads/"+branch).Run() == nil
}

func dirExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestStopWorktree_UnmergedCommitsKeepTheBranchOnly(t *testing.T) {
	e, _ := gitEnv(t)
	s := stoppableWorktreeWorker(t, e, "w1", false)
	tip := commitIn(t, s.Worktree)
	res := stop(t, e, "w1")
	if !res.WorktreeRemoved || res.Kept || !res.BranchKept || res.Branch != "delegate/w1" || res.BranchTip != tip {
		t.Fatalf("%+v, want tip %s", res, tip)
	}
	if dirExists(s.Worktree) || !branchExists(e.dir, "delegate/w1") {
		t.Fatal("want the folder gone and the branch kept")
	}
}

func TestStopWorktree_MergedRemovesBoth(t *testing.T) {
	e, _ := gitEnv(t)
	s := stoppableWorktreeWorker(t, e, "w1", false)
	commitIn(t, s.Worktree)
	gitIn(t, e.dir, "merge", "-q", "delegate/w1")
	res := stop(t, e, "w1")
	if !res.WorktreeRemoved || res.Kept || res.BranchKept {
		t.Fatalf("%+v", res)
	}
	if dirExists(s.Worktree) || branchExists(e.dir, "delegate/w1") {
		t.Fatal("folder or branch remains")
	}
}

func TestStopWorktree_UntrackedKeepsBothAndSaysWhy(t *testing.T) {
	e, _ := gitEnv(t)
	s := stoppableWorktreeWorker(t, e, "w1", false)
	_ = os.WriteFile(filepath.Join(s.Worktree, "new.txt"), []byte("x"), 0o644)
	res := stop(t, e, "w1")
	if !res.Kept || !res.BranchKept || res.WorktreeRemoved || !strings.Contains(res.KeptWhy, "untracked") {
		t.Fatalf("%+v", res)
	}
	if !dirExists(s.Worktree) || !branchExists(e.dir, "delegate/w1") {
		t.Fatal("folder or branch lost")
	}
}

func TestStopWorktree_SurvivorKeepsBothAndSaysWhy(t *testing.T) {
	e, _ := gitEnv(t)
	s := stoppableWorktreeWorker(t, e, "w1", true)
	res := stop(t, e, "w1")
	if len(res.Survivors) != 1 || !res.Kept || !res.BranchKept || res.WorktreeRemoved || !strings.Contains(res.KeptWhy, "process") {
		t.Fatalf("%+v", res)
	}
	if !dirExists(s.Worktree) || !branchExists(e.dir, "delegate/w1") {
		t.Fatal("folder or branch lost")
	}
}

// ignoredEnvWorker is a worker whose checkout holds an ignored .env.
func ignoredEnvWorker(t *testing.T, e *env) Spawned {
	t.Helper()
	_ = os.WriteFile(filepath.Join(e.dir, ".gitignore"), []byte(".env\n"), 0o644)
	gitIn(t, e.dir, "add", ".gitignore")
	gitIn(t, e.dir, "commit", "-q", "-m", "ignore")
	s := stoppableWorktreeWorker(t, e, "w1", false)
	_ = os.WriteFile(filepath.Join(s.Worktree, ".env"), []byte("K=1"), 0o600)
	return s
}

func TestStopWorktree_ArchivesIgnoredFilesAndRemoves(t *testing.T) {
	e, _ := gitEnv(t)
	s := ignoredEnvWorker(t, e)
	res := stop(t, e, "w1")
	if !res.WorktreeRemoved || dirExists(s.Worktree) || res.Archive == "" || !dirExists(res.Archive) {
		t.Fatalf("%+v", res)
	}
	if out, _ := json.Marshal(res); !strings.Contains(string(out), `"archive":`) {
		t.Fatalf("json %s", out)
	}
}

func TestStopWorktree_FailedArchiveKeepsTheWorktree(t *testing.T) {
	e, _ := gitEnv(t)
	s := ignoredEnvWorker(t, e)
	e.deps.StoreDir = filepath.Join(e.dir, "a.txt")
	res := stop(t, e, "w1")
	if !res.Kept || !res.BranchKept || res.Archive != "" || !strings.Contains(res.KeptWhy, "archive") || !dirExists(filepath.Join(s.Worktree, ".env")) {
		t.Fatalf("%+v", res)
	}
}
