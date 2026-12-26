package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// mergedLane adds a clean worktree with no commits and moves main past it, so
// ancestry alone calls its branch merged.
func mergedLane(t *testing.T, repo, name string) (path, branch string) {
	t.Helper()
	path, branch = addWT(t, repo, name)
	commitFile(t, repo, "after-"+name+".txt")
	return
}

// fixed loads the same guards on every check.
func fixed(g Guards) func() (Guards, error) {
	return func() (Guards, error) { return g, nil }
}

func assertKept(t *testing.T, repo, path, branch, reason string, guards Guards) {
	t.Helper()
	entries, err := CleanWorktrees(repo, repo, true, fixed(guards))
	if err != nil {
		t.Fatal(err)
	}
	if e := find(t, entries, path); e.Removable || e.Action != "" || e.Reason != reason {
		t.Errorf("entry = %+v, want kept with reason %q", e, reason)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("worktree removed: %v", err)
	}
	gitRun(t, repo, "rev-parse", "--verify", "refs/heads/"+branch)
}

func TestClean_KeepsLaneOfInProgressItem(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path, branch := mergedLane(t, repo, "aaaaaaa1")
	assertKept(t, repo, path, branch, "feat-aaaaaaa1 is in progress", Guards{
		ItemStatus: func(id string) string {
			if id == "feat-aaaaaaa1" {
				return "in-progress"
			}
			return ""
		},
	})
}

func TestClean_KeepsWorktreeHeldByWorker(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path, branch := mergedLane(t, repo, "bbbbbbb1")
	assertKept(t, repo, path, branch, "held by delegate worker clean-guard", Guards{
		WorkerHolding: func(p string) string {
			if p == path {
				return "clean-guard"
			}
			return ""
		},
	})
}

func TestClean_RemovesMergedLaneWithNothingHoldingIt(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path, _ := mergedLane(t, repo, "ccccccc1")
	entries, err := CleanWorktrees(repo, repo, true, fixed(Guards{
		ItemStatus:    func(string) string { return "" },
		WorkerHolding: func(string) string { return "" },
	}))
	if err != nil {
		t.Fatal(err)
	}
	if e := find(t, entries, path); e.Action != "removed" {
		t.Errorf("entry = %+v, want removed", e)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("worktree still present: %v", err)
	}
}

// A worker can start between the listing and the removal.
func TestClean_RechecksGuardsBeforeEachRemoval(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path, _ := mergedLane(t, repo, "ddddddd1")
	for name, second := range map[string]struct {
		g    Guards
		err  error
		want string
	}{
		"held":       {g: Guards{WorkerHolding: func(string) string { return "late" }}, want: "held by delegate worker late"},
		"unreadable": {err: errors.New("bad item file"), want: "guard check failed: bad item file"},
	} {
		calls := 0
		entries, err := CleanWorktrees(repo, repo, true, func() (Guards, error) {
			if calls++; calls == 1 {
				return Guards{}, nil
			}
			return second.g, second.err
		})
		if err != nil {
			t.Fatal(err)
		}
		if e := find(t, entries, path); e.Removable || e.Action != "" || e.Reason != second.want {
			t.Errorf("%s: entry = %+v, want kept with %q", name, e, second.want)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s: worktree removed: %v", name, err)
		}
	}
}

func TestClean_RefusesWhenGuardsCannotLoad(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path, _ := mergedLane(t, repo, "ddddddd2")
	_, err := CleanWorktrees(repo, repo, true, func() (Guards, error) { return Guards{}, errors.New("no ledger") })
	if err == nil {
		t.Fatal("want an error")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("worktree removed: %v", err)
	}
}

