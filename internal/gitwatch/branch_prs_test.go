package gitwatch

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// branchPRsFake answers the origin reads for acme/widgets and any GraphQL
// call with answer.
type branchPRsFake struct {
	FakeRunner
	answer FakeResult
	gql    [][]string
}

func (f *branchPRsFake) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	if name == "gh" {
		f.gql = append(f.gql, args)
		return []byte(f.answer.Stdout), []byte(f.answer.Stderr), f.answer.Exit, f.answer.Err
	}
	return f.FakeRunner.Run(ctx, name, args...)
}

func newBranchPRsFake(answer FakeResult) *branchPRsFake {
	const git = "git --no-replace-objects remote get-url "
	origin := FakeResult{Stdout: "https://github.com/acme/widgets.git\n"}
	return &branchPRsFake{answer: answer, FakeRunner: FakeRunner{Results: map[string]FakeResult{
		git + "origin": origin, git + "--push --all origin": origin}}}
}

// One call preserves update order and skips forks and empty branches.
func TestFetchBranchPRs_OneCallForAllBranches(t *testing.T) {
	f := newBranchPRsFake(FakeResult{Stdout: `{"data":{"repository":{
		"b0":{"nodes":[{"state":"CLOSED"},{"state":"OPEN","reviewDecision":"APPROVED","isInMergeQueue":true}]},
		"b1":{"nodes":[{"state":"OPEN","isCrossRepository":true},{"state":"MERGED","reviewDecision":null}]},
		"b2":{"nodes":[]}}}}`})
	got, err := FetchBranchPRs(context.Background(), f, []string{"delegate/w1", `odd"name`, "none"})
	want := map[string][]BranchPR{
		"delegate/w1": {{State: "CLOSED"}, {State: "OPEN", ReviewDecision: "APPROVED", InMergeQueue: true}},
		`odd"name`:    {{State: "MERGED"}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v err %v, want %+v", got, err, want)
	}
	if len(f.gql) != 1 {
		t.Fatalf("%d gh calls, want 1", len(f.gql))
	}
	argv := strings.Join(f.gql[0], "\n")
	for _, part := range []string{
		"first:20,orderBy:{field:UPDATED_AT,direction:DESC}",
		"pageInfo{hasNextPage}", "nodes{createdAt state reviewDecision isInMergeQueue isCrossRepository}",
		"owner=acme", "name=widgets", "-f\nb0=delegate/w1", "-f\nb1=odd\"name", "-f\nb2=none",
	} {
		if !strings.Contains(argv, part) {
			t.Errorf("argv lacks %q:\n%s", part, argv)
		}
	}
}

func TestFetchBranchPRs_NoBranchAsksNothing(t *testing.T) {
	f := newBranchPRsFake(FakeResult{})
	if got, err := FetchBranchPRs(context.Background(), f, nil); err != nil || len(got) != 0 || len(f.gql)+len(f.Calls) != 0 {
		t.Fatalf("got %v err %v calls %v", got, err, f.Calls)
	}
}

// A partial or refused answer is an error, never "no pull request".
func TestFetchBranchPRs_Errors(t *testing.T) {
	for name, answer := range map[string]FakeResult{
		"signed out": {Exit: 4, Stderr: "To get started with GitHub CLI, please run:  gh auth login"},
		"no gh":      {Err: ErrNotAvailable},
	} {
		if _, err := FetchBranchPRs(context.Background(), newBranchPRsFake(answer), []string{"b"}); !errors.Is(err, ErrNotAvailable) {
			t.Errorf("%s: err %v", name, err)
		}
	}
	for name, out := range map[string]string{
		"partial":       `{"data":{"repository":{"b0":null}},"errors":[{"message":"timed out"}]}`,
		"no repository": `{"data":{"repository":null}}`,
		"no branch":     `{"data":{"repository":{}}}`,
	} {
		if got, err := FetchBranchPRs(context.Background(), newBranchPRsFake(FakeResult{Stdout: out}), []string{"b"}); err == nil {
			t.Errorf("%s: no error, got %v", name, got)
		}
	}
}

func TestFetchBranchPRs_IncompleteBranch(t *testing.T) {
	f := newBranchPRsFake(FakeResult{Stdout: `{"data":{"repository":{"b0":{"pageInfo":{"hasNextPage":true},"nodes":[{"state":"MERGED"}]},"b1":{"pageInfo":{"hasNextPage":false},"nodes":[{"state":"OPEN"}]}}}}`})
	got, err := FetchBranchPRs(context.Background(), f, []string{"partial", "complete"})
	want := map[string][]BranchPR{"partial": nil, "complete": {{State: "OPEN"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v err %v, want %+v", got, err, want)
	}
}
