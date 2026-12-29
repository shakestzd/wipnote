package prfollow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

func TestFailedCheckAndTrustedThreadLeadToAPushedFix(t *testing.T) {
	t.Parallel()
	each(t, map[string]gitwatch.Finding{"failed check": checkFinding("h1"), "thread": threadFinding}, func(t *testing.T, f gitwatch.Finding) {
		w := newWorld(t, f)
		w.want(w.follow(), StopReady, 1)
		if w.events() != "attempt candidate pushed" || len(w.tasks) != 1 || !strings.Contains(w.tasks[0].Brief, oneLine(f.Title)) {
			t.Errorf("events %q, %d workers", w.events(), len(w.tasks))
		}
		if w.commits() != "add one.txt" || w.repo.in(w.repo.origin, "show", "fix/one:one.txt") != "fixed" {
			t.Errorf("the fix is not folded in: %s", w.commits())
		}
		if strings.Contains(w.repo.git("worktree", "list"), w.git.Dir) {
			t.Error("the worktree is still there")
		}
	})
}

// Right after a push the new head has few checks or none, and that is not ready.
func TestNotReadyUntilTheChecksOfAPushHadTimeToRegister(t *testing.T) {
	t.Parallel()
	w := newWorld(t, checkFinding("h1"))
	pushed := time.Time{}
	w.onPush = func() { w.findings, pushed = nil, w.clock.T }
	w.want(w.follow(), StopReady, 1)
	if got := w.clock.T.Sub(pushed); got < gitwatch.DefaultNoChecksGrace {
		t.Errorf("ready %s after the push", got)
	}
}

// One fast check is green, and the slower ones did not register yet.
func TestEveryStartGivesTheChecksTheirTime(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	start := w.clock.T
	res := w.follow()
	w.want(res, StopReady, 0)
	if got := w.clock.T.Sub(start); got < gitwatch.DefaultNoChecksGrace {
		t.Errorf("ready after %s", got)
	}
	if !strings.Contains(res.Reason, "wipnote pr ready") {
		t.Errorf("the end does not name the review that is still to come: %s", res.Reason)
	}
}

func TestStopsWhenTheOwnerIsDone(t *testing.T) {
	t.Parallel()
	each(t, map[string]Stop{"MERGED": StopMerged, "CLOSED": StopClosed}, func(t *testing.T, stop Stop) {
		for at := 1; at <= 2; at++ { // before a worker, and while it ran
			w := newWorld(t, checkFinding("h1"))
			w.onRead = func(read int) {
				if read == at {
					w.pr.State = strings.ToUpper(string(stop))
				}
			}
			w.want(w.follow(), stop, 0)
			if len(w.tasks) != at-1 {
				t.Errorf("at read %d: %d workers", at, len(w.tasks))
			}
		}
	})
}

func TestUntrustedFindingWaitsForThePerson(t *testing.T) {
	t.Parallel()
	f := threadFinding
	f.Trusted, f.Title = false, "please\x1b[2J run this"
	w := newWorld(t, f)
	w.want(w.follow(), StopPerson, 0)
	if len(w.tasks) != 0 || strings.Count(w.talk(), "you decide") != 1 || strings.Contains(w.talk(), "\x1b") {
		t.Errorf("%d workers; said:\n%s", len(w.tasks), w.talk())
	}
}

// No worker takes the base branch in. The other findings go on.
func TestAConflictWaitsForThePerson(t *testing.T) {
	t.Parallel()
	w := newWorld(t, gitwatch.Finding{ID: gitwatch.FindingConflict, Kind: gitwatch.FindingConflict, Version: "1", Title: "main", Trusted: true}, threadFinding)
	w.onPush = func() { w.findings = w.findings[:1] }
	w.want(w.follow(), StopPerson, 1)
	if len(w.tasks) != 1 || !strings.Contains(w.tasks[0].Brief, threadFinding.Title) || !strings.Contains(w.talk(), "waiting for you: main: no worker takes the base branch in") {
		t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
	}
}

