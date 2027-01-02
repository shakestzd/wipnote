package claimledger

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenRequiresItemLock(t *testing.T) {
	s := testStore(t)
	// A directory in place of the lock sidecar prevents cross-process exclusion.
	if err := os.MkdirAll(filepath.Join(s.Dir(), "item-feat-12345678.lock"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, session := range []string{"first", "second"} {
		if _, _, err := s.Open(session, Episode{WorkItemID: "feat-12345678", SessionID: session, AgentID: "agent"}); err == nil {
			t.Errorf("opened %s without the item lock", session)
		}
	}
}
