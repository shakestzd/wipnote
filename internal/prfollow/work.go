package prfollow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/shakestzd/wipnote/internal/gitwatch"
	"github.com/shakestzd/wipnote/internal/prready"
)

// work sends one finding to a worker, in a new worktree at the pull request's
// head, and delivers what it committed.
func (f *follower) work(ctx context.Context, pr PullRequest, finding gitwatch.Finding) error {
	if f.last.finding != finding.ID || f.last.version != finding.Version {
		f.last = attempt{finding: finding.ID, version: finding.Version}
	}
	in, err := f.prepare(ctx, pr, finding)
	if err != nil {
		return err
	}
	if err := f.record(newEntry(f.memory.pr, EventAttempt, finding)); err != nil {
		return err
	}
	f.Say(fmt.Sprintf("worker %d of %d for: %s", f.memory.attempts(finding), maxAttempts, oneLine(finding.Title)))
	answer, err := f.Worker.Run(ctx, Task{Brief: brief(in), Session: f.last.session})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	f.last.session = answer.Session
	if err != nil {
		f.notPushed("the worker failed: " + err.Error())
		return nil
	}
	return f.settle(ctx, in, answer)
}

// prepare makes the worktree, and gathers what the brief needs.
func (f *follower) prepare(ctx context.Context, pr PullRequest, finding gitwatch.Finding) (briefInput, error) {
	in := briefInput{pr: pr, finding: finding, head: f.head, own: f.head, item: f.Item, rounds: f.memory.rounds(finding), reasons: f.last.reasons, commit: f.last.commit}
	head, err := f.fetch(ctx, pr.Branch)
	if err != nil {
		return in, err
	}
	if head != f.head {
		return in, f.otherWriter(head, "")
	}
	if in.base, err = f.openBase(ctx, pr.Base, ""); err != nil {
		return in, err
	}
	if err := f.Git.Fresh(ctx, f.head); err != nil {
		return in, err
	}
	merged, err := f.Git.HasMerge(ctx, in.base, f.head)
	if err == nil && !merged && pr.Keep == "" { // a fold would drop the merge
		in.own, err = f.Git.OwnAfter(ctx, in.base, f.head)
	}
	return in, err
}

// fetch gets a branch, and tries again when that fails.
func (f *follower) fetch(ctx context.Context, branch string) (commit string, err error) {
	err = Retry(ctx, f.Clock, f.Say, func() (err error) {
		commit, err = f.Git.Fetch(ctx, branch)
		return err
	})
	return commit, err
}

// openBase is the commit of the base branch now. It ends the follow when the
// pull request's head is already in there, also when GitHub does not say so
// yet. fix is our own commit that is then not pushed, or empty.
func (f *follower) openBase(ctx context.Context, branch, fix string) (string, error) {
	base, err := f.fetch(ctx, branch)
	if err != nil {
		return "", err
	}
	in, err := f.Git.Contains(ctx, base, f.head)
	if err == nil && in {
		err = stop(StopMerged, "%s already has %s, the head of the pull request.%s", branch, short(f.head), kept(fix))
	}
	return base, err
}

// kept names a fix that is not pushed when the follow ends.
func kept(fix string) string {
	if fix == "" {
		return ""
	}
	return " The fix was not pushed; it is commit " + fix + "."
}

// settle acts on a worker's answer.
func (f *follower) settle(ctx context.Context, in briefInput, answer Answer) error {
	switch answer.Verdict {
	case Fixed:
		commit, reasons, err := f.candidate(ctx, in)
		if err == nil && len(reasons) == 0 {
			reasons, err = f.deliver(ctx, in, commit)
		}
		return f.outcome(in.finding, reasons, err)
	case Wrong:
		return f.leave(EventWrong, in.finding, "the finding is wrong: "+answer.Reason)
	}
	f.notPushed("the answer did not end with its one result line")
	return nil
}

// outcome acts on how the check and the delivery of a fix ended.
func (f *follower) outcome(finding gitwatch.Finding, reasons []string, err error) error {
	switch {
	case errors.Is(err, errPerson):
		return f.leave(EventRefused, finding, err.Error())
	case err != nil:
		return err
	case len(reasons) > 0:
		f.notPushed(reasons...)
	}
	return nil
}

// leave gives the finding to the person.
func (f *follower) leave(event string, finding gitwatch.Finding, why string) error {
	f.Say("no fix is pushed: " + oneLine(why))
	f.memory.tried[finding.ID] = why
	f.last = attempt{}
	return f.record(newEntry(f.memory.pr, event, finding))
}

