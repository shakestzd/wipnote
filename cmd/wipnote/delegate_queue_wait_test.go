package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/filelock"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// queuedW1 saves a start for w1 that the load guard refuses.
func queuedW1(t *testing.T) *spawnqueue.Queue {
	t.Helper()
	_, item, q := queueProject(t)
	if _, err := execDelegate(t, "spawn", "w1", "--harness", "claude", "--work-item", item, "--queue"); err != nil {
		t.Fatal(err)
	}
	return q
}

func tickEvery(t *testing.T, d time.Duration) {
	t.Helper()
	old := queueTickEvery
	t.Cleanup(func() { queueTickEvery = old })
	queueTickEvery = d
}

// bootAndStop is a worker that boots as its run and is stopped at once.
func bootAndStop(t *testing.T, dir string) func(spawnqueue.Request) {
	return func(r spawnqueue.Request) {
		ledger := delegationledger.NewStore(filepath.Join(dir, ".wipnote"))
		store, _ := runstore.New(dir)
		_, err := ledger.Open(delegationledger.Record{ID: r.RunID, Mode: delegationledger.ModeInteractive,
			Harness: "claude", Name: r.Spec.Name, WorkItem: r.Spec.WorkItem})
		rf, _ := store.CreateRun(r.RunID)
		if err == nil {
			err = session.WriteInfo(rf, session.Info{Run: r.RunID, Name: r.Spec.Name, Harness: "claude", Cwd: dir})
		}
		if err == nil {
			_, err = session.AdmitBoot(session.Deps{Store: store, Ledger: ledger}, r.RunID)
		}
		if err == nil {
			err = ledger.Close(r.RunID, delegationledger.CloseInfo{Ended: time.Now().UTC(), Reason: delegationledger.EndStop})
		}
		if err != nil {
			t.Error(err)
		}
	}
}

// The load falls while delegate wait runs: no verb ends, the tick starts the
// worker, and the wait follows it to its end in the same call.
func TestSpawnQueue_WaitFollowsAQueuedNameIntoItsWorker(t *testing.T) {
	dir, item, _ := queueProject(t)
	if _, err := execDelegate(t, "spawn", "w1", "--harness", "claude", "--work-item", item, "--queue"); err != nil {
		t.Fatal(err)
	}
	rec, code := useRecordingStarter(t), captureWaitExit(t)
	rec.boot = bootAndStop(t, dir)
	tickEvery(t, 30*time.Millisecond)
	var free atomic.Bool // the load falls while the wait runs
	readMachineLoad = func() (session.MachineLoad, error) {
		if free.Load() {
			return session.MachineLoad{FreeSwapMiB: -1}, nil
		}
		return session.MachineLoad{PerCore: 99, FreeSwapMiB: -1}, nil
	}
	time.AfterFunc(80*time.Millisecond, func() { free.Store(true) })
	out, err := execDelegate(t, "wait", "w1", "--timeout", "10s")
	if err != nil || len(rec.started) != 1 {
		t.Fatalf("started %d: %q err %v", len(rec.started), out, err)
	}
	if *code != -1 || !strings.Contains(out, `"outcome": "stopped"`) || !strings.Contains(out, rec.started[0].RunID) {
		t.Fatalf("exit %d: %q", *code, out)
	}
}

// After its timeout a wait starts nothing: the room is for a process that
// still runs.
func TestSpawnQueue_WaitStartsNothingAfterItsDeadline(t *testing.T) {
	queuedW1(t)
	rec, code := useRecordingStarter(t), captureWaitExit(t)
	calls := 0 // the wait's first tick reads the load once; the next read is after the deadline
	readMachineLoad = func() (session.MachineLoad, error) {
		if calls++; calls == 1 {
			return session.MachineLoad{PerCore: 99, FreeSwapMiB: -1}, nil
		}
		return session.MachineLoad{FreeSwapMiB: -1}, nil
	}
	if _, err := execDelegate(t, "wait", "w1", "--timeout", "100ms"); err != nil {
		t.Fatal(err)
	}
	if *code != session.TimeoutExit || len(rec.started) != 0 {
		t.Fatalf("exit %d, started %d after the deadline", *code, len(rec.started))
	}
}

func TestSpawnQueue_WaitOnACancelledStartExitsNotStarted(t *testing.T) {
	queuedW1(t)
	code := captureWaitExit(t)
	time.AfterFunc(60*time.Millisecond, func() { _, _ = execDelegate(t, "queue", "cancel", "w1") })
	out, err := execDelegate(t, "wait", "w1", "--timeout", "5s")
	if err != nil || *code != session.NotStartedExit || !strings.Contains(out, "cancelled") {
		t.Fatalf("exit %d: %q err %v", *code, out, err)
	}
}

func TestSpawnQueue_WatchPrintsAQueuedNameAndExitsLikeWait(t *testing.T) {
	queuedW1(t)
	code := captureWaitExit(t)
	time.AfterFunc(60*time.Millisecond, func() { _, _ = execDelegate(t, "queue", "cancel", "w1") })
	out, err := execDelegate(t, "watch", "w1", "--timeout", "5s")
	if err != nil || *code != session.NotStartedExit || !strings.Contains(out, "name=w1 state=queued") || !strings.Contains(out, "state=not_started") {
		t.Fatalf("exit %d: %q err %v", *code, out, err)
	}
}

