package gitwatch

import (
	"context"
	"strings"
	"testing"
)

type testPage struct {
	List *struct {
		PageInfo pageInfo `json:"pageInfo"`
		Nodes    []string `json:"nodes"`
	} `json:"list"`
}

// readTestPages reads the list that answers, keyed by cursor, hold.
func readTestPages(answers map[string]FakeResult) ([]string, error) {
	f := &FakeRunner{Results: map[string]FakeResult{}}
	for after, res := range answers {
		key := "gh api graphql -f query=q"
		if after != "" {
			key += " -f after=" + after
		}
		f.Results[key] = res
	}
	var got []string
	err := readPages(context.Background(), f, []string{"api", "graphql", "-f", "query=q"}, "", func(p *testPage) *pageInfo {
		if p.List == nil {
			return nil
		}
		got = append(got, p.List.Nodes...)
		return &p.List.PageInfo
	})
	return got, err
}

func TestReadPages(t *testing.T) {
	const (
		first  = `{"data":{"list":{"pageInfo":{"hasNextPage":true,"endCursor":"A"},"nodes":["1"]}}}`
		last   = `{"data":{"list":{"pageInfo":{"hasNextPage":false},"nodes":["2"]}}}`
		partly = `{"data":{"list":{"pageInfo":{"hasNextPage":true,"endCursor":"A"},"nodes":["1"]}},"errors":[{"message":"limit exceeded"}]}`
	)
	cases := []struct {
		name    string
		answers map[string]FakeResult
		got     string
		reason  string // "" is a complete list
	}{
		{"two pages", map[string]FakeResult{"": {Stdout: first}, "A": {Stdout: last}}, "1 2", ""},
		{"data beside an error, then a good page", map[string]FakeResult{"": {Stdout: partly, Exit: 1}, "A": {Stdout: last}}, "1 2", "limit exceeded"},
		{"an error on a later page", map[string]FakeResult{"": {Stdout: first}, "A": {Stdout: `{"data":{"list":null},"errors":[{"message":"limit exceeded"}]}`, Exit: 1}}, "1", "limit exceeded"},
		{"a list that is missing without an error", map[string]FakeResult{"": {Stdout: first}, "A": {Stdout: `{"data":{}}`}}, "1", "without this list"},
		{"an HTTP error with a JSON body", map[string]FakeResult{"": {Stdout: `{"message":"API rate limit exceeded"}`, Exit: 1}}, "", "API rate limit exceeded"},
		{"no answer", map[string]FakeResult{"": {Stderr: "HTTP 502", Exit: 1}}, "", "HTTP 502"},
		{"a cursor that comes back", map[string]FakeResult{"": {Stdout: first}, "A": {Stdout: first}}, "1 1", "same page"},
	}
	for _, c := range cases {
		got, err := readTestPages(c.answers)
		if strings.Join(got, " ") != c.got {
			t.Errorf("%s: got %q, want %q", c.name, got, c.got)
		}
		if (err == nil) != (c.reason == "") || err != nil && !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.reason)
		}
	}
}
