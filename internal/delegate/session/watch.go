package session

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/sessionmove"
)

// DefaultWatchTimeout stays under Claude Code's Monitor cap of 30 minutes.
const DefaultWatchTimeout = 25 * time.Minute

// WatchRerun is the last line of a watch that timed out.
const WatchRerun = "watch timed out: run delegate watch again to keep watching"

// askBound caps the question text one watch line carries.
const askBound = 120

// stateWorking is the watch state of a worker with no durable signal yet.
const stateWorking = "working"

// Watch is wait's loop with an observer: emit gets one line each time the
// observed state changes, and nothing while it holds. A queued start prints
// state=queued, then its worker's lines once it started. Unlike wait, a pending
// question is not terminal: Watch prints it and keeps watching. Every other
// settled outcome, and the timeout, ends the watch; its result carries the
// exit status. A switched run records its last delivered task.
func Watch(ctx context.Context, d Deps, name string, o WaitOptions, emit func(line string)) (WaitResult, error) {
	return WatchTo(ctx, d, name, o, func(line string) error { emit(line); return nil })
}

// WatchTo waits for a successful write before acknowledging a switched task.
func WatchTo(ctx context.Context, d Deps, name string, o WaitOptions, write func(string) error) (WaitResult, error) {
	sid, _ := agent.CallerSessionID("")
	out := watchOutput{d, sid, write}
	if name == "" {
		return watchAll(ctx, d, o, out)
	}
	if stop, err := watchHandedOff(d); stop || err != nil {
		return WaitResult{Outcome: OutcomeStopped}, err
	}
	var deliveryErr error
	last := ""
	res, err := lookLoop(ctx, d, name, o, func(res WaitResult, settled bool) bool {
		if key := watchKey(res, settled); key != last {
			last = key
			deliveryErr = out.worker(res, settled)
			if deliveryErr != nil {
				return true
			}
		}
		return settled && res.Outcome != OutcomeAsks
	})
	if deliveryErr != nil {
		return res, deliveryErr
	}
	if err == nil && res.Outcome == OutcomeTimeout {
		err = out.lines(watchSubject(res)+" state=timeout", WatchRerun)
	}
	return res, err
}

func watchHandedOff(d Deps) (bool, error) {
	sid, _ := agent.CallerSessionID("")
	routes, err := sessionmove.Read(d.Ledger.Dir())
	return routes[sid].To != "", err
}

type watchOutput struct {
	deps  Deps
	sid   string
	write func(string) error
}

// withNewestTask names the newest task of a closed worker, whose wait outcome
// names only its run. An earlier receipt then cannot hide a follow-up.
func withNewestTask(d Deps, res WaitResult) WaitResult {
	if res.Run == "" || res.Task != "" {
		return res
	}
	if t, ok := newestTask(d.Store, res.Name, res.Run); ok {
		res.Task = t.msg.ID
		if _, answered, _ := t.mb.Result(res.Task); answered {
			res.Outcome = OutcomeDone
		}
	}
	return res
}

func (out watchOutput) worker(res WaitResult, settled bool) error {
	if settled {
		res = withNewestTask(out.deps, res)
	}
	return out.deps.Ledger.DeliverNotice(res.Run, out.sid, res.Task, settled && res.Outcome != OutcomeAsks, func() error {
		return out.write(WatchLine(res, settled))
	})
}

func (out watchOutput) lines(lines ...string) error {
	return out.deps.Ledger.DeliverNotice("", out.sid, "", false, func() error {
		for _, line := range lines {
			if err := out.write(line); err != nil {
				return err
			}
		}
		return nil
	})
}

// watchKey identifies the observed state: the outcome, and for asks the
// pending question ids, so a new question prints again.
func watchKey(res WaitResult, settled bool) string {
	if !settled {
		return unsettledState(res)
	}
	key := res.Outcome
	for _, q := range res.Asks {
		key += "|" + q.ID
	}
	return key
}

// WatchLine renders one state as a stable key=value line.
func WatchLine(res WaitResult, settled bool) string {
	state := unsettledState(res)
	if settled {
		state = res.Outcome
	}
	line := watchSubject(res) + " state=" + state
	id := res.Task
	if id == "" {
		id = res.Run
	}
	if id == "" {
		id = res.Queue
	}
	if id != "" {
		line = "task=" + id + " " + line
	}
	if settled && res.Outcome == OutcomeAsks && len(res.Asks) > 0 {
		line += fmt.Sprintf(" asks=%d q=%q", len(res.Asks), boundText(res.Asks[0].Text))
	}
	if settled && res.Outcome == OutcomeNotStarted {
		line += fmt.Sprintf(" reason=%q", boundText(res.Detail))
	}
	return line
}

// unsettledState is working, or queued for a start that has no run yet.
func unsettledState(res WaitResult) string {
	if res.Outcome == OutcomeQueued {
		return OutcomeQueued
	}
	return stateWorking
}

// watchSubject names a line's worker: its run, or its queued start.
func watchSubject(res WaitResult) string {
	if res.Run == "" && res.Queue != "" {
		return fmt.Sprintf("queue=%s name=%s", res.Queue, res.Name)
	}
	return fmt.Sprintf("run=%s name=%s", res.Run, res.Name)
}

// boundText collapses s to one line of at most askBound runes.
func boundText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > askBound {
		return string(r[:askBound]) + "..."
	}
	return s
}
