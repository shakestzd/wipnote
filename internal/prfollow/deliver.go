package prfollow

import (
	"context"
	"errors"
	"slices"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// resume delivers the fixes that an earlier follow checked for this head and did
// not push. It says whether there was one.
func (f *follower) resume(ctx context.Context, pr PullRequest, findings []gitwatch.Finding) (again bool, err error) {
	for _, finding := range findings {
		pr.Head = f.head // after a push, the other fixes are for an old head
		left := f.memory.unpushed(finding)
		if left.Commit == "" || outdated(left.madeFor, pr, findings) != "" {
			continue
		}
		commit := left.Commit
		title := oneLine(finding.Title)
		if ours, err := f.Git.Checked(ctx, commit); err != nil {
			return again, err
		} else if !ours {
			f.Say("the fix " + short(commit) + " is not marked as checked in this clone, so it is not pushed: " + title)
			continue
		}
		again = true
		f.Say("an earlier follow did not push its fix " + short(commit) + ", so it is checked again: " + title)
		f.last = attempt{finding: finding.ID, version: finding.Version, commit: commit}
		reasons, err := f.redeliver(ctx, pr, finding, commit)
		if err := f.outcome(finding, reasons, err); err != nil {
			return again, err
		}
	}
	return again, nil
}

// redeliver delivers commit as if a worker had just made it. The commits that
// may fold can be fewer now, and those before them must still be in it.
func (f *follower) redeliver(ctx context.Context, pr PullRequest, finding gitwatch.Finding, commit string) ([]string, error) {
	in, err := f.prepare(ctx, pr, finding)
	if err != nil {
		return nil, err
	}
	kept, err := f.Git.must(ctx, "merge-base", in.own, f.head)
	if err != nil {
		return nil, err
	}
	if ok, err := f.Git.Contains(ctx, commit, kept); err != nil {
		return nil, err
	} else if !ok {
		return f.reject(ctx, commit, []string{"it folds into a commit that must stay as it is now"}, nil)
	}
	in.base = "" // judged against none yet
	if err := f.Git.Fresh(ctx, commit); err != nil {
		return nil, err
	}
	return f.deliver(ctx, in, commit)
}

// deliver pushes commit when the pull request still needs it, or returns the
// reasons against that. The world went on while the worker worked, so it judges
// the commit against the base as it is now and then reads the pull request. That
// read comes after the fetch, which can take long while a person reviews.
func (f *follower) deliver(ctx context.Context, in briefInput, commit string) ([]string, error) {
	for {
		base, err := f.openBase(ctx, in.pr.Base, commit)
		if err != nil {
			return nil, err
		}
		if base != in.base {
			in.base = base
			if err := f.leavesAChange(ctx, base, commit); err != nil {
				return nil, err
			}
			if reasons, err := f.judge(ctx, base, commit); err != nil || len(reasons) > 0 {
				return f.reject(ctx, commit, reasons, err)
			}
		}
		if wanted, reasons, err := f.wanted(ctx, in, commit); err != nil || !wanted {
			return f.reject(ctx, commit, reasons, err)
		}
		// One try only: after a failed one the read is old, so all starts over.
		if now, err := f.Git.Fetch(ctx, in.pr.Base); err == nil && now == base {
			return nil, f.publish(ctx, in, commit)
		}
	}
}

// wanted reads the pull request and says whether commit may still go there, with
// the reasons for the next attempt when it may not.
func (f *follower) wanted(ctx context.Context, in briefInput, commit string) (bool, []string, error) {
	pr, findings, err := f.read(ctx)
	if err != nil {
		return false, nil, err
	}
	if pr.Head != f.head {
		return false, nil, f.otherWriter(pr.Head, commit)
	}
	if err := pr.Pushable(); err != nil {
		return false, nil, stop(StopBranch, "%s. The fix is commit %s", err, commit)
	}
	if why := outdated(fixOf(in.pr, in.finding), pr, findings); why != "" {
		f.Say("not pushed: " + why + " since the worker started: " + oneLine(in.finding.Title))
		f.last = attempt{}
		return false, nil, nil
	}
	if pr.Keep == "" {
		return true, nil, nil
	}
	onTop, err := f.Git.Contains(ctx, commit, f.head)
	if err != nil || onTop {
		return onTop, nil, err
	}
	return false, []string{pr.Keep + ", so commit " + f.head + " must stay as it is"}, nil
}

// reject returns the reasons against commit, and takes its mark away: it is not
// needed any more, or the next attempt makes another one.
func (f *follower) reject(ctx context.Context, commit string, reasons []string, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	return reasons, f.Git.Unmark(ctx, commit)
}

// publish pushes commit and records that.
func (f *follower) publish(ctx context.Context, in briefInput, commit string) error {
	pushed := "pushed " + short(commit)
	if onTop, err := f.Git.Contains(ctx, commit, f.head); err != nil {
		return err
	} else if !onTop {
		pushed += " in place of " + short(f.head)
	}
	if f.late() {
		return TimedOut
	}
	if err := f.push(ctx, in.pr.Branch, commit); err != nil {
		return err
	}
	now := f.Clock.Now()
	f.replaced, f.head, f.pushedAt = f.head, commit, now
	delete(f.memory.tried, in.finding.ID)
	f.quiet, f.last = now.Add(gitwatch.DefaultNoChecksGrace), attempt{}
	f.Say(pushed + " for: " + oneLine(in.finding.Title))
	e := newEntry(f.memory.pr, EventPushed, in.finding)
	e.Commit = commit
	if err := f.record(e); err != nil {
		return err
	}
	return f.Git.Unmark(ctx, commit)
}

// outdated says what a fix was made for that is not so any more, or "". A running
// follow asks it before a push, and a new one about the fix that an earlier left.
func outdated(made madeFor, pr PullRequest, findings []gitwatch.Finding) string {
	switch {
	case !slices.ContainsFunc(findings, func(f gitwatch.Finding) bool {
		now := fixOf(pr, f)
		return now.ID == made.ID && now.Version == made.Version && f.Trusted
	}):
		return "the finding is closed or changed"
	case noteWord(pr.Base) != made.Base: // the commit was checked against the other one
		return "the pull request has another base branch"
	case pr.Head != made.Head:
		return "the pull request has another head"
	}
	return ""
}

// push pushes commit. A push that reports an error can still have arrived, so
// the repository says what happened, also when the time limit or Ctrl-C ended it.
func (f *follower) push(ctx context.Context, branch, commit string) error {
	pushErr := f.Git.Push(ctx, branch, commit, f.head)
	if pushErr == nil || errors.Is(pushErr, ErrRefused) {
		return pushErr
	}
	at, err := f.Git.Remote(f.after, branch)
	switch {
	case err != nil:
		return stop(StopPush, "it is not known whether %s arrived: %s. Run the follow again: it looks first", commit, oneLine(pushErr.Error()))
	case at == commit:
		return nil
	case at == f.head:
		return stop(StopPush, "the pull request is still at %s: %s. The fix is commit %s", short(at), oneLine(pushErr.Error()), commit)
	}
	return f.otherWriter(at, commit)
}
