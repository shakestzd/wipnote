package prfollow

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

func TestRepoKey(t *testing.T) {
	t.Parallel()
	for _, url := range []string{"https://github.com/o/r.git", "https://me:pw@github.com/O/R", "git@github.com:o/r.git", "ssh://git@github.com:22/o/r.git/", "github.com:o/r"} {
		if got := repoKey(url); got != "github.com/o/r" {
			t.Errorf("repoKey(%q) = %q", url, got)
		}
	}
	for _, url := range []string{"https://github.com/o/x.git", "https://github.com.evil.test/o/r", "https://github.com:8443/o/r", "git@evil.test:github.com/o/r",
		"file://github.com/o/r", "ext::sh -c github.com/o/r", "/srv/github.com/o/r"} {
		if repoKey(url) == "github.com/o/r" {
			t.Errorf("%q is taken for github.com/o/r", url)
		}
	}
}

func TestHost(t *testing.T) {
	t.Parallel()
	for url, want := range map[string]string{"https://me:pw@github.com:443/o/r": "github.com", "git@github.com:o/r": "github.com", "/srv/r.git": "", "file:///srv/r": ""} {
		if got := Host(url); got != want {
			t.Errorf("Host(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestDestinationIsThePullRequestsRepository(t *testing.T) {
	t.Parallel()
	const pr = "https://github.com/o/r.git"
	type testCase struct {
		config [][2]string
		url    string // empty: refused
		why    string
	}
	each(t, map[string]testCase{
		"https":           {[][2]string{{"remote.origin.url", "https://github.com/o/r"}}, "https://github.com/o/r", ""},
		"ssh":             {[][2]string{{"remote.origin.url", "git@github.com:o/r.git"}}, "git@github.com:o/r.git", ""},
		"push over ssh":   {[][2]string{{"remote.origin.url", pr}, {"url.git@github.com:.pushInsteadOf", "https://github.com/"}}, "git@github.com:o/r.git", ""},
		"another repo":    {[][2]string{{"remote.origin.url", "https://github.com/me/r.git"}}, "", "another repository"},
		"another pushurl": {[][2]string{{"remote.origin.url", pr}, {"remote.origin.pushurl", "/srv/r.git"}}, "", "another repository"},
		"two pushurls":    {[][2]string{{"remote.origin.pushurl", pr}, {"remote.origin.pushurl", "/srv/r.git"}}, "", "must have one push URL"},
		"rewritten twice": {[][2]string{{"remote.origin.url", "gh:o/r.git"}, {"url.https://github.com/.insteadOf", "gh:"}, {"url./srv/.pushInsteadOf", "https://github.com/"}}, "", "somewhere else"},
	}, func(t *testing.T, c testCase) {
		r := newRepo(t)
		r.git("remote", "remove", "origin")
		for _, kv := range c.config {
			r.git("config", "--add", kv[0], kv[1])
		}
		url, _, err := Destination(context.Background(), &Gate{Reads: gitwatch.ExecRunner{Dir: r.work}}, pr)
		if url != c.url || (err == nil) != (c.url != "") || err != nil && (!strings.Contains(err.Error(), c.why) || strings.Contains(err.Error(), "github.com") || strings.Contains(err.Error(), "/srv/")) {
			t.Errorf("%q, %v", url, err)
		}
	})
}

// Any remote counts: the worker can read them all.
func TestDestinationRefusesALoginInARemote(t *testing.T) {
	t.Parallel()
	const hidden = "invented1"
	long := "ghp_" + strings.Repeat("a", 36)
	each(t, map[string][2]string{
		"a name and a login":   {"remote.origin.url", "https://me:" + hidden + "@github.com/o/r"},
		"token as the user":    {"remote.two.url", "https://" + hidden + "@github.com/o/two"},
		"token in the query":   {"remote.two.pushurl", "https://example.test/o/two?x=" + hidden},
		"fragment":             {"remote.two.url", "https://example.test/o/two#" + hidden},
		"token in the path":    {"remote.two.url", "https://example.test/" + long + "/two"},
		"ssh with a login":     {"remote.two.url", "ssh://me:" + hidden + "@example.test/o/two"},
		"a URL as the name":    {"remote.https://example.test/two.url", "https://" + hidden + "@example.test/two"},
		"what a rule replaces": {"url.https://example.test/.insteadOf", "https://me:" + hidden + "@example.test/"},
		"a rule's replacement": {"url.https://me:" + hidden + "@github.com/.insteadOf", "gh:"},
	}, func(t *testing.T, kv [2]string) {
		r := newRepo(t)
		if kv[0] != "remote.origin.url" {
			r.git("remote", "set-url", "origin", "https://github.com/o/r")
		}
		r.git("config", kv[0], kv[1])
		_, _, err := Destination(context.Background(), &Gate{Reads: gitwatch.ExecRunner{Dir: r.work}}, "https://github.com/o/r.git")
		if err == nil || !strings.Contains(err.Error(), "has a URL with a login") || strings.Contains(err.Error(), hidden) || strings.Contains(err.Error(), "://") {
			t.Errorf("%v", err)
		}
	})
}

// A rewrite rule can join two harmless halves to a URL with a login.
func TestDestinationChecksTheURLsThatGitUses(t *testing.T) {
	t.Parallel()
	for _, rule := range []string{"insteadOf", "pushInsteadOf"} {
		r := newRepo(t)
		r.git("config", "url.https://me:."+rule, "gh:")
		r.git("config", "remote.two.url", "gh:invented1@example.test/o/two")
		_, _, err := Destination(context.Background(), &Gate{Reads: gitwatch.ExecRunner{Dir: r.work}}, r.origin)
		if err == nil || !strings.Contains(err.Error(), "the remote two has a URL with a login") || strings.Contains(err.Error(), "invented1") {
			t.Errorf("%s: %v", rule, err)
		}
	}
}

func TestDestinationListsTheRemotes(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.git("config", "remote.two.url", "ssh://me@example.test/two.git") // a user name alone is no login over ssh
	r.git("config", "remote.two.pushurl", "/srv/push.git")
	r.git("config", "remote.six.url", "gh:o/six")
	r.git("config", "url.https://github.com/.insteadOf", "gh:")
	_, remotes, err := Destination(context.Background(), &Gate{Reads: gitwatch.ExecRunner{Dir: r.work}}, filepath.Clean(r.origin))
	slices.Sort(remotes.Fetch)
	want := []string{r.origin, "/srv/push.git", "gh:o/six", "https://github.com/o/six", "ssh://me@example.test/two.git"}
	slices.Sort(want)
	if err != nil || !slices.Equal(slices.Compact(remotes.Fetch), want) || !slices.Equal(remotes.Push, []string{"/srv/push.git"}) {
		t.Errorf("%+v, %v", remotes, err)
	}
}
