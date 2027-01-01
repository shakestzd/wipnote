package spawnqueue

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// fakeStarter is a Starter in memory: runs it started, runs it closed, and the
// state of each run as a test sets it.
type fakeStarter struct {
	refusal  string
	startErr error
	kind     Kind
	crash    bool // Start panics, as a process that dies in the middle of a start
	onStart  func()
	onGuard  func() // runs in Refusal
	onRunID  func() // runs in NewRunID, directly before a start
	closeErr error
	runs     map[string]RunState
	started  []string
	closed   []string
	n        int
}

func newFakeStarter() *fakeStarter { return &fakeStarter{runs: map[string]RunState{}} }

func (f *fakeStarter) Refusal() string {
	if f.onGuard != nil {
		f.onGuard()
	}
	return f.refusal
}
func (f *fakeStarter) NewRunID() string {
	if f.onRunID != nil {
		f.onRunID()
	}
	f.n++
	return "run-" + string(rune('a'+f.n-1))
}
func (f *fakeStarter) RunState(run string) (RunState, error) { return f.runs[run], nil }
func (f *fakeStarter) CloseUnbooted(_ context.Context, run string) (bool, error) {
	if f.closeErr != nil {
		return false, f.closeErr
	}
	if f.runs[run] == RunBooted {
		return true, nil
	}
	f.closed = append(f.closed, run)
	return false, nil
}
func (f *fakeStarter) Start(_ context.Context, r Request) error {
	if f.onStart != nil {
		f.onStart()
	}
	if f.startErr != nil {
		return f.startErr
	}
	f.runs[r.RunID] = RunUnbooted
	f.started = append(f.started, r.RunID)
	if f.crash {
		panic("killed")
	}
	return nil
}
func (f *fakeStarter) Classify(error) Kind { return f.kind }

func newQueue(t *testing.T) *Queue {
	t.Helper()
	return New(t.TempDir())
}

