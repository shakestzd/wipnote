package delegationledger

import "github.com/shakestzd/wipnote/core/sessionmove"

// AcceptNotice rechecks routing after polling. A completion may arrive
// between publication of the switch and the update of the worker row.
func (s *Store) AcceptNotice(run, sid, task string, terminal bool) (bool, error) {
	if task == "" {
		task = run
	}
	accepted := false
	err := sessionmove.WithRoutes(s.Dir(), func(routes map[string]sessionmove.Move) error {
		if routes[sid].To != "" {
			return nil
		}
		if len(routes) == 0 {
			accepted = true
			return nil
		}
		return s.update(run, "worker notice", func(r *Record) bool {
			owner := r.CallerSession
			if callers := r.Callers(); len(callers) > 0 {
				owner = callers[len(callers)-1]
			}
			m := routes[owner]
			if m.To != "" {
				owner = m.To
			}
			if m.ID == "" && r.SwitchID == "" {
				accepted = true
				return false
			}
			if sid != owner || r.NotifiedTask == task {
				return false
			}
			accepted = true
			if !terminal {
				return false
			}
			if m.ID != "" {
				r.LaterCallers = append(r.LaterCallers, m.To)
				r.SwitchID = m.ID
			}
			r.NotifiedTask = task
			return true
		})
	})
	return accepted, err
}
