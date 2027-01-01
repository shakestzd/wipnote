package delegationledger

import "github.com/shakestzd/wipnote/core/sessionmove"

// DeliverNotice serializes output with route publication and competing
// watches. A failed print leaves the task available for the next watch.
func (s *Store) DeliverNotice(run, sid, task string, terminal bool, print func() error) error {
	if task == "" {
		task = run
	}
	return sessionmove.WithRoutes(s.Dir(), func(routes map[string]sessionmove.Move) error {
		if routes[sid].To != "" {
			return nil
		}
		if run == "" {
			return print()
		}
		r, ok, err := s.Get(run)
		if err != nil {
			return err
		}
		if !ok {
			return print()
		}
		owner := r.CallerSession
		if callers := r.Callers(); len(callers) > 0 {
			owner = callers[len(callers)-1]
		}
		m := sessionmove.Destination(routes, owner)
		if m.To != "" {
			owner = m.To
		}
		if m.ID == "" && r.SwitchID == "" {
			return print()
		}
		if sid != owner || r.NotifiedTask == task {
			return nil
		}
		if err := print(); err != nil || !terminal {
			return err
		}
		return s.update(run, "worker notice", func(row *Record) bool {
			if m.ID != "" && row.SwitchID != m.ID {
				row.LaterCallers = append(row.LaterCallers, m.To)
				row.SwitchID = m.ID
			}
			row.NotifiedTask = task
			return true
		})
	})
}
