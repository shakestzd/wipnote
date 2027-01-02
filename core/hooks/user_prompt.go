package hooks

import (
	"fmt"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/core/ingest"
)

// UserPrompt handles the UserPromptSubmit Claude Code hook event.
// It returns the active work item (the session's open claim) as a
// terse one-liner.
func UserPrompt(event *CloudEvent) (*HookResult, error) {
	sessionID := resolveSessionIDWithHarness(event)
	if sessionID == "" || event.Prompt == "" {
		return &HookResult{Continue: true}, nil
	}

	// Skip subagent-dispatched prompts. Subagent prompts are already captured via
	// the SubagentStart handler's task_delegation event, which links to the
	// orchestrator's UserQuery as parent. Recording a separate UserQuery row for
	// the subagent would create a duplicate top-level turn. The task_delegation
	// and subsequent subagent tool calls provide full lineage and prompt context.
	if isSubagentEvent(event) {
		return &HookResult{Continue: true}, nil
	}

	projectDir := ResolveProjectDir(event.CWD, event.SessionID)
	// The cold-resume note is user-only. The first prompt of an idle gap is
	// held when usage.cold_resume_block is on, so it spends nothing.
	now := time.Now()
	var recovery HookResult
	reason, coldNote := guardPrompt(projectDir, sessionID, event, now, &recovery)
	if reason != "" {
		return &HookResult{Decision: "block", Reason: reason}, nil
	}
	result, err := userPromptResult(event, projectDir, sessionID)
	if result != nil {
		if recovery.AdditionalContext != "" {
			result.AdditionalContext = joinSessionStartContext(recovery.AdditionalContext, result.AdditionalContext)
		}
		if coldNote != "" {
			result.SystemMessage = coldNote
		}
	}
	return result, err
}

// userPromptResult is the UserPromptSubmit work after the usage check.
func userPromptResult(event *CloudEvent, projectDir, sessionID string) (*HookResult, error) {
	ClaimLaunchWorkItem(projectDir, sessionID)
	recordDelegatePrompt(event, projectDir, sessionID)
	// Background tasks that ended while the agent waited (feat-36658c22). After
	// the prompt event: a worker's shell end written first would show an ended
	// turn with no shell, an idle worker, until the prompt.
	syncTranscriptRunsFor(event, projectDir, sessionID, runPromptPass)
	// The open claim in the canonical claim ledger is the active work item. A
	// claim held by another session in the family counts too (bug-179ff925).
	featureID := canonicalFamilyActiveWorkItem(projectDir, sessionID)

	promptSummary := sanitizePrompt(event.Prompt)
	if promptSummary == "" || ingest.IsSystemMessage(promptSummary) {
		return &HookResult{Continue: true}, nil
	}

	// Per-turn context is only the terse active-item line. The keyword
	// classifier that added delegation directives on every prompt was retired:
	// the launcher system prompt already states the delegation rules once.
	result := &HookResult{}
	if hint := activeLineIfChanged(projectDir, sessionID, featureID); hint != "" {
		result.AdditionalContext = hint
	} else {
		result.Continue = true
	}
	// An item title due now wins; else a generated title (feat-00e8112d).
	title := pendingSessionTitle(projectDir, sessionID, featureID)
	if title == "" {
		title = generatedTitleOnPrompt(event, projectDir, sessionID, featureID, promptSummary)
	} else {
		_ = takePendingGeneratedTitle(projectDir, sessionID)
	}
	if title != "" {
		result.HookSpecificOutput = &HookSpecificOutput{SessionTitle: title}
	}
	return result, nil
}

// activeLineIfChanged returns the ACTIVE line only when the item differs from
// the last one announced in this session. The line repeated on every prompt
// and after about 50 prompts cost more than the system prompt (feat-61944b76).
func activeLineIfChanged(projectDir, sessionID, featureID string) string {
	if featureID == "" {
		return ""
	}
	if !claimAnnouncedItem(projectDir, sessionID, featureID) {
		return ""
	}
	return buildActiveItemOneLiner(projectDir, featureID)
}

// buildActiveItemOneLiner returns a terse "ACTIVE: <id> — <title>" string when
// an active item is set, or empty string when none. Used per-turn in
// UserPromptSubmit. The title is read from the work item's canonical HTML.
func buildActiveItemOneLiner(projectDir, featureID string) string {
	if featureID == "" {
		return ""
	}
	if title := canonicalWorkItemTitle(projectDir, featureID); title != "" {
		return fmt.Sprintf("ACTIVE: %s — %s", featureID, title)
	}
	return fmt.Sprintf("ACTIVE: %s", featureID)
}

// sanitizePrompt strips XML notification/reminder blocks from prompt text.
func sanitizePrompt(s string) string {
	for _, tag := range []string{"task-notification", "system-reminder", "command-message", "local-command-caveat"} {
		open := "<" + tag + ">"
		close := "</" + tag + ">"
		for {
			i := strings.Index(s, open)
			if i == -1 {
				break
			}
			j := strings.Index(s[i:], close)
			if j == -1 {
				s = s[:i]
				break
			}
			s = s[:i] + s[i+j+len(close):]
		}
	}
	// Strip lines that are just notification artifacts
	var cleaned []string
	for line := range strings.SplitSeq(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "Full transcript available at:") {
			continue
		}
		if strings.HasPrefix(trimmed, "Read the output file to retrieve") {
			continue
		}
		cleaned = append(cleaned, trimmed)
	}
	return strings.TrimSpace(strings.Join(cleaned, "\n"))
}

func joinLines(lines []string) string {
	result := ""
	for i, l := range lines {
		result += l
		if i < len(lines)-1 {
			result += "\n"
		}
	}
	return result
}
