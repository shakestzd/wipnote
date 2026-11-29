package hooks

import (
	"encoding/json"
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
//
// agy fires PreInvocation before every model call, so one task brings several
// prompt hooks. Only the first of a turn is the turn's start (feat-5b7d42f2).
func recordDelegatePrompt(event *CloudEvent, projectDir, sessionID string) {
	bindAntigravityWorker(event, projectDir, sessionID)
	if agyTurnRunning(event, projectDir, sessionID) {
		return
	}
	recordDelegateHook(event, projectDir, sessionID, "prompt")
}

// agyTurnTail is how much of the events file the turn check reads. A long
// turn writes two tool events per call, so the usual tail would lose its
// prompt line.
const agyTurnTail = 1 << 20

// agyTurnRunning reports a prompt hook of an agy worker that is a later model
// call of a turn already recorded: the session's last turn event is a prompt,
// and the worker has no task that is still unacked. An unacked task means a
// new turn, even when the turn before it ended with no Stop hook.
func agyTurnRunning(event *CloudEvent, projectDir, sessionID string) bool {
	if event == nil || event.Harness != HarnessAntigravity {
		return false
	}
	run := strings.TrimSpace(os.Getenv(DelegateRunEnv))
	if projectDir == "" || !delegateRunRe.MatchString(run) || !delegateWriterRe.MatchString(sessionID) {
		return false
	}
	events := filepath.Join(projectDir, ".wipnote", "delegate", "runs", run, "events-"+sessionID+".ndjson")
	last := ""
	for _, l := range strings.Split(string(readDelegateTailN(events, agyTurnTail)), "\n") {
		var ev struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal([]byte(l), &ev) != nil {
			continue
		}
		switch ev.Kind {
		case "prompt", "stop", "error", "session_start", "session_end":
			last = ev.Kind
		}
	}
	if last != "prompt" {
		return false
	}
	ack := delegateNewestTaskAck(projectDir)
	if ack == "" {
		return true
	}
	_, err := os.Lstat(ack)
	return err == nil
}
