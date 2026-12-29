package prfollow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// staleFor is how long after our own push GitHub may still show the old head.
const staleFor = 2 * time.Minute

// Options are one follow. Say gets each line for the person. ctx ends the
// commands that run at Deadline, and Follow starts none after it.
type Options struct {
	Source   Source
	Check    Check
	Worker   Worker
	Git      Git
	Log      Log
	Item     string // the work item that keeps the state
	Head     string // the pull request's head when the person started this
	Branch   string // and its head branch, the only one that a push goes to
	Deadline time.Time
	Clock    gitwatch.Clock
	Say      func(line string)
}

// Stop is why a follow ended.
type Stop string

// The ends of a follow. After the last four the person has to do something.
const (
	StopReady       Stop = "ready"
	StopMerged      Stop = "merged"
	StopClosed      Stop = "closed"
	StopTimeout     Stop = "timeout"
	StopUnavailable Stop = "not available"
	StopPerson      Stop = "only you can go on"
	StopHead        Stop = "somebody else pushed"
	StopPush        Stop = "the push is not confirmed"
	StopBranch      Stop = "the branch may not be pushed to"
)

// Result is how a follow ended, with a sentence for the person.
type Result struct {
	Stop   Stop
	Reason string
}

// Error makes a Result an end that any step can return.
func (r *Result) Error() string { return string(r.Stop) + ": " + r.Reason }

// TimedOut is the end at the time limit.
var TimedOut error = &Result{Stop: StopTimeout, Reason: "the time limit is over"}

func stop(why Stop, format string, args ...any) error {
	return &Result{Stop: why, Reason: fmt.Sprintf(format, args...)}
}

// follower is one running follow.
type follower struct {
	Options
	after    context.Context // for what must still run when the follow is over
	memory   memory
	quiet    time.Time // from here on, no more checks are expected to register
	head     string    // the head this follow started from or pushed last
	replaced string    // the head our last push replaced
	pushedAt time.Time // when that was
	last     attempt
	waiting  string // what was last said to wait for the person
	notes    string // what was last said about the reads
}

// attempt is the last worker whose work was not pushed, for one version of a
// finding.
type attempt struct {
	finding string
	version string
	session string
	commit  string
	reasons []string
}

// Follow runs until one of the Stop ends. Only a ctx that ended, a broken note
// store, a broken repository or a command that is not allowed is an error.
func Follow(ctx context.Context, o Options) (Result, error) {
	after, done := outlive(ctx, Allowance)
	defer done()
	f := &follower{Options: o, after: after, quiet: o.Clock.Now().Add(gitwatch.DefaultNoChecksGrace)}
	err := f.loop(ctx)
	if dropErr := f.Git.Drop(after); dropErr != nil {
		f.Say("the worktree " + f.Git.Dir + " could not be removed: " + oneLine(dropErr.Error()))
	}
	var end *Result
	if errors.As(err, &end) {
		return *end, nil
	}
	return Result{}, err
}

// Allowance is how long the look after an unclear push and the cleanup may take
// together, once the time limit or Ctrl-C ended the follow.
const Allowance = 15 * time.Second

// outlive is a context that ends d after ctx does.
func outlive(ctx context.Context, d time.Duration) (context.Context, func()) {
	after, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(d, cancel) })
	return after, func() { stop(); cancel() }
}

// loop reads, decides and acts until a step returns an end or an error.
func (f *follower) loop(ctx context.Context) error {
	for {
		pr, findings, err := f.read(ctx)
		if err != nil {
			return err
		}
		if f.head == "" {
			if err := f.start(ctx, pr); err != nil {
				return err
			}
			if again, err := f.resume(ctx, pr, findings); err != nil {
				return err
			} else if again {
				continue
			}
		}
		if err := f.step(ctx, pr, findings); err != nil {
			return err
		}
	}
}

// start takes the head as the one to go on from, and loads what earlier
// follows did. A push whose end was not recorded is done when the head has it.
func (f *follower) start(ctx context.Context, pr PullRequest) error {
	if pr.Head != f.Head {
		return stop(StopHead, "the pull request is at %s, and it was at %s when this follow started. "+
			"Look at what changed there, then run the follow again to go on from it", short(pr.Head), short(f.Head))
	}
	entries, err := f.Log.Entries()
	if err != nil {
		return err
	}
	f.head, f.memory = pr.Head, newMemory(pr.Number, entries)
	for _, e := range f.memory.undelivered() {
		if arrived, err := f.arrived(ctx, pr, e.Commit); err != nil {
			return err
		} else if !arrived {
			continue
		}
		f.Say("an earlier follow pushed " + short(e.Commit) + " and did not record it")
		e.Event = EventPushed
		if err := f.record(e); err != nil {
			return err
		}
		if err := f.Git.Unmark(ctx, e.Commit); err != nil {
			return err
		}
	}
	return nil
}

