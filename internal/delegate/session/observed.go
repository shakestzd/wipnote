package session

import (
	"encoding/json"

	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// Observed is a run's state.json: its state and its pull request as list last
// observed them, and the group the two give. List writes it, and so does the
// close of a worker that has a pull request (each write replaces it by
// rename); the band and tree read it. Once the ledger row is closed, the
// ledger's state wins over State, and PR still counts.
type Observed struct {
	State  State   `json:"state"`
	Detail string  `json:"detail,omitempty"`
	PR     PRState `json:"pr_state,omitempty"`
	Group  Group   `json:"group"`
}

// Check under the session lock so a list cannot undo a concurrent stop.
func runStillOpen(d Deps, run string) bool {
	r, ok, err := d.Ledger.Get(run)
	return err == nil && ok && r.IsOpen()
}

// updateObserved serializes list and stop using the existing session lock.
// A failed write only loses the band's copy.
func updateObserved(rf *runstore.RunFolder, change func(Observed) (Observed, bool)) {
	release := lockSession(rf)
	defer release()
	current, _ := ReadObserved(rf)
	o, write := change(current)
	if !write {
		return
	}
	o.Group = GroupFor(o.State, o.PR)
	data, err := json.Marshal(o)
	if err == nil {
		_ = rf.WriteFile(runstore.FileState, append(data, '\n'))
	}
}

// ReadObserved reads state.json; ok is false when it is missing, unreadable
// or names a state the group table lacks.
func ReadObserved(rf *runstore.RunFolder) (Observed, bool) {
	data, _, err := rf.ReadFrom(runstore.FileState, 0)
	if err != nil {
		return Observed{}, false
	}
	var o Observed
	if json.Unmarshal(data, &o) != nil {
		return Observed{}, false
	}
	_, ok := GroupOf(o.State)
	o.Group = GroupFor(o.State, o.PR)
	return o, ok
}

// keptPR is the pull request state in rf's state.json; PRNone without one.
func keptPR(rf *runstore.RunFolder) PRState {
	o, _ := ReadObserved(rf)
	return o.PR
}