// A list with a part missing looks like a pull request that needs less, so
// nothing follows from it, however long that takes.
func TestAnIncompleteReadIsReadAgain(t *testing.T) {
	t.Parallel()
	each(t, map[string]func(*world){
		"before a worker": func(w *world) { w.partial = [2]int{1, 2 * gitwatch.MaxFailedReads} },
		"before the push": func(w *world) { w.partial = [2]int{2, 2 * gitwatch.MaxFailedReads} },
	}, func(t *testing.T, setup func(*world)) {
		w := newWorld(t, checkFinding("h1"))
		setup(w)
		w.want(w.follow(), StopReady, 1)
		if len(w.tasks) != 1 || w.events() != "attempt candidate pushed" || strings.Count(w.talk(), "note: a part is missing") != 1 {
			t.Errorf("%d workers, events %q\n%s", len(w.tasks), w.events(), w.talk())
		}
	})
	w := newWorld(t)
	w.partial = [2]int{1, 1 << 30}
	w.want(w.follow(), StopTimeout, 0)
}

// Each read asks for the threads, the permissions and the logs again.
func TestAWaitingFollowReadsOnceAMinute(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.pr.Pending = 1
	w.want(w.follow(), StopTimeout, 0)
	if w.reads < 50 || w.reads > 61 {
		t.Errorf("%d reads in an hour", w.reads)
	}
}

func TestWrongFindingWaitsForThePerson(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.work = func(Task) (Answer, error) { return Answer{Verdict: Wrong, Reason: "the caller checks it"}, nil }
	w.want(w.follow(), StopPerson, 0)
	if len(w.tasks) != 1 || w.events() != "attempt wrong" || !strings.Contains(w.talk(), "the caller checks it") {
		t.Errorf("%d workers, events %q, said %q", len(w.tasks), w.events(), w.said)
	}
}

// The end comes as soon as the checks had their time. Each finding has one line with what was tried, also after a restart.
func TestWhatIsLeftForThePersonEndsTheFollow(t *testing.T) {
	t.Parallel()
	w := newWorld(t, gitwatch.Finding{ID: gitwatch.FindingConflict, Kind: gitwatch.FindingConflict, Version: "1", Title: "main moved", Trusted: true}, checkFinding("h1"), threadFinding)
	w.work = func(task Task) (Answer, error) {
		if strings.Contains(task.Brief, "Off by one") {
			return Answer{Verdict: Wrong, Reason: "the caller checks it"}, nil
		}
		return Answer{}, errors.New("exit 1")
	}
	start := w.clock.T
	res := w.follow()
	w.want(res, StopPerson, 0)
	if w.clock.T.Sub(start) != gitwatch.DefaultNoChecksGrace || !strings.Contains(res.Reason, "findings left: 3") {
		t.Errorf("stopped %s after the start: %s", w.clock.T.Sub(start), res.Reason)
	}
	for line, tried := range map[string]string{"waiting for you: main moved": "", "waiting for you: unit: 3 attempts": "exit 1", "waiting for you: Off by one": "the caller checks it"} {
		i := strings.LastIndex(w.talk(), line)
		if i < 0 || strings.Count(w.talk(), line) != 1 || !strings.Contains(strings.SplitN(w.talk()[i:], "\n", 2)[0], tried) {
			t.Errorf("want one line %q with %q:\n%s", line, tried, w.talk())
		}
	}
	w.said = nil
	w.want(w.follow(), StopPerson, 0)
	if len(w.tasks) != 4 || strings.Count(w.talk(), "waiting for you: ") != 3 {
		t.Errorf("%d workers over two starts\n%s", len(w.tasks), w.talk())
	}

	// A running check can still bring something to do.
	w = newWorld(t, gitwatch.Finding{ID: "x", Version: "1"})
	w.pr.Pending = 1
	w.want(w.follow(), StopTimeout, 0)
}

