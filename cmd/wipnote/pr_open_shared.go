package main

import (
	"context"
	"slices"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// openPulls asks GitHub once for the open pull requests, and only when in has
// commits that another branch has too: they say whose those commits are.
func (p *prOpen) openPulls(ctx context.Context, in prready.Input) (out prready.OpenPulls) {
	if len(in.Branch.Stacked) == 0 || slices.Contains(in.Off, prready.RuleStacked) {
		return out
	}
	r := gitwatch.ExecRunner{Dir: p.top} // a read, so it gets the short time limit
	repo, _, err := gitwatch.OriginRepo(ctx, r)
	if err != nil {
		return prready.OpenPulls{Err: err}
	}
	out.List, out.Err = gitwatch.OpenPulls(ctx, r, repo)
	return out
}
