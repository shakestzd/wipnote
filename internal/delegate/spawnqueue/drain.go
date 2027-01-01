package spawnqueue

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/sessionmove"
)

// RunState is what a Starter knows about the run of an earlier attempt.
type RunState int

const (
	// RunNone has no ledger row: the start died before it opened one.
	RunNone RunState = iota
	// RunUnbooted has a row, open or closed, and its worker never booted.
	RunUnbooted
	// RunBooted has a worker that booted. The request is done.
	RunBooted
	// RunLost has a row and no run folder left to tell. It counts as booted,
	// so that a start is never repeated on missing evidence.
	RunLost
)

// Kind is what a failed start means for its request.
type Kind int

const (
	// Fail is a failed attempt.
	Fail Kind = iota
	// Wait is a refusal for room: no attempt, and the drain stops there.
	Wait
	// End stops the request with the error as its reason.
	End
)

// Starter starts workers for the queue.
type Starter interface {
	// Refusal says why no worker may start now, or "" when there is room.
	Refusal() string
	NewRunID() string
	RunState(run string) (RunState, error)
	// CloseUnbooted closes a run whose worker never booted, so that a late
	// start line cannot boot it, and reports true when it booted after all.
	CloseUnbooted(ctx context.Context, run string) (booted bool, err error)
	// Start starts the worker of r as run r.RunID and returns once its start
	// line is typed.
	Start(ctx context.Context, r Request) error
	Classify(err error) Kind
}

// Outcomes of one request in one drain.
const (
	OutcomeStarted = "started"
	OutcomeBooted  = "booted"
	OutcomeWaiting = "waiting"
	// OutcomeFailed is a failed start that will be tried again.
	OutcomeFailed  = "failed"
	OutcomeStopped = "stopped"
)

// Event is what a drain did with one request.
type Event struct {
	ID, Name, Run, Outcome, Reason string
	Attempts                       int
}

// Drain starts the waiting requests in order, each exactly once, and stops at
// the first one that has no room. It starts one worker and stops: the load
// guard counts launchers, and a typed start has none until it boots, so the
// next request waits for that boot. After ctx is done it starts nothing. With
// nothing queued it reads one file size. An error means the drain stopped;
// what it reports up to there is saved.
func (q *Queue) Drain(ctx context.Context, s Starter) ([]Event, error) {
	return q.drain(ctx, s, true)
}

// TryDrain is Drain that does not wait for the lock. busy reports that
// another process holds it, which is draining already: nothing was done.
func (q *Queue) TryDrain(ctx context.Context, s Starter) (events []Event, busy bool, err error) {
	events, err = q.drain(ctx, s, false)
	if errors.Is(err, errBusy) {
		return nil, true, nil
	}
	return events, false, err
}

func (q *Queue) drain(ctx context.Context, s Starter, wait bool) ([]Event, error) {
	if !q.Pending() {
		return nil, nil
	}
	var events []Event
	err := q.locked(wait, func(entries *[]Entry, save func() error) error {
		for i := 0; i < len(*entries); i++ {
			e := &(*entries)[i]
			if e.Unknown || e.State == StateStopped {
				continue
			}
			if ctx.Err() != nil {
				return nil
			}
			d := drainer{ctx: ctx, q: q, s: s, r: &e.Request, save: save}
			ev, err := d.step()
			if d.done {
				*entries = append((*entries)[:i], (*entries)[i+1:]...)
				i--
				err = firstErr(err, save())
			}
			if ev.Outcome != "" {
				events = append(events, ev)
			}
			if err != nil || d.full {
				return err
			}
		}
		return nil
	})
	return events, err
}

func firstErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// drainer is one request in one drain. done removes the request; full ends
// the drain because there is no room.
type drainer struct {
	ctx        context.Context
	q          *Queue
	s          Starter
	r          *Request
	save       func() error
	done, full bool
}

func (d *drainer) event(outcome string) Event {
	return Event{ID: d.r.ID, Name: d.r.Spec.Label(), Run: d.r.RunID, Outcome: outcome, Reason: d.r.Reason, Attempts: d.r.Attempts}
}

// step settles an earlier attempt, then starts the worker when there is room.
func (d *drainer) step() (Event, error) {
	settled, err := d.settle()
	if err != nil || !settled {
		return Event{}, err
	}
	if d.done {
		return d.event(OutcomeBooted), nil
	}
	if d.r.State == StateStopped {
		return d.event(OutcomeStopped), d.save()
	}
	if why := d.s.Refusal(); why != "" {
		d.r.Reason, d.full = why, true
		return d.event(OutcomeWaiting), d.save()
	}
	if d.pastDeadline() { // the load guard took time
		return Event{}, nil
	}
	return d.start()
}

// pastDeadline reports that the caller's context is done, and ends the drain.
func (d *drainer) pastDeadline() bool {
	d.full = d.full || d.ctx.Err() != nil
	return d.ctx.Err() != nil
}

// closeUnbooted closes the attempt's run, which never booted. A close that
// finds a reason to end the request stops it with that reason.
func (d *drainer) closeUnbooted() (booted bool, err error) {
	booted, err = d.s.CloseUnbooted(d.ctx, d.r.RunID)
	if err != nil && d.s.Classify(err) == End {
		d.r.RunID, d.r.State, d.r.Reason = "", StateStopped, err.Error()
		return false, nil
	}
	return booted, err
}

