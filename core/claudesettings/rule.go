package claudesettings

import (
	"errors"
	"path"
	"regexp"
	"strings"
)

// Rule is a permission rule: Tool or Tool(arguments).
type Rule struct {
	Tool, Arguments string
	empty           bool // Tool(), which is not the same as Tool for an MCP tool
}

var (
	ruleForm = regexp.MustCompile(`(?s)^([^()\s]+)(?:\((.*)\))?$`)

	labelForm = regexp.MustCompile(`^[A-Za-z]+(?: [A-Za-z]+)+$`)

	// ErrLabel marks the name of a tool as a person sees it, such as Stop Task.
	// Claude Code matches it with no tool.
	ErrLabel = errors.New("is a label and no tool name")

	errRule = errors.New("is malformed; a rule is Tool or Tool(arguments)")
)

// ParseRule reads the text of a permission rule. The error does not hold the
// text, because arguments can be private.
func ParseRule(text string) (Rule, error) {
	text = strings.TrimSpace(text)
	if labelForm.MatchString(text) {
		return Rule{}, ErrLabel
	}
	parts := ruleForm.FindStringSubmatch(text)
	if parts == nil {
		return Rule{}, errRule
	}
	if _, err := path.Match(parts[1], ""); err != nil {
		return Rule{}, errRule
	}
	return Rule{parts[1], parts[2], parts[2] == "" && strings.HasSuffix(parts[0], "()")}, nil
}

// matchesName reports whether tool matches name, a pattern that ParseRule took.
func matchesName(name, tool string) bool {
	matched, err := path.Match(name, tool)
	return err == nil && matched
}
