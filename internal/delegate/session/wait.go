package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// Wait outcomes. The readiness states a wait settles on keep their names.
const (
	OutcomeReady        = string(StateReady)
	OutcomeDone         = string(StateDone)
	OutcomeIdleNoResult = string(StateIdleNoResult)
	OutcomeIdleShell    = string(StateIdleShell)
	OutcomeBlocked      = string(StateBlocked)
	OutcomeGone         = string(StateGone)
	OutcomeAsks         = "asks"
	OutcomeTimeout      = "timeout"
	OutcomeStopped      = "stopped"
	// OutcomeUnknown: a cloud worker may have got its message or not, and no
	// report came for a long time.
	OutcomeUnknown = string(StateUnknown)
)

// DefaultWaitPoll is wait's poll period: at most 2 Hz.
const DefaultWaitPoll = 500 * time.Millisecond

// Wait's exit statuses. Every outcome not named here exits 0; 1 stays a
// refusal or error (bug-da9bde6f).
const (
	// TimeoutExit: the timeout passed (as timeout(1)).
	TimeoutExit = 124
	// GoneExit: the worker is lost (its pane or harness is gone, or its run
	// ended gone).
	GoneExit = 3
	// BlockedExit: the worker is alive but held at a dialog it cannot pass
	// alone (a folder-trust prompt).
	BlockedExit = 4
	// UnknownExit: it is unknown whether a cloud worker got its message.
	UnknownExit = 6
)

// ErrNoTimeout: every wait must be bounded (cbds: a mandatory timeout).
var ErrNoTimeout = errors.New("delegate: wait needs --timeout (a positive duration)")

// WaitOptions bounds a wait. Timeout is required; Poll is DefaultWaitPoll
// when zero.
type WaitOptions struct {
	Timeout time.Duration
	Poll    time.Duration
	// Starts is the queue of saved starts: a wait on a queued name waits
	// for its start first. Tick runs at the start of the wait and then every
	// TickEvery (spawnqueue.DrainTick when zero); the delegate verbs drain
	// the queue in it.
	Starts    *spawnqueue.Queue
	Tick      func(ctx context.Context)
	TickEvery time.Duration
}

// WaitResult is wait's payload: {run, turn, outcome}, the task the turn
// answers, why (gone, blocked, stopped, not_started) and the pending asks.
// Queue is the id of a start that is still queued: it has no run yet.
type WaitResult struct {
	Run     string     `json:"run"`
	Queue   string     `json:"queue,omitempty"`
	Name    string     `json:"name"`
	Turn    int        `json:"turn"`
	Outcome string     `json:"outcome"`
	Task    string     `json:"task,omitempty"`
	Detail  string     `json:"detail,omitempty"`
	Asks    []Question `json:"asks,omitempty"`
	// ending: the worker left and another process ends the run (endingWait).
	ending bool
}

// ExitCode is TimeoutExit for a timeout, GoneExit for a lost worker,
// BlockedExit for a worker held at a dialog, NotStartedExit for a queued
// start that stopped or was cancelled, UnknownExit for a cloud message whose
// outcome is unknown, and 0 for any other outcome.
func (w WaitResult) ExitCode() int {
	switch w.Outcome {
	case OutcomeTimeout:
		return TimeoutExit
	case OutcomeGone:
		return GoneExit
	case OutcomeBlocked:
		return BlockedExit
	case OutcomeNotStarted:
		return NotStartedExit
	case OutcomeUnknown:
		return UnknownExit
	}
	return 0
}

// Wait blocks until name's worker gives a durable signal or the timeout
// passes. It writes no run state (orch F-1), with one exception: it types an
// agy worker's held brief and marks that task hinted. Its other writes are the
// ledger's, under the ledger lock and only on a still-open row: a session
// the worker started after /clear joins worker_sessions, and a lost worker's
// row closes as gone with that worker's own claim episodes expired. A
// timeout changes nothing.
func Wait(ctx context.Context, d Deps, name string, o WaitOptions) (WaitResult, error) {
	return lookLoop(ctx, d, name, o, func(_ WaitResult, settled bool) bool { return settled })
}

