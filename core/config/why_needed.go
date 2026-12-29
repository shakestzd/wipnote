package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Needed lists blocked tools declared by enabled plugin commands.
func Needed(home, project string) ([]Explanation, error) {
	return NeededWithScope(home, project, false)
}

// NeededWithScope optionally includes partial restrictions alongside full denials.
func NeededWithScope(home, project string, scoped bool) ([]Explanation, error) {
	p, err := loadPermissions(home, project)
	if err != nil {
		return nil, err
	}
	commands, err := p.pluginCommands(home, project)
	if err != nil {
		return nil, err
	}
	results := []Explanation{}
	for tool, refs := range commands {
		row := Explanation{Tool: tool, Matches: []RuleMatch{}}
		for _, m := range p.rules {
			if m.List != "deny" || !matchesTool(m.Rule, tool) {
				continue
			}
			if strings.Contains(strings.TrimSuffix(m.Rule, "(*)"), "(") {
				if scoped {
					row.LimitedBy = append(row.LimitedBy, m)
				}
				continue
			}
			row.Matches = append(row.Matches, m)
			row.Denied = true
		}
		if row.Denied || len(row.LimitedBy) > 0 {
			row.Commands = uniqueNames(refs.needed)
			for _, name := range uniqueNames(refs.mentioned) {
				if !slices.Contains(row.Commands, name) {
					row.MentionedBy = append(row.MentionedBy, name)
				}
			}
			if len(row.MentionedBy) > 0 {
				row.Restore = (permissions{rules: row.Matches}).explain(tool).Restore
			}
			results = append(results, row)
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Tool < results[j].Tool })
	return results, nil
}

func uniqueNames(names []string) []string {
	sort.Strings(names)
	return slices.Compact(names)
}

type references struct{ needed, mentioned []string }
type commandIndex map[string]references

func (p permissions) pluginCommands(home, project string) (commandIndex, error) {
	commands := commandIndex{}
	aliases := p.deniedAliases()
	path := filepath.Join(home, ".claude/plugins/installed_plugins.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return commands, nil
	}
	if err != nil {
		return nil, err
	}
	var installed struct {
		Plugins map[string][]struct{ InstallPath, ProjectPath string }
	}
	if json.Unmarshal(data, &installed) != nil {
		return nil, fmt.Errorf("invalid plugin inventory in %s", path)
	}
	root, err := filepath.Abs(project)
	if err != nil {
		return nil, err
	}
	for id, locations := range installed.Plugins {
		if !p.enabled[id] {
			continue
		}
		plugin, _, _ := strings.Cut(id, "@")
		for _, loc := range locations {
			if loc.InstallPath == "" || (loc.ProjectPath != "" && filepath.Clean(loc.ProjectPath) != root) {
				continue
			}
			for _, kind := range []string{"commands", "skills"} {
				err := commands.collect(filepath.Join(loc.InstallPath, kind), plugin, aliases)
				if err != nil {
					return nil, err
				}
			}
		}
	}
	return commands, nil
}

func (commands commandIndex) collect(dir, plugin string, aliases map[string][]string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || filepath.Ext(path) != ".md" {
			return nil
		}
		name := strings.TrimSuffix(d.Name(), ".md")
		if filepath.Base(dir) == "skills" {
			if d.Name() != "SKILL.md" {
				return nil
			}
			name = filepath.Base(filepath.Dir(path))
		}
		tools, body, err := commandTools(path)
		if err != nil {
			return err
		}
		commands.record(plugin+":"+name, tools, body, aliases)
		return nil
	})
}

// Keep spaces and commas inside a tool's argument pattern.
var toolDeclaration = regexp.MustCompile(`([^(),\s]+)(?:\([^)]*\))?`)

func commandTools(path string) ([]string, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return nil, text, nil
	}
	header, body, ok := strings.Cut(rest+"\n", "\n---\n")
	if !ok {
		return nil, text, nil
	}
	var meta struct {
		Allowed yaml.Node `yaml:"allowed-tools"`
	}
	if yaml.Unmarshal([]byte(header), &meta) != nil {
		return nil, "", fmt.Errorf("invalid command frontmatter in %s", path)
	}
	nodes := meta.Allowed.Content
	if meta.Allowed.Kind == yaml.ScalarNode {
		nodes = []*yaml.Node{&meta.Allowed}
	}
	var tools []string
	seen := map[string]bool{}
	for _, node := range nodes {
		for _, match := range toolDeclaration.FindAllStringSubmatch(node.Value, -1) {
			if !seen[match[1]] {
				tools = append(tools, match[1])
				seen[match[1]] = true
			}
		}
	}
	return tools, body, nil
}

var fullMCP = regexp.MustCompile(`\bmcp__[a-zA-Z0-9_-]+__[a-zA-Z0-9_-]+\b`)
var bareMention = regexp.MustCompile("`([a-zA-Z0-9_-]+)`")

func (p permissions) deniedAliases() map[string][]string {
	aliases := map[string][]string{}
	for _, m := range p.rules {
		if m.List != "deny" || fullMCP.FindString(m.Rule) != m.Rule || m.Rule == "" {
			continue
		}
		short := m.Rule[strings.LastIndex(m.Rule, "__")+2:]
		aliases[short] = append(aliases[short], m.Rule)
	}
	return aliases
}

func (commands commandIndex) record(name string, tools []string, body string, aliases map[string][]string) {
	for _, tool := range append(tools, fullMCP.FindAllString(body, -1)...) {
		refs := commands[tool]
		refs.needed = append(refs.needed, name)
		commands[tool] = refs
	}
	for _, match := range bareMention.FindAllStringSubmatch(body, -1) {
		for _, tool := range aliases[match[1]] {
			refs := commands[tool]
			refs.mentioned = append(refs.mentioned, name)
			commands[tool] = refs
		}
	}
}
