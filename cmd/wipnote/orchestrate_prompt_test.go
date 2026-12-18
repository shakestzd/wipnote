package main

import (
	"strings"
	"testing"
)

// orchestrateSection returns the lines of the Orchestrate section of text,
// heading included, without blank lines.
func orchestrateSection(text string) []string {
	_, rest, found := strings.Cut(text, "\n## Orchestrate\n")
	if !found {
		return nil
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	lines := []string{"## Orchestrate"}
	for _, l := range strings.Split(body, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func TestSystemPrompt_OrchestrateSection(t *testing.T) {
	lines := orchestrateSection(systemPromptContent)
	if len(lines) == 0 || len(lines) > 8 {
		t.Fatalf("Orchestrate section has %d lines, want 1 to 8", len(lines))
	}
	section := strings.Join(lines, "\n")
	for _, want := range []string{
		"think, design, plan and decide the architecture",
		"one work item per unit of work", "a description", "a why", "a done-when", "the files",
		"Workers execute", "review their output", "complete the item",
		"short reads", "`wipnote` commands", "questions", "task bookkeeping",
		"failed worker", "say so",
		"item ID in every brief", "wipnote context-pack", "wipnote delegate", "budget pause",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("Orchestrate section lacks %q", want)
		}
	}
}

func TestSystemPrompt_NoDoItYourselfLine(t *testing.T) {
	for _, gone := range []string{"Do small, clear changes yourself", "## Delegate when it helps"} {
		if strings.Contains(systemPromptContent, gone) {
			t.Errorf("system prompt still says %q", gone)
		}
	}
}

func TestSystemPrompt_UnderFortyLines(t *testing.T) {
	if n := len(strings.Split(strings.TrimRight(systemPromptContent, "\n"), "\n")); n >= 40 {
		t.Fatalf("system prompt has %d lines, want under 40", n)
	}
}

func TestCodexDeveloperInstructions_Orchestrate(t *testing.T) {
	args := buildCodexInstructionConfigArgs(codexLaunchModeDefault, "")
	if len(args) != 2 {
		t.Fatalf("args = %v", args)
	}
	_, raw, _ := strings.Cut(args[1], "=")
	text, _ := parseCodexOverrideValue(t, raw).(string)
	if len(orchestrateSection(text)) == 0 {
		t.Fatalf("developer_instructions lack the Orchestrate section:\n%s", text)
	}
}
