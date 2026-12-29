// Package target turns a definition into what a cloud environment takes: the
// files to load and the steps a person follows to create it.
package target

import "github.com/shakestzd/wipnote/internal/cloudenv/definition"

// Target is a kind of cloud environment. Steps are what a person does to
// create one, in order.
type Target struct {
	Name   string
	Source string // the documentation the steps follow
	Steps  func(definition.Definition) []string
}

// Targets are the kinds that wipnote knows. A new kind is one more entry.
var Targets = []Target{
	{Name: "Claude", Source: "https://code.claude.com/docs/en/cloud-environments.md", Steps: claudeSteps},
	{Name: "Codex", Source: "https://learn.chatgpt.com/docs/environments/cloud-environments", Steps: codexSteps},
}
