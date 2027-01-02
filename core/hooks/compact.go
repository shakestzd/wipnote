package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/filelock"
)

// Keep summary instructions below the harness output limit.
const preCompactMaxChars = 4000

// PreCompact returns summary instructions for active work or session history.
func PreCompact(event *CloudEvent, projectDir string) string {
	sessionID := resolveSessionIDWithHarness(event)
	brief := BuildResumeBrief(projectDir, sessionID)
	if brief == "" {
		return ""
	}
	return clip("Keep this work item state in the summary, including decisions, files changed and the next step:\n"+brief, preCompactMaxChars)
}

// PostCompact acknowledges compaction without retaining the summary.
func PostCompact(*CloudEvent, string) (*HookResult, error) {
	return &HookResult{}, nil
}

// usableSessionID reports whether an id names one folder under the sessions
// folder.
func usableSessionID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\`) && id != "." && id != ".."
}

// sessionFilePath is where a session's own files live, or an error for a
// session id that would leave the sessions folder.
func sessionFilePath(projectDir, sessionID, name string) (string, error) {
	if !usableSessionID(sessionID) {
		return "", fmt.Errorf("unusable session id %q", sessionID)
	}
	dir := filepath.Join(projectDir, ".wipnote", "sessions", sessionID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// writeSessionFile replaces a file in the session folder, so a reader never
// sees a half-written snapshot and a power cut cannot undo it.
func writeSessionFile(projectDir, sessionID, name string, data []byte) error {
	path, err := sessionFilePath(projectDir, sessionID, name)
	if err != nil {
		return err
	}
	return filelock.WriteFileAtomic(path, data, 0o644)
}
