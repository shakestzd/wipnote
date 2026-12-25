package worktree

import (
	"errors"
	"testing"
)

// squashedBranch adds a branch with one commit that main squashed, never
// pushed, so only a merged pull request can show its commits are safe.
func squashedBranch(t *testing.T, repo, name string) (path, branch, tip string) {
	t.Helper()
	path, branch = addWT(t, repo, name)
	commitFile(t, path, name+".txt")
	tip = gitRun(t, path, "rev-parse", "HEAD")
	squashInto(t, repo, branch)
	return
}

func TestBranchKeepReason_PullRequest(t *testing.T) {
	repo := newRepo(t)
	_, branch, tip := squashedBranch(t, repo, "abababa1")
	for name, c := range map[string]struct {
		lookup prLookup
		want   string
	}{
		"merged PR for this branch and head": {
			lookup: func(_, b, head string) (int, bool, error) { return 7, b == branch && head == tip, nil },
		},
		"no PR": {
			lookup: func(string, string, string) (int, bool, error) { return 0, false, nil },
			want:   "commits not pushed or in the default branch",
		},
		"lookup fails": {
			lookup: func(string, string, string) (int, bool, error) { return 0, false, errors.New("gh: not found") },
			want:   "cannot check for a merged pull request: gh: not found",
		},
	} {
		if got := branchKeepReason(repo, "main", branch, tip, c.lookup); got != c.want {
			t.Errorf("%s: reason = %q, want %q", name, got, c.want)
		}
	}
}

func TestClean_DeletesBranchOfMergedPRWithoutRemoteBranch(t *testing.T) {
	old := ghMergedPR
	t.Cleanup(func() { ghMergedPR = old })
	ghMergedPR = func(string, string, string) (int, bool, error) { return 7, true, nil }
	repo := newRepo(t)
	path, branch, _ := squashedBranch(t, repo, "abababa2")
	entries, err := CleanWorktrees(repo, repo, true, fixed(Guards{}))
	if err != nil {
		t.Fatal(err)
	}
	if e := find(t, entries, path); e.Action != "removed" {
		t.Errorf("entry = %+v, want removed", e)
	}
	if got := gitRun(t, repo, "branch", "--list", branch); got != "" {
		t.Errorf("branch kept: %q", got)
	}
}

// With gh failing, the output says why a branch or worktree stayed.
func TestClean_SaysWhyWhenPullRequestCheckFails(t *testing.T) {
	old := ghMergedPR
	t.Cleanup(func() { ghMergedPR = old })
	ghMergedPR = func(string, string, string) (int, bool, error) { return 0, false, errors.New("gh: not found") }
	repo := newRepo(t)
	squashed, branch, _ := squashedBranch(t, repo, "abababa3")
	unmerged, _ := addWT(t, repo, "abababa4")
	commitFile(t, unmerged, "u.txt")
	entries, err := CleanWorktrees(repo, repo, true, fixed(Guards{}))
	if err != nil {
		t.Fatal(err)
	}
	want := "removed (branch kept: cannot check for a merged pull request: gh: not found)"
	if e := find(t, entries, squashed); e.Action != want {
		t.Errorf("squashed action = %q, want %q", e.Action, want)
	}
	gitRun(t, repo, "rev-parse", "--verify", "refs/heads/"+branch)
	want = "not merged (cannot check for a merged pull request: gh: not found)"
	if e := find(t, entries, unmerged); e.Reason != want {
		t.Errorf("unmerged reason = %q, want %q", e.Reason, want)
	}
}

// A commit made after the checks must not go with the branch.
func TestDeleteBranch_KeepsAMovedOrCheckedOutBranch(t *testing.T) {
	repo := newRepo(t)
	path, branch := addWT(t, repo, "abababa5")
	tip := gitRun(t, path, "rev-parse", "HEAD")
	if why := deleteBranch(repo, branch, tip); why != "another worktree has the branch checked out" {
		t.Errorf("checked out: why = %q", why)
	}
	commitFile(t, path, "late.txt")
	gitRun(t, repo, "worktree", "remove", path)
	if why := deleteBranch(repo, branch, tip); why == "" {
		t.Error("a branch that moved past its checked tip was deleted")
	}
	now := gitRun(t, repo, "rev-parse", "--verify", "refs/heads/"+branch)
	if why := deleteBranch(repo, branch, now); why != "" {
		t.Errorf("at its tip: why = %q", why)
	}
	if got := gitRun(t, repo, "branch", "--list", branch); got != "" {
		t.Errorf("branch kept: %q", got)
	}
}
