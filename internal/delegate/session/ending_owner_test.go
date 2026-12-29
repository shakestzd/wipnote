package session

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/procid"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

const holdDirEnv, holdRunEnv = "WIPNOTE_TEST_HOLD_DIR", "WIPNOTE_TEST_HOLD_RUN"

// otherProcess starts a real second process that ends run, and returns once it
// holds the end. kill ends it the hard way, so it removes nothing.
func otherProcess(t *testing.T, e *env, run string) (kill func()) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("no process table reader")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHoldEnd_Child$")
	cmd.Env = append(os.Environ(), holdDirEnv+"="+e.dir, holdRunEnv+"="+run)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	kill = func() { _ = cmd.Process.Kill(); _, _ = io.Copy(io.Discard, out); _ = cmd.Wait(); _ = in.Close() }
	t.Cleanup(kill)
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatalf("the second process said %q, %v", line, err)
	}
	return kill
}

// TestHoldEnd_Child is the second process of otherProcess.
func TestHoldEnd_Child(t *testing.T) {
	run := os.Getenv(holdRunEnv)
	if run == "" {
		t.Skip("only runs as another test's second process")
	}
	store, err := runstore.New(os.Getenv(holdDirEnv))
	if err != nil {
		t.Fatal(err)
	}
	_, release := HoldEnd(Deps{Store: store}, run)
	defer release()
	os.Stdout.WriteString("held\n")
	_, _ = io.Copy(io.Discard, os.Stdin) // until killed
}

func openAndPlaced(t *testing.T, e *env, s Spawned) bool {
	t.Helper()
	return e.row(s.Run).IsOpen() && hasPane(workerPanes(t, e), PaneOf(s)) && !hasCall(e.herdr.Calls(), "close "+s.Pane)
}

// The run waits for the process that ends it, and only while that one lives.
func TestLost_WaitsForTheLivingOwnerOnly(t *testing.T) {
	e := newEnv(t)
	s := answeredWorker(t, e)
	e.claim("sid-1")
	kill := otherProcess(t, e, s.Run)
	e.herdr.pane(PaneOf(s)).fg = nil
	rows, err := List(context.Background(), e.deps, false)
	if err != nil || len(rows) != 1 || rows[0].State != StateDone || !openAndPlaced(t, e, s) {
		t.Fatalf("list %+v %v; open and placed %v", rows, err, openAndPlaced(t, e, s))
	}
	if _, err := Spawn(context.Background(), e.deps, e.opts("w1")); !errors.Is(err, ErrLiveName) || !openAndPlaced(t, e, s) {
		t.Fatalf("spawn while the owner lives: %v", err)
	}
	kill()
	if rows, err = List(context.Background(), e.deps, false); err != nil || len(rows) != 1 || rows[0].State != StateGone || rows[0].Open {
		t.Fatalf("list after the owner was killed: %+v %v", rows, err)
	}
	if r := e.row(s.Run); r.EndReason != delegationledger.EndGone || folderExit(t, e, s.Run) != "1" || e.openEpisodes("sid-1") != 0 {
		t.Fatalf("row %+v, want lost with its claim expired", r)
	}
}

// An owner that lives on without closing the run does not hold a wait for
// ever: the wait reports the worker gone and still leaves the run alone.
func TestWait_OwnerThatLivesOnDoesNotHang(t *testing.T) {
	e := newEnv(t)
	s := idleWorker(t, e)
	_, release := HoldEnd(e.deps, s.Run)
	defer release()
	real := endingSettle
	t.Cleanup(func() { endingSettle = real })
	endingSettle = 20 * time.Millisecond
	e.herdr.pane(PaneOf(s)).fg = nil
	if res := e.wait("w1", time.Hour); res.Outcome != OutcomeGone || res.Detail == "" || !openAndPlaced(t, e, s) {
		t.Fatalf("wait %+v, row %+v", res, e.row(s.Run))
	}
}

// The owner itself sees the loss, and closes the run when nothing was answered.
func TestWait_OwnerSeesTheLoss(t *testing.T) {
	e := newEnv(t)
	s := idleWorker(t, e)
	d, release := HoldEnd(e.deps, s.Run)
	defer release()
	e.herdr.pane(PaneOf(s)).fg = nil
	res, err := Wait(context.Background(), d, "w1", WaitOptions{Timeout: time.Hour, Poll: time.Millisecond})
	if r := e.row(s.Run); err != nil || res.Outcome != OutcomeGone || r.EndReason != delegationledger.EndGone {
		t.Fatalf("wait %+v %v, row %+v", res, err, r)
	}
}

