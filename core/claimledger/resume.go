package claimledger

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// OpenOwners returns the latest open holder of each item.
func OpenOwners(rows []Episode) map[string]string {
	return OwnersFor(rows, "")
}

// OwnersFor prefers the session's own open claim over a later co-owner.
func OwnersFor(rows []Episode, session string) map[string]string {
	owners := map[string]string{}
	for _, e := range rows {
		if e.IsOpen() && (session == "" || owners[e.WorkItemID] != session) {
			owners[e.WorkItemID] = e.SessionID
		}
	}
	return owners
}

// Foreign returns open owners outside the caller's family. The caller
// supplies the liveness and delegation rules for its operation.
func Foreign(rows []Episode, item, caller string) []Episode {
	var out []Episode
	for _, e := range rows {
		if !e.IsOpen() || e.WorkItemID != item {
			continue
		}
		if caller != "" && (e.SessionID == caller || e.RootSessionID == caller) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// OpenFunc opens a claim under the item lock held by WithItems.
type OpenFunc func(string, Episode, ...Sharing) (Episode, bool, error)

// WithItems holds the same locks through ownership checks, writes and rollback.
// Sort and deduplicate lock paths so overlapping batches cannot deadlock.
func (s *Store) WithItems(items []string, fn func(OpenFunc) error) error {
	return s.withLockedRows(items, func(rows []Episode) error {
		active := true
		defer func() { active = false }()
		return fn(func(root string, e Episode, sharing ...Sharing) (Episode, bool, error) {
			if !active || !slices.Contains(items, e.WorkItemID) {
				return Episode{}, false, fmt.Errorf("claim outside locked items: %s", e.WorkItemID)
			}
			if !s.Available(rows, e.WorkItemID, root, sharing...) {
				return Episode{}, false, ErrHeld
			}
			result, wrote, err := s.openShard(root, e)
			if wrote {
				rows = append(rows, result)
			}
			return result, wrote, err
		})
	})
}

func (s *Store) withLockedRows(items []string, fn func([]Episode) error) error {
	keys := make([]string, len(items))
	for i, id := range items {
		keys[i] = slugify(id)
	}
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) {
		release, err := filelock.GuardStrict(filepath.Join(s.shardDir(), "item-"+key))
		if err != nil {
			return err
		}
		defer release()
	}
	rows, err := s.ReadActiveShards()
	if err != nil {
		return err
	}
	return fn(rows)
}

// Restore is the single-item counterpart of a resume batch.
func (s *Store) Restore(e Episode) (opened bool, err error) {
	_, opened, err = s.Open(e.SessionID, e, Sharing{Restore: true})
	if err == ErrHeld {
		return false, nil
	}
	return
}

// Abandoned finds candidates in the root's shard and closed archive.
// The live ownership check runs once under the entire batch's locks.
func (s *Store) Abandoned(session string, exit time.Time) ([]Episode, error) {
	rows, err := s.ReadShard(session)
	if err != nil {
		return nil, err
	}
	archive, err := readShard(s.ArchivePath())
	if err != nil {
		return nil, err
	}
	var claims []Episode
	for _, e := range append(rows, archive...) {
		if e.SessionID == session && e.Outcome == OutcomeAbandoned && e.EndedAt.Equal(exit) {
			claims = append(claims, e)
		}
	}
	sortEpisodes(claims)
	return claims, nil
}
