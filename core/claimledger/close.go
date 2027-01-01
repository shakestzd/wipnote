package claimledger

import (
	"fmt"
	"time"

	"github.com/shakestzd/wipnote/core/containerwrite"
)

func (s *Store) CloseForSwitch(root, session, agent, item string, outcome Outcome, at time.Time, id string) (Episode, error) {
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
		closed = h.finish(i, outcome, at, id)
		return s.commitHolder(h, nil)
	})
	return closed, err
}

// CloseAllForSession cannot release a successor installed after this snapshot.
func (s *Store) CloseAllForSession(root, session string, outcome Outcome, at time.Time) (int, error) {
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
		return e.RootSessionID == root && (session == "" || e.SessionID == session) && (outcome != OutcomeAbandoned || !e.StartedAt.After(at))
	}
	n := 0
	for _, h := range hs {
		for _, e := range append(h.Closed, h.Active...) {
			if !match(e) {
				continue
			}
			count, err := s.closeMatching(h.Item, h.Version, match, outcome, at)
			n += count
			if err != nil {
				return n, err
			}
			break
		}
	}
	return n, nil
}

func (s *Store) closeMatching(item string, version uint64, match func(Episode) bool, outcome Outcome, at time.Time) (int, error) {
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
	n, err := s.closeMatching(item, 0, match, outcome, at)
	if err != nil || !containerwrite.Active() {
		return n, err
	}
	shared, err := holdersIn(s.dir)
	if err != nil {
		return n, err
	}
	for _, h := range shared {
		if h.Item != item {
			continue
		}
		for _, e := range h.Active {
			if !match(e) {
				continue
			}
			op := PendingClose{ID: NewEpisodeID(), WorkItemID: item, Outcome: outcome, EndedAt: at.UTC(), StartedBy: by.UTC()}
			return n, containerwrite.WriteJSON(s.wipnoteDir, pendingPrefix+op.ID+".json", op)
		}
	}
	return n, nil
}
