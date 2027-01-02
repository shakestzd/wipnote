package claimledger

import (
	"errors"
	"time"

	"github.com/shakestzd/wipnote/core/sessionledger"
)

var ErrHeld = errors.New("claim held by another session")

// Sharing names intentional co-owners. Transfer replaces an exact episode.
// TakeoverDead permits expiring a confirmed dead owner before opening.
// RunEnded is when the folded run ended, or zero while it can propose again.
type Sharing struct {
	Family, Launcher, Transfer    string
	Families                      map[string]string
	Delegates                     map[string]bool
	Forced, Restore, TakeoverDead bool
	Restart                       Outcome
	After                         func(string) error
	OnTakeover                    func(string)
	RunEnded                      time.Time
}

func (p Sharing) reason(root string, e Episode) string {
	owner := e.RootSessionID
	switch {
	case p.Restore:
		return ""
	case owner == root:
		return "family"
	case p.Transfer != "" && p.Transfer == e.ID:
		return "transfer"
	case p.Launcher != "" && p.Launcher == owner:
		return "launcher"
	case p.Forced:
		return "forced"
	case p.Family != "" && p.Family == owner:
		return "family"
	case p.Delegates[owner] || p.Delegates[e.SessionID]:
		return "delegate"
	}
	if f := p.Families[root]; f != "" && (owner == f || p.Families[owner] == f) {
		return "family"
	}
	return ""
}

func (s *Store) permission(root string, e Episode, sharing []Sharing) string {
	for _, p := range sharing {
		if p.Restore {
			return ""
		}
		if reason := p.reason(root, e); reason != "" {
			return reason
		}
		if p.TakeoverDead {
			rec, found, err := sessionledger.NewStore(s.wipnoteDir).Get(e.RootSessionID)
			if err == nil && found && !rec.IsOpen() {
				return "dead-session takeover"
			}
		}
	}
	if root == e.RootSessionID {
		return "family"
	}
	return ""
}

func (s *Store) Available(rows []Episode, item, root string, sharing ...Sharing) bool {
	return s.permissions(rows, item, root, sharing) != nil
}

func (s *Store) permissions(rows []Episode, item, root string, sharing []Sharing) map[string]string {
	reasons := map[string]string{}
	for _, e := range rows {
		if !e.IsOpen() || e.WorkItemID != item {
			continue
		}
		why := s.permission(root, e, sharing)
		if why == "" {
			return nil
		}
		reasons[e.ID] = why
	}
	for _, p := range sharing {
		if p.Transfer != "" && reasons[p.Transfer] != "transfer" {
			return nil
		}
	}
	return reasons
}
