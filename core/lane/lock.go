package lane

// LockItem takes the strict lock a start or launch of itemID holds, so a
// caller that removes the item's lane worktree cannot race a re-entry.
func LockItem(dir, itemID string) (release func(), err error) {
	_, common, err := mainCheckout(dir)
	if err != nil {
		return nil, err
	}
	return lockItemIn(common, itemID)
}