func (w WaitResult) final() bool {
	return w.Outcome == OutcomeDone || w.Outcome == OutcomeGone || w.Outcome == OutcomeStopped
}

// AckWait records that the caller printed res, so a later watch does not print
// it again. Only a final outcome counts: a worker that is ready, blocked or
// asking still owes its caller a result.
func AckWait(d Deps, res WaitResult) error {
	if !res.final() || res.Run == "" {
		return nil
	}
	sid, _ := agent.CallerSessionID("")
	task := withNewestTask(d, res).Task
	return d.Ledger.DeliverNotice(res.Run, sid, task, true, func() error { return nil })
}

// lookLoop is the one blocking loop under wait and watch. A name whose start
// is queued waits for that start first, within the same timeout. It takes a look
// every poll and hands it to onLook; the loop returns when onLook says stop,
// the timeout passes (Outcome timeout) or the caller cancels (the ctx error).
// A look the deadline cut short never counts as settled.
func lookLoop(ctx context.Context, d Deps, name string, o WaitOptions, onLook func(res WaitResult, settled bool) bool) (WaitResult, error) {
	if o.Timeout <= 0 {
		return WaitResult{}, ErrNoTimeout
	}
	poll := o.Poll
	if poll <= 0 {
		poll = DefaultWaitPoll
	}
	deadline := time.Now().Add(o.Timeout)
	// Every herdr call of a look is bounded by the wait's own deadline.
	look, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	tick := newTicker(o)
	row, early, err := looker{ctx, look, d, o, poll, deadline, tick, onLook}.awaitStart(name)
	if early != nil || err != nil {
		return deref(early), err
	}
	name = row.Name
	var ending endingWait
	for {
		tick.run(look)
		res, settled := waitOnce(look, d, row.ID, name)
		settled = settled || ending.over(&res)
		if err := ctx.Err(); err != nil {
			return res, err // the caller cancelled: never a timeout
		}
		if look.Err() != nil {
			settled = false // the deadline cut the look short: it is a timeout
		}
		if onLook(res, settled) {
			return res, nil
		}
		left := time.Until(deadline)
		if left <= 0 || look.Err() != nil {
			res.Outcome = OutcomeTimeout
			return res, nil
		}
		if err := sleepCtx(ctx, min(poll, left)); err != nil {
			return res, err
		}
	}
}

func deref(res *WaitResult) WaitResult {
	if res == nil {
		return WaitResult{}
	}
	return *res
}

// waitOnce takes one look. A closed row settles at once: a stop always wins.
func waitOnce(ctx context.Context, d Deps, runID, name string) (WaitResult, bool) {
	res := WaitResult{Run: runID, Name: name}
	r, ok, err := d.Ledger.Get(runID)
	switch {
	case err != nil:
		return res, false // unreadable for now; look again
	case !ok:
		res.Outcome, res.Detail = OutcomeGone, "the run has no ledger row"
		return res, true
	case !r.IsOpen():
		return closedOutcome(res, r), true
	case r.Mode == delegationledger.ModeCloud && d.CloudLook != nil:
		look, settled := d.CloudLook(ctx, r, true)
		if look.Turn > 1 {
			look.Task = fmt.Sprintf("%s-%d", r.ID, look.Turn)
		}
		return look, settled
	}
	rf, info, err := loadInfo(d.Store, runID)
	if err != nil {
		res.Outcome, res.Detail = OutcomeGone, err.Error()
		return res, true
	}
	// The ack is read before the events: the hook writes its prompt event
	// before the ack, so a seen ack's turn is in the snapshot, and an ack
	// written during the look reads as unacked until the next one.
	deliverBrief(ctx, d, info) // an agy brief held at spawn is typed here (bug-dbcf915b)
	t, hasTask := newestTask(d.Store, name, runID)
	o, f := observe(ctx, d, rf, info)
	addSessions(d, runID, f.sessions)
	if hasTask {
		res.Task, res.Turn = t.msg.ID, t.turn
	}
	return settle(ctx, d, res, o, f, hasTask && !t.acked)
}

