package lane_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
)

// A start that brings a deleted branch back and then fails must undo both the
// branch and the checkout. The branch starts at the deleted tip, not at the lane
// base, and that is no sign of somebody else's commit.
func TestLaneOpen_FailedStartUndoesARestoredBranch(t *testing.T) {
	repo := newRepo(t)
	storeDir := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-0000aaaa", "feat-0000bbbb"
	req := openReq(repo, storeDir, laneID, item, "feature")
	res := open(t, req)
	tip := commitFile(t, res.AbsWorktree(), "work.txt", "work\n")
	git(t, repo, "worktree", "remove", res.AbsWorktree())
	git(t, repo, "branch", "-D", res.Item.Branch)
	store := lane.NewStore(storeDir)
	if err := store.NoteDeletedBranch(laneID, item, tip, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(laneID, func(l *models.Lane) error {
		l.Items = append(l.Items, models.LaneItem{ItemID: "feat-0000cccc", Kind: "feature", Branch: "b", Worktree: "elsewhere"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Only a write checks that the path is relative, so the start fails after it
	// made the branch and the worktree.
	data, err := os.ReadFile(store.Path(laneID))
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.ReplaceAll(string(data), `data-worktree="elsewhere"`, `data-worktree="/elsewhere"`)
	if err := os.WriteFile(store.Path(laneID), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := lane.Open(req, io.Discard); err == nil {
		t.Fatal("setup did not make the start fail")
	}
	if got := git(t, repo, "for-each-ref", "refs/heads/"+res.Item.Branch); got != "" {
		t.Errorf("the failed start left the branch: %s", got)
	}
	if _, err := os.Stat(res.AbsWorktree()); !os.IsNotExist(err) {
		t.Errorf("the failed start left its checkout: %v", err)
	}

	if err := os.WriteFile(store.Path(laneID), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if head := git(t, open(t, req).AbsWorktree(), "rev-parse", "HEAD"); head != tip {
		t.Errorf("the next start is at %s, want the deleted tip %s", head, tip)
	}
}
