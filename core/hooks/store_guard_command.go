package hooks

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

var shellAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)

// shellPrefixWords may come before a command without changing what it does.
var shellPrefixWords = []string{"{", "}", "!", "if", "then", "elif", "else", "while", "until", "do"}

// shellWrappers run the command that follows their options. The value lists
// the options that take a separate argument.
var shellWrappers = map[string][]string{
	"builtin": nil,
	"command": nil,
	"env":     {"-u", "-C"},
	"exec":    {"-a"},
	"nice":    {"-n"},
	"nohup":   nil,
	"sudo":    {"-u", "-g"},
	"time":    nil,
}

// resolveShellCommand returns the name of the command words runs, without its
// directory, and the arguments, skipping assignments, keywords and wrappers.
func resolveShellCommand(words []string) (string, []string) {
	for len(words) > 0 {
		word := words[0]
		words = words[1:]
		if shellAssignment.MatchString(word) || slices.Contains(shellPrefixWords, word) {
			continue
		}
		name := path.Base(word)
		valueFlags, isWrapper := shellWrappers[name]
		if !isWrapper {
			return name, words
		}
		if name == "command" && len(words) > 0 && strings.EqualFold(words[0], "-v") {
			return name, words // looks the command up, does not run it
		}
		for len(words) > 0 && strings.HasPrefix(words[0], "-") {
			skip := 1
			if slices.Contains(valueFlags, words[0]) {
				skip = 2
			}
			words = words[min(skip, len(words)):]
		}
	}
	return "", nil
}

// inlineScript returns the script that `eval` or `sh -c` runs, or "" when the
// command is neither or the shell reads a file or its input instead.
func inlineScript(name string, args []string) string {
	switch name {
	case "eval":
		return strings.Join(args, " ")
	case "sh", "bash", "zsh", "dash":
	default:
		return ""
	}
	i, inline := 0, false
	for ; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		if strings.HasPrefix(args[i], "--") {
			continue
		}
		inline = inline || strings.Contains(args[i], "c")
		if strings.HasSuffix(args[i], "o") {
			i++ // -o takes an option name
		}
	}
	if inline && i < len(args) {
		return args[i]
	}
	return ""
}
