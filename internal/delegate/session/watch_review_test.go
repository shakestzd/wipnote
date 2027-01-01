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

func TestReviewRouteLockedDuringPrint(t *testing.T) {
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
			done <- sessionmove.Save(e.deps.Ledger.Dir(), sessionmove.Move{From: "fresh", To: "third", ID: "third"})
		}()
		select {
		case err := <-done:
			t.Errorf("route changed before printing finished %v", err)
			done <- err
		case <-time.After(60 * time.Millisecond):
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
