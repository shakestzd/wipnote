package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// With CLAUDE_CONFIG_DIR, that folder holds what ~/.claude holds without it,
// and .claude.json too.
func TestListAndShowReadTheConfigFolder(t *testing.T) {
	home, project := homes(t)
	dir := filepath.Join(home, "work-claude")
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	fixture(t, home, ".claude/settings.json", `{"model":"unused"}`)
	fixture(t, home, ".claude.json", `{}`)
	c, err := New(home, project)
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := c.List(); err != nil || len(entries) != 0 {
		t.Errorf("a folder that does not exist yet: %+v %v", entries, err)
	}
	var want []string
	for name, body := range map[string]string{
		"settings.json": `{"model":"opus"}`, ".claude.json": `{"mcpServers":{}}`, "agents/a.md": "text\n", "skills/a/SKILL.md": "text\n", "CLAUDE.md": "@more.md and @~/.notes.md\n", "more.md": "text\n",
	} {
		want = append(want, fixture(t, dir, name, body))
	}
	want = append(want, fixture(t, home, ".notes.md", "text\n"))
	if c, err = New(home, project); err != nil {
		t.Fatal(err)
	}
	entries, err := c.List()
	var got []string
	for _, e := range entries {
		got = append(got, e.Path)
		if e.Error != "" || e.Scope != userScope {
			t.Errorf("%+v", e)
		}
	}
	slices.Sort(want)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got  %q %v\nwant %q", got, err, want)
	}
	for _, path := range want {
		if out, err := c.Show(path); err != nil || len(out) == 0 {
			t.Errorf("%s: %q %v", path, out, err)
		}
	}
	if out := shown(c, filepath.Join(home, ".claude/settings.json")); strings.Contains(out, "unused") {
		t.Error("showed a file that Claude Code does not read")
	}
}

func TestAnImportOfItselfByItsRealPathEnds(t *testing.T) {
	home, project := homes(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	fixture(t, home, ".claude/CLAUDE.md", "@a.md\n")
	fixture(t, home, ".claude/a.md", "@"+real+"/.claude/a.md\n")
	c, err := New(link, project)
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := c.List(); err != nil || len(entries) != 2 {
		t.Errorf("%+v %v", entries, err)
	}
}

// The history names the user's files by their place in ~/.claude, so the files
// of another folder must not enter it.
func TestVersionsAndChangesRefuseAConfigFolder(t *testing.T) {
	home, project := homes(t)
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	path := fixture(t, dir, "settings.json", `{"model":"a"}`)
	c, err := New(home, project)
	if err != nil {
		t.Fatal(err)
	}
	edit := Edit{Verb: "set", Path: path, Key: "model", Value: `"b"`}
	preview := edit
	preview.DryRun = true
	for name, run := range map[string]func() error{
		"save":     func() error { _, err := c.Save(); return err },
		"log":      func() error { _, err := c.Log(""); return err },
		"diff":     func() error { _, err := c.Diff("HEAD"); return err },
		"rollback": func() error { _, err := c.Rollback("HEAD", path, false); return err },
		"set":      func() error { _, err := c.Write(edit); return err },
		"preview":  func() error { _, err := c.Write(preview); return err },
		"undo":     func() error { _, err := c.Undo(strings.Repeat("A", 26)); return err },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "CLAUDE_CONFIG_DIR") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".wipnote")); !os.IsNotExist(err) || readFile(t, path) != `{"model":"a"}` {
		t.Error("something was written", err)
	}
}
