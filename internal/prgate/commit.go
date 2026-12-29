package prgate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/core/hooks"
	"github.com/shakestzd/wipnote/core/worktree"
	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// unreadMessage stands in for a message that only the command itself shows.
const unreadMessage = "(the message is not known yet)"

// commit judges what the commit adds to the findings of the branch.
func (g *gate) commit() hooks.PRVerdict {
	name := g.line("branch", "--show-current")
	if name == "" || g.underWay() {
		return hooks.PRVerdict{}
	}
	if why := g.call.Commit.Unknown; why != "" {
		return g.unchecked(why)
	}
	base := worktree.DefaultBranch(g.ctx, g.git.Dir)
	if g.ctx.Err() != nil {
		return g.unread(g.ctx.Err())
	}
	if base == "" {
		if g.line("remote", "get-url", "origin") == "" {
			return hooks.PRVerdict{} // nothing to compare with, now or later
		}
		return g.unchecked("This clone has no copy of origin's default branch: git fetch origin")
	}
	if g.cleansMessage() {
		g.call.Commit.Message = nil
	}
	s := g.staging()
	old := g.rulesFor(s, name == base)
	now := old
	var err error
	old.Branch, now.Branch, err = prready.ReadStaged(g.ctx, g.git, base, name, s)
	if err != nil {
		return g.unread(err)
	}
	return g.judged(now.Branch, prready.Grown(prready.Check(old), prready.Check(now)))
}

// staging is the commit as prready makes it.
func (g *gate) staging() prready.Staging {
	take := g.call.Commit
	s := prready.Staging{Dir: g.call.Dir, All: take.All, Paths: take.Paths, Include: take.Include, Only: take.Only, Amend: take.Amend,
		Message: unreadMessage}
	switch {
	case take.Message != nil:
		s.Message = *take.Message
	case take.Amend: // the old one stands in, and brings no new finding
		s.Message = ""
	}
	for _, a := range take.Adds {
		if g.sameCheckout(a.Dir) {
			s.Adds = append(s.Adds, prready.Add(a))
		}
	}
	return s
}

// cleansMessage reports a setting with which git takes lines out of a message
// that the command gives. Which ones is git's to know.
func (g *gate) cleansMessage() bool {
	how := g.line("config", "commit.cleanup")
	return how == "strip" || how == "scissors"
}

// rulesFor are the rules that can judge the commit s.
func (g *gate) rulesFor(s prready.Staging, onBase bool) prready.Input {
	rules := g.rules.Without(prready.RuleSections, prready.RuleStacked)
	if g.call.Commit.Message == nil {
		rules = rules.Without(prready.RulePrefix, prready.RuleStructure)
	}
	if _, squash := prready.SquashTarget(s.Message); squash || g.call.Commit.Squash {
		rules = rules.TextOnly() // it goes into another commit before a push
	}
	if onBase { // no pull request: each commit stands alone
		rules = rules.Without(prready.RuleCommits, prready.RuleFile, prready.RuleFix, prready.RuleStructure)
	}
	return rules
}

// underWay reports a merge, rebase, cherry-pick or revert that has stopped for
// a person or an agent to go on with. Its commits are git's to shape.
func (g *gate) underWay() bool {
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply"} {
		path := g.line("rev-parse", "--path-format=absolute", "--git-path", name)
		if _, err := os.Stat(path); path == "" || err == nil { // unread, it may be under way
			return true
		}
	}
	return false
}

// sameCheckout reports whether dir is in the checkout that the call is for.
func (g *gate) sameCheckout(dir string) bool {
	top, err := gitwatch.Git(g.ctx, gitwatch.ExecRunner{Dir: dir}, "rev-parse", "--show-toplevel")
	return err == nil && filepath.Clean(strings.TrimSpace(top)) == filepath.Clean(g.git.Dir)
}

// judged turns findings into the verdict. Where the repository never
// force-pushes, one that only a rewrite of published commits fixes warns.
func (g *gate) judged(b prready.Branch, findings []prready.Finding) hooks.PRVerdict {
	var published []string
	var err error
	if b.NoForcePush && len(findings) > 0 {
		published, err = g.published(b)
	}
	var refuse, warn []prready.Finding
	for _, f := range findings {
		if slices.ContainsFunc(f.Touches, func(sha string) bool {
			return slices.Contains(published, sha) || err != nil && sha != b.Staged
		}) {
			warn = append(warn, f)
		} else {
			refuse = append(refuse, f)
		}
	}
	about := "about published commits. This repository never force-pushes, so do not rewrite them."
	if err != nil {
		about = "that a rewrite fixes. This repository never force-pushes, and the check could not read which commits are published."
	}
	return hooks.PRVerdict{Refuse: g.refusal(b.Name, refuse), Warn: g.warning(b.Name, about, warn)}
}

// published are the commits of the branch that origin has, as this clone last
// fetched them.
func (g *gate) published(b prready.Branch) ([]string, error) {
	ref := "refs/remotes/origin/" + b.Name
	known, err := gitwatch.Git(g.ctx, g.git, "for-each-ref", ref)
	if err != nil || known == "" {
		return nil, err
	}
	out, err := gitwatch.Git(g.ctx, g.git, "rev-list", b.BaseSHA+".."+ref)
	return strings.Fields(out), err
}
