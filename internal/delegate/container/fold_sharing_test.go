package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/containerwrite"
)

func TestFoldSharesOnlyRegisteredFamily(t *testing.T) {
	dir, run := foldProject(t)
	t.Setenv(containerwrite.RunEnv, foldRun)
	t.Setenv(containerwrite.PlaceEnv, "")
	store := claimledger.NewStore(dir)
	for _, id := range []string{"parent", "stranger"} {
		if _, _, err := store.Open(id, claimledger.Episode{WorkItemID: id, SessionID: id, AgentID: "root"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := agent.RegisterSessionFamily(filepath.Dir(dir), "worker", "parent"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	for _, id := range []string{"parent", "stranger"} {
		if _, _, err := store.Open("worker", claimledger.Episode{WorkItemID: id, SessionID: "worker", AgentID: "root"}, claimledger.Sharing{Forced: true}); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	got, err := Fold(dir, run)
	rows, _ := store.ReadShard("worker")
	if err == nil || !strings.Contains(err.Error(), "stranger") || !claimledger.OnlyRefusals(err) {
		t.Errorf("refused share not reported: %v", err)
	}
	if got.Claims != 1 || len(rows) != 1 || rows[0].WorkItemID != "parent" {
		t.Fatalf("folded %v %v %v", got, rows, err)
	}
}

func TestFoldStaleAndInterruptedProposals(t *testing.T) {
	dir, run := foldProject(t)
	t.Setenv(containerwrite.RunEnv, foldRun)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	s := claimledger.NewStore(dir)
	e := claimledger.Episode{SessionID: "worker", AgentID: "root", WorkItemID: "stale"}
	if _, _, err := s.Open("worker", e); err != nil {
		t.Fatal(err)
	}
	e.WorkItemID = "pending"
	if _, _, err := s.Open("worker", e, claimledger.Sharing{After: func(string) error { return os.ErrClosed }}); err != os.ErrClosed {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	e.SessionID, e.WorkItemID = "host", "stale"
	if _, _, err := s.Open("host", e); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseAllForSession("host", "", claimledger.OutcomeReleased, time.Now()); err != nil {
		t.Fatal(err)
	}
	_, err := Fold(dir, run)
	if err == nil || !strings.Contains(err.Error(), "stale") {
		t.Error("no stale proposal report", err)
	}
	rows, err := s.ReadActiveShards()
	if err != nil || len(rows) != 1 || rows[0].WorkItemID != "pending" {
		t.Fatal(rows, err)
	}
}

func TestFoldStaleCompletion(t *testing.T) {
	dir, run := foldProject(t)
	t.Setenv(containerwrite.RunEnv, foldRun)
	t.Setenv(containerwrite.PlaceEnv, "")
	s := claimledger.NewStore(dir)
	e := claimledger.Episode{WorkItemID: "item", AgentID: "root", SessionID: "host"}
	if _, _, err := s.Open("host", e); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	if _, err := s.CloseWorkItem("item", claimledger.OutcomeCompleted, time.Now(), time.Time{}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	if _, _, err := s.Open("host", e, claimledger.Sharing{Restart: claimledger.OutcomeReleased}); err != nil {
		t.Fatal(err)
	}
	if _, err := Fold(dir, run); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Error("expected stale close", err)
	}
	rows, err := s.ReadActiveShards()
	if err != nil || len(rows) != 1 || rows[0].SessionID != "host" {
		t.Fatal(rows, err)
	}
}

func TestFoldWorkerFollowsAcknowledgedOpen(t *testing.T) {
	dir, run := foldProject(t)
	t.Setenv(containerwrite.RunEnv, foldRun)
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	s := claimledger.NewStore(dir)
	if _, _, err := s.Open("worker", claimledger.Episode{SessionID: "worker", AgentID: "root", WorkItemID: "item"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	if f, err := Fold(dir, run); err != nil || f.Claims != 1 {
		t.Fatal(f, err)
	}
	t.Setenv(containerwrite.PlaceEnv, containerwrite.PlaceContainer)
	if _, err := s.Close("worker", "worker", "root", "item", claimledger.OutcomeReleased, time.Now()); err != nil {
		t.Fatal(err)
	}
	t.Setenv(containerwrite.PlaceEnv, "")
	if f, err := Fold(dir, run); err != nil || f.Claims != 1 {
		t.Fatal(f, err)
	}
	if f, err := Fold(dir, run); err != nil || f.Claims != 0 {
		t.Fatal(f, err)
	}
	if rows, err := s.ReadActiveShards(); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
