package claimledger

import (
	"time"

	"github.com/shakestzd/wipnote/core/filelock"
)

// repair is idempotent. It never derives a holder from a shard.
func (s *Store) repair(h holder, after func(string) error) error {
	for _, batch := range [][]Episode{h.Active, h.Closed} {
		for _, e := range batch {
			if err := s.audit(e); err != nil {
				return err
			}
			if after != nil {
				step := "open"
				if !e.IsOpen() {
					step = "release"
				}
				if err := after(step); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Store) audit(e Episode) error {
	path := s.ShardPath(e.RootSessionID)
	release := filelock.Guard(path)
	defer release()
	rows, err := readShard(path)
	if err != nil {
		return err
	}
	action := "claim"
	if !e.IsOpen() {
		action = "release"
	}
	for i, row := range rows {
		if row.ID != e.ID {
			continue
		}
		if row.IsOpen() == e.IsOpen() && row.SwitchID == e.SwitchID && row.Outcome == e.Outcome && row.EndedAt.Equal(e.EndedAt) {
			return nil
		}
		rows[i] = e
		if err := writeAllLocked(path, rows); err != nil {
			return err
		}
		s.notify(path, action)
		return nil
	}
	if err := openRowLocked(path, rows, e); err != nil {
		return err
	}
	s.notify(path, action)
	return nil
}

func (s *Store) commitHolder(h *holder, after func(string) error) error {
	if err := s.publish(h); err != nil {
		return err
	}
	if after != nil {
		if err := after("holder"); err != nil {
			return err
		}
	}
	return s.repair(*h, after)
}

func (s *Store) prepare(h *holder) error {
	if err := s.repair(*h, nil); err != nil {
		return err
	}
	if h.Proposal == nil {
		h.Closed = nil
	}
	return nil
}

func (s *Store) openLocked(h *holder, e Episode, p Sharing) (Episode, bool, error) {
	e = normalizeOpen(e)
	if err := e.Validate(); err != nil {
		return Episode{}, false, err
	}
	reasons := s.permissions(h.Active, h.Item, e.RootSessionID, []Sharing{p})
	if reasons == nil {
		return Episode{}, false, ErrHeld
	}
	if err := s.resumeTime(&e); err != nil {
		return Episode{}, false, err
	}
	if err := s.prepare(h); err != nil {
		return Episode{}, false, err
	}
	i := latestOpen(h.Active, e.SessionID, e.AgentID, &h.Item)
	if i >= 0 {
		prev := h.Active[i]
		if p.Transfer != "" {
			h.Active[i].SwitchID = e.SwitchID
			h.SwitchID = e.SwitchID
			prev = h.Active[i]
			h.replaceOwners(e, p, reasons)
			return prev, true, s.commitOpen(h, p)
		}
		latest, err := s.latest(e)
		if err != nil {
			return Episode{}, false, err
		}
		if p.Restart == "" && (latest.ID == prev.ID || e.SwitchID != "" && prev.SwitchID == e.SwitchID) {
			if h.rebased {
				return prev, true, s.commitHolder(h, nil)
			}
			return prev, false, nil
		}
		if !e.StartedAt.After(latest.StartedAt) {
			e.StartedAt = latest.StartedAt.Add(time.Nanosecond)
		}
		if p.Restart == "" {
			p.Restart = OutcomeReleased
		}
		h.finish(i, p.Restart, e.StartedAt, e.SwitchID)
	}
	reason := h.replaceOwners(e, p, reasons)
	h.add(e, reason)
	if err := s.commitOpen(h, p); err != nil {
		return Episode{}, false, err
	}
	return e, true, nil
}

func (s *Store) commitOpen(h *holder, p Sharing) error {
	if err := s.commitHolder(h, p.After); err != nil {
		return err
	}
	if p.OnTakeover != nil && p.TakeoverDead {
		for _, e := range h.Closed {
			if e.Outcome == OutcomeExpired && e.RootSessionID != h.Root {
				p.OnTakeover(e.RootSessionID)
			}
		}
	}
	return nil
}

func (s *Store) latest(e Episode) (Episode, error) {
	rows, err := s.CurrentClaims()
	return LatestOpen(rows, e.SessionID, e.AgentID), err
}

func (h *holder) replaceOwners(e Episode, p Sharing, reasons map[string]string) string {
	h.Reason = ""
	reason := ""
	for i := len(h.Active) - 1; i >= 0; i-- {
		old := h.Active[i]
		why := reasons[old.ID]
		switch why {
		case "transfer":
			h.finish(i, OutcomeReleased, e.StartedAt, e.SwitchID)
		case "dead-session takeover":
			h.Reason = why
			h.finish(i, OutcomeExpired, e.StartedAt, e.SwitchID)
		default:
			if old.RootSessionID != e.RootSessionID {
				reason = why
			}
		}
	}
	if p.Transfer != "" && h.Root != e.RootSessionID {
		if h.Root != "" {
			h.Sharers[h.Root] = reason
		}
		h.Root = e.RootSessionID
		delete(h.Sharers, h.Root)
	}
	return reason
}

func normalizeOpen(e Episode) Episode {
	if e.ID == "" {
		e.ID = NewEpisodeID()
	}
	if e.StartedAt.IsZero() {
		e.StartedAt = time.Now().UTC()
	}
	e.EndedAt, e.Outcome = time.Time{}, ""
	return e
}

func (s *Store) resumeTime(e *Episode) error {
	rows, err := readShard(s.ShardPath(e.RootSessionID))
	if err != nil {
		return err
	}
	for _, prior := range rows {
		if e.SwitchID != "" && e.SwitchID == prior.SwitchID && prior.WorkItemID == e.WorkItemID && !prior.IsOpen() && !e.StartedAt.After(prior.EndedAt) {
			e.StartedAt = prior.EndedAt.Add(time.Nanosecond)
		}
	}
	return nil
}
