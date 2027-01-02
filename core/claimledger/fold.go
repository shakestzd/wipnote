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
// proposal for a worker that still runs: folding it again repeats the answer
// and changes nothing. Recorded means the host holds every row of the proposal
// as history, so the run folder is no longer the only copy.
type Refusal struct {
	Item, Proposal, Reason string
	Recorded               bool
}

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

func refuse(runDir string, batch holder, reason string, recorded bool) error {
	r := &Refusal{Item: batch.Item, Proposal: batch.Proposal.ID, Reason: reason, Recorded: recorded}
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

// foldItem answers one proposal under the item lock. A finished worker cannot
// propose again, so a refusal that left rows unrecorded is decided once more
// after the run ended (see itemFold).
func (s *Store) foldItem(runDir string, batch holder, p Sharing) (n, closed int, err error) {
	run, q := filepath.Base(runDir), batch.Proposal
	err = s.lockHolders([]string{batch.Item}, func(records map[string]*holder) error {
		h := records[batch.Item]
		state := batch.proposalState(runDir, h.AppliedRuns[run].ID)
		if state.applied {
			return s.repair(*h, nil)
		}
		saved := state.refusal
		if saved != nil && (saved.Recorded || p.RunEnded.IsZero()) {
			return saved
		}
		if err := batch.validProposal(); err != nil {
			return refuse(runDir, batch, err.Error(), false)
		}
		f := &itemFold{s: s, h: h, batch: batch, p: p, run: run, saved: saved}
		refusal, err := f.apply()
		if err != nil {
			return err
		}
		if refusal == "" {
			h.markApplied(runDir, q)
		}
		if refusal == "" || f.changed {
			if err := s.commitOpen(h, p); err != nil {
				return err
			}
		}
		n, closed = f.rows, f.ops
		if refusal != "" {
			return refuse(runDir, batch, refusal, f.recorded)
		}
		return nil
	})
	return n, closed, err
}

// Unsettled reports whether runDir holds a proposal that the host neither
// applied nor recorded as history, or cannot tell. Such a folder must stay.
func (s *Store) Unsettled(runDir string) bool {
	hs, damaged, err := scanHolders(filepath.Join(runDir, DirName))
	if err != nil || len(damaged) > 0 {
		return true
	}
	return slices.ContainsFunc(hs, func(h holder) bool {
		if h.Proposal == nil {
			return true
		}
		host, err := readHolder(holderPath(s.dir, h.Item))
		state := h.proposalState(runDir, host.AppliedRuns[filepath.Base(runDir)].ID)
		if state.refusal != nil && state.refusal.Recorded {
			return false
		}
		return err != nil || !state.applied
	})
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
