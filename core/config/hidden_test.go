package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// showAndSave returns everything the user or the history gets to see of path.
func showAndSave(t *testing.T, c Config, path string) string {
	t.Helper()
	shown, _ := c.Show(path)
	saved, err := c.Save()
	if err != nil {
		t.Fatal(err)
	}
	return string(shown) + strings.Join(saved.Skipped, "\n") + historyText(t, c.home.given)
}

func TestHookTextIsNeverShownOrStored(t *testing.T) {
	c, _ := newHistory(t)
	for _, root := range []folder{c.home, c.project} {
		path := fixture(t, root.given, ".claude/hooks/start.sh", "export SERVICE_URL=CANARY\n")
		if out := showAndSave(t, c, path); strings.Contains(out, "CANARY") || strings.Contains(out, "start.sh") {
			t.Errorf("content of a hook script: %s", out)
		}
		entries, err := c.List()
		found := false
		for _, e := range entries {
			found = found || e.Path == path && e.Kind == "hook" && e.Error == ""
		}
		if err != nil || !found {
			t.Errorf("%s is not listed: %+v %v", path, entries, err)
		}
	}
	path := fixture(t, c.home.given, ".claude/settings.json", `{"hooks":{"Stop":[{"matcher":"Bash|Edit","hooks":[
		{"type":"command","command":"curl -b CANARY https://example.org"},
		{"type":"command","command":"\"$CLAUDE_PROJECT_DIR\"/.claude/hooks/run.sh CANARY"},
		{"type":"command","command":"\"/work/CANARY dir/run.sh\""},
		{"type":"command","command":"CANARY=1 run"},
		{"type":"http","url":"https://CANARY.example.org/CANARY"}]}]},
		"statusLine":{"type":"command","command":"line.sh CANARY"}}`)
	out := showAndSave(t, c, path)
	if strings.Contains(out, "CANARY") {
		t.Errorf("text of a hook: %s", out)
	}
	for _, want := range []string{`"command": "<hidden: string>"`, `"Bash|Edit"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
}

// The faults of hook commands exist wherever a settings file holds a command.
func TestNoCommandTextIsShownOrStored(t *testing.T) {
	for name, c := range map[string]struct{ path, body string }{
		"server arguments": {".mcp.json", `{"mcpServers":{"a":{"command":"npx","args":["pkg","CANARY"]},"b":{"command":"run -b CANARY"}}}`},
		"rule":             {".claude/settings.json", `{"permissions":{"allow":["Bash(curl -b CANARY https://example.org)","Bash(curl --cookie 'a=CANARY' *)","Bash(X=CANARY run)","Bash(login -pCANARY)","Bash(x 'CANARY')"]}}`},
		"skill header":     {".claude/skills/a/SKILL.md", "---\nname: a\nhooks:\n  Stop:\n    - command: run CANARY\n---\ntext\n"},
		"json in markdown": {"CLAUDE.md", "Use this:\n\n```json\n{ \"env\": { \"SERVICE\": \"CANARY\" } }\n```\n"},
		"json as markdown": {".claude/rules/a.md", `{"service":"CANARY"}`},
		"single quotes":    {"AGENTS.md", "TOKEN='CANARY'\n"},
		"spaced value":     {"AGENTS.md", "password = \"CANARY\"\n"},
		"cookie":           {"AGENTS.md", "curl -b CANARY https://example.org\n"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, _ := newHistory(t)
			if out := showAndSave(t, cfg, fixture(t, cfg.project.given, c.path, c.body)); strings.Contains(out, "CANARY") {
				t.Error(out)
			}
		})
	}
}

func TestPersonalFoldersAreNeverStored(t *testing.T) {
	for _, path := range []string{
		"/Volumes/Private/a.pdf", "/Users/ann/a", "/home/ann", "/mnt/disk/a", "/media/ann/a", "/private/tmp/a",
		`C:\Users\ann\a`, "C:/Users/ann", `\\Users\\ann`, "-v/Volumes/Work/a:/x", "%2FUsers%2Fann%2Fa", "~1Users~1ann~1a", "/home/runner/a",
	} {
		c, _ := newHistory(t)
		doc := fixture(t, c.project.given, "CLAUDE.md", "one\nread "+path+" first\n")
		if out := showAndSave(t, c, doc); strings.Contains(out, "read ") || !strings.Contains(out, "CLAUDE.md:2: names a private path") {
			t.Errorf("%s: %s", path, out)
		}
	}
	c, _ := newHistory(t)
	doc := fixture(t, c.project.given, "CLAUDE.md", "see docs/media/logo.png and "+c.project.given+"/run.sh\n")
	if out := showAndSave(t, c, doc); !strings.Contains(out, "docs/media/logo.png and <wipnote:project>/run.sh") {
		t.Errorf("a path inside the project was refused: %s", out)
	}
}

