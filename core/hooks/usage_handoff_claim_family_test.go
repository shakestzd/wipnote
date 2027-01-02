package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
//
// wipnote:size-ok: one table of cases and one assertion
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
			ledger := delegationledger.NewStore(filepath.Join(dir, ".wipnote"))
			want, _ := ledger.ReadAll() // the unreadable case has no rows to compare
			for i := range want {
				if want[i].IsOpen() && want[i].CallerSession == "old" {
					want[i].LaterCallers = []string{"new"}
				}
			}

			startupFrom(t, dir, "new", "old")

			if tc.moves {
				wantHeld(t, dir, "new", item)
				wantHeld(t, dir, "old", "")
			} else {
				wantHeld(t, dir, "new", "")
				wantHeld(t, dir, "old", item)
			}
			wantHeld(t, dir, handoffWorker, item)
			// Only the source's open runs gain the new session as a caller.
			got, _ := ledger.ReadAll()
			for i := range got {
				if len(want[i].LaterCallers) > 0 {
					if got[i].SwitchID == "" {
						t.Error("missing transfer receipt")
					}
					want[i].SwitchID = got[i].SwitchID
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("delegation rows:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

// The source's live worker holds the item too. Each fresh start in a chain
// still moves the claim, because the new session takes over the worker.
func TestHandoffClaim_ChainWithALiveWorker(t *testing.T) {
	for _, clear := range []bool{false, true} {
		t.Run(fmt.Sprintf("clear=%v", clear), func(t *testing.T) {
			dir := claimProject(t, "feat-aaaa0001")
			holdRoot(t, dir, "s1", "feat-aaaa0001", time.Hour)
			holdRoot(t, dir, "worker", "feat-aaaa0001", time.Minute)
			delegateTo(t, dir, delegationledger.ModeInteractive, "s1", "worker")
			for _, hop := range [][2]string{{"s1", "s2"}, {"s2", "s3"}} {
				askFreshStart(t, dir, hop[0])
				if clear {
					endByClear(t, dir, hop[0], false)
					afterClear(dir, hop[1])
				} else {
					startupFrom(t, dir, hop[1], hop[0])
				}
				wantHeld(t, dir, hop[1], "feat-aaaa0001")
				wantHeld(t, dir, hop[0], "")
				wantHeld(t, dir, "worker", "feat-aaaa0001")
			}
		})
	}
}

// A plain /clear hands over no claim, and no worker either.
func TestHandoffClaim_PlainClearLeavesTheWorkers(t *testing.T) {
	dir := claimProject(t, "feat-aaaa0001")
	run := delegateTo(t, dir, delegationledger.ModeInteractive, "old", "worker")
	writeUsageHandoff(dir, "old", 300_000)
	endByClear(t, dir, "old", false)
	afterClear(dir, "new")
	if got, _, _ := delegationledger.NewStore(filepath.Join(dir, ".wipnote")).Get(run); len(got.LaterCallers) != 0 {
		t.Errorf("later callers = %v, want none", got.LaterCallers)
	}
}

func afterClear(dir, sid string) string {
	res := &HookResult{}
	fx := startEffects(&CloudEvent{Source: "clear", Harness: HarnessClaude}, dir, sid, "")
	fx.into(res)
	if fx.settled {
		return res.AdditionalContext
	}
	return joinSessionStartContext(res.AdditionalContext, usageSessionStart(&CloudEvent{Source: "clear"}, dir, sid))
}
