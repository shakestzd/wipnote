package prfollow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shakestzd/wipnote/internal/gitwatch"
)

// What must hold before a push, each with the worker that breaks it.
func TestNothingIsPushedThatDoesNotHold(t *testing.T) {
	t.Parallel()
	type testCase struct {
		setup  func(*world)
		reason string
	}
	reset := func(w *world) { w.repo.in(w.git.Dir, "reset", "-q", "--hard", w.repo.git("rev-parse", "main")) }
	each(t, map[string]testCase{
		"no commit":       {func(w *world) {}, "no commit"},
		"changes left":    {func(w *world) { w.fixup("f"); w.repo.in(w.git.Dir, "rm", "-q", "--cached", "one.txt") }, "not committed"},
		"commits dropped": {reset, "no longer in the history"},
		"history replaced": {func(w *world) {
			reset(w)
			w.repo.change(w.git, "one.txt", "mine", "-m", "add one.txt")
		}, "no longer in the history"},
		"amended":     {func(w *world) { w.repo.change(w.git, "one.txt", "f", "--amend", "--no-edit") }, "no longer in the history"},
		"a new title": {func(w *world) { w.repo.change(w.git, "one.txt", "f", "-m", "amend! add one.txt\n\nanother") }, "lost or renamed"},
		"a reason of the check": {func(w *world) {
			w.fixup("f")
			w.reasons = func(string) []string { return []string{"a home path"} }
		}, "a home path"},
	}, func(t *testing.T, c testCase) {
		w := newWorld(t, threadFinding)
		before := w.repo.remote()
		w.work = func(Task) (Answer, error) { c.setup(w); return Answer{Verdict: Fixed, Session: "s1"}, nil }
		w.want(w.follow(), StopPerson, 0)
		if len(w.tasks) != 3 || w.events() != "attempt attempt attempt" || w.repo.remote() != before {
			t.Fatalf("%d workers, events %q; want three attempts\n%s", len(w.tasks), w.events(), w.talk())
		}
		if again := w.tasks[1]; again.Session != "s1" || !strings.Contains(again.Brief, c.reason) {
			t.Errorf("the second attempt must resume the worker and say why:\n%s", again.Brief)
		}
	})
}

// Before a review every new commit must fold. One that cannot is the person's
// to judge, also when it comes with a good one, and gets no second worker.
func TestACommitThatIsNoFixupWaitsForThePerson(t *testing.T) {
	t.Parallel()
	each(t, map[string]func(*world){
		"a plain commit":          func(w *world) { w.repo.change(w.git, "two.txt", "x", "-m", "add two.txt") },
		"a fixup and a plain one": func(w *world) { w.repo.change(w.git, "two.txt", "x", "-m", "add two.txt"); w.fixup("f") },
		"a fixup of no commit":    func(w *world) { w.repo.change(w.git, "one.txt", "x", "-m", "fixup! gone") },
		"a fixup of its own commit": func(w *world) {
			w.repo.change(w.git, "two.txt", "x", "-m", "fixup! add two.txt")
			w.repo.change(w.git, "two.txt", "y", "--fixup=HEAD")
		},
		"a squash": func(w *world) { w.repo.change(w.git, "one.txt", "x", "--squash=HEAD", "-m", "more") },
		"a merge": func(w *world) {
			w.moveMain()
			w.repo.in(w.git.Dir, "merge", "-q", "-X", "ours", "-m", "take main in", "origin/main")
		},
	}, func(t *testing.T, setup func(*world)) {
		w := newWorld(t, threadFinding)
		w.work = func(Task) (Answer, error) { setup(w); return Answer{Verdict: Fixed}, nil }
		w.want(w.follow(), StopPerson, 0)
		if len(w.tasks) != 1 || w.events() != "attempt refused" || !strings.Contains(w.talk(), "waiting for you") {
			t.Errorf("%d workers, events %q\n%s", len(w.tasks), w.events(), w.talk())
		}
	})
}

