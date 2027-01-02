package claimledger

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

func TestReviewFold(t *testing.T) {
	s := testStore(t)
	a := mustOpen(t, s, "a", "a", "root", "item", time.Now())
	b := Episode{ID: "b", SessionID: "b", RootSessionID: "b", AgentID: "root", WorkItemID: "item", StartedAt: time.Now()}
	path := filepath.Base(s.ShardPath("b"))
	if n, err := s.MergeOwnShard(path, []Episode{b}, Sharing{Transfer: a.ID}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	h, err := s.loadHolder("item")
	if err != nil || h.Root != "b" || len(h.Active) != 1 {
		t.Error(h, err)
	}
	closed := b
	closed.EndedAt, closed.Outcome = time.Now(), OutcomeReleased
	next := b
	next.ID = "next"
	if n, err := s.MergeOwnShard(path, []Episode{closed, next}); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	got, err := s.loadHolder("item")
	if err != nil || got.Version != h.Version+1 || len(got.Active) != 1 || got.Active[0].ID != "next" {
		t.Error(got, err)
	}
	if _, err := s.MergeOwnShard(path, []Episode{next}, Sharing{Restore: true}); err == nil {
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
	if err != nil || len(rows) != 2 || OpenOwners(rows)["item"] != "host" {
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
