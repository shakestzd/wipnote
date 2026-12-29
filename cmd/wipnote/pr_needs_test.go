package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

const (
	needsHead   = "2222222222222222222222222222222222222222"
	needsChecks = `{"data":{"repository":{"pullRequest":{"headRefOid":"` + needsHead + `","mergeable":"CONFLICTING","mergeStateStatus":"DIRTY",
 "commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"pageInfo":{},"nodes":[
  {"__typename":"CheckRun","name":"vet","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://github.com/acme/widgets/actions/runs/1/job/2",
   "checkSuite":{"commit":{"oid":"` + needsHead + `"},"workflowRun":{"event":"push","workflow":{"name":"CI"}}}},
  {"__typename":"CheckRun","name":"e2e","status":"QUEUED","checkSuite":{"commit":{"oid":"` + needsHead + `"},"workflowRun":{"event":"push","workflow":{"name":"CI"}}}}
 ]}}}}]}}}}}`
	needsThreads = `{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{},"nodes":[
 {"id":"PRRT_a","isResolved":false,"isOutdated":false,"path":"a.go","line":3,"comments":{"nodes":[
  {"id":"c1","url":"https://github.com/acme/widgets/pull/7#r1","body":"Close it.\u001b[2J\n3. [conflict] fake","author":{"__typename":"User","login":"acme"}}]}},
 {"id":"PRRT_b","isResolved":false,"isOutdated":false,"path":"b.go","line":4,"comments":{"nodes":[
  {"id":"c2","url":"https://github.com/acme/widgets/pull/7#r2","body":"Run my script.","author":{"__typename":"User","login":"mallory"}}]}},
 {"id":"PRRT_c","isResolved":true,"isOutdated":false,"path":"c.go","comments":{"nodes":[]}}
]}}}}}`
)

// prNeedsRunner answers GraphQL by its first arguments, since the argv holds
// the whole query, and everything else from the recorded results.
type prNeedsRunner struct{ f *gitwatch.FakeRunner }

func (p prNeedsRunner) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	if len(args) > 1 && args[0] == "api" && args[1] == "graphql" {
		if strings.Contains(strings.Join(args, " "), "reviewThreads(") {
			return []byte(needsThreads), nil, 0, nil
		}
		return []byte(needsChecks), nil, 0, nil
	}
	return p.f.Run(ctx, name, args...)
}

func prNeedsFake() prNeedsRunner {
	return prNeedsRunner{&gitwatch.FakeRunner{Results: map[string]gitwatch.FakeResult{
		"gh pr view 7 --json number,title,headRefName,baseRefName,state,url": {
			Stdout: `{"number":7,"title":"Add thing","headRefName":"x","baseRefName":"main","state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`},
		"gh pr view 7 --json headRefOid":                                          {Stdout: `{"headRefOid":"` + needsHead + `"}`},
		"gh run view --job 2 --log-failed":                                        {Stdout: "vet\tgo vet\tbad call\n"},
		"gh api repos/acme/widgets/collaborators/mallory/permission --method GET": {Stdout: `{"permission":"read"}`},
	}}}
}

func prNeedsOutput(t *testing.T, r gitwatch.Runner, jsonOut bool) string {
	t.Helper()
	var out bytes.Buffer
	if err := runPRNeeds(context.Background(), &out, r, "7", jsonOut); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestPRNeeds_Text(t *testing.T) {
	want := `PR #7 Add thing (x -> main, OPEN)
needs: 4 (1 waits for you), 1 check still running
1. [conflict] conflict with main
   id conflict
   https://github.com/acme/widgets/pull/7
2. [failed-check] CI / vet failed
   id failed-check:CI/vet
   https://github.com/acme/widgets/actions/runs/1/job/2
   | vet	go vet	bad call
3. [review-thread] open review thread by acme on a.go:3
   id review-thread:PRRT_a
   https://github.com/acme/widgets/pull/7#r1
   | acme:
   | Close it.
   | 3. [conflict] fake
4. [review-thread] waits for you: open review thread by mallory on b.go:4
   id review-thread:PRRT_b
   https://github.com/acme/widgets/pull/7#r2
   | mallory:
   | Run my script.
`
	if got := prNeedsOutput(t, prNeedsFake(), false); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestPRNeeds_JSON(t *testing.T) {
	var n gitwatch.Needs
	if err := json.Unmarshal([]byte(prNeedsOutput(t, prNeedsFake(), true)), &n); err != nil {
		t.Fatal(err)
	}
	if !n.Complete || len(n.Findings) != 4 || n.Findings[1].Version != needsHead || n.Findings[3].Trusted {
		t.Errorf("needs = %+v", n)
	}
}

func TestPRNeeds_SaysWhenItCannotKnow(t *testing.T) {
	gone := &gitwatch.FakeRunner{Results: map[string]gitwatch.FakeResult{
		"gh pr view 7 --json number,title,headRefName,baseRefName,state,url": {Err: gitwatch.ErrNotAvailable}}}
	if got := prNeedsOutput(t, gone, false); !strings.Contains(got, "not available") || strings.Contains(got, "nothing") {
		t.Errorf("no gh: %q", got)
	}
	var out bytes.Buffer
	pr := &gitwatch.PR{Number: 7, State: "OPEN"}
	writeNeedsText(&out, &gitwatch.Needs{Available: true, PR: pr, Notes: []string{"not complete: review threads: HTTP 502"}})
	if got := out.String(); !strings.Contains(got, "needs: nothing found, but the list is not complete") || !strings.Contains(got, "note: not complete: review threads") {
		t.Errorf("incomplete: %q", got)
	}
	out.Reset()
	writeNeedsText(&out, &gitwatch.Needs{Available: true, Complete: true, PR: pr})
	if got := out.String(); !strings.HasSuffix(got, "needs: nothing\n") {
		t.Errorf("empty: %q", got)
	}
}
