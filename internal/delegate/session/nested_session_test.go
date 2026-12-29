package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/claimledger"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// A session that a worker's tool call starts inherits the run
// environment and writes into the worker's run folder. It must not change the
// worker's state, sessions or claims.

// play appends one event per line of script to the run, as the hooks write
// them: "<sid> <kind> [tool] [tool-use-id] [summary]", "-" for an empty field.
// With marked, each event carries the origin the hooks record: nested for a
// sid that starts with "n", worker for any other. Without it the lines are
// those of an older wipnote.
func play(t *testing.T, e *env, run string, marked bool, script string) {
	t.Helper()
	rf := e.runFolder(run)
	evs, _ := rf.ReadEvents()
	seq := int64(0)
	for _, ev := range evs {
		seq = max(seq, ev.Seq)
	}
	for _, l := range strings.Split(strings.TrimSpace(script), "\n") {
		if l == "" {
			continue
		}
		f := append(strings.Fields(l), "-", "-", "-")
		line := map[string]any{"v": 1, "ts": "2026-12-27T16:18:27Z", "run": run, "sid": f[0], "kind": f[1]}
		seq++
		line["seq"] = seq
		for i, key := range []string{"tool", "tool_use_id", "summary"} {
			if v := f[2+i]; v != "-" {
				line[key] = v
			}
		}
		if marked {
			line["origin"] = "worker"
			if strings.HasPrefix(f[0], "n") {
				line["origin"] = "nested"
			}
		}
		data, _ := json.Marshal(line)
		w, err := os.OpenFile(filepath.Join(rf.Dir(), "events-"+f[0]+".ndjson"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(w, "%s\n", data)
		w.Close()
	}
}

// bothFormats runs f on event files with the origin mark and without it.
func bothFormats(t *testing.T, f func(t *testing.T, marked bool)) {
	t.Run("marked", func(t *testing.T) { f(t, true) })
	t.Run("old files", func(t *testing.T) { f(t, false) })
}

const midTurn = `
w1 session_start
w1 prompt
w1 tool_start Bash tu-1
`

// The cases follow runs dlg-7431396092d7 (one, two and three nested sessions)
// and dlg-ca0a210e084a (nested sessions across several turns).
func TestNestedSession_ChangesNoState(t *testing.T) {
	cases := []struct {
		name, script string
		want         State
	}{
		{"start", "n1 session_start", StateWorking},
		{"start and prompt", "n1 session_start\nn1 prompt", StateWorking},
		{"stop", "n1 session_start\nn1 prompt\nn1 stop", StateWorking},
		{"error and end", "n1 session_start\nn1 prompt\nn1 error - - rate_limit\nn1 session_end - - other", StateWorking},
		{"question", "n1 session_start\nn1 prompt\nn1 question AskUserQuestion tu-n Which?", StateWorking},
		{"permission", "n1 session_start\nn1 prompt\nn1 permission_request Bash tu-n rm", StateWorking},
		{"compacted", "n1 session_start\nn1 prompt\nn1 session_start\nn1 stop", StateWorking},
		{"a pair side by side", "n1 session_start\nn2 session_start\nn1 prompt\nn2 prompt\nn1 tool_start Bash tu-n1\nn2 tool_start Bash tu-n2\nn1 tool_end Bash tu-n1\nn2 tool_end Bash tu-n2\nn1 stop\nn2 stop", StateWorking},
		{"three side by side", "n1 session_start\nn1 prompt\nn2 session_start\nn3 session_start\nn2 prompt\nn3 prompt\nn3 stop\nn1 stop\nn2 stop", StateWorking},
		{"worker ends its turn after it", "n1 session_start\nn1 prompt\nn1 stop\nw1 tool_end Bash tu-1\nw1 stop", StateIdleNoResult},
		{"nested shell still open", "n1 session_start\nn1 prompt\nn1 tool_start Bash tu-n\nw1 tool_end Bash tu-1\nw1 stop", StateIdleNoResult},
		{"nested turn still open", "n1 session_start\nn1 prompt\nw1 tool_end Bash tu-1\nw1 stop\nn1 tool_start Read tu-n", StateIdleNoResult},
		{"next turn", "n1 session_start\nn1 prompt\nn1 stop\nw1 tool_end Bash tu-1\nw1 stop\nw1 prompt\nw1 tool_start Bash tu-2\nn2 session_start\nn2 prompt\nn2 stop", StateWorking},
	}
	bothFormats(t, func(t *testing.T, marked bool) {
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				e := newEnv(t)
				s := e.unbound("wk", "Do it.")
				play(t, e, s.Run, marked, midTurn+c.script)
				if got := e.state("wk"); got != c.want {
					t.Errorf("state %s, want %s", got, c.want)
				}
				if qs := e.questions("wk"); len(qs) != 0 {
					t.Errorf("the nested session's asks show as the worker's: %+v", qs)
				}
				if r := e.row(s.Run); !slices.Equal(r.WorkerSessions, []string{"w1"}) {
					t.Errorf("worker_sessions %v, want only w1", r.WorkerSessions)
				}
			})
		}
	})
}