func add(t *testing.T, q *Queue, name string) Request {
	t.Helper()
	r, err := q.Add(Spec{Name: name, WorkItem: "item-1", Brief: "do it"})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func drain(t *testing.T, q *Queue, s Starter) []Event {
	t.Helper()
	ev, err := q.Drain(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func only(t *testing.T, q *Queue) Entry {
	t.Helper()
	es, err := q.List()
	if err != nil || len(es) != 1 {
		t.Fatalf("entries %+v err %v", es, err)
	}
	return es[0]
}

func TestDrain_NothingQueuedTouchesNothing(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	if ev := drain(t, q, s); len(ev) != 0 || s.n != 0 {
		t.Fatalf("events %v, ids %d", ev, s.n)
	}
	if files, _ := os.ReadDir(q.Dir()); len(files) != 0 {
		t.Fatalf("an empty drain wrote %v", files)
	}
}

func TestDrain_StartsOnceAndKeepsRequestUntilBooted(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	if ev := drain(t, q, s); len(ev) != 1 || ev[0].Outcome != OutcomeStarted {
		t.Fatalf("events %+v", ev)
	}
	drain(t, q, s) // typed, not booted yet, inside the grace: left alone
	if e := only(t, q); len(s.started) != 1 || e.State != StateStarted || e.RunID != s.started[0] {
		t.Fatalf("started %v, entry %+v", s.started, e.Request)
	}
	s.runs[s.started[0]] = RunBooted
	drain(t, q, s)
	if es, _ := q.List(); len(es) != 0 || len(s.started) != 1 || len(s.closed) != 0 {
		t.Fatalf("entries %v started %v closed %v", es, s.started, s.closed)
	}
}

func TestDrain_RefusalWaitsAndIsNoAttempt(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	s.refusal = "load 3 per core exceeds 2"
	ev := drain(t, q, s)
	e := only(t, q)
	if len(s.started) != 0 || e.Attempts != 0 || e.State != StateWaiting || e.Reason != s.refusal || ev[0].Outcome != OutcomeWaiting {
		t.Fatalf("started %v entry %+v events %+v", s.started, e.Request, ev)
	}
}

func TestDrain_WaitErrorIsNoAttemptAndEndErrorStops(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	s.startErr, s.kind = errors.New("at cap"), Wait
	drain(t, q, s)
	if e := only(t, q); e.Attempts != 0 || e.State != StateWaiting || e.RunID != "" {
		t.Fatalf("after a wait error %+v", e.Request)
	}
	s.startErr, s.kind = errors.New("item-1 is held by worker w0"), End
	drain(t, q, s)
	drain(t, q, s)
	if e := only(t, q); e.State != StateStopped || !strings.Contains(e.Reason, "held by worker w0") || s.n != 2 {
		t.Fatalf("after an end error %+v, ids %d", e.Request, s.n)
	}
}

func TestDrain_StopsAfterMaxAttemptsAndStaysVisible(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	s.startErr, s.kind = errors.New("no such model"), Fail
	if ev := drain(t, q, s); ev[0].Outcome != OutcomeFailed || ev[0].Attempts != 1 {
		t.Fatalf("first failure %+v", ev)
	}
	for range MaxAttempts + 1 {
		drain(t, q, s)
	}
	if e := only(t, q); e.State != StateStopped || e.Attempts != MaxAttempts || !strings.Contains(e.Reason, "no such model") || s.n != MaxAttempts {
		t.Fatalf("entry %+v, ids %d", e.Request, s.n)
	}
}

func TestDrain_RunIDIsSavedFirstAndUnbootedRunIsClosedThenRetried(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	s.crash = true
	func() {
		defer func() { _ = recover() }()
		_, _ = q.Drain(context.Background(), s)
	}()
	e := only(t, q)
	if e.RunID != "run-a" || e.State != StateWaiting {
		t.Fatalf("the run id was not saved before the start: %+v", e.Request)
	}
	s.crash = false
	drain(t, q, s)
	if got := strings.Join(s.closed, ","); got != "run-a" || strings.Join(s.started, ",") != "run-a,run-b" {
		t.Fatalf("closed %q started %v", got, s.started)
	}
	if e := only(t, q); e.RunID != "run-b" || e.Attempts != 1 {
		t.Fatalf("entry %+v", e.Request)
	}
}

func TestDrain_LateBootOfAKilledStartCounts(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	s.crash = true
	func() {
		defer func() { _ = recover() }()
		_, _ = q.Drain(context.Background(), s)
	}()
	s.crash, s.runs["run-a"] = false, RunBooted // the typed line ran after all
	drain(t, q, s)
	if es, _ := q.List(); len(es) != 0 || len(s.started) != 1 || len(s.closed) != 0 {
		t.Fatalf("entries %v started %v closed %v", es, s.started, s.closed)
	}
}

func TestDrain_TypedButNeverBootedIsRetriedAfterTheGrace(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	now := time.Now()
	q.Now = func() time.Time { return now }
	drain(t, q, s)
	now = now.Add(BootGrace + time.Second)
	drain(t, q, s)
	if strings.Join(s.closed, ",") != "run-a" || len(s.started) != 2 || only(t, q).Attempts != 1 {
		t.Fatalf("closed %v started %v entry %+v", s.closed, s.started, only(t, q).Request)
	}
}

func TestDrain_UnknownVersionIsLeftUntouched(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	future := `{"version":99,"id":"qs-future","shape":{"of":"tomorrow"}}`
	if err := os.WriteFile(q.Path(), []byte(future+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	add(t, q, "w1")
	drain(t, q, s)
	data, _ := os.ReadFile(q.Path())
	if !strings.Contains(string(data), future+"\n") || len(s.started) != 1 {
		t.Fatalf("file %q started %v", data, s.started)
	}
	es, _ := q.List()
	if len(es) != 2 || !es[0].Unknown || es[0].ID != "qs-future" || es[0].Version != 99 {
		t.Fatalf("entries %+v", es)
	}
	if _, _, err := q.Cancel(context.Background(), "qs-future", s); err == nil {
		t.Fatal("cancelled a request of an unknown version")
	}
}

func TestDrain_LockThatCannotBeTakenDoesNothing(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	before, _ := os.ReadFile(q.Path())
	lock := q.Path() + ".lock"
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil { // a folder cannot be opened as the lock file
		t.Fatal(err)
	}
	if _, err := q.Drain(context.Background(), s); err == nil {
		t.Fatal("drain ran without the lock")
	}
	if _, err := q.Add(Spec{Name: "w2", WorkItem: "item-2"}); err == nil {
		t.Fatal("add ran without the lock")
	}
	after, _ := os.ReadFile(q.Path())
	if string(after) != string(before) || s.n != 0 {
		t.Fatalf("changed without the lock: %q, ids %d", after, s.n)
	}
}

func TestCancel_RemovesAWaitingRequestByIDOrName(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	r := add(t, q, "w1")
	add(t, q, "w2")
	s.refusal = "busy"
	if _, started, err := q.Cancel(context.Background(), r.ID, s); err != nil || started {
		t.Fatalf("cancel by id: started %v err %v", started, err)
	}
	if _, _, err := q.Cancel(context.Background(), "w2", s); err != nil {
		t.Fatal(err)
	}
	if _, _, err := q.Cancel(context.Background(), "w2", s); !errors.Is(err, ErrNoRequest) {
		t.Fatalf("second cancel: %v", err)
	}
	s.refusal = ""
	if drain(t, q, s); len(s.started) != 0 {
		t.Fatalf("a cancelled request started: %v", s.started)
	}
}

func TestCancel_ClosesAnUnbootedRunAndReportsABootedOne(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	add(t, q, "w2")
	drain(t, q, s)
	if _, started, err := q.Cancel(context.Background(), "w1", s); err != nil || started || strings.Join(s.closed, ",") != s.started[0] {
		t.Fatalf("w1: started %v err %v closed %v", started, err, s.closed)
	}
	drain(t, q, s)
	s.runs[s.started[1]] = RunBooted
	if r, started, err := q.Cancel(context.Background(), "w2", s); err != nil || !started || r.RunID != s.started[1] {
		t.Fatalf("w2: %+v started %v err %v", r, started, err)
	}
}

func TestAdd_RefusesASecondRequestForTheSameName(t *testing.T) {
	q := newQueue(t)
	add(t, q, "w1")
	if _, err := q.Add(Spec{Name: "w1", WorkItem: "item-9"}); !errors.Is(err, ErrQueued) {
		t.Fatalf("err %v", err)
	}
}

// lockHolderEnv names the queue folder whose lock the child process holds.
const lockHolderEnv = "WIPNOTE_SPAWNQUEUE_TEST_HOLD"

// TestLockHolderChild is a child process that holds the queue lock until it
// is killed, as a process in the middle of a start does.
func TestLockHolderChild(t *testing.T) {
	dir := os.Getenv(lockHolderEnv)
	if dir == "" {
		t.Skip("runs only as a child of the try-drain test")
	}
	if _, err := filelock.GuardStrict(New(dir).Path()); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "held"), nil, 0o600)
	time.Sleep(time.Minute)
}

func holdInAnotherProcess(t *testing.T, q *Queue) (kill func()) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHolderChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), lockHolderEnv+"="+q.Dir())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	kill = func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
	t.Cleanup(kill)
	for range 500 {
		if _, err := os.Stat(filepath.Join(q.Dir(), "held")); err == nil {
			return kill
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the child never took the lock")
	return nil
}

// A drain that only follows a verb must not make that verb wait: the process
// that holds the lock is draining already.
func TestTryDrain_SkipsWhileAnotherProcessHoldsTheLock(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	kill := holdInAnotherProcess(t, q)
	ev, busy, err := q.TryDrain(context.Background(), s)
	if err != nil || !busy || len(ev) != 0 || len(s.started) != 0 {
		t.Fatalf("busy=%v events=%v started=%v err=%v", busy, ev, s.started, err)
	}
	kill()
	if ev, busy, err := q.TryDrain(context.Background(), s); err != nil || busy || len(ev) != 1 || len(s.started) != 1 {
		t.Fatalf("a free lock: busy=%v events=%v err=%v", busy, ev, err)
	}
}

// A start that its caller cut short (a wait's timeout, Ctrl-C) says nothing
// about the start.
func TestDrain_StartCutShortByItsCallerIsNoAttempt(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	ctx, cancel := context.WithCancel(context.Background())
	s.onStart, s.startErr = cancel, errors.New("herdr: signal: killed")
	ev, err := q.Drain(ctx, s)
	if err != nil || len(ev) != 1 || ev[0].Outcome != OutcomeWaiting {
		t.Fatalf("events %+v err %v", ev, err)
	}
	if r := only(t, q); r.Attempts != 0 || r.State != StateWaiting {
		t.Fatalf("request %+v", r)
	}
}

// After its caller's deadline a drain starts nothing.
func TestDrain_AfterItsCallersDeadlineStartsNothing(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ev, err := q.Drain(ctx, s)
	if err != nil || len(ev) != 0 || len(s.started) != 0 || only(t, q).RunID != "" {
		t.Fatalf("events %+v started %v err %v", ev, s.started, err)
	}
}

// The load guard counts launchers, and a typed start has none until it boots:
// a drain starts one worker and waits for its boot before the next.
func TestDrain_StartsOneWorkerAndWaitsForItsBootBeforeTheNext(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	add(t, q, "w1")
	add(t, q, "w2")
	drain(t, q, s)
	drain(t, q, s)
	if len(s.started) != 1 {
		t.Fatalf("started %v before the first worker booted", s.started)
	}
	s.runs[s.started[0]] = RunBooted
	if ev := drain(t, q, s); len(s.started) != 2 || len(ev) != 2 || ev[0].Outcome != OutcomeBooted || ev[1].Name != "w2" {
		t.Fatalf("started %v events %+v", s.started, ev)
	}
}

// stop makes the request of name stop, as three failed starts do.
func stop(t *testing.T, q *Queue, s *fakeStarter) {
	t.Helper()
	s.startErr = errors.New("boom")
	for range MaxAttempts {
		drain(t, q, s)
	}
	s.startErr = nil
}

// A name resolves to its active request before a stopped one, and an exact id
// before any name.
func TestResolve_ActiveRequestBeforeAStoppedOneAndAnIDBeforeAName(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	old := add(t, q, "w1")
	stop(t, q, s)
	fresh := add(t, q, "w1")
	if r, ok, err := q.Find("w1"); err != nil || !ok || r.ID != fresh.ID {
		t.Fatalf("name resolved to %+v, want %s", r, fresh.ID)
	}
	if r, ok, _ := q.Get(old.ID); !ok || r.State != StateStopped {
		t.Fatalf("by id %+v", r)
	}
	if r, _, err := q.Cancel(context.Background(), "w1", s); err != nil || r.ID != fresh.ID {
		t.Fatalf("cancel by name removed %+v err %v", r, err)
	}
	if r, _, err := q.Cancel(context.Background(), old.ID, s); err != nil || r.ID != old.ID {
		t.Fatalf("cancel by id removed %+v err %v", r, err)
	}
}

// A name is matched as it is displayed: an unnamed start by its work item.
func TestCancel_MatchesTheNameAsItIsDisplayed(t *testing.T) {
	q, s := newQueue(t), newFakeStarter()
	if _, err := q.Add(Spec{WorkItem: "item-9"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := q.Cancel(context.Background(), "item-9", s); err != nil || q.Pending() {
		t.Fatalf("err %v pending %v", err, q.Pending())
	}
}

// One record too large to read would block every other one: it is refused
// when it is added, and the reader has no size at which it gives up.
func TestAdd_RefusesARequestTooLargeAndTheReaderHasNoLimit(t *testing.T) {
	q := newQueue(t)
	add(t, q, "w1")
	if _, err := q.Add(Spec{Name: "w2", WorkItem: "item-2", Brief: strings.Repeat("x", MaxRequestBytes)}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a large request: %v", err)
	}
	big := `{"version":99,"id":"qs-big","pad":"` + strings.Repeat("x", 17<<20) + `"}` + "\n"
	f, err := os.OpenFile(q.Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(big)
	_ = f.Close()
	es, err := q.List()
	if err != nil || len(es) != 2 || !es[1].Unknown || es[0].Spec.Name != "w1" {
		t.Fatalf("%d entries err %v", len(es), err)
	}
}

func TestFind_ReturnsTheRequestOfAName(t *testing.T) {
	q := newQueue(t)
	want := add(t, q, "w1")
	if r, ok, err := q.Find("w1"); err != nil || !ok || r.ID != want.ID {
		t.Fatalf("%+v %v %v", r, ok, err)
	}
	if _, ok, _ := q.Find("w2"); ok {
		t.Fatal("found a request nobody saved")
	}
}