// settle ends the attempt that r.RunID names and reports false while its
// start line may still run. A run that booted makes the request done; one that
// never booted is closed and counts as a failed attempt.
func (d *drainer) settle() (bool, error) {
	r := d.r
	if r.RunID == "" {
		return true, nil
	}
	state, err := d.s.RunState(r.RunID)
	if err != nil {
		return false, err
	}
	if state == RunUnbooted {
		if r.State == StateStarted && d.q.now().Sub(r.Typed) < BootGrace {
			d.full = true // its launcher is not counted yet: nothing else starts
			return false, nil
		}
		booted, err := d.closeUnbooted()
		if err != nil || r.State == StateStopped {
			return err == nil, err
		}
		if !booted {
			d.failed(fmt.Sprintf("run %s never booted", r.RunID))
			return true, nil
		}
	}
	d.done = state != RunNone
	return true, nil
}

// failed counts a failed attempt and stops the request at the limit.
func (d *drainer) failed(why string) {
	r := d.r
	r.Attempts++
	r.RunID, r.State, r.Reason = "", StateWaiting, why
	if r.Attempts >= MaxAttempts {
		r.State = StateStopped
		r.Reason = fmt.Sprintf("stopped after %d failed starts: %s", r.Attempts, why)
	}
}

// start saves a run id, then starts the worker as that run.
func (d *drainer) start() (Event, error) {
	r := d.r
	if r.RunID == "" {
		r.RunID = d.s.NewRunID()
	}
	r.State = StateWaiting
	// A switch may have stopped after writing its intent, before rewriting the queue.
	routes, err := sessionmove.Read(filepath.Dir(d.q.Dir()))
	if err != nil {
		return Event{}, err
	}
	if m := sessionmove.Destination(routes, r.Spec.CallerSession); m.To != "" {
		r.Reassign(m.To, m.ID)
	}
	if err := d.save(); err != nil || d.pastDeadline() {
		return Event{}, err
	}
	if err := d.s.Start(d.ctx, *r); err != nil {
		return d.refused(err, d.ctx.Err() != nil)
	}
	r.State, r.Typed, r.Reason, d.full = StateStarted, d.q.now(), "", true
	return d.event(OutcomeStarted), d.save()
}

// refused records a start that returned an error. A row the start left behind
// is closed first, so the next attempt begins with a new run id. A start that
// its caller cut short (a timeout, an interrupt) is no attempt.
func (d *drainer) refused(startErr error, cut bool) (Event, error) {
	r := d.r
	state, err := d.s.RunState(r.RunID)
	if err != nil {
		return Event{}, err
	}
	booted := state == RunBooted || state == RunLost
	if state == RunUnbooted {
		if booted, err = d.closeUnbooted(); err != nil {
			return Event{}, err
		}
	}
	if booted {
		d.done = true
		return d.event(OutcomeBooted), nil
	}
	if r.State == StateStopped {
		return d.event(OutcomeStopped), d.save()
	}
	outcome, kind := OutcomeWaiting, d.s.Classify(startErr)
	if cut {
		kind = Wait
	}
	switch kind {
	case Wait:
		r.RunID, r.Reason, d.full = "", startErr.Error(), true
	case End:
		r.RunID, r.State, r.Reason = "", StateStopped, startErr.Error()
	default:
		d.failed(startErr.Error())
		outcome, d.full = OutcomeFailed, true // it is tried again before the next request starts
	}
	if r.State == StateStopped {
		outcome = OutcomeStopped
	}
	return d.event(outcome), d.save()
}

// Cancel removes a request: the one with that exact id, else the active one
// of that worker name as it is displayed, else a stopped one of that name. A
// run of it that never booted is closed first. started reports that its
// worker booted: the request is gone and the worker is stopped with delegate
// stop.
func (q *Queue) Cancel(ctx context.Context, key string, s Starter) (r Request, started bool, err error) {
	err = q.locked(true, func(entries *[]Entry, save func() error) error {
		i := resolve(*entries, key, true)
		if i < 0 {
			return fmt.Errorf("%w: %s", ErrNoRequest, key)
		}
		if (*entries)[i].Unknown {
			return ErrUnknown
		}
		r = (*entries)[i].Request
		if started, err = closeRun(ctx, s, r.RunID); err != nil {
			return err
		}
		*entries = append((*entries)[:i], (*entries)[i+1:]...)
		return save()
	})
	return r, started, err
}

// closeRun closes the run of a request that is being cancelled and reports
// whether its worker booted.
func closeRun(ctx context.Context, s Starter, run string) (bool, error) {
	if run == "" {
		return false, nil
	}
	state, err := s.RunState(run)
	if err != nil || state != RunUnbooted {
		return state == RunBooted || state == RunLost, err
	}
	booted, err := s.CloseUnbooted(ctx, run)
	if err != nil && s.Classify(err) == End {
		return false, nil // the run is closed; what it left is the reason a drain would stop on
	}
	return booted, err
}
