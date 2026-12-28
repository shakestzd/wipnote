package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A sandboxed worker in a linked worktree commits by writing a few folders of
// the repository's git dir (feat-5f366a39). This file asks git where they are.

var (
	// ErrNotLinked: the folder is in the project's own checkout, or in no git
	// repository at all.
	ErrNotLinked = errors.New("not a linked worktree")
	// ErrForeignCheckout: the folder is a checkout that the project's
	// repository does not list as one of its worktrees.
	ErrForeignCheckout = errors.New("not a worktree of this project")
	// ErrReftable: the repository keeps refs in tables that the narrow grant
	// does not cover.
	ErrReftable = errors.New("the repository uses the reftable ref format")
	// ErrLinkedGitFolder: a folder to grant is a symlink, so the grant would
	// reach wherever it points, such as the hooks folder.
	ErrLinkedGitFolder = errors.New("a git folder of the repository is a symlink")
)

// Checkout is one linked worktree as git reports it, symlinks resolved.
type Checkout struct {
	Top, GitDir, CommonDir string
	reftable               bool
}

// LinkedCheckout returns the linked worktree of projectRoot's repository that
// holds dir.
func LinkedCheckout(projectRoot, dir string) (Checkout, error) {
	p, err := revParse(projectRoot)
	if err != nil {
		return Checkout{}, ErrNotLinked
	}
	c, err := revParse(dir)
	if err != nil || c.Top == p.Top {
		return Checkout{}, ErrNotLinked
	}
	if c.CommonDir != p.CommonDir {
		return Checkout{}, ErrForeignCheckout
	}
	if c.GitDir == c.CommonDir {
		return Checkout{}, ErrNotLinked
	}
	// git's own list, so a folder whose .git file merely names one of the
	// project's worktrees does not pass for it.
	list, err := linkedGitOutput(projectRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return Checkout{}, err
	}
	listed := slices.ContainsFunc(strings.Split(list, "\n"), func(line string) bool {
		path, ok := strings.CutPrefix(line, "worktree ")
		return ok && realDir(path) == c.Top
	})
	if !listed || filepath.Dir(c.GitDir) != filepath.Join(c.CommonDir, "worktrees") || !c.pointsBack() {
		return Checkout{}, ErrForeignCheckout
	}
	return c, nil
}

// pointsBack reports that the git dir's own record names this checkout's .git
// file, so a .git file taken from another worktree does not get that
// worktree's git dir. The last name is not resolved: a .git that links to
// another checkout's file must not match it.
func (c Checkout) pointsBack() bool {
	data, err := os.ReadFile(filepath.Join(c.GitDir, "gitdir"))
	if err != nil {
		return false
	}
	back := strings.TrimSpace(string(data))
	if !filepath.IsAbs(back) {
		back = filepath.Join(c.GitDir, back)
	}
	return filepath.Join(realDir(filepath.Dir(back)), filepath.Base(back)) == filepath.Join(c.Top, ".git")
}

// WorkerGitRoots are the folders a worker must write to commit in c: the
// repository's objects, refs and logs, and the worktree's own git dir. The
// rest of the common git dir (config, hooks, info) is not among them, so none
// of the three may be a symlink. makeLogs
// makes the logs folder when the repository has none, because the worker
// cannot; pass false when the roots will not be granted.
func (c Checkout) WorkerGitRoots(makeLogs bool) ([]string, error) {
	if c.reftable {
		return nil, ErrReftable
	}
	var roots []string
	for _, name := range []string{"objects", "refs", "logs"} {
		folder := filepath.Join(c.CommonDir, name)
		// Lstat, so that a link to a folder that does not exist yet is seen too.
		if info, err := os.Lstat(folder); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: %s", ErrLinkedGitFolder, folder)
		}
		roots = append(roots, folder)
	}
	if makeLogs {
		if err := os.MkdirAll(filepath.Join(c.CommonDir, "logs"), 0o755); err != nil {
			return nil, fmt.Errorf("make the git logs folder: %w", err)
		}
	}
	return append(roots, c.GitDir), nil
}

func revParse(dir string) (Checkout, error) {
	out, err := linkedGitOutput(dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	if err != nil {
		return Checkout{}, err
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 3 {
		return Checkout{}, fmt.Errorf("git rev-parse in %s: unexpected output %q", dir, out)
	}
	// A git too old to know the flag prints it back, and has no reftable.
	format, _ := linkedGitOutput(dir, "rev-parse", "--show-ref-format")
	return Checkout{Top: realDir(lines[0]), GitDir: realDir(lines[1]), CommonDir: realDir(lines[2]), reftable: format == "reftable"}, nil
}

// linkedGitOutput runs git in dir without the variables that would point it at
// another repository.
func linkedGitOutput(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return name == "GIT_DIR" || name == "GIT_WORK_TREE" || name == "GIT_COMMON_DIR"
	})
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func realDir(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}
