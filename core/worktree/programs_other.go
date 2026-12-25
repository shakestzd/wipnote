//go:build !darwin && !linux

package worktree

// programUsing cannot tell here. Windows refuses to move a folder that a program
// has open, which keeps the worktree.
func programUsing(string) (string, error) { return "", nil }
