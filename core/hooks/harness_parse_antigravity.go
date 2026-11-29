package hooks

import (
	"encoding/json"
	"fmt"

	"github.com/shakestzd/wipnote/core/harness"
)

// antigravityPayload is the hook payload of the current Antigravity CLI
// (recorded from agy 1.5.19). Its field names are camelCase and the tool sits
// under "toolCall". Older agy versions sent the Gemini shape, which
// geminiPayload decodes: both are read, and the current shape wins.
type antigravityPayload struct {
	ConversationID string `json:"conversationId"`
	HookEventName  string `json:"hookEventName"`
	ModelName      string `json:"modelName"`
	TranscriptPath string `json:"transcriptPath"`
	LastUserInput  string `json:"lastUserInput"`
	ToolCall       struct {
		ID   string         `json:"id"`
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"toolCall"`
}

// parseAntigravityEvent converts an Antigravity CLI hook payload into our internal
// CloudEvent representation. bug-358991f1: it decoded only the Gemini shape, so
// on a current agy it saw no tool name and no session id, and no guard fired.
func parseAntigravityEvent(raw []byte) (*CloudEvent, error) {
	var old geminiPayload
	if err := json.Unmarshal(raw, &old); err != nil {
		return nil, fmt.Errorf("parseAntigravityEvent: %w", err)
	}
	var p antigravityPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("parseAntigravityEvent: %w", err)
	}

	ev := &CloudEvent{
		AgentID:        harness.GetByHooksHarness(harness.HooksAntigravity).AgentID,
		SessionID:      firstNonEmpty(p.ConversationID, old.SessionID, old.InvocationID),
		CWD:            old.CWD, // "cwd" has the same name in both shapes
		HookEventName:  firstNonEmpty(p.HookEventName, old.HookEventName),
		Model:          firstNonEmpty(p.ModelName, old.Model),
		TranscriptPath: firstNonEmpty(p.TranscriptPath, old.TranscriptPath),
		Timestamp:      old.Timestamp,
		Prompt:         firstNonEmpty(old.Prompt, p.LastUserInput),
		PromptResponse: old.PromptResponse,
		ToolName:       firstNonEmpty(p.ToolCall.Name, old.Tool.Name),
		ToolUseID:      p.ToolCall.ID,
		ToolInput:      old.Tool.Input,
		// AfterModel: LLM request/response payloads.
		LLMRequest:  old.LLMRequest,
		LLMResponse: old.LLMResponse,
	}
	if p.ToolCall.Args != nil {
		ev.ToolInput = antigravityToolInput(p.ToolCall.Args)
	}
	return ev, nil
}

// antigravityToolInput returns agy's tool arguments with the shell command
// also under "command". agy names it "CommandLine", and every shell guard
// reads the command through shellCommand, which knows "command" and "cmd".
func antigravityToolInput(args map[string]any) map[string]any {
	in := make(map[string]any, len(args)+1)
	for k, v := range args {
		in[k] = v
	}
	if _, has := in["command"]; !has {
		if line, ok := in["CommandLine"].(string); ok {
			in["command"] = line
		}
	}
	return in
}
