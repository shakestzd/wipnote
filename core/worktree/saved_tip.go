package worktree

import "fmt"

// savedTipPrefix holds the tip of every deleted branch. A ref keeps its commits
// from git gc, which a commit id in a file does not.
const savedTipPrefix = "refs/wipnote-archive/"

// SavedTipRef names the ref that holds tip once branch is deleted.
// "git branch <name> <ref>" restores the branch.
func SavedTipRef(branch, tip string) string {
	return savedTipPrefix + branch + "/" + tip
}

// saveTip writes SavedTipRef(branch, tip). With --no-deref a symbolic ref of
// that name cannot send the write to another ref.
func saveTip(repoRoot, branch, tip string) error {
	ref := SavedTipRef(branch, tip)
	if out, err := git(repoRoot, "update-ref", "--no-deref", ref, tip); err != nil {
		return fmt.Errorf("save the tip of %s at %s: %w: %s", branch, ref, err, firstLine(out))
	}
	return nil
}
