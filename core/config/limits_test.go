package config

import (
	"strings"
	"testing"
)

func TestCommandShowsNoPartOfItself(t *testing.T) {
	c := newConfig(t)
	path := fixture(t, c.home.given, ".claude/settings.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"TOKEN=abc/CANARY run"},{"type":"command","command":"CANARY"}]}]},"statusLine":{"command":"/x/CANARY a"}}`)
	mcp := fixture(t, c.project.given, ".mcp.json", `{"mcpServers":{"a":{"command":"TOKEN=abc/CANARY run"}}}`)
	for _, p := range []string{path, mcp} {
		if out := shown(c, p); strings.Contains(out, "CANARY") || !strings.Contains(out, `"command": "<hidden: string>"`) {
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
		"curl -H 'X-Any: CANARY' host", "curl --header=X-Any:CANARY host", `curl -H "X-Request-ID: CANARY"`,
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
		if out, why := l.text(s); why != "" || out != want {
			t.Errorf("%q: %q %s", s, out, why)
		}
	}
	if _, why := l.text("/srv/client/ACME/x"); why == "" {
		t.Error("another spelling of the project has no mark, so it must not be shown")
	}
}
