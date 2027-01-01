package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

func (e *env) starter() QueueStarter {
	return QueueStarter{D: e.deps, Options: func(r spawnqueue.Request) (SpawnOptions, error) { return e.opts(r.Spec.Name), nil }}
}

func TestSpawn_UsesTheGivenRunIDAndTheLedgerRefusesItTwice(t *testing.T) {
	e := newEnv(t)
	o := e.opts("w1")
	o.RunID = "dlg-0123456789ab"
	s, err := Spawn(context.Background(), e.deps, o)
	if err != nil || s.Run != o.RunID {
		t.Fatalf("spawned %+v err %v", s, err)
	}
	panes := len(e.herdr.panes)
	o.Name, o.WorkItem = "w2", itemFor("w2")
	if _, err := Spawn(context.Background(), e.deps, o); err == nil || !strings.Contains(err.Error(), "already recorded") {
		t.Fatalf("a second run with the same id: %v", err)
	}
	if len(e.herdr.panes) != panes {
		t.Fatal("the refused start made a pane")
	}
}

func TestAdmitBoot_RefusesARunClosedBeforeItBooted(t *testing.T) {
	e := newEnv(t)
	s := e.spawn("w1")
	st := e.starter()
	if state, _ := st.RunState(s.Run); state != spawnqueue.RunUnbooted {
		t.Fatalf("state %v", state)
	}
	if booted, err := st.CloseUnbooted(context.Background(), s.Run); err != nil || booted {
		t.Fatalf("close: booted %v err %v", booted, err)
	}
	if _, err := AdmitBoot(e.deps, s.Run); err == nil {
		t.Fatal("a closed run booted")
	}
	if e.row(s.Run).IsOpen() || !e.herdr.pane(PaneOf(s)).gone {
		t.Fatal("the unbooted run kept its row or its pane")
	}
}

func TestCloseUnbooted_LeavesABootedRunAlone(t *testing.T) {
	e := newEnv(t)
	s := e.spawn("w1")
	if _, err := AdmitBoot(e.deps, s.Run); err != nil {
		t.Fatal(err)
	}
	st := e.starter()
	booted, err := st.CloseUnbooted(context.Background(), s.Run)
	if state, _ := st.RunState(s.Run); err != nil || !booted || state != spawnqueue.RunBooted || !e.row(s.Run).IsOpen() {
		t.Fatalf("booted %v err %v state %v", booted, err, state)
	}
}

func TestQueueStarter_SaysWhatAFailedStartMeans(t *testing.T) {
	e := newEnv(t)
	st := e.starter()
	for err, want := range map[error]spawnqueue.Kind{
		ErrAtCap: spawnqueue.Wait, ErrNotInHerdr: spawnqueue.Wait, ErrLiveWorker: spawnqueue.End,
		ErrLiveName: spawnqueue.End, ErrQueuedChanged: spawnqueue.End, errors.New("other"): spawnqueue.Fail,
	} {
		if got := st.Classify(err); got != want {
			t.Fatalf("%v: kind %v, want %v", err, got, want)
		}
	}
	if st.Refusal() != "" {
		t.Fatalf("refusal %q", st.Refusal())
	}
	st.Load = func() string { return "load 3 per core exceeds 2" }
	if st.Refusal() != "load 3 per core exceeds 2" {
		t.Fatalf("refusal %q", st.Refusal())
	}
	st.D.Herdr = nil
	if !strings.Contains(st.Refusal(), "no herdr pane") {
		t.Fatalf("refusal without herdr %q", st.Refusal())
	}
}

func TestQueueStarter_ARowWithNoRunFolderNeverBooted(t *testing.T) {
	e := newEnv(t)
	row, err := e.deps.Ledger.Open(delegationledger.Record{Mode: delegationledger.ModeInteractive, Harness: HarnessClaude,
		Name: "w1", WorkItem: itemFor("w1"), Link: "tag", Host: PlaceHost})
	if err != nil {
		t.Fatal(err)
	}
	st := e.starter()
	if state, _ := st.RunState(row.ID); state != spawnqueue.RunUnbooted {
		t.Fatalf("state %v", state)
	}
	if booted, err := st.CloseUnbooted(context.Background(), row.ID); err != nil || booted || e.row(row.ID).IsOpen() {
		t.Fatalf("booted %v err %v", booted, err)
	}
}

