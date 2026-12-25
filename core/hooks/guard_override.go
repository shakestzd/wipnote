package hooks

import (
	"fmt"
	"io"
	"os"
)

// guardOverrideEnvVar is the operator-only kill switch that disables every
// PreToolUse guard. It exists for break-glass recovery by a human and is
// deliberately never named in any agent-visible block message (GH-#164): an
// agent that reads "to proceed anyway, export X" treats it as an instruction.
const guardOverrideEnvVar = "WIPNOTE_GUARDS_OFF"

// guardOverrideStderr is where the override warning is written; tests swap it.
var guardOverrideStderr io.Writer = os.Stderr

// guardOverrideEnabled reports whether the kill switch is set.
func guardOverrideEnabled() bool {
	return os.Getenv(guardOverrideEnvVar) == "1"
}

// guardOverrideToolName is the tool_name under which an honoured override is
// recorded in the session's canonical tool log.
const guardOverrideToolName = "GuardOverride"

// recordGuardOverride makes an honoured kill switch loud: a stderr warning, a
// debug-log line under WIPNOTE_DEBUG=1, and a GuardOverride line in the
// session's tool log that names the active work item. Best-effort — never
// blocks the hook.
func recordGuardOverride(event *CloudEvent) {
	toolName := event.ToolName
	if toolName == "" {
		toolName = "(unknown tool)"
	}
	fmt.Fprintf(guardOverrideStderr,
		"wipnote: WARNING %s=1 is set — all PreToolUse guards are disabled for %s. "+
			"This override is recorded as a %s event.\n",
		guardOverrideEnvVar, toolName, guardOverrideToolName)

	sessionID := resolveSessionIDWithHarness(event)
	projectDir := ResolveProjectDir(event.CWD, event.SessionID)
	workItem := canonicalActiveWorkItem(projectDir, sessionID)
	debugLog(projectDir, "[guard_override] %s=1 honoured tool=%s session=%s item=%s",
		guardOverrideEnvVar, toolName, sessionID, workItem)
	if sessionID == "" {
		return
	}
	// The item goes before the tool name: the log cuts long summaries.
	on := ""
	if workItem != "" {
		on = " on " + workItem
	}
	summary := fmt.Sprintf("Guard override honoured%s: %s=1 disabled all PreToolUse guards for %s", on, guardOverrideEnvVar, toolName)
	// The canonical record (feat-af8d1689): this line is what makes the
	// override part of the lineage.
	appendCanonicalToolEvent(projectDir, sessionID, canonicalToolEvent{Tool: guardOverrideToolName,
		Agent: resolveAgentID(event), Summary: summary, Input: SummariseInput(event.ToolName, event.ToolInput)})
}
