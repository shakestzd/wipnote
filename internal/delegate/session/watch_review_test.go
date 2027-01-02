package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/sessionmove"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestReviewNoticeAfterPrint(t *testing.T) {
	e := newEnv(t)
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	e.writeResult("w1", e.task("w1"), "done")
	switchWorker(t, e, "sess-caller", "fresh")
	func() {
		defer func() {
			if recover() == nil {
				t.Error("printer did not run")
			}
		}()
		_, _ = WatchAll(context.Background(), e.deps, WaitOptions{Timeout: time.Second}, func(string) { panic("printer stopped") })
	}()
	if countWatch(t, e, "fresh", false) != 1 {
		t.Fatal("lost unprinted result")
	}
}

func switchWorker(t *testing.T, e *env, from, to string) {
	t.Helper()
	m := sessionmove.Move{ID: from + "-switch", From: from, To: to, At: time.Now()}
	if err := sessionmove.Save(e.deps.Ledger.Dir(), m); err != nil {
		t.Fatal(err)
	}
	if err := e.deps.Ledger.SwitchCaller(m); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_THREAD_ID", to)
	t.Setenv("WIPNOTE_SESSION_ID", to)
}

func TestRouteCanChangeDuringPrint(t *testing.T) {
	e := newEnv(t)
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	e.writeResult("w1", e.task("w1"), "done")
	switchWorker(t, e, "sess-caller", "fresh")
	done := make(chan error, 1)
	_, err := WatchAll(context.Background(), e.deps, WaitOptions{Timeout: time.Second}, func(line string) {
		if !strings.Contains(line, "state=done") {
			return
		}
		go func() {
			done <- sessionmove.Save(e.deps.Ledger.Dir(), sessionmove.Move{From: "fresh", To: "third", ID: "third", At: time.Now()})
		}()
		select {
		case err := <-done:
			if !strings.Contains(line, "task="+e.task("w1")) {
				t.Errorf("missing stable task id: %s", line)
			}
			done <- err
		case <-time.After(time.Second):
			t.Error("printer held route lock")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("route writer stalled")
	}
}

func TestReviewClosedFollowup(t *testing.T) {
	e := newEnv(t)
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	e.writeResult("w1", e.task("w1"), "first")
	switchWorker(t, e, "sess-caller", "fresh")
	if countWatch(t, e, "fresh", false) != 1 {
		t.Fatal("missing first task")
	}
	e.event(s.Run, "sid-1", runstore.KindStop)
	e.send("w1", "next")
	e.startTurn(s, "sid-1")
	m := sessionmove.Move{ID: "second", From: "fresh", To: "third", At: time.Now()}
	if err := sessionmove.Save(e.deps.Ledger.Dir(), m); err != nil {
		t.Fatal(err)
	}
	e.writeResult("w1", e.task("w1"), "second")
	e.closeRun(s.Run)
	if err := e.deps.Ledger.SwitchCaller(m); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_THREAD_ID", "third")
	t.Setenv("WIPNOTE_SESSION_ID", "third")
	n := 0
	for range 2 {
		_, err := WatchAll(context.Background(), e.deps, WaitOptions{Timeout: time.Second}, func(line string) {
			if strings.Contains(line, "name=w1 state=done") {
				n++
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if n != 1 {
		t.Fatalf("got %d follow-up notices", n)
	}
}

func TestReceiptBeforeSwitch(t *testing.T) {
	e := newEnv(t)
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	e.writeResult("w1", e.task("w1"), "done")
	if n := countWatch(t, e, "sess-caller", false); n != 1 {
		t.Fatal(n)
	}
	switchWorker(t, e, "sess-caller", "fresh")
	if n := countWatch(t, e, "fresh", false); n != 0 {
		t.Fatal("replayed acknowledged task", n)
	}
}

func TestStableTaskOnRetryAfterOutput(t *testing.T) {
	e := newEnv(t)
	watchAs(t, "sess-caller")
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	task := e.task("w1")
	e.writeResult("w1", task, "done")
	var lines []string
	emit := func(line string) error {
		lines = append(lines, line)
		if len(lines) == 1 {
			return context.Canceled
		}
		return nil
	}
	for i := 0; i < 2; i++ {
		_, _ = WatchTo(context.Background(), e.deps, "w1", WaitOptions{Timeout: time.Second}, emit)
	}
	if len(lines) != 2 || lines[0] != lines[1] || !strings.Contains(lines[0], "task="+task) {
		t.Fatal(lines)
	}
}

func TestReviewUnacked(t *testing.T) {
	e := newEnv(t)
	watchAs(t, "sess-caller")
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	e.writeResult("w1", e.task("w1"), "done")
	_, err := WatchTo(context.Background(), e.deps, "", WaitOptions{Timeout: time.Second}, func(string) error { return context.Canceled })
	if err != context.Canceled {
		t.Fatal(err)
	}
	e.closeRun(s.Run)
	if n := countWatch(t, e, "sess-caller", false); n != 1 {
		t.Fatal("retry count", n)
	}
	if n := countWatch(t, e, "sess-caller", false); n != 0 {
		t.Fatal("repeat count", n)
	}
}