// The ledger row alone does not decide: boot reads it and starts the harness
// later, so a drain that gives up in between must still win.
func TestAdmitBoot_RefusesAClaimedRunWhoseRowIsStillOpen(t *testing.T) {
	e := newEnv(t)
	s := e.spawn("w1")
	if who, _, err := claimBoot(e.runFolder(s.Run), bootClosed); err != nil || who != bootClosed {
		t.Fatalf("claim %q err %v", who, err)
	}
	if _, err := AdmitBoot(e.deps, s.Run); err == nil || !e.row(s.Run).IsOpen() {
		t.Fatalf("boot of a claimed run: %v", err)
	}
	if who, _, _ := claimBoot(e.runFolder(s.Run), bootBooted); who != bootClosed {
		t.Fatalf("the claim changed hands: %q", who)
	}
}

// The start line of a run can be typed or run twice. Only the call that made
// the claim starts a worker; recovery still reads the run as booted.
func TestAdmitBoot_AdmitsOnlyTheCallThatMadeTheClaim(t *testing.T) {
	e := newEnv(t)
	s := e.spawn("w1")
	if _, err := AdmitBoot(e.deps, s.Run); err != nil {
		t.Fatal(err)
	}
	if _, err := AdmitBoot(e.deps, s.Run); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("a second boot of the same run: %v", err)
	}
	if state, _ := e.starter().RunState(s.Run); state != spawnqueue.RunBooted {
		t.Fatalf("state %v", state)
	}
}

// herdr can give a pane id to another terminal. Closing a run that never
// booted takes its own slot, by run id, and leaves the worker that now has
// that pane id: its slot, its pane and the tab.
func TestCloseUnbooted_LeavesAnotherWorkerOnAReusedPaneID(t *testing.T) {
	e := newEnv(t)
	s := e.spawn("w1")
	e.herdr.pane(PaneOf(s)).terminal = "term-of-another-worker"
	_ = withWorkers(e.deps.Store, func(w *Workers) error {
		w.Panes = append(w.Panes, WorkerPane{Pane: PaneOf(s), Run: "dlg-other"})
		return nil
	})
	if booted, err := e.starter().CloseUnbooted(context.Background(), s.Run); err != nil || booted {
		t.Fatalf("booted %v err %v", booted, err)
	}
	var left []WorkerPane
	_ = withWorkers(e.deps.Store, func(w *Workers) error { left = w.Panes; return nil })
	if len(left) != 1 || left[0].Run != "dlg-other" || e.herdr.pane(PaneOf(s)).gone {
		t.Fatalf("record %+v, pane gone %v", left, e.herdr.pane(PaneOf(s)).gone)
	}
}

// A claim that cannot be read is not "nobody claimed it": the run may have
// booted, so it is neither read as free nor closed.
func TestRunState_AClaimThatCannotBeReadIsAnErrorNotAFreeRun(t *testing.T) {
	e := newEnv(t)
	s := e.spawn("w1")
	if err := os.Mkdir(filepath.Join(e.runFolder(s.Run).Dir(), bootClaimFile), 0o700); err != nil {
		t.Fatal(err)
	}
	st := e.starter()
	if state, err := st.RunState(s.Run); err == nil {
		t.Fatalf("state %v with an unreadable claim", state)
	}
	if booted, err := st.CloseUnbooted(context.Background(), s.Run); err == nil || booted || !e.row(s.Run).IsOpen() {
		t.Fatalf("booted %v err %v, row open %v", booted, err, e.row(s.Run).IsOpen())
	}
}

