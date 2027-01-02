package claimledger

import (
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/filelock"
)

// LivePredicate reports whether a root session is still running. Reconcile and
// Archive take it as a parameter rather than reaching for the session table
// themselves: liveness is a db/hooks concern, and injecting it keeps this
// package free of that dependency and trivially testable.
type LivePredicate func(rootSessionID string) bool

// ReconcileResult reports what a reconcile pass closed.
type ReconcileResult struct {
	Sessions int
	Episodes int
}

// Reconcile closes the open episodes of every root session that is no longer
// live, with OutcomeExpired.
//
// This is what makes an open interval eventually queryable AS an interval. An
// agent that is killed (SIGKILL, machine crash, container teardown) fires
// neither SessionEnd nor the release path, so its row keeps an empty end
// forever. Readers treat an open episode as open-ended — correct while the
// session is alive — and this pass supplies the missing end once it is not.
func (s *Store) Reconcile(live LivePredicate, endedAt time.Time) (ReconcileResult, error) {
	if containerwrite.Active() {
		return ReconcileResult{}, ErrContainerWorker
	}
	var res ReconcileResult
	hs, err := s.holders()
	if err != nil {
		return res, err
	}
	seen := map[string]bool{}
	for _, h := range hs {
		dead := map[string]bool{}
		for _, e := range h.Active {
			root := e.RootSessionID
			if live == nil || !live(root) {
				dead[root] = true
			}
		}
		if len(dead) == 0 {
			continue
		}
		end := endedAt
		if end.IsZero() {
			end = time.Now().UTC()
			if fi, err := os.Stat(holderPath(s.dir, h.Item)); err == nil {
				end = fi.ModTime().UTC()
			}
		}
		n, err := s.closeMatching(h.Item, h.Version, func(e Episode) bool { return dead[e.RootSessionID] }, OutcomeExpired, end, nil)
		if err != nil {
			return res, err
		}
		if n > 0 {
			res.Episodes += n
			for root := range dead {
				seen[root] = true
			}
		}
	}
	res.Sessions = len(seen)
	return res, nil
}

// ArchiveCandidate is one shard eligible for compaction.
type ArchiveCandidate struct {
	Path          string
	RootSessionID string
	Episodes      []Episode
	LastActivity  time.Time
}

// ArchiveResult reports what an archive pass rolled up.
type ArchiveResult struct {
	Candidates []ArchiveCandidate
	Episodes   int
	// ArchivePath is the file the episodes were merged into; empty in dry-run.
	ArchivePath string
}

// CollectArchiveCandidates returns shards eligible for compaction: every
// episode closed, the session not live, and no activity since cutoff.
//
// All three conditions are required. "Every episode closed" alone would archive
// a live session between two claims; "not live" alone would archive a session
// that just ended, whose shard is the one most likely to be read next.
func (s *Store) CollectArchiveCandidates(cutoff time.Time, live LivePredicate) ([]ArchiveCandidate, error) {
	if containerwrite.Active() {
		return nil, ErrContainerWorker
	}
	shards, err := s.Shards()
	if err != nil {
		return nil, err
	}
	var out []ArchiveCandidate
	for _, shard := range shards {
		// Compaction moves only closed rows physically present in this shard.
		// A holder overlay could insert a repair row from another file.
		episodes, readErr := readShard(shard)
		if readErr != nil {
			return nil, readErr
		}
		if len(episodes) == 0 {
			continue
		}
		root := rawRootSession(shard, episodes)
		if root == "" {
			continue
		}
		if live != nil && live(root) {
			continue
		}
		last, idle := idleSince(episodes, cutoff)
		if !idle {
			continue
		}
		out = append(out, ArchiveCandidate{
			Path:          shard,
			RootSessionID: root,
			Episodes:      episodes,
			LastActivity:  last,
		})
	}
	return out, nil
}

