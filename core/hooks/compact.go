package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Keep summary instructions below the harness output limit.
const preCompactMaxChars = 4000

// PreCompact returns summary instructions when the session has active work.
func PreCompact(event *CloudEvent, projectDir string) string {
	sessionID := resolveSessionIDWithHarness(event)
	st := loadResumeState(projectDir, sessionID)
	if st == nil {
		return ""
	}
	return compactInstructions(st)
}

// compactInstructions tells the summariser what to keep. Claude Code uses the
// PreCompact hook's plain stdout as instructions for the summary.
func compactInstructions(st *resumeState) string {
	item := st.ID
	if st.Title != "" {
		item += " — " + clip(st.Title, 120)
	}
	lines := []string{
		"Keep this work item state in the summary:",
		"- Active work item: " + item,
	}
	if next := st.nextOpenStep(); next != "" {
		lines = append(lines, "- Current step: "+clip(next, 200))
	}
	lines = append(lines,
		"- The decisions made so far, and the reason for each",
		"- The files changed so far",
		"- The next step to take",
		fmt.Sprintf("After compaction the agent can run `wipnote context-pack %s` for the full brief.", st.ID),
	)
	return clip(strings.Join(lines, "\n"), preCompactMaxChars)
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
// sees a half-written snapshot.
func writeSessionFile(projectDir, sessionID, name string, data []byte) error {
	path, err := sessionFilePath(projectDir, sessionID, name)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
