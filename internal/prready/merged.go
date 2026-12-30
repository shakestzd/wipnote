package prready

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/usage"
	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// Merged is the pull request that the first commits of a branch were merged
// with, under other commit names.
type Merged struct {
	gitwatch.MergedPull
	Commits int // how many of the branch are in it
}

// WithoutMerged returns the branch as Check is to judge it when one of pulls
// ends at a commit of it: without the commits that this pull request merged,
// which Merged then names. When none does, it returns b. Read's branch stays
// what a push publishes.
func WithoutMerged(ctx context.Context, r gitwatch.Runner, b Branch, pulls []gitwatch.MergedPull) (Branch, error) {
	last := -1 // of a stack of merged pull requests the one on top counts
	var pull gitwatch.MergedPull
	for _, p := range pulls {
		if i := slices.IndexFunc(b.Commits, func(c Commit) bool { return c.SHA == p.Head }); i > last {
			last, pull = i, p
		}
	}
	if last < 0 {
		return b, nil
	}
	g := &repo{ctx: ctx, r: r}
	merged := map[string]bool{}
	for _, sha := range strings.Fields(g.git("rev-list", b.BaseSHA+".."+pull.Head)) {
		merged[sha] = true
	}
	b.Merged = &Merged{pull, len(merged)}
	b.Commits = slices.DeleteFunc(slices.Clone(b.Commits), func(c Commit) bool { return merged[c.SHA] })
	for i := range b.Commits {
		c := &b.Commits[i]
		c.Rewrites = slices.DeleteFunc(slices.Clone(c.Rewrites), func(w Rewrite) bool { return merged[w.SHA] })
	}
	// A line is the branch's when neither the base nor the merged head has it.
	own := parsePatch(g.diff(slices.Concat([]string{pull.Head, b.Head}, notStore)...))
	b.Changelogs = nil
	g.readChangelogs(&b, inBoth(parsePatch(b.Patch), own))
	b.Stacked = nil
	g.readStacked(&b)
	return b, g.err
}

// mergedAlready gives the one finding for all the merged commits.
func mergedAlready(b Branch) []Finding {
	m := b.Merged
	if m == nil {
		return nil
	}
	return []Finding{{Reason: fmt.Sprintf("the first %d commits are merged already: pull request #%d ended at commit %s", m.Commits, m.Number, short(m.Head)),
		Fix: fmt.Sprintf("git fetch origin %s && git rebase --onto %s %s", usage.ShellQuote(b.BaseName), usage.ShellQuote(b.Base), m.Head), hits: about(m.Head)}}
}
