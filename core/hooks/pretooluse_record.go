package hooks

import (
	"encoding/json"
	"fmt"
	"strings"
)

// recordEventAndAllow records the tool call in the canonical tool log and
// returns an allow result. Used by the plan mode bypass and the normal
// flow to avoid duplicating the event recording logic.
func recordEventAndAllow(event *CloudEvent, ctx *toolUseContext) (*HookResult, error) {
	inputSummary := SummariseInput(event.ToolName, event.ToolInput)

	// Normalize path fields to repo-relative before storage so that captured
	// artifacts remain stable across machines and worktrees. Bash "command"
	// fields are deliberately excluded (see normalizeToolInputPaths).
	toolInputStr := marshalToolInput(event.ToolName, event.ToolInput)

	// The canonical record of the tool call (bug-a3b17225): the guards, the
	// Stop event count, the session-end file pointers and the orphan sweep
	// all read it. Best-effort and bounded. A tool the record hook skips gets
	// no start either, since no completion would ever pair it and the orphan
	// sweep would mark the call aborted (bug-1cd6a8aa).
	if !recordSkipsEvent(event) {
		appendCanonicalToolEvent(ctx.ProjectDir, ctx.SessionID, canonicalToolEvent{
			Tool:    event.ToolName,
			Agent:   ctx.AgentID,
			Summary: inputSummary,
			Input:   toolInputStr,
			ID:      toolCallEventID(ctx.SessionID, event.ToolUseID),
			TS:      toolLogNow().Unix(),
			Parent:  codeModeParentFor(event, ctx),
		})
		// A Codex shell call starts a run record here (feat-36658c22).
		recordRunFromPreToolUse(event, ctx)
	}

	result := &HookResult{}
	// bug-190950e0: this is the single choke point every "allow" exit of
	// PreToolUse passes through, so patching it here (rather than each call
	// site) covers plan-mode bypass and the plain allow path uniformly, without touching any block/gate decision
	// above — this only ever runs once a tool call has already been allowed.
	applyClaimAgentPropagation(event, result)
	return result, nil
}

// SummariseInput builds a short human-readable summary of tool input.
func SummariseInput(toolName string, input map[string]any) string {
	if input == nil {
		return toolName
	}

	// Read tool: include offset/limit as line range suffix.
	if toolName == "Read" {
		return summariseReadInput(input)
	}

	// Code Mode's REPL tool carries a script, not a path.
	if toolName == "REPL" {
		return summariseREPLInput(input)
	}

	// For file tools, use the path.
	for _, key := range []string{"path", "file_path", "command", "cmd", "query", "prompt"} {
		if v, ok := input[key].(string); ok && v != "" {
			if len(v) > 120 {
				v = v[:120] + "…"
			}
			return v
		}
	}
	// Fallback: compact JSON of first 200 chars.
	b, _ := json.Marshal(input)
	s := string(b)
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// summariseREPLInput summarises a Claude Code Code Mode call (feat-c52e8eba):
// the REPL tool runs model-written JavaScript from tool_input.code. The
// script's own description names it best. Without one, the first line that
// says something does better than a JSON blob of the whole source.
func summariseREPLInput(input map[string]any) string {
	if desc, _ := input["description"].(string); strings.TrimSpace(desc) != "" {
		desc = strings.TrimSpace(desc)
		if len(desc) > 120 {
			desc = desc[:120] + "…"
		}
		return desc
	}
	code, _ := input["code"].(string)
	for _, line := range strings.Split(code, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 120 {
			line = line[:120] + "…"
		}
		return line
	}
	return "REPL"
}

// summariseReadInput builds a summary for the Read tool that includes the file
// path and optional line range from offset/limit parameters.
// Examples:
//
//	"/path/to/file.go"              — no offset/limit
//	"/path/to/file.go [100:150]"    — offset=100, limit=50
//	"/path/to/file.go [100:]"       — offset=100, no limit
//	"/path/to/file.go [:50]"        — no offset, limit=50
func summariseReadInput(input map[string]any) string {
	filePath := extractFilePath(input)
	if filePath == "" {
		return "Read"
	}

	offset := toInt(input["offset"])
	limit := toInt(input["limit"])

	if offset > 0 || limit > 0 {
		switch {
		case offset > 0 && limit > 0:
			filePath += fmt.Sprintf(" [%d:%d]", offset, offset+limit)
		case offset > 0:
			filePath += fmt.Sprintf(" [%d:]", offset)
		default:
			filePath += fmt.Sprintf(" [:%d]", limit)
		}
	}

	if len(filePath) > 120 {
		filePath = filePath[:120] + "…"
	}
	return filePath
}

// toInt converts a JSON number (float64) to int, returning 0 for non-numeric values.
func toInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}
