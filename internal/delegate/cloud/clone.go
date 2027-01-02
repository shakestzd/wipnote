package cloud

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// Refusals of the clone. Test them with errors.Is.
var (
	ErrCloneChanged = errors.New("cloud: the clone holds local work")
	ErrNotOnGitHub  = errors.New("cloud: the branch has commits that are not on GitHub")
	ErrNoBranch     = errors.New("cloud: no such branch")
	// ErrOtherRepository refuses a clone whose record names another repository.
	ErrOtherRepository = errors.New("cloud: the clone belongs to another repository")
	// ErrClonePlace refuses a clone folder that wipnote cannot own.
	ErrClonePlace = errors.New("cloud: no place for the clone")
)

// startedRefs keeps every commit wipnote checked out in the clone. GitHub can
// rewrite or delete a branch later, and its old commits must then not count as
// local work.
const startedRefs = "refs/wipnote/started/"

// repositoryKey is the clone's record of the one repository it belongs to, in
// its own git config.
const repositoryKey = "wipnote.repository"

// clone is wipnote's own checkout of one project. A cloud start runs there and
// never in the project: it holds only what is on GitHub, and Claude Code asks
// about one folder once.
type clone struct{ dir string }

// cloneFor names the clone of the project whose run store is at storeRoot
// (<owner>/.wipnote/delegate). All worktrees of a project share the store, so
// they share the clone.
func cloneFor(storeRoot string) clone {
	sum := sha256.Sum256([]byte(storeRoot))
	return clone{dir: filepath.Join(paths.DataDir(), "cloud", filepath.Base(projectOf(storeRoot))+"-"+hex.EncodeToString(sum[:4]))}
}

// projectOf is the main checkout of the project whose run store is at storeRoot.
func projectOf(storeRoot string) string {
	return paths.CodeRoot(filepath.Dir(filepath.Dir(storeRoot)))
}

