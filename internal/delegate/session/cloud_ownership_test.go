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
		log, done := e.startWatch(r.Name, time.Second)
		if res := <-done; res.Outcome != OutcomeStopped || res.ExitCode() != 0 {
			t.Errorf("closed named watch: %+v", res)
		}
		if got := log.snapshot(); len(got) != 1 || !strings.HasSuffix(got[0], "run="+r.ID+" name=remote state=stopped") {
			t.Errorf("closed named watch: %q", got)
		}
	}
}

func TestCloudStopDuringNamedWatch(t *testing.T) {
	e := newEnv(t)
	r := openCloudWorker(t, e)
	watchAs(t, r.CallerSession)
	e.deps.CloudLook = func(context.Context, delegationledger.Record, bool) (WaitResult, bool) {
		return WaitResult{Run: r.ID, Name: r.Name}, false
	}
	log, done := e.startWatch(r.Name, 10*time.Second)
	log.waitLine(t, "state=working")
	e.closeRun(r.ID)
	if res := <-done; res.Outcome != OutcomeStopped || res.ExitCode() != 0 {
		t.Errorf("%+v", res)
	}
	if got := log.snapshot(); len(got) != 2 || !strings.HasSuffix(got[1], "run="+r.ID+" name=remote state=stopped") {
		t.Errorf("lines %q", got)
	}
}
