package claimledger

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// OpenOwners returns the latest open holder of each item, as the host decided
// it. A worker's pending claim never counts.
func OpenOwners(rows []Episode) map[string]string {
	return OwnersFor(rows, "")
}

// OwnersFor prefers the session's own open claim over a later co-owner. For a
// container worker that includes its own pending claim.
func OwnersFor(rows []Episode, session string) map[string]string {
	owners := map[string]string{}
	for _, e := range rows {
		if e.Pending && (session == "" || e.SessionID != session) {
			continue
		}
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
	return s.WithVerifiedItems(items, func(open OpenFunc, _ func() error) error { return fn(open) })
}

// WithVerifiedItems keeps acquired episodes locked through the caller's receipt.
func (s *Store) WithVerifiedItems(items []string, fn func(OpenFunc, func() error) error) error {
	return s.lockHolders(items, func(records map[string]*holder) error {
		expected := map[string]Episode{}
		validate := func() error {
			for item, e := range expected {
				h, err := s.loadHolder(item)
				if err != nil {
					return err
				}
				if h.Version != records[item].Version || !h.contains(e) {
					return fmt.Errorf("successor changed for %s", item)
				}
			}
			return nil
		}
		active := true
		defer func() { active = false }()
		return fn(func(root string, e Episode, sharing ...Sharing) (Episode, bool, error) {
			h := records[e.WorkItemID]
			if !active || h == nil {
				return Episode{}, false, fmt.Errorf("claim outside locked items: %s", e.WorkItemID)
			}
			if root == "" || e.RootSessionID != "" && root != e.RootSessionID {
				return Episode{}, false, fmt.Errorf("claim root differs from shard")
			}
			e.RootSessionID = root
			var p Sharing
			if len(sharing) > 0 {
				p = sharing[0]
			}
			if h.host != nil && !s.Available(h.host.Active, h.Item, root, p) {
				return Episode{}, false, ErrHeld
			}
			row, changed, err := s.openLocked(h, e, p)
			if err == nil && row.IsOpen() {
				expected[h.Item] = row
			}
			return row, changed, err
		}, validate)
	})
}

func (s *Store) lockHolders(items []string, fn func(map[string]*holder) error) error {
	if err := s.migrate(true); err != nil {
		return err
	}
	return s.lockItems(items, func() error {
		records := map[string]*holder{}
		for _, item := range items {
			h, err := s.loadHolder(item)
			if err != nil {
				return err
			}
			if s.shardDir() != s.dir {
				if err := s.baseProposal(&h); err != nil {
					return err
				}
			}
			records[item] = &h
		}
		return fn(records)
	})
}

func (s *Store) lockItems(items []string, fn func() error) error {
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
	return fn()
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
