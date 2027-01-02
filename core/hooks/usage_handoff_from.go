package hooks

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/shakestzd/wipnote/core/usage"
)

// A named handoff: `wipnote claude --handoff-from <session>` starts a new
// session with exactly that session's brief while that session stays open.
// The newest-ended-session search (latestHandoff) cannot serve it, because it
// skips every session that is still running.

// HandoffFromEnv names the source session to the SessionStart hook of the
// session the launcher starts.
const HandoffFromEnv = "WIPNOTE_HANDOFF_FROM"

// OfferHandoff checks that source has a handoff to give and makes it
// available: one already picked up is offered again, since a person who names
// the session asks for its brief.
func OfferHandoff(projectDir, source string, now time.Time) error {
	if !usableSessionID(source) {
		return fmt.Errorf("unusable session id %q", source)
	}
	newest, consumed := readHandoffLog(projectDir)
	rec, ok := newest[source]
	if !ok {
		return errors.New("session " + source + " has no handoff in this project: write one with `wipnote usage cold --fresh-start --session " + source + "`")
	}
	if !consumed[source].Before(rec.Time) {
		rec.Time = now.UTC()
		rec.Fresh = false // the fresh start was used; a later /clear is not one
		if err := appendHandoffRecord(projectDir, rec); err != nil {
			return fmt.Errorf("offer the handoff of session %s again: %w", source, err)
		}
	}
	return nil
}

// HandoffItem is the work item the newest handoff of session source resumes, or "".
func HandoffItem(projectDir, source string) string {
	newest, _ := readHandoffLog(projectDir)
	return newest[source].Item
}

// handoffFromEnv is the source session of this start, or "". Only a startup
// counts: the variable lives as long as the session's process, and a /clear or
// a resume in it must not take the brief. A delegate worker has its own brief.
func handoffFromEnv(event *CloudEvent) string {
	if event.Source != "startup" || os.Getenv(DelegateRunEnv) != "" {
		return ""
	}
	return os.Getenv(HandoffFromEnv)
}

// pickUpHandoffFrom takes over source, running or not, once: its claims move
// (claim is the sentence about them) and brief is its brief in full. After that
// brief only points at source's handoff file.
func pickUpHandoffFrom(projectDir, sessionID, source string, now time.Time) (claim, brief string) {
	if !usableSessionID(source) || source == sessionID {
		return "", ""
	}
	newest, consumed := readHandoffLog(projectDir)
	rec, ok := newest[source]
	switch {
	case !ok:
		return "", ""
	case !consumed[source].Before(rec.Time):
		return "", handoffPointer("session "+source, rec)
	}
	return consumeHandoff(projectDir, sessionID, rec, true, now)
}

// startupHandoff is the handoff a session start adds: that of the source the
// launcher named, and then never another session's, else what pickUpHandoff
// finds. usage.handoff switches only the brief: the claims move without it.
func startupHandoff(event *CloudEvent, projectDir, sessionID string, cfg usage.Config, now time.Time, result *HookResult) string {
	source := handoffFromEnv(event)
	if source == "" {
		afterClear := event.Source == "clear"
		if afterClear {
			if text, ok := clearSwitch(projectDir, sessionID, now, result); ok {
				return text
			}
		}
		if cfg.Handoff {
			return pickUpHandoff(projectDir, sessionID, afterClear, now)
		}
		if afterClear {
			return claimAfterFreshStart(projectDir, sessionID, now)
		}
		return ""
	}
	if !usableSessionID(source) {
		return ""
	}
	note := settleLaunchPrompt(projectDir, source)
	claim, brief := pickUpHandoffFrom(projectDir, sessionID, source, now)
	if !cfg.Handoff {
		brief = ""
	}
	return joinSessionStartContext(claim, brief, note)
}
