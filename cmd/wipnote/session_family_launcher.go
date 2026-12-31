package main

import (
	"os"

	"github.com/shakestzd/wipnote/core/agent"
)

// Resolve a known session directly. For resume-last only the hook knows
// which session the harness chose.
func resolveSessionFamilyID(projectDir, newSessionID, resumeID string, isResume bool) string {
	if isResume && resumeID == "" {
		return ""
	}
	if v := os.Getenv("WIPNOTE_SESSION_FAMILY_ID"); v != "" {
		return v
	}
	if isResume {
		if fam := agent.SessionFamilyFor(projectDir, resumeID); fam != "" {
			return fam
		}
	}
	return newSessionID
}

// persistLauncherSessionFamily writes the session→family mapping to the
// project's family index and writes the per-session state file. This is the
// CONCRETE write path that survives even if the SessionStart hook never fires
// (e.g. harness spawned without hooks configured).
//
// agentID is "codex" or "antigravity" (the harness name).
// Errors are silently ignored — this is a best-effort durability write;
// hook handlers are the authoritative path for DB writes.
func persistLauncherSessionFamily(projectDir, sessionID, agentID, familyID string) {
	if projectDir == "" || sessionID == "" || familyID == "" {
		return
	}
	_ = agent.RegisterSessionFamily(projectDir, sessionID, familyID)
	_ = agent.WriteSessionState(projectDir, sessionID, agentID, familyID)
}