// A --worktree start whose line never ran leaves its checkout, and each retry
// would find the branch taken. Recovery removes an untouched checkout and
// keeps a changed one, which stops the request.
func TestCloseUnbooted_RemovesAnUntouchedCheckoutAndKeepsAChangedOne(t *testing.T) {
	e, _ := gitEnv(t)
	st := e.starter()
	clean, err := Spawn(context.Background(), e.deps, e.wtOpts("w1"))
	if err != nil {
		t.Fatal(err)
	}
	if booted, err := st.CloseUnbooted(context.Background(), clean.Run); err != nil || booted {
		t.Fatalf("booted %v err %v", booted, err)
	}
	if _, err := os.Stat(e.wtPath("w1")); !os.IsNotExist(err) {
		t.Fatalf("the untouched checkout is still there: %v", err)
	}
	changed, err := Spawn(context.Background(), e.deps, e.wtOpts("w2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.wtPath("w2"), "work.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = st.CloseUnbooted(context.Background(), changed.Run)
	if !errors.Is(err, ErrQueuedChanged) || st.Classify(err) != spawnqueue.End || e.row(changed.Run).IsOpen() {
		t.Fatalf("a changed checkout: %v, row open %v", err, e.row(changed.Run).IsOpen())
	}
	if _, err := os.Stat(filepath.Join(e.wtPath("w2"), "work.txt")); err != nil {
		t.Fatalf("the changed checkout was removed: %v", err)
	}
}

// Stop releases its worker's slot by run id: a worker that now has the same
// pane id keeps its slot.
func TestStop_LeavesAnotherWorkerOnAReusedPaneID(t *testing.T) {
	e := newEnv(t)
	e.herdr.exitOnEnter = true
	s := runningWorker(t, e, "w1")
	e.setAlive(4242, "")
	e.spawn("w2") // keeps the tab in use
	_ = withWorkers(e.deps.Store, func(w *Workers) error {
		w.Panes = append(w.Panes, WorkerPane{Pane: PaneOf(s), Run: "dlg-other"})
		return nil
	})
	e.herdr.onClose = func() { // herdr gives the closed pane's id to another terminal
		e.herdr.mu.Lock()
		defer e.herdr.mu.Unlock()
		p := e.herdr.panes[PaneOf(s)]
		p.gone, p.terminal = false, "term-of-another-worker"
	}
	stop(t, e, "w1")
	var left []string
	_ = withWorkers(e.deps.Store, func(w *Workers) error {
		for _, p := range w.Panes {
			left = append(left, p.Run)
		}
		return nil
	})
	if !slices.Contains(left, "dlg-other") || slices.Contains(left, s.Run) {
		t.Fatalf("record %v", left)
	}
}

// A spawn whose boot fails releases its slot by run id too, and closes only a
// pane that still holds its terminal.
func TestSpawn_AFailedBootLeavesAnotherWorkerOnAReusedPaneID(t *testing.T) {
	e := newEnv(t)
	e.spawn("w2") // keeps the tab in use
	var once sync.Once
	e.herdr.onProcs = func(herdr.PaneID, bool) { // after placement, while boot waits for the shell
		recs, _ := e.deps.Ledger.ReadAll()
		r := recs[len(recs)-1]
		if r.Name != "w1" {
			return
		}
		info, _ := ReadInfo(e.runFolder(r.ID))
		if info.Pane == "" {
			return
		}
		once.Do(func() { // herdr gives the pane's id to another worker's terminal
			e.herdr.mu.Lock()
			e.herdr.panes[herdr.PaneID(info.Pane)].terminal = "term-of-another-worker"
			e.herdr.mu.Unlock()
			_ = withWorkers(e.deps.Store, func(w *Workers) error {
				w.Panes = append(w.Panes, WorkerPane{Pane: herdr.PaneID(info.Pane), Run: "dlg-other"})
				return nil
			})
		})
	}
	e.herdr.shellAfter = 1 << 20
	o := e.opts("w1")
	o.ShellWait = 30 * time.Millisecond
	if _, err := Spawn(context.Background(), e.deps, o); err == nil {
		t.Fatal("the boot did not fail")
	}
	e.herdr.onProcs = nil
	var left []string
	_ = withWorkers(e.deps.Store, func(w *Workers) error {
		for _, p := range w.Panes {
			left = append(left, p.Run)
		}
		return nil
	})
	if !slices.Contains(left, "dlg-other") || len(left) != 2 {
		t.Fatalf("record %v", left)
	}
}
