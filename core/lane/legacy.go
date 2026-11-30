package lane

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// HasPreLaneWork reports whether an item that is in progress with no lane
// entry already has work outside a lane: a commit on any ref whose message
// names the item, a legacy yolo-<item-id> branch, or a legacy worktree folder
// for the item or its track. Such an item was started before lanes existed
// and keeps its branch until the owner adopts it. An item started before the
// repo's first commit can have none of these, so its next start opens a lane.
func HasPreLaneWork(repoRoot, itemID, trackID string) bool {
	out, err := exec.Command("git", "-C", repoRoot, "log", "--all", "-F", "--grep="+itemID, "-1", "--format=%H").Output()
	if err == nil && strings.TrimSpace(string(out)) != "" {
		return true
	}
	if branchExists(repoRoot, "yolo-"+itemID) {
		return true
	}
	for _, id := range []string{itemID, trackID} {
		if id == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(repoRoot, ".claude", "worktrees", id)); err == nil {
			return true
		}
	}
	return false
}
