package config

import (
	"strings"
	"testing"
)

func TestNoSecretIsShown(t *testing.T) {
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
			cfg := newConfig(t)
			root := cfg.home.given
			if c.scope == "project" {
				root = cfg.project.given
			}
			path := fixture(t, root, c.path, c.body)
			out, err := cfg.Show(path)
			if text := shown(cfg, path); strings.Contains(text, "CANARY") {
				t.Errorf("show holds the secret:\n%s", text)
			}
			if strings.HasSuffix(c.path, ".json") && err != nil {
				t.Errorf("a JSON file is shown with the value hidden, got error %v", err)
			}
			if strings.HasSuffix(c.path, ".md") && (err == nil || !strings.Contains(err.Error(), path+":")) {
				t.Errorf("the message must name the file and the line, got %q %v", out, err)
			}
		})
	}
}
