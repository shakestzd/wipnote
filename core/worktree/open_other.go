//go:build !unix

package worktree

// openFlags has nothing to add here; openListed still checks what it opened.
const openFlags = 0

// writable cannot tell here. A folder that takes no archive fails when it is
// written, which keeps the worktree.
func writable(string) error { return nil }