// A nested start must not drop the worker's own pending question or its open
// background shell.
func TestNestedSession_KeepsWorkersAskAndShell(t *testing.T) {
	bothFormats(t, func(t *testing.T, marked bool) {
		e := newEnv(t)
		s := e.unbound("wk", "Do it.")
		play(t, e, s.Run, marked, midTurn+"w1 question AskUserQuestion tu-q Which?\nn1 session_start\nn1 prompt\nn1 stop")
		if qs := e.questions("wk"); len(qs) != 1 || qs[0].ID != "tu-q" {
			t.Errorf("questions %+v, want the worker's own", qs)
		}
		play(t, e, s.Run, marked, "w1 tool_end AskUserQuestion tu-q\nn2 session_start\nn2 prompt\nn2 tool_end Bash tu-1\nw1 stop")
		if got := e.state("wk"); got != StateIdleShell {
			t.Errorf("state %s, want the worker's shell still open", got)
		}
	})
}

// RunAsks lists the run's asks for the record; a nested session's are not the
// worker's.
func TestNestedSession_RunAsksLeavesItsQuestionOut(t *testing.T) {
	bothFormats(t, func(t *testing.T, marked bool) {
		e := newEnv(t)
		s := e.unbound("wk", "Do it.")
		play(t, e, s.Run, marked, midTurn+"w1 question AskUserQuestion tu-q Mine?\nn1 session_start\nn1 question AskUserQuestion tu-n Theirs?")
		out, err := RunAsks(e.deps, "wk")
		if err != nil || len(out.Asks) != 1 || out.Asks[0].ID != "tu-q" {
			t.Fatalf("asks %+v err %v, want only tu-q", out.Asks, err)
		}
	})
}

