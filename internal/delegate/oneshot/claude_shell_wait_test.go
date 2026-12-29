package oneshot

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// A run whose worker waits on its own background shell.

// drivenWatch runs the watch loop over a worker whose stub has written all
// its events, with a clock and a pause the test controls. onPause stands for
// each pause, n counting from 1: it may write events and returns how far the
// clock moves. No wait can time out (its poll is an hour), so one look comes
// before each pause, however slow the machine is.
func drivenWatch(t *testing.T, stub stubClaude, onPause func(n int, wk *worker) time.Duration) (verdict, int) {
	t.Helper()
	w := newWorkerRun(t, stub, "claude", "-p", "say the answer")
	clock, pauses := time.Unix(1000, 0), 0
	w.o.Worker.IdleGrace = 3 * time.Second
	w.o.Worker.now = func() time.Time { return clock }
	plan, why := planClaude([]string{"claude", "-p", "say the answer"})
	if why != "" {
		t.Fatal(why)
	}
	wk, err := spawnWorker(t.Context(), w.o, plan)
	must(t, err)
	<-w.f.played
	wk.o.Poll = time.Hour
	wk.w.pause = func(_ context.Context, d time.Duration) {
		if pauses++; d != time.Hour || pauses > 20 {
			t.Fatalf("pause %d of %s, want one poll and an end", pauses, d)
		}
		clock = clock.Add(onPause(pauses, wk))
	}
	// A watch that never pauses would look for ever: end it. A pass needs no
	// time at all, so the bound decides nothing else.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first := w.f.lookCount()
	v := wk.watch(ctx)
	if looks := w.f.lookCount() - first; looks != pauses+1 {
		t.Errorf("%d looks with %d pauses, want one look before each and a last one", looks, pauses)
	}
	return v, pauses
}

func writeAnswer(t *testing.T, wk *worker) {
	t.Helper()
	mb, err := wk.o.Store.Mailbox(wk.info.Name)
	must(t, err)
	must(t, mb.WriteResult(wk.info.Task, runstore.Message{Body: "the answer"}))
}

// A Stop pass can read the shell's end just before Claude starts the turn
// that end wakes. The worker looks idle with no result then. A new turn
// inside the grace cancels the failure, and the next idle time counts anew.
func TestClaudeWatch_GraceCoversTheGapBeforeTheWokenTurn(t *testing.T) {
	stub := stubClaude{bgShell: true, stopReadsEnd: true, noWake: true}
	v, pauses := drivenWatch(t, stub, func(n int, wk *worker) time.Duration {
		if wk.idle.since.IsZero() {
			t.Errorf("pause %d: the watch did not see the idle worker", n)
		}
		f := wk.deps.Herdr.(*workerHerdr)
		switch n {
		case 2: // 2s idle: a woken turn that ends with no result either
			f.event(wk.sp.Run, runstore.KindPrompt, "")
			f.event(wk.sp.Run, runstore.KindStop, "")
		case 4: // 6s since the first idle look, 2s since the second turn's
			writeAnswer(t, wk)
		}
		return 2 * time.Second
	})
	if v.exit != 0 || v.answer != "the answer" || pauses != 4 {
		t.Fatalf("verdict %+v after %d pauses, want the answer after 4", v, pauses)
	}
	// No turn follows: idle for the whole grace, seen three times.
	v, pauses = drivenWatch(t, stub, func(int, *worker) time.Duration { return 1500 * time.Millisecond })
	if v.exit != 1 || v.reason != ReasonNoResult || pauses != 2 {
		t.Fatalf("verdict %+v after %d pauses, want no_result after 2", v, pauses)
	}
}

// No turn follows the shell's end: the result is missing, and the run fails.
func TestClaudeRun_ShellEndedWithNoResultFails(t *testing.T) {
	w := newWorkerRun(t, stubClaude{bgShell: true, stopReadsEnd: true, noWake: true}, "claude", "-p", "say the answer")
	w.o.Worker.StartTimeout = 10 * time.Second
	if res := w.run(t); res.Exit != 1 || !strings.Contains(w.p.stdout.String(), "no_result") {
		t.Fatalf("exit %d %s", res.Exit, w.p.stdout.String())
	}
}

// A wait on an idle worker returns at once, so the watch must pause between
// looks: a shell can run for an hour. drivenWatch counts one look a pause.
func TestClaudeWatch_IdleShellIsPolledNotSpun(t *testing.T) {
	v, pauses := drivenWatch(t, stubClaude{bgShell: true, noWake: true}, func(n int, wk *worker) time.Duration {
		if !wk.idle.since.IsZero() {
			t.Errorf("pause %d: a running shell counts as idle", n)
		}
		if n == 5 {
			writeAnswer(t, wk)
		}
		return time.Hour
	})
	if v.exit != 0 || pauses != 5 {
		t.Fatalf("verdict %+v after %d pauses, want done after 5", v, pauses)
	}
}

func TestIdleGrace(t *testing.T) {
	const grace = 3 * time.Second
	idle := session.WaitResult{Outcome: session.OutcomeIdleNoResult}
	shell := session.WaitResult{Outcome: session.OutcomeIdleShell}
	at := func(s float64) time.Time { return time.Unix(1000, 0).Add(time.Duration(s * float64(time.Second))) }
	ended := func(prompts int) eventView { return eventView{ended: true, prompts: prompts} }
	var g idleGrace
	steps := []struct {
		name string
		res  session.WaitResult
		ev   eventView
		at   float64
		want bool
	}{
		{"first seen", idle, ended(1), 0, false},
		{"inside", idle, ended(1), 2.9, false},
		{"a new turn began", idle, eventView{running: true, prompts: 2}, 2.95, false},
		{"that turn ended", idle, ended(2), 4, false},
		{"counts from there", idle, ended(2), 6.9, false},
		{"a look cut short", session.WaitResult{Outcome: session.OutcomeTimeout}, ended(2), 6.95, false},
		{"over", idle, ended(2), 7, true},
		{"a turn no look saw", idle, ended(3), 8, false},
		{"a shell runs", shell, ended(3), 12, false},
		{"idle again", idle, ended(3), 13, false},
		{"over again", idle, ended(3), 16, true},
	}
	for _, s := range steps {
		if got := g.over(s.res, s.ev, at(s.at), grace); got != s.want {
			t.Errorf("%s at %vs: %v, want %v", s.name, s.at, got, s.want)
		}
	}
	if d := (&WorkerOptions{}).idleGrace(); d != grace {
		t.Errorf("default grace %s, want %s", d, grace)
	}
}