// checkPlace refuses a clone folder that is not absolute, as without a home, or
// that lies inside the project. It changes nothing, and comes before the lock,
// which makes a file beside the clone.
func (c clone) checkPlace(ctx context.Context, storeRoot, project string) error {
	if !filepath.IsAbs(c.dir) {
		return fmt.Errorf("%w: %s is not an absolute path. Set HOME to your home folder", ErrClonePlace, c.dir)
	}
	checkout, err := git(ctx, project, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	for _, root := range []string{checkout, projectOf(storeRoot)} {
		inside, err := within(c.dir, root)
		if err != nil {
			return err
		}
		if inside {
			return fmt.Errorf("%w: %s is inside the project at %s. The wipnote home must be outside it", ErrClonePlace, c.dir, root)
		}
	}
	return nil
}

// within reports whether dir is root or lies in it. dir may not exist yet, so
// its nearest folder that does is resolved. Folders are compared as files,
// because a path can be spelled in more than one way.
func within(dir, root string) (bool, error) {
	want, err := os.Stat(root)
	if err != nil {
		return false, err
	}
	at, err := filepath.EvalSymlinks(dir)
	for errors.Is(err, os.ErrNotExist) && dir != filepath.Dir(dir) {
		dir = filepath.Dir(dir)
		at, err = filepath.EvalSymlinks(dir)
	}
	if err != nil {
		return false, err
	}
	for {
		if info, err := os.Stat(at); err != nil {
			return false, err
		} else if os.SameFile(info, want) {
			return true, nil
		}
		if at == filepath.Dir(at) {
			return false, nil
		}
		at = filepath.Dir(at)
	}
}

// prepare puts the clone on branch at the commit GitHub has, and returns that
// commit. It refuses a branch of project with commits that GitHub does not
// have, a clone of another repository, and a clone that holds local work. The
// caller holds the clone's lock.
func (c clone) prepare(ctx context.Context, project, branch string) (string, error) {
	url, repo, err := originOf(ctx, project)
	if err != nil {
		return "", err
	}
	if ok, err := gitSays(ctx, project, 1, "check-ref-format", "refs/heads/"+branch); err != nil || !ok || strings.HasPrefix(branch, "-") {
		return "", fmt.Errorf("cloud: %q is not a branch name", branch)
	}
	if err := c.open(ctx, url, repo); err != nil {
		return "", err
	}
	if err := c.refuseLocalWork(ctx); err != nil {
		return "", err
	}
	commit, err := c.fetch(ctx, project, branch)
	if err != nil {
		return "", err
	}
	if _, err := git(ctx, c.dir, "update-ref", startedRefs+commit, commit); err != nil {
		return "", err
	}
	return commit, c.checkout(ctx, branch)
}

// checkout moves the clone to the fetched branch. Without the flag git writes
// over an ignored file that the branch tracks.
func (c clone) checkout(ctx context.Context, branch string) error {
	_, err := gitWithin(ctx, slowGitTimeout, c.dir, "checkout", "-q", "--no-overwrite-ignore", "-B", branch, "--track", "refs/remotes/origin/"+branch)
	return err
}

// open makes the clone when it is missing. It refuses one whose record does not
// name repo: the clone keeps the history of every branch it started, and Claude
// Code can upload all of it.
func (c clone) open(ctx context.Context, url string, repo repository) error {
	if _, err := os.Lstat(c.dir); errors.Is(err, os.ErrNotExist) {
		return c.create(ctx, url, repo)
	}
	owner, err := git(ctx, c.dir, "config", "--local", "--default", "", "--get", repositoryKey)
	if err != nil {
		return err
	}
	if owner != string(repo) {
		return fmt.Errorf("%w: the record of %s names %q, and the project's origin is %s. Keep what you need from that folder and remove it, then start again",
			ErrOtherRepository, c.dir, owner, repo)
	}
	// The same repository can have another address, such as ssh for https.
	_, err = git(ctx, c.dir, "config", "remote.origin.url", url)
	return err
}

// create makes the clone beside its place and moves it there whole, so a clone
// always has its record.
func (c clone) create(ctx context.Context, url string, repo repository) error {
	making := c.dir + ".new"
	if err := os.RemoveAll(making); err != nil { // left by a create that was stopped
		return fmt.Errorf("cloud: make the clone: %w", err)
	}
	if err := os.MkdirAll(making, 0o700); err != nil {
		return fmt.Errorf("cloud: make the clone: %w", err)
	}
	for _, args := range [][]string{
		{"init", "-q", "--template="},
		{"config", repositoryKey, string(repo)},
		{"config", "remote.origin.url", url},
		{"config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"},
	} {
		if _, err := git(ctx, making, args...); err != nil {
			return err
		}
	}
	return os.Rename(making, c.dir)
}

// refuseLocalWork refuses a clone with a file that git did not check out, an
// ignored one too, or with a commit or stash that came neither from GitHub nor
// from an earlier start.
func (c clone) refuseLocalWork(ctx context.Context) error {
	found, err := git(ctx, c.dir, "status", "--porcelain", "--untracked-files=normal", "--ignored")
	if err != nil {
		return err
	}
	if found == "" {
		found, err = git(ctx, c.dir, "rev-list", "--max-count=1", "--all", "--not", "--remotes=origin", "--glob="+startedRefs+"*")
		if err != nil {
			return err
		}
	}
	if found != "" {
		first, _, _ := strings.Cut(found, "\n")
		return fmt.Errorf("%w: %s has files, changes or commits of its own (first: %s), and wipnote does not touch them. Move them away, then start again",
			ErrCloneChanged, c.dir, first)
	}
	return nil
}

// fetch gets branch from GitHub and returns its commit there. The project's own
// tip of the branch must be part of it.
func (c clone) fetch(ctx context.Context, project, branch string) (string, error) {
	ref, remoteRef := "refs/heads/"+branch, "refs/remotes/origin/"+branch
	local := ""
	if has, err := gitSays(ctx, project, 1, "show-ref", "--verify", "--quiet", ref); err != nil {
		return "", err
	} else if has {
		if local, err = git(ctx, project, "rev-parse", ref+"^{commit}"); err != nil {
			return "", err
		}
	}
	onGitHub, err := gitSays(ctx, c.dir, 2, "ls-remote", "--exit-code", "origin", ref)
	switch {
	case err != nil:
		return "", err
	case !onGitHub && local == "":
		return "", fmt.Errorf("%w: %s is neither in %s nor on GitHub", ErrNoBranch, branch, project)
	case !onGitHub:
		return "", notPushed(project, branch)
	}
	if _, err := gitWithin(ctx, slowGitTimeout, c.dir, "fetch", "-q", "--no-tags", "origin", "+"+ref+":"+remoteRef); err != nil {
		return "", err
	}
	if local != "" {
		pushed, err := c.contains(ctx, remoteRef, local)
		if err != nil {
			return "", err
		}
		if !pushed {
			return "", notPushed(project, branch)
		}
	}
	return git(ctx, c.dir, "rev-parse", remoteRef+"^{commit}")
}

// contains reports whether commit is part of ref. A commit the clone does not
// know is part of nothing it fetched.
func (c clone) contains(ctx context.Context, ref, commit string) (bool, error) {
	known, err := git(ctx, c.dir, "rev-list", "--max-count=1", "--ignore-missing", commit)
	if err != nil || known == "" {
		return false, err
	}
	return gitSays(ctx, c.dir, 1, "merge-base", "--is-ancestor", commit, ref)
}

func notPushed(project, branch string) error {
	return fmt.Errorf("%w: a cloud session clones GitHub, so push %s first:\n  git -C %s push -u origin %s",
		ErrNotOnGitHub, branch, session.Quote(project), session.Quote(branch))
}
