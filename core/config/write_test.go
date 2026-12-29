package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testWriter(t *testing.T) Writer {
	s, _ := storeFixture(t)
	v := Versions{s, t.TempDir(), t.TempDir()}
	protectFixture(t, v.Home, v.Project)
	return Writer{Versions: v}
}
func expectFile(t *testing.T, p, want string) {
	t.Helper()
	protectFixture(t, p)
	b, e := os.ReadFile(p)
	if e != nil || string(b) != want {
		t.Fatalf("unexpected bytes in %s (%v)", p, e)
	}
}

func TestConfigWriteByteRange(t *testing.T) {
	w := testWriter(t)
	initial := "{\r\n\t\"z\": 1,\r\n\t\"enabledPlugins\": {\r\n\t\t\"a\": false\r\n\t}\r\n}\r\n"
	p := fixture(t, w.Project, ".claude/settings.json", initial)
	r, e := w.Set(p, "enabledPlugins.name@market", "true")
	if e != nil {
		t.Fatal(e)
	}
	expectFile(t, r.Backup, initial)
	expectFile(t, p, strings.Replace(initial, "false", "false,\r\n\t\t\"name@market\": true", 1))
	logs, e := w.Log("", 0)
	if e != nil || len(logs) != 2 || logs[1].Source != "external" || logs[0].Source != "wipnote" || !strings.Contains(logs[0].Message, "settings.json") || !strings.Contains(logs[0].Message, "enabledPlugins.name@market") {
		t.Fatal(logs, e)
	}
}
func TestConfigWriteRefuse(t *testing.T) {
	w := testWriter(t)
	for _, c := range []struct{ file, body, key, val string }{
		{".claude/settings.json", "{", "x", "1"},
		{"outside.json", "{}", "x", "1"},
		{".claude.json", "{}", "mcpServersExtra.x", "1"},
		{".claude/settings.json", "{}", "x", `{"a":"\u003credacted>" }`},
		{".claude/settings.json", "{}", "x", "oops"},
		{".claude/settings.json", `{"x":1,"x":2}`, "x", "2"},
	} {
		p := fixture(t, w.Home, c.file, c.body)
		if _, e := w.Set(p, c.key, c.val); e == nil {
			t.Fatal(c.file, c.key)
		}
		expectFile(t, p, c.body)
	}
	p := fixture(t, w.Project, ".claude/rules/a.md", "original")
	if _, e := w.Create(p, "new"); e == nil {
		t.Fatal("overwrote")
	}
	if _, e := w.Replace(p, "<redacted>"); e == nil {
		t.Fatal("marker")
	}
	if _, e := w.Create(filepath.Join(w.Project, "outside.md"), "new"); e == nil {
		t.Fatal("outside")
	}
	expectFile(t, p, "original")
}
func TestConfigWriteTracked(t *testing.T) {
	w := testWriter(t)
	p := fixture(t, w.Project, ".claude/rules/a.md", "original")
	fixtureGit(t, w.Project, "init", "-q")
	fixtureGit(t, w.Project, "update-index", "--add", ".claude/rules/a.md")
	if _, e := w.Delete(p); e == nil {
		t.Fatal("tracked")
	}
	w.Tracked = true
	if _, e := w.Delete(p); e != nil {
		t.Fatal(e)
	}
	logs, e := w.Log("", 0)
	if e != nil || len(logs) != 2 {
		t.Fatal(logs, e)
	}
}
func TestConfigWriteStale(t *testing.T) {
	w := testWriter(t)
	p := fixture(t, w.Project, ".claude/rules/a.md", "new")
	for _, verb := range []string{"replace", "delete", "create"} {
		if e := (Entry{root: w.Project, Path: p}).apply(verb, []byte("old"), []byte("other")); e == nil {
			t.Fatal(verb)
		}
		expectFile(t, p, "new")
	}
}
func TestConfigWriteArrayNoop(t *testing.T) {
	w := testWriter(t)
	p := fixture(t, w.Home, ".claude.json", `{"keep":1,"mcpServers":{"a":[1]}}`)
	for _, c := range []struct {
		fn       func(string, string, string) (Change, error)
		val, msg string
	}{{w.Add, "1", "present"}, {w.Remove, "2", "absent"}} {
		r, e := c.fn(p, "mcpServers.a", c.val)
		if e != nil || !strings.Contains(r.Diff, c.msg) || r.Backup != "" {
			t.Fatal(r, e)
		}
	}
	expectFile(t, p, `{"keep":1,"mcpServers":{"a":[1]}}`)
}

func TestConfigWriteIndent(t *testing.T) {
	for _, c := range []struct{ verb, key, body, want string }{
		{"add", "permissions.deny", "{\n  \"x\": 1\n}", "{\n  \"x\": 1,\n  \"permissions\": {\n    \"deny\": [1]\n  }\n}"},
		{"set", "x.y", "{\n  \"x\": {}\n}", "{\n  \"x\": {\n    \"y\": 1\n  }\n}"},
		{"set", "x", `{"a": 0, "b": 1}`, `{"a": 0, "b": 1, "x": 1}`},
	} {
		got, _, err := editJSON([]byte(c.body), c.verb, c.key, "1")
		if err != nil || string(got) != c.want {
			t.Errorf("unexpected layout %q (%v)", got, err)
		}
	}
}

func TestConfigWriteFilteredVersion(t *testing.T) {
	w := testWriter(t)
	p := fixture(t, w.Home, ".claude/settings.json", `{"env":{"EXAMPLE":"fixture-a"}}`)
	result, err := w.Set(p, "env.EXAMPLE", `"fixture-b"`)
	if err != nil || strings.Contains(result.Diff, "fixture-") {
		t.Fatal("filtered write failed")
	}
	logs, err := w.Log("", 0)
	if err != nil || len(logs) != 2 || logs[0].Source != "wipnote" {
		t.Fatal("missing version")
	}
}
func TestConfigWriteFinalNewline(t *testing.T) {
	w := testWriter(t)
	w.DryRun = true
	p := fixture(t, w.Project, ".claude/rules/a.md", "line")
	r, err := w.Replace(p, "line\n")
	if err != nil || !strings.Contains(r.Diff, "-line\n\\ No newline at end of file\n+line\n") {
		t.Fatal(r.Diff, err)
	}
}
