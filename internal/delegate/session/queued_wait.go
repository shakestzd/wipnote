package session

import (
	"context"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/spawnqueue"
)

// The outcomes of a wait on a queued start (delegate spawn --queue).
const (
	// OutcomeQueued is watch's state of a start that still waits for room.
	OutcomeQueued = "queued"
	// OutcomeNotStarted ends a wait on a queued start that stopped or was
	// cancelled. Detail is the reason.
	OutcomeNotStarted = "not_started"
)

// NotStartedExit is wait's exit status for OutcomeNotStarted.
const NotStartedExit = 5

const startCancelled = "the queued start was cancelled"

// ticker runs a wait's Tick at its start and then once per period.
type ticker struct {
	fn    func(context.Context)
	every time.Duration
	next  time.Time
}

func newTicker(o WaitOptions) *ticker {
	every := o.TickEvery
	if every <= 0 {
		every = spawnqueue.DrainTick
	}
	return &ticker{fn: o.Tick, every: every}
}

func (t *ticker) run(ctx context.Context) {
	if t.fn == nil || time.Now().Before(t.next) {
		return
	}
	t.fn(ctx)
	t.next = time.Now().Add(t.every)
}

// looker is what one wait or watch loop shares with awaitStart.
type looker struct {
	ctx, look context.Context // the caller's, and the one the deadline bounds
	d         Deps
	o         WaitOptions
	poll      time.Duration
	deadline  time.Time
	tick      *ticker
	onLook    func(res WaitResult, settled bool) bool
}

// awaitStart is the first part of a wait on a name whose start is queued.
// It resolves the name once, then follows that request by its id, and the
// run that request records, and nothing else of that name. Every poll it
// looks at the recorded run, so a worker that booted is returned at once,
// not at the next drain. A start that stopped or was cancelled, and the
// timeout, end the wait there with a result. A name that is not queued is
// the newest row of that name.
func (l looker) awaitStart(name string) (delegationledger.Record, *WaitResult, error) {
	last, ok := resolveStart(l.d, l.o.Starts, name)
	if !ok {
		row, err := findRow(l.d, name)
		return row, nil, err
	}
	for {
		l.tick.run(l.look)
		req, ok, err := l.o.Starts.Get(last.ID)
		if err == nil && ok {
			last = req
		}
		res, settled := WaitResult{Queue: last.ID, Name: name, Outcome: OutcomeQueued, Detail: last.Reason}, false
		switch row, booted := bootedRun(l.d, last.RunID); {
		case booted:
			return row, nil, nil
		case err != nil: // unreadable for now; look again
		case !ok:
			if row, started := startedSince(l.d, name, last); started {
				return row, nil, nil // another command started it and removed the request
			}
			res.Outcome, res.Detail, settled = OutcomeNotStarted, startCancelled, true
		case req.State == spawnqueue.StateStopped:
			res.Outcome, settled = OutcomeNotStarted, true
		}
		if err := l.ctx.Err(); err != nil {
			return delegationledger.Record{}, &res, err
		}
		if l.onLook(res, settled) || settled {
			return delegationledger.Record{}, &res, nil
		}
		left := time.Until(l.deadline)
		if left <= 0 || l.look.Err() != nil {
			res.Outcome = OutcomeTimeout
			return delegationledger.Record{}, &res, nil
		}
		if err := sleepCtx(l.ctx, min(l.poll, left)); err != nil {
			return delegationledger.Record{}, &res, err
		}
	}
}

// resolveStart is the request a wait on name follows: the active one; else
// none when a worker of that name is open, which is then the one to wait
// for; else a stopped one.
func resolveStart(d Deps, q *spawnqueue.Queue, name string) (spawnqueue.Request, bool) {
	if q == nil {
		return spawnqueue.Request{}, false
	}
	req, ok, _ := q.Find(name)
	if ok && req.State == spawnqueue.StateStopped {
		if row, err := findRow(d, name); err == nil && row.IsOpen() {
			return spawnqueue.Request{}, false
		}
	}
	return req, ok
}

// bootedRun is the row of run once its worker booted.
func bootedRun(d Deps, run string) (delegationledger.Record, bool) {
	if run == "" {
		return delegationledger.Record{}, false
	}
	row, ok, err := d.Ledger.Get(run)
	if err != nil || !ok {
		return delegationledger.Record{}, false
	}
	return row, claimWord(d, run) == bootBooted
}

// claimWord is the word that holds run's boot, "" when nobody claimed it or
// the claim cannot be read now.
func claimWord(d Deps, run string) string {
	rf, err := d.Store.Run(run)
	if err != nil {
		return ""
	}
	who, _ := bootClaim(rf)
	return who
}

// startedSince is the newest booted run of a request that is gone: a run of
// its name (or, unnamed, of its work item) whose row opened after the request
// was queued. A request that was cancelled has none.
func startedSince(d Deps, name string, req spawnqueue.Request) (delegationledger.Record, bool) {
	recs, _ := d.Ledger.ReadAll()
	for i := len(recs) - 1; i >= 0; i-- {
		r := recs[i]
		mine := r.Name == name || (req.Spec.Name == "" && r.WorkItem == req.Spec.WorkItem)
		if r.Mode == delegationledger.ModeInteractive && mine && !r.Started.Before(req.Enqueued) && claimWord(d, r.ID) == bootBooted {
			return r, true
		}
	}
	return delegationledger.Record{}, false
}

// watchQueued is watchRound for the queued starts: one line when a start
// waits and one when it stopped. It returns how many still wait.
func watchQueued(d Deps, q *spawnqueue.Queue, last map[string]string, finished map[string]bool, emit func(string)) int {
	if q == nil || !q.Pending() {
		return 0
	}
	entries, _ := q.List()
	waiting := 0
	for _, e := range entries {
		if e.Unknown || finished[e.ID] {
			continue
		}
		if e.State == spawnqueue.StateStarted {
			if claimWord(d, e.RunID) == "" {
				waiting++ // typed and not claimed yet; after that its run is what is watched
			}
			continue
		}
		res := WaitResult{Queue: e.ID, Name: e.Spec.Label(), Outcome: OutcomeQueued}
		settled := e.State == spawnqueue.StateStopped
		if settled {
			res.Outcome, res.Detail, finished[e.ID] = OutcomeNotStarted, e.Reason, true
		} else {
			waiting++
		}
		if key := watchKey(res, settled); key != last[e.ID] {
			last[e.ID] = key
			emit(WatchLine(res, settled))
		}
	}
	return waiting
}
