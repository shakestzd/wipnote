package worktree

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Removal is what RemoveIfClean did. Kept: the worktree folder stays, and so
// does its branch. BranchKept: the branch stays, with Tip as its last commit.
// Deleted: the branch is gone, and Merged says how its commits were merged
// (empty when it held none of its own, BranchPushed when a remote has them).
// Archive is where the worktree's ignored files went. Why says why something
// stayed.
type Removal struct {
	Kept       bool
	BranchKept bool
	Deleted    bool
	Tip        string
	Merged     string
	Why        string
	Archive    string
}

// BranchPushed is Removal.Merged for commits that a remote-tracking ref holds.
const BranchPushed = "pushed"

// RemoveIfClean removes a delegate worktree that holds nothing of its own,
// after archiving its ignored files under store. It deletes the branch only
// when it has no commits past baseSHA or the clean guard's rule finds its
// commits safe. It decides everything before it removes anything, and a check
// that fails keeps both. record, when not nil, is told the checked tip and what
// happens to the branch before anything is removed; if it fails the branch
// stays. The caller holds the worktrees lock.
func RemoveIfClean(repoRoot, path, branch, baseSHA, store string, record func(Removal) error) Removal {
	return removeClean(repoRoot, path, branch, baseSHA, store, false, record)
}

// RemoveKeepingBranch is RemoveIfClean for a worktree on a branch that was there
// before it, which therefore stays.
func RemoveKeepingBranch(repoRoot, path, branch, baseSHA, store string, record func(Removal) error) Removal {
	return removeClean(repoRoot, path, branch, baseSHA, store, true, record)
}

func removeClean(repoRoot, path, branch, baseSHA, store string, keepBranch bool, record func(Removal) error) Removal {
	v, why := decide(repoRoot, path, branch, baseSHA)
	note := func(tip string, deleting bool) string {
		if record == nil || tip == "" {
			return ""
		}
		if err := record(Removal{Deleted: deleting, Tip: tip, Merged: v.merged}); err != nil {
			return "the branch's tip could not be noted: " + err.Error()
		}
		return ""
	}
	keep := func(why string) Removal {
		return Removal{Kept: !v.gone, BranchKept: v.tip != "" || v.unreadTip, Tip: v.tip, Why: joinWhy(why, note(v.tip, false))}
	}
	if why != "" {
		return keep(why)
	}
	if keepBranch && v.unsafe == "" {
		v.unsafe = "it was there before this worktree"
	}
	v.unsafe = joinWhy(v.unsafe, note(v.tip, v.unsafe == ""))
	var archive, lost string
	if v.gone {
		forgetMissing(repoRoot, path)
	} else if archive, why, lost = archiveAndRemove(repoRoot, path, branch, v.tip, store); why != "" {
		why = joinWhy(joinWhy(v.unsafe, why), lost)
		if v.unsafe == "" {
			why = joinWhy(why, note(v.tip, false)) // the delete that was noted never came
		}
		return Removal{Kept: true, BranchKept: v.tip != "", Tip: v.tip, Why: why, Archive: archive}
	}
	r := Removal{}
	if v.tip != "" {
		if r = settleBranch(repoRoot, branch, v); r.BranchKept && v.unsafe == "" {
			r.Why = joinWhy(r.Why, note(r.Tip, false)) // the delete that was noted failed
		}
	}
	r.Archive, r.Why = archive, joinWhy(r.Why, lost)
	return r
}

// archiveAndRemove archives the ignored files and removes the checkout as clean
// does. A non-empty why means it stays. lost says why the
// archive is not safe, or is "".
func archiveAndRemove(repoRoot, path, branch, tip, store string) (archive, why, lost string) {
	out, err := git(repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return "", "git could not list the worktrees: " + out, ""
	}
	var linked []string
	for _, e := range parseWorktreeList(out)[1:] { // the first is the main checkout
		linked = append(linked, e.Path)
	}
	archive, wrote, err := archiveIgnored(path, store, linked)
	if err != nil {
		return "", cannotArchive + firstLine(err.Error()), ""
	}
	beforeRemoval()
	// The pull request lookup and the archive take time, so look again.
	o := removeAside(repoRoot, path, &heldArchive{path: archive}, func(aside string) string {
		return keepWorktreeWhy(aside, branch, tip)
	})
	if !o.begun {
		dropArchive(archive, wrote) // nothing is removed, so the copy is spare
	}
	return o.archive, o.why, o.lost
}

// verdict is what decide found before anything is removed. unsafe says why
// the branch stays.
type verdict struct {
	gone, unreadTip     bool
	tip, merged, unsafe string
}

// decide runs every check. A non-empty why means remove nothing.
func decide(repoRoot, path, branch, baseSHA string) (v verdict, why string) {
	_, statErr := os.Stat(path)
	v.gone = errors.Is(statErr, os.ErrNotExist)
	tip, err := BranchTip(repoRoot, branch)
	v.tip, v.unreadTip = tip, err != nil
	switch {
	case statErr != nil && !v.gone:
		return v, "the worktree folder cannot be read: " + statErr.Error()
	case err != nil:
		return v, "git could not read branch " + branch + ": " + err.Error()
	}
	if !v.gone {
		if why := keepWorktreeWhy(path, branch, tip); why != "" {
			return v, why
		}
	}
	if tip != "" {
		if v.merged, v.unsafe, err = judgeBranch(repoRoot, branch, tip, baseSHA); err != nil {
			return v, "cannot tell whether " + branch + " is merged: " + err.Error()
		}
	}
	return v, ""
}

// settleBranch deletes the branch when that loses nothing, else keeps it.
func settleBranch(repoRoot, branch string, v verdict) Removal {
	kept := Removal{BranchKept: true, Tip: v.tip, Why: v.unsafe}
	if v.unsafe != "" {
		return kept
	}
	if why := deleteBranch(repoRoot, branch, v.tip); why != "" {
		if now, err := BranchTip(repoRoot, branch); err == nil && now != "" {
			kept.Tip = now
		}
		kept.Why = why
		return kept
	}
	return Removal{Deleted: true, Tip: v.tip, Merged: v.merged}
}

// keepWorktreeWhy says why removing the checkout would lose something, or "".
// tip is empty when the branch is gone.
func keepWorktreeWhy(path, branch, tip string) string {
	if why := inProgressWhy(path); why != "" {
		return why
	}
	switch work, err := UncommittedWork(path); {
	case err != nil:
		return "cannot check for uncommitted work: " + firstLine(err.Error())
	case work.Hidden:
		return "the worktree has " + hiddenReason
	case work.Any():
		return "the worktree has changes or untracked files"
	}
	if tip == "" {
		return "branch " + branch + " is gone, so the worktree may hold the only copy of its work"
	}
	if head, err := git(path, "symbolic-ref", "-q", "HEAD"); err == nil && head != "refs/heads/"+branch {
		return "the worktree is on another branch, " + strings.TrimPrefix(head, "refs/heads/")
	}
	// A clean checkout can still hold the only copy of commits on a detached
	// HEAD, which git worktree remove would lose.
	if ok, err := isAncestor(path, "HEAD", tip); err != nil || !ok {
		return "the worktree's HEAD has commits that " + branch + " may not"
	}
	return ""
}

// inProgressWhy names a half-done git operation, which removing the worktree
// would throw away.
func inProgressWhy(path string) string {
	dir, err := git(path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "git could not read the worktree: " + dir
	}
	for _, m := range []struct{ file, op string }{
		{"rebase-merge", "rebase"}, {"rebase-apply", "rebase"}, {"MERGE_HEAD", "merge"},
		{"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"},
		{"sequencer", "cherry-pick or revert"}, {"BISECT_LOG", "bisect"},
	} {
		switch _, err := os.Stat(filepath.Join(dir, m.file)); {
		case err == nil:
			return "a " + m.op + " is in progress in the worktree"
		case !errors.Is(err, os.ErrNotExist):
			return "git's folder for the worktree cannot be read: " + err.Error()
		}
	}
	return ""
}

// judgeBranch reports how the commits of branch are safe without it, or in
// unsafe why they are not. A branch with no commits past baseSHA holds none.
// The rest is the clean guard's branchKeepReason. A failed check is an error.
// The pull request comes before the remote branch, since a merged branch can
// still be on the remote, and resume must not bring a merged branch back.
func judgeBranch(repoRoot, branch, tip, baseSHA string) (merged, unsafe string, err error) {
	if empty, err := isAncestor(repoRoot, tip, baseSHA); err != nil || empty {
		return "", "", err
	}
	def := DefaultRef(repoRoot)
	if def != "" {
		if in, err := isAncestor(repoRoot, tip, def); err != nil || in {
			return MergedAncestor + " into " + def, "", err
		}
	}
	pr, prMerged, prErr := ghMergedPR(repoRoot, branch, tip)
	if prMerged {
		return fmt.Sprintf("merged (PR #%d)", pr), "", nil
	}
	asked := false
	unsafe = branchKeepReason(repoRoot, def, branch, tip, func(string, string, string) (int, bool, error) {
		asked = true // no remote has the commits, so the answer decides
		return pr, prMerged, prErr
	})
	switch {
	case asked && prErr != nil:
		return "", "", prErr
	case unsafe != "":
		return "", unsafe, nil
	}
	// The lookup takes time, and the branch can be merged meanwhile.
	if def != "" {
		if in, err := isAncestor(repoRoot, tip, def); err != nil || in {
			return MergedAncestor + " into " + def, "", err
		}
	}
	return BranchPushed, "", nil
}

// isAncestor reports whether a is b or one of its ancestors. An error means
// git could not tell.
func isAncestor(dir, a, b string) (bool, error) {
	out, err := git(dir, "merge-base", "--is-ancestor", a, b)
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return false, nil
	}
	return false, fmt.Errorf("git merge-base: %w: %s", err, out)
}

// CheckedOut errors unless path is a worktree of this repo on branch.
func CheckedOut(repoRoot, path, branch string) error {
	top, err := git(path, "rev-parse", "--show-toplevel")
	if err != nil || realPath(top) != realPath(path) {
		return fmt.Errorf("%s is not a git worktree", path)
	}
	common := []string{"rev-parse", "--path-format=absolute", "--git-common-dir"}
	want, wantErr := git(repoRoot, common...)
	got, gotErr := git(path, common...)
	if wantErr != nil || gotErr != nil || realPath(want) != realPath(got) {
		return fmt.Errorf("%s is not a worktree of %s", path, repoRoot)
	}
	if head, err := git(path, "symbolic-ref", "-q", "HEAD"); err != nil || head != "refs/heads/"+branch {
		return fmt.Errorf("%s is not on branch %s", path, branch)
	}
	return nil
}

// forgetMissing drops git's record of the worktree at path when its folder is
// gone. Pruning would also drop worktrees on a drive that is not mounted now.
func forgetMissing(repoRoot, path string) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		_, _ = git(repoRoot, "worktree", "remove", path)
	}
}

// AddOnBranch adds a worktree at path on the existing branch, to bring back a
// delegate checkout that was removed while its branch stayed.
func AddOnBranch(repoRoot, path, branch string, w io.Writer) error {
	ExcludeWorktreesDir(repoRoot)
	forgetMissing(repoRoot, path)
	if out, err := git(repoRoot, "worktree", "add", "-q", path, branch); err != nil {
		return fmt.Errorf("git worktree add failed: %w\n%s", err, out)
	}
	excludeWipnoteFromWorktree(path, w)
	return nil
}
