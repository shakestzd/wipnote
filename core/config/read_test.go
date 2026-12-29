package config

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, root, path, body string) string {
	t.Helper()
	protectFixture(t, root)
	p := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestConfigList(t *testing.T) {
	h, p := t.TempDir(), t.TempDir()
	for _, name := range []string{"settings.json", "settings.local.json", "skills/a/SKILL.md", "agents/x.md", "commands/sub/x.md", "hooks/x.sh", "plugins/installed_plugins.json", "plugins/known_marketplaces.json", "skills/a/other.md"} {
		fixture(t, h, ".claude/"+name, "{}")
	}
	fixture(t, h, ".claude/CLAUDE.md", "@~/rules/a.md\n@../rules/a.md")
	fixture(t, h, "rules/a.md", "hello")
	fixture(t, h, ".claude.json", `{"mcpServers":{}}`)
	for _, name := range []string{".claude/settings.json", ".claude/settings.local.json", ".claude/rules/sub/a.md", ".claude/skills/x/SKILL.md", ".mcp.json", "CLAUDE.md", "AGENTS.md"} {
		fixture(t, p, name, "{}")
	}
	if err := exec.Command("git", "-C", p, "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", p, "update-index", "--add", "CLAUDE.md").Run(); err != nil {
		t.Fatal(err)
	}
	fixture(t, p, ".git/info/exclude", "# added by TokenEconomizer (per-user tool deny list)\n/.claude/settings.local.json\n")
	entries, err := List(h, p)
	if err != nil || len(entries) != 18 {
		t.Fatalf("count %d err %v", len(entries), err)
	}
	kinds := map[string]int{}
	for _, e := range entries {
		kinds[e.Kind]++
		if e.Writer == "" || e.Format == "" || e.Error != "" || e.Tracked != (e.Path == filepath.Join(p, "CLAUDE.md")) {
			t.Error(e.Path)
		}
		if strings.HasPrefix(e.Path, p+"/") != (e.Scope == "project") {
			t.Error(e.Path)
		}
		if e.Path == filepath.Join(p, ".claude/settings.local.json") && !strings.Contains(e.Writer, "TokenEconomizer") {
			t.Error("missing deny writer")
		}
	}
	if kinds["skill"] != 2 || kinds["hook"] != 1 || kinds["import"] != 1 {
		t.Error(kinds)
	}
}

func TestConfigFilter(t *testing.T) {
	data := []byte(`{"env":{"X":"fixture","Y":4},"servers":[{"headers":{"Z":"fixture"},"apiKEY":1,"SecretId":1,"aUtH":1,"PASSWORD":1,"accessToken":1}],"n":9007199254740993}`)
	out, err := Filter(data)
	if err != nil || strings.Count(string(out), "<redacted>") != 8 || strings.Contains(string(out), "fixture") || !strings.Contains(string(out), "9007199254740993") || !json.Valid(out) {
		t.Fatal("filter failed")
	}
}
func TestConfigState(t *testing.T) {
	h, p := t.TempDir(), t.TempDir()
	path := fixture(t, h, ".claude.json", `{"projects":{"other":1},"mcpServers":{"one":{"env":{"X":1}}}}`)
	out, err := Show(h, p, path)
	if err != nil || strings.Contains(string(out), "projects") || !strings.Contains(string(out), "<redacted>") {
		t.Fatal("state projection failed")
	}
	if _, err := Show(h, p, fixture(t, p, "outside", "")); err == nil {
		t.Fatal("outside scope")
	}
}
func TestConfigParseError(t *testing.T) {
	h, p := t.TempDir(), t.TempDir()
	path := fixture(t, p, ".mcp.json", `{"token":1}bad`)
	entries, err := List(h, p)
	if err != nil || len(entries) != 1 || entries[0].Error == "" {
		t.Fatal("missing parse error")
	}
	if b, err := Show(h, p, path); err == nil || len(b) > 0 {
		t.Fatal("invalid content returned")
	}
}

func TestConfigImportedJSON(t *testing.T) {
	h, p := t.TempDir(), t.TempDir()
	fixture(t, h, ".claude/CLAUDE.md", "Read @notes.md for details.")
	fixture(t, h, ".claude/notes.md", "@settings-extra.json\n@CLAUDE.md")
	path := fixture(t, h, ".claude/settings-extra.json", `{"secret":"fixture"}`)
	b, err := Show(h, p, path)
	if err != nil || !strings.Contains(string(b), "<redacted>") {
		t.Fatal("missing filtered import")
	}
}

func TestConfigSecretForms(t *testing.T) {
	for _, c := range []struct{ name, input, keep string }{
		{"args", `{"args":["--token","plant1","--api-key=plant2","ok"]}`, "--api-key=<redacted>"},
		{"url", `["https://plant3:plant4@example.org/a?q=plant5&x=plant6"]`, "example.org/a?q="},
		{"command", `{"command":"export PASSWORD=plant7\nOK=yes"}`, "OK=yes"},
		{"keyObject", `{"key":{"token":"plant8","keep":1}}`, "keep"},
		{"keyArray", `{"key":[{"secret":"plant9","keep":1}]}`, "keep"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, err := Filter([]byte(c.input))
			if err != nil || strings.Contains(string(b), "plant") || !strings.Contains(string(b), c.keep) {
				t.Fatal("filter leaked or discarded content")
			}
		})
	}
}
func TestConfigScriptFilter(t *testing.T) {
	h, p := t.TempDir(), t.TempDir()
	path := fixture(t, h, ".claude/hooks/a.sh", "TOKEN=plant\nexport API_KEY=plant\nOK=yes\n")
	b, err := Show(h, p, path)
	if err != nil || string(b) != "TOKEN=<redacted>\nexport API_KEY=<redacted>\nOK=yes\n" {
		t.Fatal("script filter failed")
	}
}

func TestConfigSensitiveContainers(t *testing.T) {
	b, err := Filter([]byte(`{"tokens":["plant"],"password":{"value":"plant"}}`))
	if err != nil || strings.Contains(string(b), "plant") {
		t.Fatal("sensitive container leaked")
	}
}
