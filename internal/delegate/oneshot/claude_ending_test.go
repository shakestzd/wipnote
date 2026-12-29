package oneshot

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// A one-shot run decides its own end. Another command that sees its worker
// gone meanwhile closes nothing, so the result, the ledger row and the run
// folder agree.

// endingRun is a run whose waits for an exit last an hour: a second look at
// an absent pane fails the test and ends the run instead.
func endingRun(t *testing.T, stub stubClaude) (*workerRun, context.Context) {
	t.Helper()
	w := newWorkerRun(t, stub, "claude", "-p", "say the answer")
	w.o.Worker.ExitWait, w.o.Worker.StartTimeout, w.o.Worker.IdleGrace = time.Hour, time.Hour, time.Hour
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	absent := 0
	w.f.onAbsent = func() {
		if absent++; absent > 1 {
			t.Error("the run kept looking at an absent pane")
			cancel()
		}
	}
	return w, ctx
}

// listOnce is another process's delegate list, run once: its deps hold nothing.
func (w *workerRun) listOnce(t *testing.T, ran *int) func() {
	return func() {
		if *ran++; *ran > 1 {
			return
		}
		d := session.Deps{Store: w.p.store, Ledger: w.p.ledger, Herdr: w.f, ProcStart: w.f.procStart}
		if _, err := session.List(context.Background(), d, false); err != nil {
			t.Error(err)
		}
	}
}

func (w *workerRun) wantEnd(t *testing.T, res Result, reason string, exit int, folder string) {
	t.Helper()
	r := w.p.row(res.RunID)
	if res.Exit != exit || res.EndReason != delegationledger.EndExit || r.IsOpen() || r.EndReason != reason {
		t.Errorf("result %+v row %+v, want %s and exit %d", res, r, reason, exit)
	}
	if reason == delegationledger.EndExit && (r.Exit == nil || *r.Exit != exit) {
		t.Errorf("row exit %v, want %d", r.Exit, exit)
	}
	if got := strings.TrimSpace(w.p.file(res.RunID, runstore.FileExit)); got != folder {
		t.Errorf("run folder exit %q, want %s", got, folder)
	}
	rf, err := w.p.store.Run(res.RunID)
	must(t, err)
	if left, _ := filepath.Glob(filepath.Join(rf.Dir(), "ending-*")); len(left) != 0 {
		t.Errorf("files left behind: %v", left)
	}
}

func (w *workerRun) runUntil(t *testing.T, ctx context.Context) Result {
	t.Helper()
	res, err := Run(ctx, w.o)
	must(t, err)
	return res
}

func TestClaudeRun_ListDuringItsEndKeepsTheResult(t *testing.T) {
	for name, at := range map[string]func(f *workerHerdr, other func()){
		"after the exit":  func(f *workerHerdr, other func()) { f.onExit = other },
		"after the close": func(f *workerHerdr, other func()) { f.onClose = other },
	} {
		t.Run(name, func(t *testing.T) {
			w, ctx := endingRun(t, stubClaude{})
			ran := 0
			at(w.f, w.listOnce(t, &ran))
			res := w.runUntil(t, ctx)
			w.wantEnd(t, res, delegationledger.EndExit, 0, "0")
			if got := w.p.file(res.RunID, runstore.FileLastMD); got != "the answer\n" || ran == 0 {
				t.Errorf("last.md %q, list ran %d times", got, ran)
			}
		})
	}
}

// leaveBeforeLook makes the worker act once its stub is idle: just before the
// run's next look at the pane, which comes after its look at the mailbox.
func leaveBeforeLook(w *workerRun, leave func(p *wpane)) {
	var idle, left atomic.Bool
	go func() { <-w.f.played; idle.Store(true) }()
	w.f.onLook = func(p *wpane) {
		if idle.Load() && left.CompareAndSwap(false, true) {
			leave(p)
		}
	}
}

// answerAndLeave: the worker writes its answer and exits by itself.
func (w *workerRun) answerAndLeave(t *testing.T, p *wpane, gone bool) {
	t.Helper()
	rf, err := w.p.store.Run(p.run)
	must(t, err)
	info, err := session.ReadInfo(rf)
	must(t, err)
	mb, err := w.p.store.Mailbox(info.Name)
	must(t, err)
	must(t, mb.WriteResult(info.Task, runstore.Message{Body: "the answer"}))
	w.f.mu.Lock()
	defer w.f.mu.Unlock()
	p.running, p.gone = false, gone
}

