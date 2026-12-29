package prfollow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// Git works on the repository its Runner runs in, a Gate. It reads from and
// pushes to URL, and the worker's commits are made in the worktree Dir. It
// never changes the person's checkout, its branches or its remotes.
type Git struct {
	Runner   gitwatch.Runner
	URL, Dir string
}

// errFold marks commits that git could not fold.
var errFold = errors.New("git could not fold the fixup commits")

// run returns the trimmed output and the exit code. Only a command that could
// not run at all is an error.
func (g Git) run(ctx context.Context, words ...string) (stdout, stderr string, code int, err error) {
	out, errOut, code, err := g.Runner.Run(ctx, words[0], words[1:]...)
	return strings.TrimSpace(string(out)), strings.TrimSpace(string(errOut)), code, err
}

// must runs git for a command that has to exit 0.
func (g Git) must(ctx context.Context, args ...string) (string, error) {
	out, errOut, code, err := g.run(ctx, append([]string{"git"}, args...)...)
	if err == nil && code != 0 {
		err = fmt.Errorf("git %s exited %d: %s", args[0], code, errOut)
	}
	return out, err
}

// Remote is the commit branch has in the repository right now.
func (g Git) Remote(ctx context.Context, branch string) (string, error) {
	ref := "refs/heads/" + branch
	out, err := g.must(ctx, "ls-remote", g.URL, ref)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if commit, name, _ := strings.Cut(line, "\t"); name == ref {
			return commit, nil
		}
	}
	return "", fmt.Errorf("the repository has no branch %s", branch)
}

// Fetch gets branch and returns its commit. It writes no ref.
func (g Git) Fetch(ctx context.Context, branch string) (string, error) {
	if _, err := g.must(ctx, "fetch", "--no-tags", "--no-write-fetch-head", g.URL, "refs/heads/"+branch); err != nil {
		return "", err
	}
	commit, err := g.Remote(ctx, branch) // after the fetch, so that it is not an older one
	if err != nil {
		return "", err
	}
	_, err = g.tree(ctx, commit) // fails when the branch moved in between: read again
	return commit, err
}

// Fresh makes the worktree new, at commit and on no branch.
func (g Git) Fresh(ctx context.Context, commit string) error {
	if err := g.Drop(ctx); err != nil {
		return err
	}
	_, err := g.must(ctx, "worktree", "add", "--force", "--detach", g.Dir, commit)
	return err
}

// Drop removes the worktree, also one that a killed follow left behind.
func (g Git) Drop(ctx context.Context) error {
	if _, _, _, err := g.run(ctx, "git", "worktree", "remove", "--force", g.Dir); err != nil {
		return err
	}
	return os.RemoveAll(g.Dir)
}

// Work is the commit the worktree is at, and whether anything is uncommitted.
func (g Git) Work(ctx context.Context) (head string, clean bool, err error) {
	if head, err = g.must(ctx, "-C", g.Dir, "rev-parse", "--verify", "HEAD"); err != nil {
		return "", false, err
	}
	changes, err := g.must(ctx, "-C", g.Dir, "status", "--porcelain", "--untracked-files=normal")
	return head, changes == "", err
}

// checkedRefs hold the fixes that passed the checks in this clone and are not
// pushed. No fetch or push takes them along, so they show what a note cannot: a
// store in the repository can bring a note that somebody else wrote.
const checkedRefs = "refs/wipnote/pr-follow/"

// Checked says whether MarkChecked was called for commit in this clone.
func (g Git) Checked(ctx context.Context, commit string) (bool, error) {
	at, _, code, err := g.run(ctx, "git", "rev-parse", "--verify", "--quiet", checkedRefs+commit)
	return code == 0 && at == commit, err
}

// MarkChecked marks commit as a fix that passed the checks here.
func (g Git) MarkChecked(ctx context.Context, commit string) error {
	_, err := g.must(ctx, "update-ref", checkedRefs+commit, commit)
	return err
}

// Unmark takes that back once the commit is pushed.
func (g Git) Unmark(ctx context.Context, commit string) error {
	_, err := g.must(ctx, "update-ref", "-d", checkedRefs+commit)
	return err
}

// Contains says whether commit has old in its history.
func (g Git) Contains(ctx context.Context, commit, old string) (bool, error) {
	_, stderr, code, err := g.run(ctx, "git", "merge-base", "--is-ancestor", old, commit)
	if err == nil && code > 1 { // 1 is a plain no
		err = fmt.Errorf("git merge-base exited %d: %s", code, stderr)
	}
	return code == 0 && err == nil, err
}

