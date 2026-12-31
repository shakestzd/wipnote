package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/core/delegationledger"
	"github.com/shakestzd/wipnote/internal/delegate/runstore"
	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// ghAnswer answers the origin reads for acme/widgets and every gh call with
// itself.
type ghAnswer struct {
	stdout string
	err    error
}

func (g ghAnswer) Run(_ context.Context, name string, _ ...string) ([]byte, []byte, int, error) {
	if name == "git" {
		return []byte("https://github.com/acme/widgets.git\n"), nil, 0, nil
	}
	return []byte(g.stdout), nil, 0, g.err
}

// listWorktreeRuns lists a project with two ended runs that each have a
// branch, and returns what list --all --json printed.
func listWorktreeRuns(t *testing.T, gh ghAnswer, secondBranch, resumedFrom string, cleaned bool) (rows []session.Row, stderr string) {
	t.Helper()
	dir := delegateSessionProject(t)
	store, err := runstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ledger := delegationledger.NewStore(dir + "/.wipnote")
	for i, id := range []string{"dlg-00112233445566", "dlg-00112233445577"} {
		branch, from := "delegate/w1", ""
		if i == 1 {
			branch, from = secondBranch, resumedFrom
		}
		start := time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)
		if !cleaned || i > 0 {
			rf, err := store.CreateRun(id)
			if err != nil {
				t.Fatal(err)
			}
			if err := rf.WriteStart(start); err != nil {
				t.Fatal(err)
			}
			if err := session.WriteInfo(rf, session.Info{Run: id, ResumedFrom: from, Worktree: dir + "/gone", Branch: branch}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := ledger.Open(delegationledger.Record{Started: start, ID: id, ResumedFrom: from, Mode: delegationledger.ModeInteractive, Harness: "claude"}); err != nil {
			t.Fatal(err)
		}
		if err := ledger.Close(id, delegationledger.CloseInfo{Ended: start.Add(time.Hour), Reason: delegationledger.EndStop}); err != nil {
			t.Fatal(err)
		}
	}
	old := delegateGHRunner
	delegateGHRunner = func(string) gitwatch.Runner { return gh }
	t.Cleanup(func() { delegateGHRunner = old })
	var out, errOut bytes.Buffer
	cmd := delegateCmd()
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"list", "--all", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out.String())
	}
	return rows, errOut.String()
}

func TestDelegateList_ShowsPullRequestState(t *testing.T) {
	pr := `{"nodes":[{"state":"OPEN","createdAt":"2026-01-03T00:00:00Z","reviewDecision":"APPROVED"}]}`
	rows, stderr := listWorktreeRuns(t, ghAnswer{stdout: `{"data":{"repository":{"b0":` + pr + `,"b1":` + pr + `}}}`}, "delegate/w2", "", false)
	if len(rows) != 2 || stderr != "" {
		t.Fatalf("rows %+v stderr %q", rows, stderr)
	}
	for _, r := range rows {
		if r.PR != session.PRApproved || r.Group != session.GroupLanding {
			t.Errorf("row %+v", r)
		}
	}
}

// With no answer from gh every row still prints with its state's own group,
// and stderr says once that pull requests were not read.
func TestDelegateList_PullRequestsNotRead(t *testing.T) {
	rows, stderr := listWorktreeRuns(t, ghAnswer{err: errors.New("gh not found")}, "delegate/w2", "", false)
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	for _, r := range rows {
		if r.PR != session.PRNone || r.Group != session.GroupResolved {
			t.Errorf("row %+v", r)
		}
	}
	if strings.Count(stderr, "pull request state was not read") != 1 || strings.Count(stderr, "\n") != 1 || !strings.Contains(stderr, "gh not found") {
		t.Errorf("stderr %q", stderr)
	}
}

