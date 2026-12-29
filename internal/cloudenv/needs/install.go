package needs

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

// installers are the commands copied from CI as they are.
var installers = []string{
	"go install", "pip install", "pip3 install", "python -m pip install",
	"python3 -m pip install", "npm install -g", "cargo install",
}

// npmInstalls are covered by the project's package.json files.
var npmInstalls = []string{"npm ci", "npm install", "npm i"}

// npmSameResult are the npm options that do not change what gets installed,
// apart from install scripts, which the environment never runs.
var npmSameResult = []string{"--ignore-scripts", "--no-audit", "--no-fund", "--prefer-offline"}

// plainCommand has no quote, variable, expression or redirection, so it means
// the same outside its script.
var plainCommand = regexp.MustCompile(`^[A-Za-z0-9 ._/:@=+~,\[\]-]+$`)

// readRun takes the install commands out of one CI step. A command that it
// recognizes and cannot copy, or whose folder it does not know, is named by
// its installer only: the rest of the line could hold a credential.
func (r *reader) readRun(file, dir string, s step) {
	found := false
	knownDir := fs.ValidPath(dir) && !strings.Contains(dir, "$")
	for _, command := range splitCommands(s.Run) {
		knownDir = knownDir && !strings.HasPrefix(command, "cd ")
		installer := installerOf(command)
		if installer == "" {
			continue
		}
		found = true
		switch {
		case slices.Contains(npmInstalls, installer):
			if hasOtherArguments(command, installer) {
				r.uncovered("%s: the arguments of an %s command", file, installer)
			}
		case !plainCommand.MatchString(command):
			r.uncovered("%s: a %s command", file, installer)
		case installer == aptInstall:
			r.needs.Packages = append(r.needs.Packages, aptPackages(command)...)
		case !knownDir:
			r.uncovered("%s: a %s command", file, installer)
		default:
			r.needs.Installs = append(r.needs.Installs, Command{Dir: dir, Run: command})
		}
	}
	if !found && strings.HasPrefix(strings.ToLower(s.Name), "install ") {
		r.uncovered("%s: the install step %q", file, s.Name)
	}
}

// hasOtherArguments reports whether an npm install command has an argument
// that can change what gets installed.
func hasOtherArguments(command, installer string) bool {
	arguments := strings.Fields(strings.TrimPrefix(command, installer))
	return slices.ContainsFunc(arguments, func(a string) bool { return !slices.Contains(npmSameResult, a) })
}

var (
	commandEnd    = regexp.MustCompile(`\n|&&|;`)
	comment       = regexp.MustCompile(`(^|\s)#.*`)
	commandPrefix = regexp.MustCompile(`^(?:sudo\s+(?:-E\s+)?|[A-Za-z_][A-Za-z0-9_]*=\S*\s+)+`)
)

// splitCommands cuts a CI script into single commands, without comments, sudo
// and leading assignments.
func splitCommands(script string) []string {
	var out []string
	for _, line := range commandEnd.Split(strings.ReplaceAll(script, "\\\n", " "), -1) {
		line = strings.TrimSpace(comment.ReplaceAllString(line, ""))
		if line = commandPrefix.ReplaceAllString(line, ""); line != "" {
			out = append(out, strings.Join(strings.Fields(line), " "))
		}
	}
	return out
}

const aptInstall = "apt-get install"

// installerOf names the installer a command runs, "" for any other command.
func installerOf(command string) string {
	words := strings.Fields(command)
	if (words[0] == "apt-get" || words[0] == "apt") && slices.Contains(words, "install") {
		return aptInstall
	}
	for _, installer := range slices.Concat(installers, npmInstalls) {
		if command == installer || strings.HasPrefix(command, installer+" ") {
			return installer
		}
	}
	return ""
}

func aptPackages(command string) []string {
	words := strings.Fields(command)
	return slices.DeleteFunc(words[slices.Index(words, "install")+1:], func(word string) bool {
		return strings.HasPrefix(word, "-")
	})
}
