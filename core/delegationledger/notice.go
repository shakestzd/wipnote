package delegationledger

import "github.com/shakestzd/wipnote/core/sessionmove"

// DeliverNotice offers at-least-once delivery. A crash between output and
// acknowledgement can replay the same task ID. Output never locks routing.
func (s *Store) DeliverNotice(run, sid, task string, terminal bool, print func() error) error {
	routes, err := sessionmove.Read(s.Dir())
	if err != nil || routes[sid].To != "" {
		return err
	}
	if run == "" {
		return print()
	}
	if task == "" {
		task = run
	}
	r, ok, err := s.Get(run)
	if err != nil {
		return err
	}
	if !ok {
		return print()
	}
	if !r.Watchable() {
		return nil
	}
	if r.Mode == ModeCloud {
		return print()
	}
	if r.NotifiedTask == task || !noticeReceiver(r, routes, sid) {
		return nil
	}
	if err := print(); err != nil || !terminal {
		return err
	}
	return s.update(run, "worker notice", func(row *Record) bool {
		if row.NotifiedTask != r.NotifiedTask {
			return false
		}
		row.NotifiedTask = task
		return true
	})
}

func noticeReceiver(r Record, routes map[string]sessionmove.Move, sid string) bool {
	for _, caller := range r.Callers() {
		owner := caller
		if m := sessionmove.Destination(routes, caller); m.To != "" {
			owner = m.To
		}
		if owner == sid {
			return true
		}
	}
	return len(r.Callers()) == 0
}