// A real new session of the worker takes over, on each harness, with the
// events that harness really writes. The last case of each harness is the
// hard one: the turn was interrupted and left a tool call open.
func TestRealSuccession_MovesWorkerToNewSession(t *testing.T) {
	cases := []struct {
		name, harness, script string
		oldFiles              bool // an unmarked file tells it apart too
	}{
		{"claude /clear", HarnessClaude, "w1 session_start\nw1 prompt\nw1 stop\nw1 session_end - - clear\nw2 session_start\nw2 prompt", true},
		{"claude /clear while a turn runs", HarnessClaude, midTurn + "w1 session_end - - clear\nw2 session_start\nw2 prompt", true},
		{"claude /branch or /resume", HarnessClaude, midTurn + "w1 session_end - - resume\nw2 session_start\nw2 prompt", true},
		{"claude, its session_end lost", HarnessClaude, "w1 session_start\nw1 prompt\nw1 stop\nw2 session_start\nw2 prompt", true},
		{"claude, its boot line run again after a crash", HarnessClaude, midTurn + "w2 session_start\nw2 prompt", false},
		{"codex /new or /clear", HarnessCodex, "w1 session_start\nw1 prompt\nw1 stop\nw2 session_start\nw2 prompt", true},
		{"codex, the old session ends late", HarnessCodex, "w1 session_start\nw1 prompt\nw1 stop\nw2 session_start\nw2 prompt\nw1 session_end", true},
		{"codex after an interrupt", HarnessCodex, midTurn + "w2 session_start\nw2 prompt", false},
		{"agy /clear", HarnessAntigravity, "w1 session_start\nw1 prompt\nw1 stop\nw2 session_start\nw2 prompt", true},
		{"agy, its stop lost", HarnessAntigravity, "w1 session_start\nw1 prompt\nw2 session_start\nw2 prompt", true},
		{"agy /clear while a tool runs", HarnessAntigravity, midTurn + "w2 session_start\nw2 prompt", false},
	}
	bothFormats(t, func(t *testing.T, marked bool) {
		for _, c := range cases {
			if !marked && !c.oldFiles {
				continue
			}
			t.Run(c.name, func(t *testing.T) {
				e := newEnv(t)
				o := e.opts("wk")
				o.Harness, o.Brief = c.harness, ""
				if c.harness != HarnessClaude {
					o.Profile = ""
				}
				s, err := Spawn(context.Background(), e.deps, o)
				if err != nil {
					t.Fatal(err)
				}
				e.herdr.setRunning(PaneOf(s), herdr.Proc{PID: 4242, Name: c.harness})
				play(t, e, s.Run, marked, c.script)
				if got := e.state("wk"); got != StateWorking {
					t.Errorf("state %s, want working in the new session", got)
				}
				play(t, e, s.Run, marked, "w2 stop")
				if got := e.state("wk"); got != StateReady {
					t.Errorf("state %s after the new session's turn, want ready", got)
				}
				if r := e.row(s.Run); !slices.Equal(r.WorkerSessions, []string{"w1", "w2"}) {
					t.Errorf("worker_sessions %v, want w1 and w2", r.WorkerSessions)
				}
			})
		}
	})
}

func TestNestedSession_AroundAClear(t *testing.T) {
	const clear = "\nw1 tool_end Bash tu-1\nw1 stop\nw1 session_end - - clear\nw2 session_start\nw2 prompt"
	cases := []struct{ name, script string }{
		{"nested, then /clear", midTurn + "n1 session_start\nn1 prompt\nn1 stop" + clear},
		{"/clear, then nested", midTurn + clear + "\nw2 tool_start Bash tu-2\nn1 session_start\nn1 prompt\nn1 stop"},
		{"nested outlives the /clear", midTurn + "n1 session_start\nn1 prompt" + clear + "\nn1 stop\nn1 session_end - - other"},
		{"nested on both sides", midTurn + "n1 session_start\nn1 stop" + clear + "\nw2 tool_start Bash tu-2\nn2 session_start\nn2 prompt\nn2 stop"},
	}
	bothFormats(t, func(t *testing.T, marked bool) {
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				e := newEnv(t)
				s := e.unbound("wk", "Do it.")
				play(t, e, s.Run, marked, c.script)
				if got := e.state("wk"); got != StateWorking {
					t.Errorf("state %s, want working", got)
				}
				if r := e.row(s.Run); !slices.Equal(r.WorkerSessions, []string{"w1", "w2"}) {
					t.Errorf("worker_sessions %v, want w1 and w2", r.WorkerSessions)
				}
			})
		}
	})
}