// A merge can hide a change that no commit shows, so a worker never adds one,
// also where its commits stay as they are.
func TestAWorkersMergeWaitsForThePerson(t *testing.T) {
	t.Parallel()
	each(t, map[string]func(*world){
		"after a review": func(w *world) { w.pr.Keep = "a person reviewed" },
		"a pull request with a merge": func(w *world) {
			w.moveMain()
			w.repo.git("merge", "-q", "-X", "ours", "-m", "take main in", "main")
			w.push("other")
		},
	}, func(t *testing.T, setup func(*world)) {
		w := newWorld(t, threadFinding)
		setup(w)
		w.work = func(Task) (Answer, error) {
			fix := w.repo.change(w.git, "one.txt", "f", "-m", "fix one.txt")
			w.repo.in(w.git.Dir, "checkout", "-q", "--detach", "HEAD~1")
			w.repo.in(w.git.Dir, "merge", "-q", "--no-ff", "-m", "merge the fix", fix)
			return Answer{Verdict: Fixed}, nil
		}
		w.want(w.follow(), StopPerson, 0)
		if len(w.tasks) != 1 || w.events() != "attempt refused" || !strings.Contains(w.talk(), "there is a merge commit") {
			t.Errorf("%d workers, events %q\n%s", len(w.tasks), w.events(), w.talk())
		}
	})
}

// Each attempt starts at the pull request's head, also after one that switched
// to the person's branch and left things behind.
func TestASecondAttemptStartsOver(t *testing.T) {
	t.Parallel()
	w := newWorld(t, checkFinding("h1"))
	w.repo.git("checkout", "-q", "main")
	head, first := w.repo.remote(), ""
	w.work = func(task Task) (Answer, error) {
		if at := w.repo.in(w.git.Dir, "rev-parse", "HEAD"); at != head || w.repo.in(w.git.Dir, "status", "--porcelain") != "" {
			t.Errorf("attempt %d starts at %s", len(w.tasks), at)
		}
		if len(w.tasks) == 1 {
			w.repo.in(w.git.Dir, "checkout", "-q", "fix/one")
			first = w.repo.change(w.git, "one.txt", "first", "-m", "first")
			w.repo.write("../tree/left.txt", "left")
			return Answer{Verdict: Fixed}, nil
		}
		if !strings.Contains(task.Brief, "Its work is still in commit") {
			t.Errorf("the brief does not name the first attempt %s:\n%s", first, task.Brief)
		}
		w.fixup("second")
		return Answer{Verdict: Fixed}, nil
	}
	w.want(w.follow(), StopReady, 1)
	if w.commits() != "add one.txt" {
		t.Errorf("commits %s", w.commits())
	}
}

func TestAWorkerThatFailsOrSaysNothingCountsAsAnAttempt(t *testing.T) {
	t.Parallel()
	each(t, map[string]error{"error": errors.New("exit 1"), "no result line": nil}, func(t *testing.T, answer error) {
		w := newWorld(t, threadFinding)
		w.work = func(Task) (Answer, error) { return Answer{}, answer }
		w.want(w.follow(), StopPerson, 0)
		if len(w.tasks) != 3 {
			t.Errorf("%d attempts", len(w.tasks))
		}
	})
}

func TestTheNextFindingStartsWithoutTheLastOnesSessionAndReasons(t *testing.T) {
	t.Parallel()
	w := newWorld(t, checkFinding("h1"), threadFinding)
	w.work = func(Task) (Answer, error) {
		w.fixup("fixed")
		if len(w.tasks) <= maxAttempts {
			return Answer{Session: "s1"}, errors.New("exit 1")
		}
		return Answer{Verdict: Fixed}, nil
	}
	w.want(w.follow(), StopReady, 1)
	if next := w.tasks[maxAttempts]; next.Session != "" || strings.Contains(next.Brief, "was not pushed") {
		t.Errorf("the next finding's worker got session %q and brief:\n%s", next.Session, next.Brief)
	}
}

// The old session, commit and reasons answer a text that is no longer there.
func TestAnEditedThreadStartsAfresh(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.work = func(Task) (Answer, error) {
		w.fixup("fixed " + w.clock.T.String())
		w.findings[0].Version += "+"
		return Answer{Session: "s1"}, errors.New("exit 1")
	}
	w.want(w.follow(), StopPerson, 0)
	if len(w.tasks) != maxAttempts {
		t.Errorf("%d workers, want %d for all versions", len(w.tasks), maxAttempts)
	}
	for _, task := range w.tasks {
		if task.Session != "" || strings.Contains(task.Brief, "was not pushed") {
			t.Errorf("session %q and brief:\n%s", task.Session, task.Brief)
		}
	}
}

