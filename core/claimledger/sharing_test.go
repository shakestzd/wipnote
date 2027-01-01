package claimledger

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSameBatchRechecksOwners(t *testing.T) {
	s := NewStore(t.TempDir())
	err := s.WithItems([]string{"item"}, func(open OpenFunc) error {
		for _, id := range []string{"first", "second"} {
			_, wrote, err := open(id, Episode{WorkItemID: "item", SessionID: id, AgentID: "root"})
			if id == "first" && err != nil {
				return err
			}
			if id == "second" && (err == nil || wrote) {
				t.Error("second owner accepted")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFoldRefusesOnlyConflictingRows(t *testing.T) {
	s := NewStore(t.TempDir())
	mustOpen(t, s, "other", "other", "root", "item", time.Now())
	row := Episode{ID: "one", WorkItemID: "item", SessionID: "worker", RootSessionID: "worker", AgentID: "root", StartedAt: time.Now()}
	second := row
	second.ID, second.WorkItemID = "two", "free"
	n, err := s.MergeOwnShard(filepath.Base(s.ShardPath("worker")), []Episode{row, second})
	if n != 1 || err != nil {
		t.Fatalf("folded %d: %v", n, err)
	}
}
