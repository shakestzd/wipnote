package worktree

import (
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// AddWorktree creates a worktree at worktreePath on a new branch cut from
// startPoint, or attaches to branchName when that branch already exists. The
// start point is required: an item branch cut from the main checkout's HEAD
// could carry another item's commits (feat-7e33d2ab).
//
// Returns (resolvedPath, created, err) with the contract of
// addOrAttachWorktree. A new worktree gets the same .wipnote exclude and
// background reindex as every other managed worktree.
func AddWorktree(repoRoot, worktreePath, branchName, startPoint string) (string, bool, error) {
	if strings.TrimSpace(startPoint) == "" {
		return "", false, fmt.Errorf("add worktree %s: a start point is required", branchName)
	}
	resolved, created, err := addOrAttachWorktree(repoRoot, worktreePath, branchName, startPoint)
	if err != nil {
		return "", false, err
	}
	if created {
		excludeWipnoteFromWorktree(resolved, io.Discard)
		reindexWorktree(resolved, io.Discard)
	}
	return resolved, created, nil
}

// DeleteBranch force-deletes a local branch. It backs the rollback of a
// worktree this process just created, so it never runs on a branch with work.
func DeleteBranch(repoRoot, branchName string) error {
	out, err := exec.Command("git", "-C", repoRoot, "branch", "-D", branchName).CombinedOutput()
	if err != nil {
		return fmt.Errorf("delete branch %s: %w\n%s", branchName, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ResolveCommit returns the full SHA ref names, or an error when ref names no
// commit.
func ResolveCommit(repoRoot, ref string) (string, error) {
	out, err := exec.Command("git", "-C", repoRoot, "rev-parse", "--verify", "--quiet", ref+"^{commit}").Output()
	if err != nil {
		return "", fmt.Errorf("resolve %s: no such commit", ref)
	}
	return strings.TrimSpace(string(out)), nil
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }
