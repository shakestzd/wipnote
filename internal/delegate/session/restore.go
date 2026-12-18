package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/worktree"
)

// Stop removes a clean worktree, so a resume has to bring it back: a session
// continues only in the folder it ran in (feat-4fc6749d).

// Info.BranchGone for a branch that is gone but not merged: it held no
// commits, or a remote has them.
const (
	branchGoneEmpty  = "empty"
	branchGonePushed = worktree.BranchPushed
)

// recordBranch notes in the run where stop leaves the branch: its tip, and why
// when it is about to be deleted. A later resume cannot tell that from git.
func recordBranch(d Deps, run string, r worktree.Removal) error {
	gone := ""
	if r.Deleted {
		if gone = r.Merged; gone == "" {
			gone = branchGoneEmpty
		}
	}
	rf, err := d.Store.Run(run)
	if err == nil {
		_, err = UpdateInfo(rf, func(i *Info) { i.BranchTip, i.BranchGone = r.Tip, gone })
	}
	return err
}

// holdWorktrees takes the lock that covers making, resuming and removing
// delegate worktrees. It fails rather than lock within this process only,
// since another process may be removing a worktree. Releasing twice is safe.
func holdWorktrees(d Deps) (release func(), err error) {
	release, err = filelock.GuardStrict(filepath.Join(d.Store.Root(), worktreeLock))
	if err != nil {
		return nil, err
	}
	return sync.OnceFunc(release), nil
}

// worktreeHolder says which other run holds the worktree at path, or "". An
// open run holds it, also one that was only started in that folder. When after
// is given, a run started later than that run holds it too. A ledger or run that cannot be read counts as a holder.
func worktreeHolder(d Deps, path, after string) string {
	recs, err := d.Ledger.ReadAll()
	if err != nil {
		return "the delegations ledger cannot be read, so another run may hold the worktree: " + err.Error()
	}
	newer := false
	for _, r := range recs {
		if r.ID == after {
			newer = true
			continue
		}
		if r.Mode != delegationledger.ModeInteractive || (!r.IsOpen() && (!newer || neverLaunched(d, r))) {
			continue
		}
		_, info, err := loadInfo(d.Store, r.ID)
		if err != nil {
			return "run " + r.ID + " cannot be read, so it may hold the worktree: " + err.Error()
		}
		if sameDir(info.Worktree, path) || r.IsOpen() && (dirIn(info.WorkDir, path) || dirIn(info.Cwd, path)) {
			return "run " + r.ID + " (" + r.Name + ") holds the worktree"
		}
	}
	return ""
}

// dirIn reports whether dir is root or inside it.
func dirIn(dir, root string) bool {
	if dir == "" {
		return false
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	if rel, err := filepath.Rel(root, dir); err == nil && filepath.IsLocal(rel) {
		return true
	}
	// A disk that ignores case gives one folder several spellings.
	for ; ; dir = filepath.Dir(dir) {
		if sameDir(dir, root) {
			return true
		}
		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// sameDir reports whether a and b are one folder, however they are spelled.
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)
	return aErr == nil && bErr == nil && os.SameFile(aInfo, bInfo)
}

// restoreWorktree brings back the removed worktree of the run old, at the same
// path: from its branch, or at its base when the branch held no commits. A
// folder still there must be that checkout. A later worker can have the same
// name, and so the same path and branch, and then the checkout is not old's. A
// merged branch is gone for good, so that resume is refused. The worktrees lock stays held on success, until
// o.unlock: a stop must not remove the checkout before the new run is recorded.
func restoreWorktree(d Deps, o *SpawnOptions, old delegationledger.Record) error {
	refuse := func(why string, a ...any) error {
		return fmt.Errorf("%w: run %s's "+why, append([]any{ErrCannotResume, old.ID}, a...)...)
	}
	unlock, err := holdWorktrees(d)
	if err != nil {
		return refuse("worktree cannot be locked: %v", err)
	}
	o.unlock = unlock
	// A stop records the branch tip under this lock, so read the run only now.
	_, info, err := loadInfo(d.Store, old.ID)
	if err != nil {
		return refuse("folder cannot be read: %v", err)
	}
	if err := checkSessionFree(d, old.ID, o.ResumeSession); err != nil {
		return err // names the run to resume instead
	}
	if why := worktreeHolder(d, info.Worktree, old.ID); why != "" {
		return refuse("worktree %s is not its own any more: %s; spawn a new worker with --worktree", info.Worktree, why)
	}
	if mergedAndGone(info) {
		return refuse("worktree and branch %s are gone: stop found it %s and deleted it, so any of that name now is newer; spawn a new worker with --worktree", info.Branch, info.BranchGone)
	}
	code := paths.CodeRoot(info.ProjectDir)
	switch _, err := os.Stat(info.Worktree); {
	case err == nil:
		if err := worktree.CheckedOut(code, info.Worktree, info.Branch); err != nil {
			return refuse("folder is not its checkout of %s: %v", info.Branch, err)
		}
		return nil
	case !errors.Is(err, os.ErrNotExist):
		return refuse("worktree cannot be read: %v", err)
	}
	from, hadBranch, err := recreate(code, info)
	switch {
	case errors.Is(err, errBranchGone):
		return refuse("worktree and branch %s are gone: %s; spawn a new worker with --worktree", info.Branch, from)
	case err != nil:
		return refuse("worktree could not be recreated: %v", err)
	}
	o.restored, o.keepBranch = true, hadBranch
	o.note = fmt.Sprintf("recreated the worktree %s from %s", info.Worktree, from)
	return nil
}

// mergedAndGone reports that stop deleted the branch because it was merged.
func mergedAndGone(info Info) bool {
	return info.BranchGone != "" && info.BranchGone != branchGoneEmpty && info.BranchGone != branchGonePushed
}

// errBranchGone is a branch that cannot be brought back.
var errBranchGone = errors.New("branch gone")

// recreate adds the checkout again and says what from. A deleted branch comes
// back only at its recorded tip. With errBranchGone, from says why it cannot.
// hadBranch reports a branch that was there already.
func recreate(code string, info Info) (from string, hadBranch bool, err error) {
	tip, err := worktree.BranchTip(code, info.Branch)
	switch {
	case err != nil:
		return "", false, err
	case tip != "":
		from = "its branch " + info.Branch
		if info.BranchTip != "" && info.BranchTip != tip {
			from += ", which moved since stop from " + info.BranchTip + " to " + tip
		}
		return from, true, worktree.AddOnBranch(code, info.Worktree, info.Branch, io.Discard)
	case info.BranchTip == "":
		return "stop recorded no tip for it (it was merged or deleted outside wipnote)", false, errBranchGone
	case info.BranchGone != "":
		why := "which held no commits past its base"
		if info.BranchGone == branchGonePushed {
			why = "which stop found pushed to a remote"
		}
		_, err = worktree.CreateOnNewBranch(code, info.Worktree, info.Branch, info.BranchTip, io.Discard)
		return "commit " + info.BranchTip + ", " + why, false, err
	}
	return "it was merged or deleted outside wipnote", false, errBranchGone
}

// continueOrRestart starts a new conversation when the harness no longer has
// the old one, so the worker does not fail at boot. The session id stays on o:
// claimName checks it, and the run records it as taken over.
func continueOrRestart(d Deps, o *SpawnOptions) {
	if d.HasConversation == nil || d.HasConversation(o.Harness, o.ResumeSession) {
		return
	}
	o.fresh = true
	if o.note != "" {
		o.note += "; "
	}
	o.note += "the old conversation cannot be resumed, so this is a new conversation"
}