// A person's stop always works: past a stuck owner it ends the run itself, and
// as a stop, for the owner still lives.
func TestStop_PastAStuckOwner(t *testing.T) {
	for name, gone := range map[string]bool{"bare shell": false, "pane gone": true} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			s := answeredWorker(t, e)
			_, release := HoldEnd(e.deps, s.Run)
			e.herdr.pane(PaneOf(s)).fg, e.herdr.pane(PaneOf(s)).gone = nil, gone
			if res := stop(t, e, "w1"); !res.PaneClosed || res.Why != "" || res.Ended != delegationledger.EndStop {
				t.Errorf("stop %+v", res)
			}
			release()
			wantEnd(t, e, s.Run, delegationledger.EndStop, "0")
		})
	}
}

// endWith0 closes run as its owner does: the row, the folder, then its file.
func endWith0(e *env, run string, release func()) {
	zero := 0
	_, _ = e.deps.Ledger.CloseIfOpen(run, delegationledger.CloseInfo{Ended: time.Now().UTC(), Exit: &zero, Reason: delegationledger.EndExit})
	_ = e.runFolder(run).Finish(0, time.Now())
	release()
}

// Two stops saw the live worker. The one that finds the pane closed by the
// other leaves the close of the run to it, and holds no end while it waits.
func TestStop_OtherClosedThePaneFirst(t *testing.T) {
	e := newEnv(t)
	s := answeredWorker(t, e)
	_, release := HoldEnd(e.deps, s.Run)
	e.herdr.onEnter = func() { e.herdr.pane(PaneOf(s)).gone = true }
	holders := func() int {
		files, _ := filepath.Glob(filepath.Join(e.runFolder(s.Run).Dir(), "ending-*"))
		return len(files)
	}
	done := make(chan struct{})
	e.herdr.beforeProcs = func() {
		e.herdr.beforeProcs = nil
		go func() {
			defer close(done)
			for _, want := range []int{2, 1} { // this stop holds its end, then lets it go
				for holders() != want {
					time.Sleep(time.Millisecond)
				}
			}
			endWith0(e, s.Run, release)
		}()
	}
	res, err := Stop(context.Background(), e.deps, "w1", StopOptions{ExitWait: time.Minute, Poll: time.Millisecond})
	<-done
	if err != nil || !res.PaneClosed || res.Why != "" || res.Ended != delegationledger.EndExit {
		t.Errorf("stop %+v %v", res, err)
	}
	wantEnd(t, e, s.Run, delegationledger.EndExit, "0")
}

// The pane can go away between any two looks of a stop.
func TestStop_PaneGoesBetweenItsLooks(t *testing.T) {
	t.Run("the owner ended the run", func(t *testing.T) {
		e := newEnv(t)
		s := answeredWorker(t, e)
		_, release := HoldEnd(e.deps, s.Run)
		e.herdr.onProcs = func(herdr.PaneID, bool) { // the first look saw the worker alive
			e.herdr.onProcs = nil
			e.herdr.pane(PaneOf(s)).gone = true
			endWith0(e, s.Run, release)
		}
		if res := stop(t, e, "w1"); !res.PaneClosed || res.Why != "" || res.Ended != delegationledger.EndExit {
			t.Errorf("stop %+v", res)
		}
		wantEnd(t, e, s.Run, delegationledger.EndExit, "0")
	})
	t.Run("before it reads the processes", func(t *testing.T) {
		e := newEnv(t)
		s := answeredWorker(t, e)
		looks := 0
		e.herdr.beforeProcs = func() {
			if looks++; looks == 2 {
				e.herdr.pane(PaneOf(s)).gone = true
			}
		}
		if res := stop(t, e, "w1"); !res.PaneClosed || res.Why != "" || hasCall(e.herdr.Calls(), "send-") {
			t.Errorf("stop %+v", res)
		}
		wantEnd(t, e, s.Run, delegationledger.EndStop, "0")
	})
}

// A stop that finds the run ended by its owner while the pane is still there
// says so and closes nothing.
func TestStop_OwnerLeftThePaneOpen(t *testing.T) {
	e := newEnv(t)
	s := answeredWorker(t, e)
	_, release := HoldEnd(e.deps, s.Run)
	e.herdr.pane(PaneOf(s)).fg = nil
	looks := 0
	e.herdr.onProcs = func(herdr.PaneID, bool) {
		if looks++; looks == 1 {
			_, _ = e.deps.Ledger.CloseIfOpen(s.Run, delegationledger.CloseInfo{Ended: time.Now().UTC(), Reason: delegationledger.EndExit})
		}
	}
	defer release()
	if res := stop(t, e, "w1"); res.PaneClosed || res.Ended != delegationledger.EndExit || res.Why == "" || hasCall(e.herdr.Calls(), "close "+s.Pane) {
		t.Fatalf("stop %+v", res)
	}
}