func TestDelegatePRState(t *testing.T) {
	for _, c := range []struct {
		pr   gitwatch.BranchPR
		want session.PRState
	}{
		{gitwatch.BranchPR{State: "OPEN"}, session.PROpen},
		{gitwatch.BranchPR{State: "OPEN", ReviewDecision: "CHANGES_REQUESTED"}, session.PROpen},
		{gitwatch.BranchPR{State: "OPEN", ReviewDecision: "APPROVED"}, session.PRApproved},
		{gitwatch.BranchPR{State: "OPEN", ReviewDecision: "APPROVED", InMergeQueue: true}, session.PRQueued},
		{gitwatch.BranchPR{State: "MERGED", ReviewDecision: "APPROVED"}, session.PRMerged},
		{gitwatch.BranchPR{State: "CLOSED", ReviewDecision: "APPROVED"}, session.PRClosed},
	} {
		if got := delegatePRState(c.pr); got != c.want {
			t.Errorf("%+v: %q, want %q", c.pr, got, c.want)
		}
	}
}

func TestDelegateList_ReusedBranch(t *testing.T) {
	const merged = `{"state":"MERGED","createdAt":"2026-01-01T00:00:00Z"}`
	const closed = `{"state":"CLOSED","createdAt":"2026-01-02T00:00:00Z"}`
	const open = `{"state":"OPEN","createdAt":"2026-01-01T12:00:00Z"}`
	for _, tc := range []struct {
		name, nodes   string
		resume        bool
		first, second session.PRState
	}{
		{"new worker owns boundary", `{"state":"OPEN","createdAt":"2026-01-02T00:00:00Z"}`, false, session.PRNone, session.PROpen},
		{"resume does not end first window", `{"state":"OPEN","createdAt":"2026-01-03T00:00:00Z"}`, true, session.PROpen, session.PROpen},
		{"merged", merged, false, session.PRMerged, session.PRNone},
		{"closed", `{"state":"CLOSED","createdAt":"2026-01-01T12:00:00Z"}`, false, session.PRClosed, session.PRNone},
		{"open wins only when eligible", closed + "," + open, false, session.PROpen, session.PRClosed},
		{"resume keeps original", merged + "," + `{"state":"OPEN","createdAt":"2025-12-31T23:59:59Z"}`, true, session.PRMerged, session.PRMerged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from := ""
			if tc.resume {
				from = "dlg-00112233445566"
			}
			rows, stderr := listWorktreeRuns(t, ghAnswer{stdout: `{"data":{"repository":{"b0":{"nodes":[` + tc.nodes + `]}}}}`}, "delegate/w1", from, false)
			if len(rows) != 2 || stderr != "" {
				t.Fatalf("rows %+v stderr %q", rows, stderr)
			}
			for _, r := range rows {
				want := tc.first
				if r.Run == "dlg-00112233445577" {
					want = tc.second
				}
				if r.PR != want {
					t.Errorf("%s PR %q, want %q", r.Run, r.PR, want)
				}
			}
		})
	}
}

func TestDelegateList_CleanedResume(t *testing.T) {
	for _, tc := range []struct {
		name, parent, created string
		want                  session.PRState
	}{
		{"original folder gone", "dlg-00112233445566", "2026-01-01T12:00:00Z", session.PROpen},
		{"missing ledger parent", "dlg-00112233445588", "2026-01-03T00:00:00Z", session.PRNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gh := ghAnswer{stdout: `{"data":{"repository":{"b0":{"nodes":[{"state":"OPEN","createdAt":"` + tc.created + `"}]}}}}`}
			rows, stderr := listWorktreeRuns(t, gh, "delegate/w1", tc.parent, true)
			if len(rows) != 2 || stderr != "" {
				t.Fatalf("rows %+v stderr %q", rows, stderr)
			}
			if rows[1].PR != tc.want {
				t.Fatalf("second PR %q, want %q, stderr %q", rows[1].PR, tc.want, stderr)
			}
		})
	}
}

func TestDelegatePRStates_IncompleteBranch(t *testing.T) {
	gh := ghAnswer{stdout: `{"data":{"repository":{"b0":{"pageInfo":{"hasNextPage":true},"nodes":[{"state":"OPEN"}]},"b1":{"nodes":[{"state":"MERGED"}]}}}}`}
	got, err := delegatePRStates(gh, &bytes.Buffer{})(context.Background(), []string{"partial", "complete"})
	partial, exists := got["partial"]
	if err != nil || !exists || partial != nil || len(got["complete"]) != 1 {
		t.Fatalf("want unknown partial and complete merge, got %v err %v", got, err)
	}
}
