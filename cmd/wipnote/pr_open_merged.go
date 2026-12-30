package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// skipMerged takes out of in the first commits of the branch when they are
// those of a merged pull request, so that one finding stands for all of them.
// It asks GitHub once, and only for a branch with findings. When that read
// fails, in stays as it is and a line says so.
func (p *prOpen) skipMerged(ctx context.Context, in *prready.Input) {
	if len(in.Branch.Commits) == 0 || slices.Contains(in.Off, prready.RuleStacked) || len(prready.Check(*in)) == 0 {
		return
	}
	branch, err := p.withoutMerged(ctx, in.Branch)
	if err != nil {
		fmt.Fprintf(p.out, "Not checked whether the first commits are merged already: %v\n", err)
		return
	}
	in.Branch = branch
}

func (p *prOpen) withoutMerged(ctx context.Context, b prready.Branch) (prready.Branch, error) {
	r := gitwatch.ExecRunner{Dir: p.top} // a read, so it gets the short time limit
	repo, _, err := gitwatch.OriginRepo(ctx, r)
	if err != nil {
		return b, err
	}
	pulls, err := gitwatch.MergedPulls(ctx, r, repo, b.BaseName, b.Commits[0].SHA)
	if err != nil {
		return b, err
	}
	return prready.WithoutMerged(ctx, r, b, pulls)
}
