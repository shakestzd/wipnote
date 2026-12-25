package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

// git_path_state.go is the one home for questions about a path's state in git.
// The answers come from git's state, never from the text a git command prints. A
// rejecting hook can print "nothing to commit" too, and git words its own no-op
// differently when untracked files are present (bug-9967732a).

// pathInHEAD reports whether the last commit holds relPath, a path relative to
// repoRoot. It is false when there is no commit to look in.
func pathInHEAD(repoRoot, relPath string) bool {
	out, err := exec.Command("git", "-C", repoRoot, "--literal-pathspecs",
		"ls-tree", "--name-only", "HEAD", "--", relPath).Output()
	return err == nil && len(out) > 0
}

// gitStatusEntries lists git's uncommitted entries under paths. A path is
// absolute or relative to repoRoot. flags are extra git status options.
func gitStatusEntries(repoRoot string, flags []string, paths ...string) ([]porcelainEntry, error) {
	args := []string{"-C", repoRoot, "--no-optional-locks", "--literal-pathspecs",
		"status", "--porcelain", "-z", "--untracked-files=all"}
	args = append(append(append(args, flags...), "--"), paths...)
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("git status: %s: %w", exit.Stderr, err)
		}
		return nil, fmt.Errorf("git status: %w", err)
	}
	return parsePorcelainZ(out), nil
}

// requireCleanPaths returns an error while any of paths still differs from HEAD,
// or when git cannot say. After a commit that succeeded, a difference means the
// file changed again, through another writer or a hook.
func requireCleanPaths(repoRoot string, paths ...string) error {
	dirty, err := gitStatusEntries(repoRoot, nil, paths...)
	if err != nil {
		return err
	}
	if len(dirty) > 0 {
		return fmt.Errorf("%s still has uncommitted changes", dirty[0].Path)
	}
	return nil
}

// pathsCommitted reports whether HEAD already holds the current state of every
// one of paths. Ask it when a commit fails: true means there was nothing left to
// commit. A clean status is not enough, because git also reports nothing for a
// path that is ignored or that it never held.
func pathsCommitted(repoRoot string, paths ...string) bool {
	if requireCleanPaths(repoRoot, paths...) != nil {
		return false
	}
	for _, p := range paths {
		if !gitTracks(repoRoot, p) && !deletionCommitted(repoRoot, p) {
			return false
		}
	}
	return true
}

func gitTracks(repoRoot, path string) bool {
	return exec.Command("git", "-C", repoRoot, "--literal-pathspecs",
		"ls-files", "--error-unmatch", "--", path).Run() == nil
}

// deletionCommitted reports whether an untracked path is gone from disk and was
// once committed. A path with no history was never there, which is a failure and
// not a finished deletion.
func deletionCommitted(repoRoot, path string) bool {
	if !goneFromDisk(repoRoot, path) {
		return false
	}
	out, err := exec.Command("git", "-C", repoRoot, "--literal-pathspecs",
		"rev-list", "-1", "HEAD", "--", path).Output()
	return err == nil && len(out) > 0
}

func goneFromDisk(repoRoot, path string) bool {
	if !filepath.IsAbs(path) {
		path = filepath.Join(repoRoot, path)
	}
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// gitEntryMayExist reports whether dir or a parent of it holds a .git entry, or
// may hold one that this user cannot look at. Only a clear "not there" at every
// level means there is no repository. A project can live in a subdirectory of its
// repository, so the parents count.
func gitEntryMayExist(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
