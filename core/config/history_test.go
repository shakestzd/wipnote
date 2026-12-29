package config

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func newHistory(t *testing.T) (Config, history) {
	t.Helper()
	c, err := New(homes(t))
	if err != nil {
		t.Fatal(err)
	}
	h, err := c.openHistory(true)
	if err != nil {
		t.Fatal(err)
	}
	return c, h
}

func TestHistoryRefusesUnfilteredContent(t *testing.T) {
	_, h := newHistory(t)
	for name, content := range map[string]string{
		"user/.claude/settings.json":       `{"password":"CANARY"}`,
		"user/.claude/settings.local.json": `{"args":["--token","CANARY"]}`,
		"user/.claude.json":                `{"projects":{"CANARY":1}}`,
		"user/.claude/CLAUDE.md":           "password: CANARY",
		"user/imports/x.json":              `{"env":{"A":"CANARY"}}`,
		"user/.claude/other.json":          `{}`,
		"projects/other/.mcp.json":         `{}`,
		"../CLAUDE.md":                     "text",
		"user/.claude/hooks/zoe.sh":        "text",
	} {
		if _, err := h.commit(map[string][]byte{name: []byte(content)}, "message", "external", false); err == nil || strings.Contains(err.Error(), "CANARY") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := h.commit(nil, "token=CANARY", "external", true); err == nil {
		t.Error("stored a credential in the message")
	}
	if tip, err := h.tip(); err != nil || tip != "" {
		t.Error("a refused version was stored", tip, err)
	}
}

// Another process stages a file of its own in the history. Neither an
// ordinary nor an empty version may take it.
func TestVersionHoldsOnlyItsOwnFiles(t *testing.T) {
	c, h := newHistory(t)
	stage := func(name string) {
		cmd := exec.Command("git", "--git-dir="+h.dir, "update-index", "--add", "--cacheinfo", "100644,e69de29bb2d1d6434b8b29ae775ad8c2e48c5391,"+name)
		blob := exec.Command("git", "--git-dir="+h.dir, "hash-object", "-w", "--stdin")
		if out, err := blob.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	stage("stray")
	fixture(t, c.home.given, ".claude/CLAUDE.md", "one\n")
	if saved, err := c.Save(); err != nil || !saved.Changed {
		t.Fatal(saved, err)
	}
	if ok, err := h.commit(nil, "nothing visible", "wipnote", true); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if out := historyText(t, c.home.given); strings.Contains(out, "stray") || !strings.Contains(out, "CLAUDE.md") || !strings.Contains(out, "nothing visible") {
		t.Error(out)
	}
}

func TestSaveLogDiff(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".mcp.json", `{"mcpServers":{"old":{}}}`)
	for range 2 {
		if _, err := c.Save(); err != nil {
			t.Fatal(err)
		}
	}
	fixture(t, c.project.given, ".mcp.json", `{"mcpServers":{"new":{}}}`)
	if diff, err := c.Diff("HEAD"); err != nil || !strings.Contains(diff, "-    \"old\"") || !strings.Contains(diff, "+    \"new\"") {
		t.Errorf("diff with the live file: %s %v", diff, err)
	}
	if _, err := c.Save(); err != nil {
		t.Fatal(err)
	}
	log, err := c.Log(path)
	if err != nil || len(log) != 2 || log[0].Message != "Save configuration" || log[0].Source != "external" || log[1].Source != "wipnote" || log[1].Time.IsZero() {
		t.Fatal(log, err)
	}
	for _, rest := range [][]string{{"HEAD"}, {"HEAD", path}, {path}} {
		diff, err := c.Diff(log[1].ID, rest...)
		if err != nil || !strings.Contains(diff, `"old"`) || !strings.Contains(diff, `"new"`) {
			t.Errorf("diff %v: %s %v", rest, diff, err)
		}
	}
	if _, err := c.Diff("HEAD", "missing.txt"); err == nil {
		t.Error("unknown argument accepted")
	}
	if _, err := c.Diff("--output=/dev/null"); err == nil {
		t.Error("an option passed as a version")
	}
}

func TestDeletedFileIsRecordedAndRestored(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/rules/a.md", "a rule\n")
	if _, err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(Edit{Verb: "delete", Path: path}); err != nil {
		t.Fatal(err)
	}
	if out := historyText(t, c.home.given); !strings.Contains(out, "deleted file") {
		t.Error("deletion not recorded", out)
	}
	if _, err := c.Rollback("HEAD~1", path, false); err != nil || readFile(t, path) != "a rule\n" {
		t.Error("not restored", err)
	}
}

func TestTrackedFileStaysInHistoryAfterASave(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/settings.json", `{"model":"a"}`)
	for _, args := range [][]string{{"init", "-q"}, {"add", ".claude/settings.json"}} {
		if out, err := exec.Command("git", append([]string{"-C", c.project.given}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "other-index"))
	edit := Edit{Verb: "set", Path: path, Key: "model", Value: `"b"`}
	if _, err := c.Write(edit); err == nil || !strings.Contains(err.Error(), "--tracked") {
		t.Fatal("changed a tracked file", err)
	}
	edit.Tracked = true
	if _, err := c.Write(edit); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Save(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_INDEX_FILE", "")
	if out := historyText(t, c.home.given); strings.Contains(out, "deleted file") {
		t.Error("the save recorded a deletion", out)
	}
}

func TestListKindsAndWriters(t *testing.T) {
	c, _ := newHistory(t)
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
	for _, name := range []string{".claude/settings.json", ".claude/settings.local.json", ".claude/rules/sub/a.md", ".claude/skills/x/SKILL.md", ".mcp.json", "CLAUDE.md", "AGENTS.md", ".claude/agents/a.md", ".claude/commands/a.md", ".claude/hooks/a.sh"} {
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
		if e.Scope == projectScope && e.rel == localSettings && e.Writer != economizer {
			t.Error("writer", e.Writer)
		}
		got = append(got, e.Kind)
	}
	slices.Sort(got)
	if want := "agent agent command command hook hook import import instructions instructions instructions marketplaces mcp plugins rule rule settings settings settings settings skill skill state"; strings.Join(got, " ") != want {
		t.Errorf("kinds\n%s\nwant\n%s", strings.Join(got, " "), want)
	}
	if out, err := c.Show(filepath.Join(home, ".claude/more.json")); err != nil || strings.Contains(string(out), "CANARY") || !strings.Contains(string(out), "secret") {
		t.Error("import", string(out), err)
	}
}
