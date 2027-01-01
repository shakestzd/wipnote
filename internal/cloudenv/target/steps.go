package target

import (
	"fmt"
	"strings"

	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
)

const exportStep = "Write the files to a folder outside the repository: wipnote cloud env export <folder>"

// Step describes one action. Field names the text the reader can copy.
type Step struct {
	Sentence string
	Address  string
	Field    string
}

const (
	setup     = "script"
	variables = "vars"
	check     = "check"
)

// Steps names the exported script and prints the variables and check message.
func (t Target) Steps(d definition.Definition) []string {
	lines := []string{exportStep}
	for _, step := range t.Directions(d) {
		line := step.Sentence
		if step.Address != "" {
			line += " " + step.Address
		}
		switch step.Field {
		case setup:
			line += " " + SetupFile
		case variables:
			line += " " + VariablesFile + ":" + indented(Variables(d))
		case check:
			line += " " + CheckStep(d)
		}
		lines = append(lines, line)
	}
	return lines
}

func claudeSteps(d definition.Definition) []Step {
	steps := []Step{
		{Sentence: "Open Settings > Code > Cloud environments > Add.", Address: "https://claude.ai/code"},
		{Sentence: "Name it " + d.Name + " and add the project's repository under Repositories."},
		{Sentence: claudeNetwork(d)},
	}
	steps = addDomains(steps, d, "Allowed domains")
	steps = append(steps, Step{Sentence: "Select Setup script > Choose file and load the script.", Field: setup})
	if len(d.Variables) > 0 {
		steps = append(steps, Step{Sentence: "Select Environment variables and paste the variables.", Field: variables})
	}
	return append(steps, Step{Sentence: "Select Add environment."}, Step{Sentence: "Start a new session and send the check message.", Field: check})
}

// Domains lists the extra hosts that apply at this network level.
func Domains(d definition.Definition) string {
	if d.Network != definition.NetworkLimited {
		return ""
	}
	return strings.Join(d.Hosts, "\n")
}

func addDomains(steps []Step, d definition.Definition, label string) []Step {
	if domains := Domains(d); domains != "" {
		steps = append(steps, Step{Sentence: "Under " + label + ", add:" + indented(domains)})
	}
	return steps
}

func claudeNetwork(d definition.Definition) string {
	switch d.Network {
	case definition.NetworkNone:
		return "Under Network access, select None."
	case definition.NetworkFull:
		return "Under Network access, select Full."
	}
	return "Under Network access, select Limited and keep Allow package managers checked."
}

func codexSteps(d definition.Definition) []Step {
	steps := []Step{
		{Sentence: "Open Settings > Codex Cloud > Environments and select Create environment.", Address: "https://chatgpt.com/settings/codex-cloud"},
		{Sentence: "Use the search box to find the project's repository, check its box and select Get started."},
		{Sentence: codexNetwork(d)},
	}
	steps = addDomains(steps, d, "Additional allowed domains")
	if len(d.Variables) > 0 {
		steps = append(steps, Step{Sentence: "Beside Environment variables, select Manage and paste the variables.", Field: variables})
	}
	return append(steps,
		Step{Sentence: "In the setup conversation, paste the script and ask Codex to run and save it as the Install script.", Field: setup},
		Step{Sentence: "Review the setup report, save your changes and select Publish to apply them to new tasks."},
		Step{Sentence: "Start a new task and send the check message.", Field: check})
}

func codexNetwork(d definition.Definition) string {
	switch d.Network {
	case definition.NetworkNone:
		return "Under Network access, turn off Allow unrestricted internet access and turn off Allow package manager domains."
	case definition.NetworkFull:
		return "Under Network access, turn on Allow unrestricted internet access."
	}
	return "Under Network access, turn off Allow unrestricted internet access and turn on Allow package manager domains."
}

func antigravitySteps(d definition.Definition) []Step {
	steps := []Step{
		{Sentence: "On the website or in the app, select New Project > Remote.", Address: "https://antigravity.google.com"},
		{Sentence: "Select Add Resource > GitHub, choose the repository and name the project " + d.Name + "."},
		{Sentence: "Use the project's settings because Settings > Environments applies to every project."},
		{Sentence: "Under Project Settings > Environment > Setup script, paste the script.", Field: setup},
	}
	if len(d.Variables) > 0 {
		steps = append(steps, Step{Sentence: "Select Add variable > Paste .env and paste the variables.", Field: variables})
	}
	return append(steps, Step{Sentence: "Start a conversation in the project and send the check message.", Field: check})
}

// CheckStep asks for the probe: the setup report, then the checks.
func CheckStep(d definition.Definition) string {
	lines := []string{"cat " + WorkDir + "/" + reportFile}
	for _, c := range d.Checks {
		lines = append(lines, inFolder(c))
	}
	return "Ask it to run these commands in the repository. Every step in the report must say rc=0, and every other command must succeed:" +
		indented(strings.Join(lines, "\n"))
}

func inFolder(c definition.Command) string {
	if c.Dir == "" || c.Dir == "." {
		return c.Run
	}
	return fmt.Sprintf("(cd %s && %s)", definition.ShellWord(c.Dir), c.Run)
}

// indented puts each line of text on its own indented line.
func indented(text string) string {
	const margin = "\n       "
	return margin + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", margin)
}