func TestCommitsThatCancelEachOtherAreAFailedAttempt(t *testing.T) {
	t.Parallel()
	each(t, map[string]bool{"to fold": false, "on top": true}, func(t *testing.T, reviewed bool) {
		w := newWorld(t, threadFinding)
		if reviewed {
			w.pr.Keep = "a person reviewed"
		}
		w.work = func(Task) (Answer, error) {
			for _, text := range []string{"other", "one"} {
				w.repo.change(w.git, "one.txt", text, map[bool]string{false: "--fixup=HEAD", true: "-mchange"}[reviewed])
			}
			return Answer{Verdict: Fixed}, nil
		}
		w.want(w.follow(), StopPerson, 0)
		if len(w.tasks) != maxAttempts || !strings.Contains(w.tasks[1].Brief, "changes no file") {
			t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
		}
	})
}

// wipnote's own records are no fix.
func TestAFixOfTheStoreAloneIsAFailedAttempt(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.work = func(Task) (Answer, error) {
		if err := os.MkdirAll(filepath.Join(w.git.Dir, ".wipnote"), 0o755); err != nil {
			t.Fatal(err)
		}
		w.repo.change(w.git, ".wipnote/x.html", "record", "--fixup=HEAD")
		return Answer{Verdict: Fixed}, nil
	}
	w.want(w.follow(), StopPerson, 0)
	if len(w.tasks) != maxAttempts || !strings.Contains(w.tasks[1].Brief, "changes no file") {
		t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
	}
}

// The second worker already sees the review, and adds a new commit.
func TestAReviewWhileTheWorkerRanKeepsTheCommits(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	head := w.repo.remote()
	w.work = func(task Task) (Answer, error) {
		w.pr.Keep = "a person reviewed"
		if strings.Contains(task.Brief, "--fixup") {
			w.fixup("f")
		} else {
			w.repo.change(w.git, "one.txt", "f", "-m", "fix one.txt")
		}
		return Answer{Verdict: Fixed}, nil
	}
	w.want(w.follow(), StopReady, 1)
	if len(w.tasks) != 2 || w.commits() != "fix one.txt, add one.txt" || w.repo.in(w.repo.origin, "rev-parse", "fix/one~1") != head {
		t.Errorf("%d workers, commits %s", len(w.tasks), w.commits())
	}
	// The folded commits are judged from the base on, and a new one alone.
	if want := []string{w.repo.git("rev-parse", "main"), head}; !slices.Equal(w.bases, want) {
		t.Errorf("the checks compared with %q, want %q", w.bases, want)
	}
}

func TestABranchThatBecameTheDefaultIsNotPushed(t *testing.T) {
	t.Parallel()
	each(t, map[string]string{"renamed default": "fix/one", "unknown": ""}, func(t *testing.T, now string) {
		w := newWorld(t, checkFinding("h1"))
		w.onRead = func(read int) {
			if read == 2 {
				w.pr.Default = now
			}
		}
		res := w.follow()
		w.want(res, StopBranch, 0)
		if !strings.Contains(res.Reason, "default") || w.events() != "attempt candidate" {
			t.Errorf("reason %q, events %q", res.Reason, w.events())
		}
	})
}

// A fold would drop the person's own merge, so such a branch gets commits on top.
func TestABranchWithAMergeIsNotRewritten(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.moveMain()
	w.repo.git("merge", "-q", "-X", "ours", "-m", "take main in", "main")
	head := w.push("other")
	w.work = func(Task) (Answer, error) {
		w.repo.change(w.git, "one.txt", "f", "-m", "fix one.txt")
		return Answer{Verdict: Fixed}, nil
	}
	w.want(w.follow(), StopReady, 1)
	if w.repo.in(w.repo.origin, "rev-parse", "fix/one~1") != head {
		t.Errorf("commits %s", w.commits())
	}
}

