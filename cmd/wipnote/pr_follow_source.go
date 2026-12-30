package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prfollow"
)

// prSource reads what a pull request needs, as wipnote pr needs lists it.
type prSource struct {
	runner   gitwatch.Runner
	number   int
	reviewed bool // stays true once a person reviewed
}

// Read implements prfollow.Source. The pull request is read last. So a push
// at any moment before that shows, and its base branches are the newest.
func (s *prSource) Read(ctx context.Context) (prfollow.PullRequest, []gitwatch.Finding, error) {
	var none prfollow.PullRequest
	needs, err := gitwatch.BuildNeeds(ctx, s.runner, strconv.Itoa(s.number))
	if err != nil {
		return none, nil, err
	}
	if needs.PR == nil {
		return none, nil, errors.New(needs.Reason)
	}
	if state := needs.PR.State; state == "MERGED" || state == "CLOSED" {
		return prfollow.PullRequest{Number: s.number, State: state}, nil, nil // whatever the other reads say
	}
	if !s.reviewed {
		if s.reviewed, err = gitwatch.ReviewedByPerson(ctx, s.runner, *needs.PR); err != nil {
			return none, nil, err
		}
	}
	keep, notes := "a person reviewed", needs.Notes
	if !s.reviewed {
		if keep, err = s.shared(ctx, needs.PR.Branch); err != nil {
			return none, nil, err
		}
		if keep != "" {
			notes = append(notes, keep+", so a fix goes on top and nothing is folded")
		}
	}
	pull, err := gitwatch.FetchPull(ctx, s.runner, *needs.PR)
	if err != nil {
		return none, nil, err
	}
	pr := prPullRequest(pull)
	pr.Keep, pr.Pending = keep, needs.ChecksPending
	pr.Complete, pr.Notes = needs.Complete, strings.Join(notes, "; ")
	if pr.Complete && (needs.Head != pull.Head || needs.PR.Base != pull.Base) {
		pr.Complete, pr.Notes = false, "not complete: the head commit or the base branch moved during the read"
	}
	return pr, needs.Findings, nil
}

// shared says why the commits of branch may belong to another open pull request
// too, where a person may have reviewed them, or "". An answer that does not even
// list this pull request says nothing about others.
func (s *prSource) shared(ctx context.Context, branch string) (string, error) {
	const unknown = "GitHub does not say whether another open pull request has the branch "
	open, all, err := gitwatch.OpenBranchPRs(ctx, s.runner, branch)
	for tries := 1; err != nil && tries < gitwatch.MaxFailedReads; tries++ {
		open, all, err = gitwatch.OpenBranchPRs(ctx, s.runner, branch)
	}
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.Is(err, prfollow.ErrRefused):
		return "", err
	case err != nil:
		return unknown + branch + " (" + err.Error() + ")", nil
	case len(open) > 1:
		return fmt.Sprintf("the branch %s has several open pull requests: %v", branch, open), nil
	case !all || !slices.Contains(open, s.number):
		return unknown + branch, nil
	}
	return "", nil
}

func prPullRequest(p *gitwatch.Pull) prfollow.PullRequest {
	return prfollow.PullRequest{Number: p.Number, State: p.State, Branch: p.Branch, Base: p.Base, Default: p.Default, Head: p.Head}
}
