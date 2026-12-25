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