// notPushed keeps the reasons for the next attempt's brief.
func (f *follower) notPushed(reasons ...string) {
	why := "not pushed: " + oneLine(strings.Join(reasons, "; "))
	f.last.reasons, f.memory.tried[f.last.finding] = reasons, why
	f.Say(why)
}

// candidate is the one commit to push, or the reasons against it. The worker
// may only add commits on top of the head. Folding them in is done here.
func (f *follower) candidate(ctx context.Context, in briefInput) (commit string, reasons []string, err error) {
	head, clean, err := f.Git.Work(ctx)
	switch {
	case err != nil:
		return "", nil, err
	case head == f.head:
		return "", []string{"there is no commit"}, nil
	}
	f.last.commit = head
	if !clean {
		return "", []string{"the folder has changes that are not committed"}, nil
	}
	if ok, err := f.Git.Contains(ctx, head, f.head); err != nil || !ok {
		return "", []string{"commit " + f.head + " is no longer in the history. Only add commits on top of it"}, err
	}
	if merged, err := f.Git.HasMerge(ctx, f.head, head); err != nil {
		return "", nil, err
	} else if merged {
		return "", nil, fmt.Errorf("%w: there is a merge commit in %s", errPerson, head)
	}
	if same, err := f.Check.Empty(ctx, f.head, head); err != nil || same {
		return "", []string{"the work changes no file in the end"}, err
	}
	// Before the fold, which keeps the files: git drops a commit that is undone.
	if err := f.leavesAChange(ctx, in.base, head); err != nil {
		return "", nil, err
	}
	fold, err := f.toFold(ctx, in, head)
	if err != nil {
		return "", nil, err
	}
	if fold {
		head, err = f.Git.Fold(ctx, in.own, head)
	}
	if errors.Is(err, errFold) {
		return "", []string{err.Error()}, nil
	}
	if err != nil {
		return "", nil, err
	}
	if reasons, err = f.judge(ctx, in.base, head); err != nil || len(reasons) > 0 {
		return "", reasons, err
	}
	if err := f.Git.MarkChecked(ctx, head); err != nil {
		return "", nil, err
	}
	// The entry comes before the reads and the push. So a follow that ends there
	// loses no checked fix, and the next one can tell whether the push arrived.
	e := newEntry(f.memory.pr, EventCandidate, in.finding)
	e.Commit, e.madeFor = head, fixOf(in.pr, in.finding)
	return head, nil, f.record(e)
}

// errPerson marks a fix that only the person may decide on.
var errPerson = errors.New("the fix may not be pushed")

// judge lists the reasons against commit, which goes on top of base's branch. A
// folded branch is judged from the base on. Where no commit changes its id, the
// worker's own are judged alone.
func (f *follower) judge(ctx context.Context, base, commit string) ([]string, error) {
	onTop, err := f.Git.Contains(ctx, commit, f.head)
	if err != nil {
		return nil, err
	}
	if onTop {
		base = f.head
	}
	return f.Check.Reasons(ctx, base, f.head, commit)
}

// leavesAChange refuses a commit that takes back all of the pull request.
func (f *follower) leavesAChange(ctx context.Context, base, commit string) error {
	same, err := f.Check.Empty(ctx, base, commit)
	if err == nil && same {
		err = fmt.Errorf("%w: commit %s leaves no change against the base branch", errPerson, commit)
	}
	return err
}

// toFold says whether the worker's commits are to be folded. They all must be,
// but for a fix of older work than the person's own newest commits.
func (f *follower) toFold(ctx context.Context, in briefInput, head string) (bool, error) {
	if in.own == f.head {
		return false, nil
	}
	added, err := f.Git.Subjects(ctx, f.head, head)
	if err != nil || in.own != in.base && !slices.ContainsFunc(added, isFixup) {
		return false, err
	}
	branch, err := f.Git.Subjects(ctx, in.own, f.head)
	if err != nil {
		return false, err
	}
	return true, onlyFixups(branch, added, head)
}

// onlyFixups refuses a new commit that is no fixup! or amend! of one in branch.
func onlyFixups(branch, added []string, head string) error {
	for _, subject := range added {
		target, ok := prready.SquashTarget(subject)
		if !ok || strings.HasPrefix(subject, "squash!") || !slices.Contains(branch, target) {
			return fmt.Errorf("%w: %q is no fixup of a commit that wipnote may fold it into, in %s", errPerson, subject, head)
		}
		// Git takes the first commit with the title, and that can be the wrong one.
		if slices.Contains(branch[slices.Index(branch, target)+1:], target) {
			return fmt.Errorf("%w: more than one commit has that title, so %q can fold into the wrong one, in %s", errPerson, subject, head)
		}
	}
	return nil
}
