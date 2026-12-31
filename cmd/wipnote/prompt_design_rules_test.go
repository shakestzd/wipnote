package main

import (
	"os"
	"strings"
	"testing"
)

// A prompt cleanup once dropped the design principles from every prompt, so
// workers were briefed and reviewed without them. Every prompt must keep them.
func TestPromptsCarryDesignRules(t *testing.T) {
	cases := map[string][]string{
		"prompts/system-prompt.md": {"Enforce the design rules", "in every coding brief", "send back", "Send coding work to Codex or Antigravity first", "In Herdr, let `wipnote delegate spawn` choose the harness", "Outside Herdr, use `wipnote delegate run`"},
		"prompts/worker-rules.md":  {"### Design"},
		"prompts/yolo-prompt.md":   {"Implementation standards"},
		"prompts/gemini-system.md": {"Send back"},
	}
	shared := []string{"DRY", "Separation of concerns", "Composability", "Maintainability"}
	for file, own := range cases {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range append(own, shared...) {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s lacks %q", file, want)
			}
		}
	}
}

// The Stop hook asks for a note, and the prompt says what goes in it.
func TestSystemPromptAsksForNotes(t *testing.T) {
	data, err := os.ReadFile("prompts/system-prompt.md")
	if err != nil {
		t.Fatal(err)
	}
	section, _, _ := strings.Cut(string(data), "## Orchestrate")
	want := "Record what you verified, what failed, what you decided, and the next action with `wipnote note` before stopping."
	if !strings.Contains(section, want) {
		t.Errorf("the prompt lacks %q before the Orchestrate section", want)
	}
}
