package lane_test

// Test for re-review finding 6 on feat-7e33d2ab: when the cross-process item
// lock cannot be taken, the start fails instead of carrying on under an
// in-process mutex that other processes cannot see.

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func TestLaneOpen_FailsWhenItemLockCannotBeTaken(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-a6a6a6a6", "feat-a7a7a7a7"
	// A plain file where the lock folder must go makes the sidecar fail.
	if err := os.WriteFile(filepath.Join(repo, ".git", "wipnote-lanes"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err == nil {
		t.Fatal("lane open went ahead without the cross-process item lock")
	}
	if !strings.Contains(err.Error(), "lock") {
		t.Errorf("error does not say the lock failed: %v", err)
	}
	if got := git(t, repo, "branch", "--list", "feature/"+item); got != "" {
		t.Errorf("start with no lock made branch %q", got)
	}
	noRecord(t, store, laneID)
}
