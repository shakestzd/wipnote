package prready

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/paths"
)

// LoadSettings reads the settings, layered user < project < local. An unknown
// rule in "off" is an error: a misspelt name would leave the rule on in silence.
func LoadSettings(projectDir string) (Settings, error) {
	var s Settings
	paths.ReadLayeredConfig(projectDir, paths.LayeredOptions{Section: "pr"}, &s)
	if s.MaxCommits < 1 {
		s.MaxCommits = DefaultMaxCommits
	}
	for _, name := range s.Off {
		if !knownRule(name) {
			return s, fmt.Errorf("the wipnote config turns off an unknown rule in pr.off: %q (rules: %s)", name, RuleNames())
		}
	}
	return s, nil
}

func knownRule(name string) bool {
	return slices.ContainsFunc(rules, func(r rule) bool { return r.name == name })
}

// RuleNames lists the rules for a message.
func RuleNames() string {
	names := make([]string, len(rules))
	for i, r := range rules {
		names[i] = r.name
	}
	return strings.Join(names, ", ")
}

// Overrides maps a rule to the person's reason to pass it.
type Overrides map[string]string

// ParseOverrides reads "rule=reason" values. Each needs a reason.
func ParseOverrides(values []string) (Overrides, error) {
	o := Overrides{}
	for _, v := range values {
		rule, reason, _ := strings.Cut(v, "=")
		reason = strings.Join(strings.Fields(reason), " ")
		if !knownRule(rule) {
			return nil, fmt.Errorf("--override %s: no such rule (rules: %s)", rule, RuleNames())
		}
		if reason == "" {
			return nil, fmt.Errorf("--override %s needs a reason: --override '%s=<reason>'", rule, rule)
		}
		o[rule] = reason
	}
	return o, nil
}

// Reasons are the reasons alone, for Check to judge.
func (o Overrides) Reasons() []string {
	var out []string
	for _, r := range rules {
		if reason, ok := o[r.name]; ok {
			out = append(out, reason)
		}
	}
	return out
}

// Split parts the findings a person passed from those still open.
func (o Overrides) Split(all []Finding) (open, overridden []Finding) {
	for _, f := range all {
		if _, ok := o[f.Rule]; ok {
			overridden = append(overridden, f)
		} else {
			open = append(open, f)
		}
	}
	return open, overridden
}

// Describe is the part of the description that shows a reviewer which rules
// were passed and why, or "" when no finding needed it.
func (o Overrides) Describe(overridden []Finding) string {
	var b strings.Builder
	last := ""
	for _, f := range overridden { // findings come grouped by rule
		if f.Rule != last {
			fmt.Fprintf(&b, "- %s: %s\n", f.Rule, o[f.Rule])
			last = f.Rule
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n\n## Overridden checks\n" + b.String()
}
