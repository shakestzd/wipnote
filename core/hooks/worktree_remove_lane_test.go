package hooks

import (
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// Completion removes a lane with plain git, which runs no Claude Code hook.
// This pins the second safeguard: even if WorktreeRemove saw a lane path, it
// names only that lane's own item, never the track or another item.
func TestWorktreeRemoveNamesOnlyTheLaneItem(t *testing.T) {
	got := extractBranchFromWorktreePath("/repo/" + lane.WorktreeRel("trk-0000aaaa", "feat-0000bbbb"))
	if got != "feat-0000bbbb" || trackBranchRe.MatchString(got) {
		t.Fatalf("hook would act on %q", got)
	}
}
