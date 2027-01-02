package hooks

import (
	"os"
	"path/filepath"
	"time"

	"github.com/shakestzd/wipnote/core/agent"
	"github.com/shakestzd/wipnote/core/claimledger"
)

// This file holds the writes SessionEnd makes INSIDE the harness's window
// (Claude Code: 1.5s, "Timeouts set on plugin-provided hooks don't raise the
// budget"). Closing scans holders and may migrate legacy shards. It spawns no process.

// closeSessionClaimsAndLedger stamps the end on the session's ledger row and
// closes its open claim episodes, using the END TIME AND OUTCOME FROM THE NOTE.
// Catch-up calls it too, so a cancelled hook and a finished one record the same
// interval. Returns whether all session claims have closed.
func closeSessionClaimsAndLedger(projectDir string, note SessionEndNote) bool {
	end := note.EndTime()
	recordSessionLedgerClose(projectDir, note.SessionID, end)
	return closeClaimEpisodesCheap(projectDir, note.SessionID, note.ClaimOutcome(), end, note.Reason == "clear")
}

// cheapClaimRoots lists the root sessions whose shard may hold sessionID's
// episodes, without reading the ledger: the session itself (under Claude Code
// subagents share the root's id, so this is the usual answer), the exported
// parent, and the recorded session-family root.
func cheapClaimRoots(projectDir, sessionID string) []string {
	roots := []string{sessionID}
	add := func(r string) {
		if r == "" {
			return
		}
		for _, have := range roots {
			if have == r {
				return
			}
		}
		roots = append(roots, r)
	}
	add(os.Getenv("WIPNOTE_PARENT_SESSION"))
	add(agent.SessionFamilyFor(projectDir, sessionID))
	return roots
}

// Close from holder records even when a crash prevented the first audit write.
// An unmatched live root still needs the deep catch-up pass.
func closeClaimEpisodesCheap(projectDir, sessionID string, outcome claimledger.Outcome, endedAt time.Time, intentional ...bool) bool {
	clear := len(intentional) > 0 && intentional[0]
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	store := claimledger.NewStore(wipnoteDir)
	for _, root := range cheapClaimRoots(projectDir, sessionID) {

		n, err := store.CloseSession(root, sessionID, outcome, endedAt, clear)
		if err != nil {
			debugLog(projectDir, "[claim-ledger] close episodes for %s: %v", sessionID[:minLen(sessionID, 8)], err)
			continue
		}
		if n > 0 {
			debugLog(projectDir, "[claim-ledger] closed %d episode(s) as %s for session %s", n, outcome, sessionID[:minLen(sessionID, 8)])
		}
	}
	rows, err := store.CurrentClaims()
	for _, e := range rows {
		if e.SessionID == sessionID && (!clear || e.SwitchID == "") {
			return false
		}
	}
	return err == nil
}

// termCollector sends the session's collector one SIGTERM and moves on. It does
// not wait, does not SIGKILL and leaves the pid file: the collector may ignore
// SIGTERM, and a hook has 1.5s. CatchUpEndedSessions drains or kills it later.
func termCollector(projectDir, sessionID string) {
	signalCollectorDirWait(projectDir, sessionID, 0, false)
	if launcher := os.Getenv("WIPNOTE_OTEL_SESSION_ID"); launcher != "" && launcher != sessionID &&
		filepath.Base(launcher) == launcher && launcher != ".." && launcher != "." {
		signalCollectorDirWait(projectDir, launcher, 0, false)
	}
}
