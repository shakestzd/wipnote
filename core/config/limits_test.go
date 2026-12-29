package config

import (
	"strings"
	"testing"
)

func TestCommandShowsNoPartOfItself(t *testing.T) {
	c, _ := newHistory(t)
	path := fixture(t, c.home.given, ".claude/settings.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"TOKEN=abc/CANARY run"},{"type":"command","command":"CANARY"}]}]},"statusLine":{"command":"/x/CANARY a"}}`)
	mcp := fixture(t, c.project.given, ".mcp.json", `{"mcpServers":{"a":{"command":"TOKEN=abc/CANARY run"}}}`)
	for _, p := range []string{path, mcp} {
		if out := showAndSave(t, c, p); strings.Contains(out, "CANARY") || !strings.Contains(out, `"command": "<hidden: string>"`) {
			t.Error(out)
		}
	}
}

func TestVariableValuesInText(t *testing.T) {
	l := testLens()
	src, _ := sourceFor(projectScope, "CLAUDE.md")
	for _, s := range []string{
		"export -x REGION=CANARY", "export -- REGION=CANARY", "export A=$B REGION=CANARY", "export A REGION=CANARY", "export A=\"$B c\" REGION='CANARY'",
		"declare -x REGION=CANARY", "typeset -gx REGION=CANARY", "readonly REGION=CANARY", "local REGION=CANARY", "local -r REGION=CANARY",
		"env REGION=CANARY run", "env -i -u HOME REGION=CANARY run", "/usr/bin/env REGION=CANARY run", "env 'REGION=CANARY' run", "export \\\n  REGION=CANARY", "`export REGION+=CANARY`",
	} {
		if _, err := l.safe(src, []byte("a\n"+s+"\n")); err == nil || !strings.Contains(err.Error(), "env") {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{
		"export PATH=\"$HOME/.x:$PATH\"", "readonly X", "the local build uses GOFLAGS=-v", "the env file", "CGO_ENABLED=0 go build", "export A=\"\"", "an exported A=b",
	} {
		if _, err := l.safe(src, []byte(s)); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
}

func TestPrivateNamesIgnoreCase(t *testing.T) {
	l := newLens(folder{given: "/Users/zoemartin"}, folder{given: "/srv/Client/acme"}, false)
	for _, s := range []string{
		"/users/ZOEMARTIN/private-client/notes", "/USERS/ann/x", "/Home/ann/x", "/volumes/disk/x", "c:/USERS/ann", "ask ZoeMartin", "/SRV/client/ACME/x", "in /srv/Client/acme.", "-users-ann-x",
	} {
		if _, why := l.text(s); why == "" {
			t.Errorf("passed %q", s)
		}
	}
	l = newLens(folder{given: "/Users/zoemartin"}, folder{given: "/srv/Client/acme"}, true)
	for s, want := range map[string]string{
		"/srv/Client/acme/x":               projectMark + "/x",
		"in /srv/Client/acme.":             "in " + projectMark + ".",
		"/srv/Client/acme.old":             "/srv/Client/acme.old",
		"GET /users/:id and /api/users/me": "GET /users/:id and /api/users/me",
	} {
		if out, why := l.text(s); why != "" || out != want || l.expand(out) != s {
			t.Errorf("%q: %q %s", s, out, why)
		}
	}
	if _, why := l.text("/srv/client/ACME/x"); why == "" {
		t.Error("another spelling of the project cannot come back exactly, so it must not be stored")
	}
}

func TestTextRollbackRefusesACutURL(t *testing.T) {
	for _, c := range []struct{ old, live, line string }{
		{"one https://example.org/a?q=old\n", "x\nsee https://example.org/a?q=new*\n", ":2:"},
		{"one https://example.org/a?q=old*\n", "x\nsee https://example.org/a?q=new\n", ":2:"},
		{"one https://example.org/a?q=old\n", "x https://example.org/a?q=new\nhttps://example.org/a?q=other\n", ":1:"},
		{"one https://example.org/a?q=old*\n", "two https://example.org/a?q=new*\n", ":1:"},
	} {
		if got, err := rolledBack(t, ".claude/agents/a.md", c.old, c.live); err == nil || got != c.live || !strings.Contains(err.Error(), c.line) {
			t.Errorf("%q: got %q, error %v", c.live, got, err)
		}
	}
}

func TestWhyNamesThePlaceOfAHiddenRule(t *testing.T) {
	c, _ := newHistory(t)
	rule := "Read(" + c.project.given + "/src/**)"
	path := fixture(t, c.project.given, ".claude/settings.json", `{"permissions":{"deny":["Write","Bash(x --key CANARY)","`+rule+`"]}}`)
	got, err := c.Why("Bash")
	if err != nil || len(got.Matches) != 1 || got.Matches[0].Rule != "" || !strings.Contains(got.Restore, "rule 2 of permissions.deny in "+path) || strings.ContainsAny(got.Restore, "<") || strings.Contains(got.Restore, "CANARY") {
		t.Errorf("%+v %v", got, err)
	}
	if got, err = c.Why("Read"); err != nil || got.Matches[0].Rule != rule || !strings.Contains(got.Restore, rule) {
		t.Errorf("the rule must be spelled as in the file: %+v %v", got, err)
	}
}

// Why reads the same table of keys as Show.
func TestWhyFollowsTheTableOfKeys(t *testing.T) {
	permissions := safeKeys["settings"].fields["permissions"].fields
	permissions["later"] = each(list, rule{how: permission})
	t.Cleanup(func() { delete(permissions, "later") })
	c, _ := newHistory(t)
	fixture(t, c.project.given, ".claude/settings.json", `{"permissions":{"later":["Read"]}}`)
	if got, err := c.Why("Read"); err != nil || len(got.Matches) != 1 || got.Matches[0].List != "later" {
		t.Errorf("%+v %v", got, err)
	}
}

// Neither command is in the history, so the live one stays, together with the
// values that belong to it.
func TestRollbackKeepsTheLiveCommand(t *testing.T) {
	const live = `{"mcpServers":{"a":{"command":"new","env":{"A":"2"},"timeout":2}}}`
	got, err := rolledBack(t, ".claude.json", `{"mcpServers":{"a":{"command":"old","env":{"A":"1"},"timeout":1}}}`, live)
	if want := strings.Replace(live, `"timeout":2`, `"timeout":1`, 1); err != nil || got != want {
		t.Errorf("%s %v", got, err)
	}
}