// closedOutcome is what a wait reports for a closed row.
func closedOutcome(res WaitResult, r delegationledger.Record) WaitResult {
	res.Outcome, res.Detail = OutcomeStopped, "end_reason="+r.EndReason
	if r.EndReason == delegationledger.EndGone {
		res.Outcome = OutcomeGone
	}
	return res
}

// settle is wait's rule over the one readiness predicate. A worker that left
// while its run is being ended is done once its task is answered; with no
// answer the wait looks again until the row closes. The process that ends the
// run itself also reads an answered worker that left as done, and closes the
// run with its own verdict. Else durable signals come first: a lost pane or an exited harness, then the current task's result file, which ends
// the wait even with silent hooks or a turn stuck at working (D1, D1b).
// A folder-trust dialog is reported next. While the newest task is not yet
// acked, the hook turn state belongs to an older turn and is rejected. Input-line text is never read (D8).
func settle(ctx context.Context, d Deps, res WaitResult, o Observation, f eventFacts, unacked bool) (WaitResult, bool) {
	switch {
	case workerLeft(o) && o.TaskAnswered && (o.Ending || d.ends(res.Run)):
		res.Outcome = OutcomeDone
	case workerLeft(o) && o.Ending:
		res.Detail, res.ending = Ready(o).Detail, true
		return res, false
	case workerLost(o):
		closeLostRun(ctx, d, res.Run, f.sessions, o)
		if r, ok, err := d.Ledger.Get(res.Run); err == nil && ok && !r.IsOpen() && r.EndReason != delegationledger.EndGone {
			return closedOutcome(res, r), true // someone else ended it since the look
		}
		res.Outcome, res.Detail = OutcomeGone, o.GoneWhy
	case o.TaskAnswered:
		res.Outcome = OutcomeDone
	case o.Question:
		res.Outcome, res.Asks = OutcomeAsks, pendingQuestions(d.Store, res.Name, res.Run, f)
		if len(res.Asks) == 0 {
			// The question went away after o was read: never report asks with
			// nothing to answer (bug-7dd6f937). Its result is the usual reason.
			res.Outcome = ""
			if _, answered := taskFacts(d.Store, res.Name, res.Run); !answered {
				return res, false
			}
			res.Outcome = OutcomeDone
		}
	case o.Dialog != "": // a trust dialog holds the first task unacked
		res.Outcome, res.Detail = OutcomeBlocked, Ready(o).Detail
	case o.TaskPending && unacked: // only stale turn signals are rejected
		return res, false
	default:
		s, ok := WaitOutcome(o)
		if !ok {
			return res, false
		}
		res.Outcome, res.Detail = string(s), Ready(o).Detail
	}
	return res, true
}

// addSessions adds the bound sessions to an open row's worker_sessions, so
// the claim gate keeps a /clear session as family. A closed row is left.
func addSessions(d Deps, runID string, sessions []string) {
	if len(sessions) > 0 {
		_, _ = d.Ledger.EnrichIfOpen(runID, delegationledger.Enrichment{WorkerSessions: sessions})
	}
}

// closeLostRun is wait's worker-loss close: it reads the row, run folder and
// session.json and hands them to loseWorker, adding the sessions this look
// saw bound, so the run also leaves the project's workers record (an exited
// harness leaves its pane open, and prune keeps a pane that exists); ob is
// what showed the loss.
func closeLostRun(ctx context.Context, d Deps, runID string, sessions []string, ob Observation) {
	r, ok, err := d.Ledger.Get(runID)
	if err != nil || !ok {
		return
	}
	r.WorkerSessions = mergeSessions(r.WorkerSessions, sessions)
	rf, info, _ := loadInfo(d.Store, runID)
	loseWorker(ctx, d, r, rf, info, ob)
}
