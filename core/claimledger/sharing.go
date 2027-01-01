package claimledger

import (
	"errors"

	"github.com/shakestzd/wipnote/core/sessionledger"
)

var ErrHeld = errors.New("claim held by another session")

// Sharing names the only owners an opener may join. Restore requires a vacant item.
type Sharing struct {
	Family    string
	Families  map[string]string
	Delegates map[string]bool
	Forced    bool
	Restore   bool
}

// Available checks a snapshot. Every opener repeats the check under the item lock.
func (s *Store) Available(rows []Episode, item, root string, sharing ...Sharing) bool {
	for _, e := range rows {
		if !e.IsOpen() || e.WorkItemID != item {
			continue
		}
		owner := e.RootSessionID
		if owner == "" {
			owner = e.SessionID
		}
		allowed := owner == root || e.SessionID == root
		for _, p := range sharing {
			if p.Restore {
				return false
			}
			family := p.Families[root]
			if family != "" && (owner == family || p.Families[owner] == family) {
				allowed = true
			}
			if p.Forced || p.Family == owner || p.Family == e.SessionID || p.Delegates[owner] || p.Delegates[e.SessionID] {
				allowed = true
			}
		}
		if allowed {
			continue
		}
		rec, found, err := sessionledger.NewStore(s.wipnoteDir).Get(owner)
		if err != nil || !found || rec.IsOpen() {
			return false
		}
	}
	return true
}
