package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
func TestConfigChangeIgnoresAStaleProjectVariable(t *testing.T) {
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
