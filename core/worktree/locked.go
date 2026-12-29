package worktree

import "fmt"

// Locked reports whether git has the worktree at path locked, read from the
// same listing clean reads.
func Locked(repoRoot, path string) (bool, error) {
	out, err := git(repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return false, fmt.Errorf("git worktree list: %w: %s", err, out)
	}
	want := realPath(path)
	for _, e := range parseWorktreeList(out) {
		if realPath(e.Path) == want {
			return e.Locked, nil
		}
	}
	return false, nil
}
