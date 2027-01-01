package claimledger

import "time"

// Restorable returns abandoned episodes in the original claim order. The
// exit timestamp identifies one run. Even a sibling in the same shard may
// have claimed an item since that exit.
func (s *Store) Restorable(session string, exit time.Time) ([]Episode, error) {
	rows, err := s.ReadAll()
	if err != nil {
		return nil, err
	}
	held := map[string]bool{}
	for _, e := range rows {
		if e.IsOpen() {
			held[e.WorkItemID] = true
		}
	}
	var claims []Episode
	for _, e := range rows {
		if e.SessionID == session && e.Outcome == OutcomeAbandoned && e.EndedAt.Equal(exit) && !held[e.WorkItemID] {
			claims = append(claims, e)
		}
	}
	return claims, nil
}
