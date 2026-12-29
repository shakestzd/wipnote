package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

// configHomes gives the test its own home and project, and starts in the project.
func configHomes(t *testing.T) (home, project string) {
	t.Helper()
	home, project = t.TempDir(), t.TempDir()
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if home == account.HomeDir {
		t.Fatal("the test must not use the real home folder")
	}
	t.Setenv("HOME", home)
	for _, name := range []string{"WIPNOTE_PROJECT_DIR", "CLAUDE_PROJECT_DIR", "WIPNOTE_SESSION_ID"} {
		t.Setenv(name, "")
	}
	old := projectDirFlag
	projectDirFlag = ""
	t.Cleanup(func() { projectDirFlag = old })
	writeTestFile(t, filepath.Join(project, ".wipnote", "styles.css"), "")
	t.Chdir(project)
	return home, project
}

func runConfig(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var out, warn bytes.Buffer
	cmd := configCmd()
	cmd.SilenceErrors = true
	cmd.SetOut(&out)
	cmd.SetErr(&warn)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), warn.String(), err
}

func mustConfig(t *testing.T, args ...string) string {
	t.Helper()
	out, warn, err := runConfig(t, args...)
	if err != nil {
		t.Fatalf("config %v: %v %s", args, err, warn)
	}
	return out
}

