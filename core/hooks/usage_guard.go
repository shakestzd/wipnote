package hooks

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/shakestzd/wipnote/core/containerwrite"
	"github.com/shakestzd/wipnote/core/usage"
	"github.com/tidwall/gjson"
)

// Usage levers on the tool path (feat: usage guard). PreToolUse inspects the
// call's strings only and never reads a transcript: it is on every tool call.
//
// Capabilities checked against https://code.claude.com/docs/en/hooks and the
// Claude Code 2.1.346 binary on 2026-12-12:
//   - PreToolUse hookSpecificOutput.updatedInput replaces the whole input, and
//     permission rules are then checked against the new input (tested with a
//     nested `claude -p`: an allowed `echo` rewritten to `touch` asked), so
//     the Bash wrapper runs only in the modes in usage.clip_bash_modes.
//   - PostToolUse hookSpecificOutput.updatedToolOutput replaces the result for
//     any tool; a replacement that does not match the tool's output shape is
//     ignored and the original goes on.
//   - systemMessage is shown to the user and is not model context.
//   - No hook output can run /clear or /compact or start a session, so the
//     handoff lever makes the reset one keystroke instead of doing it.

// usageStoreDir is the .wipnote/ folder of projectDir.
func usageStoreDir(projectDir string) string {
	if projectDir == "" {
		return ""
	}
	return filepath.Join(projectDir, ".wipnote")
}

// lookPathFn is a seam so tests do not depend on wipnote being on PATH.
var lookPathFn = exec.LookPath

// applyUsagePreTool rewrites an allowed Claude Code Bash or Read call to keep
// its output small. It runs after every other rewrite, on the input as they
// left it.
func applyUsagePreTool(event *CloudEvent, ctx *toolUseContext, result *HookResult) {
	if event == nil || ctx == nil || result == nil || result.Decision != "" || event.Harness != HarnessClaude {
		return
	}
	if event.ToolName != "Bash" && event.ToolName != "Read" {
		return
	}
	cfg := usage.LoadConfig(ctx.ProjectDir)
	input := event.ToolInput
	if result.HookSpecificOutput != nil && result.HookSpecificOutput.UpdatedInput != nil {
		input = result.HookSpecificOutput.UpdatedInput
	}
	switch event.ToolName {
	case "Bash":
		if updated, ok := clipBashInput(input, cfg, event.PermissionMode, ctx.ProjectDir); ok {
			setUpdatedInput(result, updated)
		}
	case "Read":
		if updated, note, ok := usage.ReadLimit(input, cfg); ok {
			setUpdatedInput(result, updated)
			if usageOnce(ctx.HgDir, ctx.SessionID, "usage-read-limit-note") {
				appendAdditionalContext(result, note) // the model needs it once; Read output shows line numbers after that
			}
			path, _ := input["file_path"].(string)
			usage.RecordAction(ctx.HgDir, usage.Action{Session: ctx.SessionID, Kind: usage.ActionReadLimit, Subject: path})
		}
	}
}

// clipBashInput returns the Bash input with its command wrapped in
// `wipnote clip --` when the command is on the noisy list and wrapping cannot
// change what it does.
func clipBashInput(input map[string]any, cfg usage.Config, mode, projectDir string) (map[string]any, bool) {
	if !cfg.ClipBash || input == nil || !cfg.ClipsInMode(mode) {
		return nil, false
	}
	if containerwrite.Active() {
		return nil, false // the clipper writes and prunes the shared clips folder
	}
	if bg, _ := input["run_in_background"].(bool); bg {
		return nil, false
	}
	cmd, _ := input["command"].(string)
	if _, ok := usage.ShouldClip(cmd, cfg.ClipCommands); !ok {
		return nil, false
	}
	if usage.LoadBashGuardRules(projectDir).Covers(cmd) {
		return nil, false // a deny or ask rule could name it: keep the command visible to it
	}
	if _, err := lookPathFn("wipnote"); err != nil {
		return nil, false
	}
	updated := make(map[string]any, len(input))
	for k, v := range input {
		updated[k] = v // updatedInput replaces the whole input: carry every field
	}
	updated["command"] = usage.WrapCommand(cmd)
	return updated, true
}

// usageOnce is claimSessionOnce for the usage levers: with no session or
// store to hold the marker it says no, so "once" never becomes "always".
func usageOnce(store, sessionID, key string) bool {
	if store == "" || sessionID == "" {
		return false
	}
	return claimSessionOnce(store, sessionID, key)
}

func setUpdatedInput(result *HookResult, updated map[string]any) {
	if result.HookSpecificOutput == nil {
		result.HookSpecificOutput = &HookSpecificOutput{}
	}
	result.HookSpecificOutput.HookEventName = "PreToolUse"
	result.HookSpecificOutput.UpdatedInput = updated
}

// PostToolUseClip trims a large MCP or browser tool result to a saved file
// (Claude Code PostToolUse, matcher ^mcp__ except the artifact db tools a
// mod polls, which bug-1cd6a8aa keeps off synchronous hooks). When the result is too big but
// in a shape it will not rewrite, it tells the model once per session per
// tool to ask for less.
func PostToolUseClip(event *CloudEvent) (*HookResult, error) {
	ok := &HookResult{Continue: true}
	if event == nil || !strings.HasPrefix(event.ToolName, "mcp__") || len(event.RawPayload) == 0 || containerwrite.Active() {
		return ok, nil // a container worker cannot keep the full copy in the shared clips folder
	}
	sessionID := resolveSessionIDWithHarness(event)
	projectDir := ResolveProjectDir(event.CWD, event.SessionID)
	cfg := usage.LoadConfig(projectDir)
	if !cfg.ClipMCP {
		return ok, nil
	}
	raw := gjson.GetBytes(event.RawPayload, "tool_response")
	if !raw.Exists() {
		return ok, nil
	}
	store := usageStoreDir(projectDir)
	res := usage.ClipToolOutput([]byte(raw.Raw), cfg.ClipMCPChars, filepath.Join(store, "clips"))
	switch {
	case res.Clipped:
		usage.RecordAction(store, usage.Action{Session: sessionID, Kind: usage.ActionMCPClip, Subject: event.ToolName, SavedChars: res.SavedChars, Path: res.Path})
		return &HookResult{Continue: true, HookSpecificOutput: &HookSpecificOutput{HookEventName: "PostToolUse", UpdatedToolOutput: res.Output}}, nil
	case res.TooBig && usageOnce(store, sessionID, "usage-mcp-advice-"+event.ToolName):
		usage.RecordAction(store, usage.Action{Session: sessionID, Kind: usage.ActionMCPAdvice, Subject: event.ToolName})
		return &HookResult{Continue: true, AdditionalContext: "wipnote: " + event.ToolName +
			" returned a very large result. Ask it for less next time (filters, a smaller page or selector), or run it in a subagent."}, nil
	}
	return ok, nil
}
