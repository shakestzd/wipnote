package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/core/sessionmove"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

func TestOwnershipWatchDuringSwitch(t *testing.T) {
	e := newEnv(t)
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	move := sessionmove.Move{ID: "transfer", From: "sess-caller", To: "fresh", At: time.Now()}
	if err := sessionmove.Save(e.deps.Ledger.Dir(), move); err != nil {
		t.Fatal(err)
	}
	e.writeResult("w1", e.task("w1"), "done")
	watch := func(sid string, named bool) int { return countWatch(t, e, sid, named) }
	if watch("sess-caller", false) != 0 || watch("sess-caller", true) != 0 {
		t.Fatal("old watch received completion")
	}
	if err := e.deps.Ledger.SwitchCaller(move); err != nil {
		t.Fatal(err)
	}
	if watch("fresh", false) != 1 || watch("fresh", true) != 0 || watch("fresh", false) != 0 {
		t.Fatal("expected one fresh completion across watches")
	}
	e.event(s.Run, "sid-1", runstore.KindStop)
	e.send("w1", "follow up")
	e.startTurn(s, "sid-1")
	e.writeResult("w1", e.task("w1"), "second")
	if watch("fresh", false) != 1 {
		t.Fatal("lost next task completion")
	}
}

func TestOwnershipClosedDuringSwitch(t *testing.T) {
	e := newEnv(t)
	e.worker("w1", "brief")
	rows, err := e.deps.Ledger.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	m := sessionmove.Move{ID: "switch", From: "sess-caller", To: "fresh", At: time.Now()}
	if err := sessionmove.Save(e.deps.Ledger.Dir(), m); err != nil {
		t.Fatal(err)
	}
	if err := e.deps.Ledger.Close(rows[0].ID, delegationledger.CloseInfo{Ended: time.Now(), Reason: delegationledger.EndGone}); err != nil {
		t.Fatal(err)
	}
	if err := e.deps.Ledger.SwitchCaller(m); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_THREAD_ID", "fresh")
	t.Setenv("WIPNOTE_SESSION_ID", "fresh")
	count := 0
	for range 2 {
		_, err := WatchAll(context.Background(), e.deps, WaitOptions{Timeout: time.Second}, func(line string) {
			if strings.Contains(line, "state=gone") {
				count++
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatalf("got %d notices", count)
	}
}

func watchAs(t *testing.T, sid string) {
	t.Helper()
	t.Setenv("WIPNOTE_SESSION_ID", sid)
	t.Setenv("CODEX_THREAD_ID", sid)
	t.Setenv("CODEX_SESSION_ID", sid)
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", sid)
	t.Setenv("GEMINI_SESSION_ID", sid)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")

	actual, _ := agent.CallerSessionID("")
	if actual != sid {
		t.Fatalf("watch session %q, want %q", actual, sid)
	}
}

func countWatch(t *testing.T, e *env, sid string, named bool) int {
	t.Helper()
	watchAs(t, sid)
	count := 0
	emit := func(line string) {

		if strings.Contains(line, "state=done") {
			count++
		}
	}
	opts := WaitOptions{Timeout: time.Second}
	var err error
	if named {
		_, err = Watch(context.Background(), e.deps, "w1", opts, emit)
	} else {
		_, err = WatchAll(context.Background(), e.deps, opts, emit)
	}
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func TestOwnershipOldWatchStopsBeforeQueue(t *testing.T) {
	e := newEnv(t)
	w := e.queued("w1")
	w.busy.Store(true)
	sid, _ := agent.CallerSessionID("old")
	t.Setenv("WIPNOTE_SESSION_ID", sid)
	t.Setenv("CODEX_THREAD_ID", sid)
	if err := sessionmove.Save(e.deps.Ledger.Dir(), sessionmove.Move{ID: "transfer", From: sid, To: "fresh", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	emit := func(line string) { t.Errorf("old watch printed %q", line) }
	opts := w.opts(100 * time.Millisecond)
	if _, err := WatchAll(context.Background(), e.deps, opts, emit); err != nil {
		t.Fatal(err)
	}
	if _, err := Watch(context.Background(), e.deps, "w1", opts, emit); err != nil {
		t.Fatal(err)
	}
}
