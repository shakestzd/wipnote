package worktree

import (
	"strings"

	"github.com/shakestzd/wipnote/core/gitlink"
	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/core/workitem"
)

// trackBranch is a track's branch: its bare id, or a name from its title where
// ids stay out of git.
func trackBranch(repoRoot, trackID string) (string, error) {
	return gitlink.BranchName(repoRoot, trackID, "track", trackID, "HEAD")
}

// claudeBranch is the branch for a worktree Claude Code asks for by name: the
// name itself, without an item id where ids stay out of git. Two agents on one
// item ask under two names and need two branches, so the rest of the name stays.
func claudeBranch(repoRoot, name string) (string, error) {
	owner := paths.StoreOwnerFor(repoRoot)
	id := gitlink.ItemIDIn(owner, name)
	if id == "" || gitlink.IDsAllowed(owner) {
		return name, nil
	}
	if rest := strings.Trim(gitlink.StripIDs(owner, name), "-_/"); rest != "" {
		return rest, nil
	}
	return gitlink.BranchName(repoRoot, id, workitem.KindForID(id), name, "HEAD")
}