// The run is its runner's from the spawn on: a worker that is done before the
// caller's callbacks return is not lost to a list.
func TestClaudeRun_HeldBeforeItsCallbacks(t *testing.T) {
	for name, at := range map[string]func(o *Options, f func()){
		"OnRun":         func(o *Options, f func()) { o.OnRun = func(*runstore.RunFolder) { f() } },
		"OnWorkerStart": func(o *Options, f func()) { o.OnWorkerStart = f },
	} {
		t.Run(name, func(t *testing.T) {
			w, ctx := endingRun(t, stubClaude{noAnswer: true, noStop: true})
			ran := 0
			at(&w.o, func() {
				<-w.f.played
				w.f.mu.Lock()
				var p *wpane
				for _, one := range w.f.panes {
					p = one
				}
				w.f.mu.Unlock()
				w.answerAndLeave(t, p, true)
				w.listOnce(t, &ran)()
			})
			w.wantEnd(t, w.runUntil(t, ctx), delegationledger.EndExit, 0, "0")
			if ran != 1 {
				t.Errorf("list ran %d times", ran)
			}
		})
	}
}

// The worker writes its answer and exits by itself, between the run's look at
// the mailbox and its look at the pane, and a list comes first.
func TestClaudeRun_AnswerThenExitKeepsTheResult(t *testing.T) {
	for name, gone := range map[string]bool{"at a bare shell": false, "with its pane": true} {
		for _, listed := range []bool{true, false} {
			sub := name
			if listed {
				sub += ", listed first"
			}
			t.Run(sub, func(t *testing.T) {
				w, ctx := endingRun(t, stubClaude{noAnswer: true, noStop: true})
				ran := 0
				list := w.listOnce(t, &ran)
				leaveBeforeLook(w, func(p *wpane) {
					w.answerAndLeave(t, p, gone)
					if listed {
						list()
					}
				})
				res := w.runUntil(t, ctx)
				w.wantEnd(t, res, delegationledger.EndExit, 0, "0")
				if got := w.p.file(res.RunID, runstore.FileLastMD); got != "the answer\n" {
					t.Errorf("last.md %q", got)
				}
			})
		}
	}
}

// Other side: a worker that is gone without an answer is lost, and the run
// itself says so.
func TestClaudeRun_LostWorkerClosesAsGone(t *testing.T) {
	w, ctx := endingRun(t, stubClaude{noAnswer: true, noStop: true})
	leaveBeforeLook(w, func(p *wpane) {
		w.f.mu.Lock()
		p.running, p.gone = false, true
		w.f.mu.Unlock()
	})
	w.wantEnd(t, w.runUntil(t, ctx), delegationledger.EndGone, 1, "1")
}

// A cancelled run ends as stopped also when only its signal ended the worker.
func TestClaudeRun_CancelledBySignalIsStopped(t *testing.T) {
	w := newWorkerRun(t, stubClaude{noAnswer: true, noStop: true, ignoreExit: true}, "claude", "-p", "say the answer")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	leaveBeforeLook(w, func(*wpane) { cancel() })
	res := w.runUntil(t, ctx)
	if r := w.p.row(res.RunID); res.EndReason != delegationledger.EndStop || r.EndReason != delegationledger.EndStop || len(w.f.signalled()) == 0 {
		t.Fatalf("result %+v row %+v signals %v", res, r, w.f.signalled())
	}
}

// A worker that ignores /exit is ended by the run's signal: between its two
// stops the run is still its own.
func TestClaudeRun_ListAfterItsSignalKeepsTheResult(t *testing.T) {
	w := newWorkerRun(t, stubClaude{ignoreExit: true}, "claude", "-p", "say the answer")
	ran := 0
	list := w.listOnce(t, &ran)
	w.o.Worker.Signal = func(pid int) error { defer list(); return w.f.signal(pid) }
	w.wantEnd(t, w.runUntil(t, t.Context()), delegationledger.EndExit, 0, "0")
	if ran == 0 {
		t.Error("the run sent no signal")
	}
}