// arrived says whether the pull request has commit: as its head, or below what
// somebody pushed on top of it.
func (f *follower) arrived(ctx context.Context, pr PullRequest, commit string) (bool, error) {
	if commit == pr.Head {
		return true, nil
	}
	if ours, err := f.Git.Checked(ctx, commit); err != nil || !ours {
		return false, err
	}
	head, err := f.fetch(ctx, pr.Branch)
	if err != nil {
		return false, err
	}
	return f.Git.Contains(ctx, head, commit)
}

func (f *follower) step(ctx context.Context, pr PullRequest, findings []gitwatch.Finding) error {
	if pr.Head != f.head {
		if pr.Head == f.replaced && f.Clock.Now().Before(f.pushedAt.Add(staleFor)) {
			return f.wait(ctx) // GitHub does not show our push yet
		}
		return f.otherWriter(pr.Head, "")
	}
	d := decide(pr, findings, f.memory, !f.Clock.Now().Before(f.quiet))
	if d.move == moveWork {
		return f.work(ctx, pr, d.finding)
	}
	if waiting := strings.Join(d.waiting, "\n"); waiting != f.waiting {
		f.waiting = waiting
		for _, line := range d.waiting {
			f.Say("waiting for you: " + line)
		}
	}
	switch d.move {
	case moveReady:
		return stop(StopReady, "no finding is open and no check is running. 'wipnote pr ready' still wants a passing review of the files as they are now")
	case movePerson:
		return stop(StopPerson, "no check is running, and no worker may go on with the findings left: %d. The lines above say why", len(d.waiting))
	}
	return f.wait(ctx)
}

// otherWriter ends the follow at a head that it neither started from nor
// pushed. fix is our own commit that is now not pushed, or empty.
func (f *follower) otherWriter(head, fix string) error {
	return stop(StopHead, "the pull request is at %s, and this follow left it at %s.%s "+
		"Look at what changed there, then run the follow again to go on from it", short(head), short(f.head), kept(fix))
}

// read reads the pull request until the answer is complete, because one that is
// not looks like a pull request that needs less.
func (f *follower) read(ctx context.Context) (PullRequest, []gitwatch.Finding, error) {
	for {
		pr, findings, err := f.readOnce(ctx)
		if err != nil || pr.Complete {
			return pr, findings, err
		}
		if err := f.wait(ctx); err != nil {
			return pr, nil, err
		}
	}
}

// readOnce reads the pull request. One that is merged or closed is an end, and
// so is the time limit.
func (f *follower) readOnce(ctx context.Context) (pr PullRequest, findings []gitwatch.Finding, err error) {
	err = Retry(ctx, f.Clock, f.Say, func() (err error) {
		pr, findings, err = f.Source.Read(ctx)
		return err
	})
	switch {
	case err != nil:
		return pr, nil, err
	case pr.State == "MERGED":
		return pr, nil, stop(StopMerged, "#%d is merged", pr.Number)
	case pr.State == "CLOSED":
		return pr, nil, stop(StopClosed, "#%d is closed", pr.Number)
	case pr.Branch != f.Branch:
		return pr, nil, stop(StopBranch, "the pull request has the branch %s now, and it had %s when this follow started. Run the follow again to go on there", pr.Branch, f.Branch)
	case f.late():
		return pr, nil, TimedOut
	}
	if notes := oneLine(pr.Notes); notes != f.notes {
		if f.notes = notes; notes != "" {
			f.Say("note: " + notes)
		}
	}
	return pr, findings, nil
}

// Retry runs a read until it works. gitwatch.MaxFailedReads in a row end the
// follow, and so does a gh that is missing or signed out. A refused command is
// the caller's error.
func Retry(ctx context.Context, clock gitwatch.Clock, say func(string), read func() error) error {
	for failed := 1; ; failed++ {
		err := read()
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, ErrRefused):
			return err
		case errors.Is(err, gitwatch.ErrNotAvailable):
			return stop(StopUnavailable, "%s", oneLine(err.Error()))
		case failed >= gitwatch.MaxFailedReads:
			return stop(StopUnavailable, "%d reads in a row failed: %s", failed, oneLine(err.Error()))
		}
		say(fmt.Sprintf("read failed (%d/%d): %s", failed, gitwatch.MaxFailedReads, oneLine(err.Error())))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-clock.After(gitwatch.DefaultChecksInterval):
		}
	}
}

// wait sleeps until the next read. That one reads everything, so it is a slow
// one. Reaching the time limit is an end.
func (f *follower) wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-f.Clock.After(min(gitwatch.DefaultSlowInterval, f.Deadline.Sub(f.Clock.Now()))):
	}
	if f.late() {
		return TimedOut
	}
	return nil
}

func (f *follower) late() bool { return !f.Clock.Now().Before(f.Deadline) }

// record keeps an entry in the notes first, then in memory.
func (f *follower) record(e Entry) error {
	if err := f.Log.Append(e); err != nil {
		return fmt.Errorf("keep the state on the work item: %w", err)
	}
	f.memory.entries = append(slices.Clip(f.memory.entries), e)
	return nil
}
