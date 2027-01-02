package claimledger

import (
	"os"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

func TestReviewFold(t *testing.T) {
	dir, run, _ := claimProject(t)
	s := NewStore(dir)
	a := mustOpen(t, s, "a", "a", "root", "item", time.Now())
	var b, next Episode
	inWorker(t, func() { b = mustOpen(t, s, "b", "b", "root", "item", time.Now()) })
	if n, _, err := s.FoldProposals(run, Sharing{Transfer: a.ID}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	h, err := s.loadHolder("item")
	if err != nil || h.Root != "b" || len(h.Active) != 1 || h.Active[0].ID != b.ID {
		t.Error(h, err)
	}
	inWorker(t, func() {
		if _, err := s.Close("b", "b", "root", "item", OutcomeReleased, time.Now()); err != nil {
			t.Fatal(err)
		}
		next = mustOpen(t, s, "b", "b", "root", "item", time.Now())
	})
	if n, _, err := s.FoldProposals(run, Sharing{}); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	got, err := s.loadHolder("item")
	if err != nil || got.Version != h.Version+1 || len(got.Active) != 1 || got.Active[0].ID != next.ID {
		t.Error(got, err)
	}
	if _, _, err := s.FoldProposals(run, Sharing{Restore: true}); err == nil {
		t.Error("accepted unsupported fold policy")
	}
}

func TestReviewLocal(t *testing.T) {
	dir, _, _ := claimProject(t)
	s := NewStore(dir)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	mustOpen(t, s, "worker", "worker", "root", "item", time.Now())
	if rows, err := s.ReadActiveShards(); err != nil || OpenOwners(rows)["item"] != "" {
		t.Error("local proposal became a claim", rows, err)
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	mustOpen(t, s, "host", "host", "root", "item", time.Now())
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	rows, err := s.ReadActiveShards()
	if err != nil || len(rows) != 3 || OpenOwners(rows)["item"] != "host" {
		t.Fatal(rows, err)
	}
}

func TestWorkerReadsUnmigratedHost(t *testing.T) {
	s := testStore(t)
	row := Episode{ID: "legacy", RootSessionID: "host", SessionID: "host", AgentID: "root", WorkItemID: "item", StartedAt: time.Now()}
	if err := writeAllLocked(s.ShardPath("host"), []Episode{row}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.RunEnv, claimRun)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	rows, err := s.ReadActiveShards()
	if err != nil || len(rows) != 1 || rows[0].ID != "legacy" {
		t.Fatal(rows, err)
	}
	if _, err := os.Stat(holderPath(s.dir, "item")); !os.IsNotExist(err) {
		t.Fatal("worker changed host")
	}
}

func TestWorkerWithoutRunNeverWritesSharedClaims(t *testing.T) {
	s := testStore(t)
	t.Setenv(containerwrite.RunEnv, claimRun)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	if _, _, err := s.Open("worker", Episode{WorkItemID: "item", AgentID: "root", SessionID: "worker"}); err == nil {
		t.Fatal("wrote host holder")
	}
}