// idleSince is the last end in episodes; idle is false when one is open or the
// last one ended after cutoff.
func idleSince(episodes []Episode, cutoff time.Time) (last time.Time, idle bool) {
	for _, e := range episodes {
		if e.IsOpen() {
			return last, false
		}
		if e.EndedAt.After(last) {
			last = e.EndedAt
		}
	}
	return last, !last.IsZero() && !last.After(cutoff)
}

// archiveBatch bounds how many shard locks, each an open file, one merge holds.
const archiveBatch = 64

// Archive merges eligible shards into the archive ledger and removes them.
//
// Ledger first, shard removal second: canonical data is never momentarily
// absent, which is the same ordering `wipnote archive` uses for work items.
// Archived episodes remain queryable because Files() includes the archive and
// the reindex pass reads it with the identical parser.
//
// With apply=false nothing is written; the returned result describes what would
// happen. With apply=true it describes what was archived, which leaves out a
// shard whose session wrote again after the selection. Re-running is safe: a
// shard already merged is gone, and merging by episode ID makes a partial
// previous run converge rather than duplicate.
func (s *Store) Archive(cutoff time.Time, live LivePredicate, apply bool) (ArchiveResult, error) {
	if containerwrite.Active() {
		return ArchiveResult{}, ErrContainerWorker
	}
	var res ArchiveResult
	candidates, err := s.CollectArchiveCandidates(cutoff, live)
	if err != nil {
		return res, err
	}
	if apply {
		var moved []ArchiveCandidate
		for batch := range slices.Chunk(candidates, archiveBatch) {
			done, err := s.archiveShards(batch, cutoff)
			moved = append(moved, done...)
			if err != nil {
				return res, err
			}
		}
		candidates = moved
	}
	res.Candidates = candidates
	for _, c := range candidates {
		res.Episodes += len(c.Episodes)
	}
	if apply && len(candidates) > 0 {
		res.ArchivePath = s.ArchivePath()
		s.notify(res.ArchivePath, "archive")
	}
	return res, nil
}

// archiveShards moves the shards that are still idle and returns them. It
// reads each one again under its lock and keeps the locks until the files are
// gone, so a row written since the selection is never removed unread. The lock
// files stay: another process may be waiting on one.
func (s *Store) archiveShards(batch []ArchiveCandidate, cutoff time.Time) ([]ArchiveCandidate, error) {
	var idle []ArchiveCandidate
	for _, c := range batch {
		release, err := filelock.GuardStrict(c.Path)
		if err != nil {
			return nil, err
		}
		defer release()
		if c.Episodes, err = readShard(c.Path); err != nil {
			return nil, err
		}
		var ok bool
		if c.LastActivity, ok = idleSince(c.Episodes, cutoff); ok {
			idle = append(idle, c)
		}
	}
	if len(idle) == 0 {
		return nil, nil
	}
	if err := s.mergeIntoArchive(s.ArchivePath(), idle); err != nil {
		return nil, err
	}
	for i, c := range idle {
		if err := os.Remove(c.Path); err != nil && !os.IsNotExist(err) {
			return idle[:i], fmt.Errorf("claimledger: remove archived shard %s: %w", c.Path, err)
		}
	}
	return idle, nil
}

// mergeIntoArchive rewrites the archive with its existing rows plus the
// candidates' episodes, keyed by episode ID so a re-run cannot duplicate.
func (s *Store) mergeIntoArchive(archivePath string, candidates []ArchiveCandidate) error {
	release := filelock.Guard(archivePath)
	defer release()

	existing, err := readShard(archivePath)
	if err != nil {
		return err
	}
	byID := make(map[string]Episode, len(existing))
	order := make([]string, 0, len(existing))
	add := func(e Episode) {
		if _, seen := byID[e.ID]; !seen {
			order = append(order, e.ID)
		}
		byID[e.ID] = e
	}
	for _, e := range existing {
		add(e)
	}
	for _, c := range candidates {
		for _, e := range c.Episodes {
			add(e)
		}
	}

	merged := make([]Episode, 0, len(order))
	for _, id := range order {
		merged = append(merged, byID[id])
	}
	return writeAllLocked(archivePath, merged)
}
