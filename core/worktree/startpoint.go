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

// DeleteBranchAt deletes the local branch branchName only while its tip is
// still sha. git update-ref checks and deletes in one locked step, so a
// commit made on the branch after the caller last looked makes the delete
// fail instead of losing that commit (feat-7e33d2ab fourth review). It does
// not check whether a worktree has the branch checked out: the caller must.
func DeleteBranchAt(repoRoot, branchName, sha string) error {
	out, err := exec.Command("git", "-C", repoRoot, "update-ref", "-d", "refs/heads/"+branchName, sha).CombinedOutput()
	if err != nil {
		return fmt.Errorf("delete branch %s at %s: %w\n%s", branchName, sha, err, strings.TrimSpace(string(out)))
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

// RestoreBranchAt puts the local branch branchName back at sha, only while
// no ref of that name exists. update-ref with an empty old value is
// create-only, so it never overwrites a branch someone else re-created.
func RestoreBranchAt(repoRoot, branchName, sha string) error {
	out, err := exec.Command("git", "-C", repoRoot, "update-ref", "refs/heads/"+branchName, sha, "").CombinedOutput()
	if err != nil {
		return fmt.Errorf("restore branch %s at %s: %w\n%s", branchName, sha, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// BranchTip returns the commit the local branch branchName points at, or ""
// when no such branch exists. A failed git query is an error, never "",
// so a caller can tell an absent ref from one git could not check.
func BranchTip(repoRoot, branchName string) (string, error) {
	fullRef := "refs/heads/" + branchName
	out, err := exec.Command("git", "-C", repoRoot, "for-each-ref",
		"--format=%(refname) %(objectname)", fullRef).Output()
	if err != nil {
		return "", fmt.Errorf("look up branch %s: %w", branchName, err)
	}
	// The pattern also lists refs below the name, so match it exactly.
	for line := range strings.SplitSeq(string(out), "\n") {
		if name, sha, ok := strings.Cut(line, " "); ok && name == fullRef {
			return sha, nil
		}
	}
	return "", nil
}

// CreateBranch makes the new local branch branchName at startPoint with no
// upstream. Git refuses a name that already exists, so a nil error proves
// this call created the branch: a rollback may then delete it, and only then.
func CreateBranch(repoRoot, branchName, startPoint string) error {
	if out, err := git(repoRoot, "branch", "--no-track", branchName, startPoint); err != nil {
		return fmt.Errorf("create branch %s: %w\n%s", branchName, err, out)
	}
	return nil
}

// Upstream returns the full name of the ref that branchName tracks, or "".
func Upstream(repoRoot, branchName string) string {
	out, err := exec.Command("git", "-C", repoRoot, "rev-parse", "--symbolic-full-name", branchName+"@{upstream}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// SetUpstream makes branchName track the ref upstream, so git pull works in it.
func SetUpstream(repoRoot, branchName, upstream string) error {
	if out, err := git(repoRoot, "branch", "--set-upstream-to="+upstream, branchName); err != nil {
		return fmt.Errorf("set the upstream of %s: %w\n%s", branchName, err, out)
	}
	return nil
}

// WorktreeOnBranch returns the path of the registered worktree checked out
// on branchName, or "" when none is.
func WorktreeOnBranch(repoRoot, branchName string) string {
	return worktreeOnBranch(repoRoot, branchName)
}

// WorktreeOnBranchErr is WorktreeOnBranch for a caller that must tell a
// failed `git worktree list` from "no worktree on the branch": lane rollback
// deletes a branch only when no worktree has it (feat-7e33d2ab sixth review).
func WorktreeOnBranchErr(repoRoot, branchName string) (string, error) {
	out, err := exec.Command("git", "-C", repoRoot, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return "", fmt.Errorf("list worktrees: %w", err)
	}
	var path string
	fullRef := "refs/heads/" + branchName
	for line := range strings.SplitSeq(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "branch "):
			if strings.TrimPrefix(line, "branch ") == fullRef {
				return path, nil
			}
		case line == "":
			path = ""
		}
	}
	return "", nil
}

// ErrNoTrackingRef reports a repo whose chosen remote has no
// remote-tracking ref for the default branch, as after `git remote add` with
// no fetch. The error StartRef returns wraps it and names the fetch to run.
var ErrNoTrackingRef = errors.New("no remote-tracking ref for the default branch")

// StartRef names the ref a new item branch is cut from: the default branch's
// remote-tracking ref when the repo has a remote, else the local default
// branch. Unlike DefaultRef, which measures merged work, it never falls back
// to a local branch while a remote exists, since the local branch may be
// behind or hold unpushed work.
func StartRef(repoRoot string) (string, error) {
	out, err := git(repoRoot, "remote")
	if err != nil {
		return "", fmt.Errorf("list remotes: %w", err)
	}
	remotes := strings.Fields(out)
	if len(remotes) == 0 {
		if ref := firstCommit(repoRoot, "main", "master"); ref != "" {
			return ref, nil
		}
		return "", errors.New("no default branch found (main or master)")
	}
	remote, err := chooseRemote(repoRoot, remotes)
	if err != nil {
		return "", err
	}
	if out, err := git(repoRoot, "symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD"); err == nil && out != "" {
		return out, nil
	}
	if ref := firstCommit(repoRoot, remote+"/main", remote+"/master"); ref != "" {
		return ref, nil
	}
	return "", fmt.Errorf("%w (%s/HEAD, %s/main or %s/master): run `git fetch %s` and try again",
		ErrNoTrackingRef, remote, remote, remote, remote)
}

// chooseRemote picks the remote an item branch is cut from: origin when it
// exists, else the only remote, else the remote the local default branch
// tracks. A repo whose only remote is not called origin can still start an
// item (feat-7e33d2ab re-review).
func chooseRemote(repoRoot string, remotes []string) (string, error) {
	for _, r := range remotes {
		if r == "origin" {
			return r, nil
		}
	}
	if len(remotes) == 1 {
		return remotes[0], nil
	}
	for _, b := range []string{"main", "master"} {
		if out, err := git(repoRoot, "config", "--get", "branch."+b+".remote"); err == nil {
			for _, r := range remotes {
				if r == out {
					return r, nil
				}
			}
		}
	}
	return "", fmt.Errorf("cannot choose a remote to cut from among %s: add origin, or set branch.main.remote",
		strings.Join(remotes, ", "))
}

// firstCommit returns the first of refs that names a commit, or "".
func firstCommit(repoRoot string, refs ...string) string {
	for _, ref := range refs {
		if _, err := git(repoRoot, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return ref
		}
	}
	return ""
}
