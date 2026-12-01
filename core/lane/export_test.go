package lane

// SetBeforeCutForTest runs f after Open has looked at the item branch and
// before it cuts it, so a test can play another process that creates the
// branch in that window. It returns a func that restores the old hook.
func SetBeforeCutForTest(f func()) (restore func()) {
	old := beforeCut
	beforeCut = f
	return func() { beforeCut = old }
}

// SetAfterTipCheckForTest runs f after rollback has checked the item
// branch's tip and before it removes the worktree and deletes the branch, so
// a test can commit on the branch in that window.
func SetAfterTipCheckForTest(f func()) (restore func()) {
	old := afterTipCheck
	afterTipCheck = f
	return func() { afterTipCheck = old }
}

// SetRemoveEntryFaultForTest makes the next rollback fail with err where it
// would remove the lane entry, after it has undone git.
func SetRemoveEntryFaultForTest(err error) (restore func()) {
	old := removeEntryFault
	removeEntryFault = func() error {
		removeEntryFault = old
		return err
	}
	return func() { removeEntryFault = old }
}

// SetBeforeBranchDeleteForTest runs f after rollback has found no worktree
// on the item branch and before it deletes the branch, so a test can check
// the branch out in that window.
func SetBeforeBranchDeleteForTest(f func()) (restore func()) {
	old := beforeBranchDelete
	beforeBranchDelete = f
	return func() { beforeBranchDelete = old }
}

// SetAfterItemLockForTest runs f in Begin once it holds the item lock and
// before it writes the entry, so a test can start a launch in that window.
func SetAfterItemLockForTest(f func()) (restore func()) {
	old := afterItemLock
	afterItemLock = f
	return func() { afterItemLock = old }
}

// SetRestoreBranchFaultForTest makes rollback's ref restore fail with err,
// after a worktree checked the branch out during the delete.
func SetRestoreBranchFaultForTest(err error) (restore func()) {
	old := restoreBranch
	restoreBranch = func(string, string, string) error { return err }
	return func() { restoreBranch = old }
}

// SetWorktreeQueryFaultForTest makes rollback's nth worktree query from now
// on fail with err, as a failed `git worktree list` would.
func SetWorktreeQueryFaultForTest(n int, err error) (restore func()) {
	old := queryWorktree
	calls := 0
	queryWorktree = func(repoRoot, branch string) (string, error) {
		calls++
		if calls == n {
			return "", err
		}
		return old(repoRoot, branch)
	}
	return func() { queryWorktree = old }
}

// SetBeforeRestoreForTest runs f just before each create-only ref restore,
// which then runs for real, so a test can play another process that
// re-creates the ref in that window.
func SetBeforeRestoreForTest(f func()) (restore func()) {
	old := restoreBranch
	restoreBranch = func(repoRoot, branch, sha string) error {
		f()
		return old(repoRoot, branch, sha)
	}
	return func() { restoreBranch = old }
}

// SetBranchStateFaultForTest makes rollback's check whether a branch ref
// exists fail with err, as a failed git query would.
func SetBranchStateFaultForTest(err error) (restore func()) {
	old := branchState
	branchState = func(string, string) (string, error) { return "", err }
	return func() { branchState = old }
}

// SetMoveRemoveFaultForTest makes every move fail with err where it removes
// the item from its old lane, after it has written the new lane.
func SetMoveRemoveFaultForTest(err error) (restore func()) {
	old := moveRemoveFault
	moveRemoveFault = func() error { return err }
	return func() { moveRemoveFault = old }
}