// The finding must still be there, the same and trusted, right before the push.
func TestAFixNobodyNeedsAnyMoreIsNotPushed(t *testing.T) {
	t.Parallel()
	newer, stranger := threadFinding, threadFinding
	stranger.Trusted = false
	type testCase struct {
		now     []gitwatch.Finding
		stop    Stop
		workers int
	}
	each(t, map[string]testCase{
		"closed":       {nil, StopReady, 1},
		"untrusted":    {[]gitwatch.Finding{stranger}, StopPerson, 1},
		"new comments": {[]gitwatch.Finding{newer}, StopPerson, 3},
	}, func(t *testing.T, c testCase) {
		w := newWorld(t, threadFinding)
		w.work = func(Task) (Answer, error) {
			w.fixup("f")
			if w.findings = c.now; c.workers > 1 {
				w.findings[0].Version += "x"
			}
			return Answer{Verdict: Fixed}, nil
		}
		w.want(w.follow(), c.stop, 0)
		if len(w.tasks) != c.workers {
			t.Errorf("%d workers", len(w.tasks))
		}
		if refs := w.repo.git("for-each-ref", checkedRefs); refs != "" {
			t.Errorf("a fix that nobody needs keeps its mark: %s", refs)
		}
	})
}

// A worker that ends in time leaves no more time for the push.
func TestNoPushAfterTheTimeLimit(t *testing.T) {
	t.Parallel()
	each(t, map[string]string{"check": "check", "read": "read", "journal": "journal"}, func(t *testing.T, late string) {
		w := newWorld(t, checkFinding("h1"))
		over := func(now bool) {
			if now {
				w.clock.T = w.clock.T.Add(time.Hour)
			}
		}
		w.reasons = func(string) []string { over(late == "check"); return nil }
		w.onRead = func(read int) { over(late == "read" && read == 2) }
		w.onAppend = func(e Entry) error { over(late == "journal" && e.Event == EventCandidate); return nil }
		w.want(w.follow(), StopTimeout, 0)
	})
}

// The third fix is checked, and the time limit comes before its push. The next
// start checks it again and pushes it, without a fourth worker.
func TestARestartPushesACheckedFix(t *testing.T) {
	t.Parallel()
	each(t, map[string]bool{"right after the check": false, "right before the push": true}, func(t *testing.T, fetched bool) {
		w := newWorld(t, threadFinding)
		late := func() { w.clock.T = w.clock.T.Add(time.Hour) }
		w.work = func(Task) (Answer, error) {
			if len(w.tasks) < maxAttempts {
				return Answer{}, nil
			}
			w.fixup("fixed")
			return Answer{Verdict: Fixed}, nil
		}
		w.onRead = func(int) {
			if len(w.tasks) < maxAttempts {
				return
			}
			w.onRead = nil
			if !fetched {
				late()
				return
			}
			gate := w.git.Runner.(*Gate)
			gate.Reads = &movedBy{gate.Reads, "fetch", late}
		}
		w.want(w.follow(), StopTimeout, 0)
		w.want(w.follow(), StopReady, 1)
		if len(w.tasks) != maxAttempts || w.commits() != "add one.txt" || len(w.bases) != 2 {
			t.Errorf("%d workers, %d checks, commits %s\n%s", len(w.tasks), len(w.bases), w.commits(), w.talk())
		}
	})
}

