package lane_test

// Tests for sixth-review finding 3 on feat-7e33d2ab (bug-415ef2e0): a start
// or a launch that finishes a marked rollback must not swallow a failed ref
// restore. finishRollback returns that failure, the entry stays marked as
// rolling back, and Begin, Open and Reenter stop with the error. A launcher
// uses the legacy worktree only for ErrNotBound or ErrNoRepo, so any other
// error from Reenter stops the launch.

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

// markWithFailingRestore opens item's lane, marks its entry as rolling back,
// and arranges that the next cleanup meets a checkout during its branch
// delete and then fails to put the ref back.
func markWithFailingRestore(t *testing.T, repo, store, laneID, item string) lane.OpenRequest {
	t.Helper()
	req := openReq(repo, store, laneID, item, "feature")
	res := open(t, req)
	if ours, err := lane.NewStore(store).MarkRollingBack(laneID, res.Item, false); err != nil || !ours {
		t.Fatalf("mark rolling back: ours %v, err %v", ours, err)
	}
	_, restoreCheckout := checkoutBeforeDelete(t, repo, res.Item.Branch)
	t.Cleanup(restoreCheckout)
	t.Cleanup(lane.SetRestoreBranchFaultForTest(errors.New("ref write refused")))
	return req
}

func assertStillMarked(t *testing.T, store, laneID, item string) {
	t.Helper()
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil || l.Item(item) == nil {
		t.Fatalf("the entry is gone after a failed restore (err %v)", err)
	}
	if !l.Item(item).RollingBack {
		t.Error("the entry went live although the checked-out branch has no ref")
	}
}

// (a) A start stops with the restore failure, and the entry stays marked.
func TestLaneOpen_MarkedEntryWithFailedRestoreStopsStart(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-e1e1e1e1", "feat-e2e2e2e2"
	req := markWithFailingRestore(t, repo, store, laneID, item)

	res, err := lane.Open(req, io.Discard)
	if err == nil {
		t.Fatalf("a start went on to %s after the restore failed", res.AbsWorktree())
	}
	if !strings.Contains(err.Error(), "ref write refused") {
		t.Errorf("the start lost the restore failure: %v", err)
	}
	assertStillMarked(t, store, laneID, item)
}

// (b) A managed launch stops with the restore failure: Reenter returns it,
// not ErrNotBound, so the launcher does not fall back to the legacy worktree.
func TestLaneReenter_MarkedEntryWithFailedRestoreStopsLaunch(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-e3e3e3e3", "feat-e4e4e4e4"
	markWithFailingRestore(t, repo, store, laneID, item)

	res, err := lane.Reenter(repo, store, item, io.Discard)
	if err == nil {
		t.Fatalf("a launch re-entered %s after the restore failed", res.AbsWorktree())
	}
	if errors.Is(err, lane.ErrNotBound) || errors.Is(err, lane.ErrNoRepo) {
		t.Fatalf("a launch would fall back to the legacy worktree: %v", err)
	}
	if !strings.Contains(err.Error(), "ref write refused") {
		t.Errorf("the launch lost the restore failure: %v", err)
	}
	assertStillMarked(t, store, laneID, item)
}
