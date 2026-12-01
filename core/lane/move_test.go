package lane_test

// Tests for tenth-review findings 1 and 2 on feat-7e33d2ab: a track change
// moves the item's lane entry, or its pending marker, to the new track's
// lane. A failed removal from the old lane never loses the entry, and a
// later start or move repairs the duplicate it leaves.

import (
	"errors"
	"io"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/shakestzd/wipnote/core/lane"
	"github.com/shakestzd/wipnote/core/models"
)

const (
	moveFrom = "trk-a1a1a1a1"
	moveTo   = "trk-b2b2b2b2"
	moveItem = "feat-c3c3c3c3"
)

// holders returns the ids of the lanes that hold an entry for item.
func holders(t *testing.T, store, item string) []string {
	t.Helper()
	all, err := lane.NewStore(store).List()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, l := range all {
		if l.Item(item) != nil {
			ids = append(ids, l.TrackID)
		}
	}
	return ids
}

// openedInFrom opens moveItem's entry in moveFrom and returns the repo and
// the store.
func openedInFrom(t *testing.T) (repo, store string) {
	t.Helper()
	repo = newRepo(t)
	store = filepath.Join(t.TempDir(), ".wipnote")
	open(t, openReq(repo, store, moveFrom, moveItem, "feature"))
	return repo, store
}

// The moved entry keeps every field and flag; the old lane keeps its own
// explicit flag and the new lane gets none.
func TestLaneMove_KeepsEntryFieldsAndFlags(t *testing.T) {
	repo, store := openedInFrom(t)
	s := lane.NewStore(store)
	if _, _, err := s.Ensure(moveFrom); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(moveFrom, func(l *models.Lane) error {
		it := l.Item(moveItem)
		it.PullRequest = 406
		it.LandStage = models.LandStagePR
		it.RollingBack = true
		it.RestorePending = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Read(moveFrom)
	want := *before.Item(moveItem)

	moved, err := lane.MoveItem(repo, store, moveItem, moveTo)
	if err != nil || !moved {
		t.Fatalf("move: moved %v, err %v", moved, err)
	}
	if got := holders(t, store, moveItem); !reflect.DeepEqual(got, []string{moveTo}) {
		t.Fatalf("lanes holding the item = %v, want [%s]", got, moveTo)
	}
	to, _ := s.Read(moveTo)
	if got := *to.Item(moveItem); !reflect.DeepEqual(got, want) {
		t.Errorf("moved entry = %+v\nwant %+v", got, want)
	}
	if to.Explicit {
		t.Error("the new lane took the old lane's explicit flag")
	}
	if from, _ := s.Read(moveFrom); !from.Explicit {
		t.Error("the old lane lost its explicit flag")
	}
}

// A pending marker moves like an entry.
func TestLaneMove_MovesPendingMarker(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	s := lane.NewStore(store)
	if err := s.MarkPending(moveFrom, moveItem); err != nil {
		t.Fatal(err)
	}
	if _, err := lane.MoveItem(repo, store, moveItem, moveTo); err != nil {
		t.Fatalf("move: %v", err)
	}
	if p, _ := s.HasPending(moveFrom, moveItem); p {
		t.Error("the old lane still holds the pending marker")
	}
	if p, _ := s.HasPending(moveTo, moveItem); !p {
		t.Error("the new lane holds no pending marker")
	}
}

// A removal that fails after the write to the new lane leaves the entry in
// both lanes and returns an error. A later start in the item's current track,
// or a retried move, keeps that track's copy and removes the other.
func TestLaneMove_FailedRemovalKeepsEntryAndIsRepaired(t *testing.T) {
	repairs := map[string]struct {
		winner string
		repair func(repo, store string) error
	}{
		// The track change failed, so the item is still in moveFrom.
		"start in old track": {moveFrom, func(repo, store string) error {
			_, err := lane.Open(openReq(repo, store, moveFrom, moveItem, "feature"), io.Discard)
			return err
		}},
		"retried move": {moveTo, func(repo, store string) error {
			_, err := lane.MoveItem(repo, store, moveItem, moveTo)
			return err
		}},
		"start in new track": {moveTo, func(repo, store string) error {
			_, err := lane.Open(openReq(repo, store, moveTo, moveItem, "feature"), io.Discard)
			return err
		}},
	}
	for name, rc := range repairs {
		t.Run(name, func(t *testing.T) {
			repo, store := openedInFrom(t)
			fault := errors.New("disk full")
			restore := lane.SetMoveRemoveFaultForTest(fault)
			_, err := lane.MoveItem(repo, store, moveItem, moveTo)
			restore()
			if !errors.Is(err, fault) {
				t.Fatalf("move with a failed removal: err %v, want %v", err, fault)
			}
			if got := holders(t, store, moveItem); len(got) != 2 {
				t.Fatalf("after the failed removal the entry is in %v, want both lanes", got)
			}
			if err := rc.repair(repo, store); err != nil {
				t.Fatalf("repair: %v", err)
			}
			if got := holders(t, store, moveItem); !reflect.DeepEqual(got, []string{rc.winner}) {
				t.Errorf("after the repair the entry is in %v, want [%s]", got, rc.winner)
			}
		})
	}
}

// A move of an item that no lane holds writes nothing.
func TestLaneMove_NothingToMoveWritesNothing(t *testing.T) {
	repo := newRepo(t)
	store := filepath.Join(t.TempDir(), ".wipnote")
	moved, err := lane.MoveItem(repo, store, moveItem, moveTo)
	if err != nil || moved {
		t.Fatalf("move of an item with no lane: moved %v, err %v", moved, err)
	}
	if all, _ := lane.NewStore(store).List(); len(all) != 0 {
		t.Errorf("move wrote %d lane record(s)", len(all))
	}
}
