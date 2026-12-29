package session

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// While a process ends a run, no other command closes it as lost. The hooks of
// the fake herdr run the other command at the two moments a stop leaves open:
// the worker has exited and the stop has not looked yet, and the pane is
// closed and the row is not.

var stopMoments = map[string]func(f *fakeHerdr, other func()){
	"after the exit":  func(f *fakeHerdr, other func()) { f.onEnter = func() { f.onEnter = nil; other() } },
	"after the close": func(f *fakeHerdr, other func()) { f.onClose = func() { f.onClose = nil; other() } },
}

// answeredWorker is w1 with its task answered, ready to exit on a stop.
func answeredWorker(t *testing.T, e *env) Spawned {
	t.Helper()
	s := idleWorker(t, e)
	e.writeResult("w1", e.task("w1"), "the answer")
	return s
}

// idleWorker is w1 at the end of its turn with no answer.
func idleWorker(t *testing.T, e *env) Spawned {
	t.Helper()
	e.herdr.exitOnEnter = true
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	e.event(s.Run, "sid-1", runstore.KindStop)
	return s
}

func folderExit(t *testing.T, e *env, run string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(e.runFolder(run).Dir(), runstore.FileExit))
	return strings.TrimSpace(string(b))
}

// wantEnd checks the ledger row, the run folder and that no file of an ended
// stop is left there.
func wantEnd(t *testing.T, e *env, run, reason, exit string) {
	t.Helper()
	if r := e.row(run); r.IsOpen() || r.EndReason != reason {
		t.Errorf("row %+v, want closed as %s", r, reason)
	}
	if got := folderExit(t, e, run); got != exit {
		t.Errorf("run folder exit %q, want %s", got, exit)
	}
	if left, _ := filepath.Glob(filepath.Join(e.runFolder(run).Dir(), "ending-*")); len(left) != 0 {
		t.Errorf("files left behind: %v", left)
	}
}

// atEachMoment stops w1 with exit 0 while other runs at each moment.
func atEachMoment(t *testing.T, worker func(*testing.T, *env) Spawned, other func(t *testing.T, e *env, s Spawned)) {
	for name, at := range stopMoments {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			s := worker(t, e)
			ran := false
			at(e.herdr, func() {
				ran = true
				other(t, e, s)
				if !e.row(s.Run).IsOpen() {
					t.Error("the other command closed the run")
				}
			})
			exit, o := 0, fastStop()
			o.Exit = &exit
			res, err := Stop(context.Background(), e.deps, "w1", o)
			if err != nil || !ran || !res.PaneClosed || res.Why != "" || res.Ended != delegationledger.EndExit {
				t.Errorf("ran %v, stop %+v, %v", ran, res, err)
			}
			wantEnd(t, e, s.Run, delegationledger.EndExit, "0")
			if r := e.row(s.Run); r.Exit == nil || *r.Exit != 0 {
				t.Errorf("row exit %v, want 0", r.Exit)
			}
		})
	}
}

func TestList_DuringStopLeavesTheRun(t *testing.T) {
	atEachMoment(t, answeredWorker, func(t *testing.T, e *env, _ Spawned) {
		rows, err := List(context.Background(), e.deps, false)
		if err != nil || len(rows) != 1 || rows[0].State != StateDone || !rows[0].Open {
			t.Errorf("list %+v %v, want one open row, done", rows, err)
		}
	})
}

func TestList_DuringStopOfAnUnansweredTask(t *testing.T) {
	atEachMoment(t, idleWorker, func(t *testing.T, e *env, _ Spawned) {
		rows, err := List(context.Background(), e.deps, false)
		if err != nil || len(rows) != 1 || rows[0].State != StateGone || !rows[0].Open {
			t.Errorf("list %+v %v, want one open row, gone", rows, err)
		}
	})
}

func TestWait_DuringStopIsDoneWhenAnswered(t *testing.T) {
	atEachMoment(t, answeredWorker, func(t *testing.T, e *env, _ Spawned) {
		if res := e.wait("w1", time.Minute); res.Outcome != OutcomeDone {
			t.Errorf("wait %+v, want done", res)
		}
	})
}

