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

// PendingClose asks the host to apply a completion from a worker proposal.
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
