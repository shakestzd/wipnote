package worktree_test

import (
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/worktree"
)

// A failed `git worktree list` is an error, not "no worktree on the branch",
// so a rollback never mistakes it for a branch nobody has checked out.
func TestWorktreeOnBranchErr_ReportsQueryFailure(t *testing.T) {
	notRepo := t.TempDir()
	path, err := worktree.WorktreeOnBranchErr(notRepo, "main")
	if err == nil {
		t.Fatalf("query in a folder that is no repo returned path %q and no error", path)
	}
}

func TestWorktreeOnBranchErr_FindsCheckout(t *testing.T) {
	dir := setupGitRepo(t)
	other := filepath.Join(t.TempDir(), "other")
	gitOut(t, dir, "worktree", "add", "-q", "-b", "side", other)

	got, err := worktree.WorktreeOnBranchErr(dir, "side")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	gotReal, _ := filepath.EvalSymlinks(got)
	wantReal, _ := filepath.EvalSymlinks(other)
	if gotReal != wantReal {
		t.Errorf("worktree on side = %q, want %q", got, other)
	}
	if got, err := worktree.WorktreeOnBranchErr(dir, "nobody"); err != nil || got != "" {
		t.Errorf("worktree on an unchecked-out branch = %q, %v; want \"\", nil", got, err)
	}
}