func configContent(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestConfigIsRegistered(t *testing.T) {
	if c, _, err := buildRoot().Find([]string{"config", "list"}); err != nil || c.Name() != "list" {
		t.Fatal("config list is not registered", err)
	}
}

func TestConfigReadCommands(t *testing.T) {
	home, _ := configHomes(t)
	writeTestFile(t, ".mcp.json", `{"mcpServers":{"a":{"headers":{"X":"CANARY"}}}}`)
	writeTestFile(t, "CLAUDE.md", "plain\n")
	writeTestFile(t, filepath.Join(home, ".claude/settings.json"), `{"permissions":{"deny":["Bash(git push *)","Read"]}}`)
	for _, c := range []struct{ args, want string }{
		{"list", "\tteam\t"}, {"list --json", `"kind":"mcp"`}, {"show .mcp.json", `"X": "<hidden: string>"`},
		{"show CLAUDE.md --json", `"plain\n"`}, {"why Read", `Remove "Read" from permissions.deny`},
		{"why Bash", "for some arguments only"}, {"why Write", "Write is not denied"}, {"why Write --json", `"matches":[]`},
	} {
		out := mustConfig(t, strings.Fields(c.args)...)
		if !strings.Contains(out, c.want) || strings.Contains(out, "CANARY") {
			t.Errorf("%s: %s", c.args, out)
		}
		if strings.HasSuffix(c.args, "--json") && !json.Valid([]byte(out)) {
			t.Errorf("%s is not JSON: %s", c.args, out)
		}
	}
}

func TestConfigVersionCommands(t *testing.T) {
	configHomes(t)
	writeTestFile(t, ".mcp.json", `{"mcpServers":{"old":{}}}`)
	writeTestFile(t, "CLAUDE.md", "fine\npassword: CANARY\n")
	out, warn, err := runConfig(t, "save")
	if err != nil || !strings.Contains(out, "Saved configuration") || !strings.Contains(warn, "CLAUDE.md:2: looks like a credential") {
		t.Fatal(out, warn, err)
	}
	const live = `{"mcpServers":{"new":{}}}`
	writeTestFile(t, ".mcp.json", live)
	if out := mustConfig(t, "diff", "HEAD", ".mcp.json"); !strings.Contains(out, `-    "old"`) || !strings.Contains(out, `+    "new"`) {
		t.Error(out)
	}
	if out := mustConfig(t, "rollback", "HEAD", ".mcp.json", "--dry-run"); !strings.Contains(out, `+    "old"`) || configContent(t, ".mcp.json") != live {
		t.Error(out)
	}
	if out := mustConfig(t, "rollback", "HEAD", ".mcp.json"); !strings.Contains(out, "Undo: wipnote config undo ") || !strings.Contains(configContent(t, ".mcp.json"), "old") {
		t.Error(out)
	}
	if out := mustConfig(t, "log", ".mcp.json"); !strings.Contains(out, "Save configuration") || !strings.Contains(out, "rollback") {
		t.Error(out)
	}
}

func TestConfigWriteCommands(t *testing.T) {
	for _, c := range []struct{ verb, before, after, args string }{
		{"set", `{ "z":0, "x" : 1 }`, `{ "z":0, "x" : 42 }`, "x 42"},
		{"set", `{"name.x@market":1}`, `{"name.x@market":2}`, "/name.x@market 2"},
		{"unset", `{"x":1,"z":2}`, `{"z":2}`, "x"},
		{"add", `{"permissions":{"deny":["a", "b"]}}`, `{"permissions":{"deny":["a", "b", "c"]}}`, `permissions.deny "c"`},
		{"remove", `{"x":[1, 2]}`, `{"x":[1]}`, "x 2"},
		{"create", "", "new", "--from input"},
		{"replace", "old", "new", "--from input"},
		{"delete", "old", "", ""},
	} {
		t.Run(c.verb+c.args, func(t *testing.T) {
			home, project := configHomes(t)
			path := filepath.Join(project, ".claude/settings.json")
			if !strings.HasPrefix(c.before, "{") {
				path = filepath.Join(project, ".claude/rules/a.md")
			}
			writeTestFile(t, "input", "new")
			if c.before != "" {
				writeTestFile(t, path, c.before)
			}
			args := append([]string{c.verb, path}, strings.Fields(c.args)...)
			if out := mustConfig(t, append(args, "--dry-run")...); !strings.Contains(out, "+++") || strings.Contains(out, "Undo") {
				t.Error("preview", out)
			}
			if _, err := os.Stat(filepath.Join(home, ".wipnote")); !os.IsNotExist(err) {
				t.Error("the preview wrote to the store")
			}
			if out := mustConfig(t, args...); !strings.Contains(out, "Undo: ") {
				t.Error("no way back offered:", out)
			}
			got, err := os.ReadFile(path)
			if string(got) != c.after || (c.after == "") != os.IsNotExist(err) {
				t.Errorf("content %q %v, want %q", got, err, c.after)
			}
		})
	}
}

// A stale variable from another project's shell must not choose the project.
func TestConfigIgnoresAStaleProjectVariable(t *testing.T) {
	_, project := configHomes(t)
	other := t.TempDir()
	writeTestFile(t, filepath.Join(other, ".wipnote", "styles.css"), "")
	const name = ".claude/settings.json"
	for _, dir := range []string{project, other} {
		writeTestFile(t, filepath.Join(dir, name), `{"model":"a"}`)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", other)
	mustConfig(t, "set", name, "model", `"b"`)
	if configContent(t, filepath.Join(other, name)) != `{"model":"a"}` || configContent(t, filepath.Join(project, name)) != `{"model":"b"}` {
		t.Error("the write went to the other project")
	}
	projectDirFlag = other
	mustConfig(t, "set", name, "model", `"c"`)
	if configContent(t, filepath.Join(other, name)) != `{"model":"c"}` {
		t.Error("--project-dir was ignored")
	}
}

func TestConfigWorksWithoutAStore(t *testing.T) {
	configHomes(t)
	plain := t.TempDir()
	writeTestFile(t, filepath.Join(plain, "AGENTS.md"), "text\n")
	projectDirFlag = plain
	if out := mustConfig(t, "show", "AGENTS.md"); out != "text\n" {
		t.Error(out)
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestConfigReportsFailedOutput(t *testing.T) {
	configHomes(t)
	writeTestFile(t, "AGENTS.md", "text\n")
	cmd := configCmd()
	cmd.SilenceErrors = true
	cmd.SetOut(brokenOutput{})
	cmd.SetArgs([]string{"list"})
	if cmd.Execute() == nil {
		t.Error("reported success for text that nobody got")
	}
}

func undoID(t *testing.T, out string) string {
	t.Helper()
	_, id, ok := strings.Cut(out, "Undo: wipnote config undo ")
	if !ok {
		t.Fatalf("no undo offered: %s", out)
	}
	return strings.TrimSpace(id)
}

func TestConfigUndo(t *testing.T) {
	_, project := configHomes(t)
	settings, rule := filepath.Join(project, ".claude/settings.json"), filepath.Join(project, ".claude/rules/a.md")
	const before = "{ \"model\":\"a\", \"env\":{\"A\":\"CANARY\"} }"
	writeTestFile(t, settings, before)
	writeTestFile(t, "input", "text")
	change := func(args ...string) string { t.Helper(); return undoID(t, mustConfig(t, args...)) }

	redo := change("undo", change("set", settings, "model", `"b"`))
	if configContent(t, settings) != before {
		t.Error("not undone", configContent(t, settings))
	}
	if mustConfig(t, "undo", redo); !strings.Contains(configContent(t, settings), `"b"`) {
		t.Error("the undo itself cannot be undone")
	}

	created := change("create", rule, "--from", "input")
	mustConfig(t, "undo", created)
	if _, err := os.Stat(rule); !os.IsNotExist(err) {
		t.Error("the created file stays", err)
	}
	mustConfig(t, "create", rule, "--from", "input")
	mustConfig(t, "undo", change("delete", rule))
	if configContent(t, rule) != "text" {
		t.Error("the deleted file did not come back")
	}
}

func TestConfigUndoKeepsLaterEdits(t *testing.T) {
	_, project := configHomes(t)
	settings, rule := filepath.Join(project, ".claude/settings.json"), filepath.Join(project, ".claude/rules/a.md")
	writeTestFile(t, settings, `{"model":"a"}`)
	writeTestFile(t, "input", "text")
	changed := undoID(t, mustConfig(t, "set", settings, "model", `"b"`))
	created := undoID(t, mustConfig(t, "create", rule, "--from", "input"))
	for path, id := range map[string]string{settings: changed, rule: created} {
		writeTestFile(t, path, "later")
		if _, _, err := runConfig(t, "undo", id); err == nil || !strings.Contains(err.Error(), "changed since") || configContent(t, path) != "later" {
			t.Errorf("%s: %v", path, err)
		}
	}
	other := filepath.Join(project, "other.json")
	writeTestFile(t, other, `{"model":"b"}`)
	if err := os.Remove(settings); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, settings); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runConfig(t, "undo", changed); err == nil || configContent(t, other) != `{"model":"b"}` {
		t.Error("undo wrote through a link", err)
	}
	for _, id := range []string{"../../x", "", "missing", strings.Repeat("A", 26)} {
		if _, _, err := runConfig(t, "undo", id); err == nil {
			t.Errorf("undo %q", id)
		}
	}
	projectDirFlag = t.TempDir()
	if _, _, err := runConfig(t, "undo", created); err == nil || !strings.Contains(err.Error(), "--project-dir") {
		t.Error("undo reached another project", err)
	}
}

func TestConfigFromRefusesLinksAndJSON(t *testing.T) {
	configHomes(t)
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "input"), "text")
	writeTestFile(t, "json", `{"env":{"SERVICE":"CANARY"}}`)
	writeTestFile(t, "list", "\ufeff[\"CANARY\"]\n{}")
	for link, target := range map[string]string{"link": filepath.Join(outside, "input"), "dir": outside} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	for _, from := range []string{"link", "dir/input", filepath.Join(outside, "input"), "json", "list"} {
		out, warn, err := runConfig(t, "create", ".claude/rules/a.md", "--from", from)
		if _, statErr := os.Stat(".claude/rules/a.md"); err == nil || statErr == nil || strings.Contains(out+warn+err.Error(), "CANARY") {
			t.Errorf("--from %s: %s %v", from, out, err)
		}
	}
}

func TestConfigSaveTakesNoMessage(t *testing.T) {
	configHomes(t)
	writeTestFile(t, "AGENTS.md", "text\n")
	if _, _, err := runConfig(t, "save", "-m", "words"); err == nil {
		t.Error("a person's text can enter the history")
	}
	mustConfig(t, "save")
	if out := mustConfig(t, "log"); !strings.Contains(out, "Save configuration") {
		t.Error(out)
	}
}

func TestConfigHelpAndGuideStateTheLimit(t *testing.T) {
	guide := configContent(t, filepath.Join("..", "..", "docs", "guides", "config.md"))
	for name, text := range map[string]string{"help": configLong, "guide": guide} {
		if !strings.Contains(text, "best effort") || !strings.Contains(text, "config show") {
			t.Errorf("the %s must say that the check of free text is best effort", name)
		}
	}
}
