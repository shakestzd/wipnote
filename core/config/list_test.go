package config

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/claudesettings"
)

// The other files, their folders and git are no part of showing one file.
func TestShowReadsOneFileOnly(t *testing.T) {
	c := newConfig(t)
	fixture(t, c.project.given, ".git", "gitdir: /nowhere\n")
	fixture(t, c.project.given, ".claude/rules", "a file in place of a folder")
	path := fixture(t, c.project.given, "CLAUDE.md", "text\n")
	if _, err := c.List(); err == nil {
		t.Error("the fixture does not stop the search for all files")
	}
	if out, err := c.Show(path); err != nil || string(out) != "text\n" {
		t.Errorf("%q %v", out, err)
	}
	other := fixture(t, c.home.given, "notes.md", "text\n")
	if out, err := c.Show(other); err == nil {
		t.Errorf("no instructions name this file: %q", out)
	}
	fixture(t, c.home.given, memoryFile, "@~/notes.md\n")
	if out, err := c.Show(other); err != nil || string(out) != "text\n" {
		t.Errorf("an import: %q %v", out, err)
	}
}

// The rules folder lists team.md already. What it names counts all the same.
func TestListFollowsAnImportThatItAlreadyLists(t *testing.T) {
	c := newConfig(t)
	fixture(t, c.home.given, memoryFile, "@rules/team.md\n")
	fixture(t, c.home.given, ".claude/rules/team.md", "@~/additional.md @team.md\n")
	other := fixture(t, c.home.given, "additional.md", "@.claude/rules/team.md\n")
	entries, err := c.List()
	if err != nil || len(entries) != 3 || !slices.ContainsFunc(entries, func(e Entry) bool { return e.Path == other }) {
		t.Errorf("%+v %v", entries, err)
	}
	if out, err := c.Show(other); err != nil {
		t.Errorf("%q %v", out, err)
	}
}

func TestShowTakesEachPlaceOfTheInstructions(t *testing.T) {
	c := newConfig(t)
	for _, name := range []string{"CLAUDE.md", "CLAUDE.local.md", ".claude/CLAUDE.md", "AGENTS.md"} {
		fixture(t, c.project.given, name, "text")
		if out, err := c.Show(name); err != nil || string(out) != "text" {
			t.Errorf("%s: %q %v", name, out, err)
		}
	}
}

func TestListKindsAndWriters(t *testing.T) {
	c := newConfig(t)
	home, project := c.home.given, c.project.given
	body := func(name string) string {
		if strings.HasSuffix(name, ".json") {
			return "{}"
		}
		return "text"
	}
	for _, name := range []string{"settings.json", "settings.local.json", "skills/a/SKILL.md", "agents/x.md", "commands/sub/x.md", "hooks/x.sh", "plugins/installed_plugins.json", "plugins/known_marketplaces.json", "skills/a/other.md", "agents/x.txt", "rules/a.md"} {
		fixture(t, home, ".claude/"+name, body(name))
	}
	fixture(t, home, ".claude/CLAUDE.md", "@~/.rules/a.md\n@../.rules/a.md and @more.json, @/etc/x.md")
	fixture(t, home, ".claude/more.json", `{"secret":"CANARY"}`)
	fixture(t, home, ".rules/a.md", "hello @CLAUDE.md")
	fixture(t, home, ".claude.json", `{"mcpServers":{}}`)
	for _, name := range []string{".claude/settings.json", ".claude/settings.local.json", ".claude/rules/sub/a.md", ".claude/skills/x/SKILL.md", ".mcp.json", "CLAUDE.md", "CLAUDE.local.md", ".claude/CLAUDE.md", "AGENTS.md", ".claude/agents/a.md", ".claude/commands/a.md", ".claude/hooks/a.sh"} {
		fixture(t, project, name, body(name))
	}
	if err := exec.Command("git", "-C", project, "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	fixture(t, project, ".git/info/exclude", economizerMarker+"\n")
	entries, err := c.List()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if e.Error != "" || e.Writer == "" || strings.HasPrefix(e.Path, project+"/") != (e.Scope == projectScope) {
			t.Errorf("%+v", e)
		}
		if e.Scope == projectScope && e.src.path == claudesettings.LocalFile && e.Writer != economizer {
			t.Error("writer", e.Writer)
		}
		got = append(got, e.Kind)
	}
	slices.Sort(got)
	if want := "agent agent command command hook hook import import instructions instructions instructions instructions instructions marketplaces mcp plugins rule rule settings settings settings settings skill skill state"; strings.Join(got, " ") != want {
		t.Errorf("kinds\n%s\nwant\n%s", strings.Join(got, " "), want)
	}
	if out, err := c.Show(filepath.Join(home, ".claude/more.json")); err != nil || strings.Contains(string(out), "CANARY") || !strings.Contains(string(out), "secret") {
		t.Error("import", string(out), err)
	}
}
