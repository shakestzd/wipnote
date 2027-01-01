package claimledger

import (
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// OpenOwners returns the latest open holder for each item. ReadAll sorts
// episodes oldest first, including claims in other sessions' shards.
func OpenOwners(rows []Episode) map[string]string {
	owners := map[string]string{}
	for _, e := range rows {
		if e.IsOpen() {
			owners[e.WorkItemID] = e.SessionID
		}
	}
	return owners
}

// Restore opens a fresh episode only if no session currently holds the item.
func (s *Store) Restore(e Episode) (bool, error) {
	_, opened, err := s.openItem(e.SessionID, e, true)
	return opened, err
}

// Every opener locks the item before its destination shard. Ordinary starts
// allow deliberate sharing. A resume must recheck its snapshot under the lock.
func (s *Store) openItem(root string, e Episode, requireFree bool) (Episode, bool, error) {
	release, err := filelock.GuardStrict(filepath.Join(s.shardDir(), "item-"+slugify(e.WorkItemID)))
	if err != nil {
		return Episode{}, false, err
	}
	defer release()
	if requireFree {
		rows, err := s.ReadAll()
		if err != nil {
			return Episode{}, false, err
		}
		if OpenOwners(rows)[e.WorkItemID] != "" {
			return Episode{}, false, nil
		}
	}
	return s.openShard(root, e)
}

// Restorable returns abandoned episodes in the original claim order. The
// exit timestamp identifies one run. Even a sibling in the same shard may
// have claimed an item since that exit.
func (s *Store) Restorable(session string, exit time.Time) ([]Episode, error) {
	rows, err := s.ReadAll()
	if err != nil {
		return nil, err
	}
	held := OpenOwners(rows)
	var claims []Episode
	for _, e := range rows {
		if e.SessionID == session && e.Outcome == OutcomeAbandoned && e.EndedAt.Equal(exit) && held[e.WorkItemID] == "" {
			claims = append(claims, e)
		}
	}
	return claims, nil
}
