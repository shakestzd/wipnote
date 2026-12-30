package gitwatch

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const pullArgv = "gh api repos/acme/widgets/pulls/42"

func TestFetchPull(t *testing.T) {
	const answer = `{"title":"T","state":"open","merged":false,"html_url":"https://github.com/acme/widgets/pull/42",
		"head":{"ref":"feat/x","sha":"abc","repo":{"full_name":"acme/widgets"}},
		"base":{"ref":"next","repo":{"full_name":"acme/widgets","clone_url":"https://github.com/acme/widgets.git","default_branch":"main"}}}`
	read := func(answer FakeResult) (*Pull, error) {
		return FetchPull(context.Background(), &FakeRunner{Results: map[string]FakeResult{pullArgv: answer}},
			PR{Number: 42, URL: "https://github.com/acme/widgets/pull/42"})
	}
	want := Pull{PR: PR{Number: 42, Title: "T", Branch: "feat/x", Base: "next", State: "OPEN", URL: "https://github.com/acme/widgets/pull/42"},
		Head: "abc", Default: "main", CloneURL: "https://github.com/acme/widgets.git"}
	if got, err := read(FakeResult{Stdout: answer}); err != nil || *got != want {
		t.Errorf("%+v, %v", got, err)
	}
	merged := strings.Replace(answer, `"open","merged":false`, `"closed","merged":true`, 1)
	if got, err := read(FakeResult{Stdout: merged}); err != nil || got.State != "MERGED" {
		t.Errorf("merged: %+v, %v", got, err)
	}
	// A deleted fork has no repository at all.
	fork := strings.Replace(answer, `"repo":{"full_name":"acme/widgets"}}`, `"repo":null}`, 1)
	if got, err := read(FakeResult{Stdout: fork}); err != nil || !got.Fork {
		t.Errorf("fork: %+v, %v", got, err)
	}
	if _, err := read(FakeResult{Stdout: `{"message":"Not Found"}`, Exit: 1}); err == nil {
		t.Error("an answer without a head is an error")
	}
	if _, err := read(FakeResult{Stderr: "run gh auth login", Exit: 4}); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("signed out: %v", err)
	}
}

func TestReviewedByPerson(t *testing.T) {
	const bot, user, ghost = `{"author":{"__typename":"Bot","login":"b"}}`, `{"author":{"__typename":"User","login":"u"}}`, `{"author":null}`
	page := func(next, nodes string) FakeResult {
		return FakeResult{Stdout: `{"data":{"repository":{"pullRequest":{"reviews":{"pageInfo":{"hasNextPage":` + next + `,"endCursor":"R1"},"nodes":[` + nodes + `]}}}}}`}
	}
	for name, c := range map[string]struct {
		first, second FakeResult
		want, fails   bool
	}{
		"nobody":                    {first: page("false", "")},
		"a bot":                     {first: page("false", bot)},
		"a person after a bot":      {first: page("false", bot+","+user), want: true},
		"a person on the next page": {first: page("true", bot), second: page("false", user), want: true},
		"a deleted account":         {first: page("false", ghost), want: true},
		"no list of reviews":        {first: FakeResult{Stdout: strings.Replace(page("false", "").Stdout, `"nodes":[]`, `"x":0`, 1)}, fails: true},
		"no page data":              {first: FakeResult{Stdout: strings.Replace(page("false", "").Stdout, `"hasNextPage":false`, `"x":0`, 1)}, fails: true},
		"no pull request":           {first: FakeResult{Stdout: `{"data":{"repository":{}}}`}, fails: true},
		"a page is missing":         {first: page("true", bot), second: FakeResult{Stderr: "HTTP 502", Exit: 1}, fails: true},
	} {
		f := &FakeRunner{Results: map[string]FakeResult{
			pageArgv(prQueryArgs(ghRepo, 42, reviewersQuery), ""):   c.first,
			pageArgv(prQueryArgs(ghRepo, 42, reviewersQuery), "R1"): c.second,
		}}
		got, err := ReviewedByPerson(context.Background(), f, PR{Number: 42, URL: "https://github.com/acme/widgets/pull/42"})
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// Head serves pr follow, and pr needs does not print it.
func TestBuildNeeds_NamesTheHeadItDescribes(t *testing.T) {
	if n := buildNeeds(t, needsFake(t)); n.Head != headA {
		t.Errorf("head %q", n.Head)
	}
}
