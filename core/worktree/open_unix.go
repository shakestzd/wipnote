//go:build unix

package worktree

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// openFlags stop an archive read from following a link put where a file was,
// or from waiting on a pipe put there.
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// writable fails when the user may not create a file in dir. It writes nothing.
func writable(dir string) error { return unix.Access(dir, unix.W_OK|unix.X_OK) }
