package claudesettings

import (
	"errors"
	"path"
	"regexp"
	"strings"
)

// Rule is a permission rule: Tool or Tool(arguments).
type Rule struct{ Tool, Arguments string }

var (
	ruleForm = regexp.MustCompile(`(?s)^([^()\s]+)(?:\((.*)\))?$`)

	errRule = errors.New("is malformed; a rule is Tool or Tool(arguments)")
)

// ParseRule reads the text of a permission rule. The error does not hold the
// text, because arguments can be private.
func ParseRule(text string) (Rule, error) {
	parts := ruleForm.FindStringSubmatch(strings.TrimSpace(text))
	if parts == nil {
		return Rule{}, errRule
	}
	if _, err := path.Match(parts[1], ""); err != nil {
		return Rule{}, errRule
	}
	return Rule{parts[1], parts[2]}, nil
}

// matchesName reports whether tool matches name, a pattern that ParseRule took.
func matchesName(name, tool string) bool {
	matched, err := path.Match(name, tool)
	return err == nil && matched
}