func TestMessageNamesOnlySafeKeys(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/settings.json", `{}`)
	for key, want := range map[string]string{
		"/~1Users~1alice~1private":    "one hidden key",
		"env.CANARY_NAME":             "one hidden key",
		"unknownKey":                  "one hidden key",
		"/env/~1home~1alice":          "one hidden key",
		"model":                       "settings.json model",
		"permissions.defaultMode":     "settings.json permissions.defaultMode",
		"enabledPlugins.alice@market": "one hidden key",
	} {
		if _, err := c.Write(Edit{Verb: "set", Path: path, Key: key, Value: `"x"`}); err != nil {
			t.Fatal(err)
		}
		log, err := c.Log("")
		if err != nil || !strings.HasSuffix(log[0].Message, want) || strings.Contains(log[0].Message, "alice") {
			t.Errorf("%s: %q %v", key, log[0].Message, err)
		}
	}
	if out := historyText(t, c.home.given); strings.Contains(out, "~1Users") {
		t.Error(out)
	}
}

func TestTextRollbackKeepsAHiddenLivePart(t *testing.T) {
	const live = "hello\nsee https://example.org/?token=CANARY\n"
	got, err := rolledBack(t, ".claude/agents/a.md", "hello\n", live)
	if err == nil || got != live || !strings.Contains(err.Error(), ":2:") || strings.Contains(err.Error(), "CANARY") {
		t.Errorf("%q %v", got, err)
	}
}

func TestRollbackChangesOnlyTheLeaves(t *testing.T) {
	for _, c := range []struct{ old, live, want string }{
		{`{"permissions":{"deny":["Read"],"allow":["Write"]}}`, `{"permissions":{"deny":["Bash"],  "allow":[ "Write" ]}}`, `{"permissions":{"deny":["Read"],  "allow":[ "Write" ]}}`},
		{`{"permissions":{"deny":["A","C"]}}`, `{"permissions":{"deny":[ "A",  "B", "C" ]}}`, `{"permissions":{"deny":[ "A", "C" ]}}`},
		{`{"permissions":{"deny":["A","B","C"]}}`, `{"permissions":{"deny":["A", "C"]}}`, `{"permissions":{"deny":["A", "B", "C"]}}`},
		{`{"permissions":{"deny":["A"]}}`, `{"permissions":{"deny":[]}}`, `{"permissions":{"deny":["A"]}}`},
		{`{"model":"a","theme":"b"}`, "{\n  \"theme\": \"b\",\n  \"language\": \"c\"\n}\n", "{\n  \"theme\": \"b\",\n  \"model\": \"a\"\n}\n"},
	} {
		if got, err := rolledBack(t, ".claude/settings.json", c.old, c.live); err != nil || got != c.want {
			t.Errorf("got\n%s\nwant\n%s\n%v", got, c.want, err)
		}
	}
}

func TestRollbackOfADeletedFile(t *testing.T) {
	for _, c := range []struct{ name, path, body, want string }{
		{"complete", ".mcp.json", `{"mcpServers":{"a":{"url":"https://example.org/mcp"}}}`, ""},
		{"hidden parts", ".mcp.json", `{"mcpServers":{"a":{"env":{"NAME":"CANARY"},"args":["x"]}}}`, "mcpServers.a.args, mcpServers.a.env.NAME"},
		{"text", "CLAUDE.md", "text\n", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg, _ := newHistory(t)
			path := fixture(t, cfg.project.given, c.path, c.body)
			if _, err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			_, err := cfg.Rollback("HEAD", path, false)
			_, statErr := os.Stat(path)
			if c.want == "" && (err != nil || statErr != nil) {
				t.Error("not restored", err, statErr)
			}
			if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || statErr == nil) {
				t.Error("must refuse and name the keys", err, statErr)
			}
		})
	}
	c, _ := newHistory(t)
	path := fixture(t, c.home.given, ".claude.json", `{"numStartups":1,"mcpServers":{}}`)
	if _, err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Rollback("HEAD", path, false); err == nil {
		t.Error("a part of the state file came back as the whole")
	}
}

func TestWhyCallsTheWriterLikely(t *testing.T) {
	c, _ := newHistory(t)
	fixture(t, c.project.given, ".git/HEAD", "ref: refs/heads/main\n")
	fixture(t, c.project.given, ".git/objects/x", "")
	fixture(t, c.project.given, ".git/refs/x", "")
	fixture(t, c.project.given, ".git/info/exclude", economizerMarker+"\n")
	fixture(t, c.project.given, localSettings, `{"permissions":{"deny":["Read"]}}`)
	got, err := c.Why("Read")
	if err != nil || !strings.Contains(got.Matches[0].Writer, "likely") || !strings.Contains(got.Restore, "likely") || !strings.Contains(got.Restore, "Remove") {
		t.Errorf("%+v %v", got, err)
	}
}

func TestEmptyFileIsDeletedAndCreated(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.project.given, ".claude/rules/empty.md", "")
	if _, err := c.Save(); err != nil {
		t.Fatal(err)
	}
	done, err := c.Write(Edit{Verb: "delete", Path: path})
	if _, statErr := os.Stat(path); err != nil || !os.IsNotExist(statErr) || done.Backup == "" || strings.Contains(done.Diff, "hidden") {
		t.Errorf("delete: %+v %v %v", done, err, statErr)
	}
	if diff, err := c.Diff("HEAD~1"); err != nil || !strings.Contains(diff, "empty.md") {
		t.Errorf("diff misses the deletion: %q %v", diff, err)
	}
	if done, err = c.Write(Edit{Verb: "create", Path: path}); err != nil || strings.Contains(done.Diff, "hidden") {
		t.Errorf("create: %+v %v", done, err)
	}
	if _, err := os.Stat(filepath.Clean(path)); err != nil {
		t.Error(err)
	}
}