// HasMerge says whether a commit after base is a merge. A fold would drop it.
func (g Git) HasMerge(ctx context.Context, base, commit string) (bool, error) {
	n, err := g.must(ctx, "rev-list", "--count", "--min-parents=2", base+".."+commit)
	return n != "0", err
}

// CurrentBranch is the branch checked out where the Runner runs.
func (g Git) CurrentBranch(ctx context.Context) (string, error) {
	branch, _, code, err := g.run(ctx, "git", "symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil && code != 0 {
		err = errors.New("no branch is checked out here; name the pull request")
	}
	return branch, err
}

// Subjects are the first lines of the commits after base, newest first. The dash
// keeps an empty one.
func (g Git) Subjects(ctx context.Context, base, commit string) ([]string, error) {
	out, err := g.must(ctx, "log", "--no-show-signature", "--format=-%s", base+".."+commit)
	var subjects []string
	for _, line := range strings.Split(out, "\n") {
		if subject, ok := strings.CutPrefix(line, "-"); ok {
			subjects = append(subjects, subject)
		}
	}
	return subjects, err
}

// isFixup says whether subject is of a commit to fold into an earlier one.
func isFixup(subject string) bool {
	_, ok := prready.SquashTarget(subject)
	return ok
}

// OwnAfter is the newest commit up to head that somebody else made or committed,
// or base when there is none. What comes after it is by the identity that git
// uses in the worktree. No commit after base may be a merge.
func (g Git) OwnAfter(ctx context.Context, base, head string) (string, error) {
	me, err := g.must(ctx, "-C", g.Dir, "var", "GIT_COMMITTER_IDENT") // name <email> time zone
	if err != nil {
		return "", err
	}
	me = me[:strings.LastIndex(me, ">")+1]
	out, err := g.must(ctx, "log", "--no-show-signature", "--format="+identities, base+".."+head)
	if err != nil || out == "" {
		return base, err
	}
	for _, line := range strings.Split(out, "\n") {
		who := strings.Split(line, "\x00") // commit, author, email, committer, email
		if len(who) != 5 || who[1]+" <"+who[2]+">" != me || who[3]+" <"+who[4]+">" != me {
			return who[0], nil
		}
	}
	return base, nil
}

const identities = "%H%x00%an%x00%ae%x00%cn%x00%ce"

// Fold folds the fixup commits after base into the commits they name and
// returns the new head. It is an errFold unless the files stay the same and
// every other commit is still there under its subject.
func (g Git) Fold(ctx context.Context, base, commit string) (string, error) {
	before, err := g.Subjects(ctx, base, commit)
	if err != nil || !slices.ContainsFunc(before, isFixup) {
		return commit, err
	}
	fork, err := g.must(ctx, "merge-base", base, commit)
	if err != nil {
		return "", err
	}
	words := append(strings.Fields(foldCommand), g.Dir, "rebase", "--interactive", "--autosquash",
		"--no-update-refs", "--no-autostash", "--no-rebase-merges", fork, commit)
	_, stderr, code, err := g.run(ctx, words...)
	if err == nil && code != 0 {
		err = fmt.Errorf("%w: %s", errFold, stderr)
	}
	if err != nil {
		return "", err
	}
	folded, clean, err := g.Work(ctx)
	if err != nil {
		return "", err
	}
	after, err := g.Subjects(ctx, base, folded)
	if err != nil {
		return "", err
	}
	if !clean || !slices.Equal(after, slices.DeleteFunc(before, isFixup)) {
		return "", fmt.Errorf("%w: a commit would be lost or renamed", errFold)
	}
	same, err := g.sameFiles(ctx, commit, folded)
	if err == nil && !same {
		err = fmt.Errorf("%w: the files would not stay the same", errFold)
	}
	return folded, err
}

func (g Git) sameFiles(ctx context.Context, a, b string) (bool, error) {
	treeA, err := g.tree(ctx, a)
	if err != nil {
		return false, err
	}
	treeB, err := g.tree(ctx, b)
	return err == nil && treeA == treeB, err
}

// tree is the id of all the files of commit.
func (g Git) tree(ctx context.Context, commit string) (string, error) {
	return g.must(ctx, "rev-parse", "--verify", commit+"^{tree}")
}

// Push sends commit to branch, and nothing else, only while the branch is still
// at lease there.
func (g Git) Push(ctx context.Context, branch, commit, lease string) error {
	to := "refs/heads/" + branch
	_, err := g.must(ctx, "-C", g.Dir, "push", "--no-follow-tags", "--no-recurse-submodules", "--force-with-lease="+to+":"+lease, g.URL, commit+":"+to)
	return err
}