// A drain that fails on every tick warns once and never ends the wait.
func TestSpawnQueue_WaitWarnsOnceForTheSameDrainErrorAndKeepsWaiting(t *testing.T) {
	queuedW1(t)
	code := captureWaitExit(t)
	tickEvery(t, 10*time.Millisecond)
	old := newQueueStarter
	t.Cleanup(func() { newQueueStarter = old })
	newQueueStarter = func(io.Writer, string) (spawnqueue.Starter, error) { return nil, errors.New("no starter today") }
	out, err := execDelegate(t, "wait", "w1", "--timeout", "150ms")
	if err != nil || *code != session.TimeoutExit || strings.Count(out, "no starter today") != 1 {
		t.Fatalf("exit %d: %q err %v", *code, out, err)
	}
}

// queueHolderEnv names the queue folder whose lock the child process holds.
// TestMain clears every WIPNOTE_ variable, so its name has another prefix.
const queueHolderEnv = "QUEUE_LOCK_TEST_HOLD"

// TestQueueLockHolderChild is a child process that holds the queue lock until
// it is killed, as a process in the middle of a start does.
func TestQueueLockHolderChild(t *testing.T) {
	dir := os.Getenv(queueHolderEnv)
	if dir == "" {
		t.Skip("runs only as a child of the held-lock test")
	}
	if _, err := filelock.GuardStrict(spawnqueue.New(dir).Path()); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "held"), nil, 0o600)
	time.Sleep(time.Minute)
}

// Another process is in the middle of a start: a verb that only drains
// afterwards does not wait for it, and says nothing.
func TestSpawnQueue_AVerbDoesNotWaitForAnotherProcessThatDrains(t *testing.T) {
	q := queuedW1(t)
	rec := useRecordingStarter(t)
	fakeLoadNow(session.MachineLoad{FreeSwapMiB: -1})
	holder := exec.Command(os.Args[0], "-test.run=^TestQueueLockHolderChild$", "-test.count=1")
	holder.Env = append(os.Environ(), queueHolderEnv+"="+q.Dir())
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _ = holder.Wait() })
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(q.Dir(), "held")); err == nil {
			break
		}
		if i > 1000 {
			t.Fatal("the child never took the lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	done := make(chan string, 1)
	go func() {
		out, _ := execDelegate(t, "list")
		done <- out
	}()
	select {
	case out := <-done:
		if strings.Contains(out, "warning") || len(rec.started) != 0 {
			t.Fatalf("started %d: %q", len(rec.started), out)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("delegate list waited for the queue lock")
	}
}

// --- Work that changed while the start waited ---

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// queuedInRepo queues w1 in a project that is a git repository with one commit.
func queuedInRepo(t *testing.T, flags ...string) (dir, item string, spec spawnqueue.Spec) {
	t.Helper()
	dir, item, q := queueProject(t)
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
	args := append([]string{"spawn", "w1", "--harness", "claude", "--work-item", item, "--queue"}, flags...)
	if _, err := execDelegate(t, args...); err != nil {
		t.Fatal(err)
	}
	es, _ := q.List()
	return dir, item, es[0].Spec
}

func TestQueuedSpawnOptions_StopWhenTheItemClosedOrTheBranchMoved(t *testing.T) {
	dir, item, spec := queuedInRepo(t)
	wd := filepath.Join(dir, ".wipnote")
	if _, err := queuedSpawnOptions(wd, spec); err != nil {
		t.Fatalf("nothing changed: %v", err)
	}
	git(t, dir, "checkout", "-q", "-b", "other")
	if _, err := queuedSpawnOptions(wd, spec); !errors.Is(err, session.ErrQueuedChanged) || !strings.Contains(err.Error(), `"main"`) || !strings.Contains(err.Error(), `"other"`) {
		t.Fatalf("branch moved: %v", err)
	}
	git(t, dir, "checkout", "-q", "main")
	done := `<html><body><article id="` + item + `" data-type="feature" data-status="done"><header><h1>T</h1></header></article></body></html>`
	path := filepath.Join(wd, "features", item+".html")
	if err := os.WriteFile(path, []byte(done), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := queuedSpawnOptions(wd, spec); !errors.Is(err, session.ErrQueuedChanged) || !strings.Contains(err.Error(), "done") {
		t.Fatalf("item done: %v", err)
	}
	_ = os.Remove(path)
	if _, err := queuedSpawnOptions(wd, spec); !errors.Is(err, session.ErrQueuedChanged) {
		t.Fatalf("item gone: %v", err)
	}
}

// A --worktree start is cut from the commit its base named when it was
// queued, not from where that name points when there is room.
func TestSpawnQueue_SavesTheBaseCommitOfAWorktreeStart(t *testing.T) {
	dir, _, spec := queuedInRepo(t, "--worktree")
	if want := git(t, dir, "rev-parse", "HEAD"); spec.Base != want || spec.Branch != "main" {
		t.Fatalf("base %q branch %q, want %s on main", spec.Base, spec.Branch, want)
	}
}

// fakeLoadNow changes the load a test already faked with fakeLoad, which
// restores the real reader when the test ends.
func fakeLoadNow(m session.MachineLoad) {
	readMachineLoad = func() (session.MachineLoad, error) { return m, nil }
}
