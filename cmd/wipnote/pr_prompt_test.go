package main

import (
	"strings"
	"testing"
)

// The injected instruction block tells the agent the pre-pull-request routine
// (feat-a2deb179), in the order the owner asked for it.
func TestSystemPromptHasBeforeAPullRequestSection(t *testing.T) {
	_, section, ok := strings.Cut(systemPromptContent, "## Before a pull request")
	if !ok {
		t.Fatal("system-prompt.md lacks a \"## Before a pull request\" section")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	order := []string{
		"wipnote pr audit",
		"adversarial review",
		"git commit --fixup=",
		"wipnote pr reviewed --by",
		"wipnote pr tidy",
		"wipnote pr audit --gate",
		"wipnote pr body",
		"wipnote prose check",
		"draft pull request",
	}
	last := -1
	for _, want := range order {
		i := strings.Index(section, want)
		if i < 0 {
			t.Fatalf("section lacks %q:\n%s", want, section)
		}
		if i < last {
			t.Fatalf("%q is out of order:\n%s", want, section)
		}
		last = i
	}
}
