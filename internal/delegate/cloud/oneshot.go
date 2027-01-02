package cloud

import (
	"context"
	"errors"
	"fmt"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/session"
)

// Review runs one review to its end and returns the answer with anything the
// session left on GitHub, also when it failed.
func (svc *Service) Review(ctx context.Context, q WorkerRequest) (Collection, error) {
	q.Review = true
	row, _, err := svc.Start(ctx, q)
	if err != nil {
		return Collection{}, err
	}
	return svc.finish(ctx, row, func(string) error { return nil })
}

// finish waits for a one-shot run, collects it, lets accept judge the answer and
// closes the row in every case. A cancelled wait is cleaned up too.
func (svc *Service) finish(ctx context.Context, row delegationledger.Record, accept func(body string) error) (Collection, error) {
	waitErr := svc.await(ctx, row)
	ctx = context.WithoutCancel(ctx)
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
	return out, errors.Join(err, svc.end(row.ID, code))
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
