package hooks

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

const handoffWorker = "019ee378-abcd-7000-8000-00000000d0a1"

// delegateTo opens the ledger row of a live delegate worker of caller.
func delegateTo(t *testing.T, dir, mode, caller, worker string) string {
	t.Helper()
	s := delegationledger.NewStore(filepath.Join(dir, ".wipnote"))
	r, err := s.Open(delegationledger.Record{Mode: mode, Harness: "claude", WorkItem: "feat-aaaa0001",
		CallerSession: caller, Started: time.Now().UTC().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enrich(r.ID, delegationledger.Enrichment{WorkerSessions: []string{worker}}); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

// An orchestrator and its own live worker share the item. Moving the
// orchestrator's half makes no new collision, so the worker does not block it.
func TestHandoffClaim_WorkersThatShareTheItem(t *testing.T) {
	const item, interactive = "feat-aaaa0001", delegationledger.ModeInteractive
	for name, tc := range map[string]struct {
		prepare func(*testing.T, string)
		moves   bool
	}{
		"the source's own live worker": {func(t *testing.T, dir string) { delegateTo(t, dir, interactive, "old", handoffWorker) }, true},
		"another session's worker":     {func(t *testing.T, dir string) { delegateTo(t, dir, interactive, "someone", handoffWorker) }, false},
		"a one-shot run of the source": {func(t *testing.T, dir string) { delegateTo(t, dir, delegationledger.ModeOneshot, "old", handoffWorker) }, false},
		"the source's ended worker row": {func(t *testing.T, dir string) {
			id := delegateTo(t, dir, interactive, "old", handoffWorker)
			if err := delegationledger.NewStore(filepath.Join(dir, ".wipnote")).Close(id, delegationledger.CloseInfo{Ended: time.Now(), Reason: delegationledger.EndGone}); err != nil {
				t.Fatal(err)
			}
		}, false},
		"own worker and an unrelated session": {func(t *testing.T, dir string) {
			delegateTo(t, dir, interactive, "old", handoffWorker)
			holdRoot(t, dir, "unrelated", item, time.Minute)
		}, false},
		"delegations ledger unreadable": {func(t *testing.T, dir string) {
			if err := os.MkdirAll(delegationledger.NewStore(filepath.Join(dir, ".wipnote")).Path(), 0o755); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := claimProject(t, item)
			holdRoot(t, dir, "old", item, time.Hour)
			holdRoot(t, dir, handoffWorker, item, 30*time.Minute)
			tc.prepare(t, dir)
			writeUsageHandoff(dir, "old", 300_000)
			ledger := delegationledger.NewStore(filepath.Join(dir, ".wipnote")).Path()
			before, _ := os.ReadFile(ledger)

			startupFrom(t, dir, "new", "old")

			if tc.moves {
				wantHeld(t, dir, "new", item)
				wantHeld(t, dir, "old", "")
			} else {
				wantHeld(t, dir, "new", "")
				wantHeld(t, dir, "old", item)
			}
			wantHeld(t, dir, handoffWorker, item)
			if after, _ := os.ReadFile(ledger); string(after) != string(before) {
				t.Error("the delegation row changed")
			}
		})
	}
}
