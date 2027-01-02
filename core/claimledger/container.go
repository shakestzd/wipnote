package claimledger

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

// ErrContainerWorker refuses a claim-ledger pass that rewrites shared shards
// (reconcile, archive, the host merge) inside a container worker.
var ErrContainerWorker = errors.New("claimledger: a container worker does not write the shared claim shards")

// A worker publishes its changes and the host version it observed together.
type proposal struct {
	ID     string
	Base   uint64
	Closes []PendingClose
}

func (s *Store) baseProposal(h *holder) error {
	hosts, err := s.holders()
	if err != nil {
		return err
	}
	h.host = &holder{Item: h.Item}
	for i := range hosts {
		if hosts[i].Item == h.Item {
			h.host = &hosts[i]
			break
		}
	}
	if h.Proposal == nil || (h.host.Applied == h.Proposal.ID && h.host.Version == h.Proposal.Base+1) {
		h.Proposal = &proposal{Base: h.host.Version}
		h.Closed = nil
	}
	return nil
}

// PendingClose is a completion's close of work-item episodes in shards the
// worker does not own, for the host to apply (CloseWorkItem's arguments).
type PendingClose struct {
	WorkItemID string    `json:"work_item"`
	Outcome    Outcome   `json:"outcome"`
	EndedAt    time.Time `json:"ended_at"`
	StartedBy  time.Time `json:"started_by,omitzero"`
}

// ownDir is a container worker's own claims folder; ok is false elsewhere.
func ownDir(wipnoteDir string) (string, bool) {
	if !containerwrite.Active() {
		return "", false
	}
	run, err := containerwrite.RunDir(wipnoteDir)
	if err != nil {
		return "", false
	}
	return filepath.Join(run, DirName), true
}

// shardDir is where this process writes a root session's shard.
func (s *Store) shardDir() string {
	if d, ok := ownDir(s.wipnoteDir); ok {
		return d
	}
	return s.dir
}

// ReadPendingCloses reads the pending closes in a worker's run folder.
func ReadPendingCloses(runDir string) ([]PendingClose, error) {
	var out []PendingClose
	hs, err := holdersIn(filepath.Join(runDir, DirName))
	for _, h := range hs {
		if h.Proposal != nil {
			out = append(out, h.Proposal.Closes...)
		}
	}
	return out, err
}

// MergeOwnShard applies a host-supplied batch with one decision per item.
func (s *Store) MergeOwnShard(name string, own []Episode, sharing ...Sharing) (int, error) {
	if containerwrite.Active() {
		return 0, ErrContainerWorker
	}
	if name != filepath.Base(name) || !strings.HasPrefix(name, shardPrefix) || !strings.HasSuffix(name, ".html") {
		return 0, fmt.Errorf("invalid claim shard %q", name)
	}
	var policy Sharing
	if len(sharing) > 0 {
		policy = sharing[0]
	}
	if len(sharing) > 1 || !policy.foldable() {
		return 0, errors.New("unsupported fold policy")
	}
	batches := map[string]holder{}
	for _, e := range own {
		if e.RootSessionID == "" {
			e.RootSessionID = e.SessionID
		}
		if filepath.Base(s.ShardPath(e.RootSessionID)) != name {
			return 0, errors.New("claim root differs from folded shard")
		}
		h := batches[e.WorkItemID]
		h.Item = e.WorkItemID
		if e.IsOpen() {
			h.Active = append(h.Active, e)
		} else {
			h.Closed = append(h.Closed, e)
		}
		batches[h.Item] = h
	}
	n := 0
	for _, batch := range batches {
		changed, _, err := s.foldItem(batch, policy)
		if err != nil {
			return n, err
		}
		n += changed
	}
	return n, nil
}

func (p Sharing) foldable() bool { return !p.Restore && p.Restart == "" && p.After == nil }

// FoldProposals rejects outdated decisions independently. Only the host
// authorizes sharing and publishes ownership under the item lock.
func (s *Store) FoldProposals(runDir string, policy Sharing) (int, int, error) {
	if containerwrite.Active() {
		return 0, 0, ErrContainerWorker
	}
	if !policy.foldable() {
		return 0, 0, errors.New("unsupported fold policy")
	}
	hs, err := holdersIn(filepath.Join(runDir, DirName))
	n, closed := 0, 0
	for _, batch := range hs {
		if batch.Proposal == nil || batch.Proposal.ID == "" {
			err = errors.Join(err, fmt.Errorf("unversioned proposal for %s", batch.Item))
			continue
		}
		changed, c, issue := s.foldItem(batch, policy)
		n += changed
		closed += c
		err = errors.Join(err, issue)
	}
	return n, closed, err
}

func (s *Store) foldItem(batch holder, p Sharing) (int, int, error) {
	n, closed := 0, 0
	err := s.lockHolders([]string{batch.Item}, func(records map[string]*holder) error {
		h := records[batch.Item]
		if q := batch.Proposal; q != nil {
			if h.Applied == q.ID {
				return s.repair(*h, nil)
			}
			if q.Base != h.Version {
				return fmt.Errorf("stale claim proposal for %s at version %d, host version %d", batch.Item, q.Base, h.Version)
			}
			h.Applied = q.ID
		}
		previous := h.Closed
		if err := s.prepare(h); err != nil {
			return err
		}
		if q := batch.Proposal; q != nil {
			if err := h.completeProposed(q.Closes); err != nil {
				return err
			}
			closed = len(q.Closes)
		}
		var err error
		n, err = s.foldRows(h, batch, p, previous)
		if err != nil {
			return err
		}
		if n+closed == 0 {
			return nil
		}
		return s.commitOpen(h, p)
	})
	return n, closed, err
}

func (h *holder) foldEpisode(e Episode, p Sharing, reasons map[string]string) bool {
	for i, a := range h.Active {
		if a.ID != e.ID {
			continue
		}
		if e.IsOpen() {
			return false
		}
		h.finish(i, e.Outcome, e.EndedAt, e.SwitchID)
		return true
	}
	if !e.IsOpen() {
		h.Closed = append(h.Closed, e)
		return true
	}
	reason := h.replaceOwners(e, p, reasons)
	h.add(e, reason)
	return true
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

func (s *Store) foldRows(h *holder, batch holder, p Sharing, previous []Episode) (int, error) {
	n := 0
	for _, e := range append(batch.Closed, batch.Active...) {
		if e.WorkItemID != h.Item || e.RootSessionID == "" {
			return 0, errors.New("invalid folded item or root")
		}
		var reasons map[string]string
		if e.IsOpen() {
			reasons = s.permissions(h.Active, h.Item, e.RootSessionID, []Sharing{p})
			if reasons == nil {
				continue
			}
		}
		if err := e.Validate(); err != nil {
			return 0, err
		}
		if slices.ContainsFunc(previous, func(a Episode) bool { return a.ID == e.ID }) {
			continue
		}
		if h.foldEpisode(e, p, reasons) {
			n++
		}
	}

	return n, nil
}
