package hooks

import (
	"os"
	"path/filepath"
	"strings"
)

// sessionModelFileName records the session's model beside .permission-mode.
// Most hook events carry no model, so later hooks read it here (feat-033fec2e).
const sessionModelFileName = ".session-model"

// recordSessionModel stores model for the session. An empty model keeps the
// last record: Claude Code may omit the field.
func recordSessionModel(projectDir, sessionID, model string) {
	model = strings.TrimSpace(model)
	if model == "" || sessionID == "" || !IswipnoteProject(projectDir) {
		return
	}
	dir := filepath.Join(projectDir, ".wipnote", "sessions", sessionID)
	err := os.MkdirAll(dir, 0o755)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, sessionModelFileName), []byte(model+"\n"), 0o644)
	}
	if err != nil {
		LogError("sessionModel", sessionID, err.Error())
	}
}

// SessionModel is the recorded model of the session, or "" when unknown.
func SessionModel(projectDir, sessionID string) string {
	if projectDir == "" || sessionID == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(projectDir, ".wipnote", "sessions", sessionID, sessionModelFileName))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// PostModelSwitch records the model the session switched to.
func PostModelSwitch(event *CloudEvent) (*HookResult, error) {
	sessionID := resolveSessionIDWithHarness(event)
	recordSessionModel(ResolveProjectDir(event.CWD, event.SessionID), sessionID, event.ToModel)
	return &HookResult{}, nil
}
