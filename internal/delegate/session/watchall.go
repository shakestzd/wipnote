package session

import (
	"context"
	"fmt"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
)

// WatchNone is the only line of a watch over no live workers.
const WatchNone = "watch: no live delegate workers; spawn one, then run delegate watch again"

// WatchAll is Watch over every open interactive worker at once: one line per
// worker state change, the same key=value lines, and workers spawned later
// join on the next poll, as do queued starts (state=queued until they start). A worker that settles (anything but asks) prints its
// line and is no longer watched. The watch ends when none is left to watch or
// at the timeout, whose result carries exit status 124. Switched workers record delivery.
func WatchAll(ctx context.Context, d Deps, o WaitOptions, emit func(line string)) (WaitResult, error) {
	return WatchTo(ctx, d, "", o, func(line string) error { emit(line); return nil })
}

func watchAll(ctx context.Context, d Deps, o WaitOptions, out watchOutput) (WaitResult, error) {
	if o.Timeout <= 0 {
		return WaitResult{}, ErrNoTimeout
	}
	poll := o.Poll
	if poll <= 0 {
		poll = DefaultWaitPoll
	}
	deadline := time.Now().Add(o.Timeout)
	look, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	last, finished, tick := map[string]string{}, map[string]bool{}, newTicker(o)
	for first := true; ; first = false {
		if stop, err := watchHandedOff(d); stop || err != nil {
			return WaitResult{Outcome: OutcomeStopped}, err
		}
		tick.run(look)
		watched, err := watchRound(look, d, last, finished, out)
		if err == nil {
			watched += watchQueued(d, o.Starts, last, finished, func(line string) {
				if err == nil {
					err = out.lines(line)
				}
			})
		}
		if err != nil {
			return WaitResult{}, err
		}
		if err := ctx.Err(); err != nil {
			return WaitResult{}, err
		}
		if watched == 0 {
			if first {
				err = out.lines(WatchNone)
			}
			return WaitResult{Outcome: OutcomeStopped}, err
		}
		left := time.Until(deadline)
		if left <= 0 || look.Err() != nil {
			return WaitResult{Outcome: OutcomeTimeout}, out.lines(fmt.Sprintf("state=timeout workers=%d", watched), WatchRerun)
		}
		if err := sleepCtx(ctx, min(poll, left)); err != nil {
			return WaitResult{}, err
		}
	}
}

// watchRound looks at every open worker not yet finished once, emitting the
// lines that changed, and returns how many are still watched.
func watchRound(ctx context.Context, d Deps, last map[string]string, finished map[string]bool, out watchOutput) (int, error) {
	recs, err := d.Ledger.ReadAll()
	if err != nil {
		return 0, err
	}
	watched := 0
	for _, r := range recs {
		if !r.IsOpen() {
			// An older version closed this row without tracking its notice.
			if !r.NoticeDue && r.NotifiedTask == "" && r.SwitchID == "" {
				continue
			}
			task := r.ID
			if t, ok := newestTask(d.Store, r.Name, r.ID); ok {
				task = t.msg.ID
			}
			if r.NotifiedTask == task {
				continue
			}
		}
		if r.Mode != delegationledger.ModeInteractive || finished[r.ID] {
			continue
		}
		res, settled := waitOnce(ctx, d, r.ID, r.Name)
		if ctx.Err() != nil {
			settled = false
		}
		if key := watchKey(res, settled); key != last[r.ID] {
			last[r.ID] = key
			if err := out.worker(res, settled); err != nil {
				return 0, err
			}
		}
		if settled && res.Outcome != OutcomeAsks {
			finished[r.ID] = true
			continue
		}
		watched++
	}
	return watched, nil
}
