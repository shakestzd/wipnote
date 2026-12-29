package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// atPermissionPrompt is a bound worker with a running turn whose terminal says
// its agent is blocked.
func atPermissionPrompt(t *testing.T, harness string) (*env, Spawned) {
	t.Helper()
	e := newEnv(t)
	o := e.opts("w1")
	o.Harness = harness
	if harness != HarnessClaude {
		o.Profile = ""
	}
	s, err := Spawn(context.Background(), e.deps, o)
	if err != nil {
		t.Fatal(err)
	}
	e.event(s.Run, "sid-1", runstore.KindSessionStart)
	e.event(s.Run, "sid-1", runstore.KindPrompt)
	// A bound worker's brief was typed: it is what bound the session.
	if tk, ok := newestTask(e.deps.Store, "w1", s.Run); ok {
		if _, err := tk.mb.MarkHinted(tk.msg); err != nil {
			t.Fatal(err)
		}
	}
	p := e.herdr.pane(PaneOf(s))
	p.screen, p.status = "Run this command?\n> 1. Yes, run command\n  4. No, cancel\n", herdr.StateBlocked
	return e, s
}

const agyPromptDetail = "agy asks for permission; delegate presses no key on it: answer it in the pane"

// agy has no hook for its permission prompt, so the worker read as working
// while it waited for a person. The terminal knows.
func TestList_BoundAgyWorkerAtAPermissionPromptIsBlocked(t *testing.T) {
	e, s := atPermissionPrompt(t, HarnessAntigravity)
	rows, _ := List(context.Background(), e.deps, false)
	if rows[0].State != StateBlocked || rows[0].Detail != agyPromptDetail {
		t.Fatalf("row %+v, want blocked at the permission prompt", rows[0])
	}
	for _, st := range []herdr.AgentState{herdr.StateWorking, herdr.StateIdle, herdr.StateUnknown, ""} {
		e.herdr.pane(PaneOf(s)).status = st
		if rows, _ = List(context.Background(), e.deps, false); rows[0].State != StateWorking {
			t.Fatalf("status %q: row %+v, want working", st, rows[0])
		}
	}
}

func TestWaitAndWatch_AgyPermissionPromptIsBlocked(t *testing.T) {
	e, _ := atPermissionPrompt(t, HarnessAntigravity)
	if res := e.wait("w1", time.Second); res.Outcome != OutcomeBlocked || res.Detail != agyPromptDetail {
		t.Fatalf("wait = %+v", res)
	}
	var lines []string
	res, err := Watch(context.Background(), e.deps, "w1", WaitOptions{Timeout: time.Second, Poll: 5 * time.Millisecond},
		func(l string) { lines = append(lines, l) })
	if err != nil || res.Outcome != OutcomeBlocked || len(lines) != 1 || !strings.HasSuffix(lines[0], "state=blocked") {
		t.Fatalf("watch = %+v, %v, lines %q", res, err, lines)
	}
}

// stop gives the prompt as its reason, not a draft that is not there. It
// types nothing and leaves the run open.
func TestStop_AgyWorkerAtAPermissionPromptStaysOpen(t *testing.T) {
	e, s := atPermissionPrompt(t, HarnessAntigravity)
	res, err := Stop(context.Background(), e.deps, "w1", StopOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.PaneClosed || res.Ended != "" || !strings.HasPrefix(res.Why, agyPromptDetail) || strings.Contains(res.Why, "draft") {
		t.Fatalf("%+v", res)
	}
	if hasCall(e.herdr.Calls(), "send-text") || hasCall(e.herdr.Calls(), "send-keys") {
		t.Fatalf("stop typed at the prompt: %v", e.herdr.Calls())
	}
	if r := e.row(s.Run); !r.IsOpen() {
		t.Fatalf("the run was closed: %+v", r)
	}
}

// Claude and Codex report their prompts by hook, so the terminal's status
// changes nothing for them.
func TestList_TerminalStatusIsReadForAgyOnly(t *testing.T) {
	for _, h := range []string{HarnessClaude, HarnessCodex} {
		t.Run(h, func(t *testing.T) {
			e, _ := atPermissionPrompt(t, h)
			if rows, _ := List(context.Background(), e.deps, false); rows[0].State != StateWorking {
				t.Fatalf("row %+v, want working", rows[0])
			}
		})
	}
}

// The terminal keeps its last status, so after a finished turn "blocked" is
// old news: the worker is done, and stop may close it.
func TestAgyFinishedTurnIgnoresAnOldBlockedStatus(t *testing.T) {
	e, s := atPermissionPrompt(t, HarnessAntigravity)
	e.event(s.Run, "sid-1", runstore.KindStop)
	if rows, _ := List(context.Background(), e.deps, false); rows[0].State != StateIdleNoResult {
		t.Fatalf("row %+v, want idle_no_result", rows[0])
	}
	e.writeResult("w1", e.task("w1"), "Answer.")
	if rows, _ := List(context.Background(), e.deps, false); rows[0].State != StateDone {
		t.Fatalf("row %+v, want done", rows[0])
	}
	if res := e.wait("w1", time.Second); res.Outcome != OutcomeDone {
		t.Fatalf("wait = %+v", res)
	}
	p := e.herdr.pane(PaneOf(s))
	p.screen, p.styled, e.herdr.exitOnEnter = "? for shortcuts\n", agyScreen(t, "idle"), true
	if res := stop(t, e, "w1"); !res.PaneClosed || res.Ended == "" {
		t.Fatalf("stop = %+v", res)
	}
}
