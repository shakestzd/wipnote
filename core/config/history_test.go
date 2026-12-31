package config

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func newHistory(t *testing.T) (Config, history) {
	t.Helper()
	c := newConfig(t)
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
	if _, err := c.Rollback("HEAD~1", path, Act{}); err != nil || readFile(t, path) != "a rule\n" {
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
	if err := rollback(c.home.given, c.project.given, "HEAD", path); err == nil || !strings.Contains(err.Error(), "use git to go back") {
		t.Error("rolled back a tracked file", err)
	}
}

// Git tracks the file, but this version holds it too, so the diff compares it.
// A tracked file that no version holds is not an addition.
func TestLiveDiffComparesATrackedFileOfTheVersion(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/settings.json", `{"model":"a"}`)
	if _, err := c.Save(); err != nil {
		t.Fatal(err)
	}
	fixture(t, c.project.given, ".claude/rules/other.md", "never saved\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
		if out, err := exec.Command("git", append([]string{"-C", c.project.given}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	if diff, err := c.Diff("HEAD"); err != nil || diff != "" {
		t.Errorf("nothing changed: %s %v", diff, err)
	}
	fixture(t, c.project.given, ".claude/settings.json", `{"model":"b"}`)
	for _, rest := range [][]string{nil, {path}} {
		diff, err := c.Diff("HEAD", rest...)
		if err != nil || !strings.Contains(diff, `-  "model": "a"`) || !strings.Contains(diff, `+  "model": "b"`) || strings.Contains(diff, "other.md") {
			t.Errorf("diff %v: %s %v", rest, diff, err)
		}
	}
	if saved, err := c.Save(); err != nil || saved.Changed {
		t.Error("a save still leaves tracked files to git", saved, err)
	}
}

// A change to a hidden value changes no file of the history, so the version
// itself names the file.
func TestLogOfAFileHasChangesToHiddenValues(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/settings.json", `{"env":{"A":"one"}}`)
	other := fixture(t, c.project.given, ".claude/settings.local.json", `{"env":{"A":"one"}}`)
	if _, err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(Edit{Verb: "set", Path: path, Key: "env.A", Value: `"two"`}); err != nil {
		t.Fatal(err)
	}
	all, err := c.Log("")
	if err != nil || len(all) != 2 || all[0].Source != "wipnote" {
		t.Fatal(all, err)
	}
	for file, want := range map[string]int{path: 2, other: 1} {
		log, err := c.Log(file)
		if err != nil || len(log) != want || log[want-1] != all[1] || log[0] != all[2-want] {
			t.Errorf("%s: %+v %v", file, log, err)
		}
	}
}
