package worktree

import "testing"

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
