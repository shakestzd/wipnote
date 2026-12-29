package config

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// RuleMatch identifies a permission entry and its known file writer.
type RuleMatch struct {
	Path   string `json:"path"`
	Writer string `json:"writer"`
	List   string `json:"list"`
	Rule   string `json:"rule"`
}

type Explanation struct {
	Tool        string      `json:"tool"`
	Commands    []string    `json:"commands,omitempty"`
	MentionedBy []string    `json:"mentioned_by,omitempty"`
	LimitedBy   []RuleMatch `json:"limited_by,omitempty"`
	Denied      bool        `json:"denied"`
	Matches     []RuleMatch `json:"matches"`
	Restore     string      `json:"restore,omitempty"`
}

type permissions struct {
	rules   []RuleMatch
	enabled map[string]bool
}

func loadPermissions(home, project string) (permissions, error) {
	p := permissions{enabled: map[string]bool{}}
	entries, err := inventory(home, project)
	if err != nil {
		return p, err
	}
	// Apply user settings before project overrides, and local overrides last.
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Scope > entries[j].Scope })
	for _, e := range entries {
		if e.Kind != "settings" {
			continue
		}
		data, err := e.raw()
		if err != nil {
			return p, err
		}
		var s struct {
			Permissions    map[string]json.RawMessage
			EnabledPlugins map[string]json.RawMessage
		}
		if json.Unmarshal(data, &s) != nil {
			return p, fmt.Errorf("invalid settings in %s", e.Path)
		}
		for id, v := range s.EnabledPlugins {
			p.enabled[id] = string(v) == "true"
		}
		for _, list := range []string{"deny", "ask", "allow"} {
			raw, ok := s.Permissions[list]
			if !ok {
				continue
			}
			var rules []string
			if json.Unmarshal(raw, &rules) != nil {
				return p, fmt.Errorf("invalid permissions.%s in %s", list, e.Path)
			}
			for _, rule := range rules {
				p.rules = append(p.rules, RuleMatch{e.Path, e.Writer, list, displayRule(rule)})
			}
		}
	}
	return p, nil
}

func matchesTool(rule, tool string) bool {
	name, _, pattern := strings.Cut(rule, "(")
	if pattern && !strings.HasSuffix(rule, ")") {
		return false
	}
	if matched, _ := path.Match(name, tool); matched {
		return true
	}
	server, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return false
	}
	server, wild := strings.CutSuffix(server, "__*")
	return server != "" && (wild || !strings.Contains(server, "__")) && strings.HasPrefix(tool, "mcp__"+server+"__")
}

func (p permissions) explain(tool string) Explanation {
	result := Explanation{Tool: tool, Matches: []RuleMatch{}}
	var steps []string
	for _, m := range p.rules {
		if !matchesTool(m.Rule, tool) {
			continue
		}
		result.Matches = append(result.Matches, m)
		if m.List != "deny" {
			continue
		}
		result.Denied = true
		step := fmt.Sprintf("Remove %q from permissions.deny in %s.", m.Rule, m.Path)
		if strings.Contains(m.Writer, "TokenEconomizer") {
			step = fmt.Sprintf("Run /tokeneconomizer:toolprune to restore %s (rule %q in %s).", tool, m.Rule, m.Path)
		}
		steps = append(steps, step)
	}
	result.Restore = strings.Join(steps, "\n")
	return result
}

// Why reports all rules for a tool name, including argument-specific rules.
func Why(home, project, tool string) (Explanation, error) {
	p, err := loadPermissions(home, project)
	if err != nil {
		return Explanation{}, err
	}
	return p.explain(tool), nil
}
