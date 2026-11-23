package workitem

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/oplog"
)

func opLogNode(id string) *models.Node {
	return &models.Node{ID: id, Title: "Log me", Type: "feature", Status: models.StatusTodo, Priority: models.PriorityMedium}
}

func TestWriteNodeHTML_AppendsToTheOperationLog(t *testing.T) {
	store := t.TempDir()
	dir := filepath.Join(store, "features")
	node := opLogNode("feat-aaaa1111")
	if _, err := WriteNodeHTML(dir, node); err != nil {
		t.Fatal(err)
	}
	node.Status = models.StatusInProgress
	node.AddEdge(models.Edge{TargetID: "abc123", Relationship: "committed_in", Title: "a commit", Properties: map[string]string{"k": "v"}})
	node.Steps = []models.Step{{Description: "first step"}}
	if _, err := WriteNodeHTML(dir, node); err != nil {
		t.Fatal(err)
	}
	changes, err := oplog.Load(store, node.ID)
	if err != nil || len(changes) != 2 {
		t.Fatalf("want 2 changes, got %d (err=%v)", len(changes), err)
	}
	r, err := VerifyOpLog(store, false)
	if err != nil || r.Checked != 1 || r.Matching != 1 || len(r.Behind) != 0 || len(r.Unread) != 0 {
		t.Fatalf("verify = %+v, err=%v", r, err)
	}
}

func TestVerifyOpLog_RepairCatchesUpItemsWithNoLog(t *testing.T) {
	store := t.TempDir()
	dir := filepath.Join(store, "features")
	t.Setenv(opLogOffEnv, "off")
	for _, id := range []string{"feat-aaaa1111", "feat-bbbb2222"} {
		if _, err := WriteNodeHTML(dir, opLogNode(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(store, "ops")); !os.IsNotExist(err) {
		t.Fatalf("the log was written while switched off (err=%v)", err)
	}
	t.Setenv(opLogOffEnv, "")
	r, err := VerifyOpLog(store, false)
	if err != nil || len(r.Behind) != 2 || r.Repaired != 0 {
		t.Fatalf("verify = %+v, err=%v", r, err)
	}
	if r, err = VerifyOpLog(store, true); err != nil || len(r.Behind) != 2 || r.Repaired != 2 {
		t.Fatalf("repair = %+v, err=%v", r, err)
	}
	if r, err = VerifyOpLog(store, false); err != nil || r.Matching != 2 || len(r.Behind) != 0 {
		t.Fatalf("after repair = %+v, err=%v", r, err)
	}
}
