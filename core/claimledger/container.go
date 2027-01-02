package claimledger

import (
	"errors"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

// ErrContainerWorker refuses a claim-ledger pass that rewrites shared shards
// (reconcile, archive, the host merge) inside a container worker.
var ErrContainerWorker = errors.New("claimledger: a container worker does not write the shared claim shards")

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
