package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoSecretIsShownOrStored(t *testing.T) {
	for _, c := range []struct{ name, scope, path, body string }{
		{"two flags in a row", "project", ".mcp.json", `{"mcpServers":{"a":{"args":["--token","--password","CANARY"]}}}`},
		{"basic auth in args", "project", ".mcp.json", `{"mcpServers":{"a":{"args":["-u","user:CANARY"]}}}`},
		{"env and header in args", "project", ".mcp.json", `{"mcpServers":{"a":{"args":["-e","PLAIN=CANARY"]},"b":{"args":["--header","X-Thing: CANARY"]}}}`},
		{"env and headers", "project", ".mcp.json", `{"mcpServers":{"a":{"env":{"PLAIN":"CANARY"},"headers":{"X-Thing":"CANARY"}}}}`},
		{"basic auth in a rule", "user", ".claude/settings.json", `{"permissions":{"allow":["Bash(curl -u user:CANARY *)"]}}`},
		{"basic auth in a hook", "user", ".claude/settings.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"curl -u user:CANARY https://example.org"}]}]}}`},
		{"variable in a hook", "user", ".claude/settings.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"PLAIN=CANARY run"}]}]}}`},
		{"array under key", "user", ".claude/settings.json", `{"key":["CANARY"]}`},
		{"unknown key", "user", ".claude/settings.json", `{"helper":"CANARY","model":{"x":"CANARY"},"cleanupPeriodDays":"CANARY"}`},
		{"url fragment", "project", ".mcp.json", `{"mcpServers":{"a":{"url":"https://example.org/#access_token:CANARY"}}}`},
		{"url query and user", "project", ".mcp.json", `{"mcpServers":{"a":{"url":"https://u:CANARY@example.org/a?q=CANARY"},"b":{"url":"https://u:CA?NARY-CANARY@example.org"}}}`},
		{"url path token", "project", ".mcp.json", `{"mcpServers":{"a":{"url":"https://example.org/s/CANARY0123456789abcdef/mcp"}}}`},
		{"markdown colon", "project", "CLAUDE.md", "# Notes\n\npassword: CANARY\n"},
		{"markdown spaced equals", "project", "CLAUDE.md", "API_KEY = CANARY\n"},
		{"markdown prefixed name", "project", "CLAUDE.md", "export DB_PASSWORD=CANARY\n"},
		{"hook script", "user", ".claude/hooks/a.sh", "curl -H 'X-Thing: CANARY' https://example.org\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, project := homes(t)
			root := home
			if c.scope == "project" {
				root = project
			}
			path := fixture(t, root, c.path, c.body)
			shown, showErr := show(home, project, path)
			skipped, err := save(home, project)
			if err != nil {
				t.Fatal(err)
			}
			for what, text := range map[string]string{"show": shown, "show error": showErr, "history": historyText(t, home), "skipped": skipped} {
				if strings.Contains(text, "CANARY") {
					t.Errorf("%s holds the secret:\n%s", what, text)
				}
			}
			if strings.HasSuffix(c.path, ".json") && showErr != "" {
				t.Errorf("a JSON file is shown with the value hidden, got error %s", showErr)
			}
			if strings.HasSuffix(c.path, ".md") && !strings.Contains(skipped, path+":") {
				t.Errorf("the message must name the file and the line, got %q", skipped)
			}
		})
	}
}

func TestHistoryHoldsNoPrivatePath(t *testing.T) {
	home, project := homes(t)
	fixture(t, home, ".claude/plugins/installed_plugins.json", `{"version":2,"plugins":{"a@b":[{"scope":"project","installPath":"/srv/secret-client/plugin","projectPath":"/srv/secret-client","version":"1.0"}]}}`)
	fixture(t, home, ".claude/settings.json", `{"permissions":{"allow":["Read(/`+home+`/work/secret-client/**)","Read(~/work/secret-client/**)","Read(/Users/zoe/x)"],"additionalDirectories":["/srv/secret-client"]},"hooks":{"Stop":[{"hooks":[{"type":"command","command":"`+home+`/.claude/hooks/a.sh"}]}]}}`)
	fixture(t, home, ".claude/CLAUDE.md", "@../secret-client/notes.md\n")
	fixture(t, home, "secret-client/notes.md", "plain text\n")
	fixture(t, project, ".claude/settings.local.json", `{"permissions":{"allow":["Bash(`+project+`/run.sh *)"]}}`)
	if _, err := save(home, project); err != nil {
		t.Fatal(err)
	}
	got := historyText(t, home)
	for _, private := range []string{"secret-client", "zoe", "acme", filepath.Dir(home)} {
		if strings.Contains(got, private) {
			t.Errorf("history holds %q:\n%s", private, got)
		}
	}
	if !strings.Contains(got, "a@b") || !strings.Contains(got, "/run.sh") {
		t.Errorf("history lost the harmless part:\n%s", got)
	}
}

func TestProjectsNeverShareHistory(t *testing.T) {
	home, _ := homes(t)
	base := t.TempDir()
	first, second := filepath.Join(base, "a-b"), filepath.Join(base, "a", "b")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	fixture(t, first, ".mcp.json", `{"mcpServers":{"first":{}}}`)
	path := fixture(t, second, ".mcp.json", `{"mcpServers":{"second":{}}}`)
	for _, project := range []string{first, second} {
		if _, err := save(home, project); err != nil {
			t.Fatal(err)
		}
	}
	if err := rollback(home, second, "HEAD~1", path); err == nil || strings.Contains(readFile(t, path), "first") {
		t.Fatal("rollback reached the other project's settings", err)
	}
}

func TestStorageFolderThatIsALinkIsRefused(t *testing.T) {
	for _, dir := range []string{historyDir, backupDir} {
		t.Run(dir, func(t *testing.T) {
			home, project := homes(t)
			path := fixture(t, project, ".mcp.json", `{"mcpServers":{}}`)
			other := t.TempDir()
			if err := exec.Command("git", "init", "-q", other).Run(); err != nil {
				t.Fatal(err)
			}
			before := readFile(t, filepath.Join(other, ".git", "config"))
			if err := os.MkdirAll(filepath.Join(home, ".wipnote"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, filepath.Join(home, dir)); err != nil {
				t.Fatal(err)
			}
			if err := set(home, project, path, "mcpServers.a", `{}`); err == nil {
				t.Error("wrote through a linked folder")
			}
			names, _ := os.ReadDir(other)
			if len(names) != 1 || readFile(t, filepath.Join(other, ".git", "config")) != before {
				t.Error("the linked folder changed", names)
			}
			if readFile(t, path) != `{"mcpServers":{}}` {
				t.Error("the settings changed without a backup")
			}
		})
	}
}

func TestHardLinkedSettingsAreRefused(t *testing.T) {
	home, project := homes(t)
	path := fixture(t, project, ".mcp.json", `{"mcpServers":{}}`)
	if err := os.Link(path, filepath.Join(project, "other.json")); err != nil {
		t.Fatal(err)
	}
	if err := set(home, project, path, "mcpServers.a", `{}`); err == nil {
		t.Error("wrote a file that has a second name")
	}
}

func TestDuplicateKeysAreRefusedEverywhere(t *testing.T) {
	home, project := homes(t)
	const body = `{"mcpServers":{"a":{"command":"one"},"a":{"command":"two"}}}`
	path := fixture(t, project, ".mcp.json", `{"mcpServers":{}}`)
	if _, err := save(home, project); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if skipped, err := save(home, project); err != nil || !strings.Contains(skipped, path) {
		t.Errorf("save took a file with a duplicate key: skipped=%q err=%v", skipped, err)
	}
	if err := rollback(home, project, "HEAD", path); err == nil || readFile(t, path) != body {
		t.Error("rollback dropped one of the values", err)
	}
}

func TestRollbackKeepsEveryLiveCredential(t *testing.T) {
	home, project := homes(t)
	path := fixture(t, home, ".claude/agents/a.md", "echo old\nTOKEN=plantA\n")
	if _, err := save(home, project); err != nil {
		t.Fatal(err)
	}
	const live = "echo new\nTOKEN=plantB\nTOKEN=plantC\n"
	if err := os.WriteFile(path, []byte(live), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rollback(home, project, "HEAD", path); err == nil || readFile(t, path) != live {
		t.Error("a rollback dropped a credential", err)
	}
}

func TestUnreadableFolderIsNotADeletion(t *testing.T) {
	for _, swap := range []string{"link", "file"} {
		t.Run(swap, func(t *testing.T) {
			home, project := homes(t)
			fixture(t, project, ".claude/rules/a.md", "rule text\n")
			fixture(t, home, ".claude/CLAUDE.md", "@notes.md\n")
			fixture(t, home, ".claude/notes.md", "note text\n")
			if _, err := save(home, project); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{filepath.Join(project, ".claude", "rules"), filepath.Join(home, ".claude", "CLAUDE.md")} {
				if err := os.Rename(path, path+".old"); err != nil {
					t.Fatal(err)
				}
				target := t.TempDir()
				if swap == "file" && strings.HasSuffix(path, "rules") {
					if err := os.WriteFile(path, nil, 0o600); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			skipped, err := save(home, project)
			if err != nil {
				t.Fatal(err)
			}
			if got := historyText(t, home); strings.Contains(got, "deleted file") {
				t.Errorf("history records a deletion:\n%s", got)
			}
			if !strings.Contains(skipped, "rules") || !strings.Contains(skipped, "CLAUDE.md") {
				t.Errorf("save must name what it could not read, got %q", skipped)
			}
		})
	}
}
