package gitwatch

import (
	"context"
	"strings"
	"testing"
)

var ghRepo = repoRef{Host: "github.com", Owner: "acme", Name: "widgets"}

func permissionArgv(login string) string {
	return "gh " + strings.Join(permissionArgs(ghRepo, login), " ")
}

func TestTrust(t *testing.T) {
	f := &FakeRunner{Results: map[string]FakeResult{
		permissionArgv("writer"):  {Stdout: `{"permission":"write","role_name":"maintain"}`},
		permissionArgv("admin1"):  {Stdout: `{"permission":"admin"}`},
		permissionArgv("reader"):  {Stdout: `{"permission":"read","role_name":"triage"}`},
		permissionArgv("nobody"):  {Stdout: `{"permission":"none"}`},
		permissionArgv("hidden"):  {Stdout: `{"message":"Must have push access"}`, Stderr: "gh: HTTP 403", Exit: 1},
		permissionArgv("offline"): {Stderr: "connection refused", Exit: 1},
		// A person who took the bot's name.
		permissionArgv(reviewBot): {Stdout: `{"permission":"read"}`},
	}}
	cases := []struct {
		name   string
		author *rawAuthor
		want   bool
	}{
		{"the owner, in any letter case", &rawAuthor{"User", "Acme"}, true},
		{"write access", &rawAuthor{"User", "writer"}, true},
		{"admin access", &rawAuthor{"User", "admin1"}, true},
		{"read access", &rawAuthor{"User", "reader"}, false},
		{"no access", &rawAuthor{"User", "nobody"}, false},
		{"permission refused", &rawAuthor{"User", "hidden"}, false},
		{"permission not reachable", &rawAuthor{"User", "offline"}, false},
		{"the review bot", &rawAuthor{"Bot", reviewBot}, true},
		{"a person named like the bot", &rawAuthor{"User", reviewBot}, false},
		{"a bot with a similar name", &rawAuthor{"Bot", reviewBot + "s"}, false},
		{"a bot named like the owner", &rawAuthor{"Bot", "acme"}, false},
		{"a bot named like a writer", &rawAuthor{"Bot", "writer"}, false},
		{"an organization named like the owner", &rawAuthor{"Organization", "acme"}, false},
		{"a login that is a path", &rawAuthor{"User", "../../x"}, false},
		{"a deleted account", nil, false},
	}
	tr := newTrust(f, ghRepo)
	for _, c := range cases {
		if got := tr.trusts(context.Background(), c.author); got != c.want {
			t.Errorf("%s: trusted = %v, want %v", c.name, got, c.want)
		}
	}
	if len(tr.unread) != 2 || !strings.Contains(tr.unread[0], "hidden") || !strings.Contains(tr.unread[1], "offline") {
		t.Errorf("each unread permission is one note: %q", tr.unread)
	}
	for _, call := range f.Calls {
		if strings.Contains(call, "..") {
			t.Errorf("a login that is no login must not reach gh: %s", call)
		}
	}
}

func TestTrust_AsksOncePerPerson(t *testing.T) {
	f := &FakeRunner{Results: map[string]FakeResult{permissionArgv("writer"): {Stdout: `{"permission":"write"}`}}}
	tr := newTrust(f, ghRepo)
	for range 3 {
		tr.trusts(context.Background(), &rawAuthor{"User", "writer"})
		tr.trusts(context.Background(), &rawAuthor{"User", "gone"})
	}
	if len(f.Calls) != 2 || len(tr.unread) != 1 {
		t.Errorf("calls %q, notes %q", f.Calls, tr.unread)
	}
}
