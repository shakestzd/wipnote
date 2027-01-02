package claimledger

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

// A worker publishes its changes and the host version it observed together.
// Each write replaces the last one and repeats its content, so Prior names the
// forms of this proposal that the host may already have applied.
type proposal struct {
	ID     string
	Prior  []string `json:",omitempty"`
	Base   uint64
	Closes []PendingClose
}

// applied is the host's record of the last proposal it applied for one run.
type applied struct {
	ID      string
	Version uint64
	Closes  int
}

func (q *proposal) renew() {
	if q.ID != "" {
		q.Prior = append(q.Prior, q.ID)
	}
	q.ID = NewEpisodeID()
}

// current reports whether the host is where the worker saw it, or has moved
// only by applying an earlier form of this proposal.
func (q *proposal) current(h *holder, run string) bool {
	a := h.AppliedRuns[run]
	return q.Base == h.Version || a.Version == h.Version && slices.Contains(q.Prior, a.ID)
}

// A refusal can still need an audit write. Keep it separate from an applied proposal.
type proposalStatus struct {
	applied bool
	refusal *Refusal
}

func (batch holder) proposalState(runDir, appliedID string) proposalStatus {
	if batch.Proposal == nil {
		return proposalStatus{}
	}
	if batch.Proposal.ID == appliedID {
		return proposalStatus{applied: true}
	}
	return proposalStatus{refusal: savedRefusal(runDir, batch.Item, batch.Proposal.ID)}
}

// baseProposal reads the host's holder again before every worker write. A
// settled or stale proposal restarts from the host's current version. One the
// host has not applied keeps its rows, so the worker's history is not lost.
func (s *Store) baseProposal(h *holder) error {
	host, err := s.hostHolder(h.Item)
	if err != nil {
		return err
	}
	h.host = &host
	runDir := filepath.Dir(s.shardDir())
	run, q := filepath.Base(runDir), h.Proposal
	state := h.proposalState(runDir, host.AppliedRuns[run].ID)
	switch {
	case q == nil || state.applied:
		h.Proposal, h.Closed = &proposal{Base: host.Version}, nil
	case q.current(&host, run) && state.refusal == nil:
		return nil
	default:
		h.Proposal = &proposal{Base: host.Version, Closes: q.boundedCloses()}
		h.rebased = true
	}
	kept := h.Active[:0]
	for _, e := range h.Active {
		ended, err := s.endedOnHost(&host, e)
		if err != nil {
			return err
		}
		if !ended {
			kept = append(kept, e)
		}
	}
	h.Active = kept
	return nil
}

// boundedCloses keeps a completion from ending claims that began after it.
func (q *proposal) boundedCloses() []PendingClose {
	out := slices.Clone(q.Closes)
	for i := range out {
		if out[i].StartedBy.IsZero() {
			out[i].StartedBy = out[i].EndedAt
		}
	}
	return out
}

// hostHolder is the host's decision on one item. Before migration a worker
// reads the legacy rows, then looks for the holder again, so a concurrent host
// migration wins.
func (s *Store) hostHolder(item string) (holder, error) {
	path := holderPath(s.dir, item)
	h, err := readHolder(path)
	if !errors.Is(err, os.ErrNotExist) {
		return h, err
	}
	none := holder{Item: item}
	if _, err := os.Stat(filepath.Join(s.dir, ".holders-ready")); err == nil {
		return none, nil
	}
	legacy, err := legacyHolders(s.dir)
	if err != nil {
		return none, err
	}
	return s.holderOrLegacy(item, legacy)
}

// Only an absent holder permits fallback to a legacy claim.
func (s *Store) holderOrLegacy(item string, legacy map[string]holder) (holder, error) {
	if h, err := readHolder(holderPath(s.dir, item)); !errors.Is(err, os.ErrNotExist) {
		return h, err
	}
	if old, ok := legacy[item]; ok {
		old.Version = 1
		return old, nil
	}
	return holder{Item: item}, nil
}

// endedOnHost reports whether the host already recorded an end for e.
func (s *Store) endedOnHost(h *holder, e Episode) (bool, error) {
	same := func(row Episode) bool { return row.ID == e.ID && !row.IsOpen() }
	if slices.ContainsFunc(h.Closed, same) {
		return true, nil
	}
	rows, err := readShard(filepath.Join(s.dir, shardPrefix+slugify(e.RootSessionID)+".html"))
	return slices.ContainsFunc(rows, same), err
}

// overlayPending adds a worker's own proposed rows to the host's decisions.
// Once the host applied or refused the proposal only its decision counts.
func (s *Store) overlayPending(byID map[string]Episode, hosts []holder, root string) error {
	own, ok := ownDir(s.wipnoteDir)
	if !ok {
		return nil
	}
	mine, err := holdersIn(own)
	if err != nil {
		return err
	}
	runDir := filepath.Dir(own)
	settled := map[string]string{}
	for _, h := range hosts {
		settled[h.Item] = h.AppliedRuns[filepath.Base(runDir)].ID
	}
	for _, h := range mine {
		state := h.proposalState(runDir, settled[h.Item])
		if h.Proposal == nil || state.applied || state.refusal != nil {
			continue
		}
		for _, e := range append(h.Active, h.Closed...) {
			_, known := byID[e.ID]
			if root != "" && e.RootSessionID != root || known && e.IsOpen() {
				continue
			}
			e.Pending = true
			byID[e.ID] = e
		}
	}
	return nil
}

// Refused lists this worker's proposals that the host refused and that the
// worker has not replaced yet. It is empty outside a container worker.
func (s *Store) Refused() []Refusal {
	own, ok := ownDir(s.wipnoteDir)
	if !ok || !containerwrite.Active() {
		return nil
	}
	mine, _ := holdersIn(own)
	var out []Refusal
	for _, h := range mine {
		if h.Proposal == nil {
			continue
		}
		if r := savedRefusal(filepath.Dir(own), h.Item, h.Proposal.ID); r != nil {
			out = append(out, *r)
		}
	}
	return out
}