// A fix that was made for something else, that is gone or that may not go out any
// more is not pushed. The finding then gets a new worker as before.
func TestARestartPushesNoFixThatDoesNotHold(t *testing.T) {
	t.Parallel()
	each(t, map[string]struct {
		change func(*world)
		said   string
	}{
		"a new version": {func(w *world) { w.findings[0].Version += "x" }, ""},
		"another head":  {func(w *world) { w.push("theirs") }, ""},
		"another base branch": {func(w *world) {
			w.repo.git("push", "-q", "origin", "main:release")
			w.pr.Base = "release"
		}, ""},
		"no base in the note": {func(w *world) { w.entries[1].Base = "" }, ""},
		"it is gone":          {func(w *world) { w.entries[1].Commit = shaA }, "is not marked as checked in this clone"},
		// A note can come from somebody else, when the store is in the repository.
		"no follow made it": {func(w *world) {
			w.entries[1].Commit = w.repo.git("commit-tree", w.repo.commit("one.txt", "not checked")+"^{tree}", "-p", "main", "-m", "add one.txt")
		}, "is not marked as checked in this clone"},
		"a review":          {func(w *world) { w.pr.Keep = "a person reviewed" }, "must stay as it is"},
		"the checks object": {func(w *world) { w.reasons = func(string) []string { w.reasons = nil; return []string{"no good"} } }, "no good"},
	}, func(t *testing.T, c struct {
		change func(*world)
		said   string
	}) {
		w := newWorld(t, threadFinding)
		w.hold = errors.New("no network")
		w.want(w.follow(), StopPush, 0)
		w.hold = nil
		c.change(w)
		head := w.repo.remote()
		w.work = func(Task) (Answer, error) {
			if w.pr.Keep == "" {
				w.fixup("second")
			} else {
				w.repo.change(w.git, "one.txt", "second", "-m", "fix it")
			}
			return Answer{Verdict: Fixed}, nil
		}
		w.want(w.follow(), StopReady, 1)
		if len(w.tasks) != 2 || !strings.Contains(w.talk(), c.said) || w.repo.in(w.repo.origin, "show", "fix/one:one.txt") != "second" {
			t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
		}
		if ids := w.repo.in(w.repo.origin, "rev-list", "fix/one"); w.pr.Keep != "" && !strings.Contains(ids, head) {
			t.Errorf("%s was rewritten", head)
		}
	})
}

// Two fixes were made for one head. The push of one ends what the other was made
// for, and pushing that too would take the first one back.
func TestARestartPushesOneFixPerHead(t *testing.T) {
	t.Parallel()
	other := threadFinding
	other.ID = "PRRT_other"
	w := newWorld(t, threadFinding, other)
	w.hold = errors.New("no network")
	w.want(w.follow(), StopPush, 0)
	w.hold = nil
	second := w.entries[1]
	second.ID = other.ID
	w.entries = append(w.entries, second)
	w.onPush = func() { w.findings = w.findings[1:] }
	w.work = func(Task) (Answer, error) { w.fixup("both"); return Answer{Verdict: Fixed}, nil }
	w.want(w.follow(), StopReady, 2)
	if len(w.tasks) != 2 {
		t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
	}
}

// failOn makes the notes refuse one event.
func (w *world) failOn(event string) {
	w.onAppend = func(e Entry) error {
		if e.Event == event {
			return errors.New("disk full")
		}
		return nil
	}
}

// The push arrived, and the follow died before it could write that down.
func TestARestartFindsAPushThatWasNotRecorded(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.onPush = func() {}
	w.failOn(EventPushed)
	if _, err := Follow(context.Background(), w.options()); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("a lost note must be an error, got %v", err)
	}
	if w.events() != "attempt candidate" {
		t.Fatalf("events %q", w.events())
	}
	w.onAppend = nil
	w.want(w.follow(), StopPerson, 1)
	if len(w.tasks) != 1 || w.events() != "attempt candidate pushed" {
		t.Errorf("%d workers, events %q", len(w.tasks), w.events())
	}
}

// Somebody pushed on top of a fix whose push was not recorded.
func TestARestartFindsItsPushBelowAnother(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.onPush = func() {}
	w.failOn(EventPushed)
	if _, err := Follow(context.Background(), w.options()); err == nil {
		t.Fatal("a lost note must be an error")
	}
	w.onAppend = nil
	fix := w.repo.remote()
	w.repo.git("fetch", "-q", "origin", "fix/one")
	w.repo.git("reset", "-q", "--hard", "FETCH_HEAD")
	w.push("theirs")
	w.want(w.follow(), StopPerson, 1)
	if len(w.tasks) != 1 || w.events() != "attempt candidate pushed" {
		t.Errorf("%d workers, events %q\n%s", len(w.tasks), w.events(), w.talk())
	}
	if ours, err := w.git.Checked(context.Background(), fix); err != nil || ours {
		t.Errorf("the mark of a pushed fix is still there: %v, %v", ours, err)
	}
}

