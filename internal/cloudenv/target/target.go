// Package target turns a definition into what a cloud environment takes: the
// files to load and the steps a person follows to create it.
package target

import "github.com/shakestzd/wipnote/internal/cloudenv/definition"

// Target is a kind of cloud environment. Directions are what a person does to
// create one, in order.
type Target struct {
	Name       string
	Source     string // the documentation the steps follow
	Directions func(definition.Definition) []Step
}

// Targets are the kinds that wipnote knows. A new kind is one more entry.
var Targets = []Target{
	{Name: "Claude", Source: "https://code.claude.com/docs/en/cloud-environments.md", Directions: claudeSteps},
	{Name: "Codex", Source: "https://learn.chatgpt.com/docs/environments/cloud-environments", Directions: codexSteps},
	{Name: "Antigravity", Source: "https://antigravity.google/docs/remote-agents/", Directions: antigravitySteps},
}
