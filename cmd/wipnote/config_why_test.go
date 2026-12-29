package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigWhyCLI(t *testing.T) {
	home := configFixtureDir(t)
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.local.json")
	if err := os.WriteFile(path, []byte(`{"permissions":{"deny":["Bash(git *)"],"ask":["Read"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args  string
		parts []string
	}{
		{"Bash", []string{"Remove", "permissions.deny", "Claude Code", "Bash(git *)", path}},
		{"Read", []string{"Read is not denied", "permissions.ask"}},
		{"Write --json", []string{`"denied":false`, `"matches":[]`}},
		{"--needed --json", []string{"[]"}},
	} {
		t.Run(tc.args, func(t *testing.T) {
			guardConfigFixture(t)
			cmd := configCmd()
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetArgs(strings.Fields("why " + tc.args))
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(tc.args, "--json") && !json.Valid(out.Bytes()) {
				t.Fatal("invalid JSON")
			}
			for _, s := range tc.parts {
				if !strings.Contains(out.String(), s) {
					t.Fatalf("missing %q in %s", s, out.String())
				}
			}
		})
	}
}

func runConfigWhy(t *testing.T, args ...string) string {
	t.Helper()
	guardConfigFixture(t)
	cmd := configCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{"why"}, args...))
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestConfigWhyEveryRestore(t *testing.T) {
	home := configFixtureDir(t)
	if err := exec.Command("git", "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, ".git/info/exclude", "# added by TokenEconomizer (per-user tool deny list)\n/.claude/settings.local.json\n")
	writeTestFile(t, filepath.Join(home, ".claude/settings.json"), `{"permissions":{"deny":["Read"]}}`)
	writeTestFile(t, ".claude/settings.json", `{"permissions":{"deny":["Read"]}}`)
	writeTestFile(t, ".claude/settings.local.json", `{"permissions":{"deny":["Read"]}}`)
	out := runConfigWhy(t, "Read")
	t.Run("both manual steps", func(t *testing.T) {
		if strings.Count(out, `Remove "Read"`) != 2 {
			t.Fatal(out)
		}
	})
	t.Run("managed step", func(t *testing.T) {
		if strings.Count(out, "/tokeneconomizer:toolprune") != 1 {
			t.Fatal(out)
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, "Remove") && strings.Contains(line, "settings.local.json") {
				t.Fatal(line)
			}
		}
	})
}

func TestConfigWhyNeededGroups(t *testing.T) {
	home, plugin := configFixtureDir(t), t.TempDir()
	writeTestFile(t, filepath.Join(home, ".claude/settings.json"), `{"enabledPlugins":{"demo@test":true},"permissions":{"deny":["Edit(.wipnote/**)","mcp__art__*"]}}`)
	writeTestFile(t, filepath.Join(home, ".claude/plugins/installed_plugins.json"), fmt.Sprintf(`{"plugins":{"demo@test":[{"installPath":%q}]}}`, plugin))
	for _, name := range []string{"one", "two"} {
		writeTestFile(t, filepath.Join(plugin, "commands", name+".md"), "---\nallowed-tools: Edit, mcp__art__put\n---\n")
	}
	out := runConfigWhy(t, "--needed")
	t.Run("exclude scoped", func(t *testing.T) {
		if strings.Contains(out, "Edit") {
			t.Fatal(out)
		}
	})
	t.Run("group", func(t *testing.T) {
		if strings.Count(out, "mcp__art__*") != 1 || strings.Count(out, "settings.json") != 1 || !strings.Contains(out, "demo:one") || !strings.Contains(out, "demo:two") || strings.Index(out, "demo:one") < strings.Index(out, "settings.json") {
			t.Fatal(out)
		}
	})
	t.Run("limited", func(t *testing.T) {
		out := runConfigWhy(t, "--needed", "--scoped")
		if !strings.Contains(out, "limited by") || strings.Count(out, "Edit(.wipnote/**)") != 1 || strings.Contains(out, "needs Edit") {
			t.Fatal(out)
		}
	})
	t.Run("json", func(t *testing.T) {
		var rows []struct {
			Tool      string
			Commands  []string
			Denied    bool
			LimitedBy []struct{ Rule string } `json:"limited_by"`
		}
		out := runConfigWhy(t, "--needed", "--scoped", "--json")
		if json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 2 || rows[0].Tool != "Edit" || rows[0].Denied || len(rows[0].LimitedBy) != 1 || rows[0].LimitedBy[0].Rule != "Edit(.wipnote/**)" || !rows[1].Denied || strings.Join(rows[1].Commands, ",") != "demo:one,demo:two" {
			t.Fatal(out)
		}
	})
}

func TestConfigWhyBodyReferences(t *testing.T) {
	home, plugin := configFixtureDir(t), t.TempDir()
	writeTestFile(t, filepath.Join(home, ".claude/settings.json"), `{"enabledPlugins":{"luladoc@test":true},"permissions":{"deny":["mcp__art__list_files","mcp__art__read_file","mcp__art__publish_files","mcp__art__edit_version","mcp__other__*","mcp__art__ignore"]}}`)
	writeTestFile(t, filepath.Join(home, ".claude/plugins/installed_plugins.json"), fmt.Sprintf(`{"plugins":{"luladoc@test":[{"installPath":%q}]}}`, plugin))
	writeTestFile(t, filepath.Join(plugin, "commands/luladoc-publish.md"), "---\ndescription: Publish documents\n---\nUse `list_files`, `read_file`, `publish_files` and `edit_version`. Also `list_files`. Plain ignore.")
	writeTestFile(t, filepath.Join(plugin, "skills/review/SKILL.md"), "Call mcp__other__review and `read_file`.")
	writeTestFile(t, filepath.Join(plugin, "commands/export.md"), "---\ndescription: mcp__art__ignore\n---\nUse `mcp__other__export`.")
	out := runConfigWhy(t, "--needed")
	needed, mentioned, found := strings.Cut(out, "Mentioned")
	t.Run("full names", func(t *testing.T) {
		for _, part := range []string{"mcp__other__review", "luladoc:review", "mcp__other__export", "luladoc:export"} {
			if !strings.Contains(needed, part) {
				t.Fatalf("missing %s in %s", part, out)
			}
		}
		if strings.Contains(out, "ignore") || strings.Contains(needed, "luladoc:luladoc-publish") {
			t.Fatal(out)
		}
	})
	t.Run("four guesses", func(t *testing.T) {
		if !found || !strings.Contains(mentioned, "guess") || !strings.Contains(mentioned, "luladoc:review") || strings.Count(mentioned, "luladoc:luladoc-publish") != 4 {
			t.Fatal(out)
		}
		for _, name := range []string{"list_files", "read_file", "publish_files", "edit_version"} {
			if strings.Count(mentioned, `Remove "mcp__art__`+name+`"`) != 1 {
				t.Fatal(out)
			}
		}
	})
	t.Run("json guesses", func(t *testing.T) {
		var rows []struct {
			Tool, Restore string
			MentionedBy   []string `json:"mentioned_by"`
			Commands      []string
		}
		data := runConfigWhy(t, "--needed", "--json")
		if json.Unmarshal([]byte(data), &rows) != nil || len(rows) != 6 {
			t.Fatal(data)
		}
		for _, r := range rows {
			if strings.HasPrefix(r.Tool, "mcp__art__") && (len(r.Commands) != 0 || len(r.MentionedBy) == 0 || r.Restore == "") {
				t.Fatal(data)
			}
		}
	})
}

func TestConfigWhyEmptyNeeded(t *testing.T) {
	configFixtureDir(t)
	if out := strings.TrimSpace(runConfigWhy(t, "--needed")); out != "no blocked tool found" {
		t.Fatalf("got %q", out)
	}
	if out := strings.TrimSpace(runConfigWhy(t, "--needed", "--json")); out != "[]" {
		t.Fatalf("got %q", out)
	}
}
