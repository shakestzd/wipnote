package hooks

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// bindAntigravityWorker writes the bind event of an agy delegate worker at
// its first prompt hook (feat-5b7d42f2). The agy plugin has no SessionStart
// handler, and agy 1.5.20 fires SessionStart and the first PreInvocation in
// the same second, so the first prompt is the earliest hook wipnote sees.
//
// The worker's events file is the marker: it does not exist before the bind,
// so a later prompt of the same conversation binds nothing. A conversation
// started by /clear has a new id and binds as a second session of the run.
func bindAntigravityWorker(event *CloudEvent, projectDir, sessionID string) {
	if event == nil || event.Harness != HarnessAntigravity {
		return
	}
	run := strings.TrimSpace(os.Getenv(DelegateRunEnv))
	if run == "" || projectDir == "" || !delegateRunRe.MatchString(run) || !delegateWriterRe.MatchString(sessionID) {
		return
	}
	events := filepath.Join(projectDir, ".wipnote", "delegate", "runs", run, "events-"+sessionID+".ndjson")
	if _, err := os.Lstat(events); !errors.Is(err, fs.ErrNotExist) {
		return // bound before, or the file cannot be read: write nothing
	}
	recordDelegateHook(event, projectDir, sessionID, "session_start")
}

// recordDelegatePrompt writes a worker's prompt event. For an agy worker the
// bind goes first, so it is the first line of the session's events file.
func recordDelegatePrompt(event *CloudEvent, projectDir, sessionID string) {
	bindAntigravityWorker(event, projectDir, sessionID)
	recordDelegateHook(event, projectDir, sessionID, "prompt")
}
