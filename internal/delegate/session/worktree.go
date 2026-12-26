package session

import (
	"errors"
	"fmt"
	"github.com/shakestzd/wipnote/core/paths"
	"io"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/worktree"
)

// Parallel worktree workers (feat-4310a889): spawn --worktree gives a worker
// its own checkout at <root>/.claude/worktrees/<name> on a new branch
// delegate/<name>, so several workers can edit one item's files at once.

// ErrBadWorktree is every --worktree refusal. Test it with errors.Is.
var ErrBadWorktree = errors.New("delegate: cannot use --worktree")

// worktreeLock serialises making, resuming and removing worktrees across
// processes. A spawn or resume holds it until its run is recorded, so no other
// process sees a checkout that seems to have no worker.
const worktreeLock = "worktrees.lock"

// wtInfo is a worktree worker's checkout: path, branch and the commit the
// branch was cut from (Info.Worktree, Branch, BaseSHA).
type wtInfo struct{ Path, Branch, BaseSHA string }

func (w wtInfo) set() bool { return w.Path != "" }

// parallel reports a worker that has its own checkout: it may share its
// work item with another live worker.
func (o SpawnOptions) parallel() bool { return o.Worktree || o.wt.set() }

// WorktreePath and WorktreeBranch name a worker's checkout.
func WorktreePath(root, name string) string {
	return filepath.Join(root, ".claude", "worktrees", name)
}
func WorktreeBranch(name string) string { return "delegate/" + name }

func refuseWorktree(why string, a ...any) error {
	return fmt.Errorf("%w: "+why, append([]any{ErrBadWorktree}, a...)...)
}

// checkWorktree is spawn's --worktree refusals, before anything is made.
func checkWorktree(o SpawnOptions) error {
	switch {
	case !o.Worktree:
		return nil
	case o.Container:
		return refuseWorktree("it cannot be combined with --container; a devcontainer worker runs in the container's own folder, not a host checkout")
	case o.ResumedFrom != "":
		return refuseWorktree("it cannot be combined with --resume; a resume runs in the folder the old worker ran in")
	case o.Harness != HarnessClaude && o.Harness != HarnessAntigravity:
		return refuseWorktree("it is for Claude and Antigravity workers; the Codex launcher is not set up to run a worker in a folder apart from the project root")
	case o.Root == "":
		return refuseWorktree("the project root is unknown")
	}
	return nil
}

// createWorktree makes the worker's checkout under the worktree lock and
// points the spawn at it. Nothing else exists yet, so a failure leaves
// nothing behind. On success o.unlock holds the lock until the run is recorded.
func createWorktree(d Deps, o *SpawnOptions) (err error) {
	if err := os.MkdirAll(d.Store.Root(), 0o700); err != nil {
		return fmt.Errorf("delegate: run store: %w", err)
	}
	release, err := holdWorktrees(d)
	if err != nil {
		return refuseWorktree("%v", err)
	}
	defer func() {
		if err != nil {
			release()
		}
	}()
	base := o.Base
	if base == "" {
		base = "HEAD"
	}
	code := paths.CodeRoot(o.Root) // the checkout belongs to the source repo, the run to the store
	path, branch := WorktreePath(code, o.Name), WorktreeBranch(o.Name)
	if o.WorkItem != "" && !gitlink.IDsAllowed(o.Root) { // the worker's name holds the item id
		if branch, err = gitlink.NewBranch(o.Root, o.WorkItem, "delegate", base); err != nil {
			return refuseWorktree("%v", err)
		}
	}
	sha, err := worktree.CreateOnNewBranch(code, path, branch, base, io.Discard)
	if err != nil {
		return refuseWorktree("%v", err)
	}
	o.wt, o.unlock = wtInfo{Path: path, Branch: branch, BaseSHA: sha}, release
	o.Cwd, o.WorkDir, o.ProjectDir = path, path, o.Root
	return nil
}

// dropWorktree removes a worktree this spawn just made, when the spawn
// failed after making it. It is untouched, so it is clean. A branch that a
// resume found stays: it can hold work, also when a remote has the commits.
func dropWorktree(d Deps, o SpawnOptions) {
	if o.unlock != nil {
		o.unlock() // the spawn may still hold the lock taken below
	}
	if !(o.Worktree || o.restored) || !o.wt.set() {
		return
	}
	release, err := holdWorktrees(d)
	if err != nil {
		return // without the lock nothing is removed
	}
	defer release()
	if worktreeHolder(d, o.wt.Path, "") != "" {
		return // another run took the folder since the lock was released
	}
	var record func(worktree.Removal) error
	if o.restored {
		record = func(r worktree.Removal) error { return recordBranch(d, o.ResumedFrom, r) }
	}
	remove := worktree.RemoveIfClean
	if o.keepBranch {
		remove = worktree.RemoveKeepingBranch
	}
	remove(paths.CodeRoot(o.ProjectDir), o.wt.Path, o.wt.Branch, o.wt.BaseSHA, d.StoreDir, record)
}

