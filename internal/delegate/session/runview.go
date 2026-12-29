package session

import (
	"slices"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
)

// runView is what a run's events say about its worker. Every reader in this
// package goes through it, so a nested session's events count nowhere.
type runView struct {
	events  []runstore.Event // the worker's own
	facts   eventFacts
	foreign map[string]bool // sessions in the run folder that are not the worker's
}

// readRun reads the run's events and keeps the worker's.
func readRun(rf *runstore.RunFolder, info Info) runView {
	evs, _ := rf.ReadEvents()
	own, foreign := runstore.WorkerEvents(evs, runstore.Worker{Session: info.SessionID, Harness: info.Harness})
	return runView{events: own, facts: factsOf(own), foreign: foreign}
}

// sessions adds the worker's sessions to those the ledger row has, and leaves
// out the foreign ones: an older wipnote recorded them as the worker's.
func (v runView) sessions(recorded []string) []string {
	return slices.DeleteFunc(mergeSessions(recorded, v.facts.sessions), func(sid string) bool { return v.foreign[sid] })
}

// ownSessions is every session of the run's worker, from its ledger row and
// its events. Without a run folder the row stands as it is.
func ownSessions(d Deps, r delegationledger.Record) []string {
	rf, err := d.Store.Run(r.ID)
	if err != nil {
		return r.WorkerSessions
	}
	return readRun(rf, infoOf(rf, r)).sessions(r.WorkerSessions)
}

// infoOf is the run's session.json. When it cannot be read, the ledger row
// still names the harness.
func infoOf(rf *runstore.RunFolder, r delegationledger.Record) Info {
	info, err := ReadInfo(rf)
	if err != nil {
		info.Harness = r.Harness
	}
	return info
}
