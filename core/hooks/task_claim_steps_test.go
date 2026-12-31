package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// taskClaimProject is a temp wipnote project for the task hooks. With claim
// set, the session holds an open claim on feat-abcd1234 in the canonical
// claim ledger, the way `wipnote feature start` records it.
func taskClaimProject(t *testing.T, sessionID string, claim bool) string {
	t.Helper()
	unsetenv(t, "WIPNOTE_PROJECT_DIR")
	unsetenv(t, "CLAUDE_PROJECT_DIR")
	projectDir := t.TempDir()
	wipnoteDir := filepath.Join(projectDir, ".wipnote")
	if err := os.MkdirAll(wipnoteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if claim {
		openCanonicalClaim(t, wipnoteDir, sessionID, sessionID, "claude-code", "feat-abcd1234")
	}
	return projectDir
}
