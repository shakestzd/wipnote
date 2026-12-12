package main

import (
	"fmt"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/daemon"
	"github.com/shakestzd/wipnote/observe/otel/collector"
)

// A moved store's old folder stays while a wipnote process from before the
// move still writes to it (feat-b153fe64). Such a process resolved the store
// path once, at its start. It can hold a file open for append, and what it
// writes after the folder is deleted reaches no file (PR 390 review,
// suspicion 9). After a move every new writer daemon and collector records
// itself in the app store, so a record in the old folder names an old process.

// oldStoreHolder names the running process that a record in the old store
// folder old points at, or "". It reads the writer daemon's lease, the shared
// collector's lease and each session's collector pid file. A lease that does
// not parse names nobody, so it never holds the folder.
func oldStoreHolder(old string) string {
	if filepath.Base(old) != ".wipnote" {
		return "" // the lease readers only know that folder name
	}
	root := filepath.Dir(old)
	switch state := daemon.InspectLease(root); {
	case state.Record != nil:
		return fmt.Sprintf("a writer daemon (pid %d) from before the move is still running", state.Record.PID)
	case state.Status == daemon.LeaseLegacyHeld:
		return fmt.Sprintf("an older writer daemon (pid %d) from before the move is still running", state.LegacyPID)
	}
	if rec, err := collector.ReadSharedRecord(root); err == nil && collector.PIDAlive(rec.PID) {
		return fmt.Sprintf("a telemetry collector (pid %d) from before the move is still running", rec.PID)
	}
	pidFiles, _ := filepath.Glob(filepath.Join(old, "sessions", "*", ".collector-pid"))
	for _, f := range pidFiles {
		if alive, pid := collector.IsCollectorAlive(filepath.Dir(f)); alive {
			return fmt.Sprintf("a telemetry collector (pid %d) from before the move is still running", pid)
		}
	}
	return ""
}

// waitForHolder reports whether a process from before the move still writes
// to the old folder old of the checkout at top. Then the folder and the index
// stay. The app store still takes the files it lacks and the tails of the
// files that grew, and busy says why the folder stays.
func (r *oldStoreReconciler) waitForHolder(top, old string, busy func(top, reason string) error) (bool, error) {
	holder := oldStoreHolder(old)
	if holder == "" {
		return false, nil
	}
	r.live = true
	err := r.reconcile(top, old)
	r.live = false
	if err != nil {
		return true, err
	}
	return true, busy(top, holder)
}
