package claimledger

import (
	"strings"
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
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	inWorker(t, func() {
		mustOpen(t, s, "worker", "worker", "root", "item", time.Now())
		mustOpen(t, s, "worker", "worker", "root", "free", time.Now())
	})
	mustOpen(t, s, "other", "other", "root", "item", time.Now())
	n, _, err := s.FoldProposals(run, Sharing{})
	if n != 1 || err == nil || !strings.Contains(err.Error(), "item") {
		t.Fatalf("folded %d: %v", n, err)
	}
	if owners := OpenOwners(activeRows(t, s)); owners["item"] != "other" || owners["free"] != "worker" {
		t.Fatal(owners)
	}
}

func activeRows(t *testing.T, s *Store) []Episode {
	t.Helper()
	rows, err := s.ReadActiveShards()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