// With no answer a wait has nothing to report yet; it looks again and reports
// how the run really ended.
func TestWait_DuringStopReportsTheRealEnd(t *testing.T) {
	atEachMoment(t, idleWorker, func(t *testing.T, e *env, s Spawned) {
		if res, settled := waitOnce(context.Background(), e.deps, s.Run, "w1"); settled {
			t.Errorf("wait settled on %+v while the run is being ended", res)
		}
		t.Cleanup(func() {
			if res := e.wait("w1", time.Minute); res.Outcome != OutcomeStopped || res.Detail != "end_reason=exit" {
				t.Errorf("wait after the stop: %+v", res)
			}
		})
	})
}

func TestSpawn_DuringStopIsRefused(t *testing.T) {
	for name, set := range map[string]struct {
		o    func(*env) SpawnOptions
		want error
	}{
		"same name":                       {func(e *env) SpawnOptions { return e.opts("w1") }, ErrLiveName},
		"same item":                       {func(e *env) SpawnOptions { o := e.opts("w9"); o.WorkItem = itemFor("w1"); return o }, ErrLiveWorker},
		"another item, which only sweeps": {func(e *env) SpawnOptions { return e.opts("w9") }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			atEachMoment(t, answeredWorker, func(t *testing.T, e *env, _ Spawned) {
				if _, err := Spawn(context.Background(), e.deps, set.o(e)); !errors.Is(err, set.want) {
					t.Errorf("spawn: %v, want %v", err, set.want)
				}
			})
		})
	}
}

// The pane of a run that is being ended may hold a bare shell: a task typed
// there would run as a command.
func TestSend_DuringStopIsRefused(t *testing.T) {
	atEachMoment(t, answeredWorker, func(t *testing.T, e *env, _ Spawned) {
		if _, err := Send(context.Background(), e.deps, "w1", "more"); !errors.Is(err, ErrNotAccepting) {
			t.Errorf("send: %v, want a refusal", err)
		}
	})
}

// A stop whose pane goes away ends the run at once with its own reason. The
// wait is an hour: a second look at an absent pane fails the test instead.
func TestStop_PaneGoneEndsAtOnce(t *testing.T) {
	zero := 0
	for name, c := range map[string]struct {
		exit   *int
		bare   bool // the pane goes after the stop saw the bare shell
		reason string
	}{
		"while it waits":               {nil, false, delegationledger.EndStop},
		"while it waits, with an exit": {&zero, false, delegationledger.EndExit},
		"before it closes the pane":    {nil, true, delegationledger.EndStop},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			s := answeredWorker(t, e)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			exited, absent := false, 0
			e.herdr.onEnter = func() { exited = true; e.herdr.pane(PaneOf(s)).gone = !c.bare }
			e.herdr.onProcs = func(_ herdr.PaneID, gone bool) {
				if exited {
					e.herdr.pane(PaneOf(s)).gone = true
				}
				if gone {
					if absent++; absent > 1 {
						cancel()
					}
				}
			}
			res, err := Stop(ctx, e.deps, "w1", StopOptions{ExitWait: time.Hour, Poll: time.Millisecond, Exit: c.exit})
			if err != nil || !res.PaneClosed || res.Why != "" || res.Ended != c.reason || absent > 1 {
				t.Errorf("stop %+v %v after %d looks at the absent pane", res, err, absent)
			}
			wantEnd(t, e, s.Run, c.reason, "0")
		})
	}
}

// Any other failed look says nothing about the pane.
func TestStop_FailedLookIsNotAnAbsentPane(t *testing.T) {
	e := newEnv(t)
	s := answeredWorker(t, e)
	e.herdr.onEnter = func() { e.herdr.procsErr = errors.New("socket refused") }
	if res := stop(t, e, "w1"); res.PaneClosed || !strings.Contains(res.Why, "did not exit") || !e.row(s.Run).IsOpen() {
		t.Fatalf("stop %+v row %+v", res, e.row(s.Run))
	}
}

