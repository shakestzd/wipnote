package hooks

import (
	"fmt"
	"path/filepath"
	"time"
)

// SessionEnd handles the SessionEnd Claude Code hook event.
// It records the session's end durably and closes its ledger row and claims.
//
// Cross-harness session-end coverage (feat-793844bd slice-4 part c):
//   - Claude Code: native SessionEnd event → this handler.
//   - Gemini CLI:  Stop event is mapped to geminiEventName "SessionEnd" with
//     geminiHandler "session-end" in packages/plugin-core/manifest.json, so
//     Gemini reaches this handler and releases claims on session exit.
//   - Codex CLI:   emits TaskComplete (its session-end-equivalent lifecycle
//     event); manifest.json wires TaskComplete → "session-end" for the codex
//     target, so Codex also reaches this handler.
//
// Honest liveness (db.SessionLivenessByHeartbeat) is the cross-harness safety
// net layered UNDERNEATH all three: even if a harness's session-end event
// never fires (crash, kill -9, network drop), a session whose newest claim
// heartbeat is stale is reported not-live and its lease is reaped — so
// liveness never depends on a session-end event arriving. This is why no
// invented Codex-specific hook is needed: TaskComplete already covers the
// graceful path, and heartbeat-recency + lease reap cover the abrupt path.
//
// Design (bug-1daed6d6): Claude Code gives a plugin SessionEnd hook 1.5s and
// ignores the "timeout" in hooks.json, then cancels it. So this handler does
// only what must survive: the durable end note first, then the ledger row and
// the claim episodes, then one SIGTERM to the collector. Everything else (end
// commit, handoff, lineage, features worked on, spike-worktree cleanup, the
// collector drain, the telemetry finalize) runs in CatchUpEndedSessions, which
// reads the note and is idempotent. Steps that Stop already performs
// (FinalizeSessionHTML, backfillMissedUserPrompts, runSessionExitReconcile) are
// intentionally omitted here to avoid duplicated work.
func SessionEnd(event *CloudEvent, projectDir string) (*HookResult, error) {
	sessionID := EnvSessionID(event.SessionID)
	if sessionID == "" {
		return &HookResult{Continue: true}, nil
	}

	// A delegate worker's end reason first: one bounded append, no lock.
	recordDelegateEnd(event, projectDir, sessionID, "session_end", event.Reason)

	// 0. Denied calls count as failed (feat-ddeaa0d1). This runs before the
	// end note: once the note exists a concurrent session-start sweep may call
	// any unmatched start aborted. The pass reads a bounded transcript tail and
	// never waits on a lock, so it costs milliseconds.
	recordTranscriptFailuresFor(event, projectDir, sessionID)
	// Codex starts that never reported back are not runs (feat-36658c22).
	pruneCodexPendingRuns(projectDir, sessionID)

	// 1. The durable end note, before anything that can be slow. If the harness
	// cancels this hook at any later point, catch-up finishes from the note.
	RecordSessionEndNote(event, projectDir)
	note, ok := ReadSessionEndNote(projectDir, sessionID)
	if !ok {
		note = SessionEndNote{SessionID: sessionID, EndedAt: time.Now().UTC().Format(time.RFC3339Nano), Reason: event.Reason, TranscriptPath: event.TranscriptPath}
	}

	// The session's active item, read before step 2 closes its claims, so a
	// draft saved in step 4 still names it. "" when the payload names no
	// scratchpad.
	scratchSession := resolveStopSessionID(event)
	scratchItem := scratchWorkItem(event, projectDir, scratchSession)

	// 2. The essential writes, all local file or in-memory work: no git, no
	// full ledger scan, no waiting on another process.
	closeSessionClaimsAndLedger(projectDir, note)

	// 3. One SIGTERM to the collector, no wait. Draining it, the telemetry
	// finalize, the handoff and the rest run in CatchUpEndedSessions.
	termCollector(projectDir, sessionID)

	// 4. Authored scratch drafts, last (feat-7884b1d0). A print-mode session
	// may end with no Stop, so this is its only capture. It is the same
	// bounded pass Stop runs, into the same folder. It comes after the
	// essential writes: if the harness cancels the hook here, the session is
	// already closed and only a draft copy is lost.
	captureScratch(event, projectDir, scratchSession, scratchItem)

	return &HookResult{Continue: true}, nil
}

// SessionResume handles the SessionResume Claude Code hook event. It refreshes
// the session's pid anchor and env vars.
func SessionResume(event *CloudEvent, projectDir string) (*HookResult, error) {
	sessionID := EnvSessionID(event.SessionID)
	if sessionID == "" {
		return &HookResult{Continue: true}, nil
	}

	// Refresh the session process-liveness anchor (feat-0a7db952, slice-1).
	// On resume the new launcher rewrote .launch-mode with the LIVE pid, so
	// re-resolving picks it up. Without this the resumed session would carry the
	// dead pre-resume pid and be false-reaped. Best-effort: a write failure must
	// NEVER block the hook; when NO fresh owner resolves, updateSessionPIDAnchor
	// REMOVES any stale pre-existing anchor (degrade to LIVE) rather than leaving
	// a dead pid in place.
	sessDir := filepath.Join(projectDir, ".wipnote", "sessions", sessionID)
	updateSessionPIDAnchor(projectDir, sessDir)

	// Re-export env vars so downstream hooks have the session ID.
	writeEnvVars(sessionID, projectDir, activeSessionHarness(event))

	msg := fmt.Sprintf("[wipnote] Session %s resumed.", sessionID[:minLen(sessionID, 8)])

	// Resuming after the cache expired rewrites the whole context: say what
	// that costs against a fresh session, to the user only (systemMessage),
	// so the model-visible resume text stays byte-identical.
	in := coldResumeInput{ctx: event.ContextTokens}
	if event.ContextTokens > 0 {
		in.expired = &event.PromptCacheLikelyExpired
	}
	note := usageColdResume(event, projectDir, sessionID, in, time.Now())
	return &HookResult{Continue: true, AdditionalContext: msg, SystemMessage: note}, nil
}

func minLen(s string, n int) int {
	if len(s) < n {
		return len(s)
	}
	return n
}
