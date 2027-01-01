package claimledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

// Container workers (plan-28b4a7f6 slice 21). Across the bind mount flock
// does not exclude the host and a rename from one side can drop the other
// side's write, so a container worker never writes a shared claim shard.
// Its own shards live in its run folder (<run>/claims/), replaced by rename;
// its reads see them over the shared ones. A completion that would close a
// shared shard's episode leaves a PendingClose there instead. The host fold
// merges the own shards (MergeOwnShard) and applies the pending closes under
// each shard's lock.

// ErrContainerWorker refuses a claim-ledger pass that rewrites shared shards
// (reconcile, archive, the host merge) inside a container worker.
var ErrContainerWorker = errors.New("claimledger: a container worker does not write the shared claim shards")

// pendingPrefix names a worker's pending closes in its run folder.
const pendingPrefix = "claim-close-"

// PendingClose is a completion's close of work-item episodes in shards the
// worker does not own, for the host to apply (CloseWorkItem's arguments).
type PendingClose struct {
	ID         string    `json:"id"`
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
	err := containerwrite.EachFile(runDir, pendingPrefix, func(_ string, data []byte) {
		var op PendingClose
		if json.Unmarshal(data, &op) == nil && op.ID != "" && op.WorkItemID != "" && op.Outcome.valid() {
			out = append(out, op)
		}
	})
	return out, err
}

// OwnShards returns a worker's own shard files in its run folder.
func OwnShards(runDir string) ([]string, error) { return shardsIn(filepath.Join(runDir, DirName)) }

// MergeOwnShard folds a container worker's own shard (named as it is, such
// as sess-<root>.html) into the shared shard of that name, under its lock:
// an episode the shared shard lacks is added, and an end the worker recorded
// on an episode still open there is set. Episodes the host wrote are kept.
// It reports how many episodes changed. Only the host merges.
func (s *Store) MergeOwnShard(name string, own []Episode, sharing ...Sharing) (int, error) {
	if containerwrite.Active() {
		return 0, ErrContainerWorker
	}
	if name != filepath.Base(name) || !strings.HasPrefix(name, shardPrefix) || !strings.HasSuffix(name, ".html") {
		return 0, fmt.Errorf("claimledger: %q is not a shard name", name)
	}
	var items []string
	for _, e := range own {
		items = append(items, e.WorkItemID)
	}
	n := 0
	err := s.lockHolders(items, func(records map[string]*holder) error {
		for _, e := range own {
			if e.RootSessionID == "" {
				e.RootSessionID = e.SessionID
			}
			if filepath.Base(s.ShardPath(e.RootSessionID)) != name {
				return fmt.Errorf("claim root differs from folded shard")
			}
			changed, err := s.foldEpisode(records[e.WorkItemID], e, sharing)
			if err != nil {
				return err
			}
			if changed {
				n++
			}
		}
		return nil
	})
	return n, err
}

func (s *Store) foldEpisode(h *holder, e Episode, sharing []Sharing) (bool, error) {
	if err := s.prepare(h); err != nil {
		return false, err
	}
	for i, a := range h.Active {
		if a.ID != e.ID {
			continue
		}
		if e.IsOpen() {
			return false, nil
		}
		h.finish(i, e.Outcome, e.EndedAt, e.SwitchID)
		return true, s.commitHolder(h, nil)
	}
	rows, err := readShard(s.ShardPath(e.RootSessionID))
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.ID == e.ID {
			return false, nil
		}
	}
	if !e.IsOpen() {
		return true, s.audit(e)
	}
	if !s.Available(h.Active, h.Item, e.RootSessionID, sharing...) {
		return false, nil
	}
	if err := e.Validate(); err != nil {
		return false, err
	}
	reason := ""
	for _, a := range h.Active {
		if a.RootSessionID == h.Root {
			reason = s.permission(e.RootSessionID, a, sharing)
			break
		}
	}
	h.add(e, reason)
	return true, s.commitHolder(h, nil)
}
