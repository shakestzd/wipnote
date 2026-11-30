package worktree

import (
	"errors"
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

// CreateBranch makes the new local branch branchName at startPoint with no
// upstream. Git refuses a name that already exists, so a nil error proves
// this call created the branch: a rollback may then delete it, and only then.
func CreateBranch(repoRoot, branchName, startPoint string) error {
	if out, err := git(repoRoot, "branch", "--no-track", branchName, startPoint); err != nil {
		return fmt.Errorf("create branch %s: %w\n%s", branchName, err, out)
	}
	return nil
}

// WorktreeOnBranch returns the path of the registered worktree checked out
// on branchName, or "" when none is.
func WorktreeOnBranch(repoRoot, branchName string) string {
	return worktreeOnBranch(repoRoot, branchName)
}

// ErrNoTrackingRef reports a repo with a remote but no remote-tracking ref
// for its default branch, as after `git remote add` with no fetch.
var ErrNoTrackingRef = errors.New("no remote-tracking ref for the default branch (origin/HEAD, origin/main or origin/master): run `git fetch origin` and try again")

// StartRef names the ref a new item branch is cut from: the default branch's
// remote-tracking ref when the repo has a remote, else the local default
// branch. Unlike DefaultRef, which measures merged work, it never falls back
// to a local branch while a remote exists, since the local branch may be
// behind or hold unpushed work.
func StartRef(repoRoot string) (string, error) {
	remotes, err := git(repoRoot, "remote")
	if err != nil {
		return "", fmt.Errorf("list remotes: %w", err)
	}
	candidates := []string{"main", "master"}
	if remotes != "" {
		if out, err := git(repoRoot, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && out != "" {
			return out, nil
		}
		candidates = []string{"origin/main", "origin/master"}
	}
	for _, ref := range candidates {
		if _, err := git(repoRoot, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return ref, nil
		}
	}
	if remotes != "" {
		return "", ErrNoTrackingRef
	}
	return "", errors.New("no default branch found (main or master)")
}
