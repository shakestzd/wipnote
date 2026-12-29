package lane

import (
	"testing"

	"github.com/shakestzd/wipnote/core/models"
)

// A tip that nothing records must not look recorded: completion deletes the
// branch next.
func TestNoteDeletedBranch(t *testing.T) {
	store := NewStore(t.TempDir())
	const laneID, item = "trk-0000aaaa", "feat-0000bbbb"
	if err := store.NoteDeletedBranch(laneID, item, "abc", "u"); err == nil {
		t.Error("a missing lane took the tip")
	}
	if err := store.Update(laneID, func(l *models.Lane) error {
		l.Items = append(l.Items, models.LaneItem{ItemID: item, Branch: "b", Worktree: "w"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.NoteDeletedBranch(laneID, "feat-0000cccc", "abc", "u"); err == nil {
		t.Error("a missing entry took the tip")
	}
	if err := store.NoteDeletedBranch(laneID, item, "abc", "refs/remotes/origin/b"); err != nil {
		t.Fatal(err)
	}
	l, err := store.Read(laneID)
	if err != nil {
		t.Fatal(err)
	}
	if it := l.Item(item); it.DeletedTip != "abc" || it.DeletedUpstream != "refs/remotes/origin/b" {
		t.Errorf("entry = %+v", it)
	}
}
