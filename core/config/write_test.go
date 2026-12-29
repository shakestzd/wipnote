package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteChangesOnlyTheBytesOfOneKey(t *testing.T) {
	c, _ := newHistory(t)
	const initial = "{\r\n\t\"z\": 1,\r\n\t\"enabledPlugins\": {\r\n\t\t\"a\": false\r\n\t}\r\n}\r\n"
	path := fixture(t, c.project.given, ".claude/settings.json", initial)
	done, err := c.Write(Edit{Verb: "set", Path: path, Key: "enabledPlugins.name@market", Value: "true"})
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(initial, "false", "false,\r\n\t\t\"name@market\": true", 1); readFile(t, path) != want {
		t.Errorf("got %q", readFile(t, path))
	}
	if readFile(t, done.Backup) != initial || done.Undo == "" || !strings.Contains(done.Backup, done.Undo) {
		t.Errorf("backup or undo: %+v", done)
	}
	log, err := c.Log("")
	if err != nil || len(log) != 2 || log[1].Source != "external" || log[0].Source != "wipnote" || !strings.HasSuffix(log[0].Message, "one hidden key") {
		t.Fatal(log, err)
	}
}

func TestWriteRefuses(t *testing.T) {
	c, _ := newHistory(t)
	for _, x := range []struct {
		file, body string
		edit       Edit
	}{
		{".claude/settings.json", "{", Edit{Verb: "set", Key: "x", Value: "1"}},
		{".claude/settings.json", `{"a":{"x":1,"x":2}}`, Edit{Verb: "set", Key: "y", Value: "2"}},
		{".claude/settings.json", "{}", Edit{Verb: "set", Key: "x", Value: `{"a":"\u003chidden: string>"}`}},
		{".claude/settings.json", "{}", Edit{Verb: "set", Key: "x", Value: "oops"}},
		{".claude/settings.json", "{}", Edit{Verb: "set", Key: "x", Value: "1 2"}},
		{".claude/settings.json", "{}", Edit{Verb: "other", Key: "x", Value: "1"}},
		{".claude/settings.json", "{}", Edit{Verb: "delete"}},
		{"outside.json", "{}", Edit{Verb: "set", Key: "x", Value: "1"}},
		{".claude.json", "{}", Edit{Verb: "set", Key: "mcpServersExtra.x", Value: "1"}},
		{".claude/agents/a.md", "text", Edit{Verb: "create", Value: "new"}},
		{".claude/agents/a.md", "text", Edit{Verb: "replace", Value: "token=CANARY"}},
		{".claude/hooks/a.sh", "text", Edit{Verb: "replace", Value: "new"}},
	} {
		path := fixture(t, c.home.given, x.file, x.body)
		x.edit.Path = path
		if _, err := c.Write(x.edit); err == nil || strings.Contains(err.Error(), "CANARY") {
			t.Errorf("%s %+v: %v", x.file, x.edit, err)
		}
		if readFile(t, path) != x.body {
			t.Errorf("%s changed", x.file)
		}
	}
	if _, err := c.Write(Edit{Verb: "create", Path: "other.md", Value: "new"}); err == nil {
		t.Error("created a file outside the known folders")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	home, project := homes(t)
	c, err := New(home, project)
	if err != nil {
		t.Fatal(err)
	}
	path := fixture(t, project, ".mcp.json", `{}`)
	done, err := c.Write(Edit{Verb: "set", Path: path, Key: "mcpServers.a", Value: `{"env":{"A":"CANARY"}}`, DryRun: true})
	if err != nil || !strings.Contains(done.Diff, `"A"`) || strings.Contains(done.Diff, "CANARY") {
		t.Error(done, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".wipnote")); !os.IsNotExist(err) || readFile(t, path) != "{}" {
		t.Error("a dry run wrote something")
	}
}

func TestEditJSONLayout(t *testing.T) {
	for _, c := range []struct{ verb, key, body, want string }{
		{"add", "permissions.deny", "{\n  \"x\": 1\n}", "{\n  \"x\": 1,\n  \"permissions\": {\n    \"deny\": [1]\n  }\n}"},
		{"set", "x.y", "{\n  \"x\": {}\n}", "{\n  \"x\": {\n    \"y\": 1\n  }\n}"},
		{"set", "x", `{"a": 0, "b": 1}`, `{"a": 0, "b": 1, "x": 1}`},
		{"add", "a", `{"a": [1]}`, `{"a": [1]}`},
		{"remove", "a", `{"a": [2, 1]}`, `{"a": [2]}`},
		{"unset", "/a~1b", `{"a/b": 1, "c": 2}`, `{"c": 2}`},
	} {
		if got, _, err := editJSON([]byte(c.body), c.verb, c.key, "1"); err != nil || string(got) != c.want {
			t.Errorf("%s %s: %q (%v)", c.verb, c.key, got, err)
		}
	}
}

func rolledBack(t *testing.T, name, old, live string) (string, error) {
	t.Helper()
	c, _ := newHistory(t)
	path := fixture(t, c.home.given, name, old)
	if saved, err := c.Save(); err != nil || len(saved.Skipped) > 0 {
		t.Fatal(saved, err)
	}
	fixture(t, c.home.given, name, live)
	_, err := c.Rollback("HEAD", path, false)
	if err != nil && readFile(t, path) != live {
		t.Error("a refused rollback changed the file")
	}
	return readFile(t, path), err
}

func TestRollbackKeepsHiddenValuesAndOtherKeys(t *testing.T) {
	const live = "{\"numbers\": [1,  2],\n \"mcpServers\": {\"a\":{\"command\":\"run\",\"timeout\":2,\"env\":{\"A\":\"fresh\"}}}, \"projects\": {\"p\": 1.0}}"
	got, err := rolledBack(t, ".claude.json", `{"mcpServers":{"a":{"command":"run","timeout":1,"env":{"A":"stale"}}}}`, live)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\"numbers\": [1,  2]", `"projects": {"p": 1.0}`, `"fresh"`, `"timeout":1,`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestRollbackRefusesToGuess(t *testing.T) {
	server := func(s string) string { return `{"mcpServers":{"a":` + s + `}}` }
	for name, c := range map[string]struct{ old, live, want string }{
		"credential goes to an old address": {`{"url":"https://old.example","headers":{"A":"1"}}`, `{"url":"https://new.example","headers":{"A":"2"}}`, "a.url"},
		"credential goes to an old type":    {`{"type":"sse","env":{"A":"1"}}`, `{"type":"http","env":{"A":"2"}}`, "a.type"},
		"live value was never saved":        {`{}`, `{"env":{"A":"2"}}`, "a.env"},
		"saved value is gone":               {`{"env":{"A":"1"}}`, `{}`, "a.env"},
		"hidden list has another length":    {`{"args":["--token","x"]}`, `{"args":["--token","x","y"]}`, "a.args"},
	} {
		if _, err := rolledBack(t, ".claude.json", server(c.old), server(c.live)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRollbackText(t *testing.T) {
	const file, saved = ".claude/agents/a.md", "old [x](https://example.org/a)\n~/.claude/x\n"
	if got, err := rolledBack(t, file, saved, "new\n"); err != nil || got != saved {
		t.Errorf("got %q %v", got, err)
	}
	if _, err := rolledBack(t, file, "see https://example.org/a#b\n", "nothing\n"); err == nil {
		t.Error("wrote a cut URL")
	}
}

func TestWhy(t *testing.T) {
	c, _ := newHistory(t)
	fixture(t, c.home.given, ".claude/settings.json", `{"permissions":{"allow":["mcp__art__put","mcp__art__put_extra"],"deny":["Bash(git push *)","Bash(curl -u a:CANARY *)","Read(*)"]}}`)
	path := fixture(t, c.project.given, ".claude/settings.local.json", `{"permissions":{"deny":["mcp__art__*"],"ask":["mcp__arts__*"]}}`)
	for tool, want := range map[string]Explanation{
		"mcp__art__put": {Denied: true}, "Bash": {Limited: true}, "Read": {Denied: true}, "Write": {},
	} {
		got, err := c.Why(tool)
		if err != nil || got.Denied != want.Denied || got.Limited != want.Limited || (got.Restore != "") != (want.Denied || want.Limited) {
			t.Errorf("%s: %+v %v", tool, got, err)
		}
		if strings.Contains(got.Restore, "CANARY") {
			t.Error("the explanation holds a secret")
		}
	}
	if got, _ := c.Why("mcp__art__put"); len(got.Matches) != 2 || got.Matches[1].Path != path {
		t.Errorf("%+v", got.Matches)
	}
}
