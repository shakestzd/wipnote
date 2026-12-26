package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/arch"
)

// git_commit_paths.go holds what every writer of store commits shares: which
// paths to hand to git, and whether the commit did what it claims.

// commitPathspecs splits paths into those to stage and those to commit. A path is
// absolute or relative to repoRoot.
//
// A deleted file is committed but never staged on its own: if the commit then
// fails, a staged deletion would go into someone's next commit without the file
// that replaces it. A deletion that is already committed is in neither list,
// because git rejects a commit that names a path it no longer knows.
func commitPathspecs(repoRoot string, paths []string) (stage, commit []string) {
	for _, p := range paths {
		if !goneFromDisk(repoRoot, p) {
			stage = append(stage, p)
		} else if pathsCommitted(repoRoot, p) {
			continue
		}
		commit = append(commit, p)
	}
	return stage, commit
}

// addArgs and commitArgs are the git commands for those paths. A path is a file
// name, never a pattern: a file called *.md must not bring its neighbours along.
func addArgs(paths []string) []string {
	return append([]string{"--literal-pathspecs", "add", "--"}, paths...)
}

func commitArgs(msg string, paths []string) []string {
	return append([]string{"--literal-pathspecs", "commit", "-m", msg, "--"}, paths...)
}

// lostCard returns an error when committing paths would delete an old card file
// whose card the ledger does not hold, such as after someone restored an earlier
// ledger. That commit would leave a fresh checkout without the card.
func lostCard(repoRoot string, paths []string) error {
	name, err := arch.MissingCard(filepath.Join(repoRoot, ".wipnote"), paths, func(path string) []byte {
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return nil
		}
		content, err := exec.Command("git", "-C", repoRoot, "show", "HEAD:./"+filepath.ToSlash(rel)).Output()
		if err != nil {
			return nil
		}
		return append([]byte{}, content...) // an empty file is not a missing one
	})
	if err != nil {
		return fmt.Errorf("check the removed card files: %w", err)
	}
	if name != "" {
		return fmt.Errorf("architecture.html does not hold card %q, and this commit would delete its old file. "+
			"Restore that file from git or put the card back in the ledger, then try again", name)
	}
	return nil
}

// commitFailure returns why paths are not committed after a git commit, or nil
// when they are. out and err are the commit's own result. A commit that fails
// because nothing was left to do is fine. A commit that succeeds is not enough: a
// post-commit hook or another writer can change the file again.
func commitFailure(repoRoot string, out []byte, err error, paths ...string) error {
	if err == nil {
		if err := requireCleanPaths(repoRoot, paths...); err != nil {
			return fmt.Errorf("after the commit: %w", err)
		}
		return nil
	}
	if pathsCommitted(repoRoot, paths...) {
		return nil
	}
	return fmt.Errorf("git commit: %s: %w", strings.TrimSpace(string(out)), err)
}

// commitStorePaths stages and commits paths together, or not at all. It holds ONE
// advisory lock across the sequence, so no other wipnote git mutation can
// interleave (roborev #3713). Inside the lock it calls runGitWithLockRetry, since
// runGitMutation would take the lock again.
//
// A failed stage is an error. A failed commit (hook rejection, locked index) only
// prints a warning: the files are on disk, and a git concern must not undo the
// command that wrote them (bug-365a84d9). label starts every message.
func commitStorePaths(repoRoot, label, msg string, paths ...string) error {
	_, err := withGitMutationLock(repoRoot, func() ([]byte, error) {
		if err := lostCard(repoRoot, paths); err != nil {
			fmt.Fprintf(stderr, "%s warning: %s not committed: %v\n", label, strings.Join(paths, ", "), err)
			return nil, nil
		}
		stage, commit := commitPathspecs(repoRoot, paths)
		if len(stage) > 0 {
			if out, err := runGitWithLockRetry(repoRoot, addArgs(stage)...); err != nil {
				return nil, fmt.Errorf("%s: git add: %s: %w", label, strings.TrimSpace(string(out)), err)
			}
		}
		if pathsCommitted(repoRoot, paths...) {
			return nil, nil // nothing new to commit
		}
		// Naming the paths keeps the rest of the index out of the commit.
		out, err := runGitWithLockRetry(repoRoot, commitArgs(msg, commit)...)
		if failure := commitFailure(repoRoot, out, err, paths...); failure != nil {
			fmt.Fprintf(stderr, "%s warning: %s not committed (saved to disk — please commit manually): %v\n",
				label, strings.Join(paths, ", "), failure)
		}
		return nil, nil
	})
	return err
}
