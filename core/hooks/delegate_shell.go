package hooks

import (
	"github.com/shakestzd/wipnote/core/ingest"
	"github.com/shakestzd/wipnote/core/runledger"
)

// The end of a delegate worker's background shell. Claude
// fires PostToolUse when such a shell starts, not when it ends, so that
// tool_end is marked background and closes nothing. The shell really ends
// with one of two later tool_end events:
//
//   - the one written for its task-notification, whatever the status, at the
//     Stop or UserPromptSubmit that reads it (runs_transcript.go);
//   - the one of the TaskStop call that ended it. Claude sends no
//     notification then, so the event names the task instead.
//
// A subagent's shell also ends with its subagent (session/observe.go).
//
// The run ledger shares the detection (classifyClaudeLaunch). Codex and
// Antigravity fire PostToolUse when the shell ends and are left alone.

// markBackgroundShell fills in what a successful Claude call says about a
// background shell: that it started one, or which one it stopped.
func markBackgroundShell(ev *DelegateEvent, event *CloudEvent) {
	if event.Harness != HarnessClaude {
		return
	}
	switch event.ToolName {
	case "Bash":
		if launch, ok := classifyClaudeLaunch(event); ok {
			ev.Background, ev.Task = true, launch.taskID
		}
	case "TaskStop", "KillShell": // KillShell is the tool's older name
		ev.Task = firstNonEmpty(stringField(event.ToolInput, "task_id"), stringField(event.ToolInput, "shell_id"))
	}
}

// recordDelegateTaskEnd writes the tool_end a task-notification stands for,
// one for each task it names. A subagent's counts too: one that was stopped
// or failed may fire no SubagentStop, and its shells end with it. Only a
// monitor's is left out. It does nothing outside a delegate worker.
func recordDelegateTaskEnd(projectDir, sessionID string, note ingest.TaskNotification) {
	if note.Kind == runledger.KindMonitor {
		return
	}
	tool := "Bash"
	if note.Kind == runledger.KindSubagent {
		tool = "Agent"
	}
	for _, task := range note.TaskIDs {
		RecordDelegateEvent(projectDir, DelegateEvent{Kind: "tool_end", SID: sessionID, Tool: tool, ToolUseID: note.ToolUseID, Task: task})
	}
}
