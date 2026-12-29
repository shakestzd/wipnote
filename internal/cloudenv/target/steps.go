package target

import (
	"fmt"
	"strings"

	"github.com/shakestzd/wipnote/internal/cloudenv/definition"
)

const exportStep = "Write the files to a folder outside the repository: wipnote cloud env export <folder>"

func claudeSteps(d definition.Definition) []string {
	steps := []string{
		exportStep,
		"Open https://claude.ai/code. On the new-session screen, open the environment selector, the first control under the message box.",
		"Select New environment. (With the message box in the middle of the window, it is in the Environments submenu.)",
		"Name it " + d.Name + ".",
		claudeNetwork(d),
		"Select Setup script > Choose file and load " + SetupFile + ".",
	}
	if len(d.Variables) > 0 {
		steps = append(steps, "Select Environment variables and paste "+VariablesFile+":"+indented(Variables(d)))
	}
	return append(steps,
		"Select Add environment.",
		"Start a new session in it. "+checkStep(d))
}

func claudeNetwork(d definition.Definition) string {
	switch d.Network {
	case definition.NetworkNone:
		return "Under Network access, select None."
	case definition.NetworkFull:
		return "Under Network access, select Full."
	}
	step := "Under Network access, select Limited and keep Allow package managers checked."
	if len(d.Hosts) > 0 {
		step += " In Allowed domains, enter:" + indented(strings.Join(d.Hosts, "\n"))
	}
	return step
}

func codexSteps(d definition.Definition) []string {
	steps := []string{
		exportStep,
		"Open Settings > Codex Cloud > Environments and select Create environment.",
		"Select the project's repository, then select Get started. If it asks for a name, use " + d.Name + ".",
		codexNetwork(d),
	}
	if len(d.Variables) > 0 {
		steps = append(steps, "Beside Environment variables, select Manage and paste "+VariablesFile+":"+indented(Variables(d)))
	}
	return append(steps,
		"In the setup conversation, add "+SetupFile+". Ask Codex to run it and to record it as the Install script.",
		"Review the setup report, save the changes and select Publish.",
		"Start a new task in it. "+checkStep(d))
}

func codexNetwork(d definition.Definition) string {
	switch d.Network {
	case definition.NetworkNone:
		return "Under Network access, turn off Allow unrestricted internet access and turn off Allow package manager domains."
	case definition.NetworkFull:
		return "Under Network access, turn on Allow unrestricted internet access."
	}
	step := "Under Network access, turn off Allow unrestricted internet access and turn on Allow package manager domains."
	if len(d.Hosts) > 0 {
		step += " In Additional allowed domains, add:" + indented(strings.Join(d.Hosts, "\n"))
	}
	return step
}

// checkStep asks for the probe: the setup report, then the checks.
func checkStep(d definition.Definition) string {
	lines := []string{"cat " + WorkDir + "/" + reportFile}
	for _, c := range d.Checks {
		lines = append(lines, inFolder(c))
	}
	return "Ask it to run these commands in the repository. Every line of the report must say rc=0, and every other command must succeed:" +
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