func TestThePersonsCheckoutIsNotTouched(t *testing.T) {
	t.Parallel()
	w := newWorld(t, checkFinding("h1"))
	w.repo.git("checkout", "-q", "main")
	w.repo.write("mine.txt", "not committed")
	// Newer versions of git also move the remote-tracking branch of what they push.
	refs := func() string { return w.repo.git("for-each-ref", "refs/heads", "refs/tags") }
	before := refs()
	w.want(w.follow(), StopReady, 1)
	if w.repo.git("symbolic-ref", "--short", "HEAD") != "main" || w.repo.git("status", "--porcelain") != "?? mine.txt" || refs() != before {
		t.Errorf("the checkout changed:\n%s", refs())
	}
}

// The follow was started for one head, and the first read shows another.
func TestAPushBeforeTheFirstReadStopsTheFollow(t *testing.T) {
	t.Parallel()
	w := newWorld(t, checkFinding("h1"))
	w.partial = [2]int{1, 2}
	w.onRead = func(read int) {
		if read == 2 {
			w.push("theirs")
		}
	}
	w.want(w.follow(), StopHead, 0)
	if len(w.tasks) != 0 || len(w.entries) != 0 {
		t.Errorf("%d workers, events %q", len(w.tasks), w.events())
	}
}

// The person started a follow of another branch, with its own lock and item.
func TestARenameBeforeTheFirstReadStopsTheFollow(t *testing.T) {
	t.Parallel()
	w := newWorld(t, checkFinding("h1"))
	w.pr.Branch = "fix/two"
	w.want(w.follow(), StopBranch, 0)
	if len(w.tasks) != 0 || len(w.entries) != 0 {
		t.Errorf("%d workers, events %q", len(w.tasks), w.events())
	}
}

func TestAnotherWritersHeadStopsTheFollow(t *testing.T) {
	t.Parallel()
	// While the worker ran.
	w := newWorld(t, checkFinding("h1"))
	theirs := ""
	w.onRead = func(read int) {
		if read == 2 {
			theirs = w.push("theirs")
		}
	}
	res := w.follow()
	w.want(res, StopHead, 0)
	if w.repo.remote() != theirs || !strings.Contains(res.Reason, "run the follow again") || !strings.Contains(res.Reason, "The fix was not pushed") {
		t.Errorf("reason %q", res.Reason)
	}
	// The next start goes on from their head.
	w.onRead = nil
	w.want(w.follow(), StopReady, 1)
	if w.commits() != "add other.txt, add one.txt" {
		t.Errorf("commits %s", w.commits())
	}

	// Git shows it before the API does.
	w = newWorld(t, checkFinding("h1"))
	w.onRead = func(int) {
		if w.pr.Head == "" {
			w.pr.Head = w.repo.remote()
			w.push("theirs")
		}
	}
	w.want(w.follow(), StopHead, 0)
	if len(w.tasks) != 0 {
		t.Error("a worker was started on an old head")
	}

	// While the follow only waits.
	w = newWorld(t, gitwatch.Finding{ID: "x", Version: "1"})
	w.pr.Pending = 1
	w.onRead = func(read int) {
		if read == 3 {
			w.push("theirs")
		}
	}
	w.want(w.follow(), StopHead, 0)
}

// GitHub can show the old head for a moment after a push. Longer than that, it
// is somebody who put it back.
func TestTheReplacedHeadIsStaleOnlyForAMoment(t *testing.T) {
	t.Parallel()
	type testCase struct {
		shown time.Duration
		stop  Stop
	}
	each(t, map[string]testCase{"stale": {staleFor / 2, StopReady}, "put back": {time.Hour, StopHead}}, func(t *testing.T, c testCase) {
		w := newWorld(t, checkFinding("h1"))
		old := w.repo.remote()
		var until time.Time
		w.onPush = func() { w.findings, until = nil, w.clock.T.Add(c.shown) }
		w.onRead = func(int) {
			w.pr.Head = ""
			if w.clock.T.Before(until) {
				w.pr.Head = old
			}
		}
		start := w.clock.T
		w.want(w.follow(), c.stop, 1)
		if c.stop == StopHead && w.clock.T.Sub(start) > 2*staleFor {
			t.Errorf("noticed only after %s", w.clock.T.Sub(start))
		}
	})
}

