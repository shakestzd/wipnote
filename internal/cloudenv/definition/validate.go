package definition

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/secretscan"
)

var (
	envName      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._ -]*$`)
	commandName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	hostName     = regexp.MustCompile(`^(\*\.)?[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
)

// Validate reports every problem of the definition. No message holds the
// value of a variable, the text of a command or anything that looks secret.
func (d Definition) Validate() error {
	var problems []error
	add := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }
	if !envName.MatchString(d.Name) {
		add("the name must be letters, digits, spaces and . _ -, and start with a letter or digit")
	}
	if !slices.Contains([]string{NetworkNone, NetworkLimited, NetworkFull}, d.Network) {
		add("network %q is not none, limited or full", secretscan.Redact(d.Network))
	}
	for i, host := range d.Hosts {
		switch {
		case looksSecret(host):
			add("host %d looks like it holds a secret", i+1)
		case !hostName.MatchString(host):
			add("host %q is not a plain host name such as registry.example.com", host)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(d.Variables)) {
		if err := checkVariable(name, d.Variables[name]); err != nil {
			problems = append(problems, err)
		}
	}
	problems = append(problems, checkCommands("step", d.Steps)...)
	problems = append(problems, checkCommands("check", d.Checks)...)
	return errors.Join(problems...)
}

// checkVariable refuses what the environment's variables field cannot hold.
func checkVariable(name, value string) error {
	switch {
	case !variableName.MatchString(name):
		return fmt.Errorf("variable %q is not a valid name", name)
	case looksSecret(assignment(name, value)):
		return fmt.Errorf("the value of variable %s looks like a secret: anyone who uses the environment can read it, so remove it here and add it in the environment's own secret settings", name)
	case strings.ContainsAny(value, "\n\r\x00"):
		return fmt.Errorf("variable %s must be one line", name)
	case strings.Contains(value, `"`) && strings.Contains(value, "'"):
		return fmt.Errorf("variable %s holds both kinds of quote, which a variables file cannot express", name)
	}
	return nil
}

func checkCommands(kind string, commands []Command) []error {
	var problems []error
	seen := map[string]bool{}
	for _, c := range commands {
		if seen[c.Name] {
			problems = append(problems, fmt.Errorf("two %ss named %q", kind, c.Name))
		}
		seen[c.Name] = true
		if err := checkCommand(c); err != nil {
			problems = append(problems, fmt.Errorf("%s %q%w", kind, c.Name, err))
		}
	}
	return problems
}

func checkCommand(c Command) error {
	switch {
	case !commandName.MatchString(c.Name):
		return errors.New(": the name must be letters, digits and . _ -, and start with a letter or digit")
	case strings.TrimSpace(c.Run) == "":
		return errors.New(" has no command")
	case strings.Contains(c.Run, "\x00"):
		return errors.New(": the command holds a zero byte")
	case looksSecret(c.Run):
		return errors.New(" looks like it holds a secret: anyone who uses the environment can read it")
	case c.Dir != "" && (!fs.ValidPath(c.Dir) || strings.ContainsAny(c.Dir, "\n\x00")):
		return fmt.Errorf(": folder %q is not a folder of the project", c.Dir)
	}
	return nil
}

// assignment is NAME=value in the form the secret scan reads. The scan looks
// for whole words such as password, and an underscore would join them.
func assignment(name, value string) string {
	return strings.ReplaceAll(name, "_", "-") + "=" + value
}

// urlPassword finds a password in an address, which the secret scan does not.
var urlPassword = regexp.MustCompile(`://[^/\s:@]*:[^/\s@]+@`)

func looksSecret(text string) bool {
	return secretscan.Match([]byte(text)) || urlPassword.MatchString(text)
}
