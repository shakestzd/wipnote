package session

import (
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// A Claude background shell runs from its tool_start to its
// real end. The tool_end Claude's hook writes when the shell starts is marked
// background and ends nothing.

func kindEv(kind string) runstore.Event { return runstore.Event{Kind: kind, SID: "sid-1"} }

// bgStart is what the hooks write when agent ("" for the worker itself)
// starts background shell id as task.
func bgStart(id, task, agent string) []runstore.Event {
	ev := runstore.Event{Kind: runstore.KindToolStart, SID: "sid-1", Tool: "Bash", ToolUseID: id, AgentID: agent}
	end := ev
	end.Kind, end.Background, end.Task = runstore.KindToolEnd, true, task
	return []runstore.Event{ev, end}
}

// ended is a tool_end with no mark, for a call, a task or both.
func ended(id, task string) runstore.Event {
	return runstore.Event{Kind: runstore.KindToolEnd, SID: "sid-1", ToolUseID: id, Task: task}
}

func agentStop(agent string) runstore.Event {
	return runstore.Event{Kind: runstore.KindSubagentStop, SID: "sid-1", AgentID: agent}
}

func seq(parts ...[]runstore.Event) []runstore.Event {
	out := []runstore.Event{kindEv(runstore.KindSessionStart), kindEv(runstore.KindPrompt)}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestFactsOf_BackgroundShell(t *testing.T) {
	one := func(evs ...runstore.Event) []runstore.Event { return evs }
	stop, prompt := kindEv(runstore.KindStop), kindEv(runstore.KindPrompt)
	own, second := bgStart("tu-1", "b1", ""), bgStart("tu-2", "b2", "")
	sub := bgStart("tu-3", "b3", "agent-a")
	cleared := one(runstore.Event{Kind: runstore.KindSessionEnd, SID: "sid-1", Summary: "clear"},
		runstore.Event{Kind: runstore.KindSessionStart, SID: "sid-2"},
		runstore.Event{Kind: runstore.KindPrompt, SID: "sid-2"}, runstore.Event{Kind: runstore.KindStop, SID: "sid-2"})
	cases := []struct {
		name string
		evs  []runstore.Event
		want State
	}{
		{"running", seq(own, one(stop)), StateIdleShell},
		{"notified", seq(own, one(stop, ended("tu-1", "b1"))), StateIdleNoResult},
		{"woken", seq(own, one(stop, prompt, ended("tu-1", "b1"))), StateWorking},
		{"stopped by TaskStop", seq(own, one(ended("tu-9", "b1"), stop)), StateIdleNoResult},
		{"another task stopped", seq(own, one(ended("tu-9", "b7"), stop)), StateIdleShell},
		{"notified by task alone", seq(own, one(stop, ended("", "b1"))), StateIdleNoResult},
		{"an end that names nothing", seq(own, one(stop, ended("", ""))), StateIdleShell},

		{"two run", seq(own, second, one(stop)), StateIdleShell},
		{"first of two ended", seq(own, second, one(stop, ended("tu-1", "b1"))), StateIdleShell},
		{"second of two ended", seq(own, second, one(stop, ended("tu-2", "b2"))), StateIdleShell},
		{"both of two ended", seq(own, second, one(stop, ended("tu-2", "b2"), ended("tu-1", "b1"))), StateIdleNoResult},

		{"a subagent's runs", seq(sub, one(stop)), StateIdleShell},
		{"its subagent stopped", seq(sub, one(agentStop("agent-a"), stop)), StateIdleNoResult},
		{"another subagent stopped", seq(sub, one(agentStop("agent-b"), stop)), StateIdleShell},
		{"a subagent stop leaves the worker's own", seq(own, sub, one(agentStop("agent-a"), stop)), StateIdleShell},
		{"a stop with no agent id ends nothing", seq(own, one(agentStop(""), stop)), StateIdleShell},
		{"its subagent killed", seq(sub, one(ended("tu-9", "agent-a"), stop)), StateIdleNoResult},

		{"a new session after /clear", seq(own, cleared), StateIdleNoResult},
		{"the same session again", seq(own, one(kindEv(runstore.KindSessionStart), prompt, stop)), StateIdleShell},
		{"the same session again, then notified", seq(own, one(kindEv(runstore.KindSessionStart), prompt, stop, ended("tu-9", "b1"))), StateIdleNoResult},
	}
	for _, c := range cases {
		f := factsOf(c.evs)
		got := Ready(Observation{Bound: true, Turn: f.turn, Question: f.question, ShellRunning: f.shell, TaskPending: true}).State
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// The person approved the call, so its marked end still clears the prompt.
func TestFactsOf_BackgroundEndClearsItsPermissionAsk(t *testing.T) {
	sh := bgStart("tu-1", "b1", "")
	ask := sh[0]
	ask.Kind = runstore.KindPermissionRequest
	f := factsOf([]runstore.Event{kindEv(runstore.KindPrompt), sh[0], ask, sh[1]})
	if f.question || !f.shell {
		t.Fatalf("question %v shell %v, want false and true", f.question, f.shell)
	}
}

// The hook writes these fields in another module: what it writes is what the
// reader sees.
func TestBackgroundShell_HookEventIsReadBack(t *testing.T) {
	e := newEnv(t)
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	t.Setenv(hooks.DelegateRunEnv, s.Run)
	rec := func(ev hooks.DelegateEvent) {
		ev.SID = "sid-1"
		hooks.RecordDelegateEvent(e.dir, ev)
	}
	rec(hooks.DelegateEvent{Kind: "tool_start", Tool: "Bash", ToolUseID: "tu-1"})
	rec(hooks.DelegateEvent{Kind: "tool_end", Tool: "Bash", ToolUseID: "tu-1", Background: true, Task: "b1"})
	rec(hooks.DelegateEvent{Kind: "stop"})
	if res := e.wait("w1", 5*time.Second); res.Outcome != OutcomeIdleShell {
		t.Fatalf("%+v", res)
	}
	rec(hooks.DelegateEvent{Kind: "tool_end", Tool: "TaskStop", ToolUseID: "tu-2", Task: "b1"})
	if res := e.wait("w1", 5*time.Second); res.Outcome != OutcomeIdleNoResult {
		t.Fatalf("stopped shell: %+v", res)
	}
}
