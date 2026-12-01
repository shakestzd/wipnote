package lane_test

// The lane pending marker (feat-7e33d2ab re-review findings 3 and 4): the
// open clears it, and a rollback of that open puts it back and keeps the
// record that holds it.

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func TestLaneOpen_RollbackRestoresPendingMarker(t *testing.T) {
	repo := newRepo(t)
	dir := filepath.Join(t.TempDir(), ".wipnote")
	store := lane.NewStore(dir)
	const laneID, item = "trk-c7c7c7c7", "feat-c8c8c8c8"
	if err := store.MarkPending(laneID, item); err != nil {
		t.Fatal(err)
	}
	res, err := lane.Begin(openReq(repo, dir, laneID, item, "feature"), io.Discard)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if pending, _ := store.HasPending(laneID, item); pending {
		t.Error("the open kept the pending marker")
	}
	if err := res.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	pending, err := store.HasPending(laneID, item)
	if err != nil || !pending {
		t.Errorf("rollback lost the pending marker (pending %v, err %v)", pending, err)
	}
}
