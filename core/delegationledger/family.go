package delegationledger

import "maps"

// Family returns active workers and, for an interactive worker, its callers and siblings.
func (open OpenRuns) Family(callerSessionID, runID string) map[string]bool {
	family := open.WorkersOf(callerSessionID)
	if r, found := open.ByRunID(runID); runID != "" && found && r.Mode == ModeInteractive {
		for _, sid := range r.WorkerSessions {
			family[sid] = true
		}
		for _, caller := range r.Callers() {
			family[caller] = true
			// With spawn --worktree two workers of one caller can hold one item,
			// and neither may be refused by the other's claim.
			maps.Copy(family, open.WorkersOf(caller))
		}
	}
	return family
}
