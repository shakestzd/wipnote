package lane_test

// Test for the seventh-review finding on feat-7e33d2ab (bug-e3759132): a
// rollback met a checkout during its branch delete and could not put the ref
// back. The entry stays marked, and it must also record that a restore is
// pending. A later start sees no ref, so without that record it took the
// entry for one with nothing left to undo and dropped it, while the other
// checkout still had no ref. Every retry must first put the ref back at the
// base. A failed restore keeps the entry, the record and the error. A working
// restore clears the record, and the start then finishes the rollback with
// the usual rule: a branch a worktree has checked out is kept, and the entry
// that binds it goes live.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
)

// restorePendingOnDisk reports whether the stored record marks item's entry
// with a pending ref restore.
func restorePendingOnDisk(t *testing.T, store, laneID, item string) bool {
	t.Helper()
	raw, err := os.ReadFile(lane.NewStore(store).Path(laneID))
	if err != nil {
		t.Fatalf("read lane record: %v", err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.Contains(line, `data-item-id="`+item+`"`) {
			return strings.Contains(line, `data-restore-pending="true"`)
		}
	}
	t.Fatalf("the lane record has no row for %s", item)
	return false
}

func readEntry(t *testing.T, store, laneID, item string) models.LaneItem {
	t.Helper()
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("the entry for %s is gone (err %v)", item, err)
	}
	return *l.Item(item)
}

// wipnote:size-ok: one scenario in three phases (fail, retry failing, retry working); splitting it would repeat the setup three times.
func TestLaneOpen_RetryRestoresRefBeforeDroppingMarkedEntry(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-f1f1f1f1", "feat-f2f2f2f2"
	req := openReq(repo, store, laneID, item, "feature")
	res, err := lane.Begin(req, io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	branch, base := res.Item.Branch, res.Item.BaseSHA
	other, restoreCheckout := checkoutBeforeDelete(t, repo, branch)
	defer restoreCheckout()
	restoreFault := lane.SetRestoreBranchFaultForTest(errors.New("ref write refused"))
	defer restoreFault()

	if err := res.Rollback(); err == nil {
		t.Fatal("rollback whose ref restore failed returned no error")
	}
	if !restorePendingOnDisk(t, store, laneID, item) {
		t.Error("the failed rollback did not record that the ref restore is pending")
	}

	// Retry with the restore still failing: the entry, its mark and the
	// pending restore all stay, and the start stops with the restore error.
	if _, err := lane.Open(req, io.Discard); err == nil || !strings.Contains(err.Error(), "ref write refused") {
		t.Errorf("the retry did not stop with the restore failure: %v", err)
	}
	if e := readEntry(t, store, laneID, item); !e.RollingBack {
		t.Error("the retry made the entry live although the ref is still missing")
	}
	if !restorePendingOnDisk(t, store, laneID, item) {
		t.Error("the retry cleared the pending restore although the restore failed")
	}
	if got := git(t, repo, "branch", "--list", branch); got != "" {
		t.Fatalf("the ref came back by another path (%q); the test no longer checks the restore", got)
	}

	// Retry with the restore working: the ref is back at the base, the
	// pending restore is cleared, and the entry is live because worktree
	// other has the branch checked out.
	restoreFault()
	_, err = lane.Open(req, io.Discard)
	t.Logf("start after a working restore: %v", err)
	if tip := tipOf(t, repo, branch); tip != base {
		t.Fatalf("branch %s is at %q after the retry, want the base %s", branch, tip, base)
	}
	e := readEntry(t, store, laneID, item)
	if e.RollingBack {
		t.Error("the entry stays marked after the ref came back and the branch was kept")
	}
	if restorePendingOnDisk(t, store, laneID, item) {
		t.Error("the pending restore stays recorded after the ref came back")
	}
	if err != nil && strings.Contains(err.Error(), "ref write refused") {
		t.Errorf("the start still reports the old restore failure: %v", err)
	}
	if b := git(t, other, "rev-parse", "--abbrev-ref", "HEAD"); b != branch {
		t.Errorf("worktree %s is on %q, want %s", other, b, branch)
	}
}
