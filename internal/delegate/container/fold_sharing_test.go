package container

import (
	"path/filepath"
	"testing"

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
	if err != nil || got.Claims != 1 || len(rows) != 1 || rows[0].WorkItemID != "parent" {
		t.Fatalf("folded %v %v %v", got, rows, err)
	}
}
