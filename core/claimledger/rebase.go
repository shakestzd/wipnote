package claimledger

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// itemFold decides one proposal against the host's current holder. The ends a
// worker reports are history and can never make an owner, so they apply at any
// version, by episode ID. Only a start needs the host's permission. A start of
// a run that ended, which the host refused or whose version moved, is recorded
// as ended: nobody is left to hold the item.
type itemFold struct {
	s     *Store
	h     *holder
	batch holder
	p     Sharing
	run   string
	saved *Refusal // the host's earlier answer, when it left rows unrecorded

	rows, ops int
	changed   bool // h has something to publish
	recorded  bool // the host holds every row once h is published
}

// apply changes f.h in memory. A non-empty refusal says why the starts, or a
// completion that came too late, do not count.
func (f *itemFold) apply() (refusal string, err error) {
	q := f.batch.Proposal
	moved, held := !q.current(f.h, f.run), len(f.h.Active) > 0
	stale := ""
	if moved {
		stale = fmt.Sprintf("stale: proposed at version %d, host version %d; ", q.Base, f.h.Version)
	}
	if err := f.s.prepare(f.h); err != nil {
		return "", err
	}
	missed := f.complete(moved)
	if err := f.ends(); err != nil {
		return "", err
	}
	starts, err := f.unknown(f.batch.Active)
	if err != nil {
		return "", err
	}
	ended := !f.p.RunEnded.IsZero()
	switch {
	case len(starts) == 0 && missed:
		refusal = stale + "the item has a newer claim than the completion"
	case len(starts) == 0:
	case f.saved != nil:
		refusal = f.saved.Reason
	case moved && ended:
		refusal = stale + "the claim was still open"
	case moved && !held:
		refusal = stale + "the item was claimed and released since"
	default:
		if refusal = f.start(starts); refusal != "" {
			refusal = stale + refusal
		}
	}
	f.recorded = len(starts) == 0 || ended
	if refusal != "" && ended && len(starts) > 0 {
		f.expire(starts)
		refusal += "; the worker ended, so the host kept its claim as history"
	}
	return refusal, nil
}

// complete applies the proposed completions and reports whether they missed:
// the host moved and holds only claims that began after the completion.
func (f *itemFold) complete(moved bool) (missed bool) {
	q := f.batch.Proposal
	ops := q.Closes
	if moved {
		ops = q.boundedCloses()
	}
	if last := f.h.AppliedRuns[f.run]; slices.Contains(q.Prior, last.ID) {
		ops = ops[min(last.Closes, len(ops)):] // applied with the earlier form
	}
	before := len(f.h.Closed)
	for _, op := range ops {
		for i := len(f.h.Active) - 1; i >= 0; i-- {
			if op.StartedBy.IsZero() || !f.h.Active[i].StartedAt.After(op.StartedBy) {
				f.h.finish(i, op.Outcome, op.EndedAt, "")
			}
		}
	}
	f.ops = len(ops)
	ended := len(f.h.Closed) > before
	f.changed = f.changed || ended
	return moved && len(ops) > 0 && !ended && len(f.h.Active) > 0
}

// ends records each ended row the host does not hold yet.
func (f *itemFold) ends() error {
	for _, e := range f.batch.Closed {
		ended, err := f.s.endedOnHost(f.h, e)
		if err != nil {
			return err
		}
		if ended {
			continue
		}
		if i := f.h.activeIndex(e.ID); i >= 0 {
			f.h.finish(i, e.Outcome, e.EndedAt, e.SwitchID)
		} else {
			f.h.Closed = append(f.h.Closed, e)
		}
		f.rows++
		f.changed = true
	}
	return nil
}

// unknown returns the started rows that the host neither holds nor ended.
func (f *itemFold) unknown(rows []Episode) ([]Episode, error) {
	var out []Episode
	for _, e := range rows {
		ended, err := f.s.endedOnHost(f.h, e)
		if err != nil {
			return nil, err
		}
		if !ended && f.h.activeIndex(e.ID) < 0 {
			out = append(out, e)
		}
	}
	return out, nil
}

// start opens every row or, when it returns a refusal, none of them.
func (f *itemFold) start(rows []Episode) (refusal string) {
	h := *f.h
	h.Active, h.Closed, h.Sharers = slices.Clone(h.Active), slices.Clone(h.Closed), maps.Clone(h.Sharers)
	for _, e := range rows {
		reasons := f.s.permissions(h.Active, h.Item, e.RootSessionID, []Sharing{f.p})
		if reasons == nil {
			return fmt.Sprintf("held by session %s, with no sharing reason for session %s", h.Root, e.SessionID)
		}
		// A session resumed in a new run folder can start an item it still
		// holds through its old one. Its newest claim replaces the other.
		if i := latestOpen(h.Active, e.SessionID, e.AgentID, &h.Item); i >= 0 {
			if at := h.Active[i].StartedAt; at.After(e.StartedAt) {
				e.EndedAt, e.Outcome = at, OutcomeReleased
				h.Closed = append(h.Closed, e)
				continue
			}
			h.finish(i, OutcomeReleased, e.StartedAt, "")
		}
		h.add(e, h.replaceOwners(e, f.p, reasons))
	}
	*f.h = h
	f.rows += len(rows)
	return ""
}

// expire records the starts of a worker that ended without reporting an end.
func (f *itemFold) expire(rows []Episode) {
	for _, e := range rows {
		e.EndedAt, e.Outcome = f.p.RunEnded.UTC(), OutcomeExpired
		if e.EndedAt.Before(e.StartedAt) {
			e.EndedAt = e.StartedAt
		}
		f.h.Closed = append(f.h.Closed, e)
	}
	f.rows += len(rows)
	f.changed = true
}

func (h *holder) activeIndex(id string) int {
	return slices.IndexFunc(h.Active, func(e Episode) bool { return e.ID == id })
}

// validProposal rejects a proposal that the host could not record.
func (h *holder) validProposal() error {
	for _, op := range h.Proposal.Closes {
		if op.WorkItemID != h.Item || !op.Outcome.valid() {
			return errors.New("invalid proposed completion")
		}
	}
	for _, e := range slices.Concat(h.Closed, h.Active) {
		if e.WorkItemID != h.Item || e.RootSessionID == "" {
			return errors.New("invalid folded item or root")
		}
		if err := e.Validate(); err != nil {
			return err
		}
	}
	return nil
}
