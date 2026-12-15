package hooks

import (
	"encoding/json"
	"os"
	"strings"
)

// Claude Code's Code Mode (feat-c52e8eba).
//
// In a Code Mode session the model writes JavaScript and the REPL tool runs
// it. Each tool call the script makes still fires PreToolUse and PostToolUse
// under the tool's usual name, but the payload carries no field that names the
// script. Two facts from a captured session (Claude Code 2.1.346) let wipnote
// rebuild the link: an inner call's tool_use_id starts with "repl_", and the
// inner calls arrive between the REPL call's own PreToolUse and PostToolUse.
const codeModeToolName = "REPL"

// isCodeModeInnerCall reports whether a tool call was made by a Code Mode
// script. "repl_" is the prefix the hooks were seen to send. "toolu_cc_" is
// the second prefix Claude Code's monitoring docs give for calls from code; no
// hook payload with it has been captured.
func isCodeModeInnerCall(toolUseID string) bool {
	return strings.HasPrefix(toolUseID, "repl_") || strings.HasPrefix(toolUseID, "toolu_cc_")
}

// codeModeLogLine is the part of a tool-log line the parent link reads: a
// start line (t set) or a completion line (done set).
type codeModeLogLine struct {
	Tool   string `json:"t"`
	Agent  string `json:"a"`
	ID     string `json:"id"`
	Parent string `json:"p"`
	Done   string `json:"done"`
}

// readCodeModeLogLines parses one session's tool log. A missing or unreadable
// log yields nothing, and the caller then records no parent.
func readCodeModeLogLines(projectDir, sessionID string) []codeModeLogLine {
	if projectDir == "" || sessionID == "" {
		return nil
	}
	data, err := os.ReadFile(canonicalToolLogPath(projectDir, sessionID))
	if err != nil {
		return nil
	}
	var lines []codeModeLogLine
	for _, raw := range strings.Split(string(data), "\n") {
		var rec codeModeLogLine
		if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &rec) != nil || rec.ID == "" {
			continue
		}
		lines = append(lines, rec)
	}
	return lines
}

// openCodeModeScript returns the event id of the newest REPL call by agentID
// that has no completion line yet, or "". That call is the script an inner
// call belongs to, because inner calls arrive while their script is open. A
// script that finished or moved to the background before its call leaves the
// call without a parent; a wrong parent would be worse than none.
func openCodeModeScript(projectDir, sessionID, agentID string) string {
	lines := readCodeModeLogLines(projectDir, sessionID)
	done := map[string]bool{}
	for _, rec := range lines {
		if rec.Done != "" {
			done[rec.ID] = true
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		rec := lines[i]
		if rec.Tool == codeModeToolName && rec.Agent == agentID && !done[rec.ID] {
			return rec.ID
		}
	}
	return ""
}

// recordedToolParent returns the parent PreToolUse stored on the start line of
// eventID, or "". PostToolUse reads it back so the session entry carries the
// same parent the start line does.
func recordedToolParent(projectDir, sessionID, eventID string) string {
	if eventID == "" {
		return ""
	}
	for _, rec := range readCodeModeLogLines(projectDir, sessionID) {
		if rec.Tool != "" && rec.ID == eventID {
			return rec.Parent
		}
	}
	return ""
}

// codeModeParentFor is the parent to record for a call at PreToolUse time.
func codeModeParentFor(event *CloudEvent, ctx *toolUseContext) string {
	if !isCodeModeInnerCall(event.ToolUseID) {
		return ""
	}
	return openCodeModeScript(ctx.ProjectDir, ctx.SessionID, ctx.AgentID)
}

// codeModeRecordedParent is the parent to write on a call's session entry at
// PostToolUse time: the one its start line recorded.
func codeModeRecordedParent(event *CloudEvent, ctx *toolUseContext) string {
	if !isCodeModeInnerCall(event.ToolUseID) {
		return ""
	}
	return recordedToolParent(ctx.ProjectDir, ctx.SessionID, toolCallEventID(ctx.SessionID, event.ToolUseID))
}
