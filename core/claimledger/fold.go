package claimledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/filelock"
)

// Refusal is the host's answer to a proposal it did not apply. The host saves
// it in the worker's run folder, where the worker reads it. It settles the
// proposal: folding it again repeats the answer and changes nothing.
type Refusal struct{ Item, Proposal, Reason string }

func (r *Refusal) Error() string {
	return fmt.Sprintf("claim proposal for %s refused: %s", r.Item, r.Reason)
}

// OnlyRefusals reports whether every error in err is a Refusal, so that
// nothing in it is worth a retry. It is true for nil.
func OnlyRefusals(err error) bool {
	switch e := err.(type) {
	case nil, *Refusal:
		return true
	case interface{ Unwrap() []error }:
		return !slices.ContainsFunc(e.Unwrap(), func(e error) bool { return !OnlyRefusals(e) })
	case interface{ Unwrap() error }:
		return e.Unwrap() != nil && OnlyRefusals(e.Unwrap())
	}
	return false
}

func refusalPath(runDir, item string) string {
	return filepath.Join(runDir, DirName, "refused-"+slugify(item)+".json")
}

// savedRefusal is the host's refusal of exactly this proposal, or nil.
func savedRefusal(runDir, item, proposal string) *Refusal {
	var r Refusal
	data, err := os.ReadFile(refusalPath(runDir, item))
	if err != nil || json.Unmarshal(data, &r) != nil || r.Item != item || r.Proposal != proposal {
		return nil
	}
	return &r
}

func refuse(runDir string, batch holder, reason string) error {
	r := &Refusal{Item: batch.Item, Proposal: batch.Proposal.ID, Reason: reason}
	data, err := json.Marshal(r)
	if err == nil {
		err = filelock.WriteFileAtomic(refusalPath(runDir, r.Item), data, 0600)
	}
	if err != nil {
		return fmt.Errorf("%s; not saved for the worker: %w", r.Error(), err)
	}
	return r
}

func (p Sharing) foldable() bool { return !p.Restore && p.Restart == "" && p.After == nil }

// FoldProposals applies each proposal in a worker's run folder, or refuses it.
// Only the host authorizes sharing and publishes ownership, under the item
// lock. One refused item never holds back another; the error joins them all.
func (s *Store) FoldProposals(runDir string, policy Sharing) (int, int, error) {
	if containerwrite.Active() {
		return 0, 0, ErrContainerWorker
	}
	if !policy.foldable() {
		return 0, 0, errors.New("unsupported fold policy")
	}
	hs, damaged, err := scanHolders(filepath.Join(runDir, DirName))
	err = errors.Join(append(damaged, err)...)
	n, closed := 0, 0
	for _, batch := range hs {
		if batch.Proposal == nil || batch.Proposal.ID == "" {
			err = errors.Join(err, fmt.Errorf("unversioned proposal for %s", batch.Item))
			continue
		}
		changed, c, issue := s.foldItem(runDir, batch, policy)
		n += changed
		closed += c
		err = errors.Join(err, issue)
	}
	return n, closed, err
}

func (s *Store) foldItem(runDir string, batch holder, p Sharing) (n, closed int, err error) {
	run, q := filepath.Base(runDir), batch.Proposal
	err = s.lockHolders([]string{batch.Item}, func(records map[string]*holder) error {
		h := records[batch.Item]
		last := h.AppliedRuns[run]
		if last.ID == q.ID {
			return s.repair(*h, nil)
		}
		if r := savedRefusal(runDir, batch.Item, q.ID); r != nil {
			return r
		}
		if !q.current(h, run) {
			return refuse(runDir, batch, fmt.Sprintf("stale: proposed at version %d, host version %d", q.Base, h.Version))
		}
		if err := s.prepare(h); err != nil {
			return err
		}
		ops := q.Closes
		if slices.Contains(q.Prior, last.ID) {
			ops = ops[min(last.Closes, len(ops)):] // applied with the earlier form
		}
		if err := h.completeProposed(ops); err != nil {
			return refuse(runDir, batch, err.Error())
		}
		rows, refusal, err := s.foldRows(h, batch, p)
		if err != nil {
			return err
		}
		if refusal != "" {
			return refuse(runDir, batch, refusal)
		}
		h.markApplied(runDir, q)
		if err := s.commitOpen(h, p); err != nil {
			return err
		}
		n, closed = rows, len(ops)
		return nil
	})
	return n, closed, err
}

// markApplied also forgets runs whose folders are gone: they cannot fold again.
func (h *holder) markApplied(runDir string, q *proposal) {
	maps.DeleteFunc(h.AppliedRuns, func(run string, _ applied) bool {
		_, err := os.Stat(filepath.Join(filepath.Dir(runDir), run))
		return errors.Is(err, os.ErrNotExist)
	})
	if h.AppliedRuns == nil {
		h.AppliedRuns = map[string]applied{}
	}
	h.AppliedRuns[filepath.Base(runDir)] = applied{ID: q.ID, Version: h.Version + 1, Closes: len(q.Closes)}
}

func (h *holder) completeProposed(ops []PendingClose) error {
	for _, op := range ops {
		if op.WorkItemID != h.Item || !op.Outcome.valid() {
			return errors.New("invalid proposed completion")
		}
		for i := len(h.Active) - 1; i >= 0; i-- {
			if op.StartedBy.IsZero() || !h.Active[i].StartedAt.After(op.StartedBy) {
				h.finish(i, op.Outcome, op.EndedAt, "")
			}
		}
	}
	return nil
}

// foldRows applies the worker's rows to h in memory. A non-empty refusal says
// why the whole proposal must not be published.
func (s *Store) foldRows(h *holder, batch holder, p Sharing) (n int, refusal string, err error) {
	for _, e := range append(batch.Closed, batch.Active...) {
		if e.WorkItemID != h.Item || e.RootSessionID == "" {
			return 0, "invalid folded item or root", nil
		}
		if err := e.Validate(); err != nil {
			return 0, err.Error(), nil
		}
		ended, err := s.endedOnHost(h, e)
		if err != nil {
			return 0, "", err
		}
		i := slices.IndexFunc(h.Active, func(a Episode) bool { return a.ID == e.ID })
		if ended || i >= 0 && e.IsOpen() {
			continue // the host already holds this row
		}
		n++
		switch {
		case i >= 0:
			h.finish(i, e.Outcome, e.EndedAt, e.SwitchID)
		case !e.IsOpen():
			h.Closed = append(h.Closed, e)
		default:
			reasons := s.permissions(h.Active, h.Item, e.RootSessionID, []Sharing{p})
			if reasons == nil {
				return 0, fmt.Sprintf("held by session %s, with no sharing reason for session %s", h.Root, e.SessionID), nil
			}
			h.add(e, h.replaceOwners(e, p, reasons))
		}
	}
	return n, "", nil
}
