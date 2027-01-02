package claimledger

import (
	"fmt"
	"time"
)

// Close updates the item holder under lock and records the end in history.
func (s *Store) Close(root, session, agent, item string, outcome Outcome, at time.Time) (Episode, error) {
	var closed Episode
	if !outcome.valid() {
		return closed, fmt.Errorf("invalid outcome %q", outcome)
	}
	err := s.lockHolders([]string{item}, func(records map[string]*holder) error {
		h := records[item]
		i := latestOpen(h.Active, session, agent, &item)
		if i < 0 || h.Active[i].RootSessionID != root {
			return ErrNoOpenEpisode
		}
		if err := s.prepare(h); err != nil {
			return err
		}
		closed = h.finish(i, outcome, at, "")
		return s.commitHolder(h, nil)
	})
	return closed, err
}

// CloseAllForSession cannot release a successor installed after this snapshot.
func (s *Store) CloseAllForSession(root, session string, outcome Outcome, at time.Time) (int, error) {
	return s.CloseSession(root, session, outcome, at, false)
}

// CloseSession retains inherited work across an intentional clear.
func (s *Store) CloseSession(root, session string, outcome Outcome, at time.Time, clear bool) (int, error) {
	if !outcome.valid() {
		return 0, fmt.Errorf("invalid outcome %q", outcome)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if err := s.migrate(false); err != nil {
		return 0, err
	}
	hs, err := holdersIn(s.shardDir())
	if err != nil {
		return 0, err
	}
	match := func(e Episode) bool {
		return (!clear || e.SwitchID == "") && e.RootSessionID == root && (session == "" || e.SessionID == session) && (outcome != OutcomeAbandoned || !e.StartedAt.After(at))
	}
	n := 0
	for _, h := range hs {
		for _, e := range append(h.Closed, h.Active...) {
			if !match(e) {
				continue
			}
			count, err := s.closeMatching(h.Item, h.Version, match, outcome, at, nil)
			n += count
			if err != nil {
				return n, err
			}
			break
		}
	}
	return n, nil
}

func (s *Store) closeMatching(item string, version uint64, match func(Episode) bool, outcome Outcome, at time.Time, completion *PendingClose) (int, error) {
	n := 0
	err := s.lockHolders([]string{item}, func(records map[string]*holder) error {
		h := records[item]
		if version != 0 && version != h.Version {
			return nil
		}
		if err := s.prepare(h); err != nil {
			return err
		}
		for i := len(h.Active) - 1; i >= 0; i-- {
			if match(h.Active[i]) {
				h.finish(i, outcome, at, "")
				n++
			}
		}
		if completion != nil && h.host != nil {
			for _, e := range h.host.Active {
				if match(e) {
					h.Proposal.Closes = append(h.Proposal.Closes, *completion)
					return s.commitHolder(h, nil)
				}
			}
		}
		if n == 0 {
			return nil
		}
		return s.commitHolder(h, nil)
	})
	return n, err
}

func (s *Store) CloseWorkItem(item string, outcome Outcome, at, by time.Time) (int, error) {
	if !outcome.valid() {
		return 0, fmt.Errorf("invalid outcome %q", outcome)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	match := func(e Episode) bool { return by.IsZero() || !e.StartedAt.After(by) }
	op := PendingClose{WorkItemID: item, Outcome: outcome, EndedAt: at.UTC(), StartedBy: by.UTC()}
	return s.closeMatching(item, 0, match, outcome, at, &op)
}
