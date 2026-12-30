package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// RuleMatch is a permission rule for a tool. Position counts from 1 in the
// list. Rule is the text as Show gives it, so a part of it can be hidden.
// Managed means that an administrator sets the file. Effect is what this rule
// alone does.
type RuleMatch struct {
	Path     string                `json:"path"`
	List     string                `json:"list"`
	Position int                   `json:"position"`
	Rule     string                `json:"rule"`
	Managed  bool                  `json:"managed"`
	Effect   claudesettings.Effect `json:"effect"`
}

// Explanation names the rules for a tool in the files of Checked. It gives no
// verdict over them: which files count depends on the folder where a session
// starts, and a rule can also come from a place that no file shows.
type Explanation struct {
	Tool    string      `json:"tool"`
	Checked []string    `json:"checked"`
	Matches []RuleMatch `json:"matches"`
	// AlsoCheck names the tools whose rules can stop this one too. They are not in Matches.
	AlsoCheck []string `json:"alsoCheck"`
}

// Why lists the permission rules for a tool, the user's before the project's.
// starts are more folders than the project where a session can start. Why opens
// nothing but the settings files that Claude Code reads, and follows links as it
// does.
func (c Config) Why(tool string, starts ...string) (Explanation, error) {
	result := Explanation{Tool: tool, Checked: []string{}, Matches: []RuleMatch{}, AlsoCheck: claudesettings.CoveredBy(tool)}
	files, err := claudesettings.Files(c.starts(starts)...)
	if err != nil {
		return Explanation{}, err
	}
	for _, file := range files {
		data, err := claudesettings.Read(file)
		if missing(err) {
			continue
		}
		var rules []listedRule
		if err == nil {
			rules, err = permissionRules(data)
		}
		if err != nil {
			return Explanation{}, inFile(file, err)
		}
		result.Checked = append(result.Checked, file)
		for _, r := range rules {
			effect := r.rule.Effect(r.list, tool)
			if effect != claudesettings.None {
				result.Matches = append(result.Matches, RuleMatch{file, r.list, r.position, c.shownRule(file, r), claudesettings.Managed(file), effect})
			}
		}
	}
	return result, nil
}

// starts are the folders where a session can start, the project included. The
// home folder is one while its .claude is in use, that is unless
// CLAUDE_CONFIG_DIR names another folder.
func (c Config) starts(more []string) []string {
	moved := c.claude.given != "" && !sameFile(c.claude.given, filepath.Join(c.home.given, claudeDir))
	return slices.DeleteFunc(append([]string{cmp.Or(c.project.given, c.home.given)}, more...), func(dir string) bool {
		return moved && sameFile(dir, c.home.given)
	})
}

func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

type listedRule struct {
	list, text string
	position   int
	rule       claudesettings.Rule
}

// permissionRules reads the rules of a settings file, deny first. An absent key
// holds no rule. A value of another type is an error, because a rule can be lost
// in it.
func permissionRules(data []byte) ([]listedRule, error) {
	value, err := decodeJSON(data)
	if err != nil {
		return nil, err
	}
	settings, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("the content is not an object")
	}
	value, exists := settings["permissions"]
	permissions, ok := value.(map[string]any)
	if exists && !ok {
		return nil, errors.New("permissions is not an object")
	}
	var rules []listedRule
	for _, name := range slices.Backward(slices.Sorted(maps.Keys(permissionKeys()))) {
		value, exists := permissions[name]
		if !exists || permissionKeys()[name].how != list {
			continue
		}
		listed, err := ruleList(name, value)
		if err != nil {
			return nil, err
		}
		rules = append(rules, listed...)
	}
	return rules, nil
}

func ruleList(name string, value any) ([]listedRule, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, errors.New("permissions." + name + " is not a list")
	}
	rules := make([]listedRule, 0, len(items))
	for i, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, errors.New("permissions." + name + " holds something else than text")
		}
		rule, err := claudesettings.ParseRule(text)
		if errors.Is(err, claudesettings.ErrLabel) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("permissions.%s rule %d %w", name, i+1, err)
		}
		rules = append(rules, listedRule{name, text, i + 1, rule})
	}
	return rules, nil
}

// permissionKeys are the keys that Show knows, so both read the same lists.
func permissionKeys() map[string]rule { return safeKeys["settings"].fields["permissions"].fields }

// shownRule is the text of a rule as Show gives it. Show refuses a file with a
// mark in it, so a rule that holds one is hidden.
func (c Config) shownRule(file string, r listedRule) string {
	if holdsMark(r.text, hiddenStart, markStart) {
		return mark(r.text)
	}
	scope := userScope
	if c.project.rel(file) != "" {
		scope = projectScope
	}
	return c.lens(scope).permission(r.text)
}