// A verdict stands also when the pane id went to another terminal.
func TestStop_ReusedPaneKeepsTheVerdict(t *testing.T) {
	e := newEnv(t)
	s := answeredWorker(t, e)
	e.herdr.pane(PaneOf(s)).terminal = "term-someone-else"
	zero, o := 0, fastStop()
	o.Exit = &zero
	res, err := Stop(context.Background(), e.deps, "w1", o)
	if err != nil || res.PaneClosed || res.Why == "" || hasPane(workerPanes(t, e), PaneOf(s)) || hasCall(e.herdr.Calls(), "close ") {
		t.Fatalf("stop %+v %v", res, err)
	}
	wantEnd(t, e, s.Run, delegationledger.EndExit, "0")
}

func TestEndAs_ClaimsOfAHarnessWithoutSessionEnd(t *testing.T) {
	info := Info{Harness: HarnessAntigravity}
	ending := endAs(Observation{Exited: true, Ending: true}, info, StopOptions{}, false, true)
	lost := endAs(Observation{Exited: true}, info, StopOptions{}, false, true)
	if ending.reason != delegationledger.EndStop || ending.claims != claimledger.OutcomeAbandoned ||
		lost.reason != delegationledger.EndGone || lost.claims != claimledger.OutcomeExpired {
		t.Fatalf("ending %+v, lost %+v", ending, lost)
	}
}

// The marker's name can be taken. Whatever is there is not opened, and the
// process goes on without a file of its own.
func TestHoldEnd_NeverOpensWhatIsThere(t *testing.T) {
	self, ok := procid.Self()
	if !ok {
		t.Skip("no process table reader")
	}
	for name, link := range map[string]bool{"a file": false, "a symlink": true} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			s := answeredWorker(t, e)
			marker := filepath.Join(e.runFolder(s.Run).Dir(), fmt.Sprintf("ending-%s-%d", self, endingCount.Load()+1))
			holds := marker
			if link {
				holds = filepath.Join(e.dir, "someone-elses")
				if err := os.Symlink(holds, marker); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(holds, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			d, release := HoldEnd(e.deps, s.Run)
			release()
			if got, _ := os.ReadFile(holds); string(got) != "keep" {
				t.Errorf("the file there now holds %q", got)
			}
			if _, err := os.Lstat(marker); err != nil || !d.ends(s.Run) {
				t.Errorf("marker %v, ends the run %v", err, d.ends(s.Run))
			}
		})
	}
}

// Without an exit command no SessionEnd is certain, so the stop closes the
// worker's claims itself. A stop that typed it leaves them to the SessionEnd.
func TestStop_ClosesTheClaimsWhenItTypedNoExit(t *testing.T) {
	secondLook := func(e *env, change func()) {
		looks := 0
		e.herdr.beforeProcs = func() {
			if looks++; looks == 2 {
				change()
			}
		}
	}
	for name, c := range map[string]struct {
		before func(t *testing.T, e *env, s Spawned)
		open   int
	}{
		"the pane goes first": {func(_ *testing.T, e *env, s Spawned) {
			secondLook(e, func() { e.herdr.pane(PaneOf(s)).gone = true })
		}, 0},
		"the harness goes first": {func(_ *testing.T, e *env, s Spawned) {
			secondLook(e, func() { e.herdr.pane(PaneOf(s)).fg = nil })
		}, 0},
		"the pane is gone and its owner is stuck": {func(t *testing.T, e *env, s Spawned) {
			_, release := HoldEnd(e.deps, s.Run)
			t.Cleanup(release)
			e.herdr.pane(PaneOf(s)).gone = true
		}, 0},
		"it typed the exit": {func(*testing.T, *env, Spawned) {}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			s := answeredWorker(t, e)
			e.claim("sid-1")
			e.claim("sess-caller")
			c.before(t, e, s)
			res := stop(t, e, "w1")
			if typed := hasCall(e.herdr.Calls(), "send-text"); typed != (c.open == 1) || res.Ended != delegationledger.EndStop {
				t.Errorf("typed %v, stop %+v", typed, res)
			}
			if got := e.openEpisodes("sid-1"); got != c.open || e.openEpisodes("sess-caller") != 1 {
				t.Errorf("worker's open claims %d, want %d; caller's %d, want 1", got, c.open, e.openEpisodes("sess-caller"))
			}
		})
	}
}

// The wait for another process ends at the stop's exit wait, however long the
// poll is. The context only ends a test that would sleep for the whole hour.
func TestStop_WaitForAnOwnerKeepsItsBound(t *testing.T) {
	e := newEnv(t)
	s := answeredWorker(t, e)
	_, release := HoldEnd(e.deps, s.Run)
	defer release()
	e.herdr.pane(PaneOf(s)).gone = true
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := Stop(ctx, e.deps, "w1", StopOptions{ExitWait: 20 * time.Millisecond, Poll: time.Hour})
	if err != nil || ctx.Err() != nil || res.Ended != delegationledger.EndStop {
		t.Fatalf("stop %+v %v, slept past its wait: %v", res, err, ctx.Err())
	}
}
