package config

import (
	"strings"
	"testing"
)

func TestHookTextIsNeverShown(t *testing.T) {
	c := newConfig(t)
	for _, root := range []folder{c.home, c.project} {
		path := fixture(t, root.given, ".claude/hooks/start.sh", "export SERVICE_URL=CANARY\n")
		if out := shown(c, path); strings.Contains(out, "CANARY") {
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
	out := shown(c, path)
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
func TestNoCommandTextIsShown(t *testing.T) {
	for name, c := range map[string]struct{ path, body string }{
		"server arguments": {".mcp.json", `{"mcpServers":{"a":{"command":"npx","args":["pkg","CANARY"]},"b":{"command":"run -b CANARY"}}}`},
		"rule":             {".claude/settings.json", `{"permissions":{"allow":["Bash(curl -b CANARY https://example.org)","Bash(curl --cookie 'a=CANARY' *)","Bash(X=CANARY run)","Bash(login -pCANARY)","Bash(x 'CANARY')"]}}`},
		"skill header":     {".claude/skills/a/SKILL.md", "---\nname: a\nhooks:\n  Stop:\n    - command: run CANARY\n---\ntext\n"},
		"json in markdown": {"CLAUDE.md", "Use this:\n\n```json\n{ \"env\": { \"SERVICE\": \"CANARY\" } }\n```\n"},
		"json as markdown": {".claude/rules/a.md", `{"service":"CANARY"}`},
		"single quotes":    {"AGENTS.md", "TOKEN='CANARY'\n"},
		"spaced value":     {"AGENTS.md", "password = \"CANARY\"\n"},
		"plain variable":   {"AGENTS.md", "PGPASSWORD=CANARY psql\n"},
		"cookie":           {"AGENTS.md", "curl -b CANARY https://example.org\n"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := newConfig(t)
			if out := shown(cfg, fixture(t, cfg.project.given, c.path, c.body)); strings.Contains(out, "CANARY") {
				t.Error(out)
			}
		})
	}
}

func TestPersonalFoldersAreNeverShown(t *testing.T) {
	for _, path := range []string{
		"/Volumes/Private/a.pdf", "/Users/ann/a", "/home/ann", "/mnt/disk/a", "/media/ann/a", "/private/tmp/a",
		`C:\Users\ann\a`, "C:/Users/ann", `\\Users\\ann`, "-v/Volumes/Work/a:/x", "%2FUsers%2Fann%2Fa", "~1Users~1ann~1a", "/home/runner/a",
	} {
		c := newConfig(t)
		doc := fixture(t, c.project.given, "CLAUDE.md", "one\nread "+path+" first\n")
		if out := shown(c, doc); strings.Contains(out, "read ") || !strings.Contains(out, "CLAUDE.md:2: names a private path") {
			t.Errorf("%s: %s", path, out)
		}
	}
	c := newConfig(t)
	doc := fixture(t, c.project.given, "CLAUDE.md", "see docs/media/logo.png and "+c.project.given+"/run.sh\n")
	if out := shown(c, doc); !strings.Contains(out, "docs/media/logo.png and <wipnote:project>/run.sh") {
		t.Errorf("a path inside the project was refused: %s", out)
	}
}