// holdSharedWorktree takes the worktrees lock for a worker that starts inside
// another worker's checkout. A stop could else remove the folder after it looked
// for other runs there and before this run is recorded.
func holdSharedWorktree(d Deps, o *SpawnOptions) error {
	dir := o.WorkDir
	if dir == "" {
		dir = o.Cwd
	}
	if o.unlock != nil || o.Root == "" || !dirIn(dir, filepath.Dir(WorktreePath(paths.CodeRoot(o.Root), "any"))) {
		return nil
	}
	if err := os.MkdirAll(d.Store.Root(), 0o700); err != nil {
		return fmt.Errorf("delegate: run store: %w", err)
	}
	release, err := holdWorktrees(d)
	if err != nil {
		return fmt.Errorf("delegate: the worktrees lock could not be taken: %w", err)
	}
	if _, err := os.Stat(dir); err != nil {
		release()
		return fmt.Errorf("delegate: the folder to work in cannot be used: %w", err)
	}
	o.unlock = release
	return nil
}

// linkedDirs sets WorkDir and ProjectDir for a Claude worker spawned from a
// folder other than the wipnote root (a linked worktree): it runs where its
// caller runs, while hooks and the ledger stay on the root.
func linkedDirs(o *SpawnOptions) {
	if o.WorkDir != "" || o.Root == "" || o.Harness != HarnessClaude || o.Container || o.ResumedFrom != "" {
		return
	}
	if cwd, root := realPath(o.Cwd), realPath(o.Root); o.Cwd != "" && cwd != root {
		o.WorkDir, o.ProjectDir = filepath.Clean(o.Cwd), o.Root
	}
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// seedTrust pre-seeds workspace trust for the worker's folder (Deps.PreseedTrust),
// so no dialog blocks its first prompt. A failure is returned as a warning.
func seedTrust(d Deps, o SpawnOptions) string {
	seed, dir := d.PreseedTrust, o.WorkDir
	switch o.Harness {
	case HarnessClaude:
	case HarnessAntigravity:
		// agy runs in the caller's folder. The spawn is the person's choice
		// to run an agent there, so it is trusted before boot (bug-dbcf915b).
		seed, dir = d.PreseedAgyTrust, o.Cwd
	default:
		return ""
	}
	if seed == nil || dir == "" {
		return ""
	}
	if err := seed(dir); err != nil {
		return "workspace trust was not pre-seeded: " + err.Error()
	}
	return ""
}

// settleWorktree runs after a stop closed the worker: it removes a clean
// worktree, and its branch unless that holds unmerged commits. A surviving
// process keeps both.
func settleWorktree(d Deps, res *StopResult, info Info) {
	if info.Worktree == "" {
		return
	}
	res.Worktree, res.Branch = info.Worktree, info.Branch
	if len(res.Survivors) > 0 {
		res.Kept, res.BranchKept = true, true
		res.KeptWhy = "a process of the worker is still running, so the worktree and branch stay"
		return
	}
	release, err := holdWorktrees(d)
	if err != nil {
		res.Kept, res.BranchKept = true, true
		res.KeptWhy = "the worktrees lock could not be taken, so the worktree and branch stay: " + err.Error()
		return
	}
	defer release()
	if why := worktreeHolder(d, info.Worktree, info.Run); why != "" {
		res.Kept, res.BranchKept, res.KeptWhy = true, true, why
		return
	}
	var noted error
	r := worktree.RemoveIfClean(paths.CodeRoot(info.ProjectDir), info.Worktree, info.Branch, info.BaseSHA, d.StoreDir,
		func(r worktree.Removal) error {
			noted = recordBranch(d, info.Run, r)
			return noted
		})
	res.Kept, res.WorktreeRemoved = r.Kept, !r.Kept
	res.BranchKept, res.KeptWhy, res.Archive = r.BranchKept, r.Why, r.Archive
	if r.BranchKept {
		res.BranchTip = r.Tip
	}
	if noted != nil {
		msg := "the branch's state could not be noted in the run: " + noted.Error()
		if res.Why != "" {
			msg = res.Why + "; " + msg
		}
		res.Why = msg
	}
}
