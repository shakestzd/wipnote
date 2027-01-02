package gate

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
)

// No claim is not an error, and claims that cannot be read are not "no claim".
func TestActiveWorkItem(t *testing.T) {
	root := t.TempDir()
	store := claimledger.NewStore(filepath.Join(root, ".wipnote"))
	if id, err := ActiveWorkItem(root, "s1", ""); id != "" || err != nil {
		t.Fatalf("no claim: %q %v", id, err)
	}
	for agent, id := range map[string]string{"__root__": "feat-11111111", "worker": "feat-22222222"} {
		_, _, err := store.Open("s1", claimledger.Episode{WorkItemID: id, SessionID: "s1", AgentID: agent, StartedAt: time.Now().UTC()})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := ActiveWorkItem(root, "s1", agent); got != id || err != nil {
			t.Errorf("agent %s: %q %v, want %s", agent, got, err, id)
		}
	}
	if err := os.MkdirAll(filepath.Join(store.Dir(), "holder-item.json"), 0o755); err != nil { // a folder cannot be read as a file
		t.Fatal(err)
	}
	// Another item's file never hides this session's claim.
	if id, err := ActiveWorkItem(root, "s1", ""); id != "feat-11111111" || err != nil {
		t.Errorf("readable claim: %q %v", id, err)
	}
	if id, err := ActiveWorkItem(root, "s2", ""); err == nil {
		t.Errorf("unreadable claims: %q and no error", id)
	}
	if id := ActiveWorkItemForGate(root, "s2", ""); id != "" {
		t.Errorf("ActiveWorkItemForGate = %q for unreadable claims", id)
	}
}