// A nested run that continues the worker's own session id (claude -p
// --resume) writes into the worker's file. Only the mark tells it apart.
func TestNestedSession_SameSessionID(t *testing.T) {
	e := newEnv(t)
	s := e.unbound("wk", "Do it.")
	play(t, e, s.Run, true, midTurn)
	evs := `{"v":1,"seq":10,"run":"` + s.Run + `","sid":"w1","kind":"session_start","origin":"nested"}
{"v":1,"seq":11,"run":"` + s.Run + `","sid":"w1","kind":"stop","origin":"nested"}
`
	f, err := os.OpenFile(filepath.Join(e.runFolder(s.Run).Dir(), "events-w1.ndjson"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(evs)
	f.Close()
	if got := e.state("wk"); got != StateWorking {
		t.Errorf("state %s, want working", got)
	}
	if r := e.row(s.Run); !slices.Equal(r.WorkerSessions, []string{"w1"}) {
		t.Errorf("worker_sessions %v, want w1", r.WorkerSessions)
	}
}

// A worker that had nested sessions resumes its own session. The row may name
// the nested ones already: an older wipnote wrote them there.
func TestNestedSession_IsNeverResumed(t *testing.T) {
	bothFormats(t, func(t *testing.T, marked bool) {
		for _, polluted := range []bool{false, true} {
			e := newEnv(t)
			e.herdr.exitOnEnter = true
			s, err := Spawn(context.Background(), e.deps, e.opts("wk"))
			if err != nil {
				t.Fatal(err)
			}
			play(t, e, s.Run, marked, midTurn+"n1 session_start\nn1 prompt\nn1 stop\nn2 session_start\nn2 stop\nw1 tool_end Bash tu-1\nw1 stop")
			if polluted {
				addSessions(e.deps, s.Run, []string{"w1", "n1", "n2"})
			}
			e.herdr.setRunning(PaneOf(s), herdr.Proc{PID: 4242, Name: "claude"})
			e.herdr.pane(PaneOf(s)).styled = "> \n"
			if res := stop(t, e, "wk"); !res.PaneClosed {
				t.Fatalf("stop %+v", res)
			}
			if _, info := resume(t, e, e.resumeOpts("wk2"), "wk"); info.ResumeSession != "w1" {
				t.Errorf("polluted %v: resumed %q, want w1", polluted, info.ResumeSession)
			}
		}
	})
}

// A stop closes the worker's claims and leaves a nested session's alone.
func TestNestedSession_StopClosesOnlyTheWorkersClaims(t *testing.T) {
	bothFormats(t, func(t *testing.T, marked bool) {
		for _, polluted := range []bool{false, true} {
			e := newEnv(t)
			claims := withClaims(e)
			s := agyWorker(t, e, claims, "wk", "w1")
			play(t, e, s.Run, marked, "w1 prompt\nw1 tool_start run_command tu-1\nn1 session_start\nn1 prompt\nn1 stop\nw1 tool_end run_command tu-1\nw1 stop")
			if polluted {
				addSessions(e.deps, s.Run, []string{"w1", "n1"})
			}
			claim(t, claims, "n1", "feat-0a1b2c3e")
			if res := stop(t, e, "wk"); !res.PaneClosed {
				t.Fatalf("stop %+v", res)
			}
			if ep := episodeOf(t, claims, "w1", itemFor("wk")); ep.IsOpen() || ep.Outcome != claimledger.OutcomeAbandoned {
				t.Errorf("polluted %v: the worker's episode %+v, want closed", polluted, ep)
			}
			if ep := episodeOf(t, claims, "n1", "feat-0a1b2c3e"); !ep.IsOpen() {
				t.Errorf("polluted %v: stop closed the nested session's episode: %+v", polluted, ep)
			}
		}
	})
}

// The tree shows the worker's sessions only.
func TestNestedSession_TreeLeavesItOut(t *testing.T) {
	bothFormats(t, func(t *testing.T, marked bool) {
		e := newEnv(t)
		s := e.unbound("wk", "Do it.")
		play(t, e, s.Run, marked, midTurn+"n1 session_start\nn1 prompt\nn1 stop")
		n := runNode(e.deps.Store, e.row(s.Run))
		if len(n.Workers) != 1 || n.Workers[0].Session != "w1" {
			t.Fatalf("tree workers %+v, want only w1", n.Workers)
		}
	})
}

// Wait must not settle on a nested session's stop.
func TestNestedSession_WaitDoesNotSettleOnItsStop(t *testing.T) {
	bothFormats(t, func(t *testing.T, marked bool) {
		e := newEnv(t)
		s := e.worker("wk", "Do it.")
		play(t, e, s.Run, marked, strings.ReplaceAll(midTurn, "w1", "sid-1")+"n1 session_start\nn1 prompt\nn1 stop")
		if err := e.mailbox("wk").Ack(e.task("wk")); err != nil {
			t.Fatal(err)
		}
		if res := e.wait("wk", 50*time.Millisecond); res.Outcome != OutcomeTimeout {
			t.Fatalf("wait settled on the nested stop: %+v", res)
		}
	})
}

// A background call that ended by its task id alone no longer speaks against
// a new session: neither a notification without a call id nor a TaskStop.
func TestRealSuccession_AfterABackgroundCallEnded(t *testing.T) {
	bg := `{"v":1,"seq":4,"run":"RUN","sid":"w1","kind":"tool_end","tool":"Bash","tool_use_id":"tu-1","background":true,"task":"b1"}
`
	for name, end := range map[string]string{
		"notified by task": `{"v":1,"seq":6,"run":"RUN","sid":"w1","kind":"tool_end","tool":"Bash","task":"b1"}` + "\n",
		"TaskStop":         `{"v":1,"seq":6,"run":"RUN","sid":"w1","kind":"tool_end","tool":"TaskStop","tool_use_id":"tu-9","task":"b1"}` + "\n",
		"still running":    "",
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			s := e.unbound("wk", "Do it.")
			play(t, e, s.Run, false, midTurn)
			f, err := os.OpenFile(filepath.Join(e.runFolder(s.Run).Dir(), "events-w1.ndjson"), os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			stopped := `{"v":1,"seq":5,"run":"RUN","sid":"w1","kind":"stop"}` + "\n"
			fmt.Fprint(f, strings.ReplaceAll(bg+stopped+end, "RUN", s.Run))
			f.Close()
			play(t, e, s.Run, false, "w2 session_start\nw2 prompt")
			want, state := []string{"w1", "w2"}, StateWorking
			if end == "" { // the shell can have started w2
				want, state = []string{"w1"}, StateIdleShell
			}
			if got := e.state("wk"); got != state {
				t.Errorf("state %s, want %s", got, state)
			}
			if r := e.row(s.Run); !slices.Equal(r.WorkerSessions, want) {
				t.Errorf("worker_sessions %v, want %v", r.WorkerSessions, want)
			}
		})
	}
}

// list leaves out nested ids that an older wipnote put on the row, for an
// open run and for a closed one.
func TestNestedSession_ListLeavesItOut(t *testing.T) {
	bothFormats(t, func(t *testing.T, marked bool) {
		e := newEnv(t)
		s := e.unbound("wk", "Do it.")
		play(t, e, s.Run, marked, midTurn+"n1 session_start\nn1 prompt\nn1 stop")
		addSessions(e.deps, s.Run, []string{"w1", "n1"})
		check := func(when string) {
			rows, err := List(context.Background(), e.deps, true)
			if err != nil || len(rows) != 1 || !slices.Equal(rows[0].Sessions, []string{"w1"}) {
				t.Errorf("%s: rows %+v err %v, want only session w1", when, rows, err)
			}
		}
		check("open")
		if _, err := e.deps.Ledger.CloseIfOpen(s.Run, delegationledger.CloseInfo{Reason: delegationledger.EndStop}); err != nil {
			t.Fatal(err)
		}
		check("closed")
	})
}
