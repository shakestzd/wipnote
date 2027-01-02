package cloud

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// Review runs one review to its end and returns the answer with anything the
// session left on GitHub, also when it failed.
func (svc *Service) Review(ctx context.Context, q WorkerRequest) (Collection, error) {
	q.kind, q.oneShot = kindReview, true
	row, _, err := svc.Start(ctx, q)
	if err != nil {
		return Collection{}, err
	}
	return svc.finish(ctx, row, func(string) error { return nil })
}

// cleanupTime is how long a cancelled one-shot run may take to collect.
const cleanupTime = 30 * time.Second

// cleanup is the context for the work after a wait. It outlives ctx by
// cleanupTime, and ends at once when Abort closes.
func (svc *Service) cleanup(ctx context.Context) (context.Context, context.CancelFunc) {
	out, cancel := context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		defer cancel()
		select {
		case <-ctx.Done():
		case <-svc.Abort:
			return
		case <-out.Done():
			return
		}
		timer := time.NewTimer(cleanupTime)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-svc.Abort:
		case <-out.Done():
		}
	}()
	return out, cancel
}

// finish waits for a one-shot run, collects it, lets accept judge the answer and
// closes the row in every case. A cancelled wait is cleaned up too.
func (svc *Service) finish(ctx context.Context, row delegationledger.Record, accept func(body string) error) (Collection, error) {
	waitErr := svc.await(ctx, row)
	if ctx.Err() != nil {
		waitErr = fmt.Errorf("%w: the wait was stopped. The cloud session may still run. Look for it in %s at %s", waitErr, row.Harness, sessionPage(row.Harness, Session{}))
	}
	ctx, stop := svc.cleanup(ctx)
	defer stop()
	_, haltErr := svc.adapter(row.Harness).Halt(row.ID)
	_, out, err := Gather(ctx, svc.Deps.Store, row.ID, row.Harness == "claude")
	if waitErr != nil && errors.Is(err, ErrPending) {
		err = nil // the wait's own error says why there is no report
	}
	err = errors.Join(waitErr, haltErr, err)
	if waitErr == nil {
		err = errors.Join(err, accept(out.Body))
	}
	code := 0
	if err != nil {
		code = 1
	}
	err = errors.Join(err, svc.end(row.ID, code))
	svc.disown(row.ID)
	return out, err
}

func (svc *Service) await(ctx context.Context, r delegationledger.Record) error {
	res, err := session.Wait(ctx, svc.Deps, r.Name, session.WaitOptions{Timeout: session.DefaultWatchTimeout})
	if err != nil {
		return err
	}
	if res.Outcome != session.OutcomeDone {
		return fmt.Errorf("cloud worker %s: %s %s", r.Name, res.Outcome, res.Detail)
	}
	return nil
}
