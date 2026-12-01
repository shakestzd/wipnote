package lane_test

// Test for re-review finding 5 on feat-7e33d2ab: a rollback must never
// delete a lane record that `wipnote lane open <track>` created on purpose,
// even when that record appeared after this start looked for one.

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
)

func TestLaneOpen_RollbackKeepsRecordExplicitOpenCreated(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	const laneID, item = "trk-a5a5a5a5", "feat-a5b5c5d5"
	// `lane open <track>` runs in the window after this start read the
	// record (none) and before it writes its entry.
	restore := lane.SetBeforeCutForTest(func() {
		if _, _, err := lane.NewStore(store).Ensure(laneID); err != nil {
			t.Fatal(err)
		}
	})
	defer restore()

	res, err := lane.Open(openReq(repo, store, laneID, item, "feature"), io.Discard)
	if err != nil {
		t.Fatalf("lane open: %v", err)
	}
	if err := res.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	l, err := lane.NewStore(store).Read(laneID)
	if err != nil {
		t.Fatalf("rollback deleted the record lane open created on purpose: %v", err)
	}
	if l.Item(item) != nil {
		t.Errorf("rollback kept its own entry")
	}
}

func TestLaneStore_EnsureMarksRecordExplicit(t *testing.T) {
	store := lane.NewStore(filepath.Join(t.TempDir(), ".wipnote"))
	const laneID = "trk-a8a8a8a8"
	if _, created, err := store.Ensure(laneID); err != nil || !created {
		t.Fatalf("Ensure = created %v, err %v; want a new record", created, err)
	}
	if _, created, err := store.Ensure(laneID); err != nil || created {
		t.Fatalf("second Ensure = created %v, err %v; want the existing record", created, err)
	}
	l, err := store.Read(laneID)
	if err != nil {
		t.Fatal(err)
	}
	if !l.Explicit {
		t.Error("a record lane open created is not marked explicit")
	}
}
