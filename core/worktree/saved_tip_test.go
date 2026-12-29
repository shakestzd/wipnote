package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// loneBranch makes a branch whose commit no other ref holds.
func loneBranch(t *testing.T, repo, branch string) (tip string) {
	t.Helper()
	gitRun(t, repo, "checkout", "-q", "-b", branch)
	tip = commitWork(t, repo, "only-here.txt", "x\n")
	gitRun(t, repo, "checkout", "-q", "main")
	return tip
}

// blockSavedTips puts a file where the folder of the saved refs goes, so git
// refuses to write one.
func blockSavedTips(t *testing.T, repo string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, ".git", "refs", "wipnote-archive"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteBranchAt_SavedTipOutlivesGarbageCollection(t *testing.T) {
	repo := newRepo(t)
	tip := loneBranch(t, repo, "feature/x")
	if err := DeleteBranchAt(repo, "feature/x", tip); err != nil {
		t.Fatal(err)
	}
	if hasBranch(repo, "feature/x") {
		t.Fatal("branch stays")
	}
	gitRun(t, repo, "reflog", "expire", "--expire=now", "--all")
	gitRun(t, repo, "gc", "-q", "--prune=now")
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "refs/wipnote-archive/feature/x/"+tip+"^{commit}").CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != tip {
		t.Errorf("saved tip = %q, %v; want %s", got, err, tip)
	}
}

func TestDeleteBranchAt_KeepsTheBranchWhenItsTipCannotBeSaved(t *testing.T) {
	repo := newRepo(t)
	tip := loneBranch(t, repo, "feature/x")
	blockSavedTips(t, repo)
	err := DeleteBranchAt(repo, "feature/x", tip)
	if err == nil || !strings.Contains(err.Error(), "save the tip of feature/x") {
		t.Errorf("err = %v", err)
	}
	if !hasBranch(repo, "feature/x") {
		t.Error("branch deleted although its tip was not saved")
	}
}

// A delete through an alias would drop its target, saved under no name of its own.
func TestDeleteBranchAt_AliasLeavesItsTarget(t *testing.T) {
	repo := newRepo(t)
	tip := loneBranch(t, repo, "feature/x")
	gitRun(t, repo, "symbolic-ref", "refs/heads/alias", "refs/heads/feature/x")
	if err := DeleteBranchAt(repo, "alias", tip); err != nil {
		t.Fatal(err)
	}
	if !hasBranch(repo, "feature/x") || hasBranch(repo, "alias") {
		t.Error("the delete went to the alias's target")
	}
}

// runCleanupScript runs the shell helper that deletes branches in repo.
func runCleanupScript(t *testing.T, repo string, args ...string) string {
	t.Helper()
	script, err := filepath.Abs("../../scripts/worktree-cleanup.sh")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(out)
}

// A commit that lands after the save must not go with the branch.
func TestCleanupScript_KeepsABranchThatMovesAfterTheSave(t *testing.T) {
	repo := newRepo(t)
	loneBranch(t, repo, "feature/x")
	late := gitRun(t, repo, "commit-tree", "-p", "feature/x", "-m", "late", "feature/x^{tree}")
	gitRun(t, repo, "worktree", "add", "-q", "worktrees/x", "feature/x")
	hook := "#!/bin/sh\n[ \"$1\" = committed ] && grep -q refs/wipnote-archive/ && git update-ref refs/heads/feature/x " + late + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "reference-transaction"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	out := runCleanupScript(t, repo, "--force")
	if !hasBranch(repo, "feature/x") || gitRun(t, repo, "rev-parse", "feature/x") != late {
		t.Errorf("the late commit went with the branch:\n%s", out)
	}
	if !strings.Contains(out, "Keeping branch feature/x") {
		t.Errorf("the kept branch is not named:\n%s", out)
	}
}

// git refuses to remove the dirty worktree, so its branch must stay as well.
func TestCleanupScript_KeepsABranchThatAWorktreeHasCheckedOut(t *testing.T) {
	repo := newRepo(t)
	gitRun(t, repo, "worktree", "add", "-q", "-b", "feature/x", "worktrees/x")
	put(t, filepath.Join(repo, "worktrees", "x", "new.txt"))
	if out := runCleanupScript(t, repo, "--force"); !hasBranch(repo, "feature/x") || !strings.Contains(out, "Keeping branch feature/x") {
		t.Errorf("branch must stay and be named:\n%s", out)
	}
}

// Without the list of worktrees the script cannot know that the branch is free.
func TestCleanupScript_KeepsTheBranchWhenWorktreesCannotBeListed(t *testing.T) {
	repo := newRepo(t)
	loneBranch(t, repo, "feature/x")
	gitRun(t, repo, "worktree", "add", "-q", "worktrees/x", "feature/x")
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	fake := "#!/bin/sh\n[ \"$1 $2\" = \"worktree list\" ] && exit 1\nexec " + realGit + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out := runCleanupScript(t, repo, "--force"); !hasBranch(repo, "feature/x") || !strings.Contains(out, "Keeping branch feature/x") {
		t.Errorf("branch must stay and be named:\n%s", out)
	}
}

// A merged branch with a longer name does not make this one merged.
func TestCleanupScript_ComparesTheWholeBranchName(t *testing.T) {
	repo := newRepo(t)
	loneBranch(t, repo, "feature/x")
	gitRun(t, repo, "branch", "feature/xy")
	gitRun(t, repo, "worktree", "add", "-q", "worktrees/x", "feature/x")
	if out := runCleanupScript(t, repo); !hasBranch(repo, "feature/x") || !strings.Contains(out, "Skipping (unmerged): x") {
		t.Errorf("an unmerged branch counted as merged:\n%s", out)
	}
}

func TestCleanupScript_SavesTheTipBeforeAForcedDelete(t *testing.T) {
	repo := newRepo(t)
	tip := loneBranch(t, repo, "feature/x")
	gitRun(t, repo, "worktree", "add", "-q", "worktrees/x", "feature/x")
	out := runCleanupScript(t, repo, "--force")
	if hasBranch(repo, "feature/x") {
		t.Fatalf("branch stays:\n%s", out)
	}
	if got := gitRun(t, repo, "for-each-ref", "--format=%(objectname)", "refs/wipnote-archive/feature/x/"+tip); got != tip {
		t.Errorf("saved tip = %q, want %s\n%s", got, tip, out)
	}
}

func TestCleanupScript_KeepsTheBranchWhenItsTipCannotBeSaved(t *testing.T) {
	repo := newRepo(t)
	loneBranch(t, repo, "feature/x")
	gitRun(t, repo, "worktree", "add", "-q", "worktrees/x", "feature/x")
	blockSavedTips(t, repo)
	if out := runCleanupScript(t, repo, "--force"); !hasBranch(repo, "feature/x") || !strings.Contains(out, "Keeping branch feature/x") {
		t.Errorf("branch must stay and be named:\n%s", out)
	}
}
