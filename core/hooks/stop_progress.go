package hooks

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/models"
	"github.com/shakestzd/wipnote/core/usage"
)

func stopProgressNudge(event *CloudEvent, projectDir, sessionID string) *HookResult {
	if event.StopHookActive || !usableSessionID(sessionID) || isSubagentEvent(event) || isSubagent() || usage.IsSubagentTranscript(event.TranscriptPath) {
		return nil
	}
	// A nested harness can run in the worker's own session. The reminder is the
	// worker's, and claiming it here would use it up.
	if delegateNested(projectDir) {
		return nil
	}
	id := canonicalActiveWorkItem(projectDir, sessionID)
	if id == "" {
		return nil
	}
	node := canonicalWorkItemNode(projectDir, id)
	if node == nil || node.Status != models.StatusInProgress {
		return nil
	}
	store := filepath.Join(projectDir, ".wipnote")
	start := rootSessionStart(store, sessionID)
	if start.IsZero() {
		return nil
	}
	notes, err := node.ProgressNotes()
	if err != nil {
		return nil
	}
	for _, note := range notes {
		if !note.Time.Before(start) {
			return nil
		}
	}
	if len(sessionFilesTouched(projectDir, sessionID, 1)) == 0 || !claimSessionOnce(store, sessionID, "progress-note") {
		return nil
	}
	return &HookResult{Decision: "block", Reason: fmt.Sprintf("Before stopping, record your progress with `wipnote note %s --kind state \"what you verified, what failed, decisions and next action\"`.", id)}
}

// Read only the session header, regardless of the size of the activity log.
func rootSessionStart(store, sessionID string) time.Time {
	f, err := os.Open(filepath.Join(store, "sessions", sessionID+".html"))
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8192))
	if err != nil {
		return time.Time{}
	}
	header, _, _ := strings.Cut(string(data), `data-start-commit=`)
	if !strings.Contains(header, `data-is-subagent="false"`) {
		return time.Time{}
	}
	_, rest, _ := strings.Cut(header, `data-started-at="`)
	raw, _, _ := strings.Cut(rest, `"`)
	start, _ := time.Parse(time.RFC3339, raw)
	return start
}