// The item that keeps the worktree at the recheck is the one to report.
func TestClean_ReportsTheItemThatKeepsItAtTheRecheck(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path := filepath.Join(repo, ".claude", "worktrees", "feat-bbbbbbb5")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "feature/feat-aaaaaaa5", path)
	commitFile(t, repo, "after.txt")
	calls := 0
	entries, err := CleanWorktrees(repo, repo, true, func() (Guards, error) {
		if calls++; calls == 1 {
			return Guards{}, nil
		}
		return Guards{ItemStatus: onlyUnfinished("feat-bbbbbbb5")}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if e := find(t, entries, path); e.Removable || e.Action != "" || e.WorkItem != "feat-bbbbbbb5" {
		t.Errorf("entry = %+v, want kept for feat-bbbbbbb5", e)
	}
}

// A commit made after the listing is on no other branch, so removing the
// worktree would lose it.
func TestClean_KeepsWorktreeThatMovedAfterTheListing(t *testing.T) {
	noGH(t)
	for name, detach := range map[string]bool{"eeeeeee1": false, "eeeeeee2": true} {
		repo := newRepo(t)
		path, _ := mergedLane(t, repo, name)
		calls := 0
		entries, err := CleanWorktrees(repo, repo, true, func() (Guards, error) {
			if calls++; calls == 2 { // the check before the removal
				if detach {
					gitRun(t, path, "checkout", "-q", "--detach")
				}
				commitFile(t, path, "late.txt")
			}
			return Guards{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		want := "its branch or commit changed since the listing"
		if e := find(t, entries, path); e.Removable || e.Action != "" || e.Reason != want {
			t.Errorf("detached %v: entry = %+v, want kept with %q", detach, e, want)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("detached %v: worktree removed: %v", detach, err)
		}
	}
}

func TestClean_KeepsLaneWhoseNameContinuesAfterTheItemID(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path, branch := mergedLane(t, repo, "aaaaaaa3_fix")
	assertKept(t, repo, path, branch, "feat-aaaaaaa3 is in progress", Guards{ItemStatus: onlyUnfinished("feat-aaaaaaa3")})
}

func onlyUnfinished(live string) func(string) string {
	return func(id string) string {
		if id == live {
			return "in-progress"
		}
		return ""
	}
}

// Branch and folder can name two items. The one shown is the one that keeps it.
func TestList_ShowsTheWorkItemThatKeepsTheWorktree(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path := filepath.Join(repo, ".claude", "worktrees", "feat-bbbbbbb4")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "feature/feat-aaaaaaa4", path)
	for live, want := range map[string]string{"feat-bbbbbbb4": "feat-bbbbbbb4", "": "feat-aaaaaaa4"} {
		entries, err := ListWorktrees(repo, repo, Guards{ItemStatus: onlyUnfinished(live)})
		if err != nil {
			t.Fatal(err)
		}
		if e := find(t, entries, path); e.WorkItem != want {
			t.Errorf("unfinished %q: work item = %q, want %q", live, e.WorkItem, want)
		}
	}
}

// A commit made as the worktree goes away is on this branch alone.
func TestClean_KeepsABranchThatMovedAfterTheLastCheck(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	path, branch := mergedLane(t, repo, "eeeeeee3")
	beforeRemoval = func() { commitFile(t, path, "late.txt") }
	t.Cleanup(func() { beforeRemoval = func() {} })
	entries, err := CleanWorktrees(repo, repo, true, fixed(Guards{}))
	if err != nil {
		t.Fatal(err)
	}
	if e := find(t, entries, path); e.Action == "removed" {
		t.Errorf("entry = %+v, want the branch kept", e)
	}
	gitRun(t, repo, "cat-file", "-e", "refs/heads/"+branch+":late.txt")
}

func TestClean_KeepsBranchWithUnpushedCommits(t *testing.T) {
	noGH(t)
	repo := newRepo(t)
	local, localBranch := addWT(t, repo, "fffffff1")
	pushed, pushedBranch := addWT(t, repo, "fffffff2")
	commitFile(t, local, "l.txt")
	squashInto(t, repo, localBranch)
	commitFile(t, pushed, "p.txt")
	squashInto(t, repo, pushedBranch)
	remote := t.TempDir()
	gitRun(t, remote, "init", "-q", "--bare")
	gitRun(t, repo, "remote", "add", "backup", remote)
	gitRun(t, repo, "push", "-q", "backup", pushedBranch)
	// Both changes are squashed into main, so both count as merged.
	entries, err := CleanWorktrees(repo, repo, true, fixed(Guards{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{local, pushed} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("worktree %s still present: %+v", p, find(t, entries, p))
		}
	}
	gitRun(t, repo, "rev-parse", "--verify", "refs/heads/"+localBranch)
	if got := gitRun(t, repo, "branch", "--list", pushedBranch); got != "" {
		t.Errorf("pushed branch kept: %q", got)
	}
}
