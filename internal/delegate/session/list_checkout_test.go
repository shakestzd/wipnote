package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shakestzd/wipnote/internal/delegate/herdr"
)

// A row carries worktree and branch whenever the run folder names them and
// the worktree folder still exists, open or closed (feat-1d119fff review).

// listRowFor runs List with all and returns the row for run.
func listRowFor(t *testing.T, e *env, run string) Row {
	t.Helper()
	rows, err := List(context.Background(), e.deps, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Run == run {
			return r
		}
	}
	t.Fatalf("no row for %s in %+v", run, rows)
	return Row{}
}

// stoppedWorktreeWorkers spawns w1 (left clean) and w2 (dirty) as --worktree
// workers and stops both: stop removes w1's checkout and keeps w2's.
func stoppedWorktreeWorkers(t *testing.T) (*env, Spawned, Spawned) {
	t.Helper()
	e, _ := gitEnv(t)
	e.herdr.exitOnEnter = true
	var ss []Spawned
	for _, n := range []string{"w1", "w2"} {
		s, err := Spawn(context.Background(), e.deps, e.wtOpts(n))
		if err != nil {
			t.Fatal(err)
		}
		e.herdr.setRunning(PaneOf(s), herdr.Proc{PID: 4242, Name: "claude"})
		e.herdr.pane(PaneOf(s)).styled = "> \n"
		ss = append(ss, s)
	}
	e.setAlive(4242, "")
	_ = os.WriteFile(filepath.Join(e.wtPath("w2"), "new.txt"), []byte("x"), 0o644)
	if res := stop(t, e, "w1"); res.Kept {
		t.Fatalf("w1 stop kept its clean worktree: %+v", res)
	}
	if res := stop(t, e, "w2"); !res.Kept {
		t.Fatalf("w2 stop removed its dirty worktree: %+v", res)
	}
	return e, ss[0], ss[1]
}

func TestListJSON_StoppedWorkerWithKeptWorktreeCarriesIt(t *testing.T) {
	e, _, w2 := stoppedWorktreeWorkers(t)
	r := listRowFor(t, e, w2.Run)
	if r.Open {
		t.Fatalf("stopped row still open: %+v", r)
	}
	if r.Worktree != e.wtPath("w2") || r.Branch != "delegate/w2" {
		t.Fatalf("kept checkout missing from closed row: %+v", r)
	}
}

func TestListJSON_ClosedRunWhoseWorktreeIsGoneOmitsIt(t *testing.T) {
	e, w1, _ := stoppedWorktreeWorkers(t)
	if _, err := os.Stat(e.wtPath("w1")); err == nil {
		t.Fatal("clean worktree not removed")
	}
	r := listRowFor(t, e, w1.Run)
	if r.Worktree != "" || r.Branch != "" {
		t.Fatalf("removed checkout still listed: %+v", r)
	}
}

// A worker that one list call finds lost prints the same worktree and branch
// on that call and on the next.
func TestListJSON_LostWorkerKeepsWorktreeAcrossCalls(t *testing.T) {
	e, _ := gitEnv(t)
	s, err := Spawn(context.Background(), e.deps, e.wtOpts("w1"))
	if err != nil {
		t.Fatal(err)
	}
	e.herdr.pane(PaneOf(s)).terminal = "term-someone-else" // pane reused: the worker is lost
	for call := 1; call <= 2; call++ {
		r := listRowFor(t, e, s.Run)
		if r.Open {
			t.Fatalf("call %d: lost row still open: %+v", call, r)
		}
		if r.Worktree != e.wtPath("w1") || r.Branch != "delegate/w1" {
			t.Fatalf("call %d: row %+v", call, r)
		}
	}
}