// Git folds a fixup into the first commit with its title, which can be the wrong one.
func TestAFixupOfOneOfTwoTitlesWaitsForThePerson(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.repo.write("two.txt", "two")
	w.repo.git("add", "two.txt")
	w.repo.git("commit", "-q", "-m", "add one.txt")
	w.repo.git("push", "-q", "origin", "HEAD:fix/one")
	w.work = func(Task) (Answer, error) {
		w.repo.change(w.git, "two.txt", "x", "--fixup=HEAD")
		return Answer{Verdict: Fixed}, nil
	}
	w.want(w.follow(), StopPerson, 0)
	if len(w.tasks) != 1 || !strings.Contains(w.talk(), "more than one commit has that title") {
		t.Errorf("%d workers\n%s", len(w.tasks), w.talk())
	}
}

func TestNoPushWithoutItsJournalEntry(t *testing.T) {
	t.Parallel()
	w := newWorld(t, threadFinding)
	w.failOn(EventCandidate)
	if _, err := Follow(context.Background(), w.options()); err == nil || len(w.pushes) != 0 {
		t.Errorf("%v after %d pushes", err, len(w.pushes))
	}
}

func TestAPushThatReportsAnErrorIsLookedUp(t *testing.T) {
	t.Parallel()
	timeout := errors.New("git: context deadline exceeded")
	// It arrived.
	w := newWorld(t, threadFinding)
	w.pushErr = timeout
	w.want(w.follow(), StopReady, 1)
	if w.events() != "attempt candidate pushed" {
		t.Errorf("events %q", w.events())
	}

	// It did not, and the next start tries again.
	w = newWorld(t, threadFinding)
	w.hold = timeout
	res := w.follow()
	w.want(res, StopPush, 0)
	if !strings.Contains(res.Reason, "still at") || !strings.Contains(res.Reason, "deadline") {
		t.Errorf("reason %q", res.Reason)
	}
	w.hold = nil
	w.want(w.follow(), StopReady, 1)

	// Nobody can tell: say so, and let the next start look.
	w = newWorld(t, threadFinding)
	w.pushErr = timeout
	moved := w.repo.origin + ".away"
	w.onPush = func() { w.repo.in(w.repo.work, "init", "-q", "--bare", moved); swap(t, w.repo.origin, moved) }
	res = w.follow()
	w.want(res, StopPush, 1)
	if !strings.Contains(res.Reason, "not known") {
		t.Errorf("reason %q", res.Reason)
	}
	swap(t, w.repo.origin, moved)
	w.want(w.follow(), StopPerson, 1)
	if len(w.tasks) != 1 {
		t.Errorf("%d workers for a fix that arrived", len(w.tasks))
	}
}

// hang answers once ctx ends, like a network that does not.
type hang struct {
	gitwatch.Runner
	on string
}

func (h hang) Run(ctx context.Context, name string, args ...string) ([]byte, []byte, int, error) {
	if slices.Contains(args, h.on) {
		<-ctx.Done()
	}
	if ctx.Err() != nil {
		return nil, nil, -1, ctx.Err()
	}
	return h.Runner.Run(ctx, name, args...)
}

// The push and the look after it hang, and then the cleanup finds no time left.
func TestTheLookAfterAPushAndTheCleanupShareOneAllowance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, threadFinding)
		w.clock.T = time.Now()
		gate := w.git.Runner.(*Gate)
		gate.Pushes = &movedBy{hang{gate.Pushes, "push"}, "push", func() { gate.Reads = hang{gate.Reads, "ls-remote"} }}
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		start := time.Now()
		res, err := Follow(ctx, w.options())
		if err != nil || res.Stop != StopPush || !strings.Contains(res.Reason, "not known") {
			t.Errorf("%+v, %v", res, err)
		}
		if took := time.Since(start) - time.Hour; took != Allowance {
			t.Errorf("%s after the limit, want %s", took, Allowance)
		}
		if !strings.Contains(w.talk(), "could not be removed") {
			t.Errorf("the cleanup got an allowance of its own:\n%s", w.talk())
		}
	})
}
