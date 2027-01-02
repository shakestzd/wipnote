package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

func openCloudWorker(t *testing.T, e *env) delegationledger.Record {
	t.Helper()
	r, err := e.deps.Ledger.Open(delegationledger.Record{Mode: delegationledger.ModeCloud, Harness: "codex", Name: "remote", CallerSession: "sess-caller", WorkItem: itemFor("w1"), WorkerSessions: []string{"vendor"}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCloudAllowsLocalStart(t *testing.T) {
	e := newEnv(t)
	r := openCloudWorker(t, e)
	open, ok := e.deps.Ledger.ReadOpen()
	if !ok || len(open.WorkersOf(r.CallerSession)) != 0 || len(open.Family("", r.ID)) != 0 || len(open.InteractiveForItem(r.WorkItem)) != 0 {
		t.Error("cloud worker joined local ownership")
	}
	e.spawn("w1")
}

func TestCloudWatchWithoutReceipts(t *testing.T) {
	for _, turns := range []int{1, 2} {
		e := newEnv(t)
		r := openCloudWorker(t, e)
		turn := 1
		e.deps.CloudLook = func(context.Context, delegationledger.Record, bool) (WaitResult, bool) {
			return WaitResult{Run: r.ID, Name: r.Name, Outcome: OutcomeDone, Turn: turn}, true
		}
		for ; turn <= turns; turn++ {
			for _, sid := range []string{r.CallerSession, "other"} {
				if got := watchLines(t, e, sid); !strings.Contains(got, "state=done") {
					t.Errorf("open turn %d for %s: %q", turn, sid, got)
				}
			}
		}
		if got := e.row(r.ID).NotifiedTask; got != "" {
			t.Errorf("cloud receipt %q", got)
		}
		e.closeRun(r.ID)
		if e.row(r.ID).NoticeDue {
			t.Error("cloud end marked for delivery")
		}
		if got := watchLines(t, e, r.CallerSession); got != WatchNone {
			t.Errorf("closed after %d: %q", turns, got)
		}
		if _, err := WatchTo(context.Background(), e.deps, r.Name, WaitOptions{Timeout: time.Second}, func(line string) error { t.Errorf("closed named watch: %s", line); return nil }); err != nil {
			t.Fatal(err)
		}
	}
}
