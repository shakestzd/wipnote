package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// prCheck judges the commits of a fix by the rules of wipnote pr open. It only
// runs git reads, in the follow's own worktree.
type prCheck struct {
	runner gitwatch.Runner
	branch string
	rules  prready.Input
}

func newPRCheck(place prFollowPlace, branch string) (prCheck, error) {
	rules, err := prready.NewInput(filepath.Dir(place.store), prready.Branch{})
	// The follow never changes the description.
	rules.Off = append(slices.Clone(rules.Off), prready.RuleSections)
	return prCheck{runner: gitwatch.ExecRunner{Dir: place.dir}, branch: branch, rules: rules}, err
}

// Reasons implements prfollow.Check.
func (c prCheck) Reasons(ctx context.Context, base, head, commit string) ([]string, error) {
	now, err := c.findings(ctx, base, commit)
	if err != nil {
		return nil, err
	}
	before, err := c.findings(ctx, base, head)
	if err != nil && !errors.Is(err, prready.ErrNoChange) {
		return nil, err
	}
	var reasons []string
	for _, f := range prready.Grown(before, now) {
		reasons = append(reasons, gitwatch.Mask(fmt.Sprintf("[%s] %s. Fix: %s", f.Rule, f.Reason, f.Fix)))
	}
	return reasons, nil
}

// Empty implements prfollow.Check.
func (c prCheck) Empty(ctx context.Context, base, commit string) (bool, error) {
	return prready.Empty(ctx, c.runner, base, commit)
}

// findings judges the commits that commit has and base lacks. They are there
// with prready.ErrNoChange too.
func (c prCheck) findings(ctx context.Context, base, commit string) ([]prready.Finding, error) {
	b, err := prready.ReadAt(ctx, c.runner, prready.Branch{Name: c.branch, Base: base, BaseSHA: base}, commit)
	if ctx.Err() != nil { // ReadAt can name another reason for it
		return nil, ctx.Err()
	}
	if err != nil && !errors.Is(err, prready.ErrNoChange) {
		return nil, fmt.Errorf("check commit %s: %w", commit, err)
	}
	b.Name = "" // it was public before, and no fix changes it
	in := c.rules
	in.Branch = b
	return prready.Check(in), err
}
