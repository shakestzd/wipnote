package session

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// watchLines runs one watch over every worker as sid and returns its lines.
func watchLines(t *testing.T, e *env, sid string) string {
	t.Helper()
	watchAs(t, sid)
	var lines []string
	if _, err := WatchAll(context.Background(), e.deps, WaitOptions{Timeout: time.Second}, func(line string) { lines = append(lines, line) }); err != nil {
		t.Fatal(err)
	}
	return strings.Join(lines, "\n")
}

func TestClosedWorkerWithoutTaskIsReportedOnce(t *testing.T) {
	e := newEnv(t)
	watchAs(t, "sess-caller")
	s := e.worker("w1", "")
	if task, ok := newestTask(e.deps.Store, "w1", s.Run); ok {
		t.Fatalf("worker has task %s", task.msg.ID)
	}
	e.closeRun(s.Run)
	fail := func(line string) error {
		if !strings.Contains(line, "state=stopped") {
			t.Errorf("first print %q", line)
		}
		return context.Canceled
	}
	if _, err := WatchTo(context.Background(), e.deps, "", WaitOptions{Timeout: time.Second}, fail); err != context.Canceled {
		t.Fatalf("the end was not printed: %v", err)
	}
	if got := watchLines(t, e, "sess-caller"); !strings.Contains(got, "state=stopped") {
		t.Fatalf("end never reported: %q", got)
	}
	if got := watchLines(t, e, "sess-caller"); got != WatchNone {
		t.Fatalf("end reported twice: %q", got)
	}
}

// The end reason of a closed worker that answered is not its result.
func TestClosedWorkerWithAnswerPrintsPlainDone(t *testing.T) {
	for _, reason := range []string{delegationledger.EndStop, delegationledger.EndGone, delegationledger.EndExit} {
		for _, name := range []string{"", "w1"} {
			t.Run(reason+"/name="+name, func(t *testing.T) {
				e := newEnv(t)
				watchAs(t, "sess-caller")
				s := e.worker("w1", "brief")
				e.startTurn(s, "sid-1")
				task := e.task("w1")
				e.writeResult("w1", task, "answer")
				if err := e.deps.Ledger.Close(s.Run, delegationledger.CloseInfo{Ended: time.Now().UTC(), Reason: reason}); err != nil {
					t.Fatal(err)
				}
				log, done := e.startWatch(name, time.Second)
				<-done
				want := "task=" + task + " run=" + s.Run + " name=w1 state=done"
				if name == "" {
					want += "\n" + WatchNone
				}
				if got := strings.Join(log.snapshot(), "\n"); got != want {
					t.Errorf("printed %q, want %q", got, want)
				}
			})
		}
	}
}

// A row an older version closed carries no notice mark.
func TestFirstWatchAfterUpgradeSkipsOldResults(t *testing.T) {
	e := newEnv(t)
	watchAs(t, "sess-caller")
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	e.writeResult("w1", e.task("w1"), "done")
	e.closeRun(s.Run)
	path := e.deps.Ledger.Path()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := regexp.MustCompile(` data-notice-due="[^"]*"`).ReplaceAll(data, nil)
	if err := os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := watchLines(t, e, "sess-caller"); got != WatchNone {
		t.Fatalf("replayed an old result: %q", got)
	}
}

func TestWatchSkipsWhatWaitReported(t *testing.T) {
	e := newEnv(t)
	watchAs(t, "sess-caller")
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	e.writeResult("w1", e.task("w1"), "done")
	if got := watchLines(t, e, "other"); strings.Contains(got, "state=done") {
		t.Fatalf("another session got the notice: %q", got)
	}
	watchAs(t, "sess-caller")
	res, err := Wait(context.Background(), e.deps, "w1", WaitOptions{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := AckWait(e.deps, res); err != nil {
		t.Fatal(err)
	}
	e.closeRun(s.Run)
	if got := watchLines(t, e, "sess-caller"); got != WatchNone {
		t.Fatalf("repeated what wait printed: %q", got)
	}
}

func TestBlockedWaitKeepsTheResultNotice(t *testing.T) {
	e := newEnv(t)
	watchAs(t, "sess-caller")
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	if err := AckWait(e.deps, WaitResult{Run: s.Run, Name: "w1", Task: e.task("w1"), Outcome: OutcomeBlocked}); err != nil {
		t.Fatal(err)
	}
	e.writeResult("w1", e.task("w1"), "done")
	if got := watchLines(t, e, "sess-caller"); !strings.Contains(got, "state=done") {
		t.Fatalf("lost the result: %q", got)
	}
}

func TestBlockedWatchKeepsTheResultNotice(t *testing.T) {
	e := newEnv(t)
	watchAs(t, "sess-caller")
	s := e.worker("w1", "brief")
	e.startTurn(s, "sid-1")
	out := watchOutput{e.deps, "sess-caller", func(string) error { return nil }}
	if err := out.worker(WaitResult{Run: s.Run, Name: "w1", Task: e.task("w1"), Outcome: OutcomeBlocked}, true); err != nil {
		t.Fatal(err)
	}
	e.writeResult("w1", e.task("w1"), "done")
	if got := watchLines(t, e, "sess-caller"); !strings.Contains(got, "state=done") {
		t.Fatalf("lost the result: %q", got)
	}
}
