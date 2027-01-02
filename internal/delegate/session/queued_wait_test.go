package session

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// queued is a queue with one saved start for name, and wait options whose
// tick drains it as the delegate verbs do and boots each line it typed.
type queued struct {
	e     *env
	q     *spawnqueue.Queue
	st    QueueStarter
	busy  atomic.Bool
	ticks atomic.Int32
}

func (e *env) queued(name string) *queued {
	e.t.Helper()
	w := &queued{e: e, q: spawnqueue.New(e.deps.Store.Root()), st: e.starter()}
	w.st.Load = func() string {
		if w.busy.Load() {
			return "load too high"
		}
		return ""
	}
	if _, err := w.q.Add(spawnqueue.Spec{Name: name, WorkItem: itemFor(name)}); err != nil {
		e.t.Fatal(err)
	}
	return w
}

// closeRun ends a run as delegate stop does.
func (e *env) closeRun(run string) {
	e.t.Helper()
	if err := e.deps.Ledger.Close(run, delegationledger.CloseInfo{Ended: time.Now().UTC(), Reason: delegationledger.EndStop}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) openRun(name string) string {
	e.t.Helper()
	row, err := findRow(e.deps, name)
	if err != nil || !row.IsOpen() {
		e.t.Fatalf("no open run for %s: %v", name, err)
	}
	return row.ID
}

func (w *queued) opts(timeout time.Duration) WaitOptions {
	return WaitOptions{Timeout: timeout, Poll: 5 * time.Millisecond, Starts: w.q, TickEvery: 20 * time.Millisecond,
		Tick: func(ctx context.Context) {
			w.ticks.Add(1)
			events, _, _ := w.q.TryDrain(ctx, w.st)
			for _, ev := range events {
				if ev.Outcome == spawnqueue.OutcomeStarted {
					_, _ = AdmitBoot(w.e.deps, ev.Run)
				}
			}
		}}
}

// finish does what the started worker does: it boots, takes its brief and
// writes its result.
func (w *queued) finish(run string) {
	e := w.e
	e.t.Helper()
	if _, err := AdmitBoot(e.deps, run); err != nil {
		e.t.Fatal(err)
	}
	_, info, err := loadInfo(e.deps.Store, run)
	if err != nil {
		e.t.Fatal(err)
	}
	e.herdr.prompts = true
	e.herdr.pane(herdr.PaneID(info.Pane)).styled = "> \n"
	e.event(run, "sid-1", runstore.KindSessionStart)
	e.startTurn(Spawned{Run: run, Name: info.Name}, "sid-1")
	e.writeResult(info.Name, e.task(info.Name), "answer")
}

func TestWait_QueuedNameWaitsForTheStartThenForTheWorkersResult(t *testing.T) {
	e := newEnv(t)
	w := e.queued("w1")
	w.busy.Store(true)
	time.AfterFunc(60*time.Millisecond, func() { w.busy.Store(false) })
	o := w.opts(5 * time.Second)
	o.Tick = func(ctx context.Context) {
		events, _, _ := w.q.TryDrain(ctx, w.st)
		for _, ev := range events {
			if ev.Outcome == spawnqueue.OutcomeStarted {
				w.finish(ev.Run)
			}
		}
	}
	res, err := Wait(context.Background(), e.deps, "w1", o)
	if err != nil || res.Outcome != OutcomeDone || res.Run == "" || res.Queue != "" || res.Name != "w1" || res.ExitCode() != 0 {
		t.Fatalf("%+v err %v", res, err)
	}
}

// A worker that boots is seen at the next poll, not at the next drain: the
// slow tick is only for new starts.
func TestWait_SeesTheBootAtTheNextPollNotAtTheNextTick(t *testing.T) {
	e := newEnv(t)
	w := e.queued("w1")
	o := w.opts(5 * time.Second)
	o.TickEvery = time.Hour
	o.Tick = func(ctx context.Context) { _, _, _ = w.q.TryDrain(ctx, w.st) } // types the line; nothing boots it
	time.AfterFunc(60*time.Millisecond, func() {
		r, _, _ := w.q.Find("w1")
		_, _ = AdmitBoot(e.deps, r.RunID)
		_ = e.deps.Ledger.Close(r.RunID, delegationledger.CloseInfo{Ended: time.Now().UTC(), Reason: delegationledger.EndStop})
	})
	began := time.Now()
	res, err := Wait(context.Background(), e.deps, "w1", o)
	if err != nil || res.Outcome != OutcomeStopped || res.Run == "" || time.Since(began) > 2*time.Second {
		t.Fatalf("%+v err %v after %v", res, err, time.Since(began))
	}
}

// --- Identity: a wait follows the request it resolved, not the name ---

func TestWait_FollowsTheActiveRequestNotAnOldStoppedOneOfThatName(t *testing.T) {
	e := newEnv(t)
	w := e.queued("w1")
	options := w.st.Options
	w.st.Options = func(spawnqueue.Request) (SpawnOptions, error) { return SpawnOptions{}, errors.New("no such profile") }
	for range spawnqueue.MaxAttempts {
		_, _ = w.q.Drain(context.Background(), w.st)
	}
	w.st.Options = options
	fresh, err := w.q.Add(spawnqueue.Spec{Name: "w1", WorkItem: itemFor("w1")})
	if err != nil {
		t.Fatal(err)
	}
	w.busy.Store(true)
	res, err := Wait(context.Background(), e.deps, "w1", w.opts(80*time.Millisecond))
	if err != nil || res.Outcome != OutcomeTimeout || res.Queue != fresh.ID {
		t.Fatalf("%+v err %v, want a timeout on %s", res, err, fresh.ID)
	}
}

func TestWait_CancelThenQueueAgainEndsTheWaitOnTheRequestItFollowed(t *testing.T) {
	e := newEnv(t)
	w := e.queued("w1")
	w.busy.Store(true)
	o, again := w.opts(2*time.Second), false
	o.Tick = func(ctx context.Context) { // between the wait's first look and its second
		if !again {
			again = true
			_, _, _ = w.q.Cancel(ctx, "w1", w.st)
			_, _ = w.q.Add(spawnqueue.Spec{Name: "w1", WorkItem: itemFor("w1")})
		}
	}
	res, err := Wait(context.Background(), e.deps, "w1", o)
	if err != nil || res.Outcome != OutcomeNotStarted || !strings.Contains(res.Detail, "cancelled") {
		t.Fatalf("%+v err %v", res, err)
	}
}

func TestWait_CancelWhileAnOlderWorkerOfThatNameIsOpenIsNotThatWorker(t *testing.T) {
	e := newEnv(t)
	old := e.spawn("w1")
	if _, err := AdmitBoot(e.deps, old.Run); err != nil {
		t.Fatal(err)
	}
	w := e.queued("w1")
	w.busy.Store(true)
	time.AfterFunc(40*time.Millisecond, func() { _, _, _ = w.q.Cancel(context.Background(), "w1", w.st) })
	res, err := Wait(context.Background(), e.deps, "w1", w.opts(2*time.Second))
	if err != nil || res.Outcome != OutcomeNotStarted || res.Run != "" {
		t.Fatalf("%+v err %v", res, err)
	}
}

func TestWait_QueuedStartThatNeverHasRoomTimesOutWithinTheOneTimeout(t *testing.T) {
	e := newEnv(t)
	w := e.queued("w1")
	w.busy.Store(true)
	began := time.Now()
	res, err := Wait(context.Background(), e.deps, "w1", w.opts(80*time.Millisecond))
	if err != nil || res.Outcome != OutcomeTimeout || res.Queue == "" || res.Run != "" || res.ExitCode() != TimeoutExit {
		t.Fatalf("%+v err %v", res, err)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestWait_QueuedStartThatStopsEndsTheWaitWithItsReason(t *testing.T) {
	e := newEnv(t)
	w := e.queued("w1")
	w.st.Options = func(spawnqueue.Request) (SpawnOptions, error) { return SpawnOptions{}, errors.New("no such profile") }
	res, err := Wait(context.Background(), e.deps, "w1", w.opts(5*time.Second))
	if err != nil || res.Outcome != OutcomeNotStarted || res.ExitCode() != NotStartedExit {
		t.Fatalf("%+v err %v", res, err)
	}
	if !strings.Contains(res.Detail, "no such profile") || res.Queue == "" {
		t.Fatalf("detail %q queue %q", res.Detail, res.Queue)
	}
}

// An older worker of the same name that booted and ended is not the start
// this wait follows.
func TestWait_CancelledQueuedStartEndsTheWaitAndIsNotAnOlderWorker(t *testing.T) {
	e := newEnv(t)
	old := e.spawn("w1")
	if _, err := AdmitBoot(e.deps, old.Run); err != nil {
		t.Fatal(err)
	}
	e.closeRun(old.Run)
	w := e.queued("w1")
	w.busy.Store(true)
	time.AfterFunc(40*time.Millisecond, func() { _, _, _ = w.q.Cancel(context.Background(), "w1", w.st) })
	res, err := Wait(context.Background(), e.deps, "w1", w.opts(5*time.Second))
	if err != nil || res.Outcome != OutcomeNotStarted || res.Run != "" || !strings.Contains(res.Detail, "cancelled") {
		t.Fatalf("%+v err %v", res, err)
	}
}

func TestWatch_QueuedNamePrintsQueuedThenTheWorker(t *testing.T) {
	watchAs(t, "sess-caller")
	e := newEnv(t)
	w := e.queued("w1")
	w.busy.Store(true)
	log, done := &lineLog{}, make(chan WaitResult, 1)
	go func() {
		res, _ := Watch(context.Background(), e.deps, "w1", w.opts(5*time.Second), log.add)
		done <- res
	}()
	log.waitLine(t, "name=w1 state=queued")
	w.busy.Store(false)
	log.waitLine(t, "run=dlg-")
	e.closeRun(e.openRun("w1"))
	if res := <-done; res.Run == "" || res.Outcome != OutcomeStopped {
		t.Fatalf("%+v lines %q", res, log.snapshot())
	}
}

func TestWatch_QueuedStartThatStopsPrintsItsReasonAndExitsLikeWait(t *testing.T) {
	watchAs(t, "sess-caller")
	e := newEnv(t)
	w := e.queued("w1")
	w.st.Options = func(spawnqueue.Request) (SpawnOptions, error) { return SpawnOptions{}, errors.New("no such profile") }
	log := &lineLog{}
	res, err := Watch(context.Background(), e.deps, "w1", w.opts(5*time.Second), log.add)
	if err != nil || res.ExitCode() != NotStartedExit {
		t.Fatalf("%+v err %v", res, err)
	}
	log.waitLine(t, "name=w1 state=not_started")
	log.waitLine(t, "no such profile")
}

func TestWatchAll_KeepsWatchingWhileAStartIsQueued(t *testing.T) {
	watchAs(t, "sess-caller")
	e := newEnv(t)
	w := e.queued("w1")
	w.busy.Store(true)
	log, done := &lineLog{}, make(chan WaitResult, 1)
	go func() {
		res, _ := WatchAll(context.Background(), e.deps, w.opts(5*time.Second), log.add)
		done <- res
	}()
	log.waitLine(t, "name=w1 state=queued")
	w.busy.Store(false)
	log.waitLine(t, "run=dlg-")
	e.closeRun(e.openRun("w1"))
	if res := <-done; res.Outcome != OutcomeStopped {
		t.Fatalf("%+v lines %q", res, log.snapshot())
	}
}

// The tick is slow: it runs at the start of a wait and then once per period,
// not on every poll.
func TestWait_TicksOnItsPeriodWhileItRuns(t *testing.T) {
	e := newEnv(t)
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	w := &queued{e: e, q: spawnqueue.New(e.deps.Store.Root()), st: e.starter()}
	o := w.opts(170 * time.Millisecond)
	o.TickEvery = 50 * time.Millisecond
	if res, err := Wait(context.Background(), e.deps, "w1", o); err != nil || res.Outcome != OutcomeTimeout {
		t.Fatalf("%+v err %v", res, err)
	}
	if n := w.ticks.Load(); n < 3 || n > 5 {
		t.Fatalf("ticks %d in 170ms at 50ms", n)
	}
}

// Another command can start the worker and remove the request between two
// looks of a wait that never saw a run id. That is a start, not a cancel.
func TestWait_AStartItNeverSawIsFollowedNotReportedAsCancelled(t *testing.T) {
	e := newEnv(t)
	w := e.queued("w1")
	o, once := w.opts(5*time.Second), false
	o.Tick = func(ctx context.Context) { // between the wait's first look and its second
		if once {
			return
		}
		once = true
		events, _ := w.q.Drain(ctx, w.st)
		if _, err := AdmitBoot(e.deps, events[0].Run); err != nil {
			t.Error(err)
		}
		_, _ = w.q.Drain(ctx, w.st) // the worker booted: the request is removed
		e.closeRun(events[0].Run)
	}
	res, err := Wait(context.Background(), e.deps, "w1", o)
	if err != nil || res.Outcome != OutcomeStopped || res.Run == "" {
		t.Fatalf("%+v err %v", res, err)
	}
}

// A request stays in the queue as started until the next drain. Watch counts
// it only until its run is claimed: a worker that booted and ended is over.
func TestWatchAll_EndsOnceTheQueuedWorkerBootedAndEnded(t *testing.T) {
	watchAs(t, "sess-caller")
	e := newEnv(t)
	w := e.queued("w1")
	o, once := w.opts(3*time.Second), false
	o.Tick = func(ctx context.Context) {
		if once {
			return
		}
		once = true
		events, _ := w.q.Drain(ctx, w.st)
		_, _ = AdmitBoot(e.deps, events[0].Run)
		e.closeRun(events[0].Run)
	}
	res, err := WatchAll(context.Background(), e.deps, o, func(string) {})
	if err != nil || res.Outcome != OutcomeStopped {
		t.Fatalf("%+v err %v", res, err)
	}
}
