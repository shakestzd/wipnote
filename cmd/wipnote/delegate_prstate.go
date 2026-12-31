package main

import (
	"context"
	"fmt"
	"io"

	"github.com/shakestzd/wipnote/internal/delegate/session"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// delegateGHRunner runs the pull request lookup of `delegate list` in a
// project's checkout. Tests swap it.
var delegateGHRunner = func(dir string) gitwatch.Runner { return gitwatch.ExecRunner{Dir: dir} }

// delegatePRStates is session.Deps.PRStates over GitHub. list calls it once,
// so a failure prints its one line on stderr here.
func delegatePRStates(r gitwatch.Runner, stderr io.Writer) func(context.Context, []string) (map[string][]session.PullRequest, error) {
	return func(ctx context.Context, branches []string) (map[string][]session.PullRequest, error) {
		prs, err := gitwatch.FetchBranchPRs(ctx, r, branches)
		if err != nil {
			fmt.Fprintf(stderr, "wipnote: pull request state was not read, so each group is from the run's state alone: %v\n", err)
			return nil, err
		}
		states := map[string][]session.PullRequest{}
		for branch, candidates := range prs {
			if candidates == nil {
				states[branch] = nil
				continue
			}
			for _, pr := range candidates {
				states[branch] = append(states[branch], session.PullRequest{State: delegatePRState(pr), CreatedAt: pr.CreatedAt})
			}
		}
		return states, nil
	}
}

// delegatePRState names a pull request's state the way run groups read it.
func delegatePRState(pr gitwatch.BranchPR) session.PRState {
	switch {
	case pr.State == "MERGED":
		return session.PRMerged
	case pr.State == "CLOSED":
		return session.PRClosed
	case pr.InMergeQueue:
		return session.PRQueued
	case pr.ReviewDecision == "APPROVED":
		return session.PRApproved
	}
	return session.PROpen
}