// A second stop that finds the worker already ended by the first one leaves
// the end to it.
func TestStop_TwoAtOnce(t *testing.T) {
	for name, at := range stopMoments {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			s := answeredWorker(t, e)
			looked, second := make(chan struct{}, 64), make(chan StopResult, 1)
			at(e.herdr, func() {
				e.herdr.onGet = func() {
					select {
					case looked <- struct{}{}:
					default:
					}
				}
				go func() {
					res, err := Stop(context.Background(), e.deps, "w1", StopOptions{ExitWait: time.Minute, Poll: time.Millisecond})
					if err != nil {
						t.Error(err)
					}
					second <- res
				}()
				<-looked // it has found the open row
			})
			exit, o := 0, fastStop()
			o.Exit = &exit
			first, err := Stop(context.Background(), e.deps, "w1", o)
			if err != nil || !first.PaneClosed || first.Why != "" {
				t.Errorf("first %+v %v", first, err)
			}
			if res := <-second; !res.PaneClosed || res.Why != "" || res.Ended != delegationledger.EndExit {
				t.Errorf("second %+v", res)
			}
			wantEnd(t, e, s.Run, delegationledger.EndExit, "0")
		})
	}
}

// endedBehind closes the row as another process would, just before the caller
// closes it as lost.
func endedBehind(t *testing.T, e *env, run string) {
	t.Helper()
	real := lockNames
	t.Cleanup(func() { lockNames = real })
	lockNames = func(s *runstore.Store) func() {
		_, _ = e.deps.Ledger.CloseIfOpen(run, delegationledger.CloseInfo{Ended: time.Now().UTC(), Reason: delegationledger.EndStop})
		return real(s)
	}
}

// A stop can finish between a look that saw the worker gone and the close.
func TestLostTooLate_ReportsTheRealEnd(t *testing.T) {
	e := newEnv(t)
	s := idleWorker(t, e)
	e.herdr.pane(PaneOf(s)).gone = true
	endedBehind(t, e, s.Run)
	rows, err := List(context.Background(), e.deps, false)
	if err != nil || len(rows) != 1 || rows[0].State != StateEnded || rows[0].Detail != delegationledger.EndStop || rows[0].Open {
		t.Errorf("list %+v %v, want ended by stop", rows, err)
	}
	e2 := newEnv(t)
	s2 := idleWorker(t, e2)
	e2.herdr.pane(PaneOf(s2)).gone = true
	endedBehind(t, e2, s2.Run)
	if res := e2.wait("w1", time.Minute); res.Outcome != OutcomeStopped || res.Detail != "end_reason=stop" {
		t.Errorf("wait %+v, want stopped", res)
	}
}

// A stop that was killed leaves its file. Its pid may be free or belong to
// another process now; neither holds the run.
func TestLost_DeadOwnerBlocksNothing(t *testing.T) {
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{
		"exited": strconv.Itoa(gone.Process.Pid) + "@1", "pid reused": strconv.Itoa(os.Getpid()) + "@1", "unreadable": "x",
	} {
		for verb, look := range map[string]func(e *env){
			"list":  func(e *env) { _, _ = List(context.Background(), e.deps, false) },
			"wait":  func(e *env) { e.wait("w1", time.Minute) },
			"spawn": func(e *env) { _, _ = Spawn(context.Background(), e.deps, e.opts("w1")) },
			"sweep": func(e *env) { _, _ = Spawn(context.Background(), e.deps, e.opts("w9")) },
			"stop":  func(e *env) { stop(e.t, e, "w1") },
		} {
			t.Run(name+", "+verb, func(t *testing.T) {
				e := newEnv(t)
				s := answeredWorker(t, e)
				file := filepath.Join(e.runFolder(s.Run).Dir(), "ending-"+id+"-1")
				if err := os.WriteFile(file, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				e.herdr.pane(PaneOf(s)).fg = nil
				look(e)
				if r := e.row(s.Run); r.IsOpen() || r.EndReason != delegationledger.EndGone || folderExit(t, e, s.Run) != "1" {
					t.Errorf("row %+v, folder exit %q, want lost", r, folderExit(t, e, s.Run))
				}
			})
		}
	}
}
