package worktree

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// unfinishedFiles are the files in a worktree's git folder that name the
// branches a rebase or a bisect there will come back to or move.
var unfinishedFiles = []string{"rebase-merge/head-name", "rebase-merge/update-refs",
	"rebase-apply/head-name", "BISECT_START"}

// midOperation says that a rebase or a bisect in some worktree still needs
// branch, or returns "". HEAD is detached there meanwhile, so the worktree list
// does not name the branch. It reads git's own folders, so it also covers a
// worktree whose folder is missing. A file it cannot read keeps the branch.
func midOperation(repoRoot, branch string) string {
	common, err := git(repoRoot, "rev-parse", "--git-common-dir")
	if err != nil {
		return "cannot check for a rebase or bisect: " + firstLine(common)
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(repoRoot, common)
	}
	linked, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "cannot check for a rebase or bisect: " + err.Error()
	}
	dirs := []string{common}
	for _, d := range linked {
		if d.IsDir() {
			dirs = append(dirs, filepath.Join(common, "worktrees", d.Name()))
		}
	}
	for _, dir := range dirs {
		for _, name := range unfinishedFiles {
			text, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return "cannot check for a rebase or bisect: " + err.Error()
			}
			// BISECT_START holds the short name, the others the full ref.
			lines := strings.Split(string(text), "\n")
			if slices.Contains(lines, branch) || slices.Contains(lines, "refs/heads/"+branch) {
				return "in the middle of a rebase or bisect"
			}
		}
	}
	return ""
}
