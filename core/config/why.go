package config

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// RuleMatch is a permission rule for a tool. Position counts from 1 in the
// list. Rule is the text in the file, or "" when a part of it must stay
// hidden. Writer is who usually writes the file; nothing records who added
// one rule.
type RuleMatch struct {
	Path     string `json:"path"`
	Writer   string `json:"writer"`
	List     string `json:"list"`
	Position int    `json:"position"`
	Rule     string `json:"rule,omitempty"`
}

// Explanation says what the rules do with a tool. Denied means every use of
// it, Limited only the uses that a rule with arguments names.
type Explanation struct {
	Tool    string      `json:"tool"`
	Denied  bool        `json:"denied"`
	Limited bool        `json:"limited"`
	Matches []RuleMatch `json:"matches"`
	Restore string      `json:"restore,omitempty"`
}

// Why lists the permission rules for a tool, the user's before the project's.
func (c Config) Why(tool string) (Explanation, error) {
	entries, err := c.discover()
	if err != nil {
		return Explanation{}, err
	}
	slices.SortStableFunc(entries, func(a, b Entry) int { return strings.Compare(b.Scope, a.Scope) })
	result := Explanation{Tool: tool, Matches: []RuleMatch{}}
	var steps []string
	for _, e := range entries {
		if e.Kind != "settings" {
			continue
		}
		rules, err := c.rules(e)
		if err != nil {
			return Explanation{}, err
		}
		for _, r := range rules {
			if !matchesTool(r.raw, tool) {
				continue
			}
			match := RuleMatch{e.Path, e.Writer, r.list, r.position, r.shown}
			result.Matches = append(result.Matches, match)
			if r.list == "deny" {
				whole := !strings.Contains(strings.TrimSuffix(r.raw, "(*)"), "(")
				result.Denied = result.Denied || whole
				result.Limited = result.Limited || !whole
				steps = append(steps, restoreStep(match, tool))
			}
		}
	}
	result.Limited = result.Limited && !result.Denied
	result.Restore = strings.Join(steps, "\n")
	return result, nil
}

func restoreStep(m RuleMatch, tool string) string {
	step := fmt.Sprintf("Remove %q from permissions.deny in %s.", m.Rule, m.Path)
	if m.Rule == "" {
		step = fmt.Sprintf("Remove rule %d of permissions.deny in %s. Its arguments are hidden here.", m.Position, m.Path)
	}
	if m.Writer == economizer {
		step += fmt.Sprintf(" TokenEconomizer is a likely writer of this file. When the rule is its own, /tokeneconomizer:toolprune restores %s too.", tool)
	}
	return step
}

type listedRule struct {
	list, raw, shown string
	position         int
}

func (c Config) rules(e Entry) ([]listedRule, error) {
	if e.Error != "" {
		return nil, fileError{e.Path, 0, e.Error}
	}
	data, err := c.read(e)
	if err != nil {
		return nil, e.wrap(err)
	}
	value, err := decodeJSON(data)
	if err != nil {
		return nil, e.wrap(err)
	}
	settings, _ := value.(map[string]any)
	permissions, ok := settings["permissions"].(map[string]any)
	if !ok && settings["permissions"] != nil {
		return nil, e.wrap(errors.New("permissions is not an object"))
	}
	l := c.lens(e.Scope)
	var rules []listedRule
	known := safeKeys[e.Kind].fields["permissions"].fields
	for _, name := range slices.Backward(slices.Sorted(maps.Keys(known))) { // deny first
		if known[name].how != list {
			continue
		}
		items, ok := permissions[name].([]any)
		if !ok && permissions[name] != nil {
			return nil, e.wrap(errors.New("permissions." + name + " is not a list"))
		}
		for i, item := range items {
			raw, ok := item.(string)
			if !ok {
				return nil, e.wrap(errors.New("permissions." + name + " holds something else than text"))
			}
			shown := raw
			if holdsMark(l.value(*known[name].each, raw), hiddenStart) {
				shown = ""
			}
			rules = append(rules, listedRule{name, raw, shown, i + 1})
		}
	}
	return rules, nil
}

// matchesTool reports whether a rule is about tool, whatever its arguments.
func matchesTool(rule, tool string) bool {
	name, _, arguments := strings.Cut(rule, "(")
	if arguments && !strings.HasSuffix(rule, ")") {
		return false
	}
	if matched, _ := path.Match(name, tool); matched {
		return true
	}
	server, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return false
	}
	server, all := strings.CutSuffix(server, "__*")
	return server != "" && (all || !strings.Contains(server, "__")) && strings.HasPrefix(tool, "mcp__"+server+"__")
}