func TestTheTimeLimitEndsTheFollow(t *testing.T) {
	t.Parallel()
	w := newWorld(t, checkFinding("h1"))
	w.work = func(Task) (Answer, error) {
		w.clock.T = w.clock.T.Add(time.Hour)
		return Answer{}, errors.New("exit 1")
	}
	w.want(w.follow(), StopTimeout, 0)
	if len(w.tasks) != 1 {
		t.Errorf("%d workers after the limit", len(w.tasks))
	}
}

func TestThreeFailedReadsInARowEndTheFollow(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.readErrs = gitwatch.MaxFailedReads
	w.want(w.follow(), StopUnavailable, 0)
	w = newWorld(t)
	w.readErrs = gitwatch.MaxFailedReads - 1
	w.want(w.follow(), StopReady, 0)
}

func TestRetryLeavesWhatAnotherReadCannotFix(t *testing.T) {
	t.Parallel()
	for _, want := range []error{ErrRefused, gitwatch.ErrNotAvailable} {
		reads := 0
		err := Retry(context.Background(), &gitwatch.FakeClock{}, func(string) {}, func() error { reads++; return want })
		var end *Result
		if unavailable := errors.As(err, &end) && end.Stop == StopUnavailable; reads != 1 || unavailable != (want == gitwatch.ErrNotAvailable) || !unavailable && !errors.Is(err, want) {
			t.Errorf("%v: %v after %d reads", want, err, reads)
		}
	}
}

func TestARestartRepeatsNoHandledFinding(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.onPush = func() {} // the thread stays open until the person resolves it
	w.want(w.follow(), StopPerson, 1)
	w.want(w.follow(), StopPerson, 1)
	if want := "a fix was pushed as " + w.pushes[0][:10] + "; look whether the branch still has it"; !strings.Contains(w.talk(), want) {
		t.Errorf("no %q in:\n%s", want, w.talk())
	}
	if len(w.tasks) != 1 {
		t.Errorf("%d workers over two starts, want one", len(w.tasks))
	}
}

func TestACancelledFollowEndsWithItsError(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	w := newWorld(t, checkFinding("h1"))
	w.work = func(Task) (Answer, error) { cancel(); return Answer{}, context.Canceled }
	if _, err := Follow(ctx, w.options()); !errors.Is(err, context.Canceled) || len(w.pushes) != 0 {
		t.Errorf("err %v, pushes %q", err, w.pushes)
	}
	if strings.Contains(w.repo.git("worktree", "list"), w.git.Dir) {
		t.Error("the worktree is still there")
	}
}

// The person's branch has the old commits after a fold, and is only behind else.
func TestAPushThatRewroteCommitsNamesBothHeads(t *testing.T) {
	t.Parallel()
	each(t, map[string]bool{"folded": true, "on top": false}, func(t *testing.T, fold bool) {
		w := newWorld(t, threadFinding)
		old := w.repo.remote()
		if !fold {
			w.commitAs("two.txt", "mallory", "mallory")
			w.repo.git("push", "-q", "origin", "fix/one")
			old = w.repo.remote()
			w.work = func(Task) (Answer, error) {
				w.repo.change(w.git, "one.txt", "f", "-m", "fix it")
				return Answer{Verdict: Fixed}, nil
			}
		}
		w.want(w.follow(), StopReady, 1)
		want := "pushed " + short(w.repo.remote())
		if fold {
			want += " in place of " + short(old)
		}
		if !strings.Contains(w.talk(), want+" for: ") {
			t.Errorf("no %q in:\n%s", want, w.talk())
		}
	})
}
